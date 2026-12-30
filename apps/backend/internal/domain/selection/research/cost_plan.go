package domain

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

const (
	MaxCostPlansPerResearch = 20
	cmPerInch               = 2.54
	cmPerFoot               = 30.48
	gramsPerPound           = 453.59237
	gramsPerOunce           = 28.349523125
	fbaDimDivisor           = 139.0
	defaultExchangeRate     = 7.15
	defaultReferralFeePct   = 15.0
	defaultStorageDays      = 30
	defaultVolumetricFactor = 167.0
)

type CostComponent struct {
	Name        string  `json:"name"`
	UnitWeightG float64 `json:"unit_weight_g"`
	Quantity    float64 `json:"quantity"`
	UnitCostCNY float64 `json:"unit_cost_cny"`
}

type ShippingChannelInput struct {
	Name             string  `json:"name"`
	TransitDays      string  `json:"transit_days"`
	VolumetricFactor float64 `json:"volumetric_factor"`
	RateCNYPerKg     float64 `json:"rate_cny_per_kg"`
	Selected         bool    `json:"selected"`
}

type ShippingChannelComputed struct {
	Name                     string  `json:"name"`
	TransitDays              string  `json:"transit_days"`
	VolumetricFactor         float64 `json:"volumetric_factor"`
	RateCNYPerKg             float64 `json:"rate_cny_per_kg"`
	Selected                 bool    `json:"selected"`
	CartonVolumetricWeightKg float64 `json:"carton_volumetric_weight_kg"`
	CartonBillableWeightKg   float64 `json:"carton_billable_weight_kg"`
	TotalBillableWeightKg    float64 `json:"total_billable_weight_kg"`
	TotalFreightCNY          float64 `json:"total_freight_cny"`
	UnitFreightCNY           float64 `json:"unit_freight_cny"`
}

type CostPlanInput struct {
	Name     string `json:"name"`
	Notes    string `json:"notes"`
	IsActive bool   `json:"is_active"`
	PackQty  int32  `json:"pack_qty"`

	Components          []CostComponent `json:"components"`
	UnitWeightOverrideG *float64        `json:"unit_weight_override_g,omitempty"`

	UnitLengthCM float64 `json:"unit_length_cm"`
	UnitWidthCM  float64 `json:"unit_width_cm"`
	UnitHeightCM float64 `json:"unit_height_cm"`

	CartonLayersL          int32   `json:"carton_layers_l"`
	CartonLayersW          int32   `json:"carton_layers_w"`
	CartonLayersH          int32   `json:"carton_layers_h"`
	UnitsPerCartonOverride *int32  `json:"units_per_carton_override,omitempty"`
	CartonLengthCM         float64 `json:"carton_length_cm"`
	CartonWidthCM          float64 `json:"carton_width_cm"`
	CartonHeightCM         float64 `json:"carton_height_cm"`
	CartonTareWeightKg     float64 `json:"carton_tare_weight_kg"`
	CartonCount            int32   `json:"carton_count"`

	ShippingChannels []ShippingChannelInput `json:"shipping_channels"`

	SellPriceUSD     float64 `json:"sell_price_usd"`
	CouponUSD        float64 `json:"coupon_usd"`
	ExchangeRate     float64 `json:"exchange_rate"`
	PurchaseCostCNY  float64 `json:"purchase_cost_cny"`
	PackagingCostCNY float64 `json:"packaging_cost_cny"`
	OtherLandedCNY   float64 `json:"other_landed_cny"`

	FBAFeeOverrideUSD     *float64 `json:"fba_fee_override_usd,omitempty"`
	StorageSeason         string   `json:"storage_season"` // "off_peak" or "peak"
	StorageDays           int32    `json:"storage_days"`
	StorageFeeOverrideUSD *float64 `json:"storage_fee_override_usd,omitempty"`
	InboundPlacementUSD   float64  `json:"inbound_placement_usd"`

	ReferralFeePct float64 `json:"referral_fee_pct"`
	AdAcosPct      float64 `json:"ad_acos_pct"`
	ReturnRatePct  float64 `json:"return_rate_pct"`
	OtherUSD       float64 `json:"other_usd"`
}

type CostPlanComputed struct {
	UnitWeightG       float64 `json:"unit_weight_g"`
	ComponentsCostCNY float64 `json:"components_cost_cny"`

	UnitLengthIn  float64 `json:"unit_length_in"`
	UnitWidthIn   float64 `json:"unit_width_in"`
	UnitHeightIn  float64 `json:"unit_height_in"`
	UnitVolumeFt3 float64 `json:"unit_volume_ft3"`

	FBASizeTier          string  `json:"fba_size_tier"`
	FBAWeightBracket     string  `json:"fba_weight_bracket"`
	FBAActualWeightLb    float64 `json:"fba_actual_weight_lb"`
	FBAVolumetricWeightL float64 `json:"fba_volumetric_weight_lb"`
	FBABillableWeightLb  float64 `json:"fba_billable_weight_lb"`
	FBABillableWeightG   float64 `json:"fba_billable_weight_g"`
	FBAFulfillmentFeeUSD float64 `json:"fba_fulfillment_fee_usd"`
	FBAFeeIsOverride     bool    `json:"fba_fee_is_override"`
	FBAStorageFeeUSD     float64 `json:"fba_storage_fee_usd"`
	StorageFeeIsOverride bool    `json:"storage_fee_is_override"`
	FBATotalUSD          float64 `json:"fba_total_usd"`

	UnitsPerCarton         int32                     `json:"units_per_carton"`
	TotalUnits             int32                     `json:"total_units"`
	CartonVolumeCBM        float64                   `json:"carton_volume_cbm"`
	CartonGrossWeightKg    float64                   `json:"carton_gross_weight_kg"`
	ShippingChannels       []ShippingChannelComputed `json:"shipping_channels"`
	SelectedChannelName    string                    `json:"selected_channel_name"`
	SelectedUnitFreightCNY float64                   `json:"selected_unit_freight_cny"`
	SelectedTotalFreightCN float64                   `json:"selected_total_freight_cny"`

	NetRevenueUSD     float64 `json:"net_revenue_usd"`
	UnitEquivPriceUSD float64 `json:"unit_equiv_price_usd"`
	ProductAndPkgUSD  float64 `json:"product_and_pkg_usd"`
	FirstLegUSD       float64 `json:"first_leg_usd"`
	LandedCostUSD     float64 `json:"landed_cost_usd"`
	ReferralFeeUSD    float64 `json:"referral_fee_usd"`
	AdCostUSD         float64 `json:"ad_cost_usd"`
	ReturnLossUSD     float64 `json:"return_loss_usd"`
	TotalCostUSD      float64 `json:"total_cost_usd"`

	NetProfitUSD     float64 `json:"net_profit_usd"`
	NetProfitCNY     float64 `json:"net_profit_cny"`
	NetMarginPct     float64 `json:"net_margin_pct"`
	ROIPct           float64 `json:"roi_pct"`
	BreakevenAcosPct float64 `json:"breakeven_acos_pct"`
	BreakevenPriceUS float64 `json:"breakeven_price_usd"`

	BatchTotalInvestmentCNY float64 `json:"batch_total_investment_cny"`
	BatchTotalProfitCNY     float64 `json:"batch_total_profit_cny"`
}

// roundTo 将浮点数按指定小数位四舍五入。
func roundTo(v float64, decimals int) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	pow := math.Pow(10, float64(decimals))
	return math.Round(v*pow) / pow
}

// isValidNonNeg 判断浮点数是否为有限非负数。
func isValidNonNeg(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0
}

// ValidateAndNormalizeCostPlanInput 校验并归一化详细成本方案输入。
func ValidateAndNormalizeCostPlanInput(in CostPlanInput) (CostPlanInput, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Notes = strings.TrimSpace(in.Notes)
	if in.Name == "" {
		return in, InvalidArgument("方案名称不能为空", FieldViolation{Field: "name", Description: "必填"})
	}
	if len([]rune(in.Name)) > 120 {
		return in, InvalidArgument("方案名称不能超过 120 字", FieldViolation{Field: "name", Description: "最多 120 字"})
	}
	if len([]rune(in.Notes)) > 1000 {
		return in, InvalidArgument("备注不能超过 1000 字", FieldViolation{Field: "notes", Description: "最多 1000 字"})
	}
	if in.PackQty <= 0 {
		in.PackQty = 1
	}
	if in.PackQty > 100000 {
		return in, InvalidArgument("每件内含数量超出范围", FieldViolation{Field: "pack_qty", Description: "须在 1..100000"})
	}
	if in.ExchangeRate == 0 {
		in.ExchangeRate = defaultExchangeRate
	}
	if !isValidNonNeg(in.ExchangeRate) || in.ExchangeRate <= 0 || in.ExchangeRate > 1000 {
		return in, InvalidArgument("汇率必须大于 0", FieldViolation{Field: "exchange_rate", Description: "须大于 0"})
	}
	if in.StorageSeason == "" {
		in.StorageSeason = "off_peak"
	}
	if in.StorageSeason != "off_peak" && in.StorageSeason != "peak" {
		return in, InvalidArgument("仓租季节须为 off_peak 或 peak", FieldViolation{Field: "storage_season", Description: "仅允许 off_peak/peak"})
	}
	if in.StorageDays <= 0 {
		in.StorageDays = defaultStorageDays
	}
	if in.StorageDays > 3650 {
		return in, InvalidArgument("预计在库天数须在 1..3650", FieldViolation{Field: "storage_days", Description: "须在 1..3650"})
	}
	if len(in.Components) > 50 {
		return in, InvalidArgument("配件清单最多支持 50 项", FieldViolation{Field: "components", Description: "最多 50 项"})
	}
	for i := range in.Components {
		in.Components[i].Name = strings.TrimSpace(in.Components[i].Name)
		if !isValidNonNeg(in.Components[i].UnitWeightG) || !isValidNonNeg(in.Components[i].Quantity) || !isValidNonNeg(in.Components[i].UnitCostCNY) {
			return in, InvalidArgument("配件重量、用量与单价不能为负数", FieldViolation{Field: "components", Description: fmt.Sprintf("第 %d 项数值无效", i+1)})
		}
	}
	if in.UnitWeightOverrideG != nil && !isValidNonNeg(*in.UnitWeightOverrideG) {
		return in, InvalidArgument("单件重量不能为负数", FieldViolation{Field: "unit_weight_override_g", Description: "不能为负数"})
	}
	for _, pair := range []struct {
		field string
		val   float64
	}{
		{"unit_length_cm", in.UnitLengthCM},
		{"unit_width_cm", in.UnitWidthCM},
		{"unit_height_cm", in.UnitHeightCM},
		{"carton_length_cm", in.CartonLengthCM},
		{"carton_width_cm", in.CartonWidthCM},
		{"carton_height_cm", in.CartonHeightCM},
		{"carton_tare_weight_kg", in.CartonTareWeightKg},
		{"sell_price_usd", in.SellPriceUSD},
		{"coupon_usd", in.CouponUSD},
		{"purchase_cost_cny", in.PurchaseCostCNY},
		{"packaging_cost_cny", in.PackagingCostCNY},
		{"other_landed_cny", in.OtherLandedCNY},
		{"inbound_placement_usd", in.InboundPlacementUSD},
		{"referral_fee_pct", in.ReferralFeePct},
		{"ad_acos_pct", in.AdAcosPct},
		{"return_rate_pct", in.ReturnRatePct},
		{"other_usd", in.OtherUSD},
	} {
		if !isValidNonNeg(pair.val) {
			return in, InvalidArgument("数值不能为负数", FieldViolation{Field: pair.field, Description: "须为非负数"})
		}
	}
	if in.ReferralFeePct > 100 || in.AdAcosPct > 100 || in.ReturnRatePct > 100 {
		return in, InvalidArgument("百分比参数不能超过 100%", FieldViolation{Field: "referral_fee_pct", Description: "须在 0..100"})
	}
	if in.CouponUSD > 0 && in.SellPriceUSD > 0 && in.CouponUSD >= in.SellPriceUSD {
		return in, InvalidArgument("Coupon 折扣必须小于目标售价", FieldViolation{Field: "coupon_usd", Description: "须小于目标售价"})
	}
	if in.FBAFeeOverrideUSD != nil && !isValidNonNeg(*in.FBAFeeOverrideUSD) {
		return in, InvalidArgument("FBA 配送费不能为负数", FieldViolation{Field: "fba_fee_override_usd", Description: "须为非负数"})
	}
	if in.StorageFeeOverrideUSD != nil && !isValidNonNeg(*in.StorageFeeOverrideUSD) {
		return in, InvalidArgument("FBA 仓租费不能为负数", FieldViolation{Field: "storage_fee_override_usd", Description: "须为非负数"})
	}
	if in.CartonLayersL < 0 || in.CartonLayersW < 0 || in.CartonLayersH < 0 || in.CartonCount < 0 {
		return in, InvalidArgument("装箱层数与总箱数不能为负数", FieldViolation{Field: "carton_count", Description: "须为非负整数"})
	}
	if in.UnitsPerCartonOverride != nil && *in.UnitsPerCartonOverride < 0 {
		return in, InvalidArgument("单箱件数不能为负数", FieldViolation{Field: "units_per_carton_override", Description: "须为非负整数"})
	}
	if len(in.ShippingChannels) > 10 {
		return in, InvalidArgument("头程运输方式最多支持 10 条", FieldViolation{Field: "shipping_channels", Description: "最多 10 条"})
	}
	selectedIdx := -1
	for i := range in.ShippingChannels {
		in.ShippingChannels[i].Name = strings.TrimSpace(in.ShippingChannels[i].Name)
		in.ShippingChannels[i].TransitDays = strings.TrimSpace(in.ShippingChannels[i].TransitDays)
		if in.ShippingChannels[i].VolumetricFactor <= 0 {
			in.ShippingChannels[i].VolumetricFactor = defaultVolumetricFactor
		}
		if !isValidNonNeg(in.ShippingChannels[i].VolumetricFactor) || !isValidNonNeg(in.ShippingChannels[i].RateCNYPerKg) {
			return in, InvalidArgument("头程基数与单价不能为负数", FieldViolation{Field: "shipping_channels", Description: fmt.Sprintf("第 %d 条渠道数值无效", i+1)})
		}
		if in.ShippingChannels[i].Selected && selectedIdx == -1 {
			selectedIdx = i
		} else {
			in.ShippingChannels[i].Selected = false
		}
	}
	if selectedIdx == -1 && len(in.ShippingChannels) > 0 {
		in.ShippingChannels[0].Selected = true
	}
	return in, nil
}

type fbaBracket struct {
	maxGrams float64
	label    string
	feeUSD   float64
}

// 美国站 FBA 尾程配送费阶梯表（与调研运费明细表一致）
var smallStandardBrackets = []fbaBracket{
	{56.7, "≤2盎司 / 56克", 2.29},
	{113.4, "2~4盎司 / 56~113克", 2.38},
	{170.1, "4~6盎司 / 113~170克", 2.47},
	{226.8, "6~8盎司 / 170~226克", 2.56},
	{283.5, "8~10盎司 / 226~283克", 2.66},
	{340.2, "10~12盎司 / 283~340克", 2.76},
	{396.9, "12~14盎司 / 340~396克", 2.83},
	{453.6, "14~16盎司 / 396~453克", 2.88},
}

var largeStandardBrackets = []fbaBracket{
	{113.4, "≤4盎司 / 113克", 2.91},
	{226.8, "4~8盎司 / 113~226克", 3.13},
	{340.2, "8~12盎司 / 226~340克", 3.38},
	{453.6, "12~16盎司 / 340~453克", 3.78},
	{567.0, "1.00~1.25磅 / 453~566克", 4.22},
	{680.4, "1.25~1.50磅 / 566~680克", 4.60},
	{793.8, "1.50~1.75磅 / 680~793克", 4.75},
	{907.2, "1.75~2.00磅 / 793~907克", 5.00},
	{1020.6, "2.00~2.25磅 / 907~1020克", 5.10},
	{1134.0, "2.25~2.50磅 / 1020~1133克", 5.28},
	{1247.4, "2.50~2.75磅 / 1133~1247克", 5.44},
	{1360.8, "2.75~3.00磅 / 1247~1360克", 5.85},
}

// classifyAndPriceFBA 分类判断与价格FBA。
func classifyAndPriceFBA(lengthIn, widthIn, heightIn, actualWeightG float64) (tier, bracket string, actualLb, volLb, billableLb, billableG, feeUSD float64) {
	actualLb = actualWeightG / gramsPerPound
	if lengthIn > 0 && widthIn > 0 && heightIn > 0 {
		volLb = (lengthIn * widthIn * heightIn) / fbaDimDivisor
	}
	if actualWeightG <= 0 && volLb <= 0 {
		return "待补充尺寸重量", "", 0, 0, 0, 0, 0
	}

	sides := []float64{lengthIn, widthIn, heightIn}
	sort.Slice(sides, func(i, j int) bool { return sides[i] > sides[j] })
	longest, median, shortest := sides[0], sides[1], sides[2]

	isSmallStandard := longest <= 15.0 && median <= 12.0 && shortest <= 0.75 && actualWeightG <= 453.6
	isLargeStandard := longest <= 18.0 && median <= 14.0 && shortest <= 8.0 && math.Max(actualLb, volLb) <= 20.0

	if isSmallStandard && actualWeightG > 0 {
		tier = "小号标准尺寸"
		billableLb = actualLb
		billableG = actualWeightG
		for _, b := range smallStandardBrackets {
			if billableG <= b.maxGrams {
				return tier, b.label, actualLb, volLb, billableLb, billableG, b.feeUSD
			}
		}
		last := smallStandardBrackets[len(smallStandardBrackets)-1]
		return tier, last.label, actualLb, volLb, billableLb, billableG, last.feeUSD
	}

	billableLb = math.Max(actualLb, volLb)
	billableG = billableLb * gramsPerPound

	if isLargeStandard {
		tier = "大件标准尺寸"
		for _, b := range largeStandardBrackets {
			if billableG <= b.maxGrams {
				return tier, b.label, actualLb, volLb, billableLb, billableG, b.feeUSD
			}
		}
		// > 3.00 lb up to 20 lb: $6.15 base + $0.08 per 4 oz (0.25 lb) above 3 lb
		extraSteps := math.Ceil((billableLb - 3.0) / 0.25)
		if extraSteps < 1 {
			extraSteps = 1
		}
		fee := 6.15 + extraSteps*0.08
		return tier, fmt.Sprintf("3.00~20.00磅 (%.2f磅)", billableLb), actualLb, volLb, billableLb, billableG, fee
	}

	// 大号大件 / 超大件估算 (Large Bulky: $9.61 + $0.38 per lb above 1 lb)
	tier = "大号大件 / 超大件"
	extraLb := math.Ceil(math.Max(0, billableLb-1.0))
	fee := 9.61 + extraLb*0.38
	return tier, fmt.Sprintf("大件计费 (%.2f磅)", billableLb), actualLb, volLb, billableLb, billableG, fee
}

// EvaluateCostPlan 纯 Go 确定性计算详细包装、头程、FBA 与全链路利润。
func EvaluateCostPlan(in CostPlanInput) CostPlanComputed {
	out := CostPlanComputed{}

	// 1. 配件重量与配件成本汇总
	var compWeightG, compCostCNY float64
	for _, c := range in.Components {
		compWeightG += c.UnitWeightG * c.Quantity
		compCostCNY += c.UnitCostCNY * c.Quantity
	}
	unitWeightG := compWeightG
	if in.UnitWeightOverrideG != nil {
		unitWeightG = *in.UnitWeightOverrideG
	}
	out.UnitWeightG = roundTo(unitWeightG, 2)
	out.ComponentsCostCNY = roundTo(compCostCNY, 2)

	// 2. 单件包装尺寸（英制 & 立方英尺）与 FBA 费用
	lengthIn := in.UnitLengthCM / cmPerInch
	widthIn := in.UnitWidthCM / cmPerInch
	heightIn := in.UnitHeightCM / cmPerInch
	out.UnitLengthIn = roundTo(lengthIn, 2)
	out.UnitWidthIn = roundTo(widthIn, 2)
	out.UnitHeightIn = roundTo(heightIn, 2)

	volFt3 := 0.0
	if in.UnitLengthCM > 0 && in.UnitWidthCM > 0 && in.UnitHeightCM > 0 {
		volFt3 = (in.UnitLengthCM * in.UnitWidthCM * in.UnitHeightCM) / (cmPerFoot * cmPerFoot * cmPerFoot)
	}
	out.UnitVolumeFt3 = roundTo(volFt3, 4)

	tier, bracket, actualLb, volLb, billableLb, billableG, autoFBAFee := classifyAndPriceFBA(lengthIn, widthIn, heightIn, unitWeightG)
	out.FBASizeTier = tier
	out.FBAWeightBracket = bracket
	out.FBAActualWeightLb = roundTo(actualLb, 3)
	out.FBAVolumetricWeightL = roundTo(volLb, 3)
	out.FBABillableWeightLb = roundTo(billableLb, 3)
	out.FBABillableWeightG = roundTo(billableG, 2)

	fbaFee := autoFBAFee
	if in.FBAFeeOverrideUSD != nil {
		fbaFee = *in.FBAFeeOverrideUSD
		out.FBAFeeIsOverride = true
	}
	out.FBAFulfillmentFeeUSD = roundTo(fbaFee, 2)

	// 亚马逊月度仓租费
	storageDays := in.StorageDays
	if storageDays <= 0 {
		storageDays = defaultStorageDays
	}
	isOversize := strings.Contains(tier, "超大") || strings.Contains(tier, "大号大件")
	storageRatePerFt3 := 0.78
	if in.StorageSeason == "peak" {
		if isOversize {
			storageRatePerFt3 = 1.40
		} else {
			storageRatePerFt3 = 2.40
		}
	} else if isOversize {
		storageRatePerFt3 = 0.56
	}
	autoStorageFee := volFt3 * storageRatePerFt3 * (float64(storageDays) / 30.0)
	storageFee := autoStorageFee
	if in.StorageFeeOverrideUSD != nil {
		storageFee = *in.StorageFeeOverrideUSD
		out.StorageFeeIsOverride = true
	}
	out.FBAStorageFeeUSD = roundTo(storageFee, 2)
	out.FBATotalUSD = roundTo(fbaFee+storageFee+in.InboundPlacementUSD, 2)

	// 3. 外箱装箱与多渠道头程测算
	unitsPerCarton := in.CartonLayersL * in.CartonLayersW * in.CartonLayersH
	if in.UnitsPerCartonOverride != nil {
		unitsPerCarton = *in.UnitsPerCartonOverride
	}
	out.UnitsPerCarton = unitsPerCarton
	totalUnits := unitsPerCarton * in.CartonCount
	out.TotalUnits = totalUnits

	cartonCBM := 0.0
	if in.CartonLengthCM > 0 && in.CartonWidthCM > 0 && in.CartonHeightCM > 0 {
		cartonCBM = (in.CartonLengthCM * in.CartonWidthCM * in.CartonHeightCM) / 1_000_000.0
	}
	out.CartonVolumeCBM = roundTo(cartonCBM, 4)

	cartonGrossKg := 0.0
	if unitsPerCarton > 0 || in.CartonTareWeightKg > 0 {
		cartonGrossKg = (unitWeightG*float64(unitsPerCarton))/1000.0 + in.CartonTareWeightKg
	}
	out.CartonGrossWeightKg = roundTo(cartonGrossKg, 2)

	channelsOut := make([]ShippingChannelComputed, 0, len(in.ShippingChannels))
	var selectedUnitFreightCNY, selectedTotalFreightCNY float64
	var selectedChannelName string

	for _, ch := range in.ShippingChannels {
		vf := ch.VolumetricFactor
		if vf <= 0 {
			vf = defaultVolumetricFactor
		}
		cartonVolKg := cartonCBM * vf
		cartonBillKg := math.Max(cartonGrossKg, cartonVolKg)
		totalBillKg := cartonBillKg * float64(in.CartonCount)
		totalFreightCNY := totalBillKg * ch.RateCNYPerKg
		unitFreightCNY := 0.0
		if totalUnits > 0 {
			unitFreightCNY = totalFreightCNY / float64(totalUnits)
		}
		computedCh := ShippingChannelComputed{
			Name:                     ch.Name,
			TransitDays:              ch.TransitDays,
			VolumetricFactor:         vf,
			RateCNYPerKg:             ch.RateCNYPerKg,
			Selected:                 ch.Selected,
			CartonVolumetricWeightKg: roundTo(cartonVolKg, 2),
			CartonBillableWeightKg:   roundTo(cartonBillKg, 2),
			TotalBillableWeightKg:    roundTo(totalBillKg, 2),
			TotalFreightCNY:          roundTo(totalFreightCNY, 2),
			UnitFreightCNY:           roundTo(unitFreightCNY, 2),
		}
		channelsOut = append(channelsOut, computedCh)
		if ch.Selected {
			selectedChannelName = ch.Name
			selectedUnitFreightCNY = unitFreightCNY
			selectedTotalFreightCNY = totalFreightCNY
		}
	}
	out.ShippingChannels = channelsOut
	out.SelectedChannelName = selectedChannelName
	out.SelectedUnitFreightCNY = roundTo(selectedUnitFreightCNY, 2)
	out.SelectedTotalFreightCN = roundTo(selectedTotalFreightCNY, 2)

	// 4. 全链路利润与 ROI 测算
	fx := in.ExchangeRate
	if fx <= 0 {
		fx = defaultExchangeRate
	}
	packQty := in.PackQty
	if packQty <= 0 {
		packQty = 1
	}

	netRevUSD := math.Max(0, in.SellPriceUSD-in.CouponUSD)
	out.NetRevenueUSD = roundTo(netRevUSD, 2)
	out.UnitEquivPriceUSD = roundTo(netRevUSD/float64(packQty), 2)

	productAndPkgUSD := (in.PurchaseCostCNY + in.PackagingCostCNY) / fx
	firstLegUSD := (selectedUnitFreightCNY + in.OtherLandedCNY) / fx
	landedCostUSD := productAndPkgUSD + firstLegUSD
	out.ProductAndPkgUSD = roundTo(productAndPkgUSD, 2)
	out.FirstLegUSD = roundTo(firstLegUSD, 2)
	out.LandedCostUSD = roundTo(landedCostUSD, 2)

	referralUSD := netRevUSD * (in.ReferralFeePct / 100.0)
	adCostUSD := netRevUSD * (in.AdAcosPct / 100.0)
	returnLossUSD := (landedCostUSD + fbaFee) * (in.ReturnRatePct / 100.0)
	fbaTotalUSD := fbaFee + storageFee + in.InboundPlacementUSD
	totalCostUSD := landedCostUSD + referralUSD + fbaTotalUSD + adCostUSD + returnLossUSD + in.OtherUSD

	out.ReferralFeeUSD = roundTo(referralUSD, 2)
	out.AdCostUSD = roundTo(adCostUSD, 2)
	out.ReturnLossUSD = roundTo(returnLossUSD, 2)
	out.TotalCostUSD = roundTo(totalCostUSD, 2)

	netProfitUSD := netRevUSD - totalCostUSD
	netProfitCNY := netProfitUSD * fx
	out.NetProfitUSD = roundTo(netProfitUSD, 2)
	out.NetProfitCNY = roundTo(netProfitCNY, 2)

	if netRevUSD > 0 {
		marginPct := (netProfitUSD / netRevUSD) * 100.0
		out.NetMarginPct = roundTo(marginPct, 2)
		out.BreakevenAcosPct = roundTo(marginPct+in.AdAcosPct, 2)
	}
	if landedCostUSD > 0 {
		out.ROIPct = roundTo((netProfitUSD/landedCostUSD)*100.0, 2)
	}
	fixedUSD := landedCostUSD + fbaTotalUSD + returnLossUSD + in.OtherUSD
	denom := 1.0 - (in.ReferralFeePct+in.AdAcosPct)/100.0
	if denom > 0 && fixedUSD > 0 {
		out.BreakevenPriceUS = roundTo(fixedUSD/denom+in.CouponUSD, 2)
	}

	if totalUnits > 0 {
		batchInvestCNY := (in.PurchaseCostCNY+in.PackagingCostCNY+in.OtherLandedCNY)*float64(totalUnits) + selectedTotalFreightCNY
		batchProfitCNY := netProfitCNY * float64(totalUnits)
		out.BatchTotalInvestmentCNY = roundTo(batchInvestCNY, 2)
		out.BatchTotalProfitCNY = roundTo(batchProfitCNY, 2)
	}

	return out
}
