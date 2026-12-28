package gormrepo

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"seller-ops/backend/internal/domain/marketdata"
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

// screeningMetricUpdates 在同一条 MySQL upsert 内比较实际写入值。先更新版本和来源，
// 再写数值，最后清除软删除标记，避免比较时读到本次新值。
func screeningMetricUpdates() clause.Set {
	changes := []string{"deleted_at IS NOT NULL", "NOT (currency <=> VALUES(currency))", "(VALUES(parent_asin) <> '' AND NOT (parent_asin <=> VALUES(parent_asin)))"}
	patches := []string{"COALESCE(field_provenance, JSON_OBJECT())"}
	values := map[string]any{
		"parent_asin": gorm.Expr("IF(deleted_at IS NOT NULL OR VALUES(parent_asin) <> '', VALUES(parent_asin), parent_asin)"),
	}
	// 字段名及列名只取自下方固定列表。数量与其下限标记共用一次变更判定。
	add := func(field, column, flag string) {
		changed := "NOT (" + column + " <=> VALUES(" + column + "))"
		accept := "VALUES(" + column + ") > 0"
		if flag != "" {
			changed += " OR NOT (" + flag + " <=> VALUES(" + flag + "))"
			values[flag] = gorm.Expr("IF(deleted_at IS NOT NULL OR " + accept + ", VALUES(" + flag + "), " + flag + ")")
		}
		changed = "(" + accept + " AND (" + changed + "))"
		changes = append(changes, changed)
		values[column] = gorm.Expr("IF(deleted_at IS NOT NULL OR " + accept + ", VALUES(" + column + "), " + column + ")")
		// 先移除旧条目，防止 JSON 合并保留上一来源的日期或批次号。
		patches = append(patches,
			"IF("+changed+", JSON_OBJECT('"+field+"', NULL), JSON_OBJECT())",
			"IF("+changed+", JSON_OBJECT('"+field+"', JSON_EXTRACT(VALUES(field_provenance), '$."+field+"')), JSON_OBJECT())")
	}
	add("monthly_sales", "monthly_sales", "")
	add("monthly_revenue", "monthly_revenue_minor", "")
	add("child_sales", "child_sales", "child_sales_is_lower_bound")
	add("child_revenue", "child_revenue_minor", "child_revenue_is_lower_bound")
	add("avg_price", "selling_price", "")
	add("bsr_rank", "bsr_rank", "")
	changed := strings.Join(changes, " OR ")
	metadata := clause.Assignments(map[string]any{
		"revision":         gorm.Expr("IF(" + changed + ", GREATEST(revision, 1) + 1, revision)"),
		"field_provenance": gorm.Expr("CASE WHEN deleted_at IS NOT NULL THEN VALUES(field_provenance) WHEN " + changed + " THEN JSON_MERGE_PATCH(" + strings.Join(patches, ",") + ") ELSE field_provenance END"),
		"updated_at":       gorm.Expr("IF(" + changed + ", VALUES(updated_at), updated_at)"),
		"source_task_id":   gorm.Expr("IF(" + changed + ", VALUES(source_task_id), source_task_id)"),
	})
	updates := append(metadata, clause.Assignments(values)...)
	return append(updates, clause.AssignmentColumns([]string{"item_id", "currency", "deleted_at"})...)
}

// screeningMetricProvenance 生成初筛本次提供的月度字段来源，与调研导入使用同一套字段名。
func screeningMetricProvenance(m model.ProductMonthlyMetric, now time.Time) (datatypes.JSON, error) {
	entry := marketdata.FieldProvenanceEntry{Source: "screening", ImportedAt: now, BatchID: m.SourceTaskID}
	prov := marketdata.FieldProvenanceMap{}
	for field, present := range map[string]bool{
		"monthly_sales": m.MonthlySales > 0, "monthly_revenue": m.MonthlyRevenueMinor != nil,
		"child_sales": m.ChildSales != nil, "child_revenue": m.ChildRevenueMinor != nil,
		"avg_price": m.SellingPrice > 0, "bsr_rank": m.BSRRank != nil,
	} {
		if present {
			prov[field] = entry
		}
	}
	raw, err := json.Marshal(prov)
	return datatypes.JSON(raw), err
}

// BatchUpsert 批量写入初筛月度事实，重复导入不覆盖缺失值和受保护的零值。
func (r *gormMonthlyMetricRepo) BatchUpsert(ctx context.Context, workspaceID uint64, metrics []model.ProductMonthlyMetric) error {
	if len(metrics) == 0 {
		return nil
	}
	now := time.Now().UTC()
	for i := range metrics {
		prov, err := screeningMetricProvenance(metrics[i], now)
		if err != nil {
			return err
		}
		metrics[i].FieldProvenance = prov
		metrics[i].WorkspaceID = workspaceID
		metrics[i].DeletedAt = gorm.DeletedAt{}
		if metrics[i].Marketplace == "" {
			metrics[i].Marketplace = "US"
		}
		if metrics[i].Currency == "" {
			metrics[i].Currency = "USD"
		}
	}
	updates := screeningMetricUpdates()
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "workspace_id"},
			{Name: "marketplace"},
			{Name: "asin"},
			{Name: "stat_month"},
		},
		DoUpdates: updates,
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
