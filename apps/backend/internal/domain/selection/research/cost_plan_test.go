package domain

import (
	"math"
	"testing"
)

func assertClose(t *testing.T, name string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Fatalf("%s = %.4f, want %.4f (tol %.4f)", name, got, want, tol)
	}
}

func TestEvaluateCostPlan_MatchesExcelScheme1AndScheme2(t *testing.T) {
	// 包装方式1: 12个+纸卡+彩盒+真空（精确对齐用户上传的 Excel 运费明细表）
	plan1, err := ValidateAndNormalizeCostPlanInput(CostPlanInput{
		Name:    "包装方式1: 12个+纸卡+彩盒+真空",
		PackQty: 12,
		Components: []CostComponent{
			{Name: "双齿发爪", UnitWeightG: 17.15, Quantity: 6},
			{Name: "方形发爪", UnitWeightG: 14.00, Quantity: 6},
			{Name: "天窗盒", UnitWeightG: 11.60, Quantity: 4},
			{Name: "热收缩", UnitWeightG: 1.00, Quantity: 1},
		},
		UnitLengthCM:       18.8,
		UnitWidthCM:        11.0,
		UnitHeightCM:       5.7,
		CartonLayersL:      2,
		CartonLayersW:      4,
		CartonLayersH:      8,
		CartonLengthCM:     40.0,
		CartonWidthCM:      45.0,
		CartonHeightCM:     50.0,
		CartonTareWeightKg: 1.05,
		CartonCount:        40,
		ShippingChannels: []ShippingChannelInput{
			{Name: "快船卡派", TransitDays: "20天", VolumetricFactor: 167, RateCNYPerKg: 10.75, Selected: true},
			{Name: "普船卡派", TransitDays: "28-35天", VolumetricFactor: 167, RateCNYPerKg: 6.5, Selected: false},
		},
		SellPriceUSD:     14.99,
		CouponUSD:        1.00,
		ExchangeRate:     7.15,
		PurchaseCostCNY:  12.0,
		PackagingCostCNY: 3.5,
		ReferralFeePct:   15.0,
		AdAcosPct:        12.0,
		ReturnRatePct:    3.5,
	})
	if err != nil {
		t.Fatalf("ValidateAndNormalizeCostPlanInput(plan1) error: %v", err)
	}

	c1 := EvaluateCostPlan(plan1)
	assertClose(t, "UnitWeightG", c1.UnitWeightG, 234.30, 0.01)
	if c1.UnitsPerCarton != 64 {
		t.Fatalf("UnitsPerCarton = %d, want 64", c1.UnitsPerCarton)
	}
	if c1.TotalUnits != 2560 {
		t.Fatalf("TotalUnits = %d, want 2560", c1.TotalUnits)
	}
	assertClose(t, "CartonVolumeCBM", c1.CartonVolumeCBM, 0.090, 0.0001)
	assertClose(t, "CartonGrossWeightKg", c1.CartonGrossWeightKg, 16.05, 0.01)
	if c1.FBASizeTier != "大件标准尺寸" {
		t.Fatalf("FBASizeTier = %q, want 大件标准尺寸", c1.FBASizeTier)
	}
	assertClose(t, "FBAFulfillmentFeeUSD", c1.FBAFulfillmentFeeUSD, 3.38, 0.01)

	if len(c1.ShippingChannels) != 2 {
		t.Fatalf("len(ShippingChannels) = %d, want 2", len(c1.ShippingChannels))
	}
	// 快船卡派: 体积重 15.03, 计费重 16.05, 计费总重 641.81, 运费总额 6899.44, 单件运费 2.70
	assertClose(t, "fast.CartonVolumetricWeightKg", c1.ShippingChannels[0].CartonVolumetricWeightKg, 15.03, 0.01)
	assertClose(t, "fast.CartonBillableWeightKg", c1.ShippingChannels[0].CartonBillableWeightKg, 16.05, 0.01)
	assertClose(t, "fast.TotalBillableWeightKg", c1.ShippingChannels[0].TotalBillableWeightKg, 641.81, 0.02)
	assertClose(t, "fast.TotalFreightCNY", c1.ShippingChannels[0].TotalFreightCNY, 6899.44, 0.05)
	assertClose(t, "fast.UnitFreightCNY", c1.ShippingChannels[0].UnitFreightCNY, 2.70, 0.01)

	// 普船卡派: 运费总额 4171.75, 单件运费 1.63
	assertClose(t, "slow.TotalFreightCNY", c1.ShippingChannels[1].TotalFreightCNY, 4171.75, 0.05)
	assertClose(t, "slow.UnitFreightCNY", c1.ShippingChannels[1].UnitFreightCNY, 1.63, 0.01)

	// 利润完整性检查
	assertClose(t, "NetRevenueUSD", c1.NetRevenueUSD, 13.99, 0.01)
	assertClose(t, "SelectedUnitFreightCNY", c1.SelectedUnitFreightCNY, 2.70, 0.01)
	if c1.NetProfitUSD <= 0 {
		t.Fatalf("expected positive NetProfitUSD, got %.2f", c1.NetProfitUSD)
	}
	if c1.BreakevenAcosPct <= c1.NetMarginPct {
		t.Fatalf("expected BreakevenAcosPct > NetMarginPct, got %.2f vs %.2f", c1.BreakevenAcosPct, c1.NetMarginPct)
	}

	// 包装方式2: 12个+纸卡+胶袋
	plan2, err := ValidateAndNormalizeCostPlanInput(CostPlanInput{
		Name:    "包装方式2: 12个+纸卡+胶袋",
		PackQty: 12,
		Components: []CostComponent{
			{Name: "双齿发爪", UnitWeightG: 17.15, Quantity: 8},
			{Name: "方形发爪", UnitWeightG: 14.00, Quantity: 8},
			{Name: "天窗盒", UnitWeightG: 12.90, Quantity: 4},
			{Name: "热收缩", UnitWeightG: 2.00, Quantity: 1},
		},
		UnitLengthCM:       24.1,
		UnitWidthCM:        10.8,
		UnitHeightCM:       5.8,
		CartonLayersL:      2,
		CartonLayersW:      3,
		CartonLayersH:      8,
		CartonLengthCM:     49.40,
		CartonWidthCM:      33.60,
		CartonHeightCM:     47.60,
		CartonTareWeightKg: 0.73,
		CartonCount:        5,
		ShippingChannels: []ShippingChannelInput{
			{Name: "快船卡派", TransitDays: "20天", VolumetricFactor: 167, RateCNYPerKg: 10.70, Selected: true},
			{Name: "普船卡派", TransitDays: "28-35天", VolumetricFactor: 167, RateCNYPerKg: 6.0, Selected: false},
		},
		SellPriceUSD: 14.99,
		ExchangeRate: 7.15,
	})
	if err != nil {
		t.Fatalf("ValidateAndNormalizeCostPlanInput(plan2) error: %v", err)
	}
	c2 := EvaluateCostPlan(plan2)
	assertClose(t, "plan2.UnitWeightG", c2.UnitWeightG, 302.80, 0.01)
	if c2.UnitsPerCarton != 48 || c2.TotalUnits != 240 {
		t.Fatalf("plan2 packing = %d/%d, want 48/240", c2.UnitsPerCarton, c2.TotalUnits)
	}
	assertClose(t, "plan2.CartonGrossWeightKg", c2.CartonGrossWeightKg, 15.26, 0.01)
	assertClose(t, "plan2.fast.CartonVolumetricWeightKg", c2.ShippingChannels[0].CartonVolumetricWeightKg, 13.19, 0.02)
	assertClose(t, "plan2.fast.TotalBillableWeightKg", c2.ShippingChannels[0].TotalBillableWeightKg, 76.32, 0.02)
	assertClose(t, "plan2.fast.TotalFreightCNY", c2.ShippingChannels[0].TotalFreightCNY, 816.65, 0.05)
	assertClose(t, "plan2.fast.UnitFreightCNY", c2.ShippingChannels[0].UnitFreightCNY, 3.40, 0.01)
	assertClose(t, "plan2.slow.TotalFreightCNY", c2.ShippingChannels[1].TotalFreightCNY, 457.93, 0.05)
	assertClose(t, "plan2.slow.UnitFreightCNY", c2.ShippingChannels[1].UnitFreightCNY, 1.91, 0.01)
}

func TestEvaluateCostPlan_SmallStandardTier(t *testing.T) {
	w := 100.0
	in, err := ValidateAndNormalizeCostPlanInput(CostPlanInput{
		Name:                "小号标准测试",
		UnitWeightOverrideG: &w,
		UnitLengthCM:        20.0,
		UnitWidthCM:         15.0,
		UnitHeightCM:        1.5, // 0.59 in <= 0.75 in
		SellPriceUSD:        9.99,
		ExchangeRate:        7.15,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	c := EvaluateCostPlan(in)
	if c.FBASizeTier != "小号标准尺寸" {
		t.Fatalf("FBASizeTier = %q, want 小号标准尺寸", c.FBASizeTier)
	}
	assertClose(t, "FBAFulfillmentFeeUSD", c.FBAFulfillmentFeeUSD, 2.38, 0.01)
}

func TestEvaluateCostPlan_BreakevenIncludesCoupon(t *testing.T) {
	w := 200.0
	in, err := ValidateAndNormalizeCostPlanInput(CostPlanInput{
		Name:                "优惠券盈亏平衡测试",
		UnitWeightOverrideG: &w,
		UnitLengthCM:        20.0,
		UnitWidthCM:         15.0,
		UnitHeightCM:        1.5,
		PurchaseCostCNY:     20.0,
		SellPriceUSD:        25.0,
		CouponUSD:           5.0,
		ReferralFeePct:      15.0,
		AdAcosPct:           10.0,
		ExchangeRate:        7.0,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	c := EvaluateCostPlan(in)
	if c.BreakevenPriceUS <= in.CouponUSD {
		t.Fatalf("BreakevenPriceUS = %.2f, expected > coupon %.2f", c.BreakevenPriceUS, in.CouponUSD)
	}
	inAtBreakeven := in
	inAtBreakeven.SellPriceUSD = c.BreakevenPriceUS
	cAtBreakeven := EvaluateCostPlan(inAtBreakeven)
	assertClose(t, "NetProfitUSD at breakeven sell price", cAtBreakeven.NetProfitUSD, 0.0, 0.02)
}
