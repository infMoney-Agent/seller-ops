package screening

import (
	"net/url"
	"seller-ops/backend/internal/model"
	"testing"
)

func TestTrademarkFilters(t *testing.T) {
	for _, v := range []string{"01", "21", "34", "pending", ""} {
		if e := validateFilters(url.Values{"trademark": {v}}); e != nil {
			t.Fatal(v, e)
		}
	}
	for _, v := range []string{"00", "35", "21 OR 1=1", "1", "%"} {
		if e := validateFilters(url.Values{"trademark": {v}}); e == nil {
			t.Fatal("accepted", v)
		}
	}
}
func TestTrademarkFacets(t *testing.T) {
	rows := []Object{{"label": "第21类（初判）", "count": int64(4)}, {"label": "多类待核实（第08类／第21类／第21类）", "count": int64(2)}, {"label": "", "count": int64(3)}}
	out := trademarkFacets(rows)
	if len(out) != 3 || out[0]["value"] != "08" || out[0]["count"] != int64(2) || out[1]["count"] != int64(6) || out[2]["value"] != "pending" || out[2]["count"] != int64(5) {
		t.Fatal(out)
	}
}

func TestGORMTrademarkOptionsAndFiltering(t *testing.T) {
	ctx, s, a, ws := reviewFixture(t)
	rows := []model.ScreeningItem{
		{
			WorkspaceID: ws, ASIN: "B0TM000001", ManualStatus: "pending", MachineResult: "passed",
			SourceData: encoded(Object{"specs": Object{"trademark_class": "第26类（初判）"}}),
		},
		{
			WorkspaceID: ws, ASIN: "B0TM000002", ManualStatus: "pending", MachineResult: "passed",
			SourceData: encoded(Object{"specs": Object{"legacy_site_snapshot": Object{"p": Object{"trademark_class": "第26类"}}}}),
		},
		{
			WorkspaceID: ws, ASIN: "B0TM000003", ManualStatus: "pending", MachineResult: "passed",
			SourceData: encoded(Object{"specs": Object{"trademark_class": "多类待核实（第08类／第26类）"}}),
		},
		{
			WorkspaceID: ws, ASIN: "B0TM000004", ManualStatus: "pending", MachineResult: "passed",
			SourceData: encoded(Object{"specs": Object{}}),
		},
		{
			WorkspaceID: ws, ASIN: "B0TM000005", BrandCategory: "第21类", ManualStatus: "pending", MachineResult: "passed",
			SourceData: encoded(Object{"specs": Object{}}),
		},
	}
	if err := s.gormStore.DB().Create(&rows).Error; err != nil {
		t.Fatal(err)
	}

	optRaw, err := s.trademarkOptionsUsecase(ctx, a, url.Values{})
	if err != nil {
		t.Fatal(err)
	}
	optItems := optRaw.(Object)["items"].([]Object)
	got := map[string]int64{}
	for _, it := range optItems {
		got[str(it["value"])] = integer(it["count"])
	}
	if got["08"] != 1 || got["21"] != 1 || got["26"] != 3 || got["pending"] != 2 || len(got) != 4 {
		t.Fatalf("unexpected trademark options: %+v", optItems)
	}

	for _, merged := range []string{"false", "true"} {
		resRaw, err := s.gormProductsUsecase(ctx, a, url.Values{"trademark": {"26"}, "show_merged": {merged}})
		if err != nil {
			t.Fatal(err)
		}
		res := resRaw.(Object)
		if integer(res["total"]) != 3 {
			t.Fatalf("show_merged=%s trademark=26 expected total=3, got %v", merged, res["total"])
		}
	}

	pendingRaw, err := s.gormProductsUsecase(ctx, a, url.Values{"trademark": {"pending"}})
	if err != nil {
		t.Fatal(err)
	}
	if integer(pendingRaw.(Object)["total"]) != 2 {
		t.Fatalf("trademark=pending expected total=2, got %v", pendingRaw.(Object)["total"])
	}

	summaryRaw, err := s.gormSummaryUsecase(ctx, a, url.Values{"trademark": {"26"}})
	if err != nil {
		t.Fatal(err)
	}
	if integer(summaryRaw.(Object)["products"]) != 3 {
		t.Fatalf("summary trademark=26 expected products=3, got %v", summaryRaw.(Object)["products"])
	}
}
