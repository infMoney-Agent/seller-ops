package screening

import (
	"net/url"
	"seller-ops/backend/internal/model"
	"testing"
)

func TestLazyFamilyDetails(t *testing.T) {
	ctx, s, a, ws := reviewFixture(t)
	rows := []model.ScreeningItem{}
	for n := 1; n <= 4; n++ {
		rows = append(rows, reviewItem(ws, n, "B0LARGEFAM", "approved", "Root:Example", 100-n))
	}
	seedScreeningItems(t, s.gormStore.DB(), rows)
	for _, merged := range []string{"false", "true"} {
		value, err := s.gormProductsUsecase(ctx, a, url.Values{"show_merged": {merged}, "include_family_items": {"0"}})
		if err != nil {
			t.Fatal(err)
		}
		items := value.(Object)["items"].([]Object)
		if len(items) == 0 {
			t.Fatal("missing products")
		}
		for _, obj := range items {
			if _, ok := obj["family_items"]; ok || integer(obj["family_count"]) != 4 || len(obj["family_member_ids"].([]string)) != 4 {
				t.Fatal("missing selection IDs or unexpectedly embedded details")
			}
		}
	}
	data, err := s.gormProfitProductsUsecase(ctx, a, url.Values{"group_by_parent": {"true"}, "include_family_items": {"0"}})
	if err != nil {
		t.Fatal(err)
	}
	groups := data.(Object)["items"].([]Object)
	if len(groups) != 1 || integer(groups[0]["family_count"]) != 4 {
		t.Fatal("profit grouping")
	}
	if _, ok := groups[0]["family_items"]; ok {
		t.Fatal("profit children loaded before expansion")
	}
	children, err := s.gormProfitProductsUsecase(ctx, a, url.Values{"group_by_parent": {"false"}, "include_family_items": {"0"}, "family_product_id": {str(groups[0]["id"])}})
	if err != nil {
		t.Fatal(err)
	}
	if len(children.(Object)["items"].([]Object)) != 3 {
		t.Fatal("profit expansion missing members")
	}
}
