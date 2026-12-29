package application

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"seller-ops/backend/internal/domain/amazon"
	"seller-ops/backend/internal/domain/selection/research"
)

const sellerSpriteLaunchSource = "sellersprite_lookup"

const (
	ImportKindProductProfile = "product_profile"
	ImportKindProductMonthly = "product_monthly"
	ImportKindKeywordMonthly = "keyword_monthly"
	ClearSentinel            = "__NULL__"
	IssueEmptyMetricRow      = "EMPTY_METRIC_ROW"
	IssueZeroAvgPriceIgnored = "ZERO_AVG_PRICE_IGNORED"
	IssueZeroPriceIgnored    = "ZERO_PRICE_IGNORED"
)

type RawTableRow struct {
	Sheet       string
	RowNumber   int32
	Cells       map[string]string
	FormulaCols []string
	Warnings    []string
}

type ParsedTable struct {
	Sheet          string
	Headers        []string
	Rows           []RawTableRow
	Source         string
	MappingVersion int32
	MappingJSON    []byte
	ColumnMap      map[string]string
	AllowClear     map[string]bool
}

type PreviewImportInput struct {
	Marketplace string
	Kind        string
	FileName    string
	FileSHA256  string
	Table       ParsedTable
}

// generatePreviewToken 执行应用用例：generate预览令牌。
func generatePreviewToken() (plain string, hashHex string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	plain = hex.EncodeToString(buf)
	sum := sha256.Sum256([]byte(plain))
	return plain, hex.EncodeToString(sum[:]), nil
}

// hashToken 执行应用用例：哈希值令牌。
func hashToken(plain string) string {
	sum := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(sum[:])
}

// cellValue 执行应用用例：单元格值。
func cellValue(row RawTableRow, colMap map[string]string, field string) (raw string, present bool) {
	header := field
	if mapped, ok := colMap[field]; ok && mapped != "" {
		header = mapped
	}
	v, ok := row.Cells[header]
	if !ok {
		return "", false
	}
	return strings.TrimSpace(v), true
}

// isBlankOrNA 判断是否blank或na。
func isBlankOrNA(s string) bool {
	u := strings.ToUpper(strings.TrimSpace(s))
	return u == "" || u == "--" || u == "N/A" || u == "NA" || u == "-"
}

// appendUniqueIssue 向问题列表追加去重后的告警或错误码。
func appendUniqueIssue(issues *[]string, issue string) {
	if issue == "" {
		return
	}
	for _, existing := range *issues {
		if existing == issue {
			return
		}
	}
	*issues = append(*issues, issue)
}

// hasIssue 判断问题列表中是否包含指定代码。
func hasIssue(issues []string, target string) bool {
	for _, existing := range issues {
		if existing == target {
			return true
		}
	}
	return false
}

// isSkippableEmptyMetricRow 判断预览行是否仅因空指标（EMPTY_METRIC_ROW）报错而允许人工确认跳过。
func isSkippableEmptyMetricRow(action string, issues []string) bool {
	if action != "error" || !hasIssue(issues, IssueEmptyMetricRow) {
		return false
	}
	for _, issue := range issues {
		if issue != IssueEmptyMetricRow && issue != IssueZeroAvgPriceIgnored && issue != IssueZeroPriceIgnored {
			return false
		}
	}
	return true
}

// isNoWriteRow 判断预览行在提交时是否无需写入数据库。
func isNoWriteRow(action string) bool {
	return action == "noop" || action == "skipped"
}

type errorRowDiagnostic struct {
	Verdict           string            `json:"verdict"`
	PresentMetricCols int               `json:"present_metric_cols"`
	MetricRawValues   map[string]string `json:"metric_raw_values,omitempty"`
	UnmappedNonEmpty  map[string]string `json:"unmapped_non_empty,omitempty"`
}

// truncateCellForDiagnostic 截断超长单元格内容以便写入错误诊断信息。
func truncateCellForDiagnostic(s string, maxRunes int) string {
	trimmed := strings.TrimSpace(s)
	runes := []rune(trimmed)
	if len(runes) <= maxRunes {
		return trimmed
	}
	return string(runes[:maxRunes]) + "…"
}

// knownHeadersForKind 返回指定导入类型识别的主键列与指标列清单。
func knownHeadersForKind(kind string) (keyFields []string, metricFields []string) {
	switch kind {
	case ImportKindProductProfile:
		return []string{"asin", "currency", "source_as_of"},
			[]string{"title", "parent_asin", "image_url", "seller_region", "seller_name", "price", "price_as_of", "fulfillment", "launch_date", "sellersprite_available_date", "rating", "review_count"}
	case ImportKindProductMonthly:
		return []string{"asin", "stat_month", "currency", "source_as_of"},
			[]string{"monthly_sales", "monthly_revenue", "avg_price", "child_sales", "child_sales_is_lower_bound", "child_revenue", "child_revenue_is_lower_bound", "bsr_rank", "bsr_category"}
	case ImportKindKeywordMonthly:
		return []string{"keyword", "stat_month", "source_as_of"},
			[]string{"search_volume", "purchase_volume", "purchase_rate", "aba_rank"}
	default:
		return nil, nil
	}
}

// resolveMappedHeader 根据列映射解析标准字段对应的原始表头名。
func resolveMappedHeader(colMap map[string]string, field string) string {
	if mapped, ok := colMap[field]; ok && mapped != "" {
		return mapped
	}
	return field
}

// buildErrorRowDiagnostic 构建错误行的指标原始值与未映射非空列诊断信息。
func buildErrorRowDiagnostic(kind string, rawCells map[string]string, colMap map[string]string) (map[string]string, errorRowDiagnostic) {
	keyFields, metricFields := knownHeadersForKind(kind)
	recognizedHeaders := make(map[string]bool, len(keyFields)+len(metricFields))
	for _, f := range keyFields {
		recognizedHeaders[resolveMappedHeader(colMap, f)] = true
	}

	metricRaw := make(map[string]string)
	presentMetricCols := 0
	for _, f := range metricFields {
		h := resolveMappedHeader(colMap, f)
		recognizedHeaders[h] = true
		if val, ok := rawCells[h]; ok {
			presentMetricCols++
			metricRaw[f] = truncateCellForDiagnostic(val, 120)
		}
	}

	unmappedNonEmpty := make(map[string]string)
	sanitizedRaw := make(map[string]string, len(rawCells))
	for k, v := range rawCells {
		if len(sanitizedRaw) < 40 {
			sanitizedRaw[k] = truncateCellForDiagnostic(v, 200)
		}
		if !recognizedHeaders[k] && !isBlankOrNA(v) {
			unmappedNonEmpty[k] = truncateCellForDiagnostic(v, 120)
		}
	}

	verdict := "confirmed_empty"
	if presentMetricCols == 0 {
		verdict = "no_metric_columns"
	} else if len(unmappedNonEmpty) > 0 {
		verdict = "unmapped_non_empty"
	}

	return sanitizedRaw, errorRowDiagnostic{
		Verdict:           verdict,
		PresentMetricCols: presentMetricCols,
		MetricRawValues:   metricRaw,
		UnmappedNonEmpty:  unmappedNonEmpty,
	}
}

// PreviewImport 校验解析后的表行、对比现有事实生成预览差异并持久化批次和明细。
func (s *Service) PreviewImport(ctx context.Context, actor Actor, in PreviewImportInput) (*ImportPreviewResult, error) {
	if err := requireWriteAccess(actor); err != nil {
		return nil, err
	}
	spec, err := domain.NormalizeMarketplace(in.Marketplace)
	if err != nil {
		return nil, err
	}
	if in.Kind != ImportKindProductProfile && in.Kind != ImportKindProductMonthly && in.Kind != ImportKindKeywordMonthly {
		return nil, domain.InvalidArgument("不支持的导入类型", domain.FieldViolation{Field: "kind", Description: "仅允许 product_profile/product_monthly/keyword_monthly"})
	}

	now := s.clock.Now().UTC()
	curMonth, _ := domain.CurrentMarketplaceMonth(now, spec.Location)
	tokenPlain, tokenHash, err := generatePreviewToken()
	if err != nil {
		return nil, domain.Internal("生成预览令牌失败", err)
	}

	// 规范化每一行并做同文件去重/矛盾检测
	type candidateRow struct {
		snapshot   json.RawMessage
		kind       string
		rowNumber  int32
		entityKey  string
		asin       string
		kwDisplay  string
		kwNorm     string
		statMonth  string
		sourceAsOf *time.Time
		fields     map[string]any // key -> normalized value or nil (explicit clear)
		cleared    map[string]bool
		rawCells   map[string]string
		issues     []string
		canonical  string
		isError    bool
		fillLaunch bool
	}

	candidates := make([]candidateRow, 0, len(in.Table.Rows))
	minMonth, maxMonth := "", ""
	for _, r := range in.Table.Rows {
		c := candidateRow{
			kind:      in.Kind,
			rowNumber: r.RowNumber,
			fields:    map[string]any{},
			cleared:   map[string]bool{},
			rawCells:  r.Cells,
			issues:    []string{},
		}
		for _, w := range r.Warnings {
			appendUniqueIssue(&c.issues, w)
		}
		if len(r.FormulaCols) > 0 {
			c.issues = append(c.issues, "FORMULA_CELL_FORBIDDEN:"+strings.Join(r.FormulaCols, ","))
			c.isError = true
		}

		// 公共 source_as_of
		if rawAsOf, ok := cellValue(r, in.Table.ColumnMap, "source_as_of"); ok && !isBlankOrNA(rawAsOf) {
			if t, err := time.Parse(time.RFC3339, rawAsOf); err == nil {
				u := t.UTC()
				c.sourceAsOf = &u
			} else {
				c.issues = append(c.issues, "INVALID_SOURCE_AS_OF")
				c.isError = true
			}
		}

		// A SellerSprite product file has a profile row per ASIN alongside its monthly rows.
		// Only the explicit marker selects the profile parser. A blank month alone is invalid.
		if marker, _ := cellValue(r, in.Table.ColumnMap, "sellersprite_profile"); in.Kind == ImportKindProductMonthly && marker != "" {
			month, _ := cellValue(r, in.Table.ColumnMap, "stat_month")
			if marker != "1" || month != "" || in.Table.Source != "sellersprite" || spec.Code != "US" {
				c.issues = append(c.issues, "INVALID_SELLERSPRITE_PROFILE")
				c.isError = true
			}
			c.kind = ImportKindProductProfile
		}
		switch c.kind {
		case ImportKindProductProfile:
			rawASIN, _ := cellValue(r, in.Table.ColumnMap, "asin")
			asin, err := domain.NormalizeASIN(rawASIN)
			if err != nil {
				c.issues = append(c.issues, "INVALID_ASIN")
				c.isError = true
			} else {
				c.asin = asin
				c.entityKey = asin
			}
			rawCur, _ := cellValue(r, in.Table.ColumnMap, "currency")
			if strings.ToUpper(strings.TrimSpace(rawCur)) != spec.Currency {
				c.issues = append(c.issues, "CURRENCY_MISMATCH")
				c.isError = true
			}
			parseOptionalField := func(field string, parser func(string) (any, error)) {
				val, present := cellValue(r, in.Table.ColumnMap, field)
				if !present || isBlankOrNA(val) {
					return
				}
				if val == ClearSentinel {
					if !in.Table.AllowClear[field] {
						c.issues = append(c.issues, "CLEAR_NOT_ALLOWED:"+field)
						c.isError = true
						return
					}
					c.fields[field] = nil
					c.cleared[field] = true
					return
				}
				parsed, err := parser(val)
				if err != nil {
					c.issues = append(c.issues, "INVALID_"+strings.ToUpper(field))
					c.isError = true
					return
				}
				c.fields[field] = parsed
			}
			parseOptionalField("title", func(s string) (any, error) {
				if len(s) > 1024 {
					return nil, domain.InvalidArgument("title too long")
				}
				return s, nil
			})
			zeroProfilePriceIgnored := hasIssue(c.issues, IssueZeroPriceIgnored)
			parseOptionalField("parent_asin", func(s string) (any, error) { return domain.NormalizeASIN(s) })
			parseOptionalField("image_url", func(s string) (any, error) {
				u := strings.TrimSpace(s)
				if len(u) > 2048 || !strings.HasPrefix(u, "https://") {
					return nil, domain.InvalidArgument("invalid image_url")
				}
				return u, nil
			})
			parseOptionalField("seller_region", func(s string) (any, error) {
				norm, ok := amazon.NormalizeSellerRegion(s)
				if !ok {
					return nil, domain.InvalidArgument("invalid seller_region")
				}
				return norm, nil
			})
			parseOptionalField("seller_name", func(s string) (any, error) {
				name := strings.TrimSpace(s)
				if len(name) > 255 {
					return nil, domain.InvalidArgument("seller_name too long")
				}
				return name, nil
			})
			parseOptionalField("price", func(s string) (any, error) { return domain.ParseMinorAmount(s, 2) })
			if in.Table.Source == "sellersprite" {
				if v, ok := c.fields["price"].(int64); ok && v == 0 {
					delete(c.fields, "price")
					zeroProfilePriceIgnored = true
					appendUniqueIssue(&c.issues, IssueZeroPriceIgnored)
				}
			}
			parseOptionalField("price_as_of", func(s string) (any, error) {
				t, err := time.Parse(time.RFC3339, s)
				if err != nil {
					return nil, err
				}
				return t.UTC().Format(time.RFC3339Nano), nil
			})
			parseOptionalField("fulfillment", func(s string) (any, error) {
				f, err := domain.NormalizeFulfillment(s)
				return string(f), err
			})
			parseOptionalField("launch_date", func(s string) (any, error) {
				t, err := time.Parse("2006-01-02", s)
				if err != nil {
					return nil, err
				}
				return t.Format("2006-01-02"), nil
			})
			parseOptionalField("rating", func(s string) (any, error) { return domain.ParseRatingHundredths(s) })
			parseOptionalField("review_count", func(s string) (any, error) { return domain.ParseNonNegativeInt(s) })
			// Keep this extension-only, fill-only column separate from manual launch_date corrections.
			if raw, ok := cellValue(r, in.Table.ColumnMap, "sellersprite_available_date"); ok && (raw != "" || in.Kind == ImportKindProductProfile) {
				date, parseErr := time.Parse("2006-01-02", raw)
				if parseErr != nil || date.Year() < 1995 || date.After(now.Add(8*time.Hour)) || (in.Kind == ImportKindProductProfile && len(c.fields) != 0) || spec.Code != "US" {
					c.issues = append(c.issues, "INVALID_SELLERSPRITE_AVAILABLE_DATE")
					c.isError = true
				} else {
					c.fillLaunch = true
					c.fields["launch_date"] = raw
				}
			}
			if in.Kind == ImportKindProductMonthly && (!c.fillLaunch && c.fields["launch_date"] != nil || len(c.cleared) > 0) {
				c.issues = append(c.issues, "INVALID_SELLERSPRITE_PROFILE")
				c.isError = true
			}
			if in.Kind == ImportKindProductMonthly {
				if raw, _ := cellValue(r, in.Table.ColumnMap, "sellersprite_snapshot"); raw != "" {
					if validSellerSpriteSnapshot(raw, c.asin) && addTrafficFields(json.RawMessage(raw), c.asin, c.fields) {
						c.snapshot = json.RawMessage(raw)
					} else {
						c.isError = true
						c.issues = append(c.issues, "INVALID_SELLERSPRITE_SNAPSHOT")
					}
				}
			}
			if !c.isError && len(c.fields) == 0 && !zeroProfilePriceIgnored && c.snapshot == nil {
				c.issues = append(c.issues, "EMPTY_PROFILE_ROW")
				c.isError = true
			}

		case ImportKindProductMonthly:
			rawASIN, _ := cellValue(r, in.Table.ColumnMap, "asin")
			asin, err := domain.NormalizeASIN(rawASIN)
			if err != nil {
				c.issues = append(c.issues, "INVALID_ASIN")
				c.isError = true
			} else {
				c.asin = asin
			}
			rawMonth, _ := cellValue(r, in.Table.ColumnMap, "stat_month")
			mDate, mStr, err := domain.ParseStatMonth(rawMonth)
			if err != nil {
				c.issues = append(c.issues, "INVALID_STAT_MONTH")
				c.isError = true
			} else if mDate.After(curMonth) {
				c.issues = append(c.issues, "FUTURE_STAT_MONTH")
				c.isError = true
			} else {
				c.statMonth = mStr
				if minMonth == "" || mStr < minMonth {
					minMonth = mStr
				}
				if maxMonth == "" || mStr > maxMonth {
					maxMonth = mStr
				}
			}
			if c.asin != "" && c.statMonth != "" {
				c.entityKey = c.asin + "|" + c.statMonth
			}
			rawCur, _ := cellValue(r, in.Table.ColumnMap, "currency")
			if strings.ToUpper(strings.TrimSpace(rawCur)) != spec.Currency {
				c.issues = append(c.issues, "CURRENCY_MISMATCH")
				c.isError = true
			}
			parseMetric := func(field string, parser func(string) (any, error)) {
				val, present := cellValue(r, in.Table.ColumnMap, field)
				if !present || isBlankOrNA(val) {
					return
				}
				if val == ClearSentinel {
					if !in.Table.AllowClear[field] {
						c.issues = append(c.issues, "CLEAR_NOT_ALLOWED:"+field)
						c.isError = true
						return
					}
					c.fields[field] = nil
					c.cleared[field] = true
					return
				}
				parsed, err := parser(val)
				if err != nil {
					c.issues = append(c.issues, "INVALID_"+strings.ToUpper(field))
					c.isError = true
					return
				}
				c.fields[field] = parsed
			}
			parseBoolFlag := func(field string) {
				val, present := cellValue(r, in.Table.ColumnMap, field)
				if !present || isBlankOrNA(val) {
					return
				}
				switch strings.ToLower(strings.TrimSpace(val)) {
				case "true", "1", "yes":
					c.fields[field] = true
				case "false", "0", "no":
					c.fields[field] = false
				default:
					c.issues = append(c.issues, "INVALID_"+strings.ToUpper(field))
					c.isError = true
				}
			}
			parseMetric("monthly_sales", func(s string) (any, error) { return domain.ParseNonNegativeInt(s) })
			parseMetric("child_sales", func(s string) (any, error) { return domain.ParseNonNegativeInt(s) })
			parseBoolFlag("child_sales_is_lower_bound")
			parseMetric("child_revenue", func(s string) (any, error) { return domain.ParseMinorAmount(s, 2) })
			parseBoolFlag("child_revenue_is_lower_bound")
			c.fields = normalizeChildMetricFields(c.fields)
			zeroAvgPriceIgnored := hasIssue(c.issues, IssueZeroAvgPriceIgnored)
			parseMetric("monthly_revenue", func(s string) (any, error) { return domain.ParseMinorAmount(s, 2) })
			parseMetric("avg_price", func(s string) (any, error) { return domain.ParseMinorAmount(s, 2) })
			if v, ok := c.fields["avg_price"].(int64); ok && v == 0 {
				delete(c.fields, "avg_price")
				zeroAvgPriceIgnored = true
				appendUniqueIssue(&c.issues, IssueZeroAvgPriceIgnored)
			}
			parseMetric("bsr_rank", func(s string) (any, error) { return domain.ParseNonNegativeInt(s) })
			parseMetric("bsr_category", func(s string) (any, error) {
				if len(s) > 512 {
					return nil, domain.InvalidArgument("bsr_category too long")
				}
				return s, nil
			})
			if !c.isError && len(c.fields) == 0 && !zeroAvgPriceIgnored {
				c.issues = append(c.issues, IssueEmptyMetricRow)
				c.isError = true
			}

		case ImportKindKeywordMonthly:
			rawKW, _ := cellValue(r, in.Table.ColumnMap, "keyword")
			disp, normKW, err := domain.NormalizeKeyword(rawKW)
			if err != nil {
				c.issues = append(c.issues, "INVALID_KEYWORD")
				c.isError = true
			} else {
				c.kwDisplay = disp
				c.kwNorm = normKW
			}
			rawMonth, _ := cellValue(r, in.Table.ColumnMap, "stat_month")
			mDate, mStr, err := domain.ParseStatMonth(rawMonth)
			if err != nil {
				c.issues = append(c.issues, "INVALID_STAT_MONTH")
				c.isError = true
			} else if mDate.After(curMonth) {
				c.issues = append(c.issues, "FUTURE_STAT_MONTH")
				c.isError = true
			} else {
				c.statMonth = mStr
				if minMonth == "" || mStr < minMonth {
					minMonth = mStr
				}
				if maxMonth == "" || mStr > maxMonth {
					maxMonth = mStr
				}
			}
			if c.kwNorm != "" && c.statMonth != "" {
				c.entityKey = c.kwNorm + "|" + c.statMonth
			}
			parseKM := func(field string, parser func(string) (any, error)) {
				val, present := cellValue(r, in.Table.ColumnMap, field)
				if !present || isBlankOrNA(val) {
					return
				}
				if val == ClearSentinel {
					if !in.Table.AllowClear[field] {
						c.issues = append(c.issues, "CLEAR_NOT_ALLOWED:"+field)
						c.isError = true
						return
					}
					c.fields[field] = nil
					c.cleared[field] = true
					return
				}
				parsed, err := parser(val)
				if err != nil {
					c.issues = append(c.issues, "INVALID_"+strings.ToUpper(field))
					c.isError = true
					return
				}
				c.fields[field] = parsed
			}
			parseKM("search_volume", func(s string) (any, error) { return domain.ParseNonNegativeInt(s) })
			parseKM("purchase_volume", func(s string) (any, error) { return domain.ParseNonNegativeInt(s) })
			parseKM("purchase_rate", func(s string) (any, error) { return domain.ParsePercentBP(s, true) })
			parseKM("aba_rank", func(s string) (any, error) { return domain.ParseNonNegativeInt(s) })
			if !c.isError && len(c.fields) == 0 {
				c.issues = append(c.issues, IssueEmptyMetricRow)
				c.isError = true
			}
		}

		c.canonical = string(marshalJSON(map[string]any{"snapshot": c.snapshot, "fill_launch": c.fillLaunch, "fields": c.fields, "source_as_of": c.sourceAsOf}))
		candidates = append(candidates, c)
	}

	// 单文件月份跨度不超过 60 个月
	if minMonth != "" && maxMonth != "" {
		tMin, _, _ := domain.ParseStatMonth(minMonth)
		tMax, _, _ := domain.ParseStatMonth(maxMonth)
		spanMonths := (tMax.Year()-tMin.Year())*12 + int(tMax.Month()-tMin.Month()) + 1
		if spanMonths > domain.MaxSeriesMonths {
			return nil, domain.InvalidArgument("单文件月份跨度不能超过 60 个月")
		}
	}

	// 同文件重复键去重 / 矛盾检测
	dedupCount := 0
	seenByKey := map[string]int{} // entityKey -> index in deduped
	deduped := make([]candidateRow, 0, len(candidates))
	for _, c := range candidates {
		if c.entityKey == "" {
			deduped = append(deduped, c)
			continue
		}
		if idx, exists := seenByKey[c.entityKey]; exists {
			if deduped[idx].canonical == c.canonical {
				dedupCount++
				continue
			}
			c.issues = append(c.issues, "DUPLICATE_KEY_CONFLICT_IN_FILE")
			c.isError = true
			deduped = append(deduped, c)
			continue
		}
		seenByKey[c.entityKey] = len(deduped)
		deduped = append(deduped, c)
	}

	// 在只读/写事务中对比现有事实生成预览行并落库
	var batchID uint64
	err = s.uow.Within(ctx, func(st Stores) error {
		var existingProds map[string]ProductFact
		var existingPM map[ProductMonthlyKey]ProductMonthlyFact
		var existingKW map[string]KeywordFact
		var existingKM map[KeywordMonthlyKey]KeywordMonthlyFact

		if in.Kind == ImportKindProductProfile || in.Kind == ImportKindProductMonthly {
			asins := []string{}
			for _, c := range deduped {
				if c.kind == ImportKindProductProfile && c.asin != "" {
					asins = append(asins, c.asin)
				}
			}
			if len(asins) > 0 {
				existingProds, err = st.Facts.GetProductsByASINs(ctx, actor.WorkspaceID, spec.Code, asins)
				if err != nil {
					return err
				}
			}
		}
		switch in.Kind {
		case ImportKindProductMonthly:
			keys := []ProductMonthlyKey{}
			for _, c := range deduped {
				if c.asin != "" && c.statMonth != "" {
					keys = append(keys, ProductMonthlyKey{ASIN: c.asin, StatMonth: c.statMonth})
				}
			}
			existingPM, err = st.Facts.LockProductMonthly(ctx, actor.WorkspaceID, spec.Code, keys)
			if err != nil {
				return err
			}
		case ImportKindKeywordMonthly:
			norms := []string{}
			for _, c := range deduped {
				if c.kwNorm != "" {
					norms = append(norms, c.kwNorm)
				}
			}
			existingKW, err = st.Keywords.GetByNormalizedList(ctx, actor.WorkspaceID, spec.Code, norms)
			if err != nil {
				return err
			}
			keys := []KeywordMonthlyKey{}
			for _, c := range deduped {
				if kw, ok := existingKW[c.kwNorm]; ok && c.statMonth != "" {
					keys = append(keys, KeywordMonthlyKey{KeywordID: kw.ID, StatMonth: c.statMonth})
				}
			}
			existingKM, err = st.Keywords.LockKeywordMonthly(ctx, actor.WorkspaceID, spec.Code, keys)
			if err != nil {
				return err
			}
		}

		rows := make([]ImportRowRecord, 0, len(deduped))
		var errorCount, conflictCount, insertCount, updateCount, noopCount int32

		for _, c := range deduped {
			action := "insert"
			var baseRev *uint64
			var existingFields map[string]any
			issues := append([]string{}, c.issues...)

			if c.fillLaunch {
				// GetProductsByASINs includes listing_period from the product library.
				if current, exists := existingProds[c.asin]; (!exists && in.Kind == ImportKindProductProfile) || current.LaunchDate != nil {
					delete(c.fields, "launch_date")
					if !exists {
						issues = append(issues, "MISSING_PRODUCT")
					}
				}
			}
			if c.isError {
				action = "error"
				errorCount++
			} else if len(c.fields) == 0 {
				action = "noop"
				switch c.kind {
				case ImportKindProductProfile:
					if cur, ok := existingProds[c.asin]; ok {
						rev := cur.Revision
						baseRev = &rev
						existingFields = snapshotProductExistingFields(cur)
					}
				case ImportKindProductMonthly:
					if cur, ok := existingPM[ProductMonthlyKey{ASIN: c.asin, StatMonth: c.statMonth}]; ok {
						rev := cur.Revision
						baseRev = &rev
						existingFields = snapshotProductMonthlyExistingFields(cur)
					}
				}
				noopCount++
			} else {
				switch c.kind {
				case ImportKindProductProfile:
					if cur, ok := existingProds[c.asin]; ok {
						rev := cur.Revision
						baseRev = &rev
						existingFields = snapshotProductExistingFields(cur)
						act, confIssues := classifyProductDiff(cur, c.fields, in.Table.Source, c.sourceAsOf)
						action = act
						issues = append(issues, confIssues...)
					}
				case ImportKindProductMonthly:
					if cur, ok := existingPM[ProductMonthlyKey{ASIN: c.asin, StatMonth: c.statMonth}]; ok {
						rev := cur.Revision
						baseRev = &rev
						existingFields = snapshotProductMonthlyExistingFields(cur)
						act, confIssues := classifyProductMonthlyDiff(cur, c.fields, in.Table.Source, c.sourceAsOf)
						action = act
						issues = append(issues, confIssues...)
					}
				case ImportKindKeywordMonthly:
					if kw, ok := existingKW[c.kwNorm]; ok {
						if cur, ok2 := existingKM[KeywordMonthlyKey{KeywordID: kw.ID, StatMonth: c.statMonth}]; ok2 {
							rev := cur.Revision
							baseRev = &rev
							existingFields = snapshotKeywordMonthlyExistingFields(cur)
							act, confIssues := classifyKeywordMonthlyDiff(cur, c.fields, in.Table.Source, c.sourceAsOf)
							action = act
							issues = append(issues, confIssues...)
						}
					}
				}
				switch action {
				case "insert":
					insertCount++
				case "update":
					updateCount++
				case "noop":
					noopCount++
				case "conflict":
					conflictCount++
				}
			}

			normPayload := map[string]any{
				"sheet":        in.Table.Sheet,
				"row_number":   c.rowNumber,
				"asin":         c.asin,
				"keyword":      c.kwDisplay,
				"keyword_norm": c.kwNorm,
				"stat_month":   c.statMonth,
				"source":       in.Table.Source,
				"source_as_of": c.sourceAsOf,
				"fields":       c.fields,
				"cleared":      c.cleared,
			}
			if c.kind == ImportKindProductProfile && in.Kind == ImportKindProductMonthly {
				normPayload["sellersprite_profile"] = true
				if c.snapshot != nil {
					normPayload["sellersprite_snapshot"] = c.snapshot
				}
			} else if c.fillLaunch {
				normPayload["source"] = sellerSpriteLaunchSource
			}
			if len(existingFields) > 0 {
				normPayload["existing"] = existingFields
			}
			if c.isError && len(c.rawCells) > 0 {
				rawSnap, diag := buildErrorRowDiagnostic(c.kind, c.rawCells, in.Table.ColumnMap)
				normPayload["raw_cells"] = rawSnap
				normPayload["empty_diagnostic"] = diag
			}
			rows = append(rows, ImportRowRecord{
				WorkspaceID:    actor.WorkspaceID,
				Marketplace:    spec.Code,
				RowNumber:      c.rowNumber,
				EntityKey:      c.entityKey,
				NormalizedJSON: marshalJSON(normPayload),
				BaseRevision:   baseRev,
				Action:         action,
				IssuesJSON:     marshalJSON(issues),
			})
		}

		summary := map[string]any{
			"deduplicated": dedupCount,
			"insert":       insertCount,
			"update":       updateCount,
			"noop":         noopCount,
			"conflict":     conflictCount,
			"error":        errorCount,
			"resolved":     0,
			"kept":         0,
			"overwritten":  0,
			"mapping":      json.RawMessage(in.Table.MappingJSON),
		}
		batch := &ImportBatchRecord{
			WorkspaceID:          actor.WorkspaceID,
			Marketplace:          spec.Code,
			Kind:                 in.Kind,
			FileName:             in.FileName,
			FileSHA256:           in.FileSHA256,
			MappingVersion:       in.Table.MappingVersion,
			MappingJSON:          in.Table.MappingJSON,
			NormalizationVersion: 1,
			Status:               "ready",
			PreviewTokenHash:     tokenHash,
			ExpiresAt:            now.Add(24 * time.Hour),
			RowCount:             int32(len(rows)),
			ErrorCount:           errorCount,
			ConflictCount:        conflictCount,
			CreatedBy:            actor.ActorID,
			SummaryJSON:          marshalJSON(summary),
			CreatedAt:            now,
			UpdatedAt:            now,
		}
		if err := st.Imports.CreateBatchWithRows(ctx, batch, rows); err != nil {
			return err
		}
		batchID = batch.ID
		return nil
	})
	if err != nil {
		return nil, err
	}

	return &ImportPreviewResult{
		BatchID:      batchID,
		PreviewToken: tokenPlain,
		Status:       "ready",
	}, nil
}

// validSellerSpriteSnapshot 仅允许当前美国站 ASIN 的三类商品响应作为批次附件，流量词单独校验后进入预览。
func validSellerSpriteSnapshot(raw, asin string) bool {
	var sources map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &sources) != nil || len(sources) == 0 {
		return false
	}
	for name, src := range sources {
		if name != "listing" && name != "parent" && name != "child" {
			return false
		}
		var identity struct {
			ASIN     string          `json:"asin"`
			Market   string          `json:"market"`
			MarketID json.RawMessage `json:"marketId"`
		}
		if json.Unmarshal(src, &identity) != nil || identity.ASIN != asin || asin == "" || (identity.Market != "" && identity.Market != "US") {
			return false
		}
		switch string(identity.MarketID) {
		case "", "null", "1", `"1"`:
		default:
			return false
		}
	}
	return true
}
