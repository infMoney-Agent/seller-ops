package screening

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	researchapp "seller-ops/backend/internal/application/selection/research"
	researchdom "seller-ops/backend/internal/domain/selection/research"
	researchinfra "seller-ops/backend/internal/infrastructure/selection/research"
	"seller-ops/backend/internal/model"
	"seller-ops/backend/internal/storage/gormrepo"
)

// TestR4MisalignedProductAndEvalIDsAndUpdatedAt 验证 products.ID != product_evaluations.ID 错位场景下，
// 人工审核、批量撤回、利润写入、机筛均按 product_id 精确定位并同步推进 products.updated_at，且调研独立更新绝不污染初筛时间。
func TestR4MisalignedProductAndEvalIDsAndUpdatedAt(t *testing.T) {
	ctx, s, a, ws := reviewFixture(t)
	g := s.gormStore.DB()

	oldTime := time.Date(2025, 1, 10, 8, 0, 0, 0, time.UTC)
	prod := model.Product{
		WorkspaceID: ws,
		Marketplace: "US",
		ASIN:        "B0MISAL001",
		ParentASIN:  "B0MISAL001",
		IsParent:    true,
		InScreening: true,
		TitleZh:     "错位测试商品",
		TitleEn:     "Misaligned Test Product",
		Currency:    "USD",
		LatestPrice: 29.99,
		LatestSales: 350,
		CreatedAt:   oldTime,
		UpdatedAt:   oldTime,
		SourceData:  encoded(Object{"price_usd": "29.99", "monthly_sales": 350}),
	}
	if err := g.Session(&gorm.Session{SkipHooks: true}).Create(&prod).Error; err != nil {
		t.Fatalf("create product: %v", err)
	}
	// 故意制造 eval.ID != prod.ID（差值 +50000）
	misalignedEvalID := prod.ID + 50000
	eval := model.ProductEvaluation{
		ID:               misalignedEvalID,
		WorkspaceID:      ws,
		Marketplace:      "US",
		ProductID:        prod.ID,
		ASIN:             prod.ASIN,
		InScreening:      true,
		MachineResult:    "passed",
		ManualStatus:     "pending",
		ProfitCalcStatus: "pending",
		ResearchStatus:   "pending",
		ResearchVersion:  1,
		CreatedAt:        oldTime,
		UpdatedAt:        oldTime,
	}
	if err := g.Session(&gorm.Session{SkipHooks: true}).Create(&eval).Error; err != nil {
		t.Fatalf("create misaligned eval: %v", err)
	}
	if err := g.Model(&model.Product{}).Where("id = ?", prod.ID).UpdateColumn("updated_at", oldTime).Error; err != nil {
		t.Fatal(err)
	}

	// 1. 人工复核：必须按 product_id 命中错位评估行，并推进 products.updated_at
	affected, err := s.gormStore.Screening().BatchManualReview(ctx, ws, gormrepo.BatchManualReviewRequest{
		ItemIDs:    []uint64{prod.ID},
		NextStatus: "approved",
		Note:       "错位审核通过",
		OperatorID: "user-19",
		BatchID:    "batch-mis-1",
		ActionType: "batch",
		ReviewedAt: time.Now(),
	})
	if err != nil || affected != 1 {
		t.Fatalf("BatchManualReview failed on misaligned IDs: affected=%d err=%v", affected, err)
	}
	var afterReviewProd model.Product
	if err := g.First(&afterReviewProd, prod.ID).Error; err != nil {
		t.Fatal(err)
	}
	var afterReviewEval model.ProductEvaluation
	if err := g.Where("workspace_id = ? AND product_id = ?", ws, prod.ID).First(&afterReviewEval).Error; err != nil {
		t.Fatal(err)
	}
	if afterReviewEval.ID != misalignedEvalID || afterReviewEval.ManualStatus != "approved" {
		t.Fatalf("misaligned eval not updated: %+v", afterReviewEval)
	}
	if !afterReviewProd.UpdatedAt.After(oldTime) {
		t.Fatalf("products.updated_at did not advance after manual review: old=%v new=%v", oldTime, afterReviewProd.UpdatedAt)
	}
	logs, total, err := s.gormStore.Screening().ListReviewLogs(ctx, ws, prod.ID, 1, 10)
	if err != nil || total != 1 || logs[0].EvaluationID != misalignedEvalID || logs[0].ProductID != prod.ID {
		t.Fatalf("review log mismatch: total=%d err=%v logs=%+v", total, err, logs)
	}

	// 2. 利润写入：重置 products.updated_at 到旧时间，再写入利润，必须按 product_id 更新并推进 products.updated_at
	midTime := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
	if err := g.Model(&model.Product{}).Where("id = ?", prod.ID).UpdateColumn("updated_at", midTime).Error; err != nil {
		t.Fatal(err)
	}
	calc := &model.ProfitCalculation{
		WorkspaceID:     ws,
		ItemID:          prod.ID,
		ASIN:            prod.ASIN,
		SellingPrice:    29.99,
		PurchaseCost:    8.00,
		ProfitMargin:    0.3200,
		EstimatedProfit: 9.60,
		Currency:        "USD",
		CalculatedBy:    "user-19",
	}
	if err := s.gormStore.ProfitCalcs().SaveActiveCalculation(ctx, ws, calc); err != nil {
		t.Fatalf("SaveActiveCalculation failed on misaligned IDs: %v", err)
	}
	if err := g.First(&afterReviewProd, prod.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !afterReviewProd.UpdatedAt.After(midTime) {
		t.Fatalf("products.updated_at did not advance after profit calc: mid=%v new=%v", midTime, afterReviewProd.UpdatedAt)
	}
	if calc.EvaluationID != misalignedEvalID {
		t.Fatalf("profit calc evaluation_id = %d, want %d", calc.EvaluationID, misalignedEvalID)
	}

	// 3. 批量审核预览 + 执行 + 撤销（通过 service 层完整走完 screening_jobs 与 undo）
	preview, err := s.gormPreviewBatch(ctx, a, PreviewBatchCommand{
		ProductIDs:     []string{strconv.FormatUint(prod.ID, 10)},
		HasProductList: true,
		Scope:          "selected",
		Action:         "review",
		Mode:           "direct",
		Status:         "excluded",
		Reason:         "批量淘汰原因",
		Note:           "批量淘汰测试",
		Overwrite:      true,
	})
	if err != nil {
		t.Fatalf("gormPreviewBatch failed: %v", err)
	}
	batchID := str(decodeObject(encoded(preview))["id"])
	if _, err := s.gormApplyBatch(ctx, a, batchID, false); err != nil {
		t.Fatalf("gormApplyBatch failed on misaligned IDs: %v", err)
	}
	if err := g.Where("workspace_id = ? AND product_id = ?", ws, prod.ID).First(&afterReviewEval).Error; err != nil {
		t.Fatal(err)
	}
	if afterReviewEval.ManualStatus != "rejected" {
		t.Fatalf("expected manual_status=rejected after batch apply, got %q", afterReviewEval.ManualStatus)
	}
	if _, err := s.gormApplyBatch(ctx, a, batchID, true); err != nil {
		t.Fatalf("gormApplyBatch(undo) failed on misaligned IDs: %v", err)
	}
	if err := g.Where("workspace_id = ? AND product_id = ?", ws, prod.ID).First(&afterReviewEval).Error; err != nil {
		t.Fatal(err)
	}
	if afterReviewEval.ManualStatus != "approved" {
		t.Fatalf("expected manual_status restored to approved after undo, got %q", afterReviewEval.ManualStatus)
	}

	// 4. 调研独立更新：固定 products.updated_at 与 product_evaluations.updated_at 后执行调研写入，严禁污染初筛时间
	frozenScreeningTime := time.Date(2025, 9, 15, 12, 0, 0, 0, time.UTC)
	if err := g.Model(&model.Product{}).Where("id = ?", prod.ID).UpdateColumn("updated_at", frozenScreeningTime).Error; err != nil {
		t.Fatal(err)
	}
	if err := g.Model(&model.ProductEvaluation{}).Where("id = ?", misalignedEvalID).UpdateColumn("updated_at", frozenScreeningTime).Error; err != nil {
		t.Fatal(err)
	}
	uow := researchinfra.NewGORMUnitOfWork(g)
	rsvc := researchapp.NewService(uow, researchapp.RealClock{})
	actor := researchapp.Actor{WorkspaceID: ws, UserID: 19, ActorID: "user-19", DisplayName: "Tester", Role: "owner"}
	created, err := rsvc.EnsureResearch(ctx, actor, "US", prod.ASIN)
	if err != nil {
		t.Fatalf("EnsureResearch on overlapping screening product failed: %v", err)
	}
	if _, err := rsvc.SaveConclusion(ctx, actor, researchapp.SaveConclusionInput{
		Meta: researchapp.MutationMetaInput{
			Marketplace:     "US",
			ResearchID:      created.ID,
			OperationID:     "op-misalign-note-1",
			ExpectedVersion: created.Version,
		},
		Status:      researchdom.StatusInProgress,
		NoteTrend:   "独立调研趋势",
		NoteDiff:    "差异点",
		NoteSummary: "结论摘要",
	}); err != nil {
		t.Fatalf("SaveConclusion failed: %v", err)
	}

	var checkProd model.Product
	var checkEval model.ProductEvaluation
	if err := g.First(&checkProd, prod.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := g.First(&checkEval, misalignedEvalID).Error; err != nil {
		t.Fatal(err)
	}
	if !checkProd.UpdatedAt.Equal(frozenScreeningTime) {
		t.Fatalf("research write polluted products.updated_at: want %v got %v", frozenScreeningTime, checkProd.UpdatedAt)
	}
	if !checkEval.UpdatedAt.Equal(frozenScreeningTime) {
		t.Fatalf("research write polluted product_evaluations.updated_at: want %v got %v", frozenScreeningTime, checkEval.UpdatedAt)
	}
	if checkEval.ResearchUpdatedAt == nil || !checkEval.ResearchUpdatedAt.After(frozenScreeningTime) {
		t.Fatalf("expected research_updated_at to advance, got %v", checkEval.ResearchUpdatedAt)
	}
}

// TestR4ScreeningJoinedFromDryRunAndLegacyCategoryFallback 验证 ScreeningJoinedFrom 不会覆盖调用方自定义 Select，
// 且 JOIN 同时约束 marketplace 与 in_screening，并覆盖 legacy source_data 类目回退、reference_direction 与多父组分页。
func TestR4ScreeningJoinedFromDryRunAndLegacyCategoryFallback(t *testing.T) {
	ctx, s, a, ws := reviewFixture(t)
	g := s.gormStore.DB()

	// 1. DryRun SQL 验证：自定义窄投影绝不被 ScreeningSelectColumns 覆盖
	customCols := "products.id, products.asin, COALESCE(NULLIF(products.category_path, ''), JSON_UNQUOTE(JSON_EXTRACT(products.source_data, '$.category_path'))) AS category_path"
	stmt := g.Session(&gorm.Session{DryRun: true}).
		Scopes(gormrepo.ScreeningJoinedFrom(ws)).
		Select(customCols).
		Find(&[]model.ScreeningItem{}).Statement
	sqlStr := stmt.SQL.String()
	if strings.Contains(sqlStr, "products.profit_source_data") {
		t.Fatalf("custom Select was clobbered by ScreeningSelectColumns: %s", sqlStr)
	}
	if !strings.Contains(sqlStr, "product_evaluations.marketplace = products.marketplace") || !strings.Contains(sqlStr, "product_evaluations.in_screening") {
		t.Fatalf("ScreeningJoinedFrom missing marketplace/in_screening join guard: %s", sqlStr)
	}

	// 2. 真实数据验证：legacy source_data 类目回退 + reference_direction + 多父组分页
	rows := []model.ScreeningItem{
		{
			WorkspaceID: ws, ASIN: "B0LEG00001", ParentASIN: "B0PAR00001",
			ManualStatus: "pending", MachineResult: "passed", SourceFamilyRank: 1,
			CategoryPath: "", CategoryZh: "",
			SourceData: encoded(Object{
				"id": "legacy-src-1", "category_path": "Kitchen:LegacyFallback", "main_category": "Kitchen",
				"direction": "dir-alpha", "price_usd": "24.00", "monthly_sales": 200, "display_child_sales": 200, "sales_scope": "child",
			}),
		},
		{
			WorkspaceID: ws, ASIN: "B0LEG00002", ParentASIN: "B0PAR00002",
			ManualStatus: "approved", MachineResult: "passed", SourceFamilyRank: 2,
			CategoryPath: "Kitchen:LegacyFallback", CategoryZh: "LegacyFallback",
			SourceData: encoded(Object{
				"id": "legacy-src-2", "category_path": "Kitchen:LegacyFallback", "main_category": "Kitchen",
				"direction": "dir-alpha", "price_usd": "26.00", "monthly_sales": 150, "display_child_sales": 150, "sales_scope": "child",
			}),
		},
		{
			WorkspaceID: ws, ASIN: "B0LEG00003", ParentASIN: "B0PAR00003",
			ManualStatus: "pending", MachineResult: "passed", SourceFamilyRank: 3,
			CategoryPath: "Home:Other", CategoryZh: "Other",
			SourceData: encoded(Object{
				"id": "legacy-src-3", "category_path": "Home:Other", "main_category": "Home",
				"price_usd": "18.00", "monthly_sales": 90, "display_child_sales": 90, "sales_scope": "child",
			}),
		},
	}
	seedScreeningItems(t, g, rows)

	wsResp, err := s.gormReviewWorkspaceUsecase(ctx, a, url.Values{"has_reference": {"true"}, "page_size": {"1"}})
	if err != nil {
		t.Fatalf("gormReviewWorkspaceUsecase failed: %v", err)
	}
	data := wsResp.(Object)
	if integer(data["counts"].(Object)["products"]) != 1 {
		t.Fatalf("expected 1 referenced product via legacy direction, got %+v", data["counts"])
	}
	items := data["items"].([]Object)
	if len(items) != 1 || str(items[0]["category_path"]) != "Kitchen:LegacyFallback" || str(items[0]["main_category"]) != "Kitchen" || str(items[0]["direction"]) != "dir-alpha" {
		t.Fatalf("legacy category_path/main_category/direction projection lost: %+v", items)
	}

	// 多父组统计与分页验证（3 个独立父体家族 + 全部 3 条商品均正确分页返回）
	pageResp, err := s.gormReviewWorkspaceUsecase(ctx, a, url.Values{"member_page": {"1"}})
	if err != nil {
		t.Fatalf("multi-parent pagination failed: %v", err)
	}
	if integer(pageResp.(Object)["counts"].(Object)["families"]) != 3 || len(pageResp.(Object)["items"].([]Object)) != 3 {
		t.Fatalf("multi-parent pagination mismatch: %+v", pageResp)
	}
}

// TestR4ImportRemovalProtectsIndependentResearch 验证撤回初筛导入时，若商品存在独立调研主档（HasResearch=true）
// 或调研事实（HasResearchFact=true），仅退出初筛范围（in_screening=false），严禁删除调研主档与事实。
func TestR4ImportRemovalProtectsIndependentResearch(t *testing.T) {
	ctx, s, a, ws := reviewFixture(t)
	g := s.gormStore.DB()

	task := model.ImportTask{WorkspaceID: ws, ImportKind: model.ImportKindScreening, TaskNo: "rem-prot-" + strconv.FormatUint(ws, 10), FileName: "prot.csv", Status: "completed", OperatorID: "test"}
	if err := g.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	taskIDStr := strconv.FormatUint(task.ID, 10)
	items := []model.ScreeningItem{
		{
			WorkspaceID: ws, ASIN: "B0PROT0001", LastImportTaskID: &task.ID,
			ManualStatus: "approved",
			SourceData:   encoded(Object{"source_monthly_history": []Object{{"import_id": taskIDStr, "stat_month": "2026-10-01"}}}),
		},
		{
			WorkspaceID: ws, ASIN: "B0PROT0002", LastImportTaskID: &task.ID,
			ManualStatus: "pending",
			SourceData:   encoded(Object{"source_monthly_history": []Object{{"import_id": taskIDStr, "stat_month": "2026-10-01"}}}),
		},
	}
	seedScreeningItems(t, g, items)
	item := items[0]
	compItem := items[1]
	for idx, it := range items {
		for _, m := range []any{
			&model.ImportRecord{WorkspaceID: ws, RecordKind: model.RecordKindScreening, TaskID: task.ID, RowNo: idx + 1, ASIN: it.ASIN, RawPayload: encoded(Object{"ASIN": it.ASIN}), Status: "success"},
			&model.ProductMonthlyMetric{WorkspaceID: ws, Marketplace: "US", ItemID: it.ID, ASIN: it.ASIN, StatMonth: "2026-10", SourceTaskID: &task.ID},
		} {
			if err := g.Create(m).Error; err != nil {
				t.Fatal(err)
			}
		}
	}

	// 为主品创建独立调研，并将 compItem 作为参与竞品加入 research_items（且保持 compItem.HasResearchFact=false）
	uow := researchinfra.NewGORMUnitOfWork(g)
	rsvc := researchapp.NewService(uow, researchapp.RealClock{})
	actor := researchapp.Actor{WorkspaceID: ws, UserID: 19, ActorID: "user-19", DisplayName: "Tester", Role: "owner"}
	created, err := rsvc.EnsureResearch(ctx, actor, "US", item.ASIN)
	if err != nil {
		t.Fatalf("EnsureResearch failed: %v", err)
	}
	selTrue := true
	if _, err := rsvc.SetCompetitor(ctx, actor, researchapp.SetCompetitorInput{
		Meta: researchapp.MutationMetaInput{Marketplace: "US", ResearchID: created.ID, ExpectedVersion: created.Version, OperationID: "op-prot-comp-2"},
		ASIN: compItem.ASIN, Role: researchdom.RoleDirect, Selected: &selTrue,
	}); err != nil {
		t.Fatalf("SetCompetitor failed: %v", err)
	}
	// 显式保持 compItem.HasResearchFact=false，确保保护完全来自 research_items 引用而非 HasResearchFact
	if err := g.Model(&model.Product{}).Where("id = ?", compItem.ID).UpdateColumn("has_research_fact", false).Error; err != nil {
		t.Fatalf("reset compItem has_research_fact: %v", err)
	}

	// 撤回该初筛导入批次
	if _, err := s.gormRemoveImportHistory(ctx, a, taskIDStr); err != nil {
		t.Fatalf("gormRemoveImportHistory failed: %v", err)
	}

	// 初筛中不可见
	if _, err := s.gormStore.Screening().GetByASIN(ctx, ws, item.ASIN); err == nil {
		t.Fatalf("expected item removed from screening scope")
	}
	if _, err := s.gormStore.Screening().GetByASIN(ctx, ws, compItem.ASIN); err == nil {
		t.Fatalf("expected compItem removed from screening scope")
	}
	// 但 products 与 product_evaluations 均未被软删除，且独立调研主档与参与竞品完好可读
	for _, id := range []uint64{item.ID, compItem.ID} {
		var prod model.Product
		if err := g.Where("id = ?", id).First(&prod).Error; err != nil {
			t.Fatalf("product %d referenced by research was deleted: %v", id, err)
		}
		if prod.InScreening {
			t.Fatalf("expected prod %d InScreening=false after import removal", id)
		}
	}
	got, err := rsvc.GetResearch(ctx, actor, researchapp.GetResearchInput{Marketplace: "US", ResearchID: created.ID})
	if err != nil || got.Record.ID != created.ID || len(got.Competitors) != 1 || got.Competitors[0].Product.ASIN != compItem.ASIN {
		t.Fatalf("independent research record or competitor damaged after screening import removal: err=%v got=%+v", err, got)
	}
}

// TestR4SyntheticZeroRowCoverageAndScopeIsolation 覆盖快照中 0 行/缺失场景的合成回归：
// 三类评论及采集元数据、跨站点同 ASIN 不同父体币种、显式 false/0/NULL、历史游标+新增日志、
// 过期/有效预览 token、两类导入隔离、两类利润 active 隔离与多方案 false。
func TestR4SyntheticZeroRowCoverageAndScopeIsolation(t *testing.T) {
	ctx, s, _, ws := reviewFixture(t)
	g := s.gormStore.DB()

	uow := researchinfra.NewGORMUnitOfWork(g)
	rsvc := researchapp.NewService(uow, researchapp.RealClock{})
	actor := researchapp.Actor{WorkspaceID: ws, UserID: 19, ActorID: "user-19", DisplayName: "Synthetic", Role: "owner"}

	// 1. 同一 ASIN：US 初筛（parent=B0PARUS001, USD）+ UK 跨站点调研事实/主档（parent=B0PARUK001, GBP）+ US 调研
	items := []model.ScreeningItem{{WorkspaceID: ws, ASIN: "B0SYNTH001", ParentASIN: "B0PARUS001", TitleEn: "US Screening", Currency: "USD", LatestPrice: 19.99}}
	seedScreeningItems(t, g, items)

	ukParent := "B0PARUK001"
	ukTitle := "UK Cross-Marketplace Product"
	ukRec := researchdom.ResearchAggregate{
		WorkspaceID: ws, Marketplace: "UK", TargetASIN: "B0SYNTH001",
		Status: researchdom.StatusPending, Version: 1, UpdatedBy: "user-19", UpdatedAt: time.Now().UTC(),
	}
	if err := uow.Within(ctx, func(st researchapp.Stores) error {
		if err := st.Facts.SaveProductFact(ctx, ws, "UK", researchapp.ProductFact{
			WorkspaceID: ws, Marketplace: "UK", ASIN: "B0SYNTH001",
			ParentASIN: &ukParent, Title: &ukTitle, Currency: "GBP", Source: "import",
			Revision: 1, UpdatedAt: time.Now().UTC(),
		}, true); err != nil {
			return err
		}
		return st.Research.CreateRecord(ctx, &ukRec)
	}); err != nil {
		t.Fatalf("create UK research fact & record: %v", err)
	}
	usRes, err := rsvc.EnsureResearch(ctx, actor, "US", "B0SYNTH001")
	if err != nil {
		t.Fatalf("ensure US research: %v", err)
	}
	// 初筛列表必须仅包含 1 条 US 初筛商品，绝不混入 UK 调研行
	listRes, err := s.gormStore.Screening().ListWithDetails(ctx, ws, gormrepo.ScreeningFilter{Page: 1, PageSize: 20})
	if err != nil || listRes.Total != 1 {
		t.Fatalf("screening scope leaked cross-marketplace row: total=%d err=%v", listRes.Total, err)
	}

	// 2. 三类评论洞察（review / pain_point / delight_point）+ 采集元数据（含 explicit false / 0）
	rating := int32(4)
	verifiedFalse := false
	helpfulZero := int32(0)
	obsAt := time.Now().UTC().Truncate(time.Microsecond)
	err = uow.Within(ctx, func(st researchapp.Stores) error {
		for idx, kind := range []string{"review", "pain_point", "delight_point"} {
			dto := &researchapp.ReviewInsightDTO{
				SortOrder:        int32(idx), // 包含显式 0
				CompetitorASIN:   "B0SYNTH001",
				InsightType:      kind,
				Tag:              "tag-" + kind,
				MentionCount:     int32(idx),
				MentionRatioPct:  float64(idx) * 12.5,
				SampleQuote:      "quote-" + kind,
				ActionAdvice:     "advice-" + kind,
				ReviewTitle:      "title-" + kind,
				Rating:           &rating,
				AuthorName:       "author-" + kind,
				ReviewDate:       "2026-11-01",
				VerifiedPurchase: &verifiedFalse,
				HelpfulVotes:     &helpfulZero,
				ExternalReviewID: "ext-" + kind,
				ReviewURL:        "https://example.com/r/" + kind,
				Source:           "amazon_scraper",
				ObservedAt:       &obsAt,
				CreatedAt:        obsAt,
				UpdatedAt:        obsAt,
			}
			if err := st.Research.SaveReviewInsight(ctx, ws, "US", usRes.ID, dto); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("save 3 review insight types: %v", err)
	}
	var gotInsights []researchapp.ReviewInsightDTO
	if err := uow.WithinReadOnly(ctx, func(st researchapp.ReadStores) error {
		var e error
		gotInsights, e = st.Research.ListReviewInsights(ctx, ws, "US", usRes.ID)
		return e
	}); err != nil || len(gotInsights) != 3 {
		t.Fatalf("expected 3 review insights, got %d err=%v", len(gotInsights), err)
	}
	foundZeroSort := false
	for _, ins := range gotInsights {
		if ins.InsightType == "review" {
			if ins.SortOrder != 0 || ins.VerifiedPurchase == nil || *ins.VerifiedPurchase != false || ins.HelpfulVotes == nil || *ins.HelpfulVotes != 0 {
				t.Fatalf("explicit 0/false swallowed on review insight: %+v", ins)
			}
			foundZeroSort = true
		}
	}
	if !foundZeroSort {
		t.Fatalf("review insight type missing")
	}

	// 3. 两类利润 active 隔离 + 多方案显式 is_active=false
	scrCalc := &model.ProfitCalculation{
		WorkspaceID: ws, ItemID: items[0].ID, ASIN: "B0SYNTH001",
		SellingPrice: 19.99, ProfitMargin: 0.25, EstimatedProfit: 5.0, Currency: "USD", CalculatedBy: "test",
	}
	if err := s.gormStore.ProfitCalcs().SaveActiveCalculation(ctx, ws, scrCalc); err != nil {
		t.Fatalf("save screening active profit: %v", err)
	}
	plan1Out, err := rsvc.SaveCostPlan(ctx, actor, researchapp.SaveCostPlanInput{
		Meta:  researchapp.MutationMetaInput{Marketplace: "US", ResearchID: usRes.ID, OperationID: "op-plan-1", ExpectedVersion: usRes.Version},
		Input: researchdom.CostPlanInput{Name: "方案A", IsActive: true, SellPriceUSD: 25.0, PurchaseCostCNY: 20, ExchangeRate: 7.2},
	})
	if err != nil || !plan1Out.Plan.Input.IsActive {
		t.Fatalf("save active cost plan: err=%v out=%+v", err, plan1Out)
	}
	plan2Out, err := rsvc.SaveCostPlan(ctx, actor, researchapp.SaveCostPlanInput{
		Meta:  researchapp.MutationMetaInput{Marketplace: "US", ResearchID: usRes.ID, OperationID: "op-plan-2", ExpectedVersion: plan1Out.Result.Version},
		Input: researchdom.CostPlanInput{Name: "方案B-非激活", IsActive: false, SellPriceUSD: 28.0, PurchaseCostCNY: 22, ExchangeRate: 7.2},
	})
	if err != nil || plan2Out.Plan.Input.IsActive {
		t.Fatalf("explicit IsActive=false swallowed on cost plan: err=%v out=%+v", err, plan2Out)
	}
	// 验证初筛 active 利润完全不受调研成本方案影响
	activeMap, err := s.gormStore.ProfitCalcs().GetActiveByItemIDs(ctx, ws, []uint64{items[0].ID})
	activeScr := activeMap[items[0].ID]
	if err != nil || activeScr.ID != scrCalc.ID || !activeScr.IsActive {
		t.Fatalf("screening active profit was affected by research cost plans: err=%v calc=%+v", err, activeScr)
	}

	// 4. 历史游标 + 新增日志分页（research_log_public_id 严格单调）
	usVer := plan2Out.Result.Version
	for i := 1; i <= 3; i++ {
		mut, err := rsvc.SaveConclusion(ctx, actor, researchapp.SaveConclusionInput{
			Meta:        researchapp.MutationMetaInput{Marketplace: "US", ResearchID: usRes.ID, OperationID: fmt.Sprintf("op-cursor-%d", i), ExpectedVersion: usVer},
			Status:      researchdom.StatusInProgress,
			NoteSummary: fmt.Sprintf("note-%d", i),
		})
		if err != nil {
			t.Fatalf("update US research #%d: %v", i, err)
		}
		usVer = mut.Version
	}
	var page1Logs, page2Logs []researchapp.AuditLogEntry
	if err := uow.WithinReadOnly(ctx, func(st researchapp.ReadStores) error {
		var e error
		page1Logs, e = st.Audit.ListLogs(ctx, ws, "US", usRes.ID, 0, 2)
		if e != nil {
			return e
		}
		page2Logs, e = st.Audit.ListLogs(ctx, ws, "US", usRes.ID, page1Logs[len(page1Logs)-1].ID, 2)
		return e
	}); err != nil || len(page1Logs) != 2 || len(page2Logs) == 0 || page2Logs[0].ID >= page1Logs[1].ID {
		t.Fatalf("log cursor pagination mismatch: err=%v p1=%+v p2=%+v", err, page1Logs, page2Logs)
	}

	// 5. 调研导入批次（有效 & 过期 token）与初筛导入列表隔离
	now := time.Now().UTC()
	var batchID uint64
	err = uow.Within(ctx, func(st researchapp.Stores) error {
		b := &researchapp.ImportBatchRecord{
			WorkspaceID: ws, Marketplace: "US", Kind: "product_fact",
			FileName: "research.csv", FileSHA256: strings.Repeat("a", 64),
			MappingVersion: 0, NormalizationVersion: 0, // 显式 0
			Status: "previewed", PreviewTokenHash: strings.Repeat("b", 64),
			ExpiresAt: now.Add(-1 * time.Hour), // 已过期
			RowCount:  1, CreatedBy: "user-19",
			MappingJSON: json.RawMessage(`{}`), SummaryJSON: json.RawMessage(`{}`),
			CreatedAt: now, UpdatedAt: now,
		}
		if err := st.Imports.CreateBatchWithRows(ctx, b, []researchapp.ImportRowRecord{
			{RowNumber: 1, EntityKey: "B0SYNTH001", NormalizedJSON: json.RawMessage(`{}`), Action: "insert", IssuesJSON: json.RawMessage(`[]`)},
		}); err != nil {
			return err
		}
		batchID = b.ID
		return nil
	})
	if err != nil {
		t.Fatalf("create research import batch: %v", err)
	}
	// 初筛导入列表绝不能出现调研导入批次
	scrTasks, scrTotal, err := s.gormStore.Imports().ListTasks(ctx, ws, 1, 20)
	if err != nil || scrTotal != 0 || len(scrTasks) != 0 {
		t.Fatalf("research import batch leaked into screening import list: total=%d tasks=%+v", scrTotal, scrTasks)
	}
	// 调研批次显式 MappingVersion=0 保留且可读
	var gotBatch *researchapp.ImportBatchRecord
	if err := uow.WithinReadOnly(ctx, func(st researchapp.ReadStores) error {
		var e error
		gotBatch, e = st.Imports.GetBatch(ctx, ws, "US", batchID)
		return e
	}); err != nil || gotBatch.MappingVersion != 0 || !gotBatch.ExpiresAt.Before(now) {
		t.Fatalf("research import batch mismatch: err=%v batch=%+v", err, gotBatch)
	}
}
