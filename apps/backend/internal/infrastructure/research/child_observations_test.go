package infrastructure

import (
	"seller-ops/backend/internal/model"
	"testing"
)

func TestChildObservationsPreferExactAndNeverUseParent(t *testing.T) {
	lower := int64(700)
	revenue := int64(1880900)
	exact := 0
	exactRevenue := int64(0)
	m := model.ProductMonthlyMetric{MonthlySales: 2060, ChildSalesLowerBound: &lower, ChildRevenueLowerBoundMinor: &revenue}
	if got := childObservedSales(m); got == nil || *got != 700 {
		t.Fatal("child bound missing")
	}
	if got := childObservedRevenue(m); got == nil || *got != 1880900 {
		t.Fatal("child revenue bound missing")
	}
	m.ChildSales = &exact
	m.ChildRevenueMinor = &exactRevenue
	if *childObservedSales(m) != 0 || *childObservedRevenue(m) != 0 {
		t.Fatal("exact zero must win over bound")
	}
	m.ChildSales = nil
	m.ChildSalesLowerBound = nil
	m.ChildRevenueMinor = nil
	m.ChildRevenueLowerBoundMinor = nil
	if childObservedSales(m) != nil || childObservedRevenue(m) != nil {
		t.Fatal("parent facts leaked into child series")
	}
}
