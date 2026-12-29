package application

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func (r *memImportFactRepo) PatchProductValueFacts(_ context.Context, _ uint64, _, _ string, patches []ProductValueFactsPatch, _ time.Time) error {
	for _, p := range patches {
		f := r.products[p.ASIN]
		if p.AllTrafficKeywords != nil {
			f.AllTrafficKeywords = p.AllTrafficKeywords
		}
		if p.OrganicKeywords != nil {
			f.OrganicKeywords = p.OrganicKeywords
		}
		if p.AdKeywords != nil {
			f.AdKeywords = p.AdKeywords
		}
		if p.RecommendedKeywords != nil {
			f.RecommendedKeywords = p.RecommendedKeywords
		}
		r.products[p.ASIN] = f
	}
	return nil
}

func TestTrafficSourcePreviewCommit(t *testing.T) {
	const asin = "B0899DQ8H2"
	const raw = `{"child":{"asin":"B0899DQ8H2","trafficSource":{"asin":"B0899DQ8H2","marketId":1,"keywords":572,"organicKeywords":552,"adKeywords":35,"recommendedKeywords":18}}}`
	for _, scenario := range []string{"new", "update", "stale", "keep_existing", "use_incoming", "noop", "zero", "missing"} {
		t.Run(scenario, func(t *testing.T) {
			now := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
			facts := &memImportFactRepo{products: map[string]ProductFact{}, monthly: map[ProductMonthlyKey]ProductMonthlyFact{}}
			imports := &memImportRepo{batches: map[uint64]*ImportBatchRecord{}, rows: map[uint64][]ImportRowRecord{}}
			svc := NewService(&memImportUOW{facts: facts, imports: imports}, fixedClock{now: now})
			actor := Actor{WorkspaceID: 1, UserID: 1, ActorID: "u1", Role: "owner"}
			ctx := context.Background()
			total, organic, ads, rec, manual := int32(572), int32(552), int32(35), int32(18), int32(77)
			p := ProductFact{ASIN: asin, Revision: 2}
			snapshot := raw
			switch scenario {
			case "keep_existing", "use_incoming":
				p.AdKeywords = &manual
			case "noop":
				p.AllTrafficKeywords, p.OrganicKeywords, p.AdKeywords, p.RecommendedKeywords = &total, &organic, &ads, &rec
			case "zero":
				p.AdKeywords = &manual
				snapshot = `{"child":{"asin":"B0899DQ8H2","trafficSource":{"asin":"B0899DQ8H2","marketId":1,"keywords":0,"organicKeywords":0}}}`
			case "missing":
				p.AdKeywords = &manual
				snapshot = `{"child":{"asin":"B0899DQ8H2","trafficUnavailable":true}}`
			}
			if scenario != "new" {
				facts.products[asin] = p
			}
			table := ParsedTable{Sheet: "CSV", Source: "sellersprite", Rows: []RawTableRow{
				{RowNumber: 2, Cells: map[string]string{"asin": asin, "currency": "USD", "sellersprite_profile": "1", "stat_month": "", "sellersprite_snapshot": snapshot}},
			}}
			prev, err := svc.PreviewImport(ctx, actor, PreviewImportInput{Marketplace: "US", Kind: ImportKindProductMonthly, Table: table})
			if err != nil {
				t.Fatal(err)
			}
			row := imports.rows[prev.BatchID][0]
			want := map[string]string{"new": "insert", "update": "update", "stale": "update", "keep_existing": "conflict", "use_incoming": "conflict", "noop": "noop", "zero": "update", "missing": "noop"}[scenario]
			if row.Action != want || facts.products[asin].AdKeywords != p.AdKeywords {
				t.Fatalf("unexpected preview %+v", row)
			}
			if want == "conflict" {
				if _, err = svc.CommitImport(ctx, actor, "US", prev.BatchID, prev.PreviewToken); err == nil {
					t.Fatal("unresolved conflict accepted")
				}
				_, err = svc.ResolveImportConflicts(ctx, actor, "US", prev.BatchID, prev.PreviewToken, []ConflictResolutionInput{{RowNumber: 2, Choice: scenario}})
				if err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "stale" {
				p.AdKeywords = &manual
				facts.products[asin] = p
			}
			_, err = svc.CommitImport(ctx, actor, "US", prev.BatchID, prev.PreviewToken)
			got := facts.products[asin]
			if scenario == "stale" {
				if err == nil || got.AdKeywords != &manual {
					t.Fatal("concurrent edit lost")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "missing" || scenario == "zero" || scenario == "keep_existing" {
				if got.AdKeywords != &manual || (scenario == "zero" && (got.OrganicKeywords == nil || *got.OrganicKeywords != 0)) {
					t.Fatalf("lost missing or zero %+v", got)
				}
				return
			}
			if derefInt32Ptr(got.AllTrafficKeywords) != total || derefInt32Ptr(got.OrganicKeywords) != organic || derefInt32Ptr(got.AdKeywords) != ads || derefInt32Ptr(got.RecommendedKeywords) != rec {
				t.Fatalf("wrong traffic %+v", got)
			}
		})
	}
}

func TestTrafficRejectsWrongVariantMarketAndCounts(t *testing.T) {
	for _, fragment := range []string{
		`"asin":"B08FSVQ24P","marketId":1,"keywords":572`,
		`"asin":"B0899DQ8H2","marketId":2,"keywords":572`,
		`"asin":"B0899DQ8H2","marketId":1,"keywords":-1`,
		`"asin":"B0899DQ8H2","marketId":1,"keywords":1.5`,
		`"asin":"B0899DQ8H2","marketId":1,"keywords":2147483648`,
	} {
		if addTrafficFields(json.RawMessage(`{"child":{"trafficSource":{`+fragment+`}}}`), "B0899DQ8H2", map[string]any{}) {
			t.Fatal(fragment)
		}
	}
}
