package gormrepo

import (
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"seller-ops/backend/internal/model"
)

// ScreeningSelectColumns 返回初筛商品联合投影所需的全部列（products + product_evaluations + 市场样本聚合调研状态）。
const ScreeningSelectColumns = "products.id, products.created_at, products.updated_at, products.deleted_at, " +
	"products.workspace_id, products.asin, products.parent_asin, products.is_parent, products.child_count, " +
	"products.title_zh, products.title_en, products.brand, products.brand_category, products.category_path, " +
	"products.category_zh, products.image_url, products.listing_period, products.latest_price, products.currency, " +
	"products.latest_sales, products.child_sales, products.rating, products.review_count, " +
	"products.item_dimensions, products.package_dimensions, products.net_weight_grams, products.gross_weight_grams, " +
	"products.last_import_task_id, products.source_data, products.source_family_rank, products.profit_source_data, " +
	"product_evaluations.machine_result, product_evaluations.machine_rule_version, product_evaluations.machine_reasons, " +
	"product_evaluations.manual_status, product_evaluations.manual_reason, product_evaluations.manual_note, product_evaluations.reviewed_by, product_evaluations.reviewed_at, " +
	"CASE WHEN rm.product_id IS NOT NULL THEN 1 ELSE 0 END AS has_research, " +
	"CASE WHEN rm.product_id IS NOT NULL THEN rm.research_status WHEN product_evaluations.linked_rejected_at IS NOT NULL THEN 'rejected' ELSE 'pending' END AS research_status, " +
	"CASE WHEN rm.product_id IS NOT NULL THEN COALESCE(rm.note_summary, '') WHEN product_evaluations.linked_rejected_at IS NOT NULL THEN COALESCE(product_evaluations.linked_rejection_note, '') ELSE '' END AS note_summary, " +
	"product_evaluations.profit_calc_status, product_evaluations.latest_calc_id, product_evaluations.profit_margin, product_evaluations.estimated_profit"

// WithWorkspace 强制注入工作空间隔离条件，杜绝跨空间越权读写。
func WithWorkspace(workspaceID uint64) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		return db.Where(clause.Eq{
			Column: clause.Column{Name: "workspace_id"},
			Value:  workspaceID,
		})
	}
}

const researchMarketAggregateJoinSQL = `LEFT JOIN (
	SELECT
		ri.product_id,
		SUBSTRING_INDEX(
			GROUP_CONCAT(
				COALESCE(rc.status, rs.status)
				ORDER BY (CASE COALESCE(rc.status, rs.status)
					WHEN 'approved' THEN 3
					WHEN 'in_progress' THEN 2
					WHEN 'pending' THEN 2
					WHEN 'rejected' THEN 1
					ELSE 0 END) DESC,
					COALESCE(rc.updated_at, rs.updated_at) DESC
				SEPARATOR ','
			), ',', 1
		) AS research_status,
		SUBSTRING_INDEX(
			GROUP_CONCAT(
				LEFT(COALESCE(rc.note_summary, rs.note_summary), 500)
				ORDER BY (CASE COALESCE(rc.status, rs.status)
					WHEN 'approved' THEN 3
					WHEN 'in_progress' THEN 2
					WHEN 'pending' THEN 2
					WHEN 'rejected' THEN 1
					ELSE 0 END) DESC,
					COALESCE(rc.updated_at, rs.updated_at) DESC
				SEPARATOR 0x1F
			), 0x1F, 1
		) AS note_summary
	FROM research_items AS ri
	JOIN researches AS rs ON rs.id = ri.research_id
		AND rs.workspace_id = ? AND rs.marketplace = ? AND rs.archived_at IS NULL
	LEFT JOIN research_relations AS rr ON rr.active_child_id = rs.id
		AND rr.workspace_id = rs.workspace_id AND rr.marketplace = rs.marketplace
	LEFT JOIN researches AS rc ON rc.id = rr.parent_research_id
		AND rc.workspace_id = rs.workspace_id AND rc.marketplace = rs.marketplace AND rc.archived_at IS NULL
	WHERE ri.removed_at IS NULL
	GROUP BY ri.product_id
) AS rm ON rm.product_id = products.id`

// ScreeningJoinedFrom 构建初筛商品联合表与隔离条件（不含 Select，供自定义投影、Count 与子查询使用，防止覆盖调用方 Select）。
// 只要商品出现在任意有效市场调研的样本池（research_items）中即视为已入调研，多市场按「已通过 > 调研中/待调研 > 已放弃」聚合；
// 无有效市场时以 product_evaluations.linked_rejected_at 判定联动放弃。
func ScreeningJoinedFrom(workspaceID uint64) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		return db.Table("products").
			Joins("INNER JOIN product_evaluations ON product_evaluations.product_id = products.id AND product_evaluations.workspace_id = products.workspace_id AND product_evaluations.marketplace = products.marketplace AND product_evaluations.in_screening = ? AND product_evaluations.deleted_at IS NULL", true).
			Joins(researchMarketAggregateJoinSQL, workspaceID, "US").
			Where("products.workspace_id = ? AND products.marketplace = ? AND products.in_screening = ? AND products.deleted_at IS NULL", workspaceID, "US", true)
	}
}

// ScreeningSlimSelectColumns 返回列表/父子体卡片投影所需列（省略 products.profit_source_data 大 JSON 以减少溢出页 IO）。
const ScreeningSlimSelectColumns = "products.id, products.created_at, products.updated_at, products.deleted_at, " +
	"products.workspace_id, products.asin, products.parent_asin, products.is_parent, products.child_count, " +
	"products.title_zh, products.title_en, products.brand, products.brand_category, products.category_path, " +
	"products.category_zh, products.image_url, products.listing_period, products.latest_price, products.currency, " +
	"products.latest_sales, products.child_sales, products.rating, products.review_count, " +
	"products.item_dimensions, products.package_dimensions, products.net_weight_grams, products.gross_weight_grams, " +
	"products.last_import_task_id, products.source_data, products.source_family_rank, " +
	"product_evaluations.machine_result, product_evaluations.machine_rule_version, product_evaluations.machine_reasons, " +
	"product_evaluations.manual_status, product_evaluations.manual_reason, product_evaluations.manual_note, product_evaluations.reviewed_by, product_evaluations.reviewed_at, " +
	"CASE WHEN rm.product_id IS NOT NULL THEN 1 ELSE 0 END AS has_research, " +
	"CASE WHEN rm.product_id IS NOT NULL THEN rm.research_status WHEN product_evaluations.linked_rejected_at IS NOT NULL THEN 'rejected' ELSE 'pending' END AS research_status, " +
	"CASE WHEN rm.product_id IS NOT NULL THEN COALESCE(rm.note_summary, '') WHEN product_evaluations.linked_rejected_at IS NOT NULL THEN COALESCE(product_evaluations.linked_rejection_note, '') ELSE '' END AS note_summary, " +
	"product_evaluations.profit_calc_status, product_evaluations.latest_calc_id, product_evaluations.profit_margin, product_evaluations.estimated_profit"

// ScreeningJoined 构建初筛商品默认全列投影联合查询（仅用于读取完整 ScreeningItem）。
func ScreeningJoined(workspaceID uint64) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		return db.Scopes(ScreeningJoinedFrom(workspaceID)).Select(ScreeningSelectColumns)
	}
}

// ScreeningJoinedSlim 构建省略 profit_source_data 大 JSON 列的初筛商品联合查询。
func ScreeningJoinedSlim(workspaceID uint64) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		return db.Scopes(ScreeningJoinedFrom(workspaceID)).Select(ScreeningSlimSelectColumns)
	}
}

// ScreeningProductScope 限定 products 表中属于初筛 US 集合的有效记录。
func ScreeningProductScope(workspaceID uint64) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		return db.Where("workspace_id = ? AND marketplace = ? AND in_screening = ?", workspaceID, "US", true)
	}
}

// ScreeningEvalScope 限定 product_evaluations 表中属于初筛 US 集合的有效记录。
func ScreeningEvalScope(workspaceID uint64) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		return db.Where("workspace_id = ? AND marketplace = ? AND in_screening = ?", workspaceID, "US", true)
	}
}

// ExtractSearchASINs 从搜索关键词中提取全部合法的 10 位 ASIN（大写、去重、保序）。
// 按非 ASCII 字母数字边界切分，要求 10 位 token 至少包含 1 位数字，避免将纯字母英文词误判为 ASIN；
// 同时兼容无分隔符拼接的多条 B0 开头 ASIN（如多行粘贴被剥离换行后的情形）。
func ExtractSearchASINs(raw string) []string {
	var out []string
	var seen map[string]struct{}
	add := func(token string) {
		upper := strings.ToUpper(token)
		if seen == nil {
			seen = make(map[string]struct{})
		}
		if _, ok := seen[upper]; ok {
			return
		}
		seen[upper] = struct{}{}
		out = append(out, upper)
	}
	isAlnum := func(b byte) bool {
		return (b >= '0' && b <= '9') || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
	}
	n := len(raw)
	for i := 0; i < n; {
		if !isAlnum(raw[i]) {
			i++
			continue
		}
		j := i + 1
		for j < n && isAlnum(raw[j]) {
			j++
		}
		segLen := j - i
		if segLen == 10 {
			for k := i; k < j; k++ {
				if raw[k] >= '0' && raw[k] <= '9' {
					add(raw[i:j])
					break
				}
			}
		} else if segLen >= 20 && segLen%10 == 0 {
			allB0 := true
			for p := i; p < j; p += 10 {
				if (raw[p] != 'B' && raw[p] != 'b') || raw[p+1] != '0' {
					allB0 = false
					break
				}
			}
			if allB0 {
				for p := i; p < j; p += 10 {
					add(raw[p : p+10])
				}
			}
		}
		i = j
	}
	return out
}

// WithKeyword 按 ASIN（支持多个）、父体 ASIN、中英文标题或品牌做筛选。
func WithKeyword(keyword string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		kw := strings.TrimSpace(keyword)
		if kw == "" {
			return db
		}
		asins := ExtractSearchASINs(kw)
		if len(asins) >= 2 {
			return db.Where("(products.asin IN ? OR products.parent_asin IN ?)", asins, asins)
		}
		pattern := "%" + kw + "%"
		if len(asins) == 1 {
			return db.Where(
				"(products.asin IN ? OR products.parent_asin IN ? OR products.asin LIKE ? OR products.parent_asin LIKE ? OR products.title_zh LIKE ? OR products.title_en LIKE ? OR products.brand LIKE ?)",
				asins, asins, pattern, pattern, pattern, pattern, pattern,
			)
		}
		return db.Where(clause.Or(
			clause.Like{Column: clause.Column{Table: "products", Name: "asin"}, Value: pattern},
			clause.Like{Column: clause.Column{Table: "products", Name: "parent_asin"}, Value: pattern},
			clause.Like{Column: clause.Column{Table: "products", Name: "title_zh"}, Value: pattern},
			clause.Like{Column: clause.Column{Table: "products", Name: "title_en"}, Value: pattern},
			clause.Like{Column: clause.Column{Table: "products", Name: "brand"}, Value: pattern},
		))
	}
}

// TrademarkLabelExpr 提取商品用途商标分类标签：优先读取 specs.trademark_class，
// 其次回退 legacy_site_snapshot.p.trademark_class，最后回退 products.brand_category 列。
const TrademarkLabelExpr = "COALESCE(NULLIF(NULLIF(JSON_UNQUOTE(JSON_EXTRACT(products.source_data,'$.specs.trademark_class')),'null'),''),NULLIF(NULLIF(JSON_UNQUOTE(JSON_EXTRACT(products.source_data,'$.specs.legacy_site_snapshot.p.trademark_class')),'null'),''),NULLIF(products.brand_category,''),'')"

// WithBrandCategory 按商标分类列精确过滤。
func WithBrandCategory(brandCategory string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		v := strings.TrimSpace(brandCategory)
		if v == "" {
			return db
		}
		return db.Where(clause.Eq{Column: clause.Column{Table: "products", Name: "brand_category"}, Value: v})
	}
}

// WithTrademark 按商品用途商标分类（01-34 或 pending）过滤。
func WithTrademark(trademark string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		v := strings.TrimSpace(trademark)
		if v == "" {
			return db
		}
		if v == "pending" {
			return db.Where("("+TrademarkLabelExpr+" = '' OR "+TrademarkLabelExpr+" LIKE ?)", "%待核实%")
		}
		return db.Where(TrademarkLabelExpr+" LIKE ?", "%第"+v+"类%")
	}
}

// WithMachineResult 按机器初筛结论过滤（pending / passed / rejected）。
func WithMachineResult(result string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		v := strings.TrimSpace(result)
		if v == "" {
			return db
		}
		return db.Where(clause.Eq{Column: clause.Column{Table: "product_evaluations", Name: "machine_result"}, Value: v})
	}
}

// WithManualStatus 按人工复核结论过滤（pending / approved / rejected / unsure）。
func WithManualStatus(status string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		v := strings.TrimSpace(status)
		if v == "" {
			return db
		}
		return db.Where(clause.Eq{Column: clause.Column{Table: "product_evaluations", Name: "manual_status"}, Value: v})
	}
}

// WithResearchStatus 按深度调研结论过滤（none / in_progress / approved / rejected）。
// none 匹配不在任何有效市场样本池且无联动放弃标记的商品；in_progress 合并已入调研的 pending 与 in_progress；
// rejected 同时匹配市场样本聚合结论为 rejected 与随主品联动放弃（linked_rejected_at 非空）的商品。
func WithResearchStatus(status string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		switch strings.TrimSpace(status) {
		case "":
			return db
		case "none":
			return db.Where("rm.product_id IS NULL AND product_evaluations.linked_rejected_at IS NULL")
		case "in_progress":
			return db.Where("rm.product_id IS NOT NULL AND rm.research_status IN ?", []string{"pending", "in_progress"})
		case "pending":
			return db.Where("rm.product_id IS NOT NULL AND rm.research_status = ?", "pending")
		case "approved":
			return db.Where("rm.product_id IS NOT NULL AND rm.research_status = ?", "approved")
		case "rejected":
			return db.Where("(rm.product_id IS NOT NULL AND rm.research_status = ?) OR (rm.product_id IS NULL AND product_evaluations.linked_rejected_at IS NOT NULL)", "rejected")
		default:
			return db.Where("CASE WHEN rm.product_id IS NOT NULL THEN rm.research_status WHEN product_evaluations.linked_rejected_at IS NOT NULL THEN 'rejected' ELSE 'pending' END = ?", strings.TrimSpace(status))
		}
	}
}

// WithProfitCalcStatus 按利润测算状态过滤（pending / calculated）。
func WithProfitCalcStatus(status string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		v := strings.TrimSpace(status)
		if v == "" {
			return db
		}
		return db.Where(clause.Eq{Column: clause.Column{Table: "product_evaluations", Name: "profit_calc_status"}, Value: v})
	}
}

// WithPriceRange 按最新售价区间过滤。
func WithPriceRange(minPrice, maxPrice *float64) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		if minPrice != nil {
			db = db.Where(clause.Gte{Column: clause.Column{Table: "products", Name: "latest_price"}, Value: *minPrice})
		}
		if maxPrice != nil {
			db = db.Where(clause.Lte{Column: clause.Column{Table: "products", Name: "latest_price"}, Value: *maxPrice})
		}
		return db
	}
}

// WithSalesRange 按最新销量区间过滤。
func WithSalesRange(minSales, maxSales *int) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		if minSales != nil {
			db = db.Where(clause.Gte{Column: clause.Column{Table: "products", Name: "latest_sales"}, Value: *minSales})
		}
		if maxSales != nil {
			db = db.Where(clause.Lte{Column: clause.Column{Table: "products", Name: "latest_sales"}, Value: *maxSales})
		}
		return db
	}
}

// WithParentFold 控制父子体折叠视图或按指定父体 ASIN 展开子体。
func WithParentFold(parentOnly bool, parentASIN string) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		if p := strings.TrimSpace(parentASIN); p != "" {
			return db.Where(clause.Or(
				clause.Eq{Column: clause.Column{Table: "products", Name: "parent_asin"}, Value: p},
				clause.Eq{Column: clause.Column{Table: "products", Name: "asin"}, Value: p},
			))
		}
		if parentOnly {
			ranked := db.Session(&gorm.Session{}).Select("products.id, ROW_NUMBER() OVER (PARTITION BY CASE WHEN products.parent_asin='' THEN CONCAT('item:',products.id) ELSE CONCAT('parent:',products.parent_asin) END ORDER BY products.source_family_rank,products.id) AS family_rank")
			sub := db.Session(&gorm.Session{NewDB: true}).Table("(?) AS ranked", ranked).Select("id").Where("family_rank = ?", 1)
			return db.Where("products.id IN (?)", sub)
		}
		return db
	}
}

// WithMonthlyMetricFilter 通过 GORM 子查询按指定月份（YYYY-MM）及当月售价/销量区间筛选商品，显式绑定 US 站点。
func WithMonthlyMetricFilter(workspaceID uint64, statMonth string, minSales, maxSales *int, minPrice, maxPrice *float64) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		month := strings.TrimSpace(statMonth)
		if month == "" {
			return db
		}
		sub := db.Session(&gorm.Session{NewDB: true}).
			Model(&model.ProductMonthlyMetric{}).
			Select("item_id").
			Scopes(WithWorkspace(workspaceID)).
			Where("marketplace = ? AND stat_month = ?", "US", month)

		if minSales != nil {
			sub = sub.Where(clause.Gte{Column: clause.Column{Name: "monthly_sales"}, Value: *minSales})
		}
		if maxSales != nil {
			sub = sub.Where(clause.Lte{Column: clause.Column{Name: "monthly_sales"}, Value: *maxSales})
		}
		if minPrice != nil {
			sub = sub.Where(clause.Gte{Column: clause.Column{Name: "selling_price"}, Value: *minPrice})
		}
		if maxPrice != nil {
			sub = sub.Where(clause.Lte{Column: clause.Column{Name: "selling_price"}, Value: *maxPrice})
		}
		return db.Where("products.id IN (?)", sub)
	}
}

// WithPagination 统一分页 Scope。
func WithPagination(page, pageSize int) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		p, n := normalizePagination(page, pageSize)
		return db.Offset((p - 1) * n).Limit(n)
	}
}

var allowedSortColumns = map[string]clause.Column{
	"id":               {Table: "products", Name: "id"},
	"asin":             {Table: "products", Name: "asin"},
	"latest_price":     {Table: "products", Name: "latest_price"},
	"latest_sales":     {Table: "products", Name: "latest_sales"},
	"rating":           {Table: "products", Name: "rating"},
	"review_count":     {Table: "products", Name: "review_count"},
	"profit_margin":    {Table: "product_evaluations", Name: "profit_margin"},
	"estimated_profit": {Table: "product_evaluations", Name: "estimated_profit"},
	"created_at":       {Table: "products", Name: "created_at"},
	"updated_at":       {Table: "products", Name: "updated_at"},
}

// WithSort 白名单排序 Scope，防止任意列名注入并消除联合查询列名歧义。
func WithSort(sortBy string, desc bool) func(*gorm.DB) *gorm.DB {
	return func(db *gorm.DB) *gorm.DB {
		col, ok := allowedSortColumns[strings.ToLower(strings.TrimSpace(sortBy))]
		if !ok {
			col = clause.Column{Table: "products", Name: "id"}
		}
		return db.Clauses(clause.OrderBy{
			Columns: []clause.OrderByColumn{
				{Column: col, Desc: desc},
				{Column: clause.Column{Table: "products", Name: "id"}, Desc: desc},
			},
		})
	}
}

func normalizePagination(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 200 {
		pageSize = 200
	}
	return page, pageSize
}
