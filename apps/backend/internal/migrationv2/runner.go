package migrationv2

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	)

// LegacyTableNames 列出全部 23 张旧业务库表（含待退役的 0 行表 research_product_monthly_metrics）。
var LegacyTableNames = []string{
	"workspaces",
	"workspace_members",
	"import_tasks",
	"import_records",
	"export_tasks",
	"screening_items",
	"screening_item_monthly_metrics",
	"screening_review_logs",
	"profit_calculations",
	"screening_configs",
	"screening_jobs",
	"research_products",
	"research_keywords",
	"research_keyword_monthly_metrics",
	"research_records",
	"research_competitors",
	"research_keyword_links",
	"research_logs",
	"research_import_batches",
	"research_import_rows",
	"research_cost_plans",
	"research_review_insights",
	"research_product_monthly_metrics",
}

// ProtectedTargetSchemas 列出禁止作为迁移写入目标的现存受保护库与系统库。
var ProtectedTargetSchemas = map[string]bool{
	"seller_ops_gorm_dev":  true,
	"seller_ops_gorm_test": true,
	"seller_ops":           true,
	"mysql":                true,
	"sys":                  true,
	"information_schema":   true,
	"performance_schema":   true,
}

// DBIdentity 记录数据库实例 UUID、库名与 MySQL 版本，防止检查点跨实例/跨目标库复用或源目标同库误写。
type DBIdentity struct {
	ServerUUID   string `json:"server_uuid"`
	Schema       string `json:"schema"`
	MySQLVersion string `json:"mysql_version"`
}

// TableFingerprint 记录单张旧表的冻结行数、最大主键、表结构摘要与行内容校验和（同 count/max 改值必检出）。
type TableFingerprint struct {
	RowCount        int64  `json:"row_count"`
	MaxID           uint64 `json:"max_id"`
	SchemaHash      string `json:"schema_hash"`
	ContentChecksum uint64 `json:"content_checksum"`
}

// FrozenOffsets 持久化保存全部合并表的确定性 ID 偏移，确保重复迁移与断点续跑 ID 100% 不变且各段严格无交叉碰撞。
type FrozenOffsets struct {
	ResearchImportBatchOffset            uint64 `json:"research_import_batch_offset"`
	ResearchImportRowOffset              uint64 `json:"research_import_row_offset"`
	ResearchLogOffset                    uint64 `json:"research_log_offset"`
	ResearchCostPlanOffset               uint64 `json:"research_cost_plan_offset"`
	ResearchOnlyProductOffset            uint64 `json:"research_only_product_offset"`
	ResearchOnlyPlaceholderProductOffset uint64 `json:"research_only_placeholder_product_offset"`
	ResearchOnlyEvalOffset               uint64 `json:"research_only_eval_offset"`
}

// CheckpointState 保存迁移断点、源/目标实例与库绑定、源库冻结内容/结构指纹与确定性 ID 偏移。
type CheckpointState struct {
	Version           string                      `json:"version"`
	CreatedAt         time.Time                   `json:"created_at"`
	UpdatedAt         time.Time                   `json:"updated_at"`
	SourceIdentity    DBIdentity                  `json:"source_identity"`
	TargetIdentity    DBIdentity                  `json:"target_identity"`
	SourceFingerprint map[string]TableFingerprint `json:"source_fingerprint"`
	Offsets           FrozenOffsets               `json:"offsets"`
	CompletedSteps    map[string]time.Time        `json:"completed_steps"`
}

// RunOptions 控制真实数据库只读源 → 新隔离目标迁移执行行为。
type RunOptions struct {
	StateFile     string
	BatchSize     int
	ForceRerun    bool   // 设为 true 时忽略已完成断点，重跑全部步骤以验证幂等性
	FailAfterStep string // 仅用于故障注入测试：在指定步骤落盘断点后返回模拟故障
}

// MigrationReport 汇总单次迁移执行的步骤统计与耗时。
type MigrationReport struct {
	State          *CheckpointState `json:"state"`
	StepsExecuted  []string         `json:"steps_executed"`
	StepsSkipped   []string         `json:"steps_skipped"`
	TargetTables   int              `json:"target_tables"`
	DurationMillis int64            `json:"duration_ms"`
}

// LoadCheckpointState 从磁盘加载断点文件；文件不存在时返回 nil, nil。
func LoadCheckpointState(path string) (*CheckpointState, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read checkpoint state: %w", err)
	}
	var st CheckpointState
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("parse checkpoint state: %w", err)
	}
	if st.CompletedSteps == nil {
		st.CompletedSteps = map[string]time.Time{}
	}
	return &st, nil
}

// SaveCheckpointState 以原子临时文件替换方式持久化断点状态。
func SaveCheckpointState(path string, st *CheckpointState) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fmt.Errorf("mkdir checkpoint dir: %w", err)
	}
	st.UpdatedAt = time.Now().UTC()
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal checkpoint state: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("write checkpoint tmp: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("rename checkpoint tmp: %w", err)
	}
	return nil
}

// InspectDBIdentity 只读采集数据库连接对应的实例 UUID、当前库名与 MySQL 版本。
func InspectDBIdentity(ctx context.Context, db *gorm.DB) (DBIdentity, error) {
	var row struct {
		UUID    string `gorm:"column:server_uuid"`
		Schema  string `gorm:"column:db_name"`
		Version string `gorm:"column:mysql_version"`
	}
	if err := db.WithContext(ctx).Raw("SELECT @@server_uuid AS server_uuid, DATABASE() AS db_name, VERSION() AS mysql_version").Scan(&row).Error; err != nil {
		return DBIdentity{}, fmt.Errorf("inspect db identity: %w", err)
	}
	if strings.TrimSpace(row.Schema) == "" {
		return DBIdentity{}, fmt.Errorf("database connection has no selected schema")
	}
	return DBIdentity{
		ServerUUID:   row.UUID,
		Schema:       row.Schema,
		MySQLVersion: row.Version,
	}, nil
}

// ValidateSourceTargetGuard 在任何 AutoMigrate 或写入前校验源目标非同库且目标非受保护库。
func ValidateSourceTargetGuard(ctx context.Context, srcDB, dstDB *gorm.DB) (DBIdentity, DBIdentity, error) {
	srcID, err := InspectDBIdentity(ctx, srcDB)
	if err != nil {
		return DBIdentity{}, DBIdentity{}, fmt.Errorf("source identity: %w", err)
	}
	dstID, err := InspectDBIdentity(ctx, dstDB)
	if err != nil {
		return DBIdentity{}, DBIdentity{}, fmt.Errorf("target identity: %w", err)
	}
	if ProtectedTargetSchemas[strings.ToLower(dstID.Schema)] {
		return srcID, dstID, fmt.Errorf("refused: target schema %q is a protected live/system database", dstID.Schema)
	}
	if srcID.ServerUUID == dstID.ServerUUID && strings.EqualFold(srcID.Schema, dstID.Schema) {
		return srcID, dstID, fmt.Errorf("refused: source and target point to the same database (%s/%s)", srcID.ServerUUID, srcID.Schema)
	}
	return srcID, dstID, nil
}

// CaptureSourceFingerprint 只读采集源库全部 23 张旧表的精确行数、最大主键、列结构哈希与行内容校验和，并验证旧月度表为 0 行。
func CaptureSourceFingerprint(ctx context.Context, srcDB *gorm.DB) (map[string]TableFingerprint, error) {
	fp := make(map[string]TableFingerprint, len(LegacyTableNames))
	for _, tbl := range LegacyTableNames {
		var row struct {
			Cnt   int64  `gorm:"column:cnt"`
			MaxID uint64 `gorm:"column:max_id"`
		}
		q := fmt.Sprintf("SELECT COUNT(*) AS cnt, COALESCE(MAX(id), 0) AS max_id FROM `%s`", tbl)
		if err := srcDB.WithContext(ctx).Raw(q).Scan(&row).Error; err != nil {
			return nil, fmt.Errorf("fingerprint table %s: %w", tbl, err)
		}

		// 计算表结构哈希（覆盖列名、类型、可空性、默认值与排序规则）
		var cols []struct {
			Name      string  `gorm:"column:column_name"`
			ColType   string  `gorm:"column:column_type"`
			Nullable  string  `gorm:"column:is_nullable"`
			DefVal    *string `gorm:"column:column_default"`
			Collation *string `gorm:"column:collation_name"`
		}
		if err := srcDB.WithContext(ctx).Raw(
			"SELECT column_name, column_type, is_nullable, column_default, collation_name FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? ORDER BY ordinal_position",
			tbl,
		).Scan(&cols).Error; err != nil {
			return nil, fmt.Errorf("schema fingerprint table %s: %w", tbl, err)
		}
		schemaBytes, _ := json.Marshal(cols)
		schemaSum := sha256.Sum256(schemaBytes)

		// 计算行内容校验和（MySQL CHECKSUM TABLE 覆盖全行全列，同 count/max 改值必变）
		var csumRow struct {
			Table    string  `gorm:"column:Table"`
			Checksum *uint64 `gorm:"column:Checksum"`
		}
		if err := srcDB.WithContext(ctx).Raw(fmt.Sprintf("CHECKSUM TABLE `%s`", tbl)).Scan(&csumRow).Error; err != nil {
			return nil, fmt.Errorf("checksum table %s: %w", tbl, err)
		}
		if csumRow.Checksum == nil {
			return nil, fmt.Errorf("checksum table %s returned NULL", tbl)
		}
		csum := *csumRow.Checksum

		fp[tbl] = TableFingerprint{
			RowCount:        row.Cnt,
			MaxID:           row.MaxID,
			SchemaHash:      hex.EncodeToString(schemaSum[:]),
			ContentChecksum: csum,
		}
	}
	if fp["research_product_monthly_metrics"].RowCount != 0 {
		return nil, fmt.Errorf("refusing to retire non-empty research_product_monthly_metrics (%d rows)", fp["research_product_monthly_metrics"].RowCount)
	}
	return fp, nil
}

func verifyFingerprintMatch(frozen, current map[string]TableFingerprint) error {
	for _, tbl := range LegacyTableNames {
		a, okA := frozen[tbl]
		b, okB := current[tbl]
		if !okA || !okB || a != b {
			return fmt.Errorf("source fingerprint drifted on table %s: frozen=%+v current=%+v", tbl, a, b)
		}
	}
	return nil
}

// CurrentCheckpointVersion 为当前迁移断点协议版本，恢复与对账均严格校验。
const CurrentCheckpointVersion = "2.2-r4"

// ValidateFrozenOffsets 校验检查点中冻结的偏移量非零、无交叉重叠且与源库最大 ID 相加不溢出 uint64。
func ValidateFrozenOffsets(off FrozenOffsets, fp map[string]TableFingerprint) error {
	if off.ResearchOnlyProductOffset == 0 || off.ResearchOnlyPlaceholderProductOffset == 0 ||
		off.ResearchImportBatchOffset == 0 || off.ResearchImportRowOffset == 0 ||
		off.ResearchLogOffset == 0 || off.ResearchCostPlanOffset == 0 || off.ResearchOnlyEvalOffset == 0 {
		return fmt.Errorf("invalid checkpoint offsets: zero offset detected (%+v)", off)
	}
	rpMaxAllocated, err := SafeOffsetAdd(off.ResearchOnlyProductOffset, fp["research_products"].MaxID, fp["screening_items"].MaxID)
	if err != nil {
		return fmt.Errorf("checkpoint offset check research_products: %w", err)
	}
	if _, err := SafeOffsetAdd(off.ResearchOnlyPlaceholderProductOffset, fp["research_records"].MaxID, rpMaxAllocated); err != nil {
		return fmt.Errorf("checkpoint offset check research_placeholder_products: %w", err)
	}
	checks := []struct {
		name string
		off  uint64
		sec  uint64
		pri  uint64
	}{
		{"research_import_batches", off.ResearchImportBatchOffset, fp["research_import_batches"].MaxID, fp["import_tasks"].MaxID},
		{"research_import_rows", off.ResearchImportRowOffset, fp["research_import_rows"].MaxID, fp["import_records"].MaxID},
		{"research_logs", off.ResearchLogOffset, fp["research_logs"].MaxID, fp["screening_review_logs"].MaxID},
		{"research_cost_plans", off.ResearchCostPlanOffset, fp["research_cost_plans"].MaxID, fp["profit_calculations"].MaxID},
		{"research_records", off.ResearchOnlyEvalOffset, fp["research_records"].MaxID, fp["screening_items"].MaxID},
	}
	for _, c := range checks {
		if _, err := SafeOffsetAdd(c.off, c.sec, c.pri); err != nil {
			return fmt.Errorf("checkpoint offset check %s: %w", c.name, err)
		}
	}
	return nil
}

func computeFrozenOffsets(fp map[string]TableFingerprint) (FrozenOffsets, error) {
	rpOffset := DeterministicOffset(fp["screening_items"].MaxID)
	rpMaxAllocated, err := SafeOffsetAdd(rpOffset, fp["research_products"].MaxID, fp["screening_items"].MaxID)
	if err != nil {
		return FrozenOffsets{}, fmt.Errorf("offset check research_products: %w", err)
	}
	placeholderOffset := DeterministicOffset(rpMaxAllocated)
	if _, err := SafeOffsetAdd(placeholderOffset, fp["research_records"].MaxID, rpMaxAllocated); err != nil {
		return FrozenOffsets{}, fmt.Errorf("offset check research_placeholder_products: %w", err)
	}

	off := FrozenOffsets{
		ResearchImportBatchOffset:            DeterministicOffset(fp["import_tasks"].MaxID),
		ResearchImportRowOffset:              DeterministicOffset(fp["import_records"].MaxID),
		ResearchLogOffset:                    DeterministicOffset(fp["screening_review_logs"].MaxID),
		ResearchCostPlanOffset:               DeterministicOffset(fp["profit_calculations"].MaxID),
		ResearchOnlyProductOffset:            rpOffset,
		ResearchOnlyPlaceholderProductOffset: placeholderOffset,
		ResearchOnlyEvalOffset:               DeterministicOffset(fp["screening_items"].MaxID),
	}
	checks := []struct {
		name string
		off  uint64
		sec  uint64
		pri  uint64
	}{
		{"research_import_batches", off.ResearchImportBatchOffset, fp["research_import_batches"].MaxID, fp["import_tasks"].MaxID},
		{"research_import_rows", off.ResearchImportRowOffset, fp["research_import_rows"].MaxID, fp["import_records"].MaxID},
		{"research_logs", off.ResearchLogOffset, fp["research_logs"].MaxID, fp["screening_review_logs"].MaxID},
		{"research_cost_plans", off.ResearchCostPlanOffset, fp["research_cost_plans"].MaxID, fp["profit_calculations"].MaxID},
		{"research_records", off.ResearchOnlyEvalOffset, fp["research_records"].MaxID, fp["screening_items"].MaxID},
	}
	for _, c := range checks {
		if _, err := SafeOffsetAdd(c.off, c.sec, c.pri); err != nil {
			return off, fmt.Errorf("offset check %s: %w", c.name, err)
		}
	}
	return off, nil
}

// RunMigration 执行只读源库 → 新隔离目标库的完整 23→17 表迁移，支持源/目标安全拦截、冻结指纹、持久化断点续跑与幂等重跑。
func RunMigration(ctx context.Context, srcDB, dstDB *gorm.DB, opts RunOptions) (*MigrationReport, error) {
	start := time.Now()
	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 500
	}

	// 1. 任何 AutoMigrate 或写操作前强制校验：拒绝源目标同库及受保护目标库
	srcID, dstID, err := ValidateSourceTargetGuard(ctx, srcDB, dstDB)
	if err != nil {
		return nil, err
	}

	currentFP, err := CaptureSourceFingerprint(ctx, srcDB)
	if err != nil {
		return nil, err
	}

	st, err := LoadCheckpointState(opts.StateFile)
	if err != nil {
		return nil, err
	}
	if st == nil {
		// 首次迁移前必须确认目标是明确允许的空库（0 张表），防止误写已有数据的库
		var existingTables int64
		if err := dstDB.WithContext(ctx).Raw("SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE()").Scan(&existingTables).Error; err != nil {
			return nil, fmt.Errorf("check empty target db: %w", err)
		}
		if existingTables != 0 {
			return nil, fmt.Errorf("refused: target schema %q is not empty (%d existing tables) and no matching checkpoint was provided", dstID.Schema, existingTables)
		}
		offsets, err := computeFrozenOffsets(currentFP)
		if err != nil {
			return nil, err
		}
		st = &CheckpointState{
			Version:           CurrentCheckpointVersion,
			CreatedAt:         time.Now().UTC(),
			SourceIdentity:    srcID,
			TargetIdentity:    dstID,
			SourceFingerprint: currentFP,
			Offsets:           offsets,
			CompletedSteps:    map[string]time.Time{},
		}
		if err := SaveCheckpointState(opts.StateFile, st); err != nil {
			return nil, err
		}
	} else {
		// 严禁跨版本、跨源库或跨目标库/实例复用检查点，且校验冻结偏移量无冲突无溢出
		if st.Version != CurrentCheckpointVersion {
			return nil, fmt.Errorf("checkpoint version mismatch: frozen=%q expected=%q", st.Version, CurrentCheckpointVersion)
		}
		if st.SourceIdentity != srcID {
			return nil, fmt.Errorf("checkpoint source mismatch: frozen=%+v current=%+v", st.SourceIdentity, srcID)
		}
		if st.TargetIdentity != dstID {
			return nil, fmt.Errorf("checkpoint target mismatch: frozen=%+v current=%+v", st.TargetIdentity, dstID)
		}
		if err := verifyFingerprintMatch(st.SourceFingerprint, currentFP); err != nil {
			return nil, err
		}
		if err := ValidateFrozenOffsets(st.Offsets, currentFP); err != nil {
			return nil, err
		}
	}

	// 初始化 17 张目标表结构（严格无额外表）
	if err := dstDB.WithContext(ctx).AutoMigrate(AllTargetModels()...); err != nil {
		return nil, fmt.Errorf("automigrate target models: %w", err)
	}

	writeDB := dstDB.WithContext(ctx).Session(&gorm.Session{SkipHooks: true})
	readDB := srcDB.WithContext(ctx)

	type stepDef struct {
		name string
		fn   func() error
	}

	// 预先构建研究记录映射（供后续步骤重映射 evaluation_id / product_id / asin）
	type evalLookup struct {
		EvaluationID uint64
		ProductID    uint64
		ASIN         string
	}
	buildResearchLookup := func() (map[uint64]evalLookup, error) {
		var evals []ProductEvaluationV2
		if err := dstDB.WithContext(ctx).Unscoped().
			Select("id, product_id, asin, research_public_id").
			Where("research_public_id IS NOT NULL").
			Find(&evals).Error; err != nil {
			return nil, err
		}
		m := make(map[uint64]evalLookup, len(evals))
		for _, e := range evals {
			if e.ResearchPublicID != nil {
				m[*e.ResearchPublicID] = evalLookup{
					EvaluationID: e.ID,
					ProductID:    e.ProductID,
					ASIN:         e.ASIN,
				}
			}
		}
		return m, nil
	}

	remapBatchID := func(oldID *uint64) *uint64 {
		if oldID == nil {
			return nil
		}
		v := st.Offsets.ResearchImportBatchOffset + *oldID
		return &v
	}

	steps := []stepDef{
		{
			name: "workspaces",
			fn: func() error {
				var rows []LegacyWorkspace
				if err := readDB.Unscoped().Order("id ASC").Find(&rows).Error; err != nil {
					return err
				}
				return insertIgnoreInBatches(writeDB, rows, batchSize)
			},
		},
		{
			name: "workspace_members",
			fn: func() error {
				var rows []LegacyWorkspaceMember
				if err := readDB.Unscoped().Order("id ASC").Find(&rows).Error; err != nil {
					return err
				}
				return insertIgnoreInBatches(writeDB, rows, batchSize)
			},
		},
		{
			name: "export_tasks",
			fn: func() error {
				var rows []LegacyExportTask
				if err := readDB.Unscoped().Order("id ASC").Find(&rows).Error; err != nil {
					return err
				}
				return insertIgnoreInBatches(writeDB, rows, batchSize)
			},
		},
		{
			name: "screening_configs",
			fn: func() error {
				var rows []LegacyScreeningConfig
				if err := readDB.Unscoped().Order("id ASC").Find(&rows).Error; err != nil {
					return err
				}
				return insertIgnoreInBatches(writeDB, rows, batchSize)
			},
		},
		{
			name: "screening_jobs",
			fn: func() error {
				var rows []LegacyScreeningJob
				if err := readDB.Unscoped().Order("id ASC").Find(&rows).Error; err != nil {
					return err
				}
				return insertIgnoreInBatches(writeDB, rows, batchSize)
			},
		},
		{
			name: "import_tasks",
			fn: func() error {
				var srcTasks []LegacyImportTask
				if err := readDB.Unscoped().Order("id ASC").Find(&srcTasks).Error; err != nil {
					return err
				}
				dst := make([]ImportTaskV2, 0, len(srcTasks))
				for _, t := range srcTasks {
					dst = append(dst, TransformImportTask(t))
				}
				if err := upsertInBatches(writeDB, dst, batchSize); err != nil {
					return err
				}
				var srcBatches []LegacyResearchImportBatch
				if err := readDB.Order("id ASC").Find(&srcBatches).Error; err != nil {
					return err
				}
				dstB := make([]ImportTaskV2, 0, len(srcBatches))
				for _, b := range srcBatches {
					dstB = append(dstB, TransformResearchImportBatch(b, st.Offsets.ResearchImportBatchOffset))
				}
				return upsertInBatches(writeDB, dstB, batchSize)
			},
		},
		{
			name: "import_records",
			fn: func() error {
				// 分批流式搬迁 30k+ 初筛 import_records，避免一次性读入过多内存
				var lastID uint64
				for {
					var batch []LegacyImportRecord
					if err := readDB.Unscoped().Where("id > ?", lastID).Order("id ASC").Limit(batchSize).Find(&batch).Error; err != nil {
						return err
					}
					if len(batch) == 0 {
						break
					}
					dst := make([]ImportRecordV2, 0, len(batch))
					for _, r := range batch {
						dst = append(dst, TransformImportRecord(r))
						lastID = r.ID
					}
					if err := upsertInBatches(writeDB, dst, batchSize); err != nil {
						return err
					}
				}

				// 迁移 research_import_rows
				batchTimes := map[uint64]time.Time{}
				var batches []LegacyResearchImportBatch
				if err := readDB.Select("id, created_at").Find(&batches).Error; err != nil {
					return err
				}
				for _, b := range batches {
					batchTimes[b.ID] = b.CreatedAt
				}
				var lastRowID uint64
				for {
					var rows []LegacyResearchImportRow
					if err := readDB.Where("id > ?", lastRowID).Order("id ASC").Limit(batchSize).Find(&rows).Error; err != nil {
						return err
					}
					if len(rows) == 0 {
						break
					}
					dst := make([]ImportRecordV2, 0, len(rows))
					for _, r := range rows {
						ts := batchTimes[r.BatchID]
						if ts.IsZero() {
							ts = time.Unix(0, 0).UTC()
						}
						dst = append(dst, TransformResearchImportRow(
							r,
							st.Offsets.ResearchImportRowOffset,
							st.Offsets.ResearchImportBatchOffset+r.BatchID,
							ts,
						))
						lastRowID = r.ID
					}
					if err := upsertInBatches(writeDB, dst, batchSize); err != nil {
						return err
					}
				}
				return nil
			},
		},
		{
			name: "products_and_evaluations",
			fn: func() error {
				// 1. 分批搬迁 screening_items → products + product_evaluations
				var lastID uint64
				for {
					var items []LegacyScreeningItem
					if err := readDB.Unscoped().Where("id > ?", lastID).Order("id ASC").Limit(batchSize).Find(&items).Error; err != nil {
						return err
					}
					if len(items) == 0 {
						break
					}
					prods := make([]ProductV2, 0, len(items))
					evals := make([]ProductEvaluationV2, 0, len(items))
					for _, it := range items {
						p, e := BuildProductAndEvaluation(it)
						prods = append(prods, p)
						evals = append(evals, e)
						lastID = it.ID
					}
					if err := upsertInBatches(writeDB, prods, batchSize); err != nil {
						return err
					}
					if err := upsertInBatches(writeDB, evals, batchSize); err != nil {
						return err
					}
				}

				// 2. 合并 research_products → products（不覆盖初筛列；仅调研存在的追加并设 in_screening=false）
				var rps []LegacyResearchProduct
				if err := readDB.Order("id ASC").Find(&rps).Error; err != nil {
					return err
				}
				for _, rp := range rps {
					var existing ProductV2
					err := dstDB.WithContext(ctx).Unscoped().
						Where("workspace_id = ? AND marketplace = ? AND asin = ?", rp.WorkspaceID, rp.Marketplace, rp.ASIN).
						First(&existing).Error
					var merged ProductV2
					if err == nil {
						merged = MergeResearchProduct(&existing, rp, remapBatchID(rp.ImportBatchID))
					} else if err == gorm.ErrRecordNotFound {
						merged = MergeResearchProduct(nil, rp, remapBatchID(rp.ImportBatchID))
						merged.ID = st.Offsets.ResearchOnlyProductOffset + rp.ID
					} else {
						return err
					}
					if err := writeDB.Select("*").Clauses(clause.OnConflict{UpdateAll: true}).Create(&merged).Error; err != nil {
						return err
					}
				}

				// 3. 合并 research_records → product_evaluations（保留三轴独立状态与永久 ResearchPublicID）
				var rrs []LegacyResearchRecord
				if err := readDB.Order("id ASC").Find(&rrs).Error; err != nil {
					return err
				}
				for _, rr := range rrs {
					// 确保对应 product 存在（若目标品既不在 screening_items 也不在 research_products，则补建占位非初筛产品行）
					var prod ProductV2
					err := dstDB.WithContext(ctx).Unscoped().
						Where("workspace_id = ? AND marketplace = ? AND asin = ?", rr.WorkspaceID, rr.Marketplace, rr.TargetASIN).
						First(&prod).Error
					if err == gorm.ErrRecordNotFound {
						prod = ProductV2{
							ID:          st.Offsets.ResearchOnlyPlaceholderProductOffset + rr.ID,
							CreatedAt:   rr.CreatedAt,
							UpdatedAt:   rr.UpdatedAt,
							WorkspaceID: rr.WorkspaceID,
							Marketplace: rr.Marketplace,
							ASIN:        rr.TargetASIN,
							InScreening: false,
							Currency:    "USD",
						}
						if err := writeDB.Select("*").Clauses(clause.OnConflict{UpdateAll: true}).Create(&prod).Error; err != nil {
							return err
						}
					} else if err != nil {
						return err
					}

					var existingEval ProductEvaluationV2
					err = dstDB.WithContext(ctx).Unscoped().
						Where("workspace_id = ? AND marketplace = ? AND asin = ?", rr.WorkspaceID, rr.Marketplace, rr.TargetASIN).
						First(&existingEval).Error
					var mergedEval ProductEvaluationV2
					if err == nil {
						mergedEval = MergeResearchRecord(&existingEval, rr, prod.ID)
					} else if err == gorm.ErrRecordNotFound {
						mergedEval = MergeResearchRecord(nil, rr, prod.ID)
						mergedEval.ID = st.Offsets.ResearchOnlyEvalOffset + rr.ID
					} else {
						return err
					}
					if err := writeDB.Select("*").Clauses(clause.OnConflict{UpdateAll: true}).Create(&mergedEval).Error; err != nil {
						return err
					}
				}
				return nil
			},
		},
		{
			name: "product_monthly_metrics",
			fn: func() error {
				var lastID uint64
				for {
					var rows []LegacyScreeningItemMonthlyMetric
					if err := readDB.Unscoped().Where("id > ?", lastID).Order("id ASC").Limit(batchSize).Find(&rows).Error; err != nil {
						return err
					}
					if len(rows) == 0 {
						break
					}
					dst := make([]ProductMonthlyMetricV2, 0, len(rows))
					for _, m := range rows {
						mkt := m.Marketplace
						if mkt == "" {
							mkt = "US"
						}
						dst = append(dst, ProductMonthlyMetricV2{
							ID:                  m.ID,
							CreatedAt:           m.CreatedAt,
							UpdatedAt:           m.UpdatedAt,
							DeletedAt:           m.DeletedAt,
							WorkspaceID:         m.WorkspaceID,
							ItemID:              m.ItemID,
							Marketplace:         mkt,
							ASIN:                m.ASIN,
							ParentASIN:          m.ParentASIN,
							StatMonth:           m.StatMonth,
							SellingPrice:        m.SellingPrice,
							Currency:            m.Currency,
							MonthlySales:        m.MonthlySales,
							ChildSales:          m.ChildSales,
							MonthlyRevenueMinor: m.MonthlyRevenueMinor,
							BSRRank:             m.BSRRank,
							BSRCategory:         m.BSRCategory,
							SourceTaskID:        m.SourceTaskID,
							Source:              m.Source,
							SourceAsOf:          m.SourceAsOf,
							ImportBatchID:       remapBatchID(m.ImportBatchID),
							Revision:            m.Revision,
							FieldProvenance:     m.FieldProvenance,
						})
						lastID = m.ID
					}
					if err := upsertInBatches(writeDB, dst, batchSize); err != nil {
						return err
					}
				}
				return nil
			},
		},
		{
			name: "product_evaluation_logs",
			fn: func() error {
				// 1. 初筛复核日志（evaluation_id == item_id，保持 1:1 原 ID）
				var lastID uint64
				for {
					var rows []LegacyScreeningReviewLog
					if err := readDB.Unscoped().Where("id > ?", lastID).Order("id ASC").Limit(batchSize).Find(&rows).Error; err != nil {
						return err
					}
					if len(rows) == 0 {
						break
					}
					dst := make([]ProductEvaluationLogV2, 0, len(rows))
					for _, r := range rows {
						dst = append(dst, TransformReviewLog(r, r.ItemID))
						lastID = r.ID
					}
					if err := upsertInBatches(writeDB, dst, batchSize); err != nil {
						return err
					}
				}
				// 2. 调研命令幂等日志
				lookup, err := buildResearchLookup()
				if err != nil {
					return err
				}
				var rlogs []LegacyResearchLog
				if err := readDB.Order("id ASC").Find(&rlogs).Error; err != nil {
					return err
				}
				dstR := make([]ProductEvaluationLogV2, 0, len(rlogs))
				for _, rl := range rlogs {
					lk, ok := lookup[rl.ResearchID]
					if !ok {
						return fmt.Errorf("research_log %d references missing research_id %d", rl.ID, rl.ResearchID)
					}
					dstR = append(dstR, TransformResearchLog(rl, st.Offsets.ResearchLogOffset, lk.EvaluationID, lk.ProductID, lk.ASIN))
				}
				return upsertInBatches(writeDB, dstR, batchSize)
			},
		},
		{
			name: "product_evaluation_competitors",
			fn: func() error {
				lookup, err := buildResearchLookup()
				if err != nil {
					return err
				}
				var rows []LegacyResearchCompetitor
				if err := readDB.Order("id ASC").Find(&rows).Error; err != nil {
					return err
				}
				dst := make([]ProductEvaluationCompetitorV2, 0, len(rows))
				for _, r := range rows {
					lk, ok := lookup[r.ResearchID]
					if !ok {
						return fmt.Errorf("research_competitor %d references missing research_id %d", r.ID, r.ResearchID)
					}
					dst = append(dst, ProductEvaluationCompetitorV2{
						ID:             r.ID,
						WorkspaceID:    r.WorkspaceID,
						Marketplace:    r.Marketplace,
						EvaluationID:   lk.EvaluationID,
						CompetitorASIN: r.CompetitorASIN,
						Role:           r.Role,
						IsSelected:     r.IsSelected,
						SortOrder:      r.SortOrder,
						CreatedAt:      r.CreatedAt,
						UpdatedAt:      r.UpdatedAt,
					})
				}
				return upsertInBatches(writeDB, dst, batchSize)
			},
		},
		{
			name: "product_evaluation_reviews",
			fn: func() error {
				lookup, err := buildResearchLookup()
				if err != nil {
					return err
				}
				var rows []LegacyResearchReviewInsight
				if err := readDB.Order("id ASC").Find(&rows).Error; err != nil {
					return err
				}
				dst := make([]ProductEvaluationReviewV2, 0, len(rows))
				for _, r := range rows {
					lk, ok := lookup[r.ResearchID]
					if !ok {
						return fmt.Errorf("research_review_insight %d references missing research_id %d", r.ID, r.ResearchID)
					}
					dst = append(dst, ProductEvaluationReviewV2{
						ID:               r.ID,
						WorkspaceID:      r.WorkspaceID,
						Marketplace:      r.Marketplace,
						EvaluationID:     lk.EvaluationID,
						CompetitorASIN:   r.CompetitorASIN,
						InsightType:      r.InsightType,
						Tag:              r.Tag,
						MentionCount:     r.MentionCount,
						MentionRatioPct:  r.MentionRatioPct,
						SampleQuote:      r.SampleQuote,
						ActionAdvice:     r.ActionAdvice,
						SortOrder:        r.SortOrder,
						ReviewTitle:      r.ReviewTitle,
						Rating:           r.Rating,
						AuthorName:       r.AuthorName,
						ReviewDate:       r.ReviewDate,
						VerifiedPurchase: r.VerifiedPurchase,
						HelpfulVotes:     r.HelpfulVotes,
						ExternalReviewID: r.ExternalReviewID,
						ReviewURL:        r.ReviewURL,
						Source:           r.Source,
						ObservedAt:       r.ObservedAt,
						CreatedAt:        r.CreatedAt,
						UpdatedAt:        r.UpdatedAt,
					})
				}
				return upsertInBatches(writeDB, dst, batchSize)
			},
		},
		{
			name: "keywords",
			fn: func() error {
				var rows []LegacyResearchKeyword
				if err := readDB.Order("id ASC").Find(&rows).Error; err != nil {
					return err
				}
				dst := make([]KeywordV2, 0, len(rows))
				for _, r := range rows {
					dst = append(dst, KeywordV2{
						ID:                r.ID,
						WorkspaceID:       r.WorkspaceID,
						Marketplace:       r.Marketplace,
						Keyword:           r.Keyword,
						KeywordNormalized: r.KeywordNormalized,
						Source:            r.Source,
						SourceAsOf:        r.SourceAsOf,
						ImportBatchID:     remapBatchID(r.ImportBatchID),
						Revision:          r.Revision,
						FieldProvenance:   r.FieldProvenance,
						CreatedAt:         r.CreatedAt,
						UpdatedAt:         r.UpdatedAt,
					})
				}
				return upsertInBatches(writeDB, dst, batchSize)
			},
		},
		{
			name: "keyword_monthly_metrics",
			fn: func() error {
				var rows []LegacyResearchKeywordMonthlyMetric
				if err := readDB.Order("id ASC").Find(&rows).Error; err != nil {
					return err
				}
				dst := make([]KeywordMonthlyMetricV2, 0, len(rows))
				for _, r := range rows {
					dst = append(dst, KeywordMonthlyMetricV2{
						ID:              r.ID,
						WorkspaceID:     r.WorkspaceID,
						Marketplace:     r.Marketplace,
						KeywordID:       r.KeywordID,
						StatMonth:       r.StatMonth,
						SearchVolume:    r.SearchVolume,
						PurchaseVolume:  r.PurchaseVolume,
						PurchaseRateBP:  r.PurchaseRateBP,
						ABARank:         r.ABARank,
						Source:          r.Source,
						SourceAsOf:      r.SourceAsOf,
						ImportBatchID:   remapBatchID(r.ImportBatchID),
						Revision:        r.Revision,
						FieldProvenance: r.FieldProvenance,
						CreatedAt:       r.CreatedAt,
						UpdatedAt:       r.UpdatedAt,
					})
				}
				return upsertInBatches(writeDB, dst, batchSize)
			},
		},
		{
			name: "product_evaluation_keywords",
			fn: func() error {
				lookup, err := buildResearchLookup()
				if err != nil {
					return err
				}
				var rows []LegacyResearchKeywordLink
				if err := readDB.Order("id ASC").Find(&rows).Error; err != nil {
					return err
				}
				dst := make([]ProductEvaluationKeywordV2, 0, len(rows))
				for _, r := range rows {
					lk, ok := lookup[r.ResearchID]
					if !ok {
						return fmt.Errorf("research_keyword_link %d references missing research_id %d", r.ID, r.ResearchID)
					}
					dst = append(dst, ProductEvaluationKeywordV2{
						ID:             r.ID,
						WorkspaceID:    r.WorkspaceID,
						Marketplace:    r.Marketplace,
						EvaluationID:   lk.EvaluationID,
						KeywordID:      r.KeywordID,
						RankOrder:      r.RankOrder,
						TrafficShareBP: r.TrafficShareBP,
						TrafficAsOf:    r.TrafficAsOf,
						IsVisible:      r.IsVisible,
						CreatedAt:      r.CreatedAt,
						UpdatedAt:      r.UpdatedAt,
					})
				}
				return upsertInBatches(writeDB, dst, batchSize)
			},
		},
		{
			name: "profit_calculations",
			fn: func() error {
				var pcs []LegacyProfitCalculation
				if err := readDB.Unscoped().Order("id ASC").Find(&pcs).Error; err != nil {
					return err
				}
				dst := make([]ProfitCalculationV2, 0, len(pcs))
				for _, pc := range pcs {
					dst = append(dst, TransformProfitCalculation(pc, pc.ItemID))
				}
				if err := upsertInBatches(writeDB, dst, batchSize); err != nil {
					return err
				}
				lookup, err := buildResearchLookup()
				if err != nil {
					return err
				}
				var cps []LegacyResearchCostPlan
				if err := readDB.Order("id ASC").Find(&cps).Error; err != nil {
					return err
				}
				dstCP := make([]ProfitCalculationV2, 0, len(cps))
				for _, cp := range cps {
					lk, ok := lookup[cp.ResearchID]
					if !ok {
						return fmt.Errorf("research_cost_plan %d references missing research_id %d", cp.ID, cp.ResearchID)
					}
					dstCP = append(dstCP, TransformResearchCostPlan(cp, st.Offsets.ResearchCostPlanOffset, lk.EvaluationID, lk.ProductID, lk.ASIN))
				}
				return upsertInBatches(writeDB, dstCP, batchSize)
			},
		},
		{
			name: "seed_public_id_sequences",
			fn: func() error {
				seqs := []struct {
					table string
					col   string
				}{
					{"product_evaluations", "research_public_id"},
					{"product_evaluation_logs", "research_log_public_id"},
					{"profit_calculations", "cost_plan_public_id"},
					{"import_tasks", "research_batch_public_id"},
				}
				for _, s := range seqs {
					var maxPub uint64
					if err := dstDB.WithContext(ctx).Raw(fmt.Sprintf("SELECT COALESCE(MAX(`%s`), 0) FROM `%s`", s.col, s.table)).Scan(&maxPub).Error; err != nil {
						return err
					}
					seqKind := "sys_seq_" + s.col
					cfgJSON := fmt.Sprintf(`{"high_water":%d}`, maxPub)
					if err := dstDB.WithContext(ctx).Exec(
						"INSERT INTO `screening_configs` (`created_at`, `updated_at`, `workspace_id`, `kind`, `version`, `name`, `config`, `config_hash`, `active`, `created_by`) VALUES (NOW(3), NOW(3), 0, ?, 1, ?, ?, '', 0, 'system') ON DUPLICATE KEY UPDATE `config` = VALUES(`config`), `updated_at` = NOW(3)",
						seqKind, s.col, cfgJSON,
					).Error; err != nil {
						return err
					}
				}
				return nil
			},
		},
		{
			name: "reset_auto_increment",
			fn: func() error {
				for _, tbl := range TargetTableNames() {
					var maxID uint64
					if err := dstDB.WithContext(ctx).Raw(fmt.Sprintf("SELECT COALESCE(MAX(id), 0) FROM `%s`", tbl)).Scan(&maxID).Error; err != nil {
						return err
					}
					nextID := maxID + 1
					if err := dstDB.WithContext(ctx).Exec(fmt.Sprintf("ALTER TABLE `%s` AUTO_INCREMENT = %d", tbl, nextID)).Error; err != nil {
						return err
					}
				}
				return nil
			},
		},
	}

	report := &MigrationReport{
		State:        st,
		TargetTables: len(TargetTableNames()),
	}

	for _, step := range steps {
		if !opts.ForceRerun {
			if _, done := st.CompletedSteps[step.name]; done {
				report.StepsSkipped = append(report.StepsSkipped, step.name)
				continue
			}
		}
		if err := step.fn(); err != nil {
			return report, fmt.Errorf("step %s failed: %w", step.name, err)
		}
		st.CompletedSteps[step.name] = time.Now().UTC()
		if err := SaveCheckpointState(opts.StateFile, st); err != nil {
			return report, err
		}
		report.StepsExecuted = append(report.StepsExecuted, step.name)
		if opts.FailAfterStep != "" && opts.FailAfterStep == step.name {
			report.DurationMillis = time.Since(start).Milliseconds()
			return report, fmt.Errorf("injected fault after step %s", step.name)
		}
	}

	report.DurationMillis = time.Since(start).Milliseconds()
	return report, nil
}

func insertIgnoreInBatches[T any](db *gorm.DB, rows []T, batchSize int) error {
	if len(rows) == 0 {
		return nil
	}
	for i := 0; i < len(rows); i += batchSize {
		end := i + batchSize
		if end > len(rows) {
			end = len(rows)
		}
		chunk := rows[i:end]
		if err := db.Select("*").Clauses(clause.OnConflict{DoNothing: true}).Create(&chunk).Error; err != nil {
			return err
		}
	}
	return nil
}

func upsertInBatches[T any](db *gorm.DB, rows []T, batchSize int) error {
	if len(rows) == 0 {
		return nil
	}
	for i := 0; i < len(rows); i += batchSize {
		end := i + batchSize
		if end > len(rows) {
			end = len(rows)
		}
		chunk := rows[i:end]
		if err := db.Select("*").Clauses(clause.OnConflict{UpdateAll: true}).Create(&chunk).Error; err != nil {
			return err
		}
	}
	return nil
}

// SortedTargetTables 返回排序后的 17 张目标表名副本。
func SortedTargetTables() []string {
	out := append([]string(nil), TargetTableNames()...)
	sort.Strings(out)
	return out
}
