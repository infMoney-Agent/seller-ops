package sellerspriteacl

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/xuri/excelize/v2"
	"seller-ops/backend/internal/application/selection/research"
	"seller-ops/backend/internal/domain/selection/research"
)

const (
	MaxImportFileBytes       = 10 * 1024 * 1024  // 10 MiB
	MaxImportRows            = 5000              // 5,000 rows
	MaxXLSXUncompressedBytes = 100 * 1024 * 1024 // 100 MiB
	MaxXLSXEntries           = 1000
)

type ColumnMappingSpec struct {
	Header             string `json:"header"`
	Format             string `json:"format,omitempty"`
	ThousandsSeparator string `json:"thousands_separator,omitempty"`
	Currency           string `json:"currency,omitempty"`
	AllowClear         bool   `json:"allow_clear,omitempty"`
}

type ImportMappingConfig struct {
	Version   int32                        `json:"version"`
	Sheet     string                       `json:"sheet,omitempty"`
	HeaderRow int                          `json:"header_row,omitempty"`
	Layout    string                       `json:"layout,omitempty"`
	Source    string                       `json:"source,omitempty"`
	Columns   map[string]ColumnMappingSpec `json:"columns,omitempty"`
}

// ParseImportTable 解析 .csv / .xlsx 文件为结构化表行，执行 ZIP 炸弹防护、公式单元格拒绝，
// 并原生适配卖家精灵（SellerSprite）单品历史多段 CSV 与批量月度宽表 CSV/XLSX。
func ParseImportTable(fileName string, data []byte, mappingJSON string) (application.ParsedTable, error) {
	if len(data) == 0 {
		return application.ParsedTable{}, domain.InvalidArgument("上传文件为空")
	}
	if len(data) > MaxImportFileBytes {
		return application.ParsedTable{}, domain.ResourceExhausted("FILE_TOO_LARGE", "上传文件超过 10 MiB 上限")
	}
	ext := strings.ToLower(filepath.Ext(fileName))
	if ext != ".csv" && ext != ".xlsx" {
		return application.ParsedTable{}, domain.InvalidArgument("仅支持 .xlsx 和 .csv 文件")
	}

	cfg := ImportMappingConfig{Version: 1, HeaderRow: 1, Layout: "long", Source: "manual_csv"}
	if strings.TrimSpace(mappingJSON) != "" {
		if err := json.Unmarshal([]byte(mappingJSON), &cfg); err != nil {
			return application.ParsedTable{}, domain.FailedPrecondition("UNSUPPORTED_MAPPING", "mapping_json 格式无效")
		}
		if cfg.Version == 0 {
			cfg.Version = 1
		}
		if cfg.Version != 1 {
			return application.ParsedTable{}, domain.FailedPrecondition("UNSUPPORTED_MAPPING", "仅支持 mapping_json version=1")
		}
		if cfg.HeaderRow <= 0 {
			cfg.HeaderRow = 1
		}
		if cfg.Layout == "" {
			cfg.Layout = "long"
		}
		if cfg.Layout != "long" {
			return application.ParsedTable{}, domain.FailedPrecondition("UNSUPPORTED_MAPPING", "当前仅支持 layout=long 标准模板")
		}
	}
	if cfg.Source == "" {
		cfg.Source = "manual_csv"
	}
	if cfg.Source != "manual_csv" && cfg.Source != "sellersprite" {
		return application.ParsedTable{}, domain.InvalidArgument("source 仅允许 manual_csv 或 sellersprite")
	}

	var grid [][]string
	var formulaByRow map[int][]string
	sheetName := cfg.Sheet

	if ext == ".csv" {
		trimmed := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
		r := csv.NewReader(bytes.NewReader(trimmed))
		r.FieldsPerRecord = -1
		r.LazyQuotes = true
		lineNo := 0
		for {
			rec, err := r.Read()
			if err == io.EOF {
				break
			}
			if err != nil {
				return application.ParsedTable{}, domain.InvalidArgument(fmt.Sprintf("CSV 解析失败（第 %d 行）：%v", lineNo+1, err))
			}
			lineNo++
			grid = append(grid, rec)
		}
		sheetName = "CSV"
	} else {
		// XLSX ZIP 炸弹防护：条目数 ≤ 1000，解压总量 ≤ 100MiB
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return application.ParsedTable{}, domain.InvalidArgument("XLSX 文件结构无效")
		}
		if len(zr.File) > MaxXLSXEntries {
			return application.ParsedTable{}, domain.ResourceExhausted("XLSX_TOO_MANY_ENTRIES", "XLSX 条目数超过 1,000 上限")
		}
		var totalUncompressed uint64
		for _, zf := range zr.File {
			totalUncompressed += zf.UncompressedSize64
			if totalUncompressed > MaxXLSXUncompressedBytes {
				return application.ParsedTable{}, domain.ResourceExhausted("XLSX_TOO_LARGE", "XLSX 解压体积超过 100 MiB 上限")
			}
		}

		f, err := excelize.OpenReader(bytes.NewReader(data))
		if err != nil {
			return application.ParsedTable{}, domain.InvalidArgument("无法读取 XLSX 文件")
		}
		defer f.Close()

		sheets := f.GetSheetList()
		if len(sheets) == 0 {
			return application.ParsedTable{}, domain.InvalidArgument("XLSX 不包含任何工作表")
		}
		if sheetName == "" {
			sheetName = sheets[0]
		}
		// 若未显式指定单工作表，检测多工作表卖家精灵导出：
		// 1) 关键词历史趋势多 Sheet（含「站点,月份,关键词,ABA排名,月搜索量,...」工作表）
		// 2) 批量商品月度宽表多 Sheet（月销量/月销售额/子体销量/子体销售额/月均价分 Sheet 存放）
		if cfg.Sheet == "" && len(sheets) > 1 {
			for _, sn := range sheets {
				sRows, err := f.GetRows(sn)
				if err != nil || len(sRows) == 0 {
					continue
				}
				if parsed, ok, perr := tryParseSellerSpriteKeywordMonthly(sn, sRows, cfg); ok {
					return parsed, perr
				}
			}
			var combined [][]string
			wideSheets := 0
			for _, sn := range sheets {
				sRows, err := f.GetRows(sn)
				if err != nil || len(sRows) == 0 {
					continue
				}
				if _, _, _, ok := classifyWideMonthlyHeader(trimRow(sRows[0])); ok {
					wideSheets++
					combined = append(combined, sRows...)
				}
			}
			if wideSheets >= 2 {
				return parseSellerSpriteWideMonthly(strings.Join(sheets, ","), combined, cfg)
			}
		}
		rows, err := f.GetRows(sheetName)
		if err != nil {
			return application.ParsedTable{}, domain.InvalidArgument(fmt.Sprintf("找不到工作表 %q", sheetName))
		}
		grid = rows
		formulaByRow = make(map[int][]string)
		for rIdx, rec := range rows {
			rowNum := rIdx + 1
			for cIdx := range rec {
				cellRef, _ := excelize.CoordinatesToCellName(cIdx+1, rowNum)
				if formula, err := f.GetCellFormula(sheetName, cellRef); err == nil && strings.TrimSpace(formula) != "" {
					formulaByRow[rowNum] = append(formulaByRow[rowNum], fmt.Sprintf("col_%d", cIdx+1))
				}
			}
		}
	}

	if cfg.HeaderRow > len(grid) || len(grid) == 0 {
		return application.ParsedTable{}, domain.InvalidArgument("文件缺少表头行")
	}

	// 优先检测卖家精灵（SellerSprite）原生导出格式：
	// 1) 关键词历史趋势表（含「站点,月份,关键词,ABA排名,月搜索量,月购买量,购买率,...」段）
	// 2) 单品历史销量多段表（站点,最近几月,ASIN,...,月销量,月销售额($),平均单价($) + 日销量/年销量/备注）
	// 3) 批量月度宽表（图片,ASIN,...,2026-11,2026-10,... 多段堆叠：月销量/月销售额/子体销量/子体销售额/均价）
	if parsed, matched, err := tryParseSellerSpriteKeywordMonthly(sheetName, grid, cfg); matched {
		return parsed, err
	}
	if parsed, matched, err := tryParseSellerSpriteMonthly(sheetName, grid, cfg); matched {
		return parsed, err
	}

	headerSlice := grid[cfg.HeaderRow-1]
	headers := make([]string, len(headerSlice))
	for i, h := range headerSlice {
		headers[i] = strings.TrimSpace(h)
	}
	if len(headers) == 0 {
		return application.ParsedTable{}, domain.InvalidArgument("文件缺少表头行")
	}

	var rawRows []application.RawTableRow
	for rIdx := cfg.HeaderRow; rIdx < len(grid); rIdx++ {
		rec := grid[rIdx]
		if isAllBlank(rec) {
			continue
		}
		if isSellerSpriteFooterRow(rec) {
			break
		}
		if len(rawRows) >= MaxImportRows {
			return application.ParsedTable{}, domain.ResourceExhausted("ROW_LIMIT_EXCEEDED", "单文件最多支持 5,000 条记录")
		}
		rowNum := rIdx + 1
		cells := make(map[string]string, len(headers))
		for i, h := range headers {
			if h == "" {
				continue
			}
			if i < len(rec) {
				cells[h] = rec[i]
			}
		}
		rawRows = append(rawRows, application.RawTableRow{
			Sheet:       sheetName,
			RowNumber:   int32(rowNum),
			Cells:       cells,
			FormulaCols: formulaByRow[rowNum],
		})
	}

	allowClear := map[string]bool{}
	colMap := map[string]string{}
	for field, spec := range cfg.Columns {
		if spec.Header != "" {
			colMap[field] = spec.Header
		}
		if spec.AllowClear {
			allowClear[field] = true
		}
	}
	mappingOut, _ := json.Marshal(cfg)

	return application.ParsedTable{
		Sheet:          sheetName,
		Headers:        headers,
		Rows:           rawRows,
		Source:         cfg.Source,
		MappingVersion: cfg.Version,
		MappingJSON:    mappingOut,
		ColumnMap:      colMap,
		AllowClear:     allowClear,
	}, nil
}

var (
	ssWideMonthPlainRe = regexp.MustCompile(`^(\d{4}-\d{2})$`)
	ssWideMonthMoneyRe = regexp.MustCompile(`^(\d{4}-\d{2})\s*\(\s*\$\s*\)$`)
)

// isSellerSpriteFooterRow 判断是否sellerspritefooter明细行。
func isSellerSpriteFooterRow(rec []string) bool {
	if len(rec) == 0 {
		return false
	}
	first := strings.TrimSpace(rec[0])
	return strings.HasPrefix(first, "卖家精灵官网") ||
		strings.HasPrefix(first, "客服电话") ||
		strings.HasPrefix(first, "微信客服") ||
		strings.HasPrefix(first, "备注：") ||
		strings.HasPrefix(first, "选 词 选 品")
}

// isSellerSpriteKeywordMonthlyHeader 判断是否sellersprite关键词月度时序表头。
func isSellerSpriteKeywordMonthlyHeader(headers []string) bool {
	hasMonth := false
	hasKeyword := false
	hasSearchVol := false
	for _, h := range headers {
		switch strings.TrimSpace(h) {
		case "月份":
			hasMonth = true
		case "关键词":
			hasKeyword = true
		case "月搜索量":
			hasSearchVol = true
		}
	}
	return hasMonth && hasKeyword && hasSearchVol
}

// isSellerSpriteKeywordSubSectionHeader 判断是否sellersprite关键词subsection表头。
func isSellerSpriteKeywordSubSectionHeader(rec []string) bool {
	if len(rec) < 3 {
		return false
	}
	c0 := strings.TrimSpace(rec[0])
	c1 := strings.TrimSpace(rec[1])
	if c0 == "关键词" && (c1 == "周" || c1 == "月份") {
		return true
	}
	if c0 == "站点" && c1 == "月份" && len(rec) >= 3 && strings.TrimSpace(rec[2]) == "关键词" {
		return true
	}
	return false
}

// tryParseSellerSpriteKeywordMonthly 识别卖家精灵关键词历史趋势表（支持单 Sheet 或多段拼接 CSV），
// 自动定位「月份 + 关键词 + 月搜索量」段，跳过周趋势、Top3 ASIN 占比段及底部版权备注。
func tryParseSellerSpriteKeywordMonthly(sheetName string, grid [][]string, cfg ImportMappingConfig) (application.ParsedTable, bool, error) {
	headerIdx := -1
	for i, rec := range grid {
		if isSellerSpriteKeywordMonthlyHeader(trimRow(rec)) {
			headerIdx = i
			break
		}
	}
	if headerIdx < 0 {
		return application.ParsedTable{}, false, nil
	}

	headers := trimRow(grid[headerIdx])
	idxMonth, idxKW, idxABA, idxSearch, idxPurchase, idxRate := -1, -1, -1, -1, -1, -1
	for i, h := range headers {
		switch h {
		case "月份":
			idxMonth = i
		case "关键词":
			idxKW = i
		case "ABA排名", "ABA月排名":
			idxABA = i
		case "月搜索量":
			idxSearch = i
		case "月购买量":
			idxPurchase = i
		case "购买率":
			idxRate = i
		}
	}

	canonicalHeaders := []string{"keyword", "stat_month", "search_volume", "purchase_volume", "purchase_rate", "aba_rank"}
	rawRows := make([]application.RawTableRow, 0, len(grid)-headerIdx)

	for rIdx := headerIdx + 1; rIdx < len(grid); rIdx++ {
		rec := grid[rIdx]
		if isAllBlank(rec) {
			continue
		}
		if isSellerSpriteFooterRow(rec) || isSellerSpriteKeywordSubSectionHeader(rec) {
			break
		}
		if len(rawRows) >= MaxImportRows {
			return application.ParsedTable{}, true, domain.ResourceExhausted("ROW_LIMIT_EXCEEDED", "单文件最多支持 5,000 条记录")
		}
		kw := cellAt(rec, idxKW)
		month := cellAt(rec, idxMonth)
		searchVol := cleanIntCell(cellAt(rec, idxSearch))
		purchaseVol := cleanIntCell(cellAt(rec, idxPurchase))
		rate := strings.TrimSpace(cellAt(rec, idxRate))
		if rate == "-" || strings.EqualFold(rate, "n/a") {
			rate = ""
		}
		aba := cleanIntCell(cellAt(rec, idxABA))
		rawRows = append(rawRows, application.RawTableRow{
			Sheet:     sheetName,
			RowNumber: int32(rIdx + 1),
			Cells: map[string]string{
				"keyword":         kw,
				"stat_month":      month,
				"search_volume":   searchVol,
				"purchase_volume": purchaseVol,
				"purchase_rate":   rate,
				"aba_rank":        aba,
			},
		})
	}

	cfg.Source = "sellersprite"
	mappingOut, _ := json.Marshal(cfg)
	return application.ParsedTable{
		Sheet:          sheetName,
		Headers:        canonicalHeaders,
		Rows:           rawRows,
		Source:         "sellersprite",
		MappingVersion: cfg.Version,
		MappingJSON:    mappingOut,
		ColumnMap:      map[string]string{},
		AllowClear:     map[string]bool{},
	}, true, nil
}

// tryParseSellerSpriteMonthly 在基础设施层处理try解析sellersprite月度时序。
func tryParseSellerSpriteMonthly(sheetName string, grid [][]string, cfg ImportMappingConfig) (application.ParsedTable, bool, error) {
	if len(grid) == 0 {
		return application.ParsedTable{}, false, nil
	}
	firstHeader := trimRow(grid[0])

	// 格式 1：卖家精灵单品历史销量多段表
	// 表头示例：站点,最近几月,ASIN,商品,所属类目,月销量,月销售额($),平均单价($)
	if isSellerSpriteSingleProductMonthlyHeader(firstHeader) {
		parsed, err := parseSellerSpriteSingleProductMonthly(sheetName, grid, cfg)
		return parsed, true, err
	}

	// 格式 2：卖家精灵批量历史月度宽表（单段或多段堆叠）
	// 表头示例：图片,ASIN,SKU,URL,所属类目,商品标题,父ASIN,2026-11,2026-10,...
	if _, _, _, ok := classifyWideMonthlyHeader(firstHeader); ok {
		parsed, err := parseSellerSpriteWideMonthly(sheetName, grid, cfg)
		return parsed, true, err
	}

	return application.ParsedTable{}, false, nil
}

// isSellerSpriteSingleProductMonthlyHeader 判断是否sellerspritesingle商品月度时序表头。
func isSellerSpriteSingleProductMonthlyHeader(headers []string) bool {
	hasMonth := false
	hasASIN := false
	hasSales := false
	for _, h := range headers {
		switch strings.ToLower(strings.TrimSpace(h)) {
		case "最近几月":
			hasMonth = true
		case "asin":
			hasASIN = true
		case "月销量":
			hasSales = true
		}
	}
	return hasMonth && hasASIN && hasSales
}

// isSellerSpriteSubSectionHeader 判断是否sellerspritesubsection表头。
func isSellerSpriteSubSectionHeader(rec []string) bool {
	if len(rec) < 3 {
		return false
	}
	c0 := strings.TrimSpace(rec[0])
	c1 := strings.TrimSpace(rec[1])
	c2 := strings.ToUpper(strings.TrimSpace(rec[2]))
	if c0 == "站点" && c2 == "ASIN" && (c1 == "时间" || c1 == "年份" || c1 == "月份" || c1 == "最近几月") {
		return true
	}
	return false
}

// parseSellerSpriteSingleProductMonthly 解析sellerspritesingle商品月度时序。
func parseSellerSpriteSingleProductMonthly(sheetName string, grid [][]string, cfg ImportMappingConfig) (application.ParsedTable, error) {
	headers := trimRow(grid[0])
	idxSite, idxMonth, idxASIN, idxSales, idxRev, idxPrice := -1, -1, -1, -1, -1, -1
	defaultCurrency := ""
	for i, h := range headers {
		lh := strings.ToLower(h)
		switch {
		case h == "站点":
			idxSite = i
		case h == "最近几月":
			idxMonth = i
		case lh == "asin":
			idxASIN = i
		case h == "月销量":
			idxSales = i
		case strings.HasPrefix(h, "月销售额"):
			idxRev = i
			if strings.Contains(h, "$") {
				defaultCurrency = "USD"
			}
		case strings.HasPrefix(h, "平均单价"):
			idxPrice = i
			if strings.Contains(h, "$") {
				defaultCurrency = "USD"
			}
		}
	}

	canonicalHeaders := []string{"asin", "stat_month", "currency", "monthly_sales", "monthly_revenue", "avg_price"}
	rawRows := make([]application.RawTableRow, 0, len(grid))

	for rIdx := 1; rIdx < len(grid); rIdx++ {
		rec := grid[rIdx]
		if isAllBlank(rec) {
			continue
		}
		if isSellerSpriteFooterRow(rec) || isSellerSpriteSubSectionHeader(rec) {
			break
		}
		if len(rawRows) >= MaxImportRows {
			return application.ParsedTable{}, domain.ResourceExhausted("ROW_LIMIT_EXCEEDED", "单文件最多支持 5,000 条记录")
		}
		asin := cellAt(rec, idxASIN)
		month := cellAt(rec, idxMonth)
		sales := cleanIntCell(cellAt(rec, idxSales))
		rev := cleanMoneyCell(cellAt(rec, idxRev), false)
		price, zeroPriceIgnored := cleanMoneyCellWithStatus(cellAt(rec, idxPrice), true)
		cur := currencyFromSite(cellAt(rec, idxSite), defaultCurrency)

		var warnings []string
		if zeroPriceIgnored {
			warnings = []string{application.IssueZeroAvgPriceIgnored}
		}

		rawRows = append(rawRows, application.RawTableRow{
			Sheet:     sheetName,
			RowNumber: int32(rIdx + 1),
			Cells: map[string]string{
				"asin":            asin,
				"stat_month":      month,
				"currency":        cur,
				"monthly_sales":   sales,
				"monthly_revenue": rev,
				"avg_price":       price,
			},
			Warnings: warnings,
		})
	}

	cfg.Source = "sellersprite"
	mappingOut, _ := json.Marshal(cfg)
	return application.ParsedTable{
		Sheet:          sheetName,
		Headers:        canonicalHeaders,
		Rows:           rawRows,
		Source:         "sellersprite",
		MappingVersion: cfg.Version,
		MappingJSON:    mappingOut,
		ColumnMap:      map[string]string{},
		AllowClear:     map[string]bool{},
	}, nil
}

type wideMonthCol struct {
	idx   int
	month string
}

// classifyWideMonthlyHeader 检测是否为宽表月度表头（含 ASIN 列 + ≥2 个 YYYY-MM 或 YYYY-MM($) 月份列）。
func classifyWideMonthlyHeader(headers []string) (asinIdx int, cols []wideMonthCol, isMoney bool, ok bool) {
	asinIdx = -1
	plainCols := []wideMonthCol{}
	moneyCols := []wideMonthCol{}
	for i, h := range headers {
		trimmed := strings.TrimSpace(h)
		if strings.EqualFold(trimmed, "asin") && asinIdx < 0 {
			asinIdx = i
			continue
		}
		if m := ssWideMonthPlainRe.FindStringSubmatch(trimmed); m != nil {
			plainCols = append(plainCols, wideMonthCol{idx: i, month: m[1]})
		} else if m := ssWideMonthMoneyRe.FindStringSubmatch(trimmed); m != nil {
			moneyCols = append(moneyCols, wideMonthCol{idx: i, month: m[1]})
		}
	}
	if asinIdx < 0 {
		return -1, nil, false, false
	}
	if len(plainCols) >= 2 && len(moneyCols) == 0 {
		return asinIdx, plainCols, false, true
	}
	if len(moneyCols) >= 2 && len(plainCols) == 0 {
		return asinIdx, moneyCols, true, true
	}
	return -1, nil, false, false
}

type wideSection struct {
	asinIdx int
	cols    []wideMonthCol
	isMoney bool
	rows    []struct {
		rowNum int
		rec    []string
	}
}

// parseSellerSpriteWideMonthly 解析sellerspritewide月度时序。
func parseSellerSpriteWideMonthly(sheetName string, grid [][]string, cfg ImportMappingConfig) (application.ParsedTable, error) {
	var sections []wideSection
	var cur *wideSection

	for rIdx, rec := range grid {
		if isAllBlank(rec) {
			continue
		}
		if isSellerSpriteFooterRow(rec) {
			break
		}
		trimmed := trimRow(rec)
		if asinIdx, cols, isMoney, ok := classifyWideMonthlyHeader(trimmed); ok {
			sections = append(sections, wideSection{
				asinIdx: asinIdx,
				cols:    cols,
				isMoney: isMoney,
			})
			cur = &sections[len(sections)-1]
			continue
		}
		if cur != nil {
			cur.rows = append(cur.rows, struct {
				rowNum int
				rec    []string
			}{rowNum: rIdx + 1, rec: rec})
		}
	}

	// 统计 plain（销量）与 money（销售额/均价）段数
	var plainSections []wideSection
	var moneySections []wideSection
	for _, sec := range sections {
		if sec.isMoney {
			moneySections = append(moneySections, sec)
		} else {
			plainSections = append(plainSections, sec)
		}
	}

	type mergedKey struct {
		asin  string
		month string
	}
	type mergedCell struct {
		rowNum           int
		sales            string
		rev              string
		price            string
		zeroPriceIgnored bool
	}
	order := make([]mergedKey, 0)
	merged := make(map[mergedKey]*mergedCell)
	ensure := func(asin, month string, rowNum int) *mergedCell {
		k := mergedKey{asin: asin, month: month}
		if c, ok := merged[k]; ok {
			return c
		}
		c := &mergedCell{rowNum: rowNum}
		merged[k] = c
		order = append(order, k)
		return c
	}

	// 1. 销量段：第 1 段为 Listing 月销量，第 2 段为子体月销量（兜底补齐空值）
	for sIdx, sec := range plainSections {
		for _, row := range sec.rows {
			asin := strings.ToUpper(strings.TrimSpace(cellAt(row.rec, sec.asinIdx)))
			if asin == "" {
				continue
			}
			for _, col := range sec.cols {
				val := cleanIntCell(cellAt(row.rec, col.idx))
				if val == "" {
					continue
				}
				c := ensure(asin, col.month, row.rowNum)
				if sIdx == 0 || c.sales == "" {
					c.sales = val
				}
			}
		}
	}

	// 2. 金额段：
	// - 若共 3 段（卖家精灵标准 5 段导出）：第 1 段=Listing月销售额，第 2 段=子体月销售额（兜底），第 3 段=月均价
	// - 若共 2 段：第 1 段=月销售额，第 2 段=月均价
	// - 若共 1 段：第 1 段=月销售额
	moneyCount := len(moneySections)
	for mIdx, sec := range moneySections {
		isPriceBlock := (moneyCount >= 2 && mIdx == moneyCount-1)
		for _, row := range sec.rows {
			asin := strings.ToUpper(strings.TrimSpace(cellAt(row.rec, sec.asinIdx)))
			if asin == "" {
				continue
			}
			for _, col := range sec.cols {
				val, zeroIgnored := cleanMoneyCellWithStatus(cellAt(row.rec, col.idx), isPriceBlock)
				if val == "" && !zeroIgnored {
					continue
				}
				c := ensure(asin, col.month, row.rowNum)
				if isPriceBlock {
					if zeroIgnored {
						c.zeroPriceIgnored = true
					} else {
						c.price = val
					}
				} else if mIdx == 0 || c.rev == "" {
					c.rev = val
				}
			}
		}
	}

	if len(order) > MaxImportRows {
		return application.ParsedTable{}, domain.ResourceExhausted("ROW_LIMIT_EXCEEDED", "单文件展开后最多支持 5,000 条月度记录")
	}

	canonicalHeaders := []string{"asin", "stat_month", "currency", "monthly_sales", "monthly_revenue", "avg_price"}
	rawRows := make([]application.RawTableRow, 0, len(order))
	for i, k := range order {
		c := merged[k]
		if c.sales == "" && c.rev == "" && c.price == "" && !c.zeroPriceIgnored {
			continue
		}
		var warnings []string
		if c.zeroPriceIgnored {
			warnings = []string{application.IssueZeroAvgPriceIgnored}
		}
		rawRows = append(rawRows, application.RawTableRow{
			Sheet:     sheetName,
			RowNumber: int32(i + 1),
			Cells: map[string]string{
				"asin":            k.asin,
				"stat_month":      k.month,
				"currency":        "USD",
				"monthly_sales":   c.sales,
				"monthly_revenue": c.rev,
				"avg_price":       c.price,
			},
			Warnings: warnings,
		})
	}

	cfg.Source = "sellersprite"
	mappingOut, _ := json.Marshal(cfg)
	return application.ParsedTable{
		Sheet:          sheetName,
		Headers:        canonicalHeaders,
		Rows:           rawRows,
		Source:         "sellersprite",
		MappingVersion: cfg.Version,
		MappingJSON:    mappingOut,
		ColumnMap:      map[string]string{},
		AllowClear:     map[string]bool{},
	}, nil
}

// trimRow 裁剪清洗明细行。
func trimRow(rec []string) []string {
	out := make([]string, len(rec))
	for i, s := range rec {
		out[i] = strings.TrimSpace(s)
	}
	return out
}

// cellAt 在基础设施层处理单元格at。
func cellAt(rec []string, idx int) string {
	if idx < 0 || idx >= len(rec) {
		return ""
	}
	return strings.TrimSpace(rec[idx])
}

// currencyFromSite 在基础设施层处理币种从site。
func currencyFromSite(site, fallback string) string {
	switch strings.ToUpper(strings.TrimSpace(site)) {
	case "US", "USA":
		return "USD"
	case "UK", "GB":
		return "GBP"
	case "DE", "FR", "IT", "ES":
		return "EUR"
	case "JP":
		return "JPY"
	case "CA":
		return "CAD"
	default:
		if fallback != "" {
			return fallback
		}
		return "USD"
	}
}

// cleanIntCell 清理规范化整数单元格。
func cleanIntCell(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" || v == "-" || strings.EqualFold(v, "n/a") || strings.EqualFold(v, "null") {
		return ""
	}
	v = strings.ReplaceAll(v, ",", "")
	return v
}

// cleanMoneyCell 清理金额字符串（去 $ 和千分位逗号），若小数位超过 2 位则用精确有理数四舍五入到 2 位。
// ignoreZero 为 true 时（如平均单价为 0），视为无数据返回空串。
func cleanMoneyCell(raw string, ignoreZero bool) string {
	val, _ := cleanMoneyCellWithStatus(raw, ignoreZero)
	return val
}

// cleanMoneyCellWithStatus 清理金额字符串，并在 ignoreZero 触发时返回 zeroIgnored=true 供上层记录非阻断告警。
func cleanMoneyCellWithStatus(raw string, ignoreZero bool) (string, bool) {
	v := strings.TrimSpace(raw)
	if v == "" || v == "-" || strings.EqualFold(v, "n/a") || strings.EqualFold(v, "null") {
		return "", false
	}
	v = strings.TrimPrefix(v, "$")
	v = strings.ReplaceAll(v, ",", "")
	v = strings.TrimSpace(v)
	if v == "" {
		return "", false
	}
	r, ok := new(big.Rat).SetString(v)
	if !ok {
		return v, false
	}
	if r.Sign() < 0 {
		return r.FloatString(2), false
	}
	formatted := r.FloatString(2)
	if ignoreZero && (r.Sign() == 0 || formatted == "0.00") {
		return "", true
	}
	return formatted, false
}

// isAllBlank 判断是否全部blank。
func isAllBlank(rec []string) bool {
	for _, s := range rec {
		if strings.TrimSpace(s) != "" {
			return false
		}
	}
	return true
}
