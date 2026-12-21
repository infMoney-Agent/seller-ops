import type { CompetitorItem, MonthlyPoint } from './types';

export type NewEntryStatus = 'consecutive' | 'current_only' | 'not_reached';

export type NewEntryFilterKey =
  | 'all'
  | 'current_reached'
  | 'consecutive'
  | 'low_review'
  | 'not_reached';

export interface NewEntrySparklinePoint {
  month: string;
  sales: number | null;
  lowerBound: boolean;
}

export interface NewEntryItem {
  asin: string;
  parentAsin?: string;
  imageUrl?: string;
  titleZh?: string;
  titleEn?: string;
  title?: string;
  sellerRegion?: string;
  sellerName?: string;
  mergedVariantCount: number;
  displayName: string;
  fullTitle: string;
  launchDate: string;
  launchMonth: string;
  ageMonths: number;
  priceMinor?: string;
  reviewCount: number | null;
  latestSales: number | null;
  latestSalesLowerBound: boolean;
  avgMonthlySales: number | null;
  avgMonthlySalesLowerBound: boolean;
  prevSales: number | null;
  status: NewEntryStatus;
  isCurrentReached: boolean;
  isConsecutiveReached: boolean;
  isLowReviewReached: boolean;
  firstReachedMonthIndex: number | null;
  sparkline: NewEntrySparklinePoint[];
}

export interface SuspectedNewEntryItem {
  asin: string;
  parentAsin?: string;
  imageUrl?: string;
  titleZh?: string;
  titleEn?: string;
  title?: string;
  sellerRegion?: string;
  sellerName?: string;
  mergedVariantCount: number;
  displayName: string;
  fullTitle: string;
  earliestMonth: string;
  inferredAgeMonths: number;
  recordedMonthsCount: number;
  priceMinor?: string;
  latestAvgPriceMinor?: string;
  reviewCount: number | null;
  latestSales: number | null;
  latestSalesLowerBound: boolean;
  hasAnySales: boolean;
}

export interface NewEntryOpportunityResult {
  referenceMonth: string;
  referenceMonthLabel: string;
  maxAgeMonths: number;
  salesTarget: number;
  totalDirectSelected: number;
  dedupedParentCount: number;
  missingLaunchDateCount: number;
  missingLaunchDateAsins: string[];
  missingLatestSalesCount: number;
  items: NewEntryItem[];
  suspectedNewItems: SuspectedNewEntryItem[];
  totalNewProducts: number;
  currentReachedCount: number;
  consecutiveReachedCount: number;
  lowReviewReachedCount: number;
  avgLatestSales: number | null;
  avgMonthlySales: number | null;
  recommended: NewEntryItem | null;
}

export const DEFAULT_MAX_AGE_MONTHS = 6;
export const DEFAULT_SALES_TARGET = 300;
export const LOW_REVIEW_THRESHOLD = 100;

const YM_PATTERN = /^(\d{4})-(\d{2})/;

export function parseYearMonth(raw?: string): { year: number; month: number; ym: string } | null {
  if (!raw) return null;
  const match = YM_PATTERN.exec(raw.trim());
  if (!match) return null;
  const year = Number(match[1]);
  const month = Number(match[2]);
  if (!Number.isInteger(year) || !Number.isInteger(month) || month < 1 || month > 12) {
    return null;
  }
  return {
    year,
    month,
    ym: `${String(year).padStart(4, '0')}-${String(month).padStart(2, '0')}`
  };
}

export function diffMonths(fromYm: string, toYm: string): number | null {
  const from = parseYearMonth(fromYm);
  const to = parseYearMonth(toYm);
  if (!from || !to) return null;
  return (to.year - from.year) * 12 + (to.month - from.month);
}

export function shiftYearMonth(ym: string, deltaMonths: number): string {
  const parsed = parseYearMonth(ym);
  if (!parsed) return '';
  const total = parsed.year * 12 + (parsed.month - 1) + deltaMonths;
  const nextYear = Math.floor(total / 12);
  const nextMonth = (((total % 12) + 12) % 12) + 1;
  return `${String(nextYear).padStart(4, '0')}-${String(nextMonth).padStart(2, '0')}`;
}

export function buildRecentMonthSlots(endMonth: string, count: number): string[] {
  const parsed = parseYearMonth(endMonth);
  if (!parsed || count <= 0) return [];
  const slots: string[] = [];
  for (let i = count - 1; i >= 0; i -= 1) {
    slots.push(shiftYearMonth(parsed.ym, -i));
  }
  return slots;
}

function parseFiniteNonNegative(raw?: string): number | null {
  if (raw === undefined || raw === null || raw.trim() === '') return null;
  const n = Number(raw);
  if (!Number.isFinite(n) || n < 0) return null;
  return n;
}

function hasAnyMonthlyMetric(pt: MonthlyPoint): boolean {
  return (
    parseFiniteNonNegative(pt.sales) !== null ||
    parseFiniteNonNegative(pt.revenueMinor) !== null ||
    parseFiniteNonNegative(pt.avgPriceMinor) !== null ||
    (typeof pt.bsrRank === 'number' && Number.isFinite(pt.bsrRank) && pt.bsrRank > 0)
  );
}

export function findEarliestRecordedMonth(points?: MonthlyPoint[]): {
  earliestMonth: string;
  latestMonth: string;
  recordedMonthsCount: number;
  hasAnySales: boolean;
} | null {
  if (!points || points.length === 0) return null;
  const validMonths = new Set<string>();
  let earliest = '';
  let latest = '';
  let hasAnySales = false;
  for (const pt of points) {
    const parsed = parseYearMonth(pt.month);
    if (!parsed || !hasAnyMonthlyMetric(pt)) continue;
    validMonths.add(parsed.ym);
    if (!earliest || parsed.ym < earliest) earliest = parsed.ym;
    if (!latest || parsed.ym > latest) latest = parsed.ym;
    if (parseFiniteNonNegative(pt.sales) !== null) hasAnySales = true;
  }
  if (!earliest) return null;
  return {
    earliestMonth: earliest,
    latestMonth: latest,
    recordedMonthsCount: validMonths.size,
    hasAnySales
  };
}

export function computeLaunchAgeMonths(
  launchDate?: string,
  referenceMonth?: string
): number | null {
  const launch = parseYearMonth(launchDate);
  const ref = parseYearMonth(referenceMonth);
  if (!launch || !ref) return null;
  const delta = diffMonths(launch.ym, ref.ym);
  if (delta === null || delta < 0) return null;
  return delta + 1;
}

function buildPointMap(points?: MonthlyPoint[]): Map<string, MonthlyPoint> {
  const map = new Map<string, MonthlyPoint>();
  if (!points) return map;
  for (const pt of points) {
    const parsed = parseYearMonth(pt.month);
    if (!parsed) continue;
    map.set(parsed.ym, pt);
  }
  return map;
}

function pickReferenceMonth(endMonth: string, competitors: CompetitorItem[]): string {
  const parsedEnd = parseYearMonth(endMonth);
  if (parsedEnd) return parsedEnd.ym;
  let latest = '';
  for (const comp of competitors) {
    for (const pt of comp.points || []) {
      const parsed = parseYearMonth(pt.month);
      if (parsed && parsed.ym > latest) {
        latest = parsed.ym;
      }
    }
  }
  return latest;
}

function formatReferenceMonthShort(ym: string): string {
  const parsed = parseYearMonth(ym);
  if (!parsed) return '本月';
  return `${parsed.month} 月`;
}

function pickDisplayName(comp: CompetitorItem): { displayName: string; fullTitle: string } {
  const raw =
    comp.product.titleZh?.trim() ||
    comp.product.title?.trim() ||
    comp.product.titleEn?.trim() ||
    comp.product.asin;
  const compact = raw.length > 28 ? `${raw.slice(0, 28)}…` : raw;
  return { displayName: compact, fullTitle: raw };
}

function compareRepresentative(
  a: CompetitorItem,
  b: CompetitorItem,
  referenceMonth: string
): number {
  const aSales = parseFiniteNonNegative(buildPointMap(a.points).get(referenceMonth)?.sales);
  const bSales = parseFiniteNonNegative(buildPointMap(b.points).get(referenceMonth)?.sales);
  if (aSales !== null && bSales !== null && aSales !== bSales) {
    return bSales - aSales;
  }
  if (aSales !== null && bSales === null) return -1;
  if (aSales === null && bSales !== null) return 1;

  const aAvg = parseFiniteNonNegative(a.stats.avgMonthlySales);
  const bAvg = parseFiniteNonNegative(b.stats.avgMonthlySales);
  if (aAvg !== null && bAvg !== null && aAvg !== bAvg) {
    return bAvg - aAvg;
  }
  return a.sortOrder - b.sortOrder;
}

function statusPriority(item: NewEntryItem): number {
  if (item.isConsecutiveReached && item.isLowReviewReached) return 4;
  if (item.isConsecutiveReached) return 3;
  if (item.isLowReviewReached) return 2;
  if (item.isCurrentReached) return 1;
  return 0;
}

function compareItemsForDisplay(a: NewEntryItem, b: NewEntryItem): number {
  const pDiff = statusPriority(b) - statusPriority(a);
  if (pDiff !== 0) return pDiff;
  const aSales = a.latestSales ?? -1;
  const bSales = b.latestSales ?? -1;
  if (aSales !== bSales) return bSales - aSales;
  const aRev = a.reviewCount ?? Number.MAX_SAFE_INTEGER;
  const bRev = b.reviewCount ?? Number.MAX_SAFE_INTEGER;
  if (aRev !== bRev) return aRev - bRev;
  return a.ageMonths - b.ageMonths;
}

export function computeNewEntryOpportunity(params: {
  competitors: CompetitorItem[];
  endMonth: string;
  maxAgeMonths: number;
  salesTarget: number;
}): NewEntryOpportunityResult {
  const maxAgeMonths = Math.max(
    1,
    Math.min(60, Math.round(params.maxAgeMonths) || DEFAULT_MAX_AGE_MONTHS)
  );
  const salesTarget = Math.max(1, Math.round(params.salesTarget) || DEFAULT_SALES_TARGET);

  // 仅统计所选直接竞品
  const directSelected = params.competitors.filter(
    (comp) => comp.selected && comp.role === 'ROLE_DIRECT'
  );
  const referenceMonth = pickReferenceMonth(params.endMonth, directSelected);
  const referenceMonthLabel = formatReferenceMonthShort(referenceMonth);
  const prevMonth = referenceMonth ? shiftYearMonth(referenceMonth, -1) : '';
  const recent6Slots = referenceMonth ? buildRecentMonthSlots(referenceMonth, 6) : [];

  // 按父体去重（无父体时按自身 ASIN 独立计）
  const parentGroups = new Map<string, CompetitorItem[]>();
  for (const comp of directSelected) {
    const parentKey =
      comp.product.parentAsin?.trim().toUpperCase() || comp.product.asin.trim().toUpperCase();
    const bucket = parentGroups.get(parentKey);
    if (bucket) {
      bucket.push(comp);
    } else {
      parentGroups.set(parentKey, [comp]);
    }
  }

  let missingLaunchDateCount = 0;
  const missingLaunchDateAsinSet = new Set<string>();
  let missingLatestSalesCount = 0;
  const items: NewEntryItem[] = [];
  const suspectedNewItems: SuspectedNewEntryItem[] = [];

  for (const group of parentGroups.values()) {
    const sorted = group.toSorted((a, b) => compareRepresentative(a, b, referenceMonth));
    const rep = sorted[0];
    if (!rep) continue;

    const launchParsed = parseYearMonth(rep.product.launchDate);
    if (!launchParsed) {
      missingLaunchDateCount += 1;
      for (const member of group) {
        if (!parseYearMonth(member.product.launchDate)) {
          missingLaunchDateAsinSet.add(member.product.asin.trim().toUpperCase());
        }
      }
      if (referenceMonth) {
        const recorded = findEarliestRecordedMonth(
          rep.points?.filter((point) => (parseYearMonth(point.month)?.ym ?? '') <= referenceMonth)
        );
        if (recorded) {
          const inferredDelta = diffMonths(recorded.earliestMonth, referenceMonth);
          if (inferredDelta !== null && inferredDelta >= 0 && inferredDelta + 1 <= maxAgeMonths) {
            const pointMap = buildPointMap(rep.points);
            const latestPoint = pointMap.get(referenceMonth);
            const latestSales = parseFiniteNonNegative(latestPoint?.sales);
            const { displayName, fullTitle } = pickDisplayName(rep);
            suspectedNewItems.push({
              asin: rep.product.asin,
              parentAsin: rep.product.parentAsin,
              imageUrl: rep.product.imageUrl,
              titleZh: rep.product.titleZh,
              titleEn: rep.product.titleEn,
              title: rep.product.title,
              sellerRegion: rep.product.sellerRegion,
              sellerName: rep.product.sellerName,
              mergedVariantCount: group.length,
              displayName,
              fullTitle,
              earliestMonth: recorded.earliestMonth,
              inferredAgeMonths: inferredDelta + 1,
              recordedMonthsCount: recorded.recordedMonthsCount,
              priceMinor: rep.product.priceMinor,
              latestAvgPriceMinor: latestPoint?.avgPriceMinor,
              reviewCount: parseFiniteNonNegative(rep.product.reviewCount),
              latestSales,
              latestSalesLowerBound: Boolean(latestPoint?.salesLowerBound),
              hasAnySales: recorded.hasAnySales
            });
          }
        }
      }
      continue;
    }

    if (!referenceMonth) continue;
    const monthDelta = diffMonths(launchParsed.ym, referenceMonth);
    if (monthDelta === null || monthDelta < 0) {
      // 上架时间晚于基准月，不在该基准月的新品统计内
      continue;
    }

    const ageMonths = monthDelta + 1;
    if (ageMonths > maxAgeMonths) {
      continue;
    }

    const pointMap = buildPointMap(rep.points);
    const latestPoint = pointMap.get(referenceMonth);
    const prevPoint = prevMonth ? pointMap.get(prevMonth) : undefined;
    const latestSales = parseFiniteNonNegative(latestPoint?.sales);
    const prevSales = parseFiniteNonNegative(prevPoint?.sales);

    if (latestSales === null) {
      missingLatestSalesCount += 1;
    }

    const isCurrentReached = latestSales !== null && latestSales >= salesTarget;
    const isConsecutiveReached = isCurrentReached && prevSales !== null && prevSales >= salesTarget;
    const status: NewEntryStatus = isConsecutiveReached
      ? 'consecutive'
      : isCurrentReached
        ? 'current_only'
        : 'not_reached';

    const reviewCount = parseFiniteNonNegative(rep.product.reviewCount);
    const isLowReviewReached =
      isCurrentReached && reviewCount !== null && reviewCount < LOW_REVIEW_THRESHOLD;

    // 计算自上架以来的首次达标月份（第 N 月）及上架以来月均销量
    let firstReachedMonthIndex: number | null = null;
    let sumSalesSinceLaunch = 0;
    let validMonthsSinceLaunch = 0;
    let anyLowerBoundSinceLaunch = false;
    for (let offset = 0; offset < ageMonths; offset += 1) {
      const ym = shiftYearMonth(launchParsed.ym, offset);
      const pt = pointMap.get(ym);
      const val = parseFiniteNonNegative(pt?.sales);
      if (val !== null) {
        sumSalesSinceLaunch += val;
        validMonthsSinceLaunch += 1;
        if (pt?.salesLowerBound) anyLowerBoundSinceLaunch = true;
        if (firstReachedMonthIndex === null && val >= salesTarget) {
          firstReachedMonthIndex = offset + 1;
        }
      }
    }

    const statsAvgMonthlySales = parseFiniteNonNegative(rep.stats.avgMonthlySales);
    const avgMonthlySales =
      validMonthsSinceLaunch > 0
        ? Math.round(sumSalesSinceLaunch / validMonthsSinceLaunch)
        : statsAvgMonthlySales;
    const avgMonthlySalesLowerBound =
      validMonthsSinceLaunch > 0
        ? anyLowerBoundSinceLaunch
        : Boolean(rep.stats.avgMonthlySalesLowerBound);

    // 近 6 月走势：仅展示上架月份及之后的点位
    const sparkline: NewEntrySparklinePoint[] = recent6Slots
      .filter((ym) => ym >= launchParsed.ym)
      .map((ym) => {
        const pt = pointMap.get(ym);
        return {
          month: ym,
          sales: parseFiniteNonNegative(pt?.sales),
          lowerBound: Boolean(pt?.salesLowerBound)
        };
      });

    const { displayName, fullTitle } = pickDisplayName(rep);

    items.push({
      asin: rep.product.asin,
      parentAsin: rep.product.parentAsin,
      imageUrl: rep.product.imageUrl,
      titleZh: rep.product.titleZh,
      titleEn: rep.product.titleEn,
      title: rep.product.title,
      sellerRegion: rep.product.sellerRegion,
      sellerName: rep.product.sellerName,
      mergedVariantCount: group.length,
      displayName,
      fullTitle,
      launchDate: rep.product.launchDate || launchParsed.ym,
      launchMonth: launchParsed.ym,
      ageMonths,
      priceMinor: rep.product.priceMinor,
      reviewCount,
      latestSales,
      latestSalesLowerBound: Boolean(latestPoint?.salesLowerBound),
      avgMonthlySales,
      avgMonthlySalesLowerBound,
      prevSales,
      status,
      isCurrentReached,
      isConsecutiveReached,
      isLowReviewReached,
      firstReachedMonthIndex,
      sparkline
    });
  }

  items.sort(compareItemsForDisplay);
  suspectedNewItems.sort((a, b) => {
    if (a.inferredAgeMonths !== b.inferredAgeMonths) {
      return a.inferredAgeMonths - b.inferredAgeMonths;
    }
    const aSales = a.latestSales ?? -1;
    const bSales = b.latestSales ?? -1;
    if (aSales !== bSales) return bSales - aSales;
    return a.asin.localeCompare(b.asin);
  });

  const currentReachedCount = items.filter((item) => item.isCurrentReached).length;
  const consecutiveReachedCount = items.filter((item) => item.isConsecutiveReached).length;
  const lowReviewReachedCount = items.filter((item) => item.isLowReviewReached).length;
  const avgLatestSales = computeAverageNumber(items.map((item) => item.latestSales));
  const avgMonthlySales = computeAverageNumber(items.map((item) => item.avgMonthlySales));
  const recommended = items.length > 0 ? items[0] : null;

  return {
    referenceMonth,
    referenceMonthLabel,
    maxAgeMonths,
    salesTarget,
    totalDirectSelected: directSelected.length,
    dedupedParentCount: parentGroups.size,
    missingLaunchDateCount,
    missingLaunchDateAsins: Array.from(missingLaunchDateAsinSet),
    missingLatestSalesCount,
    items,
    suspectedNewItems,
    totalNewProducts: items.length,
    currentReachedCount,
    consecutiveReachedCount,
    lowReviewReachedCount,
    avgLatestSales,
    avgMonthlySales,
    recommended
  };
}

export function computeAverageNumber(values: Array<number | null | undefined>): number | null {
  let sum = 0;
  let count = 0;
  for (const v of values) {
    if (typeof v === 'number' && Number.isFinite(v)) {
      sum += v;
      count += 1;
    }
  }
  return count > 0 ? Math.round(sum / count) : null;
}

export function filterNewEntryItems(
  items: NewEntryItem[],
  filter: NewEntryFilterKey
): NewEntryItem[] {
  switch (filter) {
    case 'current_reached':
      return items.filter((item) => item.isCurrentReached);
    case 'consecutive':
      return items.filter((item) => item.isConsecutiveReached);
    case 'low_review':
      return items.filter((item) => item.isLowReviewReached);
    case 'not_reached':
      return items.filter((item) => !item.isCurrentReached);
    case 'all':
    default:
      return items;
  }
}
