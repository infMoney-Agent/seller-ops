package domain

import (
	"math/big"
	"time"

	"seller-ops/backend/internal/domain/marketdata"
)

// 以下核心商品月度观测、序列点与价格对比模型由共享事实域 marketdata 统一定义。
type (
	MonthlyObservation   = marketdata.MonthlyObservation
	MonthlyPointView     = marketdata.MonthlyPointView
	ProductPriceSnapshot = marketdata.ProductPriceSnapshot
	PriceComparison      = marketdata.PriceComparison
)

// WindowStats 是 12/24 月窗口的确定性聚合指标。
type WindowStats struct {
	LastSalesMonth, RecentState, PeakMonth string
	MissingTailMonths                      int32
	RecentAvgSales                         *int64
	RecentAvgLowerBound, RepeatedSwings    bool
	AvgMonthlySalesLowerBound              bool
	AvgMonthlySales                        *int64
	ValidSalesMonths                       int32
	YoYBP                                  *int32
	TrendLevel, ChangeBound, Streak        string
	ChangeBP, QuarterYoYBP                 *int32
	PeakValleyRatioBP                      *int64
	Trend                                  Trend
	Warnings                               []string
}

// ValidateWindowMonths 校验窗口长度（0 表示缺省 12，其他仅允许 12 或 24）。
func ValidateWindowMonths(months int32) (int32, error) {
	if months == 0 {
		return 12, nil
	}
	if months != 12 && months != 24 {
		return 0, InvalidArgument("统计窗口仅支持 12 或 24 个月", FieldViolation{Field: "window.months", Description: "仅支持 12 或 24"})
	}
	return months, nil
}

// ResolveEndMonth 解析结束月份；缺省为站点上一完整自然月，手动指定当月时标记 incomplete=true。
func ResolveEndMonth(raw *string, now time.Time, loc *time.Location) (endMonth time.Time, endStr string, incomplete bool, err error) {
	curMonth, _ := CurrentMarketplaceMonth(now, loc)
	if raw == nil || *raw == "" {
		d, s := DefaultEndMonth(now, loc)
		return d, s, false, nil
	}
	d, s, err := ParseStatMonth(*raw)
	if err != nil {
		return time.Time{}, "", false, err
	}
	if d.After(curMonth) {
		return time.Time{}, "", false, InvalidArgument("结束月份不能晚于当前站点自然月", FieldViolation{Field: "window.end_month", Description: "不能晚于当前月"})
	}
	return d, s, d.Equal(curMonth), nil
}

// BuildMonthlySeries 构造截至 endMonth 的连续 months 个自然月曲线（1..60）；缺月补空点，不补 0。
func BuildMonthlySeries(obs []MonthlyObservation, endMonth time.Time, months int, currentMarketplaceMonth time.Time) []MonthlyPointView {
	if months < 1 {
		months = 12
	}
	if months > MaxSeriesMonths {
		months = MaxSeriesMonths
	}
	byMonth := make(map[string]MonthlyObservation, len(obs))
	for _, o := range obs {
		byMonth[o.StatMonth.Format("2006-01")] = o
	}
	startMonth := endMonth.AddDate(0, -(months - 1), 0)
	curStr := currentMarketplaceMonth.Format("2006-01")
	out := make([]MonthlyPointView, 0, months)
	for i := 0; i < months; i++ {
		m := startMonth.AddDate(0, i, 0)
		mStr := m.Format("2006-01")
		pt := MonthlyPointView{
			Month:      mStr,
			Incomplete: mStr == curStr,
		}
		if o, ok := byMonth[mStr]; ok {
			pt.Sales = o.MonthlySales
			pt.SalesLowerBound = o.SalesLowerBound
			pt.RevenueLowerBound = o.RevenueLowerBound
			pt.RevenueMinor = o.MonthlyRevenueMinor
			if o.AvgPriceMinor != nil && *o.AvgPriceMinor > 0 {
				pt.AvgPriceMinor = o.AvgPriceMinor
			}
			pt.BSRRank = o.BSRRank
			pt.BSRCategory = o.BSRCategory
			pt.ImportedAt = o.ImportedAt
			pt.SourceAsOf = o.SourceAsOf
			pt.Source = o.Source
			if !pt.SalesLowerBound && !pt.RevenueLowerBound && pt.AvgPriceMinor == nil && pt.Sales != nil && *pt.Sales > 0 && pt.RevenueMinor != nil && *pt.RevenueMinor > 0 {
				derived, err := roundRatToInt64(new(big.Rat).SetFrac(big.NewInt(*pt.RevenueMinor), big.NewInt(*pt.Sales)))
				if err == nil && derived > 0 {
					pt.AvgPriceMinor = &derived
					pt.AvgPriceDerived = true
				}
			}
		}
		out = append(out, pt)
	}
	return out
}

// ComputeWindowStats 按方案第 6.1 节精确计算月均销量、峰谷比、配对年同比和自动趋势。
func ComputeWindowStats(obs []MonthlyObservation, endMonth time.Time, windowMonths int32, incompleteEndMonth bool) WindowStats {
	stats := WindowStats{
		Trend: TrendUnknown, TrendLevel: "unknown",
		Warnings: []string{},
	}
	if incompleteEndMonth {
		stats.Warnings = append(stats.Warnings, "incomplete_month")
	}
	byMonth := make(map[string]int64, len(obs))
	for _, o := range obs {
		if o.MonthlySales != nil {
			byMonth[o.StatMonth.Format("2006-01")] = *o.MonthlySales
		}
	}

	// 1. 窗口内月均销量与峰谷比
	n := int(windowMonths)
	if n != 12 && n != 24 {
		n = 12
	}
	start := endMonth.AddDate(0, -(n - 1), 0)
	sum := new(big.Int)
	var validCount int32
	var minSales, maxSales int64
	for i := 0; i < n; i++ {
		mStr := start.AddDate(0, i, 0).Format("2006-01")
		if v, ok := byMonth[mStr]; ok {
			sum.Add(sum, big.NewInt(v))
			if validCount == 0 || v < minSales {
				minSales = v
			}
			if validCount == 0 || v > maxSales {
				maxSales = v
			}
			validCount++
		}
	}
	stats.ValidSalesMonths = validCount
	for _, o := range obs {
		if o.MonthlySales != nil && o.SalesLowerBound && !o.StatMonth.Before(start) && !o.StatMonth.After(endMonth) {
			stats.AvgMonthlySalesLowerBound = true
		}
	}
	if validCount > 0 {
		avgRat := new(big.Rat).SetFrac(sum, big.NewInt(int64(validCount)))
		if avg, err := roundRatToInt64(avgRat); err == nil {
			if stats.AvgMonthlySalesLowerBound {
				avg = new(big.Int).Quo(sum, big.NewInt(int64(validCount))).Int64()
			}
			stats.AvgMonthlySales = &avg
		}
	} else {
		stats.Warnings = append(stats.Warnings, "missing_sales_history")
	}

	if incompleteEndMonth {
		endMonth = endMonth.AddDate(0, -1, 0)
	}
	bounds := map[string]bool{}
	for _, o := range obs {
		if o.MonthlySales != nil && o.SalesLowerBound {
			bounds[o.StatMonth.Format("2006-01")] = true
		}
	}
	computeSalesTrend(&stats, endMonth, byMonth, bounds)
	classifySalesShape(&stats, endMonth, byMonth, bounds)
	if stats.AvgMonthlySalesLowerBound {
		stats.Warnings = append(stats.Warnings, "lower_bound_sales")
	}
	if validCount >= 6 && !stats.AvgMonthlySalesLowerBound {
		if minSales == 0 {
			stats.Warnings = append(stats.Warnings, "zero_denominator")
		} else if minSales > 0 {
			ratioRat := new(big.Rat).Mul(
				new(big.Rat).SetFrac(big.NewInt(maxSales), big.NewInt(minSales)),
				big.NewRat(10000, 1),
			)
			if ratioBP, err := roundRatToInt64(ratioRat); err == nil {
				stats.PeakValleyRatioBP = &ratioBP
			}
		}
	}

	// 2. 年同比：窗口最后 12 个月与对应前 12 个月，两段各 ≥10 有效月且逐月配对 ≥10 对
	recent12Start := endMonth.AddDate(0, -11, 0)
	prior12Start := endMonth.AddDate(0, -23, 0)
	var recentValid, priorValid, pairedCount int
	recentPairedSum := new(big.Int)
	priorPairedSum := new(big.Int)
	for i := 0; i < 12; i++ {
		rm := recent12Start.AddDate(0, i, 0).Format("2006-01")
		pm := prior12Start.AddDate(0, i, 0).Format("2006-01")
		rv, rOK := byMonth[rm]
		pv, pOK := byMonth[pm]
		if rOK {
			recentValid++
		}
		if pOK {
			priorValid++
		}
		if rOK && pOK && !bounds[rm] && !bounds[pm] {
			pairedCount++
			recentPairedSum.Add(recentPairedSum, big.NewInt(rv))
			priorPairedSum.Add(priorPairedSum, big.NewInt(pv))
		}
	}
	if recentValid >= 10 && priorValid >= 10 && pairedCount >= 10 && priorPairedSum.Sign() > 0 {
		diff := new(big.Int).Sub(recentPairedSum, priorPairedSum)
		yoyRat := new(big.Rat).Mul(
			new(big.Rat).SetFrac(diff, priorPairedSum),
			big.NewRat(10000, 1),
		)
		if yoyInt, err := roundRatToInt64(yoyRat); err == nil {
			if yoy32, err := SafeInt64ToInt32(yoyInt); err == nil {
				stats.YoYBP = &yoy32
			}
		}
	}

	return stats
}

// computeSalesTrend 比较相邻两个三个月的销量合计，任一时段含下限时标记为估算。
func computeSalesTrend(s *WindowStats, end time.Time, sales map[string]int64, bounds map[string]bool) {
	key := func(i int) string { return end.AddDate(0, -i, 0).Format("2006-01") }
	total := func(offset int) (*big.Int, bool) {
		sum := new(big.Int)
		bounded := false
		for i := offset; i < offset+3; i++ {
			k := key(i)
			v, ok := sales[k]
			if !ok {
				return nil, false
			}
			sum.Add(sum, big.NewInt(v))
			bounded = bounded || bounds[k]
		}
		return sum, bounded
	}
	now, lower := total(0)
	if now == nil {
		return
	}

	a, b, c := sales[key(2)], sales[key(1)], sales[key(0)]
	if a < b && b < c {
		s.Streak = "up"
	} else if a > b && b > c {
		s.Streak = "down"
	}
	rate := func(base *big.Int) *big.Rat {
		diff := new(big.Int).Sub(now, base)
		return new(big.Rat).SetFrac(diff.Mul(diff, big.NewInt(10000)), base)
	}
	if year, b := total(12); year != nil && year.Sign() > 0 && !lower && !b {
		if n, err := roundRatToInt64(rate(year)); err == nil {
			if bp, err := SafeInt64ToInt32(n); err == nil {
				s.QuarterYoYBP = &bp
			}
		}
	}
	prev, upper := total(3)
	if prev == nil {
		for i := 3; i < 24; i++ {
			if _, ok := sales[key(i)]; ok {
				if _, ok := sales[key(i-1)]; !ok {
					return
				}
			}
		}
		if lower {
			s.ChangeBound = "estimated"
		}
		s.TrendLevel = "short"
		return
	}
	if prev.Sign() <= 0 {
		return
	}
	r := rate(prev)
	cmp := func(bp int64) int { return r.Cmp(big.NewRat(bp, 1)) }
	switch {
	case cmp(1500) >= 0:
		s.Trend = TrendUptrend
		s.TrendLevel = "up"
		if cmp(5000) >= 0 {
			s.TrendLevel = "rapid_up"
		}
	case cmp(-1500) <= 0:
		s.Trend = TrendDowntrend
		s.TrendLevel = "down"
		if cmp(-4000) <= 0 {
			s.TrendLevel = "rapid_down"
		}
	default:
		s.Trend = TrendStable
		s.TrendLevel = "stable"
	}
	n, err := roundRatToInt64(r)
	if lower || upper {
		s.ChangeBound = "estimated"
	}
	if err == nil {
		if bp, e := SafeInt64ToInt32(n); e == nil {
			s.ChangeBP = &bp
		}
	}
}

// ComputeComparison 计算已勾选有效商品均价及目标价差（bp），仅纳入 ≤90 天有效期的同币种正价格。
func ComputeComparison(target ProductPriceSnapshot, competitors []ProductPriceSnapshot, now time.Time) PriceComparison {
	cmp := PriceComparison{Warnings: []string{}}
	cutoff := now.UTC().AddDate(0, 0, -PriceValidityDays)

	isValidPrice := func(p ProductPriceSnapshot, currency string) bool {
		if p.PriceMinor == nil || *p.PriceMinor <= 0 {
			return false
		}
		if p.Currency != currency {
			return false
		}
		if p.PriceAsOf == nil || p.PriceAsOf.UTC().Before(cutoff) {
			return false
		}
		return true
	}

	sum := new(big.Int)
	var count int32
	// 当前分析商品与其他商品共用勾选规则，切换分析只影响价差的参照对象。
	addSelected := func(p ProductPriceSnapshot) {
		if p.Selected && isValidPrice(p, target.Currency) {
			sum.Add(sum, big.NewInt(*p.PriceMinor))
			count++
		}
	}
	addSelected(target)
	for _, c := range competitors {
		if target.ASIN == "" || c.ASIN != target.ASIN {
			addSelected(c)
		}
	}
	cmp.EffectivePriceCount = count
	if count == 0 {
		cmp.Warnings = append(cmp.Warnings, "missing_competitor_price")
		return cmp
	}
	avgRat := new(big.Rat).SetFrac(sum, big.NewInt(int64(count)))
	avgMinor, err := roundRatToInt64(avgRat)
	if err != nil || avgMinor <= 0 {
		return cmp
	}
	cmp.CompetitorAvgPriceMinor = &avgMinor

	if !isValidPrice(target, target.Currency) {
		cmp.Warnings = append(cmp.Warnings, "missing_target_price")
		return cmp
	}
	diff := new(big.Int).Sub(big.NewInt(*target.PriceMinor), big.NewInt(avgMinor))
	gapRat := new(big.Rat).Mul(
		new(big.Rat).SetFrac(diff, big.NewInt(avgMinor)),
		big.NewRat(10000, 1),
	)
	if gapInt, err := roundRatToInt64(gapRat); err == nil {
		if gap32, err := SafeInt64ToInt32(gapInt); err == nil {
			cmp.PriceGapBP = &gap32
		}
	}
	return cmp
}
