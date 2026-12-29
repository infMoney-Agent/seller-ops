package application

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

type memImportUOW struct {
	facts   *memImportFactRepo
	imports *memImportRepo
}

func (u *memImportUOW) Within(_ context.Context, fn func(Stores) error) error {
	return fn(Stores{Facts: u.facts, Imports: u.imports})
}

func (u *memImportUOW) WithinReadOnly(_ context.Context, fn func(ReadStores) error) error {
	return fn(ReadStores{Facts: u.facts, Imports: u.imports})
}

type memImportFactRepo struct {
	FactRepo
	products map[string]ProductFact
	monthly  map[ProductMonthlyKey]ProductMonthlyFact
}

func (r *memImportFactRepo) GetProductsByASINs(_ context.Context, _ uint64, _ string, asins []string) (map[string]ProductFact, error) {
	out := map[string]ProductFact{}
	for _, a := range asins {
		if f, ok := r.products[a]; ok {
			out[a] = f
		}
	}
	return out, nil
}

func (r *memImportFactRepo) GetProductsLiteByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string) (map[string]ProductFact, error) {
	return r.GetProductsByASINs(ctx, wsID, marketplace, asins)
}

func (r *memImportFactRepo) LockProductsByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string) (map[string]ProductFact, error) {
	return r.GetProductsByASINs(ctx, wsID, marketplace, asins)
}

func (r *memImportFactRepo) SaveProductFact(_ context.Context, _ uint64, _ string, fact ProductFact, _ bool) error {
	r.products[fact.ASIN] = fact
	return nil
}

func (r *memImportFactRepo) LockProductMonthly(_ context.Context, _ uint64, _ string, keys []ProductMonthlyKey) (map[ProductMonthlyKey]ProductMonthlyFact, error) {
	out := map[ProductMonthlyKey]ProductMonthlyFact{}
	for _, k := range keys {
		if f, ok := r.monthly[k]; ok {
			out[k] = f
		}
	}
	return out, nil
}

func (r *memImportFactRepo) SaveProductMonthlyFact(_ context.Context, _ uint64, _ string, fact ProductMonthlyFact, _ bool) error {
	k := ProductMonthlyKey{ASIN: fact.ASIN, StatMonth: fact.StatMonth.Format("2006-01")}
	r.monthly[k] = fact
	return nil
}

type memImportRepo struct {
	ImportRepo
	nextID  uint64
	batches map[uint64]*ImportBatchRecord
	rows    map[uint64][]ImportRowRecord
}

func (r *memImportRepo) CreateBatchWithRows(_ context.Context, batch *ImportBatchRecord, rows []ImportRowRecord) error {
	r.nextID++
	batch.ID = r.nextID
	cp := *batch
	r.batches[batch.ID] = &cp
	cpRows := make([]ImportRowRecord, len(rows))
	for i := range rows {
		rows[i].BatchID = batch.ID
		cpRows[i] = rows[i]
	}
	r.rows[batch.ID] = cpRows
	return nil
}

func (r *memImportRepo) GetBatch(_ context.Context, _ uint64, _ string, batchID uint64) (*ImportBatchRecord, error) {
	cp := *r.batches[batchID]
	return &cp, nil
}

func (r *memImportRepo) GetBatchForUpdate(ctx context.Context, wsID uint64, marketplace string, batchID uint64) (*ImportBatchRecord, error) {
	return r.GetBatch(ctx, wsID, marketplace, batchID)
}

func (r *memImportRepo) ListRows(_ context.Context, _ uint64, _ string, batchID uint64, _, _ int) ([]ImportRowRecord, error) {
	return r.rows[batchID], nil
}

func (r *memImportRepo) ListAllRows(_ context.Context, _ uint64, _ string, batchID uint64) ([]ImportRowRecord, error) {
	return r.rows[batchID], nil
}

func (r *memImportRepo) MarkBatchCommitted(_ context.Context, _ uint64, _ string, batchID uint64, confirmedBy string, committedAt time.Time, summaryJSON []byte) error {
	b := r.batches[batchID]
	b.Status = "committed"
	b.ConfirmedBy = &confirmedBy
	b.CommittedAt = &committedAt
	b.SummaryJSON = summaryJSON
	return nil
}

func int64Ptr(v int64) *int64 { return &v }

func decodeIssues(raw []byte) []string {
	var out []string
	_ = json.Unmarshal(raw, &out)
	return out
}

func TestZeroAvgPricePreservesExistingValidPriceAndSkipsNewZeroOnlyMonth(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	asOfOld := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	asOfNew := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	existingMonth := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	facts := &memImportFactRepo{
		products: map[string]ProductFact{},
		monthly: map[ProductMonthlyKey]ProductMonthlyFact{
			{ASIN: "B0TEST1234", StatMonth: "2026-10"}: {
				WorkspaceID:         1,
				Marketplace:         "US",
				ASIN:                "B0TEST1234",
				StatMonth:           existingMonth,
				Currency:            "USD",
				MonthlySales:        int64Ptr(100),
				MonthlyRevenueMinor: int64Ptr(199900),
				AvgPriceMinor:       int64Ptr(1999),
				Source:              "sellersprite",
				SourceAsOf:          &asOfOld,
				Revision:            1,
				FieldProvenance: FieldProvenanceMap{
					"monthly_sales":   {Source: "sellersprite", SourceAsOf: &asOfOld},
					"monthly_revenue": {Source: "sellersprite", SourceAsOf: &asOfOld},
					"avg_price":       {Source: "sellersprite", SourceAsOf: &asOfOld},
				},
			},
		},
	}
	imports := &memImportRepo{
		batches: map[uint64]*ImportBatchRecord{},
		rows:    map[uint64][]ImportRowRecord{},
	}
	svc := NewService(&memImportUOW{facts: facts, imports: imports}, fixedClock{now: now})
	actor := Actor{WorkspaceID: 1, UserID: 1, ActorID: "u1", Role: "owner"}

	// Import 0 / 0.00 / blank / missing marker into existing 2026-10 (avg_price=19.99)
	for _, rawPrice := range []string{"0", "0.00", "", "-", "N/A"} {
		prev, err := svc.PreviewImport(context.Background(), actor, PreviewImportInput{
			Marketplace: "US",
			Kind:        ImportKindProductMonthly,
			FileName:    "monthly.csv",
			Table: ParsedTable{
				Sheet:  "CSV",
				Source: "sellersprite",
				Rows: []RawTableRow{
					{
						Sheet:     "CSV",
						RowNumber: 2,
						Cells: map[string]string{
							"asin":            "B0TEST1234",
							"stat_month":      "2026-10",
							"currency":        "USD",
							"monthly_sales":   "100",
							"monthly_revenue": "1999.00",
							"avg_price":       rawPrice,
							"source_as_of":    asOfNew.Format(time.RFC3339),
						},
					},
				},
			},
		})
		if err != nil {
			t.Fatalf("PreviewImport(avg_price=%q) failed: %v", rawPrice, err)
		}
		dto, err := svc.GetImportPreview(context.Background(), actor, "US", prev.BatchID, 1, 50)
		if err != nil {
			t.Fatalf("GetImportPreview failed: %v", err)
		}
		if dto.ErrorCount != 0 || dto.ConflictCount != 0 {
			t.Fatalf("avg_price=%q expected 0 errors/conflicts, got err=%d conf=%d", rawPrice, dto.ErrorCount, dto.ConflictCount)
		}
		if len(dto.Rows) != 1 || dto.Rows[0].Action != "noop" {
			t.Fatalf("avg_price=%q expected noop row, got %+v", rawPrice, dto.Rows)
		}
		issues := decodeIssues(dto.Rows[0].IssuesJSON)
		if rawPrice == "0" || rawPrice == "0.00" {
			if !hasIssue(issues, IssueZeroAvgPriceIgnored) {
				t.Fatalf("avg_price=%q expected %s warning, got %+v", rawPrice, IssueZeroAvgPriceIgnored, issues)
			}
		} else if len(issues) != 0 {
			t.Fatalf("avg_price=%q expected no warning, got %+v", rawPrice, issues)
		}
		if _, err := svc.CommitImport(context.Background(), actor, "US", prev.BatchID, prev.PreviewToken); err != nil {
			t.Fatalf("CommitImport(avg_price=%q) failed: %v", rawPrice, err)
		}
		got := facts.monthly[ProductMonthlyKey{ASIN: "B0TEST1234", StatMonth: "2026-10"}]
		if got.AvgPriceMinor == nil || *got.AvgPriceMinor != 1999 {
			t.Fatalf("avg_price=%q overwrote existing 1999: got %+v", rawPrice, got.AvgPriceMinor)
		}
	}

	// New month with ONLY zero avg_price -> noop with warning, no row inserted
	// New month with real zero sales & revenue + zero avg_price -> inserted with sales=0, rev=0, avg_price=nil
	// New month with child lower bounds -> lower bound flags preserved
	prev, err := svc.PreviewImport(context.Background(), actor, PreviewImportInput{
		Marketplace: "US",
		Kind:        ImportKindProductMonthly,
		FileName:    "new_months.csv",
		Table: ParsedTable{
			Sheet:  "CSV",
			Source: "sellersprite",
			Rows: []RawTableRow{
				{
					Sheet:     "CSV",
					RowNumber: 2,
					Cells: map[string]string{
						"asin":       "B0TEST1234",
						"stat_month": "2026-09",
						"currency":   "USD",
						"avg_price":  "0.00",
					},
				},
				{
					Sheet:     "CSV",
					RowNumber: 3,
					Cells: map[string]string{
						"asin":            "B0TEST1234",
						"stat_month":      "2026-08",
						"currency":        "USD",
						"monthly_sales":   "0",
						"monthly_revenue": "0.00",
						"avg_price":       "0",
					},
				},
				{
					Sheet:     "CSV",
					RowNumber: 4,
					Cells: map[string]string{
						"asin":                         "B0TEST1234",
						"stat_month":                   "2026-07",
						"currency":                     "USD",
						"child_sales":                  "0",
						"child_sales_is_lower_bound":   "true",
						"child_revenue":                "0.00",
						"child_revenue_is_lower_bound": "true",
						"avg_price":                    "0.00",
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("PreviewImport(new_months) failed: %v", err)
	}
	dto, err := svc.GetImportPreview(context.Background(), actor, "US", prev.BatchID, 1, 50)
	if err != nil {
		t.Fatalf("GetImportPreview failed: %v", err)
	}
	if dto.ErrorCount != 0 {
		t.Fatalf("expected 0 errors, got %d (%+v)", dto.ErrorCount, dto.Rows)
	}
	if dto.Rows[0].Action != "noop" || !hasIssue(decodeIssues(dto.Rows[0].IssuesJSON), IssueZeroAvgPriceIgnored) {
		t.Fatalf("expected 2026-09 zero-price-only row to be noop with warning, got action=%s issues=%s", dto.Rows[0].Action, string(dto.Rows[0].IssuesJSON))
	}
	if dto.Rows[1].Action != "insert" || !hasIssue(decodeIssues(dto.Rows[1].IssuesJSON), IssueZeroAvgPriceIgnored) {
		t.Fatalf("expected 2026-08 zero-sales row to be insert with warning, got action=%s issues=%s", dto.Rows[1].Action, string(dto.Rows[1].IssuesJSON))
	}

	commitOut, err := svc.CommitImport(context.Background(), actor, "US", prev.BatchID, prev.PreviewToken)
	if err != nil {
		t.Fatalf("CommitImport(new_months) failed: %v", err)
	}
	if commitOut.Inserted != 2 || commitOut.Unchanged != 1 {
		t.Fatalf("expected 2 inserted + 1 unchanged, got %+v", commitOut)
	}
	// Idempotent re-commit
	commitAgain, err := svc.CommitImport(context.Background(), actor, "US", prev.BatchID, prev.PreviewToken)
	if err != nil || commitAgain.Inserted != 2 || commitAgain.Unchanged != 1 {
		t.Fatalf("idempotent re-commit mismatch: %+v %v", commitAgain, err)
	}

	if _, exists := facts.monthly[ProductMonthlyKey{ASIN: "B0TEST1234", StatMonth: "2026-09"}]; exists {
		t.Fatal("new month with only zero avg_price must not be inserted")
	}
	aug := facts.monthly[ProductMonthlyKey{ASIN: "B0TEST1234", StatMonth: "2026-08"}]
	if aug.MonthlySales == nil || *aug.MonthlySales != 0 {
		t.Fatalf("expected legitimate monthly_sales=0 preserved, got %+v", aug.MonthlySales)
	}
	if aug.MonthlyRevenueMinor == nil || *aug.MonthlyRevenueMinor != 0 {
		t.Fatalf("expected legitimate monthly_revenue=0 preserved, got %+v", aug.MonthlyRevenueMinor)
	}
	if aug.AvgPriceMinor != nil {
		t.Fatalf("expected zero avg_price to remain nil, got %+v", *aug.AvgPriceMinor)
	}
	jul := facts.monthly[ProductMonthlyKey{ASIN: "B0TEST1234", StatMonth: "2026-07"}]
	if jul.ChildSales == nil || *jul.ChildSales != 0 || !jul.ChildSalesIsLowerBound {
		t.Fatalf("expected child_sales lower bound 0 preserved, got sales=%+v flag=%v", jul.ChildSales, jul.ChildSalesIsLowerBound)
	}
	if jul.ChildRevenueMinor == nil || *jul.ChildRevenueMinor != 0 || !jul.ChildRevenueIsLowerBound {
		t.Fatalf("expected child_revenue lower bound 0 preserved, got rev=%+v flag=%v", jul.ChildRevenueMinor, jul.ChildRevenueIsLowerBound)
	}
	if jul.AvgPriceMinor != nil {
		t.Fatalf("expected zero avg_price to remain nil on lower-bound month, got %+v", *jul.AvgPriceMinor)
	}
}

func TestApplyProductMonthlyPatchDefenseInDepthIgnoresZeroAvgPrice(t *testing.T) {
	fact := ProductMonthlyFact{
		AvgPriceMinor: int64Ptr(1999),
		FieldProvenance: FieldProvenanceMap{
			"avg_price": {Source: "sellersprite"},
		},
	}
	applyProductMonthlyPatch(&fact, parsedRowPayload{
		Source: "sellersprite",
		Fields: map[string]any{"avg_price": int64(0)},
	}, 9, time.Now().UTC())
	if fact.AvgPriceMinor == nil || *fact.AvgPriceMinor != 1999 {
		t.Fatalf("applyProductMonthlyPatch must not overwrite valid avg_price with 0, got %+v", fact.AvgPriceMinor)
	}
}

func TestSellerSpriteProfileZeroPriceIgnoredWhileManualPreserved(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	facts := &memImportFactRepo{
		products: map[string]ProductFact{
			"B0TEST1234": {
				WorkspaceID:     1,
				Marketplace:     "US",
				ASIN:            "B0TEST1234",
				Currency:        "USD",
				PriceMinor:      int64Ptr(1999),
				Source:          "sellersprite",
				Revision:        1,
				FieldProvenance: FieldProvenanceMap{"price": {Source: "sellersprite"}},
			},
		},
		monthly: map[ProductMonthlyKey]ProductMonthlyFact{},
	}
	imports := &memImportRepo{
		batches: map[uint64]*ImportBatchRecord{},
		rows:    map[uint64][]ImportRowRecord{},
	}
	svc := NewService(&memImportUOW{facts: facts, imports: imports}, fixedClock{now: now})
	actor := Actor{WorkspaceID: 1, UserID: 1, ActorID: "u1", Role: "owner"}

	prev, err := svc.PreviewImport(context.Background(), actor, PreviewImportInput{
		Marketplace: "US",
		Kind:        ImportKindProductProfile,
		FileName:    "ss_profile.csv",
		Table: ParsedTable{
			Sheet:  "CSV",
			Source: "sellersprite",
			Rows: []RawTableRow{
				{
					Sheet:     "CSV",
					RowNumber: 2,
					Cells: map[string]string{
						"asin":     "B0TEST1234",
						"currency": "USD",
						"price":    "0.00",
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("PreviewImport failed: %v", err)
	}
	dto, _ := svc.GetImportPreview(context.Background(), actor, "US", prev.BatchID, 1, 50)
	if dto.ErrorCount != 0 || dto.Rows[0].Action != "noop" || !hasIssue(decodeIssues(dto.Rows[0].IssuesJSON), IssueZeroPriceIgnored) {
		t.Fatalf("expected sellersprite zero price to be noop with %s, got %+v", IssueZeroPriceIgnored, dto.Rows[0])
	}
	if _, err := svc.CommitImport(context.Background(), actor, "US", prev.BatchID, prev.PreviewToken); err != nil {
		t.Fatalf("CommitImport failed: %v", err)
	}
	if *facts.products["B0TEST1234"].PriceMinor != 1999 {
		t.Fatalf("expected existing product price 1999 preserved, got %d", *facts.products["B0TEST1234"].PriceMinor)
	}
}
