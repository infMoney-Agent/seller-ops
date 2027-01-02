'use client';

/* oxlint-disable jsx-a11y/no-noninteractive-tabindex -- Named scroll region must support keyboard scrolling. */

import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { ResearchManageDialog, type ManageSelection } from './ResearchManageDialog';
import dynamic from 'next/dynamic';
import { useQueryClient } from '@tanstack/react-query';
import { useSellerSession } from '@/features/auth/session';
import AsinTools, { ParentAsinBadge } from '@/features/screening/components/AsinTools';
import BilingualProductTitle from '@/features/screening/components/BilingualProductTitle';
import ProductImagePreview from '@/features/screening/components/ProductImagePreview';
import { Badge } from '@/features/screening/components/shared';
import { AsinHeaderCopyButton } from '@/components/product/ProductIdentity';
import { Icons } from '@/components/icons';
import { Button } from '@/components/ui/button';
import { normalizeAsinSearchPaste } from '@/lib/asin';
import {
  consumePendingExtensionPush,
  subscribeExtensionPushes,
  type ExtensionPendingPush
} from '@/lib/extension-bridge';
import { cn } from '@/lib/utils';
import { useDebounce } from '@/hooks/use-debounce';
import { researchKeys, useEnsureResearch, useResearchList } from '../queries';
import { fetchResearchProductFromAmazon } from '../service';
import {
  STATUS_LABELS,
  SALES_LEVELS,
  SHORT_LEVELS,
  recentSalesLabel,
  salesFeatures,
  salesChangeLabel,
  salesTrendHint,
  salesTrendLabel,
  TREND_LABELS,
  formatBpPercent,
  formatDateTimeShort,
  formatInteger,
  formatMinorUSD,
  type ListResearchFilters,
  type MonthlyPoint,
  type ResearchListItem,
  type ResearchStatus
} from '../types';
import type { DetailTabKey } from './ResearchDetailDrawer';

const ResearchDetailDrawer = dynamic(() => import('./ResearchDetailDrawer'));
const ResearchImportDialog = dynamic(() => import('./ResearchImportDialog'));
const ResearchBundleImportDialog = dynamic(() => import('./ResearchBundleImportDialog'));
const ResearchSellerSpriteReviewImportDialog = dynamic(
  () => import('./ResearchSellerSpriteReviewImportDialog')
);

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
    trend === 'oscillating'
      ? '#3b82f6'
      : trend === 'TREND_DOWNTREND'
        ? '#f43f5e'
        : trend === 'TREND_UPTREND'
          ? '#10b981'
          : '#64748b';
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
      className='h-8 w-20 shrink-0 xl:h-9 xl:w-24'
      role='img'
      aria-label={
        '子体销量趋势，' +
        (valid.some((p) => p.salesLowerBound)
          ? '含下限观测，非精确销量'
          : trend === 'oscillating'
            ? '震荡波动'
            : TREND_LABELS[trend as keyof typeof TREND_LABELS])
      }
    >
      <title>
        {valid
          .map((p) => `${p.month}：${p.salesLowerBound ? '≥' : ''}${formatInteger(p.sales)} 件`)
          .join('；')}
      </title>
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
              strokeDasharray={valid.some((p) => p.salesLowerBound) ? '4 3' : undefined}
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

function normalizeUpstreamReviewStatus(status?: string | null): string | null {
  if (!status) return null;
  if (status === 'approved') return 'kept';
  if (status === 'rejected') return 'excluded';
  return status;
}

function ResearchProductImage({ item }: { item: ResearchListItem }) {
  const title =
    item.product.titleZh || item.product.title || item.product.titleEn || item.record.targetAsin;
  const imageUrl = item.product.imageUrl || item.upstream.imageUrl;
  return (
    <div className='shrink-0'>
      <ProductImagePreview
        asin={item.record.targetAsin}
        imageUrl={imageUrl}
        title={title}
        size={64}
        className='size-14 rounded-lg p-0.5 xl:size-16'
        triggerClassName='rounded-lg'
        placeholderClassName='size-14 gap-1 rounded-lg xl:size-16'
        placeholderLabel='无主图'
        fallbackIconClassName='size-5'
      />
    </div>
  );
}

function ProfitSummary({ item }: { item: ResearchListItem }) {
  const normalizedStatus = item.upstream.matched
    ? normalizeUpstreamReviewStatus(item.upstream.manualStatus)
    : null;
  const plan = item.activeCostPlan;
  const margin = plan
    ? plan.netMarginPct
    : item.upstream.profitMarginBp === undefined
      ? undefined
      : item.upstream.profitMarginBp / 100;
  const marginClass =
    margin !== undefined && margin < 0
      ? 'text-rose-700 dark:text-rose-300'
      : margin !== undefined && margin >= 25
        ? 'text-emerald-700 dark:text-emerald-300'
        : 'text-foreground';
  return (
    <div className='space-y-2.5'>
      {item.upstream.matched ? (
        <Badge value={normalizedStatus || '已关联初筛'} />
      ) : (
        <span className='inline-flex items-center whitespace-nowrap rounded-md px-2 py-0.5 text-xs font-medium ring-1 ring-inset bg-muted text-muted-foreground ring-border'>
          未关联初筛
        </span>
      )}
      <dl className='grid grid-cols-[1fr_auto] items-baseline gap-x-2 gap-y-1.5 text-[11px]'>
        <dt className='text-muted-foreground'>{plan ? '精算净利率' : '估算毛利率'}</dt>
        <dd className={cn('text-sm font-semibold tabular-nums', marginClass)}>
          {margin === undefined ? '暂无' : margin.toFixed(1) + '%'}
        </dd>
        <dt className='text-muted-foreground'>{plan ? '精算单件净利' : '估算单件毛利'}</dt>
        <dd className='font-medium tabular-nums'>
          {plan
            ? '$' + plan.netProfitUsd.toFixed(2)
            : formatMinorUSD(item.upstream.unitProfitMinor)}
        </dd>
        <dt className='text-muted-foreground'>当前售价</dt>
        <dd className='font-medium tabular-nums'>{formatMinorUSD(item.product.priceMinor)}</dd>
      </dl>
    </div>
  );
}

function CompetitionSummary({ item }: { item: ResearchListItem }) {
  const gap = item.comparison.priceGapBp;
  const hasGap = gap !== undefined && Number.isFinite(gap);
  return (
    <div className='space-y-2 text-[11px]'>
      <div className='font-medium text-foreground'>
        已关联 <span className='text-sm font-semibold tabular-nums'>{item.competitorCount}</span>{' '}
        个竞品
      </div>
      {item.competitorCount > 0 || item.comparison.effectivePriceCount > 0 ? (
        <>
          <div className='text-muted-foreground'>
            选中商品均价{' '}
            <span className='font-medium text-foreground tabular-nums'>
              {formatMinorUSD(item.comparison.competitorAvgPriceMinor)}
            </span>
          </div>
          <div
            className={cn(
              'font-medium tabular-nums',
              hasGap && gap > 0
                ? 'text-amber-700 dark:text-amber-300'
                : hasGap && gap < 0
                  ? 'text-emerald-700 dark:text-emerald-300'
                  : 'text-muted-foreground'
            )}
          >
            {hasGap
              ? gap === 0
                ? '与选中商品均价持平'
                : (gap > 0 ? '高于选中商品均价 ' : '低于选中商品均价 ') +
                  formatBpPercent(Math.abs(gap))
              : '价格数据不足，暂无法比较'}
          </div>
          <div className='text-muted-foreground'>
            有效价格样本 {item.comparison.effectivePriceCount} 个
          </div>
        </>
      ) : (
        <p className='text-muted-foreground'>添加竞品后查看价格对比</p>
      )}
    </div>
  );
}

function ReviewAnalysisSummaryCell({
  item,
  onOpenReviews
}: {
  item: ResearchListItem;
  onOpenReviews: () => void;
}) {
  const summary = item.reviewSummary;
  const reviewCount = summary?.reviewCount ?? 0;
  const targetReviewCount = summary?.targetReviewCount ?? 0;
  const reviewedAsinCount = summary?.reviewedAsinCount ?? 0;
  const painPointCount = summary?.painPointCount ?? 0;
  const delightPointCount = summary?.delightPointCount ?? 0;
  const status = summary?.latestAnalysisStatus ?? '';
  const overview = summary?.analysisOverview?.trim() ?? '';
  const topPainPoints = summary?.topPainPoints ?? [];
  const topDelightPoints = summary?.topDelightPoints ?? [];
  const hasInsights = painPointCount > 0 || delightPointCount > 0;
  const hasAnalysisResult =
    Boolean(overview) || topPainPoints.length > 0 || topDelightPoints.length > 0;

  const acquisitionBadge =
    reviewCount > 0 ? (
      <span
        className='inline-flex items-center whitespace-nowrap rounded-md bg-sky-500/12 px-2 py-0.5 text-[11px] font-medium text-sky-700 dark:text-sky-300 tabular-nums'
        title={
          reviewedAsinCount > 1
            ? `共获取 ${reviewCount} 条评论，覆盖 ${reviewedAsinCount} 个商品（${item.record.targetAsin} ${targetReviewCount} 条）`
            : targetReviewCount > 0
              ? `${item.record.targetAsin}已获取 ${targetReviewCount} 条评论`
              : `已获取 ${reviewCount} 条竞品评论（${item.record.targetAsin}暂无评论）`
        }
      >
        已获取 {formatInteger(reviewCount)} 条
        {reviewedAsinCount > 1
          ? ` · ${reviewedAsinCount}款`
          : targetReviewCount === 0
            ? ' · 仅竞品'
            : ''}
      </span>
    ) : (
      <span className='inline-flex items-center whitespace-nowrap rounded-md bg-muted px-2 py-0.5 text-[11px] font-medium text-muted-foreground'>
        未获取评论
      </span>
    );

  let analysisBadge: React.ReactNode = null;
  if (status === 'running') {
    analysisBadge = (
      <span className='inline-flex items-center gap-1 whitespace-nowrap rounded-md bg-sky-500/15 px-2 py-0.5 text-[11px] font-medium text-sky-700 dark:text-sky-300'>
        <Icons.spinner className='size-3 animate-spin' />
        AI 分析中
      </span>
    );
  } else if (status === 'succeeded') {
    const metaTitle = [
      summary?.analyzedReviewCount ? `已分析 ${summary.analyzedReviewCount} 条评论` : '',
      summary?.analyzedAsinCount && summary.analyzedAsinCount > 1
        ? `覆盖 ${summary.analyzedAsinCount} 款`
        : '',
      summary?.latestAnalysisAt ? `分析时间 ${formatDateTimeShort(summary.latestAnalysisAt)}` : ''
    ]
      .filter(Boolean)
      .join(' · ');
    analysisBadge = (
      <span
        className='inline-flex items-center whitespace-nowrap rounded-md bg-emerald-500/12 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:text-emerald-300'
        title={metaTitle || '已完成 AI 评论分析'}
      >
        已 AI 分析
      </span>
    );
  } else if (status === 'failed' || status === 'unknown') {
    analysisBadge = (
      <span className='inline-flex items-center whitespace-nowrap rounded-md bg-rose-500/12 px-2 py-0.5 text-[11px] font-medium text-rose-700 dark:text-rose-300'>
        AI 分析失败
      </span>
    );
  } else if (hasInsights) {
    analysisBadge = (
      <span className='inline-flex items-center whitespace-nowrap rounded-md bg-emerald-500/12 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:text-emerald-300'>
        已有洞察
      </span>
    );
  } else if (reviewCount > 0) {
    analysisBadge = (
      <span className='inline-flex items-center whitespace-nowrap rounded-md bg-amber-500/15 px-2 py-0.5 text-[11px] font-medium text-amber-700 dark:text-amber-300'>
        待 AI 分析
      </span>
    );
  }

  return (
    <div className='space-y-2 text-[11px]'>
      <div className='flex flex-wrap items-center gap-1.5'>
        {acquisitionBadge}
        {analysisBadge}
      </div>

      {overview ? (
        <p className='line-clamp-2 leading-5 text-foreground/90' title={overview}>
          {overview}
        </p>
      ) : null}

      {topPainPoints.length > 0 ? (
        <div className='flex flex-wrap items-center gap-1'>
          <span className='shrink-0 font-medium text-rose-700 dark:text-rose-300'>痛点</span>
          {topPainPoints.map((tag) => (
            <span
              key={tag}
              className='max-w-[130px] truncate rounded bg-rose-500/10 px-1.5 py-0.5 text-[10px] text-rose-700 dark:text-rose-300'
              title={tag}
            >
              {tag}
            </span>
          ))}
          {painPointCount > topPainPoints.length ? (
            <span className='text-[10px] text-muted-foreground tabular-nums'>
              +{painPointCount - topPainPoints.length}
            </span>
          ) : null}
        </div>
      ) : null}

      {topDelightPoints.length > 0 ? (
        <div className='flex flex-wrap items-center gap-1'>
          <span className='shrink-0 font-medium text-emerald-700 dark:text-emerald-300'>爽点</span>
          {topDelightPoints.map((tag) => (
            <span
              key={tag}
              className='max-w-[130px] truncate rounded bg-emerald-500/10 px-1.5 py-0.5 text-[10px] text-emerald-700 dark:text-emerald-300'
              title={tag}
            >
              {tag}
            </span>
          ))}
          {delightPointCount > topDelightPoints.length ? (
            <span className='text-[10px] text-muted-foreground tabular-nums'>
              +{delightPointCount - topDelightPoints.length}
            </span>
          ) : null}
        </div>
      ) : null}

      {!hasAnalysisResult ? (
        <p className='leading-5 text-muted-foreground'>
          {reviewCount > 0 ? '已获取评论，尚未生成分析结果' : '尚未获取评论与分析结果'}
        </p>
      ) : null}

      <button
        type='button'
        onClick={(e) => {
          e.stopPropagation();
          onOpenReviews();
        }}
        className='inline-flex items-center gap-1 text-[11px] font-medium text-primary underline-offset-4 hover:underline'
      >
        {hasAnalysisResult ? '查看评论分析' : reviewCount > 0 ? '去 AI 分析' : '去获取评论'}
      </button>
    </div>
  );
}

interface ResearchWorkspaceProps {
  initialRecordId?: string | null;
  onInitialRecordConsumed?: () => void;
}

export default function ResearchWorkspace({
  initialRecordId,
  onInitialRecordConsumed
}: ResearchWorkspaceProps) {
  const session = useSellerSession();
  const qc = useQueryClient();
  const marketplace = 'US';
  const [months, setMonths] = useState<12 | 24>(12);
  const [endMonth, setEndMonth] = useState('');
  const [keyword, setKeyword] = useState('');
  const [statuses, setStatuses] = useState<ResearchStatus[]>([]);
  const [manualStatus, setManualStatus] = useState('');
  const [highMarginOnly, setHighMarginOnly] = useState(false);
  const [minMarginPct, setMinMarginPct] = useState(25);
  const [trendLevels, setTrendLevels] = useState<string[]>([]);
  const [sortBy, setSortBy] = useState('updated_at');
  const [descending, setDescending] = useState(true);
  const [page, setPage] = useState(1);
  const pageSize = 20;

  const [quickMarketName, setQuickMarketName] = useState('');
  const [quickAsin, setQuickAsin] = useState('');
  const [quickError, setQuickError] = useState('');
  const [importOpen, setImportOpen] = useState(false);
  const importCallbacksRef = useRef<{
    onSubmitting?: (meta?: { batchId?: string }) => void;
    onCommitted?: () => void;
    onCommitFailed?: (message: string, meta?: { batchId?: string }) => void;
  }>({});
  const [reviewImport, setReviewImport] = useState<ExtensionPendingPush | null>(null);
  const [importBundle, setImportBundle] = useState<ExtensionPendingPush | null>(null);
  const [importInitialFile, setImportInitialFile] = useState<File | null>(null);
  const [importInitialKind, setImportInitialKind] = useState<
    'product_profile' | 'product_monthly' | 'keyword_monthly' | undefined
  >(undefined);
  const [importInitialApiResponses, setImportInitialApiResponses] = useState<
    import('@/lib/extension-bridge').ExtensionApiResponseCapture[] | undefined
  >(undefined);
  const [activeRecordId, setActiveRecordId] = useState<string | null>(null);
  const [activeRecordTab, setActiveRecordTab] = useState<DetailTabKey>('overview');

  const openRecord = (recordId: string, tab: DetailTabKey = 'overview') => {
    setActiveRecordTab(tab);
    setActiveRecordId(recordId);
  };

  const pushHandlerRef = useRef<(item: ExtensionPendingPush) => Promise<void>>(async () => {});
  pushHandlerRef.current = async (item: ExtensionPendingPush) => {
    // Old extensions may still deliver archived Amazon review payloads.
    if ((item as { type: string }).type === 'amazon_reviews') {
      setQuickError('亚马逊评论采集已停用，请使用卖家精灵扩展读取原始评论。');
      return;
    }
    if (
      item.type === 'sellersprite_reviews' &&
      item.asin &&
      (item.pageHtml || item.pageHtmlBatches?.length)
    ) {
      setReviewImport(item);
      return;
    }
    if (item.type === 'sellersprite_bundle' && item.files?.length && item.asin) {
      setImportBundle(item);
      return;
    }
    if (item.type === 'sellersprite_csv' && item.csvText && item.fileName) {
      const file = new File([item.csvText], item.fileName, { type: 'text/csv;charset=utf-8' });
      setImportInitialKind(item.csvKind || 'product_monthly');
      setImportInitialFile(file);
      setImportInitialApiResponses(item.apiResponses);
      setImportOpen(true);
      return;
    }
    if (item.type === 'amazon_product' && item.asin && item.pageHtml) {
      setQuickError('');
      try {
        const rec = await ensureMutation.mutateAsync({
          marketplace: item.marketplace || marketplace,
          asin: item.asin
        });
        await fetchResearchProductFromAmazon({
          marketplace: item.marketplace || marketplace,
          researchId: rec.id,
          asin: item.asin,
          pageHtml: item.pageHtml,
          pageUrl: item.pageUrl,
          clientSource: 'amazon_extension'
        });
        setActiveRecordId(rec.id);
      } catch (err) {
        setQuickError(err instanceof Error ? err.message : '导入扩展推送的亚马逊商品失败。');
      }
    }
  };

  useEffect(() => {
    if (typeof window === 'undefined') return;
    const params = new URLSearchParams(window.location.search);
    const pushId = params.get('ext_push');
    if (pushId) {
      void consumePendingExtensionPush(pushId).then((item) => {
        if (item) {
          void pushHandlerRef.current(item);
        }
      });
    }
    return subscribeExtensionPushes((item) => {
      void pushHandlerRef.current(item);
    });
  }, []);

  useEffect(() => {
    if (initialRecordId) {
      setActiveRecordId(initialRecordId);
      onInitialRecordConsumed?.();
    }
  }, [initialRecordId, onInitialRecordConsumed]);

  const debouncedKeyword = useDebounce(keyword, 300);

  const filters = useMemo<ListResearchFilters>(
    () => ({
      marketplace,
      months,
      endMonth: endMonth || undefined,
      keyword: debouncedKeyword.trim() || undefined,
      statuses,
      manualStatus: manualStatus || undefined,
      highMarginOnly,
      minProfitMarginBp: highMarginOnly ? Math.round(minMarginPct * 100) : undefined,
      trendLevels,
      sortBy,
      descending,
      page,
      pageSize
    }),
    [
      marketplace,
      months,
      endMonth,
      debouncedKeyword,
      statuses,
      manualStatus,
      highMarginOnly,
      minMarginPct,
      trendLevels,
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
    const name = quickMarketName.trim();
    if (!asin) {
      setQuickError('请输入 10 位商品 Amazon ASIN。');
      return;
    }
    setQuickError('');
    try {
      const rec = await ensureMutation.mutateAsync({
        marketplace,
        asin,
        name: name || undefined,
        createNew: Boolean(name)
      });
      setQuickMarketName('');
      setQuickAsin('');
      setActiveRecordId(rec.id);
    } catch (err) {
      setQuickError(err instanceof Error ? err.message : '创建或定位市场调研失败。');
    }
  }

  function toggleStatus(st: ResearchStatus) {
    setPage(1);
    setStatuses((prev) => (prev.includes(st) ? prev.filter((item) => item !== st) : [...prev, st]));
  }

  const data = listQuery.data;
  const canManage = session.role === 'owner' || session.role === 'member';
  const [chosen, setChosen] = useState<string[]>([]);
  const [selection, setSelection] = useState<ManageSelection | null>(null);
  const selected = (data?.items ?? []).filter(
    (i) => chosen.includes(i.record.id) && !i.record.groupMembers?.length
  );
  const visibleItems = data?.items ?? [];
  const total = Number(data?.total || 0);
  const totalPages = Math.max(1, Math.ceil(total / pageSize));

  return (
    <div className='min-w-0 space-y-5'>
      {selection && canManage && (
        <ResearchManageDialog
          selection={selection}
          close={() => setSelection(null)}
          refresh={async () => {
            setChosen([]);
            if (selection.action === 'withdraw' && data?.items.length === 1 && page > 1)
              setPage(page - 1);
            await Promise.all([
              qc.invalidateQueries({ queryKey: researchKeys.all(session.workspaceId) }),
              qc.invalidateQueries({ queryKey: ['screening', session.workspaceId] })
            ]);
          }}
        />
      )}
      {/* Top Action Bar */}
      <div className='flex flex-wrap items-center justify-between gap-3 rounded-2xl border bg-card p-4 shadow-xs'>
        <div className='flex flex-wrap items-center gap-2.5'>
          <span className='inline-flex items-center gap-1 rounded-md bg-primary/10 px-2.5 py-1 text-xs font-semibold text-primary'>
            US 站 · USD
          </span>
          <div className='inline-flex rounded-md border p-0.5 text-xs'>
            {/* ui-guard-ignore: segmented period tab trigger */}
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
            {/* ui-guard-ignore: segmented period tab trigger */}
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
              aria-label='统计截止月'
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
              value={quickMarketName}
              onChange={(e) => setQuickMarketName(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') void handleQuickEnsure();
              }}
              aria-label='市场名称（可选）'
              placeholder='市场名称（填则新建市场）'
              maxLength={128}
              className='w-44 rounded-md border bg-background px-2.5 py-1.5 text-xs'
            />
            <input
              type='text'
              value={quickAsin}
              onChange={(e) => setQuickAsin(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') void handleQuickEnsure();
              }}
              aria-label='商品 ASIN'
              placeholder='商品 ASIN'
              className='w-40 rounded-md border bg-background px-2.5 py-1.5 font-mono text-xs'
            />
            <Button
              type='button'
              variant='outline'
              size='sm'
              disabled={ensureMutation.isPending}
              onClick={() => void handleQuickEnsure()}
              className='text-xs'
            >
              <Icons.ecomPlus className='size-3.5' />
              开始调研
            </Button>
          </div>
          <Button
            type='button'
            variant='default'
            size='sm'
            onClick={() => {
              setImportInitialFile(null);
              setImportInitialKind(undefined);
              setImportInitialApiResponses(undefined);
              setImportOpen(true);
            }}
            className='text-xs'
          >
            <Icons.ecomFileText className='size-3.5' />
            导入数据
          </Button>
        </div>
      </div>

      {quickError ? (
        <div className='rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive'>
          {quickError}
        </div>
      ) : null}

      {/* Summary counts reflect the current server-side filters. */}
      <div className='grid grid-cols-[repeat(auto-fit,minmax(min(100%,17rem),1fr))] gap-4'>
        <article className='flex min-w-0 flex-col gap-4 rounded-2xl border bg-card p-5'>
          <header className='flex flex-wrap items-center justify-between gap-2'>
            <h2 className='text-sm font-medium text-muted-foreground'>调研池商品数</h2>
            <span className='rounded-full bg-muted px-2.5 py-1 text-[11px] text-muted-foreground'>
              当前筛选结果
            </span>
          </header>
          <p className='flex flex-wrap items-baseline gap-x-2 gap-y-1'>
            <span className='text-4xl font-semibold tracking-tight tabular-nums'>
              {data ? formatInteger(data.kpis.researchCount) : '—'}
            </span>
            <span className='text-xs text-muted-foreground'>个商品 · 按子 ASIN</span>
          </p>
        </article>
        <article className='flex min-w-0 flex-col gap-4 rounded-2xl border bg-card p-5'>
          <header className='flex flex-wrap items-center justify-between gap-2'>
            <h2 className='text-sm font-medium text-muted-foreground'>建议开发</h2>
            <span className='rounded-full bg-emerald-500/10 px-2.5 py-1 text-[11px] text-emerald-700 dark:text-emerald-300'>
              人工调研结论
            </span>
          </header>
          <p className='flex flex-wrap items-baseline gap-x-2 gap-y-1'>
            <span className='text-4xl font-semibold tracking-tight text-emerald-600 tabular-nums dark:text-emerald-400'>
              {data ? formatInteger(data.kpis.approvedCount) : '—'}
            </span>
            <span className='text-xs text-muted-foreground'>个商品 · 按子 ASIN</span>
          </p>
        </article>
        <article className='flex min-w-0 flex-col gap-4 rounded-2xl border bg-card p-5'>
          <header className='flex flex-wrap items-center justify-between gap-2'>
            <h2 className='text-sm font-medium text-muted-foreground'>已关联竞品数</h2>
            <span className='rounded-full bg-amber-500/10 px-2.5 py-1 text-[11px] text-amber-700 dark:text-amber-300'>
              竞品对比
            </span>
          </header>
          <p className='flex flex-wrap items-baseline gap-x-2 gap-y-1'>
            <span className='text-4xl font-semibold tracking-tight tabular-nums'>
              {data ? formatInteger(data.kpis.competitorLinkCount) : '—'}
            </span>
            <span className='text-xs text-muted-foreground'>条关联 · 同一竞品可重复计数</span>
          </p>
        </article>
      </div>

      {/* Filter Bar */}
      <div className='rounded-2xl border bg-card p-4 text-xs shadow-xs'>
        <div className='flex flex-wrap items-center gap-3'>
          <div className='relative w-full sm:w-80 sm:flex-none'>
            <Icons.search className='pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground' />
            <input
              type='search'
              value={keyword}
              onChange={(e) => {
                setKeyword(e.target.value);
                setPage(1);
              }}
              onPaste={(e) => {
                const pasted = e.clipboardData?.getData('text');
                if (!pasted) return;
                const next = normalizeAsinSearchPaste(
                  pasted,
                  keyword,
                  e.currentTarget.selectionStart,
                  e.currentTarget.selectionEnd
                );
                if (next !== null) {
                  e.preventDefault();
                  setKeyword(next);
                  setPage(1);
                }
              }}
              autoCorrect='off'
              autoCapitalize='none'
              spellCheck={false}
              aria-label='搜索单个或多个 ASIN、标题或结论备注'
              placeholder='搜索 ASIN（支持多个）/ 标题 / 结论备注...'
              className='w-full rounded-md border bg-background py-1.5 pr-3 pl-8 text-xs'
            />
          </div>

          <div className='flex flex-wrap items-center gap-1.5'>
            {/* ui-guard-ignore: selectable status filter chip */}
            <button
              type='button'
              aria-pressed={statuses.length === 0}
              onClick={() => {
                setStatuses([]);
                setPage(1);
              }}
              className={cn(
                'min-h-8 rounded-lg px-3 py-1.5 font-medium transition-colors',
                statuses.length === 0
                  ? 'bg-primary text-primary-foreground'
                  : 'bg-muted/70 text-muted-foreground hover:bg-muted'
              )}
            >
              全部
            </button>
            {ALL_STATUSES.map((st) => {
              const active = statuses.includes(st);
              return (
                // ui-guard-ignore: selectable status filter chip
                <button
                  key={st}
                  type='button'
                  aria-pressed={active}
                  onClick={() => toggleStatus(st)}
                  className={cn(
                    'min-h-8 rounded-lg border px-3 py-1.5 text-xs transition-colors',
                    active ? 'border-primary bg-primary text-primary-foreground' : 'hover:bg-muted'
                  )}
                >
                  {STATUS_LABELS[st]}
                </button>
              );
            })}
          </div>
          {canManage && (
            <Button
              className='ml-auto'
              size='sm'
              disabled={selected.length < 2 || listQuery.isFetching}
              onClick={() => setSelection({ action: 'merge', items: selected })}
            >
              合并调研{selected.length ? '（' + selected.length + '）' : ''}
            </Button>
          )}
        </div>
        <div className='mt-4 flex flex-wrap items-center gap-3 border-t pt-3'>
          <select
            aria-label='上游初筛状态'
            value={manualStatus}
            onChange={(e) => {
              setManualStatus(e.target.value);
              setPage(1);
            }}
            className='rounded-md border bg-background px-2 py-1 text-xs'
          >
            <option value=''>全部上游初筛状态</option>
            <option value='pending'>初筛待处理</option>
            <option value='approved'>初筛保留</option>
            <option value='unsure'>初筛观察</option>
            <option value='rejected'>初筛淘汰</option>
          </select>

          <div className='inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1'>
            <label className='inline-flex min-h-6 items-center gap-1.5'>
              <input
                type='checkbox'
                aria-label='仅看高于上游毛利率下限的商品'
                checked={highMarginOnly}
                onChange={(e) => {
                  setHighMarginOnly(e.target.checked);
                  setPage(1);
                }}
              />
              <span>上游毛利 ≥</span>
            </label>
            <input
              type='number'
              aria-label='上游毛利率下限（%）'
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
          </div>

          {[
            { name: '近12月走势', levels: SALES_LEVELS },
            { name: '短期环比（历史较短）', levels: SHORT_LEVELS }
          ].map(({ name, levels }) => (
            <fieldset key={name} className='flex flex-wrap items-center gap-2 text-xs'>
              <legend className='sr-only'>{name}，可多选</legend>
              <span title='按近12个已结束月份中的有效记录判断走势，短期环比单独展示'>{name}</span>
              {Object.entries(levels).map(([level, label]) => (
                <label key={level} className='inline-flex items-center gap-1'>
                  <input
                    type='checkbox'
                    aria-label={label}
                    checked={trendLevels.includes(level)}
                    onChange={(e) => {
                      const checked = e.target.checked;
                      setTrendLevels((old) =>
                        checked ? [...old, level] : old.filter((v) => v !== level)
                      );
                      setPage(1);
                    }}
                  />
                  {label}
                </label>
              ))}
            </fieldset>
          ))}

          <div className='ml-auto flex items-center gap-1.5'>
            <select
              aria-label='排序依据'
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
            <Button
              type='button'
              variant='outline'
              size='xs'
              onClick={() => setDescending((d) => !d)}
            >
              {descending ? '降序' : '升序'}
            </Button>
          </div>
        </div>
      </div>

      {/* Responsive Data Table */}
      <div className='overflow-x-clip rounded-2xl border bg-card shadow-xs'>
        {/* Keyboard focus enables navigating this named table region. */}
        {/* oxlint-disable-next-line jsx-a11y/no-noninteractive-tabindex */}
        <div
          tabIndex={0}
          role='region'
          aria-label='商品调研工作台列表'
          className='overflow-x-clip focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring'
        >
          <table className='w-full table-fixed border-separate border-spacing-0 text-left text-xs'>
            <caption className='sr-only'>
              商品调研候选列表：初筛利润、销量趋势、核心词、竞品价格、评论分析和调研结论
            </caption>
            <thead className='sticky top-16 z-20 bg-muted text-muted-foreground md:top-14 [&_th]:bg-muted'>
              <tr>
                <th scope='col' className='w-[20%] border-b px-3 py-3 font-medium'>
                  <span className='inline-flex items-center gap-1'>
                    <span>商品信息</span>
                    <AsinHeaderCopyButton
                      allAsins={visibleItems.map((item) => item.record.targetAsin)}
                      selectedAsins={
                        canManage ? selected.map((item) => item.record.targetAsin) : undefined
                      }
                    />
                  </span>
                </th>
                <th scope='col' className='w-[11%] border-b px-2.5 py-3 font-medium'>
                  初筛与利润
                </th>
                <th scope='col' className='w-[15%] border-b px-2.5 py-3 font-medium'>
                  近 1～2 年销量表现
                </th>
                <th scope='col' className='w-[14%] border-b px-2.5 py-3 font-medium'>
                  核心词
                </th>
                <th scope='col' className='w-[10%] border-b px-2.5 py-3 font-medium'>
                  竞品格局摘要
                </th>
                <th scope='col' className='w-[14%] border-b px-2.5 py-3 font-medium'>
                  评论与分析
                </th>
                <th scope='col' className='w-[9%] border-b px-2.5 py-3 font-medium'>
                  调研结论与备注
                </th>
                <th scope='col' className='w-[7%] border-b px-3 py-3 text-right font-medium'>
                  操作
                </th>
              </tr>
            </thead>
            <tbody className='divide-y'>
              {listQuery.isLoading ? (
                <tr>
                  <td colSpan={8} className='px-4 py-12 text-center text-muted-foreground'>
                    <Icons.spinner className='mr-2 inline size-4 animate-spin' />
                    正在加载商品调研列表...
                  </td>
                </tr>
              ) : listQuery.isError ? (
                <tr>
                  <td colSpan={8} className='px-4 py-10 text-center text-destructive'>
                    {(listQuery.error as Error)?.message || '加载失败'}
                  </td>
                </tr>
              ) : !data || data.items.length === 0 ? (
                <tr>
                  <td colSpan={8} className='px-4 py-12 text-center text-muted-foreground'>
                    暂无调研记录。可在上方输入 ASIN
                    开始调研，或在「商品库」「利润表」中点击「调研」快速进入。
                  </td>
                </tr>
              ) : (
                visibleItems.map((item) => (
                  <tr
                    key={item.record.id}
                    className='cursor-pointer transition-colors hover:bg-muted/40'
                    onClick={(event) => {
                      if (
                        event.target instanceof Element &&
                        (event.target.closest('button, a, input, label') ||
                          !event.currentTarget.contains(event.target))
                      )
                        return;
                      openRecord(item.record.id, 'overview');
                    }}
                  >
                    <th scope='row' className='border-b px-3 py-4 align-top font-normal'>
                      <div className='flex items-start gap-2.5'>
                        {canManage ? (
                          !item.record.groupMembers?.length ? (
                            <input
                              type='checkbox'
                              aria-label={'选择调研 ' + item.record.targetAsin}
                              checked={chosen.includes(item.record.id)}
                              onChange={(e) =>
                                setChosen(
                                  e.target.checked
                                    ? [...selected.map((v) => v.record.id), item.record.id]
                                    : chosen.filter((id) => id !== item.record.id)
                                )
                              }
                            />
                          ) : (
                            <span className='w-4 shrink-0' aria-hidden='true' />
                          )
                        ) : null}
                        <ResearchProductImage
                          key={
                            item.product.imageUrl ||
                            item.upstream.imageUrl ||
                            item.record.targetAsin
                          }
                          item={item}
                        />
                        <div className='min-w-0 flex-1 space-y-1.5'>
                          {item.record.name || item.record.groupName ? (
                            <div className='flex items-center gap-1.5'>
                              <span className='rounded bg-primary/10 px-1.5 py-0.5 text-[11px] font-semibold text-primary'>
                                市场
                              </span>
                              <Button
                                type='button'
                                variant='link'
                                size='xs'
                                className='h-auto max-w-full justify-start truncate p-0 text-xs font-semibold text-foreground hover:text-primary'
                                onClick={() => openRecord(item.record.id, 'overview')}
                              >
                                {item.record.name || item.record.groupName}
                              </Button>
                            </div>
                          ) : null}
                          <div className='flex flex-wrap items-center gap-1.5 text-xs'>
                            <button
                              type='button'
                              className='break-all font-mono text-xs font-semibold tracking-tight underline-offset-4 hover:underline'
                              title='打开调研详情抽屉'
                              onClick={() => openRecord(item.record.id, 'overview')}
                            >
                              {item.record.targetAsin}
                            </button>
                            <AsinTools
                              asin={item.record.targetAsin}
                              marketplace={item.record.marketplace}
                            />
                            {item.product.fulfillment ? (
                              <span className='rounded-md bg-sky-500/10 px-2 py-0.5 text-[11px] text-sky-700 dark:text-sky-300'>
                                {item.product.fulfillment}
                              </span>
                            ) : null}
                            {item.record.groupMembers && item.record.groupMembers.length > 1 ? (
                              <span
                                className='rounded-md bg-muted px-2 py-0.5 text-[11px] text-muted-foreground'
                                title={`${item.record.groupName || '合并调研'}：${item.record.groupMembers.map((m) => m.asin).join('、')}`}
                              >
                                合并 {item.record.groupMembers.length} 款
                              </span>
                            ) : null}
                          </div>
                          <button
                            type='button'
                            aria-label={`打开 ${item.record.targetAsin} 调研详情抽屉`}
                            className='block w-full text-left hover:text-primary focus-visible:outline-2 focus-visible:outline-primary'
                            title='打开调研详情抽屉'
                            onClick={() => openRecord(item.record.id, 'overview')}
                          >
                            <BilingualProductTitle
                              product={{
                                title:
                                  item.product.titleEn ||
                                  item.product.title ||
                                  item.product.titleZh ||
                                  '暂无商品标题',
                                title_zh: item.product.titleZh || null
                              }}
                              singleLineSecondary
                            />
                          </button>
                          {item.product.parentAsin ? (
                            <ParentAsinBadge parentAsin={item.product.parentAsin} />
                          ) : null}
                        </div>
                      </div>
                    </th>
                    <td className='border-b px-2.5 py-4 align-top'>
                      <ProfitSummary item={item} />
                    </td>
                    <td className='border-b px-2.5 py-4 align-top'>
                      {(() => {
                        const totalSales = item.sparkline.reduce(
                          (acc, p) => acc + (p.sales !== undefined ? Number(p.sales) : 0),
                          0
                        );
                        const hasSales = item.sparkline.some((p) => p.sales !== undefined);
                        const hasLowerBound = item.sparkline.some(
                          (p) => p.sales !== undefined && p.salesLowerBound
                        );
                        const latestBsr = item.sparkline
                          .toReversed()
                          .find((p) => p.bsrRank !== undefined)?.bsrRank;
                        return (
                          <div className='space-y-1.5'>
                            <div className='flex flex-wrap items-end justify-between gap-2'>
                              <div>
                                <div className='text-[11px] text-muted-foreground'>
                                  近{months}月子体月均
                                </div>
                                <div className='mt-0.5 flex items-baseline gap-1'>
                                  <span className='text-lg font-bold tracking-tight text-foreground tabular-nums'>
                                    {item.stats.avgMonthlySalesLowerBound ? '≥ ' : ''}
                                    {formatInteger(item.stats.avgMonthlySales)}
                                  </span>
                                  {item.stats.avgMonthlySales !== undefined ? (
                                    <span className='text-[11px] text-muted-foreground'>件/月</span>
                                  ) : null}
                                </div>
                              </div>
                              <MiniSalesTrend
                                points={item.sparkline}
                                trend={
                                  item.stats.trendLevel === 'oscillating'
                                    ? 'oscillating'
                                    : item.stats.trend
                                }
                              />
                            </div>
                            <div className='flex flex-wrap items-center gap-1.5 text-[11px]'>
                              <span
                                className={cn(
                                  'inline-flex items-center rounded px-1.5 py-0.5 font-medium',
                                  item.stats.trendLevel === 'oscillating'
                                    ? 'bg-blue-500/10 text-blue-600 dark:text-blue-300'
                                    : trendBadgeClass(item.stats.trend)
                                )}
                              >
                                <span title={salesTrendHint(item.stats, item.sparkline)}>
                                  {salesTrendLabel(item.stats)}
                                </span>
                              </span>
                              {item.stats.changeBp !== undefined && (
                                <span
                                  className='basis-full text-muted-foreground'
                                  title={salesTrendHint(item.stats, item.sparkline)}
                                >
                                  {salesChangeLabel(item.stats)}
                                </span>
                              )}
                              {item.stats.recentAvgSales !== undefined && (
                                <span className='basis-full'>{recentSalesLabel(item.stats)}</span>
                              )}
                              {salesFeatures(item.stats) && (
                                <span className='basis-full text-muted-foreground'>
                                  {salesFeatures(item.stats)}
                                </span>
                              )}
                              {item.stats.trendLevel === 'short' && (
                                <span>近{item.stats.validSalesMonths}个月有数据</span>
                              )}
                              <span className='text-muted-foreground basis-full'>
                                {item.stats.quarterYoyBp !== undefined && (
                                  <>近3月同比 {formatBpPercent(item.stats.quarterYoyBp, true)} </>
                                )}
                                {item.stats.yoyBp !== undefined && (
                                  <>全年同比 {formatBpPercent(item.stats.yoyBp, true)}</>
                                )}
                              </span>
                              <span className='text-muted-foreground'>
                                {hasSales
                                  ? `累计 ${hasLowerBound ? '≥ ' : ''}${formatInteger(totalSales)}`
                                  : '暂无销量'}
                                {latestBsr ? ` · BSR #${formatInteger(latestBsr)}` : ''}
                              </span>
                            </div>
                            <div className='text-[11px] text-muted-foreground'>
                              有效观测 {item.stats.validSalesMonths}/{months} 个月
                              {hasLowerBound ? ' · ≥ 表示销量下限；月均按有效月份计算' : ''}
                            </div>
                          </div>
                        );
                      })()}
                    </td>
                    <td className='border-b px-2.5 py-4 align-top'>
                      {(() => {
                        const keywords =
                          item.keywords ?? (item.firstKeyword ? [item.firstKeyword] : []);
                        return keywords.length ? (
                          <div className='text-[11px]'>
                            <div className='mb-2 text-muted-foreground'>
                              核心词（{keywords.length}）
                            </div>
                            <ol className='list-decimal space-y-1.5 pl-4'>
                              {keywords.map((keyword) => (
                                <li key={keyword.id}>
                                  <div className='flex flex-wrap items-baseline justify-between gap-x-2'>
                                    <span className='break-words font-medium text-foreground'>
                                      <span lang='en'>{keyword.text}</span>
                                      {keyword.textZh?.trim() &&
                                      keyword.textZh.trim() !== keyword.text ? (
                                        <span
                                          lang='zh-CN'
                                          className='ml-1 font-normal text-muted-foreground'
                                        >
                                          · {keyword.textZh.trim()}
                                        </span>
                                      ) : null}
                                    </span>
                                    <span className='whitespace-nowrap text-muted-foreground'>
                                      月搜 {formatInteger(keyword.latestSearchVolume)}
                                    </span>
                                  </div>
                                </li>
                              ))}
                            </ol>
                          </div>
                        ) : (
                          <span className='text-muted-foreground'>暂无核心词</span>
                        );
                      })()}
                    </td>
                    <td className='border-b px-2.5 py-4 align-top'>
                      <CompetitionSummary item={item} />
                    </td>
                    <td className='border-b px-2.5 py-4 align-top'>
                      <ReviewAnalysisSummaryCell
                        item={item}
                        onOpenReviews={() => openRecord(item.record.id, 'reviews')}
                      />
                    </td>
                    <td className='border-b px-2.5 py-4 align-top'>
                      <span
                        className={cn(
                          'inline-flex items-center gap-1.5 whitespace-nowrap rounded-full px-2.5 py-1 text-[11px] font-medium',
                          STATUS_BADGE_CLASSES[item.record.status]
                        )}
                      >
                        <span aria-hidden='true' className='size-1.5 rounded-full bg-current' />
                        {STATUS_LABELS[item.record.status]}
                      </span>
                      <p className='mt-2 line-clamp-2 leading-5 text-muted-foreground'>
                        {item.record.noteSummary || '待补充调研结论'}
                      </p>
                      <div className='mt-2 text-[10px] text-muted-foreground'>
                        更新 {formatDateTimeShort(item.record.updatedAt)}
                      </div>
                    </td>
                    <td
                      className='border-b px-3 py-4 text-right align-top'
                      onClick={(e) => e.stopPropagation()}
                    >
                      <Button
                        type='button'
                        onClick={() => openRecord(item.record.id, 'overview')}
                        aria-label={'深度调研 ' + item.record.targetAsin}
                        className='min-h-8 whitespace-nowrap rounded-lg bg-primary px-2.5 py-1.5 text-xs font-medium text-primary-foreground hover:bg-primary/90'
                      >
                        深度调研
                      </Button>
                      {canManage && !item.record.groupMembers?.length && (
                        <div className='mt-2'>
                          <Button
                            variant='outline'
                            size='sm'
                            className='text-xs text-destructive'
                            onClick={() =>
                              setSelection({
                                action: 'withdraw',
                                items: [item]
                              })
                            }
                          >
                            放弃调研
                          </Button>
                        </div>
                      )}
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
            <Button
              type='button'
              variant='outline'
              size='xs'
              disabled={page <= 1}
              onClick={() => setPage((p) => Math.max(1, p - 1))}
            >
              上一页
            </Button>
            <Button
              type='button'
              variant='outline'
              size='xs'
              disabled={page >= totalPages}
              onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
            >
              下一页
            </Button>
          </div>
        </div>
      </div>

      {activeRecordId ? (
        <ResearchDetailDrawer
          open
          marketplace={marketplace}
          researchId={activeRecordId}
          initialTab={activeRecordTab}
          months={months}
          endMonth={endMonth || undefined}
          onImportCsvFile={(kind, file, onCommitted, lifecycle, apiResponses) => {
            importCallbacksRef.current = {
              onCommitted,
              onSubmitting: lifecycle?.onSubmitting,
              onCommitFailed: lifecycle?.onCommitFailed
            };
            setImportInitialKind(kind);
            setImportInitialFile(file);
            setImportInitialApiResponses(apiResponses);
            setImportOpen(true);
          }}
          onClose={() => {
            setActiveRecordId(null);
            setActiveRecordTab('overview');
            void qc.refetchQueries({
              queryKey: researchKeys.lists(session.workspaceId, marketplace),
              type: 'active',
              stale: true
            });
          }}
        />
      ) : null}

      {importOpen ? (
        <ResearchImportDialog
          open
          marketplace={marketplace}
          initialFile={importInitialFile}
          initialKind={importInitialKind}
          initialApiResponses={importInitialApiResponses}
          onSubmitting={(meta) => {
            importCallbacksRef.current.onSubmitting?.(meta);
          }}
          onCommitted={() => {
            const cb = importCallbacksRef.current.onCommitted;
            importCallbacksRef.current = {};
            cb?.();
          }}
          onCommitFailed={(message, meta) => {
            importCallbacksRef.current.onCommitFailed?.(message, meta);
          }}
          onClose={() => {
            importCallbacksRef.current = {};
            setImportOpen(false);
            setImportInitialFile(null);
            setImportInitialKind(undefined);
            setImportInitialApiResponses(undefined);
          }}
        />
      ) : null}

      {reviewImport ? (
        <ResearchSellerSpriteReviewImportDialog
          key={reviewImport.id}
          item={reviewImport}
          onClose={() => setReviewImport(null)}
        />
      ) : null}
      {importBundle ? (
        <ResearchBundleImportDialog
          key={importBundle.id}
          item={importBundle}
          onClose={() => setImportBundle(null)}
        />
      ) : null}
    </div>
  );
}
