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

// MigrateOptions 控制受控表结构同步行为（仅建表/补索引，不搬运业务数据）。
type MigrateOptions struct {
	AppEnv string
	Mode   string
}

// TableCheck 记录单张表与关键索引的校验结果。
type TableCheck struct {
	Table          string
	Exists         bool
	MissingIndexes []string
}

// MigrateReport 汇总表结构同步与索引校验结果。
type MigrateReport struct {
	AppEnv  string
	Mode    string
	Applied bool
	Tables  []TableCheck
}

type requiredIndexes struct {
	model   any
	table   string
	indexes []string
}

func expectedSchema() []requiredIndexes {
	return []requiredIndexes{
		{&model.Workspace{}, "workspaces", []string{"uk_workspace_code"}},
		{&model.WorkspaceMember{}, "workspace_members", []string{"uk_ws_user", "idx_ws_member_ws", "idx_ws_member_user"}},
		{&model.ImportTask{}, "import_tasks", []string{"uk_import_task_no", "idx_import_task_ws_status"}},
		{&model.ImportRecord{}, "import_records", []string{"uk_task_row", "idx_import_rec_ws_task"}},
		{&model.ExportTask{}, "export_tasks", []string{"uk_export_task_no", "idx_export_task_ws"}},
		{&model.ScreeningItem{}, "screening_items", []string{"uk_ws_asin", "idx_screen_ws_parent", "idx_screen_ws_status"}},
		{&model.ScreeningItemMonthlyMetric{}, "screening_item_monthly_metrics", []string{"uk_ws_asin_month", "idx_metric_ws_month", "idx_metric_item"}},
		{&model.ScreeningReviewLog{}, "screening_review_logs", []string{"idx_review_log_ws_item"}},
		{&model.ProfitCalculation{}, "profit_calculations", []string{"idx_profit_ws_item"}},
		{&model.ScreeningConfig{}, "screening_configs", []string{"uk_cfg_ws_kind_ver", "idx_cfg_ws_kind_active"}},
		{&model.ScreeningJob{}, "screening_jobs", []string{"idx_sjob_ws_kind_state"}},
		// 商品深入调研模块 9 张独立表（商品月度销量/售价共用 screening_item_monthly_metrics）
		{&model.ResearchProduct{}, "research_products", []string{"uk_res_prod_ws_mkt_asin"}},
		{&model.ResearchKeyword{}, "research_keywords", []string{"uk_res_kw_ws_mkt_norm", "uk_res_kw_ws_mkt_id"}},
		{&model.ResearchKeywordMonthlyMetric{}, "research_keyword_monthly_metrics", []string{"uk_res_km_ws_mkt_kw_month", "idx_res_km_ws_mkt_month"}},
		{&model.ResearchRecord{}, "research_records", []string{"uk_res_rec_ws_mkt_asin", "uk_res_rec_ws_mkt_id", "idx_res_rec_ws_mkt_status_id"}},
		{&model.ResearchCompetitor{}, "research_competitors", []string{"uk_res_comp_ws_mkt_rec_asin", "idx_res_comp_ws_mkt_rec_sort"}},
		{&model.ResearchKeywordLink{}, "research_keyword_links", []string{"uk_res_kwl_ws_mkt_rec_kw", "idx_res_kwl_ws_mkt_rec_rank"}},
		{&model.ResearchLog{}, "research_logs", []string{"uk_res_log_ws_mkt_rec_op", "idx_res_log_ws_mkt_rec_id"}},
		{&model.ResearchImportBatch{}, "research_import_batches", []string{"idx_res_imp_ws_mkt_created"}},
		{&model.ResearchImportRow{}, "research_import_rows", []string{"uk_res_impr_batch_row", "idx_res_impr_ws_mkt_batch_id"}},
		{&model.ResearchCostPlan{}, "research_cost_plans", []string{"idx_res_cost_ws_mkt_rec"}},
		{&model.ResearchReviewInsight{}, "research_review_insights", []string{"idx_res_rev_ws_mkt_rec"}},
	}
}

// Migrate 执行受控表结构同步与索引校验（仅建表和补齐索引，不搬运/修改业务数据；全程使用 GORM Migrator，零手写 SQL）。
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
		report.Applied = true
	}

	checks, err := VerifySchema(ctx, gdb)
	report.Tables = checks
	if err != nil {
		return report, err
	}
	return report, nil
}

// VerifySchema 校验全部 9 张表和核心唯一索引/联合索引是否存在。
func VerifySchema(ctx context.Context, gdb *gorm.DB) ([]TableCheck, error) {
	migrator := gdb.WithContext(ctx).Migrator()
	specs := expectedSchema()
	checks := make([]TableCheck, 0, len(specs))
	var missing []string

	for _, spec := range specs {
		check := TableCheck{
			Table:  spec.table,
			Exists: migrator.HasTable(spec.model),
		}
		if !check.Exists {
			missing = append(missing, fmt.Sprintf("table %s", spec.table))
		} else {
			for _, idx := range spec.indexes {
				if !migrator.HasIndex(spec.model, idx) {
					check.MissingIndexes = append(check.MissingIndexes, idx)
					missing = append(missing, fmt.Sprintf("index %s.%s", spec.table, idx))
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
