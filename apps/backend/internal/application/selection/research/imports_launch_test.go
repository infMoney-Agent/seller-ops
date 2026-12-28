package application

import (
	"context"
	"encoding/json"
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

func TestSellerSpriteUnifiedProductImport(t *testing.T) {
	now := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	const asin = "B09Q8F1XYZ"
	for _, existing := range []bool{false, true} {
		product := ProductFact{ASIN: asin}
		if existing {
			product.LaunchDate = &now
		}
		facts := &memImportFactRepo{products: map[string]ProductFact{asin: product}, monthly: map[ProductMonthlyKey]ProductMonthlyFact{}}
		imports := &memImportRepo{batches: map[uint64]*ImportBatchRecord{}, rows: map[uint64][]ImportRowRecord{}}
		svc := NewService(&memImportUOW{facts: facts, imports: imports}, fixedClock{now: now})
		actor := Actor{WorkspaceID: 1, UserID: 1, ActorID: "u1", Role: "owner"}
		ctx := context.Background()
		table := ParsedTable{Sheet: "CSV", Source: "sellersprite", Rows: []RawTableRow{
			{RowNumber: 2, Cells: map[string]string{"asin": asin, "currency": "USD", "sellersprite_profile": "1", "stat_month": "", "sellersprite_available_date": "2022-08-10", "price": "11.99", "rating": "4.7", "review_count": "3960", "seller_region": "CN", "sellersprite_snapshot": `{"listing":{"asin":"B09Q8F1XYZ","brand":"Demo","variations":4,"fba":3.25},"parent":{"asin":"B09Q8F1XYZ","marketId":1},"child":{"asin":"B09Q8F1XYZ"}}`}},
			{RowNumber: 3, Cells: map[string]string{"asin": asin, "currency": "USD", "stat_month": "2026-10", "monthly_sales": "100", "child_sales": "50", "sellersprite_profile": ""}},
		}}
		preview, err := svc.PreviewImport(ctx, actor, PreviewImportInput{Marketplace: "US", Kind: ImportKindProductMonthly, Table: table})
		if err != nil {
			t.Fatal(err)
		}
		rows := imports.rows[preview.BatchID]
		if len(rows) != 2 || rows[0].Action != "update" || rows[1].Action != "insert" || facts.products[asin].PriceMinor != nil || len(facts.monthly) > 0 {
			t.Fatalf("preview %+v", rows)
		}
		var payload struct {
			Snapshot map[string]map[string]any `json:"sellersprite_snapshot"`
			Fields   map[string]any            `json:"fields"`
		}
		if json.Unmarshal(rows[0].NormalizedJSON, &payload) != nil || len(payload.Snapshot) != 3 || payload.Snapshot["listing"]["brand"] != "Demo" || payload.Fields["brand"] != nil || payload.Fields["seller_region"] != "CN" {
			t.Fatalf("bad capture %+v", payload)
		}
		out, err := svc.CommitImport(ctx, actor, "US", preview.BatchID, preview.PreviewToken)
		if err != nil {
			t.Fatal(err)
		}
		got := facts.products[asin]
		day := "2022-08-10"
		if existing {
			day = now.Format("2006-01-02")
		}
		month := facts.monthly[ProductMonthlyKey{ASIN: asin, StatMonth: "2026-10"}]
		if out.Updated != 1 || out.Inserted != 1 || got.LaunchDate == nil || got.LaunchDate.Format("2006-01-02") != day || got.PriceMinor == nil || *got.PriceMinor != 1199 || got.RatingHundredths == nil || *got.RatingHundredths != 470 || got.ReviewCount == nil || *got.ReviewCount != 3960 || month.ChildSales == nil || *month.ChildSales != 50 || month.MonthlySales == nil || *month.MonthlySales != 100 {
			t.Fatalf("unexpected facts %+v %+v", got, month)
		}
	}
}

func TestSellerSpriteSnapshotRequiresExactAsin(t *testing.T) {
	for _, raw := range []string{`{}`, `{"listing":{"asin":"B0B96BHXBM"}}`, `{"child":{"asin":"B09Q8F1XYZ","marketId":3}}`, `{"other":{"asin":"B09Q8F1XYZ"}}`} {
		if validSellerSpriteSnapshot(raw, "B09Q8F1XYZ") {
			t.Fatalf("unexpected snapshot %s", raw)
		}
	}
}
