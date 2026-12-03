package migrationv2

import (
	"bytes"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/datatypes"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/migrator"
	"gorm.io/gorm/schema"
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

func TestDeterministicOffsetAndOverflowGuard(t *testing.T) {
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
		if _, err := SafeOffsetAdd(got, 100, tc.maxPrimary); err != nil {
			t.Fatalf("SafeOffsetAdd failed unexpectedly: %v", err)
		}
	}
	if _, err := SafeOffsetAdd(math.MaxUint64-10, 100, 1); err == nil {
		t.Fatalf("expected overflow error from SafeOffsetAdd")
	}
	if _, err := SafeOffsetAdd(100, 1, 100); err == nil {
		t.Fatalf("expected error when offset <= maxPrimaryID")
	}
}

func TestProductResearchPresenceVsAllNullAndIndependentFields(t *testing.T) {
	screenTS := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)
	resCreated := time.Date(2026, 12, 1, 8, 30, 0, 123456000, time.UTC)
	resUpdated := time.Date(2026, 12, 2, 9, 45, 0, 654321000, time.UTC)
	zeroChildSales := 0

	si := LegacyScreeningItem{
		LegacyBaseModel: LegacyBaseModel{
			ID:        42,
			CreatedAt: screenTS,
			UpdatedAt: screenTS,
		},
		WorkspaceID: 1,
		ASIN:        "B0TEST0001",
		ParentASIN:  "B0SCREENPA",
		TitleZh:     "原始中文标题",
		Currency:    "USD",
		ChildSales:  &zeroChildSales,
		SourceData:  datatypes.JSON(`{"b":2,"a":1}`),
	}

	prodOnlyScreen, evalOnlyScreen := BuildProductAndEvaluation(si)
	if prodOnlyScreen.HasResearchFact || evalOnlyScreen.HasResearch {
		t.Fatalf("expected research flags false when research rows absent")
	}

	rpAllNull := LegacyResearchProduct{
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
}

func TestThreeAxisEvaluationAndPermanentPublicResearchIDs(t *testing.T) {
	screenTS := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	resCreated := time.Date(2026, 12, 1, 14, 0, 0, 500000000, time.UTC)
	resUpdated := time.Date(2026, 12, 2, 16, 0, 0, 750000000, time.UTC)

	si := LegacyScreeningItem{
		LegacyBaseModel: LegacyBaseModel{ID: 108, CreatedAt: screenTS, UpdatedAt: screenTS},
		WorkspaceID:   1,
		ASIN:          "B0EVAL0001",
		MachineResult: "rejected",
		ManualStatus:  "approved",
		ManualNote:    "人工覆盖保留",
	}
	_, eval := BuildProductAndEvaluation(si)

	rr := LegacyResearchRecord{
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
	if !merged.HasResearch || merged.ResearchPublicID == nil || *merged.ResearchPublicID != 3 {
		t.Fatalf("research_public_id must be preserved permanently")
	}
	if !merged.UpdatedAt.Equal(screenTS) || !merged.ResearchUpdatedAt.Equal(resUpdated) {
		t.Fatalf("screening and research timestamps must remain independent")
	}
}

func TestLogsAndProfitKindIsolationAndByteExactJSON(t *testing.T) {
	rawResult := datatypes.JSON(`{"research_id":3,"version":5,"items":[{"id":1,"name":"Plan A"}]}`)
	rl := LegacyResearchLog{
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
	if dstLog.ID != offset+19 || dstLog.ResearchLogPublicID == nil || *dstLog.ResearchLogPublicID != 19 {
		t.Fatalf("unexpected research log public id mapping: id=%d pub=%v", dstLog.ID, dstLog.ResearchLogPublicID)
	}
	if !bytes.Equal(dstLog.ResultJSON, rawResult) {
		t.Fatalf("ResultJSON must be preserved byte-for-byte")
	}

	cp := LegacyResearchCostPlan{
		ID:           1,
		WorkspaceID:  1,
		Marketplace:  "US",
		ResearchID:   3,
		Name:         "海运标准方案",
		IsActive:     false,
		SellPriceUSD: 29.99,
		NetProfitUSD: 7.58,
		NetMarginPct: 25.30,
		RoiPct:       112.40,
		InputJSON:    datatypes.JSON(`{"weight_g":350}`),
		ComputedJSON: datatypes.JSON(`{"fba_fee":4.25}`),
	}
	dstCP := TransformResearchCostPlan(cp, DeterministicOffset(472), 108, 108, "B0EVAL0001")
	if dstCP.CostPlanPublicID == nil || *dstCP.CostPlanPublicID != 1 || dstCP.IsActive {
		t.Fatalf("research cost plan public id or explicit false corrupted")
	}
}

func TestCanonicalJSONDigestStrictness(t *testing.T) {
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

	// 严格拒绝尾随垃圾内容
	for _, bad := range []string{`{"a":1} {"b":2}`, `{"a":1} trailing`, `[1,2] 3`} {
		if _, err := CanonicalJSONDigest([]byte(bad)); err == nil {
			t.Fatalf("expected trailing JSON error for %q", bad)
		}
	}
}

func TestHighSecondaryIDNoCrossSegmentCollision(t *testing.T) {
	fp := map[string]TableFingerprint{
		"screening_items":         {MaxID: 50_000},
		"research_products":       {MaxID: 2_500_000}, // 大于 1_000_000，旧 2*offset 方案会跨段碰撞
		"research_records":        {MaxID: 500_000},
		"import_tasks":            {MaxID: 100},
		"research_import_batches": {MaxID: 200},
		"import_records":          {MaxID: 50_000},
		"research_import_rows":    {MaxID: 10_000},
		"screening_review_logs":   {MaxID: 20_000},
		"research_logs":           {MaxID: 1_000},
		"profit_calculations":     {MaxID: 5_000},
		"research_cost_plans":     {MaxID: 500},
	}
	off, err := computeFrozenOffsets(fp)
	if err != nil {
		t.Fatalf("computeFrozenOffsets failed: %v", err)
	}
	rpMaxID := off.ResearchOnlyProductOffset + fp["research_products"].MaxID
	placeholderMinID := off.ResearchOnlyPlaceholderProductOffset + 1
	if placeholderMinID <= rpMaxID {
		t.Fatalf("cross-segment collision: rpMaxID=%d >= placeholderMinID=%d", rpMaxID, placeholderMinID)
	}

	// 溢出边界必须拒绝
	fpOverflow := map[string]TableFingerprint{
		"screening_items":   {MaxID: 10},
		"research_products": {MaxID: math.MaxUint64 - 500_000},
	}
	if _, err := computeFrozenOffsets(fpOverflow); err == nil {
		t.Fatalf("expected overflow error for extreme secondary ID")
	}
}

func TestValidateFrozenOffsetsRejectsZeroAndOverlap(t *testing.T) {
	fp := map[string]TableFingerprint{
		"screening_items":         {MaxID: 100},
		"research_products":       {MaxID: 50},
		"research_records":        {MaxID: 30},
		"import_tasks":            {MaxID: 10},
		"research_import_batches": {MaxID: 5},
		"import_records":          {MaxID: 20},
		"research_import_rows":    {MaxID: 5},
		"screening_review_logs":   {MaxID: 10},
		"research_logs":           {MaxID: 5},
		"profit_calculations":     {MaxID: 10},
		"research_cost_plans":     {MaxID: 5},
	}
	valid, err := computeFrozenOffsets(fp)
	if err != nil {
		t.Fatalf("computeFrozenOffsets: %v", err)
	}
	if err := ValidateFrozenOffsets(valid, fp); err != nil {
		t.Fatalf("expected valid offsets to pass: %v", err)
	}
	zero := valid
	zero.ResearchLogOffset = 0
	if err := ValidateFrozenOffsets(zero, fp); err == nil {
		t.Fatalf("expected zero offset to be rejected")
	}
	overlap := valid
	overlap.ResearchOnlyPlaceholderProductOffset = valid.ResearchOnlyProductOffset + 10
	if err := ValidateFrozenOffsets(overlap, fp); err == nil {
		t.Fatalf("expected overlapping placeholder offset to be rejected")
	}
	// 伪造/篡改偏移量（即使非零且不重叠，只要与确定性重算结果不一致必须拒绝）
	forged := valid
	forged.ResearchLogOffset += 1_000_000
	if err := ValidateFrozenOffsets(forged, fp); err == nil {
		t.Fatalf("expected forged offset to be rejected")
	}

	// 旧 R3 JSON 状态文件（version="2.2-r3" 且缺少 research_only_placeholder_product_offset）必须被拒绝
	srcID := DBIdentity{ServerUUID: "u-1", Schema: "src_db", MySQLVersion: "8.4.13"}
	dstID := DBIdentity{ServerUUID: "u-1", Schema: "dst_db", MySQLVersion: "8.4.13"}
	legacyR3 := &CheckpointState{
		Version:           "2.2-r3",
		SourceIdentity:    srcID,
		TargetIdentity:    dstID,
		SourceFingerprint: fp,
		Offsets: FrozenOffsets{
			ResearchImportBatchOffset: valid.ResearchImportBatchOffset,
			ResearchImportRowOffset:   valid.ResearchImportRowOffset,
			ResearchLogOffset:         valid.ResearchLogOffset,
			ResearchCostPlanOffset:    valid.ResearchCostPlanOffset,
			ResearchOnlyProductOffset: valid.ResearchOnlyProductOffset,
			ResearchOnlyEvalOffset:    valid.ResearchOnlyEvalOffset,
			// ResearchOnlyPlaceholderProductOffset 缺失（解码为 0）
		},
	}
	if err := ValidateCheckpointState(legacyR3, srcID, dstID, nil); err == nil {
		t.Fatalf("expected legacy R3 checkpoint to be rejected")
	}
	// 即使把版本改成 2.2-r4 但仍缺少 placeholder offset 或伪造偏移也必须拒绝
	legacyR3.Version = CurrentCheckpointVersion
	if err := ValidateCheckpointState(legacyR3, srcID, dstID, nil); err == nil {
		t.Fatalf("expected missing placeholder offset checkpoint to be rejected")
	}
	validSt := &CheckpointState{
		Version:           CurrentCheckpointVersion,
		SourceIdentity:    srcID,
		TargetIdentity:    dstID,
		SourceFingerprint: fp,
		Offsets:           valid,
	}
	if err := ValidateCheckpointState(validSt, srcID, dstID, nil); err != nil {
		t.Fatalf("expected valid 2.2-r4 checkpoint to pass: %v", err)
	}
}

// TestRuntimeAndMigrationV2SchemaParity 逐表、逐列、逐索引比对 runtime model.AllModels() 与 migrationv2.AllTargetModels() 的 GORM MySQL DDL，
// 确保新建库与迁移库在列名、类型、精度、可空性、默认值与索引定义上零漂移。
func TestRuntimeAndMigrationV2SchemaParity(t *testing.T) {
	prec := 3
	dial := &mysql.Dialector{Config: &mysql.Config{DefaultDatetimePrecision: &prec, DefaultStringSize: 256}}
	mig := mysql.Migrator{Migrator: migrator.Migrator{Config: migrator.Config{
		DB:        &gorm.DB{Config: &gorm.Config{Dialector: dial}},
		Dialector: dial,
	}}}
	parseAll := func(models []any) map[string]*schema.Schema {
		out := make(map[string]*schema.Schema, len(models))
		for _, m := range models {
			s, err := schema.Parse(m, &sync.Map{}, schema.NamingStrategy{})
			if err != nil {
				t.Fatalf("parse schema %T: %v", m, err)
			}
			out[s.Table] = s
		}
		return out
	}

	rtSchemas := parseAll(model.AllModels())
	migSchemas := parseAll(AllTargetModels())
	if len(rtSchemas) != TargetTableCount || len(migSchemas) != TargetTableCount {
		t.Fatalf("table count mismatch: runtime=%d migrationv2=%d expected=%d", len(rtSchemas), len(migSchemas), TargetTableCount)
	}

	for tbl, rs := range rtSchemas {
		ms, ok := migSchemas[tbl]
		if !ok {
			t.Fatalf("migrationv2 missing table %s", tbl)
		}
		if len(rs.DBNames) != len(ms.DBNames) {
			t.Fatalf("table %s column count mismatch: runtime=%d migrationv2=%d", tbl, len(rs.DBNames), len(ms.DBNames))
		}
		for _, col := range rs.DBNames {
			rf := rs.FieldsByDBName[col]
			mf := ms.FieldsByDBName[col]
			if mf == nil {
				t.Fatalf("table %s missing column %s in migrationv2", tbl, col)
			}
			rType := strings.TrimSpace(mig.FullDataTypeOf(rf).SQL)
			mType := strings.TrimSpace(mig.FullDataTypeOf(mf).SQL)
			if rType != mType {
				t.Errorf("table %s.%s DDL mismatch:\n  runtime:     %s\n  migrationv2: %s", tbl, col, rType, mType)
			}
		}
		// 逐索引比对（索引名、唯一性、列清单与顺序）
		indexMap := func(list []*schema.Index) map[string]*schema.Index {
			m := make(map[string]*schema.Index, len(list))
			for _, idx := range list {
				m[idx.Name] = idx
			}
			return m
		}
		rIdx := indexMap(rs.ParseIndexes())
		mIdx := indexMap(ms.ParseIndexes())
		if len(rIdx) != len(mIdx) {
			t.Errorf("table %s index count mismatch: runtime=%d migrationv2=%d", tbl, len(rIdx), len(mIdx))
		}
		for name, ri := range rIdx {
			mi, ok := mIdx[name]
			if !ok {
				t.Errorf("table %s missing index %s in migrationv2", tbl, name)
				continue
			}
			if ri.Class != mi.Class || len(ri.Fields) != len(mi.Fields) {
				t.Errorf("table %s index %s class/len mismatch: runtime=(%s,%d) migrationv2=(%s,%d)", tbl, name, ri.Class, len(ri.Fields), mi.Class, len(mi.Fields))
				continue
			}
			for i := range ri.Fields {
				if ri.Fields[i].Field.DBName != mi.Fields[i].Field.DBName {
					t.Errorf("table %s index %s col[%d] mismatch: runtime=%s migrationv2=%s", tbl, name, i, ri.Fields[i].Field.DBName, mi.Fields[i].Field.DBName)
				}
			}
		}
	}
}
