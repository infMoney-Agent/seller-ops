package research_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"seller-ops/backend/internal/application/selection/research"
	"seller-ops/backend/internal/db"
	"seller-ops/backend/internal/domain/selection/research"
	sellerspriteacl "seller-ops/backend/internal/infrastructure/acl/sellersprite"
	"seller-ops/backend/internal/infrastructure/selection/research"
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

	// 导入月度销量（包含 2026-05..07 与 2026-08..10 触发 uptrend）
	monthlyLines := []string{"asin,stat_month,currency,monthly_sales,monthly_revenue,avg_price,bsr_rank,bsr_category,source_as_of,child_sales"}
	for _, m := range []string{"2026-05", "2026-06", "2026-07"} {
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

	if resComp2.Comparison == nil || resComp2.Comparison.EffectivePriceCount != 2 || resComp2.Comparison.CompetitorAvgPriceMinor == nil || *resComp2.Comparison.CompetitorAvgPriceMinor != 2749 {
		t.Fatalf("unexpected comparison after selecting competitor: %+v", resComp2.Comparison)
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
		TrendLevels:    []string{"rapid_up", "up"},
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

	if listOut.Items[0].Comparison.EffectivePriceCount != 2 || listOut.Items[0].Comparison.CompetitorAvgPriceMinor == nil || *listOut.Items[0].Comparison.CompetitorAvgPriceMinor != 2749 {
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

	// 7. 零平均单价语义（MySQL 隔离集成）：原生卖家精灵文件与插件规范 CSV 均不覆盖已有 19.99，
	// 新月份仅含零价不落库，真实零销量/零销售额保留为 0。
	zeroAsin := "B0ZERO0001"
	zeroRec, err := svc.EnsureResearch(ctx, actor1, "US", zeroAsin)
	if err != nil {
		t.Fatalf("EnsureResearch zeroAsin failed: %v", err)
	}
	seedMonthly := strings.Join([]string{
		"asin,stat_month,currency,monthly_sales,monthly_revenue,avg_price,source_as_of",
		fmt.Sprintf("%s,2026-10,USD,100,1999.00,19.99,%s", zeroAsin, olderTime),
	}, "\n")
	_, commSeed := importCSV(actor1, application.ImportKindProductMonthly, "seed_zero.csv", seedMonthly)
	if commSeed.Inserted != 1 {
		t.Fatalf("expected 1 seeded monthly row, got %+v", commSeed)
	}

	// 7a. 插件规范 CSV：已有月份 2026-10 传入 avg_price=0.00，2026-09 仅传 avg_price=0.00，2026-08 传销量0/销售额0/均价0.00
	pluginZeroCSV := strings.Join([]string{
		"asin,stat_month,currency,monthly_sales,monthly_revenue,avg_price,source_as_of",
		fmt.Sprintf("%s,2026-10,USD,100,1999.00,0.00,%s", zeroAsin, nowStr),
		fmt.Sprintf("%s,2026-09,USD,,,0.00,%s", zeroAsin, nowStr),
		fmt.Sprintf("%s,2026-08,USD,0,0.00,0.00,%s", zeroAsin, nowStr),
	}, "\n")
	prevPluginZero, commPluginZero := importCSV(actor1, application.ImportKindProductMonthly, "plugin_zero.csv", pluginZeroCSV)
	if commPluginZero.Inserted != 1 || commPluginZero.Unchanged != 2 {
		t.Fatalf("expected plugin zero import 1 inserted + 2 unchanged, got %+v", commPluginZero)
	}
	dtoPluginZero, err := svc.GetImportPreview(ctx, actor1, "US", prevPluginZero.BatchID, 1, 50)
	if err != nil || dtoPluginZero.ErrorCount != 0 {
		t.Fatalf("GetImportPreview(plugin zero) failed: %+v %v", dtoPluginZero, err)
	}
	for _, r := range dtoPluginZero.Rows {
		if !strings.Contains(string(r.IssuesJSON), application.IssueZeroAvgPriceIgnored) {
			t.Fatalf("expected %s warning on plugin row %s, got %s", application.IssueZeroAvgPriceIgnored, r.EntityKey, string(r.IssuesJSON))
		}
	}

	// 7b. 原生卖家精灵单品 CSV：同样对 2026-10/2026-09/2026-08 传入零均价
	nativeZeroCSV := strings.Join([]string{
		"站点,最近几月,ASIN,商品,所属类目,月销量,月销售额($),平均单价($)",
		fmt.Sprintf("US,2026-10,%s,\"Zero Test\",Health,100,1999.00,0", zeroAsin),
		fmt.Sprintf("US,2026-09,%s,\"Zero Test\",Health,,,$0.00", zeroAsin),
		fmt.Sprintf("US,2026-08,%s,\"Zero Test\",Health,0,0.00,0.00", zeroAsin),
	}, "\n")
	prevNativeZero, commNativeZero := importCSV(actor1, application.ImportKindProductMonthly, "native_zero.csv", nativeZeroCSV)
	if commNativeZero.Inserted != 0 || commNativeZero.Unchanged != 3 {
		t.Fatalf("expected native zero import 0 inserted + 3 unchanged, got %+v", commNativeZero)
	}
	dtoNativeZero, err := svc.GetImportPreview(ctx, actor1, "US", prevNativeZero.BatchID, 1, 50)
	if err != nil || dtoNativeZero.ErrorCount != 0 {
		t.Fatalf("GetImportPreview(native zero) failed: %+v %v", dtoNativeZero, err)
	}
	for _, r := range dtoNativeZero.Rows {
		if !strings.Contains(string(r.IssuesJSON), application.IssueZeroAvgPriceIgnored) {
			t.Fatalf("expected %s warning on native row %s, got %s", application.IssueZeroAvgPriceIgnored, r.EntityKey, string(r.IssuesJSON))
		}
	}

	zeroDetail, err := svc.GetResearch(ctx, actor1, application.GetResearchInput{Marketplace: "US", ResearchID: zeroRec.ID, WindowMonths: 12, EndMonth: &endM})
	if err != nil {
		t.Fatalf("GetResearch(zeroAsin) failed: %v", err)
	}
	byMonth := map[string]domain.MonthlyPointView{}
	for _, pt := range zeroDetail.Points {
		byMonth[pt.Month] = pt
	}
	if pt := byMonth["2026-10"]; pt.AvgPriceMinor == nil || *pt.AvgPriceMinor != 1999 {
		t.Fatalf("2026-10 existing avg_price 1999 must be preserved, got %+v", pt)
	}
	if pt := byMonth["2026-09"]; pt.Sales != nil || pt.RevenueMinor != nil || pt.AvgPriceMinor != nil {
		t.Fatalf("2026-09 zero-price-only month must stay empty, got %+v", pt)
	}
	if pt := byMonth["2026-08"]; pt.AvgPriceMinor != nil {
		t.Fatalf("2026-08 must keep avg_price=nil, got %+v", pt)
	}
	var persistedMetrics []model.ProductMonthlyMetric
	if err := gdb.Where("workspace_id = ? AND marketplace = ? AND asin = ? AND deleted_at IS NULL", actor1.WorkspaceID, "US", zeroAsin).Find(&persistedMetrics).Error; err != nil {
		t.Fatalf("query persisted zeroAsin metrics: %v", err)
	}
	persistedByMonth := map[string]model.ProductMonthlyMetric{}
	for _, m := range persistedMetrics {
		persistedByMonth[m.StatMonth] = m
	}
	if _, exists := persistedByMonth["2026-09"]; exists {
		t.Fatalf("2026-09 zero-price-only month must not be persisted in MySQL, got %+v", persistedByMonth["2026-09"])
	}
	if m, ok := persistedByMonth["2026-10"]; !ok || m.SellingPrice != 19.99 {
		t.Fatalf("2026-10 must preserve SellingPrice=19.99 in MySQL, got ok=%v row=%+v", ok, m)
	}
	if m, ok := persistedByMonth["2026-08"]; !ok || m.MonthlySales != 0 || m.MonthlyRevenueMinor == nil || *m.MonthlyRevenueMinor != 0 || m.SellingPrice != 0 {
		t.Fatalf("2026-08 must persist MonthlySales=0, MonthlyRevenueMinor=0, SellingPrice=0 in MySQL, got ok=%v row=%+v", ok, m)
	}

	t.Run("group member plan and insight ownership", func(t *testing.T) {
		ensure := func(asin string) uint64 {
			t.Helper()
			rec, err := svc.EnsureResearch(ctx, actor1, "US", asin)
			if err != nil {
				t.Fatal(err)
			}
			return rec.ID
		}
		detail := func(id uint64) *application.ResearchDetailDTO {
			t.Helper()
			d, err := svc.GetResearch(ctx, actor1, application.GetResearchInput{Marketplace: "US", ResearchID: id, WindowMonths: 12})
			if err != nil {
				t.Fatal(err)
			}
			return d
		}
		meta := func(id uint64, op string) application.MutationMetaInput {
			return application.MutationMetaInput{Marketplace: "US", ResearchID: detail(id).Record.ID, ExpectedVersion: detail(id).Record.Version, OperationID: "detail-" + op}
		}
		root, member, other := ensure("B0DETAIL01"), ensure("B0DETAIL02"), ensure("B0DETAIL03")
		createPlan := func(id uint64, name string) uint64 {
			t.Helper()
			res, err := svc.SaveCostPlan(ctx, actor1, application.SaveCostPlanInput{Meta: meta(id, name), Input: domain.CostPlanInput{Name: name, SellPriceUSD: 25}})
			if err != nil {
				t.Fatal(err)
			}
			return res.Plan.ID
		}
		createInsight := func(id uint64, tag string) uint64 {
			t.Helper()
			res, err := svc.SaveReviewInsight(ctx, actor1, application.SaveReviewInsightInput{Meta: meta(id, tag), Input: domain.ReviewInsightInput{InsightType: domain.InsightTypePainPoint, Tag: tag}})
			if err != nil {
				t.Fatal(err)
			}
			return res.Insight.ID
		}
		plan, extraPlan := createPlan(member, "plan-original"), createPlan(member, "plan-extra")
		insight, extraInsight := createInsight(member, "tag-original"), createInsight(member, "tag-extra")
		otherPlan, otherInsight := createPlan(other, "plan-outside"), createInsight(other, "tag-outside")
		_, err := svc.ManageResearch(ctx, actor1, application.ManageInput{
			Meta: meta(root, "merge"), Action: "merge", Name: "归属测试", Status: domain.StatusInProgress,
			Members: []application.MemberVersion{{ID: member, Version: detail(member).Record.Version}},
		})
		if err != nil {
			t.Fatal(err)
		}
		group := detail(root)
		if group.Record.ID == root || detail(member).Record.ID != group.Record.ID {
			t.Fatal("member links must resolve to composite")
		}
		chosen := true
		if _, e := svc.SetCompetitor(ctx, actor1, application.SetCompetitorInput{Meta: meta(member, "add-source"), ASIN: "B0DETAIL04", Role: domain.RoleDirect, Selected: &chosen}); e != nil {
			t.Fatal(e)
		}
		if _, e := svc.SaveResearchGroup(ctx, actor1, meta(root, "group-label"), application.LabelGroup{Name: "对标组", Color: "#128acf", ASINs: []string{"B0DETAIL04"}}, false); e != nil {
			t.Fatal(e)
		}
		if rows := detail(root).LabelGroups; len(rows) != 1 || len(rows[0].ASINs) != 1 {
			t.Fatalf("group readback: %#v", rows)
		}
		if len(group.CostPlans) != 2 || len(group.ReviewInsights) != 2 {
			t.Fatal("member details missing")
		}
		if _, err := svc.DeleteCostPlan(ctx, actor1, application.DeleteCostPlanInput{Meta: meta(root, "outside-plan"), PlanID: otherPlan}); err == nil {
			t.Fatal("allowed deleting unrelated plan")
		}
		if _, err := svc.DeleteReviewInsight(ctx, actor1, application.DeleteReviewInsightInput{Meta: meta(root, "outside-insight"), InsightID: otherInsight}); err == nil {
			t.Fatal("allowed deleting unrelated insight")
		}
		originalVersion := detail(member).Record.Version
		// 同一个操作号在成员上已经使用，不能与入口调研的请求冲突。
		editPlan := application.SaveCostPlanInput{Meta: meta(root, "plan-original"), PlanID: &plan, Input: domain.CostPlanInput{Name: "edited", SellPriceUSD: 30, IsActive: true}}
		for attempt := 0; attempt < 2; attempt++ {
			res, err := svc.SaveCostPlan(ctx, actor1, editPlan)
			if err != nil || res.Plan.ID != plan || res.Plan.Input.Name != "edited" {
				t.Fatalf("plan edit/retry: %v %+v", err, res)
			}
		}
		editInsight := application.SaveReviewInsightInput{Meta: meta(root, "edit-insight"), InsightID: &insight, Input: domain.ReviewInsightInput{Tag: "edited", InsightType: domain.InsightTypePainPoint}}
		for attempt := 0; attempt < 2; attempt++ {
			res, err := svc.SaveReviewInsight(ctx, actor1, editInsight)
			if err != nil || res.Insight.ID != insight || res.Insight.Tag != "edited" {
				t.Fatalf("insight edit/retry: %v %+v", err, res)
			}
		}
		if detail(member).Record.Version != originalVersion+2 {
			t.Fatal("owner version must change once per edit")
		}
		if _, err := svc.SetActiveCostPlan(ctx, actor1, application.SetActiveCostPlanInput{Meta: meta(root, "activate"), PlanID: extraPlan}); err != nil {
			t.Fatal(err)
		}
		if p := detail(root).CostPlans[0]; p.ID != extraPlan || !p.Input.IsActive {
			t.Fatal("member plan not active")
		}
		if _, err := svc.DeleteCostPlan(ctx, actor1, application.DeleteCostPlanInput{Meta: meta(root, "delete-plan"), PlanID: extraPlan}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.DeleteReviewInsight(ctx, actor1, application.DeleteReviewInsightInput{Meta: meta(root, "delete-insight"), InsightID: extraInsight}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.ManageResearch(ctx, actor1, application.ManageInput{Meta: meta(root, "split"), Action: "split"}); err != nil {
			t.Fatal(err)
		}
		if d := detail(root); len(d.CostPlans) != 0 || len(d.ReviewInsights) != 0 {
			t.Fatal("split left copies on root")
		}
		if len(detail(root).Competitors) != 1 || len(detail(member).Competitors) != 0 {
			t.Fatal("competitor ownership after split")
		}
		if h := detail(group.Record.ID); !h.Record.Archived || len(h.CostPlans) != 0 || len(h.ReviewInsights) != 0 {
			t.Fatal("composite must be archived")
		}
		if _, e := svc.SaveResearchGroup(ctx, actor1, meta(group.Record.ID, "stale-label"), application.LabelGroup{Name: "过期", Color: "#123456"}, false); e == nil {
			t.Fatal("archived round writable")
		}
		d := detail(member)
		if len(d.CostPlans) != 1 || d.CostPlans[0].ID != plan || !d.CostPlans[0].Input.IsActive || d.CostPlans[0].Input.Name != "edited" {
			t.Fatal("member plan lost after split")
		}
		if len(d.ReviewInsights) != 1 || d.ReviewInsights[0].ID != insight || d.ReviewInsights[0].Tag != "edited" {
			t.Fatal("member insight lost after split")
		}
		if _, err := svc.DeleteCostPlan(ctx, actor1, application.DeleteCostPlanInput{Meta: meta(root, "after-split-plan"), PlanID: plan}); err == nil {
			t.Fatal("access retained after split")
		}
		if _, err := svc.DeleteReviewInsight(ctx, actor1, application.DeleteReviewInsightInput{Meta: meta(root, "after-split-review"), InsightID: insight}); err == nil {
			t.Fatal("access retained after split")
		}
	})

	t.Run("group and withdraw", func(t *testing.T) {
		readRecord := func(id uint64) domain.ResearchAggregate {
			t.Helper()
			d, err := svc.GetResearch(ctx, actor1, application.GetResearchInput{Marketplace: "US", ResearchID: id, WindowMonths: 12})
			if err != nil {
				t.Fatal(err)
			}
			return d.Record
		}
		metaFor := func(r domain.ResearchAggregate, op string) application.MutationMetaInput {
			return application.MutationMetaInput{Marketplace: "US", ResearchID: r.ID, ExpectedVersion: r.Version, OperationID: op}
		}
		first, second := readRecord(rec1.ID), readRecord(zeroRec.ID)
		input := application.ManageInput{Meta: metaFor(first, "op-group-create"), Action: "merge", Name: "组测试", Status: domain.StatusInProgress, Members: []application.MemberVersion{{ID: second.ID, Version: second.Version}}}
		if _, err := svc.ManageResearch(ctx, actor2, input); err == nil {
			t.Fatal("cross workspace merge")
		}
		if _, err := svc.ManageResearch(ctx, actor1, input); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.ManageResearch(ctx, actor1, input); err != nil {
			t.Fatal("retry", err)
		}
		member := readRecord(second.ID)
		if member.Group == nil || len(member.Group.Members) != 2 {
			t.Fatal("missing persisted group")
		}
		if _, err := svc.SaveConclusion(ctx, actor1, application.SaveConclusionInput{Meta: metaFor(member, "op-group-save"), Status: domain.StatusApproved, NoteSummary: "共同结论"}); err != nil {
			t.Fatal(err)
		}
		primary := readRecord(first.ID)
		if primary.Group == nil || primary.NoteSummary != "共同结论" || primary.Status != domain.StatusApproved {
			t.Fatal("missing shared decision")
		}
		if _, err := svc.ManageResearch(ctx, actor1, application.ManageInput{Meta: metaFor(primary, "op-group-split"), Action: "split"}); err != nil {
			t.Fatal(err)
		}
		restored := readRecord(first.ID)
		if restored.Group != nil || restored.NoteSummary != first.NoteSummary || restored.Status != first.Status || readRecord(second.ID).Group != nil {
			t.Fatal("split did not restore original")
		}
		var before, after model.ProductEvaluation
		if err := gdb.Where("workspace_id=? AND asin=?", ws1.ID, first.TargetASIN).First(&before).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := svc.ManageResearch(ctx, actor1, application.ManageInput{Meta: metaFor(restored, "op-group-withdraw"), Action: "withdraw"}); err != nil {
			t.Fatal(err)
		}
		if err := gdb.First(&after, before.ID).Error; err != nil {
			t.Fatal(err)
		}
		if after.HasResearch || after.ResearchPublicID != nil || after.ManualStatus != before.ManualStatus || after.InScreening != before.InScreening || after.ProductID != before.ProductID || after.ResearchStatus == "rejected" {
			t.Fatal("withdrawal damaged screening or retained research")
		}
	})
	t.Run("切换分析商品不改变市场，方案保留创建时的商品", func(t *testing.T) {
		market, e := svc.EnsureResearch(ctx, actor1, "US", "B0SUBJ0001")
		if e != nil {
			t.Fatal(e)
		}
		view := func() *application.ResearchDetailDTO {
			v, e := svc.GetResearch(ctx, actor1, application.GetResearchInput{ResearchID: market.ID, Marketplace: "US", WindowMonths: 12})
			if e != nil {
				t.Fatal(e)
			}
			return v
		}
		meta := func(op string) application.MutationMetaInput {
			return application.MutationMetaInput{Marketplace: "US", ResearchID: market.ID, ExpectedVersion: view().Record.Version, OperationID: "analysis-" + op}
		}
		yes := true
		if _, e := svc.SetCompetitor(ctx, actor1, application.SetCompetitorInput{Meta: meta("add"), ASIN: "B0SUBJ0002", Role: domain.RoleDirect, Selected: &yes}); e != nil {
			t.Fatal(e)
		}
		for _, asin := range []string{"B0SUBJ0001", "B0SUBJ0002"} {
			for n, kw := range kwSearch.Items {
				if _, err := svc.AttachKeyword(ctx, actor1, application.AttachKeywordInput{Meta: meta(fmt.Sprintf("link-%s-%d", asin, n)), SubjectASIN: asin, KeywordID: kw.ID}); err != nil {
					t.Fatal(err)
				}
			}
		}
		if _, err := svc.ReorderKeywords(ctx, actor1, application.ReorderKeywordsInput{Meta: meta("move"), SubjectASIN: "B0SUBJ0002", KeywordIDs: []uint64{kwSearch.Items[1].ID, kw1ID}}); err != nil {
			t.Fatal(err)
		}
		for _, row := range view().SubjectKeywords {
			if (row.ASIN == "B0SUBJ0001" && row.KeywordIDs[0] != kw1ID) || (row.ASIN == "B0SUBJ0002" && row.KeywordIDs[0] == kw1ID) {
				t.Fatal("wrong product reordered")
			}
		}
		newPlan := application.SaveCostPlanInput{Meta: meta("create"), AnalysisASIN: "B0SUBJ0002", Input: domain.CostPlanInput{Name: "样本测算", SellPriceUSD: 19}}
		res, e := svc.SaveCostPlan(ctx, actor1, newPlan)
		if e != nil {
			t.Fatal(e)
		}
		if res.Plan.SnapshotASIN != "B0SUBJ0002" {
			t.Fatal("wrong creation snapshot")
		}
		if _, e = svc.SaveCostPlan(ctx, actor1, newPlan); e != nil {
			t.Fatal(e)
		}
		newPlan.Meta = meta("foreign")
		newPlan.AnalysisASIN = "B0SUBJ0003"
		if _, e = svc.SaveCostPlan(ctx, actor1, newPlan); e == nil {
			t.Fatal("accepted non-member")
		}
		newPlan.PlanID = &res.Plan.ID
		newPlan.AnalysisASIN = "B0SUBJ0001"
		newPlan.Meta = meta("edit")
		newPlan.Input.Name = "修改原方案"
		if _, e = svc.SaveCostPlan(ctx, actor1, newPlan); e != nil {
			t.Fatal(e)
		}
		got := view()
		if got.Record.TargetASIN != "B0SUBJ0001" || len(got.CostPlans) != 1 || got.CostPlans[0].SnapshotASIN != "B0SUBJ0002" || len(got.Competitors) != 1 || !got.Competitors[0].Selected {
			t.Fatal("changed market or historical plan")
		}
		var matches int64
		if e := gdb.Raw("SELECT COUNT(*) FROM profit_calculations f JOIN products p ON p.id=f.item_id AND p.asin=f.asin WHERE f.workspace_id=? AND f.cost_plan_public_id=? AND p.asin=?", actor1.WorkspaceID, res.Plan.ID, "B0SUBJ0002").Scan(&matches).Error; e != nil || matches != 1 {
			t.Fatal("inconsistent snapshot product")
		}
		if _, e = svc.ReorderKeywords(ctx, actor1, application.ReorderKeywordsInput{Meta: meta("foreign-keywords"), SubjectASIN: "B0SUBJ0003", KeywordIDs: []uint64{1}}); e == nil {
			t.Fatal("keyword scope")
		}
	})
	t.Run("初筛写入与调研预览共享版本", func(t *testing.T) {
		const asin = "B0REV00001"
		const month = "2026-08"
		csv := "asin,stat_month,currency,monthly_sales,avg_price,source_as_of,child_sales\n" + asin + "," + month + ",USD,800,12.99," + nowStr + ",60"
		importCSV(actor1, application.ImportKindProductMonthly, "seed.csv", csv)
		read := func() model.ProductMonthlyMetric {
			t.Helper()
			var m model.ProductMonthlyMetric
			if err := gdb.Where("workspace_id = ? AND marketplace = ? AND asin = ? AND stat_month = ?", ws1.ID, "US", asin, month).First(&m).Error; err != nil {
				t.Fatal(err)
			}
			return m
		}
		original := read()
		incoming := strings.Replace(csv, ",60", ",65", 1)
		table, err := sellerspriteacl.ParseImportTable("refresh.csv", []byte(incoming), "")
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(incoming))
		preview, err := svc.PreviewImport(ctx, actor1, application.PreviewImportInput{
			Marketplace: "US", Kind: application.ImportKindProductMonthly, FileName: "refresh.csv", FileSHA256: hex.EncodeToString(sum[:]), Table: table,
		})
		if err != nil {
			t.Fatal(err)
		}
		write := func(n int, bound bool) {
			t.Helper()
			taskID := uint64(999)
			err := store.MonthlyMetrics().BatchUpsert(ctx, ws1.ID, []model.ProductMonthlyMetric{{
				ItemID: original.ItemID, ASIN: asin, StatMonth: month, ChildSales: &n, ChildSalesIsLowerBound: bound, SourceTaskID: &taskID,
			}})
			if err != nil {
				t.Fatal(err)
			}
		}
		write(0, true)
		write(60, false)
		if m := read(); m.Revision != original.Revision || m.SellingPrice != 12.99 || string(m.FieldProvenance) != string(original.FieldProvenance) {
			t.Fatalf("无效写入改变了已有数据: %+v", m)
		}
		write(60, true)
		changed := read()
		if changed.Revision != original.Revision+1 || !changed.ChildSalesIsLowerBound {
			t.Fatalf("仅标记变化未更新版本: %+v", changed)
		}
		var prov map[string]struct {
			Source     string    `json:"source"`
			ImportedAt time.Time `json:"imported_at"`
			BatchID    uint64    `json:"batch_id"`
		}
		if err := json.Unmarshal(changed.FieldProvenance, &prov); err != nil {
			t.Fatal(err)
		}
		child := prov["child_sales"]
		if child.Source != "screening" || child.ImportedAt.IsZero() || child.BatchID != 999 || prov["monthly_sales"].Source == "screening" || prov["monthly_sales"].Source == "" {
			t.Fatalf("月度来源错误: %s", changed.FieldProvenance)
		}
		write(70, false)
		write(70, false)
		if m := read(); m.Revision != original.Revision+2 || m.ChildSalesIsLowerBound || m.MonthlySales != 800 {
			t.Fatalf("重复导入版本错误: %+v", m)
		}
		var stale *domain.Error
		if _, err := svc.CommitImport(ctx, actor1, "US", preview.BatchID, preview.PreviewToken); !errors.As(err, &stale) || stale.Reason != domain.ReasonPreviewStale {
			t.Fatalf("旧预览应拒绝写入: %v", err)
		}
		if m := read(); m.ChildSales == nil || *m.ChildSales != 70 {
			t.Fatalf("旧预览覆盖了新数据: %+v", m)
		}
	})
	t.Run("撤回调研后可重新加入且可切换主款到曾撤回商品", func(t *testing.T) {
		const asinA = "B0WDRW0001"
		const asinB = "B0WDRW0002"
		const compC = "B0WDRW0003"
		selTrue := true
		recA, err := svc.EnsureResearch(ctx, actor1, "US", asinA)
		if err != nil {
			t.Fatalf("first EnsureResearch(A): %v", err)
		}
		if _, err := svc.SetCompetitor(ctx, actor1, application.SetCompetitorInput{
			Meta: application.MutationMetaInput{Marketplace: "US", ResearchID: recA.ID, ExpectedVersion: recA.Version, OperationID: "op-wdrw-comp-a"},
			ASIN: compC, Role: domain.RoleDirect, Selected: &selTrue,
		}); err != nil {
			t.Fatalf("SetCompetitor(A, C): %v", err)
		}
		if _, err := svc.ManageResearch(ctx, actor1, application.ManageInput{
			Meta:   application.MutationMetaInput{Marketplace: "US", ResearchID: recA.ID, ExpectedVersion: recA.Version + 1, OperationID: "op-wdrw-a"},
			Action: "withdraw",
		}); err != nil {
			t.Fatalf("WithdrawResearch(A): %v", err)
		}
		// 撤回后再次加入同一 ASIN 不应撞 uk_eval_log_ws_mkt_eval_op
		recreatedA, err := svc.EnsureResearch(ctx, actor1, "US", asinA)
		if err != nil {
			t.Fatalf("re-EnsureResearch(A) after withdraw: %v", err)
		}
		if recreatedA.ID == 0 || recreatedA.TargetASIN != asinA {
			t.Fatalf("unexpected recreated research: %+v", recreatedA)
		}
		// 再次撤回 A，然后用 B 切换主款到曾撤回的 A（含重叠竞品 C）也不应撞日志或竞品唯一索引
		if _, err := svc.ManageResearch(ctx, actor1, application.ManageInput{
			Meta:   application.MutationMetaInput{Marketplace: "US", ResearchID: recreatedA.ID, ExpectedVersion: recreatedA.Version, OperationID: "op-wdrw-a-2"},
			Action: "withdraw",
		}); err != nil {
			t.Fatalf("second WithdrawResearch(A): %v", err)
		}
		recB, err := svc.EnsureResearch(ctx, actor1, "US", asinB)
		if err != nil {
			t.Fatalf("EnsureResearch(B): %v", err)
		}
		if _, err := svc.SetCompetitor(ctx, actor1, application.SetCompetitorInput{
			Meta: application.MutationMetaInput{Marketplace: "US", ResearchID: recB.ID, ExpectedVersion: recB.Version, OperationID: "op-wdrw-comp-b1"},
			ASIN: asinA, Role: domain.RoleDirect, Selected: &selTrue,
		}); err != nil {
			t.Fatalf("SetCompetitor(B, A): %v", err)
		}
		if _, err := svc.SetCompetitor(ctx, actor1, application.SetCompetitorInput{
			Meta: application.MutationMetaInput{Marketplace: "US", ResearchID: recB.ID, ExpectedVersion: recB.Version + 1, OperationID: "op-wdrw-comp-b2"},
			ASIN: compC, Role: domain.RoleDirect, Selected: &selTrue,
		}); err != nil {
			t.Fatalf("SetCompetitor(B, C): %v", err)
		}
		if _, err := svc.SwitchPrimarySubject(ctx, actor1, application.SwitchPrimarySubjectInput{
			Meta:       application.MutationMetaInput{Marketplace: "US", ResearchID: recB.ID, ExpectedVersion: recB.Version + 2, OperationID: "op-wdrw-switch-ba"},
			TargetASIN: asinA,
		}); err != nil {
			t.Fatalf("SwitchPrimarySubject(B -> withdrawn A): %v", err)
		}
	})
	t.Run("v32_linked_rejection_screening_derivation_and_weight_expose", func(t *testing.T) {
		const mainASIN = "B0V32MAIN1"
		const compASIN = "B0V32COMP1"
		now := time.Now().UTC()
		for _, p := range []model.Product{
			{
				WorkspaceID: ws1.ID, Marketplace: "US", ASIN: mainASIN, InScreening: true,
				TitleZh: "主款测试", Currency: "USD", NetWeightGrams: 500, GrossWeightGrams: 320,
				CreatedAt: now, UpdatedAt: now,
			},
			{
				WorkspaceID: ws1.ID, Marketplace: "US", ASIN: compASIN, InScreening: true,
				TitleZh: "竞品测试", Currency: "USD", NetWeightGrams: 0, GrossWeightGrams: 0,
				CreatedAt: now, UpdatedAt: now,
			},
		} {
			if err := gdb.Create(&p).Error; err != nil {
				t.Fatalf("create screening product %s: %v", p.ASIN, err)
			}
			eval := model.ProductEvaluation{
				WorkspaceID: ws1.ID, Marketplace: "US", ProductID: p.ID, ASIN: p.ASIN,
				InScreening: true, ManualStatus: "kept", ResearchStatus: "pending",
				CreatedAt: now, UpdatedAt: now,
			}
			if err := gdb.Create(&eval).Error; err != nil {
				t.Fatalf("create screening eval %s: %v", p.ASIN, err)
			}
		}

		// 1. 校验净重/毛重透出：毛重小于净重禁止交换，零值返回 nil
		mainRec, err := svc.EnsureResearch(ctx, actor1, "US", mainASIN)
		if err != nil {
			t.Fatalf("EnsureResearch(main): %v", err)
		}
		mainDetail, err := svc.GetResearch(ctx, actor1, application.GetResearchInput{Marketplace: "US", ResearchID: mainRec.ID, WindowMonths: 12})
		if err != nil {
			t.Fatalf("GetResearch(main): %v", err)
		}
		if mainDetail.Product.NetWeightGrams == nil || *mainDetail.Product.NetWeightGrams != 500 ||
			mainDetail.Product.GrossWeightGrams == nil || *mainDetail.Product.GrossWeightGrams != 320 {
			t.Fatalf("expected weights 500/320 without swap, got net=%v gross=%v", mainDetail.Product.NetWeightGrams, mainDetail.Product.GrossWeightGrams)
		}

		// 2. 联动放弃未独立调研的竞品，不修改人工初筛结论，商品库派生筛选正确
		selTrue := true
		if _, err := svc.SetCompetitor(ctx, actor1, application.SetCompetitorInput{
			Meta: application.MutationMetaInput{Marketplace: "US", ResearchID: mainRec.ID, ExpectedVersion: mainRec.Version, OperationID: "op-v32-add-comp"},
			ASIN: compASIN, Role: domain.RoleDirect, Selected: &selTrue,
		}); err != nil {
			t.Fatalf("SetCompetitor(comp): %v", err)
		}
		if _, err := svc.SaveConclusion(ctx, actor1, application.SaveConclusionInput{
			Meta:                  application.MutationMetaInput{Marketplace: "US", ResearchID: mainRec.ID, ExpectedVersion: mainRec.Version + 1, OperationID: "op-v32-reject"},
			Status:                domain.StatusRejected,
			NoteSummary:           "同质化严重联动放弃",
			RejectCompetitorASINs: []string{compASIN},
		}); err != nil {
			t.Fatalf("SaveConclusion(rejected): %v", err)
		}
		var rejectedItems []model.ScreeningItem
		if err := gdb.Scopes(gormrepo.ScreeningJoined(ws1.ID), gormrepo.WithResearchStatus("rejected")).
			Where("products.asin = ?", compASIN).Find(&rejectedItems).Error; err != nil {
			t.Fatalf("query screening rejected: %v", err)
		}
		// 市场模型 A3：只要商品在任意有效市场样本池中即视为 HasResearch=true，按市场状态聚合
		if len(rejectedItems) != 1 || !rejectedItems[0].HasResearch || rejectedItems[0].ResearchStatus != "rejected" ||
			rejectedItems[0].ManualStatus != "kept" {
			t.Fatalf("unexpected market-sample screening item: %+v", rejectedItems)
		}
		var noneCount int64
		if err := gdb.Scopes(gormrepo.ScreeningJoinedFrom(ws1.ID), gormrepo.WithResearchStatus("none")).
			Where("products.asin = ?", compASIN).Count(&noneCount).Error; err != nil {
			t.Fatalf("count screening none: %v", err)
		}
		if noneCount != 0 {
			t.Fatalf("product in rejected market must be excluded from none filter, got count=%d", noneCount)
		}

		// 2b. A1 + A3：允许用同一代表商品新建第二个市场（命名+重命名），多市场按 已通过 > 调研中 > 已放弃 聚合
		secondMarket, err := svc.EnsureResearchWithOptions(ctx, actor1, "US", mainASIN, "面部刷细分市场", true)
		if err != nil {
			t.Fatalf("EnsureResearchWithOptions(createNew same ASIN): %v", err)
		}
		if secondMarket.ID == mainRec.ID || secondMarket.Name != "面部刷细分市场" {
			t.Fatalf("expected distinct second market with name, got id=%d name=%q", secondMarket.ID, secondMarket.Name)
		}
		if _, err := svc.ManageResearch(ctx, actor1, application.ManageInput{
			Meta:   application.MutationMetaInput{Marketplace: "US", ResearchID: secondMarket.ID, ExpectedVersion: secondMarket.Version, OperationID: "op-v32-rename"},
			Action: "rename",
			Name:   "淋巴面部刷市场",
		}); err != nil {
			t.Fatalf("ManageResearch(rename): %v", err)
		}
		if _, err := svc.SetCompetitor(ctx, actor1, application.SetCompetitorInput{
			Meta: application.MutationMetaInput{Marketplace: "US", ResearchID: secondMarket.ID, ExpectedVersion: secondMarket.Version + 1, OperationID: "op-v32-add-comp-m2"},
			ASIN: compASIN, Role: domain.RoleDirect, Selected: &selTrue,
		}); err != nil {
			t.Fatalf("SetCompetitor(secondMarket, comp): %v", err)
		}
		if _, err := svc.SaveConclusion(ctx, actor1, application.SaveConclusionInput{
			Meta:        application.MutationMetaInput{Marketplace: "US", ResearchID: secondMarket.ID, ExpectedVersion: secondMarket.Version + 2, OperationID: "op-v32-approve-m2"},
			Status:      domain.StatusApproved,
			NoteSummary: "高增长细分市场通过",
		}); err != nil {
			t.Fatalf("SaveConclusion(approved): %v", err)
		}
		var approvedItems []model.ScreeningItem
		if err := gdb.Scopes(gormrepo.ScreeningJoined(ws1.ID), gormrepo.WithResearchStatus("approved")).
			Where("products.asin = ?", compASIN).Find(&approvedItems).Error; err != nil {
			t.Fatalf("query screening approved: %v", err)
		}
		if len(approvedItems) != 1 || !approvedItems[0].HasResearch || approvedItems[0].ResearchStatus != "approved" {
			t.Fatalf("expected approved priority over rejected across markets, got %+v", approvedItems)
		}

		// 3. 归档两个市场后，compASIN 凭 linked_rejected_at 仍保持 HasResearch=false + rejected；新建市场沿用说明并消费，撤回不复活
		if _, err := svc.ManageResearch(ctx, actor1, application.ManageInput{
			Meta:   application.MutationMetaInput{Marketplace: "US", ResearchID: mainRec.ID, ExpectedVersion: mainRec.Version + 2, OperationID: "op-v32-withdraw-m1"},
			Action: "withdraw",
		}); err != nil {
			t.Fatalf("WithdrawResearch(mainRec): %v", err)
		}
		if _, err := svc.ManageResearch(ctx, actor1, application.ManageInput{
			Meta:   application.MutationMetaInput{Marketplace: "US", ResearchID: secondMarket.ID, ExpectedVersion: secondMarket.Version + 3, OperationID: "op-v32-withdraw-m2"},
			Action: "withdraw",
		}); err != nil {
			t.Fatalf("WithdrawResearch(secondMarket): %v", err)
		}
		const wantLinkedNote = "随主品 " + mainASIN + " 调研放弃：同质化严重联动放弃"
		var linkedOnly []model.ScreeningItem
		if err := gdb.Scopes(gormrepo.ScreeningJoined(ws1.ID), gormrepo.WithResearchStatus("rejected")).
			Where("products.asin = ?", compASIN).Find(&linkedOnly).Error; err != nil {
			t.Fatalf("query screening linked-rejected: %v", err)
		}
		if len(linkedOnly) != 1 || linkedOnly[0].HasResearch || linkedOnly[0].ResearchStatus != "rejected" || linkedOnly[0].ResearchNote != wantLinkedNote {
			t.Fatalf("expected linked-rejected fallback after archiving markets, got %+v", linkedOnly)
		}
		compRec, err := svc.EnsureResearch(ctx, actor1, "US", compASIN)
		if err != nil {
			t.Fatalf("EnsureResearch(comp): %v", err)
		}
		if compRec.NoteSummary != wantLinkedNote {
			t.Fatalf("expected inherited linked rejection note %q, got %q", wantLinkedNote, compRec.NoteSummary)
		}
		compDetail, err := svc.GetResearch(ctx, actor1, application.GetResearchInput{Marketplace: "US", ResearchID: compRec.ID, WindowMonths: 12})
		if err != nil {
			t.Fatalf("GetResearch(comp): %v", err)
		}
		if compDetail.Product.NetWeightGrams != nil || compDetail.Product.GrossWeightGrams != nil {
			t.Fatalf("expected nil weights for zero-weight product, got net=%v gross=%v", compDetail.Product.NetWeightGrams, compDetail.Product.GrossWeightGrams)
		}
		if _, err := svc.ManageResearch(ctx, actor1, application.ManageInput{
			Meta:   application.MutationMetaInput{Marketplace: "US", ResearchID: compRec.ID, ExpectedVersion: compRec.Version, OperationID: "op-v32-withdraw-comp"},
			Action: "withdraw",
		}); err != nil {
			t.Fatalf("WithdrawResearch(comp): %v", err)
		}
		var afterWithdraw []model.ScreeningItem
		if err := gdb.Scopes(gormrepo.ScreeningJoined(ws1.ID), gormrepo.WithResearchStatus("none")).
			Where("products.asin = ?", compASIN).Find(&afterWithdraw).Error; err != nil {
			t.Fatalf("query screening none after withdraw: %v", err)
		}
		if len(afterWithdraw) != 1 || afterWithdraw[0].HasResearch || afterWithdraw[0].ResearchStatus != "pending" {
			t.Fatalf("consumed linked rejection must not resurrect after withdraw: %+v", afterWithdraw)
		}
	})
}
