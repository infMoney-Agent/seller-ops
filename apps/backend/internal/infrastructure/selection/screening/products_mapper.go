package infrastructure

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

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
		mutable := map[string]bool{"id": true, "created_at": true, "updated_at": true, "category": true, "review_status": true, "manual_status": true, "review_note": true, "reviewed_by": true, "reviewed_at": true, "decision": true, "machine_result": true, "reasons": true, "parent_asin": true, "is_parent": true, "child_count": true, "family_count": true, "active_profit_calc": true, "profit_output": true, "profit_calc_status": true, "latest_calc_id": true, "profit_margin": true, "estimated_profit": true, "data_revision": true, "review_revision": true, "has_research": true, "research_status": true, "research_note": true}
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
