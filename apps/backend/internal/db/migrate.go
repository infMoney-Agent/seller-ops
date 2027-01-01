package db

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"
	"seller-ops/backend/internal/model"
)

const (
	MigrateModeDryRun = "dry-run"
	MigrateModeApply  = "apply"
)

// MigrateOptions 控制受控表结构同步行为（不搬运业务数据）。
type MigrateOptions struct {
	AppEnv string
	Mode   string
}

// TableCheck 记录单张表、模型字段与关键索引的校验结果。
type TableCheck struct {
	Table          string
	Exists         bool
	MissingColumns []string
	MissingIndexes []string
}

// MigrateReport 汇总表结构同步与索引校验结果。
type MigrateReport struct {
	AppEnv  string
	Mode    string
	Applied bool
	Tables  []TableCheck
}

// requiredIndexes 保留关键索引约束，表和字段由迁移模型统一提供。
var requiredIndexes = map[string][]string{
	"workspaces":              {"uk_workspace_code"},
	"workspace_members":       {"uk_ws_user", "idx_ws_member_ws", "idx_ws_member_user"},
	"import_tasks":            {"uk_import_task_no", "idx_import_task_ws_status", "idx_imp_ws_mkt_created", "uk_imp_task_research_public_id"},
	"import_records":          {"uk_task_row", "idx_import_rec_ws_task", "idx_impr_ws_mkt_task_id", "idx_impr_kind"},
	"export_tasks":            {"uk_export_task_no", "idx_export_task_ws"},
	"products":                {"uk_prod_ws_mkt_asin", "idx_prod_ws_parent", "idx_prod_ws_updated", "idx_prod_ws_in_screening"},
	"product_monthly_metrics": {"uk_pm_ws_mkt_asin_month", "idx_pm_ws_mkt_month", "idx_pm_item"},
	"product_evaluations":     {"uk_eval_ws_mkt_prod", "uk_eval_ws_mkt_asin", "idx_eval_ws_status", "idx_eval_ws_mkt_res_status", "uk_eval_research_public_id"},
	"product_evaluation_logs": {"uk_eval_log_ws_mkt_eval_op", "idx_eval_log_ws_mkt_eval_id", "idx_eval_log_ws_prod", "idx_eval_log_scope", "uk_eval_log_research_public_id"},

	"researches":                                   {"uk_research_public", "idx_research_target"},
	"research_items":                               {"uk_item_product", "uk_item_owner"},
	"research_relations":                           {"uk_active_child", "uk_merge_order"},
	"research_groups":                              {"uk_group_active_name"},
	"research_group_members":                       {"idx_member_group", "idx_member_item"},
	"product_evaluation_reviews":                   {"idx_review_type", "idx_review_external"},
	"product_evaluation_review_analyses":           {"uk_analysis_request", "uk_eval_ra_active_dedupe", "idx_analysis_latest"},
	"product_evaluation_review_analysis_adoptions": {"uk_eval_raa_analysis_cand", "idx_adoption_analysis"},
	"product_evaluation_keywords":                  {"uk_eval_kwl_ws_mkt_eval_kw", "idx_eval_kwl_ws_mkt_eval_rank"},
	"keywords":                                     {"uk_kw_ws_mkt_norm", "uk_kw_ws_mkt_id"},
	"keyword_monthly_metrics":                      {"uk_km_ws_mkt_kw_month", "idx_km_ws_mkt_month"},
	"profit_calculations":                          {"idx_profit_ws_kind_item", "idx_profit_ws_mkt_eval", "uk_profit_cost_plan_public_id", "uk_screening_slot", "idx_plan_research"},
	"screening_configs":                            {"uk_cfg_ws_kind_ver", "idx_cfg_ws_kind_active"},
	"screening_jobs":                               {"idx_sjob_ws_kind_state"},
}

// Migrate 执行受控表结构同步与索引校验。
func Migrate(ctx context.Context, gdb *gorm.DB, opts MigrateOptions) (*MigrateReport, error) {
	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode == "" {
		if opts.AppEnv == EnvProd {
			mode = MigrateModeDryRun
		} else {
			mode = MigrateModeApply
		}
	}
	if mode != MigrateModeDryRun && mode != MigrateModeApply {
		return nil, fmt.Errorf("unsupported MIGRATE_MODE %q: must be dry-run or apply", mode)
	}

	report := &MigrateReport{
		AppEnv: opts.AppEnv,
		Mode:   mode,
	}

	if mode == MigrateModeApply {
		if err := gdb.WithContext(ctx).AutoMigrate(model.AllModels()...); err != nil {
			return nil, fmt.Errorf("gorm automigrate: %w", err)
		}
		if err := relaxLegacyEvaluationID(ctx, gdb); err != nil {
			return nil, err
		}
		if err := dropLegacyActiveTargetConstraint(ctx, gdb); err != nil {
			return nil, err
		}
		report.Applied = true
	}

	checks, err := VerifySchema(ctx, gdb)
	report.Tables = checks
	if err != nil {
		return report, err
	}
	return report, nil
}

// VerifySchema 只读校验所有迁移模型的表、字段和关键索引，允许额外的历史列。
func VerifySchema(ctx context.Context, gdb *gorm.DB) ([]TableCheck, error) {
	db := gdb.WithContext(ctx)
	var columns []struct {
		TableName  string
		ColumnName string
	}
	// 一次读取当前业务库的列，避免为每个字段单独访问 MySQL。
	if err := db.Raw("SELECT TABLE_NAME AS table_name, COLUMN_NAME AS column_name FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE()").Scan(&columns).Error; err != nil {
		return nil, fmt.Errorf("read schema columns: %w", err)
	}
	actual := make(map[string]map[string]bool)
	for _, col := range columns {
		if actual[col.TableName] == nil {
			actual[col.TableName] = make(map[string]bool)
		}
		actual[col.TableName][col.ColumnName] = true
	}
	return verifyModels(db, actual)
}

// verifyModels 使用与 AutoMigrate 一致的命名规则检查实际字段，跳过明确排除的列。
func verifyModels(db *gorm.DB, actual map[string]map[string]bool) ([]TableCheck, error) {
	migrator := db.Migrator()
	var checks []TableCheck
	var missing []string
	for _, m := range model.AllModels() {
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(m); err != nil {
			return nil, fmt.Errorf("parse model %T: %w", m, err)
		}
		table := stmt.Schema.Table
		cols, exists := actual[table]
		check := TableCheck{Table: table, Exists: exists}
		if !exists {
			missing = append(missing, "table "+table)
		} else {
			for _, name := range stmt.Schema.DBNames {
				if !stmt.Schema.FieldsByDBName[name].IgnoreMigration && !cols[name] {
					check.MissingColumns = append(check.MissingColumns, name)
					missing = append(missing, "column "+table+"."+name)
				}
			}
			for _, idx := range requiredIndexes[table] {
				if !migrator.HasIndex(m, idx) {
					check.MissingIndexes = append(check.MissingIndexes, idx)
					missing = append(missing, "index "+table+"."+idx)
				}
			}
		}
		checks = append(checks, check)
	}
	if len(missing) > 0 {
		return checks, fmt.Errorf("schema verification incomplete: missing %s", strings.Join(missing, ", "))
	}
	return checks, nil
}

// relaxLegacyEvaluationID 在并存/升级库上将已迁出到 research_id 的旧 evaluation_id 放宽为可空，避免新增评论/AI记录被 NOT NULL 拦截。
func relaxLegacyEvaluationID(ctx context.Context, gdb *gorm.DB) error {
	db := gdb.WithContext(ctx)
	tables := []string{
		"product_evaluation_reviews",
		"product_evaluation_review_analyses",
		"product_evaluation_review_analysis_adoptions",
	}
	var rows []struct {
		TableName  string
		IsNullable string
	}
	if err := db.Raw(
		"SELECT TABLE_NAME AS table_name, IS_NULLABLE AS is_nullable FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME IN ? AND COLUMN_NAME = 'evaluation_id'",
		tables,
	).Scan(&rows).Error; err != nil {
		return fmt.Errorf("inspect legacy evaluation_id columns: %w", err)
	}
	for _, r := range rows {
		if strings.EqualFold(r.IsNullable, "NO") {
			if err := db.Exec("ALTER TABLE " + r.TableName + " MODIFY COLUMN evaluation_id BIGINT UNSIGNED NULL DEFAULT NULL").Error; err != nil {
				return fmt.Errorf("relax legacy evaluation_id on %s: %w", r.TableName, err)
			}
		}
	}
	return nil
}

// dropLegacyActiveTargetConstraint 移除 researches 表上的单品唯一约束（uk_active_target / active_target_product_id），
// 允许同一商品同时作为多个细分市场调研的样本或代表商品。
func dropLegacyActiveTargetConstraint(ctx context.Context, gdb *gorm.DB) error {
	db := gdb.WithContext(ctx)
	migrator := db.Migrator()
	if !migrator.HasTable("researches") {
		return nil
	}
	if migrator.HasIndex("researches", "uk_active_target") {
		if err := db.Exec("ALTER TABLE researches DROP INDEX uk_active_target").Error; err != nil {
			return fmt.Errorf("drop legacy uk_active_target: %w", err)
		}
	}
	if migrator.HasColumn("researches", "active_target_product_id") {
		if err := db.Exec("ALTER TABLE researches DROP COLUMN active_target_product_id").Error; err != nil {
			return fmt.Errorf("drop legacy active_target_product_id: %w", err)
		}
	}
	return nil
}
