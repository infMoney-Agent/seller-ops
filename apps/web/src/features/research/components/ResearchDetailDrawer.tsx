'use client';

/* oxlint-disable jsx-a11y/no-noninteractive-tabindex -- Named scroll regions require keyboard scrolling. */

import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
  type PointerEvent as ReactPointerEvent
} from 'react';
import ExtensionSlot from '@/components/ExtensionSlot';
import { Icons } from '@/components/icons';
import {
  ExtensionBridgeError,
  fetchAmazonProductViaExtension,
  fetchSellerSpriteKeywordMonthlyViaExtension,
  fetchSellerSpriteProductMonthlyViaExtension,
  fetchSellerSpriteReviewsViaExtension,
  openLoginTabViaExtension
} from '@/lib/extension-bridge';
import { cn } from '@/lib/utils';
import { listLogs, useKeywordSearch, useResearchDetail, useResearchMutations } from '../queries';
import { AmazonFieldSyncCard } from '@/features/screening/components/AmazonFieldSyncCard';
import { ResearchCostPlanSection } from './ResearchCostPlanSection';
import ResearchCompetitorPickerDialog from './ResearchCompetitorPickerDialog';
import { ResearchBatchFetchPanel, type BatchSubjectItem } from './ResearchBatchFetchPanel';
import { ResearchReviewSection } from './ResearchReviewSection';
import type { BatchCompetitorItemInput } from '../service';
import {
  COMMAND_LABELS,
  ROLE_LABELS,
  ResearchApiError,
  STATUS_LABELS,
  UPSTREAM_STATUS_LABELS,
  TREND_LABELS,
  WARNING_LABELS,
  formatBpPercent,
  formatDateTimeShort,
  formatInteger,
  formatMinorUSD,
  formatRating,
  formatRatioBp,
  newOperationId,
  type AuditLogItem,
  type CompetitorRole,
  type FetchResearchProductFromAmazonResult,
  type KeywordLink,
  type MonthlyPoint,
  type ResearchStatus
} from '../types';

const STATUS_ORDER: ResearchStatus[] = [
  'STATUS_PENDING',
  'STATUS_IN_PROGRESS',
  'STATUS_APPROVED',
  'STATUS_REJECTED'
];

const ROLE_ORDER: CompetitorRole[] = [
  'ROLE_SIBLING',
  'ROLE_BENCHMARK',
  'ROLE_DIRECT',
  'ROLE_BUDGET',
  'ROLE_OTHER'
];

const SIBLING_COLORS = ['#7c3aed', '#e11d48', '#0891b2', '#059669', '#ea580c'];

const KEYWORD_COLORS = ['#f59e0b', '#3b82f6', '#10b981', '#8b5cf6', '#f43f5e'];
const KEYWORD_PILL_STYLES = [
  'border-amber-200 bg-amber-50 text-amber-800 dark:border-amber-800/60 dark:bg-amber-950/40 dark:text-amber-200',
  'border-sky-200 bg-sky-50 text-sky-800 dark:border-sky-800/60 dark:bg-sky-950/40 dark:text-sky-200',
  'border-emerald-200 bg-emerald-50 text-emerald-800 dark:border-emerald-800/60 dark:bg-emerald-950/40 dark:text-emerald-200',
  'border-indigo-200 bg-indigo-50 text-indigo-800 dark:border-indigo-800/60 dark:bg-indigo-950/40 dark:text-indigo-200',
  'border-rose-200 bg-rose-50 text-rose-800 dark:border-rose-800/60 dark:bg-rose-950/40 dark:text-rose-200'
];

function shortMonthLabel(ym: string): string {
  return ym.length === 7 ? ym.slice(2) : ym;
}

function formatWanAxis(val: number): string {
  if (val <= 0) return '0';
  if (val >= 10000) return `${Number((val / 10000).toFixed(1))}万`;
  return val.toLocaleString('zh-CN');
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

function SalesPriceChart({
  targetAsin,
  points,
  endMonth,
  range,
  launchDate,
  yoyBp,
  peakValleyRatioBp,
  siblings = []
}: {
  targetAsin: string;
  points: MonthlyPoint[];
  endMonth: string;
  range: 12 | 24 | 60;
  launchDate?: string;
  yoyBp?: number;
  peakValleyRatioBp?: string;
  siblings?: Array<{ asin: string; title?: string; points: MonthlyPoint[] }>;
}) {
  const slots = useMemo(() => buildMonthSlots(endMonth, range), [endMonth, range]);
  const launchMonth = useMemo(
    () => (launchDate && /^\d{4}-\d{2}/.test(launchDate) ? launchDate.slice(0, 7) : ''),
    [launchDate]
  );
  const byMonth = useMemo(() => {
    const map = new Map<string, MonthlyPoint>();
    for (const p of points) map.set(p.month, p);
    return map;
  }, [points]);
  const hasLowerBound = points.some(
    (p) => slots.includes(p.month) && p.sales !== undefined && p.salesLowerBound
  );
  const [hiddenSiblings, setHiddenSiblings] = useState<Record<string, boolean>>({});
  const [selectedMonth, setSelectedMonth] = useState<string>('');
  const [tableOpen, setTableOpen] = useState(false);
  const [secondaryMetric, setSecondaryMetric] = useState<'price' | 'revenue'>('price');
  const secondaryValue = useCallback(
    (point?: MonthlyPoint) =>
      secondaryMetric === 'revenue' ? point?.revenueMinor : point?.avgPriceMinor,
    [secondaryMetric]
  );

  const siblingMaps = useMemo(
    () =>
      siblings.map((sib, idx) => {
        const m = new Map<string, MonthlyPoint>();
        for (const p of sib.points) m.set(p.month, p);
        return {
          asin: sib.asin,
          title: sib.title,
          color: SIBLING_COLORS[idx % SIBLING_COLORS.length],
          visible: !hiddenSiblings[sib.asin],
          byMonth: m
        };
      }),
    [siblings, hiddenSiblings]
  );

  const maxSales = useMemo(() => {
    let max = 0;
    for (const m of slots) {
      const s = byMonth.get(m)?.sales;
      if (s !== undefined) {
        const n = Number(s);
        if (Number.isFinite(n) && n > max) max = n;
      }
      for (const sib of siblingMaps) {
        if (!sib.visible) continue;
        const ss = sib.byMonth.get(m)?.sales;
        if (ss !== undefined) {
          const n = Number(ss);
          if (Number.isFinite(n) && n > max) max = n;
        }
      }
    }
    return max * 1.15;
  }, [slots, byMonth, siblingMaps]);

  const { minPrice, maxPrice } = useMemo(() => {
    let min = Infinity;
    let max = 0;
    for (const m of slots) {
      const p = secondaryValue(byMonth.get(m));
      if (p !== undefined) {
        const n = Number(p);
        if (Number.isFinite(n) && n > 0) {
          if (n < min) min = n;
          if (n > max) max = n;
        }
      }
    }
    if (!Number.isFinite(min) || max <= 0) return { minPrice: 0, maxPrice: 0 };
    const pad = Math.max(Math.round((max - min) * 0.25), Math.round(max * 0.08), 50);
    return {
      minPrice: secondaryMetric === 'revenue' ? 0 : Math.max(0, min - pad),
      maxPrice: max + pad
    };
  }, [slots, byMonth, secondaryMetric, secondaryValue]);

  // Summary metrics for the 4 demo cards
  const summaryCards = useMemo(() => {
    let peak: { month: string; sales: number; priceMinor?: string } | null = null;
    let valley: { month: string; sales: number; priceMinor?: string } | null = null;
    let totalSales = 0;
    let validCount = 0;
    for (const m of slots) {
      const pt = byMonth.get(m);
      if (pt?.sales !== undefined) {
        const s = Number(pt.sales);
        if (Number.isFinite(s)) {
          totalSales += s;
          validCount++;
          if (!peak || s > peak.sales) peak = { month: m, sales: s, priceMinor: pt.avgPriceMinor };
          if (!valley || s < valley.sales)
            valley = { month: m, sales: s, priceMinor: pt.avgPriceMinor };
        }
      }
    }
    return { peak, valley, totalSales, validCount };
  }, [slots, byMonth]);

  const width = 800;
  const height = 260;
  const padLeft = 56;
  const padRight = 66;
  const padTop = 24;
  const padBottom = 34;
  const innerW = width - padLeft - padRight;
  const innerH = height - padTop - padBottom;
  const slotW = slots.length > 0 ? innerW / slots.length : innerW;
  const barW = Math.max(4, Math.min(24, Math.round(slotW * 0.56)));

  const xCenter = useCallback((idx: number) => padLeft + idx * slotW + slotW / 2, [slotW]);
  const ySales = useCallback(
    (v: number) => (maxSales > 0 ? padTop + innerH - (v / maxSales) * innerH : padTop + innerH),
    [maxSales, innerH]
  );
  const yPrice = useCallback(
    (v: number) =>
      maxPrice > minPrice
        ? padTop + innerH - ((v - minPrice) / (maxPrice - minPrice)) * innerH
        : padTop + innerH / 2,
    [minPrice, maxPrice, innerH]
  );

  const priceSegments = useMemo(() => {
    const segs: string[] = [];
    let cur = '';
    slots.forEach((m, idx) => {
      const p = secondaryValue(byMonth.get(m));
      if (p === undefined || maxPrice <= 0) {
        if (cur) {
          segs.push(cur);
          cur = '';
        }
        return;
      }
      const x = xCenter(idx);
      const y = yPrice(Number(p));
      cur += cur ? ` L ${x.toFixed(1)} ${y.toFixed(1)}` : `M ${x.toFixed(1)} ${y.toFixed(1)}`;
    });
    if (cur) segs.push(cur);
    return segs;
  }, [slots, byMonth, maxPrice, xCenter, yPrice, secondaryValue]);

  const siblingSeries = useMemo(
    () =>
      siblingMaps
        .filter((s) => s.visible)
        .map((s) => {
          const segs: string[] = [];
          let cur = '';
          slots.forEach((m, idx) => {
            const val = s.byMonth.get(m)?.sales;
            if (val === undefined || maxSales <= 0) {
              if (cur) {
                segs.push(cur);
                cur = '';
              }
              return;
            }
            const x = xCenter(idx);
            const y = ySales(Number(val));
            cur += cur ? ` L ${x.toFixed(1)} ${y.toFixed(1)}` : `M ${x.toFixed(1)} ${y.toFixed(1)}`;
          });
          if (cur) segs.push(cur);
          return { asin: s.asin, color: s.color, paths: segs };
        }),
    [siblingMaps, slots, maxSales, xCenter, ySales]
  );

  const activeMonth =
    selectedMonth && slots.includes(selectedMonth) ? selectedMonth : slots[slots.length - 1] || '';
  const activePoint = activeMonth ? byMonth.get(activeMonth) : undefined;
  const activeBeforeLaunch = Boolean(launchMonth && activeMonth && activeMonth < launchMonth);
  const launchSlotIdx = launchMonth ? slots.indexOf(launchMonth) : -1;
  const preLaunchEndX =
    launchSlotIdx > 0
      ? padLeft + launchSlotIdx * slotW
      : launchMonth && slots.length > 0 && slots[slots.length - 1] < launchMonth
        ? width - padRight
        : 0;

  const labelStep = slots.length <= 12 ? 1 : slots.length <= 24 ? 2 : 6;
  const salesTicks = [0, 0.25, 0.5, 0.75, 1].map((r) => ({
    y: padTop + innerH * (1 - r),
    label: maxSales > 0 ? Math.round(maxSales * r).toLocaleString('zh-CN') : '0'
  }));
  const priceTicks =
    maxPrice > minPrice
      ? [0, 0.25, 0.5, 0.75, 1].map((r) => ({
          y: padTop + innerH * (1 - r),
          label:
            secondaryMetric === 'revenue'
              ? '$' + formatWanAxis((minPrice + (maxPrice - minPrice) * r) / 100)
              : '$' + ((minPrice + (maxPrice - minPrice) * r) / 100).toFixed(1)
        }))
      : [];

  const ratioNum = peakValleyRatioBp ? Number(peakValleyRatioBp) / 10000 : null;

  if (slots.length === 0) {
    return <div className='py-6 text-center text-xs text-muted-foreground'>暂无月度数据</div>;
  }

  return (
    <div className='space-y-3'>
      <div className='flex flex-wrap items-center justify-between gap-x-4 gap-y-3 rounded-xl border border-border/50 bg-muted/35 px-3.5 py-3 text-xs'>
        <div className='flex flex-wrap items-center gap-3'>
          <span className='inline-flex items-center gap-1.5'>
            <span className='inline-block h-2.5 w-2.5 rounded-xs bg-blue-500/80 dark:bg-blue-400/85' />
            {targetAsin} 月销量
          </span>
          <span className='inline-flex items-center gap-1.5'>
            <span className='inline-block h-0.5 w-3 rounded-full bg-amber-600 dark:bg-amber-400' />
            {secondaryMetric === 'revenue' ? '销售额（$）' : '成交均价（$）'}
          </span>
          <div className='inline-flex rounded-lg border border-border/70 bg-card p-0.5'>
            {(['price', 'revenue'] as const).map((metric) => (
              <button
                key={metric}
                type='button'
                aria-pressed={secondaryMetric === metric}
                onClick={() => setSecondaryMetric(metric)}
                className={cn(
                  'min-h-6 rounded-md px-2.5 py-1 text-[11px] font-medium transition-colors',
                  secondaryMetric === metric
                    ? 'bg-amber-500/15 text-amber-800 ring-1 ring-amber-600/25 dark:bg-amber-400/20 dark:text-amber-200 dark:ring-amber-400/35'
                    : 'text-muted-foreground hover:text-foreground'
                )}
              >
                {metric === 'price' ? '均价 ($)' : '销售额 ($)'}
              </button>
            ))}
          </div>
          {launchDate ? (
            <span className='inline-flex items-center gap-1 text-teal-700 dark:text-teal-400'>
              <span className='inline-block h-3 w-0.5 border-l border-dashed border-teal-600/75 dark:border-teal-400/75' />
              上架 {launchDate}
            </span>
          ) : null}
        </div>
        <div className='text-muted-foreground'>
          {activeMonth ? (
            activePoint ? (
              <span>
                {activeMonth}：销量{' '}
                <strong className='text-foreground'>
                  {activePoint.sales !== undefined
                    ? `${activePoint.salesLowerBound ? '≥ ' : ''}${formatInteger(activePoint.sales)}`
                    : '无数据'}
                </strong>
                {' · '}
                {secondaryMetric === 'revenue' ? '销售额' : '均价'}{' '}
                <strong className='text-foreground'>
                  {secondaryValue(activePoint) !== undefined
                    ? `${secondaryMetric === 'revenue' && activePoint.revenueLowerBound ? '≥ ' : ''}${formatMinorUSD(secondaryValue(activePoint))}`
                    : '无数据'}
                </strong>
                {secondaryMetric === 'price' && activePoint.avgPriceDerived ? '（推算）' : ''}
                {' · '}BSR{' '}
                {activePoint.bsrRank === undefined
                  ? '无数据'
                  : '#' + formatInteger(activePoint.bsrRank)}
              </span>
            ) : activeBeforeLaunch ? (
              <span>
                {activeMonth}：尚未上架（上架于 {launchDate}）
              </span>
            ) : (
              <span>{activeMonth}：无数据</span>
            )
          ) : null}
        </div>
      </div>

      {siblingMaps.length > 0 ? (
        <div className='flex flex-wrap items-center gap-2 text-[11px]'>
          <span className='text-muted-foreground'>同父体子体曲线：</span>
          {siblingMaps.map((sib) => {
            const mPt = activeMonth ? sib.byMonth.get(activeMonth) : undefined;
            return (
              <label
                key={sib.asin}
                title={sib.title || sib.asin}
                style={{ '--sibling-accent': sib.color } as CSSProperties}
                className={cn(
                  'sibling-curve-toggle inline-flex cursor-pointer items-center gap-1.5 rounded-md border px-2 py-0.5 transition-colors',
                  sib.visible
                    ? 'border-border/80 bg-card text-foreground shadow-2xs'
                    : 'border-border/50 bg-muted/40 text-muted-foreground opacity-75'
                )}
              >
                <input
                  type='checkbox'
                  aria-label={'显示子体销量曲线 ' + sib.asin}
                  checked={sib.visible}
                  className='sibling-curve-checkbox h-3.5 w-3.5 cursor-pointer rounded-xs'
                  onChange={() =>
                    setHiddenSiblings((prev) => ({ ...prev, [sib.asin]: !prev[sib.asin] }))
                  }
                />
                <span className='inline-flex items-center gap-1.5'>
                  <span
                    className='inline-block h-2 w-2 rounded-full'
                    style={{ backgroundColor: sib.color }}
                  />
                  <span className='font-mono'>{sib.asin}</span>
                  {activeMonth && mPt?.sales !== undefined ? (
                    <span className='text-muted-foreground'>
                      ({mPt.salesLowerBound ? '≥ ' : ''}
                      {formatInteger(mPt.sales)})
                    </span>
                  ) : null}
                </span>
              </label>
            );
          })}
        </div>
      ) : null}

      <div className='overflow-x-auto'>
        <svg
          viewBox={`0 0 ${width} ${height}`}
          className='h-auto w-full min-w-[560px] select-none'
          role='img'
          aria-label='月度销量及价格或销售额双轴图，完整数据见下方逐月明细'
        >
          {preLaunchEndX > padLeft ? (
            <rect
              x={padLeft}
              y={padTop}
              width={preLaunchEndX - padLeft}
              height={innerH}
              fill='currentColor'
              fillOpacity={0.035}
            />
          ) : null}

          {salesTicks.map((t, i) => (
            <g key={`st-${i}`}>
              <line
                x1={padLeft}
                y1={t.y}
                x2={width - padRight}
                y2={t.y}
                stroke='currentColor'
                strokeOpacity={0.08}
              />
              <text
                x={padLeft - 6}
                y={t.y + 3}
                textAnchor='end'
                fill='currentColor'
                fillOpacity={0.55}
                fontSize={10}
              >
                {t.label}
              </text>
            </g>
          ))}

          {priceTicks.map((t, i) => (
            <text
              key={`pt-${i}`}
              x={width - padRight + 6}
              y={t.y + 3}
              textAnchor='start'
              className='fill-amber-700 dark:fill-amber-400'
              fontSize={10}
            >
              {t.label}
            </text>
          ))}

          {launchSlotIdx >= 0 ? (
            <g>
              <line
                x1={padLeft + launchSlotIdx * slotW}
                y1={padTop - 4}
                x2={padLeft + launchSlotIdx * slotW}
                y2={padTop + innerH}
                className='stroke-teal-600/75 dark:stroke-teal-400/75'
                strokeWidth={1.5}
                strokeDasharray='3 3'
              />
              <text
                x={Math.min(padLeft + launchSlotIdx * slotW + 4, width - padRight - 64)}
                y={padTop + 9}
                className='fill-teal-700 dark:fill-teal-300'
                fontSize={10}
                fontWeight={600}
              >
                上架 {launchMonth}
              </text>
            </g>
          ) : null}

          {/* Target ASIN Sales Bars */}
          {slots.map((m, idx) => {
            const pt = byMonth.get(m);
            const cx = xCenter(idx);
            const salesVal = pt?.sales !== undefined ? Number(pt.sales) : null;
            const barTop = salesVal !== null && maxSales > 0 ? ySales(salesVal) : padTop + innerH;
            const barH = Math.max(0, padTop + innerH - barTop);
            const isSelected = m === activeMonth;
            return (
              <g
                key={m}
                className='cursor-pointer'
                onMouseEnter={() => setSelectedMonth(m)}
                onClick={() => setSelectedMonth(m)}
              >
                <rect
                  x={padLeft + idx * slotW}
                  y={padTop}
                  width={slotW}
                  height={innerH}
                  className={
                    isSelected
                      ? 'fill-blue-500/[0.06] dark:fill-blue-400/[0.08]'
                      : 'fill-transparent'
                  }
                />
                {salesVal !== null && barH > 0 ? (
                  <rect
                    x={cx - barW / 2}
                    y={barTop}
                    width={barW}
                    height={barH}
                    rx={Math.min(4, barW / 2)}
                    className={
                      isSelected
                        ? 'fill-blue-600/85 transition-colors dark:fill-blue-400/85'
                        : 'fill-blue-400/50 transition-colors dark:fill-blue-400/35'
                    }
                  />
                ) : null}
                {idx % labelStep === 0 || idx === slots.length - 1 ? (
                  <text
                    x={cx}
                    y={height - 7}
                    textAnchor='middle'
                    fill='currentColor'
                    fillOpacity={isSelected ? 0.9 : 0.55}
                    fontSize={10}
                    fontWeight={isSelected ? 600 : 400}
                  >
                    {shortMonthLabel(m)}
                  </text>
                ) : null}
              </g>
            );
          })}

          {/* Sibling Comparison Curves */}
          {siblingSeries.map((sib) =>
            sib.paths.map((d, i) => (
              <path
                key={`sib-${sib.asin}-${i}`}
                d={d}
                fill='none'
                stroke={sib.color}
                strokeWidth={1.8}
                strokeOpacity={0.9}
                strokeLinecap='round'
                strokeLinejoin='round'
              />
            ))
          )}

          {/* Monthly Avg Price Line + Nodes */}
          {priceSegments.map((d, i) => (
            <path
              key={`p-${i}`}
              d={d}
              fill='none'
              className='stroke-amber-600 dark:stroke-amber-400'
              strokeWidth={2.2}
              strokeLinecap='round'
              strokeLinejoin='round'
            />
          ))}
          {slots.map((m, idx) => {
            const p = secondaryValue(byMonth.get(m));
            if (p === undefined || maxPrice <= 0) return null;
            const cx = xCenter(idx);
            const cy = yPrice(Number(p));
            const isSelected = m === activeMonth;
            return (
              <circle
                key={`pd-${m}`}
                cx={cx}
                cy={cy}
                r={isSelected ? 4.5 : 3.2}
                className='fill-amber-600 dark:fill-amber-400'
                stroke='var(--card)'
                strokeWidth={2}
                pointerEvents='none'
              />
            );
          })}
        </svg>
      </div>

      <label className='flex flex-wrap items-center justify-between gap-2 text-[11px] text-muted-foreground'>
        <span>悬停月份查看读数，也可选择月份查看完整数值</span>
        <select
          aria-label='销量图月份'
          value={activeMonth}
          onChange={(e) => setSelectedMonth(e.target.value)}
          className='min-h-7 rounded-lg border bg-card px-2 text-foreground'
        >
          {slots.map((month) => (
            <option key={month} value={month}>
              {month}
            </option>
          ))}
        </select>
      </label>
      {hasLowerBound ? (
        <p className='text-xs text-amber-700 dark:text-amber-300'>
          子体销量含下限观测：≥
          表示至少达到该值。观测峰谷不代表真实峰谷；含下限的同比、环比和峰谷比不作精确判断。
        </p>
      ) : null}
      {/* 4 Summary Cards matching Demo */}
      <div className='grid grid-cols-2 gap-2.5 text-xs sm:grid-cols-4'>
        <div className='rounded-xl border border-border/50 bg-muted/30 p-3.5'>
          <div className='text-[11px] text-muted-foreground'>
            {hasLowerBound ? '最高观测值月份' : '最高销量月份'}
          </div>
          <div className='mt-1 text-sm font-semibold'>
            {summaryCards.peak
              ? `${summaryCards.peak.month} · ${byMonth.get(summaryCards.peak.month)?.salesLowerBound ? '≥ ' : ''}${formatInteger(summaryCards.peak.sales)} 件`
              : '暂无'}
          </div>
          <div className='mt-0.5 text-[11px] text-muted-foreground'>
            当月均价 {formatMinorUSD(summaryCards.peak?.priceMinor)}
          </div>
        </div>
        <div className='rounded-xl border border-border/50 bg-muted/30 p-3.5'>
          <div className='text-[11px] text-muted-foreground'>
            {hasLowerBound ? '最低观测值月份' : '最低销量月份'}
          </div>
          <div className='mt-1 text-sm font-semibold'>
            {summaryCards.valley
              ? `${summaryCards.valley.month} · ${byMonth.get(summaryCards.valley.month)?.salesLowerBound ? '≥ ' : ''}${formatInteger(summaryCards.valley.sales)} 件`
              : '暂无'}
          </div>
          <div className='mt-0.5 text-[11px] text-muted-foreground'>
            当月均价 {formatMinorUSD(summaryCards.valley?.priceMinor)}
          </div>
        </div>
        <div className='rounded-xl border border-border/50 bg-muted/30 p-3.5'>
          <div className='text-[11px] text-muted-foreground'>旺季 / 淡季峰谷比</div>
          <div className='mt-1 text-sm font-semibold'>{formatRatioBp(peakValleyRatioBp)}</div>
          <div className='mt-0.5 text-[11px] text-muted-foreground'>
            {ratioNum === null
              ? hasLowerBound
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
              'mt-1 text-sm font-semibold',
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
          <span>{tableOpen ? '⌃' : '⌄'}</span>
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
                  <th className='px-3 py-2 font-medium'>月份</th>
                  <th className='px-3 py-2 font-medium'>月销量</th>
                  <th className='px-3 py-2 font-medium'>月销售额</th>
                  <th className='px-3 py-2 font-medium'>成交均价</th>
                  <th className='px-3 py-2 font-medium'>BSR 排名</th>
                  <th className='px-3 py-2 font-medium'>环比</th>
                </tr>
              </thead>
              <tbody className='divide-y'>
                {slots.toReversed().map((m) => {
                  const pt = byMonth.get(m);
                  const idx = slots.indexOf(m);
                  const prevPt = idx > 0 ? byMonth.get(slots[idx - 1]) : undefined;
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
                      <td className='px-3 py-1.5 font-medium'>
                        {pt?.sales !== undefined
                          ? `${pt.salesLowerBound ? '≥ ' : ''}${formatInteger(pt.sales)}`
                          : beforeLaunch
                            ? '尚未上架'
                            : '无数据'}
                      </td>
                      <td className='px-3 py-1.5'>
                        {pt?.revenueMinor !== undefined
                          ? `${pt.revenueLowerBound ? '≥ ' : ''}${formatMinorUSD(pt.revenueMinor)}`
                          : '—'}
                      </td>
                      <td className='px-3 py-1.5'>
                        {pt?.avgPriceMinor !== undefined ? formatMinorUSD(pt.avgPriceMinor) : '—'}
                      </td>
                      <td className='px-3 py-1.5'>
                        {pt?.bsrRank !== undefined ? `#${formatInteger(pt.bsrRank)}` : '—'}
                      </td>
                      <td className={cn('px-3 py-1.5 font-medium', momClass)}>{momText}</td>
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

function KeywordTrendChart({
  keywords,
  endMonth,
  months,
  onToggleVisible,
  busy
}: {
  keywords: KeywordLink[];
  endMonth: string;
  months: 12 | 24 | 60;
  onToggleVisible: (keywordId: string, next: boolean) => void;
  busy: boolean;
}) {
  const visible = useMemo(() => keywords.filter((k) => k.visible), [keywords]);
  const slots = useMemo(() => buildMonthSlots(endMonth, months), [endMonth, months]);
  const [hoveredMonth, setHoveredMonth] = useState<string>('');

  const maxVol = useMemo(() => {
    let max = 0;
    for (const kw of visible) {
      for (const p of kw.points) {
        if (slots.includes(p.month) && p.searchVolume !== undefined) {
          const n = Number(p.searchVolume);
          if (Number.isFinite(n) && n > max) max = n;
        }
      }
    }
    return max * 1.12;
  }, [visible, slots]);

  const width = 800;
  const height = 245;
  const padLeft = 62;
  const padRight = 24;
  const padTop = 22;
  const padBottom = 34;
  const innerW = width - padLeft - padRight;
  const innerH = height - padTop - padBottom;
  const step = slots.length > 1 ? innerW / (slots.length - 1) : 0;
  const labelStep = slots.length <= 12 ? 1 : slots.length <= 24 ? 2 : 6;
  const yTicks = [0, 0.25, 0.5, 0.75, 1].map((r) => ({
    y: padTop + innerH * (1 - r),
    label: formatWanAxis(maxVol * r)
  }));

  return (
    <div className='space-y-2.5'>
      {/* Interactive colored pill toggles matching Demo */}
      {keywords.length > 0 ? (
        <div className='flex flex-wrap items-center justify-center gap-2 py-1'>
          {keywords.map((kw, idx) => {
            const color = KEYWORD_COLORS[idx % KEYWORD_COLORS.length];
            const pillStyle = KEYWORD_PILL_STYLES[idx % KEYWORD_PILL_STYLES.length];
            return (
              <button
                key={kw.keyword.id}
                type='button'
                disabled={busy}
                aria-pressed={kw.visible}
                onClick={() => onToggleVisible(kw.keyword.id, !kw.visible)}
                className={cn(
                  'inline-flex items-center gap-1.5 min-h-8 rounded-full border px-3 py-1.5 text-xs font-medium transition-colors',
                  kw.visible
                    ? pillStyle
                    : 'border-border bg-muted/40 text-muted-foreground line-through'
                )}
              >
                <span
                  className='inline-block size-2 rounded-full border-2 bg-white'
                  style={{ borderColor: color }}
                />
                <span>{kw.keyword.text}</span>
              </button>
            );
          })}
        </div>
      ) : null}

      {/* Hover hint / live comparison bar */}
      <div className='min-h-11 rounded-xl border border-border/50 bg-muted/35 px-3.5 py-2.5 text-xs leading-relaxed text-muted-foreground'>
        {hoveredMonth && visible.length > 0 ? (
          <div className='flex flex-wrap items-center gap-3'>
            <strong className='font-mono text-foreground'>{hoveredMonth}</strong>
            {visible.map((kw) => {
              const idx = keywords.findIndex((item) => item.keyword.id === kw.keyword.id);
              const pt = kw.points.find((p) => p.month === hoveredMonth);
              return (
                <span key={kw.keyword.id} className='inline-flex items-center gap-1'>
                  <span
                    className='inline-block size-2 rounded-full'
                    style={{ backgroundColor: KEYWORD_COLORS[idx % KEYWORD_COLORS.length] }}
                  />
                  <span>{kw.keyword.text}：</span>
                  <strong className='text-foreground'>
                    {pt?.searchVolume !== undefined ? formatInteger(pt.searchVolume) : '无数据'}
                  </strong>
                </span>
              );
            })}
          </div>
        ) : (
          <span>
            将鼠标移至下方折线图任意月份节点，可对比各核心词当月搜索量；点击上方大词图例胶囊可暂时隐藏大词以放大观察细分词趋势
          </span>
        )}
      </div>

      {visible.length === 0 ? (
        <div className='rounded-md border border-dashed py-8 text-center text-xs text-muted-foreground'>
          当前没有可见的关键词曲线，请点击上方关键词胶囊或绑定关键词。
        </div>
      ) : (
        <div className='overflow-x-auto'>
          <svg
            viewBox={`0 0 ${width} ${height}`}
            className='h-auto w-full min-w-[560px] select-none'
            role='img'
            aria-label='核心关键词月度搜索量趋势，可使用下方月份选择器查看各词精确数值'
            onMouseLeave={() => setHoveredMonth('')}
          >
            {yTicks.map((t, i) => (
              <g key={i}>
                <line
                  x1={padLeft}
                  y1={t.y}
                  x2={width - padRight}
                  y2={t.y}
                  stroke='currentColor'
                  strokeOpacity={0.08}
                />
                <text
                  x={padLeft - 6}
                  y={t.y + 3}
                  textAnchor='end'
                  fill='#0284c7'
                  fillOpacity={0.75}
                  fontSize={10}
                >
                  {t.label}
                </text>
              </g>
            ))}

            {visible.map((kw) => {
              const origIdx = keywords.findIndex((k) => k.keyword.id === kw.keyword.id);
              const color = KEYWORD_COLORS[(origIdx >= 0 ? origIdx : 0) % KEYWORD_COLORS.length];
              const map = new Map<string, number>();
              for (const p of kw.points) {
                if (p.searchVolume !== undefined) map.set(p.month, Number(p.searchVolume));
              }
              const segs: string[] = [];
              let cur = '';
              slots.forEach((m, idx) => {
                const v = map.get(m);
                if (v === undefined || maxVol <= 0) {
                  if (cur) {
                    segs.push(cur);
                    cur = '';
                  }
                  return;
                }
                const x = padLeft + idx * step;
                const y = padTop + innerH - (v / maxVol) * innerH;
                cur += cur
                  ? ` L ${x.toFixed(1)} ${y.toFixed(1)}`
                  : `M ${x.toFixed(1)} ${y.toFixed(1)}`;
              });
              if (cur) segs.push(cur);

              return (
                <g key={kw.keyword.id}>
                  {segs.map((d, i) => (
                    <path
                      key={i}
                      d={d}
                      fill='none'
                      stroke={color}
                      strokeWidth={2.2}
                      strokeLinecap='round'
                      strokeLinejoin='round'
                    />
                  ))}
                  {slots.map((m, idx) => {
                    const v = map.get(m);
                    if (v === undefined || maxVol <= 0) return null;
                    const x = padLeft + idx * step;
                    const y = padTop + innerH - (v / maxVol) * innerH;
                    return (
                      <circle
                        key={`${kw.keyword.id}-${m}`}
                        cx={x}
                        cy={y}
                        r={hoveredMonth === m ? 4.5 : 3.2}
                        fill='#ffffff'
                        stroke={color}
                        strokeWidth={2}
                        pointerEvents='none'
                      />
                    );
                  })}
                </g>
              );
            })}

            {hoveredMonth && slots.includes(hoveredMonth) ? (
              <line
                x1={padLeft + slots.indexOf(hoveredMonth) * step}
                x2={padLeft + slots.indexOf(hoveredMonth) * step}
                y1={padTop}
                y2={padTop + innerH}
                stroke='currentColor'
                strokeOpacity={0.35}
                strokeDasharray='3 3'
                pointerEvents='none'
              />
            ) : null}
            {/* Hover hit zones & X-axis labels */}
            {slots.map((m, idx) => {
              const x = padLeft + idx * step;
              return (
                <g key={m} onMouseEnter={() => setHoveredMonth(m)}>
                  <rect
                    x={x - Math.max(step / 2, 8)}
                    y={padTop}
                    width={Math.max(step, 16)}
                    height={innerH}
                    fill={hoveredMonth === m ? 'currentColor' : 'transparent'}
                    fillOpacity={hoveredMonth === m ? 0.04 : 0}
                  />
                  {idx % labelStep === 0 || idx === slots.length - 1 ? (
                    <text
                      x={x}
                      y={height - 7}
                      textAnchor='middle'
                      fill='currentColor'
                      fillOpacity={hoveredMonth === m ? 0.9 : 0.5}
                      fontSize={10}
                    >
                      {shortMonthLabel(m)}
                    </text>
                  ) : null}
                </g>
              );
            })}
          </svg>
        </div>
      )}
      {keywords.length > 0 ? (
        <label className='flex items-center justify-end gap-2 text-[11px] text-muted-foreground'>
          查看月份
          <select
            aria-label='关键词图月份'
            value={hoveredMonth}
            onChange={(e) => setHoveredMonth(e.target.value)}
            className='min-h-7 rounded-lg border bg-card px-2 text-foreground'
          >
            <option value=''>选择月份查看搜索量</option>
            {slots.map((month) => (
              <option key={month} value={month}>
                {month}
              </option>
            ))}
          </select>
        </label>
      ) : null}
    </div>
  );
}

type DetailTabKey = 'overview' | 'keywords' | 'competitors' | 'reviews' | 'profit' | 'conclusion';

const DETAIL_TABS: Array<{ key: DetailTabKey; label: string }> = [
  { key: 'overview', label: '销量走势' },
  { key: 'keywords', label: '关键词趋势' },
  { key: 'competitors', label: '竞品对比' },
  { key: 'reviews', label: '评论洞察' },
  { key: 'profit', label: '利润测算' },
  { key: 'conclusion', label: '结论与日志' }
];

interface ResearchDetailDrawerProps {
  open: boolean;
  marketplace: string;
  researchId: string | null;
  months: 12 | 24;
  endMonth?: string;
  onImportCsvFile?: (kind: 'product_monthly' | 'keyword_monthly', file: File) => void;
  onClose: () => void;
}

export default function ResearchDetailDrawer({
  open,
  marketplace,
  researchId,
  months,
  endMonth,
  onImportCsvFile,
  onClose
}: ResearchDetailDrawerProps) {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const bodyScrollRef = useRef<HTMLDivElement>(null);
  const tabRefs = useRef<Partial<Record<DetailTabKey, HTMLButtonElement | null>>>({});
  const panelRefs = useRef<Partial<Record<DetailTabKey, HTMLDivElement | null>>>({});
  const pressedOutsideRef = useRef(false);
  const titleId = useId();
  const tabBaseId = useId();

  const [activeTab, setActiveTab] = useState<DetailTabKey>('overview');
  const [chartRange, setChartRange] = useState<12 | 24 | 60>(months);
  useEffect(() => {
    setChartRange(months);
  }, [months]);

  useEffect(() => {
    if (open) {
      setActiveTab('overview');
    }
  }, [open, researchId]);

  const selectTab = (next: DetailTabKey, shouldFocus = false) => {
    setActiveTab(next);
    if (bodyScrollRef.current) {
      bodyScrollRef.current.scrollTop = 0;
    }
    const btn = tabRefs.current[next];
    if (btn) {
      btn.scrollIntoView({ block: 'nearest', inline: 'nearest' });
      if (shouldFocus) btn.focus();
    }
  };

  // Delegate from the persistent scroller so cold, asynchronous loads are covered.
  useEffect(() => {
    const body = bodyScrollRef.current;
    if (!body) return;
    const onBeforeMatch = (event: Event) => {
      const matched = DETAIL_TABS.find((tab) => panelRefs.current[tab.key] === event.target);
      if (matched) setActiveTab(matched.key);
    };
    body.addEventListener('beforematch', onBeforeMatch);
    return () => body.removeEventListener('beforematch', onBeforeMatch);
  }, []);

  const detailQuery = useResearchDetail(marketplace, open ? researchId : null, months, endMonth);
  const detail = detailQuery.data;

  // React serializes hidden as a boolean. Set the enumerated value on the DOM
  // before paint; the boolean JSX attribute still provides a safe initial state.
  useLayoutEffect(() => {
    for (const tab of DETAIL_TABS) {
      const panel = panelRefs.current[tab.key];
      if (!panel) continue;
      if (activeTab === tab.key) panel.removeAttribute('hidden');
      else panel.setAttribute('hidden', 'until-found');
    }
  }, [activeTab, detail]);
  const mutations = useResearchMutations(marketplace, researchId || '0');

  // Conclusion draft state
  const [statusDraft, setStatusDraft] = useState<ResearchStatus>('STATUS_PENDING');
  const [noteTrend, setNoteTrend] = useState('');
  const [noteDiff, setNoteDiff] = useState('');
  const [noteSummary, setNoteSummary] = useState('');
  const [loadedRecordKey, setLoadedRecordKey] = useState('');
  const [conflictBanner, setConflictBanner] = useState<{
    message: string;
    currentVersion?: string;
  } | null>(null);
  const [actionError, setActionError] = useState('');
  const [actionNotice, setActionNotice] = useState('');
  const [amazonSyncAsin, setAmazonSyncAsin] = useState('');
  const [amazonSyncResult, setAmazonSyncResult] =
    useState<FetchResearchProductFromAmazonResult | null>(null);
  const [amazonFetchingAsin, setAmazonFetchingAsin] = useState('');
  const [activeAsin, setActiveAsin] = useState('');
  const [batchFetchOpen, setBatchFetchOpen] = useState(false);
  const [batchFetchPreset, setBatchFetchPreset] = useState<'all' | 'monthly'>('all');

  const openBatchFetch = useCallback((preset: 'all' | 'monthly') => {
    setBatchFetchPreset(preset);
    setBatchFetchOpen(true);
    if (bodyScrollRef.current) {
      bodyScrollRef.current.scrollTop = 0;
    }
  }, []);

  useEffect(() => {
    setActiveAsin('');
    setBatchFetchOpen(false);
  }, [researchId]);

  const subjectPool = useMemo(() => {
    if (!detail) return [];
    const primary = {
      asin: detail.product.asin,
      isPrimary: true,
      roleLabel: '主款',
      product: detail.product,
      points: detail.points,
      stats12m: detail.stats12m,
      stats24m: detail.stats24m
    };
    const comps = detail.competitors.map((c) => ({
      asin: c.product.asin,
      isPrimary: false,
      roleLabel: ROLE_LABELS[c.role] || c.role,
      product: c.product,
      points: c.points || [],
      stats12m: c.stats,
      stats24m: c.stats
    }));
    return [primary, ...comps];
  }, [detail]);

  const activeSubject = useMemo(() => {
    if (subjectPool.length === 0) return null;
    if (activeAsin) {
      const matched = subjectPool.find((s) => s.asin === activeAsin);
      if (matched) return matched;
    }
    return subjectPool[0];
  }, [activeAsin, subjectPool]);

  const batchSubjects = useMemo<BatchSubjectItem[]>(
    () =>
      subjectPool.map((s) => ({
        asin: s.asin,
        roleLabel: s.roleLabel,
        isPrimary: s.isPrimary,
        product: s.product,
        monthlyPointCount: s.points.length
      })),
    [subjectPool]
  );

  // Sync draft when opening a different record or after clean save
  useEffect(() => {
    if (!detail) return;
    const key = `${detail.record.id}:${detail.record.version}`;
    if (!loadedRecordKey || loadedRecordKey.split(':')[0] !== detail.record.id) {
      setStatusDraft(detail.record.status);
      setNoteTrend(detail.record.noteTrend || '');
      setNoteDiff(detail.record.noteDiff || '');
      setNoteSummary(detail.record.noteSummary || '');
      setLoadedRecordKey(key);
      setConflictBanner(null);
      setActionError('');
      setActionNotice('');
    }
  }, [detail, loadedRecordKey]);

  const isConclusionDirty = useMemo(() => {
    if (!detail) return false;
    return (
      statusDraft !== detail.record.status ||
      noteTrend !== (detail.record.noteTrend || '') ||
      noteDiff !== (detail.record.noteDiff || '') ||
      noteSummary !== (detail.record.noteSummary || '')
    );
  }, [detail, statusDraft, noteTrend, noteDiff, noteSummary]);

  // Competitor add form
  const [compAsin, setCompAsin] = useState('');
  const [compRole, setCompRole] = useState<CompetitorRole>('ROLE_DIRECT');
  const [compPickerOpen, setCompPickerOpen] = useState(false);

  // Keyword search & batch bind form
  const [kwQuery, setKwQuery] = useState('');
  const [kwBatchOpen, setKwBatchOpen] = useState(false);
  const [kwBatchText, setKwBatchText] = useState('');
  const [kwBatchBusy, setKwBatchBusy] = useState(false);
  const kwSearch = useKeywordSearch(marketplace, kwQuery, open && Boolean(researchId));

  // Extra logs pagination
  const [extraLogs, setExtraLogs] = useState<AuditLogItem[]>([]);
  const [logsCursor, setLogsCursor] = useState<string | undefined>(undefined);
  const [loadingLogs, setLoadingLogs] = useState(false);

  useEffect(() => {
    setExtraLogs([]);
    setLogsCursor(undefined);
    setCompPickerOpen(false);
  }, [researchId]);

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;
    if (open && !dialog.open) {
      dialog.showModal();
    } else if (!open && dialog.open) {
      dialog.close();
    }
  }, [open]);

  function handleRequestClose() {
    if (isConclusionDirty) {
      const ok = window.confirm('人工结论尚有未保存的修改，确定关闭并放弃当前草稿吗？');
      if (!ok) return;
    }
    setLoadedRecordKey('');
    setConflictBanner(null);
    setActionError('');
    setActionNotice('');
    setCompPickerOpen(false);
    onClose();
  }

  function handleMutationError(err: unknown) {
    if (err instanceof ResearchApiError && err.reason === 'VERSION_CONFLICT') {
      setConflictBanner({
        message: '数据已被其他成员或操作更新，请刷新最新数据后再保存（您的草稿内容已保留）。',
        currentVersion: err.currentVersion
      });
      return;
    }
    setActionError(err instanceof Error ? err.message : '操作失败');
  }

  async function handleSaveConclusion() {
    if (!detail) return;
    setActionError('');
    setActionNotice('');
    setConflictBanner(null);
    try {
      const res = await mutations.saveConclusion.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        status: statusDraft,
        noteTrend,
        noteDiff,
        noteSummary
      });
      setLoadedRecordKey(`${detail.record.id}:${res.version}`);
      setActionNotice('人工结论已保存。');
    } catch (err) {
      handleMutationError(err);
    }
  }

  async function handleAddCompetitor() {
    if (!detail) return;
    const asin = compAsin.trim().toUpperCase();
    if (!asin) {
      setActionError('请输入竞品 ASIN。');
      return;
    }
    setActionError('');
    setActionNotice('');
    try {
      await mutations.setCompetitor.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        asin,
        role: compRole,
        selected: true
      });
      setCompAsin('');
      setActionNotice(`已添加竞品 ${asin}。`);
    } catch (err) {
      handleMutationError(err);
    }
  }

  async function handleBatchAddCompetitors(items: BatchCompetitorItemInput[]) {
    if (!detail || items.length === 0) return;
    setActionError('');
    setActionNotice('');
    try {
      const res = await mutations.batchSetCompetitors.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        items
      });
      const parts: string[] = [];
      if (res.addedCount > 0) parts.push(`新增 ${res.addedCount} 个`);
      if (res.updatedCount > 0) parts.push(`更新 ${res.updatedCount} 个`);
      setActionNotice(
        parts.length > 0 ? `已从商品库${parts.join('、')}竞品。` : '竞品列表无变化。'
      );
    } catch (err) {
      handleMutationError(err);
      throw err;
    }
  }

  async function handleToggleCompetitorSelected(asin: string, role: CompetitorRole, next: boolean) {
    if (!detail) return;
    setActionError('');
    try {
      await mutations.setCompetitor.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        asin,
        role,
        selected: next
      });
    } catch (err) {
      handleMutationError(err);
    }
  }

  async function handleChangeCompetitorRole(
    asin: string,
    nextRole: CompetitorRole,
    selected: boolean
  ) {
    if (!detail) return;
    setActionError('');
    try {
      await mutations.setCompetitor.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        asin,
        role: nextRole,
        selected
      });
    } catch (err) {
      handleMutationError(err);
    }
  }

  async function handleRemoveCompetitor(asin: string) {
    if (!detail) return;
    setActionError('');
    try {
      await mutations.removeCompetitor.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        asin
      });
    } catch (err) {
      handleMutationError(err);
    }
  }

  async function handleRemoveCompetitorStrict(asin: string) {
    if (!detail) return;
    setActionError('');
    try {
      await mutations.removeCompetitor.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        asin,
        delistFromLibrary: true
      });
    } catch (err) {
      handleMutationError(err);
      throw err;
    }
  }

  async function handleReplaceCompetitor(oldAsin: string, newAsin: string) {
    if (!detail) return;
    setActionError('');
    try {
      const oldComp = detail.competitors.find((c) => c.product.asin === oldAsin);
      const role = oldComp?.role || 'ROLE_DIRECT';
      const alreadyExists =
        detail.product.asin === newAsin ||
        detail.competitors.some((c) => c.product.asin === newAsin);
      let nextVersion = detail.record.version;
      if (!alreadyExists) {
        const added = await mutations.setCompetitor.mutateAsync({
          marketplace,
          researchId: detail.record.id,
          expectedVersion: nextVersion,
          operationId: newOperationId(),
          asin: newAsin,
          role,
          selected: oldComp?.selected ?? true
        });
        nextVersion = added.version;
      }
      if (oldComp) {
        await mutations.removeCompetitor.mutateAsync({
          marketplace,
          researchId: detail.record.id,
          expectedVersion: nextVersion,
          operationId: newOperationId(),
          asin: oldAsin
        });
      }
    } catch (err) {
      handleMutationError(err);
      throw err;
    }
  }

  async function handleAttachKeyword(keywordId?: string, keywordText?: string) {
    if (!detail) return;
    const text = keywordText?.trim();
    if (!keywordId && !text) {
      setActionError('请输入要绑定的关键词。');
      return;
    }
    setActionError('');
    setActionNotice('');
    try {
      await mutations.attachKeyword.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        ...(keywordId ? { keywordId } : { keywordText: text })
      });
      setKwQuery('');
      setActionNotice(text ? `已绑定关键词「${text}」。` : '已关联关键词。');
    } catch (err) {
      handleMutationError(err);
    }
  }

  async function handleBatchAttachKeywords(rawText: string) {
    if (!detail) return;
    const parts = Array.from(
      new Set(
        rawText
          .split(/[\r\n,，;；]+/)
          .map((s) => s.trim())
          .filter(Boolean)
      )
    );
    if (parts.length === 0) {
      setActionError('请输入至少一个关键词（每行一个，最多 5 个）。');
      return;
    }
    const remaining = Math.max(0, 5 - detail.keywords.length);
    if (remaining === 0) {
      setActionError('单条调研最多绑定 5 个关键词，请先移除已有关键词。');
      return;
    }
    const existingSet = new Set(detail.keywords.map((k) => k.keyword.text.trim().toLowerCase()));
    const toBind = parts.filter((p) => !existingSet.has(p.toLowerCase())).slice(0, remaining);
    if (toBind.length === 0) {
      setActionNotice('输入的关键词均已绑定。');
      setKwBatchOpen(false);
      setKwBatchText('');
      return;
    }
    setActionError('');
    setActionNotice('');
    setKwBatchBusy(true);
    let version = detail.record.version;
    let boundCount = 0;
    try {
      for (const text of toBind) {
        const res = await mutations.attachKeyword.mutateAsync({
          marketplace,
          researchId: detail.record.id,
          expectedVersion: version,
          operationId: newOperationId(),
          keywordText: text
        });
        version = res.version;
        boundCount++;
      }
      setKwBatchText('');
      setKwBatchOpen(false);
      setKwQuery('');
      const skipped = parts.length - toBind.length;
      setActionNotice(
        skipped > 0
          ? `已批量绑定 ${boundCount} 个关键词（跳过重复或超出上限的 ${skipped} 个）。`
          : `已批量绑定 ${boundCount} 个关键词。`
      );
    } catch (err) {
      handleMutationError(err);
    } finally {
      setKwBatchBusy(false);
    }
  }

  async function handleToggleKeywordVisible(keywordId: string, next: boolean) {
    if (!detail) return;
    setActionError('');
    try {
      await mutations.setKeywordVisibility.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        keywordId,
        visible: next
      });
    } catch (err) {
      handleMutationError(err);
    }
  }

  async function handleMoveKeyword(index: number, delta: -1 | 1) {
    if (!detail) return;
    const ids = detail.keywords.map((k) => k.keyword.id);
    const target = index + delta;
    if (target < 0 || target >= ids.length) return;
    const next = [...ids];
    [next[index], next[target]] = [next[target], next[index]];
    setActionError('');
    try {
      await mutations.reorderKeywords.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        keywordIds: next
      });
    } catch (err) {
      handleMutationError(err);
    }
  }

  async function handleRemoveKeyword(keywordId: string) {
    if (!detail) return;
    setActionError('');
    try {
      await mutations.removeKeyword.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        keywordId
      });
    } catch (err) {
      handleMutationError(err);
    }
  }

  async function handleLoadMoreLogs() {
    if (!detail || loadingLogs) return;
    setLoadingLogs(true);
    try {
      const existing = extraLogs.length > 0 ? extraLogs : detail.recentLogs;
      const lastId = logsCursor || existing[existing.length - 1]?.id;
      const res = await listLogs(marketplace, detail.record.id, lastId, 20);
      setExtraLogs((prev) => {
        const base = prev.length > 0 ? prev : detail.recentLogs;
        const seen = new Set(base.map((l) => l.id));
        return [...base, ...res.items.filter((i) => !seen.has(i.id))];
      });
      setLogsCursor(res.nextCursor);
    } catch (err) {
      setActionError(err instanceof Error ? err.message : '加载审计日志失败');
    } finally {
      setLoadingLogs(false);
    }
  }

  const allLogs = extraLogs.length > 0 ? extraLogs : detail?.recentLogs || [];
  const allWarnings = useMemo(() => {
    if (!detail) return [];
    const set = new Set<string>([
      ...(detail.warnings || []),
      ...(detail.comparison?.warnings || [])
    ]);
    return Array.from(set);
  }, [detail]);

  const [extActionUrl, setExtActionUrl] = useState('');
  const [monthlySyncingKey, setMonthlySyncingKey] = useState('');

  async function handleFetchAmazonProduct(asin: string) {
    if (!detail) return;
    setActionError('');
    setActionNotice('');
    setExtActionUrl('');
    setAmazonFetchingAsin(asin);
    try {
      const captured = await fetchAmazonProductViaExtension(asin, marketplace);
      const snapshot = {
        pageHtml: captured.pageHtml,
        pageUrl: captured.pageUrl,
        clientSource: captured.clientSource
      };
      const res = await mutations.fetchProductFromAmazon.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        asin,
        ...snapshot
      });
      setAmazonSyncAsin(asin);
      setAmazonSyncResult(res);
    } catch (err) {
      if (err instanceof ExtensionBridgeError) {
        setActionError(err.message);
        if (err.actionUrl) setExtActionUrl(err.actionUrl);
      } else {
        setActionError(err instanceof Error ? err.message : '获取商品资料失败。');
      }
    } finally {
      setAmazonFetchingAsin('');
    }
  }

  async function handleFetchReviews(params: {
    marketplace: string;
    researchId: string;
    asin: string;
    page?: number;
    source?: 'amazon' | 'sellersprite';
  }) {
    const { source: _source, ...request } = params;
    setExtActionUrl('');
    let snapshot: { pageHtml: string; pageUrl: string; clientSource: string };
    try {
      const captured = await fetchSellerSpriteReviewsViaExtension(
        params.asin,
        params.marketplace,
        params.page ?? 1
      );
      snapshot = {
        pageHtml: captured.pageHtml,
        pageUrl: captured.pageUrl,
        clientSource: captured.clientSource
      };
    } catch (err) {
      if (err instanceof ExtensionBridgeError && err.actionUrl) {
        setExtActionUrl(err.actionUrl);
        setActionError(err.message);
      }
      throw err;
    }
    return mutations.fetchReviewsFromAmazon.mutateAsync({
      ...request,
      ...snapshot
    });
  }

  async function handleSyncSellerSpriteMonthly(
    targetKind: 'product_monthly' | 'keyword_monthly',
    targetValue: string
  ) {
    const trimmed = targetValue.trim();
    if (!trimmed) return;
    const syncKey = `${targetKind}:${trimmed}`;
    setActionError('');
    setActionNotice('');
    setExtActionUrl('');
    setMonthlySyncingKey(syncKey);
    try {
      const csvRes =
        targetKind === 'product_monthly'
          ? await fetchSellerSpriteProductMonthlyViaExtension(trimmed, marketplace)
          : await fetchSellerSpriteKeywordMonthlyViaExtension(trimmed, marketplace);
      if (
        targetKind === 'keyword_monthly' &&
        detail &&
        csvRes.coreKeywords &&
        csvRes.coreKeywords.length > 0 &&
        detail.keywords.length < 5
      ) {
        await handleBatchAttachKeywords(csvRes.coreKeywords.map((k) => k.keyword).join('\n'));
      }
      const dataRows = (csvRes.csvText || '')
        .replace(/^\uFEFF/, '')
        .split(/\r?\n/)
        .filter((line) => line.trim().length > 0);
      if (dataRows.length <= 1) {
        setActionError(
          targetKind === 'product_monthly'
            ? `单子体「${trimmed}」在卖家精灵暂无任何月度销量数据。`
            : `关键词「${trimmed}」在卖家精灵暂无任何月度趋势数据。`
        );
        return;
      }
      const generatedFile = new File([csvRes.csvText], csvRes.fileName, {
        type: 'text/csv;charset=utf-8'
      });
      onImportCsvFile?.(targetKind, generatedFile);
    } catch (err) {
      if (err instanceof ExtensionBridgeError) {
        setActionError(err.message);
        if (err.actionUrl) setExtActionUrl(err.actionUrl);
      } else {
        setActionError(err instanceof Error ? err.message : '同步月度趋势失败。');
      }
    } finally {
      setMonthlySyncingKey('');
    }
  }

  async function handleSyncPoolKeywordMonthly() {
    if (!detail || subjectPool.length === 0) return;
    const orderedSubjects = [
      ...(activeSubject ? [activeSubject] : []),
      ...subjectPool.filter((s) => !activeSubject || s.asin !== activeSubject.asin)
    ];
    if (orderedSubjects.length === 0) return;

    setActionError('');
    setActionNotice('');
    setExtActionUrl('');
    setMonthlySyncingKey('keyword_monthly:__pool__');

    const headerLines: string[] = [];
    const dataLines: string[] = [];
    const seenCsvRows = new Set<string>();
    const coreKeywords: string[] = [];
    const seenCoreLower = new Set<string>();
    const succeededParents = new Set<string>();
    const okAsins: string[] = [];
    const emptyAsins: string[] = [];
    const skippedSameParentAsins: string[] = [];
    let lastActionUrl = '';
    let lastErrorMessage = '';
    let abortedByAuth = false;

    try {
      for (let idx = 0; idx < orderedSubjects.length; idx++) {
        const subject = orderedSubjects[idx];
        const asin = subject.asin;
        const parentAsin = subject.product.parentAsin?.trim() || '';
        // 同父体下已有成功拉到关键词的子体时跳过，避免重复查询相同反查词
        if (parentAsin && succeededParents.has(parentAsin)) {
          skippedSameParentAsins.push(asin);
          continue;
        }
        setActionNotice(`正在同步全池关键词趋势（${idx + 1}/${orderedSubjects.length}：${asin}）…`);
        try {
          const csvRes = await fetchSellerSpriteKeywordMonthlyViaExtension(asin, marketplace);
          if (csvRes.coreKeywords && csvRes.coreKeywords.length > 0) {
            for (const item of csvRes.coreKeywords) {
              const kw = item.keyword?.trim();
              const lower = kw?.toLowerCase() || '';
              if (kw && !seenCoreLower.has(lower)) {
                seenCoreLower.add(lower);
                coreKeywords.push(kw);
              }
            }
          }
          const lines = (csvRes.csvText || '')
            .replace(/^\uFEFF/, '')
            .split(/\r?\n/)
            .filter((line) => line.trim().length > 0);
          if (lines.length <= 1) {
            emptyAsins.push(asin);
          } else {
            if (headerLines.length === 0) headerLines.push(lines[0]);
            for (let i = 1; i < lines.length; i++) {
              if (!seenCsvRows.has(lines[i])) {
                seenCsvRows.add(lines[i]);
                dataLines.push(lines[i]);
              }
            }
            okAsins.push(asin);
            if (parentAsin) succeededParents.add(parentAsin);
          }
        } catch (err) {
          if (
            err instanceof ExtensionBridgeError &&
            (err.code === 'LOGIN_REQUIRED' ||
              err.code === 'CAPTCHA_REQUIRED' ||
              err.code === 'RATE_LIMITED')
          ) {
            abortedByAuth = true;
            setActionError(err.message);
            if (err.actionUrl) setExtActionUrl(err.actionUrl);
            break;
          }
          emptyAsins.push(asin);
          if (err instanceof ExtensionBridgeError) {
            lastErrorMessage = err.message;
            if (err.actionUrl) lastActionUrl = err.actionUrl;
          } else if (err instanceof Error) {
            lastErrorMessage = err.message;
          }
        }
        if (idx < orderedSubjects.length - 1) {
          await new Promise((r) => window.setTimeout(r, 1200));
        }
      }

      if (coreKeywords.length > 0 && detail.keywords.length < 5) {
        const existingLower = new Set(
          detail.keywords.map((k) => k.keyword.text.trim().toLowerCase())
        );
        const toAttach = coreKeywords
          .filter((kw) => !existingLower.has(kw.toLowerCase()))
          .slice(0, 5 - detail.keywords.length);
        if (toAttach.length > 0) {
          await handleBatchAttachKeywords(toAttach.join('\n'));
        }
      }

      if (headerLines.length > 0 && dataLines.length > 0) {
        const mergedCsv = '\uFEFF' + [headerLines[0], ...dataLines].join('\n');
        const mergedFile = new File(
          [mergedCsv],
          `research-pool-keywords-${detail.record.id}-${okAsins.length}asins.csv`,
          { type: 'text/csv;charset=utf-8' }
        );
        const extras: string[] = [];
        if (skippedSameParentAsins.length > 0) {
          extras.push(`同父体去重跳过 ${skippedSameParentAsins.length} 款`);
        }
        if (emptyAsins.length > 0) {
          extras.push(`无数据跳过：${emptyAsins.join('、')}`);
        }
        setActionNotice(
          `已从 ${okAsins.length} 款商品同步关键词趋势${extras.length > 0 ? `（${extras.join('；')}）` : ''}。`
        );
        onImportCsvFile?.('keyword_monthly', mergedFile);
      } else if (!abortedByAuth) {
        setActionError(
          `全部 ${orderedSubjects.length} 款商品均未在卖家精灵读取到关键词月度趋势${lastErrorMessage ? `：${lastErrorMessage}` : ''}。`
        );
        if (lastActionUrl) setExtActionUrl(lastActionUrl);
      }
    } finally {
      setMonthlySyncingKey('');
    }
  }

  async function handleSyncPendingKeywords() {
    if (!detail) return;
    // 先按小写去重待补齐关键词，避免重复查询相同词
    const seen = new Set<string>();
    const pendingKeywords: string[] = [];
    for (const k of detail.keywords) {
      if (k.points.length > 0) continue;
      const text = k.keyword.text.trim();
      const lower = text.toLowerCase();
      if (text && !seen.has(lower)) {
        seen.add(lower);
        pendingKeywords.push(text);
      }
    }
    if (pendingKeywords.length === 0) return;

    setActionError('');
    setActionNotice('');
    setExtActionUrl('');
    setMonthlySyncingKey('keyword_monthly:__pending__');

    const headerLines: string[] = [];
    const dataLines: string[] = [];
    const seenCsvRows = new Set<string>();
    const okWords: string[] = [];
    const emptyWords: string[] = [];
    let abortedByAuth = false;

    try {
      for (let i = 0; i < pendingKeywords.length; i++) {
        const kw = pendingKeywords[i];
        setActionNotice(`正在同步待补齐关键词（${i + 1}/${pendingKeywords.length}：${kw}）…`);
        try {
          const csvRes = await fetchSellerSpriteKeywordMonthlyViaExtension(kw, marketplace);
          const lines = (csvRes.csvText || '')
            .replace(/^\uFEFF/, '')
            .split(/\r?\n/)
            .filter((line) => line.trim().length > 0);
          if (lines.length <= 1) {
            emptyWords.push(kw);
          } else {
            if (headerLines.length === 0) headerLines.push(lines[0]);
            for (let j = 1; j < lines.length; j++) {
              if (!seenCsvRows.has(lines[j])) {
                seenCsvRows.add(lines[j]);
                dataLines.push(lines[j]);
              }
            }
            okWords.push(kw);
          }
        } catch (err) {
          if (
            err instanceof ExtensionBridgeError &&
            (err.code === 'LOGIN_REQUIRED' ||
              err.code === 'CAPTCHA_REQUIRED' ||
              err.code === 'RATE_LIMITED')
          ) {
            abortedByAuth = true;
            setActionError(err.message);
            if (err.actionUrl) setExtActionUrl(err.actionUrl);
            break;
          }
          emptyWords.push(kw);
        }
        if (i < pendingKeywords.length - 1) {
          await new Promise((r) => window.setTimeout(r, 1200));
        }
      }

      if (headerLines.length > 0 && dataLines.length > 0) {
        const mergedCsv = '\uFEFF' + [headerLines[0], ...dataLines].join('\n');
        const mergedFile = new File(
          [mergedCsv],
          `research-pending-keywords-${detail.record.id}-${okWords.length}kws.csv`,
          { type: 'text/csv;charset=utf-8' }
        );
        setActionNotice(
          emptyWords.length > 0
            ? `已同步 ${okWords.length}/${pendingKeywords.length} 个关键词月度趋势（无数据已跳过：${emptyWords.join('、')}）。`
            : `已同步全部 ${okWords.length} 个待补齐关键词月度趋势。`
        );
        onImportCsvFile?.('keyword_monthly', mergedFile);
      } else if (!abortedByAuth) {
        setActionError(
          `待补齐关键词（${pendingKeywords.join('、')}）在卖家精灵均暂无月度趋势数据。`
        );
      }
    } finally {
      setMonthlySyncingKey('');
    }
  }

  const isPointerOutsideDialog = (e: ReactPointerEvent<HTMLDialogElement>) => {
    const el = dialogRef.current;
    if (!el) return false;
    const r = el.getBoundingClientRect();
    return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
  };

  const tabBadge = (key: DetailTabKey): string | null => {
    if (!detail) return null;
    switch (key) {
      case 'keywords':
        return `${detail.keywords.length}/5`;
      case 'competitors':
        return String(detail.competitors.length);
      case 'reviews':
        return String((detail.reviewInsights || []).length);
      case 'profit':
        return String((detail.costPlans || []).length);
      default:
        return null;
    }
  };

  const hiddenAttr = (key: DetailTabKey) => activeTab !== key;

  return (
    <dialog
      ref={dialogRef}
      aria-labelledby={titleId}
      onCancel={(e) => {
        e.preventDefault();
        handleRequestClose();
      }}
      onPointerDown={(e) => {
        pressedOutsideRef.current = isPointerOutsideDialog(e);
      }}
      onPointerUp={(e) => {
        if (pressedOutsideRef.current && isPointerOutsideDialog(e)) {
          handleRequestClose();
        }
        pressedOutsideRef.current = false;
      }}
      className={cn(
        'm-auto h-[min(90dvh,920px)] max-h-[90dvh] w-[min(96vw,1160px)] max-w-none overflow-hidden rounded-2xl border border-border/80 bg-background p-0 text-foreground shadow-2xl',
        'overscroll-contain backdrop:overflow-hidden backdrop:bg-black/55 backdrop:backdrop-blur-[2px] backdrop:overscroll-contain'
      )}
    >
      <div className='flex h-full flex-col'>
        {/* Sticky Modal Header */}
        <div className='flex items-start justify-between gap-3 border-b bg-card/60 px-6 py-4'>
          <div className='min-w-0'>
            <div className='flex flex-wrap items-center gap-2'>
              <h2 id={titleId} className='font-mono text-base font-semibold'>
                {activeSubject?.asin || detail?.record.targetAsin || '加载中...'}
              </h2>
              {subjectPool.length > 1 && activeSubject ? (
                <div className='flex items-center gap-1.5'>
                  <select
                    aria-label='切换展示主体'
                    value={activeSubject.asin}
                    onChange={(e) => setActiveAsin(e.target.value)}
                    className='max-w-[260px] rounded-md border bg-background px-2 py-0.5 text-xs font-medium text-foreground'
                  >
                    {subjectPool.map((item) => (
                      <option key={item.asin} value={item.asin}>
                        {item.asin} · {item.roleLabel}
                        {item.product.priceMinor
                          ? ` · ${formatMinorUSD(item.product.priceMinor)}`
                          : ''}
                      </option>
                    ))}
                  </select>
                  {!activeSubject.isPrimary ? (
                    <button
                      type='button'
                      onClick={() => setActiveAsin('')}
                      className='rounded border bg-background px-1.5 py-0.5 text-[11px] text-muted-foreground hover:bg-muted hover:text-foreground'
                    >
                      返回主款
                    </button>
                  ) : null}
                </div>
              ) : null}
              <span className='rounded bg-muted px-1.5 py-0.5 text-[11px] font-medium'>
                {marketplace} · USD
              </span>
              {detail ? (
                <span className='rounded bg-primary/10 px-2 py-0.5 text-[11px] font-medium text-primary'>
                  {STATUS_LABELS[detail.record.status] || detail.record.status}
                </span>
              ) : null}
              {detail ? (
                <span className='text-[11px] text-muted-foreground'>v{detail.record.version}</span>
              ) : null}
            </div>
            {(() => {
              const displayProduct = activeSubject?.product || detail?.product;
              const primaryTitle =
                displayProduct?.titleZh ||
                displayProduct?.title ||
                displayProduct?.titleEn ||
                '暂无商品标题';
              const secondaryEn =
                displayProduct?.titleEn && displayProduct.titleEn.trim() !== primaryTitle.trim()
                  ? displayProduct.titleEn
                  : '';
              return (
                <>
                  <p className='mt-1 line-clamp-1 text-xs text-foreground/90' title={primaryTitle}>
                    {primaryTitle}
                  </p>
                  {secondaryEn ? (
                    <p
                      className='mt-0.5 line-clamp-1 text-[11px] text-muted-foreground'
                      title={secondaryEn}
                    >
                      {secondaryEn}
                    </p>
                  ) : null}
                </>
              );
            })()}
          </div>
          <div className='flex shrink-0 items-center gap-2'>
            {detail && activeSubject ? (
              <>
                <ExtensionSlot
                  slot='research-product-profile'
                  asin={activeSubject.asin}
                  marketplace={marketplace}
                  researchId={detail.record.id}
                  label={activeSubject.isPrimary ? '获取商品资料' : '获取当前主体'}
                  busy={amazonFetchingAsin === activeSubject.asin}
                  disabled={amazonFetchingAsin !== ''}
                  onAction={() => void handleFetchAmazonProduct(activeSubject.asin)}
                />
                {subjectPool.length > 1 ? (
                  <ExtensionSlot
                    slot='research-product-profile'
                    asin={detail.product.asin}
                    marketplace={marketplace}
                    researchId={detail.record.id}
                    label={`批量获取全池 (${subjectPool.length})`}
                    busy={false}
                    disabled={amazonFetchingAsin !== ''}
                    onAction={() => openBatchFetch('all')}
                  />
                ) : null}
              </>
            ) : null}
            <button
              type='button'
              onClick={handleRequestClose}
              aria-label='关闭调研详情'
              className='rounded-md p-1.5 text-muted-foreground hover:bg-muted hover:text-foreground'
            >
              <Icons.close className='size-4' />
            </button>
          </div>
        </div>

        {/* Single-row Horizontal Tab Bar */}
        {detail ? (
          <div className='border-b bg-muted/25 px-6'>
            <div
              role='tablist'
              tabIndex={-1}
              aria-label='调研详情分栏'
              className='flex flex-nowrap items-center gap-1 overflow-x-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden'
              onKeyDown={(e) => {
                const idx = DETAIL_TABS.findIndex((t) => t.key === activeTab);
                if (idx < 0) return;
                if (e.key === 'ArrowRight') {
                  e.preventDefault();
                  selectTab(DETAIL_TABS[(idx + 1) % DETAIL_TABS.length].key, true);
                } else if (e.key === 'ArrowLeft') {
                  e.preventDefault();
                  selectTab(
                    DETAIL_TABS[(idx - 1 + DETAIL_TABS.length) % DETAIL_TABS.length].key,
                    true
                  );
                } else if (e.key === 'Home') {
                  e.preventDefault();
                  selectTab(DETAIL_TABS[0].key, true);
                } else if (e.key === 'End') {
                  e.preventDefault();
                  selectTab(DETAIL_TABS[DETAIL_TABS.length - 1].key, true);
                }
              }}
            >
              {DETAIL_TABS.map((tab) => {
                const selected = activeTab === tab.key;
                const badge = tabBadge(tab.key);
                return (
                  <button
                    key={tab.key}
                    ref={(el) => {
                      tabRefs.current[tab.key] = el;
                    }}
                    id={`${tabBaseId}-tab-${tab.key}`}
                    type='button'
                    role='tab'
                    aria-selected={selected}
                    tabIndex={selected ? 0 : -1}
                    onClick={() => selectTab(tab.key)}
                    className={cn(
                      'research-modal-tab relative inline-flex shrink-0 cursor-pointer items-center gap-1.5 px-3.5 py-2.5 text-xs font-medium whitespace-nowrap transition-colors',
                      selected ? 'text-foreground' : 'text-muted-foreground hover:text-foreground'
                    )}
                  >
                    <span>{tab.label}</span>
                    {badge !== null ? (
                      <span
                        className={cn(
                          'rounded-full px-1.5 py-0.2 text-[10px] tabular-nums',
                          selected ? 'bg-primary/12 text-primary' : 'bg-muted text-muted-foreground'
                        )}
                      >
                        {badge}
                      </span>
                    ) : null}
                    {tab.key === 'conclusion' && isConclusionDirty ? (
                      <span
                        title='有未保存的结论修改'
                        className='inline-block h-1.5 w-1.5 rounded-full bg-amber-500'
                      />
                    ) : null}
                  </button>
                );
              })}
            </div>
          </div>
        ) : null}

        {/* Scrollable Body */}
        <div ref={bodyScrollRef} className='flex-1 overflow-y-auto px-6 py-5'>
          {detailQuery.isLoading ? (
            <div className='flex items-center justify-center py-16 text-sm text-muted-foreground'>
              <Icons.spinner className='mr-2 size-4 animate-spin' />
              正在加载调研详情...
            </div>
          ) : detailQuery.isError ? (
            <div className='rounded-lg border border-destructive/40 bg-destructive/10 p-4 text-xs text-destructive'>
              {(detailQuery.error as Error)?.message || '加载调研详情失败。'}
            </div>
          ) : detail ? (
            <>
              {actionError || actionNotice || allWarnings.length > 0 ? (
                <div className='mb-5 space-y-3'>
                  {actionError ? (
                    <div className='flex flex-wrap items-center justify-between gap-2 rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive'>
                      <div className='flex items-start gap-2'>
                        <Icons.alertCircle className='mt-0.5 size-4 shrink-0' />
                        <span>{actionError}</span>
                      </div>
                      {extActionUrl ? (
                        <button
                          type='button'
                          onClick={() => void openLoginTabViaExtension(extActionUrl)}
                          className='rounded-md border border-destructive/40 bg-background px-2.5 py-1 text-xs font-medium text-foreground hover:bg-muted'
                        >
                          前往登录 / 验证
                        </button>
                      ) : null}
                    </div>
                  ) : null}
                  {actionNotice ? (
                    <div className='flex items-start gap-2 rounded-lg border border-emerald-500/40 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-700 dark:text-emerald-300'>
                      <Icons.circleCheck className='mt-0.5 size-4 shrink-0' />
                      <span>{actionNotice}</span>
                    </div>
                  ) : null}

                  {/* Non-blocking evidence warnings */}
                  {allWarnings.length > 0 ? (
                    <div className='rounded-lg border border-amber-500/35 bg-amber-500/10 px-3.5 py-2.5 text-xs text-amber-900 dark:text-amber-200'>
                      <div className='flex items-center gap-1.5 font-medium'>
                        <Icons.warning className='size-3.5 shrink-0' />
                        证据提示（仅提醒，不阻断人工结论保存）
                      </div>
                      <ul className='mt-1 list-disc space-y-0.5 pl-5 text-[11px]'>
                        {allWarnings.map((w) => (
                          <li key={w}>{WARNING_LABELS[w] || w}</li>
                        ))}
                      </ul>
                    </div>
                  ) : null}
                </div>
              ) : null}

              <ResearchBatchFetchPanel
                open={batchFetchOpen}
                preset={batchFetchPreset}
                marketplace={marketplace}
                researchId={detail.record.id}
                subjects={batchSubjects}
                onFetchAmazonToBackend={(params) =>
                  mutations.fetchProductFromAmazon.mutateAsync(params)
                }
                onConfirmAmazonDiffs={(params) =>
                  mutations.confirmAmazonProductDiffs.mutateAsync(params)
                }
                onImportMonthlyCsv={
                  onImportCsvFile ? (file) => onImportCsvFile('product_monthly', file) : undefined
                }
                onRemoveCompetitor={handleRemoveCompetitorStrict}
                onReplaceCompetitor={handleReplaceCompetitor}
                onClose={() => setBatchFetchOpen(false)}
              />

              {amazonSyncResult ? (
                <div className='mb-5'>
                  <AmazonFieldSyncCard
                    fetchResult={{
                      asinLabel: amazonSyncAsin,
                      filledFields: amazonSyncResult.filledFields || [],
                      unchangedFields: amazonSyncResult.unchangedFields || [],
                      pendingDiffs: amazonSyncResult.pendingDiffs || [],
                      unavailableFields: amazonSyncResult.unavailableFields || [],
                      confirmToken: amazonSyncResult.confirmToken || '',
                      warnings: amazonSyncResult.warnings || []
                    }}
                    confirming={mutations.confirmAmazonProductDiffs.isPending}
                    onConfirm={async (confirmToken, selectedFields) => {
                      const res = await mutations.confirmAmazonProductDiffs.mutateAsync({
                        marketplace,
                        researchId: detail.record.id,
                        asin: amazonSyncAsin,
                        confirmToken,
                        selectedFields
                      });
                      return {
                        appliedFields: res.appliedFields || [],
                        skippedFields: res.skippedFields || [],
                        staleDiffs: res.staleDiffs || [],
                        nextConfirmToken: res.nextConfirmToken || '',
                        conflict: Boolean(res.conflict)
                      };
                    }}
                    onDismiss={() => {
                      setAmazonSyncResult(null);
                      setAmazonSyncAsin('');
                    }}
                  />
                </div>
              ) : null}

              {/* Tab 1: Overview & Sales Trend */}
              <div
                ref={(el) => {
                  panelRefs.current.overview = el;
                }}
                role='tabpanel'
                aria-labelledby={`${tabBaseId}-tab-overview`}
                hidden={hiddenAttr('overview')}
              >
                <div className='space-y-5'>
                  {/* Section 1: Target & Upstream Summary */}
                  {(() => {
                    const currentProduct = activeSubject?.product || detail.product;
                    const isPrimarySubject = !activeSubject || activeSubject.isPrimary;
                    return (
                      <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
                        <div className='rounded-lg border p-3 text-xs'>
                          <div className='text-muted-foreground'>
                            {isPrimarySubject
                              ? '目标售价'
                              : `当前主体售价（${activeSubject.roleLabel}）`}
                          </div>
                          <div className='mt-1 text-base font-semibold'>
                            {formatMinorUSD(currentProduct.priceMinor)}
                          </div>
                          <div className='mt-1 text-[11px] text-muted-foreground'>
                            价格更新：{formatDateTimeShort(currentProduct.priceAsOf)}
                          </div>
                        </div>
                        <div className='rounded-lg border p-3 text-xs'>
                          <div className='text-muted-foreground'>评分 / 评论 / 履约</div>
                          <div className='mt-1 text-base font-semibold'>
                            {formatRating(currentProduct.ratingHundredths)} ·{' '}
                            {formatInteger(currentProduct.reviewCount)}
                          </div>
                          <div className='mt-1 text-[11px] text-muted-foreground'>
                            {currentProduct.fulfillment || '暂无履约'} · 上架{' '}
                            {currentProduct.launchDate || '暂无'}
                          </div>
                        </div>
                        <div className='rounded-lg border p-3 text-xs'>
                          <div className='text-muted-foreground'>上游初筛状态（只读）</div>
                          <div className='mt-1 text-base font-semibold'>
                            {detail.upstream.matched
                              ? UPSTREAM_STATUS_LABELS[detail.upstream.manualStatus || ''] ||
                                '已关联初筛'
                              : '未关联初筛'}
                          </div>
                          <div className='mt-1 text-[11px] text-muted-foreground'>
                            父 ASIN：{currentProduct.parentAsin || '暂无'}
                          </div>
                        </div>
                        <div className='rounded-lg border p-3 text-xs'>
                          <div className='text-muted-foreground'>上游毛利率 / 单件利润</div>
                          <div className='mt-1 text-base font-semibold'>
                            {formatBpPercent(detail.upstream.profitMarginBp)} /{' '}
                            {formatMinorUSD(detail.upstream.unitProfitMinor)}
                          </div>
                          <div className='mt-1 text-[11px] text-muted-foreground'>
                            测算时间：{formatDateTimeShort(detail.upstream.calculatedAt)}
                          </div>
                        </div>
                      </div>
                    );
                  })()}

                  {/* Section 2: Sales & Price Trend */}
                  <section className='space-y-4 rounded-2xl border border-border/80 bg-card p-5 shadow-sm'>
                    <div className='flex flex-wrap items-center justify-between gap-2'>
                      <div className='flex flex-wrap items-center gap-2'>
                        <div>
                          <h3 className='text-base font-bold tracking-tight'>
                            历史销量与价格 / 销售额走势
                          </h3>
                          <p className='mt-1 text-xs leading-relaxed text-muted-foreground'>
                            按月核验长期销量、季节性峰谷与成交变化 · 截至 {detail.endMonth}
                          </p>
                        </div>
                        {(activeSubject?.product || detail.product).launchDate ? (
                          <span className='rounded-md border border-teal-600/20 bg-teal-500/10 px-2 py-0.5 text-[11px] font-medium text-teal-800 dark:border-teal-400/25 dark:bg-teal-400/15 dark:text-teal-300'>
                            上架日期：{(activeSubject?.product || detail.product).launchDate}
                            （上架前无数据属正常）
                          </span>
                        ) : null}
                      </div>
                      <div className='flex flex-wrap items-center gap-2'>
                        <ExtensionSlot
                          slot='research-product-monthly'
                          asin={(activeSubject?.product || detail.product).asin}
                          marketplace={marketplace}
                          researchId={detail.record.id}
                          label={
                            !activeSubject || activeSubject.isPrimary
                              ? '同步销量走势'
                              : '同步当前主体销量'
                          }
                          busy={
                            monthlySyncingKey ===
                            `product_monthly:${(activeSubject?.product || detail.product).asin}`
                          }
                          disabled={monthlySyncingKey !== ''}
                          onAction={() =>
                            void handleSyncSellerSpriteMonthly(
                              'product_monthly',
                              (activeSubject?.product || detail.product).asin
                            )
                          }
                        />
                        {subjectPool.length > 1 ? (
                          <ExtensionSlot
                            slot='research-product-monthly'
                            asin={detail.product.asin}
                            marketplace={marketplace}
                            researchId={detail.record.id}
                            label={`批量同步全部销量 (${subjectPool.length})`}
                            busy={false}
                            disabled={monthlySyncingKey !== ''}
                            onAction={() => openBatchFetch('monthly')}
                          />
                        ) : null}
                        <div className='inline-flex shrink-0 rounded-xl border border-border/60 bg-muted/60 p-1 text-xs'>
                          {([12, 24, 60] as const).map((r) => (
                            <button
                              key={r}
                              type='button'
                              aria-pressed={chartRange === r}
                              onClick={() => setChartRange(r)}
                              className={cn(
                                'min-h-8 rounded-lg px-3 py-1.5 transition-colors',
                                chartRange === r
                                  ? 'bg-card font-semibold text-foreground shadow-sm'
                                  : 'text-muted-foreground hover:text-foreground'
                              )}
                            >
                              近 {r} 个月
                            </button>
                          ))}
                        </div>
                      </div>
                    </div>

                    {(activeSubject?.points || detail.points).length === 0 ? (
                      <div className='rounded-lg border border-amber-500/35 bg-amber-500/10 px-3.5 py-2.5 text-xs text-amber-950 dark:text-amber-200'>
                        当前单子体{' '}
                        <span className='font-mono font-semibold'>
                          {activeSubject?.asin || detail.record.targetAsin}
                        </span>{' '}
                        暂无任何月度销量数据（可能尚未同步，或该子体在卖家精灵全无销量记录）。
                      </div>
                    ) : null}

                    <SalesPriceChart
                      targetAsin={activeSubject?.asin || detail.record.targetAsin}
                      points={activeSubject?.points || detail.points}
                      endMonth={detail.endMonth}
                      range={chartRange}
                      launchDate={(activeSubject?.product || detail.product).launchDate}
                      yoyBp={(activeSubject?.stats12m || detail.stats12m).yoyBp}
                      peakValleyRatioBp={
                        chartRange === 24
                          ? (activeSubject?.stats24m || detail.stats24m).peakValleyRatioBp
                          : (activeSubject?.stats12m || detail.stats12m).peakValleyRatioBp
                      }
                      siblings={subjectPool
                        .filter((s) => {
                          const currentAsin = activeSubject?.asin || detail.record.targetAsin;
                          if (s.asin === currentAsin) return false;
                          const currentParent = (activeSubject?.product || detail.product)
                            .parentAsin;
                          return (
                            s.roleLabel === ROLE_LABELS.ROLE_SIBLING ||
                            (Boolean(currentParent) && s.product.parentAsin === currentParent)
                          );
                        })
                        .map((s) => ({
                          asin: s.asin,
                          title: s.product.title,
                          points: s.points
                        }))}
                    />
                  </section>
                </div>
              </div>

              {/* Tab 2: Keywords */}
              <div
                ref={(el) => {
                  panelRefs.current.keywords = el;
                }}
                role='tabpanel'
                aria-labelledby={`${tabBaseId}-tab-keywords`}
                hidden={hiddenAttr('keywords')}
              >
                <div className='space-y-5'>
                  {/* Section 3: Keywords (max 5) */}
                  <section className='space-y-4 rounded-2xl border border-border/80 bg-card p-5 shadow-sm'>
                    <div className='flex flex-wrap items-center justify-between gap-2'>
                      <div className='flex flex-wrap items-center gap-2'>
                        <h3 className='text-base font-bold tracking-tight'>
                          核心关键词搜索趋势（{detail.keywords.length} / 5）
                        </h3>
                        {detail.keywords.some((k) => k.points.length === 0) ? (
                          <div className='flex flex-wrap items-center gap-1.5'>
                            <span className='rounded bg-amber-500/15 px-2 py-0.5 text-[11px] font-medium text-amber-700 dark:text-amber-300'>
                              {detail.keywords.filter((k) => k.points.length === 0).length}{' '}
                              个关键词待导入月度数据
                            </span>
                            <ExtensionSlot
                              slot='research-keyword-monthly'
                              variant='link'
                              keyword={
                                detail.keywords.find((k) => k.points.length === 0)?.keyword.text ||
                                detail.product.asin
                              }
                              marketplace={marketplace}
                              researchId={detail.record.id}
                              label={`一键补齐待同步词 (${detail.keywords.filter((k) => k.points.length === 0).length})`}
                              busy={monthlySyncingKey === 'keyword_monthly:__pending__'}
                              disabled={monthlySyncingKey !== ''}
                              onAction={() => void handleSyncPendingKeywords()}
                            />
                          </div>
                        ) : null}
                      </div>
                      <div className='flex items-center gap-1.5'>
                        <div className='relative w-64'>
                          <input
                            type='text'
                            aria-label='搜索或添加核心关键词'
                            value={kwQuery}
                            onChange={(e) => setKwQuery(e.target.value)}
                            onKeyDown={(e) => {
                              if (e.key === 'Enter' && kwQuery.trim()) {
                                e.preventDefault();
                                void handleAttachKeyword(undefined, kwQuery);
                              }
                            }}
                            onPaste={(e) => {
                              const pasted = e.clipboardData.getData('text');
                              if (/[\r\n,，;；]/.test(pasted)) {
                                e.preventDefault();
                                setKwBatchText(pasted);
                                setKwBatchOpen(true);
                              }
                            }}
                            placeholder='输入关键词直接绑定，或直接粘贴多行...'
                            disabled={detail.keywords.length >= 5}
                            className='w-full rounded-md border bg-background px-2.5 py-1 text-xs'
                          />
                          {kwQuery.trim() && kwSearch.data ? (
                            <div className='absolute right-0 left-0 z-20 mt-1 max-h-52 overflow-y-auto rounded-md border bg-popover p-1 shadow-lg'>
                              {kwSearch.data.items.map((kw) => {
                                const already = detail.keywords.some((k) => k.keyword.id === kw.id);
                                return (
                                  <button
                                    key={kw.id}
                                    type='button'
                                    disabled={already || mutations.attachKeyword.isPending}
                                    onClick={() => void handleAttachKeyword(kw.id)}
                                    className='flex w-full items-center justify-between rounded px-2 py-1.5 text-left text-xs hover:bg-muted disabled:opacity-50'
                                  >
                                    <span className='truncate font-medium'>{kw.text}</span>
                                    <span className='ml-2 shrink-0 text-[11px] text-muted-foreground'>
                                      {already
                                        ? '已绑定'
                                        : kw.latestSearchVolume
                                          ? `搜 ${formatInteger(kw.latestSearchVolume)}`
                                          : '待导入数据 · 绑定'}
                                    </span>
                                  </button>
                                );
                              })}
                              {!kwSearch.data.items.some(
                                (k) => k.text.trim().toLowerCase() === kwQuery.trim().toLowerCase()
                              ) ? (
                                <button
                                  type='button'
                                  disabled={mutations.attachKeyword.isPending}
                                  onClick={() => void handleAttachKeyword(undefined, kwQuery)}
                                  className='flex w-full items-center justify-between rounded px-2 py-1.5 text-left text-xs font-medium text-primary hover:bg-muted disabled:opacity-50'
                                >
                                  <span className='truncate'>
                                    + 直接新建并绑定「{kwQuery.trim()}」
                                  </span>
                                  <span className='ml-2 shrink-0 text-[10px] text-muted-foreground'>
                                    稍后可补导入数据
                                  </span>
                                </button>
                              ) : null}
                            </div>
                          ) : null}
                        </div>
                        <button
                          type='button'
                          disabled={
                            !kwQuery.trim() ||
                            detail.keywords.length >= 5 ||
                            mutations.attachKeyword.isPending ||
                            kwBatchBusy
                          }
                          onClick={() => void handleAttachKeyword(undefined, kwQuery)}
                          className='rounded-md bg-primary px-2.5 py-1 text-xs font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50'
                        >
                          绑定
                        </button>
                        <ExtensionSlot
                          slot='research-keyword-monthly'
                          keyword={kwQuery.trim() || activeSubject?.asin || detail.product.asin}
                          marketplace={marketplace}
                          researchId={detail.record.id}
                          label={
                            kwQuery.trim()
                              ? '同步关键词趋势'
                              : subjectPool.length > 1
                                ? `同步全池关键词 (${subjectPool.length})`
                                : '同步关键词趋势'
                          }
                          busy={monthlySyncingKey.startsWith('keyword_monthly:')}
                          disabled={
                            monthlySyncingKey !== '' ||
                            (!kwQuery.trim() && subjectPool.length === 0)
                          }
                          onAction={() => {
                            if (kwQuery.trim()) {
                              void handleSyncSellerSpriteMonthly('keyword_monthly', kwQuery.trim());
                            } else {
                              void handleSyncPoolKeywordMonthly();
                            }
                          }}
                        />
                        <button
                          type='button'
                          disabled={detail.keywords.length >= 5 || kwBatchBusy}
                          onClick={() => setKwBatchOpen((v) => !v)}
                          className='rounded-md border px-2.5 py-1 text-xs font-medium hover:bg-muted disabled:opacity-50'
                        >
                          批量粘贴
                        </button>
                      </div>
                    </div>

                    {kwBatchOpen ? (
                      <div className='space-y-2 rounded-md border bg-muted/30 p-3'>
                        <div className='flex items-center justify-between text-xs'>
                          <span className='font-medium'>
                            批量绑定关键词（每行一个或逗号分隔，还可绑定{' '}
                            {Math.max(0, 5 - detail.keywords.length)} 个）
                          </span>
                          <button
                            type='button'
                            onClick={() => setKwBatchOpen(false)}
                            className='text-muted-foreground hover:text-foreground'
                          >
                            收起
                          </button>
                        </div>
                        <textarea
                          rows={5}
                          aria-label='批量添加核心关键词'
                          value={kwBatchText}
                          onChange={(e) => setKwBatchText(e.target.value)}
                          placeholder={
                            '每行粘贴一个关键词，例如：\npaper towels\nmicrofiber towel\nmicrofiber cleaning cloth\nkitchen towels\ndish towels'
                          }
                          className='w-full rounded-md border bg-background p-2 font-mono text-xs'
                        />
                        <div className='flex justify-end gap-2'>
                          <button
                            type='button'
                            disabled={kwBatchBusy}
                            onClick={() => {
                              setKwBatchText('');
                              setKwBatchOpen(false);
                            }}
                            className='rounded-md border px-2.5 py-1 text-xs hover:bg-muted'
                          >
                            取消
                          </button>
                          <button
                            type='button'
                            disabled={!kwBatchText.trim() || kwBatchBusy}
                            onClick={() => void handleBatchAttachKeywords(kwBatchText)}
                            className='inline-flex items-center gap-1 rounded-md bg-primary px-3 py-1 text-xs font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50'
                          >
                            {kwBatchBusy ? <Icons.spinner className='size-3 animate-spin' /> : null}
                            一键批量绑定
                          </button>
                        </div>
                      </div>
                    ) : null}

                    <KeywordTrendChart
                      keywords={detail.keywords}
                      endMonth={detail.endMonth}
                      months={chartRange}
                      busy={mutations.setKeywordVisibility.isPending}
                      onToggleVisible={(id, next) => void handleToggleKeywordVisible(id, next)}
                    />

                    {detail.keywords.length > 0 ? (
                      <div className='overflow-x-auto rounded-xl border'>
                        <table className='w-full min-w-[700px] text-left text-xs'>
                          <caption className='sr-only'>核心关键词搜索量与曲线管理</caption>
                          <thead className='border-b bg-muted/40 text-[11px] text-muted-foreground'>
                            <tr>
                              {[
                                '词序',
                                '核心关键词',
                                '最新月搜索量',
                                '近12月均搜',
                                '本品流量占比',
                                '曲线与排序'
                              ].map((title) => (
                                <th key={title} scope='col' className='px-3 py-2.5 font-medium'>
                                  {title}
                                </th>
                              ))}
                            </tr>
                          </thead>
                          <tbody className='divide-y'>
                            {detail.keywords.map((link, idx) => {
                              const recent = link.points.filter(
                                (p) =>
                                  p.month <= detail.endMonth &&
                                  buildMonthSlots(detail.endMonth, 12).includes(p.month) &&
                                  p.searchVolume !== undefined
                              );
                              const average = recent.length
                                ? Math.round(
                                    recent.reduce((sum, p) => sum + Number(p.searchVolume), 0) /
                                      recent.length
                                  )
                                : undefined;
                              return (
                                <tr
                                  key={link.keyword.id}
                                  className={cn(
                                    'hover:bg-muted/25',
                                    !link.visible && 'text-muted-foreground'
                                  )}
                                >
                                  <td className='px-3 py-3 font-mono text-muted-foreground'>
                                    #{idx + 1}
                                  </td>
                                  <th scope='row' className='px-3 py-3 font-medium'>
                                    <span className='inline-flex items-center gap-2'>
                                      <span
                                        className='size-2.5 shrink-0 rounded-full'
                                        style={{
                                          backgroundColor:
                                            KEYWORD_COLORS[idx % KEYWORD_COLORS.length]
                                        }}
                                      />
                                      {link.keyword.text}
                                    </span>
                                    <div className='mt-1 text-[10px] font-normal text-muted-foreground'>
                                      {link.points.length
                                        ? '已有 ' + link.points.length + ' 个月数据'
                                        : '待导入月度数据'}
                                    </div>
                                  </th>
                                  <td className='px-3 py-3 tabular-nums'>
                                    <div className='font-semibold'>
                                      {formatInteger(link.keyword.latestSearchVolume)}
                                    </div>
                                    <div className='mt-1 text-[10px] text-muted-foreground'>
                                      {link.keyword.latestMonth || '暂无月份'}
                                    </div>
                                  </td>
                                  <td className='px-3 py-3 tabular-nums'>
                                    {formatInteger(average)}
                                    <div className='mt-1 text-[10px] text-muted-foreground'>
                                      {recent.length}/12 有效月
                                    </div>
                                  </td>
                                  <td className='px-3 py-3 tabular-nums'>
                                    {formatBpPercent(link.trafficShareBp)}
                                  </td>
                                  <td className='px-3 py-3'>
                                    <div className='flex items-center gap-1.5'>
                                      <ExtensionSlot
                                        slot='research-keyword-monthly'
                                        variant='link'
                                        keyword={link.keyword.text}
                                        marketplace={marketplace}
                                        researchId={detail.record.id}
                                        busy={
                                          monthlySyncingKey ===
                                          `keyword_monthly:${link.keyword.text}`
                                        }
                                        disabled={monthlySyncingKey !== ''}
                                        onAction={() =>
                                          void handleSyncSellerSpriteMonthly(
                                            'keyword_monthly',
                                            link.keyword.text
                                          )
                                        }
                                      />
                                      <button
                                        type='button'
                                        aria-pressed={link.visible}
                                        disabled={mutations.setKeywordVisibility.isPending}
                                        onClick={() =>
                                          void handleToggleKeywordVisible(
                                            link.keyword.id,
                                            !link.visible
                                          )
                                        }
                                        className='min-h-7 rounded-md border px-2 text-[11px] hover:bg-muted disabled:opacity-40'
                                      >
                                        {link.visible ? '已显示' : '已隐藏'}
                                      </button>
                                      <button
                                        type='button'
                                        aria-label={'上移关键词 ' + link.keyword.text}
                                        disabled={idx === 0 || mutations.reorderKeywords.isPending}
                                        onClick={() => void handleMoveKeyword(idx, -1)}
                                        className='min-h-7 min-w-7 rounded-md border hover:bg-muted disabled:opacity-40'
                                      >
                                        ↑
                                      </button>
                                      <button
                                        type='button'
                                        aria-label={'下移关键词 ' + link.keyword.text}
                                        disabled={
                                          idx === detail.keywords.length - 1 ||
                                          mutations.reorderKeywords.isPending
                                        }
                                        onClick={() => void handleMoveKeyword(idx, 1)}
                                        className='min-h-7 min-w-7 rounded-md border hover:bg-muted disabled:opacity-40'
                                      >
                                        ↓
                                      </button>
                                      <button
                                        type='button'
                                        disabled={mutations.removeKeyword.isPending}
                                        onClick={() => void handleRemoveKeyword(link.keyword.id)}
                                        className='min-h-7 rounded-md px-2 text-[11px] text-destructive hover:bg-destructive/10 disabled:opacity-40'
                                      >
                                        移除
                                      </button>
                                    </div>
                                  </td>
                                </tr>
                              );
                            })}
                          </tbody>
                        </table>
                      </div>
                    ) : null}
                  </section>
                </div>
              </div>

              {/* Tab 3: Competitors */}
              <div
                ref={(el) => {
                  panelRefs.current.competitors = el;
                }}
                role='tabpanel'
                aria-labelledby={`${tabBaseId}-tab-competitors`}
                hidden={hiddenAttr('competitors')}
              >
                <div className='space-y-5'>
                  {/* Section 4: Competitors (max 50) */}
                  <section className='space-y-3 rounded-lg border p-4'>
                    <div className='flex flex-wrap items-center justify-between gap-2'>
                      <div>
                        <h3 className='text-sm font-semibold'>
                          竞品对比（{detail.competitors.length} / 50）
                        </h3>
                        <div className='mt-0.5 text-xs text-muted-foreground'>
                          选中竞品均价：{formatMinorUSD(detail.comparison.competitorAvgPriceMinor)}
                          （有效价格样本 {detail.comparison.effectivePriceCount}） · 价格差：
                          {formatBpPercent(detail.comparison.priceGapBp, true)}
                        </div>
                      </div>
                      <div className='flex flex-wrap items-center gap-1.5'>
                        <button
                          type='button'
                          disabled={
                            mutations.batchSetCompetitors.isPending ||
                            detail.competitors.length >= 50
                          }
                          onClick={() => setCompPickerOpen(true)}
                          className='inline-flex items-center gap-1 rounded-md border border-primary/40 bg-primary/10 px-2.5 py-1 text-xs font-medium text-primary hover:bg-primary/15 disabled:opacity-50'
                        >
                          <Icons.search className='size-3.5' />
                          从商品库挑选
                        </button>
                        <input
                          type='text'
                          aria-label='竞品 ASIN'
                          value={compAsin}
                          onChange={(e) => setCompAsin(e.target.value)}
                          placeholder='输入竞品 ASIN'
                          className='w-32 rounded-md border bg-background px-2 py-1 font-mono text-xs'
                        />
                        <select
                          aria-label='竞品角色'
                          value={compRole}
                          onChange={(e) => setCompRole(e.target.value as CompetitorRole)}
                          className='rounded-md border bg-background px-2 py-1 text-xs'
                        >
                          {ROLE_ORDER.map((r) => (
                            <option key={r} value={r}>
                              {ROLE_LABELS[r]}
                            </option>
                          ))}
                        </select>
                        <button
                          type='button'
                          disabled={
                            mutations.setCompetitor.isPending || detail.competitors.length >= 50
                          }
                          onClick={() => void handleAddCompetitor()}
                          className='rounded-md bg-primary px-2.5 py-1 text-xs font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50'
                        >
                          添加
                        </button>
                      </div>
                    </div>

                    <div
                      tabIndex={0}
                      role='region'
                      aria-label='竞品对比表'
                      className='overflow-x-auto rounded-md border'
                    >
                      <table className='w-full min-w-[680px] border-collapse text-left text-xs'>
                        <thead className='bg-muted text-muted-foreground'>
                          <tr>
                            <th className='px-2.5 py-2 font-medium'>纳入均价</th>
                            <th className='px-2.5 py-2 font-medium'>ASIN / 标题</th>
                            <th className='px-2.5 py-2 font-medium'>角色</th>
                            <th className='px-2.5 py-2 font-medium'>售价</th>
                            <th className='px-2.5 py-2 font-medium'>评分/评论</th>
                            <th className='px-2.5 py-2 font-medium'>月均销量</th>
                            <th className='px-2.5 py-2 font-medium'>趋势</th>
                            <th className='px-2.5 py-2 font-medium'>操作</th>
                          </tr>
                        </thead>
                        <tbody className='divide-y'>
                          {detail.competitors.length === 0 ? (
                            <tr>
                              <td
                                colSpan={8}
                                className='px-3 py-6 text-center text-muted-foreground'
                              >
                                暂无竞品，请输入竞品 ASIN 添加。
                              </td>
                            </tr>
                          ) : (
                            detail.competitors.map((comp) => {
                              const sameParent =
                                Boolean(detail.product.parentAsin) &&
                                detail.product.parentAsin === comp.product.parentAsin;
                              const isCurrentSubject = activeSubject?.asin === comp.product.asin;
                              return (
                                <tr
                                  key={comp.product.asin}
                                  className={cn(
                                    'hover:bg-muted/30',
                                    isCurrentSubject && 'bg-primary/[0.04]'
                                  )}
                                >
                                  <td className='px-2.5 py-2'>
                                    <input
                                      type='checkbox'
                                      aria-label={'选择竞品 ' + comp.product.asin}
                                      checked={comp.selected}
                                      disabled={mutations.setCompetitor.isPending}
                                      onChange={(e) =>
                                        void handleToggleCompetitorSelected(
                                          comp.product.asin,
                                          comp.role,
                                          e.target.checked
                                        )
                                      }
                                    />
                                  </td>
                                  <td className='px-2.5 py-2'>
                                    <div className='flex items-center gap-1.5 font-mono font-medium'>
                                      <span>{comp.product.asin}</span>
                                      {sameParent ? (
                                        <span className='rounded bg-amber-500/15 px-1 py-0.5 font-sans text-[10px] text-amber-700 dark:text-amber-300'>
                                          同父ASIN
                                        </span>
                                      ) : null}
                                    </div>
                                    {(() => {
                                      const primaryTitle =
                                        comp.product.titleZh ||
                                        comp.product.title ||
                                        comp.product.titleEn ||
                                        '暂无标题';
                                      const secondaryEn =
                                        comp.product.titleEn &&
                                        comp.product.titleEn.trim() !== primaryTitle.trim()
                                          ? comp.product.titleEn
                                          : '';
                                      return (
                                        <>
                                          <div
                                            className='max-w-[200px] truncate text-[11px] text-muted-foreground'
                                            title={primaryTitle}
                                          >
                                            {primaryTitle}
                                          </div>
                                          {secondaryEn ? (
                                            <div
                                              className='max-w-[200px] truncate text-[10px] text-muted-foreground/80'
                                              title={secondaryEn}
                                            >
                                              {secondaryEn}
                                            </div>
                                          ) : null}
                                        </>
                                      );
                                    })()}
                                  </td>
                                  <td className='px-2.5 py-2'>
                                    <select
                                      value={comp.role}
                                      disabled={mutations.setCompetitor.isPending}
                                      onChange={(e) =>
                                        void handleChangeCompetitorRole(
                                          comp.product.asin,
                                          e.target.value as CompetitorRole,
                                          comp.selected
                                        )
                                      }
                                      className='rounded border bg-background px-1.5 py-0.5 text-[11px]'
                                    >
                                      {ROLE_ORDER.map((r) => (
                                        <option key={r} value={r}>
                                          {ROLE_LABELS[r]}
                                        </option>
                                      ))}
                                    </select>
                                  </td>
                                  <td className='px-2.5 py-2'>
                                    <div>{formatMinorUSD(comp.product.priceMinor)}</div>
                                    <div className='text-[10px] text-muted-foreground'>
                                      {formatDateTimeShort(comp.product.priceAsOf)}
                                    </div>
                                  </td>
                                  <td className='px-2.5 py-2'>
                                    {formatRating(comp.product.ratingHundredths)} /{' '}
                                    {formatInteger(comp.product.reviewCount)}
                                  </td>
                                  <td className='px-2.5 py-2'>
                                    {comp.stats.avgMonthlySalesLowerBound ? '≥ ' : ''}
                                    {formatInteger(comp.stats.avgMonthlySales)}
                                  </td>
                                  <td className='px-2.5 py-2'>{TREND_LABELS[comp.stats.trend]}</td>
                                  <td className='px-2.5 py-2'>
                                    <div className='flex items-center gap-2'>
                                      {isCurrentSubject ? (
                                        <span className='rounded bg-primary/10 px-1.5 py-0.5 text-[10px] font-medium text-primary'>
                                          当前主体
                                        </span>
                                      ) : (
                                        <button
                                          type='button'
                                          onClick={() => {
                                            setActiveAsin(comp.product.asin);
                                            selectTab('overview');
                                          }}
                                          className='text-primary hover:underline'
                                        >
                                          切为主体
                                        </button>
                                      )}
                                      <ExtensionSlot
                                        slot='research-product-profile'
                                        variant='link'
                                        asin={comp.product.asin}
                                        marketplace={marketplace}
                                        researchId={detail.record.id}
                                        busy={amazonFetchingAsin === comp.product.asin}
                                        disabled={amazonFetchingAsin !== ''}
                                        onAction={() =>
                                          void handleFetchAmazonProduct(comp.product.asin)
                                        }
                                      />
                                      <button
                                        type='button'
                                        disabled={mutations.removeCompetitor.isPending}
                                        onClick={() =>
                                          void handleRemoveCompetitor(comp.product.asin)
                                        }
                                        className='text-destructive hover:underline'
                                      >
                                        移除
                                      </button>
                                    </div>
                                  </td>
                                </tr>
                              );
                            })
                          )}
                        </tbody>
                      </table>
                    </div>
                  </section>
                </div>
              </div>

              {/* Tab 4: Reviews */}
              <div
                ref={(el) => {
                  panelRefs.current.reviews = el;
                }}
                role='tabpanel'
                aria-labelledby={`${tabBaseId}-tab-reviews`}
                hidden={hiddenAttr('reviews')}
              >
                <div className='space-y-5'>
                  {/* Section 4.2: Competitor Review Analysis (Pain Points & Delight Points) */}
                  <ResearchReviewSection
                    marketplace={marketplace}
                    researchId={detail.record.id}
                    recordVersion={detail.record.version}
                    insights={detail.reviewInsights || []}
                    activeAsin={activeSubject?.asin}
                    competitorOptions={[
                      {
                        asin: detail.product.asin,
                        label: `${detail.product.asin}（目标商品）`
                      },
                      ...detail.competitors.map((c) => ({
                        asin: c.product.asin,
                        label: `${c.product.asin}（${ROLE_LABELS[c.role] || c.role}）`
                      }))
                    ]}
                    onSaveInsight={(params) => mutations.saveReviewInsight.mutateAsync(params)}
                    onDeleteInsight={(params) => mutations.deleteReviewInsight.mutateAsync(params)}
                    onFetchReviews={(params) => handleFetchReviews(params)}
                    onConfirmReviewDiffs={(params) =>
                      mutations.confirmAmazonReviewDiffs.mutateAsync(params)
                    }
                    isSaving={mutations.saveReviewInsight.isPending}
                    isDeleting={mutations.deleteReviewInsight.isPending}
                    isFetchingReviews={mutations.fetchReviewsFromAmazon.isPending}
                    isConfirmingReviewDiffs={mutations.confirmAmazonReviewDiffs.isPending}
                    onConflict={(err) =>
                      setConflictBanner({
                        message: err.message,
                        currentVersion: err.currentVersion
                      })
                    }
                  />
                </div>
              </div>

              {/* Tab 5: Profit & Cost Calculator */}
              <div
                ref={(el) => {
                  panelRefs.current.profit = el;
                }}
                role='tabpanel'
                aria-labelledby={`${tabBaseId}-tab-profit`}
                hidden={hiddenAttr('profit')}
              >
                <div className='space-y-5'>
                  {/* Section 4.5: Detailed Profit, Packaging & First-Leg Cost Calculator */}
                  <ResearchCostPlanSection
                    marketplace={marketplace}
                    researchId={detail.record.id}
                    recordVersion={detail.record.version}
                    defaultSellPriceUsd={
                      (activeSubject?.product || detail.product).priceMinor
                        ? Number((activeSubject?.product || detail.product).priceMinor) / 100
                        : undefined
                    }
                    plans={detail.costPlans || []}
                    onSavePlan={(params) => mutations.saveCostPlan.mutateAsync(params)}
                    onDeletePlan={(params) => mutations.deleteCostPlan.mutateAsync(params)}
                    onSetActivePlan={(params) => mutations.setActiveCostPlan.mutateAsync(params)}
                    isSaving={mutations.saveCostPlan.isPending}
                    isDeleting={mutations.deleteCostPlan.isPending}
                    isSettingActive={mutations.setActiveCostPlan.isPending}
                    onConflict={(err) =>
                      setConflictBanner({
                        message: err.message,
                        currentVersion: err.currentVersion
                      })
                    }
                  />
                </div>
              </div>

              {/* Tab 6: Conclusion & Audit Logs */}
              <div
                ref={(el) => {
                  panelRefs.current.conclusion = el;
                }}
                role='tabpanel'
                aria-labelledby={`${tabBaseId}-tab-conclusion`}
                hidden={hiddenAttr('conclusion')}
              >
                <div className='space-y-5'>
                  {/* Section 5: Manual Conclusion (Optimistic Lock) */}
                  <section className='space-y-3 rounded-lg border p-4'>
                    <div className='flex flex-wrap items-center justify-between gap-2'>
                      <h3 className='text-sm font-semibold'>人工调研结论</h3>
                      <span className='text-[11px] text-muted-foreground'>
                        上次结论时间：{formatDateTimeShort(detail.record.lastConcludedAt)}
                      </span>
                    </div>

                    {conflictBanner ? (
                      <div className='flex flex-wrap items-center justify-between gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-900 dark:text-amber-200'>
                        <span>
                          {conflictBanner.message}
                          {conflictBanner.currentVersion
                            ? `（最新版本号 v${conflictBanner.currentVersion}）`
                            : ''}
                        </span>
                        <button
                          type='button'
                          onClick={() => {
                            setConflictBanner(null);
                            void detailQuery.refetch();
                          }}
                          className='rounded border bg-background px-2.5 py-1 text-[11px] font-medium hover:bg-muted'
                        >
                          刷新最新数据（保留草稿）
                        </button>
                      </div>
                    ) : null}

                    <div className='flex flex-wrap gap-2'>
                      {STATUS_ORDER.map((st) => (
                        <button
                          key={st}
                          type='button'
                          aria-pressed={statusDraft === st}
                          onClick={() => setStatusDraft(st)}
                          className={cn(
                            'rounded-md border px-3 py-1.5 text-xs font-medium transition-colors',
                            statusDraft === st
                              ? 'border-primary bg-primary text-primary-foreground'
                              : 'hover:bg-muted'
                          )}
                        >
                          {STATUS_LABELS[st]}
                        </button>
                      ))}
                    </div>

                    <div className='grid gap-3 md:grid-cols-3'>
                      <label className='space-y-1 text-xs'>
                        <span className='font-medium'>趋势判断</span>
                        <textarea
                          rows={3}
                          aria-label='趋势判断'
                          value={noteTrend}
                          onChange={(e) => setNoteTrend(e.target.value)}
                          placeholder='记录销量季节性、同比增长与生命周期判断（清空并保存可清除）'
                          className='w-full rounded-md border bg-background p-2 text-xs'
                        />
                      </label>
                      <label className='space-y-1 text-xs'>
                        <span className='font-medium'>差异化判断</span>
                        <textarea
                          rows={3}
                          aria-label='差异化判断'
                          value={noteDiff}
                          onChange={(e) => setNoteDiff(e.target.value)}
                          placeholder='记录与头部竞品在功能、价格带、评论痛点上的差异化机会'
                          className='w-full rounded-md border bg-background p-2 text-xs'
                        />
                      </label>
                      <label className='space-y-1 text-xs'>
                        <span className='font-medium'>综合结论</span>
                        <textarea
                          rows={3}
                          aria-label='综合结论'
                          value={noteSummary}
                          onChange={(e) => setNoteSummary(e.target.value)}
                          placeholder='总结是否立项、目标定价与下一步动作'
                          className='w-full rounded-md border bg-background p-2 text-xs'
                        />
                      </label>
                    </div>

                    <div className='flex items-center justify-between'>
                      <span className='text-[11px] text-muted-foreground'>
                        {isConclusionDirty ? '有未保存的修改' : '与服务端一致'}
                      </span>
                      <button
                        type='button'
                        disabled={mutations.saveConclusion.isPending}
                        onClick={() => void handleSaveConclusion()}
                        className='inline-flex items-center gap-1.5 rounded-md bg-primary px-4 py-1.5 text-xs font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50'
                      >
                        {mutations.saveConclusion.isPending ? (
                          <Icons.spinner className='size-3.5 animate-spin' />
                        ) : (
                          <Icons.check className='size-3.5' />
                        )}
                        保存人工结论
                      </button>
                    </div>
                  </section>

                  {/* Section 6: Audit Log Timeline */}
                  <section className='space-y-2 rounded-lg border p-4'>
                    <h3 className='text-sm font-semibold'>操作审计日志</h3>
                    {allLogs.length === 0 ? (
                      <div className='text-xs text-muted-foreground'>暂无操作记录。</div>
                    ) : (
                      <div className='divide-y text-xs'>
                        {allLogs.map((log) => (
                          <div
                            key={log.id}
                            className='flex flex-wrap items-center justify-between gap-2 py-2'
                          >
                            <div>
                              <span className='font-medium'>
                                {COMMAND_LABELS[log.commandType] || log.commandType}
                              </span>
                              <span className='ml-2 text-muted-foreground'>
                                by {log.actorDisplayName} · v{log.resultVersion}
                              </span>
                            </div>
                            <span className='text-[11px] text-muted-foreground'>
                              {formatDateTimeShort(log.createdAt)}
                            </span>
                          </div>
                        ))}
                      </div>
                    )}
                    {allLogs.length >= 10 && logsCursor !== '' ? (
                      <button
                        type='button'
                        disabled={loadingLogs}
                        onClick={() => void handleLoadMoreLogs()}
                        className='text-xs font-medium text-primary hover:underline disabled:opacity-50'
                      >
                        {loadingLogs ? '加载中...' : '加载更多历史日志'}
                      </button>
                    ) : null}
                  </section>
                </div>
              </div>
            </>
          ) : null}
        </div>
      </div>
      {detail ? (
        <ResearchCompetitorPickerDialog
          open={compPickerOpen}
          marketplace={marketplace}
          targetAsin={detail.record.targetAsin}
          targetParentAsin={detail.product.parentAsin}
          targetCategoryPath={detail.upstream.categoryPath}
          existingCompetitors={detail.competitors}
          submitting={mutations.batchSetCompetitors.isPending}
          onClose={() => setCompPickerOpen(false)}
          onConfirm={handleBatchAddCompetitors}
        />
      ) : null}
    </dialog>
  );
}
