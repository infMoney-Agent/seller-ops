package domain

import (
	"testing"

	"seller-ops/backend/internal/screening/data"
)

func baseProfitInputs() Object {
	return Object{
		"sale_price_usd": "19.99", "discount_usd": "0",
		"purchase_cny": "18", "packaging_cny": "2", "freight_cny": "8", "other_landed_cny": "0",
		"fx_cny_per_usd": "7.20", "commission_rate": "0.15", "fba_fee_usd": "4.00", "storage_usd": "0.10",
		"ad_rate": "0.10", "return_rate": "0.03", "loss_per_return_usd": "12", "other_usd": "0", "monthly_units": 100,
	}
}

func TestProfitExact(t *testing.T) {
	out, e := calculate(baseProfitInputs())
	if e != nil {
		t.Fatal(e)
	}
	if out["profit_usd"] != "6.64" || out["monthly_profit_usd"] != "664.36" || out["margin"] != "0.332347" {
		t.Fatalf("unexpected output: %#v", out)
	}
}

func TestProfitBoundaries(t *testing.T) {
	in := baseProfitInputs()
	delete(in, "purchase_cny")
	out, e := calculate(in)
	if e != nil || out["state"] != "incomplete" {
		t.Fatal(out, e)
	}
	in = baseProfitInputs()
	in["commission_rate"] = "1.1"
	if _, e = calculate(in); e == nil {
		t.Fatal("invalid rate accepted")
	}
	in = baseProfitInputs()
	in["purchase_cny"] = "0"
	in["packaging_cny"] = "0"
	in["freight_cny"] = "0"
	in["commission_rate"] = "1"
	out, e = calculate(in)
	if e != nil || out["roi"] != nil || out["break_even_price_usd"] != nil {
		t.Fatal(out, e)
	}
	in = baseProfitInputs()
	in["fx_cny_per_usd"] = "0"
	if _, e = calculate(in); e == nil {
		t.Fatal("zero FX accepted")
	}
	in = baseProfitInputs()
	in["discount_usd"] = "20"
	if _, e = calculate(in); e == nil {
		t.Fatal("negative net price accepted")
	}
}

func TestRuleBoundaries(t *testing.T) {
	cfg := Object{"exclusion_patterns": Object{"电器或电池": `\belectric\b|battery|rechargeable`, "化学制剂或含配方套装": `\bsoap\b`}}
	if e := validatePolicy(cfg); e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct{ title, want string }{
		{"vacuum storage bags with hand pump", "passed"},
		{"vacuum storage bags with electric pump", "excluded"},
		{"vacuum storage bags with pump", "insufficient"},
		{"non-electric storage bags with manual pump", "passed"},
		{"empty soap dispenser", "passed"},
		{"electric toothbrush replacement heads", "passed"},
	} {
		out := classify(Object{"asin": "B000000001", "title": tc.title}, cfg)
		if out["decision"] != tc.want {
			t.Errorf("%s: %v", tc.title, out)
		}
	}
	if e := validatePolicy(Object{"exclusion_patterns": Object{"invalid": "("}}); e == nil {
		t.Fatal("unsupported expression accepted")
	}
}

func TestDefaultPolicyRegression(t *testing.T) {
	config := decodeObject(data.DefaultPolicy)
	if e := validatePolicy(config); e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct{ title, want string }{
		{"220V Electric Aquarium Air Pump", "excluded"},
		{"Replacement filter bags compatible with electric vacuum", "passed"},
		{"Grow light stand bracket only", "passed"},
		{"Pool chlorine tablets", "excluded"},
		{"Empty chlorine tablet dispenser", "passed"},
		{"Unscented cotton cloth", "passed"},
		{"Medical first aid gel", "excluded"},
	} {
		result := classify(Object{"asin": "B000000001", "title": tc.title}, config)
		if result["decision"] != tc.want {
			t.Errorf("%s: %#v", tc.title, result)
		}
	}
}

func TestChildSalesThreshold(t *testing.T) {
	for _, tc := range []struct {
		scope, kind string
		sales       any
		want        string
	}{
		{"child", "lower_bound", 1000, "insufficient"},
		{"child", "lower_bound", 2000, "passed"},
		{"unknown", "missing", 9000, "insufficient"},
		{"child", "reported", 1000, "excluded"},
		{"child", "single_variant_estimate", 1000, "insufficient"},
		{"child", "single_variant_estimate", 2000, "insufficient"},
	} {
		p := Object{"asin": "B000000001", "title": "manual tool", "sales_scope": tc.scope, "sales_quantity_kind": tc.kind, "monthly_sales": tc.sales}
		out := classify(p, Object{"child_sales_min": 1500})
		if out["decision"] != tc.want {
			t.Fatal(tc, out)
		}
	}
}
