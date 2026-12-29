'use client';

import { memo, useDeferredValue, useEffect, useId, useMemo, useRef, useState } from 'react';
import ExtensionSlot from '@/components/ExtensionSlot';
import { Icons } from '@/components/icons';
import ProductIdentity from '@/components/product/ProductIdentity';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import type { ReviewInsight, ReviewInsightType } from '../types';
import {
  buildSideBySideMatrix,
  classifyInsightDimension,
  type ConsolidatedInsightsModel,
  type ProductReviewSummary,
  type ProductStarStats
} from '../review-comparison';

export function ProductStarMicroBar({
  stars,
  compact = false
}: {
  stars: ProductStarStats;
  compact?: boolean;
}) {
  if (stars.rated <= 0) {
    return <div className='text-[11px] text-muted-foreground'>暂无有效星级样本</div>;
  }
  const pct = (n: number) => ((stars.dist[n] / stars.rated) * 100).toFixed(1);
  return (
    <div className='space-y-1'>
      <div
        className='flex h-1.5 w-full overflow-hidden rounded-full bg-muted'
        title={`5★ ${stars.dist[5]} / 4★ ${stars.dist[4]} / 3★ ${stars.dist[3]} / 2★ ${stars.dist[2]} / 1★ ${stars.dist[1]}`}
      >
        <div style={{ width: `${pct(5)}%` }} className='bg-emerald-500' />
        <div style={{ width: `${pct(4)}%` }} className='bg-emerald-400/80' />
        <div style={{ width: `${pct(3)}%` }} className='bg-amber-400' />
        <div style={{ width: `${pct(2)}%` }} className='bg-rose-400' />
        <div style={{ width: `${pct(1)}%` }} className='bg-rose-600' />
      </div>
      <div
        className={cn(
          'flex flex-wrap items-center justify-between gap-x-2 text-muted-foreground tabular-nums',
          compact ? 'text-[10px]' : 'text-[11px]'
        )}
      >
        <span>5★ {stars.fiveStarPct.toFixed(0)}%</span>
        <span>低星(1-2★) {stars.lowStarPct.toFixed(0)}%</span>
      </div>
    </div>
  );
}

function ProductBadge({ summary }: { summary?: ProductReviewSummary }) {
  if (!summary) {
    return (
      <span className='inline-flex items-center rounded-full border border-border bg-muted/60 px-2 py-0.5 text-[10px] font-medium text-muted-foreground'>
        全部竞品通用
      </span>
    );
  }
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-[10px] font-medium',
        summary.accent.badgeClass
      )}
    >
      <span className={cn('size-1.5 shrink-0 rounded-full', summary.accent.dotClass)} />
      <span className='font-mono'>{summary.asin}</span>
      <span>· {summary.roleLabel}</span>
    </span>
  );
}

/* ==================== 1. TOP PRODUCT FEATURE MATRIX ==================== */

interface MatrixProps {
  summaries: ProductReviewSummary[];
  focusedAsin: string;
  compareAsins: string[];
  marketplace?: string;
  researchId?: string;
  fetchingAsin?: string | null;
  isFetchingAny?: boolean;
  onSelectProduct: (asin: string) => void;
  onToggleCompare: (asin: string) => void;
  onOpenCompareTab: () => void;
  onOpenAnalyzeForAsin?: (asin: string) => void;
  onFetchReviewsForAsin?: (asin: string) => void;
}

export function ProductFeatureMatrix({
  summaries,
  focusedAsin,
  compareAsins,
  marketplace,
  researchId,
  fetchingAsin,
  isFetchingAny = false,
  onSelectProduct,
  onToggleCompare,
  onOpenCompareTab,
  onOpenAnalyzeForAsin,
  onFetchReviewsForAsin
}: MatrixProps) {
  if (summaries.length === 0) return null;

  return (
    <div className='space-y-2.5'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex flex-wrap items-center gap-2 text-xs'>
          <span className='font-semibold text-foreground'>商品评论特征矩阵</span>
          <span className='text-[11px] text-muted-foreground'>
            点击商品卡片查看单品详情；勾选至少 2 款可按维度并排对比（与销量走势勾选联动）
          </span>
        </div>
        <div className='flex items-center gap-2 text-xs'>
          <span className='text-[11px] text-muted-foreground tabular-nums'>
            已选对比 {compareAsins.length} 款
          </span>
          {compareAsins.length >= 2 ? (
            <button
              type='button'
              onClick={onOpenCompareTab}
              className='inline-flex items-center gap-1 rounded-md border border-primary/40 bg-primary/10 px-2.5 py-1 text-[11px] font-medium text-primary hover:bg-primary/15'
            >
              <Icons.ecomBarChart3 className='size-3' />
              进入并排对比 ({compareAsins.length})
            </button>
          ) : null}
        </div>
      </div>

      <div className='grid gap-2.5 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-5'>
        {summaries.map((s) => {
          const isFocused = focusedAsin.toUpperCase() === s.asin.toUpperCase();
          const isCompared = compareAsins.includes(s.asin);
          return (
            <div
              key={s.asin}
              className={cn(
                'group relative flex flex-col justify-between gap-2.5 rounded-xl border bg-background p-3 text-xs transition-all',
                isFocused
                  ? cn('ring-2', s.accent.borderClass, s.accent.ringClass)
                  : 'border-border/80 hover:border-primary/40'
              )}
            >
              {/* Top row: Role + Compare Checkbox */}
              <div className='space-y-1.5'>
                <div className='flex items-center justify-between gap-1.5'>
                  <button
                    type='button'
                    onClick={() => onSelectProduct(s.asin)}
                    className='inline-flex min-w-0 items-center gap-1.5 text-left font-semibold text-foreground hover:text-primary'
                  >
                    <span className={cn('size-2 shrink-0 rounded-full', s.accent.dotClass)} />
                    <span className='truncate text-[11px]'>{s.roleLabel}</span>
                  </button>
                  <label className='inline-flex shrink-0 cursor-pointer items-center gap-1 rounded border border-border/80 bg-muted/30 px-1.5 py-0.5 text-[10px] text-muted-foreground hover:text-foreground'>
                    <input
                      type='checkbox'
                      checked={isCompared}
                      aria-label={`勾选 ${s.asin} 参与并排对比`}
                      onChange={() => onToggleCompare(s.asin)}
                      className='size-3 accent-primary'
                    />
                    <span>对比</span>
                  </label>
                </div>

                {/* Product identity body */}
                <ProductIdentity
                  variant='compact'
                  asin={s.asin}
                  marketplace={s.option.marketplace}
                  imageUrl={s.option.imageUrl}
                  titleZh={s.option.titleZh}
                  titleEn={s.option.titleEn}
                  title={s.option.title}
                  onAsinClick={() => onSelectProduct(s.asin)}
                  asinTitle={`查看 ${s.asin} 单品评论详情`}
                />
                <div className='flex flex-wrap items-center justify-end gap-1 text-[11px] text-muted-foreground tabular-nums'>
                  <span>
                    {[s.option.priceText, s.option.ratingText ? `${s.option.ratingText}★` : null]
                      .filter(Boolean)
                      .join(' · ') || `${s.totalItems} 条样本`}
                  </span>
                </div>

                <ProductStarMicroBar stars={s.stars} compact />
              </div>

              {/* Bottom: Top Pain & Delight or AI CTA */}
              {s.hasInsights ? (
                <button
                  type='button'
                  onClick={() => onSelectProduct(s.asin)}
                  className='block w-full space-y-1.5 border-t border-border/70 pt-2 text-left'
                >
                  <div className='flex items-center justify-between text-[11px] font-medium tabular-nums'>
                    <span className='text-rose-600 dark:text-rose-400'>
                      痛点 {s.painPoints.length}
                    </span>
                    <span className='text-emerald-600 dark:text-emerald-400'>
                      爽点 {s.delightPoints.length}
                    </span>
                    <span className='text-[10px] text-muted-foreground'>
                      样本 {s.rawReviews.length}
                    </span>
                  </div>
                  {s.topPain ? (
                    <div
                      className='truncate rounded-md bg-rose-500/10 px-2 py-1 text-[11px] text-rose-700 dark:text-rose-300'
                      title={`${s.topPain.tag} (${s.topPain.mentionRatioPct.toFixed(1)}%)`}
                    >
                      痛：{s.topPain.tag}
                    </div>
                  ) : null}
                  {s.topDelight ? (
                    <div
                      className='truncate rounded-md bg-emerald-500/10 px-2 py-1 text-[11px] text-emerald-700 dark:text-emerald-300'
                      title={`${s.topDelight.tag} (${s.topDelight.mentionRatioPct.toFixed(1)}%)`}
                    >
                      爽：{s.topDelight.tag}
                    </div>
                  ) : null}
                </button>
              ) : (
                <div className='space-y-1.5 border-t border-border/70 pt-2 text-[11px]'>
                  <div className='text-muted-foreground'>
                    {s.rawReviews.length > 0
                      ? `已采 ${s.rawReviews.length} 条，尚未提炼特点`
                      : '暂未采集评论或录入洞察'}
                  </div>
                  {onOpenAnalyzeForAsin && s.rawReviews.length > 0 ? (
                    <div className='flex flex-wrap items-center gap-1.5'>
                      <Button
                        type='button'
                        variant='outline'
                        size='xs'
                        onClick={() => onOpenAnalyzeForAsin(s.asin)}
                        className='flex-1 border-indigo-500/40 bg-indigo-500/10 text-indigo-700 hover:bg-indigo-500/20 dark:text-indigo-300'
                      >
                        <Icons.sparkles className='size-3' />
                        AI 分析
                      </Button>
                      <Button
                        type='button'
                        variant='outline'
                        size='xs'
                        onClick={() => onSelectProduct(s.asin)}
                        className='text-muted-foreground hover:text-foreground'
                      >
                        查看详情
                      </Button>
                    </div>
                  ) : (
                    <div className='flex flex-wrap items-center gap-1.5'>
                      {onFetchReviewsForAsin ? (
                        <ExtensionSlot
                          slot='research-reviews'
                          variant='primary'
                          asin={s.asin}
                          marketplace={marketplace}
                          researchId={researchId}
                          page={1}
                          label={fetchingAsin === s.asin ? '获取中...' : '获取评论'}
                          busy={fetchingAsin === s.asin}
                          disabled={isFetchingAny}
                          onAction={() => onFetchReviewsForAsin(s.asin)}
                        />
                      ) : null}
                      <Button
                        type='button'
                        variant='outline'
                        size='xs'
                        onClick={() => onSelectProduct(s.asin)}
                        className='flex-1 text-muted-foreground hover:text-foreground'
                      >
                        查看单品详情
                      </Button>
                    </div>
                  )}
                </div>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}

/* ==================== SHARED INSIGHT CARD ==================== */

interface InsightCardProps {
  item: ReviewInsight;
  summary?: ProductReviewSummary;
  showProductBadge?: boolean;
  isCommon?: boolean;
  isDeleting: boolean;
  onEdit: (item: ReviewInsight) => void;
  onDelete: (item: ReviewInsight) => void;
  onViewQuote?: (item: ReviewInsight) => void;
}

function StructuredInsightCard({
  item,
  summary,
  showProductBadge = false,
  isCommon,
  isDeleting,
  onEdit,
  onDelete,
  onViewQuote
}: InsightCardProps) {
  const isPain = item.insightType === 'pain_point';
  const dim = classifyInsightDimension(item);
  const barWidth = Math.min(100, Math.max(0, item.mentionRatioPct));

  return (
    <article
      className={cn(
        'flex flex-col justify-between gap-2.5 rounded-xl border p-3.5 text-xs',
        isPain
          ? 'border-rose-500/25 bg-rose-500/[0.03]'
          : 'border-emerald-500/25 bg-emerald-500/[0.03]'
      )}
    >
      <div className='space-y-2'>
        <div className='flex items-start justify-between gap-2'>
          <div className='flex flex-wrap items-center gap-1.5'>
            <span
              className={cn(
                'inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[10px] font-semibold',
                isPain
                  ? 'bg-rose-500/15 text-rose-700 dark:text-rose-300'
                  : 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
              )}
            >
              {isPain ? (
                <Icons.ecomThumbsDown className='size-3' />
              ) : (
                <Icons.ecomThumbsUp className='size-3' />
              )}
              {isPain ? '差评痛点' : '好评爽点'}
            </span>
            <span className='rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground'>
              {dim.label}
            </span>
            {showProductBadge ? <ProductBadge summary={summary} /> : null}
            {isCommon !== undefined ? (
              <span
                className={cn(
                  'rounded-full border px-1.5 py-0.5 text-[10px] font-medium',
                  isCommon
                    ? 'border-amber-500/40 bg-amber-500/10 text-amber-800 dark:text-amber-300'
                    : 'border-sky-500/35 bg-sky-500/10 text-sky-700 dark:text-sky-300'
                )}
              >
                {isCommon ? '品类共性' : '单品独有'}
              </span>
            ) : null}
            {item.source === 'llm' ? (
              <span className='inline-flex items-center gap-0.5 rounded-full bg-indigo-500/15 px-1.5 py-0.5 text-[10px] font-semibold text-indigo-700 dark:text-indigo-300'>
                <Icons.sparkles className='size-2.5' />
                AI
              </span>
            ) : null}
          </div>

          <div className='flex shrink-0 items-center gap-2'>
            {onViewQuote && (item.sampleQuote || item.sampleQuoteZh) ? (
              <button
                type='button'
                onClick={() => onViewQuote(item)}
                className='text-[11px] text-primary hover:underline'
              >
                引文
              </button>
            ) : null}
            <button
              type='button'
              onClick={() => onEdit(item)}
              className='text-[11px] text-muted-foreground hover:text-foreground hover:underline'
            >
              编辑
            </button>
            <button
              type='button'
              disabled={isDeleting}
              onClick={() => onDelete(item)}
              className='text-[11px] text-destructive hover:underline disabled:opacity-50'
            >
              删除
            </button>
          </div>
        </div>

        <div className='flex items-baseline justify-between gap-2'>
          <h4 className='text-sm font-semibold leading-snug text-foreground'>{item.tag}</h4>
          <div className='shrink-0 text-right tabular-nums'>
            <span
              className={cn(
                'text-sm font-bold',
                isPain
                  ? 'text-rose-600 dark:text-rose-400'
                  : 'text-emerald-600 dark:text-emerald-400'
              )}
            >
              {item.mentionRatioPct.toFixed(1)}%
            </span>
            {item.mentionCount > 0 ? (
              <span className='ml-1 text-[11px] text-muted-foreground'>
                ({item.mentionCount} 条)
              </span>
            ) : null}
          </div>
        </div>

        <div className='h-1.5 w-full overflow-hidden rounded-full bg-muted'>
          <div
            style={{ width: `${barWidth}%` }}
            className={cn('h-full rounded-full', isPain ? 'bg-rose-500' : 'bg-emerald-500')}
          />
        </div>

        {item.sampleQuote || item.sampleQuoteZh ? (
          <blockquote className='space-y-1 rounded-lg border-l-2 border-muted-foreground/40 bg-background/70 px-2.5 py-1.5 text-[11px]'>
            {item.sampleQuoteZh ? (
              <p className='line-clamp-3 leading-relaxed text-foreground'>{item.sampleQuoteZh}</p>
            ) : null}
            {item.sampleQuote ? (
              <p
                lang='en'
                className={cn(
                  'line-clamp-3 italic leading-relaxed text-muted-foreground',
                  item.sampleQuoteZh ? 'border-t border-border/50 pt-1 text-[10.5px]' : ''
                )}
              >
                “{item.sampleQuote}”
              </p>
            ) : null}
          </blockquote>
        ) : null}
      </div>

      {item.actionAdvice ? (
        <div className='flex items-start gap-1.5 rounded-lg bg-background/85 px-2.5 py-2 text-[11px]'>
          <Icons.ecomLightbulb className='mt-0.5 size-3.5 shrink-0 text-amber-500' />
          <div>
            <span className='font-semibold text-foreground'>
              {isPain ? '改进切入点：' : '核心卖点建议：'}
            </span>
            <span className='text-muted-foreground'>{item.actionAdvice}</span>
          </div>
        </div>
      ) : null}
    </article>
  );
}

/* ==================== 2. TAB 1: CONSOLIDATED INSIGHTS ==================== */

interface ConsolidatedProps {
  model: ConsolidatedInsightsModel;
  summaryMap: Map<string, ProductReviewSummary>;
  isDeleting: boolean;
  onSelectProduct: (asin: string) => void;
  onEdit: (item: ReviewInsight) => void;
  onDelete: (item: ReviewInsight) => void;
  onViewQuote: (item: ReviewInsight) => void;
}

export function ConsolidatedInsightsPanel({
  model,
  summaryMap,
  isDeleting,
  onSelectProduct,
  onEdit,
  onDelete,
  onViewQuote
}: ConsolidatedProps) {
  const [typeFilter, setTypeFilter] = useState<'all' | 'pain_point' | 'delight_point'>('all');

  const hasAny =
    model.commonPains.length > 0 ||
    model.commonDelights.length > 0 ||
    model.uniqueByProduct.length > 0 ||
    model.unassignedInsights.length > 0;

  if (!hasAny) {
    return (
      <div className='rounded-xl border border-dashed bg-muted/10 px-4 py-10 text-center text-xs text-muted-foreground'>
        暂未提炼出差评痛点或好评爽点。可点击上方「AI 分析评论」或「录入洞察」生成各商品特点。
      </div>
    );
  }

  const showPains = typeFilter !== 'delight_point';
  const showDelights = typeFilter !== 'pain_point';

  return (
    <div className='space-y-5'>
      {/* Filter bar */}
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='inline-flex rounded-lg border bg-muted/40 p-0.5 text-xs'>
          {(
            [
              { key: 'all', label: '全部特点' },
              { key: 'pain_point', label: '仅看差评痛点' },
              { key: 'delight_point', label: '仅看好评爽点' }
            ] as const
          ).map((opt) => (
            <button
              key={opt.key}
              type='button'
              onClick={() => setTypeFilter(opt.key)}
              className={cn(
                'rounded-md px-2.5 py-1 font-medium transition-colors',
                typeFilter === opt.key
                  ? 'bg-background text-foreground shadow-2xs'
                  : 'text-muted-foreground hover:text-foreground'
              )}
            >
              {opt.label}
            </button>
          ))}
        </div>
        <div className='text-[11px] text-muted-foreground'>
          共性痛点维度 {model.commonPains.length} · 共性爽点维度 {model.commonDelights.length} ·
          含独有特点商品 {model.uniqueByProduct.length} 款
        </div>
      </div>

      {/* Section A: Common traits across >= 2 products */}
      <div className='space-y-3'>
        <div className='flex items-center justify-between gap-2'>
          <div>
            <h4 className='text-sm font-bold text-foreground'>
              多商品共性特点（品类通病与基础门槛）
            </h4>
            <p className='text-[11px] text-muted-foreground'>
              在 2 款及以上商品中共同出现的评价维度，代表品类级必改痛点或必须具备的基础卖点。
            </p>
          </div>
        </div>

        {(showPains && model.commonPains.length > 0) ||
        (showDelights && model.commonDelights.length > 0) ? (
          <div className='grid gap-3 md:grid-cols-2'>
            {showPains
              ? model.commonPains.map((cluster) => (
                  <div
                    key={`pain-${cluster.dimension.id}`}
                    className='space-y-2.5 rounded-xl border border-rose-500/30 bg-rose-500/[0.03] p-3.5 text-xs'
                  >
                    <div className='flex flex-wrap items-center justify-between gap-2'>
                      <div className='flex items-center gap-1.5'>
                        <span className='inline-flex items-center gap-1 rounded-full bg-rose-500/15 px-2 py-0.5 text-[10px] font-semibold text-rose-700 dark:text-rose-300'>
                          <Icons.ecomThumbsDown className='size-3' />
                          共性痛点
                        </span>
                        <span className='text-sm font-bold text-foreground'>
                          {cluster.dimension.label}
                        </span>
                      </div>
                      <span className='rounded-full border border-amber-500/40 bg-amber-500/10 px-2 py-0.5 text-[10px] font-semibold text-amber-800 dark:text-amber-300'>
                        涉及 {cluster.productAsins.length} 款商品
                      </span>
                    </div>

                    <div className='space-y-2'>
                      {cluster.items.map((item) => {
                        const s = summaryMap.get((item.competitorAsin || '').toUpperCase());
                        return (
                          <div
                            key={item.id}
                            className='rounded-lg border border-border/60 bg-background/80 p-2.5 space-y-1'
                          >
                            <div className='flex flex-wrap items-center justify-between gap-1.5'>
                              <button
                                type='button'
                                onClick={() => s && onSelectProduct(s.asin)}
                                className='hover:opacity-80'
                              >
                                <ProductBadge summary={s} />
                              </button>
                              <span className='font-bold text-rose-600 tabular-nums dark:text-rose-400'>
                                {item.mentionRatioPct.toFixed(1)}%
                                {item.mentionCount > 0 ? ` (${item.mentionCount}条)` : ''}
                              </span>
                            </div>
                            <div className='font-semibold text-foreground'>{item.tag}</div>
                            {item.actionAdvice ? (
                              <div className='text-[11px] text-muted-foreground'>
                                建议：{item.actionAdvice}
                              </div>
                            ) : null}
                          </div>
                        );
                      })}
                    </div>
                  </div>
                ))
              : null}

            {showDelights
              ? model.commonDelights.map((cluster) => (
                  <div
                    key={`delight-${cluster.dimension.id}`}
                    className='space-y-2.5 rounded-xl border border-emerald-500/30 bg-emerald-500/[0.03] p-3.5 text-xs'
                  >
                    <div className='flex flex-wrap items-center justify-between gap-2'>
                      <div className='flex items-center gap-1.5'>
                        <span className='inline-flex items-center gap-1 rounded-full bg-emerald-500/15 px-2 py-0.5 text-[10px] font-semibold text-emerald-700 dark:text-emerald-300'>
                          <Icons.ecomThumbsUp className='size-3' />
                          共性爽点
                        </span>
                        <span className='text-sm font-bold text-foreground'>
                          {cluster.dimension.label}
                        </span>
                      </div>
                      <span className='rounded-full border border-amber-500/40 bg-amber-500/10 px-2 py-0.5 text-[10px] font-semibold text-amber-800 dark:text-amber-300'>
                        涉及 {cluster.productAsins.length} 款商品
                      </span>
                    </div>

                    <div className='space-y-2'>
                      {cluster.items.map((item) => {
                        const s = summaryMap.get((item.competitorAsin || '').toUpperCase());
                        return (
                          <div
                            key={item.id}
                            className='rounded-lg border border-border/60 bg-background/80 p-2.5 space-y-1'
                          >
                            <div className='flex flex-wrap items-center justify-between gap-1.5'>
                              <button
                                type='button'
                                onClick={() => s && onSelectProduct(s.asin)}
                                className='hover:opacity-80'
                              >
                                <ProductBadge summary={s} />
                              </button>
                              <span className='font-bold text-emerald-600 tabular-nums dark:text-emerald-400'>
                                {item.mentionRatioPct.toFixed(1)}%
                                {item.mentionCount > 0 ? ` (${item.mentionCount}条)` : ''}
                              </span>
                            </div>
                            <div className='font-semibold text-foreground'>{item.tag}</div>
                            {item.actionAdvice ? (
                              <div className='text-[11px] text-muted-foreground'>
                                建议：{item.actionAdvice}
                              </div>
                            ) : null}
                          </div>
                        );
                      })}
                    </div>
                  </div>
                ))
              : null}
          </div>
        ) : (
          <div className='rounded-xl border border-dashed bg-muted/10 px-4 py-5 text-center text-xs text-muted-foreground'>
            目前尚未在多款商品间发现重合维度（分析更多竞品后会自动汇总品类共性特点）。
          </div>
        )}
      </div>

      {/* Section B: Unique traits per product */}
      <div className='space-y-3'>
        <div>
          <h4 className='text-sm font-bold text-foreground'>
            单品独有特点（差异化切入与竞品特色）
          </h4>
          <p className='text-[11px] text-muted-foreground'>
            仅在单款商品中突出的差评缺陷或好评卖点，便于精准定位差异化机会。
          </p>
        </div>

        {model.uniqueByProduct.length === 0 ? (
          <div className='rounded-xl border border-dashed bg-muted/10 px-4 py-5 text-center text-xs text-muted-foreground'>
            当前筛选下暂无单品独有特点。
          </div>
        ) : (
          <div className='space-y-3'>
            {model.uniqueByProduct.map(({ summary, pains, delights }) => {
              const filteredPains = showPains ? pains : [];
              const filteredDelights = showDelights ? delights : [];
              if (filteredPains.length === 0 && filteredDelights.length === 0) return null;

              return (
                <div
                  key={summary.asin}
                  className='space-y-3 rounded-xl border border-border/80 bg-muted/10 p-3.5'
                >
                  <div className='flex flex-wrap items-start justify-between gap-2 border-b border-border/60 pb-2.5'>
                    <ProductIdentity
                      variant='compact'
                      asin={summary.asin}
                      marketplace={summary.option.marketplace}
                      imageUrl={summary.option.imageUrl}
                      titleZh={summary.option.titleZh}
                      titleEn={summary.option.titleEn}
                      title={summary.option.title}
                      badges={<ProductBadge summary={summary} />}
                      className='min-w-0 flex-1'
                    />
                    <button
                      type='button'
                      onClick={() => onSelectProduct(summary.asin)}
                      className='shrink-0 text-[11px] font-medium text-primary hover:underline'
                    >
                      查看完整单品详情 →
                    </button>
                  </div>

                  <div className='grid gap-3 md:grid-cols-2'>
                    {filteredPains.map(({ item }) => (
                      <StructuredInsightCard
                        key={item.id}
                        item={item}
                        summary={summary}
                        isCommon={false}
                        isDeleting={isDeleting}
                        onEdit={onEdit}
                        onDelete={onDelete}
                        onViewQuote={onViewQuote}
                      />
                    ))}
                    {filteredDelights.map(({ item }) => (
                      <StructuredInsightCard
                        key={item.id}
                        item={item}
                        summary={summary}
                        isCommon={false}
                        isDeleting={isDeleting}
                        onEdit={onEdit}
                        onDelete={onDelete}
                        onViewQuote={onViewQuote}
                      />
                    ))}
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* Section C: Unassigned / general insights */}
      {model.unassignedInsights.length > 0 ? (
        <div className='space-y-2.5'>
          <h4 className='text-sm font-bold text-foreground'>未指定商品的通用洞察</h4>
          <div className='grid gap-3 md:grid-cols-2'>
            {model.unassignedInsights
              .filter(
                (i) =>
                  (showPains && i.insightType === 'pain_point') ||
                  (showDelights && i.insightType === 'delight_point')
              )
              .map((item) => (
                <StructuredInsightCard
                  key={item.id}
                  item={item}
                  showProductBadge
                  isDeleting={isDeleting}
                  onEdit={onEdit}
                  onDelete={onDelete}
                  onViewQuote={onViewQuote}
                />
              ))}
          </div>
        </div>
      ) : null}
    </div>
  );
}

/* ==================== 3. TAB 2: SINGLE PRODUCT DETAIL ==================== */

interface SingleDetailProps {
  summaries: ProductReviewSummary[];
  focusedSummary?: ProductReviewSummary;
  commonKeySet: Set<string>;
  isDeleting: boolean;
  marketplace?: string;
  researchId?: string;
  fetchingAsin?: string | null;
  isFetchingAny?: boolean;
  onSelectProduct: (asin: string) => void;
  onFetchReviewsForAsin?: (asin: string) => void;
  onOpenAnalyzeForAsin?: (asin: string) => void;
  onOpenCreateForAsin: (asin: string, type?: ReviewInsightType) => void;
  onEdit: (item: ReviewInsight) => void;
  onDelete: (item: ReviewInsight) => void;
  onViewQuote: (item: ReviewInsight) => void;
}

export function SingleProductDetailPanel({
  summaries,
  focusedSummary,
  commonKeySet,
  isDeleting,
  marketplace,
  researchId,
  fetchingAsin,
  isFetchingAny = false,
  onSelectProduct,
  onFetchReviewsForAsin,
  onOpenAnalyzeForAsin,
  onOpenCreateForAsin,
  onEdit,
  onDelete,
  onViewQuote
}: SingleDetailProps) {
  const active = focusedSummary || summaries[0];
  if (!active) {
    return (
      <div className='rounded-xl border border-dashed bg-muted/10 px-4 py-10 text-center text-xs text-muted-foreground'>
        当前调研暂无可查看的商品。
      </div>
    );
  }

  const isItemCommon = (item: ReviewInsight) => {
    const dim = classifyInsightDimension(item);
    return commonKeySet.has(`${item.insightType}::${dim.id}`);
  };

  return (
    <div className='space-y-4'>
      {/* Product switcher + summary header */}
      <div className='space-y-3 rounded-xl border border-border/80 bg-muted/15 p-3.5'>
        <div className='flex flex-wrap items-start justify-between gap-3'>
          <div className='min-w-0 flex-1 space-y-1.5'>
            <ProductIdentity
              variant='header'
              asin={active.asin}
              marketplace={active.option.marketplace}
              imageUrl={active.option.imageUrl}
              titleZh={active.option.titleZh}
              titleEn={active.option.titleEn}
              title={active.option.title}
              badges={<ProductBadge summary={active} />}
            />
            <div className='flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] text-muted-foreground tabular-nums'>
              {active.option.priceText ? <span>价格 {active.option.priceText}</span> : null}
              {active.option.ratingText ? <span>评分 {active.option.ratingText}★</span> : null}
              <span>已采集评论样本 {active.rawReviews.length} 条</span>
              <span className='text-rose-600 dark:text-rose-400'>
                痛点 {active.painPoints.length} 条
              </span>
              <span className='text-emerald-600 dark:text-emerald-400'>
                爽点 {active.delightPoints.length} 条
              </span>
            </div>
          </div>

          <div className='flex flex-wrap items-center gap-2'>
            {onFetchReviewsForAsin ? (
              <ExtensionSlot
                slot='research-reviews'
                variant='button'
                asin={active.asin}
                marketplace={marketplace}
                researchId={researchId}
                page={1}
                label={fetchingAsin === active.asin ? '获取中...' : '获取评论'}
                busy={fetchingAsin === active.asin}
                disabled={isFetchingAny}
                onAction={() => onFetchReviewsForAsin(active.asin)}
              />
            ) : null}
            {onOpenAnalyzeForAsin ? (
              <button
                type='button'
                onClick={() => onOpenAnalyzeForAsin(active.asin)}
                className='inline-flex items-center gap-1 rounded-md border border-indigo-500/40 bg-indigo-500/10 px-2.5 py-1.5 text-xs font-medium text-indigo-700 hover:bg-indigo-500/20 dark:text-indigo-300'
              >
                <Icons.sparkles className='size-3.5' />
                AI 分析该商品
              </button>
            ) : null}
            <button
              type='button'
              onClick={() => onOpenCreateForAsin(active.asin, 'pain_point')}
              className='inline-flex items-center gap-1 rounded-md border border-border bg-background px-2.5 py-1.5 text-xs font-medium text-foreground hover:bg-muted'
            >
              <Icons.ecomPlus className='size-3.5' />
              录入该商品洞察
            </button>
          </div>
        </div>

        {/* Per-product star breakdown + quick switch pills */}
        <div className='flex flex-wrap items-center justify-between gap-3 border-t border-border/60 pt-2.5'>
          <div className='w-full max-w-xs'>
            <ProductStarMicroBar stars={active.stars} />
          </div>
          {summaries.length > 1 ? (
            <div className='flex flex-wrap items-center gap-1.5'>
              <span className='text-[11px] text-muted-foreground'>快速切换：</span>
              {summaries.map((s) => (
                <button
                  key={s.asin}
                  type='button'
                  onClick={() => onSelectProduct(s.asin)}
                  className={cn(
                    'inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] transition-colors',
                    s.asin === active.asin
                      ? 'border-primary bg-primary/10 font-semibold text-primary'
                      : 'border-border bg-background text-muted-foreground hover:text-foreground'
                  )}
                >
                  <span className={cn('size-1.5 rounded-full', s.accent.dotClass)} />
                  <span className='font-mono'>{s.asin}</span>
                </button>
              ))}
            </div>
          ) : null}
        </div>
      </div>

      {/* Left / Right split: Pain Points vs Delight Points */}
      <div className='grid gap-4 md:grid-cols-2'>
        {/* Left: Pain Points */}
        <div className='space-y-2.5'>
          <div className='flex items-center justify-between rounded-lg border border-rose-500/25 bg-rose-500/5 px-3 py-2 text-xs'>
            <span className='inline-flex items-center gap-1.5 font-bold text-rose-700 dark:text-rose-300'>
              <Icons.ecomThumbsDown className='size-3.5' />
              差评痛点（产品改进切入点 · {active.painPoints.length}）
            </span>
            <button
              type='button'
              onClick={() => onOpenCreateForAsin(active.asin, 'pain_point')}
              className='text-[11px] text-rose-600 hover:underline dark:text-rose-400'
            >
              + 新增痛点
            </button>
          </div>
          {active.painPoints.length === 0 ? (
            <div className='rounded-xl border border-dashed bg-muted/10 px-4 py-8 text-center text-xs text-muted-foreground'>
              该商品暂无差评痛点记录。
            </div>
          ) : (
            <div className='space-y-3'>
              {active.painPoints.map((item) => (
                <StructuredInsightCard
                  key={item.id}
                  item={item}
                  summary={active}
                  isCommon={isItemCommon(item)}
                  isDeleting={isDeleting}
                  onEdit={onEdit}
                  onDelete={onDelete}
                  onViewQuote={onViewQuote}
                />
              ))}
            </div>
          )}
        </div>

        {/* Right: Delight Points */}
        <div className='space-y-2.5'>
          <div className='flex items-center justify-between rounded-lg border border-emerald-500/25 bg-emerald-500/5 px-3 py-2 text-xs'>
            <span className='inline-flex items-center gap-1.5 font-bold text-emerald-700 dark:text-emerald-300'>
              <Icons.ecomThumbsUp className='size-3.5' />
              好评爽点（核心卖点 · {active.delightPoints.length}）
            </span>
            <button
              type='button'
              onClick={() => onOpenCreateForAsin(active.asin, 'delight_point')}
              className='text-[11px] text-emerald-600 hover:underline dark:text-emerald-400'
            >
              + 新增爽点
            </button>
          </div>
          {active.delightPoints.length === 0 ? (
            <div className='rounded-xl border border-dashed bg-muted/10 px-4 py-8 text-center text-xs text-muted-foreground'>
              该商品暂无好评爽点记录。
            </div>
          ) : (
            <div className='space-y-3'>
              {active.delightPoints.map((item) => (
                <StructuredInsightCard
                  key={item.id}
                  item={item}
                  summary={active}
                  isCommon={isItemCommon(item)}
                  isDeleting={isDeleting}
                  onEdit={onEdit}
                  onDelete={onDelete}
                  onViewQuote={onViewQuote}
                />
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}

/* ==================== 4. TAB 3: SIDE-BY-SIDE COMPARE ==================== */

interface CompareProps {
  summaries: ProductReviewSummary[];
  compareAsins: string[];
  onToggleCompare: (asin: string) => void;
  onSelectProduct: (asin: string) => void;
  onViewQuote: (item: ReviewInsight) => void;
}

export function SideBySideComparePanel({
  summaries,
  compareAsins,
  onToggleCompare,
  onSelectProduct,
  onViewQuote
}: CompareProps) {
  const captionId = useId();
  const [showAllInsights, setShowAllInsights] = useState(false);
  const [expandedCells, setExpandedCells] = useState<Record<string, boolean>>({});

  const selectedSummaries = useMemo(
    () =>
      compareAsins
        .map((asin) => summaries.find((s) => s.asin === asin))
        .filter((s): s is ProductReviewSummary => Boolean(s)),
    [compareAsins, summaries]
  );

  const dimensionRows = useMemo(
    () => buildSideBySideMatrix(selectedSummaries),
    [selectedSummaries]
  );

  return (
    <div className='space-y-3.5'>
      {/* Product picker strip */}
      <div className='flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border/70 bg-muted/15 p-3 text-xs'>
        <div className='flex flex-wrap items-center gap-2'>
          <span className='font-semibold text-foreground'>选择对比商品（与销量走势联动）：</span>
          {summaries.map((s) => {
            const checked = compareAsins.includes(s.asin);
            return (
              <label
                key={s.asin}
                className={cn(
                  'inline-flex cursor-pointer items-center gap-1.5 rounded-full border px-2.5 py-1 text-[11px] transition-colors',
                  checked
                    ? cn('font-semibold', s.accent.badgeClass)
                    : 'border-border bg-background text-muted-foreground hover:text-foreground'
                )}
              >
                <input
                  type='checkbox'
                  aria-label={`选择 ${s.asin}（${s.roleLabel}）参与并排对比`}
                  checked={checked}
                  onChange={() => onToggleCompare(s.asin)}
                  className='size-3 accent-primary'
                />
                <span className={cn('size-1.5 rounded-full', s.accent.dotClass)} />
                <span className='font-mono'>{s.asin}</span>
                <span>({s.roleLabel})</span>
              </label>
            );
          })}
        </div>
        <div className='flex flex-wrap items-center gap-2'>
          <div className='inline-flex rounded-lg border bg-background p-0.5 text-[11px]'>
            <button
              type='button'
              onClick={() => setShowAllInsights(false)}
              className={cn(
                'rounded-md px-2 py-0.5 font-medium transition-colors',
                !showAllInsights
                  ? 'bg-muted text-foreground shadow-2xs'
                  : 'text-muted-foreground hover:text-foreground'
              )}
            >
              仅看核心
            </button>
            <button
              type='button'
              onClick={() => setShowAllInsights(true)}
              className={cn(
                'rounded-md px-2 py-0.5 font-medium transition-colors',
                showAllInsights
                  ? 'bg-muted text-foreground shadow-2xs'
                  : 'text-muted-foreground hover:text-foreground'
              )}
            >
              展示全部
            </button>
          </div>
          <span className='text-[11px] text-muted-foreground tabular-nums'>
            已勾选 {selectedSummaries.length} 款
          </span>
        </div>
      </div>

      {selectedSummaries.length < 2 ? (
        <div className='rounded-xl border border-dashed bg-muted/10 px-4 py-10 text-center text-xs text-muted-foreground'>
          请至少勾选 <strong>2 款</strong>
          商品，系统将按相同评价维度横向对比各商品的痛点与爽点。
        </div>
      ) : (
        <div
          role='region'
          aria-labelledby={captionId}
          className='overflow-x-auto rounded-xl border border-border/80 bg-card'
        >
          <table className='w-full min-w-[680px] border-separate border-spacing-0 text-left text-xs'>
            <caption id={captionId} className='sr-only'>
              所选商品按评价维度的评论痛点与爽点横向对比表
            </caption>
            <thead className='sticky top-0 z-10 bg-muted [&_th]:bg-muted'>
              <tr>
                <th
                  scope='col'
                  className='sticky left-0 z-20 w-36 border-b border-r border-border bg-muted/95 px-3 py-2.5 font-semibold text-foreground'
                >
                  评价维度
                </th>
                {selectedSummaries.map((s) => (
                  <th
                    key={s.asin}
                    scope='col'
                    aria-label={`${s.asin} ${s.roleLabel}`}
                    className='min-w-[260px] border-b border-r border-border/70 px-3 py-2.5 align-top font-normal last:border-r-0'
                  >
                    <ProductIdentity
                      variant='compact'
                      asin={s.asin}
                      marketplace={s.option.marketplace}
                      imageUrl={s.option.imageUrl}
                      titleZh={s.option.titleZh}
                      titleEn={s.option.titleEn}
                      title={s.option.title}
                      onAsinClick={() => onSelectProduct(s.asin)}
                      asinTitle={`查看 ${s.asin} 单品评论详情`}
                      badges={
                        <span className='inline-flex items-center gap-1 rounded bg-background/80 px-1.5 py-0.5 text-[10px] font-medium text-foreground'>
                          <span className={cn('size-1.5 rounded-full', s.accent.dotClass)} />
                          {s.roleLabel}
                        </span>
                      }
                    />
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {/* Overview metrics row */}
              <tr>
                <th
                  scope='row'
                  className='sticky left-0 z-10 border-b border-r border-border bg-card px-3 py-3 align-top font-semibold text-foreground'
                >
                  基础与星级
                </th>
                {selectedSummaries.map((s) => (
                  <td
                    key={s.asin}
                    className='border-b border-r border-border/70 px-3 py-3 align-top last:border-r-0'
                  >
                    <div className='space-y-2'>
                      <div className='flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] tabular-nums'>
                        {s.option.priceText ? (
                          <span className='font-semibold text-foreground'>
                            {s.option.priceText}
                          </span>
                        ) : null}
                        {s.option.ratingText ? (
                          <span className='text-amber-700 dark:text-amber-300'>
                            {s.option.ratingText}★
                          </span>
                        ) : null}
                        <span className='text-rose-600 dark:text-rose-400'>
                          痛点 {s.painPoints.length}
                        </span>
                        <span className='text-emerald-600 dark:text-emerald-400'>
                          爽点 {s.delightPoints.length}
                        </span>
                      </div>
                      <ProductStarMicroBar stars={s.stars} compact />
                    </div>
                  </td>
                ))}
              </tr>

              {dimensionRows.length === 0 ? (
                <tr>
                  <td
                    colSpan={selectedSummaries.length + 1}
                    className='px-4 py-8 text-center text-muted-foreground'
                  >
                    所选商品尚未提炼出结构化痛点或爽点，请先运行「AI 分析评论」或手动录入洞察。
                  </td>
                </tr>
              ) : (
                dimensionRows.map((row) => (
                  <tr key={row.dimension.id} className='hover:bg-muted/15'>
                    <th
                      scope='row'
                      className='sticky left-0 z-10 border-b border-r border-border bg-card px-3 py-3 align-top font-semibold text-foreground'
                    >
                      <div>{row.dimension.label}</div>
                      <div className='mt-0.5 text-[10px] font-normal text-muted-foreground'>
                        共 {row.totalInsights} 条洞察
                      </div>
                    </th>
                    {selectedSummaries.map((s) => {
                      const cell = row.byAsin[s.asin];
                      const hasCell = cell && (cell.pains.length > 0 || cell.delights.length > 0);
                      const cellKey = `${row.dimension.id}::${s.asin}`;
                      const isCellExpanded = showAllInsights || Boolean(expandedCells[cellKey]);
                      const visiblePains = !cell
                        ? []
                        : isCellExpanded
                          ? cell.pains
                          : cell.pains.slice(0, 1);
                      const visibleDelights = !cell
                        ? []
                        : isCellExpanded
                          ? cell.delights
                          : cell.delights.slice(0, 1);
                      const hiddenCount = !cell
                        ? 0
                        : cell.pains.length +
                          cell.delights.length -
                          (visiblePains.length + visibleDelights.length);

                      return (
                        <td
                          key={s.asin}
                          className='border-b border-r border-border/70 px-3 py-2.5 align-top last:border-r-0'
                        >
                          {!hasCell ? (
                            <span className='text-muted-foreground/60'>—</span>
                          ) : (
                            <div className='space-y-1.5'>
                              {visiblePains.map((item) => (
                                <div
                                  key={item.id}
                                  className='space-y-1 rounded-lg border border-rose-500/25 bg-rose-500/[0.04] px-2.5 py-1.5'
                                >
                                  <div className='flex items-start justify-between gap-1.5'>
                                    <span className='font-semibold text-rose-700 dark:text-rose-300'>
                                      痛：{item.tag}
                                    </span>
                                    <div className='flex shrink-0 items-center gap-1.5'>
                                      <span className='font-bold text-rose-600 tabular-nums dark:text-rose-400'>
                                        {item.mentionRatioPct.toFixed(1)}%
                                      </span>
                                      {item.sampleQuote || item.sampleQuoteZh ? (
                                        <button
                                          type='button'
                                          onClick={() => onViewQuote(item)}
                                          className='text-[10px] text-primary hover:underline'
                                        >
                                          引文
                                        </button>
                                      ) : null}
                                    </div>
                                  </div>
                                  {item.actionAdvice ? (
                                    <p
                                      className='line-clamp-1 text-[11px] text-muted-foreground'
                                      title={item.actionAdvice}
                                    >
                                      {item.actionAdvice}
                                    </p>
                                  ) : null}
                                </div>
                              ))}
                              {visibleDelights.map((item) => (
                                <div
                                  key={item.id}
                                  className='space-y-1 rounded-lg border border-emerald-500/25 bg-emerald-500/[0.04] px-2.5 py-1.5'
                                >
                                  <div className='flex items-start justify-between gap-1.5'>
                                    <span className='font-semibold text-emerald-700 dark:text-emerald-300'>
                                      爽：{item.tag}
                                    </span>
                                    <div className='flex shrink-0 items-center gap-1.5'>
                                      <span className='font-bold text-emerald-600 tabular-nums dark:text-emerald-400'>
                                        {item.mentionRatioPct.toFixed(1)}%
                                      </span>
                                      {item.sampleQuote || item.sampleQuoteZh ? (
                                        <button
                                          type='button'
                                          onClick={() => onViewQuote(item)}
                                          className='text-[10px] text-primary hover:underline'
                                        >
                                          引文
                                        </button>
                                      ) : null}
                                    </div>
                                  </div>
                                  {item.actionAdvice ? (
                                    <p
                                      className='line-clamp-1 text-[11px] text-muted-foreground'
                                      title={item.actionAdvice}
                                    >
                                      {item.actionAdvice}
                                    </p>
                                  ) : null}
                                </div>
                              ))}
                              {!showAllInsights && hiddenCount > 0 ? (
                                <button
                                  type='button'
                                  onClick={() =>
                                    setExpandedCells((prev) => ({
                                      ...prev,
                                      [cellKey]: true
                                    }))
                                  }
                                  className='w-full rounded-md border border-dashed border-border/80 py-1 text-[11px] text-muted-foreground hover:bg-muted/40 hover:text-foreground'
                                >
                                  + 展开其余 {hiddenCount} 条次要洞察
                                </button>
                              ) : !showAllInsights &&
                                expandedCells[cellKey] &&
                                (cell.pains.length > 1 || cell.delights.length > 1) ? (
                                <button
                                  type='button'
                                  onClick={() =>
                                    setExpandedCells((prev) => ({
                                      ...prev,
                                      [cellKey]: false
                                    }))
                                  }
                                  className='w-full rounded-md py-0.5 text-[11px] text-muted-foreground hover:text-foreground hover:underline'
                                >
                                  收起次要洞察
                                </button>
                              ) : null}
                            </div>
                          )}
                        </td>
                      );
                    })}
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}

/* ==================== 5. TAB 4: REVIEW QUOTES & EVIDENCE ==================== */

interface QuotesProps {
  insights: ReviewInsight[];
  summaries: ProductReviewSummary[];
  summaryMap: Map<string, ProductReviewSummary>;
  typeFilter: 'all' | ReviewInsightType;
  asinFilter: string;
  ratingFilter: number;
  keywordFilter: string;
  highlightedReviewId: string | null;
  expandedIds: Record<string, boolean>;
  isDeleting: boolean;
  onChangeTypeFilter: (v: 'all' | ReviewInsightType) => void;
  onChangeAsinFilter: (v: string) => void;
  onChangeRatingFilter: (v: number) => void;
  onChangeKeywordFilter: (v: string) => void;
  onToggleExpand: (id: string, open: boolean) => void;
  onToggleExpandAll: (expand: boolean, ids: string[]) => void;
  onEdit: (item: ReviewInsight, overrideType?: ReviewInsightType) => void;
  onDelete: (item: ReviewInsight) => void;
}

const QUOTES_PAGE_SIZE = 50;
const QUOTES_ABOVE_FOLD_COUNT = 8;

interface QuoteCardProps {
  item: ReviewInsight;
  summary?: ProductReviewSummary;
  isOpen: boolean;
  isHighlighted: boolean;
  isDeleting: boolean;
  deferOffscreen: boolean;
  onToggleExpand: (id: string, open: boolean) => void;
  onEdit: (item: ReviewInsight, overrideType?: ReviewInsightType) => void;
  onDelete: (item: ReviewInsight) => void;
}

const ReviewQuoteCard = memo(function ReviewQuoteCard({
  item,
  summary,
  isOpen,
  isHighlighted,
  isDeleting,
  deferOffscreen,
  onToggleExpand,
  onEdit,
  onDelete
}: QuoteCardProps) {
  const isPain = item.insightType === 'pain_point';
  const isDelight = item.insightType === 'delight_point';
  const isRawReview = !isPain && !isDelight;
  const headline = !isRawReview
    ? item.tag
    : item.reviewTitleZh || item.reviewTitle || '原始买家评论';
  const previewText = item.sampleQuoteZh || item.sampleQuote || item.actionAdvice || '暂无正文摘录';

  return (
    <div
      id={`review-item-${item.id}`}
      className={cn(
        'rounded-xl border text-xs transition-colors',
        deferOffscreen && '[content-visibility:auto] [contain-intrinsic-size:auto_none_auto_96px]',
        isHighlighted && 'ring-2 ring-indigo-500 ring-offset-2 ring-offset-background',
        isPain
          ? 'border-rose-500/25 bg-rose-500/[0.02]'
          : isDelight
            ? 'border-emerald-500/25 bg-emerald-500/[0.02]'
            : 'border-border/75 bg-card'
      )}
    >
      <div className='flex flex-wrap items-center justify-between gap-2 border-b border-border/40 px-3 py-2'>
        <div className='flex flex-wrap items-center gap-1.5'>
          <span
            className={cn(
              'inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[10px] font-semibold',
              isPain
                ? 'bg-rose-500/15 text-rose-700 dark:text-rose-300'
                : isDelight
                  ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                  : 'bg-blue-500/12 text-blue-700 dark:text-blue-300'
            )}
          >
            {isPain ? (
              <Icons.ecomThumbsDown className='size-3' />
            ) : isDelight ? (
              <Icons.ecomThumbsUp className='size-3' />
            ) : null}
            {isPain ? '差评痛点' : isDelight ? '好评爽点' : '普通评论'}
          </span>
          <ProductBadge summary={summary} />
          {item.rating !== undefined && item.rating >= 1 && item.rating <= 5 ? (
            <span className='rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-medium text-amber-800 dark:text-amber-300'>
              {item.rating}★
            </span>
          ) : null}
          {item.verifiedPurchase === true ? (
            <span className='rounded bg-emerald-500/10 px-1.5 py-0.5 text-[10px] text-emerald-700 dark:text-emerald-300'>
              VP
            </span>
          ) : null}
          {item.source === 'llm' ? (
            <span className='inline-flex items-center gap-0.5 rounded-full bg-indigo-500/15 px-1.5 py-0.5 text-[10px] font-semibold text-indigo-700 dark:text-indigo-300'>
              <Icons.sparkles className='size-2.5' />
              AI
            </span>
          ) : null}
          {!isRawReview ? (
            <span
              className={cn(
                'font-bold tabular-nums',
                isPain
                  ? 'text-rose-600 dark:text-rose-400'
                  : 'text-emerald-600 dark:text-emerald-400'
              )}
            >
              {item.mentionRatioPct.toFixed(1)}%
              {item.mentionCount > 0 ? ` (${item.mentionCount}条)` : ''}
            </span>
          ) : null}
        </div>

        {/* Quick actions outside <summary> so clicking them never toggles disclosure */}
        <div className='flex shrink-0 items-center gap-2'>
          {isRawReview ? (
            <>
              <button
                type='button'
                onClick={() => onEdit(item, 'pain_point')}
                className='text-[11px] text-rose-600 hover:underline dark:text-rose-400'
              >
                设为痛点
              </button>
              <button
                type='button'
                onClick={() => onEdit(item, 'delight_point')}
                className='text-[11px] text-emerald-600 hover:underline dark:text-emerald-400'
              >
                设为爽点
              </button>
            </>
          ) : null}
          <button
            type='button'
            onClick={() => onEdit(item)}
            className='text-[11px] text-muted-foreground hover:text-foreground hover:underline'
          >
            编辑
          </button>
          <button
            type='button'
            disabled={isDeleting}
            onClick={() => onDelete(item)}
            className='text-[11px] text-destructive hover:underline disabled:opacity-50'
          >
            删除
          </button>
        </div>
      </div>

      <details
        open={isOpen}
        onToggle={(e) => {
          const nextOpen = (e.currentTarget as HTMLDetailsElement).open;
          if (nextOpen !== isOpen) {
            onToggleExpand(item.id, nextOpen);
          }
        }}
      >
        <summary className='flex cursor-pointer list-none items-start gap-2 px-3 py-2.5 hover:bg-muted/25 [&::-webkit-details-marker]:hidden'>
          <Icons.chevronRight
            className={cn(
              'mt-0.5 size-3.5 shrink-0 text-muted-foreground transition-transform',
              isOpen && 'rotate-90'
            )}
          />
          <div className='min-w-0 flex-1 space-y-0.5'>
            <div className='font-semibold text-foreground'>{headline}</div>
            {!isOpen ? (
              <div className='truncate text-[11px] text-muted-foreground'>{previewText}</div>
            ) : null}
          </div>
          <span className='shrink-0 text-[11px] text-muted-foreground'>
            {isOpen ? '收起' : '展开原文'}
          </span>
        </summary>

        {isOpen ? (
          <div className='space-y-2.5 border-t border-border/40 px-3 py-3 pl-8'>
            {isRawReview && item.reviewTitle && item.reviewTitleZh ? (
              <div lang='en' className='text-[11px] text-muted-foreground'>
                英文标题：{item.reviewTitle}
              </div>
            ) : null}

            {item.authorName || item.reviewDate || item.reviewUrl ? (
              <div className='flex flex-wrap items-center gap-x-2.5 gap-y-0.5 text-[11px] text-muted-foreground'>
                {item.authorName ? <span>作者：{item.authorName}</span> : null}
                {item.reviewDate ? <span>日期：{item.reviewDate}</span> : null}
                {item.helpfulVotes !== undefined && item.helpfulVotes > 0 ? (
                  <span>{item.helpfulVotes} 人觉得有用</span>
                ) : null}
                {item.reviewUrl ? (
                  <a
                    href={item.reviewUrl}
                    target='_blank'
                    rel='noreferrer'
                    className='inline-flex items-center gap-0.5 text-primary hover:underline'
                  >
                    查看亚马逊原文
                    <Icons.externalLink className='size-3' />
                  </a>
                ) : null}
              </div>
            ) : null}

            {item.sampleQuote || item.sampleQuoteZh ? (
              <blockquote className='space-y-1.5 rounded-lg border-l-2 border-muted-foreground/40 bg-background/80 px-3 py-2 text-[11.5px]'>
                {item.sampleQuoteZh ? (
                  <p className='leading-relaxed text-foreground'>{item.sampleQuoteZh}</p>
                ) : null}
                {item.sampleQuote ? (
                  <p
                    lang='en'
                    className={cn(
                      'italic leading-relaxed text-muted-foreground',
                      item.sampleQuoteZh ? 'border-t border-border/50 pt-1.5 text-[11px]' : ''
                    )}
                  >
                    “{item.sampleQuote}”
                  </p>
                ) : null}
              </blockquote>
            ) : null}

            {item.actionAdvice ? (
              <div className='flex items-start gap-1.5 rounded-lg border border-amber-500/25 bg-amber-500/[0.05] px-3 py-2 text-[11.5px]'>
                <Icons.ecomLightbulb className='mt-0.5 size-3.5 shrink-0 text-amber-500' />
                <div>
                  <span className='font-semibold text-foreground'>
                    {isPain ? '改进切入点：' : '核心卖点建议：'}
                  </span>
                  <span className='text-muted-foreground'>{item.actionAdvice}</span>
                </div>
              </div>
            ) : null}
          </div>
        ) : null}
      </details>
    </div>
  );
});

export function ReviewQuotesPanel({
  insights,
  summaries,
  summaryMap,
  typeFilter,
  asinFilter,
  ratingFilter,
  keywordFilter,
  highlightedReviewId,
  expandedIds,
  isDeleting,
  onChangeTypeFilter,
  onChangeAsinFilter,
  onChangeRatingFilter,
  onChangeKeywordFilter,
  onToggleExpand,
  onToggleExpandAll,
  onEdit,
  onDelete
}: QuotesProps) {
  const toolbarRef = useRef<HTMLDivElement>(null);
  const deferredKeyword = useDeferredValue(keywordFilter);

  const counts = useMemo(() => {
    let pain = 0;
    let delight = 0;
    let review = 0;
    const upperAsin = asinFilter ? asinFilter.toUpperCase() : '';
    for (const r of insights) {
      if (upperAsin && (r.competitorAsin || '').toUpperCase() !== upperAsin) {
        continue;
      }
      if (r.insightType === 'pain_point') pain++;
      else if (r.insightType === 'delight_point') delight++;
      else review++;
    }
    return { all: pain + delight + review, pain, delight, review };
  }, [insights, asinFilter]);

  const visibleItems = useMemo(() => {
    const kw = deferredKeyword.trim().toLowerCase();
    const upperAsin = asinFilter ? asinFilter.toUpperCase() : '';
    return insights.filter((r) => {
      if (typeFilter !== 'all' && r.insightType !== typeFilter) return false;
      if (upperAsin && (r.competitorAsin || '').toUpperCase() !== upperAsin) {
        return false;
      }
      if (ratingFilter >= 1 && ratingFilter <= 5 && r.rating !== ratingFilter) {
        return false;
      }
      if (kw) {
        if (
          !(r.reviewTitle && r.reviewTitle.toLowerCase().includes(kw)) &&
          !(r.reviewTitleZh && r.reviewTitleZh.toLowerCase().includes(kw)) &&
          !(r.sampleQuote && r.sampleQuote.toLowerCase().includes(kw)) &&
          !(r.sampleQuoteZh && r.sampleQuoteZh.toLowerCase().includes(kw)) &&
          !(r.tag && r.tag.toLowerCase().includes(kw)) &&
          !(r.actionAdvice && r.actionAdvice.toLowerCase().includes(kw)) &&
          !(r.authorName && r.authorName.toLowerCase().includes(kw)) &&
          !(r.competitorAsin && r.competitorAsin.toLowerCase().includes(kw))
        ) {
          return false;
        }
      }
      return true;
    });
  }, [insights, typeFilter, asinFilter, ratingFilter, deferredKeyword]);

  const totalPages = Math.max(1, Math.ceil(visibleItems.length / QUOTES_PAGE_SIZE));

  const [page, setPage] = useState(() => {
    if (!highlightedReviewId) return 1;
    const idx = visibleItems.findIndex((i) => i.id === highlightedReviewId);
    return idx >= 0 ? Math.floor(idx / QUOTES_PAGE_SIZE) + 1 : 1;
  });

  const filterKey = `${typeFilter}|${asinFilter}|${ratingFilter}|${deferredKeyword}`;
  const prevFilterKeyRef = useRef(filterKey);
  const lastHandledHighlightRef = useRef<string | null>(highlightedReviewId);

  useEffect(() => {
    if (!highlightedReviewId) {
      lastHandledHighlightRef.current = null;
      if (prevFilterKeyRef.current !== filterKey) {
        prevFilterKeyRef.current = filterKey;
        setPage(1);
      }
      return;
    }

    if (lastHandledHighlightRef.current !== highlightedReviewId) {
      lastHandledHighlightRef.current = highlightedReviewId;
      prevFilterKeyRef.current = filterKey;
      const idx = visibleItems.findIndex((i) => i.id === highlightedReviewId);
      if (idx >= 0) {
        setPage(Math.floor(idx / QUOTES_PAGE_SIZE) + 1);
      }
      return;
    }

    if (prevFilterKeyRef.current !== filterKey) {
      prevFilterKeyRef.current = filterKey;
      setPage(1);
    }
  }, [filterKey, highlightedReviewId, visibleItems]);

  const safePage = Math.min(Math.max(1, page), totalPages);
  const startIndex = (safePage - 1) * QUOTES_PAGE_SIZE;
  const endIndex = Math.min(startIndex + QUOTES_PAGE_SIZE, visibleItems.length);

  const pagedItems = useMemo(
    () => visibleItems.slice(startIndex, endIndex),
    [visibleItems, startIndex, endIndex]
  );

  const lastScrolledHighlightRef = useRef<string | null>(null);
  useEffect(() => {
    if (!highlightedReviewId) {
      lastScrolledHighlightRef.current = null;
      return;
    }
    if (lastScrolledHighlightRef.current === highlightedReviewId) return;
    const rafId = window.requestAnimationFrame(() => {
      const el = document.getElementById(`review-item-${highlightedReviewId}`);
      if (!el) return;
      lastScrolledHighlightRef.current = highlightedReviewId;
      const prefersReduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
      el.scrollIntoView({
        behavior: prefersReduced ? 'auto' : 'smooth',
        block: 'center'
      });
    });
    return () => window.cancelAnimationFrame(rafId);
  }, [highlightedReviewId, safePage]);

  const pagedIds = useMemo(() => pagedItems.map((i) => i.id), [pagedItems]);
  const allPageExpanded = pagedIds.length > 0 && pagedIds.every((id) => Boolean(expandedIds[id]));

  const handleChangePage = (nextPage: number) => {
    const clamped = Math.min(Math.max(1, nextPage), totalPages);
    setPage(clamped);
    window.requestAnimationFrame(() => {
      const prefersReduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
      toolbarRef.current?.scrollIntoView({
        behavior: prefersReduced ? 'auto' : 'smooth',
        block: 'nearest'
      });
    });
  };

  return (
    <div className='space-y-3'>
      {/* Filter + Search + Expand Page toolbar */}
      <div
        ref={toolbarRef}
        className='flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border/70 bg-muted/15 p-3 text-xs'
      >
        <div className='inline-flex flex-wrap rounded-lg border bg-background p-0.5'>
          {(
            [
              { key: 'all', label: `全部 (${counts.all})` },
              { key: 'pain_point', label: `差评痛点 (${counts.pain})` },
              { key: 'delight_point', label: `好评爽点 (${counts.delight})` },
              { key: 'review', label: `普通评论 (${counts.review})` }
            ] as const
          ).map((tab) => (
            <button
              key={tab.key}
              type='button'
              onClick={() => onChangeTypeFilter(tab.key)}
              className={cn(
                'rounded-md px-2.5 py-1 font-medium transition-colors',
                typeFilter === tab.key
                  ? 'bg-muted text-foreground shadow-2xs'
                  : 'text-muted-foreground hover:text-foreground'
              )}
            >
              {tab.label}
            </button>
          ))}
        </div>

        <div className='flex flex-wrap items-center gap-1.5'>
          <select
            aria-label='按商品筛选评论引文'
            value={asinFilter}
            onChange={(e) => onChangeAsinFilter(e.target.value)}
            className='h-7 rounded-md border bg-background px-2 text-xs'
          >
            <option value=''>全部商品 ({summaries.length})</option>
            {summaries.map((s) => (
              <option key={s.asin} value={s.asin}>
                {s.asin} · {s.roleLabel} ({s.totalItems})
              </option>
            ))}
          </select>

          <select
            aria-label='按星级筛选评论引文'
            value={ratingFilter}
            onChange={(e) => onChangeRatingFilter(Number(e.target.value))}
            className='h-7 rounded-md border bg-background px-2 text-xs'
          >
            <option value={0}>全部星级</option>
            {[5, 4, 3, 2, 1].map((s) => (
              <option key={s} value={s}>
                {s}★
              </option>
            ))}
          </select>

          <div className='relative'>
            <Icons.search className='pointer-events-none absolute left-2 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground' />
            <input
              type='search'
              aria-label='搜索评论原文、标签、改进建议或作者'
              value={keywordFilter}
              onChange={(e) => onChangeKeywordFilter(e.target.value)}
              placeholder='搜索原文/建议/标签/作者...'
              className='h-7 w-48 rounded-md border bg-background pl-7 pr-2 text-xs'
            />
          </div>

          {pagedIds.length > 0 ? (
            <Button
              type='button'
              variant='outline'
              size='xs'
              aria-expanded={allPageExpanded}
              onClick={() => onToggleExpandAll(!allPageExpanded, pagedIds)}
            >
              {totalPages > 1
                ? allPageExpanded
                  ? '收起本页'
                  : '展开本页'
                : allPageExpanded
                  ? '全部收起'
                  : '全部展开'}
            </Button>
          ) : null}
        </div>
      </div>

      {/* Accordion list using native <details>/<summary>, paginated for large review pools */}
      {visibleItems.length === 0 ? (
        <div className='rounded-xl border border-dashed bg-muted/10 px-4 py-8 text-center text-xs text-muted-foreground'>
          当前筛选条件下暂无匹配的评论引文。
        </div>
      ) : (
        <>
          <div className='space-y-2'>
            {pagedItems.map((item, idx) => (
              <ReviewQuoteCard
                key={item.id}
                item={item}
                summary={summaryMap.get((item.competitorAsin || '').toUpperCase())}
                isOpen={Boolean(expandedIds[item.id])}
                isHighlighted={highlightedReviewId === item.id}
                isDeleting={isDeleting}
                deferOffscreen={idx >= QUOTES_ABOVE_FOLD_COUNT}
                onToggleExpand={onToggleExpand}
                onEdit={onEdit}
                onDelete={onDelete}
              />
            ))}
          </div>

          {totalPages > 1 ? (
            <nav
              aria-label='评论引文分页导航'
              className='flex flex-wrap items-center justify-between gap-2 rounded-xl border border-border/70 bg-muted/15 px-3 py-2 text-xs'
            >
              <span className='text-muted-foreground tabular-nums'>
                第 {startIndex + 1}–{endIndex} 条，共 {visibleItems.length} 条 · 第 {safePage} /{' '}
                {totalPages} 页
              </span>
              <div className='flex items-center gap-1.5'>
                <Button
                  type='button'
                  variant='outline'
                  size='xs'
                  disabled={safePage <= 1}
                  onClick={() => handleChangePage(1)}
                >
                  首页
                </Button>
                <Button
                  type='button'
                  variant='outline'
                  size='xs'
                  disabled={safePage <= 1}
                  onClick={() => handleChangePage(safePage - 1)}
                >
                  上一页
                </Button>
                <Button
                  type='button'
                  variant='outline'
                  size='xs'
                  disabled={safePage >= totalPages}
                  onClick={() => handleChangePage(safePage + 1)}
                >
                  下一页
                </Button>
                <Button
                  type='button'
                  variant='outline'
                  size='xs'
                  disabled={safePage >= totalPages}
                  onClick={() => handleChangePage(totalPages)}
                >
                  末页
                </Button>
              </div>
            </nav>
          ) : null}
        </>
      )}
    </div>
  );
}
