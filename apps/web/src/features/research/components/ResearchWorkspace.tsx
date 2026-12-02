'use client';

import { useEffect, useId, useMemo, useState } from 'react';
import { Icons } from '@/components/icons';
import { cn } from '@/lib/utils';
import { useEnsureResearch, useResearchList } from '../queries';
import {
  STATUS_LABELS,
  TREND_LABELS,
  formatBpPercent,
  formatDateTimeShort,
  formatInteger,
  formatMinorUSD,
  type ListResearchFilters,
  type MonthlyPoint,
  type ResearchStatus
} from '../types';
import ResearchDetailDrawer from './ResearchDetailDrawer';
import ResearchImportDialog from './ResearchImportDialog';

const ALL_STATUSES: ResearchStatus[] = [
  'STATUS_PENDING',
  'STATUS_IN_PROGRESS',
  'STATUS_APPROVED',
  'STATUS_REJECTED'
];

const STATUS_BADGE_CLASSES: Record<ResearchStatus, string> = {
  STATUS_PENDING: 'bg-muted text-muted-foreground',
  STATUS_IN_PROGRESS: 'bg-sky-500/15 text-sky-700 dark:text-sky-300',
  STATUS_APPROVED: 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300',
  STATUS_REJECTED: 'bg-destructive/15 text-destructive'
};

function MiniSalesTrend({ points, trend }: { points: MonthlyPoint[]; trend: string }) {
  const ordered = points.toSorted((a, b) => a.month.localeCompare(b.month));
  const valid = ordered.filter((p) => p.sales !== undefined && Number.isFinite(Number(p.sales)));
  const gradientId = useId();
  if (!valid.length) return <span className='text-[11px] text-muted-foreground'>暂无曲线</span>;
  const max = Math.max(...valid.map((p) => Number(p.sales)), 1);
  const color =
    trend === 'TREND_DOWNTREND' ? '#f43f5e' : trend === 'TREND_UPTREND' ? '#10b981' : '#64748b';
  const x = (i: number) => 4 + (i * 112) / Math.max(ordered.length - 1, 1);
  const y = (v: number) => 33 - (v / max) * 27;
  const segments: Array<Array<{ x: number; y: number }>> = [];
  let segment: Array<{ x: number; y: number }> = [];
  ordered.forEach((p, i) => {
    if (p.sales === undefined || !Number.isFinite(Number(p.sales))) {
      if (segment.length) segments.push(segment);
      segment = [];
    } else segment.push({ x: x(i), y: y(Number(p.sales)) });
  });
  if (segment.length) segments.push(segment);
  const last = segments.at(-1)?.at(-1);
  return (
    <svg
      viewBox='0 0 120 40'
      className='h-10 w-[120px] shrink-0'
      role='img'
      aria-label={'销量趋势，' + TREND_LABELS[trend as keyof typeof TREND_LABELS]}
    >
      <defs>
        <linearGradient id={gradientId} x1='0' y1='0' x2='0' y2='1'>
          <stop offset='0%' stopColor={color} stopOpacity='.18' />
          <stop offset='100%' stopColor={color} stopOpacity='0' />
        </linearGradient>
      </defs>
      {segments.map((seg, i) => {
        const path = seg.map((p, j) => (j ? 'L ' : 'M ') + p.x + ' ' + p.y).join(' ');
        return (
          <g key={i}>
            <path
              d={path + ' L ' + seg[seg.length - 1].x + ' 39 L ' + seg[0].x + ' 39 Z'}
              fill={'url(#' + gradientId + ')'}
            />
            <path
              d={path}
              fill='none'
              stroke={color}
              strokeWidth='2'
              strokeLinecap='round'
              strokeLinejoin='round'
            />
          </g>
        );
      })}
      {last ? (
        <circle cx={last.x} cy={last.y} r='3' fill={color} stroke='var(--card)' strokeWidth='1.5' />
      ) : null}
    </svg>
  );
}

function trendBadgeClass(trend: string): string {
  if (trend === 'TREND_UPTREND') {
    return 'bg-emerald-500/12 text-emerald-700 dark:text-emerald-300';
  }
  if (trend === 'TREND_STABLE') {
    return 'bg-emerald-500/10 text-emerald-700 dark:text-emerald-300';
  }
  if (trend === 'TREND_DOWNTREND') {
    return 'bg-rose-500/12 text-rose-700 dark:text-rose-300';
  }
  return 'bg-muted text-muted-foreground';
}

interface ResearchWorkspaceProps {
  initialRecordId?: string | null;
  onInitialRecordConsumed?: () => void;
}

export default function ResearchWorkspace({
  initialRecordId,
  onInitialRecordConsumed
}: ResearchWorkspaceProps) {
  const marketplace = 'US';
  const [months, setMonths] = useState<12 | 24>(12);
  const [endMonth, setEndMonth] = useState('');
  const [keyword, setKeyword] = useState('');
  const [statuses, setStatuses] = useState<ResearchStatus[]>([]);
  const [manualStatus, setManualStatus] = useState('');
  const [highMarginOnly, setHighMarginOnly] = useState(false);
  const [minMarginPct, setMinMarginPct] = useState(25);
  const [uptrendOnly, setUptrendOnly] = useState(false);
  const [sortBy, setSortBy] = useState('updated_at');
  const [descending, setDescending] = useState(true);
  const [page, setPage] = useState(1);
  const pageSize = 20;

  const [quickAsin, setQuickAsin] = useState('');
  const [quickError, setQuickError] = useState('');
  const [importOpen, setImportOpen] = useState(false);
  const [activeRecordId, setActiveRecordId] = useState<string | null>(null);

  useEffect(() => {
    if (initialRecordId) {
      setActiveRecordId(initialRecordId);
      onInitialRecordConsumed?.();
    }
  }, [initialRecordId, onInitialRecordConsumed]);

  const filters = useMemo<ListResearchFilters>(
    () => ({
      marketplace,
      months,
      endMonth: endMonth || undefined,
      keyword: keyword.trim() || undefined,
      statuses,
      manualStatus: manualStatus || undefined,
      highMarginOnly,
      minProfitMarginBp: highMarginOnly ? Math.round(minMarginPct * 100) : undefined,
      uptrendOnly,
      sortBy,
      descending,
      page,
      pageSize
    }),
    [
      marketplace,
      months,
      endMonth,
      keyword,
      statuses,
      manualStatus,
      highMarginOnly,
      minMarginPct,
      uptrendOnly,
      sortBy,
      descending,
      page,
      pageSize
    ]
  );

  const listQuery = useResearchList(filters, true);
  const ensureMutation = useEnsureResearch();

  async function handleQuickEnsure() {
    const asin = quickAsin.trim().toUpperCase();
    if (!asin) {
      setQuickError('请输入 10 位 Amazon ASIN。');
      return;
    }
    setQuickError('');
    try {
      const rec = await ensureMutation.mutateAsync({ marketplace, asin });
      setQuickAsin('');
      setActiveRecordId(rec.id);
    } catch (err) {
      setQuickError(err instanceof Error ? err.message : '创建或定位调研失败。');
    }
  }

  function toggleStatus(st: ResearchStatus) {
    setPage(1);
    setStatuses((prev) => (prev.includes(st) ? prev.filter((item) => item !== st) : [...prev, st]));
  }

  const data = listQuery.data;
  const total = Number(data?.total || 0);
  const totalPages = Math.max(1, Math.ceil(total / pageSize));

  return (
    <div className='space-y-4'>
      {/* Top Action Bar */}
      <div className='flex flex-wrap items-center justify-between gap-3 rounded-lg border bg-card p-3.5'>
        <div className='flex flex-wrap items-center gap-2.5'>
          <span className='inline-flex items-center gap-1 rounded-md bg-primary/10 px-2.5 py-1 text-xs font-semibold text-primary'>
            US 站 · USD
          </span>
          <div className='inline-flex rounded-md border p-0.5 text-xs'>
            <button
              type='button'
              onClick={() => {
                setMonths(12);
                setPage(1);
              }}
              className={cn(
                'rounded px-2.5 py-1',
                months === 12
                  ? 'bg-primary text-primary-foreground'
                  : 'text-muted-foreground hover:text-foreground'
              )}
            >
              近 12 个月
            </button>
            <button
              type='button'
              onClick={() => {
                setMonths(24);
                setPage(1);
              }}
              className={cn(
                'rounded px-2.5 py-1',
                months === 24
                  ? 'bg-primary text-primary-foreground'
                  : 'text-muted-foreground hover:text-foreground'
              )}
            >
              近 24 个月
            </button>
          </div>
          <label className='flex items-center gap-1.5 text-xs text-muted-foreground'>
            <span>截止月</span>
            <input
              type='month'
              value={endMonth}
              onChange={(e) => {
                setEndMonth(e.target.value);
                setPage(1);
              }}
              className='rounded-md border bg-background px-2 py-1 text-xs text-foreground'
            />
          </label>
          {data?.endMonth ? (
            <span className='text-[11px] text-muted-foreground'>当前口径截至 {data.endMonth}</span>
          ) : null}
        </div>

        <div className='flex flex-wrap items-center gap-2'>
          <div className='flex items-center gap-1.5'>
            <input
              type='text'
              value={quickAsin}
              onChange={(e) => setQuickAsin(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') void handleQuickEnsure();
              }}
              placeholder='输入 ASIN 新建/打开调研'
              className='w-44 rounded-md border bg-background px-2.5 py-1.5 font-mono text-xs'
            />
            <button
              type='button'
              disabled={ensureMutation.isPending}
              onClick={() => void handleQuickEnsure()}
              className='inline-flex items-center gap-1 rounded-md border px-3 py-1.5 text-xs font-medium hover:bg-muted disabled:opacity-50'
            >
              <Icons.ecomPlus className='size-3.5' />
              开始调研
            </button>
          </div>
          <button
            type='button'
            onClick={() => setImportOpen(true)}
            className='inline-flex items-center gap-1.5 rounded-md bg-primary px-3 py-1.5 text-xs font-medium text-primary-foreground hover:bg-primary/90'
          >
            <Icons.ecomFileText className='size-3.5' />
            导入数据
          </button>
        </div>
      </div>

      {quickError ? (
        <div className='rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive'>
          {quickError}
        </div>
      ) : null}

      {/* 4 KPI Cards (explicitly labeled 按子 ASIN) */}
      <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
        <div className='rounded-lg border bg-card p-3.5'>
          <div className='flex items-center justify-between text-xs text-muted-foreground'>
            <span>调研商品数</span>
            <span className='rounded bg-muted px-1.5 py-0.5 text-[10px]'>按子 ASIN</span>
          </div>
          <div className='mt-1.5 text-2xl font-semibold'>
            {data ? formatInteger(data.kpis.researchCount) : '—'}
          </div>
        </div>
        <div className='rounded-lg border bg-card p-3.5'>
          <div className='flex items-center justify-between text-xs text-muted-foreground'>
            <span>建议开发</span>
            <span className='rounded bg-muted px-1.5 py-0.5 text-[10px]'>按子 ASIN</span>
          </div>
          <div className='mt-1.5 text-2xl font-semibold text-emerald-600 dark:text-emerald-400'>
            {data ? formatInteger(data.kpis.approvedCount) : '—'}
          </div>
        </div>
        <div className='rounded-lg border bg-card p-3.5'>
          <div className='flex items-center justify-between text-xs text-muted-foreground'>
            <span>平均月销（有效样本）</span>
            <span className='rounded bg-muted px-1.5 py-0.5 text-[10px]'>按子 ASIN</span>
          </div>
          <div className='mt-1.5 text-2xl font-semibold'>
            {data ? formatInteger(data.kpis.avgMonthlySales) : '—'}
          </div>
          <div className='mt-0.5 text-[11px] text-muted-foreground'>
            有效样本 {data ? formatInteger(data.kpis.validProductCount) : '—'} 个
          </div>
        </div>
        <div className='rounded-lg border bg-card p-3.5'>
          <div className='flex items-center justify-between text-xs text-muted-foreground'>
            <span>已关联竞品数</span>
            <span className='rounded bg-muted px-1.5 py-0.5 text-[10px]'>按子 ASIN</span>
          </div>
          <div className='mt-1.5 text-2xl font-semibold'>
            {data ? formatInteger(data.kpis.competitorLinkCount) : '—'}
          </div>
        </div>
      </div>

      {/* Filter Bar */}
      <div className='flex flex-wrap items-center gap-2.5 rounded-lg border bg-card p-3 text-xs'>
        <div className='relative min-w-[200px] flex-1'>
          <Icons.search className='pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground' />
          <input
            type='text'
            value={keyword}
            onChange={(e) => {
              setKeyword(e.target.value);
              setPage(1);
            }}
            placeholder='搜索 ASIN / 标题 / 结论备注...'
            className='w-full rounded-md border bg-background py-1.5 pr-3 pl-8 text-xs'
          />
        </div>

        <div className='flex flex-wrap items-center gap-1'>
          {ALL_STATUSES.map((st) => {
            const active = statuses.includes(st);
            return (
              <button
                key={st}
                type='button'
                onClick={() => toggleStatus(st)}
                className={cn(
                  'rounded-md border px-2.5 py-1 text-xs transition-colors',
                  active ? 'border-primary bg-primary text-primary-foreground' : 'hover:bg-muted'
                )}
              >
                {STATUS_LABELS[st]}
              </button>
            );
          })}
        </div>

        <select
          value={manualStatus}
          onChange={(e) => {
            setManualStatus(e.target.value);
            setPage(1);
          }}
          className='rounded-md border bg-background px-2 py-1 text-xs'
        >
          <option value=''>全部上游初筛状态</option>
          <option value='pending'>初筛待处理</option>
          <option value='keep'>初筛保留</option>
          <option value='watch'>初筛观察</option>
          <option value='reject'>初筛淘汰</option>
        </select>

        <label className='inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1'>
          <input
            type='checkbox'
            checked={highMarginOnly}
            onChange={(e) => {
              setHighMarginOnly(e.target.checked);
              setPage(1);
            }}
          />
          <span>高毛利 ≥</span>
          <input
            type='number'
            min={0}
            max={100}
            value={minMarginPct}
            onChange={(e) => {
              setMinMarginPct(Math.max(0, Math.min(100, Number(e.target.value) || 0)));
              setPage(1);
            }}
            className='w-11 rounded border bg-background px-1 py-0.5 text-center text-xs'
          />
          <span>%</span>
        </label>

        <label className='inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1'>
          <input
            type='checkbox'
            checked={uptrendOnly}
            onChange={(e) => {
              setUptrendOnly(e.target.checked);
              setPage(1);
            }}
          />
          <span>仅看上升趋势</span>
        </label>

        <div className='ml-auto flex items-center gap-1.5'>
          <select
            value={sortBy}
            onChange={(e) => {
              setSortBy(e.target.value);
              setPage(1);
            }}
            className='rounded-md border bg-background px-2 py-1 text-xs'
          >
            <option value='updated_at'>按更新时间</option>
            <option value='avg_monthly_sales'>按月均销量</option>
            <option value='profit_margin'>按上游毛利率</option>
            <option value='price_gap'>按竞品价格差</option>
          </select>
          <button
            type='button'
            onClick={() => setDescending((d) => !d)}
            className='rounded-md border px-2 py-1 hover:bg-muted'
          >
            {descending ? '降序' : '升序'}
          </button>
        </div>
      </div>

      {/* Responsive Data Table */}
      <div className='rounded-lg border bg-card'>
        <div tabIndex={0} role='region' aria-label='商品调研工作台列表' className='overflow-x-auto'>
          <table className='w-full min-w-[980px] border-collapse text-left text-xs'>
            <thead className='sticky top-0 z-10 border-b bg-muted/70 text-muted-foreground'>
              <tr>
                <th className='px-3 py-2.5 font-medium'>商品 ASIN / 标题</th>
                <th className='px-3 py-2.5 font-medium'>调研状态</th>
                <th className='px-3 py-2.5 font-medium'>上游初筛 / 毛利</th>
                <th className='px-3 py-2.5 font-medium'>售价</th>
                <th className='min-w-[260px] px-3 py-2.5 font-medium'>近 1～2 年销量表现</th>
                <th className='px-3 py-2.5 font-medium'>核心词</th>
                <th className='px-3 py-2.5 font-medium'>竞品 / 价格差</th>
                <th className='px-3 py-2.5 font-medium'>更新时间</th>
                <th className='px-3 py-2.5 text-right font-medium'>操作</th>
              </tr>
            </thead>
            <tbody className='divide-y'>
              {listQuery.isLoading ? (
                <tr>
                  <td colSpan={9} className='px-4 py-12 text-center text-muted-foreground'>
                    <Icons.spinner className='mr-2 inline size-4 animate-spin' />
                    正在加载商品调研列表...
                  </td>
                </tr>
              ) : listQuery.isError ? (
                <tr>
                  <td colSpan={9} className='px-4 py-10 text-center text-destructive'>
                    {(listQuery.error as Error)?.message || '加载失败'}
                  </td>
                </tr>
              ) : !data || data.items.length === 0 ? (
                <tr>
                  <td colSpan={9} className='px-4 py-12 text-center text-muted-foreground'>
                    暂无调研记录。可在上方输入 ASIN
                    开始调研，或在「商品库」「利润表」中点击「调研」快速进入。
                  </td>
                </tr>
              ) : (
                data.items.map((item) => (
                  <tr
                    key={item.record.id}
                    className='cursor-pointer transition-colors hover:bg-muted/40'
                    onClick={() => setActiveRecordId(item.record.id)}
                  >
                    <td className='max-w-[240px] px-3 py-2.5'>
                      <div className='font-mono font-semibold'>{item.record.targetAsin}</div>
                      <div className='mt-0.5 truncate text-[11px] text-muted-foreground'>
                        {item.product.title || '暂无标题'}
                      </div>
                    </td>
                    <td className='px-3 py-2.5'>
                      <span
                        className={cn(
                          'inline-flex rounded px-2 py-0.5 text-[11px] font-medium',
                          STATUS_BADGE_CLASSES[item.record.status]
                        )}
                      >
                        {STATUS_LABELS[item.record.status] || item.record.status}
                      </span>
                    </td>
                    <td className='px-3 py-2.5'>
                      <div>
                        {item.upstream.matched ? item.upstream.manualStatus || '已匹配' : '未关联'}
                      </div>
                      {item.activeCostPlan ? (
                        <div className='text-[11px] font-medium text-emerald-700 dark:text-emerald-400 tabular-nums'>
                          精算 {item.activeCostPlan.netMarginPct.toFixed(1)}% · $
                          {item.activeCostPlan.netProfitUsd.toFixed(2)}
                        </div>
                      ) : (
                        <div className='text-[11px] text-muted-foreground'>
                          估算 {formatBpPercent(item.upstream.profitMarginBp)} ·{' '}
                          {formatMinorUSD(item.upstream.unitProfitMinor)}
                        </div>
                      )}
                    </td>
                    <td className='px-3 py-2.5 font-medium'>
                      {formatMinorUSD(item.product.priceMinor)}
                    </td>
                    <td className='min-w-[260px] px-3 py-2.5'>
                      {(() => {
                        const totalSales = item.sparkline.reduce(
                          (acc, p) => acc + (p.sales !== undefined ? Number(p.sales) : 0),
                          0
                        );
                        const hasSales = item.sparkline.some((p) => p.sales !== undefined);
                        const latestBsr = [...item.sparkline]
                          .reverse()
                          .find((p) => p.bsrRank !== undefined)?.bsrRank;
                        return (
                          <div className='space-y-1.5'>
                            <div className='flex items-end justify-between gap-3'>
                              <div>
                                <div className='text-[11px] text-muted-foreground'>
                                  近{months}月月均
                                </div>
                                <div className='mt-0.5 flex items-baseline gap-1'>
                                  <span className='text-lg font-bold tracking-tight text-foreground tabular-nums'>
                                    {formatInteger(item.stats.avgMonthlySales)}
                                  </span>
                                  {item.stats.avgMonthlySales !== undefined ? (
                                    <span className='text-[11px] text-muted-foreground'>件/月</span>
                                  ) : null}
                                </div>
                              </div>
                              <MiniSalesTrend points={item.sparkline} trend={item.stats.trend} />
                            </div>
                            <div className='flex flex-wrap items-center gap-1.5 text-[11px]'>
                              <span
                                className={cn(
                                  'inline-flex items-center rounded px-1.5 py-0.5 font-medium',
                                  trendBadgeClass(item.stats.trend)
                                )}
                              >
                                {TREND_LABELS[item.stats.trend]}
                                {item.stats.yoyBp !== undefined
                                  ? ` ${formatBpPercent(item.stats.yoyBp, true)}`
                                  : ''}
                              </span>
                              <span className='text-muted-foreground'>
                                {hasSales ? `累计 ${formatInteger(totalSales)}` : '暂无销量'}
                                {latestBsr ? ` · BSR #${formatInteger(latestBsr)}` : ''}
                              </span>
                            </div>
                          </div>
                        );
                      })()}
                    </td>
                    <td className='max-w-[140px] px-3 py-2.5'>
                      {item.firstKeyword ? (
                        <div>
                          <div className='truncate font-medium'>{item.firstKeyword.text}</div>
                          <div className='text-[10px] text-muted-foreground'>
                            搜 {formatInteger(item.firstKeyword.latestSearchVolume)}
                          </div>
                        </div>
                      ) : (
                        <span className='text-muted-foreground'>暂无</span>
                      )}
                    </td>
                    <td className='px-3 py-2.5'>
                      <div>{item.competitorCount} 个</div>
                      <div className='text-[11px] text-muted-foreground'>
                        价差 {formatBpPercent(item.comparison.priceGapBp, true)}
                      </div>
                    </td>
                    <td className='px-3 py-2.5 text-[11px] text-muted-foreground'>
                      {formatDateTimeShort(item.record.updatedAt)}
                    </td>
                    <td className='px-3 py-2.5 text-right' onClick={(e) => e.stopPropagation()}>
                      <button
                        type='button'
                        onClick={() => setActiveRecordId(item.record.id)}
                        className='rounded-md border px-2.5 py-1 text-xs font-medium hover:bg-muted'
                      >
                        详情
                      </button>
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>

        {/* Pagination */}
        <div className='flex items-center justify-between border-t px-4 py-2.5 text-xs text-muted-foreground'>
          <span>
            共 {total} 条 · 第 {page} / {totalPages} 页
          </span>
          <div className='flex items-center gap-2'>
            <button
              type='button'
              disabled={page <= 1}
              onClick={() => setPage((p) => Math.max(1, p - 1))}
              className='rounded border px-2.5 py-1 hover:bg-muted disabled:opacity-40'
            >
              上一页
            </button>
            <button
              type='button'
              disabled={page >= totalPages}
              onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
              className='rounded border px-2.5 py-1 hover:bg-muted disabled:opacity-40'
            >
              下一页
            </button>
          </div>
        </div>
      </div>

      <ResearchDetailDrawer
        open={Boolean(activeRecordId)}
        marketplace={marketplace}
        researchId={activeRecordId}
        months={months}
        endMonth={endMonth || undefined}
        onClose={() => setActiveRecordId(null)}
      />

      <ResearchImportDialog
        open={importOpen}
        marketplace={marketplace}
        onClose={() => setImportOpen(false)}
      />
    </div>
  );
}
