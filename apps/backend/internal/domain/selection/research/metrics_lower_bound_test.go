package domain

import (
	"testing"
	"time"
)

func TestChildBoundsAggregateWithoutExactRatios(t *testing.T) {
	end := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	obs := []MonthlyObservation{}
	for i := 0; i < 24; i++ {
		v := int64(100)
		obs = append(obs, MonthlyObservation{StatMonth: end.AddDate(0, -i, 0), MonthlySales: &v})
	}
	lower := int64(150)
	obs[0].MonthlySales = &lower
	obs[0].SalesLowerBound = true
	stats := ComputeWindowStats(obs, end, 12, false)
	if stats.ValidSalesMonths != 12 || stats.AvgMonthlySales == nil || *stats.AvgMonthlySales != 104 || !stats.AvgMonthlySalesLowerBound {
		t.Fatalf("incorrect lower-bound average: %+v", stats)
	}
	if stats.YoYBP != nil || stats.PeakValleyRatioBP != nil || stats.Trend != TrendUnknown {
		t.Fatalf("bounds produced exact ratios: %+v", stats)
	}
	points := BuildMonthlySeries(obs, end, 12, end.AddDate(0, 1, 0))
	if !points[11].SalesLowerBound || points[10].SalesLowerBound {
		t.Fatal("per-month bound flags lost")
	}
	obs[0].SalesLowerBound = false
	stats = ComputeWindowStats(obs, end, 12, false)
	if stats.AvgMonthlySalesLowerBound || stats.YoYBP == nil || stats.PeakValleyRatioBP == nil {
		t.Fatal("exact-only statistics regressed")
	}
}

func TestBoundsDoNotDeriveExactPriceOrFillMissingMonths(t *testing.T) {
	end := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	sales := int64(100)
	revenue := int64(100000)
	obs := []MonthlyObservation{{StatMonth: end, MonthlySales: &sales, MonthlyRevenueMinor: &revenue, SalesLowerBound: true}}
	points := BuildMonthlySeries(obs, end, 12, end.AddDate(0, 1, 0))
	if points[11].AvgPriceMinor != nil || points[0].Sales != nil {
		t.Fatal("derived exact price from bound or filled missing month")
	}
	stats := ComputeWindowStats(obs, end, 12, false)
	if stats.ValidSalesMonths != 1 || *stats.AvgMonthlySales != 100 {
		t.Fatal("missing months counted as zero")
	}
}

func TestZeroAvgPriceDoesNotEnterPriceCurveWhileZeroSalesAndRevenueStayZero(t *testing.T) {
	end := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	zero := int64(0)
	salesPos := int64(10)
	obs := []MonthlyObservation{
		{StatMonth: end.AddDate(0, -1, 0), MonthlySales: &zero, MonthlyRevenueMinor: &zero, AvgPriceMinor: &zero},
		{StatMonth: end, MonthlySales: &salesPos, MonthlyRevenueMinor: &zero, AvgPriceMinor: &zero},
	}
	points := BuildMonthlySeries(obs, end, 2, end.AddDate(0, 1, 0))
	if points[0].Sales == nil || *points[0].Sales != 0 || points[0].RevenueMinor == nil || *points[0].RevenueMinor != 0 {
		t.Fatalf("expected real zero sales/revenue preserved, got %+v", points[0])
	}
	if points[0].AvgPriceMinor != nil {
		t.Fatalf("zero avg_price must not enter price curve, got %d", *points[0].AvgPriceMinor)
	}
	if points[1].AvgPriceMinor != nil || points[1].AvgPriceDerived {
		t.Fatalf("zero revenue must not derive fake 0 avg_price, got %+v", points[1])
	}
}
