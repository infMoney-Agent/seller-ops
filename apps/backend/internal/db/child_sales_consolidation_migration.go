package db

import (
	"context"
	"fmt"

	"gorm.io/gorm"
)

// ConsolidateChildSalesColumns 将旧版独立的 child_sales_lower_bound / child_revenue_lower_bound_minor
// 收口回统一的 child_sales (+ child_sales_is_lower_bound) 与 child_revenue_minor (+ child_revenue_is_lower_bound)，
// 清理无来源归属的历史残留后删除冗余列。该迁移幂等，可重复执行。
func ConsolidateChildSalesColumns(ctx context.Context, gdb *gorm.DB) error {
	hasColumn := func(col string) (bool, error) {
		var cnt int64
		err := gdb.WithContext(ctx).Raw(
			`SELECT COUNT(*) FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'product_monthly_metrics' AND COLUMN_NAME = ?`,
			col,
		).Scan(&cnt).Error
		return cnt > 0, err
	}

	hasSalesBound, err := hasColumn("child_sales_lower_bound")
	if err != nil {
		return fmt.Errorf("check child_sales_lower_bound column: %w", err)
	}
	hasRevBound, err := hasColumn("child_revenue_lower_bound_minor")
	if err != nil {
		return fmt.Errorf("check child_revenue_lower_bound_minor column: %w", err)
	}
	if !hasSalesBound && !hasRevBound {
		return nil
	}

	return gdb.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if hasSalesBound {
			// 1. 将有效的下限销量收口到 child_sales + child_sales_is_lower_bound = 1
			//    （覆盖 child_sales 为空，或 child_sales 无来源归属的历史残留拷贝）
			if err := tx.Exec(`
				UPDATE product_monthly_metrics
				SET
					child_sales = child_sales_lower_bound,
					child_sales_is_lower_bound = 1,
					field_provenance = CASE
						WHEN field_provenance IS NOT NULL AND JSON_EXTRACT(field_provenance, '$.child_sales_lower_bound') IS NOT NULL
						THEN JSON_REMOVE(JSON_SET(field_provenance, '$.child_sales', JSON_EXTRACT(field_provenance, '$.child_sales_lower_bound')), '$.child_sales_lower_bound')
						ELSE field_provenance
					END
				WHERE child_sales_lower_bound IS NOT NULL
				  AND (
				    child_sales IS NULL
				    OR (
				      (field_provenance IS NULL OR JSON_UNQUOTE(JSON_EXTRACT(field_provenance, '$.child_sales.source')) IN ('', 'null') OR JSON_EXTRACT(field_provenance, '$.child_sales.source') IS NULL)
				      AND (
				        (JSON_EXTRACT(field_provenance, '$.child_sales_lower_bound.source') IS NOT NULL AND JSON_UNQUOTE(JSON_EXTRACT(field_provenance, '$.child_sales_lower_bound.source')) NOT IN ('', 'null'))
				        OR (JSON_EXTRACT(field_provenance, '$.monthly_sales.source') IS NOT NULL AND JSON_UNQUOTE(JSON_EXTRACT(field_provenance, '$.monthly_sales.source')) NOT IN ('', 'null'))
				      )
				    )
				  )
			`).Error; err != nil {
				return fmt.Errorf("consolidate child_sales_lower_bound: %w", err)
			}

			// 2. 清理仅有父体来源、无子体来源且无下限的历史残留 child_sales
			if err := tx.Exec(`
				UPDATE product_monthly_metrics
				SET child_sales = NULL, child_sales_is_lower_bound = 0
				WHERE child_sales IS NOT NULL
				  AND child_sales_lower_bound IS NULL
				  AND field_provenance IS NOT NULL
				  AND (JSON_EXTRACT(field_provenance, '$.child_sales.source') IS NULL OR JSON_UNQUOTE(JSON_EXTRACT(field_provenance, '$.child_sales.source')) IN ('', 'null'))
				  AND (JSON_EXTRACT(field_provenance, '$.monthly_sales.source') IS NOT NULL AND JSON_UNQUOTE(JSON_EXTRACT(field_provenance, '$.monthly_sales.source')) NOT IN ('', 'null'))
			`).Error; err != nil {
				return fmt.Errorf("clean unattributed child_sales: %w", err)
			}

			if err := tx.Exec(`ALTER TABLE product_monthly_metrics DROP COLUMN child_sales_lower_bound`).Error; err != nil {
				return fmt.Errorf("drop child_sales_lower_bound: %w", err)
			}
		}

		if hasRevBound {
			if err := tx.Exec(`
				UPDATE product_monthly_metrics
				SET
					child_revenue_minor = child_revenue_lower_bound_minor,
					child_revenue_is_lower_bound = 1,
					field_provenance = CASE
						WHEN field_provenance IS NOT NULL AND JSON_EXTRACT(field_provenance, '$.child_revenue_lower_bound') IS NOT NULL
						THEN JSON_REMOVE(JSON_SET(field_provenance, '$.child_revenue', JSON_EXTRACT(field_provenance, '$.child_revenue_lower_bound')), '$.child_revenue_lower_bound')
						ELSE field_provenance
					END
				WHERE child_revenue_lower_bound_minor IS NOT NULL
				  AND (
				    child_revenue_minor IS NULL
				    OR (
				      (field_provenance IS NULL OR JSON_UNQUOTE(JSON_EXTRACT(field_provenance, '$.child_revenue.source')) IN ('', 'null') OR JSON_EXTRACT(field_provenance, '$.child_revenue.source') IS NULL)
				      AND (
				        (JSON_EXTRACT(field_provenance, '$.child_revenue_lower_bound.source') IS NOT NULL AND JSON_UNQUOTE(JSON_EXTRACT(field_provenance, '$.child_revenue_lower_bound.source')) NOT IN ('', 'null'))
				        OR (JSON_EXTRACT(field_provenance, '$.monthly_revenue.source') IS NOT NULL AND JSON_UNQUOTE(JSON_EXTRACT(field_provenance, '$.monthly_revenue.source')) NOT IN ('', 'null'))
				      )
				    )
				  )
			`).Error; err != nil {
				return fmt.Errorf("consolidate child_revenue_lower_bound_minor: %w", err)
			}

			if err := tx.Exec(`
				UPDATE product_monthly_metrics
				SET child_revenue_minor = NULL, child_revenue_is_lower_bound = 0
				WHERE child_revenue_minor IS NOT NULL
				  AND child_revenue_lower_bound_minor IS NULL
				  AND field_provenance IS NOT NULL
				  AND (JSON_EXTRACT(field_provenance, '$.child_revenue.source') IS NULL OR JSON_UNQUOTE(JSON_EXTRACT(field_provenance, '$.child_revenue.source')) IN ('', 'null'))
				  AND (JSON_EXTRACT(field_provenance, '$.monthly_revenue.source') IS NOT NULL AND JSON_UNQUOTE(JSON_EXTRACT(field_provenance, '$.monthly_revenue.source')) NOT IN ('', 'null'))
			`).Error; err != nil {
				return fmt.Errorf("clean unattributed child_revenue_minor: %w", err)
			}

			if err := tx.Exec(`ALTER TABLE product_monthly_metrics DROP COLUMN child_revenue_lower_bound_minor`).Error; err != nil {
				return fmt.Errorf("drop child_revenue_lower_bound_minor: %w", err)
			}
		}

		return nil
	})
}
