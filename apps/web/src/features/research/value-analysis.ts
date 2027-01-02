import { createDefaultCostPlanInput, evaluateCostPlanClient } from './cost-calculator';
import {
  ROLE_LABELS,
  type BatchUpdateCompetitorValueMetricsResponse,
  type CompetitorItem,
  type CompetitorValueMetrics,
  type CompetitorValueMetricsPatch,
  type CostPlan,
  type CostPlanInput,
  type MonthlyPoint,
  type ResearchDetail,
  type ResearchProduct,
  type ResearchStats
} from './types';

export interface TargetValueSubject {
  product: ResearchProduct;
  stats?: ResearchStats;
  points?: MonthlyPoint[];
  valueMetrics?: CompetitorValueMetrics;
  selected?: boolean;
}

export interface ValuePlanItem {
  analysisAsin?: string;
  id: string;
  source: 'cost_plan' | 'trial';
  costPlanId?: string;
  name: string;
  qty: number;
  price: number;
  netRevenueUsd: number;
  netMarginPct?: number;
  netProfitUsd?: number;
  colorHex: string;
  costPlanInput?: CostPlanInput;
}

export interface TrialPlanDraft {
  analysisAsin?: string;
  id: string;
  name: string;
  qty: number;
  price: number;
}

export interface ComputedValueRow {
  comp: CompetitorItem;
  isPrimary: boolean;
  roleLabel: string;
  asin: string;
  title: string;
  spec: string;
  specSource: string;
  material: string;
  materialSource: string;
  packQty: number | null;
  packQtySource: string;
  hasQty: boolean;
  price: number | null;
  hasPriceOverride: boolean;
  asinSales: number | null;
  totalSales: number | null;
  fbaFee: number | null;
  variationCount: number | null;
  launchDate: string;
  allTrafficKeywords: number | null;
  organicKeywords: number | null;
  adKeywords: number | null;
  recommendedKeywords: number | null;
  unitPrice: number | null;
  valueScore: number | null;
  diffVsPlan: number | null;
}

export interface MarketValueStats {
  activeRows: ComputedValueRow[];
  totalSales: number;
  weightedPrice: number;
  weightedUnit: number;
  avgValueScore: number;
  sweetMin: number;
  sweetMax: number;
}

export interface PlanEvaluation {
  unitPrice: number | null;
  winCount: number;
  totalCount: number;
  winRate: number;
  winSalesShare: number;
  totalDiff: number | null;
}

const PLAN_COLORS = ['#2563eb', '#d97706', '#16a34a', '#9333ea', '#e11d48', '#0891b2'];

export function planColorAt(index: number): string {
  return PLAN_COLORS[index % PLAN_COLORS.length];
}

export function minorToUsd(minor?: string | null): number | null {
  if (!minor) return null;
  const n = Number(minor);
  if (!Number.isFinite(n)) return null;
  return n / 100;
}

// 仅空白输入表示清除。校验千分位后再去掉格式，防止单独的分隔符触发清空。
export function normalizeMetricInput(raw: string, currency = false): string | null {
  const text = raw.trim();
  if (!text) return '';
  const value = currency ? text.replace(/^\$\s*/, '') : text;
  const pattern = currency
    ? /^(?:(?:\d+|\d{1,3}(?:,\d{3})+)(?:\.\d{0,2})?|\.\d{1,2})$/
    : /^(?:\d+|\d{1,3}(?:,\d{3})+)$/;
  if (!pattern.test(value)) return null;
  const normalized = value.replaceAll(',', '');
  if (currency && !Number.isSafeInteger(Math.round(Number(normalized) * 100))) return null;
  return normalized;
}

export function usdToMinor(usd: number): string {
  return String(Math.round(usd * 100));
}

export function parseCompetitorSales(comp: CompetitorItem): number | null {
  const avg = comp.stats?.avgMonthlySales;
  if (avg != null && avg !== '') {
    const n = Number(avg);
    if (Number.isFinite(n) && n >= 0) return n;
  }
  const pts = comp.points || [];
  for (let i = pts.length - 1; i >= 0; i--) {
    if (pts[i].sales != null && pts[i].sales !== '') {
      const n = Number(pts[i].sales);
      if (Number.isFinite(n) && n >= 0) return n;
    }
  }
  return null;
}

export function buildValuePlans(
  costPlans: CostPlan[],
  trialPlans: TrialPlanDraft[]
): ValuePlanItem[] {
  const out: ValuePlanItem[] = [];
  costPlans.forEach((cp, idx) => {
    const computed = evaluateCostPlanClient(cp.input);
    const qty = cp.input.packQty > 0 ? cp.input.packQty : 1;
    const price = cp.input.sellPriceUsd > 0 ? cp.input.sellPriceUsd : computed.netRevenueUsd;
    out.push({
      id: `cp:${cp.id}`,
      source: 'cost_plan',
      costPlanId: cp.id,
      name: cp.input.name || `利润方案 #${idx + 1}`,
      qty,
      price,
      netRevenueUsd: computed.netRevenueUsd,
      netMarginPct: computed.netMarginPct,
      netProfitUsd: computed.netProfitUsd,
      colorHex: planColorAt(out.length),
      costPlanInput: cp.input
    });
  });

  trialPlans.forEach((tp) => {
    out.push({
      id: tp.id,
      analysisAsin: tp.analysisAsin,
      source: 'trial',
      name: tp.name,
      qty: tp.qty > 0 ? tp.qty : 1,
      price: tp.price > 0 ? tp.price : 0,
      netRevenueUsd: tp.price > 0 ? tp.price : 0,
      colorHex: planColorAt(out.length)
    });
  });

  return out;
}

export function buildCostPlanInputFromTrial(
  trial: { name: string; qty: number; price: number },
  basePlan?: CostPlanInput
): CostPlanInput {
  const base = basePlan ? { ...basePlan } : createDefaultCostPlanInput(trial.price);
  return {
    ...base,
    name: trial.name.trim() || `${trial.qty}件装方案`,
    packQty: Math.max(1, Math.trunc(trial.qty)),
    sellPriceUsd: Number(trial.price.toFixed(2)),
    isActive: false
  };
}

function buildComputedRow(
  comp: CompetitorItem,
  isPrimary: boolean,
  roleLabel: string,
  targetQty: number,
  targetPrice: number | null
): ComputedValueRow {
  const vm = comp.valueMetrics;
  const title = comp.product.titleZh || comp.product.title || comp.product.titleEn || '暂无标题';
  const spec = (vm?.spec || '').trim();
  const specSource = spec ? (vm?.specSource || '').trim() : '';
  const material = (vm?.material || '').trim();
  const materialSource = material ? (vm?.materialSource || '').trim() : '';
  const packQty = vm?.packQty != null && vm.packQty > 0 ? vm.packQty : null;
  const packQtySource = packQty != null ? (vm?.packQtySource || '').trim() : '';
  const hasQty = packQty != null;

  const overrideUsd = minorToUsd(vm?.priceOverrideMinor);
  const productUsd = minorToUsd(comp.product.priceMinor);
  const price = overrideUsd != null ? overrideUsd : productUsd;
  const hasPriceOverride = overrideUsd != null;

  const asinSales = parseCompetitorSales(comp);
  const totalSales =
    vm?.totalSales != null && vm.totalSales !== '' && Number.isFinite(Number(vm.totalSales))
      ? Number(vm.totalSales)
      : null;
  const fbaFee = minorToUsd(vm?.fbaFeeMinor);
  const variationCount = vm?.variationCount ?? null;
  const unitPrice = hasQty && price != null && price > 0 ? price / packQty : null;
  const valueScore = unitPrice != null ? unitPrice * targetQty : null;
  const diffVsPlan = valueScore != null && targetPrice != null ? valueScore - targetPrice : null;

  return {
    comp,
    isPrimary,
    roleLabel,
    asin: comp.product.asin,
    title,
    spec,
    specSource,
    material,
    materialSource,
    packQty,
    packQtySource,
    hasQty,
    price,
    hasPriceOverride,
    asinSales,
    totalSales,
    fbaFee,
    variationCount,
    launchDate: comp.product.launchDate || '',
    allTrafficKeywords: vm?.allTrafficKeywords ?? null,
    organicKeywords: vm?.organicKeywords ?? null,
    adKeywords: vm?.adKeywords ?? null,
    recommendedKeywords: vm?.recommendedKeywords ?? null,
    unitPrice,
    valueScore,
    diffVsPlan
  };
}

export function computeValueRows(
  competitors: CompetitorItem[],
  activePlan: ValuePlanItem | null,
  targetSubject?: TargetValueSubject | null
): ComputedValueRow[] {
  const targetQty = activePlan?.qty && activePlan.qty > 0 ? activePlan.qty : 1;
  const targetPrice = activePlan?.price ?? null;
  const out: ComputedValueRow[] = [];

  if (targetSubject?.product?.asin) {
    const primaryComp: CompetitorItem = {
      product: targetSubject.product,
      role: 'ROLE_DIRECT',
      selected: targetSubject.selected ?? true,
      sortOrder: -1,
      stats: targetSubject.stats ?? {
        validSalesMonths: 0,
        trend: 'TREND_UNKNOWN',
        warnings: []
      },
      points: targetSubject.points ?? [],
      hasResearch: true,
      inScreening: false,
      valueMetrics: targetSubject.valueMetrics
    };
    out.push(buildComputedRow(primaryComp, true, '直接竞品', targetQty, targetPrice));
  }

  for (const comp of competitors) {
    const roleLabel = ROLE_LABELS[comp.role] || comp.role;
    out.push(buildComputedRow(comp, false, roleLabel, targetQty, targetPrice));
  }

  return out;
}

export function computeMarketValueStats(rows: ComputedValueRow[]): MarketValueStats | null {
  const activeRows = rows.filter(
    (r) => r.comp.selected && r.hasQty && r.price != null && r.price > 0 && r.unitPrice != null
  );
  if (activeRows.length === 0) return null;

  const totalSales = activeRows.reduce((s, r) => s + (r.asinSales || 0), 0);
  const weightedPrice =
    totalSales > 0
      ? activeRows.reduce((s, r) => s + (r.price || 0) * (r.asinSales || 0), 0) / totalSales
      : activeRows.reduce((s, r) => s + (r.price || 0), 0) / activeRows.length;

  const weightedUnit =
    totalSales > 0
      ? activeRows.reduce((s, r) => s + (r.unitPrice || 0) * (r.asinSales || 0), 0) / totalSales
      : activeRows.reduce((s, r) => s + (r.unitPrice || 0), 0) / activeRows.length;

  const avgValueScore = activeRows.reduce((s, r) => s + (r.valueScore || 0), 0) / activeRows.length;

  const bySales = activeRows.toSorted((a, b) => (b.asinSales || 0) - (a.asinSales || 0));
  const topHalf = bySales.slice(0, Math.max(2, Math.ceil(bySales.length / 2)));
  const sweetMin = Math.min(...topHalf.map((r) => r.price || 0));
  const sweetMax = Math.max(...topHalf.map((r) => r.price || 0));

  return {
    activeRows,
    totalSales,
    weightedPrice,
    weightedUnit,
    avgValueScore,
    sweetMin,
    sweetMax
  };
}

export function evaluateValuePlan(
  plan: ValuePlanItem,
  market: MarketValueStats | null
): PlanEvaluation {
  const unitPrice = plan.qty > 0 && plan.price > 0 ? plan.price / plan.qty : null;
  if (!market || unitPrice == null) {
    return {
      unitPrice,
      winCount: 0,
      totalCount: market?.activeRows.length ?? 0,
      winRate: 0,
      winSalesShare: 0,
      totalDiff: null
    };
  }
  const winRows = market.activeRows.filter((r) => r.unitPrice != null && r.unitPrice > unitPrice);
  const winSales = winRows.reduce((s, r) => s + (r.asinSales || 0), 0);
  return {
    unitPrice,
    winCount: winRows.length,
    totalCount: market.activeRows.length,
    winRate: (winRows.length / market.activeRows.length) * 100,
    winSalesShare: market.totalSales > 0 ? (winSales / market.totalSales) * 100 : 0,
    totalDiff: plan.price - market.weightedPrice
  };
}

/**
 * 从商品标题中智能提取包装数量、常见规格和材质（仅用于补全空字段，不覆盖已有人工值）。
 */
export function extractAttributesFromTitle(title: string): {
  packQty?: number;
  spec?: string;
  material?: string;
} {
  const text = (title || '').trim();
  if (!text) return {};

  const out: { packQty?: number; spec?: string; material?: string } = {};

  // 1. 包装数量：8 Pack / 12 Pcs / Set of 6 / Pack of 10 / 8-Pack / 12件装 / 8个装
  const qtyPatterns = [
    /(?:pack\s+of|set\s+of)\s*(\d{1,3})\b/i,
    /\b(\d{1,3})\s*[-]?\s*(?:pack|packs|pcs|pieces|count|ct|sets?)\b/i,
    /(\d{1,3})\s*(?:件装|件套|个装|片装|只装|条装|支装|套装|枚|粒|个|件|片)/
  ];
  for (const re of qtyPatterns) {
    const m = text.match(re);
    if (m) {
      const n = parseInt(m[1], 10);
      if (n >= 1 && n <= 500) {
        out.packQty = n;
        break;
      }
    }
  }

  // 2. 规格尺寸：如 1.6"+2", 2 inch, 50mm, 10x20cm
  const specPatterns = [
    /(\d+(?:\.\d+)?(?:"|''|in|inch)\s*[+x×]\s*\d+(?:\.\d+)?(?:"|''|in|inch)?)/i,
    /(\d+(?:\.\d+)?\s*[x×]\s*\d+(?:\.\d+)?\s*(?:cm|mm|in|inch|ft|"))/i,
    /(\d+(?:\.\d+)?\s*(?:inch|in|cm|mm|oz|ml|lb|lbs|ft|"))/i
  ];
  for (const re of specPatterns) {
    const m = text.match(re);
    if (m) {
      out.spec = m[1].trim();
      break;
    }
  }

  // 3. 常见材质关键词
  const materialRules: Array<[RegExp, string]> = [
    [/304\s*(?:stainless\s*steel|不锈钢)/i, '304不锈钢'],
    [/stainless\s*steel|不锈钢/i, '不锈钢'],
    [/food[\s-]?grade\s*silicone|食品级硅胶/i, '食品级硅胶'],
    [/silicone|硅胶/i, '硅胶'],
    [/aluminum|aluminium|铝合金|铝制/i, '铝合金'],
    [/carbon\s*steel|碳钢/i, '碳钢'],
    [/\b(?:tpr|tpe)\b|热塑性橡胶/i, 'TPR 橡胶'],
    [/rubber|橡胶/i, '橡胶'],
    [/\beva\b/i, 'EVA'],
    [/\bpu\b|聚氨酯/i, 'PU 聚氨酯'],
    [/\babs\b/i, 'ABS 塑料'],
    [/acrylic|亚克力/i, '亚克力'],
    [/bamboo|竹制/i, '竹制'],
    [/wood|wooden|实木|木质/i, '木质'],
    [/cotton|纯棉|棉质/i, '棉质'],
    [/polyester|涤纶/i, '涤纶'],
    [/nylon|尼龙/i, '尼龙']
  ];
  const matchedMaterials: string[] = [];
  for (const [re, label] of materialRules) {
    if (re.test(text) && !matchedMaterials.includes(label)) {
      if (label === '不锈钢' && matchedMaterials.includes('304不锈钢')) continue;
      if (label === '硅胶' && matchedMaterials.includes('食品级硅胶')) continue;
      matchedMaterials.push(label);
      if (matchedMaterials.length >= 2) break;
    }
  }
  if (matchedMaterials.length > 0) {
    out.material = matchedMaterials.join('+');
  }

  return out;
}

/**
 * 解析标准 RFC4180 CSV（支持引号内换行，如 "ASIN\n销量"、"全部\n流量词"）。
 */
export function parseCsvMatrix(text: string): string[][] {
  const cleaned = text.replace(/^\uFEFF/, '');
  const rows: string[][] = [];
  let row: string[] = [];
  let cell = '';
  let inQuotes = false;

  for (let i = 0; i < cleaned.length; i++) {
    const ch = cleaned[i];
    if (inQuotes) {
      if (ch === '"') {
        if (cleaned[i + 1] === '"') {
          cell += '"';
          i++;
        } else {
          inQuotes = false;
        }
      } else {
        cell += ch;
      }
    } else if (ch === '"') {
      inQuotes = true;
    } else if (ch === ',') {
      row.push(cell);
      cell = '';
    } else if (ch === '\r') {
      if (cleaned[i + 1] === '\n') i++;
      row.push(cell);
      rows.push(row);
      row = [];
      cell = '';
    } else if (ch === '\n') {
      row.push(cell);
      rows.push(row);
      row = [];
      cell = '';
    } else {
      cell += ch;
    }
  }
  if (cell.length > 0 || row.length > 0) {
    row.push(cell);
    rows.push(row);
  }
  return rows.filter((r) => r.some((c) => c.trim() !== ''));
}

function parseCleanNumber(raw?: string): number | null {
  if (!raw) return null;
  const cleaned = raw.replace(/[\s,$¥€£,]/g, '').trim();
  if (!cleaned) return null;
  const n = Number(cleaned);
  return Number.isFinite(n) ? n : null;
}

export function parseValueMetricsCsv(csvText: string): CompetitorValueMetricsPatch[] {
  const matrix = parseCsvMatrix(csvText);
  if (matrix.length < 2) return [];

  const normHeaders = matrix[0].map((h) => h.replace(/\s+/g, '').toLowerCase());
  const findCol = (aliases: string[]) =>
    normHeaders.findIndex((h) => aliases.some((a) => h === a || h.includes(a)));

  const idxAsin = findCol(['asin码', 'asin']);
  if (idxAsin < 0) return [];

  const idxSpec = findCol(['规格', 'spec']);
  const idxMat = findCol(['材质', 'material']);
  const idxSalesQty = findCol(['销售数量', '包装数量', '数量']);
  const idxSalesPrice = findCol(['销售价格', '销售总价', '单价']);
  const idxTotalSales = findCol(['总销量']);
  const idxFba = findCol(['fba']);
  const idxVar = findCol(['变体']);
  const idxAllKw = findCol(['全部流量词']);
  const idxOrgKw = findCol(['自然搜索词']);
  const idxAdKw = findCol(['广告流量词']);
  const idxRecKw = findCol(['搜索推荐词']);

  const patches: CompetitorValueMetricsPatch[] = [];
  for (let i = 1; i < matrix.length; i++) {
    const r = matrix[i];
    const asin = (r[idxAsin] || '').trim().toUpperCase();
    if (!/^[A-Z0-9]{10}$/.test(asin)) continue;

    const patch: CompetitorValueMetricsPatch = { asin, source: 'csv_import' };
    if (idxSpec >= 0 && r[idxSpec]?.trim()) patch.spec = r[idxSpec].trim();
    if (idxMat >= 0 && r[idxMat]?.trim()) patch.material = r[idxMat].trim();

    const qty = idxSalesQty >= 0 ? parseCleanNumber(r[idxSalesQty]) : null;
    if (qty != null && qty > 0) patch.packQty = Math.trunc(qty);

    const price = idxSalesPrice >= 0 ? parseCleanNumber(r[idxSalesPrice]) : null;
    if (price != null && price > 0) patch.priceOverrideMinor = usdToMinor(price);

    const totalSales = idxTotalSales >= 0 ? parseCleanNumber(r[idxTotalSales]) : null;
    if (totalSales != null && totalSales >= 0) patch.totalSales = String(Math.round(totalSales));

    const fba = idxFba >= 0 ? parseCleanNumber(r[idxFba]) : null;
    if (fba != null && fba >= 0) patch.fbaFeeMinor = usdToMinor(fba);

    const vCount = idxVar >= 0 ? parseCleanNumber(r[idxVar]) : null;
    if (vCount != null && vCount >= 0) patch.variationCount = Math.trunc(vCount);

    const allKw = idxAllKw >= 0 ? parseCleanNumber(r[idxAllKw]) : null;
    if (allKw != null && allKw >= 0) patch.allTrafficKeywords = Math.trunc(allKw);

    const orgKw = idxOrgKw >= 0 ? parseCleanNumber(r[idxOrgKw]) : null;
    if (orgKw != null && orgKw >= 0) patch.organicKeywords = Math.trunc(orgKw);

    const adKw = idxAdKw >= 0 ? parseCleanNumber(r[idxAdKw]) : null;
    if (adKw != null && adKw >= 0) patch.adKeywords = Math.trunc(adKw);

    const recKw = idxRecKw >= 0 ? parseCleanNumber(r[idxRecKw]) : null;
    if (recKw != null && recKw >= 0) patch.recommendedKeywords = Math.trunc(recKw);

    patches.push(patch);
  }
  return patches;
}

export function buildValueAnalysisCsv(
  rows: ComputedValueRow[],
  activePlan: ValuePlanItem | null
): string {
  const targetQty = activePlan?.qty ?? 1;
  const headers = [
    '图片',
    '商品名称',
    '规格',
    '材质',
    '数量',
    '单价',
    'ASIN码',
    '总销量',
    'ASIN销量',
    'FBA',
    '变体',
    '上架日期',
    '全部流量词',
    '自然搜索词',
    '广告流量词',
    '搜索推荐词',
    '单个价格',
    '销售价格',
    '销售数量',
    '产品数量',
    '性价比'
  ];

  const lines = rows.map((r) => [
    r.comp.product.imageUrl || '',
    r.title,
    r.spec,
    r.material,
    r.packQty ?? '',
    r.price != null ? r.price.toFixed(2) : '',
    r.asin,
    r.totalSales ?? '',
    r.asinSales ?? '',
    r.fbaFee != null ? r.fbaFee.toFixed(2) : '',
    r.variationCount ?? '',
    r.launchDate,
    r.allTrafficKeywords ?? '',
    r.organicKeywords ?? '',
    r.adKeywords ?? '',
    r.recommendedKeywords ?? '',
    r.unitPrice != null ? r.unitPrice.toFixed(5) : '',
    r.price != null ? r.price.toFixed(2) : '',
    r.packQty ?? '',
    targetQty,
    r.valueScore != null ? r.valueScore.toFixed(3) : ''
  ]);

  return (
    '\uFEFF' +
    [headers, ...lines]
      .map((line) => line.map((cell) => `"${String(cell ?? '').replace(/"/g, '""')}"`).join(','))
      .join('\n')
  );
}

export function buildNiceTicks(
  minVal: number,
  maxVal: number,
  targetCount: number,
  stepCandidates: number[]
): { min: number; max: number; ticks: number[] } {
  const span = Math.max(0.01, maxVal - minVal);
  const rawStep = span / targetCount;
  const step =
    stepCandidates.find((s) => s >= rawStep) ?? stepCandidates[stepCandidates.length - 1];
  const start = Math.floor(minVal / step) * step;
  const end = Math.ceil(maxVal / step) * step;
  const ticks: number[] = [];
  for (let v = start; v <= end + step * 0.001; v += step) {
    ticks.push(Number(v.toFixed(4)));
  }
  return { min: start, max: end, ticks };
}

function mergeCompetitorValueMetrics(
  prev: CompetitorValueMetrics | undefined,
  patch: CompetitorValueMetricsPatch
): CompetitorValueMetrics {
  const next: CompetitorValueMetrics = { ...prev };
  const source = patch.source?.trim() || 'manual';

  if (patch.spec !== undefined) {
    const v = patch.spec.trim();
    if (v === '') {
      delete next.spec;
      delete next.specSource;
    } else {
      next.spec = v;
      next.specSource = source;
    }
  }
  if (patch.material !== undefined) {
    const v = patch.material.trim();
    if (v === '') {
      delete next.material;
      delete next.materialSource;
    } else {
      next.material = v;
      next.materialSource = source;
    }
  }
  if (patch.clearPackQty) {
    delete next.packQty;
    delete next.packQtySource;
  } else if (patch.packQty !== undefined) {
    next.packQty = patch.packQty;
    next.packQtySource = source;
  }

  if (patch.clearPriceOverride) {
    delete next.priceOverrideMinor;
  } else if (patch.priceOverrideMinor !== undefined) {
    next.priceOverrideMinor = patch.priceOverrideMinor;
  }
  if (patch.clearTotalSales) {
    delete next.totalSales;
  } else if (patch.totalSales !== undefined) {
    const n = Number(patch.totalSales);
    if (Number.isFinite(n) && n <= 0) {
      delete next.totalSales;
    } else {
      next.totalSales = patch.totalSales;
    }
  }
  if (patch.clearFbaFee) {
    delete next.fbaFeeMinor;
  } else if (patch.fbaFeeMinor !== undefined) {
    next.fbaFeeMinor = patch.fbaFeeMinor;
  }
  if (patch.clearVariationCount) {
    delete next.variationCount;
  } else if (patch.variationCount !== undefined) {
    if (patch.variationCount <= 0) {
      delete next.variationCount;
    } else {
      next.variationCount = patch.variationCount;
    }
  }
  if (patch.clearAllTrafficKeywords) {
    delete next.allTrafficKeywords;
  } else if (patch.allTrafficKeywords !== undefined) {
    next.allTrafficKeywords = patch.allTrafficKeywords;
  }
  if (patch.clearOrganicKeywords) {
    delete next.organicKeywords;
  } else if (patch.organicKeywords !== undefined) {
    next.organicKeywords = patch.organicKeywords;
  }
  if (patch.clearAdKeywords) {
    delete next.adKeywords;
  } else if (patch.adKeywords !== undefined) {
    next.adKeywords = patch.adKeywords;
  }
  if (patch.clearRecommendedKeywords) {
    delete next.recommendedKeywords;
  } else if (patch.recommendedKeywords !== undefined) {
    next.recommendedKeywords = patch.recommendedKeywords;
  }

  return next;
}

/**
 * 将批量保存成功的性价比字段直接局部合并到 ResearchDetail 缓存，
 * 避免每次单格编辑 / 智能识别 / CSV 导入阻塞等待全量 GetResearch 重查。
 */
export function applyCompetitorValueMetricsPatches(
  prev: ResearchDetail,
  patches: CompetitorValueMetricsPatch[],
  response: BatchUpdateCompetitorValueMetricsResponse
): ResearchDetail {
  const skipped = new Set((response.skippedAsins || []).map((a) => a.trim().toUpperCase()));
  const patchByAsin = new Map<string, CompetitorValueMetricsPatch>();
  for (const patch of patches) {
    const asin = patch.asin.trim().toUpperCase();
    if (!asin || skipped.has(asin)) continue;
    patchByAsin.set(asin, patch);
  }

  const targetAsin = prev.product.asin.trim().toUpperCase();
  const targetPatch = patchByAsin.get(targetAsin);
  const nextTargetValueMetrics = targetPatch
    ? mergeCompetitorValueMetrics(prev.targetValueMetrics, targetPatch)
    : prev.targetValueMetrics;

  let competitorsChanged = false;
  const nextCompetitors = (prev.competitors ?? []).map((comp) => {
    const patch = patchByAsin.get(comp.product.asin.trim().toUpperCase());
    if (!patch) return comp;
    competitorsChanged = true;
    return {
      ...comp,
      valueMetrics: mergeCompetitorValueMetrics(comp.valueMetrics, patch)
    };
  });

  return {
    ...prev,
    record: {
      ...prev.record,
      version: response.result?.version || prev.record.version,
      updatedAt: response.result?.updatedAt ?? prev.record.updatedAt
    },
    targetValueMetrics: nextTargetValueMetrics,
    competitors: competitorsChanged ? nextCompetitors : prev.competitors
  };
}

export function fmtShortSales(n: number | null): string {
  if (n == null || !Number.isFinite(n) || n <= 0) return '';
  if (n >= 10000) return `${(n / 10000).toFixed(1)}w`;
  if (n >= 1000) return `${(n / 1000).toFixed(1)}k`;
  return String(Math.round(n));
}
