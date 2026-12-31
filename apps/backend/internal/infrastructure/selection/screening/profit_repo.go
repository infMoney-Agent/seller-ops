package infrastructure

import (
	"context"
	"encoding/json"
	"math/big"
	"net/url"
	"seller-ops/backend/internal/model"
	"seller-ops/backend/internal/storage/gormrepo"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/sync/errgroup"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// gormProfitItem 在基础设施层处理利润条目。
func gormProfitItem(d gormrepo.ScreeningItemWithDetails) Object {
	out := gormItemToObject(d)
	var source Object
	if json.Unmarshal(d.Item.ProfitSourceData, &source) == nil {
		for _, key := range []string{"scenario", "scenario_stale", "imported_fees", "profit_source"} {
			out[key] = source[key]
		}
	}
	if calc := d.ActiveProfitCalc; calc != nil && len(calc.SourceData) > 0 {
		scenario := gormProfitToObject(*calc)
		out["scenario"] = scenario
		out["scenario_stale"] = false
		out["profit_output"] = scenario["output"]
	}
	out["family_rank"] = d.Item.SourceFamilyRank
	key := "parent:" + d.Item.ParentASIN
	if d.Item.ParentASIN == "" {
		key = "item:" + str(out["id"])
	}
	out["family_key"] = key
	delete(out, "monthly_metrics")
	delete(out, "active_profit_calc")
	stripLegacySnapshotFromSpecs(out)
	return out
}

// gormProfitProductsUsecase 在基础设施层处理利润商品列表用例。
func (s *service) gormProfitProductsUsecase(ctx context.Context, a identity, params url.Values) (any, error) {
	ws, err := s.resolveWorkspaceID(ctx, a)
	if err != nil {
		return nil, err
	}
	grouped := params.Get("group_by_parent") == "true"
	includeChildren := grouped && params.Get("include_family_items") != "0"
	if v := params.Get("group_by_parent"); v != "" && v != "true" && v != "false" {
		return nil, invalid("父体分组参数无效")
	}
	completion := params.Get("completion")
	if completion != "" && completion != "complete" && completion != "incomplete" {
		return nil, invalid("不支持的填写状态")
	}
	f := buildGORMScreeningFilter(params)
	f.ParentOnly = false
	f.ManualStatus = "approved"
	f.PageSize = 200
	f.Page = 1
	f.SortBy = "id"
	f.SortDesc = false
	focus, selected := params.Get("product_id"), params.Get("selected_ids")
	selectedSet := map[uint64]bool{}
	if selected != "" {
		parts := strings.Split(selected, ",")
		if len(parts) > 100 {
			return nil, invalid("最多选择100个商品")
		}
		for _, part := range parts {
			id, e := parseUintID(part)
			if e != nil {
				return nil, e
			}
			selectedSet[id] = true
			f.ItemIDs = append(f.ItemIDs, id)
		}
	}
	if focus != "" {
		id, e := parseUintID(focus)
		if e != nil {
			return nil, e
		}
		f.ItemIDs = []uint64{id}
	}
	if focus != "" || selected != "" {
		f.ManualStatus = ""
	}
	var excludeAnchorID uint64
	if family := params.Get("family_product_id"); family != "" {
		id, e := parseUintID(family)
		if e != nil {
			return nil, e
		}
		anchor, e := s.gormStore.Screening().GetByID(ctx, ws, id)
		if e != nil {
			return nil, e
		}
		if params.Get("group_by_parent") == "false" {
			excludeAnchorID = id
		}
		if anchor.ParentASIN == "" {
			if excludeAnchorID == id {
				f.ItemIDs = nil
				return Object{
					"items":               []Object{},
					"page":                1,
					"page_size":           100,
					"total":               0,
					"product_total":       0,
					"referral_categories": referralOptions(),
				}, nil
			}
			f.ItemIDs = []uint64{id}
		} else {
			f.ParentASIN = anchor.ParentASIN
		}
	}
	field := params.Get("sort")
	direction := "ASC"
	if field == "" {
		field = "updated_at"
		direction = "DESC"
	}
	if strings.HasPrefix(field, "-") {
		field = strings.TrimPrefix(field, "-")
		direction = "DESC"
	}
	allowed := map[string]bool{"updated_at": true, "asin": true, "price_usd": true, "monthly_sales": true, "fba_fee_usd": true, "storage_usd": true, "freight_cny": true, "freight_rate_cny_per_kg": true, "purchase_cny": true, "commission_rate": true, "profit_cny": true, "margin": true, "volumetric_weight_kg": true, "billable_weight_kg": true, "commission_usd": true}
	if !allowed[field] {
		return nil, invalid("不支持的利润排序字段")
	}

	page, size := queryPage(params)
	gdb := s.gormStore.DB().WithContext(ctx)
	if p := strings.TrimSpace(f.ParentASIN); p != "" {
		// 拆分为两次单列索引查询（idx_prod_ws_parent + uk_prod_ws_mkt_asin）再按主键 ID IN 过滤，
		// 避免 (parent_asin = ? OR asin = ?) ORDER BY products.id 触发全工作区扫表与大 JSON 回表。
		var byParentIDs, byASINIDs []uint64
		if err := gdb.Model(&model.Product{}).
			Scopes(gormrepo.ScreeningProductScope(ws)).
			Where("parent_asin = ?", p).
			Pluck("id", &byParentIDs).Error; err != nil {
			return nil, err
		}
		if err := gdb.Model(&model.Product{}).
			Scopes(gormrepo.ScreeningProductScope(ws)).
			Where("asin = ?", p).
			Pluck("id", &byASINIDs).Error; err != nil {
			return nil, err
		}
		matchedSet := make(map[uint64]bool, len(byParentIDs)+len(byASINIDs))
		for _, id := range byParentIDs {
			if id != excludeAnchorID {
				matchedSet[id] = true
			}
		}
		for _, id := range byASINIDs {
			if id != excludeAnchorID {
				matchedSet[id] = true
			}
		}
		if len(f.ItemIDs) > 0 {
			intersect := make([]uint64, 0, len(f.ItemIDs))
			for _, id := range f.ItemIDs {
				if matchedSet[id] {
					intersect = append(intersect, id)
				}
			}
			f.ItemIDs = intersect
		} else {
			merged := make([]uint64, 0, len(matchedSet))
			for id := range matchedSet {
				merged = append(merged, id)
			}
			f.ItemIDs = merged
		}
		f.ParentASIN = ""
		if len(f.ItemIDs) == 0 {
			return Object{
				"items":               []Object{},
				"page":                page,
				"page_size":           size,
				"total":               0,
				"product_total":       0,
				"referral_categories": referralOptions(),
			}, nil
		}
	}
	filterScopes := []func(*gorm.DB) *gorm.DB{
		gormrepo.ScreeningJoinedFrom(ws),
		func(db *gorm.DB) *gorm.DB {
			if len(f.ItemIDs) == 0 {
				return db
			}
			return db.Where("products.id IN ?", f.ItemIDs)
		},
		gormrepo.WithKeyword(f.Keyword),
		gormrepo.WithBrandCategory(f.BrandCategory),
		gormrepo.WithTrademark(f.Trademark),
		gormrepo.WithMachineResult(f.MachineResult),
		gormrepo.WithManualStatus(f.ManualStatus),
		gormrepo.WithProfitCalcStatus(f.ProfitCalcStatus),
		gormrepo.WithPriceRange(f.MinPrice, f.MaxPrice),
		gormrepo.WithSalesRange(f.MinSales, f.MaxSales),
		gormrepo.WithParentFold(false, f.ParentASIN),
		gormrepo.WithMonthlyMetricFilter(ws, f.StatMonth, f.MinMonthlySales, f.MaxMonthlySales, f.MinMonthlyPrice, f.MaxMonthlyPrice),
	}

	// 快速路径：未按填写完成度过滤且排序字段为 updated_at / asin 时，仅拉轻量字段完成分组、排序与分页，再仅为当前页（≤50条）及每个父体前100个子体加载大 JSON 与利润计算。
	if completion == "" && (field == "updated_at" || field == "asin") {
		var light []model.ScreeningItem
		if err := gdb.
			Scopes(filterScopes...).
			Select("products.id", "products.asin", "products.parent_asin", "products.source_family_rank", "products.updated_at", "products.child_sales").
			Find(&light).Error; err != nil {
			return nil, err
		}
		if selected != "" {
			kept := light[:0]
			for _, it := range light {
				if selectedSet[it.ID] {
					kept = append(kept, it)
				}
			}
			light = kept
		}
		productTotal := len(light)

		type lightMember struct {
			id         uint64
			childSales *int
		}
		type lightEntry struct {
			item        model.ScreeningItem
			familyKey   string
			familyCount int
		}
		entries := make([]lightEntry, 0, len(light))
		membersByKey := map[string][]lightMember{}
		if grouped {
			repByKey := make(map[string]int, len(light))
			for _, it := range light {
				key := "parent:" + it.ParentASIN
				if it.ParentASIN == "" {
					key = "item:" + strconv.FormatUint(it.ID, 10)
				}
				membersByKey[key] = append(membersByKey[key], lightMember{id: it.ID, childSales: it.ChildSales})
				if idx, ok := repByKey[key]; ok {
					entries[idx].familyCount++
					if it.SourceFamilyRank < entries[idx].item.SourceFamilyRank {
						entries[idx].item = it
					}
				} else {
					repByKey[key] = len(entries)
					entries = append(entries, lightEntry{item: it, familyKey: key, familyCount: 1})
				}
			}
		} else {
			for _, it := range light {
				entries = append(entries, lightEntry{item: it, familyCount: 1})
			}
		}

		sort.SliceStable(entries, func(i, j int) bool {
			a, b := entries[i].item, entries[j].item
			var cmp int
			if field == "asin" {
				cmp = strings.Compare(a.ASIN, b.ASIN)
			} else {
				if a.UpdatedAt.Before(b.UpdatedAt) {
					cmp = -1
				} else if a.UpdatedAt.After(b.UpdatedAt) {
					cmp = 1
				}
			}
			if cmp == 0 {
				return strconv.FormatUint(a.ID, 10) < strconv.FormatUint(b.ID, 10)
			}
			if direction == "DESC" {
				return cmp > 0
			}
			return cmp < 0
		})

		total := len(entries)
		start := (page - 1) * size
		if start > total {
			start = total
		}
		end := start + size
		if end > total {
			end = total
		}
		pageEntries := entries[start:end]

		// 提前按销量排序并截断每个父体最多前 100 个子体，避免加载并测算不展示的子体
		topChildIDsByKey := make(map[string][]uint64, len(pageEntries))
		fetchIDSet := make(map[uint64]bool, len(pageEntries)*2)
		fetchIDs := make([]uint64, 0, len(pageEntries)*2)
		for _, e := range pageEntries {
			if !fetchIDSet[e.item.ID] {
				fetchIDSet[e.item.ID] = true
				fetchIDs = append(fetchIDs, e.item.ID)
			}
			if includeChildren && e.familyCount > 1 {
				rawMembers := membersByKey[e.familyKey]
				candidates := make([]lightMember, 0, len(rawMembers))
				for _, m := range rawMembers {
					if m.id != e.item.ID {
						candidates = append(candidates, m)
					}
				}
				sort.SliceStable(candidates, func(i, j int) bool {
					a, b := candidates[i].childSales, candidates[j].childSales
					if a == nil || b == nil {
						if a == nil && b != nil {
							return false
						}
						if a != nil && b == nil {
							return true
						}
					} else if *a != *b {
						return *a > *b
					}
					return strconv.FormatUint(candidates[i].id, 10) < strconv.FormatUint(candidates[j].id, 10)
				})
				if len(candidates) > 100 {
					candidates = candidates[:100]
				}
				childIDs := make([]uint64, 0, len(candidates))
				for _, m := range candidates {
					childIDs = append(childIDs, m.id)
					if !fetchIDSet[m.id] {
						fetchIDSet[m.id] = true
						fetchIDs = append(fetchIDs, m.id)
					}
				}
				topChildIDsByKey[e.familyKey] = childIDs
			}
		}
		fullByID := make(map[uint64]model.ScreeningItem, len(fetchIDs))
		var (
			fullItems     []model.ScreeningItem
			metricsByItem map[uint64][]model.ProductMonthlyMetric
			profitsByItem map[uint64]model.ProfitCalculation
		)
		eg, egCtx := errgroup.WithContext(ctx)
		if len(fetchIDs) > 0 {
			eg.Go(func() error {
				return s.gormStore.DB().WithContext(egCtx).
					Scopes(gormrepo.ScreeningJoined(ws)).
					Where("products.id IN ?", fetchIDs).
					Find(&fullItems).Error
			})
		}
		eg.Go(func() error {
			var err error
			metricsByItem, err = s.gormStore.MonthlyMetrics().ListByItemIDs(egCtx, ws, fetchIDs)
			return err
		})
		eg.Go(func() error {
			var err error
			profitsByItem, err = s.gormStore.ProfitCalcs().GetActiveByItemIDs(egCtx, ws, fetchIDs)
			return err
		})
		if err := eg.Wait(); err != nil {
			return nil, err
		}
		for _, it := range fullItems {
			fullByID[it.ID] = it
		}

		buildProfitObj := func(id uint64) (Object, bool) {
			full, ok := fullByID[id]
			if !ok {
				return nil, false
			}
			var activeCalc *model.ProfitCalculation
			if c, ok := profitsByItem[full.ID]; ok {
				cp := c
				activeCalc = &cp
			}
			obj := gormProfitItem(gormrepo.ScreeningItemWithDetails{
				Item:             full,
				MonthlyMetrics:   metricsByItem[full.ID],
				ActiveProfitCalc: activeCalc,
			})
			delete(obj, "family_key")
			delete(obj, "family_rank")
			return obj, true
		}

		pageItems := make([]Object, 0, len(pageEntries))
		allObjects := make([]Object, 0, len(fetchIDs))
		for _, e := range pageEntries {
			obj, ok := buildProfitObj(e.item.ID)
			if !ok {
				continue
			}
			obj["family_count"] = e.familyCount
			allObjects = append(allObjects, obj)
			if includeChildren && e.familyCount > 1 {
				childIDs := topChildIDsByKey[e.familyKey]
				children := make([]Object, 0, len(childIDs))
				for _, mid := range childIDs {
					child, ok := buildProfitObj(mid)
					if !ok {
						continue
					}
					child["family_count"] = 1
					children = append(children, child)
					allObjects = append(allObjects, child)
				}
				obj["family_items"] = children
			}
			pageItems = append(pageItems, obj)
		}
		populateProfitRows(allObjects)
		return Object{
			"items":               pageItems,
			"page":                page,
			"page_size":           size,
			"total":               total,
			"product_total":       productTotal,
			"referral_categories": referralOptions(),
		}, nil
	}

	// 计算排序或按填写状态过滤路径：一次性批量加载，避免多轮分页循环
	var allItems []model.ScreeningItem
	if err := gdb.
		Scopes(filterScopes...).
		Select(gormrepo.ScreeningSelectColumns).
		Clauses(clause.OrderBy{Columns: []clause.OrderByColumn{{Column: clause.Column{Table: "products", Name: "id"}}}}).
		Find(&allItems).Error; err != nil {
		return nil, err
	}
	allIDs := make([]uint64, 0, len(allItems))
	for _, it := range allItems {
		if selected != "" && !selectedSet[it.ID] {
			continue
		}
		allIDs = append(allIDs, it.ID)
	}
	metricsByItem, err := s.gormStore.MonthlyMetrics().ListByItemIDs(ctx, ws, allIDs)
	if err != nil {
		return nil, err
	}
	profitsByItem, err := s.gormStore.ProfitCalcs().GetActiveByItemIDs(ctx, ws, allIDs)
	if err != nil {
		return nil, err
	}
	items := make([]Object, 0, len(allIDs))
	for _, it := range allItems {
		if selected != "" && !selectedSet[it.ID] {
			continue
		}
		var activeCalc *model.ProfitCalculation
		if c, ok := profitsByItem[it.ID]; ok {
			cp := c
			activeCalc = &cp
		}
		items = append(items, gormProfitItem(gormrepo.ScreeningItemWithDetails{
			Item:             it,
			MonthlyMetrics:   metricsByItem[it.ID],
			ActiveProfitCalc: activeCalc,
		}))
	}
	populateProfitRows(items)
	if completion != "" {
		filtered := []Object{}
		for _, it := range items {
			output, _ := it["preview_output"].(map[string]any)
			if str(output["state"]) == completion {
				filtered = append(filtered, it)
			}
		}
		items = filtered
	}
	productTotal := len(items)
	var membersByKey map[string][]Object
	if grouped {
		representatives := map[string]Object{}
		counts := map[string]int{}
		membersByKey = map[string][]Object{}
		for _, it := range items {
			key := str(it["family_key"])
			counts[key]++
			membersByKey[key] = append(membersByKey[key], it)
			old := representatives[key]
			if old == nil || integer(it["family_rank"]) < integer(old["family_rank"]) {
				representatives[key] = it
			}
		}
		items = []Object{}
		for key, it := range representatives {
			it["family_count"] = counts[key]
			items = append(items, it)
		}
	} else {
		for _, it := range items {
			it["family_count"] = 1
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		left, right := items[i], items[j]
		cmp := 0
		if field == "updated_at" || field == "asin" {
			cmp = strings.Compare(str(left[field]), str(right[field]))
		} else {
			a, b := gormProfitSortValue(left, field), gormProfitSortValue(right, field)
			if a == nil || b == nil {
				if a == nil && b != nil {
					return false
				}
				if a != nil && b == nil {
					return true
				}
			} else {
				cmp = a.Cmp(b)
			}
		}
		if cmp == 0 {
			return str(left["id"]) < str(right["id"])
		}
		if direction == "DESC" {
			return cmp > 0
		}
		return cmp < 0
	})
	total := len(items)
	start := (page - 1) * size
	if start > total {
		start = total
	}
	end := start + size
	if end > total {
		end = total
	}
	for _, it := range items[start:end] {
		key := str(it["family_key"])
		if includeChildren && integer(it["family_count"]) > 1 {
			repID := str(it["id"])
			children := []Object{}
			for _, member := range membersByKey[key] {
				if str(member["id"]) == repID {
					continue
				}
				child := Object{}
				for k, v := range member {
					if k == "family_key" || k == "family_rank" {
						continue
					}
					child[k] = v
				}
				child["family_count"] = 1
				children = append(children, child)
			}
			sort.SliceStable(children, func(i, j int) bool {
				a, b := gormProfitSortValue(children[i], "monthly_sales"), gormProfitSortValue(children[j], "monthly_sales")
				if a == nil || b == nil {
					if a == nil && b != nil {
						return false
					}
					if a != nil && b == nil {
						return true
					}
				} else if cmp := a.Cmp(b); cmp != 0 {
					return cmp > 0
				}
				return str(children[i]["id"]) < str(children[j]["id"])
			})
			if len(children) > 100 {
				children = children[:100]
			}
			it["family_items"] = children
		}
		delete(it, "family_key")
		delete(it, "family_rank")
	}
	return Object{"items": items[start:end], "page": page, "page_size": size, "total": total, "product_total": productTotal, "referral_categories": referralOptions()}, nil
}

// gormProfitSortValue 在基础设施层处理利润排序值。
func gormProfitSortValue(it Object, field string) *big.Rat {
	if field == "price_usd" {
		in, _ := it["draft_inputs"].(map[string]any)
		v, ok := new(big.Rat).SetString(str(in["sale_price_usd"]))
		if ok {
			return v
		}
		return nil
	}
	if field == "monthly_sales" {
		v, ok := new(big.Rat).SetString(str(it["display_child_sales"]))
		if ok {
			return v
		}
		return nil
	}
	return profitRowSortValue(it, field)
}
