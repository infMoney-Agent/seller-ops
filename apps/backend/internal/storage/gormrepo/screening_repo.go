package gormrepo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"seller-ops/backend/internal/model"
)

// ScreeningFilter 聚合初筛列表的全部筛选、父体折叠、按月过滤、排序与分页参数。
type ScreeningFilter struct {
	ItemIDs          []uint64
	Keyword          string
	BrandCategory    string
	Trademark        string
	MachineResult    string
	ManualStatus     string
	ResearchStatus   string
	ProfitCalcStatus string
	MinPrice         *float64
	MaxPrice         *float64
	MinSales         *int
	MaxSales         *int
	ParentOnly       bool
	ParentASIN       string
	StatMonth        string
	MinMonthlySales  *int
	MaxMonthlySales  *int
	MinMonthlyPrice  *float64
	MaxMonthlyPrice  *float64
	RecentMonths     int
	SortBy           string
	SortDesc         bool
	Page             int
	PageSize         int
}

// ScreeningItemWithDetails 聚合商品主表、月度售价销量明细与最新有效利润测算。
type ScreeningItemWithDetails struct {
	Item             model.ScreeningItem
	MonthlyMetrics   []model.ProductMonthlyMetric
	ActiveProfitCalc *model.ProfitCalculation
}

// ScreeningListResult 返回分页初筛商品及其聚合关联数据。
type ScreeningListResult struct {
	Items    []ScreeningItemWithDetails
	Total    int64
	Page     int
	PageSize int
}

// BatchManualReviewRequest 描述单条或批量人工复核请求。
type BatchManualReviewRequest struct {
	ItemIDs    []uint64
	NextStatus string // pending / approved / rejected / unsure
	Reason     string
	Note       string
	OperatorID string
	BatchID    string
	ActionType string // single / batch
	ReviewedAt time.Time
}

// ScreeningRepo 定义初筛商品、复核流水与父子体汇总的 GORM 仓储接口。
type ScreeningRepo interface {
	BatchUpsertItems(ctx context.Context, workspaceID uint64, items []model.ScreeningItem) error
	GetByID(ctx context.Context, workspaceID uint64, id uint64) (*model.ScreeningItem, error)
	GetByASIN(ctx context.Context, workspaceID uint64, asin string) (*model.ScreeningItem, error)
	ListByASINs(ctx context.Context, workspaceID uint64, asins []string) (map[string]model.ScreeningItem, error)
	ListWithDetails(ctx context.Context, workspaceID uint64, filter ScreeningFilter) (*ScreeningListResult, error)
	BatchManualReview(ctx context.Context, workspaceID uint64, req BatchManualReviewRequest) (int, error)
	ListReviewLogs(ctx context.Context, workspaceID uint64, itemID uint64, page, pageSize int) ([]model.ProductEvaluationLog, int64, error)
	RecalculateParentChildCounts(ctx context.Context, workspaceID uint64) error
}

type gormScreeningRepo struct {
	store *Store
	db    *gorm.DB
}

// BatchUpsertItems 在同一事务内原子 upsert products（客观列）与 product_evaluations（机筛列），严禁覆盖人工复核结论、利润测算与调研列。
func (r *gormScreeningRepo) BatchUpsertItems(ctx context.Context, workspaceID uint64, items []model.ScreeningItem) error {
	if len(items) == 0 {
		return nil
	}
	return r.store.Transaction(ctx, func(txStore *Store) error {
		tx := txStore.db
		prods := make([]model.Product, len(items))
		asins := make([]string, len(items))
		evalByASIN := make(map[string]model.ProductEvaluation, len(items))
		for i := range items {
			items[i].WorkspaceID = workspaceID
			items[i].DeletedAt = gorm.DeletedAt{}
			p, e := items[i].ToProductAndEvaluation()
			p.WorkspaceID = workspaceID
			p.Marketplace = "US"
			p.InScreening = true
			p.DeletedAt = gorm.DeletedAt{}
			e.WorkspaceID = workspaceID
			e.Marketplace = "US"
			e.InScreening = true
			e.DeletedAt = gorm.DeletedAt{}
			prods[i] = p
			asins[i] = p.ASIN
			evalByASIN[p.ASIN] = e
		}

		// 1. Upsert products on (workspace_id, marketplace, asin) — 绝不覆盖 research_* 与 has_research_fact
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "workspace_id"}, {Name: "marketplace"}, {Name: "asin"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"in_screening", "source_data", "parent_asin", "is_parent", "child_count",
				"title_zh", "title_en", "brand", "brand_category",
				"category_path", "category_zh", "image_url", "listing_period",
				"latest_price", "currency", "latest_sales", "child_sales",
				"rating", "review_count",
				"item_dimensions", "package_dimensions", "net_weight_grams", "gross_weight_grams",
				"last_import_task_id", "deleted_at", "updated_at",
			}),
		}).CreateInBatches(prods, DefaultBatchSize).Error; err != nil {
			return err
		}

		// 2. 回查真实 product_id 映射，保证 product_evaluations 与 products 1:1 对齐
		var persisted []model.Product
		if err := tx.Select("id, asin").
			Where("workspace_id = ? AND marketplace = ? AND asin IN ?", workspaceID, "US", asins).
			Find(&persisted).Error; err != nil {
			return err
		}
		evals := make([]model.ProductEvaluation, 0, len(persisted))
		for _, p := range persisted {
			e := evalByASIN[p.ASIN]
			e.ID = 0
			e.ProductID = p.ID
			evals = append(evals, e)
		}

		// 3. Upsert product_evaluations on (workspace_id, marketplace, product_id) — 绝不覆盖 manual_* / profit_* / research_*
		return tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "workspace_id"}, {Name: "marketplace"}, {Name: "product_id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"in_screening", "machine_result", "machine_rule_version", "machine_reasons",
				"deleted_at", "updated_at",
			}),
		}).CreateInBatches(evals, DefaultBatchSize).Error
	})
}

func (r *gormScreeningRepo) GetByID(ctx context.Context, workspaceID uint64, id uint64) (*model.ScreeningItem, error) {
	var item model.ScreeningItem
	err := r.db.WithContext(ctx).
		Scopes(ScreeningJoined(workspaceID)).
		Where("products.id = ?", id).
		First(&item).Error
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (r *gormScreeningRepo) GetByASIN(ctx context.Context, workspaceID uint64, asin string) (*model.ScreeningItem, error) {
	var item model.ScreeningItem
	err := r.db.WithContext(ctx).
		Scopes(ScreeningJoined(workspaceID)).
		Where("products.asin = ?", asin).
		First(&item).Error
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (r *gormScreeningRepo) ListByASINs(ctx context.Context, workspaceID uint64, asins []string) (map[string]model.ScreeningItem, error) {
	result := make(map[string]model.ScreeningItem, len(asins))
	if len(asins) == 0 {
		return result, nil
	}
	var rows []model.ScreeningItem
	err := r.db.WithContext(ctx).
		Scopes(ScreeningJoined(workspaceID)).
		Where("products.asin IN ?", asins).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.ASIN] = row
	}
	return result, nil
}

// ListWithDetails 分页查询初筛商品，并一次性批量拉取月度指标与有效利润测算，杜绝 N+1 查询。
func (r *gormScreeningRepo) ListWithDetails(ctx context.Context, workspaceID uint64, filter ScreeningFilter) (*ScreeningListResult, error) {
	page, pageSize := normalizePagination(filter.Page, filter.PageSize)

	base := r.db.WithContext(ctx).
		Scopes(
			ScreeningJoinedFrom(workspaceID),
			WithKeyword(filter.Keyword),
			WithBrandCategory(filter.BrandCategory),
			WithTrademark(filter.Trademark),
			WithMachineResult(filter.MachineResult),
			WithManualStatus(filter.ManualStatus),
			WithResearchStatus(filter.ResearchStatus),
			WithProfitCalcStatus(filter.ProfitCalcStatus),
			WithPriceRange(filter.MinPrice, filter.MaxPrice),
			WithSalesRange(filter.MinSales, filter.MaxSales),
			WithMonthlyMetricFilter(workspaceID, filter.StatMonth, filter.MinMonthlySales, filter.MaxMonthlySales, filter.MinMonthlyPrice, filter.MaxMonthlyPrice),
			WithParentFold(filter.ParentOnly, filter.ParentASIN),
		)

	if len(filter.ItemIDs) > 0 {
		base = base.Where("products.id IN ?", filter.ItemIDs)
	}

	var total int64
	if err := base.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, err
	}

	var items []model.ScreeningItem
	if err := base.
		Select(ScreeningSelectColumns).
		Scopes(WithSort(filter.SortBy, filter.SortDesc), WithPagination(page, pageSize)).
		Find(&items).Error; err != nil {
		return nil, err
	}

	itemIDs := make([]uint64, len(items))
	for i, item := range items {
		itemIDs[i] = item.ID
	}

	metricsByItem, err := r.store.MonthlyMetrics().ListByItemIDs(ctx, workspaceID, itemIDs)
	if err != nil {
		return nil, err
	}
	profitsByItem, err := r.store.ProfitCalcs().GetActiveByItemIDs(ctx, workspaceID, itemIDs)
	if err != nil {
		return nil, err
	}

	details := make([]ScreeningItemWithDetails, len(items))
	for i, item := range items {
		metrics := metricsByItem[item.ID]
		if filter.RecentMonths > 0 && len(metrics) > filter.RecentMonths {
			metrics = metrics[:filter.RecentMonths]
		}
		var activeCalc *model.ProfitCalculation
		if calc, ok := profitsByItem[item.ID]; ok {
			c := calc
			activeCalc = &c
		}
		details[i] = ScreeningItemWithDetails{
			Item:             item,
			MonthlyMetrics:   metrics,
			ActiveProfitCalc: activeCalc,
		}
	}

	return &ScreeningListResult{
		Items:    details,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	}, nil
}

// BatchManualReview 在单一事务中更新 product_evaluations 人工复核结论并写入 product_evaluation_logs（log_scope='screening_review'）。
func (r *gormScreeningRepo) BatchManualReview(ctx context.Context, workspaceID uint64, req BatchManualReviewRequest) (int, error) {
	if len(req.ItemIDs) == 0 {
		return 0, nil
	}
	if req.NextStatus != "pending" && req.NextStatus != "approved" && req.NextStatus != "rejected" && req.NextStatus != "unsure" {
		return 0, fmt.Errorf("invalid manual status %q", req.NextStatus)
	}
	actionType := req.ActionType
	if actionType == "" {
		if len(req.ItemIDs) == 1 {
			actionType = "single"
		} else {
			actionType = "batch"
		}
	}
	reviewedAt := req.ReviewedAt
	if reviewedAt.IsZero() {
		reviewedAt = time.Now()
	}

	updatedCount := 0
	err := r.store.Transaction(ctx, func(txStore *Store) error {
		tx := txStore.db
		var targets []model.ProductEvaluation
		if err := tx.Scopes(ScreeningEvalScope(workspaceID)).
			Where("product_id IN ?", req.ItemIDs).
			Find(&targets).Error; err != nil {
			return err
		}
		if len(targets) == 0 {
			return nil
		}

		targetEvalIDs := make([]uint64, len(targets))
		targetProductIDs := make([]uint64, len(targets))
		logs := make([]model.ProductEvaluationLog, len(targets))
		for i, ev := range targets {
			targetEvalIDs[i] = ev.ID
			targetProductIDs[i] = ev.ProductID
			logs[i] = model.ProductEvaluationLog{
				LogScope:     model.LogScopeScreeningReview,
				WorkspaceID:  workspaceID,
				Marketplace:  "US",
				EvaluationID: ev.ID,
				ProductID:    ev.ProductID,
				ASIN:         ev.ASIN,
				BatchID:      req.BatchID,
				ActionType:   actionType,
				PrevStatus:   ev.ManualStatus,
				NextStatus:   req.NextStatus,
				Note:         req.Note,
				AfterJSON:    model.ScreeningReviewSnapshot(req.Reason, req.Note),
				OperatorID:   req.OperatorID,
				OperationID:  nil,
			}
		}

		if err := tx.Model(&model.ProductEvaluation{}).
			Scopes(ScreeningEvalScope(workspaceID)).
			Where("id IN ?", targetEvalIDs).
			Updates(map[string]any{
				"manual_status": req.NextStatus,
				"manual_reason": req.Reason,
				"manual_note":   req.Note,
				"reviewed_by":   req.OperatorID,
				"reviewed_at":   &reviewedAt,
			}).Error; err != nil {
			return err
		}

		// 同步 touch 初筛商品 updated_at，保持原单表排序与时间筛选语义
		if err := tx.Model(&model.Product{}).
			Scopes(ScreeningProductScope(workspaceID)).
			Where("id IN ?", targetProductIDs).
			Update("updated_at", reviewedAt).Error; err != nil {
			return err
		}

		if err := tx.CreateInBatches(logs, DefaultBatchSize).Error; err != nil {
			return err
		}
		updatedCount = len(targets)
		return nil
	})
	return updatedCount, err
}

func (r *gormScreeningRepo) ListReviewLogs(ctx context.Context, workspaceID uint64, itemID uint64, page, pageSize int) ([]model.ProductEvaluationLog, int64, error) {
	var total int64
	base := r.db.WithContext(ctx).
		Model(&model.ProductEvaluationLog{}).
		Scopes(WithWorkspace(workspaceID)).
		Where("log_scope = ? AND product_id = ?", model.LogScopeScreeningReview, itemID)
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []model.ProductEvaluationLog
	err := base.
		Clauses(clause.OrderBy{Columns: []clause.OrderByColumn{{Column: clause.Column{Name: "id"}, Desc: true}}}).
		Scopes(WithPagination(page, pageSize)).
		Find(&rows).Error
	return rows, total, err
}

// RecalculateParentChildCounts 统计并回填工作空间内所有初筛父体的 ChildCount。
func (r *gormScreeningRepo) RecalculateParentChildCounts(ctx context.Context, workspaceID uint64) error {
	var items []model.Product
	if err := r.db.WithContext(ctx).
		Select("id", "asin", "parent_asin", "is_parent", "child_count").
		Scopes(ScreeningProductScope(workspaceID)).
		Find(&items).Error; err != nil {
		return err
	}

	childCounts := map[string]int{}
	for _, item := range items {
		if item.ParentASIN != "" && item.ParentASIN != item.ASIN {
			childCounts[item.ParentASIN]++
		}
	}

	type parentUpdate struct {
		id         uint64
		childCount int
		isParent   bool
	}
	dirty := make([]parentUpdate, 0)
	for _, item := range items {
		count := childCounts[item.ASIN]
		isParent := item.IsParent || count > 0 || item.ParentASIN == "" || item.ParentASIN == item.ASIN
		if item.ChildCount != count || item.IsParent != isParent {
			dirty = append(dirty, parentUpdate{id: item.ID, childCount: count, isParent: isParent})
		}
	}
	if len(dirty) == 0 {
		return nil
	}

	const batchSize = 500
	return r.store.Transaction(ctx, func(txStore *Store) error {
		tx := txStore.db
		for start := 0; start < len(dirty); start += batchSize {
			end := start + batchSize
			if end > len(dirty) {
				end = len(dirty)
			}
			chunk := dirty[start:end]
			var countCases, parentCases strings.Builder
			countArgs := make([]any, 0, len(chunk)*2)
			parentArgs := make([]any, 0, len(chunk)*2)
			ids := make([]uint64, 0, len(chunk))
			countCases.WriteString("CASE id")
			parentCases.WriteString("CASE id")
			for _, u := range chunk {
				countCases.WriteString(" WHEN ? THEN ?")
				countArgs = append(countArgs, u.id, u.childCount)
				parentCases.WriteString(" WHEN ? THEN ?")
				parentArgs = append(parentArgs, u.id, u.isParent)
				ids = append(ids, u.id)
			}
			countCases.WriteString(" END")
			parentCases.WriteString(" END")
			if err := tx.Model(&model.Product{}).
				Scopes(ScreeningProductScope(workspaceID)).
				Where("id IN ?", ids).
				Updates(map[string]any{
					"child_count": gorm.Expr(countCases.String(), countArgs...),
					"is_parent":   gorm.Expr(parentCases.String(), parentArgs...),
				}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
