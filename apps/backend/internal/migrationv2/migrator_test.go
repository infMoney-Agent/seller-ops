package migrationv2

import (
	"bytes"
	"testing"
	"time"

	"gorm.io/datatypes"
	"seller-ops/backend/internal/model"
)

func TestTargetModelInventory(t *testing.T) {
	models := AllTargetModels()
	names := TargetTableNames()
	if len(models) != TargetTableCount || len(names) != TargetTableCount {
		t.Fatalf("expected %d target models/names, got %d/%d", TargetTableCount, len(models), len(names))
	}
	seen := make(map[string]bool, len(names))
	for _, n := range names {
		if seen[n] {
			t.Fatalf("duplicate target table name: %s", n)
		}
		seen[n] = true
	}
	for _, required := range []string{"screening_configs", "screening_jobs", "products", "product_evaluations", "product_evaluation_logs", "profit_calculations"} {
		if !seen[required] {
			t.Fatalf("missing required target table %q", required)
		}
	}
}

func TestDeterministicOffsetAndNoCollision(t *testing.T) {
	cases := []struct {
		maxPrimary uint64
		wantOffset uint64
	}{
		{0, 1_000_000},
		{21, 1_000_000},
		{30_739, 1_000_000},
		{999_999, 1_000_000},
		{1_000_000, 1_100_000},
		{1_250_400, 1_300_000},
	}
	for _, tc := range cases {
		got := DeterministicOffset(tc.maxPrimary)
		if got != tc.wantOffset {
			t.Fatalf("DeterministicOffset(%d) = %d, want %d", tc.maxPrimary, got, tc.wantOffset)
		}
		if got <= tc.maxPrimary {
			t.Fatalf("offset %d must exceed maxPrimary %d", got, tc.maxPrimary)
		}
		// 重复计算必须完全一致（支持重复迁移与断点续跑）
		if got2 := DeterministicOffset(tc.maxPrimary); got2 != got {
			t.Fatalf("offset not deterministic: %d vs %d", got, got2)
		}
	}
}

func TestProductResearchPresenceVsAllNullAndIndependentFields(t *testing.T) {
	screenTS := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	resCreated := time.Date(2026, 12, 1, 8, 30, 0, 123456000, time.UTC)
	resUpdated := time.Date(2026, 12, 2, 9, 45, 0, 654321000, time.UTC)
	zeroChildSales := 0

	si := model.ScreeningItem{
		BaseModel: model.BaseModel{
			ID:        42,
			CreatedAt: screenTS,
			UpdatedAt: screenTS,
		},
		WorkspaceID: 1,
		ASIN:        "B0TEST0001",
		ParentASIN:  "B0SCREENPA",
		Currency:    "USD",
		ChildSales:  &zeroChildSales,
		SourceData:  datatypes.JSON(`{"b":2,"a":1}`),
	}

	// 场景 A：无 research_products 行
	prodOnlyScreen, evalOnlyScreen := BuildProductAndEvaluation(si)
	if err := ReconcileProductFields(&si, nil, prodOnlyScreen, nil); err != nil {
		t.Fatalf("reconcile screening-only failed: %v", err)
	}
	if prodOnlyScreen.HasResearchFact {
		t.Fatalf("expected HasResearchFact=false when research_products absent")
	}
	if evalOnlyScreen.HasResearch {
		t.Fatalf("expected HasResearch=false when research_records absent")
	}

	// 场景 B：research_products 行存在但所有可空列全为 NULL，且币种/时间戳独立
	rpAllNull := model.ResearchProduct{
		ID:              7,
		WorkspaceID:     1,
		Marketplace:     "US",
		ASIN:            "B0TEST0001",
		ParentASIN:      nil,
		Title:           nil,
		Currency:        "USD",
		Source:          "manual",
		Revision:        3,
		FieldProvenance: datatypes.JSON(`{}`),
		CreatedAt:       resCreated,
		UpdatedAt:       resUpdated,
	}
	mergedNull := MergeResearchProduct(&prodOnlyScreen, rpAllNull, nil)
	if !mergedNull.HasResearchFact {
		t.Fatalf("expected HasResearchFact=true even when all nullable research columns are nil")
	}
	if mergedNull.ParentASIN != "B0SCREENPA" || mergedNull.ResearchParentASIN != nil {
		t.Fatalf("screening parent_asin must remain independent from nil research_parent_asin")
	}
	if err := ReconcileProductFields(&si, &rpAllNull, mergedNull, nil); err != nil {
		t.Fatalf("reconcile research-all-null failed: %v", err)
	}

	// 场景 C：research_products 具有与初筛不同的 parent_asin 与 remapped import_batch_id
	resPA := "B0RESEARPA"
	remappedBatch := uint64(1_000_017)
	rpDifferent := rpAllNull
	rpDifferent.ParentASIN = &resPA
	rpDifferent.Currency = "CAD"
	mergedDiff := MergeResearchProduct(&prodOnlyScreen, rpDifferent, &remappedBatch)
	if mergedDiff.ParentASIN != "B0SCREENPA" || *mergedDiff.ResearchParentASIN != "B0RESEARPA" {
		t.Fatalf("parent_asin conflict: screening=%q research=%v", mergedDiff.ParentASIN, mergedDiff.ResearchParentASIN)
	}
	if mergedDiff.Currency != "USD" || *mergedDiff.ResearchCurrency != "CAD" {
		t.Fatalf("currency conflict: screening=%q research=%v", mergedDiff.Currency, mergedDiff.ResearchCurrency)
	}
	if err := ReconcileProductFields(&si, &rpDifferent, mergedDiff, &remappedBatch); err != nil {
		t.Fatalf("reconcile research-different failed: %v", err)
	}
}

func TestThreeAxisEvaluationAndIndependentTimestamps(t *testing.T) {
	screenTS := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	resCreated := time.Date(2026, 12, 1, 14, 0, 0, 500000000, time.UTC)
	resUpdated := time.Date(2026, 12, 2, 16, 0, 0, 750000000, time.UTC)

	si := model.ScreeningItem{
		BaseModel:     model.BaseModel{ID: 108, CreatedAt: screenTS, UpdatedAt: screenTS},
		WorkspaceID:   1,
		ASIN:          "B0EVAL0001",
		MachineResult: "rejected",
		ManualStatus:  "approved",
		ManualNote:    "人工覆盖保留",
	}
	_, eval := BuildProductAndEvaluation(si)

	rr := model.ResearchRecord{
		ID:          3,
		WorkspaceID: 1,
		Marketplace: "US",
		TargetASIN:  "B0EVAL0001",
		Status:      "in_progress",
		NoteTrend:   "上升",
		NoteDiff:    "材质差异",
		NoteSummary: "待定",
		Version:     5,
		UpdatedBy:   "user-1",
		CreatedAt:   resCreated,
		UpdatedAt:   resUpdated,
	}
	merged := MergeResearchRecord(&eval, rr, 108)
	if merged.MachineResult != "rejected" || merged.ManualStatus != "approved" || merged.ResearchStatus != "in_progress" {
		t.Fatalf("three status axes must remain independent: %+v", merged)
	}
	if !merged.HasResearch || merged.LegacyResearchID == nil || *merged.LegacyResearchID != 3 {
		t.Fatalf("legacy_research_id must be preserved permanently")
	}
	if !merged.UpdatedAt.Equal(screenTS) || !merged.ResearchUpdatedAt.Equal(resUpdated) {
		t.Fatalf("screening and research timestamps must remain independent")
	}
}

func TestLogsAndProfitKindIsolationAndByteExactJSON(t *testing.T) {
	rawResult := datatypes.JSON(`{"research_id":3,"version":5,"items":[{"id":1,"name":"Plan A"}]}`)
	rl := model.ResearchLog{
		ID:               19,
		WorkspaceID:      1,
		Marketplace:      "US",
		ResearchID:       3,
		OperationID:      "op-uuid-123",
		CommandType:      "update_notes",
		RequestHash:      "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ActorID:          "user-1",
		ActorDisplayName: "Alice",
		BeforeJSON:       datatypes.JSON(`{"status":"pending"}`),
		AfterJSON:        datatypes.JSON(`{"status":"in_progress"}`),
		ResultJSON:       rawResult,
		ResultVersion:    5,
		CreatedAt:        time.Date(2026, 12, 2, 10, 0, 0, 123456000, time.UTC),
	}
	offset := DeterministicOffset(17103)
	dstLog := TransformResearchLog(rl, offset, 108, 108, "B0EVAL0001")
	if dstLog.ID != offset+19 || dstLog.LegacyID == nil || *dstLog.LegacyID != 19 {
		t.Fatalf("unexpected research log id mapping: id=%d legacy=%v", dstLog.ID, dstLog.LegacyID)
	}
	if dstLog.OperationID == nil || *dstLog.OperationID != "op-uuid-123" {
		t.Fatalf("operation_id must be preserved")
	}
	if !bytes.Equal(dstLog.ResultJSON, rawResult) {
		t.Fatalf("ResultJSON must be preserved byte-for-byte")
	}

	srl := model.ScreeningReviewLog{
		BaseModel:   model.BaseModel{ID: 19},
		WorkspaceID: 1,
		ItemID:      108,
		ASIN:        "B0EVAL0001",
		BatchID:     "batch-9",
		ActionType:  "batch",
		PrevStatus:  "pending",
		NextStatus:  "approved",
		OperatorID:  "user-1",
	}
	dstReviewLog := TransformReviewLog(srl, 108)
	if dstReviewLog.ID != 19 || dstReviewLog.OperationID != nil || dstReviewLog.LogScope != LogScopeScreeningReview {
		t.Fatalf("screening review log must keep ID=19 and NULL operation_id")
	}

	// 利润测算与调研多方案单位严格隔离
	pc := model.ProfitCalculation{
		BaseModel:       model.BaseModel{ID: 1},
		WorkspaceID:     1,
		ItemID:          108,
		ASIN:            "B0EVAL0001",
		ProfitMargin:    0.2530, // 比例
		EstimatedProfit: 4.55,
		IsActive:        true,
	}
	cp := model.ResearchCostPlan{
		ID:           1,
		WorkspaceID:  1,
		Marketplace:  "US",
		ResearchID:   3,
		Name:         "海运标准方案",
		IsActive:     false,
		SellPriceUSD: 29.99,
		NetProfitUSD: 7.58,
		NetMarginPct: 25.30, // 百分数
		RoiPct:       112.40,
		InputJSON:    datatypes.JSON(`{"weight_g":350}`),
		ComputedJSON: datatypes.JSON(`{"fba_fee":4.25}`),
	}
	dstPC := TransformProfitCalculation(pc, 108)
	dstCP := TransformResearchCostPlan(cp, DeterministicOffset(472), 108, 108, "B0EVAL0001")
	if dstPC.ID == dstCP.ID {
		t.Fatalf("profit calculation and research cost plan IDs collided: %d", dstPC.ID)
	}
	if dstPC.CalcKind != CalcKindScreening || dstPC.ProfitMargin != 0.2530 {
		t.Fatalf("screening profit unit corrupted")
	}
	if dstCP.CalcKind != CalcKindResearchCostPlan || dstCP.NetMarginPct != 25.30 || dstCP.IsActive {
		t.Fatalf("research cost plan unit or explicit false corrupted")
	}
}

func TestCanonicalJSONDigestDistinguishesNullZeroFalse(t *testing.T) {
	d1, err := CanonicalJSONDigest([]byte(`{"a":1,"b":2}`))
	if err != nil {
		t.Fatal(err)
	}
	d2, err := CanonicalJSONDigest([]byte(`{"b": 2, "a": 1}`))
	if err != nil {
		t.Fatal(err)
	}
	if d1 != d2 {
		t.Fatalf("expected equal digest for reordered keys")
	}

	dNull, _ := CanonicalJSONDigest([]byte(`{"v":null}`))
	dZero, _ := CanonicalJSONDigest([]byte(`{"v":0}`))
	dFalse, _ := CanonicalJSONDigest([]byte(`{"v":false}`))
	if dNull == dZero || dNull == dFalse || dZero == dFalse {
		t.Fatalf("canonical digest must distinguish null, 0, and false")
	}
}
