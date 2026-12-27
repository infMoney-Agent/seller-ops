package application

import (
	"context"
	"testing"
	"time"
)

func TestProductProfileImportSellerRegionFillAndPreserve(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	existingRegion := "HK"
	facts := &memImportFactRepo{
		products: map[string]ProductFact{
			"B0EXIST001": {
				WorkspaceID:  1,
				Marketplace:  "US",
				ASIN:         "B0EXIST001",
				SellerRegion: &existingRegion,
				FieldProvenance: map[string]FieldProvenanceEntry{
					"seller_region": {Source: "amazon_extension", SourceAsOf: &now},
				},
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

	preview, err := svc.PreviewImport(context.Background(), actor, PreviewImportInput{
		Marketplace: "US",
		Kind:        ImportKindProductProfile,
		FileName:    "profile.csv",
		FileSHA256:  "sha-seller-1",
		Table: ParsedTable{
			Sheet:   "CSV",
			Headers: []string{"asin", "title", "seller_region", "seller_name", "currency", "source_as_of"},
			Source:  "sellersprite",
			Rows: []RawTableRow{
				{
					Sheet:     "CSV",
					RowNumber: 2,
					Cells: map[string]string{
						"asin":          "B0NEWREG01",
						"title":         "New Product",
						"seller_region": "中国大陆",
						"seller_name":   "Shenzhen Toy Co",
						"currency":      "USD",
						"source_as_of":  "2026-12-22T12:00:00Z",
					},
				},
				{
					Sheet:     "CSV",
					RowNumber: 3,
					Cells: map[string]string{
						"asin":          "B0EXIST001",
						"seller_region": "CN",
						"currency":      "USD",
						"source_as_of":  "2026-12-22T12:00:00Z",
					},
				},
			},
			ColumnMap:  map[string]string{},
			AllowClear: map[string]bool{},
		},
	})
	if err != nil {
		t.Fatalf("PreviewImport error: %v", err)
	}
	rows := imports.rows[preview.BatchID]
	if len(rows) != 2 {
		t.Fatalf("expected 2 preview rows, got %d", len(rows))
	}
	if rows[0].Action != "insert" {
		t.Fatalf("expected row 0 insert, got %s (%s)", rows[0].Action, string(rows[0].IssuesJSON))
	}
	if rows[1].Action != "noop" {
		t.Fatalf("expected row 1 noop (preserve existing seller_region without conflict), got %s (%s)", rows[1].Action, string(rows[1].IssuesJSON))
	}

	commitOut, err := svc.CommitImport(context.Background(), actor, "US", preview.BatchID, preview.PreviewToken)
	if err != nil {
		t.Fatalf("CommitImport error: %v", err)
	}
	if commitOut.Inserted != 1 || commitOut.Unchanged != 1 {
		t.Fatalf("unexpected commit counts: %+v", commitOut)
	}
	savedNew := facts.products["B0NEWREG01"]
	if savedNew.SellerRegion == nil || *savedNew.SellerRegion != "CN" {
		t.Fatalf("expected normalized seller_region CN, got %v", savedNew.SellerRegion)
	}
	if savedNew.SellerName == nil || *savedNew.SellerName != "Shenzhen Toy Co" {
		t.Fatalf("expected seller_name Shenzhen Toy Co, got %v", savedNew.SellerName)
	}
	savedExist := facts.products["B0EXIST001"]
	if savedExist.SellerRegion == nil || *savedExist.SellerRegion != "HK" {
		t.Fatalf("expected existing seller_region HK preserved, got %v", savedExist.SellerRegion)
	}
}
