package migrationv2

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/datatypes"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

func openTestMySQL(t *testing.T, dsn string) *gorm.DB {
	t.Helper()
	gdb, err := gorm.Open(mysql.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open mysql: %v", err)
	}
	return gdb
}

// TestMySQLRoundTripZeroValuesPrecisionAndCollation 验证真实 MySQL 往返不吞零值、精度不丢失与 utf8mb4_bin 二进制唯一键。
func TestMySQLRoundTripZeroValuesPrecisionAndCollation(t *testing.T) {
	dstDSN := os.Getenv("MIGRATION_V2_ROUNDTRIP_DSN")
	if dstDSN == "" {
		t.Skip("MIGRATION_V2_ROUNDTRIP_DSN not set")
	}
	db := openTestMySQL(t, dstDSN)
	if err := db.AutoMigrate(AllTargetModels()...); err != nil {
		t.Fatalf("automigrate: %v", err)
	}

	// 1. 验证显式 false / 0 / 空串 / NULL / DECIMAL / DATETIME(3) & DATETIME(6) 往返无损
	ts3 := time.Date(2026, 5, 6, 7, 8, 9, 123000000, time.UTC)
	ts6 := time.Date(2026, 5, 6, 7, 8, 9, 123456000, time.UTC)
	zeroInt := 0
	p := ProductV2{
		ID:                  990001,
		CreatedAt:           ts3,
		UpdatedAt:           ts3,
		WorkspaceID:         1,
		Marketplace:         "US",
		ASIN:                "B0RT000001",
		InScreening:         false, // 显式 false 不得被 default 吞掉
		HasResearchFact:     true,
		ParentASIN:          "",
		TitleZh:             "",
		LatestPrice:         123.45,
		Currency:            "USD",
		LatestSales:         0,
		ChildSales:          &zeroInt, // 显式 0 必须区别于 NULL
		Rating:              4.75,
		NetWeightGrams:      350.25,
		GrossWeightGrams:    410.50,
		SourceData:          datatypes.JSON(`{"flag":false,"zero":0,"empty":"","nil":null}`),
		ResearchCreatedAt:   &ts6,
		ResearchUpdatedAt:   &ts6,
		FactRevision:        7,
		FieldProvenance:     datatypes.JSON(`{"title":"manual"}`),
	}
	if err := db.Session(&gorm.Session{SkipHooks: true}).Select("*").Clauses(clause.OnConflict{UpdateAll: true}).Create(&p).Error; err != nil {
		t.Fatalf("insert product: %v", err)
	}
	var gotP ProductV2
	if err := db.Unscoped().First(&gotP, p.ID).Error; err != nil {
		t.Fatalf("read back product: %v", err)
	}
	if gotP.InScreening != false || !gotP.HasResearchFact {
		t.Fatalf("bool flags swallowed: in_screening=%v has_research=%v", gotP.InScreening, gotP.HasResearchFact)
	}
	if gotP.ChildSales == nil || *gotP.ChildSales != 0 {
		t.Fatalf("explicit 0 child_sales turned into %v", gotP.ChildSales)
	}
	if !eqFloat(gotP.LatestPrice, 123.45) || !eqFloat(gotP.Rating, 4.75) || !eqFloat(gotP.NetWeightGrams, 350.25) {
		t.Fatalf("decimal precision lost: price=%v rating=%v weight=%v", gotP.LatestPrice, gotP.Rating, gotP.NetWeightGrams)
	}
	if !eqTimeMs(gotP.UpdatedAt, ts3) {
		t.Fatalf("DATETIME(3) overwritten: got=%v want=%v", gotP.UpdatedAt, ts3)
	}
	if gotP.ResearchUpdatedAt == nil || !eqTime(*gotP.ResearchUpdatedAt, ts6) {
		t.Fatalf("DATETIME(6) precision lost: got=%v want=%v", gotP.ResearchUpdatedAt, ts6)
	}

	// 验证显式 NULL child_sales 不被转成 0
	pNull := p
	pNull.ID = 990002
	pNull.ASIN = "B0RT000002"
	pNull.ChildSales = nil
	if err := db.Session(&gorm.Session{SkipHooks: true}).Select("*").Create(&pNull).Error; err != nil {
		t.Fatalf("insert null product: %v", err)
	}
	var gotNull ProductV2
	if err := db.Unscoped().First(&gotNull, pNull.ID).Error; err != nil {
		t.Fatalf("read back null product: %v", err)
	}
	if gotNull.ChildSales != nil {
		t.Fatalf("NULL child_sales turned into %d", *gotNull.ChildSales)
	}

	// 2. 验证 keywords.keyword_normalized 的 utf8mb4_bin 二进制排序规则（大小写敏感唯一键）
	kwLower := KeywordV2{
		ID: 1, WorkspaceID: 1, Marketplace: "US", Keyword: "towel", KeywordNormalized: "towel",
		Source: "manual", Revision: 1, FieldProvenance: datatypes.JSON(`{}`), CreatedAt: ts6, UpdatedAt: ts6,
	}
	kwUpper := KeywordV2{
		ID: 2, WorkspaceID: 1, Marketplace: "US", Keyword: "TOWEL", KeywordNormalized: "TOWEL",
		Source: "manual", Revision: 1, FieldProvenance: datatypes.JSON(`{}`), CreatedAt: ts6, UpdatedAt: ts6,
	}
	if err := db.Session(&gorm.Session{SkipHooks: true}).Select("*").Create(&kwLower).Error; err != nil {
		t.Fatalf("insert lower keyword: %v", err)
	}
	if err := db.Session(&gorm.Session{SkipHooks: true}).Select("*").Create(&kwUpper).Error; err != nil {
		t.Fatalf("utf8mb4_bin failed: upper keyword collided with lower: %v", err)
	}
	kwDup := kwLower
	kwDup.ID = 3
	if err := db.Session(&gorm.Session{SkipHooks: true}).Select("*").Create(&kwDup).Error; err == nil {
		t.Fatalf("expected duplicate key error for identical keyword_normalized")
	}
}

// TestMySQLFullMigrationReconcileIdempotencyFaultResumeAndTamperDetection 在独立 tmpfs MySQL 上执行全量迁移、断点续跑、幂等重跑与 7 项污染检出。
func TestMySQLFullMigrationReconcileIdempotencyFaultResumeAndTamperDetection(t *testing.T) {
	srcDSN := os.Getenv("MIGRATION_V2_SRC_DSN")
	dstDSN := os.Getenv("MIGRATION_V2_DST_DSN")
	if srcDSN == "" || dstDSN == "" {
		t.Skip("MIGRATION_V2_SRC_DSN / MIGRATION_V2_DST_DSN not set")
	}
	ctx := context.Background()
	srcDB := openTestMySQL(t, srcDSN)
	dstDB := openTestMySQL(t, dstDSN)

	stateFile := filepath.Join(t.TempDir(), "checkpoint.json")

	// Phase A0: 同库迁移与受保护目标库必须在任何 AutoMigrate 前被拒绝
	if _, err := RunMigration(ctx, srcDB, srcDB, RunOptions{StateFile: filepath.Join(t.TempDir(), "same.json")}); err == nil || !strings.Contains(err.Error(), "same database") {
		t.Fatalf("expected same-database refusal, got err=%v", err)
	}
	if protDSN := os.Getenv("MIGRATION_V2_PROTECTED_DST_DSN"); protDSN != "" {
		protDB := openTestMySQL(t, protDSN)
		if _, err := RunMigration(ctx, srcDB, protDB, RunOptions{StateFile: filepath.Join(t.TempDir(), "prot.json")}); err == nil || !strings.Contains(err.Error(), "protected live/system database") {
			t.Fatalf("expected protected-target refusal, got err=%v", err)
		}
	}

	// Phase A: 故障注入 + 断点续跑
	faultRep, err := RunMigration(ctx, srcDB, dstDB, RunOptions{
		StateFile:     stateFile,
		BatchSize:     500,
		FailAfterStep: "products_and_evaluations",
	})
	if err == nil || !strings.Contains(err.Error(), "injected fault after step products_and_evaluations") {
		t.Fatalf("expected injected fault, got err=%v", err)
	}
	if len(faultRep.StepsExecuted) == 0 {
		t.Fatalf("expected steps executed before fault")
	}

	// Phase A1: 负向测试 — 同检查点换目标库必须被拒绝（且不得在备用目标库建表）
	crossTargetRefused := false
	if altDSN := os.Getenv("MIGRATION_V2_ALT_DST_DSN"); altDSN != "" {
		altDB := openTestMySQL(t, altDSN)
		if _, err := RunMigration(ctx, srcDB, altDB, RunOptions{StateFile: stateFile, BatchSize: 500}); err == nil || !strings.Contains(err.Error(), "checkpoint target mismatch") {
			t.Fatalf("expected checkpoint target mismatch refusal, got err=%v", err)
		}
		var altTableCnt int64
		if err := altDB.Raw("SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE()").Scan(&altTableCnt).Error; err != nil {
			t.Fatalf("check alt target tables: %v", err)
		}
		if altTableCnt != 0 {
			t.Fatalf("expected 0 tables in alt target after refusal, got %d", altTableCnt)
		}
		crossTargetRefused = true
	}

	// Phase A2: 负向测试 — 同 COUNT/MAX 修改源表某行值后恢复检查点必须检出内容漂移并拒绝
	sameCountMaxDriftRefused := false
	{
		var origTitle string
		var sampleID uint64
		if err := srcDB.Raw("SELECT id, title_zh FROM screening_items ORDER BY id ASC LIMIT 1").Row().Scan(&sampleID, &origTitle); err != nil {
			t.Fatalf("read sample src row: %v", err)
		}
		if err := srcDB.Exec("UPDATE screening_items SET title_zh = CONCAT(title_zh, '_DRIFT') WHERE id = ?", sampleID).Error; err != nil {
			t.Fatalf("inject src drift: %v", err)
		}
		_, driftErr := RunMigration(ctx, srcDB, dstDB, RunOptions{StateFile: stateFile, BatchSize: 500})
		// 无论测试结果立即还原源表
		if revertErr := srcDB.Exec("UPDATE screening_items SET title_zh = ? WHERE id = ?", origTitle, sampleID).Error; revertErr != nil {
			t.Fatalf("revert src drift: %v", revertErr)
		}
		if driftErr == nil || !strings.Contains(driftErr.Error(), "source fingerprint drifted") {
			t.Fatalf("expected source content drift refusal with same count/max, got err=%v", driftErr)
		}
		sameCountMaxDriftRefused = true
	}

	resumeRep, err := RunMigration(ctx, srcDB, dstDB, RunOptions{
		StateFile: stateFile,
		BatchSize: 500,
	})
	if err != nil {
		t.Fatalf("resume migration failed: %v", err)
	}
	if len(resumeRep.StepsSkipped) != len(faultRep.StepsExecuted) {
		t.Fatalf("checkpoint resume mismatch: skipped=%d prev_executed=%d", len(resumeRep.StepsSkipped), len(faultRep.StepsExecuted))
	}

	// Phase B: 全字段独立对账
	rec1, err := ReconcileAll(ctx, srcDB, dstDB, resumeRep.State)
	if err != nil {
		t.Fatalf("reconcile after resume failed: %v", err)
	}
	if !rec1.TargetTablesMatched || rec1.TotalDiffs != 0 {
		t.Fatalf("reconcile after resume found diffs=%d diags=%v", rec1.TotalDiffs, rec1.Diagnostics)
	}

	// Phase C: 全量幂等重跑（ForceRerun=true）
	rerunRep, err := RunMigration(ctx, srcDB, dstDB, RunOptions{
		StateFile:  stateFile,
		BatchSize:  500,
		ForceRerun: true,
	})
	if err != nil {
		t.Fatalf("idempotent rerun failed: %v", err)
	}
	rec2, err := ReconcileAll(ctx, srcDB, dstDB, rerunRep.State)
	if err != nil {
		t.Fatalf("reconcile after rerun failed: %v", err)
	}
	if !rec2.TargetTablesMatched || rec2.TotalDiffs != 0 {
		t.Fatalf("reconcile after rerun found diffs=%d diags=%v", rec2.TotalDiffs, rec2.Diagnostics)
	}

	// Phase D: 7 项故意污染检出测试（每项污染后验证检出，随即恢复原值）
	var sampleProd ProductV2
	if err := dstDB.Where("in_screening = 1").Order("id ASC").First(&sampleProd).Error; err != nil {
		t.Fatalf("fetch sample product: %v", err)
	}
	var sampleComp ProductEvaluationCompetitorV2
	hasComp := dstDB.Order("id ASC").First(&sampleComp).Error == nil

	tamperResults := map[string]bool{}
	runTamper := func(name string, applySQL, revertSQL string, expectSubstr string) {
		t.Helper()
		if err := dstDB.Exec(applySQL).Error; err != nil {
			t.Fatalf("tamper %s apply failed: %v", name, err)
		}
		defer func() {
			if err := dstDB.Exec(revertSQL).Error; err != nil {
				t.Fatalf("tamper %s revert failed: %v", name, err)
			}
		}()
		r, err := ReconcileAll(ctx, srcDB, dstDB, rerunRep.State)
		if err != nil {
			t.Fatalf("tamper %s reconcile err: %v", name, err)
		}
		found := false
		for _, d := range r.Diagnostics {
			if strings.Contains(d, expectSubstr) {
				found = true
				break
			}
		}
		if r.TotalDiffs == 0 || !found {
			t.Fatalf("tamper %s NOT caught! diffs=%d diags=%v want=%s", name, r.TotalDiffs, r.Diagnostics, expectSubstr)
		}
		tamperResults[name] = true
	}

	runTamper(
		"tamper_title_zh",
		"UPDATE products SET title_zh = CONCAT(title_zh, '_TAMPERED') WHERE id = "+u64Str(sampleProd.ID),
		"UPDATE products SET title_zh = '"+escapeSQL(sampleProd.TitleZh)+"' WHERE id = "+u64Str(sampleProd.ID),
		".title_zh",
	)
	runTamper(
		"tamper_latest_price",
		"UPDATE products SET latest_price = latest_price + 1.01 WHERE id = "+u64Str(sampleProd.ID),
		"UPDATE products SET latest_price = latest_price - 1.01 WHERE id = "+u64Str(sampleProd.ID),
		".latest_price",
	)
	runTamper(
		"tamper_source_data_json",
		"UPDATE products SET source_data = JSON_OBJECT('tampered', true) WHERE id = "+u64Str(sampleProd.ID),
		"UPDATE products SET source_data = (SELECT source_data FROM seller_ops_v2_rehearsal_src.screening_items WHERE id = "+u64Str(sampleProd.ID)+") WHERE id = "+u64Str(sampleProd.ID),
		".source_data",
	)
	runTamper(
		"tamper_updated_at",
		"UPDATE products SET updated_at = DATE_ADD(updated_at, INTERVAL 5 SECOND) WHERE id = "+u64Str(sampleProd.ID),
		"UPDATE products SET updated_at = DATE_SUB(updated_at, INTERVAL 5 SECOND) WHERE id = "+u64Str(sampleProd.ID),
		".updated_at",
	)
	if sampleProd.ChildSales == nil {
		runTamper(
			"tamper_child_sales_null_to_zero",
			"UPDATE products SET child_sales = 0 WHERE id = "+u64Str(sampleProd.ID),
			"UPDATE products SET child_sales = NULL WHERE id = "+u64Str(sampleProd.ID),
			".child_sales",
		)
	} else {
		runTamper(
			"tamper_child_sales_val_to_null",
			"UPDATE products SET child_sales = NULL WHERE id = "+u64Str(sampleProd.ID),
			"UPDATE products SET child_sales = "+intStr(*sampleProd.ChildSales)+" WHERE id = "+u64Str(sampleProd.ID),
			".child_sales",
		)
	}
	if hasComp {
		runTamper(
			"tamper_competitor_role",
			"UPDATE product_evaluation_competitors SET role = 'tampered_role' WHERE id = "+u64Str(sampleComp.ID),
			"UPDATE product_evaluation_competitors SET role = '"+escapeSQL(sampleComp.Role)+"' WHERE id = "+u64Str(sampleComp.ID),
			".role",
		)
	}
	runTamper(
		"tamper_extra_row_workspaces",
		"INSERT INTO workspaces (id, created_at, updated_at, code, name, status, created_by) VALUES (999999, NOW(3), NOW(3), 'tamper-extra', 'tamper', 'active', 'test')",
		"DELETE FROM workspaces WHERE id = 999999",
		"EXTRA_ROW",
	)

	// 确认恢复后再次对账 0 差异
	recFinal, err := ReconcileAll(ctx, srcDB, dstDB, rerunRep.State)
	if err != nil || recFinal.TotalDiffs != 0 {
		t.Fatalf("final reconcile after tamper revert failed: err=%v diffs=%d", err, recFinal.TotalDiffs)
	}

	if reportPath := os.Getenv("MIGRATION_V2_REPORT_PATH"); reportPath != "" {
		payload := map[string]any{
			"generated_at":                 time.Now().UTC().Format(time.RFC3339),
			"same_db_refused":              true,
			"cross_target_refused":         crossTargetRefused,
			"same_count_max_drift_refused": sameCountMaxDriftRefused,
			"fault_resume_ok":              true,
			"fault_steps_executed":         faultRep.StepsExecuted,
			"resume_steps_skipped":         resumeRep.StepsSkipped,
			"resume_steps_done":            resumeRep.StepsExecuted,
			"idempotent_rerun_ok":          true,
			"rerun_duration_ms":            rerunRep.DurationMillis,
			"source_identity":              rerunRep.State.SourceIdentity,
			"target_identity":              rerunRep.State.TargetIdentity,
			"reconcile_final":              recFinal,
			"tamper_detection":             tamperResults,
			"frozen_offsets":               rerunRep.State.Offsets,
		}
		b, _ := json.MarshalIndent(payload, "", "  ")
		if err := os.WriteFile(reportPath, b, 0o600); err != nil {
			t.Fatalf("write rehearsal report: %v", err)
		}
	}
}

func u64Str(v uint64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
func intStr(v int) string {
	b, _ := json.Marshal(v)
	return string(b)
}
func escapeSQL(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}
