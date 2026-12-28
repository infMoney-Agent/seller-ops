package infrastructure

import (
	"testing"

	spreadsheetacl "seller-ops/backend/internal/infrastructure/acl/spreadsheet"
)

func TestChildSalesKinds(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		kind  string
		value int64
	}{
		{"50,000+", "lower_bound", 50000},
		{"10000", "lower_bound", 10000},
		{"0", "lower_bound", 0},
		{"—", "missing", 0},
	} {
		n, err := spreadsheetacl.NormalizeRow(Object{"ASIN": "B000000001", "商品标题": "manual tool", "父ASIN": "PARENT0001", "月销量": "68329", "子体销量": tc.raw}, Object{})
		if len(err) > 0 || n["sales_quantity_kind"] != tc.kind {
			t.Fatal(tc, n, err)
		}
		if tc.kind != "missing" && integer(n["monthly_sales"]) != tc.value {
			t.Fatal(n)
		}
	}
}

func TestExtractScreeningMonthlySalesFieldsSeparation(t *testing.T) {
	t.Run("parent and child columns stay separate and preserve lower bound", func(t *testing.T) {
		n, errs := spreadsheetacl.NormalizeRow(Object{
			"ASIN":     "B0B96BHXBM",
			"商品标题":     "test item",
			"父ASIN":    "B0PARENT01",
			"月销量":      "17,075",
			"月销售额($)":  "168,530.25",
			"子体销量":     "9,000+",
			"子体销售额($)": "$88,830.00+",
		}, Object{})
		if len(errs) > 0 {
			t.Fatalf("unexpected normalize errors: %v", errs)
		}
		got := extractScreeningMonthlySalesFields(n, str(n["sales_scope"]))
		if got.ParentMonthlySales != 17075 {
			t.Fatalf("expected parent sales 17075, got %d", got.ParentMonthlySales)
		}
		if got.ParentMonthlyRevenue == nil || *got.ParentMonthlyRevenue != 16853025 {
			t.Fatalf("expected parent revenue 16853025, got %v", got.ParentMonthlyRevenue)
		}
		if got.ChildSales == nil || *got.ChildSales != 9000 || !got.ChildSalesIsLowerBound {
			t.Fatalf("expected child sales 9000 lower_bound=true, got sales=%v lb=%v", got.ChildSales, got.ChildSalesIsLowerBound)
		}
		if got.ChildRevenueMinor == nil || *got.ChildRevenueMinor != 8883000 || !got.ChildRevenueIsLowerBound {
			t.Fatalf("expected child revenue 8883000 lower_bound=true, got rev=%v lb=%v", got.ChildRevenueMinor, got.ChildRevenueIsLowerBound)
		}
	})

	t.Run("single variant self-parent estimate does not pollute child_sales", func(t *testing.T) {
		n, errs := spreadsheetacl.NormalizeRow(Object{
			"ASIN":   "B0B96BHXBM",
			"商品标题":   "single variant item",
			"父ASIN":  "B0B96BHXBM",
			"变体数":    "1",
			"月销量":    "17,075",
			"月销售额":   "168,530.00",
		}, Object{})
		if len(errs) > 0 {
			t.Fatalf("unexpected normalize errors: %v", errs)
		}
		got := extractScreeningMonthlySalesFields(n, str(n["sales_scope"]))
		if got.ParentMonthlySales != 17075 {
			t.Fatalf("expected parent sales 17075, got %d", got.ParentMonthlySales)
		}
		if got.ChildSales != nil || got.ChildSalesIsLowerBound {
			t.Fatalf("expected nil child sales for single_variant_estimate, got sales=%v lb=%v", got.ChildSales, got.ChildSalesIsLowerBound)
		}
		if got.ChildRevenueMinor != nil || got.ChildRevenueIsLowerBound {
			t.Fatalf("expected nil child revenue for single_variant_estimate, got rev=%v lb=%v", got.ChildRevenueMinor, got.ChildRevenueIsLowerBound)
		}
	})

	t.Run("child-only row does not leak into parent monthly_sales", func(t *testing.T) {
		n, errs := spreadsheetacl.NormalizeRow(Object{
			"ASIN":   "B0B96BHXBM",
			"商品标题":   "child only item",
			"父ASIN":  "B0PARENT01",
			"子体销量":   "8,000+",
			"子体销售额":  "81,520.00",
		}, Object{})
		if len(errs) > 0 {
			t.Fatalf("unexpected normalize errors: %v", errs)
		}
		got := extractScreeningMonthlySalesFields(n, str(n["sales_scope"]))
		if got.ParentMonthlySales != 0 {
			t.Fatalf("expected parent sales 0 for child-only row, got %d", got.ParentMonthlySales)
		}
		if got.ChildSales == nil || *got.ChildSales != 8000 || !got.ChildSalesIsLowerBound {
			t.Fatalf("expected child sales 8000 lower_bound=true, got sales=%v lb=%v", got.ChildSales, got.ChildSalesIsLowerBound)
		}
		if got.ChildRevenueMinor == nil || *got.ChildRevenueMinor != 8152000 || !got.ChildRevenueIsLowerBound {
			t.Fatalf("expected child revenue 8152000 lower_bound=true, got rev=%v lb=%v", got.ChildRevenueMinor, got.ChildRevenueIsLowerBound)
		}
	})

	t.Run("explicit exact child sales keeps lower_bound false", func(t *testing.T) {
		n, errs := spreadsheetacl.NormalizeRow(Object{
			"ASIN":  "B0B96BHXBM",
			"商品标题":  "exact child item",
			"父ASIN": "B0PARENT01",
			"月销量":   "2,000",
			"子体月销量": "850",
		}, Object{})
		if len(errs) > 0 {
			t.Fatalf("unexpected normalize errors: %v", errs)
		}
		got := extractScreeningMonthlySalesFields(n, str(n["sales_scope"]))
		if got.ParentMonthlySales != 2000 {
			t.Fatalf("expected parent sales 2000, got %d", got.ParentMonthlySales)
		}
		if got.ChildSales == nil || *got.ChildSales != 850 || got.ChildSalesIsLowerBound {
			t.Fatalf("expected exact child sales 850 lower_bound=false, got sales=%v lb=%v", got.ChildSales, got.ChildSalesIsLowerBound)
		}
	})
}
