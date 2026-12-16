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
