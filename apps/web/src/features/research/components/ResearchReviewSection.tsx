'use client';

import { useId, useMemo, useState, type FormEvent } from 'react';
import { Icons } from '@/components/icons';
import { cn } from '@/lib/utils';
import {
  ResearchApiError,
  newOperationId,
  type ReviewInsight,
  type ReviewInsightInput,
  type ReviewInsightType
} from '../types';

interface CompetitorOption {
  asin: string;
  label: string;
}

interface Props {
  marketplace: string;
  researchId: string;
  recordVersion: string;
  insights: ReviewInsight[];
  competitorOptions: CompetitorOption[];
  onSaveInsight: (params: {
    marketplace: string;
    researchId: string;
    expectedVersion: string;
    operationId: string;
    insightId?: string;
    input: ReviewInsightInput;
  }) => Promise<unknown>;
  onDeleteInsight: (params: {
    marketplace: string;
    researchId: string;
    expectedVersion: string;
    operationId: string;
    insightId: string;
  }) => Promise<unknown>;
  isSaving: boolean;
  isDeleting: boolean;
  onConflict?: (err: ResearchApiError) => void;
}

const EMPTY_FORM: ReviewInsightInput = {
  competitorAsin: '',
  insightType: 'pain_point',
  tag: '',
  mentionCount: 0,
  mentionRatioPct: 0,
  sampleQuote: '',
  actionAdvice: ''
};

export function ResearchReviewSection({
  marketplace,
  researchId,
  recordVersion,
  insights,
  competitorOptions,
  onSaveInsight,
  onDeleteInsight,
  isSaving,
  isDeleting,
  onConflict
}: Props) {
  const uid = useId();
  const headingId = `${uid}-heading`;
  const formHeadingId = `${uid}-form-heading`;

  const [filter, setFilter] = useState<'all' | ReviewInsightType>('all');
  const [formOpen, setFormOpen] = useState(false);
  const [editingId, setEditingId] = useState<string | undefined>(undefined);
  const [form, setForm] = useState<ReviewInsightInput>(EMPTY_FORM);
  const [tagError, setTagError] = useState<string | null>(null);
  const [statusMessage, setStatusMessage] = useState<{ type: 'ok' | 'err'; text: string } | null>(
    null
  );

  const counts = useMemo(() => {
    let pain = 0;
    let delight = 0;
    for (const r of insights) {
      if (r.insightType === 'pain_point') pain++;
      else if (r.insightType === 'delight_point') delight++;
    }
    return { all: insights.length, pain, delight };
  }, [insights]);

  const topPain = useMemo(() => insights.find((r) => r.insightType === 'pain_point'), [insights]);
  const topDelight = useMemo(
    () => insights.find((r) => r.insightType === 'delight_point'),
    [insights]
  );

  const visibleInsights = useMemo(() => {
    if (filter === 'all') return insights;
    return insights.filter((r) => r.insightType === filter);
  }, [insights, filter]);

  const openCreateForm = () => {
    setEditingId(undefined);
    setForm({
      ...EMPTY_FORM,
      insightType: filter === 'delight_point' ? 'delight_point' : 'pain_point'
    });
    setTagError(null);
    setStatusMessage(null);
    setFormOpen(true);
  };

  const openEditForm = (item: ReviewInsight) => {
    setEditingId(item.id);
    setForm({
      competitorAsin: item.competitorAsin || '',
      insightType: item.insightType,
      tag: item.tag,
      mentionCount: item.mentionCount,
      mentionRatioPct: item.mentionRatioPct,
      sampleQuote: item.sampleQuote || '',
      actionAdvice: item.actionAdvice || ''
    });
    setTagError(null);
    setStatusMessage(null);
    setFormOpen(true);
  };

  const closeForm = () => {
    setFormOpen(false);
    setEditingId(undefined);
    setTagError(null);
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    const trimmedTag = form.tag.trim();
    if (!trimmedTag) {
      setTagError('请输入评论标签关键词（如：边缘脱线 / 洗后掉毛）');
      document.getElementById(`${uid}-tag`)?.focus();
      return;
    }
    setTagError(null);
    setStatusMessage(null);
    try {
      await onSaveInsight({
        marketplace,
        researchId,
        expectedVersion: recordVersion,
        operationId: newOperationId(),
        insightId: editingId,
        input: {
          ...form,
          tag: trimmedTag,
          mentionCount: Math.max(0, Math.trunc(Number(form.mentionCount) || 0)),
          mentionRatioPct: Math.min(100, Math.max(0, Number(form.mentionRatioPct) || 0))
        }
      });
      setFormOpen(false);
      setEditingId(undefined);
      setForm(EMPTY_FORM);
      setStatusMessage({
        type: 'ok',
        text: editingId ? `已更新评论洞察「${trimmedTag}」。` : `已录入评论洞察「${trimmedTag}」。`
      });
    } catch (err) {
      if (err instanceof ResearchApiError && err.status === 412 && onConflict) {
        onConflict(err);
      }
      setStatusMessage({
        type: 'err',
        text: err instanceof Error ? err.message : '保存评论洞察失败。'
      });
    }
  };

  const handleDelete = async (item: ReviewInsight) => {
    setStatusMessage(null);
    try {
      await onDeleteInsight({
        marketplace,
        researchId,
        expectedVersion: recordVersion,
        operationId: newOperationId(),
        insightId: item.id
      });
      if (editingId === item.id) closeForm();
      setStatusMessage({ type: 'ok', text: `已删除评论洞察「${item.tag}」。` });
    } catch (err) {
      if (err instanceof ResearchApiError && err.status === 412 && onConflict) {
        onConflict(err);
      }
      setStatusMessage({
        type: 'err',
        text: err instanceof Error ? err.message : '删除评论洞察失败。'
      });
    }
  };

  return (
    <section
      id='sec-review-insights'
      className='space-y-4 rounded-2xl border border-border/80 bg-card p-5 shadow-sm'
    >
      {/* Header + Filter Tabs + Add Button */}
      <div className='flex flex-wrap items-start justify-between gap-3'>
        <div>
          <h3 id={headingId} className='text-base font-bold tracking-tight'>
            竞品评论分析（Review 差评痛点 &amp; 好评爽点拆解）
          </h3>
          <p className='mt-0.5 text-xs text-muted-foreground'>
            提炼头部竞品高频差评原因（产品改进切入点）与核心好评卖点（必须保留的基础体验门槛）。
          </p>
        </div>

        <div className='flex flex-wrap items-center gap-2'>
          <div className='inline-flex rounded-lg border bg-muted/40 p-0.5 text-xs'>
            <button
              type='button'
              onClick={() => setFilter('all')}
              className={cn(
                'rounded-md px-2.5 py-1 font-medium transition-colors',
                filter === 'all'
                  ? 'bg-background text-foreground shadow-2xs'
                  : 'text-muted-foreground hover:text-foreground'
              )}
            >
              全部 ({counts.all})
            </button>
            <button
              type='button'
              onClick={() => setFilter('pain_point')}
              className={cn(
                'rounded-md px-2.5 py-1 font-medium transition-colors',
                filter === 'pain_point'
                  ? 'bg-background text-rose-600 shadow-2xs dark:text-rose-400'
                  : 'text-muted-foreground hover:text-foreground'
              )}
            >
              差评痛点 ({counts.pain})
            </button>
            <button
              type='button'
              onClick={() => setFilter('delight_point')}
              className={cn(
                'rounded-md px-2.5 py-1 font-medium transition-colors',
                filter === 'delight_point'
                  ? 'bg-background text-emerald-600 shadow-2xs dark:text-emerald-400'
                  : 'text-muted-foreground hover:text-foreground'
              )}
            >
              好评爽点 ({counts.delight})
            </button>
          </div>

          <button
            type='button'
            aria-expanded={formOpen}
            aria-controls={`${uid}-form`}
            onClick={() => (formOpen && !editingId ? closeForm() : openCreateForm())}
            className='inline-flex items-center gap-1 rounded-md bg-primary px-3 py-1.5 text-xs font-medium text-primary-foreground hover:bg-primary/90'
          >
            <Icons.ecomPlus className='size-3.5' />
            录入洞察
          </button>
        </div>
      </div>

      {/* Top Insights Summary Strip */}
      {insights.length > 0 ? (
        <div className='grid gap-2.5 sm:grid-cols-2'>
          <div className='flex items-start gap-2.5 rounded-xl border border-rose-500/30 bg-rose-500/5 p-3 text-xs'>
            <Icons.ecomThumbsDown className='mt-0.5 size-4 shrink-0 text-rose-600 dark:text-rose-400' />
            <div className='min-w-0'>
              <div className='text-[11px] font-medium text-rose-700 dark:text-rose-300'>
                最高频差评痛点（共 {counts.pain} 条）
              </div>
              <div className='mt-0.5 truncate font-semibold'>
                {topPain
                  ? `${topPain.tag}（占比 ${topPain.mentionRatioPct.toFixed(1)}%）`
                  : '暂无差评痛点记录'}
              </div>
            </div>
          </div>
          <div className='flex items-start gap-2.5 rounded-xl border border-emerald-500/30 bg-emerald-500/5 p-3 text-xs'>
            <Icons.ecomThumbsUp className='mt-0.5 size-4 shrink-0 text-emerald-600 dark:text-emerald-400' />
            <div className='min-w-0'>
              <div className='text-[11px] font-medium text-emerald-700 dark:text-emerald-300'>
                最高频好评爽点（共 {counts.delight} 条）
              </div>
              <div className='mt-0.5 truncate font-semibold'>
                {topDelight
                  ? `${topDelight.tag}（占比 ${topDelight.mentionRatioPct.toFixed(1)}%）`
                  : '暂无好评爽点记录'}
              </div>
            </div>
          </div>
        </div>
      ) : null}

      {/* Inline Add / Edit Form */}
      {formOpen ? (
        <form
          id={`${uid}-form`}
          aria-labelledby={formHeadingId}
          onSubmit={(e) => void handleSubmit(e)}
          className='space-y-3 rounded-xl border bg-muted/20 p-4 text-xs'
        >
          <div className='flex items-center justify-between'>
            <h4 id={formHeadingId} className='font-semibold'>
              {editingId ? '编辑评论洞察' : '新增竞品评论洞察'}
            </h4>
            <button
              type='button'
              onClick={closeForm}
              className='text-[11px] text-muted-foreground hover:text-foreground'
            >
              取消
            </button>
          </div>

          <fieldset className='flex flex-wrap items-center gap-4'>
            <legend className='sr-only'>洞察类型</legend>
            <span className='text-[11px] font-medium text-muted-foreground'>洞察类型：</span>
            <label className='inline-flex cursor-pointer items-center gap-1.5 font-medium text-rose-700 dark:text-rose-300'>
              <input
                type='radio'
                name={`${uid}-type`}
                checked={form.insightType === 'pain_point'}
                onChange={() => setForm((p) => ({ ...p, insightType: 'pain_point' }))}
              />
              <span>差评痛点（产品改进切入点）</span>
            </label>
            <label className='inline-flex cursor-pointer items-center gap-1.5 font-medium text-emerald-700 dark:text-emerald-300'>
              <input
                type='radio'
                name={`${uid}-type`}
                checked={form.insightType === 'delight_point'}
                onChange={() => setForm((p) => ({ ...p, insightType: 'delight_point' }))}
              />
              <span>好评爽点（必须保留的核心买点）</span>
            </label>
          </fieldset>

          <div className='grid gap-3 sm:grid-cols-4'>
            <div className='space-y-1 sm:col-span-2'>
              <label htmlFor={`${uid}-tag`} className='block text-[11px] font-semibold'>
                标签关键词{' '}
                <span aria-hidden='true' className='text-destructive'>
                  *
                </span>
              </label>
              <input
                id={`${uid}-tag`}
                name='tag'
                type='text'
                required
                value={form.tag}
                aria-invalid={tagError ? 'true' : undefined}
                aria-describedby={tagError ? `${uid}-tag-err` : undefined}
                onChange={(e) => {
                  setTagError(null);
                  setForm((p) => ({ ...p, tag: e.target.value }));
                }}
                placeholder='如：边缘脱线 / 洗后轻微掉毛'
                className='w-full rounded-md border bg-background px-2.5 py-1.5 text-xs'
              />
              {tagError ? (
                <p id={`${uid}-tag-err`} className='text-[11px] text-destructive'>
                  {tagError}
                </p>
              ) : null}
            </div>

            <div className='space-y-1'>
              <label htmlFor={`${uid}-ratio`} className='block text-[11px] font-medium'>
                提及占比 (%)
              </label>
              <input
                id={`${uid}-ratio`}
                name='mention_ratio_pct'
                type='text'
                inputMode='decimal'
                value={form.mentionRatioPct}
                onChange={(e) =>
                  setForm((p) => ({
                    ...p,
                    mentionRatioPct: Number.isFinite(Number(e.target.value))
                      ? Number(e.target.value)
                      : 0
                  }))
                }
                placeholder='18.5'
                className='w-full rounded-md border bg-background px-2.5 py-1.5 text-xs tabular-nums'
              />
            </div>

            <div className='space-y-1'>
              <label htmlFor={`${uid}-count`} className='block text-[11px] font-medium'>
                提及条数
              </label>
              <input
                id={`${uid}-count`}
                name='mention_count'
                type='text'
                inputMode='numeric'
                value={form.mentionCount}
                onChange={(e) =>
                  setForm((p) => ({
                    ...p,
                    mentionCount: Math.max(0, Math.trunc(Number(e.target.value) || 0))
                  }))
                }
                placeholder='42'
                className='w-full rounded-md border bg-background px-2.5 py-1.5 text-xs tabular-nums'
              />
            </div>

            <div className='space-y-1'>
              <label htmlFor={`${uid}-asin`} className='block text-[11px] font-medium'>
                来源竞品 ASIN（选填）
              </label>
              <select
                id={`${uid}-asin`}
                name='competitor_asin'
                value={form.competitorAsin}
                onChange={(e) => setForm((p) => ({ ...p, competitorAsin: e.target.value }))}
                className='w-full rounded-md border bg-background px-2 py-1.5 text-xs'
              >
                <option value=''>全部竞品通用</option>
                {competitorOptions.map((opt) => (
                  <option key={opt.asin} value={opt.asin}>
                    {opt.label}
                  </option>
                ))}
              </select>
            </div>

            <div className='space-y-1 sm:col-span-3'>
              <label htmlFor={`${uid}-advice`} className='block text-[11px] font-medium'>
                对应改进 / 卖点落地建议
              </label>
              <input
                id={`${uid}-advice`}
                name='action_advice'
                type='text'
                value={form.actionAdvice}
                onChange={(e) => setForm((p) => ({ ...p, actionAdvice: e.target.value }))}
                placeholder='如：采用超声波热切无边工艺或双针包边加固，出厂增加预洗除尘工序'
                className='w-full rounded-md border bg-background px-2.5 py-1.5 text-xs'
              />
            </div>

            <div className='space-y-1 sm:col-span-4'>
              <label htmlFor={`${uid}-quote`} className='block text-[11px] font-medium'>
                典型买家评论原声摘录（选填）
              </label>
              <textarea
                id={`${uid}-quote`}
                name='sample_quote'
                rows={2}
                value={form.sampleQuote}
                onChange={(e) => setForm((p) => ({ ...p, sampleQuote: e.target.value }))}
                placeholder='粘贴典型英文/中文买家 Review 原文，方便团队对齐真实用户反馈...'
                className='w-full rounded-md border bg-background p-2 text-xs'
              />
            </div>
          </div>

          <div className='flex items-center justify-end gap-2'>
            <button
              type='button'
              onClick={closeForm}
              className='rounded-md border px-3 py-1.5 text-xs hover:bg-muted'
            >
              取消
            </button>
            <button
              type='submit'
              disabled={isSaving}
              className='inline-flex items-center gap-1.5 rounded-md bg-primary px-4 py-1.5 text-xs font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50'
            >
              {isSaving ? (
                <Icons.spinner className='size-3.5 animate-spin' />
              ) : (
                <Icons.check className='size-3.5' />
              )}
              {editingId ? '保存修改' : '保存洞察'}
            </button>
          </div>
        </form>
      ) : null}

      {/* Status Feedback */}
      {statusMessage ? (
        <div
          role='status'
          aria-live='polite'
          className={cn(
            'rounded-lg border px-3 py-2 text-xs',
            statusMessage.type === 'ok'
              ? 'border-emerald-500/30 bg-emerald-500/5 text-emerald-700 dark:text-emerald-300'
              : 'border-destructive/40 bg-destructive/5 text-destructive'
          )}
        >
          {statusMessage.text}
        </div>
      ) : null}

      {/* Insights Card Grid */}
      {visibleInsights.length === 0 ? (
        <div className='rounded-xl border border-dashed bg-muted/10 px-4 py-8 text-center text-xs text-muted-foreground'>
          {insights.length === 0
            ? '暂未录入竞品评论洞察。点击右上角「录入洞察」沉淀高频差评痛点与核心好评卖点。'
            : '当前筛选分类下暂无评论洞察。'}
        </div>
      ) : (
        <div className='grid gap-3 md:grid-cols-2'>
          {visibleInsights.map((item) => {
            const isPain = item.insightType === 'pain_point';
            const barWidth = Math.min(100, Math.max(0, item.mentionRatioPct));
            return (
              <article
                key={item.id}
                className={cn(
                  'flex flex-col justify-between gap-2.5 rounded-xl border p-3.5 text-xs transition-colors',
                  isPain
                    ? 'border-rose-500/25 bg-rose-500/[0.03]'
                    : 'border-emerald-500/25 bg-emerald-500/[0.03]'
                )}
              >
                <div className='space-y-2'>
                  {/* Top row: Badge + ASIN + Actions */}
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
                      {item.competitorAsin ? (
                        <span className='rounded bg-muted px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground'>
                          {item.competitorAsin}
                        </span>
                      ) : null}
                    </div>

                    <div className='flex shrink-0 items-center gap-2'>
                      <button
                        type='button'
                        onClick={() => openEditForm(item)}
                        className='text-[11px] text-muted-foreground hover:text-foreground hover:underline'
                      >
                        编辑
                      </button>
                      <button
                        type='button'
                        disabled={isDeleting}
                        onClick={() => void handleDelete(item)}
                        className='text-[11px] text-destructive hover:underline disabled:opacity-50'
                      >
                        删除
                      </button>
                    </div>
                  </div>

                  {/* Tag & Ratio */}
                  <div className='flex items-baseline justify-between gap-2'>
                    <h4 className='text-sm font-semibold leading-snug'>{item.tag}</h4>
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

                  {/* Ratio progress bar */}
                  <div className='h-1.5 w-full overflow-hidden rounded-full bg-muted'>
                    <div
                      style={{ width: `${barWidth}%` }}
                      className={cn(
                        'h-full rounded-full',
                        isPain ? 'bg-rose-500' : 'bg-emerald-500'
                      )}
                    />
                  </div>

                  {/* Sample quote */}
                  {item.sampleQuote ? (
                    <blockquote className='rounded-lg border-l-2 border-muted-foreground/40 bg-background/70 px-2.5 py-1.5 text-[11px] italic text-muted-foreground'>
                      “{item.sampleQuote}”
                    </blockquote>
                  ) : null}
                </div>

                {/* Action advice */}
                {item.actionAdvice ? (
                  <div className='flex items-start gap-1.5 rounded-lg bg-background/80 px-2.5 py-2 text-[11px]'>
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
          })}
        </div>
      )}
    </section>
  );
}
