package spreadsheet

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
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"

	"seller-ops/backend/internal/domain/selection/screening"
	"seller-ops/backend/internal/screening/data"
)

// NormalizationConfig 定义外部表格列别名、简化映射与材质归一化配置。
type NormalizationConfig struct {
	Aliases   map[string][]string `json:"ALIASES"`
	Simple    map[string]string   `json:"SIMPLE"`
	Materials [][2]string         `json:"MATERIALS"`
}

var normalConfig NormalizationConfig

// init 加载包级静态字段映射与归一化规则。
func init() {
	if err := json.Unmarshal(data.Normalization, &normalConfig); err != nil {
		panic(err)
	}
}

// Config 返回只读的静态归一化配置（供上游校验自定义列映射）。
func Config() NormalizationConfig {
	return normalConfig
}

const (
	// MaxUploadBytes 限制单个上传表格或压缩包的最大体积（30 MiB）。
	MaxUploadBytes = 30 * 1024 * 1024
	maxExpanded    = 250 * 1024 * 1024
)

var nonNegativeIntPattern = regexp.MustCompile(`^[0-9]{1,12}$`)

// SourceRow 表示从外部 CSV/XLSX/ZIP 解析并归一化后的单行记录。
type SourceRow struct {
	Member, Sheet   string
	Number          int
	Raw, Normalized domain.Object
	Errors          []string
}

// NormalizeRow 将原始表格行按字段别名和口径规则归一化为初筛标准结构。
func NormalizeRow(raw domain.Object, mapping domain.Object) (domain.Object, []string) {
	cfg := normalConfig
	out := domain.Object{}
	errs := []string{}
	var salesBound, revenueBound bool
	for field, aliases := range cfg.Aliases {
		var value any
		if mapped := domain.Str(mapping[field]); mapped != "" {
			value = raw[mapped]
		} else {
			value = raw[field]
			if value == nil || domain.Str(value) == "" {
				for _, alias := range aliases {
					if v := raw[alias]; v != nil && domain.Str(v) != "" {
						value = v
						break
					}
				}
			}
		}
		if value == nil || domain.Str(value) == "" {
			out[field] = nil
			continue
		}
		text := strings.TrimSpace(domain.Str(value))
		if (field == "monthly_sales" || field == "monthly_revenue") && strings.HasSuffix(text, "+") {
			if field == "monthly_sales" {
				salesBound = true
			} else {
				revenueBound = true
			}
			text = strings.TrimSpace(strings.TrimSuffix(text, "+"))
		}
		if field == "child_monthly_sales" || field == "parent_monthly_sales" || field == "child_monthly_revenue" {
			if text == "-" || text == "—" || strings.EqualFold(text, "N/A") {
				out[field] = nil
				continue
			}
			if strings.HasSuffix(text, "+") {
				if field == "child_monthly_revenue" {
					out["child_revenue_is_lower_bound"] = true
				} else if field == "child_monthly_sales" {
					out["child_sales_is_lower_bound"] = true
				}
			}
			text = strings.TrimSpace(strings.TrimSuffix(text, "+"))
		}
		out[field] = text
		switch field {
		case "price_usd", "monthly_revenue", "parent_monthly_revenue", "child_monthly_revenue", "rating", "weight_g", "package_weight_g", "package_length_cm", "package_width_cm", "package_height_cm", "carton_weight_g", "carton_length_cm", "carton_width_cm", "carton_height_cm":
			text = strings.ReplaceAll(strings.ReplaceAll(text, ",", ""), "$", "")
			if !domain.DecimalPattern.MatchString(text) {
				errs = append(errs, field+" 数值无效")
			} else {
				out[field] = text
				if field == "rating" && ratCompare(text, "5") > 0 {
					errs = append(errs, "评分超出范围")
				}
			}
		case "monthly_sales", "review_count", "bsr_rank", "units_per_pack", "carton_units", "parent_monthly_sales", "child_monthly_sales", "variant_count":
			text = strings.ReplaceAll(text, ",", "")
			n, e := parseNonnegativeInt(text)
			if e != nil {
				errs = append(errs, field+" 必须为非负整数")
			} else if (field == "units_per_pack" || field == "carton_units") && (n < 1 || n > 2147483647) {
				errs = append(errs, field+" 必须为正整数")
			} else {
				out[field] = n
			}
		}
	}
	hasChildSource := out["child_monthly_sales"] != nil
	out["source_monthly_sales"] = out["monthly_sales"]
	out["source_monthly_revenue"] = out["monthly_revenue"]
	out["asin"] = strings.ToUpper(domain.Str(out["asin"]))
	out["parent_asin"] = strings.ToUpper(domain.Str(out["parent_asin"]))
	role := strings.ToLower(domain.Str(out["listing_role"]))
	if role == "父体" || role == "parent" {
		role = "parent"
	} else if role == "" || role == "子体" || role == "child" {
		role = "child"
	} else {
		errs = append(errs, "未知父子体类型")
	}
	out["listing_role"] = role
	out["sales_scope_explicit"] = domain.Str(out["sales_scope"]) != ""
	scope := strings.ToLower(domain.Str(out["sales_scope"]))
	switch scope {
	case "子体", "子体销量", "child":
		scope = "child"
	case "父体", "父体销量", "父体汇总", "parent":
		scope = "parent"
	case "", "未知", "unknown":
		scope = "unknown"
	default:
		errs = append(errs, "未知销量口径")
	}
	if scope != "child" && (salesBound || revenueBound) {
		errs = append(errs, "通用销量或销售额带 + 时，请明确指定子体口径")
	}
	// 保留通用列的原始口径。后续有子体专用列时，展示口径会切到子体。
	out["source_sales_scope"] = scope
	out["sales_scope"] = scope
	if !domain.ASINPattern.MatchString(domain.Str(out["asin"])) {
		errs = append(errs, "ASIN必须为10位字母数字")
	}
	parent := domain.Str(out["parent_asin"])
	if role == "parent" {
		if parent != "" && parent != domain.Str(out["asin"]) {
			errs = append(errs, "父体行的父ASIN必须等于自身")
		}
		parent = domain.Str(out["asin"])
		out["parent_asin"] = parent
		if scope == "child" && out["sales_scope_explicit"] == true {
			errs = append(errs, "父体行不能是子体销量")
		}
		out["sales_scope"] = "parent"
		out["sales_scope_explicit"] = true
	}
	// 独立商品（没有子体）允许父ASIN等于自身，形成单成员家族。
	if parent != "" && !domain.ASINPattern.MatchString(parent) {
		errs = append(errs, "父ASIN无效")
	}
	if role != "parent" && domain.Str(out["title"]) == "" {
		errs = append(errs, "缺少商品标题")
	}
	// 明确声明为子体的通用列只补子体缺项，不反推父体数据。
	if scope == "child" {
		if !hasChildSource {
			out["child_monthly_sales"] = out["source_monthly_sales"]
			out["child_sales_is_lower_bound"] = salesBound
		}
		if out["child_monthly_revenue"] == nil {
			out["child_monthly_revenue"] = out["source_monthly_revenue"]
			out["child_revenue_is_lower_bound"] = revenueBound
		}
	}
	// 单变体估算只标识展示依据，保留独立上报的子体销售额。
	if role != "parent" && scope != "child" && !hasChildSource && parent == domain.Str(out["asin"]) &&
		domain.Integer(out["variant_count"]) == 1 && (out["monthly_sales"] != nil || out["parent_monthly_sales"] != nil) {
		out["sales_basis"] = "single_variant_self_parent"
	}
	if out["child_monthly_sales"] != nil || out["child_monthly_revenue"] != nil {
		if scope == "parent" {
			errs = append(errs, "子体专用字段与父体口径冲突")
		}
		out["monthly_sales"] = out["child_monthly_sales"]
		out["monthly_revenue"] = out["child_monthly_revenue"]
		out["sales_scope"] = "child"
		out["sales_scope_explicit"] = true
	}
	if (out["parent_monthly_sales"] != nil || out["parent_monthly_revenue"] != nil || out["sales_scope"] == "parent") && parent == "" {
		errs = append(errs, "父体销量必须提供父ASIN")
	}
	if len([]rune(domain.Str(out["title"]))) > 2000 {
		errs = append(errs, "商品标题超过2000字")
	}
	if domain.Str(out["image_url"]) != "" && !strings.HasPrefix(domain.Str(out["image_url"]), "https://") {
		out["image_url"] = nil
	}
	out["sales_quantity_kind"] = "missing"
	if out["sales_basis"] == "single_variant_self_parent" {
		out["sales_quantity_kind"] = "single_variant_estimate"
	} else if out["sales_scope"] == "child" && out["monthly_sales"] != nil {
		out["sales_quantity_kind"] = "reported"
		// 卖家精灵的 子体销量列本身表示购买量下限，其余列按自身的 + 判断。
		if (hasChildSource && domain.Str(raw["子体销量"]) != "") || out["child_sales_is_lower_bound"] == true {
			out["sales_quantity_kind"] = "lower_bound"
		}
	}
	out["child_sales_raw"] = raw["子体销量"]
	if out["child_sales_raw"] == nil {
		out["child_sales_raw"] = raw["子体月销量"]
	}
	normalizeImportedColumns(out)
	out["specs"] = domain.Object{"详细参数": domain.Str(raw["详细参数"])}
	return out, errs
}

// ParseSourceReport 解析外部 CSV/XLSX/ZIP 文件并汇报跳过的说明工作表。
func ParseSourceReport(content []byte, name string, mapping domain.Object, emit func(SourceRow) error, skipped func(domain.Object)) error {
	if len(content) > MaxUploadBytes {
		return fmt.Errorf("文件超过30MB")
	}
	expanded := uint64(0)
	count := 0
	files := 0
	var parse func([]byte, string) error
	parse = func(fileBytes []byte, member string) error {
		ext := strings.ToLower(filepath.Ext(member))
		files++
		if files > 100 {
			return fmt.Errorf("ZIP最多100个文件")
		}
		send := func(sheet string, headers, values []string, row int) error {
			if len(values) == 0 {
				return nil
			}
			raw := domain.Object{}
			nonempty := false
			for i, header := range headers {
				if i < len(values) {
					raw[header] = values[i]
					nonempty = nonempty || strings.TrimSpace(values[i]) != ""
				}
			}
			if !nonempty {
				return nil
			}
			count++
			if count > 100000 {
				return fmt.Errorf("每批最多10万行")
			}
			normalized, errs := NormalizeRow(raw, mapping)
			return emit(SourceRow{Member: member, Sheet: sheet, Number: row, Raw: raw, Normalized: normalized, Errors: errs})
		}
		switch ext {
		case ".csv":
			reader := io.Reader(bytes.NewReader(fileBytes))
			if !utf8.Valid(fileBytes) {
				reader = transform.NewReader(reader, simplifiedchinese.GB18030.NewDecoder())
			}
			csvReader := csv.NewReader(reader)
			csvReader.FieldsPerRecord = -1
			headers, e := csvReader.Read()
			if e != nil {
				return e
			}
			if len(headers) > 1000 {
				return fmt.Errorf("表头列数超过1000")
			}
			headers[0] = strings.TrimPrefix(headers[0], "\ufeff")
			for row := 2; ; row++ {
				values, e := csvReader.Read()
				if e == io.EOF {
					break
				}
				if e != nil {
					return e
				}
				if e = send("", headers, values, row); e != nil {
					return e
				}
			}
		case ".xlsx":
			z, e := zip.NewReader(bytes.NewReader(fileBytes), int64(len(fileBytes)))
			if e != nil {
				return e
			}
			for _, f := range z.File {
				expanded += f.UncompressedSize64
				if expanded > maxExpanded {
					return fmt.Errorf("展开体积超过250MB")
				}
			}
			book, e := excelize.OpenReader(bytes.NewReader(fileBytes), excelize.Options{UnzipSizeLimit: maxExpanded, UnzipXMLSizeLimit: 16 * 1024 * 1024})
			if e != nil {
				return e
			}
			defer book.Close()
			for _, sheet := range book.GetSheetList() {
				rows, e := book.Rows(sheet)
				if e != nil {
					return e
				}
				var headers []string
				row := 0
				for rows.Next() {
					row++
					values, e := rows.Columns()
					if e != nil {
						rows.Close()
						return e
					}
					if headers == nil {
						headers = values
						if ExplanatorySheet(sheet, headers, mapping) {
							if skipped != nil {
								skipped(domain.Object{"member_path": member, "sheet_name": sheet, "reason": "说明页，无 ASIN 字段，不作为商品导入"})
							}
							rows.Close()
							break
						}
						continue
					}
					if e = send(sheet, headers, values, row); e != nil {
						rows.Close()
						return e
					}
				}
				e = rows.Error()
				rows.Close()
				if e != nil {
					return e
				}
			}
		default:
			return fmt.Errorf("不支持的文件类型")
		}
		return nil
	}
	if strings.EqualFold(filepath.Ext(name), ".zip") {
		archive, e := zip.NewReader(bytes.NewReader(content), int64(len(content)))
		if e != nil {
			return e
		}
		if len(archive.File) > 200 {
			return fmt.Errorf("ZIP条目过多")
		}
		for _, f := range archive.File {
			if f.FileInfo().IsDir() {
				continue
			}
			memberName := strings.ReplaceAll(f.Name, "\\", "/")
			if strings.HasPrefix(memberName, "/") || strings.Contains(memberName, ":") || strings.Contains("/"+memberName+"/", "/../") || f.Flags&1 != 0 {
				return fmt.Errorf("ZIP路径或加密文件不支持")
			}
			ext := strings.ToLower(filepath.Ext(memberName))
			if ext == ".zip" {
				return fmt.Errorf("禁止嵌套ZIP")
			}
			if ext != ".xlsx" && ext != ".csv" {
				return fmt.Errorf("ZIP含不支持文件: %s", filepath.Base(memberName))
			}
			expanded += f.UncompressedSize64
			if expanded > maxExpanded {
				return fmt.Errorf("ZIP展开体积超过250MB")
			}
			reader, e := f.Open()
			if e != nil {
				return e
			}
			memberBytes, e := io.ReadAll(io.LimitReader(reader, maxExpanded+1))
			reader.Close()
			if e != nil {
				return e
			}
			if len(memberBytes) > maxExpanded {
				return fmt.Errorf("ZIP子文件过大")
			}
			if e = parse(memberBytes, memberName); e != nil {
				count++
				if count > 100000 {
					return e
				}
				if emitErr := emit(SourceRow{Member: memberName, Number: 1, Raw: domain.Object{}, Errors: []string{e.Error()}}); emitErr != nil {
					return emitErr
				}
			}
		}
		return nil
	}
	return parse(content, name)
}

// ExplanatorySheet 判断工作表是否为不含 ASIN 字段的说明性附表。
func ExplanatorySheet(name string, headers []string, mapping domain.Object) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "notes", "说明", "说明页", "使用说明":
	default:
		return false
	}
	for _, header := range headers {
		header = strings.TrimSpace(strings.TrimPrefix(header, "\ufeff"))
		if strings.EqualFold(header, "asin") || header == domain.Str(mapping["asin"]) {
			return false
		}
		for _, alias := range normalConfig.Aliases["asin"] {
			if strings.EqualFold(header, alias) {
				return false
			}
		}
	}
	return true
}

// parseNonnegativeInt 解析非负整数文本。
func parseNonnegativeInt(s string) (int64, error) {
	var n int64
	if !nonNegativeIntPattern.MatchString(s) {
		return 0, fmt.Errorf("invalid integer")
	}
	_, e := fmt.Sscan(s, &n)
	return n, e
}

// ratCompare 使用高精度有理数比较两个十进制数值文本。
func ratCompare(a, b string) int {
	x, okA := new(big.Rat).SetString(strings.TrimSpace(a))
	y, okB := new(big.Rat).SetString(strings.TrimSpace(b))
	if !okA || !okB {
		return 0
	}
	return x.Cmp(y)
}
