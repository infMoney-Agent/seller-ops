import type { Product } from './types';

export type PackingMode = 'item-to-package' | 'package-to-carton';

export interface PackingInputs {
  mode: PackingMode;
  itemLengthCm: number;
  itemWidthCm: number;
  itemHeightCm: number;
  itemWeightG: number;
  itemGapMm: number;
  boxLengthCm: number;
  boxWidthCm: number;
  boxHeightCm: number;
  boxWeightG: number;
  wallThicknessMm: number;
}

export interface PackingOrientation {
  index: number;
  label: string;
  unitLengthCm: number;
  unitWidthCm: number;
  unitHeightCm: number;
  nx: number;
  ny: number;
  nz: number;
  count: number;
  usedLengthCm: number;
  usedWidthCm: number;
  usedHeightCm: number;
  remLengthCm: number;
  remWidthCm: number;
  remHeightCm: number;
  utilization: number;
}

export interface FbaTierInfo {
  label: string;
  tone: 'success' | 'warning' | 'destructive';
  longestIn: number;
  medianIn: number;
  shortestIn: number;
  weightLb: number;
}

export interface PackingAnalysis {
  orientations: PackingOrientation[];
  bestIndex: number;
  activeIndex: number;
  active: PackingOrientation;
  innerLengthCm: number;
  innerWidthCm: number;
  innerHeightCm: number;
  itemVolumeCm3: number;
  boxOuterVolumeCm3: number;
  actualWeightKg: number;
  volumetricWeightKg: number;
  billableWeightKg: number;
  isVolumetric: boolean;
  boxFreightCny: number | null;
  unitFreightCny: number | null;
  volumetricPremiumPerUnitCny: number | null;
  tightBoxDimsCm: { length: number; width: number; height: number } | null;
  fbaTier: FbaTierInfo;
}

function toPositiveNumber(value: string | number | null | undefined, fallback: number): number {
  if (value == null || value === '') return fallback;
  const parsed = Number(value);
  return Number.isFinite(parsed) && parsed > 0 ? parsed : fallback;
}

export function initialPackingInputs(
  product: Product | null,
  mode: PackingMode = 'item-to-package'
): PackingInputs {
  if (mode === 'package-to-carton') {
    const pkgL = toPositiveNumber(product?.package_length_cm, 14.5);
    const pkgW = toPositiveNumber(product?.package_width_cm, 9.5);
    const pkgH = toPositiveNumber(product?.package_height_cm, 7.2);
    const pkgWeight = toPositiveNumber(product?.package_weight_g, 210);
    return {
      mode,
      itemLengthCm: pkgL,
      itemWidthCm: pkgW,
      itemHeightCm: pkgH,
      itemWeightG: pkgWeight,
      itemGapMm: 1,
      boxLengthCm: toPositiveNumber(
        product?.carton_length_cm,
        Math.max(40, Math.ceil(pkgL * 3 + 2))
      ),
      boxWidthCm: toPositiveNumber(product?.carton_width_cm, Math.max(30, Math.ceil(pkgW * 3 + 2))),
      boxHeightCm: toPositiveNumber(
        product?.carton_height_cm,
        Math.max(30, Math.ceil(pkgH * 4 + 2))
      ),
      boxWeightG: toPositiveNumber(product?.carton_weight_g, 680),
      wallThicknessMm: 5
    };
  }

  const pkgL = toPositiveNumber(product?.package_length_cm, 32);
  const pkgW = toPositiveNumber(product?.package_width_cm, 18);
  const pkgH = toPositiveNumber(product?.package_height_cm, 25);
  const hasProductDims =
    toPositiveNumber(product?.product_length_cm, 0) > 0 &&
    toPositiveNumber(product?.product_width_cm, 0) > 0 &&
    toPositiveNumber(product?.product_height_cm, 0) > 0;

  const itemL = hasProductDims
    ? toPositiveNumber(product?.product_length_cm, 10)
    : Number(Math.max(1, pkgL / 3 - 0.3).toFixed(1));
  const itemW = hasProductDims
    ? toPositiveNumber(product?.product_width_cm, 8)
    : Number(Math.max(1, pkgW / 2 - 0.3).toFixed(1));
  const itemH = hasProductDims
    ? toPositiveNumber(product?.product_height_cm, 6)
    : Number(Math.max(1, pkgH / 4 - 0.2).toFixed(1));

  const pkgWeight = toPositiveNumber(product?.package_weight_g, 0);
  const unitsHint =
    product?.units_per_pack && product.units_per_pack > 0 ? product.units_per_pack : 1;
  const fallbackItemWeight = pkgWeight > 0 ? Math.max(1, Math.round(pkgWeight / unitsHint)) : 75;

  return {
    mode,
    itemLengthCm: itemL,
    itemWidthCm: itemW,
    itemHeightCm: itemH,
    itemWeightG: toPositiveNumber(product?.weight_g, fallbackItemWeight),
    itemGapMm: 1,
    boxLengthCm: pkgL,
    boxWidthCm: pkgW,
    boxHeightCm: pkgH,
    boxWeightG: 120,
    wallThicknessMm: 3
  };
}

export function getFbaTier(
  lengthCm: number,
  widthCm: number,
  heightCm: number,
  weightKg: number
): FbaTierInfo {
  const dimsIn = [lengthCm / 2.54, widthCm / 2.54, heightCm / 2.54].toSorted((a, b) => b - a);
  const [longestIn, medianIn, shortestIn] = dimsIn;
  const girthPlusLen = longestIn + 2 * (medianIn + shortestIn);
  const weightLb = weightKg * 2.20462;

  if (longestIn <= 15 && medianIn <= 12 && shortestIn <= 0.75 && weightLb <= 1) {
    return { label: '标准小号', tone: 'success', longestIn, medianIn, shortestIn, weightLb };
  }
  if (longestIn <= 18 && medianIn <= 14 && shortestIn <= 8 && weightLb <= 20) {
    return { label: '标准大号', tone: 'success', longestIn, medianIn, shortestIn, weightLb };
  }
  if (
    longestIn <= 59 &&
    medianIn <= 33 &&
    shortestIn <= 33 &&
    girthPlusLen <= 130 &&
    weightLb <= 50
  ) {
    return { label: '大件 Bulky', tone: 'warning', longestIn, medianIn, shortestIn, weightLb };
  }
  return {
    label: '超大件 Oversize',
    tone: 'destructive',
    longestIn,
    medianIn,
    shortestIn,
    weightLb
  };
}

export function analyzePacking(
  inputs: PackingInputs,
  options: {
    selectedOrientationIndex?: number | null;
    freightRateCnyPerKg?: number | null;
    volumetricDivisorCm3PerKg?: number | null;
  } = {}
): PackingAnalysis {
  const wallTotalCm = Math.max(0, inputs.wallThicknessMm * 2) / 10;
  const innerLengthCm = Math.max(0, inputs.boxLengthCm - wallTotalCm);
  const innerWidthCm = Math.max(0, inputs.boxWidthCm - wallTotalCm);
  const innerHeightCm = Math.max(0, inputs.boxHeightCm - wallTotalCm);
  const gapCm = Math.max(0, inputs.itemGapMm) / 10;

  const perms: Array<{ label: string; dims: [number, number, number] }> = [
    { label: '平放 L×W×H', dims: [inputs.itemLengthCm, inputs.itemWidthCm, inputs.itemHeightCm] },
    { label: '平转 W×L×H', dims: [inputs.itemWidthCm, inputs.itemLengthCm, inputs.itemHeightCm] },
    { label: '侧立 L×H×W', dims: [inputs.itemLengthCm, inputs.itemHeightCm, inputs.itemWidthCm] },
    { label: '侧立 H×L×W', dims: [inputs.itemHeightCm, inputs.itemLengthCm, inputs.itemWidthCm] },
    { label: '竖放 W×H×L', dims: [inputs.itemWidthCm, inputs.itemHeightCm, inputs.itemLengthCm] },
    { label: '竖放 H×W×L', dims: [inputs.itemHeightCm, inputs.itemWidthCm, inputs.itemLengthCm] }
  ];

  const itemVolumeCm3 = Math.max(0, inputs.itemLengthCm * inputs.itemWidthCm * inputs.itemHeightCm);
  const boxOuterVolumeCm3 = Math.max(
    0,
    inputs.boxLengthCm * inputs.boxWidthCm * inputs.boxHeightCm
  );
  const boxInnerVolumeCm3 = innerLengthCm * innerWidthCm * innerHeightCm;

  const orientations: PackingOrientation[] = perms.map((perm, index) => {
    const [unitLengthCm, unitWidthCm, unitHeightCm] = perm.dims;
    const nx =
      unitLengthCm > 0 && innerLengthCm >= unitLengthCm
        ? Math.floor((innerLengthCm + gapCm + 1e-6) / (unitLengthCm + gapCm))
        : 0;
    const ny =
      unitWidthCm > 0 && innerWidthCm >= unitWidthCm
        ? Math.floor((innerWidthCm + gapCm + 1e-6) / (unitWidthCm + gapCm))
        : 0;
    const nz =
      unitHeightCm > 0 && innerHeightCm >= unitHeightCm
        ? Math.floor((innerHeightCm + gapCm + 1e-6) / (unitHeightCm + gapCm))
        : 0;
    const count = nx * ny * nz;
    const usedLengthCm = nx > 0 ? nx * unitLengthCm + (nx - 1) * gapCm : 0;
    const usedWidthCm = ny > 0 ? ny * unitWidthCm + (ny - 1) * gapCm : 0;
    const usedHeightCm = nz > 0 ? nz * unitHeightCm + (nz - 1) * gapCm : 0;
    const remLengthCm = Math.max(0, innerLengthCm - usedLengthCm);
    const remWidthCm = Math.max(0, innerWidthCm - usedWidthCm);
    const remHeightCm = Math.max(0, innerHeightCm - usedHeightCm);
    const utilization = boxInnerVolumeCm3 > 0 ? (count * itemVolumeCm3) / boxInnerVolumeCm3 : 0;
    return {
      index,
      label: perm.label,
      unitLengthCm,
      unitWidthCm,
      unitHeightCm,
      nx,
      ny,
      nz,
      count,
      usedLengthCm,
      usedWidthCm,
      usedHeightCm,
      remLengthCm,
      remWidthCm,
      remHeightCm,
      utilization
    };
  });

  let bestIndex = 0;
  for (let i = 1; i < orientations.length; i++) {
    const cur = orientations[i];
    const best = orientations[bestIndex];
    if (cur.count > best.count) {
      bestIndex = i;
    } else if (cur.count === best.count) {
      const remCur = cur.remLengthCm + cur.remWidthCm + cur.remHeightCm;
      const remBest = best.remLengthCm + best.remWidthCm + best.remHeightCm;
      if (remCur < remBest) bestIndex = i;
    }
  }

  const requested = options.selectedOrientationIndex;
  const activeIndex =
    requested != null && requested >= 0 && requested < orientations.length ? requested : bestIndex;
  const active = orientations[activeIndex];

  const actualWeightKg = Math.max(
    0,
    (active.count * inputs.itemWeightG + inputs.boxWeightG) / 1000
  );
  const divisor =
    options.volumetricDivisorCm3PerKg && options.volumetricDivisorCm3PerKg > 0
      ? options.volumetricDivisorCm3PerKg
      : 6000;
  const volumetricWeightKg = boxOuterVolumeCm3 / divisor;
  const billableWeightKg = Math.max(actualWeightKg, volumetricWeightKg);
  const isVolumetric = volumetricWeightKg > actualWeightKg + 1e-4;

  const rate =
    options.freightRateCnyPerKg != null &&
    Number.isFinite(options.freightRateCnyPerKg) &&
    options.freightRateCnyPerKg > 0
      ? options.freightRateCnyPerKg
      : null;

  const boxFreightCny = rate != null ? billableWeightKg * rate : null;
  const unitFreightCny =
    boxFreightCny != null && active.count > 0 ? boxFreightCny / active.count : null;
  const volumetricPremiumPerUnitCny =
    rate != null && isVolumetric && active.count > 0
      ? ((volumetricWeightKg - actualWeightKg) * rate) / active.count
      : null;

  const tightBoxDimsCm =
    active.count > 0
      ? {
          length: Number((active.usedLengthCm + wallTotalCm).toFixed(1)),
          width: Number((active.usedWidthCm + wallTotalCm).toFixed(1)),
          height: Number((active.usedHeightCm + wallTotalCm).toFixed(1))
        }
      : null;

  const fbaTier = getFbaTier(
    inputs.boxLengthCm,
    inputs.boxWidthCm,
    inputs.boxHeightCm,
    actualWeightKg
  );

  return {
    orientations,
    bestIndex,
    activeIndex,
    active,
    innerLengthCm,
    innerWidthCm,
    innerHeightCm,
    itemVolumeCm3,
    boxOuterVolumeCm3,
    actualWeightKg,
    volumetricWeightKg,
    billableWeightKg,
    isVolumetric,
    boxFreightCny,
    unitFreightCny,
    volumetricPremiumPerUnitCny,
    tightBoxDimsCm,
    fbaTier
  };
}
