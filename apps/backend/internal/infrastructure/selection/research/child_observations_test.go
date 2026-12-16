package infrastructure

import (
	"seller-ops/backend/internal/model"
	"testing"
)

func TestChildObservationsNeverUseParentAndRespectLowerBoundFlag(t *testing.T) {
	lower := 700
	revenue := int64(1880900)
	m := model.ProductMonthlyMetric{
		MonthlySales:             2060,
		ChildSales:               &lower,
		ChildSalesIsLowerBound:   true,
		ChildRevenueMinor:        &revenue,
		ChildRevenueIsLowerBound: true,
	}
	if got := childMonthlyToSalesPtr(m); got == nil || *got != 700 {
		t.Fatal("unified child sales missing")
	}
	if !(m.ChildSales != nil && m.ChildSalesIsLowerBound) {
		t.Fatal("lower bound flag missing")
	}
	zero := 0
	m.ChildSales = &zero
	m.ChildSalesIsLowerBound = false
	if got := childMonthlyToSalesPtr(m); got == nil || *got != 0 {
		t.Fatal("exact zero must be preserved")
	}
	m.ChildSales = nil
	m.ChildRevenueMinor = nil
	if childMonthlyToSalesPtr(m) != nil {
		t.Fatal("parent facts leaked into child series")
	}
}
