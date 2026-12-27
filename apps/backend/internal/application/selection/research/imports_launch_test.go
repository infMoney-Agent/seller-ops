package application

import (
	"context"
	"testing"
	"time"
)

func TestLookupLaunchDateOnlyFillsExistingEmptyProducts(t *testing.T) {
	now := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	price := int64(1199)
	facts := &memImportFactRepo{products: map[string]ProductFact{
		"B09Q8F1XYZ": {ASIN: "B09Q8F1XYZ", PriceMinor: &price},
		"B0B96BHXBM": {ASIN: "B0B96BHXBM", LaunchDate: &now},
		"B083SCJ8G8": {ASIN: "B083SCJ8G8"},
	}}
	imports := &memImportRepo{batches: map[uint64]*ImportBatchRecord{}, rows: map[uint64][]ImportRowRecord{}}
	svc := NewService(&memImportUOW{facts: facts, imports: imports}, fixedClock{now: now})
	actor := Actor{WorkspaceID: 1, UserID: 1, ActorID: "u1", Role: "owner"}
	ctx := context.Background()
	table := ParsedTable{Sheet: "CSV", Source: "manual_csv"}
	for i, asin := range []string{"B09Q8F1XYZ", "B0B96BHXBM", "B083SCJ8G8", "B0UNKNOWN1"} {
		table.Rows = append(table.Rows, RawTableRow{RowNumber: int32(i + 2), Cells: map[string]string{
			"asin": asin, "currency": "USD", "sellersprite_available_date": "2022-08-10",
		}})
	}
	preview, err := svc.PreviewImport(ctx, actor, PreviewImportInput{Marketplace: "US", Kind: ImportKindProductProfile, Table: table})
	if err != nil {
		t.Fatal(err)
	}
	rows := imports.rows[preview.BatchID]
	if len(rows) != 4 || rows[0].Action != "update" || rows[1].Action != "noop" || rows[3].Action != "noop" {
		t.Fatalf("wrong launch preview: %+v", rows)
	}
	facts.products["B083SCJ8G8"] = ProductFact{ASIN: "B083SCJ8G8", LaunchDate: &now}
	out, err := svc.CommitImport(ctx, actor, "US", preview.BatchID, preview.PreviewToken)
	if err != nil {
		t.Fatal(err)
	}
	saved := facts.products["B09Q8F1XYZ"]
	if out.Updated != 1 || out.Unchanged != 3 || len(facts.products) != 3 || saved.PriceMinor == nil || *saved.PriceMinor != price ||
		saved.LaunchDate == nil || saved.LaunchDate.Format("2006-01-02") != "2022-08-10" ||
		saved.FieldProvenance["launch_date"].Source != sellerSpriteLaunchSource || facts.products["B083SCJ8G8"].LaunchDate != &now {
		t.Fatalf("unexpected date patch: %+v, %+v", out, saved)
	}
}
