import type { CostPlanComputed, CostPlanInput, ShippingChannelComputed } from './types';

const CM_PER_INCH = 2.54;
const CM_PER_FOOT = 30.48;
const GRAMS_PER_POUND = 453.59237;
const FBA_DIM_DIVISOR = 139.0;

export interface FbaBracketRow {
  tier: string;
  weightLabel: string;
  maxGrams: number;
  medianLimit: string;
  shortestLimit: string;
  feeUsd: number;
}

export const SMALL_STANDARD_BRACKETS: FbaBracketRow[] = [
  {
    tier: '小号标准尺寸',
    weightLabel: '≤2盎司 / 56克',
    maxGrams: 56.7,
    medianLimit: '12 英寸 / 30.48cm',
    shortestLimit: '0.75 英寸 / 1.905cm',
    feeUsd: 2.29
  },
  {
    tier: '小号标准尺寸',
    weightLabel: '2~4盎司 / 56~113克',
    maxGrams: 113.4,
    medianLimit: '12 英寸 / 30.48cm',
    shortestLimit: '0.75 英寸 / 1.905cm',
    feeUsd: 2.38
  },
  {
    tier: '小号标准尺寸',
    weightLabel: '4~6盎司 / 113~170克',
    maxGrams: 170.1,
    medianLimit: '12 英寸 / 30.48cm',
    shortestLimit: '0.75 英寸 / 1.905cm',
    feeUsd: 2.47
  },
  {
    tier: '小号标准尺寸',
    weightLabel: '6~8盎司 / 170~226克',
    maxGrams: 226.8,
    medianLimit: '12 英寸 / 30.48cm',
    shortestLimit: '0.75 英寸 / 1.905cm',
    feeUsd: 2.56
  },
  {
    tier: '小号标准尺寸',
    weightLabel: '8~10盎司 / 226~283克',
    maxGrams: 283.5,
    medianLimit: '12 英寸 / 30.48cm',
    shortestLimit: '0.75 英寸 / 1.905cm',
    feeUsd: 2.66
  },
  {
    tier: '小号标准尺寸',
    weightLabel: '10~12盎司 / 283~340克',
    maxGrams: 340.2,
    medianLimit: '12 英寸 / 30.48cm',
    shortestLimit: '0.75 英寸 / 1.905cm',
    feeUsd: 2.76
  },
  {
    tier: '小号标准尺寸',
    weightLabel: '12~14盎司 / 340~396克',
    maxGrams: 396.9,
    medianLimit: '12 英寸 / 30.48cm',
    shortestLimit: '0.75 英寸 / 1.905cm',
    feeUsd: 2.83
  },
  {
    tier: '小号标准尺寸',
    weightLabel: '14~16盎司 / 396~453克',
    maxGrams: 453.6,
    medianLimit: '12 英寸 / 30.48cm',
    shortestLimit: '0.75 英寸 / 1.905cm',
    feeUsd: 2.88
  }
];

export const LARGE_STANDARD_BRACKETS: FbaBracketRow[] = [
  {
    tier: '大件标准尺寸',
    weightLabel: '≤4盎司 / 113克',
    maxGrams: 113.4,
    medianLimit: '14 英寸 / 35.56cm',
    shortestLimit: '8.00 英寸 / 20.32cm',
    feeUsd: 2.91
  },
  {
    tier: '大件标准尺寸',
    weightLabel: '4~8盎司 / 113~226克',
    maxGrams: 226.8,
    medianLimit: '14 英寸 / 35.56cm',
    shortestLimit: '8.00 英寸 / 20.32cm',
    feeUsd: 3.13
  },
  {
    tier: '大件标准尺寸',
    weightLabel: '8~12盎司 / 226~340克',
    maxGrams: 340.2,
    medianLimit: '14 英寸 / 35.56cm',
    shortestLimit: '8.00 英寸 / 20.32cm',
    feeUsd: 3.38
  },
  {
    tier: '大件标准尺寸',
    weightLabel: '12~16盎司 / 340~453克',
    maxGrams: 453.6,
    medianLimit: '14 英寸 / 35.56cm',
    shortestLimit: '8.00 英寸 / 20.32cm',
    feeUsd: 3.78
  },
  {
    tier: '大件标准尺寸',
    weightLabel: '1.00~1.25磅 / 453~566克',
    maxGrams: 567.0,
    medianLimit: '14 英寸 / 35.56cm',
    shortestLimit: '8.00 英寸 / 20.32cm',
    feeUsd: 4.22
  },
  {
    tier: '大件标准尺寸',
    weightLabel: '1.25~1.50磅 / 566~680克',
    maxGrams: 680.4,
    medianLimit: '14 英寸 / 35.56cm',
    shortestLimit: '8.00 英寸 / 20.32cm',
    feeUsd: 4.6
  },
  {
    tier: '大件标准尺寸',
    weightLabel: '1.50~1.75磅 / 680~793克',
    maxGrams: 793.8,
    medianLimit: '14 英寸 / 35.56cm',
    shortestLimit: '8.00 英寸 / 20.32cm',
    feeUsd: 4.75
  },
  {
    tier: '大件标准尺寸',
    weightLabel: '1.75~2.00磅 / 793~907克',
    maxGrams: 907.2,
    medianLimit: '14 英寸 / 35.56cm',
    shortestLimit: '8.00 英寸 / 20.32cm',
    feeUsd: 5.0
  },
  {
    tier: '大件标准尺寸',
    weightLabel: '2.00~2.25磅 / 907~1020克',
    maxGrams: 1020.6,
    medianLimit: '14 英寸 / 35.56cm',
    shortestLimit: '8.00 英寸 / 20.32cm',
    feeUsd: 5.1
  },
  {
    tier: '大件标准尺寸',
    weightLabel: '2.25~2.50磅 / 1020~1133克',
    maxGrams: 1134.0,
    medianLimit: '14 英寸 / 35.56cm',
    shortestLimit: '8.00 英寸 / 20.32cm',
    feeUsd: 5.28
  },
  {
    tier: '大件标准尺寸',
    weightLabel: '2.50~2.75磅 / 1133~1247克',
    maxGrams: 1247.4,
    medianLimit: '14 英寸 / 35.56cm',
    shortestLimit: '8.00 英寸 / 20.32cm',
    feeUsd: 5.44
  },
  {
    tier: '大件标准尺寸',
    weightLabel: '2.75~3.00磅 / 1247~1360克',
    maxGrams: 1360.8,
    medianLimit: '14 英寸 / 35.56cm',
    shortestLimit: '8.00 英寸 / 20.32cm',
    feeUsd: 5.85
  }
];

function roundTo(v: number, decimals: number): number {
  if (!Number.isFinite(v)) return 0;
  const pow = 10 ** decimals;
  return Math.round(v * pow) / pow;
}

function safeNonNeg(v: number | undefined): number {
  if (typeof v !== 'number' || !Number.isFinite(v) || v < 0) return 0;
  return v;
}

export function createDefaultCostPlanInput(defaultSellPriceUsd = 19.99, index = 1): CostPlanInput {
  return {
    name: `包装方案 ${index}`,
    notes: '',
    isActive: index === 1,
    packQty: 1,
    components: [
      { name: '主产品', unitWeightG: 180, quantity: 1, unitCostCny: 18 },
      { name: '彩盒/包材', unitWeightG: 35, quantity: 1, unitCostCny: 0 }
    ],
    unitLengthCm: 18,
    unitWidthCm: 12,
    unitHeightCm: 6,
    cartonLayersL: 2,
    cartonLayersW: 4,
    cartonLayersH: 6,
    cartonLengthCm: 40,
    cartonWidthCm: 45,
    cartonHeightCm: 40,
    cartonTareWeightKg: 1.0,
    cartonCount: 10,
    shippingChannels: [
      {
        name: '快船卡派',
        transitDays: '20天',
        volumetricFactor: 167,
        rateCnyPerKg: 10.75,
        selected: true
      },
      {
        name: '普船卡派',
        transitDays: '28-35天',
        volumetricFactor: 167,
        rateCnyPerKg: 6.5,
        selected: false
      }
    ],
    sellPriceUsd: defaultSellPriceUsd > 0 ? roundTo(defaultSellPriceUsd, 2) : 19.99,
    couponUsd: 0,
    exchangeRate: 7.15,
    purchaseCostCny: 18,
    packagingCostCny: 3.5,
    otherLandedCny: 0,
    storageSeason: 'off_peak',
    storageDays: 30,
    inboundPlacementUsd: 0,
    referralFeePct: 15,
    adAcosPct: 12,
    returnRatePct: 3.5,
    otherUsd: 0
  };
}

function classifyAndPriceFba(
  lengthIn: number,
  widthIn: number,
  heightIn: number,
  actualWeightG: number
) {
  const actualLb = actualWeightG / GRAMS_PER_POUND;
  const volLb =
    lengthIn > 0 && widthIn > 0 && heightIn > 0
      ? (lengthIn * widthIn * heightIn) / FBA_DIM_DIVISOR
      : 0;
  if (actualWeightG <= 0 && volLb <= 0) {
    return {
      tier: '待补充尺寸重量',
      bracket: '',
      actualLb: 0,
      volLb: 0,
      billableLb: 0,
      billableG: 0,
      feeUsd: 0
    };
  }
  const [longest, median, shortest] = [lengthIn, widthIn, heightIn].toSorted((a, b) => b - a);
  const isSmallStandard =
    longest <= 15.0 && median <= 12.0 && shortest <= 0.75 && actualWeightG <= 453.6;
  const isLargeStandard =
    longest <= 18.0 && median <= 14.0 && shortest <= 8.0 && Math.max(actualLb, volLb) <= 20.0;

  if (isSmallStandard && actualWeightG > 0) {
    const match =
      SMALL_STANDARD_BRACKETS.find((b) => actualWeightG <= b.maxGrams) ||
      SMALL_STANDARD_BRACKETS[SMALL_STANDARD_BRACKETS.length - 1];
    return {
      tier: '小号标准尺寸',
      bracket: match.weightLabel,
      actualLb,
      volLb,
      billableLb: actualLb,
      billableG: actualWeightG,
      feeUsd: match.feeUsd
    };
  }

  const billableLb = Math.max(actualLb, volLb);
  const billableG = billableLb * GRAMS_PER_POUND;

  if (isLargeStandard) {
    const match = LARGE_STANDARD_BRACKETS.find((b) => billableG <= b.maxGrams);
    if (match) {
      return {
        tier: '大件标准尺寸',
        bracket: match.weightLabel,
        actualLb,
        volLb,
        billableLb,
        billableG,
        feeUsd: match.feeUsd
      };
    }
    const extraSteps = Math.max(1, Math.ceil((billableLb - 3.0) / 0.25));
    return {
      tier: '大件标准尺寸',
      bracket: `3.00~20.00磅 (${billableLb.toFixed(2)}磅)`,
      actualLb,
      volLb,
      billableLb,
      billableG,
      feeUsd: 6.15 + extraSteps * 0.08
    };
  }

  const extraLb = Math.ceil(Math.max(0, billableLb - 1.0));
  return {
    tier: '大号大件 / 超大件',
    bracket: `大件计费 (${billableLb.toFixed(2)}磅)`,
    actualLb,
    volLb,
    billableLb,
    billableG,
    feeUsd: 9.61 + extraLb * 0.38
  };
}

export function evaluateCostPlanClient(input: CostPlanInput): CostPlanComputed {
  let compWeightG = 0;
  let compCostCny = 0;
  for (const c of input.components || []) {
    compWeightG += safeNonNeg(c.unitWeightG) * safeNonNeg(c.quantity);
    compCostCny += safeNonNeg(c.unitCostCny) * safeNonNeg(c.quantity);
  }
  const unitWeightG =
    input.unitWeightOverrideG !== undefined && Number.isFinite(input.unitWeightOverrideG)
      ? safeNonNeg(input.unitWeightOverrideG)
      : compWeightG;

  const unitL = safeNonNeg(input.unitLengthCm);
  const unitW = safeNonNeg(input.unitWidthCm);
  const unitH = safeNonNeg(input.unitHeightCm);
  const lengthIn = unitL / CM_PER_INCH;
  const widthIn = unitW / CM_PER_INCH;
  const heightIn = unitH / CM_PER_INCH;
  const volFt3 =
    unitL > 0 && unitW > 0 && unitH > 0 ? (unitL * unitW * unitH) / CM_PER_FOOT ** 3 : 0;

  const fba = classifyAndPriceFba(lengthIn, widthIn, heightIn, unitWeightG);
  const fbaFeeIsOverride =
    input.fbaFeeOverrideUsd !== undefined && Number.isFinite(input.fbaFeeOverrideUsd);
  const fbaFee = fbaFeeIsOverride ? safeNonNeg(input.fbaFeeOverrideUsd) : fba.feeUsd;

  const storageDays = input.storageDays > 0 ? input.storageDays : 30;
  const isOversize = fba.tier.includes('超大') || fba.tier.includes('大号大件');
  let storageRate = 0.78;
  if (input.storageSeason === 'peak') {
    storageRate = isOversize ? 1.4 : 2.4;
  } else if (isOversize) {
    storageRate = 0.56;
  }
  const autoStorage = volFt3 * storageRate * (storageDays / 30);
  const storageFeeIsOverride =
    input.storageFeeOverrideUsd !== undefined && Number.isFinite(input.storageFeeOverrideUsd);
  const storageFee = storageFeeIsOverride ? safeNonNeg(input.storageFeeOverrideUsd) : autoStorage;
  const inboundUsd = safeNonNeg(input.inboundPlacementUsd);
  const fbaTotalUsd = fbaFee + storageFee + inboundUsd;

  const unitsPerCarton =
    input.unitsPerCartonOverride !== undefined && Number.isFinite(input.unitsPerCartonOverride)
      ? Math.max(0, Math.trunc(input.unitsPerCartonOverride))
      : Math.max(0, Math.trunc(input.cartonLayersL || 0)) *
        Math.max(0, Math.trunc(input.cartonLayersW || 0)) *
        Math.max(0, Math.trunc(input.cartonLayersH || 0));
  const cartonCount = Math.max(0, Math.trunc(input.cartonCount || 0));
  const totalUnits = unitsPerCarton * cartonCount;

  const cartonL = safeNonNeg(input.cartonLengthCm);
  const cartonW = safeNonNeg(input.cartonWidthCm);
  const cartonH = safeNonNeg(input.cartonHeightCm);
  const cartonCbm =
    cartonL > 0 && cartonW > 0 && cartonH > 0 ? (cartonL * cartonW * cartonH) / 1_000_000 : 0;
  const tareKg = safeNonNeg(input.cartonTareWeightKg);
  const cartonGrossKg =
    unitsPerCarton > 0 || tareKg > 0 ? (unitWeightG * unitsPerCarton) / 1000 + tareKg : 0;

  let selectedChannelName = '';
  let selectedUnitFreightCny = 0;
  let selectedTotalFreightCny = 0;
  const shippingChannels: ShippingChannelComputed[] = (input.shippingChannels || []).map((ch) => {
    const vf = ch.volumetricFactor > 0 ? ch.volumetricFactor : 167;
    const rate = safeNonNeg(ch.rateCnyPerKg);
    const cartonVolKg = cartonCbm * vf;
    const cartonBillKg = Math.max(cartonGrossKg, cartonVolKg);
    const totalBillKg = cartonBillKg * cartonCount;
    const totalFreightCny = totalBillKg * rate;
    const unitFreightCny = totalUnits > 0 ? totalFreightCny / totalUnits : 0;
    if (ch.selected) {
      selectedChannelName = ch.name;
      selectedUnitFreightCny = unitFreightCny;
      selectedTotalFreightCny = totalFreightCny;
    }
    return {
      ...ch,
      volumetricFactor: vf,
      rateCnyPerKg: rate,
      cartonVolumetricWeightKg: roundTo(cartonVolKg, 2),
      cartonBillableWeightKg: roundTo(cartonBillKg, 2),
      totalBillableWeightKg: roundTo(totalBillKg, 2),
      totalFreightCny: roundTo(totalFreightCny, 2),
      unitFreightCny: roundTo(unitFreightCny, 2)
    };
  });

  const fx = input.exchangeRate > 0 ? input.exchangeRate : 7.15;
  const packQty = input.packQty > 0 ? input.packQty : 1;
  const sellPrice = safeNonNeg(input.sellPriceUsd);
  const coupon = safeNonNeg(input.couponUsd);
  const netRev = Math.max(0, sellPrice - coupon);
  const purchaseCny = safeNonNeg(input.purchaseCostCny);
  const pkgCny = safeNonNeg(input.packagingCostCny);
  const otherLandedCny = safeNonNeg(input.otherLandedCny);

  const productAndPkgUsd = (purchaseCny + pkgCny) / fx;
  const firstLegUsd = (selectedUnitFreightCny + otherLandedCny) / fx;
  const landedCostUsd = productAndPkgUsd + firstLegUsd;

  const referralPct = safeNonNeg(input.referralFeePct);
  const adPct = safeNonNeg(input.adAcosPct);
  const returnPct = safeNonNeg(input.returnRatePct);
  const otherUsd = safeNonNeg(input.otherUsd);

  const referralUsd = netRev * (referralPct / 100);
  const adUsd = netRev * (adPct / 100);
  const returnLossUsd = (landedCostUsd + fbaFee) * (returnPct / 100);
  const totalCostUsd = landedCostUsd + referralUsd + fbaTotalUsd + adUsd + returnLossUsd + otherUsd;

  const netProfitUsd = netRev - totalCostUsd;
  const netProfitCny = netProfitUsd * fx;
  const netMarginPct = netRev > 0 ? (netProfitUsd / netRev) * 100 : 0;
  const roiPct = landedCostUsd > 0 ? (netProfitUsd / landedCostUsd) * 100 : 0;
  const breakevenAcosPct = netRev > 0 ? netMarginPct + adPct : 0;

  const fixedUsd = landedCostUsd + fbaTotalUsd + returnLossUsd + otherUsd;
  const denom = 1 - (referralPct + adPct) / 100;
  const breakevenPriceUsd = denom > 0 && fixedUsd > 0 ? fixedUsd / denom + coupon : 0;

  const batchTotalInvestmentCny =
    totalUnits > 0
      ? (purchaseCny + pkgCny + otherLandedCny) * totalUnits + selectedTotalFreightCny
      : 0;
  const batchTotalProfitCny = totalUnits > 0 ? netProfitCny * totalUnits : 0;

  return {
    unitWeightG: roundTo(unitWeightG, 2),
    componentsCostCny: roundTo(compCostCny, 2),
    unitLengthIn: roundTo(lengthIn, 2),
    unitWidthIn: roundTo(widthIn, 2),
    unitHeightIn: roundTo(heightIn, 2),
    unitVolumeFt3: roundTo(volFt3, 4),
    fbaSizeTier: fba.tier,
    fbaWeightBracket: fba.bracket,
    fbaActualWeightLb: roundTo(fba.actualLb, 3),
    fbaVolumetricWeightLb: roundTo(fba.volLb, 3),
    fbaBillableWeightLb: roundTo(fba.billableLb, 3),
    fbaBillableWeightG: roundTo(fba.billableG, 2),
    fbaFulfillmentFeeUsd: roundTo(fbaFee, 2),
    fbaFeeIsOverride,
    fbaStorageFeeUsd: roundTo(storageFee, 2),
    storageFeeIsOverride,
    fbaTotalUsd: roundTo(fbaTotalUsd, 2),
    unitsPerCarton,
    totalUnits,
    cartonVolumeCbm: roundTo(cartonCbm, 4),
    cartonGrossWeightKg: roundTo(cartonGrossKg, 2),
    shippingChannels,
    selectedChannelName,
    selectedUnitFreightCny: roundTo(selectedUnitFreightCny, 2),
    selectedTotalFreightCny: roundTo(selectedTotalFreightCny, 2),
    netRevenueUsd: roundTo(netRev, 2),
    unitEquivPriceUsd: roundTo(netRev / packQty, 2),
    productAndPkgUsd: roundTo(productAndPkgUsd, 2),
    firstLegUsd: roundTo(firstLegUsd, 2),
    landedCostUsd: roundTo(landedCostUsd, 2),
    referralFeeUsd: roundTo(referralUsd, 2),
    adCostUsd: roundTo(adUsd, 2),
    returnLossUsd: roundTo(returnLossUsd, 2),
    totalCostUsd: roundTo(totalCostUsd, 2),
    netProfitUsd: roundTo(netProfitUsd, 2),
    netProfitCny: roundTo(netProfitCny, 2),
    netMarginPct: roundTo(netMarginPct, 2),
    roiPct: roundTo(roiPct, 2),
    breakevenAcosPct: roundTo(breakevenAcosPct, 2),
    breakevenPriceUsd: roundTo(breakevenPriceUsd, 2),
    batchTotalInvestmentCny: roundTo(batchTotalInvestmentCny, 2),
    batchTotalProfitCny: roundTo(batchTotalProfitCny, 2)
  };
}
