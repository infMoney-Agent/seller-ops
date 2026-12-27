package gormrepo

import (
	"context"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"seller-ops/backend/internal/model"
)

// MonthlyMetricRepo 定义商品多月份售价与销量明细表的 GORM 仓储接口。
type MonthlyMetricRepo interface {
	BatchUpsert(ctx context.Context, workspaceID uint64, metrics []model.ProductMonthlyMetric) error
	ListByItemIDs(ctx context.Context, workspaceID uint64, itemIDs []uint64) (map[uint64][]model.ProductMonthlyMetric, error)
	ListDistinctMonths(ctx context.Context, workspaceID uint64) ([]string, error)
	SyncLatestToItems(ctx context.Context, workspaceID uint64, itemIDs []uint64) error
}

type gormMonthlyMetricRepo struct {
	db *gorm.DB
}

func (r *gormMonthlyMetricRepo) BatchUpsert(ctx context.Context, workspaceID uint64, metrics []model.ProductMonthlyMetric) error {
	if len(metrics) == 0 {
		return nil
	}
	for i := range metrics {
		metrics[i].WorkspaceID = workspaceID
		metrics[i].DeletedAt = gorm.DeletedAt{}
		if metrics[i].Marketplace == "" {
			metrics[i].Marketplace = "US"
		}
		if metrics[i].Currency == "" {
			metrics[i].Currency = "USD"
		}
	}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "workspace_id"},
			{Name: "marketplace"},
			{Name: "asin"},
			{Name: "stat_month"},
		},
		DoUpdates: clause.AssignmentColumns([]string{
			"item_id", "parent_asin", "selling_price", "currency",
			"monthly_sales", "child_sales", "bsr_rank", "source_task_id", "deleted_at", "updated_at",
		}),
	}).CreateInBatches(metrics, DefaultBatchSize).Error
}

// ListByItemIDs 批量拉取指定商品集合的 US 初筛月度明细并按 item_id 分组，避免 N+1 查询。
func (r *gormMonthlyMetricRepo) ListByItemIDs(ctx context.Context, workspaceID uint64, itemIDs []uint64) (map[uint64][]model.ProductMonthlyMetric, error) {
	result := make(map[uint64][]model.ProductMonthlyMetric, len(itemIDs))
	if len(itemIDs) == 0 {
		return result, nil
	}
	var rows []model.ProductMonthlyMetric
	err := r.db.WithContext(ctx).
		Scopes(WithWorkspace(workspaceID)).
		Where("marketplace = ?", "US").
		Where(clause.IN{Column: clause.Column{Name: "item_id"}, Values: uint64SliceToAny(itemIDs)}).
		Clauses(clause.OrderBy{Columns: []clause.OrderByColumn{
			{Column: clause.Column{Name: "stat_month"}, Desc: true},
			{Column: clause.Column{Name: "id"}, Desc: true},
		}}).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.ItemID] = append(result[row.ItemID], row)
	}
	return result, nil
}

func (r *gormMonthlyMetricRepo) ListDistinctMonths(ctx context.Context, workspaceID uint64) ([]string, error) {
	var months []string
	err := r.db.WithContext(ctx).
		Model(&model.ProductMonthlyMetric{}).
		Distinct("stat_month").
		Scopes(WithWorkspace(workspaceID)).
		Where("marketplace = ?", "US").
		Clauses(clause.OrderBy{Columns: []clause.OrderByColumn{
			{Column: clause.Column{Name: "stat_month"}, Desc: true},
		}}).
		Pluck("stat_month", &months).Error
	return months, err
}

// SyncLatestToItems 将每个商品最新月份（MAX(stat_month)）的售价与销量回填至 products 主表。
func (r *gormMonthlyMetricRepo) SyncLatestToItems(ctx context.Context, workspaceID uint64, itemIDs []uint64) error {
	grouped, err := r.ListByItemIDs(ctx, workspaceID, itemIDs)
	if err != nil {
		return err
	}
	type latestRow struct {
		itemID uint64
		metric model.ProductMonthlyMetric
	}
	rows := make([]latestRow, 0, len(grouped))
	for itemID, list := range grouped {
		if len(list) == 0 {
			continue
		}
		rows = append(rows, latestRow{itemID: itemID, metric: list[0]})
	}
	if len(rows) == 0 {
		return nil
	}

	const batchSize = 500
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for start := 0; start < len(rows); start += batchSize {
			end := start + batchSize
			if end > len(rows) {
				end = len(rows)
			}
			chunk := rows[start:end]
			var priceCases, salesCases, currencyCases, childSalesCases strings.Builder
			priceArgs := make([]any, 0, len(chunk)*2)
			salesArgs := make([]any, 0, len(chunk)*2)
			currencyArgs := make([]any, 0, len(chunk)*2)
			childSalesArgs := make([]any, 0, len(chunk)*2)
			ids := make([]uint64, 0, len(chunk))
			hasChildSales := false

			priceCases.WriteString("CASE id")
			salesCases.WriteString("CASE id")
			currencyCases.WriteString("CASE id")
			childSalesCases.WriteString("CASE id")
			for _, row := range chunk {
				priceCases.WriteString(" WHEN ? THEN ?")
				priceArgs = append(priceArgs, row.itemID, row.metric.SellingPrice)
				salesCases.WriteString(" WHEN ? THEN ?")
				salesArgs = append(salesArgs, row.itemID, row.metric.MonthlySales)
				currencyCases.WriteString(" WHEN ? THEN ?")
				currencyArgs = append(currencyArgs, row.itemID, row.metric.Currency)
				if row.metric.ChildSales != nil {
					hasChildSales = true
					childSalesCases.WriteString(" WHEN ? THEN ?")
					childSalesArgs = append(childSalesArgs, row.itemID, *row.metric.ChildSales)
				}
				ids = append(ids, row.itemID)
			}
			priceCases.WriteString(" END")
			salesCases.WriteString(" END")
			currencyCases.WriteString(" END")
			childSalesCases.WriteString(" ELSE child_sales END")

			updates := map[string]any{
				"latest_price": gorm.Expr(priceCases.String(), priceArgs...),
				"latest_sales": gorm.Expr(salesCases.String(), salesArgs...),
				"currency":     gorm.Expr(currencyCases.String(), currencyArgs...),
			}
			if hasChildSales {
				updates["child_sales"] = gorm.Expr(childSalesCases.String(), childSalesArgs...)
			}
			if err := tx.Model(&model.Product{}).
				Scopes(ScreeningProductScope(workspaceID)).
				Where("id IN ?", ids).
				Updates(updates).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func uint64SliceToAny(ids []uint64) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}
