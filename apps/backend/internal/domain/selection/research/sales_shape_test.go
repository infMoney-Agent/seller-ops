package domain

import (
	"testing"
	"time"
)

func TestSalesShape(t *testing.T) {
	end := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		want string
		v    []int64
	}{
		{"oscillating", []int64{200, 400, 600, 400, 200, 500, 700, 500, 300, 200, 300}},
		{"oscillating", []int64{500, 700, 500, 300, 200, 300}},
		{"falling", []int64{10000, 7000, 8000, 6000, 5000, 2000, 1000, 1000, 1000}},
		{"rising", []int64{100, 120, 140, 160, 180, 200, 220, 240}},
		{"falling", []int64{240, 220, 200, 180, 160, 140, 120, 100}},
		{"uneven_up", []int64{100, 200, 140, 240, 180, 280, 220, 320}},
		{"uneven_down", []int64{320, 220, 280, 180, 240, 140, 200, 100}},
		{"steady", []int64{100, 103, 99, 102, 101, 100, 98, 100}},
	} {
		var obs []MonthlyObservation
		for i, v := range tc.v {
			obs = append(obs, MonthlyObservation{StatMonth: end.AddDate(0, i-len(tc.v)+1, 0), MonthlySales: &v, SalesLowerBound: true})
		}
		s := ComputeWindowStats(obs, end, 12, false)
		if s.TrendLevel != tc.want {
			t.Errorf("%s: %+v", tc.want, s)
		}
		if tc.want == "oscillating" && (s.ChangeBP == nil || *s.ChangeBP != -5294 || s.Trend == TrendDowntrend) {
			t.Errorf("unexpected comparison %+v", s)
		}
	}
}

func TestShapeIgnoresOpenMonthAndKeepsMissingMonth(t *testing.T) {
	end := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	var obs []MonthlyObservation
	for i, v := range []int64{100, 120, 140, 160, 180, 200, 220, 240, 260, 0} {
		if i == 6 {
			continue
		}
		obs = append(obs, MonthlyObservation{StatMonth: end.AddDate(0, i-9, 0), MonthlySales: &v, SalesLowerBound: i == 1})
	}
	s := ComputeWindowStats(obs, end, 12, true)
	if s.TrendLevel != "rising" || s.ChangeBP != nil {
		t.Fatal(s)
	}
}

func TestSalesHistoryExamples(t *testing.T) {
	end := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		values             []int64
		level, state, peak string
		avg                int64
		missing            int32
		swings             bool
	}{
		{[]int64{10000, 7000, 8000, 6000, 5000, 1000, 2000, 1000, 1000, 900, -1, -1}, "falling", "low_flat", "", 966, 2, false},
		{[]int64{-1, 100, 300, 500, 300, 100, 400, 700, 600, 300, 100, 400}, "oscillating", "rebound", "", 266, 0, true},
		{[]int64{3000, 400, 200, 100, 100, 100, 200, 300, 300, 200, 300, -1}, "peak_drop", "low_variable", "2025-12", 266, 1, false},
		{[]int64{100, 100, 100, 100, 100, 1000, 100, 100, 100, 100, 100, 100}, "unclear", "flat", "2026-05", 100, 0, false},
	} {
		var obs []MonthlyObservation
		for i, v := range tc.values {
			if v < 0 {
				continue
			}
			obs = append(obs, MonthlyObservation{StatMonth: end.AddDate(0, i-11, 0), MonthlySales: &v, SalesLowerBound: true})
		}
		for _, window := range []int32{12, 24} {
			s := ComputeWindowStats(obs, end, window, false)
			if s.TrendLevel != tc.level || s.RecentState != tc.state || s.PeakMonth != tc.peak || s.RepeatedSwings != tc.swings || s.RecentAvgSales == nil || *s.RecentAvgSales != tc.avg || !s.RecentAvgLowerBound || s.MissingTailMonths != tc.missing || s.LastSalesMonth != end.AddDate(0, -int(tc.missing), 0).Format("2006-01") {
				t.Errorf("%s: %+v", tc.level, s)
			}
			if tc.missing > 0 && s.ChangeBP != nil {
				t.Error("comparison moved to an older period")
			}
		}
	}
}

func TestRecentSalesRequiresAdjacentClosedMonths(t *testing.T) {
	end := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	var obs []MonthlyObservation
	for i, v := range []int64{9999, 100, 0, 100, 400} {
		obs = append(obs, MonthlyObservation{StatMonth: end.AddDate(0, -i, 0), MonthlySales: &v})
	}
	s := ComputeWindowStats(obs, end, 12, true)
	if s.RecentAvgSales == nil || *s.RecentAvgSales != 67 || s.RecentAvgLowerBound || s.LastSalesMonth != "2026-10" {
		t.Fatal(s)
	}
	obs[2].MonthlySales = nil
	s = ComputeWindowStats(obs, end, 12, true)
	if s.RecentAvgSales != nil || s.RecentState != "" {
		t.Fatal(s)
	}
}
