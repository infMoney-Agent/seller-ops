package migrationv2

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"gorm.io/gorm"
	)

// TableReconcileResult 记录单张目标表的全字段独立对账结果。
type TableReconcileResult struct {
	Table        string `json:"table"`
	ExpectedRows int    `json:"expected_rows"`
	ActualRows   int    `json:"actual_rows"`
	ExtraRows    int    `json:"extra_rows"`
	MissingRows  int    `json:"missing_rows"`
	FieldDiffs   int    `json:"field_diffs"`
	OK           bool   `json:"ok"`
}

// ReconcileReport 汇总 17 张目标表的全字段独立对账报告（不含业务明细值）。
type ReconcileReport struct {
	TargetTablesMatched bool                   `json:"target_tables_matched"`
	Tables              []TableReconcileResult `json:"tables"`
	TotalDiffs          int                    `json:"total_diffs"`
	Diagnostics         []string               `json:"diagnostics"` // 仅含 table/id/column，不含业务值
	DurationMillis      int64                  `json:"duration_ms"`
}

func (r *ReconcileReport) addDiff(tbl string, id uint64, col string) {
	r.TotalDiffs++
	if len(r.Diagnostics) < 50 {
		r.Diagnostics = append(r.Diagnostics, fmt.Sprintf("%s[id=%d].%s", tbl, id, col))
	}
}

func (r *ReconcileReport) addExtra(tbl string, id uint64) {
	r.TotalDiffs++
	if len(r.Diagnostics) < 50 {
		r.Diagnostics = append(r.Diagnostics, fmt.Sprintf("%s[id=%d]:EXTRA_ROW", tbl, id))
	}
}

func (r *ReconcileReport) addMissing(tbl string, id uint64) {
	r.TotalDiffs++
	if len(r.Diagnostics) < 50 {
		r.Diagnostics = append(r.Diagnostics, fmt.Sprintf("%s[id=%d]:MISSING_ROW", tbl, id))
	}
}

type expectedResRef struct {
	EvalID    uint64
	ProductID uint64
	ASIN      string
}

// ReconcileAll 独立从目标库读回全部 17 张表的全部行与全部列，并与只读源库逐行逐字段比对（含额外行与缺失行检测）。
func ReconcileAll(ctx context.Context, srcDB, dstDB *gorm.DB, st *CheckpointState) (*ReconcileReport, error) {
	start := time.Now()
	if st == nil {
		return nil, fmt.Errorf("checkpoint state is required for reconciliation")
	}
	if st.Version != CurrentCheckpointVersion {
		return nil, fmt.Errorf("unsupported checkpoint version %q for reconciliation (expected %q)", st.Version, CurrentCheckpointVersion)
	}
	srcID, dstID, err := ValidateSourceTargetGuard(ctx, srcDB, dstDB)
	if err != nil {
		return nil, err
	}
	if st.SourceIdentity != srcID {
		return nil, fmt.Errorf("reconcile source identity mismatch: checkpoint=%+v actual=%+v", st.SourceIdentity, srcID)
	}
	if st.TargetIdentity != dstID {
		return nil, fmt.Errorf("reconcile target identity mismatch: checkpoint=%+v actual=%+v", st.TargetIdentity, dstID)
	}
	if err := ValidateFrozenOffsets(st.Offsets, st.SourceFingerprint); err != nil {
		return nil, fmt.Errorf("reconcile checkpoint offset validation: %w", err)
	}
	rep := &ReconcileReport{}

	// 1. 严格校验目标库物理表清单 == 17 张目标表
	var actualTables []string
	if err := dstDB.WithContext(ctx).Raw("SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE() ORDER BY table_name").Scan(&actualTables).Error; err != nil {
		return nil, fmt.Errorf("list target tables: %w", err)
	}
	expectedTables := SortedTargetTables()
	if len(actualTables) != len(expectedTables) {
		rep.TotalDiffs++
		rep.Diagnostics = append(rep.Diagnostics, fmt.Sprintf("table_count: expected=%d actual=%d", len(expectedTables), len(actualTables)))
	} else {
		matched := true
		for i := range expectedTables {
			if actualTables[i] != expectedTables[i] {
				matched = false
				rep.TotalDiffs++
				rep.Diagnostics = append(rep.Diagnostics, fmt.Sprintf("table_mismatch: expected=%s actual=%s", expectedTables[i], actualTables[i]))
			}
		}
		rep.TargetTablesMatched = matched
	}

	remapBatch := func(old *uint64) *uint64 {
		if old == nil {
			return nil
		}
		v := st.Offsets.ResearchImportBatchOffset + *old
		return &v
	}

	// 构建 research_id -> (evaluation_id, product_id, asin) 权威预期映射（仅依赖源库，不信目标库）
	srcItemsByKey := map[string]LegacyScreeningItem{}
	var allSrcItems []LegacyScreeningItem
	if err := srcDB.WithContext(ctx).Unscoped().Order("id ASC").Find(&allSrcItems).Error; err != nil {
		return nil, err
	}
	for _, it := range allSrcItems {
		srcItemsByKey[fmt.Sprintf("%d|US|%s", it.WorkspaceID, it.ASIN)] = it
	}

	var allSrcRPs []LegacyResearchProduct
	if err := srcDB.WithContext(ctx).Order("id ASC").Find(&allSrcRPs).Error; err != nil {
		return nil, err
	}
	rpByKey := map[string]LegacyResearchProduct{}
	for _, rp := range allSrcRPs {
		rpByKey[fmt.Sprintf("%d|%s|%s", rp.WorkspaceID, rp.Marketplace, rp.ASIN)] = rp
	}

	var allSrcRRs []LegacyResearchRecord
	if err := srcDB.WithContext(ctx).Order("id ASC").Find(&allSrcRRs).Error; err != nil {
		return nil, err
	}
	rrByKey := map[string]LegacyResearchRecord{}
	resRefByOldID := map[uint64]expectedResRef{}
	for _, rr := range allSrcRRs {
		key := fmt.Sprintf("%d|%s|%s", rr.WorkspaceID, rr.Marketplace, rr.TargetASIN)
		rrByKey[key] = rr
		var prodID, evalID uint64
		if si, ok := srcItemsByKey[key]; ok {
			prodID = si.ID
			evalID = si.ID
		} else {
			if rp, ok := rpByKey[key]; ok {
				prodID = st.Offsets.ResearchOnlyProductOffset + rp.ID
			} else {
				prodID = st.Offsets.ResearchOnlyPlaceholderProductOffset + rr.ID
			}
			evalID = st.Offsets.ResearchOnlyEvalOffset + rr.ID
		}
		resRefByOldID[rr.ID] = expectedResRef{EvalID: evalID, ProductID: prodID, ASIN: rr.TargetASIN}
	}

	// 2. 逐表独立全字段对账（全部 17 张表）
	if err := reconcileWorkspaces(ctx, srcDB, dstDB, rep); err != nil {
		return nil, err
	}
	if err := reconcileWorkspaceMembers(ctx, srcDB, dstDB, rep); err != nil {
		return nil, err
	}
	if err := reconcileExportTasks(ctx, srcDB, dstDB, rep); err != nil {
		return nil, err
	}
	if err := reconcileScreeningConfigs(ctx, srcDB, dstDB, rep); err != nil {
		return nil, err
	}
	if err := reconcileScreeningJobs(ctx, srcDB, dstDB, rep); err != nil {
		return nil, err
	}
	if err := reconcileImportTasks(ctx, srcDB, dstDB, st, rep); err != nil {
		return nil, err
	}
	if err := reconcileImportRecords(ctx, srcDB, dstDB, st, rep); err != nil {
		return nil, err
	}
	if err := reconcileProducts(ctx, allSrcItems, allSrcRPs, allSrcRRs, srcItemsByKey, rpByKey, dstDB, st, remapBatch, rep); err != nil {
		return nil, err
	}
	if err := reconcileMonthlyMetrics(ctx, srcDB, dstDB, remapBatch, rep); err != nil {
		return nil, err
	}
	if err := reconcileEvaluations(ctx, allSrcItems, allSrcRRs, srcItemsByKey, rrByKey, resRefByOldID, dstDB, rep); err != nil {
		return nil, err
	}
	if err := reconcileEvaluationLogs(ctx, srcDB, dstDB, st, resRefByOldID, rep); err != nil {
		return nil, err
	}
	if err := reconcileCompetitors(ctx, srcDB, dstDB, resRefByOldID, rep); err != nil {
		return nil, err
	}
	if err := reconcileReviews(ctx, srcDB, dstDB, resRefByOldID, rep); err != nil {
		return nil, err
	}
	if err := reconcileKeywords(ctx, srcDB, dstDB, remapBatch, rep); err != nil {
		return nil, err
	}
	if err := reconcileKeywordMonthly(ctx, srcDB, dstDB, remapBatch, rep); err != nil {
		return nil, err
	}
	if err := reconcileKeywordLinks(ctx, srcDB, dstDB, resRefByOldID, rep); err != nil {
		return nil, err
	}
	if err := reconcileProfits(ctx, srcDB, dstDB, st, resRefByOldID, rep); err != nil {
		return nil, err
	}

	sort.Slice(rep.Tables, func(i, j int) bool { return rep.Tables[i].Table < rep.Tables[j].Table })
	rep.DurationMillis = time.Since(start).Milliseconds()
	return rep, nil
}

// --- 通用比较辅助函数 ---

func eqFloat(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
func eqFloatPtr(a, b *float64) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return eqFloat(*a, *b)
}
func eqIntPtr(a, b *int) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
func eqInt16Ptr(a, b *int16) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
func eqInt32Ptr(a, b *int32) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
func eqInt64Ptr(a, b *int64) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
func eqU64Ptr(a, b *uint64) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
func eqStrPtr(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
func eqBoolPtr(a, b *bool) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
func eqTime(a, b time.Time) bool {
	return a.UTC().Truncate(time.Microsecond).Equal(b.UTC().Truncate(time.Microsecond))
}
func eqTimeMs(a, b time.Time) bool {
	return a.UTC().Truncate(time.Millisecond).Equal(b.UTC().Truncate(time.Millisecond))
}
func eqTimePtr(a, b *time.Time) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return eqTime(*a, *b)
}
func eqDatePtr(a, b *time.Time) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return a.UTC().Format("2006-01-02") == b.UTC().Format("2006-01-02")
}
func eqDeletedAt(a, b gorm.DeletedAt) bool {
	if a.Valid != b.Valid {
		return false
	}
	if !a.Valid {
		return true
	}
	return eqTimeMs(a.Time, b.Time)
}
func eqJSON(a, b []byte) bool {
	if bytes.Equal(a, b) {
		return true
	}
	da, errA := CanonicalJSONDigest(a)
	db, errB := CanonicalJSONDigest(b)
	return errA == nil && errB == nil && da == db
}

func checkField(rep *ReconcileReport, res *TableReconcileResult, id uint64, col string, ok bool) {
	if !ok {
		res.FieldDiffs++
		rep.addDiff(res.Table, id, col)
	}
}

func finalizeTableResult(rep *ReconcileReport, res TableReconcileResult) {
	res.OK = res.ExpectedRows == res.ActualRows && res.ExtraRows == 0 && res.MissingRows == 0 && res.FieldDiffs == 0
	rep.Tables = append(rep.Tables, res)
}

// --- 17 张表逐一全字段对账实现 ---

func reconcileWorkspaces(ctx context.Context, srcDB, dstDB *gorm.DB, rep *ReconcileReport) error {
	var src, dst []LegacyWorkspace
	if err := srcDB.WithContext(ctx).Unscoped().Order("id ASC").Find(&src).Error; err != nil {
		return err
	}
	if err := dstDB.WithContext(ctx).Unscoped().Order("id ASC").Find(&dst).Error; err != nil {
		return err
	}
	res := TableReconcileResult{Table: "workspaces", ExpectedRows: len(src), ActualRows: len(dst)}
	dm := make(map[uint64]LegacyWorkspace, len(dst))
	for _, r := range dst {
		dm[r.ID] = r
	}
	seen := make(map[uint64]bool, len(src))
	for _, s := range src {
		seen[s.ID] = true
		d, ok := dm[s.ID]
		if !ok {
			res.MissingRows++
			rep.addMissing(res.Table, s.ID)
			continue
		}
		checkField(rep, &res, s.ID, "code", s.Code == d.Code)
		checkField(rep, &res, s.ID, "name", s.Name == d.Name)
		checkField(rep, &res, s.ID, "status", s.Status == d.Status)
		checkField(rep, &res, s.ID, "created_by", s.CreatedBy == d.CreatedBy)
		checkField(rep, &res, s.ID, "created_at", eqTimeMs(s.CreatedAt, d.CreatedAt))
		checkField(rep, &res, s.ID, "updated_at", eqTimeMs(s.UpdatedAt, d.UpdatedAt))
		checkField(rep, &res, s.ID, "deleted_at", eqDeletedAt(s.DeletedAt, d.DeletedAt))
	}
	for id := range dm {
		if !seen[id] {
			res.ExtraRows++
			rep.addExtra(res.Table, id)
		}
	}
	finalizeTableResult(rep, res)
	return nil
}

func reconcileWorkspaceMembers(ctx context.Context, srcDB, dstDB *gorm.DB, rep *ReconcileReport) error {
	var src, dst []LegacyWorkspaceMember
	if err := srcDB.WithContext(ctx).Unscoped().Order("id ASC").Find(&src).Error; err != nil {
		return err
	}
	if err := dstDB.WithContext(ctx).Unscoped().Order("id ASC").Find(&dst).Error; err != nil {
		return err
	}
	res := TableReconcileResult{Table: "workspace_members", ExpectedRows: len(src), ActualRows: len(dst)}
	dm := make(map[uint64]LegacyWorkspaceMember, len(dst))
	for _, r := range dst {
		dm[r.ID] = r
	}
	seen := make(map[uint64]bool, len(src))
	for _, s := range src {
		seen[s.ID] = true
		d, ok := dm[s.ID]
		if !ok {
			res.MissingRows++
			rep.addMissing(res.Table, s.ID)
			continue
		}
		checkField(rep, &res, s.ID, "workspace_id", s.WorkspaceID == d.WorkspaceID)
		checkField(rep, &res, s.ID, "user_id", s.UserID == d.UserID)
		checkField(rep, &res, s.ID, "role", s.Role == d.Role)
		checkField(rep, &res, s.ID, "status", s.Status == d.Status)
		checkField(rep, &res, s.ID, "created_at", eqTimeMs(s.CreatedAt, d.CreatedAt))
		checkField(rep, &res, s.ID, "updated_at", eqTimeMs(s.UpdatedAt, d.UpdatedAt))
		checkField(rep, &res, s.ID, "deleted_at", eqDeletedAt(s.DeletedAt, d.DeletedAt))
	}
	for id := range dm {
		if !seen[id] {
			res.ExtraRows++
			rep.addExtra(res.Table, id)
		}
	}
	finalizeTableResult(rep, res)
	return nil
}

func reconcileExportTasks(ctx context.Context, srcDB, dstDB *gorm.DB, rep *ReconcileReport) error {
	var src, dst []LegacyExportTask
	if err := srcDB.WithContext(ctx).Unscoped().Order("id ASC").Find(&src).Error; err != nil {
		return err
	}
	if err := dstDB.WithContext(ctx).Unscoped().Order("id ASC").Find(&dst).Error; err != nil {
		return err
	}
	res := TableReconcileResult{Table: "export_tasks", ExpectedRows: len(src), ActualRows: len(dst)}
	dm := make(map[uint64]LegacyExportTask, len(dst))
	for _, r := range dst {
		dm[r.ID] = r
	}
	seen := make(map[uint64]bool, len(src))
	for _, s := range src {
		seen[s.ID] = true
		d, ok := dm[s.ID]
		if !ok {
			res.MissingRows++
			rep.addMissing(res.Table, s.ID)
			continue
		}
		checkField(rep, &res, s.ID, "workspace_id", s.WorkspaceID == d.WorkspaceID)
		checkField(rep, &res, s.ID, "task_no", s.TaskNo == d.TaskNo)
		checkField(rep, &res, s.ID, "filter_params", eqJSON(s.FilterParams, d.FilterParams))
		checkField(rep, &res, s.ID, "status", s.Status == d.Status)
		checkField(rep, &res, s.ID, "exported_rows", s.ExportedRows == d.ExportedRows)
		checkField(rep, &res, s.ID, "file_path", s.FilePath == d.FilePath)
		checkField(rep, &res, s.ID, "error_message", s.ErrorMessage == d.ErrorMessage)
		checkField(rep, &res, s.ID, "operator_id", s.OperatorID == d.OperatorID)
		checkField(rep, &res, s.ID, "finished_at", eqTimePtr(s.FinishedAt, d.FinishedAt))
		checkField(rep, &res, s.ID, "created_at", eqTimeMs(s.CreatedAt, d.CreatedAt))
		checkField(rep, &res, s.ID, "updated_at", eqTimeMs(s.UpdatedAt, d.UpdatedAt))
		checkField(rep, &res, s.ID, "deleted_at", eqDeletedAt(s.DeletedAt, d.DeletedAt))
	}
	for id := range dm {
		if !seen[id] {
			res.ExtraRows++
			rep.addExtra(res.Table, id)
		}
	}
	finalizeTableResult(rep, res)
	return nil
}

func reconcileScreeningConfigs(ctx context.Context, srcDB, dstDB *gorm.DB, rep *ReconcileReport) error {
	var src, dst []LegacyScreeningConfig
	if err := srcDB.WithContext(ctx).Unscoped().Where("workspace_id > 0").Order("id ASC").Find(&src).Error; err != nil {
		return err
	}
	if err := dstDB.WithContext(ctx).Unscoped().Where("workspace_id > 0").Order("id ASC").Find(&dst).Error; err != nil {
		return err
	}
	res := TableReconcileResult{Table: "screening_configs", ExpectedRows: len(src), ActualRows: len(dst)}
	dm := make(map[uint64]LegacyScreeningConfig, len(dst))
	for _, r := range dst {
		dm[r.ID] = r
	}
	seen := make(map[uint64]bool, len(src))
	for _, s := range src {
		seen[s.ID] = true
		d, ok := dm[s.ID]
		if !ok {
			res.MissingRows++
			rep.addMissing(res.Table, s.ID)
			continue
		}
		checkField(rep, &res, s.ID, "workspace_id", s.WorkspaceID == d.WorkspaceID)
		checkField(rep, &res, s.ID, "kind", s.Kind == d.Kind)
		checkField(rep, &res, s.ID, "version", s.Version == d.Version)
		checkField(rep, &res, s.ID, "name", s.Name == d.Name)
		checkField(rep, &res, s.ID, "config", eqJSON(s.Config, d.Config))
		checkField(rep, &res, s.ID, "config_hash", s.ConfigHash == d.ConfigHash)
		checkField(rep, &res, s.ID, "active", s.Active == d.Active)
		checkField(rep, &res, s.ID, "created_by", s.CreatedBy == d.CreatedBy)
		checkField(rep, &res, s.ID, "created_at", eqTimeMs(s.CreatedAt, d.CreatedAt))
		checkField(rep, &res, s.ID, "updated_at", eqTimeMs(s.UpdatedAt, d.UpdatedAt))
		checkField(rep, &res, s.ID, "deleted_at", eqDeletedAt(s.DeletedAt, d.DeletedAt))
	}
	for id := range dm {
		if !seen[id] {
			res.ExtraRows++
			rep.addExtra(res.Table, id)
		}
	}
	// 同时校验 4 条系统级公开 ID 持久化高水位序列行（workspace_id = 0）已正确初始化且匹配当前最大公开 ID
	seqs := []struct {
		table string
		col   string
	}{
		{"product_evaluations", "research_public_id"},
		{"product_evaluation_logs", "research_log_public_id"},
		{"profit_calculations", "cost_plan_public_id"},
		{"import_tasks", "research_batch_public_id"},
	}
	for idx, s := range seqs {
		var maxPub uint64
		if err := dstDB.WithContext(ctx).Raw(fmt.Sprintf("SELECT COALESCE(MAX(`%s`), 0) FROM `%s`", s.col, s.table)).Scan(&maxPub).Error; err != nil {
			return err
		}
		var cfg LegacyScreeningConfig
		err := dstDB.WithContext(ctx).Unscoped().
			Where("workspace_id = 0 AND kind = ? AND version = 1", "sys_seq_"+s.col).
			First(&cfg).Error
		expectedCfg := []byte(fmt.Sprintf(`{"high_water":%d}`, maxPub))
		checkField(rep, &res, uint64(idx+1), "sys_seq_"+s.col, err == nil && eqJSON(expectedCfg, cfg.Config))
	}
	finalizeTableResult(rep, res)
	return nil
}

func reconcileScreeningJobs(ctx context.Context, srcDB, dstDB *gorm.DB, rep *ReconcileReport) error {
	var src, dst []LegacyScreeningJob
	if err := srcDB.WithContext(ctx).Unscoped().Order("id ASC").Find(&src).Error; err != nil {
		return err
	}
	if err := dstDB.WithContext(ctx).Unscoped().Order("id ASC").Find(&dst).Error; err != nil {
		return err
	}
	res := TableReconcileResult{Table: "screening_jobs", ExpectedRows: len(src), ActualRows: len(dst)}
	dm := make(map[uint64]LegacyScreeningJob, len(dst))
	for _, r := range dst {
		dm[r.ID] = r
	}
	seen := make(map[uint64]bool, len(src))
	for _, s := range src {
		seen[s.ID] = true
		d, ok := dm[s.ID]
		if !ok {
			res.MissingRows++
			rep.addMissing(res.Table, s.ID)
			continue
		}
		checkField(rep, &res, s.ID, "workspace_id", s.WorkspaceID == d.WorkspaceID)
		checkField(rep, &res, s.ID, "kind", s.Kind == d.Kind)
		checkField(rep, &res, s.ID, "state", s.State == d.State)
		checkField(rep, &res, s.ID, "idempotency_key", s.IdempotencyKey == d.IdempotencyKey)
		checkField(rep, &res, s.ID, "payload", eqJSON(s.Payload, d.Payload))
		checkField(rep, &res, s.ID, "result", eqJSON(s.Result, d.Result))
		checkField(rep, &res, s.ID, "undo_result", eqJSON(s.UndoResult, d.UndoResult))
		checkField(rep, &res, s.ID, "error_message", s.ErrorMessage == d.ErrorMessage)
		checkField(rep, &res, s.ID, "progress", s.Progress == d.Progress)
		checkField(rep, &res, s.ID, "attempts", s.Attempts == d.Attempts)
		checkField(rep, &res, s.ID, "expires_at", eqTimePtr(s.ExpiresAt, d.ExpiresAt))
		checkField(rep, &res, s.ID, "created_by", s.CreatedBy == d.CreatedBy)
		checkField(rep, &res, s.ID, "created_at", eqTimeMs(s.CreatedAt, d.CreatedAt))
		checkField(rep, &res, s.ID, "updated_at", eqTimeMs(s.UpdatedAt, d.UpdatedAt))
		checkField(rep, &res, s.ID, "deleted_at", eqDeletedAt(s.DeletedAt, d.DeletedAt))
	}
	for id := range dm {
		if !seen[id] {
			res.ExtraRows++
			rep.addExtra(res.Table, id)
		}
	}
	finalizeTableResult(rep, res)
	return nil
}

func reconcileImportTasks(ctx context.Context, srcDB, dstDB *gorm.DB, st *CheckpointState, rep *ReconcileReport) error {
	var srcTasks []LegacyImportTask
	var srcBatches []LegacyResearchImportBatch
	var dst []ImportTaskV2
	if err := srcDB.WithContext(ctx).Unscoped().Order("id ASC").Find(&srcTasks).Error; err != nil {
		return err
	}
	if err := srcDB.WithContext(ctx).Order("id ASC").Find(&srcBatches).Error; err != nil {
		return err
	}
	if err := dstDB.WithContext(ctx).Unscoped().Order("id ASC").Find(&dst).Error; err != nil {
		return err
	}
	res := TableReconcileResult{Table: "import_tasks", ExpectedRows: len(srcTasks) + len(srcBatches), ActualRows: len(dst)}
	dm := make(map[uint64]ImportTaskV2, len(dst))
	for _, r := range dst {
		dm[r.ID] = r
	}
	seen := make(map[uint64]bool, res.ExpectedRows)
	for _, s := range srcTasks {
		seen[s.ID] = true
		d, ok := dm[s.ID]
		if !ok {
			res.MissingRows++
			rep.addMissing(res.Table, s.ID)
			continue
		}
		checkField(rep, &res, s.ID, "import_kind", d.ImportKind == ImportKindScreening)
		checkField(rep, &res, s.ID, "workspace_id", s.WorkspaceID == d.WorkspaceID)
		checkField(rep, &res, s.ID, "task_no", s.TaskNo == d.TaskNo)
		checkField(rep, &res, s.ID, "file_name", s.FileName == d.FileName)
		checkField(rep, &res, s.ID, "source_type", s.SourceType == d.SourceType)
		checkField(rep, &res, s.ID, "status", s.Status == d.Status)
		checkField(rep, &res, s.ID, "total_rows", s.TotalRows == d.TotalRows)
		checkField(rep, &res, s.ID, "success_rows", s.SuccessRows == d.SuccessRows)
		checkField(rep, &res, s.ID, "failed_rows", s.FailedRows == d.FailedRows)
		checkField(rep, &res, s.ID, "skipped_rows", s.SkippedRows == d.SkippedRows)
		checkField(rep, &res, s.ID, "error_message", s.ErrorMessage == d.ErrorMessage)
		checkField(rep, &res, s.ID, "operator_id", s.OperatorID == d.OperatorID)
		checkField(rep, &res, s.ID, "finished_at", eqTimePtr(s.FinishedAt, d.FinishedAt))
		checkField(rep, &res, s.ID, "created_at", eqTimeMs(s.CreatedAt, d.CreatedAt))
		checkField(rep, &res, s.ID, "updated_at", eqTimeMs(s.UpdatedAt, d.UpdatedAt))
		checkField(rep, &res, s.ID, "deleted_at", eqDeletedAt(s.DeletedAt, d.DeletedAt))
	}
	for _, b := range srcBatches {
		id := st.Offsets.ResearchImportBatchOffset + b.ID
		seen[id] = true
		d, ok := dm[id]
		if !ok {
			res.MissingRows++
			rep.addMissing(res.Table, id)
			continue
		}
		checkField(rep, &res, id, "research_batch_public_id", eqU64Ptr(u64Ptr(b.ID), d.ResearchBatchPublicID))
		checkField(rep, &res, id, "workspace_id", b.WorkspaceID == d.WorkspaceID)
		checkField(rep, &res, id, "marketplace", b.Marketplace == d.Marketplace)
		checkField(rep, &res, id, "import_kind", b.Kind == d.ImportKind)
		checkField(rep, &res, id, "file_name", b.FileName == d.FileName)
		checkField(rep, &res, id, "file_sha256", b.FileSHA256 == d.FileSHA256)
		checkField(rep, &res, id, "mapping_version", b.MappingVersion == d.MappingVersion)
		checkField(rep, &res, id, "mapping_json", eqJSON(b.MappingJSON, d.MappingJSON))
		checkField(rep, &res, id, "normalization_version", b.NormalizationVersion == d.NormalizationVersion)
		checkField(rep, &res, id, "status", b.Status == d.Status)
		checkField(rep, &res, id, "preview_token_hash", b.PreviewTokenHash == d.PreviewTokenHash)
		checkField(rep, &res, id, "expires_at", d.ExpiresAt != nil && eqTime(b.ExpiresAt, *d.ExpiresAt))
		checkField(rep, &res, id, "total_rows", int(b.RowCount) == d.TotalRows)
		checkField(rep, &res, id, "failed_rows", int(b.ErrorCount) == d.FailedRows)
		checkField(rep, &res, id, "conflict_count", b.ConflictCount == d.ConflictCount)
		checkField(rep, &res, id, "operator_id", b.CreatedBy == d.OperatorID)
		checkField(rep, &res, id, "confirmed_by", eqStrPtr(b.ConfirmedBy, d.ConfirmedBy))
		checkField(rep, &res, id, "committed_at", eqTimePtr(b.CommittedAt, d.CommittedAt))
		checkField(rep, &res, id, "summary_json", eqJSON(b.SummaryJSON, d.SummaryJSON))
		checkField(rep, &res, id, "created_at", eqTime(b.CreatedAt, d.CreatedAt))
		checkField(rep, &res, id, "updated_at", eqTime(b.UpdatedAt, d.UpdatedAt))
	}
	for id := range dm {
		if !seen[id] {
			res.ExtraRows++
			rep.addExtra(res.Table, id)
		}
	}
	finalizeTableResult(rep, res)
	return nil
}

func reconcileImportRecords(ctx context.Context, srcDB, dstDB *gorm.DB, st *CheckpointState, rep *ReconcileReport) error {
	// 按分批方式对账 30k+ 行，同时校验目标总行数以检测额外行
	var srcRecCnt, srcRowCnt, dstCnt int64
	if err := srcDB.WithContext(ctx).Unscoped().Model(&LegacyImportRecord{}).Count(&srcRecCnt).Error; err != nil {
		return err
	}
	if err := srcDB.WithContext(ctx).Model(&LegacyResearchImportRow{}).Count(&srcRowCnt).Error; err != nil {
		return err
	}
	if err := dstDB.WithContext(ctx).Unscoped().Model(&ImportRecordV2{}).Count(&dstCnt).Error; err != nil {
		return err
	}
	res := TableReconcileResult{Table: "import_records", ExpectedRows: int(srcRecCnt + srcRowCnt), ActualRows: int(dstCnt)}

	const chunkSize = 500
	var lastID uint64
	matchedCount := 0
	for {
		var srcBatch []LegacyImportRecord
		if err := srcDB.WithContext(ctx).Unscoped().Where("id > ?", lastID).Order("id ASC").Limit(chunkSize).Find(&srcBatch).Error; err != nil {
			return err
		}
		if len(srcBatch) == 0 {
			break
		}
		ids := make([]uint64, len(srcBatch))
		for i, s := range srcBatch {
			ids[i] = s.ID
			lastID = s.ID
		}
		var dstBatch []ImportRecordV2
		if err := dstDB.WithContext(ctx).Unscoped().Where("id IN ?", ids).Find(&dstBatch).Error; err != nil {
			return err
		}
		dm := make(map[uint64]ImportRecordV2, len(dstBatch))
		for _, d := range dstBatch {
			dm[d.ID] = d
		}
		for _, s := range srcBatch {
			d, ok := dm[s.ID]
			if !ok {
				res.MissingRows++
				rep.addMissing(res.Table, s.ID)
				continue
			}
			matchedCount++
			checkField(rep, &res, s.ID, "record_kind", d.RecordKind == RecordKindScreening)
			checkField(rep, &res, s.ID, "workspace_id", s.WorkspaceID == d.WorkspaceID)
			checkField(rep, &res, s.ID, "task_id", s.TaskID == d.TaskID)
			checkField(rep, &res, s.ID, "row_no", s.RowNo == d.RowNo)
			checkField(rep, &res, s.ID, "asin", s.ASIN == d.ASIN)
			checkField(rep, &res, s.ID, "raw_payload", eqJSON(s.RawPayload, d.RawPayload))
			checkField(rep, &res, s.ID, "status", s.Status == d.Status)
			checkField(rep, &res, s.ID, "error_message", s.ErrorMessage == d.ErrorMessage)
			checkField(rep, &res, s.ID, "created_at", eqTimeMs(s.CreatedAt, d.CreatedAt))
			checkField(rep, &res, s.ID, "updated_at", eqTimeMs(s.UpdatedAt, d.UpdatedAt))
			checkField(rep, &res, s.ID, "deleted_at", eqDeletedAt(s.DeletedAt, d.DeletedAt))
		}
	}

	var lastRowID uint64
	for {
		var srcRows []LegacyResearchImportRow
		if err := srcDB.WithContext(ctx).Where("id > ?", lastRowID).Order("id ASC").Limit(chunkSize).Find(&srcRows).Error; err != nil {
			return err
		}
		if len(srcRows) == 0 {
			break
		}
		ids := make([]uint64, len(srcRows))
		for i, r := range srcRows {
			ids[i] = st.Offsets.ResearchImportRowOffset + r.ID
			lastRowID = r.ID
		}
		var dstBatch []ImportRecordV2
		if err := dstDB.WithContext(ctx).Unscoped().Where("id IN ?", ids).Find(&dstBatch).Error; err != nil {
			return err
		}
		dm := make(map[uint64]ImportRecordV2, len(dstBatch))
		for _, d := range dstBatch {
			dm[d.ID] = d
		}
		for _, r := range srcRows {
			id := st.Offsets.ResearchImportRowOffset + r.ID
			d, ok := dm[id]
			if !ok {
				res.MissingRows++
				rep.addMissing(res.Table, id)
				continue
			}
			matchedCount++
			checkField(rep, &res, id, "record_kind", d.RecordKind == RecordKindResearch)
			checkField(rep, &res, id, "workspace_id", r.WorkspaceID == d.WorkspaceID)
			checkField(rep, &res, id, "marketplace", r.Marketplace == d.Marketplace)
			checkField(rep, &res, id, "task_id", st.Offsets.ResearchImportBatchOffset+r.BatchID == d.TaskID)
			checkField(rep, &res, id, "row_no", int(r.RowNumber) == d.RowNo)
			checkField(rep, &res, id, "entity_key", r.EntityKey == d.EntityKey)
			checkField(rep, &res, id, "normalized_json", eqJSON(r.NormalizedJSON, d.NormalizedJSON))
			checkField(rep, &res, id, "base_revision", eqU64Ptr(r.BaseRevision, d.BaseRevision))
			checkField(rep, &res, id, "action", r.Action == d.Action)
			checkField(rep, &res, id, "issues_json", eqJSON(r.IssuesJSON, d.IssuesJSON))
			checkField(rep, &res, id, "resolution", eqStrPtr(r.Resolution, d.Resolution))
		}
	}

	if int(dstCnt) > matchedCount {
		res.ExtraRows = int(dstCnt) - matchedCount
		rep.TotalDiffs += res.ExtraRows
		rep.Diagnostics = append(rep.Diagnostics, fmt.Sprintf("import_records:EXTRA_ROWS=%d", res.ExtraRows))
	}
	finalizeTableResult(rep, res)
	return nil
}

func reconcileProducts(
	ctx context.Context,
	srcItems []LegacyScreeningItem,
	srcRPs []LegacyResearchProduct,
	srcRRs []LegacyResearchRecord,
	srcItemsByKey map[string]LegacyScreeningItem,
	rpByKey map[string]LegacyResearchProduct,
	dstDB *gorm.DB,
	st *CheckpointState,
	remapBatch func(*uint64) *uint64,
	rep *ReconcileReport,
) error {
	// 计算预期全部目标 product 键集合
	type expectedProd struct {
		ID uint64
		SI *LegacyScreeningItem
		RP *LegacyResearchProduct
	}
	expByID := map[uint64]*expectedProd{}
	seenKeys := map[string]uint64{}
	for i := range srcItems {
		si := &srcItems[i]
		key := fmt.Sprintf("%d|US|%s", si.WorkspaceID, si.ASIN)
		seenKeys[key] = si.ID
		expByID[si.ID] = &expectedProd{ID: si.ID, SI: si}
	}
	for i := range srcRPs {
		rp := &srcRPs[i]
		key := fmt.Sprintf("%d|%s|%s", rp.WorkspaceID, rp.Marketplace, rp.ASIN)
		if id, ok := seenKeys[key]; ok {
			expByID[id].RP = rp
		} else {
			id := st.Offsets.ResearchOnlyProductOffset + rp.ID
			seenKeys[key] = id
			expByID[id] = &expectedProd{ID: id, RP: rp}
		}
	}
	for _, rr := range srcRRs {
		key := fmt.Sprintf("%d|%s|%s", rr.WorkspaceID, rr.Marketplace, rr.TargetASIN)
		if _, ok := seenKeys[key]; !ok {
			id := st.Offsets.ResearchOnlyPlaceholderProductOffset + rr.ID
			seenKeys[key] = id
			expByID[id] = &expectedProd{ID: id}
		}
	}

	var dstCnt int64
	if err := dstDB.WithContext(ctx).Unscoped().Model(&ProductV2{}).Count(&dstCnt).Error; err != nil {
		return err
	}
	res := TableReconcileResult{Table: "products", ExpectedRows: len(expByID), ActualRows: int(dstCnt)}

	const chunkSize = 500
	var lastID uint64
	seenDst := map[uint64]bool{}
	for {
		var dstBatch []ProductV2
		if err := dstDB.WithContext(ctx).Unscoped().Where("id > ?", lastID).Order("id ASC").Limit(chunkSize).Find(&dstBatch).Error; err != nil {
			return err
		}
		if len(dstBatch) == 0 {
			break
		}
		for _, d := range dstBatch {
			lastID = d.ID
			seenDst[d.ID] = true
			exp, ok := expByID[d.ID]
			if !ok {
				res.ExtraRows++
				rep.addExtra(res.Table, d.ID)
				continue
			}
			if exp.SI != nil {
				s := exp.SI
				checkField(rep, &res, d.ID, "in_screening", d.InScreening)
				checkField(rep, &res, d.ID, "workspace_id", s.WorkspaceID == d.WorkspaceID)
				checkField(rep, &res, d.ID, "marketplace", d.Marketplace == "US")
				checkField(rep, &res, d.ID, "asin", s.ASIN == d.ASIN)
				checkField(rep, &res, d.ID, "parent_asin", s.ParentASIN == d.ParentASIN)
				checkField(rep, &res, d.ID, "is_parent", s.IsParent == d.IsParent)
				checkField(rep, &res, d.ID, "child_count", s.ChildCount == d.ChildCount)
				checkField(rep, &res, d.ID, "title_zh", s.TitleZh == d.TitleZh)
				checkField(rep, &res, d.ID, "title_en", s.TitleEn == d.TitleEn)
				checkField(rep, &res, d.ID, "brand", s.Brand == d.Brand)
				checkField(rep, &res, d.ID, "brand_category", s.BrandCategory == d.BrandCategory)
				checkField(rep, &res, d.ID, "category_path", s.CategoryPath == d.CategoryPath)
				checkField(rep, &res, d.ID, "category_zh", s.CategoryZh == d.CategoryZh)
				checkField(rep, &res, d.ID, "image_url", s.ImageURL == d.ImageURL)
				checkField(rep, &res, d.ID, "listing_period", s.ListingPeriod == d.ListingPeriod)
				checkField(rep, &res, d.ID, "latest_price", eqFloat(s.LatestPrice, d.LatestPrice))
				checkField(rep, &res, d.ID, "currency", s.Currency == d.Currency)
				checkField(rep, &res, d.ID, "latest_sales", s.LatestSales == d.LatestSales)
				checkField(rep, &res, d.ID, "child_sales", eqIntPtr(s.ChildSales, d.ChildSales))
				checkField(rep, &res, d.ID, "rating", eqFloat(s.Rating, d.Rating))
				checkField(rep, &res, d.ID, "review_count", s.ReviewCount == d.ReviewCount)
				checkField(rep, &res, d.ID, "item_dimensions", s.ItemDimensions == d.ItemDimensions)
				checkField(rep, &res, d.ID, "package_dimensions", s.PackageDimensions == d.PackageDimensions)
				checkField(rep, &res, d.ID, "net_weight_grams", eqFloat(s.NetWeightGrams, d.NetWeightGrams))
				checkField(rep, &res, d.ID, "gross_weight_grams", eqFloat(s.GrossWeightGrams, d.GrossWeightGrams))
				checkField(rep, &res, d.ID, "last_import_task_id", eqU64Ptr(s.LastImportTaskID, d.LastImportTaskID))
				checkField(rep, &res, d.ID, "source_data", eqJSON(s.SourceData, d.SourceData))
				checkField(rep, &res, d.ID, "source_family_rank", s.SourceFamilyRank == d.SourceFamilyRank)
				checkField(rep, &res, d.ID, "profit_source_data", eqJSON(s.ProfitSourceData, d.ProfitSourceData))
				checkField(rep, &res, d.ID, "created_at", eqTimeMs(s.CreatedAt, d.CreatedAt))
				checkField(rep, &res, d.ID, "updated_at", eqTimeMs(s.UpdatedAt, d.UpdatedAt))
				checkField(rep, &res, d.ID, "deleted_at", eqDeletedAt(s.DeletedAt, d.DeletedAt))
			} else {
				checkField(rep, &res, d.ID, "in_screening", !d.InScreening)
			}
			if exp.RP != nil {
				rp := exp.RP
				checkField(rep, &res, d.ID, "has_research_fact", d.HasResearchFact)
				checkField(rep, &res, d.ID, "legacy_research_product_id", eqU64Ptr(u64Ptr(rp.ID), d.LegacyResearchProductID))
				checkField(rep, &res, d.ID, "research_parent_asin", eqStrPtr(rp.ParentASIN, d.ResearchParentASIN))
				checkField(rep, &res, d.ID, "research_title", eqStrPtr(rp.Title, d.ResearchTitle))
				checkField(rep, &res, d.ID, "research_currency", eqStrPtr(strPtr(rp.Currency), d.ResearchCurrency))
				checkField(rep, &res, d.ID, "price_minor", eqInt64Ptr(rp.PriceMinor, d.PriceMinor))
				checkField(rep, &res, d.ID, "price_as_of", eqTimePtr(rp.PriceAsOf, d.PriceAsOf))
				checkField(rep, &res, d.ID, "fulfillment", eqStrPtr(rp.Fulfillment, d.Fulfillment))
				checkField(rep, &res, d.ID, "launch_date", eqDatePtr(rp.LaunchDate, d.LaunchDate))
				checkField(rep, &res, d.ID, "rating_hundredths", eqInt16Ptr(rp.RatingHundredths, d.RatingHundredths))
				checkField(rep, &res, d.ID, "research_review_count", eqInt64Ptr(rp.ReviewCount, d.ResearchReviewCount))
				checkField(rep, &res, d.ID, "fact_source", eqStrPtr(strPtr(rp.Source), d.FactSource))
				checkField(rep, &res, d.ID, "fact_source_as_of", eqTimePtr(rp.SourceAsOf, d.FactSourceAsOf))
				checkField(rep, &res, d.ID, "fact_import_batch_id", eqU64Ptr(remapBatch(rp.ImportBatchID), d.FactImportBatchID))
				checkField(rep, &res, d.ID, "fact_revision", rp.Revision == d.FactRevision)
				checkField(rep, &res, d.ID, "field_provenance", eqJSON(rp.FieldProvenance, d.FieldProvenance))
				checkField(rep, &res, d.ID, "research_created_at", d.ResearchCreatedAt != nil && eqTime(rp.CreatedAt, *d.ResearchCreatedAt))
				checkField(rep, &res, d.ID, "research_updated_at", d.ResearchUpdatedAt != nil && eqTime(rp.UpdatedAt, *d.ResearchUpdatedAt))
			} else {
				checkField(rep, &res, d.ID, "has_research_fact", !d.HasResearchFact)
			}
		}
	}
	for id := range expByID {
		if !seenDst[id] {
			res.MissingRows++
			rep.addMissing(res.Table, id)
		}
	}
	finalizeTableResult(rep, res)
	return nil
}

func reconcileMonthlyMetrics(ctx context.Context, srcDB, dstDB *gorm.DB, remapBatch func(*uint64) *uint64, rep *ReconcileReport) error {
	var srcCnt, dstCnt int64
	if err := srcDB.WithContext(ctx).Unscoped().Model(&LegacyScreeningItemMonthlyMetric{}).Count(&srcCnt).Error; err != nil {
		return err
	}
	if err := dstDB.WithContext(ctx).Unscoped().Model(&ProductMonthlyMetricV2{}).Count(&dstCnt).Error; err != nil {
		return err
	}
	res := TableReconcileResult{Table: "product_monthly_metrics", ExpectedRows: int(srcCnt), ActualRows: int(dstCnt)}
	const chunkSize = 500
	var lastID uint64
	matched := 0
	for {
		var srcBatch []LegacyScreeningItemMonthlyMetric
		if err := srcDB.WithContext(ctx).Unscoped().Where("id > ?", lastID).Order("id ASC").Limit(chunkSize).Find(&srcBatch).Error; err != nil {
			return err
		}
		if len(srcBatch) == 0 {
			break
		}
		ids := make([]uint64, len(srcBatch))
		for i, s := range srcBatch {
			ids[i] = s.ID
			lastID = s.ID
		}
		var dstBatch []ProductMonthlyMetricV2
		if err := dstDB.WithContext(ctx).Unscoped().Where("id IN ?", ids).Find(&dstBatch).Error; err != nil {
			return err
		}
		dm := make(map[uint64]ProductMonthlyMetricV2, len(dstBatch))
		for _, d := range dstBatch {
			dm[d.ID] = d
		}
		for _, s := range srcBatch {
			d, ok := dm[s.ID]
			if !ok {
				res.MissingRows++
				rep.addMissing(res.Table, s.ID)
				continue
			}
			matched++
			mkt := s.Marketplace
			if mkt == "" {
				mkt = "US"
			}
			checkField(rep, &res, s.ID, "workspace_id", s.WorkspaceID == d.WorkspaceID)
			checkField(rep, &res, s.ID, "item_id", s.ItemID == d.ItemID)
			checkField(rep, &res, s.ID, "marketplace", mkt == d.Marketplace)
			checkField(rep, &res, s.ID, "asin", s.ASIN == d.ASIN)
			checkField(rep, &res, s.ID, "parent_asin", s.ParentASIN == d.ParentASIN)
			checkField(rep, &res, s.ID, "stat_month", s.StatMonth == d.StatMonth)
			checkField(rep, &res, s.ID, "selling_price", eqFloat(s.SellingPrice, d.SellingPrice))
			checkField(rep, &res, s.ID, "currency", s.Currency == d.Currency)
			checkField(rep, &res, s.ID, "monthly_sales", s.MonthlySales == d.MonthlySales)
			checkField(rep, &res, s.ID, "child_sales", eqIntPtr(s.ChildSales, d.ChildSales))
			checkField(rep, &res, s.ID, "monthly_revenue_minor", eqInt64Ptr(s.MonthlyRevenueMinor, d.MonthlyRevenueMinor))
			checkField(rep, &res, s.ID, "bsr_rank", eqIntPtr(s.BSRRank, d.BSRRank))
			checkField(rep, &res, s.ID, "bsr_category", eqStrPtr(s.BSRCategory, d.BSRCategory))
			checkField(rep, &res, s.ID, "source_task_id", eqU64Ptr(s.SourceTaskID, d.SourceTaskID))
			checkField(rep, &res, s.ID, "source", s.Source == d.Source)
			checkField(rep, &res, s.ID, "source_as_of", eqTimePtr(s.SourceAsOf, d.SourceAsOf))
			checkField(rep, &res, s.ID, "import_batch_id", eqU64Ptr(remapBatch(s.ImportBatchID), d.ImportBatchID))
			checkField(rep, &res, s.ID, "revision", s.Revision == d.Revision)
			checkField(rep, &res, s.ID, "field_provenance", eqJSON(s.FieldProvenance, d.FieldProvenance))
			checkField(rep, &res, s.ID, "created_at", eqTimeMs(s.CreatedAt, d.CreatedAt))
			checkField(rep, &res, s.ID, "updated_at", eqTimeMs(s.UpdatedAt, d.UpdatedAt))
			checkField(rep, &res, s.ID, "deleted_at", eqDeletedAt(s.DeletedAt, d.DeletedAt))
		}
	}
	if int(dstCnt) > matched {
		res.ExtraRows = int(dstCnt) - matched
		rep.TotalDiffs += res.ExtraRows
		rep.Diagnostics = append(rep.Diagnostics, fmt.Sprintf("product_monthly_metrics:EXTRA_ROWS=%d", res.ExtraRows))
	}
	finalizeTableResult(rep, res)
	return nil
}

func reconcileEvaluations(
	ctx context.Context,
	srcItems []LegacyScreeningItem,
	srcRRs []LegacyResearchRecord,
	srcItemsByKey map[string]LegacyScreeningItem,
	rrByKey map[string]LegacyResearchRecord,
	resRefByOldID map[uint64]expectedResRef,
	dstDB *gorm.DB,
	rep *ReconcileReport,
) error {
	type expectedEval struct {
		ID        uint64
		ProductID uint64
		SI        *LegacyScreeningItem
		RR        *LegacyResearchRecord
	}
	expByID := map[uint64]*expectedEval{}
	for i := range srcItems {
		si := &srcItems[i]
		expByID[si.ID] = &expectedEval{ID: si.ID, ProductID: si.ID, SI: si}
	}
	for i := range srcRRs {
		rr := &srcRRs[i]
		ref := resRefByOldID[rr.ID]
		if existing, ok := expByID[ref.EvalID]; ok {
			existing.RR = rr
		} else {
			expByID[ref.EvalID] = &expectedEval{ID: ref.EvalID, ProductID: ref.ProductID, RR: rr}
		}
	}

	var dstCnt int64
	if err := dstDB.WithContext(ctx).Unscoped().Model(&ProductEvaluationV2{}).Count(&dstCnt).Error; err != nil {
		return err
	}
	res := TableReconcileResult{Table: "product_evaluations", ExpectedRows: len(expByID), ActualRows: int(dstCnt)}
	const chunkSize = 500
	var lastID uint64
	seenDst := map[uint64]bool{}
	for {
		var dstBatch []ProductEvaluationV2
		if err := dstDB.WithContext(ctx).Unscoped().Where("id > ?", lastID).Order("id ASC").Limit(chunkSize).Find(&dstBatch).Error; err != nil {
			return err
		}
		if len(dstBatch) == 0 {
			break
		}
		for _, d := range dstBatch {
			lastID = d.ID
			seenDst[d.ID] = true
			exp, ok := expByID[d.ID]
			if !ok {
				res.ExtraRows++
				rep.addExtra(res.Table, d.ID)
				continue
			}
			checkField(rep, &res, d.ID, "product_id", exp.ProductID == d.ProductID)
			if exp.SI != nil {
				s := exp.SI
				checkField(rep, &res, d.ID, "in_screening", d.InScreening)
				checkField(rep, &res, d.ID, "machine_result", s.MachineResult == d.MachineResult)
				checkField(rep, &res, d.ID, "machine_rule_version", s.MachineRuleVersion == d.MachineRuleVersion)
				checkField(rep, &res, d.ID, "machine_reasons", eqJSON(s.MachineReasons, d.MachineReasons))
				checkField(rep, &res, d.ID, "manual_status", s.ManualStatus == d.ManualStatus)
				checkField(rep, &res, d.ID, "manual_note", s.ManualNote == d.ManualNote)
				checkField(rep, &res, d.ID, "reviewed_by", s.ReviewedBy == d.ReviewedBy)
				checkField(rep, &res, d.ID, "reviewed_at", eqTimePtr(s.ReviewedAt, d.ReviewedAt))
				checkField(rep, &res, d.ID, "profit_calc_status", s.ProfitCalcStatus == d.ProfitCalcStatus)
				checkField(rep, &res, d.ID, "latest_calc_id", eqU64Ptr(s.LatestCalcID, d.LatestCalcID))
				checkField(rep, &res, d.ID, "profit_margin", eqFloatPtr(s.ProfitMargin, d.ProfitMargin))
				checkField(rep, &res, d.ID, "estimated_profit", eqFloatPtr(s.EstimatedProfit, d.EstimatedProfit))
				checkField(rep, &res, d.ID, "created_at", eqTimeMs(s.CreatedAt, d.CreatedAt))
				checkField(rep, &res, d.ID, "updated_at", eqTimeMs(s.UpdatedAt, d.UpdatedAt))
				checkField(rep, &res, d.ID, "deleted_at", eqDeletedAt(s.DeletedAt, d.DeletedAt))
			} else {
				checkField(rep, &res, d.ID, "in_screening", !d.InScreening)
			}
			if exp.RR != nil {
				rr := exp.RR
				checkField(rep, &res, d.ID, "has_research", d.HasResearch)
				checkField(rep, &res, d.ID, "research_public_id", eqU64Ptr(u64Ptr(rr.ID), d.ResearchPublicID))
				checkField(rep, &res, d.ID, "research_status", rr.Status == d.ResearchStatus)
				checkField(rep, &res, d.ID, "note_trend", rr.NoteTrend == d.NoteTrend)
				checkField(rep, &res, d.ID, "note_diff", rr.NoteDiff == d.NoteDiff)
				checkField(rep, &res, d.ID, "note_summary", rr.NoteSummary == d.NoteSummary)
				checkField(rep, &res, d.ID, "research_version", rr.Version == d.ResearchVersion)
				checkField(rep, &res, d.ID, "research_updated_by", rr.UpdatedBy == d.ResearchUpdatedBy)
				checkField(rep, &res, d.ID, "last_concluded_at", eqTimePtr(rr.LastConcludedAt, d.LastConcludedAt))
				checkField(rep, &res, d.ID, "research_created_at", d.ResearchCreatedAt != nil && eqTime(rr.CreatedAt, *d.ResearchCreatedAt))
				checkField(rep, &res, d.ID, "research_updated_at", d.ResearchUpdatedAt != nil && eqTime(rr.UpdatedAt, *d.ResearchUpdatedAt))
			} else {
				checkField(rep, &res, d.ID, "has_research", !d.HasResearch)
			}
		}
	}
	for id := range expByID {
		if !seenDst[id] {
			res.MissingRows++
			rep.addMissing(res.Table, id)
		}
	}
	finalizeTableResult(rep, res)
	return nil
}

func reconcileEvaluationLogs(
	ctx context.Context,
	srcDB, dstDB *gorm.DB,
	st *CheckpointState,
	resRefByOldID map[uint64]expectedResRef,
	rep *ReconcileReport,
) error {
	var srcRevCnt, srcResCnt, dstCnt int64
	if err := srcDB.WithContext(ctx).Unscoped().Model(&LegacyScreeningReviewLog{}).Count(&srcRevCnt).Error; err != nil {
		return err
	}
	if err := srcDB.WithContext(ctx).Model(&LegacyResearchLog{}).Count(&srcResCnt).Error; err != nil {
		return err
	}
	if err := dstDB.WithContext(ctx).Unscoped().Model(&ProductEvaluationLogV2{}).Count(&dstCnt).Error; err != nil {
		return err
	}
	res := TableReconcileResult{Table: "product_evaluation_logs", ExpectedRows: int(srcRevCnt + srcResCnt), ActualRows: int(dstCnt)}

	const chunkSize = 500
	var lastID uint64
	matched := 0
	for {
		var batch []LegacyScreeningReviewLog
		if err := srcDB.WithContext(ctx).Unscoped().Where("id > ?", lastID).Order("id ASC").Limit(chunkSize).Find(&batch).Error; err != nil {
			return err
		}
		if len(batch) == 0 {
			break
		}
		ids := make([]uint64, len(batch))
		for i, s := range batch {
			ids[i] = s.ID
			lastID = s.ID
		}
		var dstBatch []ProductEvaluationLogV2
		if err := dstDB.WithContext(ctx).Unscoped().Where("id IN ?", ids).Find(&dstBatch).Error; err != nil {
			return err
		}
		dm := make(map[uint64]ProductEvaluationLogV2, len(dstBatch))
		for _, d := range dstBatch {
			dm[d.ID] = d
		}
		for _, s := range batch {
			d, ok := dm[s.ID]
			if !ok {
				res.MissingRows++
				rep.addMissing(res.Table, s.ID)
				continue
			}
			matched++
			checkField(rep, &res, s.ID, "log_scope", d.LogScope == LogScopeScreeningReview)
			checkField(rep, &res, s.ID, "workspace_id", s.WorkspaceID == d.WorkspaceID)
			checkField(rep, &res, s.ID, "evaluation_id", s.ItemID == d.EvaluationID)
			checkField(rep, &res, s.ID, "product_id", s.ItemID == d.ProductID)
			checkField(rep, &res, s.ID, "asin", s.ASIN == d.ASIN)
			checkField(rep, &res, s.ID, "batch_id", s.BatchID == d.BatchID)
			checkField(rep, &res, s.ID, "action_type", s.ActionType == d.ActionType)
			checkField(rep, &res, s.ID, "prev_status", s.PrevStatus == d.PrevStatus)
			checkField(rep, &res, s.ID, "next_status", s.NextStatus == d.NextStatus)
			checkField(rep, &res, s.ID, "note", s.Note == d.Note)
			checkField(rep, &res, s.ID, "operator_id", s.OperatorID == d.OperatorID)
			checkField(rep, &res, s.ID, "operation_id", d.OperationID == nil)
			checkField(rep, &res, s.ID, "created_at", eqTimeMs(s.CreatedAt, d.CreatedAt))
			checkField(rep, &res, s.ID, "deleted_at", eqDeletedAt(s.DeletedAt, d.DeletedAt))
		}
	}

	var rlogs []LegacyResearchLog
	if err := srcDB.WithContext(ctx).Order("id ASC").Find(&rlogs).Error; err != nil {
		return err
	}
	for _, rl := range rlogs {
		id := st.Offsets.ResearchLogOffset + rl.ID
		var d ProductEvaluationLogV2
		if err := dstDB.WithContext(ctx).Unscoped().Where("id = ?", id).First(&d).Error; err != nil {
			res.MissingRows++
			rep.addMissing(res.Table, id)
			continue
		}
		matched++
		ref := resRefByOldID[rl.ResearchID]
		checkField(rep, &res, id, "log_scope", d.LogScope == LogScopeResearchCommand)
		checkField(rep, &res, id, "research_log_public_id", eqU64Ptr(u64Ptr(rl.ID), d.ResearchLogPublicID))
		checkField(rep, &res, id, "workspace_id", rl.WorkspaceID == d.WorkspaceID)
		checkField(rep, &res, id, "marketplace", rl.Marketplace == d.Marketplace)
		checkField(rep, &res, id, "evaluation_id", ref.EvalID == d.EvaluationID)
		checkField(rep, &res, id, "product_id", ref.ProductID == d.ProductID)
		checkField(rep, &res, id, "operation_id", eqStrPtr(strPtr(rl.OperationID), d.OperationID))
		checkField(rep, &res, id, "command_type", rl.CommandType == d.CommandType)
		checkField(rep, &res, id, "request_hash", rl.RequestHash == d.RequestHash)
		checkField(rep, &res, id, "operator_id", rl.ActorID == d.OperatorID)
		checkField(rep, &res, id, "actor_display_name", rl.ActorDisplayName == d.ActorDisplayName)
		checkField(rep, &res, id, "before_json", eqJSON(rl.BeforeJSON, d.BeforeJSON))
		checkField(rep, &res, id, "after_json", eqJSON(rl.AfterJSON, d.AfterJSON))
		checkField(rep, &res, id, "result_json", eqJSON(rl.ResultJSON, d.ResultJSON) || bytes.Equal(rl.ResultJSON, d.ResultJSON))
		checkField(rep, &res, id, "result_version", rl.ResultVersion == d.ResultVersion)
		checkField(rep, &res, id, "created_at", eqTime(rl.CreatedAt, d.CreatedAt))
	}

	if int(dstCnt) > matched {
		res.ExtraRows = int(dstCnt) - matched
		rep.TotalDiffs += res.ExtraRows
		rep.Diagnostics = append(rep.Diagnostics, fmt.Sprintf("product_evaluation_logs:EXTRA_ROWS=%d", res.ExtraRows))
	}
	finalizeTableResult(rep, res)
	return nil
}

func reconcileCompetitors(
	ctx context.Context,
	srcDB, dstDB *gorm.DB,
	resRefByOldID map[uint64]expectedResRef,
	rep *ReconcileReport,
) error {
	var src []LegacyResearchCompetitor
	var dst []ProductEvaluationCompetitorV2
	if err := srcDB.WithContext(ctx).Order("id ASC").Find(&src).Error; err != nil {
		return err
	}
	if err := dstDB.WithContext(ctx).Order("id ASC").Find(&dst).Error; err != nil {
		return err
	}
	res := TableReconcileResult{Table: "product_evaluation_competitors", ExpectedRows: len(src), ActualRows: len(dst)}
	dm := make(map[uint64]ProductEvaluationCompetitorV2, len(dst))
	for _, r := range dst {
		dm[r.ID] = r
	}
	seen := make(map[uint64]bool, len(src))
	for _, s := range src {
		seen[s.ID] = true
		d, ok := dm[s.ID]
		if !ok {
			res.MissingRows++
			rep.addMissing(res.Table, s.ID)
			continue
		}
		ref := resRefByOldID[s.ResearchID]
		checkField(rep, &res, s.ID, "workspace_id", s.WorkspaceID == d.WorkspaceID)
		checkField(rep, &res, s.ID, "marketplace", s.Marketplace == d.Marketplace)
		checkField(rep, &res, s.ID, "evaluation_id", ref.EvalID == d.EvaluationID)
		checkField(rep, &res, s.ID, "competitor_asin", s.CompetitorASIN == d.CompetitorASIN)
		checkField(rep, &res, s.ID, "role", s.Role == d.Role)
		checkField(rep, &res, s.ID, "is_selected", s.IsSelected == d.IsSelected)
		checkField(rep, &res, s.ID, "sort_order", s.SortOrder == d.SortOrder)
		checkField(rep, &res, s.ID, "created_at", eqTime(s.CreatedAt, d.CreatedAt))
		checkField(rep, &res, s.ID, "updated_at", eqTime(s.UpdatedAt, d.UpdatedAt))
	}
	for id := range dm {
		if !seen[id] {
			res.ExtraRows++
			rep.addExtra(res.Table, id)
		}
	}
	finalizeTableResult(rep, res)
	return nil
}

func reconcileReviews(
	ctx context.Context,
	srcDB, dstDB *gorm.DB,
	resRefByOldID map[uint64]expectedResRef,
	rep *ReconcileReport,
) error {
	var src []LegacyResearchReviewInsight
	var dst []ProductEvaluationReviewV2
	if err := srcDB.WithContext(ctx).Order("id ASC").Find(&src).Error; err != nil {
		return err
	}
	if err := dstDB.WithContext(ctx).Order("id ASC").Find(&dst).Error; err != nil {
		return err
	}
	res := TableReconcileResult{Table: "product_evaluation_reviews", ExpectedRows: len(src), ActualRows: len(dst)}
	dm := make(map[uint64]ProductEvaluationReviewV2, len(dst))
	for _, r := range dst {
		dm[r.ID] = r
	}
	seen := make(map[uint64]bool, len(src))
	for _, s := range src {
		seen[s.ID] = true
		d, ok := dm[s.ID]
		if !ok {
			res.MissingRows++
			rep.addMissing(res.Table, s.ID)
			continue
		}
		ref := resRefByOldID[s.ResearchID]
		checkField(rep, &res, s.ID, "workspace_id", s.WorkspaceID == d.WorkspaceID)
		checkField(rep, &res, s.ID, "marketplace", s.Marketplace == d.Marketplace)
		checkField(rep, &res, s.ID, "evaluation_id", ref.EvalID == d.EvaluationID)
		checkField(rep, &res, s.ID, "competitor_asin", s.CompetitorASIN == d.CompetitorASIN)
		checkField(rep, &res, s.ID, "insight_type", s.InsightType == d.InsightType)
		checkField(rep, &res, s.ID, "tag", s.Tag == d.Tag)
		checkField(rep, &res, s.ID, "mention_count", s.MentionCount == d.MentionCount)
		checkField(rep, &res, s.ID, "mention_ratio_pct", eqFloat(s.MentionRatioPct, d.MentionRatioPct))
		checkField(rep, &res, s.ID, "sample_quote", s.SampleQuote == d.SampleQuote)
		checkField(rep, &res, s.ID, "action_advice", s.ActionAdvice == d.ActionAdvice)
		checkField(rep, &res, s.ID, "sort_order", s.SortOrder == d.SortOrder)
		checkField(rep, &res, s.ID, "review_title", s.ReviewTitle == d.ReviewTitle)
		checkField(rep, &res, s.ID, "rating", eqInt16Ptr(s.Rating, d.Rating))
		checkField(rep, &res, s.ID, "author_name", s.AuthorName == d.AuthorName)
		checkField(rep, &res, s.ID, "review_date", s.ReviewDate == d.ReviewDate)
		checkField(rep, &res, s.ID, "verified_purchase", eqBoolPtr(s.VerifiedPurchase, d.VerifiedPurchase))
		checkField(rep, &res, s.ID, "helpful_votes", eqInt32Ptr(s.HelpfulVotes, d.HelpfulVotes))
		checkField(rep, &res, s.ID, "external_review_id", s.ExternalReviewID == d.ExternalReviewID)
		checkField(rep, &res, s.ID, "review_url", s.ReviewURL == d.ReviewURL)
		checkField(rep, &res, s.ID, "source", s.Source == d.Source)
		checkField(rep, &res, s.ID, "observed_at", eqTimePtr(s.ObservedAt, d.ObservedAt))
		checkField(rep, &res, s.ID, "created_at", eqTime(s.CreatedAt, d.CreatedAt))
		checkField(rep, &res, s.ID, "updated_at", eqTime(s.UpdatedAt, d.UpdatedAt))
	}
	for id := range dm {
		if !seen[id] {
			res.ExtraRows++
			rep.addExtra(res.Table, id)
		}
	}
	finalizeTableResult(rep, res)
	return nil
}

func reconcileKeywords(ctx context.Context, srcDB, dstDB *gorm.DB, remapBatch func(*uint64) *uint64, rep *ReconcileReport) error {
	var src []LegacyResearchKeyword
	var dst []KeywordV2
	if err := srcDB.WithContext(ctx).Order("id ASC").Find(&src).Error; err != nil {
		return err
	}
	if err := dstDB.WithContext(ctx).Order("id ASC").Find(&dst).Error; err != nil {
		return err
	}
	res := TableReconcileResult{Table: "keywords", ExpectedRows: len(src), ActualRows: len(dst)}
	dm := make(map[uint64]KeywordV2, len(dst))
	for _, r := range dst {
		dm[r.ID] = r
	}
	seen := make(map[uint64]bool, len(src))
	for _, s := range src {
		seen[s.ID] = true
		d, ok := dm[s.ID]
		if !ok {
			res.MissingRows++
			rep.addMissing(res.Table, s.ID)
			continue
		}
		checkField(rep, &res, s.ID, "workspace_id", s.WorkspaceID == d.WorkspaceID)
		checkField(rep, &res, s.ID, "marketplace", s.Marketplace == d.Marketplace)
		checkField(rep, &res, s.ID, "keyword", s.Keyword == d.Keyword)
		checkField(rep, &res, s.ID, "keyword_normalized", s.KeywordNormalized == d.KeywordNormalized)
		checkField(rep, &res, s.ID, "source", s.Source == d.Source)
		checkField(rep, &res, s.ID, "source_as_of", eqTimePtr(s.SourceAsOf, d.SourceAsOf))
		checkField(rep, &res, s.ID, "import_batch_id", eqU64Ptr(remapBatch(s.ImportBatchID), d.ImportBatchID))
		checkField(rep, &res, s.ID, "revision", s.Revision == d.Revision)
		checkField(rep, &res, s.ID, "field_provenance", eqJSON(s.FieldProvenance, d.FieldProvenance))
		checkField(rep, &res, s.ID, "created_at", eqTime(s.CreatedAt, d.CreatedAt))
		checkField(rep, &res, s.ID, "updated_at", eqTime(s.UpdatedAt, d.UpdatedAt))
	}
	for id := range dm {
		if !seen[id] {
			res.ExtraRows++
			rep.addExtra(res.Table, id)
		}
	}
	finalizeTableResult(rep, res)
	return nil
}

func reconcileKeywordMonthly(ctx context.Context, srcDB, dstDB *gorm.DB, remapBatch func(*uint64) *uint64, rep *ReconcileReport) error {
	var src []LegacyResearchKeywordMonthlyMetric
	var dst []KeywordMonthlyMetricV2
	if err := srcDB.WithContext(ctx).Order("id ASC").Find(&src).Error; err != nil {
		return err
	}
	if err := dstDB.WithContext(ctx).Order("id ASC").Find(&dst).Error; err != nil {
		return err
	}
	res := TableReconcileResult{Table: "keyword_monthly_metrics", ExpectedRows: len(src), ActualRows: len(dst)}
	dm := make(map[uint64]KeywordMonthlyMetricV2, len(dst))
	for _, r := range dst {
		dm[r.ID] = r
	}
	seen := make(map[uint64]bool, len(src))
	for _, s := range src {
		seen[s.ID] = true
		d, ok := dm[s.ID]
		if !ok {
			res.MissingRows++
			rep.addMissing(res.Table, s.ID)
			continue
		}
		checkField(rep, &res, s.ID, "workspace_id", s.WorkspaceID == d.WorkspaceID)
		checkField(rep, &res, s.ID, "marketplace", s.Marketplace == d.Marketplace)
		checkField(rep, &res, s.ID, "keyword_id", s.KeywordID == d.KeywordID)
		checkField(rep, &res, s.ID, "stat_month", s.StatMonth.UTC().Format("2006-01-02") == d.StatMonth.UTC().Format("2006-01-02"))
		checkField(rep, &res, s.ID, "search_volume", eqInt64Ptr(s.SearchVolume, d.SearchVolume))
		checkField(rep, &res, s.ID, "purchase_volume", eqInt64Ptr(s.PurchaseVolume, d.PurchaseVolume))
		checkField(rep, &res, s.ID, "purchase_rate_bp", eqInt32Ptr(s.PurchaseRateBP, d.PurchaseRateBP))
		checkField(rep, &res, s.ID, "aba_rank", eqInt64Ptr(s.ABARank, d.ABARank))
		checkField(rep, &res, s.ID, "source", s.Source == d.Source)
		checkField(rep, &res, s.ID, "source_as_of", eqTimePtr(s.SourceAsOf, d.SourceAsOf))
		checkField(rep, &res, s.ID, "import_batch_id", eqU64Ptr(remapBatch(s.ImportBatchID), d.ImportBatchID))
		checkField(rep, &res, s.ID, "revision", s.Revision == d.Revision)
		checkField(rep, &res, s.ID, "field_provenance", eqJSON(s.FieldProvenance, d.FieldProvenance))
		checkField(rep, &res, s.ID, "created_at", eqTime(s.CreatedAt, d.CreatedAt))
		checkField(rep, &res, s.ID, "updated_at", eqTime(s.UpdatedAt, d.UpdatedAt))
	}
	for id := range dm {
		if !seen[id] {
			res.ExtraRows++
			rep.addExtra(res.Table, id)
		}
	}
	finalizeTableResult(rep, res)
	return nil
}

func reconcileKeywordLinks(
	ctx context.Context,
	srcDB, dstDB *gorm.DB,
	resRefByOldID map[uint64]expectedResRef,
	rep *ReconcileReport,
) error {
	var src []LegacyResearchKeywordLink
	var dst []ProductEvaluationKeywordV2
	if err := srcDB.WithContext(ctx).Order("id ASC").Find(&src).Error; err != nil {
		return err
	}
	if err := dstDB.WithContext(ctx).Order("id ASC").Find(&dst).Error; err != nil {
		return err
	}
	res := TableReconcileResult{Table: "product_evaluation_keywords", ExpectedRows: len(src), ActualRows: len(dst)}
	dm := make(map[uint64]ProductEvaluationKeywordV2, len(dst))
	for _, r := range dst {
		dm[r.ID] = r
	}
	seen := make(map[uint64]bool, len(src))
	for _, s := range src {
		seen[s.ID] = true
		d, ok := dm[s.ID]
		if !ok {
			res.MissingRows++
			rep.addMissing(res.Table, s.ID)
			continue
		}
		ref := resRefByOldID[s.ResearchID]
		checkField(rep, &res, s.ID, "workspace_id", s.WorkspaceID == d.WorkspaceID)
		checkField(rep, &res, s.ID, "marketplace", s.Marketplace == d.Marketplace)
		checkField(rep, &res, s.ID, "evaluation_id", ref.EvalID == d.EvaluationID)
		checkField(rep, &res, s.ID, "keyword_id", s.KeywordID == d.KeywordID)
		checkField(rep, &res, s.ID, "rank_order", s.RankOrder == d.RankOrder)
		checkField(rep, &res, s.ID, "traffic_share_bp", eqInt32Ptr(s.TrafficShareBP, d.TrafficShareBP))
		checkField(rep, &res, s.ID, "traffic_as_of", eqDatePtr(s.TrafficAsOf, d.TrafficAsOf))
		checkField(rep, &res, s.ID, "is_visible", s.IsVisible == d.IsVisible)
		checkField(rep, &res, s.ID, "created_at", eqTime(s.CreatedAt, d.CreatedAt))
		checkField(rep, &res, s.ID, "updated_at", eqTime(s.UpdatedAt, d.UpdatedAt))
	}
	for id := range dm {
		if !seen[id] {
			res.ExtraRows++
			rep.addExtra(res.Table, id)
		}
	}
	finalizeTableResult(rep, res)
	return nil
}

func reconcileProfits(
	ctx context.Context,
	srcDB, dstDB *gorm.DB,
	st *CheckpointState,
	resRefByOldID map[uint64]expectedResRef,
	rep *ReconcileReport,
) error {
	var srcPC []LegacyProfitCalculation
	var srcCP []LegacyResearchCostPlan
	var dst []ProfitCalculationV2
	if err := srcDB.WithContext(ctx).Unscoped().Order("id ASC").Find(&srcPC).Error; err != nil {
		return err
	}
	if err := srcDB.WithContext(ctx).Order("id ASC").Find(&srcCP).Error; err != nil {
		return err
	}
	if err := dstDB.WithContext(ctx).Unscoped().Order("id ASC").Find(&dst).Error; err != nil {
		return err
	}
	res := TableReconcileResult{Table: "profit_calculations", ExpectedRows: len(srcPC) + len(srcCP), ActualRows: len(dst)}
	dm := make(map[uint64]ProfitCalculationV2, len(dst))
	for _, r := range dst {
		dm[r.ID] = r
	}
	seen := make(map[uint64]bool, res.ExpectedRows)
	for _, s := range srcPC {
		seen[s.ID] = true
		d, ok := dm[s.ID]
		if !ok {
			res.MissingRows++
			rep.addMissing(res.Table, s.ID)
			continue
		}
		checkField(rep, &res, s.ID, "calc_kind", d.CalcKind == CalcKindScreening)
		checkField(rep, &res, s.ID, "workspace_id", s.WorkspaceID == d.WorkspaceID)
		checkField(rep, &res, s.ID, "item_id", s.ItemID == d.ItemID)
		checkField(rep, &res, s.ID, "asin", s.ASIN == d.ASIN)
		checkField(rep, &res, s.ID, "version", s.Version == d.Version)
		checkField(rep, &res, s.ID, "is_active", s.IsActive == d.IsActive)
		checkField(rep, &res, s.ID, "ref_stat_month", s.RefStatMonth == d.RefStatMonth)
		checkField(rep, &res, s.ID, "selling_price", eqFloat(s.SellingPrice, d.SellingPrice))
		checkField(rep, &res, s.ID, "purchase_cost", eqFloat(s.PurchaseCost, d.PurchaseCost))
		checkField(rep, &res, s.ID, "first_leg_freight", eqFloat(s.FirstLegFreight, d.FirstLegFreight))
		checkField(rep, &res, s.ID, "referral_fee", eqFloat(s.ReferralFee, d.ReferralFee))
		checkField(rep, &res, s.ID, "fulfillment_fee", eqFloat(s.FulfillmentFee, d.FulfillmentFee))
		checkField(rep, &res, s.ID, "ads_and_other_cost", eqFloat(s.AdsAndOtherCost, d.AdsAndOtherCost))
		checkField(rep, &res, s.ID, "profit_margin", eqFloat(s.ProfitMargin, d.ProfitMargin))
		checkField(rep, &res, s.ID, "estimated_profit", eqFloat(s.EstimatedProfit, d.EstimatedProfit))
		checkField(rep, &res, s.ID, "currency", s.Currency == d.Currency)
		checkField(rep, &res, s.ID, "calculated_by", s.CalculatedBy == d.CalculatedBy)
		checkField(rep, &res, s.ID, "source_data", eqJSON(s.SourceData, d.SourceData))
		checkField(rep, &res, s.ID, "created_at", eqTimeMs(s.CreatedAt, d.CreatedAt))
		checkField(rep, &res, s.ID, "updated_at", eqTimeMs(s.UpdatedAt, d.UpdatedAt))
		checkField(rep, &res, s.ID, "deleted_at", eqDeletedAt(s.DeletedAt, d.DeletedAt))
	}
	for _, cp := range srcCP {
		id := st.Offsets.ResearchCostPlanOffset + cp.ID
		seen[id] = true
		d, ok := dm[id]
		if !ok {
			res.MissingRows++
			rep.addMissing(res.Table, id)
			continue
		}
		ref := resRefByOldID[cp.ResearchID]
		checkField(rep, &res, id, "calc_kind", d.CalcKind == CalcKindResearchCostPlan)
		checkField(rep, &res, id, "cost_plan_public_id", eqU64Ptr(u64Ptr(cp.ID), d.CostPlanPublicID))
		checkField(rep, &res, id, "workspace_id", cp.WorkspaceID == d.WorkspaceID)
		checkField(rep, &res, id, "marketplace", cp.Marketplace == d.Marketplace)
		checkField(rep, &res, id, "evaluation_id", ref.EvalID == d.EvaluationID)
		checkField(rep, &res, id, "item_id", ref.ProductID == d.ItemID)
		checkField(rep, &res, id, "sort_order", cp.SortOrder == d.SortOrder)
		checkField(rep, &res, id, "plan_name", cp.Name == d.PlanName)
		checkField(rep, &res, id, "is_active", cp.IsActive == d.IsActive)
		checkField(rep, &res, id, "sell_price_usd", eqFloat(cp.SellPriceUSD, d.SellPriceUSD))
		checkField(rep, &res, id, "net_profit_usd", eqFloat(cp.NetProfitUSD, d.NetProfitUSD))
		checkField(rep, &res, id, "net_margin_pct", eqFloat(cp.NetMarginPct, d.NetMarginPct))
		checkField(rep, &res, id, "roi_pct", eqFloat(cp.RoiPct, d.RoiPct))
		checkField(rep, &res, id, "fba_size_tier", cp.FbaSizeTier == d.FbaSizeTier)
		checkField(rep, &res, id, "input_json", eqJSON(cp.InputJSON, d.InputJSON))
		checkField(rep, &res, id, "computed_json", eqJSON(cp.ComputedJSON, d.ComputedJSON))
		checkField(rep, &res, id, "created_at", eqTime(cp.CreatedAt, d.CreatedAt))
		checkField(rep, &res, id, "updated_at", eqTime(cp.UpdatedAt, d.UpdatedAt))
	}
	for id := range dm {
		if !seen[id] {
			res.ExtraRows++
			rep.addExtra(res.Table, id)
		}
	}
	finalizeTableResult(rep, res)
	return nil
}
