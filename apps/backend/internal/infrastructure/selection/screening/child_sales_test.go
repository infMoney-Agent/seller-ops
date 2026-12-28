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
			"ASIN":  "B0B96BHXBM",
			"商品标题":  "single variant item",
			"父ASIN": "B0B96BHXBM",
			"变体数":   "1",
			"月销量":   "17,075",
			"月销售额":  "168,530.00",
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
			"ASIN":  "B0B96BHXBM",
			"商品标题":  "child only item",
			"父ASIN": "B0PARENT01",
			"子体销量":  "8,000+",
			"子体销售额": "81,520.00",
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
		if got.ChildRevenueMinor == nil || *got.ChildRevenueMinor != 8152000 || got.ChildRevenueIsLowerBound {
			t.Fatalf("expected child revenue 8152000 lower_bound=false, got rev=%v lb=%v", got.ChildRevenueMinor, got.ChildRevenueIsLowerBound)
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

func TestScreeningMetricScopes(t *testing.T) {
	for _, tc := range []struct {
		name                                 string
		row                                  Object
		parent, child, revenue, childRevenue int
		bound, revenueBound                  bool
	}{
		{"明确子体", Object{"销量口径": "子体", "月销量": "85", "月销售额": "68.00"}, 0, 85, -1, 6800, false, false},
		{"通用列销量下限", Object{"销量口径": "子体", "月销量": "85+", "月销售额": "68.00"}, 0, 85, -1, 6800, true, false},
		{"通用列金额下限", Object{"销量口径": "子体", "月销量": "85", "月销售额": "68.00+"}, 0, 85, -1, 6800, false, true},
		{"默认父体", Object{"月销量": "85", "月销售额": "68.00"}, 85, -1, 6800, -1, false, false},
		{"仅金额下限", Object{"子体月销量": "35", "子体销售额": "12.30+"}, 0, 35, -1, 1230, false, true},
		{"独立父体字段", Object{"父体月销量": "100", "父体月销售额($)": "50", "销量口径": "child", "月销量": "35", "月销售额": "12.30"}, 100, 35, 5000, 1230, false, false},
		{"单变体实测", Object{"变体数": "1", "父ASIN": "B0B96BHXBM", "月销量": "80", "子ASIN月销量": "35+", "月销售额": "68.00"}, 80, 35, 6800, -1, true, false},
		{"单变体无父体列", Object{"变体数": "1", "父ASIN": "B0B96BHXBM", "子体月销量": "35"}, 0, 35, -1, -1, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.row["ASIN"] = "B0B96BHXBM"
			tc.row["商品标题"] = "Test"
			if tc.row["父ASIN"] == nil {
				tc.row["父ASIN"] = "B0PARENT01"
			}
			n, errs := spreadsheetacl.NormalizeRow(tc.row, Object{})
			if len(errs) > 0 {
				t.Fatal(errs)
			}
			got := extractScreeningMonthlySalesFields(n, str(n["sales_scope"]))
			child, rev, cr := -1, -1, -1
			if got.ChildSales != nil {
				child = *got.ChildSales
			}
			if got.ParentMonthlyRevenue != nil {
				rev = int(*got.ParentMonthlyRevenue)
			}
			if got.ChildRevenueMinor != nil {
				cr = int(*got.ChildRevenueMinor)
			}
			if got.ParentMonthlySales != tc.parent || child != tc.child || rev != tc.revenue || cr != tc.childRevenue || got.ChildSalesIsLowerBound != tc.bound || got.ChildRevenueIsLowerBound != tc.revenueBound {
				t.Fatalf("销量=%d/%d 金额=%d/%d 下限=%t/%t", got.ParentMonthlySales, child, rev, cr, got.ChildSalesIsLowerBound, got.ChildRevenueIsLowerBound)
			}
		})
	}
}
