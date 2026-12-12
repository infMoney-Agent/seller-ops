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
		{&model.ImportTask{}, "import_tasks", []string{"uk_import_task_no", "idx_import_task_ws_status", "idx_imp_ws_mkt_created", "uk_imp_task_research_public_id"}},
		{&model.ImportRecord{}, "import_records", []string{"uk_task_row", "idx_import_rec_ws_task", "idx_impr_ws_mkt_task_id", "idx_impr_kind"}},
		{&model.ExportTask{}, "export_tasks", []string{"uk_export_task_no", "idx_export_task_ws"}},
		{&model.Product{}, "products", []string{"uk_prod_ws_mkt_asin", "idx_prod_ws_parent", "idx_prod_ws_updated", "idx_prod_ws_in_screening"}},
		{&model.ProductMonthlyMetric{}, "product_monthly_metrics", []string{"uk_pm_ws_mkt_asin_month", "idx_pm_ws_mkt_month", "idx_pm_item"}},
		{&model.ProductEvaluation{}, "product_evaluations", []string{"uk_eval_ws_mkt_prod", "uk_eval_ws_mkt_asin", "idx_eval_ws_status", "idx_eval_ws_mkt_res_status", "uk_eval_research_public_id"}},
		{&model.ProductEvaluationLog{}, "product_evaluation_logs", []string{"uk_eval_log_ws_mkt_eval_op", "idx_eval_log_ws_mkt_eval_id", "idx_eval_log_ws_prod", "idx_eval_log_scope", "uk_eval_log_research_public_id"}},
		{&model.ProductEvaluationCompetitor{}, "product_evaluation_competitors", []string{"uk_eval_comp_ws_mkt_eval_asin", "idx_eval_comp_ws_mkt_eval_sort"}},
		{&model.ProductEvaluationReview{}, "product_evaluation_reviews", []string{"idx_eval_rev_ws_mkt_eval", "idx_eval_rev_ws_asin_ext"}},
		{&model.ProductEvaluationReviewAnalysis{}, "product_evaluation_review_analyses", []string{"uk_eval_ra_ws_req", "uk_eval_ra_active_dedupe", "idx_eval_ra_latest"}},
		{&model.ProductEvaluationReviewAnalysisAdoption{}, "product_evaluation_review_analysis_adoptions", []string{"uk_eval_raa_analysis_cand", "idx_eval_raa_ws_eval_analysis"}},
		{&model.ProductEvaluationKeyword{}, "product_evaluation_keywords", []string{"uk_eval_kwl_ws_mkt_eval_kw", "idx_eval_kwl_ws_mkt_eval_rank"}},
		{&model.Keyword{}, "keywords", []string{"uk_kw_ws_mkt_norm", "uk_kw_ws_mkt_id"}},
		{&model.KeywordMonthlyMetric{}, "keyword_monthly_metrics", []string{"uk_km_ws_mkt_kw_month", "idx_km_ws_mkt_month"}},
		{&model.ProfitCalculation{}, "profit_calculations", []string{"idx_profit_ws_kind_item", "idx_profit_ws_mkt_eval", "uk_profit_cost_plan_public_id"}},
		{&model.ScreeningConfig{}, "screening_configs", []string{"uk_cfg_ws_kind_ver", "idx_cfg_ws_kind_active"}},
		{&model.ScreeningJob{}, "screening_jobs", []string{"idx_sjob_ws_kind_state"}},
	}
}

// Migrate 执行受控表结构同步与索引校验（17 张目标物理表）。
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
		if err := ConsolidateChildSalesColumns(ctx, gdb); err != nil {
			return nil, fmt.Errorf("consolidate child sales columns: %w", err)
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

// VerifySchema 校验全部 17 张目标表和核心唯一索引/联合索引是否存在。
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
