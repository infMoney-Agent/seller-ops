package application

import (
	"context"
	"testing"
	"time"
)

func TestProductProfileImportImageURLFillAndPreserve(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	existingImg := "https://m.media-amazon.com/images/I/existing.jpg"
	facts := &memImportFactRepo{
		products: map[string]ProductFact{
			"B0EXIST001": {
				WorkspaceID: 1,
				Marketplace: "US",
				ASIN:        "B0EXIST001",
				ImageURL:    &existingImg,
				FieldProvenance: map[string]FieldProvenanceEntry{
					"image_url": {Source: "amazon_page", SourceAsOf: &now},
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
		FileSHA256:  "sha-img-1",
		Table: ParsedTable{
			Sheet:   "CSV",
			Headers: []string{"asin", "title", "image_url", "currency", "source_as_of"},
			Source:  "sellersprite",
			Rows: []RawTableRow{
				{
					Sheet:     "CSV",
					RowNumber: 2,
					Cells: map[string]string{
						"asin":         "B0NEWIMG01",
						"title":        "New Product",
						"image_url":    "https://m.media-amazon.com/images/I/new.jpg",
						"currency":     "USD",
						"source_as_of": "2026-12-19T12:00:00Z",
					},
				},
				{
					Sheet:     "CSV",
					RowNumber: 3,
					Cells: map[string]string{
						"asin":         "B0EXIST001",
						"image_url":    "https://m.media-amazon.com/images/I/other.jpg",
						"currency":     "USD",
						"source_as_of": "2026-12-19T12:00:00Z",
					},
				},
				{
					Sheet:     "CSV",
					RowNumber: 4,
					Cells: map[string]string{
						"asin":         "B0BADIMG01",
						"image_url":    "http://insecure.example.com/a.jpg",
						"currency":     "USD",
						"source_as_of": "2026-12-19T12:00:00Z",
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
	if len(rows) != 3 {
		t.Fatalf("expected 3 preview rows, got %d", len(rows))
	}
	if rows[0].Action != "insert" {
		t.Fatalf("expected row 0 insert, got %s (%s)", rows[0].Action, string(rows[0].IssuesJSON))
	}
	if rows[1].Action != "noop" {
		t.Fatalf("expected row 1 noop (preserve existing image_url without conflict), got %s (%s)", rows[1].Action, string(rows[1].IssuesJSON))
	}
	if rows[2].Action != "error" {
		t.Fatalf("expected row 2 error for non-https image_url, got %s (%s)", rows[2].Action, string(rows[2].IssuesJSON))
	}

	commitPreview, err := svc.PreviewImport(context.Background(), actor, PreviewImportInput{
		Marketplace: "US",
		Kind:        ImportKindProductProfile,
		FileName:    "profile-valid.csv",
		FileSHA256:  "sha-img-2",
		Table: ParsedTable{
			Sheet:   "CSV",
			Headers: []string{"asin", "title", "image_url", "currency", "source_as_of"},
			Source:  "sellersprite",
			Rows: []RawTableRow{
				{
					Sheet:     "CSV",
					RowNumber: 2,
					Cells: map[string]string{
						"asin":         "B0NEWIMG01",
						"title":        "New Product",
						"image_url":    "https://m.media-amazon.com/images/I/new.jpg",
						"currency":     "USD",
						"source_as_of": "2026-12-19T12:00:00Z",
					},
				},
				{
					Sheet:     "CSV",
					RowNumber: 3,
					Cells: map[string]string{
						"asin":         "B0EXIST001",
						"image_url":    "https://m.media-amazon.com/images/I/other.jpg",
						"currency":     "USD",
						"source_as_of": "2026-12-19T12:00:00Z",
					},
				},
			},
			ColumnMap:  map[string]string{},
			AllowClear: map[string]bool{},
		},
	})
	if err != nil {
		t.Fatalf("PreviewImport valid error: %v", err)
	}
	if _, err := svc.CommitImport(context.Background(), actor, "US", commitPreview.BatchID, commitPreview.PreviewToken); err != nil {
		t.Fatalf("CommitImport error: %v", err)
	}

	newFact := facts.products["B0NEWIMG01"]
	if newFact.ImageURL == nil || *newFact.ImageURL != "https://m.media-amazon.com/images/I/new.jpg" {
		t.Fatalf("expected B0NEWIMG01 image_url filled, got %v", newFact.ImageURL)
	}
	existingFact := facts.products["B0EXIST001"]
	if existingFact.ImageURL == nil || *existingFact.ImageURL != existingImg {
		t.Fatalf("expected B0EXIST001 existing image_url preserved, got %v", existingFact.ImageURL)
	}
}
