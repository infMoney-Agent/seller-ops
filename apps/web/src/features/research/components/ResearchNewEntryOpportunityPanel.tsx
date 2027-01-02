'use client';

/* oxlint-disable jsx-a11y/no-noninteractive-tabindex -- Named scroll regions require keyboard scrolling. */

import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import { Icons } from '@/components/icons';
import ProductIdentity, { AsinHeaderCopyButton } from '@/components/product/ProductIdentity';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import {
  DEFAULT_MAX_AGE_MONTHS,
  DEFAULT_SALES_TARGET,
  LOW_REVIEW_THRESHOLD,
  computeAverageNumber,
  computeNewEntryOpportunity,
  filterNewEntryItems,
  type NewEntryFilterKey,
  type NewEntryItem,
  type NewEntryStatus,
  type SuspectedNewEntryItem
} from '../new-entry-opportunity';
import { formatInteger, formatMinorUSD, type CompetitorItem } from '../types';

export const AGE_MONTH_OPTIONS = [3, 6, 9, 12, 18, 24] as const;

const STATUS_META: Record<
  NewEntryStatus,
  { label: string; dotColor: string; ringColor: string; sparkColor: string }
> = {
  consecutive: {
    label: '连续达标',
    dotColor: '#059669',
    ringColor: 'rgba(5, 150, 105, 0.25)',
    sparkColor: '#2563eb'
  },
  current_only: {
    label: '仅本月达标',
    dotColor: '#2563eb',
    ringColor: 'rgba(37, 99, 235, 0.25)',
    sparkColor: '#2563eb'
  },
  not_reached: {
    label: '本月未达标',
    dotColor: '#94a3b8',
    ringColor: 'rgba(148, 163, 184, 0.28)',
    sparkColor: '#94a3b8'
  }
};

const FILTER_OPTIONS: Array<{ value: NewEntryFilterKey; label: string }> = [
  { value: 'all', label: '全部新品' },
  { value: 'current_reached', label: '本月达标' },
  { value: 'consecutive', label: '连续两个月达标' },
  { value: 'low_review', label: `评论少于 ${LOW_REVIEW_THRESHOLD} 且达标` },
  { value: 'not_reached', label: '本月未达标' }
];

export interface NewEntryFilterControlsProps {
  maxAgeMonths: number;
  salesTargetInput: string;
  onChangeMaxAgeMonths: (months: number) => void;
  onChangeSalesTargetInput: (raw: string) => void;
  onBlurSalesTargetInput: () => void;
  onReset: () => void;
  isDefault: boolean;
}

export function NewEntryFilterControls({
  maxAgeMonths,
  salesTargetInput,
  onChangeMaxAgeMonths,
  onChangeSalesTargetInput,
  onBlurSalesTargetInput,
  onReset,
  isDefault
}: NewEntryFilterControlsProps) {
  const ageId = useId();
  const targetId = useId();

  return (
    <div className='flex flex-wrap items-center gap-3 text-xs'>
      <div className='flex items-center gap-1.5'>
        <label htmlFor={ageId} className='text-muted-foreground'>
          上架时长
        </label>
        <select
          id={ageId}
          value={maxAgeMonths}
          onChange={(e) => onChangeMaxAgeMonths(Number(e.target.value))}
          className='h-8 rounded-md border bg-background px-2.5 text-xs font-medium text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/50'
        >
          {AGE_MONTH_OPTIONS.map((m) => (
            <option key={m} value={m}>
              ≤ {m} 个月
            </option>
          ))}
        </select>
      </div>

      <div className='flex items-center gap-1.5'>
        <label htmlFor={targetId} className='text-muted-foreground'>
          月销目标
        </label>
        <div className='flex items-center gap-1'>
          <input
            id={targetId}
            aria-label='月销目标（件）'
            type='number'
            min={1}
            step={50}
            inputMode='numeric'
            value={salesTargetInput}
            onChange={(e) => onChangeSalesTargetInput(e.target.value)}
            onBlur={onBlurSalesTargetInput}
            className='h-8 w-20 rounded-md border bg-background px-2.5 text-xs font-medium tabular-nums text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/50'
          />
          <span className='text-muted-foreground'>件</span>
        </div>
      </div>

      <button
        type='button'
        onClick={onReset}
        disabled={isDefault}
        className='text-xs font-medium text-primary hover:underline disabled:cursor-not-allowed disabled:text-muted-foreground/60 disabled:no-underline'
      >
        重置
      </button>
    </div>
  );
}

function computeNiceYMax(maxVal: number): { yMax: number; ticks: number[] } {
  const base = Math.max(maxVal, 100);
  const rawStep = base / 4;
  const magnitude = Math.pow(10, Math.floor(Math.log10(rawStep)));
  const residual = rawStep / magnitude;
  let niceUnit = 1;
  if (residual <= 1) niceUnit = 1;
  else if (residual <= 2) niceUnit = 2;
  else if (residual <= 2.5) niceUnit = 2.5;
  else if (residual <= 5) niceUnit = 5;
  else niceUnit = 10;
  const step = Math.max(10, Math.round(niceUnit * magnitude));
  const yMax = Math.ceil(base / step) * step;
  const ticks: number[] = [];
  for (let v = 0; v <= yMax; v += step) {
    ticks.push(v);
  }
  return { yMax, ticks };
}

function NewEntrySparkline({ item }: { item: NewEntryItem }) {
  const validPoints = item.sparkline
    .map((pt, idx) => ({ ...pt, idx }))
    .filter((pt): pt is typeof pt & { sales: number } => pt.sales !== null);

  if (validPoints.length === 0) {
    return <span className='text-[11px] text-muted-foreground'>暂无走势</span>;
  }

  const width = 92;
  const height = 24;
  const padX = 6;
  const padY = 4;
  const innerW = width - padX * 2;
  const innerH = height - padY * 2;
  const maxSales = Math.max(...validPoints.map((p) => p.sales), 1);
  const minSales = Math.min(...validPoints.map((p) => p.sales), 0);
  const span = Math.max(maxSales - minSales, 1);
  const totalSlots = Math.max(item.sparkline.length - 1, 1);

  const coords = validPoints.map((pt) => {
    const x = validPoints.length === 1 ? width / 2 : padX + (pt.idx / totalSlots) * innerW;
    const y = padY + innerH - ((pt.sales - minSales) / span) * innerH;
    return { x, y, month: pt.month, sales: pt.sales };
  });

  const strokeColor = STATUS_META[item.status].sparkColor;
  const polylinePoints = coords.map((c) => `${c.x.toFixed(1)},${c.y.toFixed(1)}`).join(' ');
  const summary = coords.map((c) => `${c.month}:${c.sales}`).join(', ');

  return (
    <svg
      width={width}
      height={height}
      viewBox={`0 0 ${width} ${height}`}
      role='img'
      aria-label={`近 6 月销量走势：${summary}`}
      className='overflow-visible'
    >
      {coords.length > 1 ? (
        <polyline
          fill='none'
          stroke={strokeColor}
          strokeWidth={1.75}
          strokeLinecap='round'
          strokeLinejoin='round'
          points={polylinePoints}
        />
      ) : null}
      {coords.map((c) => (
        <circle key={c.month} cx={c.x} cy={c.y} r={2.3} fill={strokeColor} />
      ))}
    </svg>
  );
}

interface ScatterChartProps {
  items: NewEntryItem[];
  maxAgeMonths: number;
  salesTarget: number;
  referenceMonthLabel: string;
  onViewTrend: (asin: string) => void;
}

function NewEntryScatterChart({
  items,
  maxAgeMonths,
  salesTarget,
  referenceMonthLabel,
  onViewTrend
}: ScatterChartProps) {
  const [hoveredAsin, setHoveredAsin] = useState<string | null>(null);

  const plotItems = useMemo(
    () =>
      items.filter(
        (item): item is NewEntryItem & { latestSales: number } => item.latestSales !== null
      ),
    [items]
  );

  const width = 560;
  const height = 228;
  const padLeft = 44;
  const padRight = 24;
  const padTop = 18;
  const padBottom = 32;
  const plotW = width - padLeft - padRight;
  const plotH = height - padTop - padBottom;

  const maxObservedSales = plotItems.reduce((acc, item) => Math.max(acc, item.latestSales), 0);
  const { yMax, ticks: yTicks } = useMemo(
    () => computeNiceYMax(Math.max(maxObservedSales * 1.12, salesTarget * 1.35)),
    [maxObservedSales, salesTarget]
  );

  const xTicks = useMemo(() => {
    const step = maxAgeMonths <= 8 ? 1 : maxAgeMonths <= 12 ? 2 : maxAgeMonths <= 18 ? 3 : 4;
    const out: number[] = [];
    for (let m = 1; m <= maxAgeMonths; m += step) {
      out.push(m);
    }
    if (out[out.length - 1] !== maxAgeMonths) {
      out.push(maxAgeMonths);
    }
    return out;
  }, [maxAgeMonths]);

  const toX = useCallback(
    (age: number) => {
      if (maxAgeMonths <= 1) return padLeft + plotW / 2;
      const clamped = Math.max(1, Math.min(maxAgeMonths, age));
      // Leave subtle horizontal padding inside plot so month 1 and maxAgeMonths dots never clip
      const innerPad = Math.min(28, plotW * 0.08);
      const usableW = Math.max(plotW - innerPad * 2, 1);
      return padLeft + innerPad + ((clamped - 1) / (maxAgeMonths - 1)) * usableW;
    },
    [maxAgeMonths, padLeft, plotW]
  );

  const toY = useCallback(
    (sales: number) => {
      const clamped = Math.max(0, Math.min(yMax, sales));
      return padTop + plotH - (clamped / Math.max(yMax, 1)) * plotH;
    },
    [padTop, plotH, yMax]
  );

  // Compute deterministic slight horizontal offset when points collide at identical (ageMonths, latestSales)
  const plottedDots = useMemo(() => {
    const buckets = new Map<string, number>();
    return plotItems.map((item) => {
      const key = `${item.ageMonths}-${Math.round(item.latestSales / 15)}`;
      const count = buckets.get(key) ?? 0;
      buckets.set(key, count + 1);
      const jitter = count === 0 ? 0 : (count % 2 === 1 ? 1 : -1) * Math.ceil(count / 2) * 8;
      const cx = Math.max(
        padLeft + 8,
        Math.min(width - padRight - 8, toX(item.ageMonths) + jitter)
      );
      const cy = toY(item.latestSales);
      return { item, cx, cy };
    });
  }, [plotItems, toX, toY]);

  const hoveredDot = useMemo(
    () => plottedDots.find((d) => d.item.asin === hoveredAsin) ?? null,
    [hoveredAsin, plottedDots]
  );

  const targetY = toY(salesTarget);

  return (
    <div className='relative'>
      <svg
        viewBox={`0 0 ${width} ${height}`}
        className='h-auto w-full select-none'
        role='img'
        aria-label='新品上架时长与月销量散点图'
      >
        {/* Horizontal grid lines & Y axis labels */}
        {yTicks.map((tick) => {
          const y = toY(tick);
          return (
            <g key={tick}>
              <line
                x1={padLeft}
                x2={width - padRight}
                y1={y}
                y2={y}
                className='stroke-border/70'
                strokeWidth={1}
              />
              <text
                x={padLeft - 8}
                y={y + 3.5}
                textAnchor='end'
                className='fill-muted-foreground text-[10px] tabular-nums'
              >
                {tick}
              </text>
            </g>
          );
        })}

        {/* Dashed target sales line */}
        <line
          x1={padLeft}
          x2={width - padRight}
          y1={targetY}
          y2={targetY}
          stroke='#2563eb'
          strokeOpacity={0.7}
          strokeWidth={1.25}
          strokeDasharray='4 4'
        />
        <text
          x={width - padRight}
          y={Math.max(padTop + 10, targetY - 6)}
          textAnchor='end'
          className='fill-blue-600 text-[10px] font-medium dark:fill-blue-400'
        >
          目标 {formatInteger(salesTarget)}
        </text>

        {/* X axis ticks */}
        {xTicks.map((m) => {
          const x = toX(m);
          return (
            <text
              key={m}
              x={x}
              y={height - 10}
              textAnchor='middle'
              className='fill-muted-foreground text-[10px]'
            >
              {m}月
            </text>
          );
        })}

        {/* Scatter dots */}
        {plottedDots.map(({ item, cx, cy }) => {
          const meta = STATUS_META[item.status];
          const isHovered = hoveredAsin === item.asin;
          return (
            <g
              key={item.asin}
              role='button'
              tabIndex={0}
              aria-label={`${item.displayName}（${item.asin}），上架 ${item.ageMonths} 个月，${referenceMonthLabel}销量 ${item.latestSales} 件，${meta.label}，点击查看走势`}
              className='cursor-pointer focus:outline-none'
              onMouseEnter={() => setHoveredAsin(item.asin)}
              onMouseLeave={() => setHoveredAsin((cur) => (cur === item.asin ? null : cur))}
              onFocus={() => setHoveredAsin(item.asin)}
              onBlur={() => setHoveredAsin((cur) => (cur === item.asin ? null : cur))}
              onClick={() => onViewTrend(item.asin)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault();
                  onViewTrend(item.asin);
                }
              }}
            >
              {isHovered ? <circle cx={cx} cy={cy} r={10.5} fill={meta.ringColor} /> : null}
              <circle
                cx={cx}
                cy={cy}
                r={isHovered ? 6.5 : 5.5}
                fill={meta.dotColor}
                stroke='var(--background)'
                strokeWidth={1.5}
              />
            </g>
          );
        })}
      </svg>

      {/* Hover / focus tooltip */}
      {hoveredDot ? (
        <div
          role='status'
          className='pointer-events-none absolute top-2 left-12 z-20 max-w-[240px] rounded-lg border bg-popover/95 px-2.5 py-2 text-[11px] text-popover-foreground shadow-md backdrop-blur-xs'
        >
          <div className='truncate font-semibold'>{hoveredDot.item.displayName}</div>
          <div className='font-mono text-[10px] text-muted-foreground'>{hoveredDot.item.asin}</div>
          <div className='mt-1 grid grid-cols-2 gap-x-3 gap-y-0.5 tabular-nums'>
            <span className='text-muted-foreground'>上架时长</span>
            <span className='text-right font-medium'>{hoveredDot.item.ageMonths} 个月</span>
            <span className='text-muted-foreground'>{referenceMonthLabel}销量</span>
            <span className='text-right font-semibold'>
              {hoveredDot.item.latestSalesLowerBound ? '≥ ' : ''}
              {formatInteger(hoveredDot.item.latestSales)} 件
            </span>
            <span className='text-muted-foreground'>月均销量</span>
            <span className='text-right font-medium'>
              {hoveredDot.item.avgMonthlySales !== null
                ? `${hoveredDot.item.avgMonthlySalesLowerBound ? '≥ ' : ''}${formatInteger(hoveredDot.item.avgMonthlySales)} 件`
                : '暂无'}
            </span>
            <span className='text-muted-foreground'>售价 / 评论</span>
            <span className='text-right'>
              {formatMinorUSD(hoveredDot.item.priceMinor)} /{' '}
              {hoveredDot.item.reviewCount !== null
                ? formatInteger(hoveredDot.item.reviewCount)
                : '暂无'}
            </span>
          </div>
          <div className='mt-1 text-[10px] text-primary'>点击查看完整走势 ›</div>
        </div>
      ) : null}

      {/* Legend */}
      <div className='mt-1 flex flex-wrap items-center justify-center gap-4 text-[11px] text-muted-foreground'>
        {(['consecutive', 'current_only', 'not_reached'] as const).map((key) => (
          <span key={key} className='inline-flex items-center gap-1.5'>
            <span
              className='inline-block size-2 rounded-full'
              style={{ backgroundColor: STATUS_META[key].dotColor }}
            />
            <span>{STATUS_META[key].label}</span>
          </span>
        ))}
      </div>
    </div>
  );
}

function SuspectedNewEntriesSection({
  items,
  marketplace,
  maxAgeMonths,
  referenceMonthLabel,
  missingLaunchDateAsins,
  onBackfillMissingLaunchDate,
  onViewTrend
}: {
  items: SuspectedNewEntryItem[];
  marketplace?: string;
  maxAgeMonths: number;
  referenceMonthLabel: string;
  missingLaunchDateAsins: string[];
  onBackfillMissingLaunchDate?: (asins: string[]) => void;
  onViewTrend: (asin: string) => void;
}) {
  const headingId = useId();
  const [sortState, setSortState] = useState<{
    key: 'price' | 'latestSales';
    dir: 'asc' | 'desc';
  } | null>(null);
  const [sortStatus, setSortStatus] = useState('');

  const sortedItems = useMemo(() => {
    if (!sortState) return items;
    const { key, dir } = sortState;
    const missingFallback = dir === 'asc' ? Infinity : -Infinity;
    const readMetric = (it: SuspectedNewEntryItem): number => {
      if (key === 'price') {
        const rawStr = it.priceMinor || it.latestAvgPriceMinor;
        const raw = rawStr ? Number(rawStr) : NaN;
        return Number.isFinite(raw) && raw > 0 ? raw : missingFallback;
      }
      return it.latestSales !== null ? it.latestSales : missingFallback;
    };
    return items.toSorted((a, b) => {
      const va = readMetric(a);
      const vb = readMetric(b);
      return dir === 'asc' ? va - vb : vb - va;
    });
  }, [items, sortState]);

  const handleToggleSort = (key: 'price' | 'latestSales', label: string) => {
    setSortState((prev) => {
      const nextDir: 'asc' | 'desc' =
        prev?.key === key
          ? prev.dir === 'asc'
            ? 'desc'
            : 'asc'
          : key === 'price'
            ? 'asc'
            : 'desc';
      setSortStatus(
        `已按${label}${nextDir === 'asc' ? '升序' : '降序'}排序，共 ${items.length} 款`
      );
      return { key, dir: nextDir };
    });
  };

  if (items.length === 0) return null;

  return (
    <section
      aria-labelledby={headingId}
      className='space-y-2.5 rounded-xl border border-amber-500/35 bg-amber-500/[0.04] p-4'
    >
      <div className='flex flex-wrap items-start justify-between gap-2'>
        <div className='space-y-0.5'>
          <div className='flex flex-wrap items-center gap-2'>
            <h4 id={headingId} className='text-sm font-semibold text-foreground'>
              疑似新品（缺上架日期，暂未计入上方统计）
            </h4>
            <span className='rounded-full bg-amber-500/15 px-2 py-0.5 text-[11px] font-medium text-amber-800 dark:text-amber-300'>
              {items.length} 款
            </span>
          </div>
          <p className='text-xs text-muted-foreground'>
            以下直接竞品缺少亚马逊上架日期，但月度记录最早仅出现在近 {maxAgeMonths}{' '}
            个月内；补齐上架日期后将自动纳入上方正式统计。
          </p>
        </div>
        {onBackfillMissingLaunchDate && missingLaunchDateAsins.length > 0 ? (
          <Button
            type='button'
            size='xs'
            variant='outline'
            onClick={() => onBackfillMissingLaunchDate(missingLaunchDateAsins)}
          >
            一键补齐缺失上架日期 ({missingLaunchDateAsins.length})
          </Button>
        ) : null}
      </div>

      <p role='status' className='sr-only'>
        {sortStatus}
      </p>
      <div
        tabIndex={0}
        role='region'
        aria-labelledby={headingId}
        className='overflow-x-auto rounded-lg border bg-card'
      >
        <table className='w-full min-w-[740px] border-separate border-spacing-0 text-left text-xs'>
          <thead className='sticky top-0 z-10 bg-muted text-muted-foreground [&_th]:bg-muted'>
            <tr>
              <th scope='col' className='border-b px-3 py-2 font-medium'>
                <span className='inline-flex items-center gap-1'>
                  <span>商品 / ASIN</span>
                  <AsinHeaderCopyButton allAsins={sortedItems.map((item) => item.asin)} />
                </span>
              </th>
              <th scope='col' className='border-b px-3 py-2 font-medium'>
                最早记录月（推算）
              </th>
              <th
                scope='col'
                aria-sort={
                  sortState?.key === 'price'
                    ? sortState.dir === 'asc'
                      ? 'ascending'
                      : 'descending'
                    : undefined
                }
                className='border-b p-0 font-medium'
              >
                {/* ui-guard-ignore: sortable table column header trigger */}
                <button
                  type='button'
                  onClick={() => handleToggleSort('price', '售价')}
                  className='inline-flex min-h-8 w-full items-center gap-1 px-3 py-2 text-left font-medium text-foreground hover:underline focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-ring'
                >
                  <span>售价</span>
                  <span aria-hidden='true' className='text-muted-foreground'>
                    {sortState?.key === 'price' ? (sortState.dir === 'asc' ? '↑' : '↓') : '↕'}
                  </span>
                </button>
              </th>
              <th scope='col' className='border-b px-3 py-2 font-medium'>
                评论数
              </th>
              <th
                scope='col'
                aria-sort={
                  sortState?.key === 'latestSales'
                    ? sortState.dir === 'asc'
                      ? 'ascending'
                      : 'descending'
                    : undefined
                }
                className='border-b p-0 font-medium'
              >
                {/* ui-guard-ignore: sortable table column header trigger */}
                <button
                  type='button'
                  onClick={() => handleToggleSort('latestSales', `${referenceMonthLabel}销量`)}
                  className='inline-flex min-h-8 w-full items-center gap-1 px-3 py-2 text-left font-medium text-foreground hover:underline focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-ring'
                >
                  <span>{referenceMonthLabel}销量</span>
                  <span aria-hidden='true' className='text-muted-foreground'>
                    {sortState?.key === 'latestSales' ? (sortState.dir === 'asc' ? '↑' : '↓') : '↕'}
                  </span>
                </button>
              </th>
              <th scope='col' className='border-b px-3 py-2 text-right font-medium'>
                操作
              </th>
            </tr>
          </thead>
          <tbody className='divide-y'>
            {sortedItems.map((item) => (
              <tr key={item.asin} className='hover:bg-muted/30'>
                <th
                  scope='row'
                  className='min-w-[260px] max-w-[320px] px-3 py-2.5 align-top font-normal'
                >
                  <ProductIdentity
                    variant='compact'
                    asin={item.asin}
                    marketplace={marketplace}
                    imageUrl={item.imageUrl}
                    titleZh={item.titleZh}
                    titleEn={item.titleEn}
                    title={item.title}
                    sellerRegion={item.sellerRegion}
                    sellerName={item.sellerName}
                    badges={
                      <>
                        <span className='inline-flex shrink-0 items-center rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-medium text-amber-800 dark:text-amber-300'>
                          疑似新品 · 缺上架日期
                        </span>
                        {!item.hasAnySales ? (
                          <span className='inline-flex shrink-0 items-center rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground'>
                            仅有价格记录
                          </span>
                        ) : null}
                        {item.mergedVariantCount > 1 ? (
                          <span className='rounded bg-muted px-1 py-0.5 font-sans text-[10px] text-muted-foreground'>
                            同父体合并 {item.mergedVariantCount} 款
                          </span>
                        ) : null}
                      </>
                    }
                  />
                </th>
                <td className='px-3 py-2.5 tabular-nums text-foreground'>
                  <div>{item.earliestMonth} 起</div>
                  <div className='text-[11px] text-muted-foreground'>
                    推算约 {item.inferredAgeMonths} 个月（共 {item.recordedMonthsCount} 期记录）
                  </div>
                </td>
                <td className='px-3 py-2.5 tabular-nums text-foreground'>
                  {formatMinorUSD(item.priceMinor || item.latestAvgPriceMinor)}
                </td>
                <td className='px-3 py-2.5 tabular-nums text-foreground'>
                  {item.reviewCount !== null ? formatInteger(item.reviewCount) : '暂无'}
                </td>
                <td className='px-3 py-2.5 tabular-nums text-foreground'>
                  {item.latestSales !== null
                    ? `${item.latestSalesLowerBound ? '≥ ' : ''}${formatInteger(item.latestSales)}`
                    : '暂无'}
                </td>
                <td className='px-3 py-2.5 text-right'>
                  <div className='inline-flex items-center justify-end gap-2'>
                    {onBackfillMissingLaunchDate ? (
                      <Button
                        type='button'
                        size='xs'
                        variant='outline'
                        onClick={() => onBackfillMissingLaunchDate([item.asin])}
                      >
                        补齐资料
                      </Button>
                    ) : null}
                    <Button
                      type='button'
                      size='xs'
                      variant='ghost'
                      onClick={() => onViewTrend(item.asin)}
                      className='text-blue-600 hover:text-blue-700 dark:text-blue-400'
                    >
                      <span>查看走势</span>
                      <Icons.chevronRight className='size-3.5' />
                    </Button>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  );
}

export interface ResearchNewEntryOpportunityPanelProps {
  competitors: CompetitorItem[];
  marketplace?: string;
  endMonth: string;
  maxAgeMonths: number;
  salesTarget: number;
  onExpandMaxAgeMonths?: (nextMonths: number) => void;
  onSwitchToCompetitorTable?: () => void;
  onBackfillMissingLaunchDate?: (asins: string[]) => void;
  onViewTrend: (asin: string) => void;
}

export function ResearchNewEntryOpportunityPanel({
  competitors,
  marketplace,
  endMonth,
  maxAgeMonths,
  salesTarget,
  onExpandMaxAgeMonths,
  onSwitchToCompetitorTable,
  onBackfillMissingLaunchDate,
  onViewTrend
}: ResearchNewEntryOpportunityPanelProps) {
  const [detailFilter, setDetailFilter] = useState<NewEntryFilterKey>('all');
  const [tableSort, setTableSort] = useState<{
    key: 'price' | 'latestSales' | 'avgMonthlySales';
    dir: 'asc' | 'desc';
  } | null>(null);
  const [tableSortStatus, setTableSortStatus] = useState('');
  const [methodologyOpen, setMethodologyOpen] = useState(false);
  const methodologyRef = useRef<HTMLDivElement>(null);
  const tableHeadingId = useId();
  const methodologyPanelId = useId();

  useEffect(() => {
    if (!methodologyOpen) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setMethodologyOpen(false);
    };
    const onPointerDown = (e: MouseEvent) => {
      if (methodologyRef.current && !methodologyRef.current.contains(e.target as Node)) {
        setMethodologyOpen(false);
      }
    };
    document.addEventListener('keydown', onKeyDown);
    document.addEventListener('mousedown', onPointerDown);
    return () => {
      document.removeEventListener('keydown', onKeyDown);
      document.removeEventListener('mousedown', onPointerDown);
    };
  }, [methodologyOpen]);

  const result = useMemo(
    () =>
      computeNewEntryOpportunity({
        competitors,
        endMonth,
        maxAgeMonths,
        salesTarget
      }),
    [competitors, endMonth, maxAgeMonths, salesTarget]
  );

  const filteredItems = useMemo(() => {
    const base = filterNewEntryItems(result.items, detailFilter);
    if (!tableSort) return base;
    const { key, dir } = tableSort;
    const missingFallback = dir === 'asc' ? Infinity : -Infinity;
    const readMetric = (it: NewEntryItem): number => {
      if (key === 'price') {
        const raw = it.priceMinor ? Number(it.priceMinor) : NaN;
        return Number.isFinite(raw) && raw > 0 ? raw : missingFallback;
      }
      if (key === 'latestSales') {
        return it.latestSales !== null ? it.latestSales : missingFallback;
      }
      return it.avgMonthlySales !== null ? it.avgMonthlySales : missingFallback;
    };
    return base.toSorted((a, b) => {
      const va = readMetric(a);
      const vb = readMetric(b);
      return dir === 'asc' ? va - vb : vb - va;
    });
  }, [result.items, detailFilter, tableSort]);

  const handleToggleTableSort = (
    key: 'price' | 'latestSales' | 'avgMonthlySales',
    label: string
  ) => {
    setTableSort((prev) => {
      const nextDir: 'asc' | 'desc' =
        prev?.key === key
          ? prev.dir === 'asc'
            ? 'desc'
            : 'asc'
          : key === 'price'
            ? 'asc'
            : 'desc';
      setTableSortStatus(
        `已按${label}${nextDir === 'asc' ? '升序' : '降序'}排序，共 ${filteredItems.length} 款`
      );
      return { key, dir: nextDir };
    });
  };

  const filteredAvgLatestSales = useMemo(
    () => computeAverageNumber(filteredItems.map((item) => item.latestSales)),
    [filteredItems]
  );

  const toggleKpiFilter = (key: NewEntryFilterKey) => {
    setDetailFilter((cur) => (cur === key ? 'all' : key));
  };

  if (result.totalNewProducts === 0) {
    return (
      <div className='space-y-4'>
        <div className='rounded-xl border border-dashed bg-muted/20 px-5 py-8 text-center'>
          <div className='text-sm font-semibold text-foreground'>
            暂无符合条件的新品样本（上架 ≤ {result.maxAgeMonths} 个月）
          </div>
          <p className='mx-auto mt-1.5 max-w-lg text-xs leading-relaxed text-muted-foreground'>
            当前调研池共有 {result.totalDirectSelected} 款已勾选「纳入均价」的直接竞品
            {result.dedupedParentCount < result.totalDirectSelected
              ? `（按父体去重后 ${result.dedupedParentCount} 款）`
              : ''}
            {result.missingLaunchDateCount > 0
              ? `，其中 ${result.missingLaunchDateCount} 款缺少上架日期暂无法纳入计算`
              : ''}
            。
          </p>
          <div className='mt-4 flex flex-wrap items-center justify-center gap-2'>
            {result.missingLaunchDateAsins.length > 0 && onBackfillMissingLaunchDate ? (
              <Button
                type='button'
                size='sm'
                onClick={() => onBackfillMissingLaunchDate(result.missingLaunchDateAsins)}
              >
                一键补齐缺失上架日期 ({result.missingLaunchDateAsins.length})
              </Button>
            ) : null}
            {result.maxAgeMonths < 12 && onExpandMaxAgeMonths ? (
              <Button
                type='button'
                size='sm'
                variant={
                  result.missingLaunchDateAsins.length > 0 && onBackfillMissingLaunchDate
                    ? 'outline'
                    : 'default'
                }
                onClick={() => onExpandMaxAgeMonths(12)}
              >
                放宽至 ≤ 12 个月
              </Button>
            ) : null}
            {onSwitchToCompetitorTable ? (
              <Button type='button' size='sm' variant='outline' onClick={onSwitchToCompetitorTable}>
                返回竞品对比补齐数据
              </Button>
            ) : null}
          </div>
        </div>

        <SuspectedNewEntriesSection
          items={result.suspectedNewItems}
          marketplace={marketplace}
          maxAgeMonths={result.maxAgeMonths}
          referenceMonthLabel={result.referenceMonthLabel}
          missingLaunchDateAsins={result.missingLaunchDateAsins}
          onBackfillMissingLaunchDate={onBackfillMissingLaunchDate}
          onViewTrend={onViewTrend}
        />
      </div>
    );
  }

  const kpiRows: Array<{
    key: NewEntryFilterKey;
    label: string;
    count: number;
    barClass: string;
  }> = [
    {
      key: 'current_reached',
      label: '本月达标',
      count: result.currentReachedCount,
      barClass: 'bg-blue-600 dark:bg-blue-500'
    },
    {
      key: 'consecutive',
      label: '连续两个月达标',
      count: result.consecutiveReachedCount,
      barClass: 'bg-emerald-600 dark:bg-emerald-500'
    },
    {
      key: 'low_review',
      label: `评论少于 ${LOW_REVIEW_THRESHOLD} 且达标`,
      count: result.lowReviewReachedCount,
      barClass: 'bg-sky-500 dark:bg-sky-400'
    }
  ];

  const rec = result.recommended;

  return (
    <div className='space-y-4'>
      {/* Hero Summary Banner */}
      <section className='rounded-xl border border-blue-200/80 bg-blue-50/70 px-4 py-3.5 dark:border-blue-500/25 dark:bg-blue-500/10'>
        <h3 className='text-[15px] font-semibold tracking-tight text-foreground'>
          {result.totalNewProducts} 款新品中，{result.currentReachedCount} 款月销达标，
          {result.consecutiveReachedCount} 款连续两个月达标
          {result.avgLatestSales !== null
            ? `，平均月销 ${formatInteger(result.avgLatestSales)} 件`
            : ''}
        </h3>
        {rec ? (
          <p className='mt-1.5 text-xs leading-relaxed text-muted-foreground'>
            建议先看{' '}
            <button
              type='button'
              onClick={() => onViewTrend(rec.asin)}
              className='inline-flex items-center gap-0.5 font-semibold text-blue-600 hover:underline dark:text-blue-400'
              title={rec.fullTitle}
            >
              <span>{rec.displayName}</span>
              <span aria-hidden='true'>↗</span>
            </button>
            {rec.firstReachedMonthIndex
              ? `，上架第 ${rec.firstReachedMonthIndex} 个月首次达标`
              : `，已上架 ${rec.ageMonths} 个月`}
            {rec.latestSales !== null
              ? `，当前月销 ${rec.latestSalesLowerBound ? '≥ ' : ''}${formatInteger(rec.latestSales)} 件`
              : ''}
            {rec.priceMinor ? `，售价 ${formatMinorUSD(rec.priceMinor)}` : ''}
            {rec.reviewCount !== null ? `，累计 ${formatInteger(rec.reviewCount)} 条评论` : ''}。
          </p>
        ) : null}
      </section>

      {/* Middle 2-Column Grid: Scatter Chart + KPI Performance Card */}
      <div className='grid gap-4 lg:grid-cols-[minmax(0,1.65fr)_minmax(260px,1fr)]'>
        {/* Left: Scatter Chart */}
        <section className='rounded-xl border bg-card p-4'>
          <div className='mb-2 flex flex-wrap items-center justify-between gap-2'>
            <h4 className='text-sm font-semibold text-foreground'>上架时长与月销量</h4>
            <span className='text-[11px] text-muted-foreground'>
              每个点代表一款新品，点击看走势
            </span>
          </div>
          <NewEntryScatterChart
            items={result.items}
            maxAgeMonths={result.maxAgeMonths}
            salesTarget={result.salesTarget}
            referenceMonthLabel={result.referenceMonthLabel}
            onViewTrend={onViewTrend}
          />
        </section>

        {/* Right: KPI Performance Card */}
        <section className='flex flex-col justify-between rounded-xl border bg-card p-4'>
          <div>
            <h4 className='text-sm font-semibold text-foreground'>新品表现</h4>
            <div className='mt-3.5 space-y-3'>
              {kpiRows.map((row) => {
                const pct =
                  result.totalNewProducts > 0
                    ? Math.round((row.count / result.totalNewProducts) * 100)
                    : 0;
                const active = detailFilter === row.key;
                return (
                  <button
                    key={row.key}
                    type='button'
                    aria-label={`${row.label}：${row.count} / ${result.totalNewProducts}`}
                    aria-pressed={active}
                    onClick={() => toggleKpiFilter(row.key)}
                    className={cn(
                      'group block w-full rounded-lg px-2 py-1.5 text-left transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/50',
                      active ? 'bg-primary/[0.06] ring-1 ring-primary/30' : 'hover:bg-muted/50'
                    )}
                  >
                    <div className='flex items-center justify-between gap-2 text-xs'>
                      <span className='font-medium text-foreground'>{row.label}</span>
                      <span className='inline-flex items-center gap-0.5 font-semibold tabular-nums text-blue-600 dark:text-blue-400'>
                        <span>
                          {row.count} / {result.totalNewProducts}
                        </span>
                        <Icons.chevronRight className='size-3.5 transition-transform group-hover:translate-x-0.5' />
                      </span>
                    </div>
                    <div className='mt-2 h-1.5 w-full overflow-hidden rounded-full bg-muted'>
                      <div
                        className={cn('h-full rounded-full transition-all', row.barClass)}
                        style={{ width: `${pct}%` }}
                      />
                    </div>
                  </button>
                );
              })}
            </div>
          </div>

          <p className='mt-4 border-t pt-3 text-[11px] leading-relaxed text-muted-foreground'>
            仅统计所选直接竞品，按父体去重。各组可重叠，样本达标占比不能代表市场新品成功率。
          </p>
        </section>
      </div>

      {/* Bottom Section: New Product Detail Table */}
      <section className='space-y-3'>
        <div className='flex flex-wrap items-center justify-between gap-2'>
          <div className='flex flex-wrap items-center gap-2'>
            <h4 id={tableHeadingId} className='text-sm font-semibold text-foreground'>
              新品明细 · {filteredItems.length} 款
            </h4>
            {detailFilter !== 'all' ? (
              <span className='text-xs text-muted-foreground'>
                （共 {result.totalNewProducts} 款新品）
              </span>
            ) : null}
            {filteredAvgLatestSales !== null ? (
              <span className='rounded-md bg-muted px-2 py-0.5 text-[11px] font-medium tabular-nums text-muted-foreground'>
                {result.referenceMonthLabel}平均销量 {formatInteger(filteredAvgLatestSales)} 件
              </span>
            ) : null}
          </div>

          <div className='flex items-center gap-2.5'>
            <select
              aria-label='筛选新品明细'
              value={detailFilter}
              onChange={(e) => setDetailFilter(e.target.value as NewEntryFilterKey)}
              className='h-8 rounded-md border bg-background px-2.5 text-xs text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/50'
            >
              {FILTER_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </select>

            <div ref={methodologyRef} className='relative'>
              <button
                type='button'
                aria-expanded={methodologyOpen}
                aria-controls={methodologyPanelId}
                onClick={() => setMethodologyOpen((prev) => !prev)}
                className='inline-flex items-center gap-1 text-xs font-medium text-blue-600 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/50 dark:text-blue-400'
              >
                <span>统计口径</span>
                <Icons.info className='size-3.5' />
              </button>

              {methodologyOpen ? (
                <div
                  id={methodologyPanelId}
                  role='region'
                  aria-label='新品进入机会统计口径说明'
                  className='absolute right-0 z-30 mt-2 w-80 rounded-lg border bg-popover p-3.5 text-xs leading-relaxed text-popover-foreground shadow-lg'
                >
                  <div className='font-semibold text-foreground'>统计口径说明</div>
                  <ul className='mt-2 list-disc space-y-1.5 pl-4 text-[11px] text-muted-foreground'>
                    <li>
                      <strong className='font-medium text-foreground'>样本范围：</strong>
                      仅统计已勾选「纳入均价」且角色为「直接竞品」的竞品，按父体 ASIN
                      去重（同父体保留基准月销量最高项）。
                    </li>
                    <li>
                      <strong className='font-medium text-foreground'>上架时长：</strong>
                      按上架月份至基准月（{result.referenceMonth}）含首尾月数计算，筛选 ≤{' '}
                      {result.maxAgeMonths} 个月的新品。
                    </li>
                    <li>
                      <strong className='font-medium text-foreground'>达标定义：</strong>
                      基准月销量 ≥ {formatInteger(result.salesTarget)}{' '}
                      件为「本月达标」；基准月与上月均达标为「连续两个月达标」；本月达标且评论数{' '}
                      &lt; {LOW_REVIEW_THRESHOLD} 为「低评达标」。
                    </li>
                    <li>
                      <strong className='font-medium text-foreground'>风险提示：</strong>
                      各分组可重叠，样本达标占比仅反映当前调研池内竞品表现，不代表市场整体新品成功率。
                    </li>
                  </ul>
                  {result.missingLaunchDateCount > 0 || result.missingLatestSalesCount > 0 ? (
                    <div className='mt-2.5 rounded-md bg-muted/60 px-2.5 py-1.5 text-[11px] text-muted-foreground'>
                      当前样本提示：
                      {[
                        result.missingLaunchDateCount > 0
                          ? `${result.missingLaunchDateCount} 款缺上架日期未计入`
                          : '',
                        result.missingLatestSalesCount > 0
                          ? `${result.missingLatestSalesCount} 款缺 ${result.referenceMonthLabel}销量`
                          : ''
                      ]
                        .filter(Boolean)
                        .join(' · ')}
                    </div>
                  ) : null}
                </div>
              ) : null}
            </div>
          </div>
        </div>

        <p role='status' className='sr-only'>
          {tableSortStatus}
        </p>
        <div
          tabIndex={0}
          role='region'
          aria-labelledby={tableHeadingId}
          className='overflow-x-auto rounded-lg border bg-card'
        >
          <table className='w-full min-w-[820px] border-separate border-spacing-0 text-left text-xs'>
            <thead className='sticky top-0 z-10 bg-muted text-muted-foreground [&_th]:bg-muted'>
              <tr>
                <th scope='col' className='border-b px-3 py-2.5 font-medium'>
                  <span className='inline-flex items-center gap-1'>
                    <span>商品 / ASIN</span>
                    <AsinHeaderCopyButton allAsins={filteredItems.map((item) => item.asin)} />
                  </span>
                </th>
                <th scope='col' className='border-b px-3 py-2.5 font-medium'>
                  上架时长
                </th>
                <th
                  scope='col'
                  aria-sort={
                    tableSort?.key === 'price'
                      ? tableSort.dir === 'asc'
                        ? 'ascending'
                        : 'descending'
                      : undefined
                  }
                  className='border-b p-0 font-medium'
                >
                  {/* ui-guard-ignore: sortable table column header trigger */}
                  <button
                    type='button'
                    onClick={() => handleToggleTableSort('price', '售价')}
                    className='inline-flex min-h-8 w-full items-center gap-1 px-3 py-2.5 text-left font-medium text-foreground hover:underline focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-ring'
                  >
                    <span>售价</span>
                    <span aria-hidden='true' className='text-muted-foreground'>
                      {tableSort?.key === 'price' ? (tableSort.dir === 'asc' ? '↑' : '↓') : '↕'}
                    </span>
                  </button>
                </th>
                <th scope='col' className='border-b px-3 py-2.5 font-medium'>
                  评论数
                </th>
                <th
                  scope='col'
                  aria-sort={
                    tableSort?.key === 'latestSales'
                      ? tableSort.dir === 'asc'
                        ? 'ascending'
                        : 'descending'
                      : undefined
                  }
                  className='border-b p-0 font-medium'
                >
                  {/* ui-guard-ignore: sortable table column header trigger */}
                  <button
                    type='button'
                    onClick={() =>
                      handleToggleTableSort('latestSales', `${result.referenceMonthLabel}销量`)
                    }
                    className='inline-flex min-h-8 w-full items-center gap-1 px-3 py-2.5 text-left font-medium text-foreground hover:underline focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-ring'
                  >
                    <span>{result.referenceMonthLabel}销量</span>
                    <span aria-hidden='true' className='text-muted-foreground'>
                      {tableSort?.key === 'latestSales'
                        ? tableSort.dir === 'asc'
                          ? '↑'
                          : '↓'
                        : '↕'}
                    </span>
                  </button>
                </th>
                <th
                  scope='col'
                  aria-sort={
                    tableSort?.key === 'avgMonthlySales'
                      ? tableSort.dir === 'asc'
                        ? 'ascending'
                        : 'descending'
                      : undefined
                  }
                  className='border-b p-0 font-medium'
                >
                  {/* ui-guard-ignore: sortable table column header trigger */}
                  <button
                    type='button'
                    onClick={() => handleToggleTableSort('avgMonthlySales', '月均销量')}
                    className='inline-flex min-h-8 w-full items-center gap-1 px-3 py-2.5 text-left font-medium text-foreground hover:underline focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-ring'
                  >
                    <span>月均销量</span>
                    <span aria-hidden='true' className='text-muted-foreground'>
                      {tableSort?.key === 'avgMonthlySales'
                        ? tableSort.dir === 'asc'
                          ? '↑'
                          : '↓'
                        : '↕'}
                    </span>
                  </button>
                </th>
                <th scope='col' className='border-b px-3 py-2.5 font-medium'>
                  近 6 月走势
                </th>
                <th scope='col' className='border-b px-3 py-2.5 font-medium'>
                  首次达标
                </th>
                <th scope='col' className='border-b px-3 py-2.5 text-right font-medium'>
                  操作
                </th>
              </tr>
            </thead>
            <tbody className='divide-y'>
              {filteredItems.length === 0 ? (
                <tr>
                  <td colSpan={9} className='px-4 py-8 text-center text-muted-foreground'>
                    当前筛选条件下暂无新品。
                  </td>
                </tr>
              ) : (
                filteredItems.map((item) => (
                  <tr key={item.asin} className='hover:bg-muted/30'>
                    <th
                      scope='row'
                      className='min-w-[260px] max-w-[320px] px-3 py-2.5 align-top font-normal'
                    >
                      <ProductIdentity
                        variant='compact'
                        asin={item.asin}
                        marketplace={marketplace}
                        imageUrl={item.imageUrl}
                        titleZh={item.titleZh}
                        titleEn={item.titleEn}
                        title={item.title}
                        sellerRegion={item.sellerRegion}
                        sellerName={item.sellerName}
                        badges={
                          <>
                            {item.isLowReviewReached ? (
                              <span className='inline-flex shrink-0 items-center rounded bg-emerald-500/12 px-1.5 py-0.5 text-[10px] font-medium text-emerald-700 dark:text-emerald-300'>
                                低评达标
                              </span>
                            ) : null}
                            {item.mergedVariantCount > 1 ? (
                              <span className='rounded bg-muted px-1 py-0.5 font-sans text-[10px] text-muted-foreground'>
                                同父体合并 {item.mergedVariantCount} 款
                              </span>
                            ) : null}
                          </>
                        }
                      />
                    </th>
                    <td className='px-3 py-2.5 tabular-nums text-foreground'>
                      {item.ageMonths} 个月
                    </td>
                    <td className='px-3 py-2.5 tabular-nums text-foreground'>
                      {formatMinorUSD(item.priceMinor)}
                    </td>
                    <td className='px-3 py-2.5 tabular-nums text-foreground'>
                      {item.reviewCount !== null ? formatInteger(item.reviewCount) : '暂无'}
                    </td>
                    <td className='px-3 py-2.5 font-semibold tabular-nums text-foreground'>
                      {item.latestSales !== null
                        ? `${item.latestSalesLowerBound ? '≥ ' : ''}${formatInteger(item.latestSales)}`
                        : '暂无'}
                    </td>
                    <td className='px-3 py-2.5 tabular-nums text-foreground'>
                      {item.avgMonthlySales !== null
                        ? `${item.avgMonthlySalesLowerBound ? '≥ ' : ''}${formatInteger(item.avgMonthlySales)}`
                        : '暂无'}
                    </td>
                    <td className='px-3 py-2.5'>
                      <NewEntrySparkline item={item} />
                    </td>
                    <td className='px-3 py-2.5 text-foreground'>
                      {item.firstReachedMonthIndex !== null ? (
                        `第 ${item.firstReachedMonthIndex} 月`
                      ) : (
                        <span className='text-muted-foreground'>未达标</span>
                      )}
                    </td>
                    <td className='px-3 py-2.5 text-right'>
                      <button
                        type='button'
                        onClick={() => onViewTrend(item.asin)}
                        className='inline-flex items-center gap-0.5 font-medium text-blue-600 hover:underline dark:text-blue-400'
                      >
                        <span>查看走势</span>
                        <Icons.chevronRight className='size-3.5' />
                      </button>
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </section>

      {result.suspectedNewItems.length > 0 ? (
        <SuspectedNewEntriesSection
          items={result.suspectedNewItems}
          marketplace={marketplace}
          maxAgeMonths={result.maxAgeMonths}
          referenceMonthLabel={result.referenceMonthLabel}
          missingLaunchDateAsins={result.missingLaunchDateAsins}
          onBackfillMissingLaunchDate={onBackfillMissingLaunchDate}
          onViewTrend={onViewTrend}
        />
      ) : result.missingLaunchDateAsins.length > 0 && onBackfillMissingLaunchDate ? (
        <div className='flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-500/30 bg-amber-500/[0.04] px-3.5 py-2.5 text-xs'>
          <span className='text-muted-foreground'>
            另有 {result.missingLaunchDateCount}{' '}
            款已勾选直接竞品缺少上架日期，暂未纳入上方新品统计。
          </span>
          <Button
            type='button'
            size='xs'
            variant='outline'
            onClick={() => onBackfillMissingLaunchDate(result.missingLaunchDateAsins)}
          >
            一键补齐缺失上架日期 ({result.missingLaunchDateAsins.length})
          </Button>
        </div>
      ) : null}
    </div>
  );
}

export { DEFAULT_MAX_AGE_MONTHS, DEFAULT_SALES_TARGET };
