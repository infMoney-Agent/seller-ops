package domain

import (
	"math"
	"math/big"
	"slices"
	"time"
)

// Use actual calendar distances. A gap must never become a zero or a monthly reversal.
func classifySalesShape(s *WindowStats, end time.Time, sales map[string]int64, bounds map[string]bool) {
	type point struct{ x, y float64 }
	var points []point
	var sx, sy, sxx, syy, sxy float64
	estimated := false
	for i := 0; i < 12; i++ {
		k := end.AddDate(0, i-11, 0).Format("2006-01")
		v, ok := sales[k]
		if !ok {
			continue
		}
		x, y := float64(i), float64(v)
		points = append(points, point{x, y})
		sx += x
		sy += y
		sxx += x * x
		syy += y * y
		sxy += x * y
		estimated = estimated || bounds[k]
	}
	n := len(points)
	if n == 0 {
		return
	}
	count := float64(n)
	mean := sy / count
	missing := 11 - int(points[n-1].x)
	s.MissingTailMonths = int32(missing)
	last := end.AddDate(0, -missing, 0)
	s.LastSalesMonth = last.Format("2006-01")
	// Recent statistics stop at the last actual sale observation. Do not bridge holes.
	if n >= 3 && points[n-1].x-points[n-3].x == 2 {
		sum := new(big.Int)
		for j := 0; j < 3; j++ {
			k := last.AddDate(0, -j, 0).Format("2006-01")
			sum.Add(sum, big.NewInt(sales[k]))
			s.RecentAvgLowerBound = s.RecentAvgLowerBound || bounds[k]
		}
		if !s.RecentAvgLowerBound {
			sum.Add(sum, big.NewInt(1))
		}
		avg := sum.Quo(sum, big.NewInt(3)).Int64()
		s.RecentAvgSales = &avg
		a, b, c := points[n-3].y, points[n-2].y, points[n-1].y
		high, low := math.Max(a, math.Max(b, c)), math.Min(a, math.Min(b, c))
		// A single mid-series peak can inflate the mean without changing the baseline.
		earlyMean := (points[0].y + points[1].y + points[2].y) / 3
		lowLevel := n >= 6 && earlyMean > 0 && high <= 0.7*math.Min(mean, earlyMean)
		switch {
		case high-low <= 0.15*high:
			s.RecentState = "flat"
			if lowLevel {
				s.RecentState = "low_flat"
			}
		case lowLevel:
			s.RecentState = "low_variable"
		case b < a && c >= 1.2*b && c > b:
			s.RecentState = "rebound"
		case b > a && c <= 0.8*b:
			s.RecentState = "pullback"
		case a < b && b < c:
			s.RecentState = "up"
		case a > b && b > c:
			s.RecentState = "down"
		default:
			s.RecentState = "variable"
		}
	}
	if n < 6 || sy == 0 {
		return
	}
	values := make([]float64, n)
	peak := 0
	for i, p := range points {
		values[i] = p.y
		if p.y > points[peak].y {
			peak = i
		}
	}
	slices.Sort(values)
	median := (values[(n-1)/2] + values[n/2]) / 2
	// A single isolated spike is not evidence of a recurring season.
	if values[n-1] >= 3*median && values[n-1] >= 2*values[n-2] {
		s.PeakMonth = end.AddDate(0, int(points[peak].x)-11, 0).Format("2006-01")
	}
	var distance float64
	turns, dir := 0, 0
	for i := 1; i < n; i++ {
		a, b := points[i-1], points[i]
		delta := b.y - a.y
		distance += math.Abs(delta)
		if b.x-a.x != 1 {
			dir = 0
			continue
		}
		if math.Abs(delta) < 0.10*mean {
			continue
		}
		next := 1
		if delta < 0 {
			next = -1
		}
		if dir != 0 && dir != next {
			turns++
		}
		dir = next
	}
	if n < 8 && (turns < 2 || s.ChangeBP == nil) && s.PeakMonth == "" {
		return
	}
	xx, yy, xy := sxx-sx*sx/count, syy-sy*sy/count, sxy-sx*sy/count
	span := points[n-1].x - points[0].x
	drift := xy / xx * span / mean
	fit := 0.0
	if yy > 0 {
		fit = xy * xy / (xx * yy)
	}
	// Relative residual spread separates sideways oscillation from small noise.
	spread := math.Sqrt(math.Max(0, yy*(1-fit)/count)) / mean
	efficiency := 0.0
	if distance > 0 {
		efficiency = math.Abs(points[n-1].y-points[0].y) / distance
	}
	if estimated {
		s.Warnings = append(s.Warnings, "estimated_shape")
	}
	// A high initial peak followed by a lasting reset has a weak linear fit.
	// Require both a large block-to-block loss and continued separation from the peak.
	first3 := points[0].y + points[1].y + points[2].y
	last3 := points[n-3].y + points[n-2].y + points[n-1].y
	if s.PeakMonth != "" && peak < 3 && last3 <= first3*0.5 && values[n-1] > 0 && last3 <= values[n-1] {
		s.Trend, s.TrendLevel = TrendDowntrend, "peak_drop"
		return
	}
	s.RepeatedSwings = turns >= 2 && spread >= 0.15 && efficiency < 0.65 && s.PeakMonth == ""
	if math.Abs(drift) < 0.25 || fit < 0.40 || (turns >= 2 && efficiency <= 0.25 && fit < 0.75) {
		switch {
		case s.RepeatedSwings:
			s.Trend, s.TrendLevel = TrendUnknown, "oscillating"
		case spread >= 0.15:
			s.Trend, s.TrendLevel = TrendUnknown, "unclear"
		default:
			s.Trend, s.TrendLevel = TrendStable, "steady"
		}
		return
	}
	if drift > 0 {
		s.Trend, s.TrendLevel = TrendUptrend, "rising"
		if s.RepeatedSwings {
			s.TrendLevel = "uneven_up"
		}
	} else {
		s.Trend, s.TrendLevel = TrendDowntrend, "falling"
		if s.RepeatedSwings {
			s.TrendLevel = "uneven_down"
		}
	}
}
