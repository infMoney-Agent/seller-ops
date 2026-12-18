package infrastructure

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"seller-ops/backend/internal/model"
	"seller-ops/backend/internal/storage/gormrepo"
)

// ping 检查当前 MySQL 存储后端的连通性。
func (s *service) ping(ctx context.Context) error {
	sqlDB, err := s.gormStore.DB().DB()
	if err != nil {
		return err
	}
	return sqlDB.PingContext(ctx)
}

// validResourceID 校验有效性：资源ID。
func (s *service) validResourceID(id string) error {
	n, err := strconv.ParseUint(strings.TrimSpace(id), 10, 64)
	if err != nil || n == 0 {
		return invalid("资源ID无效")
	}
	return nil
}

// parseUintID 解析正整数资源 ID。
func parseUintID(id string) (uint64, error) {
	n, err := strconv.ParseUint(strings.TrimSpace(id), 10, 64)
	if err != nil || n == 0 {
		return 0, invalid("资源ID无效")
	}
	return n, nil
}

// resolveWorkspaceID 将鉴权上下文中的 Tenant ID 映射为 MySQL workspaces.id（带实例内内存缓存）。
func (s *service) resolveWorkspaceID(ctx context.Context, a identity) (uint64, error) {
	if cached, ok := s.workspaceCache.Load(a.Tenant); ok {
		if id, valid := cached.(uint64); valid && id > 0 {
			return id, nil
		}
	}
	for _, code := range []string{
		fmt.Sprintf("ws-tenant-%d", a.Tenant),
		fmt.Sprintf("tenant-%d", a.Tenant),
	} {
		if ws, err := s.gormStore.Workspaces().GetByCode(ctx, code); err == nil {
			s.workspaceCache.Store(a.Tenant, ws.ID)
			return ws.ID, nil
		}
	}
	// Authentication tenant IDs must resolve through an explicit migration code;
	// a coincidentally equal MySQL primary key belongs to a different namespace.

	return 0, notFound("工作空间不存在")
}

// mapLegacyToGORMManual 映射legacy转换为GORMmanual。
func mapLegacyToGORMManual(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "kept", "approved":
		return "approved"
	case "excluded", "rejected":
		return "rejected"
	case "unsure":
		return "unsure"
	case "pending":
		return "pending"
	default:
		return ""
	}
}

// mapGORMToLegacyManual 映射GORM转换为legacymanual。
func mapGORMToLegacyManual(status string) string {
	switch status {
	case "approved":
		return "kept"
	case "rejected":
		return "excluded"
	case "unsure":
		return "unsure"
	default:
		return "pending"
	}
}

// mapLegacyToGORMMachine 映射legacy转换为GORMmachine。
func mapLegacyToGORMMachine(decision string) string {
	switch strings.ToLower(strings.TrimSpace(decision)) {
	case "passed":
		return "passed"
	case "excluded", "rejected":
		return "rejected"
	case "insufficient":
		return "insufficient"
	case "pending", "unscreened":
		return "pending"
	default:
		return ""
	}
}

// mapGORMToLegacyMachine 映射GORM转换为legacymachine。
func mapGORMToLegacyMachine(result string) string {
	switch result {
	case "passed":
		return "passed"
	case "rejected":
		return "excluded"
	case "insufficient":
		return "insufficient"
	default:
		return "pending"
	}
}

// gormItemToObject 在基础设施层处理条目转换为对象。
func gormItemToObject(d gormrepo.ScreeningItemWithDetails) Object {
	it := d.Item
	var reasons any = []any{}
	if len(it.MachineReasons) > 0 {
		var parsed any
		if json.Unmarshal(it.MachineReasons, &parsed) == nil {
			reasons = parsed
		}
	}
	metrics := make([]Object, 0, len(d.MonthlyMetrics))
	for _, m := range d.MonthlyMetrics {
		metrics = append(metrics, gormMonthlyToObject(m))
	}

	var activeProfit any
	var profitOutput any
	if d.ActiveProfitCalc != nil {
		activeProfit = gormProfitToObject(*d.ActiveProfitCalc)
		profitOutput = Object{
			"state":          "complete",
			"profit_usd":     fmt.Sprintf("%.2f", d.ActiveProfitCalc.EstimatedProfit),
			"margin":         fmt.Sprintf("%.4f", d.ActiveProfitCalc.ProfitMargin),
			"commission_usd": fmt.Sprintf("%.2f", d.ActiveProfitCalc.ReferralFee),
			"fba_fee_usd":    fmt.Sprintf("%.2f", d.ActiveProfitCalc.FulfillmentFee),
			"ref_stat_month": d.ActiveProfitCalc.RefStatMonth,
			"selling_price":  fmt.Sprintf("%.2f", d.ActiveProfitCalc.SellingPrice),
			"purchase_cost":  fmt.Sprintf("%.2f", d.ActiveProfitCalc.PurchaseCost),
			"first_leg_cost": fmt.Sprintf("%.2f", d.ActiveProfitCalc.FirstLegFreight),
			"ads_other_cost": fmt.Sprintf("%.2f", d.ActiveProfitCalc.AdsAndOtherCost),
		}
	}

	var latestStatMonth any
	if len(d.MonthlyMetrics) > 0 {
		latestStatMonth = d.MonthlyMetrics[0].StatMonth
	}

	var reviewedAt any
	if it.ReviewedAt != nil {
		reviewedAt = it.ReviewedAt.UTC().Format(time.RFC3339Nano)
	}

	familyCount := 1
	if it.IsParent && it.ChildCount > 0 {
		familyCount = it.ChildCount + 1
	}

	out := Object{
		"id":                     strconv.FormatUint(it.ID, 10),
		"asin":                   it.ASIN,
		"parent_asin":            nullableString(it.ParentASIN),
		"is_parent":              it.IsParent,
		"child_count":            it.ChildCount,
		"family_count":           familyCount,
		"marketplace":            "US",
		"title":                  it.TitleEn,
		"title_zh":               it.TitleZh,
		"brand":                  it.Brand,
		"brand_category":         it.BrandCategory,
		"category":               it.CategoryZh,
		"category_path":          it.CategoryPath,
		"image_url":              it.ImageURL,
		"listing_date":           it.ListingPeriod,
		"price_usd":              fmt.Sprintf("%.2f", it.LatestPrice),
		"latest_price":           it.LatestPrice,
		"currency":               it.Currency,
		"monthly_sales":          it.LatestSales,
		"reported_monthly_sales": it.LatestSales,
		"display_child_sales":    it.ChildSales,
		"rating":                 fmt.Sprintf("%.2f", it.Rating),
		"review_count":           it.ReviewCount,
		"product_dimensions":     it.ItemDimensions,
		"package_dimensions":     it.PackageDimensions,
		"weight_g":               it.NetWeightGrams,
		"package_weight_g":       it.GrossWeightGrams,
		"decision":               mapGORMToLegacyMachine(it.MachineResult),
		"machine_result":         it.MachineResult,
		"reasons":                reasons,
		"review_status":          mapGORMToLegacyManual(it.ManualStatus),
		"has_research":           it.HasResearch,
		"research_status":        it.ResearchStatus,
		"research_note":          strings.TrimSpace(it.ResearchNote),
		"manual_status":          it.ManualStatus,
		"review_reason":          "",
		"review_note":            it.ManualNote,
		"reviewed_by":            it.ReviewedBy,
		"reviewed_at":            reviewedAt,
		"profit_calc_status":     it.ProfitCalcStatus,
		"latest_calc_id":         it.LatestCalcID,
		"profit_margin":          it.ProfitMargin,
		"estimated_profit":       it.EstimatedProfit,
		"profit_output":          profitOutput,
		"active_profit_calc":     activeProfit,
		"stat_month":             latestStatMonth,
		"monthly_metrics":        metrics,
		"data_revision":          1,
		"review_revision":        1,
		"created_at":             it.CreatedAt.UTC().Format(time.RFC3339Nano),
		"updated_at":             it.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}
	var source Object
	if len(it.SourceData) > 0 && json.Unmarshal(it.SourceData, &source) == nil {
		mutable := map[string]bool{"id": true, "created_at": true, "updated_at": true, "review_status": true, "manual_status": true, "review_note": true, "reviewed_by": true, "reviewed_at": true, "decision": true, "machine_result": true, "reasons": true, "parent_asin": true, "is_parent": true, "child_count": true, "family_count": true, "active_profit_calc": true, "profit_output": true, "profit_calc_status": true, "latest_calc_id": true, "profit_margin": true, "estimated_profit": true, "data_revision": true, "review_revision": true, "has_research": true, "research_status": true, "research_note": true}
		// 规范化业务列有非空值时优先以数据库列为准，避免旧 SourceData 投影覆盖已更新字段
		if strings.TrimSpace(it.TitleEn) != "" {
			mutable["title"] = true
		}
		if strings.TrimSpace(it.Brand) != "" {
			mutable["brand"] = true
		}
		if strings.TrimSpace(it.ImageURL) != "" {
			mutable["image_url"] = true
		}
		if strings.TrimSpace(it.ListingPeriod) != "" {
			mutable["listing_date"] = true
		}
		if it.LatestPrice > 0 {
			mutable["price_usd"] = true
			mutable["latest_price"] = true
		}
		if it.Rating > 0 {
			mutable["rating"] = true
		}
		if it.ReviewCount > 0 {
			mutable["review_count"] = true
		}
		if strings.TrimSpace(it.ItemDimensions) != "" {
			mutable["product_dimensions"] = true
		}
		if strings.TrimSpace(it.PackageDimensions) != "" {
			mutable["package_dimensions"] = true
		}
		if it.NetWeightGrams > 0 {
			mutable["weight_g"] = true
		}
		if it.GrossWeightGrams > 0 {
			mutable["package_weight_g"] = true
		}
		for key, value := range source {
			if key != "source_monthly_history" && key != "source_family_rank" && !mutable[key] {
				out[key] = value
			}
		}
	}
	if it.ManualReason != nil {
		out["review_reason"] = *it.ManualReason
	}
	var profitSource Object
	if json.Unmarshal(it.ProfitSourceData, &profitSource) == nil {
		out["profit_source"] = profitSource["profit_source"]
	}

	if out["price_usd"] == nil {
		if specs, ok := source["specs"].(map[string]any); ok {
			if legacy, ok := specs["legacy_site_snapshot"].(map[string]any); ok {
				if original, ok := legacy["p"].(map[string]any); ok {
					if price := parseFloatAny(original["price"]); price > 0 {
						out["price_usd"] = fmt.Sprintf("%.2f", price)
						out["price_source"] = "legacy_import_snapshot"
					}
				}
			}
		}
	}
	return out
}

// gormMonthlyToObject 在基础设施层处理月度时序转换为对象。
func gormMonthlyToObject(m model.ScreeningItemMonthlyMetric) Object {
	return Object{
		"id":                  strconv.FormatUint(m.ID, 10),
		"product_id":          strconv.FormatUint(m.ItemID, 10),
		"asin":                m.ASIN,
		"parent_asin":         nullableString(m.ParentASIN),
		"stat_month":          m.StatMonth,
		"price_usd":           fmt.Sprintf("%.2f", m.SellingPrice),
		"selling_price":       m.SellingPrice,
		"currency":            m.Currency,
		"monthly_sales":       m.MonthlySales,
		"display_child_sales": m.ChildSales,
		"bsr_rank":            m.BSRRank,
		"source_task_id":      m.SourceTaskID,
		"created_at":          m.CreatedAt.UTC().Format(time.RFC3339Nano),
		"updated_at":          m.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}
}

// gormProfitToObject 在基础设施层处理利润转换为对象。
func gormProfitToObject(c model.ProfitCalculation) Object {
	out := Object{
		"id":                strconv.FormatUint(c.ID, 10),
		"product_id":        strconv.FormatUint(c.ItemID, 10),
		"asin":              c.ASIN,
		"version":           c.Version,
		"is_active":         c.IsActive,
		"ref_stat_month":    c.RefStatMonth,
		"selling_price":     c.SellingPrice,
		"purchase_cost":     c.PurchaseCost,
		"first_leg_freight": c.FirstLegFreight,
		"referral_fee":      c.ReferralFee,
		"fulfillment_fee":   c.FulfillmentFee,
		"ads_and_other":     c.AdsAndOtherCost,
		"profit_margin":     c.ProfitMargin,
		"estimated_profit":  c.EstimatedProfit,
		"currency":          c.Currency,
		"calculated_by":     c.CalculatedBy,
		"stale":             !c.IsActive,
		"output": Object{
			"state":      "complete",
			"profit_usd": fmt.Sprintf("%.2f", c.EstimatedProfit),
			"margin":     fmt.Sprintf("%.4f", c.ProfitMargin),
		},
		"created_at": c.CreatedAt.UTC().Format(time.RFC3339Nano),
		"updated_at": c.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}
	var source Object
	if json.Unmarshal(c.SourceData, &source) == nil {
		for key, value := range source {
			out[key] = value
		}
	}
	out["id"] = strconv.FormatUint(c.ID, 10)
	out["product_id"] = strconv.FormatUint(c.ItemID, 10)
	out["created_at"] = c.CreatedAt.UTC().Format(time.RFC3339Nano)
	out["revision"] = c.Version
	return out
}

// buildGORMScreeningFilter 构建GORM初筛筛选条件。
func buildGORMScreeningFilter(params url.Values) gormrepo.ScreeningFilter {
	page, pageSize := queryPage(params)
	f := gormrepo.ScreeningFilter{
		Keyword:          params.Get("q"),
		BrandCategory:    params.Get("brand_category"),
		Trademark:        params.Get("trademark"),
		MachineResult:    mapLegacyToGORMMachine(params.Get("machine")),
		ManualStatus:     mapLegacyToGORMManual(params.Get("review_status")),
		ResearchStatus:   params.Get("research_status"),
		ProfitCalcStatus: params.Get("profit_calc_status"),
		ParentOnly:       params.Get("show_merged") != "true",
		ParentASIN:       params.Get("parent_asin"),
		StatMonth:        normalizeQueryMonth(params.Get("stat_month")),
		RecentMonths:     12,
		Page:             page,
		PageSize:         pageSize,
	}
	if v := params.Get("min_price"); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			f.MinPrice = &n
		}
	}
	if v := params.Get("max_price"); v != "" {
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			f.MaxPrice = &n
		}
	}
	if v := params.Get("child_sales_min"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			if f.StatMonth != "" {
				f.MinMonthlySales = &n
			} else {
				f.MinSales = &n
			}
		}
	}
	if v := params.Get("min_sales"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			f.MinSales = &n
		}
	}
	if v := params.Get("max_sales"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			f.MaxSales = &n
		}
	}
	sortParam := params.Get("sort")
	if sortParam == "" {
		f.SortBy = "updated_at"
		f.SortDesc = true
	} else {
		if strings.HasPrefix(sortParam, "-") {
			f.SortDesc = true
			sortParam = strings.TrimPrefix(sortParam, "-")
		}
		sortMap := map[string]string{
			"price_usd":     "latest_price",
			"latest_price":  "latest_price",
			"monthly_sales": "latest_sales",
			"latest_sales":  "latest_sales",
			"rating":        "rating",
			"review_count":  "review_count",
			"updated_at":    "updated_at",
			"created_at":    "created_at",
			"asin":          "asin",
			"profit_usd":    "estimated_profit",
			"margin":        "profit_margin",
		}
		if mapped, ok := sortMap[sortParam]; ok {
			f.SortBy = mapped
		} else {
			f.SortBy = "updated_at"
		}
	}
	return f
}

// NormalizeQueryMonth 归一化查询参数月份。
func NormalizeQueryMonth(raw string) string { return normalizeQueryMonth(raw) }

// normalizeQueryMonth 归一化查询参数月份。
func normalizeQueryMonth(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 7 {
		return s[:7]
	}
	return s
}

// itemFamilyKey 在基础设施层处理条目父子体家族键。
func itemFamilyKey(id uint64, parentASIN string) string {
	if p := strings.TrimSpace(parentASIN); p != "" {
		return "parent:" + p
	}
	return "product:" + strconv.FormatUint(id, 10)
}

// stripLegacySnapshotFromSpecs 在基础设施层处理striplegacy快照从specs。
func stripLegacySnapshotFromSpecs(obj Object) {
	specs, ok := obj["specs"].(map[string]any)
	if !ok {
		return
	}
	legacyRaw, hasLegacy := specs["legacy_site_snapshot"]
	if !hasLegacy {
		return
	}
	slimSpecs := make(map[string]any, len(specs))
	for k, v := range specs {
		if k != "legacy_site_snapshot" {
			slimSpecs[k] = v
		}
	}
	// 剥离大体积 legacy_site_snapshot 前，将 trademark_class 提升到 specs.trademark_class，避免前端商标展示回退为“待核实”。
	if strings.TrimSpace(str(slimSpecs["trademark_class"])) == "" {
		if legacy, ok := legacyRaw.(map[string]any); ok {
			if p, ok := legacy["p"].(map[string]any); ok {
				if tc := strings.TrimSpace(str(p["trademark_class"])); tc != "" {
					slimSpecs["trademark_class"] = tc
				}
			}
		}
	}
	obj["specs"] = slimSpecs
}

// slimListProductObject 在基础设施层处理slim列表商品对象。
func slimListProductObject(obj Object) Object {
	delete(obj, "monthly_metrics")
	delete(obj, "profit_source")
	delete(obj, "active_profit_calc")
	stripLegacySnapshotFromSpecs(obj)
	return obj
}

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
		if err := s.gormAttachFamilies(ctx, wsID, items); err != nil {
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
	if len(pageIDs) > 0 {
		var fullItems []model.ScreeningItem
		if err := gdb.Scopes(gormrepo.ScreeningJoined(wsID)).
			Where("products.id IN ?", pageIDs).
			Find(&fullItems).Error; err != nil {
			return nil, err
		}
		for _, it := range fullItems {
			fullByID[it.ID] = it
		}
	}

	metricsByItem, err := s.gormStore.MonthlyMetrics().ListByItemIDs(ctx, wsID, pageIDs)
	if err != nil {
		return nil, err
	}
	profitsByItem, err := s.gormStore.ProfitCalcs().GetActiveByItemIDs(ctx, wsID, pageIDs)
	if err != nil {
		return nil, err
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
	if err := s.gormAttachFamilies(ctx, wsID, items); err != nil {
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
	months, err := s.gormStore.MonthlyMetrics().ListDistinctMonths(ctx, wsID)
	if err != nil {
		return nil, err
	}
	gdb := s.gormStore.DB().WithContext(ctx)
	items := make([]Object, 0, len(months))
	for _, month := range months {
		var count int64
		if err := gdb.Model(&model.ProductMonthlyMetric{}).
			Scopes(gormrepo.WithWorkspace(wsID)).
			Where("marketplace = ? AND stat_month = ?", "US", month).
			Count(&count).Error; err != nil {
			return nil, err
		}
		items = append(items, Object{
			"stat_month":  month,
			"period_type": "calendar_month",
			"source_type": "mysql_gorm",
			"products":    count,
		})
	}
	return Object{"items": items}, nil
}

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
	items := make([]Object, 0, len(rows))
	for _, m := range rows {
		items = append(items, gormMonthlyToObject(m))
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

// screeningReviewReason 旧商品仅回读导入时的原因，不从补充备注猜测原因。
func screeningReviewReason(it model.ScreeningItem) string {
	if it.ManualReason != nil {
		return *it.ManualReason
	}
	var source struct {
		Reason string `json:"review_reason"`
	}
	if json.Unmarshal(it.SourceData, &source) != nil {
		return ""
	}
	return source.Reason
}
