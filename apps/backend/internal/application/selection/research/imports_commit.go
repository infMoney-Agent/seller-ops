package application

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"seller-ops/backend/internal/domain/selection/research"
)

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
	SellerSpriteProfile bool            `json:"sellersprite_profile"`
	ASIN                string          `json:"asin"`
	Keyword             string          `json:"keyword"`
	KeywordNorm         string          `json:"keyword_norm"`
	StatMonth           string          `json:"stat_month"`
	Source              string          `json:"source"`
	SourceAsOf          *time.Time      `json:"source_as_of"`
	Existing            map[string]any  `json:"existing"`
	Fields              map[string]any  `json:"fields"`
	Cleared             map[string]bool `json:"cleared"`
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

		// Profile and month writes share this transaction and preview token.
		// Lock profiles first, then monthly facts, in deterministic key order.
		var profiles []ImportRowRecord
		if batch.Kind == ImportKindProductProfile {
			profiles = rows
		} else if batch.Kind == ImportKindProductMonthly {
			monthly := make([]ImportRowRecord, 0, len(rows))
			for _, r := range rows {
				var marker struct {
					Profile bool `json:"sellersprite_profile"`
				}
				if err := json.Unmarshal(r.NormalizedJSON, &marker); err != nil {
					return err
				}
				if marker.Profile {
					profiles = append(profiles, r)
				} else {
					monthly = append(monthly, r)
				}
			}
			rows = monthly
		}
		if len(profiles) > 0 {
			asins := make([]string, 0, len(profiles))
			for _, r := range profiles {
				if !isNoWriteRow(r.Action) && r.EntityKey != "" {
					asins = append(asins, r.EntityKey)
				}
			}
			locked, err := st.Facts.LockProductsByASINs(ctx, actor.WorkspaceID, spec.Code, asins)
			if err != nil {
				return err
			}
			// Re-read the effective date after locking. Library imports can change
			// listing_period independently of fact_revision.
			var traffic []ProductValueFactsPatch
			var displayed map[string]ProductFact
			for _, r := range profiles {
				if isNoWriteRow(r.Action) {
					unchanged++
					continue
				}
				var p parsedRowPayload
				_ = json.Unmarshal(r.NormalizedJSON, &p)
				cur, exists := locked[p.ASIN]
				if p.Source == sellerSpriteLaunchSource || (p.SellerSpriteProfile && p.Fields["launch_date"] != nil) {
					if displayed == nil {
						displayed, err = st.Facts.GetProductsByASINs(ctx, actor.WorkspaceID, spec.Code, asins)
						if err != nil {
							return err
						}
					}
					if (!exists && !p.SellerSpriteProfile) || cur.LaunchDate != nil || displayed[p.ASIN].LaunchDate != nil {
						delete(p.Fields, "launch_date")
						if len(p.Fields) == 0 {
							unchanged++
							continue
						}
					}
				}
				if r.BaseRevision == nil && exists {
					return domain.Aborted(domain.ReasonPreviewStale, "数据在预览后被新增，请重新预览", nil)
				}
				if r.BaseRevision != nil && (!exists || cur.Revision != *r.BaseRevision) {
					return domain.Aborted(domain.ReasonPreviewStale, "数据在预览后已变化，请重新预览", nil)
				}
				if p.SellerSpriteProfile {
					patch, changed, stale := trafficPatch(p, cur)
					if stale {
						return domain.Aborted(domain.ReasonPreviewStale, "流量词在预览后已变化，请重新预览", nil)
					}
					if changed {
						traffic = append(traffic, patch)
					}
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
			if len(traffic) > 0 {
				if err := st.Facts.PatchProductValueFacts(ctx, actor.WorkspaceID, spec.Code, spec.Currency, traffic, now); err != nil {
					return err
				}
			}
		}
		switch batch.Kind {
		case ImportKindProductProfile:
			// Already handled above.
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
		case "image_url":
			if val == nil {
				fact.ImageURL = nil
			} else if fact.ImageURL == nil || strings.TrimSpace(*fact.ImageURL) == "" {
				s := strings.TrimSpace(fmt.Sprint(val))
				if s != "" {
					fact.ImageURL = &s
				}
			}
		case "seller_region":
			if val == nil {
				fact.SellerRegion = nil
			} else if fact.SellerRegion == nil || strings.TrimSpace(*fact.SellerRegion) == "" {
				s := strings.TrimSpace(fmt.Sprint(val))
				if s != "" {
					fact.SellerRegion = &s
				}
			}
		case "seller_name":
			if val == nil {
				fact.SellerName = nil
			} else if fact.SellerName == nil || strings.TrimSpace(*fact.SellerName) == "" {
				s := strings.TrimSpace(fmt.Sprint(val))
				if s != "" {
					fact.SellerName = &s
				}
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
	// 同一次回填可能同时包含变动字段和未变字段，只替换实际变动的来源。
	before := snapshotProductMonthlyExistingFields(*fact)
	for key, val := range fields {
		if key == "child_sales_is_lower_bound" || key == "child_revenue_is_lower_bound" {
			continue
		}
		old, present := before[key]
		if !equalAny(old, val, present) {
			continue
		}
		if key == "child_sales" || key == "child_revenue" {
			flag := key + "_is_lower_bound"
			if fields[flag] != before[flag] {
				continue
			}
			delete(fields, flag)
		}
		delete(fields, key)
	}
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
