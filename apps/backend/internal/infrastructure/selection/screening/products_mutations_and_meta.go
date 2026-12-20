package infrastructure

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"gorm.io/datatypes"
	"gorm.io/gorm/clause"
	"seller-ops/backend/internal/model"
	"seller-ops/backend/internal/storage/gormrepo"
)

// gormReviewProduct 通过 GORM 人工复核商品。
func (s *service) gormReviewProduct(ctx context.Context, a identity, id string, cmd ReviewProductCommand) (Object, error) {
	if err := cmd.Validate(); err != nil {
		return nil, err
	}
	wsID, err := s.resolveWorkspaceID(ctx, a)
	if err != nil {
		return nil, err
	}
	itemID, err := parseUintID(id)
	if err != nil {
		return nil, err
	}

	updated, err := s.gormStore.Screening().BatchManualReview(ctx, wsID, gormrepo.BatchManualReviewRequest{
		ItemIDs:    []uint64{itemID},
		NextStatus: mapLegacyToGORMManual(string(cmd.Status)),
		Reason:     strings.TrimSpace(cmd.Reason),
		Note:       strings.TrimSpace(cmd.Note),
		OperatorID: fmt.Sprintf("user-%d", a.User),
		ActionType: "single",
		ReviewedAt: time.Now(),
	})
	if err != nil {
		return nil, err
	}
	if updated == 0 {
		return nil, notFound("资源不存在")
	}
	val, err := s.gormGetProductUsecase(ctx, a, id)
	if err != nil {
		return nil, err
	}
	return val.(Object), nil
}

// gormUpdateProductCategory 通过 GORM 更新商品类目。
func (s *service) gormUpdateProductCategory(ctx context.Context, a identity, id string, cmd UpdateCategoryCommand) (Object, error) {
	if err := cmd.Validate(); err != nil {
		return nil, err
	}
	wsID, err := s.resolveWorkspaceID(ctx, a)
	if err != nil {
		return nil, err
	}
	itemID, err := parseUintID(id)
	if err != nil {
		return nil, err
	}
	existing, err := s.gormStore.Screening().GetByID(ctx, wsID, itemID)
	if err != nil {
		return nil, err
	}
	updates := map[string]any{"category_zh": cmd.Category}
	if len(existing.SourceData) > 0 {
		source := decodeObject(existing.SourceData)
		source["category"] = cmd.Category
		updates["source_data"] = datatypes.JSON(encoded(source))
	}
	res := s.gormStore.DB().WithContext(ctx).
		Model(&model.Product{}).
		Scopes(gormrepo.ScreeningProductScope(wsID)).
		Where("id = ?", itemID).
		Updates(updates)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, notFound("资源不存在")
	}
	val, err := s.gormGetProductUsecase(ctx, a, id)
	if err != nil {
		return nil, err
	}
	return val.(Object), nil
}

// gormSaveProfit 通过 GORM 保存利润。
func (s *service) gormSaveProfit(ctx context.Context, a identity, id string, cmd SaveProfitScenarioCommand) (*SavedProfitScenario, error) {
	if !cmd.HasInputs {
		return nil, invalid("测算输入无效")
	}
	wsID, err := s.resolveWorkspaceID(ctx, a)
	if err != nil {
		return nil, err
	}
	itemID, err := parseUintID(id)
	if err != nil {
		return nil, err
	}
	item, err := s.gormStore.Screening().GetByID(ctx, wsID, itemID)
	if err != nil {
		return nil, err
	}

	if cmd.ExpectedDataRevision != nil && *cmd.ExpectedDataRevision != 1 {
		return nil, conflict("商品数据已变化")
	}
	if err := s.gormValidateMonthlyReference(ctx, wsID, *item, cmd.Monthly); err != nil {
		return nil, err
	}

	in := cmd.Inputs
	itemObj := gormItemToObject(gormrepo.ScreeningItemWithDetails{Item: *item})
	out, calcErr := calculateProductProfitStructured(in, itemObj)
	if calcErr != nil {
		return nil, invalid(calcErr.Error())
	}

	fx := parseFloatAny(in["fx_cny_per_usd"])
	if fx <= 0 {
		fx = 7.2
	}
	sellingPrice := parseFloatAny(in["sale_price_usd"])
	if sellingPrice <= 0 {
		sellingPrice = item.LatestPrice
	}
	purchaseCost := parseFloatAny(in["purchase_cny"]) / fx
	freightCNY := parseFloatAny(in["freight_cny"])
	if freightCNY <= 0 && out.FreightCNY != nil {
		freightCNY = parseFloatAny(*out.FreightCNY)
	}
	freightCost := freightCNY / fx
	var referralFee float64
	if out.CommissionUSD != nil {
		referralFee = parseFloatAny(*out.CommissionUSD)
	}
	fulfillmentFee := parseFloatAny(in["fba_fee_usd"])
	var storageUSD float64
	if out.StorageUSD != nil {
		storageUSD = parseFloatAny(*out.StorageUSD)
	} else {
		storageUSD = parseFloatAny(in["storage_usd"])
	}
	adsAndOther := sellingPrice*parseFloatAny(in["ad_rate"]) + storageUSD + parseFloatAny(in["other_usd"])
	estProfit := parseFloatAny(out.ProfitUSD)
	margin := parseFloatAny(out.Margin)

	calc := &model.ProfitCalculation{
		WorkspaceID:     wsID,
		ItemID:          item.ID,
		ASIN:            item.ASIN,
		RefStatMonth:    normalizeQueryMonth(str(in["storage_month"])),
		SellingPrice:    sellingPrice,
		PurchaseCost:    purchaseCost,
		FirstLegFreight: freightCost,
		ReferralFee:     referralFee,
		FulfillmentFee:  fulfillmentFee,
		AdsAndOtherCost: adsAndOther,
		ProfitMargin:    margin,
		EstimatedProfit: estProfit,
		Currency:        item.Currency,
		CalculatedBy:    fmt.Sprintf("user-%d", a.User),
	}
	calc.SourceData = encoded(Object{"name": in["name"], "inputs": in, "output": out, "formula_version": formulaVersion, "record_kind": "calculated", "stale": false, "product_data_revision": 1, "monthly_id": itemObj["monthly_id"], "monthly_revision": itemObj["monthly_revision"]})

	if err := s.gormStore.ProfitCalcs().SaveActiveCalculation(ctx, wsID, calc); err != nil {
		return nil, err
	}
	return &SavedProfitScenario{
		ID:     strconv.FormatUint(calc.ID, 10),
		Name:   optionalImportString(in["name"]),
		Inputs: in,
		Output: out,
		Stale:  false,
	}, nil
}

// gormListImports 通过 GORM 查询列表：导入批次。
func (s *service) gormListImports(ctx context.Context, a identity, p, n int) (*ImportList, error) {
	wsID, err := s.resolveWorkspaceID(ctx, a)
	if err != nil {
		return nil, err
	}
	p, n = normalizeImportPage(p, n)
	tasks, total, err := s.gormStore.Imports().ListTasks(ctx, wsID, p, n)
	if err != nil {
		return nil, err
	}
	items := make([]ImportListRecord, 0, len(tasks))
	for _, t := range tasks {
		items = append(items, gormImportTaskToListRecord(t))
	}
	return &ImportList{Items: items, Page: p, PageSize: n, Total: total}, nil
}

// gormGetImport 通过 GORM 获取导入。
func (s *service) gormGetImport(ctx context.Context, a identity, id string) (Object, error) {
	wsID, err := s.resolveWorkspaceID(ctx, a)
	if err != nil {
		return nil, err
	}
	taskID, err := parseUintID(id)
	if err != nil {
		return nil, err
	}
	t, err := s.gormStore.Imports().GetTaskByID(ctx, wsID, taskID)
	if err != nil {
		return nil, err
	}
	obj := gormImportTaskToObject(*t)
	s.enrichGORMImportObject(ctx, wsID, id, obj)
	return obj, nil
}

// gormImportRows 通过 GORM 导入明细行。
func (s *service) gormImportRows(ctx context.Context, a identity, id string, p, n int) (any, error) {
	wsID, err := s.resolveWorkspaceID(ctx, a)
	if err != nil {
		return nil, err
	}
	taskID, err := parseUintID(id)
	if err != nil {
		return nil, err
	}
	if _, err := s.gormStore.Imports().GetTaskByID(ctx, wsID, taskID); err != nil {
		return nil, err
	}
	p, n = normalizeImportPage(p, n)
	rows, total, err := s.gormStore.Imports().ListRecords(ctx, wsID, taskID, p, n)
	if err != nil {
		return nil, err
	}
	items := make([]Object, 0, len(rows))
	for _, r := range rows {
		rawObj, normalized, memberPath, sheetName, origRowNo, errs := unpackImportRecordPayload(r.RawPayload)
		if normalized == nil {
			normalized = Object{}
		}
		state := "committed"
		switch r.Status {
		case "failed":
			state = "invalid"
		case "valid":
			state = "valid"
		}
		rowNum := origRowNo
		if rowNum == 0 {
			rowNum = r.RowNo
		}
		items = append(items, Object{
			"id":              strconv.FormatUint(r.ID, 10),
			"import_id":       strconv.FormatUint(r.TaskID, 10),
			"member_path":     memberPath,
			"sheet_name":      sheetName,
			"row_no":          rowNum,
			"asin":            r.ASIN,
			"state":           state,
			"raw_data":        rawObj,
			"normalized_data": normalized,
			"errors":          errs,
			"error_message":   r.ErrorMessage,
		})
	}
	return Object{"items": items, "total": total, "page": p, "page_size": n}, nil
}

// gormImportTaskToListRecord 通过 GORM 导入任务转换为列表主记录。
func gormImportTaskToListRecord(t model.ImportTask) ImportListRecord {
	state := t.Status
	switch t.Status {
	case "pending":
		state = "uploaded"
	case "running":
		state = "importing"
	}
	committedAt := ""
	if t.FinishedAt != nil {
		committedAt = t.FinishedAt.UTC().Format(time.RFC3339Nano)
	}
	return ImportListRecord{
		ID:          strconv.FormatUint(t.ID, 10),
		FileName:    t.FileName,
		State:       state,
		Marketplace: "US",
		SourceType:  t.SourceType,
		PeriodType:  "calendar_month",
		Counts: Object{
			"total":     t.TotalRows,
			"committed": t.SuccessRows,
			"invalid":   t.FailedRows,
			"skipped":   t.SkippedRows,
			"task_no":   t.TaskNo,
		},
		Mapping:      Object{},
		LegacyFields: Object{"task_no": t.TaskNo, "operator_id": t.OperatorID},
		CreatedAt:    t.CreatedAt.UTC().Format(time.RFC3339Nano),
		CommittedAt:  committedAt,
	}
}

// gormImportTaskToObject 通过 GORM 导入任务转换为对象。
func gormImportTaskToObject(t model.ImportTask) Object {
	rec := gormImportTaskToListRecord(t)
	obj := rec.Legacy()
	obj["created_at"] = rec.CreatedAt
	obj["committed_at"] = rec.CommittedAt
	return obj
}

// parseFloatAny 解析浮点数any。
func parseFloatAny(v any) float64 {
	if v == nil {
		return 0
	}
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	case json.Number:
		f, _ := n.Float64()
		return f
	default:
		f, _ := strconv.ParseFloat(strings.TrimSpace(fmt.Sprint(v)), 64)
		return f
	}
}

// gormListConfigsUsecase 通过 GORM 查询列表：配置列表用例。
func (s *service) gormListConfigsUsecase(ctx context.Context, a identity, kind string) (any, error) {
	if _, err := s.resolveWorkspaceID(ctx, a); err != nil {
		return nil, err
	}
	if kind == string(ConfigScreening) {
		cfg := decodeObject(defaultPolicyData)
		now := time.Now().UTC().Format(time.RFC3339Nano)
		return Object{
			"items": []Object{{
				"id":          "default-screening-policy",
				"kind":        kind,
				"version":     1,
				"name":        "通用初筛规则",
				"config":      cfg,
				"params":      cfg,
				"config_hash": shaDigest(defaultPolicyData),
				"active":      true,
				"created_by":  a.User,
				"created_at":  now,
			}},
		}, nil
	}
	return Object{"items": []Object{}}, nil
}

// gormTrademarkOptionsUsecase 在基础设施层处理商标分类选项列表用例。
func (s *service) gormTrademarkOptionsUsecase(ctx context.Context, a identity, params url.Values) (any, error) {
	wsID, err := s.resolveWorkspaceID(ctx, a)
	if err != nil {
		return nil, err
	}
	f := buildGORMScreeningFilter(params)
	type trademarkCountRow struct {
		Label string
		Count int64
	}
	var agg []trademarkCountRow
	if err := s.gormStore.DB().WithContext(ctx).
		Scopes(
			gormrepo.ScreeningJoinedFrom(wsID),
			gormrepo.WithKeyword(f.Keyword),
			gormrepo.WithBrandCategory(f.BrandCategory),
			gormrepo.WithMachineResult(f.MachineResult),
			gormrepo.WithManualStatus(f.ManualStatus),
			gormrepo.WithProfitCalcStatus(f.ProfitCalcStatus),
			gormrepo.WithPriceRange(f.MinPrice, f.MaxPrice),
			gormrepo.WithSalesRange(f.MinSales, f.MaxSales),
			gormrepo.WithMonthlyMetricFilter(wsID, f.StatMonth, f.MinMonthlySales, f.MaxMonthlySales, f.MinMonthlyPrice, f.MaxMonthlyPrice),
		).
		Select(gormrepo.TrademarkLabelExpr + " AS label, COUNT(*) AS count").
		Group(gormrepo.TrademarkLabelExpr).
		Scan(&agg).Error; err != nil {
		return nil, err
	}
	rows := make([]Object, 0, len(agg))
	for _, r := range agg {
		rows = append(rows, Object{"label": r.Label, "count": r.Count})
	}
	return Object{"items": trademarkFacets(rows)}, nil
}

// splitCategoryPath 拆分类目路径。
func splitCategoryPath(raw string) []string {
	replacer := strings.NewReplacer(">", ":", "›", ":")
	raw = replacer.Replace(raw)
	segments := strings.Split(raw, ":")
	out := make([]string, 0, len(segments))
	for _, seg := range segments {
		if s := strings.TrimSpace(seg); s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return []string{"未分类"}
	}
	return out
}

// gormListReviewBatchesUsecase 通过 GORM 查询列表：复核/评论批次列表用例。
func (s *service) gormListReviewBatchesUsecase(ctx context.Context, a identity, params url.Values) (any, error) {
	if _, err := s.resolveWorkspaceID(ctx, a); err != nil {
		return nil, err
	}
	p, n := queryPage(params)
	return Object{"items": []Object{}, "total": int64(0), "page": p, "page_size": n}, nil
}

// gormListParentMonthlyUsecase 通过 GORM 查询列表：父体月度时序用例。
func (s *service) gormListParentMonthlyUsecase(ctx context.Context, a identity, params url.Values) (any, error) {
	wsID, err := s.resolveWorkspaceID(ctx, a)
	if err != nil {
		return nil, err
	}
	p, n := queryPage(params)
	q := s.gormStore.DB().WithContext(ctx).
		Model(&model.ProductMonthlyMetric{}).
		Scopes(gormrepo.WithWorkspace(wsID)).
		Where("marketplace = ?", "US")
	if parentASIN := strings.TrimSpace(params.Get("parent_asin")); parentASIN != "" {
		q = q.Where(clause.Eq{Column: clause.Column{Name: "parent_asin"}, Value: parentASIN})
	}
	if statMonth := normalizeQueryMonth(params.Get("stat_month")); statMonth != "" {
		q = q.Where(clause.Eq{Column: clause.Column{Name: "stat_month"}, Value: statMonth})
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, err
	}
	var rows []model.ScreeningItemMonthlyMetric
	if err := q.
		Clauses(clause.OrderBy{Columns: []clause.OrderByColumn{
			{Column: clause.Column{Name: "stat_month"}, Desc: true},
			{Column: clause.Column{Name: "id"}, Desc: true},
		}}).
		Scopes(gormrepo.WithPagination(p, n)).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	parentASINSet := make(map[string]struct{}, len(rows))
	parentASINs := make([]string, 0, len(rows))
	for _, m := range rows {
		pa := strings.TrimSpace(m.ParentASIN)
		if pa == "" {
			continue
		}
		if _, ok := parentASINSet[pa]; !ok {
			parentASINSet[pa] = struct{}{}
			parentASINs = append(parentASINs, pa)
		}
	}
	type parentMeta struct {
		ImageURL string
		TitleZh  string
		Title    string
	}
	metaByParent := make(map[string]parentMeta, len(parentASINs))
	if len(parentASINs) > 0 {
		type prodRow struct {
			ParentASIN string
			ASIN       string
			ImageURL   string
			TitleZh    string
			TitleEn    string
		}
		var prodRows []prodRow
		if err := s.gormStore.DB().WithContext(ctx).
			Model(&model.Product{}).
			Scopes(gormrepo.WithWorkspace(wsID)).
			Where("marketplace = ? AND deleted_at IS NULL AND (parent_asin IN ? OR asin IN ?)", "US", parentASINs, parentASINs).
			Select("parent_asin, asin, image_url, title_zh, title_en").
			Order("updated_at DESC, id DESC").
			Scan(&prodRows).Error; err == nil {
			mergeMeta := func(key string, r prodRow) {
				if key == "" {
					return
				}
				cur := metaByParent[key]
				if cur.ImageURL == "" && strings.TrimSpace(r.ImageURL) != "" {
					cur.ImageURL = strings.TrimSpace(r.ImageURL)
				}
				if cur.TitleZh == "" && strings.TrimSpace(r.TitleZh) != "" {
					cur.TitleZh = strings.TrimSpace(r.TitleZh)
				}
				if cur.Title == "" && strings.TrimSpace(r.TitleEn) != "" {
					cur.Title = strings.TrimSpace(r.TitleEn)
				}
				metaByParent[key] = cur
			}
			for _, r := range prodRows {
				if _, ok := parentASINSet[strings.TrimSpace(r.ParentASIN)]; ok {
					mergeMeta(strings.TrimSpace(r.ParentASIN), r)
				}
				if _, ok := parentASINSet[strings.TrimSpace(r.ASIN)]; ok {
					mergeMeta(strings.TrimSpace(r.ASIN), r)
				}
			}
		}
	}
	items := make([]Object, 0, len(rows))
	for _, m := range rows {
		obj := gormMonthlyToObject(m)
		if meta, ok := metaByParent[strings.TrimSpace(m.ParentASIN)]; ok {
			if meta.ImageURL != "" {
				obj["image_url"] = meta.ImageURL
			}
			if meta.TitleZh != "" {
				obj["title_zh"] = meta.TitleZh
			}
			if meta.Title != "" {
				obj["title"] = meta.Title
			}
		}
		items = append(items, obj)
	}
	return Object{"items": items, "total": total, "page": p, "page_size": n}, nil
}

// gormListProductObservationsUsecase 通过 GORM 查询列表：商品观测记录用例。
func (s *service) gormListProductObservationsUsecase(ctx context.Context, a identity, id string, params url.Values) (any, error) {
	wsID, err := s.resolveWorkspaceID(ctx, a)
	if err != nil {
		return nil, err
	}
	itemID, err := parseUintID(id)
	if err != nil {
		return nil, err
	}
	item, err := s.gormStore.Screening().GetByID(ctx, wsID, itemID)
	if err != nil {
		return nil, err
	}
	p, n := queryPage(params)
	q := s.gormStore.DB().WithContext(ctx).
		Model(&model.ImportRecord{}).
		Scopes(gormrepo.WithWorkspace(wsID)).
		Where("record_kind = ? AND asin = ?", model.RecordKindScreening, item.ASIN)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, err
	}
	var rows []model.ImportRecord
	if err := q.
		Clauses(clause.OrderBy{Columns: []clause.OrderByColumn{{Column: clause.Column{Name: "id"}, Desc: true}}}).
		Scopes(gormrepo.WithPagination(p, n)).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]Object, 0, len(rows))
	for _, r := range rows {
		rawObj, _, memberPath, sheetName, origRowNo, _ := unpackImportRecordPayload(r.RawPayload)
		rowNum := origRowNo
		if rowNum == 0 {
			rowNum = r.RowNo
		}
		state := "committed"
		if r.Status == "failed" {
			state = "invalid"
		} else if r.Status == "valid" {
			state = "valid"
		}
		items = append(items, Object{
			"id":          strconv.FormatUint(r.ID, 10),
			"import_id":   strconv.FormatUint(r.TaskID, 10),
			"member_path": memberPath,
			"sheet_name":  sheetName,
			"row_no":      rowNum,
			"asin":        r.ASIN,
			"state":       state,
			"raw_data":    rawObj,
		})
	}
	return Object{"items": items, "total": total, "page": p, "page_size": n}, nil
}

// gormListProductReferencesUsecase 通过 GORM 查询列表：商品参考期数据用例。
func (s *service) gormListProductReferencesUsecase(ctx context.Context, a identity, id string) (any, error) {
	if _, err := s.resolveWorkspaceID(ctx, a); err != nil {
		return nil, err
	}
	return Object{"items": []Object{}}, nil
}

// 保持 sort 包引用稳定（用于后续扩展）
var _ = sort.Strings

// Archived PostgreSQL decimals are JSON numbers. The monthly RPC contract uses
// decimal strings; leave integer counts, nulls, and existing string values intact.
// gormArchivedMonthlyToObject 在基础设施层处理archived月度时序转换为对象。
func gormArchivedMonthlyToObject(row Object, productID string) Object {
	out := Object{}
	for key, value := range row {
		out[key] = value
	}
	for _, key := range []string{"price_usd", "monthly_revenue", "rating"} {
		if v := out[key]; v != nil {
			out[key] = str(v)
		}
	}
	out["product_id"] = productID
	return out
}
