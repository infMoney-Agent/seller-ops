package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"seller-ops/backend/internal/migrationv2"
)

// main 提供独立的只读源库 → 新隔离目标库迁移与全字段对账命令行入口（从环境变量读取 DSN，不打印任何凭据）。
func main() {
	mode := flag.String("mode", "migrate-and-reconcile", "运行模式：migrate | reconcile | migrate-and-reconcile")
	stateFile := flag.String("state-file", "", "断点与冻结指纹状态文件路径（必填）")
	batchSize := flag.Int("batch-size", 500, "每批写入行数")
	forceRerun := flag.Bool("force-rerun", false, "忽略已完成断点重跑全部步骤（验证幂等）")
	reportFile := flag.String("report-file", "", "可选 JSON 报告输出路径")
	flag.Parse()

	srcDSN := os.Getenv("MIGRATION_V2_SRC_DSN")
	dstDSN := os.Getenv("MIGRATION_V2_DST_DSN")
	if srcDSN == "" || dstDSN == "" || *stateFile == "" {
		fmt.Fprintln(os.Stderr, "ERROR: MIGRATION_V2_SRC_DSN, MIGRATION_V2_DST_DSN, and --state-file are required")
		os.Exit(2)
	}

	srcDB, err := gorm.Open(mysql.Open(srcDSN), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		fmt.Fprintln(os.Stderr, "ERROR: failed to open source db")
		os.Exit(1)
	}
	dstDB, err := gorm.Open(mysql.Open(dstDSN), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		fmt.Fprintln(os.Stderr, "ERROR: failed to open target db")
		os.Exit(1)
	}

	ctx := context.Background()
	if _, _, err := migrationv2.ValidateSourceTargetGuard(ctx, srcDB, dstDB); err != nil {
		fmt.Fprintf(os.Stderr, "GUARD_REFUSED: %v\n", err)
		os.Exit(3)
	}
	out := map[string]any{"mode": *mode}

	var st *migrationv2.CheckpointState
	if *mode == "migrate" || *mode == "migrate-and-reconcile" {
		migRep, err := migrationv2.RunMigration(ctx, srcDB, dstDB, migrationv2.RunOptions{
			StateFile:  *stateFile,
			BatchSize:  *batchSize,
			ForceRerun: *forceRerun,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "MIGRATION_FAILED: %v\n", err)
			os.Exit(1)
		}
		st = migRep.State
		out["migration"] = migRep
	} else {
		st, err = migrationv2.LoadCheckpointState(*stateFile)
		if err != nil || st == nil {
			fmt.Fprintf(os.Stderr, "LOAD_STATE_FAILED: %v\n", err)
			os.Exit(1)
		}
	}

	if *mode == "reconcile" || *mode == "migrate-and-reconcile" {
		recRep, err := migrationv2.ReconcileAll(ctx, srcDB, dstDB, st)
		if err != nil {
			fmt.Fprintf(os.Stderr, "RECONCILE_FAILED: %v\n", err)
			os.Exit(1)
		}
		out["reconcile"] = recRep
		if !recRep.TargetTablesMatched || recRep.TotalDiffs != 0 {
			emitReport(*reportFile, out)
			fmt.Fprintf(os.Stderr, "RECONCILE_MISMATCH: total_diffs=%d\n", recRep.TotalDiffs)
			os.Exit(1)
		}
	}

	emitReport(*reportFile, out)
}

func emitReport(path string, v any) {
	b, _ := json.MarshalIndent(v, "", "  ")
	if path != "" {
		_ = os.WriteFile(path, b, 0o600)
	} else {
		fmt.Println(string(b))
	}
}
