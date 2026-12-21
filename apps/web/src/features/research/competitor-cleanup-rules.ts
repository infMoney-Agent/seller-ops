import type { CompetitorItem } from './types';

export type CleanupFilterMode = 'combined' | 'revenue_only' | 'sales_only';

export const DEFAULT_SALES_THRESHOLD = 300;
export const DEFAULT_REVENUE_THRESHOLD = 5000;
export const SALES_THRESHOLD_PRESETS = [100, 300, 500] as const;
export const REVENUE_THRESHOLD_PRESETS = [1500, 3000, 5000, 10000] as const;
export const COMBINED_THRESHOLD_PRESETS = [
  { label: '宽松', sales: 100, revenue: 2000 },
  { label: '标准', sales: 300, revenue: 5000 },
  { label: '严格', sales: 500, revenue: 10000 }
] as const;

const NEW_PRODUCT_DAYS = 180;

function parseFiniteNumber(val?: string | number | null): number | null {
  if (val === undefined || val === null || val === '') return null;
  const n = Number(val);
  return Number.isFinite(n) ? n : null;
}

export function isNewProductLaunch(launchDate?: string, nowMs = Date.now()): boolean {
  if (!launchDate) return false;
  const parsed = Date.parse(launchDate);
  if (!Number.isFinite(parsed)) return false;
  return nowMs - parsed <= NEW_PRODUCT_DAYS * 24 * 60 * 60 * 1000;
}

export function getCompetitorAvgSales(comp: CompetitorItem): number | null {
  return parseFiniteNumber(comp.stats?.avgMonthlySales);
}

export interface CompetitorCleanupMetrics {
  avgSales: number | null;
  salesLowerBound: boolean;
  avgPriceUsd: number | null;
  avgRevenueUsd: number | null;
  revenueLowerBound: boolean;
}

export function getCompetitorCleanupMetrics(comp: CompetitorItem): CompetitorCleanupMetrics {
  const avgSales = getCompetitorAvgSales(comp);
  const salesLowerBound = Boolean(comp.stats?.avgMonthlySalesLowerBound);

  const rawPoints = (comp.points ?? []).filter((pt) => Boolean(pt?.month));
  const sortedPoints = rawPoints.toSorted((a, b) => a.month.localeCompare(b.month));
  const completePoints = sortedPoints.filter((pt) => !pt.incomplete);
  const recentPoints = (completePoints.length > 0 ? completePoints : sortedPoints).slice(-12);

  let priceSum = 0;
  let priceCount = 0;
  let revSum = 0;
  let revCount = 0;
  let hasLbRev = false;

  for (const pt of recentPoints) {
    const sales = parseFiniteNumber(pt.sales);
    const priceMinor = parseFiniteNumber(pt.avgPriceMinor);
    const priceUsd = priceMinor !== null ? priceMinor / 100 : null;
    const revenueMinor = parseFiniteNumber(pt.revenueMinor);
    const revenueUsd =
      revenueMinor !== null
        ? revenueMinor / 100
        : sales !== null && priceUsd !== null
          ? Math.round(sales * priceUsd)
          : null;

    if (priceUsd !== null) {
      priceSum += priceUsd;
      priceCount += 1;
    }
    if (revenueUsd !== null) {
      revSum += revenueUsd;
      revCount += 1;
      if (pt.revenueLowerBound || (revenueMinor === null && pt.salesLowerBound)) {
        hasLbRev = true;
      }
    }
  }

  const fallbackPriceMinor = parseFiniteNumber(comp.product.priceMinor);
  const fallbackPriceUsd = fallbackPriceMinor !== null ? fallbackPriceMinor / 100 : null;
  const avgPriceUsd =
    priceCount > 0 ? Number((priceSum / priceCount).toFixed(2)) : fallbackPriceUsd;

  let avgRevenueUsd: number | null = null;
  let revenueLowerBound = false;
  if (revCount > 0) {
    avgRevenueUsd = Math.round(revSum / revCount);
    revenueLowerBound = hasLbRev;
  } else if (avgSales !== null && avgPriceUsd !== null) {
    avgRevenueUsd = Math.round(avgSales * avgPriceUsd);
    revenueLowerBound = salesLowerBound;
  }

  return {
    avgSales,
    salesLowerBound,
    avgPriceUsd,
    avgRevenueUsd,
    revenueLowerBound
  };
}

export interface CleanupEvaluationOptions {
  mode: CleanupFilterMode;
  salesThreshold: number;
  revenueThreshold: number;
  skipNoData: boolean;
  skipNew: boolean;
  nowMs?: number;
}

export interface CleanupEvaluationResult {
  matched: CompetitorItem[];
  metricsByAsin: Map<string, CompetitorCleanupMetrics>;
  skippedNoData: number;
  skippedNew: number;
  skippedHighRevenue: number;
  skippedMerge: number;
}

export function evaluateCleanupCandidates(
  competitors: CompetitorItem[],
  groupMemberAsins: Set<string>,
  options: CleanupEvaluationOptions
): CleanupEvaluationResult {
  const {
    mode,
    salesThreshold,
    revenueThreshold,
    skipNoData,
    skipNew,
    nowMs = Date.now()
  } = options;

  const matched: CompetitorItem[] = [];
  const metricsByAsin = new Map<string, CompetitorCleanupMetrics>();
  let skippedNoData = 0;
  let skippedNew = 0;
  let skippedHighRevenue = 0;
  let skippedMerge = 0;

  for (const c of competitors) {
    const metrics = getCompetitorCleanupMetrics(c);
    metricsByAsin.set(c.product.asin, metrics);
    const isGroupMember = groupMemberAsins.has(c.product.asin);

    if (mode === 'combined') {
      if (metrics.avgSales === null) {
        if (isGroupMember) continue;
        if (skipNoData) {
          skippedNoData += 1;
          continue;
        }
        matched.push(c);
        continue;
      }
      if (metrics.avgSales >= salesThreshold) {
        continue;
      }
      if (metrics.avgRevenueUsd === null) {
        if (isGroupMember) continue;
        if (skipNoData) {
          skippedNoData += 1;
          continue;
        }
        if (skipNew && isNewProductLaunch(c.product.launchDate, nowMs)) {
          skippedNew += 1;
          continue;
        }
        matched.push(c);
        continue;
      }
      if (metrics.avgRevenueUsd >= revenueThreshold) {
        if (!isGroupMember) {
          skippedHighRevenue += 1;
        }
        continue;
      }
      if (isGroupMember) {
        skippedMerge += 1;
        continue;
      }
      if (skipNew && isNewProductLaunch(c.product.launchDate, nowMs)) {
        skippedNew += 1;
        continue;
      }
      matched.push(c);
      continue;
    }

    if (mode === 'revenue_only') {
      if (metrics.avgRevenueUsd === null) {
        if (isGroupMember) continue;
        if (skipNoData) {
          skippedNoData += 1;
          continue;
        }
        matched.push(c);
        continue;
      }
      if (metrics.avgRevenueUsd < revenueThreshold) {
        if (isGroupMember) {
          skippedMerge += 1;
          continue;
        }
        if (skipNew && isNewProductLaunch(c.product.launchDate, nowMs)) {
          skippedNew += 1;
          continue;
        }
        matched.push(c);
      }
      continue;
    }

    // sales_only
    if (metrics.avgSales === null) {
      if (isGroupMember) continue;
      if (skipNoData) {
        skippedNoData += 1;
        continue;
      }
      matched.push(c);
      continue;
    }
    if (metrics.avgSales < salesThreshold) {
      if (isGroupMember) {
        skippedMerge += 1;
        continue;
      }
      if (skipNew && isNewProductLaunch(c.product.launchDate, nowMs)) {
        skippedNew += 1;
        continue;
      }
      matched.push(c);
    }
  }

  return {
    matched,
    metricsByAsin,
    skippedNoData,
    skippedNew,
    skippedHighRevenue,
    skippedMerge
  };
}

export function countDefaultCleanupCandidates(
  competitors: CompetitorItem[],
  groupMemberAsins: Set<string>,
  salesThreshold = DEFAULT_SALES_THRESHOLD,
  revenueThreshold = DEFAULT_REVENUE_THRESHOLD
): number {
  return evaluateCleanupCandidates(competitors, groupMemberAsins, {
    mode: 'combined',
    salesThreshold,
    revenueThreshold,
    skipNoData: true,
    skipNew: true
  }).matched.length;
}
