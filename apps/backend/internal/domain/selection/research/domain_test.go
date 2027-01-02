package domain

import (
	"testing"
	"time"
)

func int64Ptr(v int64) *int64 { return &v }
func boolPtr(v bool) *bool    { return &v }

func TestNormalizationAndValidation(t *testing.T) {
	// ASIN
	asin, err := NormalizeASIN("  b0test1234 ")
	if err != nil || asin != "B0TEST1234" {
		t.Fatalf("unexpected asin: %q %v", asin, err)
	}
	if _, err := NormalizeASIN("SHORT"); err == nil {
		t.Fatal("expected invalid short ASIN")
	}

	// Marketplace
	spec, err := NormalizeMarketplace(" us ")
	if err != nil || spec.Code != "US" || spec.Currency != "USD" {
		t.Fatalf("unexpected marketplace: %+v %v", spec, err)
	}
	if _, err := NormalizeMarketplace("DE"); err == nil {
		t.Fatal("expected DE rejected in phase 1")
	}

	// StatMonth
	if _, _, err := ParseStatMonth("2026-13"); err == nil {
		t.Fatal("expected invalid month 2026-13")
	}
	d, s, err := ParseStatMonth("2026-02")
	if err != nil || s != "2026-02" || d.Day() != 1 {
		t.Fatalf("unexpected stat month: %v %q %v", d, s, err)
	}

	// Keyword Unicode NFKC + whitespace folding + preserve punctuation/plurals/accents
	disp, norm1, err := NormalizeKeyword("  Coffee\u3000Maker—Pro  ")
	if err != nil || disp != "Coffee\u3000Maker—Pro" || norm1 != "coffee maker—pro" {
		t.Fatalf("unexpected keyword norm: %q %q %v", disp, norm1, err)
	}
	_, norm2, _ := NormalizeKeyword("café")
	_, norm3, _ := NormalizeKeyword("cafe")
	if norm2 == norm3 {
		t.Fatal("must not fold accents in keyword normalization")
	}

	// Minor amount (exact decimal, no float64)
	cents, err := ParseMinorAmount("19.99", 2)
	if err != nil || cents != 1999 {
		t.Fatalf("expected 1999 cents, got %d %v", cents, err)
	}
	if _, err := ParseMinorAmount("-1.00", 2); err == nil {
		t.Fatal("expected negative amount rejected")
	}

	// Percent BP
	bp, err := ParsePercentBP("12.34%", true)
	if err != nil || bp != 1234 {
		t.Fatalf("expected 1234bp, got %d %v", bp, err)
	}
	if _, err := ParsePercentBP("0.1234", true); err == nil {
		t.Fatal("expected missing percent sign rejected")
	}

	// Rating
	r, err := ParseRatingHundredths("4.75")
	if err != nil || r != 475 {
		t.Fatalf("expected 475, got %d %v", r, err)
	}
	if _, err := ParseRatingHundredths("5.01"); err == nil {
		t.Fatal("expected >5 rating rejected")
	}

	// Operation ID
	if _, err := ValidateOperationID("system:create"); err == nil {
		t.Fatal("expected system: prefix rejected")
	}
}

func TestWindowMetricsAndComparison(t *testing.T) {
	spec, _ := NormalizeMarketplace("US")
	// 2026-03-01 02:00 UTC is still 2026-02-28 18:00 in America/Los_Angeles -> default end month is 2026-01!
	now := time.Date(2026, 3, 1, 2, 0, 0, 0, time.UTC)
	_, defEnd := DefaultEndMonth(now, spec.Location)
	if defEnd != "2026-01" {
		t.Fatalf("expected US timezone default end month 2026-01, got %s", defEnd)
	}

	// Build 24 months ending 2026-10 with uptrend (+50% YoY)
	endMonth := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	obs := make([]MonthlyObservation, 0, 24)
	for i := 0; i < 24; i++ {
		m := endMonth.AddDate(0, -i, 0)
		var sales int64 = 100
		if i < 12 {
			sales = 150
		}
		obs = append(obs, MonthlyObservation{StatMonth: m, MonthlySales: int64Ptr(sales)})
	}
	stats := ComputeWindowStats(obs, endMonth, 12, false)
	if stats.AvgMonthlySales == nil || *stats.AvgMonthlySales != 150 || stats.ValidSalesMonths != 12 {
		t.Fatalf("unexpected avg sales: %+v", stats)
	}
	if stats.YoYBP == nil || *stats.YoYBP != 5000 {
		t.Fatalf("expected 5000bp YoY, got %+v", stats.YoYBP)
	}
	if stats.Trend != TrendStable || *stats.QuarterYoYBP != 5000 {
		t.Fatalf("expected stable, got %s", stats.Trend)
	}

	// Zero denominator peak-valley warning
	zeroObs := make([]MonthlyObservation, 0, 6)
	for i := 0; i < 6; i++ {
		v := int64(100)
		if i == 0 {
			v = 0
		}
		zeroObs = append(zeroObs, MonthlyObservation{StatMonth: endMonth.AddDate(0, -i, 0), MonthlySales: int64Ptr(v)})
	}
	zStats := ComputeWindowStats(zeroObs, endMonth, 12, false)
	if zStats.PeakValleyRatioBP != nil || zStats.Trend != TrendDowntrend {
		t.Fatalf("expected nil peak-valley and downtrend, got %+v", zStats)
	}

	// Price comparison with 90-day expiry exclusion
	fresh := now.AddDate(0, 0, -10)
	stale := now.AddDate(0, 0, -95)
	cmp := ComputeComparison(
		ProductPriceSnapshot{ASIN: "B0TARGET01", Currency: "USD", PriceMinor: int64Ptr(2500), PriceAsOf: &fresh},
		[]ProductPriceSnapshot{
			{ASIN: "B0COMP0001", Currency: "USD", PriceMinor: int64Ptr(2000), PriceAsOf: &fresh, Selected: true},
			{ASIN: "B0COMP0002", Currency: "USD", PriceMinor: int64Ptr(1000), PriceAsOf: &stale, Selected: true},
			{ASIN: "B0COMP0003", Currency: "USD", PriceMinor: int64Ptr(3000), PriceAsOf: &fresh, Selected: false},
		},
		now,
	)
	if cmp.EffectivePriceCount != 1 || cmp.CompetitorAvgPriceMinor == nil || *cmp.CompetitorAvgPriceMinor != 2000 {
		t.Fatalf("expected 1 effective competitor @ 2000, got %+v", cmp)
	}
	if cmp.PriceGapBP == nil || *cmp.PriceGapBP != 2500 {
		t.Fatalf("expected +2500bp price gap, got %+v", cmp.PriceGapBP)
	}
}

func TestComparisonIncludesSelectedTarget(t *testing.T) {
	now := time.Now().UTC()
	target := ProductPriceSnapshot{ASIN: "A", Currency: "USD", PriceMinor: int64Ptr(3000), PriceAsOf: &now, Selected: true}
	other := ProductPriceSnapshot{ASIN: "B", Currency: "USD", PriceMinor: int64Ptr(1000), PriceAsOf: &now, Selected: true}
	for _, pair := range [][2]ProductPriceSnapshot{{target, other}, {other, target}} {
		got := ComputeComparison(pair[0], []ProductPriceSnapshot{pair[1]}, now)
		if got.EffectivePriceCount != 2 || got.CompetitorAvgPriceMinor == nil || *got.CompetitorAvgPriceMinor != 2000 {
			t.Fatalf("switch changed the selected sample: %+v", got)
		}
	}
	got := ComputeComparison(target, nil, now)
	if got.EffectivePriceCount != 1 || got.PriceGapBP == nil || *got.PriceGapBP != 0 {
		t.Fatalf("expected selected target alone: %+v", got)
	}
	target.Selected = false
	got = ComputeComparison(target, []ProductPriceSnapshot{other}, now)
	if got.EffectivePriceCount != 1 || got.CompetitorAvgPriceMinor == nil || *got.CompetitorAvgPriceMinor != 1000 {
		t.Fatalf("unselected target counted: %+v", got)
	}
}

func TestAggregateInvariants(t *testing.T) {
	agg := &ResearchAggregate{ID: 1, WorkspaceID: 10, Marketplace: "US", TargetASIN: "B0TARGET01", Status: StatusPending, Version: 1}
	// Self competitor rejected
	if _, _, err := agg.ValidateSetCompetitor(nil, "b0target01", RoleDirect, boolPtr(true), nil); err == nil {
		t.Fatal("expected self competitor rejected")
	}
	// Duplicate keyword attach is no-op preserving IsVisible=false
	existingKW := []KeywordLinkRel{{ID: 1, KeywordID: 100, RankOrder: 1, IsVisible: false}}
	link, noop, err := agg.ValidateAttachKeyword(existingKW, 100, nil, nil)
	if err != nil || !noop || link.IsVisible != false {
		t.Fatalf("expected no-op preserving hidden state, got %+v noop=%v err=%v", link, noop, err)
	}
	// Exceeding MaxKeywordsPerResearch rejected
	full := make([]KeywordLinkRel, MaxKeywordsPerResearch)
	for i := range full {
		full[i] = KeywordLinkRel{KeywordID: uint64(i + 1)}
	}
	if _, _, err := agg.ValidateAttachKeyword(full, uint64(MaxKeywordsPerResearch+1), nil, nil); err == nil {
		t.Fatalf("expected %dth keyword rejected", MaxKeywordsPerResearch+1)
	}
	// Conclusion allows clearing all 3 notes
	now := time.Now().UTC()
	if err := agg.ApplyConclusion(StatusApproved, "", "", "", "user-1", now); err != nil {
		t.Fatalf("ApplyConclusion failed: %v", err)
	}
	if agg.LastConcludedAt == nil || agg.Status != StatusApproved {
		t.Fatalf("unexpected conclusion state: %+v", agg)
	}
}
