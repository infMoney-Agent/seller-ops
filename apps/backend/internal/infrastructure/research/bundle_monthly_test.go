package infrastructure

import (
	"seller-ops/backend/internal/model"
	"testing"
)

func TestImportDiffReadsIndependentParentAndChildQuantities(t *testing.T) {
	child := 10000
	m := model.ProductMonthlyMetric{MonthlySales: 26647, ChildSales: &child}
	if *listingMonthlyToSalesPtr(m) != 26647 || *childMonthlyToSalesPtr(m) != 10000 {
		t.Fatal("mixed parent and child observations")
	}
	m.ChildSales = nil
	if childMonthlyToSalesPtr(m) != nil {
		t.Fatal("unknown child quantity must remain nil")
	}
}
