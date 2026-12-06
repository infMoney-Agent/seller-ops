package research_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"seller-ops/backend/internal/application/research"
	"seller-ops/backend/internal/db"
	"seller-ops/backend/internal/domain/research"
	sellerspriteacl "seller-ops/backend/internal/infrastructure/acl/sellersprite"
	"seller-ops/backend/internal/infrastructure/research"
	"seller-ops/backend/internal/model"
	"seller-ops/backend/internal/storage/gormrepo"
)

func boolPtr(v bool) *bool    { return &v }
func int32Ptr(v int32) *int32 { return &v }
func strPtr(v string) *string { return &v }

func TestResearchEndToEndMySQL(t *testing.T) {
	ctx := context.Background()
	cfg, err := db.LoadConfigWithOptions(db.EnvTest, "")
	if err != nil {
		t.Fatal(err)
	}
	gdb, err := db.OpenMySQL(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.CloseMySQL(gdb) })

	// 1. 10 表首次安装 + 重复安装幂等校验
	if _, err := db.Migrate(ctx, gdb, db.MigrateOptions{AppEnv: db.EnvTest, Mode: db.MigrateModeApply}); err != nil {
		t.Fatalf("first migrate failed: %v", err)
	}
	if _, err := db.Migrate(ctx, gdb, db.MigrateOptions{AppEnv: db.EnvTest, Mode: db.MigrateModeApply}); err != nil {
		t.Fatalf("second idempotent migrate failed: %v", err)
	}

	store := gormrepo.NewStore(gdb)
	seed := time.Now().UnixNano() % 1000000000
	ws1 := &model.Workspace{Code: fmt.Sprintf("ws-res-1-%d", seed), Name: "Research WS1", CreatedBy: "test"}
	ws2 := &model.Workspace{Code: fmt.Sprintf("ws-res-2-%d", seed), Name: "Research WS2", CreatedBy: "test"}
	if err := store.Workspaces().UpsertWorkspace(ctx, ws1); err != nil {
		t.Fatal(err)
	}
	if err := store.Workspaces().UpsertWorkspace(ctx, ws2); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, wsID := range []uint64{ws1.ID, ws2.ID} {
			for _, m := range []any{
				&model.ProductEvaluationLog{},
				&model.ProductEvaluationReview{},
				&model.ProductEvaluationKeyword{},
				&model.ProductEvaluationCompetitor{},
				&model.ProfitCalculation{},
				&model.ProductMonthlyMetric{},
				&model.ProductEvaluation{},
				&model.Product{},
				&model.KeywordMonthlyMetric{},
				&model.Keyword{},
				&model.ImportRecord{},
				&model.ImportTask{},
			} {
				_ = gdb.Unscoped().Where("workspace_id = ?", wsID).Delete(m).Error
			}
			_ = gdb.Unscoped().Where("id = ?", wsID).Delete(&model.Workspace{}).Error
		}
	})

	uow := infrastructure.NewGORMUnitOfWork(gdb)
	svc := application.NewService(uow, application.RealClock{})
	actor1 := application.Actor{WorkspaceID: ws1.ID, UserID: 1, ActorID: "user-1", DisplayName: "Alice", Role: "owner"}
	actor2 := application.Actor{WorkspaceID: ws2.ID, UserID: 2, ActorID: "user-2", DisplayName: "Bob", Role: "owner"}

	// Seed upstream screening item & profit for B0RES00001 in ws1
	margin := 0.3250
	estProfit := 8.40
	seedProd := model.Product{
		WorkspaceID: ws1.ID,
		Marketplace: "US",
		ASIN:        "B0RES00001",
		InScreening: true,
		TitleEn:     "Upstream Product",
		ImageURL:    "https://example.com/research-product.jpg",
		Currency:    "USD",
	}
	if err := gdb.Create(&seedProd).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Create(&model.ProductEvaluation{
		WorkspaceID:      ws1.ID,
		Marketplace:      "US",
		ProductID:        seedProd.ID,
		ASIN:             "B0RES00001",
		InScreening:      true,
		MachineResult:    "pending",
		ManualStatus:     "approved",
		ProfitCalcStatus: "calculated",
		ProfitMargin:     &margin,
		EstimatedProfit:  &estProfit,
		ResearchStatus:   "pending",
		ResearchVersion:  1,
	}).Error; err != nil {
		t.Fatal(err)
	}

	// 2. EnsureResearch 幂等 + 跨空间隔离
	rec1, err := svc.EnsureResearch(ctx, actor1, "US", "b0res00001")
	if err != nil || rec1.TargetASIN != "B0RES00001" || rec1.Version != 1 {
		t.Fatalf("EnsureResearch failed: %+v %v", rec1, err)
	}
	rec1Again, err := svc.EnsureResearch(ctx, actor1, "US", "B0RES00001")
	if err != nil || rec1Again.ID != rec1.ID {
		t.Fatalf("EnsureResearch not idempotent: %+v %v", rec1Again, err)
	}
	if _, err := svc.GetResearch(ctx, actor2, application.GetResearchInput{Marketplace: "US", ResearchID: rec1.ID}); err == nil {
		t.Fatal("expected cross-workspace GetResearch to fail with NOT_FOUND")
	}

	// 3. 导入三类标准 CSV：product_profile, product_monthly, keyword_monthly
	importCSV := func(actor application.Actor, kind, name, csvText string) (*application.ImportPreviewResult, *application.CommitImportOutput) {
		t.Helper()
		table, err := sellerspriteacl.ParseImportTable(name, []byte(csvText), "")
		if err != nil {
			t.Fatalf("parse %s: %v", kind, err)
		}
		sum := sha256.Sum256([]byte(csvText))
		prev, err := svc.PreviewImport(ctx, actor, application.PreviewImportInput{
			Marketplace: "US",
			Kind:        kind,
			FileName:    name,
			FileSHA256:  hex.EncodeToString(sum[:]),
			Table:       table,
		})
		if err != nil {
			t.Fatalf("preview %s: %v", kind, err)
		}
		commit, err := svc.CommitImport(ctx, actor, "US", prev.BatchID, prev.PreviewToken)
		if err != nil {
			t.Fatalf("commit %s: %v (cause=%v)", kind, err, errors.Unwrap(err))
		}
		return prev, commit
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	profileCSV := strings.Join([]string{
		"asin,title,parent_asin,currency,price,price_as_of,fulfillment,launch_date,rating,review_count,source_as_of",
		fmt.Sprintf("B0RES00001,Camping Kettle,B0PARENT01,USD,29.99,%s,FBA,2024-05-01,4.65,320,%s", nowStr, nowStr),
		fmt.Sprintf("B0COMP0001,Competitor Kettle,,USD,24.99,%s,FBA,2024-02-01,4.50,150,%s", nowStr, nowStr),
	}, "\n")
	prevProf, commProf := importCSV(actor1, application.ImportKindProductProfile, "profile.csv", profileCSV)
	if commProf.Inserted+commProf.Updated < 2 {
		t.Fatalf("expected 2 product profiles imported, got %+v", commProf)
	}
	// 重复提交幂等
	commProfAgain, err := svc.CommitImport(ctx, actor1, "US", prevProf.BatchID, prevProf.PreviewToken)
	if err != nil || commProfAgain.Status != "committed" {
		t.Fatalf("idempotent re-commit failed: %+v %v", commProfAgain, err)
	}

	// 导入月度销量（包含 2025-08..10 与 2026-08..10 触发 uptrend）
	monthlyLines := []string{"asin,stat_month,currency,monthly_sales,monthly_revenue,avg_price,bsr_rank,bsr_category,source_as_of,child_sales"}
	for _, m := range []string{"2025-08", "2025-09", "2025-10"} {
		monthlyLines = append(monthlyLines, fmt.Sprintf("B0RES00001,%s,USD,1000,2999.00,29.99,500,Sports,%s,100", m, nowStr))
	}
	for _, m := range []string{"2026-08", "2026-09", "2026-10"} {
		monthlyLines = append(monthlyLines, fmt.Sprintf("B0RES00001,%s,USD,1800,5398.20,29.99,220,Sports,%s,180", m, nowStr))
	}
	_, commMon := importCSV(actor1, application.ImportKindProductMonthly, "monthly.csv", strings.Join(monthlyLines, "\n"))
	if commMon.Inserted != 6 {
		t.Fatalf("expected 6 monthly rows inserted, got %+v", commMon)
	}

	kwCSV := strings.Join([]string{
		"keyword,stat_month,search_volume,purchase_volume,purchase_rate,aba_rank,source_as_of",
		fmt.Sprintf("camping kettle,2026-10,12000,600,5.00%%,1200,%s", nowStr),
		fmt.Sprintf("travel kettle,2026-10,8000,320,4.00%%,2500,%s", nowStr),
	}, "\n")
	_, commKW := importCSV(actor1, application.ImportKindKeywordMonthly, "kw.csv", kwCSV)
	if commKW.Inserted != 2 {
		t.Fatalf("expected 2 keyword monthly rows inserted, got %+v", commKW)
	}

	// 4. 竞品与关键词关系变更 + 幂等重试 + 乐观锁冲突 + 显式 false 持久化
	resComp, err := svc.SetCompetitor(ctx, actor1, application.SetCompetitorInput{
		Meta:     application.MutationMetaInput{Marketplace: "US", ResearchID: rec1.ID, ExpectedVersion: 1, OperationID: "op-comp-1"},
		ASIN:     "B0COMP0001",
		Role:     domain.RoleBenchmark,
		Selected: boolPtr(false), // 验证显式 false 落库
	})
	if err != nil || resComp.Version != 2 {
		t.Fatalf("SetCompetitor failed: %+v %v", resComp, err)
	}
	// 同 operation_id + 同 payload 幂等返回
	resCompRetry, err := svc.SetCompetitor(ctx, actor1, application.SetCompetitorInput{
		Meta:     application.MutationMetaInput{Marketplace: "US", ResearchID: rec1.ID, ExpectedVersion: 1, OperationID: "op-comp-1"},
		ASIN:     "B0COMP0001",
		Role:     domain.RoleBenchmark,
		Selected: boolPtr(false),
	})
	if err != nil || resCompRetry.Version != 2 {
		t.Fatalf("SetCompetitor idempotent retry failed: %+v %v", resCompRetry, err)
	}
	// 同 operation_id + 不同 payload -> IDEMPOTENCY_KEY_REUSED
	_, err = svc.SetCompetitor(ctx, actor1, application.SetCompetitorInput{
		Meta:     application.MutationMetaInput{Marketplace: "US", ResearchID: rec1.ID, ExpectedVersion: 1, OperationID: "op-comp-1"},
		ASIN:     "B0COMP0001",
		Role:     domain.RoleDirect,
		Selected: boolPtr(true),
	})
	var de *domain.Error
	if !errors.As(err, &de) || de.Reason != domain.ReasonIdempotencyKeyReused {
		t.Fatalf("expected IDEMPOTENCY_KEY_REUSED, got %v", err)
	}
	// 乐观锁冲突 -> VERSION_CONFLICT
	_, err = svc.SetCompetitor(ctx, actor1, application.SetCompetitorInput{
		Meta:     application.MutationMetaInput{Marketplace: "US", ResearchID: rec1.ID, ExpectedVersion: 1, OperationID: "op-comp-stale"},
		ASIN:     "B0COMP0001",
		Role:     domain.RoleDirect,
		Selected: boolPtr(true),
	})
	if !errors.As(err, &de) || de.Reason != domain.ReasonVersionConflict {
		t.Fatalf("expected VERSION_CONFLICT, got %v", err)
	}
	// 更新为 selected=true 参与均价对比
	resComp2, err := svc.SetCompetitor(ctx, actor1, application.SetCompetitorInput{
		Meta:     application.MutationMetaInput{Marketplace: "US", ResearchID: rec1.ID, ExpectedVersion: 2, OperationID: "op-comp-2"},
		ASIN:     "B0COMP0001",
		Role:     domain.RoleBenchmark,
		Selected: boolPtr(true),
	})
	if err != nil || resComp2.Version != 3 {
		t.Fatalf("SetCompetitor update failed: %+v %v", resComp2, err)
	}

	// 搜索关键词并关联 + 设置显隐 false + 重复关联保持 false + 保存结论
	kwSearch, err := svc.SearchKeywords(ctx, actor1, application.SearchKeywordsInput{Marketplace: "US", Query: "kettle", PageSize: 10})
	if err != nil || len(kwSearch.Items) != 2 {
		t.Fatalf("SearchKeywords failed: %+v %v", kwSearch, err)
	}
	kw1ID := kwSearch.Items[0].ID
	resKW, err := svc.AttachKeyword(ctx, actor1, application.AttachKeywordInput{
		Meta:           application.MutationMetaInput{Marketplace: "US", ResearchID: rec1.ID, ExpectedVersion: 3, OperationID: "op-kw-1"},
		KeywordID:      kw1ID,
		TrafficShareBP: int32Ptr(3500),
	})
	if err != nil || resKW.Version != 4 {
		t.Fatalf("AttachKeyword failed: %+v %v", resKW, err)
	}
	resVis, err := svc.SetKeywordVisibility(ctx, actor1, application.SetKeywordVisibilityInput{
		Meta:      application.MutationMetaInput{Marketplace: "US", ResearchID: rec1.ID, ExpectedVersion: 4, OperationID: "op-kw-vis"},
		KeywordID: kw1ID,
		Visible:   boolPtr(false),
	})
	if err != nil || resVis.Version != 5 {
		t.Fatalf("SetKeywordVisibility failed: %+v %v", resVis, err)
	}
	// 重复关联不得恢复 visible=true
	resKWNoop, err := svc.AttachKeyword(ctx, actor1, application.AttachKeywordInput{
		Meta:      application.MutationMetaInput{Marketplace: "US", ResearchID: rec1.ID, ExpectedVersion: 5, OperationID: "op-kw-dup"},
		KeywordID: kw1ID,
	})
	if err != nil || resKWNoop.Version != 6 {
		t.Fatalf("duplicate AttachKeyword failed: %+v %v", resKWNoop, err)
	}
	resConc, err := svc.SaveConclusion(ctx, actor1, application.SaveConclusionInput{
		Meta:        application.MutationMetaInput{Marketplace: "US", ResearchID: rec1.ID, ExpectedVersion: 6, OperationID: "op-conc-1"},
		Status:      domain.StatusApproved,
		NoteTrend:   "明显上升",
		NoteDiff:    "加厚材质",
		NoteSummary: "建议立项",
	})
	if err != nil || resConc.Version != 7 {
		t.Fatalf("SaveConclusion failed: %+v %v", resConc, err)
	}

	// 5. 校验 ListResearch（过滤先于分页、KPI 一致、上游利润命中）与 GetResearch
	endM := "2026-10"
	listOut, err := svc.ListResearch(ctx, actor1, application.ListResearchInput{
		Marketplace:    "US",
		WindowMonths:   12,
		EndMonth:       &endM,
		HighMarginOnly: true,
		UptrendOnly:    true,
		Page:           1,
		PageSize:       20,
	})
	if err != nil {
		t.Fatalf("ListResearch failed: %v", err)
	}
	if listOut.Total != 1 || listOut.Kpis.ApprovedCount != 1 || listOut.Kpis.CompetitorLinkCount != 1 {
		t.Fatalf("unexpected ListResearch result: total=%d kpis=%+v", listOut.Total, listOut.Kpis)
	}
	if !listOut.Items[0].Upstream.Matched || listOut.Items[0].Upstream.ProfitMarginBP == nil || *listOut.Items[0].Upstream.ProfitMarginBP != 3250 {
		t.Fatalf("unexpected upstream summary: %+v", listOut.Items[0].Upstream)
	}
	if image := listOut.Items[0].Upstream.ImageURL; image == nil || *image != "https://example.com/research-product.jpg" {
		t.Fatalf("expected product-library image in research list, got %v", image)
	}

	if listOut.Items[0].Comparison.EffectivePriceCount != 1 || listOut.Items[0].Comparison.CompetitorAvgPriceMinor == nil || *listOut.Items[0].Comparison.CompetitorAvgPriceMinor != 2499 {
		t.Fatalf("unexpected comparison: %+v", listOut.Items[0].Comparison)
	}

	detail, err := svc.GetResearch(ctx, actor1, application.GetResearchInput{Marketplace: "US", ResearchID: rec1.ID, WindowMonths: 12, EndMonth: &endM})
	if err != nil {
		t.Fatalf("GetResearch failed: %v", err)
	}
	if len(detail.Keywords) != 1 || detail.Keywords[0].Visible != false {
		t.Fatalf("expected keyword visible=false preserved after duplicate attach, got %+v", detail.Keywords)
	}
	if len(detail.RecentLogs) < 7 {
		t.Fatalf("expected >=7 audit logs, got %d", len(detail.RecentLogs))
	}

	// 6. 来源冲突检测 + ResolveImportConflicts + PREVIEW_STALE 验证
	olderTime := time.Now().UTC().Add(-48 * time.Hour).Format(time.RFC3339)
	olderCSV := strings.Join([]string{
		"asin,title,parent_asin,currency,price,price_as_of,fulfillment,launch_date,rating,review_count,source_as_of",
		fmt.Sprintf("B0RES00001,Older Title,B0PARENT01,USD,19.99,%s,FBA,2024-05-01,4.65,320,%s", olderTime, olderTime),
	}, "\n")
	tblOlder, err := sellerspriteacl.ParseImportTable("older.csv", []byte(olderCSV), "")
	if err != nil {
		t.Fatal(err)
	}
	sumOld := sha256.Sum256([]byte(olderCSV))
	prevConflict, err := svc.PreviewImport(ctx, actor1, application.PreviewImportInput{
		Marketplace: "US",
		Kind:        application.ImportKindProductProfile,
		FileName:    "older.csv",
		FileSHA256:  hex.EncodeToString(sumOld[:]),
		Table:       tblOlder,
	})
	if err != nil {
		t.Fatal(err)
	}
	// 未解决冲突禁止提交
	if _, err := svc.CommitImport(ctx, actor1, "US", prevConflict.BatchID, prevConflict.PreviewToken); !errors.As(err, &de) || de.Reason != domain.ReasonUnresolvedConflicts {
		t.Fatalf("expected UNRESOLVED_CONFLICTS, got %v", err)
	}
	// 解决冲突为 keep_existing 并提交
	resolvedPrev, err := svc.ResolveImportConflicts(ctx, actor1, "US", prevConflict.BatchID, prevConflict.PreviewToken, []application.ConflictResolutionInput{
		{RowNumber: 2, Choice: "keep_existing"},
	})
	if err != nil || resolvedPrev.ConflictCount != 0 {
		t.Fatalf("ResolveImportConflicts failed: %+v %v", resolvedPrev, err)
	}
	commResolved, err := svc.CommitImport(ctx, actor1, "US", prevConflict.BatchID, prevConflict.PreviewToken)
	if err != nil || commResolved.Unchanged != 1 {
		t.Fatalf("expected 1 unchanged after keep_existing, got %+v %v", commResolved, err)
	}
}
