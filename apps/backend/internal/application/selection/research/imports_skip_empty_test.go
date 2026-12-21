package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	domain "seller-ops/backend/internal/domain/selection/research"
)

func (r *memImportRepo) UpdateRowsAndBatchCounts(_ context.Context, batch *ImportBatchRecord, updatedRows []ImportRowRecord) error {
	if b, ok := r.batches[batch.ID]; ok {
		b.ErrorCount = batch.ErrorCount
		b.ConflictCount = batch.ConflictCount
		b.SummaryJSON = batch.SummaryJSON
		b.UpdatedAt = batch.UpdatedAt
	}
	rows := r.rows[batch.ID]
	for _, upd := range updatedRows {
		for i := range rows {
			if rows[i].RowNumber == upd.RowNumber {
				rows[i].Action = upd.Action
				rows[i].IssuesJSON = upd.IssuesJSON
				rows[i].Resolution = upd.Resolution
			}
		}
	}
	r.rows[batch.ID] = rows
	return nil
}

type memImportKeywordRepo struct {
	KeywordRepo
	nextID   uint64
	keywords map[string]KeywordFact
	monthly  map[KeywordMonthlyKey]KeywordMonthlyFact
}

func (r *memImportKeywordRepo) GetByNormalizedList(_ context.Context, _ uint64, _ string, norms []string) (map[string]KeywordFact, error) {
	out := map[string]KeywordFact{}
	for _, n := range norms {
		if kw, ok := r.keywords[n]; ok {
			out[n] = kw
		}
	}
	return out, nil
}

func (r *memImportKeywordRepo) LockByNormalizedList(ctx context.Context, wsID uint64, marketplace string, norms []string) (map[string]KeywordFact, error) {
	return r.GetByNormalizedList(ctx, wsID, marketplace, norms)
}

func (r *memImportKeywordRepo) EnsureKeyword(_ context.Context, wsID uint64, marketplace, text, norm, source string, asOf *time.Time, batchID *uint64, now time.Time) (*KeywordFact, error) {
	if kw, ok := r.keywords[norm]; ok {
		return &kw, nil
	}
	r.nextID++
	kw := KeywordFact{
		ID:                r.nextID,
		WorkspaceID:       wsID,
		Marketplace:       marketplace,
		Keyword:           text,
		KeywordNormalized: norm,
		Source:            source,
		SourceAsOf:        asOf,
		ImportBatchID:     batchID,
		UpdatedAt:         now,
	}
	r.keywords[norm] = kw
	return &kw, nil
}

func (r *memImportKeywordRepo) UpdateKeywordTranslations(_ context.Context, _ uint64, _ string, updates map[uint64]string, now time.Time) (int32, error) {
	var updated int32
	for norm, kw := range r.keywords {
		zh, ok := updates[kw.ID]
		if !ok || strings.TrimSpace(zh) == "" {
			continue
		}
		if kw.KeywordZh != nil && strings.TrimSpace(*kw.KeywordZh) != "" {
			continue
		}
		v := strings.TrimSpace(zh)
		kw.KeywordZh = &v
		kw.UpdatedAt = now
		r.keywords[norm] = kw
		updated++
	}
	return updated, nil
}

func (r *memImportKeywordRepo) LockKeywordMonthly(_ context.Context, _ uint64, _ string, keys []KeywordMonthlyKey) (map[KeywordMonthlyKey]KeywordMonthlyFact, error) {
	out := map[KeywordMonthlyKey]KeywordMonthlyFact{}
	for _, k := range keys {
		if f, ok := r.monthly[k]; ok {
			out[k] = f
		}
	}
	return out, nil
}

func (r *memImportKeywordRepo) SaveKeywordMonthlyFact(_ context.Context, _ uint64, _ string, fact KeywordMonthlyFact, _ bool) error {
	k := KeywordMonthlyKey{KeywordID: fact.KeywordID, StatMonth: fact.StatMonth.Format("2006-01")}
	r.monthly[k] = fact
	return nil
}

type memImportFullUOW struct {
	facts    *memImportFactRepo
	keywords *memImportKeywordRepo
	imports  *memImportRepo
}

func (u *memImportFullUOW) Within(_ context.Context, fn func(Stores) error) error {
	return fn(Stores{Facts: u.facts, Keywords: u.keywords, Imports: u.imports})
}

func (u *memImportFullUOW) WithinReadOnly(_ context.Context, fn func(ReadStores) error) error {
	return fn(ReadStores{Facts: u.facts, Keywords: u.keywords, Imports: u.imports})
}

func TestSkipEmptyMetricRowProductMonthly(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	facts := &memImportFactRepo{
		products: map[string]ProductFact{},
		monthly:  map[ProductMonthlyKey]ProductMonthlyFact{},
	}
	keywords := &memImportKeywordRepo{
		keywords: map[string]KeywordFact{},
		monthly:  map[KeywordMonthlyKey]KeywordMonthlyFact{},
	}
	imports := &memImportRepo{
		batches: map[uint64]*ImportBatchRecord{},
		rows:    map[uint64][]ImportRowRecord{},
	}
	svc := NewService(&memImportFullUOW{facts: facts, keywords: keywords, imports: imports}, fixedClock{now: now})
	actor := Actor{WorkspaceID: 1, UserID: 1, ActorID: "u1", Role: "owner"}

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
						"asin":          "B0VALID123",
						"stat_month":    "2026-10",
						"currency":      "USD",
						"monthly_sales": "120",
					},
				},
				{
					Sheet:     "CSV",
					RowNumber: 3,
					Cells: map[string]string{
						"asin":       "B0EMPTY123",
						"stat_month": "2026-10",
						"currency":   "USD",
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("PreviewImport failed: %v", err)
	}

	dto, err := svc.GetImportPreview(context.Background(), actor, "US", prev.BatchID, 1, 50)
	if err != nil {
		t.Fatalf("GetImportPreview failed: %v", err)
	}
	if dto.ErrorCount != 1 {
		t.Fatalf("expected ErrorCount=1, got %d", dto.ErrorCount)
	}

	// Commit must fail while EMPTY_METRIC_ROW is unresolved.
	if _, err := svc.CommitImport(context.Background(), actor, "US", prev.BatchID, prev.PreviewToken); err == nil {
		t.Fatalf("expected CommitImport to fail before skipping empty row")
	}

	// Conflict choices must be rejected on error rows.
	if _, err := svc.ResolveImportConflicts(context.Background(), actor, "US", prev.BatchID, prev.PreviewToken, []ConflictResolutionInput{
		{RowNumber: 3, Choice: "keep_existing"},
	}); err == nil {
		t.Fatalf("expected keep_existing on error row to fail")
	}

	// Skip the EMPTY_METRIC_ROW.
	resolved, err := svc.ResolveImportConflicts(context.Background(), actor, "US", prev.BatchID, prev.PreviewToken, []ConflictResolutionInput{
		{RowNumber: 3, Choice: "skip_empty_row"},
	})
	if err != nil {
		t.Fatalf("ResolveImportConflicts(skip_empty_row) failed: %v", err)
	}
	if resolved.ErrorCount != 0 {
		t.Fatalf("expected ErrorCount=0 after skipping, got %d", resolved.ErrorCount)
	}
	if resolved.Rows[1].Action != "skipped" {
		t.Fatalf("expected row 3 action=skipped, got %q", resolved.Rows[1].Action)
	}
	if resolved.Rows[1].Resolution == nil || *resolved.Rows[1].Resolution != "skip_empty_row" {
		t.Fatalf("expected row 3 resolution=skip_empty_row, got %v", resolved.Rows[1].Resolution)
	}

	// Idempotent re-skip should also succeed.
	if _, err := svc.ResolveImportConflicts(context.Background(), actor, "US", prev.BatchID, prev.PreviewToken, []ConflictResolutionInput{
		{RowNumber: 3, Choice: "skip_empty_row"},
	}); err != nil {
		t.Fatalf("idempotent skip_empty_row failed: %v", err)
	}

	// Commit should write only the valid row and skip the empty row.
	committed, err := svc.CommitImport(context.Background(), actor, "US", prev.BatchID, prev.PreviewToken)
	if err != nil {
		t.Fatalf("CommitImport after skip failed: %v", err)
	}
	if committed.Inserted != 1 || committed.Updated != 0 || committed.Unchanged != 1 {
		t.Fatalf("unexpected commit counts: %+v", committed)
	}
	if _, ok := facts.monthly[ProductMonthlyKey{ASIN: "B0VALID123", StatMonth: "2026-10"}]; !ok {
		t.Fatalf("expected valid product monthly row to be saved")
	}
	if _, ok := facts.monthly[ProductMonthlyKey{ASIN: "B0EMPTY123", StatMonth: "2026-10"}]; ok {
		t.Fatalf("expected skipped empty row NOT to be written to DB")
	}
}

func TestSkipEmptyMetricRowKeywordMonthlyDoesNotCreateKeyword(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	facts := &memImportFactRepo{
		products: map[string]ProductFact{},
		monthly:  map[ProductMonthlyKey]ProductMonthlyFact{},
	}
	keywords := &memImportKeywordRepo{
		keywords: map[string]KeywordFact{},
		monthly:  map[KeywordMonthlyKey]KeywordMonthlyFact{},
	}
	imports := &memImportRepo{
		batches: map[uint64]*ImportBatchRecord{},
		rows:    map[uint64][]ImportRowRecord{},
	}
	svc := NewService(&memImportFullUOW{facts: facts, keywords: keywords, imports: imports}, fixedClock{now: now})
	actor := Actor{WorkspaceID: 1, UserID: 1, ActorID: "u1", Role: "owner"}

	prev, err := svc.PreviewImport(context.Background(), actor, PreviewImportInput{
		Marketplace: "US",
		Kind:        ImportKindKeywordMonthly,
		FileName:    "keywords.csv",
		Table: ParsedTable{
			Sheet:  "CSV",
			Source: "sellersprite",
			Rows: []RawTableRow{
				{
					Sheet:     "CSV",
					RowNumber: 2,
					Cells: map[string]string{
						"keyword":       "garlic press",
						"stat_month":    "2026-10",
						"search_volume": "5000",
					},
				},
				{
					Sheet:     "CSV",
					RowNumber: 3,
					Cells: map[string]string{
						"keyword":    "empty keyword",
						"stat_month": "2026-10",
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("PreviewImport failed: %v", err)
	}

	if _, err := svc.ResolveImportConflicts(context.Background(), actor, "US", prev.BatchID, prev.PreviewToken, []ConflictResolutionInput{
		{RowNumber: 3, Choice: "skip_empty_row"},
	}); err != nil {
		t.Fatalf("skip_empty_row failed: %v", err)
	}

	committed, err := svc.CommitImport(context.Background(), actor, "US", prev.BatchID, prev.PreviewToken)
	if err != nil {
		t.Fatalf("CommitImport failed: %v", err)
	}
	if committed.Inserted != 1 || committed.Unchanged != 1 {
		t.Fatalf("unexpected commit counts: %+v", committed)
	}
	if _, ok := keywords.keywords["garlic press"]; !ok {
		t.Fatalf("expected valid keyword to be ensured")
	}
	if _, ok := keywords.keywords["empty keyword"]; ok {
		t.Fatalf("expected skipped keyword NOT to be created in DB")
	}
}

func TestSkipEmptyMetricRowRejectsNonEmptyErrors(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	facts := &memImportFactRepo{
		products: map[string]ProductFact{},
		monthly:  map[ProductMonthlyKey]ProductMonthlyFact{},
	}
	keywords := &memImportKeywordRepo{
		keywords: map[string]KeywordFact{},
		monthly:  map[KeywordMonthlyKey]KeywordMonthlyFact{},
	}
	imports := &memImportRepo{
		batches: map[uint64]*ImportBatchRecord{},
		rows:    map[uint64][]ImportRowRecord{},
	}
	svc := NewService(&memImportFullUOW{facts: facts, keywords: keywords, imports: imports}, fixedClock{now: now})
	actor := Actor{WorkspaceID: 1, UserID: 1, ActorID: "u1", Role: "owner"}

	prev, err := svc.PreviewImport(context.Background(), actor, PreviewImportInput{
		Marketplace: "US",
		Kind:        ImportKindProductMonthly,
		FileName:    "invalid.csv",
		Table: ParsedTable{
			Sheet:  "CSV",
			Source: "sellersprite",
			Rows: []RawTableRow{
				{
					Sheet:     "CSV",
					RowNumber: 2,
					Cells: map[string]string{
						"asin":       "BAD",
						"stat_month": "2026-10",
						"currency":   "USD",
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("PreviewImport failed: %v", err)
	}

	_, err = svc.ResolveImportConflicts(context.Background(), actor, "US", prev.BatchID, prev.PreviewToken, []ConflictResolutionInput{
		{RowNumber: 2, Choice: "skip_empty_row"},
	})
	var de *domain.Error
	if !errors.As(err, &de) || de.Code != domain.CodeInvalidArgument {
		t.Fatalf("expected InvalidArgument when skipping non-empty error row, got %v", err)
	}
}

func TestEmptyMetricRowDiagnosticAndBatchSkip(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	facts := &memImportFactRepo{
		products: map[string]ProductFact{},
		monthly:  map[ProductMonthlyKey]ProductMonthlyFact{},
	}
	keywords := &memImportKeywordRepo{
		keywords: map[string]KeywordFact{},
		monthly:  map[KeywordMonthlyKey]KeywordMonthlyFact{},
	}
	imports := &memImportRepo{
		batches: map[uint64]*ImportBatchRecord{},
		rows:    map[uint64][]ImportRowRecord{},
	}
	svc := NewService(&memImportFullUOW{facts: facts, keywords: keywords, imports: imports}, fixedClock{now: now})
	actor := Actor{WorkspaceID: 1, UserID: 1, ActorID: "u1", Role: "owner"}

	prev, err := svc.PreviewImport(context.Background(), actor, PreviewImportInput{
		Marketplace: "US",
		Kind:        ImportKindProductMonthly,
		FileName:    "diag.csv",
		Table: ParsedTable{
			Sheet:  "CSV",
			Source: "sellersprite",
			Rows: []RawTableRow{
				{
					Sheet:     "CSV",
					RowNumber: 2,
					Cells: map[string]string{
						"asin":            "B0DIAG0001",
						"stat_month":      "2026-09",
						"currency":        "USD",
						"monthly_sales":   "--",
						"monthly_revenue": "",
					},
				},
				{
					Sheet:     "CSV",
					RowNumber: 3,
					Cells: map[string]string{
						"asin":           "B0DIAG0001",
						"stat_month":     "2026-10",
						"currency":       "USD",
						"monthly_sales":  "",
						"unexpected_col": "420",
					},
				},
				{
					Sheet:     "CSV",
					RowNumber: 4,
					Cells: map[string]string{
						"asin":       "B0DIAG0001",
						"stat_month": "2026-11",
						"currency":   "USD",
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("PreviewImport failed: %v", err)
	}

	dto, err := svc.GetImportPreview(context.Background(), actor, "US", prev.BatchID, 1, 100)
	if err != nil {
		t.Fatalf("GetImportPreview failed: %v", err)
	}
	if dto.ErrorCount != 3 || len(dto.Rows) != 3 {
		t.Fatalf("expected 3 error rows, got count=%d len=%d", dto.ErrorCount, len(dto.Rows))
	}

	type parsedNorm struct {
		RawCells        map[string]string  `json:"raw_cells"`
		EmptyDiagnostic errorRowDiagnostic `json:"empty_diagnostic"`
	}
	wantVerdicts := []string{"confirmed_empty", "unmapped_non_empty", "no_metric_columns"}
	for i, want := range wantVerdicts {
		var p parsedNorm
		if err := json.Unmarshal(dto.Rows[i].NormalizedJSON, &p); err != nil {
			t.Fatalf("row %d unmarshal normalized_json: %v", i, err)
		}
		if p.EmptyDiagnostic.Verdict != want {
			t.Fatalf("row %d verdict = %q, want %q (diag=%+v)", i, p.EmptyDiagnostic.Verdict, want, p.EmptyDiagnostic)
		}
		if len(p.RawCells) == 0 {
			t.Fatalf("row %d expected raw_cells to be populated", i)
		}
	}

	// Batch skip all 3 rows in one call.
	resolved, err := svc.ResolveImportConflicts(context.Background(), actor, "US", prev.BatchID, prev.PreviewToken, []ConflictResolutionInput{
		{RowNumber: 2, Choice: "skip_empty_row"},
		{RowNumber: 3, Choice: "skip_empty_row"},
		{RowNumber: 4, Choice: "skip_empty_row"},
	})
	if err != nil {
		t.Fatalf("batch skip failed: %v", err)
	}
	if resolved.ErrorCount != 0 {
		t.Fatalf("expected ErrorCount=0 after batch skip, got %d", resolved.ErrorCount)
	}
}
