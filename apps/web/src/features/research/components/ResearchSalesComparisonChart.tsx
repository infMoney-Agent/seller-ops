'use client';

/* oxlint-disable jsx-a11y/no-noninteractive-tabindex -- Named scroll regions require keyboard scrolling. */

import {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
  type MouseEvent as ReactMouseEvent
} from 'react';
import { cn } from '@/lib/utils';
import {
  formatBpPercent,
  formatInteger,
  formatMinorUSD,
  formatRatioBp,
  type MonthlyPoint
} from '../types';

export interface SalesComparisonSubject {
  asin: string;
  title?: string;
  roleLabel?: string;
  isPrimary?: boolean;
  points: MonthlyPoint[];
}

export interface ResearchSalesComparisonChartProps {
  subjects: SalesComparisonSubject[];
  activeAsin: string;
  endMonth: string;
  range: 12 | 24 | 60;
  launchDate?: string;
  yoyBp?: number;
  peakValleyRatioBp?: string;
  onSelectSubject?: (asin: string) => void;
}

type MetricKey = 'sales' | 'price' | 'revenue';
type SortField = 'avgSales' | 'avgPrice' | 'avgRevenue';

const PRODUCT_COLORS = [
  '#2563eb', // blue-600 (primary)
  '#7c3aed', // violet-600
  '#a855f7', // purple-500
  '#e11d48', // rose-600
  '#0284c7', // sky-600
  '#059669', // emerald-600
  '#ea580c', // orange-600
  '#db2777' // pink-600
];

function shortMonthLabel(ym: string): string {
  return ym.length === 7 ? ym.slice(2) : ym;
}

function formatWanAxis(val: number): string {
  if (val <= 0) return '0';
  if (val >= 10000) return `${Number((val / 10000).toFixed(1))}万`;
  return Math.round(val).toLocaleString('zh-CN');
}

function buildMonthSlots(endMonth: string, count: number): string[] {
  const match = /^(\d{4})-(\d{2})$/.exec(endMonth);
  if (!match) return [];
  let year = Number(match[1]);
  let month = Number(match[2]);
  const out: string[] = [];
  for (let i = 0; i < count; i++) {
    out.unshift(`${year}-${String(month).padStart(2, '0')}`);
    month -= 1;
    if (month === 0) {
      month = 12;
      year -= 1;
    }
  }
  return out;
}

function parseFiniteNumber(raw?: string): number | null {
  if (raw === undefined || raw === null || raw === '') return null;
  const n = Number(raw);
  return Number.isFinite(n) ? n : null;
}

function getPointMetrics(pt?: MonthlyPoint): {
  sales: number | null;
  priceUsd: number | null;
  revenueUsd: number | null;
  salesLowerBound: boolean;
  revenueLowerBound: boolean;
  avgPriceDerived: boolean;
} {
  if (!pt) {
    return {
      sales: null,
      priceUsd: null,
      revenueUsd: null,
      salesLowerBound: false,
      revenueLowerBound: false,
      avgPriceDerived: false
    };
  }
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
  return {
    sales,
    priceUsd,
    revenueUsd,
    salesLowerBound: Boolean(pt.salesLowerBound),
    revenueLowerBound: Boolean(
      pt.revenueLowerBound || (revenueMinor === null && pt.salesLowerBound)
    ),
    avgPriceDerived: Boolean(pt.avgPriceDerived)
  };
}

function formatUsdWhole(val: number): string {
  return '$' + Math.round(val).toLocaleString('zh-CN');
}

function formatUsdPrice(val: number): string {
  return '$' + val.toFixed(2);
}

interface ComputedProduct {
  asin: string;
  title?: string;
  roleLabel: string;
  isPrimary: boolean;
  color: string;
  byMonth: Map<string, MonthlyPoint>;
  sales: Array<number | null>;
  prices: Array<number | null>;
  revenues: Array<number | null>;
  salesLowerBound: boolean[];
  revenueLowerBound: boolean[];
  avgSales: number | null;
  avgPrice: number | null;
  avgRevenue: number | null;
  hasLowerBoundSales: boolean;
  hasLowerBoundRevenue: boolean;
}

function computeDefaultSelection(
  products: ComputedProduct[],
  activeAsin: string
): Record<string, boolean> {
  if (products.length <= 3) {
    const all: Record<string, boolean> = {};
    for (const p of products) all[p.asin] = true;
    return all;
  }
  const topPeers = products
    .filter((p) => p.asin !== activeAsin)
    .toSorted((a, b) => (b.avgSales ?? -1) - (a.avgSales ?? -1))
    .slice(0, 2);
  const selectedSet = new Set([activeAsin, ...topPeers.map((p) => p.asin)]);
  const next: Record<string, boolean> = {};
  for (const p of products) {
    next[p.asin] = selectedSet.has(p.asin);
  }
  return next;
}

export function ResearchSalesComparisonChart({
  subjects,
  activeAsin,
  endMonth,
  range,
  launchDate,
  yoyBp,
  peakValleyRatioBp,
  onSelectSubject
}: ResearchSalesComparisonChartProps) {
  const matrixHeadingId = useId();
  const chartContainerRef = useRef<HTMLDivElement | null>(null);
  const [containerWidth, setContainerWidth] = useState<number>(860);

  const slots = useMemo(() => buildMonthSlots(endMonth, range), [endMonth, range]);
  const launchMonth = useMemo(
    () => (launchDate && /^\d{4}-\d{2}/.test(launchDate) ? launchDate.slice(0, 7) : ''),
    [launchDate]
  );

  // Measure SVG container width for crisp rendering without text distortion
  useEffect(() => {
    const el = chartContainerRef.current;
    if (!el || typeof ResizeObserver === 'undefined') return;
    const updateWidth = () => {
      const next = Math.floor(el.clientWidth);
      if (next > 120) setContainerWidth(next);
    };
    updateWidth();
    const observer = new ResizeObserver(updateWidth);
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  const products = useMemo<ComputedProduct[]>(() => {
    return subjects.map((subj, idx) => {
      const byMonth = new Map<string, MonthlyPoint>();
      for (const pt of subj.points) byMonth.set(pt.month, pt);

      const sales: Array<number | null> = [];
      const prices: Array<number | null> = [];
      const revenues: Array<number | null> = [];
      const salesLowerBound: boolean[] = [];
      const revenueLowerBound: boolean[] = [];

      let salesSum = 0;
      let salesCount = 0;
      let priceSum = 0;
      let priceCount = 0;
      let revSum = 0;
      let revCount = 0;
      let hasLbSales = false;
      let hasLbRev = false;

      for (const m of slots) {
        const metrics = getPointMetrics(byMonth.get(m));
        sales.push(metrics.sales);
        prices.push(metrics.priceUsd);
        revenues.push(metrics.revenueUsd);
        salesLowerBound.push(metrics.salesLowerBound);
        revenueLowerBound.push(metrics.revenueLowerBound);

        if (metrics.sales !== null) {
          salesSum += metrics.sales;
          salesCount += 1;
          if (metrics.salesLowerBound) hasLbSales = true;
        }
        if (metrics.priceUsd !== null) {
          priceSum += metrics.priceUsd;
          priceCount += 1;
        }
        if (metrics.revenueUsd !== null) {
          revSum += metrics.revenueUsd;
          revCount += 1;
          if (metrics.revenueLowerBound) hasLbRev = true;
        }
      }

      return {
        asin: subj.asin,
        title: subj.title,
        roleLabel: subj.roleLabel || (subj.isPrimary ? '主款' : '竞品'),
        isPrimary: Boolean(subj.isPrimary),
        color: PRODUCT_COLORS[idx % PRODUCT_COLORS.length],
        byMonth,
        sales,
        prices,
        revenues,
        salesLowerBound,
        revenueLowerBound,
        avgSales: salesCount > 0 ? Math.round(salesSum / salesCount) : null,
        avgPrice: priceCount > 0 ? Number((priceSum / priceCount).toFixed(2)) : null,
        avgRevenue: revCount > 0 ? Math.round(revSum / revCount) : null,
        hasLowerBoundSales: hasLbSales,
        hasLowerBoundRevenue: hasLbRev
      };
    });
  }, [subjects, slots]);

  const subjectKey = useMemo(() => subjects.map((s) => s.asin).join(','), [subjects]);

  const [selectedMap, setSelectedMap] = useState<Record<string, boolean>>(() =>
    computeDefaultSelection(products, activeAsin)
  );
  const prevSubjectKeyRef = useRef(subjectKey);

  // Reset default selection only when the underlying subject pool changes (e.g. another research item)
  useEffect(() => {
    if (prevSubjectKeyRef.current !== subjectKey) {
      prevSubjectKeyRef.current = subjectKey;
      setSelectedMap(computeDefaultSelection(products, activeAsin));
    }
  }, [subjectKey, products, activeAsin]);

  // Always keep activeAsin selected when user switches main subject
  useEffect(() => {
    if (!activeAsin) return;
    setSelectedMap((prev) => (prev[activeAsin] ? prev : { ...prev, [activeAsin]: true }));
  }, [activeAsin]);

  const [metric, setMetric] = useState<MetricKey>('sales');
  const [hoveredAsin, setHoveredAsin] = useState<string | null>(null);
  const [selectedMonth, setSelectedMonth] = useState<string>('');
  const [sortBy, setSortBy] = useState<SortField>('avgSales');
  const [sortAsc, setSortAsc] = useState<boolean>(false);
  const [sortStatusMessage, setSortStatusMessage] = useState<string>('');
  const [tableOpen, setTableOpen] = useState<boolean>(false);
  const [tooltipState, setTooltipState] = useState<{
    monthIdx: number;
    left: number;
    top: number;
  } | null>(null);

  const activeProduct = useMemo(
    () => products.find((p) => p.asin === activeAsin) || products[0],
    [products, activeAsin]
  );

  // Pick a sensible default focused month: latest month with any data for activeProduct, else last slot
  const defaultFocusMonth = useMemo(() => {
    if (slots.length === 0) return '';
    if (activeProduct) {
      for (let i = slots.length - 1; i >= 0; i--) {
        if (
          activeProduct.sales[i] !== null ||
          activeProduct.prices[i] !== null ||
          activeProduct.revenues[i] !== null
        ) {
          return slots[i];
        }
      }
    }
    return slots[slots.length - 1] || '';
  }, [slots, activeProduct]);

  const activeMonth =
    selectedMonth && slots.includes(selectedMonth) ? selectedMonth : defaultFocusMonth;
  const focusedMonthIdx = Math.max(0, slots.indexOf(activeMonth));

  const selectedProducts = useMemo(() => {
    const picked = products.filter((p) => selectedMap[p.asin]);
    if (picked.length > 0) return picked;
    return activeProduct ? [activeProduct] : [];
  }, [products, selectedMap, activeProduct]);

  const handleToggleProduct = useCallback(
    (asin: string) => {
      setSelectedMap((prev) => {
        const currentlySelected = Boolean(prev[asin]);
        const selectedCount = products.filter((p) => prev[p.asin]).length;
        if (currentlySelected && selectedCount <= 1) return prev;
        return { ...prev, [asin]: !currentlySelected };
      });
    },
    [products]
  );

  const handleSelectPreset = useCallback(
    (preset: 'top3' | 'onlyMain' | 'all') => {
      const mainKey = activeProduct?.asin || activeAsin;
      if (preset === 'onlyMain') {
        const next: Record<string, boolean> = {};
        for (const p of products) next[p.asin] = p.asin === mainKey;
        setSelectedMap(next);
        return;
      }
      if (preset === 'all') {
        const next: Record<string, boolean> = {};
        for (const p of products) next[p.asin] = true;
        setSelectedMap(next);
        return;
      }
      setSelectedMap(computeDefaultSelection(products, mainKey));
    },
    [products, activeProduct, activeAsin]
  );

  const handleSelectMain = useCallback(
    (asin: string) => {
      setSelectedMap((prev) => ({ ...prev, [asin]: true }));
      onSelectSubject?.(asin);
    },
    [onSelectSubject]
  );

  const handleSortTable = useCallback(
    (field: SortField, label: string) => {
      const nextAsc = sortBy === field ? !sortAsc : false;
      setSortBy(field);
      setSortAsc(nextAsc);
      setSortStatusMessage(
        `已按${label}${nextAsc ? '升序' : '降序'}排列，共 ${products.length} 款商品`
      );
    },
    [sortBy, sortAsc, products.length]
  );

  const sortedProducts = useMemo(() => {
    const mainKey = activeProduct?.asin || activeAsin;
    return products.toSorted((a, b) => {
      if (a.asin === mainKey) return -1;
      if (b.asin === mainKey) return 1;
      const va = a[sortBy];
      const vb = b[sortBy];
      if (va === null && vb === null) return 0;
      if (va === null) return 1;
      if (vb === null) return -1;
      return sortAsc ? va - vb : vb - va;
    });
  }, [products, activeProduct, activeAsin, sortBy, sortAsc]);

  const maxAvgSales = useMemo(() => {
    let max = 0;
    for (const p of products) {
      if (p.avgSales !== null && p.avgSales > max) max = p.avgSales;
    }
    return max;
  }, [products]);

  const getSeriesData = useCallback((p: ComputedProduct, m: MetricKey) => {
    if (m === 'sales') return p.sales;
    if (m === 'price') return p.prices;
    return p.revenues;
  }, []);

  // Chart geometry & scales
  const width = Math.max(540, containerWidth);
  const height = 340;
  const padLeft = 64;
  const padRight = 24;
  const padTop = 24;
  const padBottom = 34;
  const plotW = Math.max(120, width - padLeft - padRight);
  const plotH = Math.max(120, height - padTop - padBottom);
  const xStep = slots.length > 0 ? plotW / slots.length : plotW;

  const getX = useCallback((idx: number) => padLeft + xStep * idx + xStep / 2, [xStep]);

  const { yMin, yMax } = useMemo(() => {
    const vals: number[] = [];
    for (const p of selectedProducts) {
      for (const v of getSeriesData(p, metric)) {
        if (v !== null && Number.isFinite(v)) vals.push(v);
      }
    }
    if (vals.length === 0) return { yMin: 0, yMax: 100 };
    const rawMin = Math.min(...vals);
    const rawMax = Math.max(...vals);
    if (metric === 'price') {
      const min = Math.max(0, Math.floor(rawMin * 0.92 * 10) / 10);
      let max = Math.ceil(rawMax * 1.08 * 10) / 10;
      if (max <= min) max = min + 1;
      return { yMin: min, yMax: max };
    }
    const max = rawMax > 0 ? rawMax * 1.12 : 10;
    return { yMin: 0, yMax: max };
  }, [selectedProducts, metric, getSeriesData]);

  const getY = useCallback(
    (v: number) => padTop + plotH - ((v - yMin) / Math.max(1e-6, yMax - yMin)) * plotH,
    [plotH, yMin, yMax]
  );

  // Build segmented SVG paths (breaks on missing months instead of bridging across gaps)
  const buildSegments = useCallback(
    (series: Array<number | null>, yFn: (v: number) => number): string[] => {
      const segs: string[] = [];
      let cur = '';
      series.forEach((v, idx) => {
        if (v === null) {
          if (cur) {
            segs.push(cur);
            cur = '';
          }
          return;
        }
        const x = getX(idx);
        const y = yFn(v);
        cur += cur ? ` L ${x.toFixed(1)} ${y.toFixed(1)}` : `M ${x.toFixed(1)} ${y.toFixed(1)}`;
      });
      if (cur) segs.push(cur);
      return segs;
    },
    [getX]
  );

  // Order selected series so main subject is always drawn on top
  const orderedSelectedProducts = useMemo(() => {
    const mainKey = activeProduct?.asin || activeAsin;
    return selectedProducts.toSorted((a, b) => {
      if (a.asin === mainKey) return 1;
      if (b.asin === mainKey) return -1;
      return 0;
    });
  }, [selectedProducts, activeProduct, activeAsin]);

  const yTicks = useMemo(() => {
    const count = 4;
    return Array.from({ length: count + 1 }, (_, t) => {
      const ratio = t / count;
      const val = yMin + (yMax - yMin) * ratio;
      const y = padTop + plotH - plotH * ratio;
      const label =
        metric === 'price'
          ? `$${val.toFixed(1)}`
          : metric === 'revenue'
            ? `$${formatWanAxis(val)}`
            : formatWanAxis(val);
      return { y, label, isBaseline: t === 0 };
    });
  }, [yMin, yMax, plotH, metric]);

  const launchSlotIdx = launchMonth ? slots.indexOf(launchMonth) : -1;
  const preLaunchEndX =
    launchSlotIdx > 0
      ? padLeft + launchSlotIdx * xStep
      : launchMonth && slots.length > 0 && slots[slots.length - 1] < launchMonth
        ? width - padRight
        : 0;

  const labelStep = slots.length <= 12 ? 1 : slots.length <= 24 ? 2 : 6;

  // Active subject summary cards & monthly table data
  const activeByMonth = activeProduct?.byMonth;
  const activePoint = activeMonth && activeByMonth ? activeByMonth.get(activeMonth) : undefined;
  const activeBeforeLaunch = Boolean(launchMonth && activeMonth && activeMonth < launchMonth);
  const hasLowerBound = useMemo(
    () => selectedProducts.some((p) => p.hasLowerBoundSales || p.hasLowerBoundRevenue),
    [selectedProducts]
  );

  const summaryCards = useMemo(() => {
    let peak: { month: string; sales: number; priceMinor?: string } | null = null;
    let valley: { month: string; sales: number; priceMinor?: string } | null = null;
    let totalSales = 0;
    let validCount = 0;
    if (activeByMonth) {
      for (const m of slots) {
        const pt = activeByMonth.get(m);
        if (pt?.sales !== undefined) {
          const s = Number(pt.sales);
          if (Number.isFinite(s)) {
            totalSales += s;
            validCount += 1;
            if (!peak || s > peak.sales)
              peak = { month: m, sales: s, priceMinor: pt.avgPriceMinor };
            if (!valley || s < valley.sales)
              valley = { month: m, sales: s, priceMinor: pt.avgPriceMinor };
          }
        }
      }
    }
    return { peak, valley, totalSales, validCount };
  }, [slots, activeByMonth]);

  const ratioNum = peakValleyRatioBp ? Number(peakValleyRatioBp) / 10000 : null;

  const handleChartColumnMove = useCallback(
    (event: ReactMouseEvent<SVGRectElement>, monthIdx: number) => {
      const container = chartContainerRef.current;
      if (!container) return;
      const rect = container.getBoundingClientRect();
      const tooltipW = 296;
      const tooltipH = Math.min(260, 56 + selectedProducts.length * 34);
      let left = event.clientX - rect.left + 16;
      if (left + tooltipW > rect.width) {
        left = Math.max(8, event.clientX - rect.left - tooltipW - 12);
      }
      const top = Math.max(8, Math.min(rect.height - tooltipH, event.clientY - rect.top - 20));
      setTooltipState({ monthIdx, left, top });
    },
    [selectedProducts.length]
  );

  const handleChartColumnLeave = useCallback(() => {
    setTooltipState(null);
  }, []);

  if (slots.length === 0 || !activeProduct) {
    return <div className='py-6 text-center text-xs text-muted-foreground'>暂无月度数据</div>;
  }

  const activeFocusedSales = activeProduct.sales[focusedMonthIdx];
  const activeFocusedPrice = activeProduct.prices[focusedMonthIdx];
  const activeFocusedRevenue = activeProduct.revenues[focusedMonthIdx];
  const activeFocusedSalesLb = activeProduct.salesLowerBound[focusedMonthIdx];
  const activeFocusedRevLb = activeProduct.revenueLowerBound[focusedMonthIdx];
  const top3Count = Math.min(3, products.length);

  return (
    <div className='space-y-4'>
      {/* 模块一：多商品横向指标对比矩阵（多商品池时展示） */}
      {products.length > 1 ? (
        <div className='space-y-3 rounded-xl border border-border/70 bg-muted/20 p-3.5'>
          <div className='flex flex-col gap-2.5 sm:flex-row sm:items-center sm:justify-between'>
            <div className='flex flex-wrap items-center gap-2'>
              <h4 id={matrixHeadingId} className='text-xs font-bold text-foreground'>
                多商品横向指标对比矩阵
              </h4>
              <span className='text-[11px] text-muted-foreground'>
                点击行可设为对比主款 · 勾选框控制下方趋势图显示
              </span>
            </div>
            <div className='flex flex-wrap items-center gap-1.5'>
              {products.length > 3 ? (
                <button
                  type='button'
                  onClick={() => handleSelectPreset('top3')}
                  className='min-h-7 rounded-lg border border-border bg-card px-2.5 py-1 text-[11px] font-medium text-foreground transition hover:bg-muted'
                >
                  推荐：主体 + Top2竞品 ({top3Count}款)
                </button>
              ) : null}
              <button
                type='button'
                onClick={() => handleSelectPreset('onlyMain')}
                className='min-h-7 rounded-lg border border-border bg-card px-2.5 py-1 text-[11px] font-medium text-foreground transition hover:bg-muted'
              >
                仅看当前主体 (1款)
              </button>
              <button
                type='button'
                onClick={() => handleSelectPreset('all')}
                className='min-h-7 rounded-lg border border-border bg-card px-2.5 py-1 text-[11px] font-medium text-foreground transition hover:bg-muted'
              >
                显示全池 ({products.length}款)
              </button>
            </div>
          </div>

          <div
            tabIndex={0}
            role='region'
            aria-labelledby={matrixHeadingId}
            className='overflow-x-auto rounded-xl border border-border/80 bg-card'
          >
            <table className='w-full min-w-[760px] border-collapse text-left text-xs'>
              <caption className='sr-only'>
                多商品横向指标对比矩阵，支持按周期月均销量、成交均价与月均销售额排序
              </caption>
              <thead>
                <tr className='border-b border-border/80 bg-muted/45 text-muted-foreground'>
                  <th scope='col' className='w-12 px-2.5 py-2 text-center font-semibold'>
                    对比
                  </th>
                  <th scope='col' className='px-3 py-2 font-semibold'>
                    ASIN / 角色定位
                  </th>
                  <th
                    scope='col'
                    aria-sort={
                      sortBy === 'avgSales' ? (sortAsc ? 'ascending' : 'descending') : undefined
                    }
                    className='p-0 font-semibold'
                  >
                    <button
                      type='button'
                      onClick={() => handleSortTable('avgSales', `${range}月月均销量`)}
                      className='inline-flex min-h-8 w-full items-center gap-1 px-3 py-2 text-left font-semibold text-muted-foreground transition hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-ring'
                    >
                      <span>{range}月月均销量</span>
                      {sortBy === 'avgSales' ? (
                        <span aria-hidden='true' className='text-foreground'>
                          {sortAsc ? '↑' : '↓'}
                        </span>
                      ) : null}
                    </button>
                  </th>
                  <th scope='col' className='w-28 px-3 py-2 font-semibold'>
                    销量体量条
                  </th>
                  <th
                    scope='col'
                    aria-sort={
                      sortBy === 'avgPrice' ? (sortAsc ? 'ascending' : 'descending') : undefined
                    }
                    className='p-0 font-semibold'
                  >
                    <button
                      type='button'
                      onClick={() => handleSortTable('avgPrice', `${range}月成交均价`)}
                      className='inline-flex min-h-8 w-full items-center gap-1 px-3 py-2 text-left font-semibold text-muted-foreground transition hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-ring'
                    >
                      <span>{range}月成交均价</span>
                      {sortBy === 'avgPrice' ? (
                        <span aria-hidden='true' className='text-foreground'>
                          {sortAsc ? '↑' : '↓'}
                        </span>
                      ) : null}
                    </button>
                  </th>
                  <th
                    scope='col'
                    aria-sort={
                      sortBy === 'avgRevenue' ? (sortAsc ? 'ascending' : 'descending') : undefined
                    }
                    className='p-0 font-semibold'
                  >
                    <button
                      type='button'
                      onClick={() => handleSortTable('avgRevenue', `${range}月月均销售额`)}
                      className='inline-flex min-h-8 w-full items-center gap-1 px-3 py-2 text-left font-semibold text-muted-foreground transition hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-ring'
                    >
                      <span>{range}月月均销售额</span>
                      {sortBy === 'avgRevenue' ? (
                        <span aria-hidden='true' className='text-foreground'>
                          {sortAsc ? '↑' : '↓'}
                        </span>
                      ) : null}
                    </button>
                  </th>
                  <th scope='col' className='px-3 py-2 font-semibold'>
                    聚焦月 ({shortMonthLabel(activeMonth)}) 销量 / 均价 / 销售额
                  </th>
                  <th scope='col' className='px-3 py-2 text-right font-semibold'>
                    操作
                  </th>
                </tr>
              </thead>
              <tbody className='divide-y divide-border/60'>
                {sortedProducts.map((p) => {
                  const isMain = p.asin === activeProduct.asin;
                  const isSelected = Boolean(selectedMap[p.asin]);
                  const barPct =
                    maxAvgSales > 0 && p.avgSales !== null
                      ? Math.max(3, Math.round((p.avgSales / maxAvgSales) * 100))
                      : 0;
                  const curSales = p.sales[focusedMonthIdx];
                  const curPrice = p.prices[focusedMonthIdx];
                  const curRev = p.revenues[focusedMonthIdx];
                  const curSalesLb = p.salesLowerBound[focusedMonthIdx];
                  const curRevLb = p.revenueLowerBound[focusedMonthIdx];

                  const roleBadgeClass = p.isPrimary
                    ? 'bg-slate-800 text-white dark:bg-slate-200 dark:text-slate-900 font-medium'
                    : p.roleLabel === '同父体子体'
                      ? 'border border-purple-200 bg-purple-50 text-purple-700 dark:border-purple-800 dark:bg-purple-950/50 dark:text-purple-200'
                      : 'bg-muted text-muted-foreground';

                  return (
                    <tr
                      key={p.asin}
                      onClick={() => handleSelectMain(p.asin)}
                      onMouseEnter={() => setHoveredAsin(p.asin)}
                      onMouseLeave={() => setHoveredAsin(null)}
                      className={cn(
                        'cursor-pointer transition-colors',
                        isMain
                          ? 'bg-blue-50/70 hover:bg-blue-50 dark:bg-blue-950/35 dark:hover:bg-blue-950/50'
                          : 'hover:bg-muted/40'
                      )}
                    >
                      <td
                        className='px-2.5 py-2 text-center'
                        onClick={(e) => {
                          e.stopPropagation();
                        }}
                      >
                        <input
                          type='checkbox'
                          aria-label={`在趋势图中显示 ${p.asin}`}
                          checked={isSelected}
                          onChange={() => handleToggleProduct(p.asin)}
                          style={{ '--sibling-accent': p.color } as CSSProperties}
                          className='sibling-curve-checkbox h-4 w-4 cursor-pointer rounded border-border align-middle'
                        />
                      </td>
                      <th scope='row' className='px-3 py-2 font-normal'>
                        <div className='flex flex-wrap items-center gap-1.5'>
                          <span
                            className='h-2.5 w-2.5 shrink-0 rounded-full'
                            style={{ backgroundColor: p.color }}
                          />
                          <span className='font-mono font-bold text-foreground'>{p.asin}</span>
                          <span className={cn('rounded px-1.5 py-0.5 text-[11px]', roleBadgeClass)}>
                            {p.roleLabel}
                          </span>
                          {isMain ? (
                            <span className='rounded bg-blue-600 px-1.5 py-0.5 text-[11px] font-semibold text-white'>
                              当前主体
                            </span>
                          ) : null}
                        </div>
                      </th>
                      <td className='px-3 py-2 font-semibold text-foreground tabular-nums'>
                        {p.avgSales !== null
                          ? `${p.hasLowerBoundSales ? '≥ ' : ''}${formatInteger(p.avgSales)} 件/月`
                          : '—'}
                      </td>
                      <td className='px-3 py-2'>
                        <span className='sr-only'>相对销量占比 {barPct}%</span>
                        <div
                          aria-hidden='true'
                          className='h-2 w-full overflow-hidden rounded-full bg-muted'
                        >
                          <div
                            className='h-full rounded-full transition-all'
                            style={{ width: `${barPct}%`, backgroundColor: p.color }}
                          />
                        </div>
                      </td>
                      <td className='px-3 py-2 font-semibold text-amber-700 tabular-nums dark:text-amber-400'>
                        {p.avgPrice !== null ? formatUsdPrice(p.avgPrice) : '—'}
                      </td>
                      <td className='px-3 py-2 font-semibold text-emerald-700 tabular-nums dark:text-emerald-400'>
                        {p.avgRevenue !== null
                          ? `${p.hasLowerBoundRevenue ? '≥ ' : ''}${formatUsdWhole(p.avgRevenue)}/月`
                          : '—'}
                      </td>
                      <td className='px-3 py-2 text-muted-foreground tabular-nums'>
                        <span className='font-semibold text-foreground'>
                          {curSales !== null
                            ? `${curSalesLb ? '≥ ' : ''}${formatInteger(curSales)} 件`
                            : '—'}
                        </span>
                        <span className='mx-1'>·</span>
                        <span className='font-medium text-amber-700 dark:text-amber-400'>
                          {curPrice !== null ? formatUsdPrice(curPrice) : '—'}
                        </span>
                        <span className='mx-1'>·</span>
                        <span className='font-medium text-emerald-700 dark:text-emerald-400'>
                          {curRev !== null
                            ? `${curRevLb ? '≥ ' : ''}${formatUsdWhole(curRev)}`
                            : '—'}
                        </span>
                      </td>
                      <td className='px-3 py-2 text-right'>
                        {isMain ? (
                          <span className='text-[11px] font-semibold text-blue-600 dark:text-blue-400'>
                            对比基准
                          </span>
                        ) : (
                          <button
                            type='button'
                            onClick={(e) => {
                              e.stopPropagation();
                              handleSelectMain(p.asin);
                            }}
                            className='min-h-6 rounded border border-border bg-background px-2 py-0.5 text-[11px] font-medium text-foreground transition hover:bg-muted'
                          >
                            设为主体
                          </button>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
          <div role='status' className='sr-only'>
            {sortStatusMessage}
          </div>
        </div>
      ) : null}

      {/* 模块二：纯折线主图趋势对比区 */}
      <div className='space-y-3 rounded-xl border border-border/70 bg-card p-4'>
        {/* 图表控制栏 */}
        <div className='flex flex-col gap-3 border-b border-border/60 pb-3 lg:flex-row lg:items-center lg:justify-between'>
          <div className='flex flex-wrap items-center gap-2.5'>
            {/* 核心三选一指标切换 */}
            <div className='inline-flex rounded-xl border border-border/80 bg-muted/60 p-1'>
              {(
                [
                  { key: 'sales', label: '月销量 (件)', activeClass: 'bg-blue-600 text-white' },
                  { key: 'price', label: '成交均价 ($)', activeClass: 'bg-amber-600 text-white' },
                  {
                    key: 'revenue',
                    label: '月销售额 ($)',
                    activeClass: 'bg-emerald-600 text-white'
                  }
                ] as const
              ).map((item) => (
                <button
                  key={item.key}
                  type='button'
                  aria-pressed={metric === item.key}
                  onClick={() => setMetric(item.key)}
                  className={cn(
                    'min-h-7 rounded-lg px-3 py-1 text-xs font-semibold transition-colors',
                    metric === item.key
                      ? `${item.activeClass} shadow-xs`
                      : 'text-muted-foreground hover:text-foreground'
                  )}
                >
                  {item.label}
                </button>
              ))}
            </div>

            {launchDate ? (
              <span className='inline-flex items-center gap-1 text-xs text-teal-700 dark:text-teal-400'>
                <span className='inline-block h-3 w-0.5 border-l border-dashed border-teal-600/75 dark:border-teal-400/75' />
                上架 {launchDate}
              </span>
            ) : null}
          </div>

          {/* 右侧聚焦月份选择器与摘要 */}
          <div className='flex flex-wrap items-center gap-2 text-xs'>
            <label className='inline-flex items-center gap-1.5 text-muted-foreground'>
              <span>聚焦月份：</span>
              <select
                aria-label='聚焦月份'
                value={activeMonth}
                onChange={(e) => setSelectedMonth(e.target.value)}
                className='min-h-8 rounded-lg border border-border bg-background px-2.5 py-1 font-semibold text-foreground'
              >
                {slots.map((month) => (
                  <option key={month} value={month}>
                    {month}
                  </option>
                ))}
              </select>
            </label>
            <div className='rounded-lg border border-border/70 bg-muted/35 px-3 py-1.5 text-muted-foreground tabular-nums'>
              <span className='font-mono font-semibold text-blue-700 dark:text-blue-400'>
                {activeProduct.asin}
              </span>
              {activePoint ? (
                <>
                  {' · '}销量{' '}
                  <strong className='text-foreground'>
                    {activeFocusedSales !== null
                      ? `${activeFocusedSalesLb ? '≥ ' : ''}${formatInteger(activeFocusedSales)}`
                      : '无数据'}
                  </strong>
                  {' · '}均价{' '}
                  <strong className='text-amber-700 dark:text-amber-400'>
                    {activeFocusedPrice !== null ? formatUsdPrice(activeFocusedPrice) : '无数据'}
                  </strong>
                  {activePoint.avgPriceDerived ? '（推算）' : ''}
                  {' · '}销售额{' '}
                  <strong className='text-emerald-700 dark:text-emerald-400'>
                    {activeFocusedRevenue !== null
                      ? `${activeFocusedRevLb ? '≥ ' : ''}${formatUsdWhole(activeFocusedRevenue)}`
                      : '无数据'}
                  </strong>
                </>
              ) : activeBeforeLaunch ? (
                <span> · 尚未上架（上架于 {launchDate}）</span>
              ) : (
                <span> · 无数据</span>
              )}
            </div>
          </div>
        </div>

        {/* 图例胶囊区（支持悬停高亮单条线、点击显隐） */}
        {products.length > 1 ? (
          <div className='flex flex-wrap items-center gap-2'>
            {products.map((p) => {
              const isMain = p.asin === activeProduct.asin;
              const isSelected = Boolean(selectedMap[p.asin]);
              return (
                <button
                  key={p.asin}
                  type='button'
                  aria-pressed={isSelected}
                  onClick={() => handleToggleProduct(p.asin)}
                  onMouseEnter={() => setHoveredAsin(p.asin)}
                  onMouseLeave={() => setHoveredAsin(null)}
                  style={{
                    borderColor: isSelected ? p.color : undefined
                  }}
                  className={cn(
                    'inline-flex min-h-7 items-center gap-1.5 rounded-xl border px-2.5 py-1 text-xs transition',
                    isSelected
                      ? isMain
                        ? 'bg-blue-50/75 text-foreground shadow-2xs dark:bg-blue-950/35'
                        : 'bg-card text-foreground shadow-2xs'
                      : 'border-border/70 bg-muted/40 text-muted-foreground opacity-60 hover:opacity-85'
                  )}
                >
                  <span
                    className='flex h-3 w-3 items-center justify-center rounded-xs text-[9px] font-bold text-white'
                    style={{ backgroundColor: isSelected ? p.color : '#94a3b8' }}
                    aria-hidden='true'
                  >
                    {isSelected ? '✓' : ''}
                  </span>
                  <span
                    className='h-2 w-2 rounded-full'
                    style={{ backgroundColor: p.color }}
                    aria-hidden='true'
                  />
                  <span className='font-mono font-bold'>{p.asin}</span>
                  <span className='text-[11px] text-muted-foreground'>{p.roleLabel}</span>
                  {isMain ? (
                    <span className='rounded bg-slate-800 px-1 py-0.5 text-[10px] leading-none font-semibold text-white dark:bg-slate-200 dark:text-slate-900'>
                      主
                    </span>
                  ) : null}
                </button>
              );
            })}
          </div>
        ) : null}

        {/* 纯折线主图 SVG 容器 + 悬停三指标 Tooltip */}
        <div className='relative'>
          <div
            ref={chartContainerRef}
            className='relative h-[340px] w-full overflow-x-auto select-none'
          >
            <svg
              viewBox={`0 0 ${width} ${height}`}
              className='h-full w-full min-w-[540px] overflow-visible'
              role='img'
              aria-label={`多商品${metric === 'sales' ? '月销量' : metric === 'price' ? '成交均价' : '月销售额'}纯折线对比趋势图，完整数据见下方逐月明细`}
            >
              {/* 上架前阴影区间 */}
              {preLaunchEndX > padLeft ? (
                <rect
                  x={padLeft}
                  y={padTop}
                  width={preLaunchEndX - padLeft}
                  height={plotH}
                  fill='currentColor'
                  fillOpacity={0.035}
                />
              ) : null}

              {/* 聚焦月份高亮背景列 */}
              <rect
                x={padLeft + xStep * focusedMonthIdx + Math.min(4, xStep * 0.1)}
                y={padTop}
                width={Math.max(4, xStep - Math.min(8, xStep * 0.2))}
                height={plotH}
                rx={6}
                className='fill-blue-500/[0.07] dark:fill-blue-400/[0.10]'
              />

              {/* 水平网格线 & 纵轴刻度 */}
              {yTicks.map((t, i) => (
                <g key={`yt-${i}`}>
                  <line
                    x1={padLeft}
                    y1={t.y}
                    x2={width - padRight}
                    y2={t.y}
                    stroke='currentColor'
                    strokeOpacity={t.isBaseline ? 0.16 : 0.08}
                    strokeDasharray={t.isBaseline ? undefined : '3 3'}
                  />
                  <text
                    x={padLeft - 8}
                    y={t.y + 4}
                    textAnchor='end'
                    fill='currentColor'
                    fillOpacity={0.58}
                    fontSize={11}
                    className='tabular-nums'
                  >
                    {t.label}
                  </text>
                </g>
              ))}

              {/* 上架时间参考线 */}
              {launchSlotIdx >= 0 ? (
                <g>
                  <line
                    x1={padLeft + launchSlotIdx * xStep}
                    y1={padTop - 4}
                    x2={padLeft + launchSlotIdx * xStep}
                    y2={padTop + plotH}
                    className='stroke-teal-600/75 dark:stroke-teal-400/75'
                    strokeWidth={1.5}
                    strokeDasharray='3 3'
                  />
                  <text
                    x={Math.min(padLeft + launchSlotIdx * xStep + 4, width - padRight - 64)}
                    y={padTop + 10}
                    className='fill-teal-700 dark:fill-teal-300'
                    fontSize={10}
                    fontWeight={600}
                  >
                    上架 {launchMonth}
                  </text>
                </g>
              ) : null}

              {/* 纯折线绘制所有已选商品（当前主体加粗实线 + 节点，竞品较细实线） */}
              {orderedSelectedProducts.map((p) => {
                const isMain = p.asin === activeProduct.asin;
                const series = getSeriesData(p, metric);
                const segments = buildSegments(series, getY);
                const isHighlighted = hoveredAsin === p.asin || (isMain && !hoveredAsin);
                const isDimmed = Boolean(hoveredAsin && hoveredAsin !== p.asin);
                const strokeW = isMain ? (isHighlighted ? 3.5 : 3) : isHighlighted ? 2.8 : 1.8;
                const opacity = isDimmed ? 0.16 : isMain ? 1 : 0.88;

                return (
                  <g key={`series-${p.asin}`} style={{ opacity }} className='transition-opacity'>
                    {segments.map((d, segIdx) => (
                      <path
                        key={`seg-${p.asin}-${segIdx}`}
                        d={d}
                        fill='none'
                        stroke={p.color}
                        strokeWidth={strokeW}
                        strokeLinecap='round'
                        strokeLinejoin='round'
                      />
                    ))}
                    {series.map((v, i) => {
                      if (v === null) return null;
                      if (i !== focusedMonthIdx && !isMain && !isHighlighted) return null;
                      const r = i === focusedMonthIdx ? (isMain ? 5 : 4) : isMain ? 3.2 : 2.8;
                      const fill = i === focusedMonthIdx && isMain ? p.color : 'var(--card)';
                      return (
                        <circle
                          key={`dot-${p.asin}-${i}`}
                          cx={getX(i)}
                          cy={getY(v)}
                          r={r}
                          fill={fill}
                          stroke={p.color}
                          strokeWidth={2.2}
                          pointerEvents='none'
                        />
                      );
                    })}
                  </g>
                );
              })}

              {/* X 轴月份标签与交互热区 */}
              {slots.map((m, i) => {
                const cx = getX(i);
                const isFocus = i === focusedMonthIdx;
                return (
                  <g key={`x-${m}`}>
                    {i % labelStep === 0 || i === slots.length - 1 || isFocus ? (
                      <text
                        x={cx}
                        y={height - 10}
                        textAnchor='middle'
                        fill='currentColor'
                        fillOpacity={isFocus ? 0.95 : 0.55}
                        fontSize={11}
                        fontWeight={isFocus ? 700 : 400}
                        className='tabular-nums'
                      >
                        {shortMonthLabel(m)}
                      </text>
                    ) : null}
                    <rect
                      x={padLeft + xStep * i}
                      y={padTop}
                      width={xStep}
                      height={plotH + 24}
                      fill='transparent'
                      className='cursor-pointer'
                      onMouseMove={(e) => handleChartColumnMove(e, i)}
                      onMouseLeave={handleChartColumnLeave}
                      onClick={() => setSelectedMonth(m)}
                    />
                  </g>
                );
              })}
            </svg>
          </div>

          {/* 悬停浮窗 Tooltip：始终同时展示所有已选商品的 销量 + 均价 + 销售额 */}
          {tooltipState !== null && slots[tooltipState.monthIdx] ? (
            <div
              style={{ left: tooltipState.left, top: tooltipState.top }}
              className='pointer-events-none absolute z-20 min-w-[276px] rounded-xl border border-slate-700 bg-slate-900/95 p-3 text-xs text-white shadow-xl backdrop-blur-xs'
            >
              <div className='mb-1.5 flex items-center justify-between border-b border-slate-700 pb-1.5'>
                <span className='font-bold text-slate-100'>
                  {slots[tooltipState.monthIdx]} 月度全指标明细
                </span>
                <span className='text-[10px] text-slate-400'>销量 · 均价 · 销售额</span>
              </div>
              <div className='divide-y divide-slate-800'>
                {selectedProducts.map((p) => {
                  const isMain = p.asin === activeProduct.asin;
                  const idx = tooltipState.monthIdx;
                  const s = p.sales[idx];
                  const pr = p.prices[idx];
                  const rev = p.revenues[idx];
                  const sLb = p.salesLowerBound[idx];
                  const rLb = p.revenueLowerBound[idx];
                  return (
                    <div
                      key={`tt-${p.asin}`}
                      className={cn(
                        'flex items-center justify-between gap-3 py-1.5',
                        isMain && '-mx-1.5 rounded-lg bg-white/10 px-1.5'
                      )}
                    >
                      <div className='flex items-center gap-1.5'>
                        <span
                          className='h-2 w-2 shrink-0 rounded-full'
                          style={{ backgroundColor: p.color }}
                        />
                        <span className='font-mono font-semibold text-white'>{p.asin}</span>
                        {isMain ? (
                          <span className='rounded bg-blue-500 px-1 text-[10px] text-white'>
                            主
                          </span>
                        ) : null}
                      </div>
                      <div className='text-right text-[11px] tabular-nums'>
                        <span className='font-semibold text-blue-300'>
                          {s !== null ? `${sLb ? '≥ ' : ''}${formatInteger(s)}件` : '—'}
                        </span>
                        <span className='mx-1 text-slate-500'>·</span>
                        <span className='font-semibold text-amber-300'>
                          {pr !== null ? formatUsdPrice(pr) : '—'}
                        </span>
                        <span className='mx-1 text-slate-500'>·</span>
                        <span className='font-semibold text-emerald-300'>
                          {rev !== null ? `${rLb ? '≥ ' : ''}${formatUsdWhole(rev)}` : '—'}
                        </span>
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>
          ) : null}

          <div className='mt-2 flex flex-col justify-between gap-1.5 border-t border-border/50 pt-2.5 text-[11px] text-muted-foreground sm:flex-row sm:items-center'>
            <div>
              全部商品统一采用纯折线展示（当前主体为加粗主线），悬停任意月份可同时查看「销量 + 均价
              + 销售额」完整数值；悬停上方图例或表格行可单独高亮某款商品。
            </div>
            {hasLowerBound ? (
              <div className='shrink-0 text-amber-700 dark:text-amber-300'>
                注：含下限观测值（≥）不作精确同比/峰谷判断
              </div>
            ) : null}
          </div>
        </div>
      </div>

      {/* 4 Summary Cards for active subject */}
      <div className='grid grid-cols-2 gap-2.5 text-xs sm:grid-cols-4'>
        <div className='rounded-xl border border-border/50 bg-muted/30 p-3.5'>
          <div className='text-[11px] text-muted-foreground'>
            {activeProduct.hasLowerBoundSales ? '最高观测值月份' : '最高销量月份'}
          </div>
          <div className='mt-1 text-sm font-semibold tabular-nums'>
            {summaryCards.peak
              ? `${summaryCards.peak.month} · ${activeByMonth?.get(summaryCards.peak.month)?.salesLowerBound ? '≥ ' : ''}${formatInteger(summaryCards.peak.sales)} 件`
              : '暂无'}
          </div>
          <div className='mt-0.5 text-[11px] text-muted-foreground'>
            当月均价 {formatMinorUSD(summaryCards.peak?.priceMinor)}
          </div>
        </div>
        <div className='rounded-xl border border-border/50 bg-muted/30 p-3.5'>
          <div className='text-[11px] text-muted-foreground'>
            {activeProduct.hasLowerBoundSales ? '最低观测值月份' : '最低销量月份'}
          </div>
          <div className='mt-1 text-sm font-semibold tabular-nums'>
            {summaryCards.valley
              ? `${summaryCards.valley.month} · ${activeByMonth?.get(summaryCards.valley.month)?.salesLowerBound ? '≥ ' : ''}${formatInteger(summaryCards.valley.sales)} 件`
              : '暂无'}
          </div>
          <div className='mt-0.5 text-[11px] text-muted-foreground'>
            当月均价 {formatMinorUSD(summaryCards.valley?.priceMinor)}
          </div>
        </div>
        <div className='rounded-xl border border-border/50 bg-muted/30 p-3.5'>
          <div className='text-[11px] text-muted-foreground'>旺季 / 淡季峰谷比</div>
          <div className='mt-1 text-sm font-semibold tabular-nums'>
            {formatRatioBp(peakValleyRatioBp)}
          </div>
          <div className='mt-0.5 text-[11px] text-muted-foreground'>
            {ratioNum === null
              ? activeProduct.hasLowerBoundSales
                ? '含下限，不计算精确比值'
                : '样本不足'
              : ratioNum < 1.8
                ? '全年分布较均衡'
                : ratioNum < 2.5
                  ? '有一定季节波动'
                  : '季节性较明显'}
          </div>
        </div>
        <div className='rounded-xl border border-border/50 bg-muted/30 p-3.5'>
          <div className='text-[11px] text-muted-foreground'>近12月 vs 前12月同比</div>
          <div
            className={cn(
              'mt-1 text-sm font-semibold tabular-nums',
              yoyBp !== undefined && yoyBp > 0
                ? 'text-emerald-600 dark:text-emerald-400'
                : yoyBp !== undefined && yoyBp < 0
                  ? 'text-rose-600 dark:text-rose-400'
                  : ''
            )}
          >
            {formatBpPercent(yoyBp, true)}
          </div>
          <div className='mt-0.5 text-[11px] text-muted-foreground'>
            近{range}M累计{' '}
            {summaryCards.validCount > 0 ? `${formatInteger(summaryCards.totalSales)} 件` : '暂无'}
          </div>
        </div>
      </div>

      {/* Collapsible Monthly Breakdown Table */}
      <div className='border-t pt-2'>
        <button
          type='button'
          onClick={() => setTableOpen((v) => !v)}
          aria-expanded={tableOpen}
          className='inline-flex items-center gap-1.5 text-xs font-medium text-foreground hover:text-primary'
        >
          <span aria-hidden='true'>{tableOpen ? '⌃' : '⌄'}</span>
          <span>
            展开查看逐月明细数据表（YYYY-MM / 月销量 / 月销售额 / 成交均价 / BSR排名 / 环比）
          </span>
        </button>
        {tableOpen ? (
          <div
            tabIndex={0}
            role='region'
            aria-label='逐月明细数据表'
            className='mt-2 max-h-72 overflow-auto rounded-md border'
          >
            <table className='w-full min-w-[560px] border-collapse text-left text-xs'>
              <thead className='sticky top-0 z-10 bg-muted text-muted-foreground'>
                <tr>
                  <th scope='col' className='px-3 py-2 font-medium'>
                    月份
                  </th>
                  <th scope='col' className='px-3 py-2 font-medium'>
                    月销量
                  </th>
                  <th scope='col' className='px-3 py-2 font-medium'>
                    月销售额
                  </th>
                  <th scope='col' className='px-3 py-2 font-medium'>
                    成交均价
                  </th>
                  <th scope='col' className='px-3 py-2 font-medium'>
                    BSR 排名
                  </th>
                  <th scope='col' className='px-3 py-2 font-medium'>
                    环比
                  </th>
                </tr>
              </thead>
              <tbody className='divide-y'>
                {slots.toReversed().map((m) => {
                  const pt = activeByMonth?.get(m);
                  const idx = slots.indexOf(m);
                  const prevPt = idx > 0 ? activeByMonth?.get(slots[idx - 1]) : undefined;
                  let momText = '—';
                  let momClass = 'text-muted-foreground';
                  if (
                    pt?.sales !== undefined &&
                    prevPt?.sales !== undefined &&
                    !pt.salesLowerBound &&
                    !prevPt.salesLowerBound
                  ) {
                    const curS = Number(pt.sales);
                    const prevS = Number(prevPt.sales);
                    if (prevS > 0) {
                      const pct = ((curS - prevS) / prevS) * 100;
                      momText = `${pct > 0 ? '+' : ''}${pct.toFixed(1)}%`;
                      momClass =
                        pct > 0
                          ? 'text-emerald-600 dark:text-emerald-400'
                          : pct < 0
                            ? 'text-rose-600 dark:text-rose-400'
                            : 'text-muted-foreground';
                    }
                  }
                  const beforeLaunch = Boolean(launchMonth && m < launchMonth);
                  return (
                    <tr key={m} className='hover:bg-muted/30'>
                      <td className='px-3 py-1.5 font-mono'>{m}</td>
                      <td className='px-3 py-1.5 font-medium tabular-nums'>
                        {pt?.sales !== undefined
                          ? `${pt.salesLowerBound ? '≥ ' : ''}${formatInteger(pt.sales)}`
                          : beforeLaunch
                            ? '尚未上架'
                            : '无数据'}
                      </td>
                      <td className='px-3 py-1.5 tabular-nums'>
                        {pt?.revenueMinor !== undefined
                          ? `${pt.revenueLowerBound ? '≥ ' : ''}${formatMinorUSD(pt.revenueMinor)}`
                          : '—'}
                      </td>
                      <td className='px-3 py-1.5 tabular-nums'>
                        {pt?.avgPriceMinor !== undefined ? formatMinorUSD(pt.avgPriceMinor) : '—'}
                      </td>
                      <td className='px-3 py-1.5 tabular-nums'>
                        {pt?.bsrRank !== undefined ? `#${formatInteger(pt.bsrRank)}` : '—'}
                      </td>
                      <td className={cn('px-3 py-1.5 font-medium tabular-nums', momClass)}>
                        {momText}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        ) : null}
      </div>
    </div>
  );
}
