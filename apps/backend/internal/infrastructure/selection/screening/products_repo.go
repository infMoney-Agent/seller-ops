package infrastructure

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"time"

	"golang.org/x/sync/errgroup"
	"gorm.io/gorm"
	"seller-ops/backend/internal/model"
	"seller-ops/backend/internal/storage/gormrepo"
)

// gormProductsUsecase 在基础设施层处理商品列表用例。
func (s *service) gormProductsUsecase(ctx context.Context, a identity, params url.Values) (any, error) {
	wsID, err := s.resolveWorkspaceID(ctx, a)
	if err != nil {
		return nil, err
	}
	filter := buildGORMScreeningFilter(params)
	if filter.RecentMonths == 0 {
		filter.RecentMonths = 1
	}

	// 展开全部变体或按指定父体查询时，直接走仓储分页
	if !filter.ParentOnly || filter.ParentASIN != "" {
		filter.ParentOnly = false
		res, err := s.gormStore.Screening().ListWithDetails(ctx, wsID, filter)
		if err != nil {
			return nil, err
		}
		items := make([]Object, 0, len(res.Items))
		for _, d := range res.Items {
			items = append(items, slimListProductObject(gormItemToObject(d)))
		}
		if err := s.gormAttachFamilies(ctx, wsID, items, params.Get("include_family_items") != "0"); err != nil {
			return nil, err
		}
		return Object{
			"items":     items,
			"page":      res.Page,
			"page_size": res.PageSize,
			"total":     res.Total,
		}, nil
	}

	// 父体折叠模式：按 (parent_asin || id) 聚合所有父子体家族（与 GetSummary 口径 100% 一致）
	gdb := s.gormStore.DB().WithContext(ctx)
	var light []model.ScreeningItem
	if err := gdb.
		Scopes(
			gormrepo.ScreeningJoinedFrom(wsID),
			gormrepo.WithKeyword(filter.Keyword),
			gormrepo.WithBrandCategory(filter.BrandCategory),
			gormrepo.WithTrademark(filter.Trademark),
			gormrepo.WithMachineResult(filter.MachineResult),
			gormrepo.WithManualStatus(filter.ManualStatus),
			gormrepo.WithProfitCalcStatus(filter.ProfitCalcStatus),
			gormrepo.WithPriceRange(filter.MinPrice, filter.MaxPrice),
			gormrepo.WithSalesRange(filter.MinSales, filter.MaxSales),
			gormrepo.WithMonthlyMetricFilter(wsID, filter.StatMonth, filter.MinMonthlySales, filter.MaxMonthlySales, filter.MinMonthlyPrice, filter.MaxMonthlyPrice),
		).
		Select("products.id", "products.asin", "products.parent_asin", "products.latest_price", "products.latest_sales", "products.child_sales", "products.rating", "products.review_count", "product_evaluations.profit_margin", "product_evaluations.estimated_profit", "products.created_at", "products.updated_at").
		Find(&light).Error; err != nil {
		return nil, err
	}

	type familyGroup struct {
		rep       model.ScreeningItem
		memberIDs []string
	}
	groupsMap := make(map[string]*familyGroup, len(light))
	for _, it := range light {
		fk := itemFamilyKey(it.ID, it.ParentASIN)
		g := groupsMap[fk]
		idStr := strconv.FormatUint(it.ID, 10)
		if g == nil {
			groupsMap[fk] = &familyGroup{rep: it, memberIDs: []string{idStr}}
			continue
		}
		g.memberIDs = append(g.memberIDs, idStr)
		if isBetterFamilyRep(it, g.rep) {
			g.rep = it
		}
	}

	groups := make([]*familyGroup, 0, len(groupsMap))
	for _, g := range groupsMap {
		groups = append(groups, g)
	}
	sort.Slice(groups, func(i, j int) bool {
		return compareScreeningRep(groups[i].rep, groups[j].rep, filter.SortBy, filter.SortDesc)
	})

	total := int64(len(groups))
	p, n := queryPage(params)
	start := (p - 1) * n
	if start > len(groups) {
		start = len(groups)
	}
	end := start + n
	if end > len(groups) {
		end = len(groups)
	}
	pageGroups := groups[start:end]

	pageIDs := make([]uint64, len(pageGroups))
	idVals := make([]any, len(pageGroups))
	for i, g := range pageGroups {
		pageIDs[i] = g.rep.ID
		idVals[i] = g.rep.ID
	}

	fullByID := make(map[uint64]model.ScreeningItem, len(pageIDs))
	var metricsByItem map[uint64][]model.ScreeningItemMonthlyMetric
	var profitsByItem map[uint64]model.ProfitCalculation
	if len(pageIDs) > 0 {
		var fullItems []model.ScreeningItem
		eg, gctx := errgroup.WithContext(ctx)
		eg.Go(func() error {
			return s.gormStore.DB().WithContext(gctx).Scopes(gormrepo.ScreeningJoined(wsID)).
				Where("products.id IN ?", pageIDs).
				Find(&fullItems).Error
		})
		eg.Go(func() error {
			var err error
			metricsByItem, err = s.gormStore.MonthlyMetrics().ListByItemIDs(gctx, wsID, pageIDs)
			return err
		})
		eg.Go(func() error {
			var err error
			profitsByItem, err = s.gormStore.ProfitCalcs().GetActiveByItemIDs(gctx, wsID, pageIDs)
			return err
		})
		if err := eg.Wait(); err != nil {
			return nil, err
		}
		for _, it := range fullItems {
			fullByID[it.ID] = it
		}
	}

	items := make([]Object, 0, len(pageGroups))
	for _, g := range pageGroups {
		full, ok := fullByID[g.rep.ID]
		if !ok {
			continue
		}
		metrics := metricsByItem[full.ID]
		if filter.RecentMonths > 0 && len(metrics) > filter.RecentMonths {
			metrics = metrics[:filter.RecentMonths]
		}
		var activeCalc *model.ProfitCalculation
		if c, ok := profitsByItem[full.ID]; ok {
			cp := c
			activeCalc = &cp
		}
		obj := slimListProductObject(gormItemToObject(gormrepo.ScreeningItemWithDetails{
			Item:             full,
			MonthlyMetrics:   metrics,
			ActiveProfitCalc: activeCalc,
		}))
		obj["family_count"] = len(g.memberIDs)
		obj["family_member_ids"] = g.memberIDs
		items = append(items, obj)
	}
	if err := s.gormAttachFamilies(ctx, wsID, items, params.Get("include_family_items") != "0"); err != nil {
		return nil, err
	}

	return Object{
		"items":     items,
		"page":      p,
		"page_size": n,
		"total":     total,
	}, nil
}

// isBetterFamilyRep 判断是否better父子体家族rep。
func isBetterFamilyRep(cand, cur model.ScreeningItem) bool {
	if cand.LatestSales != cur.LatestSales {
		return cand.LatestSales > cur.LatestSales
	}
	if !cand.UpdatedAt.Equal(cur.UpdatedAt) {
		return cand.UpdatedAt.After(cur.UpdatedAt)
	}
	return cand.ID < cur.ID
}

// compareScreeningRep 在基础设施层处理compare初筛rep。
func compareScreeningRep(a, b model.ScreeningItem, sortBy string, desc bool) bool {
	var less bool
	switch sortBy {
	case "latest_price":
		if a.LatestPrice != b.LatestPrice {
			less = a.LatestPrice < b.LatestPrice
		} else {
			return a.ID < b.ID
		}
	case "latest_sales":
		if a.LatestSales != b.LatestSales {
			less = a.LatestSales < b.LatestSales
		} else {
			return a.ID < b.ID
		}
	case "rating":
		if a.Rating != b.Rating {
			less = a.Rating < b.Rating
		} else {
			return a.ID < b.ID
		}
	case "asin":
		if a.ASIN != b.ASIN {
			less = a.ASIN < b.ASIN
		} else {
			return a.ID < b.ID
		}
	case "estimated_profit":
		av, bv := derefFloat(a.EstimatedProfit), derefFloat(b.EstimatedProfit)
		if av != bv {
			less = av < bv
		} else {
			return a.ID < b.ID
		}
	case "profit_margin":
		av, bv := derefFloat(a.ProfitMargin), derefFloat(b.ProfitMargin)
		if av != bv {
			less = av < bv
		} else {
			return a.ID < b.ID
		}
	default:
		if !a.UpdatedAt.Equal(b.UpdatedAt) {
			less = a.UpdatedAt.Before(b.UpdatedAt)
		} else {
			return a.ID < b.ID
		}
	}
	if desc {
		return !less
	}
	return less
}

// derefFloat 在基础设施层处理deref浮点数。
func derefFloat(p *float64) float64 {
	if p == nil {
		return -1e18
	}
	return *p
}

// gormSummaryUsecase 通过 GORM 汇总统计用例。
func (s *service) gormSummaryUsecase(ctx context.Context, a identity, params url.Values) (any, error) {
	wsID, err := s.resolveWorkspaceID(ctx, a)
	if err != nil {
		return nil, err
	}
	gdb := s.gormStore.DB().WithContext(ctx)
	f := buildGORMScreeningFilter(params)
	baseScopes := []func(*gorm.DB) *gorm.DB{
		gormrepo.ScreeningJoinedFrom(wsID),
		gormrepo.WithKeyword(f.Keyword),
		gormrepo.WithBrandCategory(f.BrandCategory),
		gormrepo.WithTrademark(f.Trademark),
		gormrepo.WithMachineResult(f.MachineResult),
		gormrepo.WithPriceRange(f.MinPrice, f.MaxPrice),
		gormrepo.WithSalesRange(f.MinSales, f.MaxSales),
		gormrepo.WithMonthlyMetricFilter(wsID, f.StatMonth, f.MinMonthlySales, f.MaxMonthlySales, f.MinMonthlyPrice, f.MaxMonthlyPrice),
	}

	type summaryAgg struct {
		Products         int64 `gorm:"column:products"`
		Displayed        int64 `gorm:"column:displayed"`
		PendingDisplayed int64 `gorm:"column:pending_displayed"`
		Pending          int64 `gorm:"column:pending"`
		Kept             int64 `gorm:"column:kept"`
		Excluded         int64 `gorm:"column:excluded"`
	}
	familyKeyExpr := "IF(TRIM(COALESCE(products.parent_asin, '')) <> '', CONCAT('parent:', TRIM(products.parent_asin)), CONCAT('product:', products.id))"
	var agg summaryAgg
	if err := gdb.Scopes(baseScopes...).
		Select(
			"COUNT(*) AS products",
			"COUNT(DISTINCT "+familyKeyExpr+") AS displayed",
			"COUNT(DISTINCT CASE WHEN product_evaluations.manual_status = 'pending' THEN "+familyKeyExpr+" END) AS pending_displayed",
			"COALESCE(SUM(CASE WHEN product_evaluations.manual_status = 'pending' THEN 1 ELSE 0 END), 0) AS pending",
			"COALESCE(SUM(CASE WHEN product_evaluations.manual_status = 'approved' THEN 1 ELSE 0 END), 0) AS kept",
			"COALESCE(SUM(CASE WHEN product_evaluations.manual_status = 'rejected' THEN 1 ELSE 0 END), 0) AS excluded",
		).
		Scan(&agg).Error; err != nil {
		return nil, err
	}

	var importRecords int64
	if err := gdb.Model(&model.ImportTask{}).
		Scopes(gormrepo.WithWorkspace(wsID)).
		Where("import_kind = ?", model.ImportKindScreening).
		Select("COALESCE(SUM(total_rows), 0)").
		Scan(&importRecords).Error; err != nil {
		importRecords = 0
	}
	if importRecords == 0 {
		if err := gdb.Model(&model.ImportRecord{}).Scopes(gormrepo.WithWorkspace(wsID)).Where("record_kind = ?", model.RecordKindScreening).Count(&importRecords).Error; err != nil {
			return nil, err
		}
	}

	return Object{
		"products":          agg.Products,
		"displayed":         agg.Displayed,
		"pending_displayed": agg.PendingDisplayed,
		"pending":           agg.Pending,
		"kept":              agg.Kept,
		"excluded":          agg.Excluded,
		"source_rows":       importRecords,
	}, nil
}

// gormGetProductUsecase 通过 GORM 获取商品用例。
func (s *service) gormGetProductUsecase(ctx context.Context, a identity, id string) (any, error) {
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
	metricsByItem, err := s.gormStore.MonthlyMetrics().ListByItemIDs(ctx, wsID, []uint64{item.ID})
	if err != nil {
		return nil, err
	}
	profitsByItem, err := s.gormStore.ProfitCalcs().GetActiveByItemIDs(ctx, wsID, []uint64{item.ID})
	if err != nil {
		return nil, err
	}
	var activeCalc *model.ProfitCalculation
	if c, ok := profitsByItem[item.ID]; ok {
		cp := c
		activeCalc = &cp
	}
	return gormItemToObject(gormrepo.ScreeningItemWithDetails{
		Item:             *item,
		MonthlyMetrics:   metricsByItem[item.ID],
		ActiveProfitCalc: activeCalc,
	}), nil
}

// gormGetProductFamilyUsecase 通过 GORM 获取商品父子体家族用例。
func (s *service) gormGetProductFamilyUsecase(ctx context.Context, a identity, id string, params url.Values) (any, error) {
	wsID, err := s.resolveWorkspaceID(ctx, a)
	if err != nil {
		return nil, err
	}
	itemID, err := parseUintID(id)
	if err != nil {
		return nil, err
	}
	anchor, err := s.gormStore.Screening().GetByID(ctx, wsID, itemID)
	if err != nil {
		return nil, err
	}
	parentASIN := anchor.ParentASIN
	if parentASIN == "" {
		return Object{"parent_asin": nil, "items": []Object{}, "total": 0, "page": 1, "page_size": 100, "parent_monthly": []Object{}, "known_child_sales_total": nil, "unknown_child_count": 0, "aggregate_label": "仅合计同来源、同周期且明确为子体的销量"}, nil
	}
	filter := buildGORMScreeningFilter(params)
	filter.ParentOnly = false
	filter.ParentASIN = parentASIN
	res, err := s.gormStore.Screening().ListWithDetails(ctx, wsID, filter)
	if err != nil {
		return nil, err
	}
	items := make([]Object, 0, len(res.Items))
	knownTotal := 0
	unknownCount := 0
	for _, d := range res.Items {
		items = append(items, gormItemToObject(d))
		if d.Item.ChildSales != nil {
			knownTotal += *d.Item.ChildSales
		} else {
			unknownCount++
		}
	}
	return Object{
		"parent_asin":             nullableString(parentASIN),
		"items":                   items,
		"total":                   res.Total,
		"page":                    res.Page,
		"page_size":               res.PageSize,
		"parent_monthly":          []Object{},
		"known_child_sales_total": knownTotal,
		"unknown_child_count":     unknownCount,
		"aggregate_label":         "仅合计同来源、同周期且明确为子体的销量",
	}, nil
}

// gormGetProductMonthlyUsecase 通过 GORM 获取商品月度时序用例。
func (s *service) gormGetProductMonthlyUsecase(ctx context.Context, a identity, id string, params url.Values) (any, error) {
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
	grouped, err := s.gormStore.MonthlyMetrics().ListByItemIDs(ctx, wsID, []uint64{itemID})
	if err != nil {
		return nil, err
	}
	dbRows := grouped[itemID]

	merged := []Object{}
	seenMonths := map[string]bool{}
	var source Object
	decoder := json.NewDecoder(bytes.NewReader(item.SourceData))
	decoder.UseNumber()
	if decoder.Decode(&source) == nil {
		if raw, ok := source["source_monthly_history"].([]any); ok {
			for _, v := range raw {
				row, ok := v.(map[string]any)
				if !ok {
					continue
				}
				monthKey := normalizeQueryMonth(str(row["stat_month"]))
				if monthKey != "" {
					seenMonths[monthKey] = true
				}
				merged = append(merged, gormArchivedMonthlyToObject(row, id))
			}
		}
	}
	for _, m := range dbRows {
		monthKey := normalizeQueryMonth(m.StatMonth)
		if monthKey != "" && seenMonths[monthKey] {
			continue
		}
		if monthKey != "" {
			seenMonths[monthKey] = true
		}
		merged = append(merged, gormMonthlyToObject(m))
	}
	sort.SliceStable(merged, func(i, j int) bool {
		return normalizeQueryMonth(str(merged[i]["stat_month"])) > normalizeQueryMonth(str(merged[j]["stat_month"]))
	})

	cutoff := ""
	if params.Get("recent_months") == "12" && len(merged) > 0 {
		firstMonth := normalizeQueryMonth(str(merged[0]["stat_month"]))
		if t, e := time.Parse("2006-01", firstMonth); e == nil {
			cutoff = t.AddDate(0, -11, 0).Format("2006-01")
		}
	}
	filterMonth := normalizeQueryMonth(params.Get("stat_month"))
	selected := make([]Object, 0, len(merged))
	for _, row := range merged {
		monthKey := normalizeQueryMonth(str(row["stat_month"]))
		if cutoff != "" && monthKey != "" && monthKey < cutoff {
			continue
		}
		if filterMonth != "" && monthKey != filterMonth {
			continue
		}
		selected = append(selected, row)
	}
	p, n := queryPage(params)
	total := len(selected)
	start := (p - 1) * n
	if start > total {
		start = total
	}
	end := start + n
	if end > total {
		end = total
	}
	return Object{"items": selected[start:end], "total": total, "page": p, "page_size": n}, nil
}

// gormListProductHistoryUsecase 通过 GORM 查询列表：商品历史记录用例。
func (s *service) gormListProductHistoryUsecase(ctx context.Context, a identity, id string, params url.Values) (any, error) {
	wsID, err := s.resolveWorkspaceID(ctx, a)
	if err != nil {
		return nil, err
	}
	itemID, err := parseUintID(id)
	if err != nil {
		return nil, err
	}
	p, n := queryPage(params)
	logs, total, err := s.gormStore.Screening().ListReviewLogs(ctx, wsID, itemID, p, n)
	if err != nil {
		return nil, err
	}
	items := make([]Object, 0, len(logs))
	for _, l := range logs {
		var after Object
		if l.ActionType == "single" || l.ActionType == "batch" {
			_ = json.Unmarshal(l.AfterJSON, &after)
		}
		items = append(items, Object{
			"after_value": after,
			"id":          strconv.FormatUint(l.ID, 10),
			"product_id":  strconv.FormatUint(l.ProductID, 10),
			"asin":        l.ASIN,
			"batch_id":    l.BatchID,
			"action_type": l.ActionType,
			"prev_status": mapGORMToLegacyManual(l.PrevStatus),
			"next_status": mapGORMToLegacyManual(l.NextStatus),
			"note":        l.Note,
			"operator_id": l.OperatorID,
			"created_at":  l.CreatedAt.UTC().Format(time.RFC3339Nano),
		})
	}
	return Object{"items": items, "total": total, "page": p, "page_size": n}, nil
}

// gormListMonthsUsecase 通过 GORM 查询列表：月份列表用例。
func (s *service) gormListMonthsUsecase(ctx context.Context, a identity) (any, error) {
	wsID, err := s.resolveWorkspaceID(ctx, a)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		StatMonth string `gorm:"column:stat_month"`
		Products  int64  `gorm:"column:products"`
	}
	if err := s.gormStore.DB().WithContext(ctx).
		Model(&model.ProductMonthlyMetric{}).
		Scopes(gormrepo.WithWorkspace(wsID)).
		Where("marketplace = ?", "US").
		Select("stat_month, COUNT(*) AS products").
		Group("stat_month").
		Order("stat_month DESC").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	items := make([]Object, 0, len(rows))
	for _, row := range rows {
		items = append(items, Object{
			"stat_month":  row.StatMonth,
			"period_type": "calendar_month",
			"source_type": "mysql_gorm",
			"products":    row.Products,
		})
	}
	return Object{"items": items}, nil
}
