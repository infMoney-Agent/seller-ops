package marketdata

import (
	"encoding/json"
	"testing"

	"gorm.io/datatypes"
	"seller-ops/backend/internal/model"
)

func TestExtractSellerMeta(t *testing.T) {
	t.Run("extracts trimmed region and name", func(t *testing.T) {
		region, name := extractSellerMeta([]byte(`{"seller_region":" CN ","seller_name":" Shenzhen Co "}`))
		if region == nil || *region != "CN" {
			t.Fatalf("expected seller_region CN, got %v", region)
		}
		if name == nil || *name != "Shenzhen Co" {
			t.Fatalf("expected seller_name Shenzhen Co, got %v", name)
		}
	})

	t.Run("short-circuits when seller_ key absent", func(t *testing.T) {
		region, name := extractSellerMeta([]byte(`{"brand":"Acme","category":"Home"}`))
		if region != nil || name != nil {
			t.Fatalf("expected nil seller meta, got region=%v name=%v", region, name)
		}
	})

	t.Run("handles empty or malformed json gracefully", func(t *testing.T) {
		for _, raw := range [][]byte{nil, []byte(""), []byte(`{"seller_region":`)} {
			region, name := extractSellerMeta(raw)
			if region != nil || name != nil {
				t.Fatalf("expected nil for %q, got region=%v name=%v", string(raw), region, name)
			}
		}
	})

	t.Run("toProductFact populates seller fields from SourceData", func(t *testing.T) {
		pf := toProductFact(model.Product{
			ASIN:       "B08Y57DMLF",
			Currency:   "USD",
			SourceData: datatypes.JSON(`{"seller_region":"US","seller_name":"CleanHome LLC"}`),
		})
		if pf.SellerRegion == nil || *pf.SellerRegion != "US" {
			t.Fatalf("expected SellerRegion US, got %v", pf.SellerRegion)
		}
		if pf.SellerName == nil || *pf.SellerName != "CleanHome LLC" {
			t.Fatalf("expected SellerName CleanHome LLC, got %v", pf.SellerName)
		}
	})
}

func TestMergeSellerMetaIntoSourceData(t *testing.T) {
	strPtr := func(s string) *string { return &s }

	t.Run("preserves existing keys and merges seller fields", func(t *testing.T) {
		existing := []byte(`{"brand":"Acme","monthly_sales":120}`)
		merged, ok := mergeSellerMetaIntoSourceData(existing, strPtr(" CN "), strPtr(" Shenzhen Co "))
		if !ok {
			t.Fatalf("expected changed=true")
		}
		var out map[string]any
		if err := json.Unmarshal(merged, &out); err != nil {
			t.Fatalf("unmarshal merged: %v", err)
		}
		if out["brand"] != "Acme" || out["seller_region"] != "CN" || out["seller_name"] != "Shenzhen Co" {
			t.Fatalf("unexpected merged payload: %v", out)
		}
	})

	t.Run("returns unchanged when values match or are empty", func(t *testing.T) {
		existing := []byte(`{"seller_region":"HK","seller_name":"HK Trading"}`)
		if _, ok := mergeSellerMetaIntoSourceData(existing, strPtr("HK"), strPtr("HK Trading")); ok {
			t.Fatalf("expected changed=false when unchanged")
		}
		if _, ok := mergeSellerMetaIntoSourceData(existing, nil, nil); ok {
			t.Fatalf("expected changed=false when nil")
		}
	})
}
