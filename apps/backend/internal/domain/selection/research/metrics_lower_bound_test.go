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
	if stats.YoYBP == nil || stats.PeakValleyRatioBP != nil || stats.Trend != TrendUptrend || stats.ChangeBound != "estimated" || *stats.ChangeBP != 1667 {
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

func TestRollingSalesLevels(t *testing.T) {
	end := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		now, prev int64
		bounds    int
		want      string
	}{
		{150, 100, 0, "rapid_up"}, {115, 100, 0, "up"}, {114, 100, 0, "stable"}, {86, 100, 0, "stable"}, {85, 100, 0, "down"}, {60, 100, 0, "rapid_down"},
		{150, 100, 1, "rapid_up"}, {80, 100, 1, "down"}, {80, 100, 2, "down"}, {150, 100, 3, "rapid_up"}, {100, 0, 0, "unknown"},
	} {
		var obs []MonthlyObservation
		for i := 0; i < 6; i++ {
			v := tc.now
			if i >= 3 {
				v = tc.prev
			}
			obs = append(obs, MonthlyObservation{StatMonth: end.AddDate(0, -i, 0), MonthlySales: &v, SalesLowerBound: i == 0 && tc.bounds&1 != 0 || i == 3 && tc.bounds&2 != 0})
		}
		if got := ComputeWindowStats(obs, end, 12, false); got.TrendLevel != tc.want {
			t.Errorf("%+v: %+v", tc, got)
		}
	}
}
func TestCompleteMonthsAndShortHistory(t *testing.T) {
	end := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	var obs []MonthlyObservation
	for i, v := range []int64{0, 160, 150, 140, 100, 100, 100, 100} {
		obs = append(obs, MonthlyObservation{StatMonth: end.AddDate(0, -i, 0), MonthlySales: &v, SalesLowerBound: i == 7})
	}
	if s := ComputeWindowStats(obs, end, 12, true); s.TrendLevel != "rapid_up" || s.Streak != "up" {
		t.Fatal(s)
	}
	if s := ComputeWindowStats(obs[:4], end, 12, true); s.TrendLevel != "short" || s.Streak != "up" {
		t.Fatal(s)
	}
	obs[4].MonthlySales = nil
	if s := ComputeWindowStats(obs, end, 12, true); s.TrendLevel != "unknown" {
		t.Fatal(s)
	}
}

func TestRecordedBoundDecline(t *testing.T) {
	end := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	var obs []MonthlyObservation
	for i, v := range []int64{1000, 1000, 2000, 1000, 5000, 6000, 8000, 7000, 10000} {
		obs = append(obs, MonthlyObservation{StatMonth: end.AddDate(0, -i, 0), MonthlySales: &v, SalesLowerBound: true})
	}
	for _, n := range []int{6, 3, 0} {
		for i := 0; i < 6; i++ {
			obs[i].SalesLowerBound = i < n
		}
		s := ComputeWindowStats(obs, end, 12, false)
		if s.TrendLevel != "rapid_down" || s.ChangeBP == nil || *s.ChangeBP != -6667 || (s.ChangeBound == "estimated") != (n > 0) {
			t.Fatal(s)
		}
	}
}
