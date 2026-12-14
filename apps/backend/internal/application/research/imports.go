package application

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"seller-ops/backend/internal/domain/research"
)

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
		rowNumber  int32
		entityKey  string
		asin       string
		kwDisplay  string
		kwNorm     string
		statMonth  string
		sourceAsOf *time.Time
		fields     map[string]any // key -> normalized value or nil (explicit clear)
		cleared    map[string]bool
		issues     []string
		canonical  string
		isError    bool
	}

	candidates := make([]candidateRow, 0, len(in.Table.Rows))
	minMonth, maxMonth := "", ""
	for _, r := range in.Table.Rows {
		c := candidateRow{
			rowNumber: r.RowNumber,
			fields:    map[string]any{},
			cleared:   map[string]bool{},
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

		switch in.Kind {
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
			if !c.isError && len(c.fields) == 0 && !zeroProfilePriceIgnored {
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
			parseMetric("monthly_sales", func(s string) (any, error) { return domain.ParseNonNegativeInt(s) })
			parseMetric("child_sales", func(s string) (any, error) { return domain.ParseNonNegativeInt(s) })
			parseMetric("child_revenue", func(s string) (any, error) { return domain.ParseMinorAmount(s, 2) })
			parseMetric("child_sales_lower_bound", func(s string) (any, error) { return domain.ParseNonNegativeInt(s) })
			parseMetric("child_revenue_lower_bound", func(s string) (any, error) { return domain.ParseMinorAmount(s, 2) })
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

		c.canonical = string(marshalJSON(map[string]any{"fields": c.fields, "source_as_of": c.sourceAsOf}))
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

		switch in.Kind {
		case ImportKindProductProfile:
			asins := []string{}
			for _, c := range deduped {
				if c.asin != "" {
					asins = append(asins, c.asin)
				}
			}
			existingProds, err = st.Facts.GetProductsByASINs(ctx, actor.WorkspaceID, spec.Code, asins)
			if err != nil {
				return err
			}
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

			if c.isError {
				action = "error"
				errorCount++
			} else if len(c.fields) == 0 {
				action = "noop"
				switch in.Kind {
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
				switch in.Kind {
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
			if len(existingFields) > 0 {
				normPayload["existing"] = existingFields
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

// fieldHasConflict 执行应用用例：字段判断是否存在冲突。
func fieldHasConflict(prevProv FieldProvenanceEntry, hasPrevVal bool, newSource string, newAsOf *time.Time) string {
	if !hasPrevVal || prevProv.Source == "" || prevProv.Source == "manual_link" {
		return ""
	}
	if prevProv.Source != newSource {
		return "SOURCE_CONFLICT"
	}
	if newAsOf == nil || prevProv.SourceAsOf == nil {
		return "UNKNOWN_SOURCE_DATE_CONFLICT"
	}
	if newAsOf.Before(*prevProv.SourceAsOf) {
		return "OLDER_SOURCE_CONFLICT"
	}
	return ""
}

// classifyProductDiff 分类判断商品差异。
func classifyProductDiff(cur ProductFact, fields map[string]any, source string, asOf *time.Time) (string, []string) {
	changed := false
	issues := []string{}
	checkField := func(field string, curVal any, curPresent bool) {
		newVal, provided := fields[field]
		if !provided {
			return
		}
		if equalAny(curVal, newVal, curPresent) {
			return
		}
		changed = true
		if reason := fieldHasConflict(cur.FieldProvenance[field], curPresent, source, asOf); reason != "" {
			issues = append(issues, reason+":"+field)
		}
	}
	checkField("title", derefStrPtr(cur.Title), cur.Title != nil)
	checkField("parent_asin", derefStrPtr(cur.ParentASIN), cur.ParentASIN != nil)
	checkField("price", derefInt64Ptr(cur.PriceMinor), cur.PriceMinor != nil)
	checkField("fulfillment", derefStrPtr(cur.Fulfillment), cur.Fulfillment != nil)
	checkField("rating", derefInt16Ptr(cur.RatingHundredths), cur.RatingHundredths != nil)
	checkField("review_count", derefInt64Ptr(cur.ReviewCount), cur.ReviewCount != nil)
	if _, ok := fields["price_as_of"]; ok {
		changed = true
	}
	if _, ok := fields["launch_date"]; ok {
		changed = true
	}
	if !changed {
		return "noop", nil
	}
	if len(issues) > 0 {
		return "conflict", issues
	}
	return "update", nil
}

// snapshotProductExistingFields 保存商品现有字段快照供导入差异预览使用。
func snapshotProductExistingFields(cur ProductFact) map[string]any {
	out := map[string]any{}
	if cur.ParentASIN != nil {
		out["parent_asin"] = *cur.ParentASIN
	}
	if cur.Title != nil {
		out["title"] = *cur.Title
	}
	if cur.PriceMinor != nil {
		out["price"] = *cur.PriceMinor
	}
	if cur.Fulfillment != nil {
		out["fulfillment"] = *cur.Fulfillment
	}
	if cur.RatingHundredths != nil {
		out["rating"] = *cur.RatingHundredths
	}
	if cur.ReviewCount != nil {
		out["review_count"] = *cur.ReviewCount
	}
	return out
}

// snapshotProductMonthlyExistingFields 保存月度指标现有字段快照，保持父体与子体口径独立。
func snapshotProductMonthlyExistingFields(cur ProductMonthlyFact) map[string]any {
	out := map[string]any{}
	if cur.MonthlySales != nil {
		out["monthly_sales"] = *cur.MonthlySales
	}
	if cur.MonthlyRevenueMinor != nil {
		out["monthly_revenue"] = *cur.MonthlyRevenueMinor
	}
	if cur.AvgPriceMinor != nil {
		out["avg_price"] = *cur.AvgPriceMinor
	}
	if cur.ChildSales != nil {
		out["child_sales"] = *cur.ChildSales
	}
	if cur.ChildRevenueMinor != nil {
		out["child_revenue"] = *cur.ChildRevenueMinor
	}
	if cur.BSRRank != nil {
		out["bsr_rank"] = *cur.BSRRank
	}
	if cur.BSRCategory != nil {
		out["bsr_category"] = *cur.BSRCategory
	}
	return out
}

// snapshotKeywordMonthlyExistingFields 保存关键词月度现有字段快照供冲突检查使用。
func snapshotKeywordMonthlyExistingFields(cur KeywordMonthlyFact) map[string]any {
	out := map[string]any{}
	if cur.SearchVolume != nil {
		out["search_volume"] = *cur.SearchVolume
	}
	if cur.PurchaseVolume != nil {
		out["purchase_volume"] = *cur.PurchaseVolume
	}
	if cur.PurchaseRateBP != nil {
		out["purchase_rate"] = *cur.PurchaseRateBP
	}
	if cur.ABARank != nil {
		out["aba_rank"] = *cur.ABARank
	}
	return out
}

// normalizeChildMetricFields 将旧的 child_*_lower_bound 输入列收口到统一的 child_sales / child_revenue 及下限标记。
func normalizeChildMetricFields(fields map[string]any) map[string]any {
	if len(fields) == 0 {
		return fields
	}
	out := make(map[string]any, len(fields)+2)
	for k, v := range fields {
		out[k] = v
	}
	if _, hasExact := out["child_sales"]; hasExact {
		if _, hasFlag := out["child_sales_is_lower_bound"]; !hasFlag {
			out["child_sales_is_lower_bound"] = false
		}
		delete(out, "child_sales_lower_bound")
	} else if boundVal, hasBound := out["child_sales_lower_bound"]; hasBound {
		out["child_sales"] = boundVal
		out["child_sales_is_lower_bound"] = boundVal != nil
		delete(out, "child_sales_lower_bound")
	}
	if _, hasExact := out["child_revenue"]; hasExact {
		if _, hasFlag := out["child_revenue_is_lower_bound"]; !hasFlag {
			out["child_revenue_is_lower_bound"] = false
		}
		delete(out, "child_revenue_lower_bound")
	} else if boundVal, hasBound := out["child_revenue_lower_bound"]; hasBound {
		out["child_revenue"] = boundVal
		out["child_revenue_is_lower_bound"] = boundVal != nil
		delete(out, "child_revenue_lower_bound")
	}
	return out
}

// classifyProductMonthlyDiff 分类判断商品月度时序差异。
func classifyProductMonthlyDiff(cur ProductMonthlyFact, rawFields map[string]any, source string, asOf *time.Time) (string, []string) {
	fields := normalizeChildMetricFields(rawFields)
	changed := false
	issues := []string{}
	checkField := func(field string, curVal any, curPresent bool) {
		newVal, provided := fields[field]
		if !provided {
			return
		}
		if equalAny(curVal, newVal, curPresent) {
			return
		}
		changed = true
		if field == "bsr_category" && curPresent && newVal != nil && cur.Source != source {
			issues = append(issues, "BSR_CATEGORY_CONFLICT")
			return
		}
		if reason := fieldHasConflict(cur.FieldProvenance[field], curPresent, source, asOf); reason != "" {
			issues = append(issues, reason+":"+field)
		}
	}
	checkField("monthly_sales", derefInt64Ptr(cur.MonthlySales), cur.MonthlySales != nil)
	checkField("child_sales", derefInt64Ptr(cur.ChildSales), cur.ChildSales != nil)
	checkField("child_revenue", derefInt64Ptr(cur.ChildRevenueMinor), cur.ChildRevenueMinor != nil)
	if flag, ok := fields["child_sales_is_lower_bound"].(bool); ok && flag != cur.ChildSalesIsLowerBound {
		changed = true
	}
	if flag, ok := fields["child_revenue_is_lower_bound"].(bool); ok && flag != cur.ChildRevenueIsLowerBound {
		changed = true
	}
	checkField("monthly_revenue", derefInt64Ptr(cur.MonthlyRevenueMinor), cur.MonthlyRevenueMinor != nil)
	checkField("avg_price", derefInt64Ptr(cur.AvgPriceMinor), cur.AvgPriceMinor != nil)
	checkField("bsr_rank", derefInt64Ptr(cur.BSRRank), cur.BSRRank != nil)
	checkField("bsr_category", derefStrPtr(cur.BSRCategory), cur.BSRCategory != nil)
	if !changed {
		return "noop", nil
	}
	if len(issues) > 0 {
		return "conflict", issues
	}
	return "update", nil
}

// classifyKeywordMonthlyDiff 分类判断关键词月度时序差异。
func classifyKeywordMonthlyDiff(cur KeywordMonthlyFact, fields map[string]any, source string, asOf *time.Time) (string, []string) {
	changed := false
	issues := []string{}
	checkField := func(field string, curVal any, curPresent bool) {
		newVal, provided := fields[field]
		if !provided {
			return
		}
		if equalAny(curVal, newVal, curPresent) {
			return
		}
		changed = true
		if reason := fieldHasConflict(cur.FieldProvenance[field], curPresent, source, asOf); reason != "" {
			issues = append(issues, reason+":"+field)
		}
	}
	checkField("search_volume", derefInt64Ptr(cur.SearchVolume), cur.SearchVolume != nil)
	checkField("purchase_volume", derefInt64Ptr(cur.PurchaseVolume), cur.PurchaseVolume != nil)
	checkField("purchase_rate", derefInt32Ptr(cur.PurchaseRateBP), cur.PurchaseRateBP != nil)
	checkField("aba_rank", derefInt64Ptr(cur.ABARank), cur.ABARank != nil)
	if !changed {
		return "noop", nil
	}
	if len(issues) > 0 {
		return "conflict", issues
	}
	return "update", nil
}

// equalAny 执行应用用例：equalany。
func equalAny(curVal, newVal any, curPresent bool) bool {
	if !curPresent && newVal == nil {
		return true
	}
	if !curPresent || newVal == nil {
		return false
	}
	return fmt.Sprint(curVal) == fmt.Sprint(newVal)
}

// derefStrPtr 执行应用用例：derefstrptr。
func derefStrPtr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// derefInt64Ptr 执行应用用例：deref整数64ptr。
func derefInt64Ptr(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// derefInt32Ptr 执行应用用例：deref整数32ptr。
func derefInt32Ptr(p *int32) int32 {
	if p == nil {
		return 0
	}
	return *p
}

// derefInt16Ptr 执行应用用例：deref整数16ptr。
func derefInt16Ptr(p *int16) int16 {
	if p == nil {
		return 0
	}
	return *p
}

// checkBatchAccess 检查批次access。
func checkBatchAccess(batch *ImportBatchRecord, actor Actor) error {
	if batch.CreatedBy != actor.ActorID && actor.Role != "owner" {
		return domain.PermissionDenied("仅导入创建人或空间所有者可访问该导入批次")
	}
	return nil
}

// GetImportPreview 获取导入预览。
func (s *Service) GetImportPreview(ctx context.Context, actor Actor, marketplace string, batchID uint64, page, pageSize int32) (*ImportPreviewDTO, error) {
	if err := requireReadAccess(actor); err != nil {
		return nil, err
	}
	spec, err := domain.NormalizeMarketplace(marketplace)
	if err != nil {
		return nil, err
	}
	var out *ImportPreviewDTO
	err = s.uow.WithinReadOnly(ctx, func(rs ReadStores) error {
		batch, err := rs.Imports.GetBatch(ctx, actor.WorkspaceID, spec.Code, batchID)
		if err != nil {
			return err
		}
		if err := checkBatchAccess(batch, actor); err != nil {
			return err
		}
		rows, err := rs.Imports.ListRows(ctx, actor.WorkspaceID, spec.Code, batchID, int(page), int(pageSize))
		if err != nil {
			return err
		}
		status := batch.Status
		if status == "ready" && s.clock.Now().UTC().After(batch.ExpiresAt) {
			status = "expired"
		}
		out = &ImportPreviewDTO{
			BatchID:       batch.ID,
			Status:        status,
			RowCount:      batch.RowCount,
			ErrorCount:    batch.ErrorCount,
			ConflictCount: batch.ConflictCount,
			Rows:          rows,
			ExpiresAt:     batch.ExpiresAt,
			SummaryJSON:   string(batch.SummaryJSON),
		}
		return nil
	})
	return out, err
}

// ResolveImportConflicts 解析导入冲突列表。
func (s *Service) ResolveImportConflicts(ctx context.Context, actor Actor, marketplace string, batchID uint64, previewToken string, resolutions []ConflictResolutionInput) (*ImportPreviewDTO, error) {
	if err := requireWriteAccess(actor); err != nil {
		return nil, err
	}
	spec, err := domain.NormalizeMarketplace(marketplace)
	if err != nil {
		return nil, err
	}
	if len(resolutions) == 0 || len(resolutions) > 100 {
		return nil, domain.InvalidArgument("单次最多处理 100 条冲突解决")
	}

	var out *ImportPreviewDTO
	err = s.uow.Within(ctx, func(st Stores) error {
		now := s.clock.Now().UTC()
		batch, err := st.Imports.GetBatchForUpdate(ctx, actor.WorkspaceID, spec.Code, batchID)
		if err != nil {
			return err
		}
		if err := checkBatchAccess(batch, actor); err != nil {
			return err
		}
		if batch.PreviewTokenHash != hashToken(previewToken) {
			return domain.FailedPrecondition(domain.ReasonInvalidToken, "preview_token 无效")
		}
		if batch.Status != "ready" {
			return domain.FailedPrecondition("BATCH_NOT_READY", "批次状态不可解决冲突")
		}
		if now.After(batch.ExpiresAt) {
			return domain.FailedPrecondition(domain.ReasonBatchExpired, "导入预览已过期，请重新上传")
		}
		allRows, err := st.Imports.ListAllRows(ctx, actor.WorkspaceID, spec.Code, batchID)
		if err != nil {
			return err
		}
		byRowNum := make(map[int32]*ImportRowRecord, len(allRows))
		for i := range allRows {
			byRowNum[allRows[i].RowNumber] = &allRows[i]
		}
		updated := make([]ImportRowRecord, 0, len(resolutions))
		for _, res := range resolutions {
			row, ok := byRowNum[res.RowNumber]
			if !ok {
				return domain.NotFound(fmt.Sprintf("预览行 %d 不存在", res.RowNumber))
			}
			choice := res.Choice
			switch choice {
			case "keep_existing":
				isResolvedConflict := row.Resolution != nil && (*row.Resolution == "keep_existing" || *row.Resolution == "use_incoming")
				if row.Action != "conflict" && !isResolvedConflict {
					return domain.InvalidArgument("仅冲突行可选择保留现有或使用本次值")
				}
				row.Action = "noop"
				row.Resolution = &choice
			case "use_incoming":
				isResolvedConflict := row.Resolution != nil && (*row.Resolution == "keep_existing" || *row.Resolution == "use_incoming")
				if row.Action != "conflict" && !isResolvedConflict {
					return domain.InvalidArgument("仅冲突行可选择保留现有或使用本次值")
				}
				row.Action = "update"
				row.Resolution = &choice
			case "skip_empty_row":
				alreadySkipped := row.Action == "skipped" && row.Resolution != nil && *row.Resolution == "skip_empty_row"
				if !alreadySkipped {
					var issues []string
					_ = json.Unmarshal(row.IssuesJSON, &issues)
					if !isSkippableEmptyMetricRow(row.Action, issues) {
						return domain.InvalidArgument("仅允许跳过空指标错误行（EMPTY_METRIC_ROW）")
					}
					row.Action = "skipped"
					row.Resolution = &choice
				}
			default:
				return domain.InvalidArgument("冲突处理仅支持 keep_existing、use_incoming 或 skip_empty_row")
			}
			updated = append(updated, *row)
		}

		var unresolved, errorCount, skippedCount, kept, overwritten int32
		for _, r := range allRows {
			if r.Action == "conflict" {
				unresolved++
			}
			if r.Action == "error" {
				errorCount++
			}
			if r.Action == "skipped" {
				skippedCount++
			}
			if r.Resolution != nil {
				if *r.Resolution == "keep_existing" {
					kept++
				} else if *r.Resolution == "use_incoming" {
					overwritten++
				}
			}
		}
		summary := map[string]any{}
		_ = json.Unmarshal(batch.SummaryJSON, &summary)
		summary["error"] = errorCount
		summary["skipped"] = skippedCount
		summary["resolved"] = kept + overwritten
		summary["kept"] = kept
		summary["overwritten"] = overwritten
		batch.ErrorCount = errorCount
		batch.ConflictCount = unresolved
		batch.SummaryJSON = marshalJSON(summary)
		batch.UpdatedAt = now

		if err := st.Imports.UpdateRowsAndBatchCounts(ctx, batch, updated); err != nil {
			return err
		}
		page1 := allRows
		if len(page1) > 100 {
			page1 = page1[:100]
		}
		out = &ImportPreviewDTO{
			BatchID:       batch.ID,
			Status:        batch.Status,
			RowCount:      batch.RowCount,
			ErrorCount:    batch.ErrorCount,
			ConflictCount: batch.ConflictCount,
			Rows:          page1,
			ExpiresAt:     batch.ExpiresAt,
			SummaryJSON:   string(batch.SummaryJSON),
		}
		return nil
	})
	return out, err
}

type parsedRowPayload struct {
	ASIN        string          `json:"asin"`
	Keyword     string          `json:"keyword"`
	KeywordNorm string          `json:"keyword_norm"`
	StatMonth   string          `json:"stat_month"`
	Source      string          `json:"source"`
	SourceAsOf  *time.Time      `json:"source_as_of"`
	Fields      map[string]any  `json:"fields"`
	Cleared     map[string]bool `json:"cleared"`
}

// CommitImport 提交导入。
func (s *Service) CommitImport(ctx context.Context, actor Actor, marketplace string, batchID uint64, previewToken string) (*CommitImportOutput, error) {
	if err := requireWriteAccess(actor); err != nil {
		return nil, err
	}
	spec, err := domain.NormalizeMarketplace(marketplace)
	if err != nil {
		return nil, err
	}

	var out *CommitImportOutput
	err = s.uow.Within(ctx, func(st Stores) error {
		now := s.clock.Now().UTC()
		batch, err := st.Imports.GetBatchForUpdate(ctx, actor.WorkspaceID, spec.Code, batchID)
		if err != nil {
			return err
		}
		if err := checkBatchAccess(batch, actor); err != nil {
			return err
		}
		if batch.Status == "committed" {
			summary := map[string]any{}
			_ = json.Unmarshal(batch.SummaryJSON, &summary)
			ts := now
			if batch.CommittedAt != nil {
				ts = *batch.CommittedAt
			}
			out = &CommitImportOutput{
				BatchID:     batch.ID,
				Status:      "committed",
				Inserted:    int32(jsonInt(summary["committed_inserted"])),
				Updated:     int32(jsonInt(summary["committed_updated"])),
				Unchanged:   int32(jsonInt(summary["committed_unchanged"])),
				CommittedAt: ts,
			}
			return nil
		}
		if batch.PreviewTokenHash != hashToken(previewToken) {
			return domain.FailedPrecondition(domain.ReasonInvalidToken, "preview_token 无效")
		}
		if now.After(batch.ExpiresAt) {
			return domain.FailedPrecondition(domain.ReasonBatchExpired, "导入预览已过期，请重新上传")
		}
		if batch.ErrorCount > 0 {
			return domain.FailedPrecondition(domain.ReasonHasErrors, "预览仍包含校验错误，禁止提交")
		}
		if batch.ConflictCount > 0 {
			return domain.FailedPrecondition(domain.ReasonUnresolvedConflicts, "仍有未解决的来源冲突，请先逐行确认")
		}

		rows, err := st.Imports.ListAllRows(ctx, actor.WorkspaceID, spec.Code, batchID)
		if err != nil {
			return err
		}
		// 按业务键排序以防并发死锁
		sort.Slice(rows, func(i, j int) bool { return rows[i].EntityKey < rows[j].EntityKey })

		var inserted, updated, unchanged int32
		bID := batch.ID

		switch batch.Kind {
		case ImportKindProductProfile:
			asins := make([]string, 0, len(rows))
			for _, r := range rows {
				if !isNoWriteRow(r.Action) && r.EntityKey != "" {
					asins = append(asins, r.EntityKey)
				}
			}
			locked, err := st.Facts.LockProductsByASINs(ctx, actor.WorkspaceID, spec.Code, asins)
			if err != nil {
				return err
			}
			for _, r := range rows {
				if isNoWriteRow(r.Action) {
					unchanged++
					continue
				}
				var p parsedRowPayload
				_ = json.Unmarshal(r.NormalizedJSON, &p)
				cur, exists := locked[p.ASIN]
				if r.BaseRevision == nil && exists {
					return domain.Aborted(domain.ReasonPreviewStale, "数据在预览后被新增，请重新预览", nil)
				}
				if r.BaseRevision != nil && (!exists || cur.Revision != *r.BaseRevision) {
					return domain.Aborted(domain.ReasonPreviewStale, "数据在预览后已变化，请重新预览", nil)
				}
				fact := cur
				isNew := !exists
				if isNew {
					fact = ProductFact{
						WorkspaceID:     actor.WorkspaceID,
						Marketplace:     spec.Code,
						ASIN:            p.ASIN,
						Currency:        spec.Currency,
						FieldProvenance: FieldProvenanceMap{},
					}
				} else {
					fact.Revision++
				}
				if fact.FieldProvenance == nil {
					fact.FieldProvenance = FieldProvenanceMap{}
				}
				applyProductPatch(&fact, p, bID, now)
				if err := st.Facts.SaveProductFact(ctx, actor.WorkspaceID, spec.Code, fact, isNew); err != nil {
					return err
				}
				if isNew {
					inserted++
				} else {
					updated++
				}
			}

		case ImportKindProductMonthly:
			keys := make([]ProductMonthlyKey, 0, len(rows))
			for _, r := range rows {
				if isNoWriteRow(r.Action) {
					continue
				}
				var p parsedRowPayload
				_ = json.Unmarshal(r.NormalizedJSON, &p)
				keys = append(keys, ProductMonthlyKey{ASIN: p.ASIN, StatMonth: p.StatMonth})
			}
			locked, err := st.Facts.LockProductMonthly(ctx, actor.WorkspaceID, spec.Code, keys)
			if err != nil {
				return err
			}
			for _, r := range rows {
				if isNoWriteRow(r.Action) {
					unchanged++
					continue
				}
				var p parsedRowPayload
				_ = json.Unmarshal(r.NormalizedJSON, &p)
				k := ProductMonthlyKey{ASIN: p.ASIN, StatMonth: p.StatMonth}
				cur, exists := locked[k]
				if r.BaseRevision == nil && exists {
					return domain.Aborted(domain.ReasonPreviewStale, "月度数据在预览后被新增，请重新预览", nil)
				}
				if r.BaseRevision != nil && (!exists || cur.Revision != *r.BaseRevision) {
					return domain.Aborted(domain.ReasonPreviewStale, "月度数据在预览后已变化，请重新预览", nil)
				}
				mDate, _, err := domain.ParseStatMonth(p.StatMonth)
				if err != nil {
					return err
				}
				fact := cur
				isNew := !exists
				if isNew {
					fact = ProductMonthlyFact{
						WorkspaceID:     actor.WorkspaceID,
						Marketplace:     spec.Code,
						ASIN:            p.ASIN,
						StatMonth:       mDate,
						Currency:        spec.Currency,
						FieldProvenance: FieldProvenanceMap{},
					}
				} else {
					fact.Revision++
				}
				if fact.FieldProvenance == nil {
					fact.FieldProvenance = FieldProvenanceMap{}
				}
				applyProductMonthlyPatch(&fact, p, bID, now)
				if err := st.Facts.SaveProductMonthlyFact(ctx, actor.WorkspaceID, spec.Code, fact, isNew); err != nil {
					return err
				}
				if isNew {
					inserted++
				} else {
					updated++
				}
			}

		case ImportKindKeywordMonthly:
			norms := make([]string, 0, len(rows))
			for _, r := range rows {
				if isNoWriteRow(r.Action) {
					continue
				}
				var p parsedRowPayload
				_ = json.Unmarshal(r.NormalizedJSON, &p)
				norms = append(norms, p.KeywordNorm)
			}
			kwMap, err := st.Keywords.LockByNormalizedList(ctx, actor.WorkspaceID, spec.Code, norms)
			if err != nil {
				return err
			}
			// 确保所有新关键词已入库并拿到持久化 ID
			for _, r := range rows {
				if isNoWriteRow(r.Action) {
					continue
				}
				var p parsedRowPayload
				_ = json.Unmarshal(r.NormalizedJSON, &p)
				if _, ok := kwMap[p.KeywordNorm]; !ok {
					kw, err := st.Keywords.EnsureKeyword(ctx, actor.WorkspaceID, spec.Code, p.Keyword, p.KeywordNorm, p.Source, p.SourceAsOf, &bID, now)
					if err != nil {
						return err
					}
					kwMap[p.KeywordNorm] = *kw
				}
			}
			keys := make([]KeywordMonthlyKey, 0, len(rows))
			for _, r := range rows {
				if isNoWriteRow(r.Action) {
					continue
				}
				var p parsedRowPayload
				_ = json.Unmarshal(r.NormalizedJSON, &p)
				keys = append(keys, KeywordMonthlyKey{KeywordID: kwMap[p.KeywordNorm].ID, StatMonth: p.StatMonth})
			}
			locked, err := st.Keywords.LockKeywordMonthly(ctx, actor.WorkspaceID, spec.Code, keys)
			if err != nil {
				return err
			}
			for _, r := range rows {
				if isNoWriteRow(r.Action) {
					unchanged++
					continue
				}
				var p parsedRowPayload
				_ = json.Unmarshal(r.NormalizedJSON, &p)
				kw := kwMap[p.KeywordNorm]
				k := KeywordMonthlyKey{KeywordID: kw.ID, StatMonth: p.StatMonth}
				cur, exists := locked[k]
				if r.BaseRevision == nil && exists {
					return domain.Aborted(domain.ReasonPreviewStale, "关键词月度数据在预览后被新增，请重新预览", nil)
				}
				if r.BaseRevision != nil && (!exists || cur.Revision != *r.BaseRevision) {
					return domain.Aborted(domain.ReasonPreviewStale, "关键词月度数据在预览后已变化，请重新预览", nil)
				}
				mDate, _, err := domain.ParseStatMonth(p.StatMonth)
				if err != nil {
					return err
				}
				fact := cur
				isNew := !exists
				if isNew {
					fact = KeywordMonthlyFact{
						WorkspaceID:     actor.WorkspaceID,
						Marketplace:     spec.Code,
						KeywordID:       kw.ID,
						StatMonth:       mDate,
						FieldProvenance: FieldProvenanceMap{},
					}
				} else {
					fact.Revision++
				}
				if fact.FieldProvenance == nil {
					fact.FieldProvenance = FieldProvenanceMap{}
				}
				applyKeywordMonthlyPatch(&fact, p, bID, now)
				if err := st.Keywords.SaveKeywordMonthlyFact(ctx, actor.WorkspaceID, spec.Code, fact, isNew); err != nil {
					return err
				}
				if isNew {
					inserted++
				} else {
					updated++
				}
			}
		}

		summary := map[string]any{}
		_ = json.Unmarshal(batch.SummaryJSON, &summary)
		summary["committed_inserted"] = inserted
		summary["committed_updated"] = updated
		summary["committed_unchanged"] = unchanged
		if err := st.Imports.MarkBatchCommitted(ctx, actor.WorkspaceID, spec.Code, batch.ID, actor.ActorID, now, marshalJSON(summary)); err != nil {
			return err
		}
		out = &CommitImportOutput{
			BatchID:     batch.ID,
			Status:      "committed",
			Inserted:    inserted,
			Updated:     updated,
			Unchanged:   unchanged,
			CommittedAt: now,
		}
		return nil
	})
	return out, err
}

// jsonInt 执行应用用例：JSON整数。
func jsonInt(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int64:
		return n
	case int:
		return int64(n)
	case json.Number:
		i, _ := n.Int64()
		return i
	default:
		return 0
	}
}

// applyProductPatch 应用商品patch。
func applyProductPatch(fact *ProductFact, p parsedRowPayload, batchID uint64, now time.Time) {
	prov := FieldProvenanceEntry{Source: p.Source, SourceAsOf: p.SourceAsOf, BatchID: &batchID, ImportedAt: now}
	fact.Source = p.Source
	fact.SourceAsOf = p.SourceAsOf
	fact.ImportBatchID = &batchID
	fact.UpdatedAt = now
	for field, val := range p.Fields {
		fact.FieldProvenance[field] = prov
		switch field {
		case "title":
			if val == nil {
				fact.Title = nil
			} else {
				s := fmt.Sprint(val)
				fact.Title = &s
			}
		case "parent_asin":
			if val == nil {
				fact.ParentASIN = nil
			} else {
				s := fmt.Sprint(val)
				fact.ParentASIN = &s
			}
		case "price":
			if val == nil {
				fact.PriceMinor = nil
			} else {
				v := jsonInt(val)
				fact.PriceMinor = &v
			}
		case "price_as_of":
			if val == nil {
				fact.PriceAsOf = nil
			} else if t, err := time.Parse(time.RFC3339Nano, fmt.Sprint(val)); err == nil {
				u := t.UTC()
				fact.PriceAsOf = &u
			}
		case "fulfillment":
			if val == nil {
				fact.Fulfillment = nil
			} else {
				s := fmt.Sprint(val)
				fact.Fulfillment = &s
			}
		case "launch_date":
			if val == nil {
				fact.LaunchDate = nil
			} else if t, err := time.Parse("2006-01-02", fmt.Sprint(val)); err == nil {
				d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
				fact.LaunchDate = &d
			}
		case "rating":
			if val == nil {
				fact.RatingHundredths = nil
			} else {
				v := int16(jsonInt(val))
				fact.RatingHundredths = &v
			}
		case "review_count":
			if val == nil {
				fact.ReviewCount = nil
			} else {
				v := jsonInt(val)
				fact.ReviewCount = &v
			}
		}
	}
}

// applyProductMonthlyPatch 应用商品月度时序patch。
func applyProductMonthlyPatch(fact *ProductMonthlyFact, p parsedRowPayload, batchID uint64, now time.Time) {
	if fact.FieldProvenance == nil {
		fact.FieldProvenance = FieldProvenanceMap{}
	}
	fields := normalizeChildMetricFields(p.Fields)
	prov := FieldProvenanceEntry{Source: p.Source, SourceAsOf: p.SourceAsOf, BatchID: &batchID, ImportedAt: now}
	fact.Source = p.Source
	fact.SourceAsOf = p.SourceAsOf
	fact.ImportBatchID = &batchID
	fact.UpdatedAt = now
	for field, val := range fields {
		switch field {
		case "child_sales":
			fact.FieldProvenance[field] = prov
			if val == nil {
				fact.ChildSales = nil
				fact.ChildSalesIsLowerBound = false
			} else {
				v := jsonInt(val)
				fact.ChildSales = &v
			}
		case "child_sales_is_lower_bound":
			if b, ok := val.(bool); ok {
				fact.ChildSalesIsLowerBound = b
			}
		case "child_revenue":
			fact.FieldProvenance[field] = prov
			if val == nil {
				fact.ChildRevenueMinor = nil
				fact.ChildRevenueIsLowerBound = false
			} else {
				v := jsonInt(val)
				fact.ChildRevenueMinor = &v
			}
		case "child_revenue_is_lower_bound":
			if b, ok := val.(bool); ok {
				fact.ChildRevenueIsLowerBound = b
			}
		case "monthly_sales":
			fact.FieldProvenance[field] = prov
			if val == nil {
				fact.MonthlySales = nil
			} else {
				v := jsonInt(val)
				fact.MonthlySales = &v
			}
		case "monthly_revenue":
			fact.FieldProvenance[field] = prov
			if val == nil {
				fact.MonthlyRevenueMinor = nil
			} else {
				v := jsonInt(val)
				fact.MonthlyRevenueMinor = &v
			}
		case "avg_price":
			if val == nil {
				fact.FieldProvenance[field] = prov
				fact.AvgPriceMinor = nil
			} else {
				v := jsonInt(val)
				if v > 0 {
					fact.FieldProvenance[field] = prov
					fact.AvgPriceMinor = &v
				}
			}
		case "bsr_rank":
			fact.FieldProvenance[field] = prov
			if val == nil {
				fact.BSRRank = nil
			} else {
				v := jsonInt(val)
				fact.BSRRank = &v
			}
		case "bsr_category":
			fact.FieldProvenance[field] = prov
			if val == nil {
				fact.BSRCategory = nil
			} else {
				s := fmt.Sprint(val)
				fact.BSRCategory = &s
			}
		}
	}
	if fact.ChildSales == nil {
		fact.ChildSalesIsLowerBound = false
	}
	if fact.ChildRevenueMinor == nil {
		fact.ChildRevenueIsLowerBound = false
	}
}

// applyKeywordMonthlyPatch 应用关键词月度时序patch。
func applyKeywordMonthlyPatch(fact *KeywordMonthlyFact, p parsedRowPayload, batchID uint64, now time.Time) {
	prov := FieldProvenanceEntry{Source: p.Source, SourceAsOf: p.SourceAsOf, BatchID: &batchID, ImportedAt: now}
	fact.Source = p.Source
	fact.SourceAsOf = p.SourceAsOf
	fact.ImportBatchID = &batchID
	fact.UpdatedAt = now
	for field, val := range p.Fields {
		fact.FieldProvenance[field] = prov
		switch field {
		case "search_volume":
			if val == nil {
				fact.SearchVolume = nil
			} else {
				v := jsonInt(val)
				fact.SearchVolume = &v
			}
		case "purchase_volume":
			if val == nil {
				fact.PurchaseVolume = nil
			} else {
				v := jsonInt(val)
				fact.PurchaseVolume = &v
			}
		case "purchase_rate":
			if val == nil {
				fact.PurchaseRateBP = nil
			} else {
				v := int32(jsonInt(val))
				fact.PurchaseRateBP = &v
			}
		case "aba_rank":
			if val == nil {
				fact.ABARank = nil
			} else {
				v := jsonInt(val)
				fact.ABARank = &v
			}
		}
	}
}
