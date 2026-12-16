package domain

import (
	"math/big"
	"time"
)

// MonthlyObservation 表示某个月份的原始商品事实。
type MonthlyObservation struct {
	SalesLowerBound     bool
	RevenueLowerBound   bool
	StatMonth           time.Time
	MonthlySales        *int64
	MonthlyRevenueMinor *int64
	AvgPriceMinor       *int64
	BSRRank             *int64
	BSRCategory         *string
	Source              string
	SourceAsOf          *time.Time
	ImportedAt          *time.Time
}

// MonthlyPointView 是补齐空月后的时间序列点（缺月保持 nil，不补 0）。
type MonthlyPointView struct {
	SalesLowerBound   bool
	RevenueLowerBound bool
	Month             string
	Sales             *int64
	RevenueMinor      *int64
	AvgPriceMinor     *int64
	BSRRank           *int64
	BSRCategory       *string
	AvgPriceDerived   bool
	Incomplete        bool
	ImportedAt        *time.Time
	SourceAsOf        *time.Time
	Source            string
}

// WindowStats 是 12/24 月窗口的确定性聚合指标。
type WindowStats struct {
	AvgMonthlySalesLowerBound bool
	AvgMonthlySales           *int64
	ValidSalesMonths          int32
	YoYBP                     *int32
	PeakValleyRatioBP         *int64
	Trend                     Trend
	Warnings                  []string
}

// ProductPriceSnapshot 用于竞品均价和价差计算。
type ProductPriceSnapshot struct {
	ASIN       string
	Currency   string
	PriceMinor *int64
	PriceAsOf  *time.Time
	Selected   bool
}

// PriceComparison 是竞品均价与价差统计。
type PriceComparison struct {
	CompetitorAvgPriceMinor *int64
	EffectivePriceCount     int32
	PriceGapBP              *int32
	Warnings                []string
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
		Trend:    TrendUnknown,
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

	// Bounds can be summed, but their ratios and direction are not exact.
	comparisonStart := endMonth.AddDate(0, -23, 0)
	for _, o := range obs {
		if o.MonthlySales != nil && o.SalesLowerBound && !o.StatMonth.Before(comparisonStart) && !o.StatMonth.After(endMonth) {
			stats.Warnings = append(stats.Warnings, "lower_bound_sales")
			return stats
		}
	}

	if validCount >= 6 {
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
		if rOK && pOK {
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

	// 3. 自动趋势：end_month 最近 3 个月 vs 去年同期 3 个月，6 个月均有销量且同期合计 > 0
	recent3Sum := new(big.Int)
	prior3Sum := new(big.Int)
	all6Present := true
	for i := 0; i < 3; i++ {
		rm := endMonth.AddDate(0, -i, 0).Format("2006-01")
		pm := endMonth.AddDate(-1, -i, 0).Format("2006-01")
		rv, rOK := byMonth[rm]
		pv, pOK := byMonth[pm]
		if !rOK || !pOK {
			all6Present = false
			break
		}
		recent3Sum.Add(recent3Sum, big.NewInt(rv))
		prior3Sum.Add(prior3Sum, big.NewInt(pv))
	}
	if all6Present && prior3Sum.Sign() > 0 {
		diff := new(big.Int).Sub(recent3Sum, prior3Sum)
		trendRat := new(big.Rat).Mul(
			new(big.Rat).SetFrac(diff, prior3Sum),
			big.NewRat(10000, 1),
		)
		if trendBP, err := roundRatToInt64(trendRat); err == nil {
			switch {
			case trendBP >= 2000:
				stats.Trend = TrendUptrend
			case trendBP <= -2000:
				stats.Trend = TrendDowntrend
			default:
				stats.Trend = TrendStable
			}
		}
	}

	return stats
}

// ComputeComparison 计算已勾选有效竞品均价及目标价差（bp），仅纳入 ≤90 天有效期的同币种正价格。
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
	for _, c := range competitors {
		if !c.Selected {
			continue
		}
		if isValidPrice(c, target.Currency) {
			sum.Add(sum, big.NewInt(*c.PriceMinor))
			count++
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
