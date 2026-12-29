package marketdata

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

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

func TestBuildBatchValueFactsUpdateSQL(t *testing.T) {
	now := time.Date(2026, 12, 29, 1, 0, 0, 0, time.UTC)
	items := []preparedValueFactsPatch{
		{
			asin: "B001",
			cols: map[string]any{
				"size_spec": "16 x 14.5 in",
				"pack_qty":  3,
			},
		},
		{
			asin: "B002",
			cols: map[string]any{
				"size_spec": nil,
				"material":  "棉质",
			},
		},
	}

	sqlStr, args := buildBatchValueFactsUpdateSQL(42, "US", items, now)

	expectedSnippets := []string{
		"UPDATE `products` SET `research_updated_at` = ?",
		"`size_spec` = CASE `asin` WHEN ? THEN ? WHEN ? THEN NULL ELSE `size_spec` END",
		"`material` = CASE `asin` WHEN ? THEN ? ELSE `material` END",
		"`pack_qty` = CASE `asin` WHEN ? THEN ? ELSE `pack_qty` END",
		"WHERE `workspace_id` = ? AND `marketplace` = ? AND `asin` IN (?, ?) AND `deleted_at` IS NULL",
	}
	for _, snippet := range expectedSnippets {
		if !strings.Contains(sqlStr, snippet) {
			t.Fatalf("expected SQL to contain %q, got:\n%s", snippet, sqlStr)
		}
	}
	if strings.Contains(sqlStr, "latest_sales") {
		t.Fatalf("unexpected untouched column in SQL: %s", sqlStr)
	}

	// now, B001, "16 x 14.5 in", B002, B002, "棉质", B001, 3, 42, "US", B001, B002 => 12 args
	if len(args) != 12 {
		t.Fatalf("expected 12 args, got %d: %#v", len(args), args)
	}
	if args[0] != now || args[1] != "B001" || args[2] != "16 x 14.5 in" || args[3] != "B002" {
		t.Fatalf("unexpected leading args: %#v", args[:4])
	}
	if args[8] != uint64(42) || args[9] != "US" || args[10] != "B001" || args[11] != "B002" {
		t.Fatalf("unexpected trailing args: %#v", args[8:])
	}
}
