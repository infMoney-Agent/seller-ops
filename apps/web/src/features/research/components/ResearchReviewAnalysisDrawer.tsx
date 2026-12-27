'use client';

import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { Icons } from '@/components/icons';
import ProductIdentity from '@/components/product/ProductIdentity';
import { copyTextToClipboard } from '@/lib/clipboard';
import { cn } from '@/lib/utils';
import { useLatestReviewAnalysis } from '../queries';
import {
  ResearchApiError,
  formatDateTimeShort,
  newOperationId,
  type AnalyzeResearchReviewsResult,
  type ApplyReviewAnalysisCandidateInput,
  type ApplyReviewAnalysisInsightsResult,
  type ReviewAnalysisCandidate,
  type ReviewAnalysisReport,
  type ReviewInsight
} from '../types';

export interface AnalysisProductOption {
  asin: string;
  label: string;
  roleLabel?: string;
  imageUrl?: string;
  titleZh?: string;
  titleEn?: string;
  title?: string;
}

interface CandidateDraft {
  tag: string;
  sampleQuote: string;
  actionAdvice: string;
}

interface Props {
  open: boolean;
  onClose: () => void;
  marketplace: string;
  researchId: string;
  recordVersion: string;
  insights: ReviewInsight[];
  productOptions: AnalysisProductOption[];
  initialAsin?: string;
  initialRating?: number;
  onAnalyze: (params: {
    marketplace: string;
    researchId: string;
    asin: string;
    minRating?: number;
    maxRating?: number;
    requestId: string;
  }) => Promise<AnalyzeResearchReviewsResult>;
  onApplyInsights: (params: {
    marketplace: string;
    researchId: string;
    expectedVersion: string;
    operationId: string;
    analysisId: string;
    candidates: ApplyReviewAnalysisCandidateInput[];
  }) => Promise<ApplyReviewAnalysisInsightsResult>;
  isAnalyzing: boolean;
  isApplying: boolean;
  onLocateReview: (reviewId: string) => void;
  onConflict?: (err: ResearchApiError) => void;
}

function formatFilterLabel(minRating?: number, maxRating?: number): string {
  if (minRating === undefined && maxRating === undefined) return '全部星级（含无星级）';
  if (minRating !== undefined && maxRating !== undefined) {
    return minRating === maxRating ? `${minRating} 星` : `${minRating}–${maxRating} 星`;
  }
  if (minRating !== undefined) return `${minRating} 星及以上`;
  return `${maxRating} 星及以下`;
}

export function ResearchReviewAnalysisDrawer({
  open,
  onClose,
  marketplace,
  researchId,
  recordVersion,
  insights,
  productOptions,
  initialAsin,
  initialRating,
  onAnalyze,
  onApplyInsights,
  isAnalyzing,
  isApplying,
  onLocateReview,
  onConflict
}: Props) {
  const uid = useId();
  const titleId = `${uid}-title`;
  const dialogRef = useRef<HTMLDialogElement>(null);

  const [selectedAsin, setSelectedAsin] = useState(() => initialAsin || '');
  const [minRating, setMinRating] = useState<string>(() =>
    initialRating && initialRating >= 1 && initialRating <= 5 ? String(initialRating) : ''
  );
  const [maxRating, setMaxRating] = useState<string>(() =>
    initialRating && initialRating >= 1 && initialRating <= 5 ? String(initialRating) : ''
  );

  // 本地最近一次触发返回的报告覆盖（用于展示 running/unknown/新生成报告）
  const [overrideReport, setOverrideReport] = useState<ReviewAnalysisReport | null>(null);
  const [inProgressBanner, setInProgressBanner] = useState(false);
  const [banner, setBanner] = useState<{ type: 'ok' | 'err' | 'warn'; text: string } | null>(null);
  const [copiedSummary, setCopiedSummary] = useState(false);

  const [selectedCandidateIds, setSelectedCandidateIds] = useState<Record<string, boolean>>({});
  const [drafts, setDrafts] = useState<Record<string, CandidateDraft>>({});
  const [editingIds, setEditingIds] = useState<Record<string, boolean>>({});
  const [expandedEvidenceIds, setExpandedEvidenceIds] = useState<Record<string, boolean>>({});

  // 打开抽屉时同步初始筛选条件
  useEffect(() => {
    if (!open) return;
    setSelectedAsin(initialAsin || '');
    if (initialRating && initialRating >= 1 && initialRating <= 5) {
      setMinRating(String(initialRating));
      setMaxRating(String(initialRating));
    } else {
      setMinRating('');
      setMaxRating('');
    }
    setOverrideReport(null);
    setInProgressBanner(false);
    setBanner(null);
  }, [open, initialAsin, initialRating]);

  // 原生 <dialog> showModal() 管理及 Safari 等不支持 closedby="any" 时的外点关闭兜底
  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;
    if (open) {
      if (!dialog.open) {
        dialog.showModal();
      }
    } else if (dialog.open) {
      dialog.close();
    }
  }, [open]);

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog || !open) return;
    const handleClose = () => {
      dialog.returnValue = '';
      onClose();
    };
    dialog.addEventListener('close', handleClose);

    if (typeof window !== 'undefined' && !('closedBy' in HTMLDialogElement.prototype)) {
      const isOutside = (e: PointerEvent) => {
        const rect = dialog.getBoundingClientRect();
        return (
          e.clientX < rect.left ||
          e.clientX > rect.right ||
          e.clientY < rect.top ||
          e.clientY > rect.bottom
        );
      };
      let pressedOutside = false;
      const onPointerDown = (e: PointerEvent) => {
        pressedOutside = isOutside(e);
      };
      const onPointerUp = (e: PointerEvent) => {
        if (pressedOutside && isOutside(e)) {
          dialog.close();
        }
      };
      dialog.addEventListener('pointerdown', onPointerDown);
      dialog.addEventListener('pointerup', onPointerUp);
      return () => {
        dialog.removeEventListener('close', handleClose);
        dialog.removeEventListener('pointerdown', onPointerDown);
        dialog.removeEventListener('pointerup', onPointerUp);
      };
    }

    return () => {
      dialog.removeEventListener('close', handleClose);
    };
  }, [open, onClose]);

  const latestQuery = useLatestReviewAnalysis(
    marketplace,
    researchId,
    selectedAsin,
    open && Boolean(selectedAsin)
  );

  const activeReport: ReviewAnalysisReport | null = useMemo(() => {
    if (overrideReport && overrideReport.asin.toUpperCase() === selectedAsin.toUpperCase()) {
      return overrideReport;
    }
    return latestQuery.data ?? null;
  }, [overrideReport, latestQuery.data, selectedAsin]);

  // 切换商品时清空本地临时报告与选中草稿
  const handleSelectAsin = (asin: string) => {
    setSelectedAsin(asin);
    setOverrideReport(null);
    setInProgressBanner(false);
    setBanner(null);
    setSelectedCandidateIds({});
    setDrafts({});
    setEditingIds({});
    setExpandedEvidenceIds({});
  };

  // 当报告 ID 变化时，为未采纳候选项初始化勾选与草稿（版本冲突刷新时不重置）
  const lastReportIdRef = useRef<string>('');
  useEffect(() => {
    const rid = activeReport?.id || '';
    if (!rid || rid === lastReportIdRef.current) return;
    lastReportIdRef.current = rid;
    const allCands = [...(activeReport?.painPoints || []), ...(activeReport?.delightPoints || [])];
    const nextSel: Record<string, boolean> = {};
    const nextDrafts: Record<string, CandidateDraft> = {};
    for (const c of allCands) {
      if (!c.adopted) {
        nextSel[c.candidateId] = true;
      }
      nextDrafts[c.candidateId] = {
        tag: c.tag,
        sampleQuote: c.sampleQuote,
        actionAdvice: c.actionAdvice
      };
    }
    setSelectedCandidateIds(nextSel);
    setDrafts(nextDrafts);
    setEditingIds({});
    setExpandedEvidenceIds({});
  }, [activeReport]);

  // 预估当前商品与星级区间命中的原始评论数
  const estimatedMatchCount = useMemo(() => {
    if (!selectedAsin) return 0;
    const minVal = minRating ? Number(minRating) : undefined;
    const maxVal = maxRating ? Number(maxRating) : undefined;
    const hasFilter = minVal !== undefined || maxVal !== undefined;
    let count = 0;
    for (const r of insights) {
      if (r.insightType !== 'review') continue;
      if ((r.competitorAsin || '').toUpperCase() !== selectedAsin.toUpperCase()) continue;
      if (hasFilter) {
        if (r.rating === undefined || r.rating < 1 || r.rating > 5) continue;
        if (minVal !== undefined && r.rating < minVal) continue;
        if (maxVal !== undefined && r.rating > maxVal) continue;
      }
      count++;
    }
    return count;
  }, [insights, selectedAsin, minRating, maxRating]);

  const parsedMin = minRating ? Number(minRating) : undefined;
  const parsedMax = maxRating ? Number(maxRating) : undefined;
  const invalidRatingRange =
    parsedMin !== undefined && parsedMax !== undefined && parsedMin > parsedMax;

  const allCandidates = useMemo(
    () => [...(activeReport?.painPoints || []), ...(activeReport?.delightPoints || [])],
    [activeReport]
  );
  const selectableCandidates = useMemo(
    () => allCandidates.filter((c) => !c.adopted),
    [allCandidates]
  );
  const selectedCount = useMemo(
    () => selectableCandidates.filter((c) => selectedCandidateIds[c.candidateId]).length,
    [selectableCandidates, selectedCandidateIds]
  );

  async function handleRunAnalysis() {
    if (!selectedAsin || invalidRatingRange || isAnalyzing) return;
    setBanner(null);
    setInProgressBanner(false);
    try {
      const res = await onAnalyze({
        marketplace,
        researchId,
        asin: selectedAsin,
        minRating: parsedMin,
        maxRating: parsedMax,
        requestId: newOperationId()
      });
      setOverrideReport(res.report);
      setInProgressBanner(res.inProgress);
      if (res.inProgress) {
        setBanner({
          type: 'warn',
          text: '相同条件的分析任务正在执行中，已合并请求；请稍后刷新查看结果。'
        });
      } else if (res.report.status === 'unknown') {
        setBanner({
          type: 'warn',
          text:
            res.report.errorMessage ||
            '模型调用超时且执行结果未知，请先刷新查看或手动点击“重新分析”。'
        });
      } else if (res.report.status === 'succeeded') {
        lastReportIdRef.current = '';
        setBanner({
          type: 'ok',
          text: `已完成 ${selectedAsin} 的评论 AI 分析（送审 ${res.report.analyzedReviewCount} 条，生成 ${res.report.painPoints.length} 条痛点与 ${res.report.delightPoints.length} 条爽点）。`
        });
      }
    } catch (err) {
      setBanner({
        type: 'err',
        text: err instanceof Error ? err.message : '评论 AI 分析失败，请稍后重试。'
      });
    }
  }

  async function handleApplySelected() {
    if (!activeReport || activeReport.status !== 'succeeded' || selectedCount === 0 || isApplying) {
      return;
    }
    setBanner(null);
    const chosen: ApplyReviewAnalysisCandidateInput[] = [];
    for (const c of selectableCandidates) {
      if (!selectedCandidateIds[c.candidateId]) continue;
      const d = drafts[c.candidateId];
      chosen.push({
        candidateId: c.candidateId,
        tag: d ? d.tag : c.tag,
        sampleQuote: d ? d.sampleQuote : c.sampleQuote,
        actionAdvice: d ? d.actionAdvice : c.actionAdvice
      });
    }
    try {
      const res = await onApplyInsights({
        marketplace,
        researchId,
        expectedVersion: recordVersion,
        operationId: newOperationId(),
        analysisId: activeReport.id,
        candidates: chosen
      });
      setOverrideReport(null);
      await latestQuery.refetch();
      const added = res.insightIds?.length || 0;
      const skipped = res.alreadyAdoptedCandidateIds?.length || 0;
      setBanner({
        type: 'ok',
        text:
          skipped > 0
            ? `已采纳 ${added} 条洞察到调研列表（${skipped} 条此前已采纳，已自动跳过）。`
            : `已成功批量采纳 ${added} 条 AI 洞察到调研列表。`
      });
    } catch (err) {
      if (
        err instanceof ResearchApiError &&
        (err.status === 409 || err.reason === 'VERSION_CONFLICT')
      ) {
        onConflict?.(err);
        setBanner({
          type: 'warn',
          text: '调研记录已被他人更新，已自动刷新最新版本并保留你当前的勾选与编辑内容，确认后请再次点击“采纳选中项”。'
        });
        return;
      }
      setBanner({
        type: 'err',
        text: err instanceof Error ? err.message : '批量采纳失败，请稍后重试。'
      });
    }
  }

  async function handleCopySummary(sourceElement?: Element | null) {
    if (!activeReport?.summary) return;
    const s = activeReport.summary;
    const lines = [
      `商品 ASIN：${activeReport.asin}`,
      `筛选范围：${formatFilterLabel(activeReport.filter?.minRating, activeReport.filter?.maxRating)}`,
      `样本覆盖：命中 ${activeReport.totalReviewCount} / 有效 ${activeReport.eligibleReviewCount} / 送审 ${activeReport.analyzedReviewCount}`,
      s.overview ? `\n【口碑概述】\n${s.overview}` : '',
      s.userProfileAndScenarios ? `\n【用户画像与使用场景】\n${s.userProfileAndScenarios}` : '',
      s.differentiationAdvice ? `\n【差异化选品与改进建议】\n${s.differentiationAdvice}` : ''
    ].filter(Boolean);
    const ok = await copyTextToClipboard(lines.join('\n'), sourceElement ?? dialogRef.current);
    if (ok) {
      setCopiedSummary(true);
      window.setTimeout(() => setCopiedSummary(false), 1800);
    } else {
      setBanner({ type: 'err', text: '复制失败，请手动选中文本复制。' });
    }
  }

  const toggleAllSelectable = (checked: boolean) => {
    const next: Record<string, boolean> = {};
    for (const c of selectableCandidates) {
      next[c.candidateId] = checked;
    }
    setSelectedCandidateIds(next);
  };

  const renderCandidateCard = (c: ReviewAnalysisCandidate) => {
    const isPain = c.insightType === 'pain_point';
    const draft = drafts[c.candidateId] || {
      tag: c.tag,
      sampleQuote: c.sampleQuote,
      actionAdvice: c.actionAdvice
    };
    const isEditing = Boolean(editingIds[c.candidateId]);
    const isExpanded = Boolean(expandedEvidenceIds[c.candidateId]);
    const quoteEdited = draft.sampleQuote.trim() !== c.sampleQuote.trim();

    return (
      <article
        key={c.candidateId}
        className={cn(
          'rounded-xl border p-3 transition-colors',
          c.adopted
            ? 'border-border/60 bg-muted/20 opacity-80'
            : isPain
              ? 'border-rose-500/25 bg-rose-500/[0.03]'
              : 'border-emerald-500/25 bg-emerald-500/[0.03]'
        )}
      >
        <div className='flex items-start justify-between gap-2'>
          <label className='flex min-w-0 cursor-pointer items-center gap-2'>
            <input
              type='checkbox'
              aria-label={`选择候选项：${draft.tag || c.tag}`}
              disabled={c.adopted}
              checked={!c.adopted && Boolean(selectedCandidateIds[c.candidateId])}
              onChange={(e) =>
                setSelectedCandidateIds((prev) => ({
                  ...prev,
                  [c.candidateId]: e.target.checked
                }))
              }
              className='size-4 rounded border-input accent-primary'
            />
            <span className='text-sm font-semibold leading-snug'>{draft.tag || c.tag}</span>
          </label>
          <div className='flex shrink-0 items-center gap-2'>
            <span
              className={cn(
                'rounded-full px-2 py-0.5 text-[11px] font-semibold tabular-nums',
                isPain
                  ? 'bg-rose-500/15 text-rose-700 dark:text-rose-300'
                  : 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
              )}
            >
              样本提及占比 {c.mentionRatioPct.toFixed(1)}% ({c.mentionCount} 条)
            </span>
            {c.adopted ? (
              <span className='rounded-full bg-indigo-500/15 px-2 py-0.5 text-[10px] font-medium text-indigo-700 dark:text-indigo-300'>
                {c.adoptedInsightDeleted ? '已采纳（洞察已删）' : '已采纳'}
              </span>
            ) : (
              <button
                type='button'
                onClick={() =>
                  setEditingIds((prev) => ({ ...prev, [c.candidateId]: !prev[c.candidateId] }))
                }
                className='text-[11px] text-primary hover:underline'
              >
                {isEditing ? '完成编辑' : '编辑'}
              </button>
            )}
          </div>
        </div>

        {isEditing && !c.adopted ? (
          <div className='mt-2.5 space-y-2 rounded-lg border border-border/70 bg-background p-2.5 text-xs'>
            <label className='block space-y-1'>
              <span className='text-[11px] font-medium text-muted-foreground'>标签</span>
              <input
                type='text'
                aria-label='候选项标签'
                value={draft.tag}
                onChange={(e) =>
                  setDrafts((prev) => ({
                    ...prev,
                    [c.candidateId]: { ...draft, tag: e.target.value }
                  }))
                }
                maxLength={120}
                className='w-full rounded-md border border-input bg-background px-2.5 py-1.5 text-xs focus-visible:outline-2 focus-visible:outline-primary'
              />
            </label>
            <label className='block space-y-1'>
              <span className='text-[11px] font-medium text-muted-foreground'>
                代表性引文展示文本（修改后采纳时将注明已编辑，原始证据仍可查看）
              </span>
              <textarea
                rows={2}
                aria-label='代表性引文展示文本'
                value={draft.sampleQuote}
                onChange={(e) =>
                  setDrafts((prev) => ({
                    ...prev,
                    [c.candidateId]: { ...draft, sampleQuote: e.target.value }
                  }))
                }
                className='w-full rounded-md border border-input bg-background px-2.5 py-1.5 text-xs focus-visible:outline-2 focus-visible:outline-primary'
              />
            </label>
            <label className='block space-y-1'>
              <span className='text-[11px] font-medium text-muted-foreground'>行动建议</span>
              <textarea
                rows={2}
                aria-label='行动建议'
                value={draft.actionAdvice}
                onChange={(e) =>
                  setDrafts((prev) => ({
                    ...prev,
                    [c.candidateId]: { ...draft, actionAdvice: e.target.value }
                  }))
                }
                maxLength={500}
                className='w-full rounded-md border border-input bg-background px-2.5 py-1.5 text-xs focus-visible:outline-2 focus-visible:outline-primary'
              />
            </label>
          </div>
        ) : (
          <div className='mt-2 space-y-2 text-xs'>
            <blockquote className='rounded-lg border-l-2 border-muted-foreground/40 bg-background/80 px-2.5 py-1.5'>
              <div className='mb-1 flex flex-wrap items-center justify-between gap-1 text-[10px] text-muted-foreground'>
                <div className='flex items-center gap-1.5'>
                  <span className='rounded bg-muted px-1.5 py-0.5'>
                    {c.sampleQuoteLang === 'zh' ? '中文译文' : '英文原文'}
                  </span>
                  {quoteEdited ? (
                    <span className='rounded bg-amber-500/15 px-1.5 py-0.5 text-amber-700 dark:text-amber-300'>
                      引文已编辑
                    </span>
                  ) : null}
                </div>
                {c.representativeReviewDeleted ? (
                  <span className='text-amber-700 dark:text-amber-300'>
                    原评论已删除，链接失效（已保留快照）
                  </span>
                ) : c.representativeReviewId ? (
                  <button
                    type='button'
                    onClick={() => {
                      onLocateReview(c.representativeReviewId);
                      onClose();
                    }}
                    className='text-primary hover:underline'
                  >
                    定位到原评论 #{c.representativeReviewId}
                  </button>
                ) : null}
              </div>
              <p
                lang={c.sampleQuoteLang === 'en' && !quoteEdited ? 'en' : undefined}
                className='leading-relaxed text-foreground'
              >
                “{draft.sampleQuote || c.sampleQuote}”
              </p>
            </blockquote>

            {draft.actionAdvice || c.actionAdvice ? (
              <div className='flex items-start gap-1.5 rounded-lg bg-background/80 px-2.5 py-1.5 text-[11px]'>
                <Icons.ecomLightbulb className='mt-0.5 size-3.5 shrink-0 text-amber-500' />
                <div>
                  <span className='font-semibold text-foreground'>
                    {isPain ? '改进建议：' : '卖点与 Listing 建议：'}
                  </span>
                  <span className='text-muted-foreground'>
                    {draft.actionAdvice || c.actionAdvice}
                  </span>
                </div>
              </div>
            ) : null}
          </div>
        )}

        {c.evidences?.length > 1 ? (
          <div className='mt-2 border-t border-border/50 pt-1.5'>
            <button
              type='button'
              onClick={() =>
                setExpandedEvidenceIds((prev) => ({
                  ...prev,
                  [c.candidateId]: !prev[c.candidateId]
                }))
              }
              className='text-[11px] text-muted-foreground hover:text-foreground hover:underline'
            >
              {isExpanded
                ? '收起全部证据快照'
                : `查看关联证据快照（共 ${c.evidenceReviewIds.length} 条）`}
            </button>
            {isExpanded ? (
              <ul className='mt-1.5 space-y-1.5'>
                {c.evidences.map((ev) => (
                  <li
                    key={ev.reviewId}
                    className='rounded-md bg-background/70 px-2 py-1.5 text-[11px] text-muted-foreground'
                  >
                    <div className='mb-0.5 flex items-center justify-between gap-2 text-[10px]'>
                      <span>
                        #{ev.reviewId}
                        {ev.rating ? ` · ${ev.rating}★` : ''}
                        {ev.reviewDate ? ` · ${ev.reviewDate}` : ''}
                      </span>
                      {ev.deleted ? (
                        <span className='text-amber-700 dark:text-amber-300'>原评论已删除</span>
                      ) : (
                        <button
                          type='button'
                          onClick={() => {
                            onLocateReview(ev.reviewId);
                            onClose();
                          }}
                          className='text-primary hover:underline'
                        >
                          定位
                        </button>
                      )}
                    </div>
                    <p lang={ev.quoteLang === 'en' ? 'en' : undefined} className='text-foreground'>
                      {ev.quote}
                    </p>
                  </li>
                ))}
              </ul>
            ) : null}
          </div>
        ) : null}
      </article>
    );
  };

  return (
    <dialog
      ref={dialogRef}
      aria-labelledby={titleId}
      {...({ closedby: 'any' } as Record<string, string>)}
      onPointerDown={(e) => e.stopPropagation()}
      onPointerUp={(e) => e.stopPropagation()}
      onCancel={(e) => e.stopPropagation()}
      className='fixed inset-y-0 right-0 left-auto m-0 hidden h-dvh max-h-dvh w-full max-w-3xl flex-col overflow-hidden border-l border-border bg-background p-0 text-foreground shadow-2xl overscroll-contain backdrop:bg-black/45 backdrop:overflow-hidden backdrop:overscroll-contain open:flex'
    >
      {/* Header */}
      <div className='flex items-center justify-between gap-3 border-b border-border px-5 py-3.5'>
        <div className='min-w-0'>
          <h2 id={titleId} className='flex items-center gap-2 text-base font-semibold'>
            <Icons.sparkles className='size-4 text-indigo-500' />
            AI 评论口碑分析
          </h2>
          <p className='mt-0.5 text-xs text-muted-foreground'>
            按单个商品生成口碑摘要与候选痛点/爽点，预览编辑后批量采纳到调研洞察列表。
          </p>
        </div>
        <button
          type='button'
          onClick={() => dialogRef.current?.close()}
          aria-label='关闭 AI 评论分析抽屉'
          className='inline-flex min-h-8 min-w-8 items-center justify-center rounded-md border border-border text-muted-foreground hover:bg-muted hover:text-foreground'
        >
          <Icons.close className='size-4' />
        </button>
      </div>

      {/* Controls */}
      <div className='space-y-3 border-b border-border bg-muted/20 px-5 py-3.5'>
        <div className='grid grid-cols-1 gap-2.5 sm:grid-cols-3'>
          <label className='space-y-1 text-xs sm:col-span-1'>
            <span className='font-medium text-muted-foreground'>分析商品（必选）</span>
            <select
              value={selectedAsin}
              onChange={(e) => handleSelectAsin(e.target.value)}
              className='w-full rounded-md border border-input bg-background px-2.5 py-1.5 text-xs focus-visible:outline-2 focus-visible:outline-primary'
            >
              <option value=''>请选择单个商品 ASIN</option>
              {productOptions.map((opt) => (
                <option key={opt.asin} value={opt.asin}>
                  {opt.label}
                </option>
              ))}
            </select>
          </label>
          <label className='space-y-1 text-xs'>
            <span className='font-medium text-muted-foreground'>最低星级</span>
            <select
              value={minRating}
              onChange={(e) => setMinRating(e.target.value)}
              className='w-full rounded-md border border-input bg-background px-2.5 py-1.5 text-xs focus-visible:outline-2 focus-visible:outline-primary'
            >
              <option value=''>不限</option>
              {[1, 2, 3, 4, 5].map((n) => (
                <option key={n} value={String(n)}>
                  {n} 星
                </option>
              ))}
            </select>
          </label>
          <label className='space-y-1 text-xs'>
            <span className='font-medium text-muted-foreground'>最高星级</span>
            <select
              value={maxRating}
              onChange={(e) => setMaxRating(e.target.value)}
              className='w-full rounded-md border border-input bg-background px-2.5 py-1.5 text-xs focus-visible:outline-2 focus-visible:outline-primary'
            >
              <option value=''>不限</option>
              {[1, 2, 3, 4, 5].map((n) => (
                <option key={n} value={String(n)}>
                  {n} 星
                </option>
              ))}
            </select>
          </label>
        </div>

        <div className='flex flex-wrap items-center justify-between gap-2 text-xs'>
          <div className='flex flex-wrap items-center gap-2 text-muted-foreground'>
            <span>
              当前条件：
              <strong className='text-foreground'>
                {selectedAsin || '未选商品'} · {formatFilterLabel(parsedMin, parsedMax)}
              </strong>
            </span>
            {selectedAsin ? (
              <span className='rounded-full bg-muted px-2 py-0.5 tabular-nums'>
                预估命中原始评论 {estimatedMatchCount} 条
              </span>
            ) : null}
            {invalidRatingRange ? (
              <span className='text-destructive'>最低星级不能大于最高星级</span>
            ) : null}
          </div>

          <div className='flex items-center gap-2'>
            {activeReport && activeReport.status === 'succeeded' ? (
              <button
                type='button'
                disabled={!selectedAsin || invalidRatingRange || isAnalyzing || inProgressBanner}
                onClick={() => void handleRunAnalysis()}
                className='inline-flex items-center gap-1.5 rounded-md border border-border bg-background px-3 py-1.5 text-xs font-medium hover:bg-muted disabled:opacity-50'
              >
                <Icons.refresh className={cn('size-3.5', isAnalyzing && 'animate-spin')} />
                {isAnalyzing ? '分析中…' : '重新分析'}
              </button>
            ) : (
              <button
                type='button'
                disabled={!selectedAsin || invalidRatingRange || isAnalyzing || inProgressBanner}
                onClick={() => void handleRunAnalysis()}
                className='inline-flex items-center gap-1.5 rounded-md bg-indigo-600 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-indigo-700 disabled:opacity-50'
              >
                <Icons.sparkles className='size-3.5' />
                {isAnalyzing ? '正在分析评论…' : '开始 AI 分析'}
              </button>
            )}
          </div>
        </div>

        {banner ? (
          <div
            className={cn(
              'rounded-lg border px-3 py-2 text-xs',
              banner.type === 'ok'
                ? 'border-emerald-500/30 bg-emerald-500/10 text-emerald-800 dark:text-emerald-200'
                : banner.type === 'warn'
                  ? 'border-amber-500/30 bg-amber-500/10 text-amber-800 dark:text-amber-200'
                  : 'border-destructive/30 bg-destructive/10 text-destructive'
            )}
          >
            {banner.text}
          </div>
        ) : null}
      </div>

      {/* Body */}
      <div className='flex-1 space-y-4 overflow-y-auto px-5 py-4'>
        {!selectedAsin ? (
          <div className='rounded-xl border border-dashed border-border p-8 text-center text-xs text-muted-foreground'>
            请先在上方选择一个商品 ASIN，再查看历史报告或发起 AI 评论分析。
          </div>
        ) : latestQuery.isLoading && !activeReport ? (
          <div className='rounded-xl border border-border p-8 text-center text-xs text-muted-foreground'>
            正在加载该商品最近一次分析报告…
          </div>
        ) : !activeReport ? (
          <div className='rounded-xl border border-dashed border-border p-8 text-center text-xs text-muted-foreground'>
            商品 <strong className='font-mono text-foreground'>{selectedAsin}</strong> 暂无历史 AI
            分析报告。确认星级区间后点击「开始 AI 分析」即可生成口碑摘要与候选痛点、爽点。
          </div>
        ) : activeReport.status === 'running' || activeReport.status === 'unknown' ? (
          <div className='space-y-3 rounded-xl border border-amber-500/30 bg-amber-500/10 p-4 text-xs'>
            <p className='font-semibold text-amber-900 dark:text-amber-200'>
              {activeReport.status === 'running' ? '分析任务正在进行中' : '上次分析结果未知'}
            </p>
            <p className='text-muted-foreground'>
              {activeReport.errorMessage ||
                '系统正在等待大模型返回结果，你可以稍后刷新查看最新报告，或手动重新发起分析。'}
            </p>
            <div className='flex items-center gap-2'>
              <button
                type='button'
                onClick={() => {
                  setOverrideReport(null);
                  setInProgressBanner(false);
                  void latestQuery.refetch();
                }}
                className='rounded-md border border-border bg-background px-3 py-1.5 text-xs font-medium hover:bg-muted'
              >
                刷新查看报告
              </button>
              {activeReport.status === 'unknown' ? (
                <button
                  type='button'
                  disabled={isAnalyzing}
                  onClick={() => void handleRunAnalysis()}
                  className='rounded-md bg-indigo-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-indigo-700 disabled:opacity-50'
                >
                  手动重新分析
                </button>
              ) : null}
            </div>
          </div>
        ) : (
          <>
            {/* Report Meta */}
            <div className='space-y-2.5 rounded-xl border border-border bg-muted/20 p-3 text-xs'>
              {(() => {
                const matchedOpt = productOptions.find(
                  (opt) => opt.asin.toUpperCase() === activeReport.asin.toUpperCase()
                );
                return (
                  <ProductIdentity
                    variant='compact'
                    asin={activeReport.asin}
                    marketplace={marketplace}
                    imageUrl={matchedOpt?.imageUrl}
                    titleZh={matchedOpt?.titleZh}
                    titleEn={matchedOpt?.titleEn}
                    title={matchedOpt?.title}
                    badges={
                      matchedOpt?.roleLabel ? (
                        <span className='rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground'>
                          {matchedOpt.roleLabel}
                        </span>
                      ) : null
                    }
                  />
                );
              })()}
              <div className='flex flex-wrap items-center justify-between gap-2 border-t border-border/60 pt-2'>
                <div className='flex flex-wrap items-center gap-x-3 gap-y-1 text-muted-foreground'>
                  <span>
                    报告筛选：
                    <strong className='text-foreground'>
                      {formatFilterLabel(
                        activeReport.filter?.minRating,
                        activeReport.filter?.maxRating
                      )}
                    </strong>
                  </span>
                  <span>
                    样本覆盖：命中 {activeReport.totalReviewCount} · 有效{' '}
                    {activeReport.eligibleReviewCount} · 送审 {activeReport.analyzedReviewCount}
                  </span>
                </div>
                <div className='flex flex-wrap items-center gap-x-2 text-[11px] text-muted-foreground'>
                  {activeReport.model ? (
                    <span className='font-mono'>
                      {activeReport.provider ? `${activeReport.provider}/` : ''}
                      {activeReport.model}
                    </span>
                  ) : null}
                  {activeReport.promptTokens !== undefined ||
                  activeReport.completionTokens !== undefined ? (
                    <span className='tabular-nums'>
                      Tokens: {activeReport.promptTokens ?? 0}↑/{activeReport.completionTokens ?? 0}
                      ↓
                    </span>
                  ) : null}
                  {activeReport.createdAt ? (
                    <span>{formatDateTimeShort(activeReport.createdAt)}</span>
                  ) : null}
                </div>
              </div>
              {activeReport.samplingNote ? (
                <p className='mt-2 rounded-md bg-amber-500/10 px-2.5 py-1.5 text-[11px] text-amber-800 dark:text-amber-200'>
                  采样说明：{activeReport.samplingNote}
                </p>
              ) : null}
            </div>

            {/* Summary */}
            {activeReport.summary ? (
              <section className='space-y-2.5 rounded-xl border border-border p-3.5 text-xs'>
                <div className='flex items-center justify-between gap-2'>
                  <h3 className='text-sm font-semibold'>口碑摘要</h3>
                  <button
                    type='button'
                    onClick={(event) => void handleCopySummary(event.currentTarget)}
                    className='inline-flex items-center gap-1 rounded-md border border-border px-2.5 py-1 text-[11px] font-medium hover:bg-muted'
                  >
                    <Icons.ecomCopy className='size-3' />
                    {copiedSummary ? '已复制' : '复制摘要'}
                  </button>
                </div>
                {activeReport.summary.ratingDistribution?.length ? (
                  <div className='flex flex-wrap items-center gap-1.5 text-[11px]'>
                    <span className='text-muted-foreground'>筛选范围星级分布：</span>
                    {activeReport.summary.ratingDistribution.map((b) => (
                      <span
                        key={b.rating}
                        className='rounded bg-muted px-2 py-0.5 tabular-nums text-foreground'
                      >
                        {b.rating === 0 ? '无星级' : `${b.rating}★`} {b.count} 条
                      </span>
                    ))}
                  </div>
                ) : null}
                {activeReport.summary.overview ? (
                  <div>
                    <div className='font-medium text-muted-foreground'>口碑概述</div>
                    <p className='mt-0.5 leading-relaxed text-foreground'>
                      {activeReport.summary.overview}
                    </p>
                  </div>
                ) : null}
                {activeReport.summary.userProfileAndScenarios ? (
                  <div>
                    <div className='font-medium text-muted-foreground'>用户画像与使用场景</div>
                    <p className='mt-0.5 leading-relaxed text-foreground'>
                      {activeReport.summary.userProfileAndScenarios}
                    </p>
                  </div>
                ) : null}
                {activeReport.summary.differentiationAdvice ? (
                  <div>
                    <div className='font-medium text-muted-foreground'>差异化选品与改进建议</div>
                    <p className='mt-0.5 leading-relaxed text-foreground'>
                      {activeReport.summary.differentiationAdvice}
                    </p>
                  </div>
                ) : null}
              </section>
            ) : null}

            {/* Selection toolbar */}
            {allCandidates.length > 0 ? (
              <div className='flex flex-wrap items-center justify-between gap-2 rounded-lg bg-muted/30 px-3 py-2 text-xs'>
                <div className='flex items-center gap-3'>
                  <span className='font-medium'>
                    候选洞察（共 {allCandidates.length} 条，可选 {selectableCandidates.length} 条）
                  </span>
                  {selectableCandidates.length > 0 ? (
                    <>
                      <button
                        type='button'
                        onClick={() => toggleAllSelectable(true)}
                        className='text-primary hover:underline'
                      >
                        全选未采纳
                      </button>
                      <button
                        type='button'
                        onClick={() => toggleAllSelectable(false)}
                        className='text-muted-foreground hover:text-foreground hover:underline'
                      >
                        取消全选
                      </button>
                    </>
                  ) : null}
                </div>
                <span className='text-[11px] text-muted-foreground'>
                  以下结论为 AI 候选建议，提及占比按实际送审样本计算
                </span>
              </div>
            ) : null}

            {/* Pain Points */}
            {activeReport.painPoints.length > 0 ? (
              <section className='space-y-2'>
                <h3 className='flex items-center gap-1.5 text-xs font-semibold text-rose-600 dark:text-rose-400'>
                  <Icons.ecomThumbsDown className='size-3.5' />
                  候选差评痛点（{activeReport.painPoints.length}）
                </h3>
                <div className='space-y-2.5'>
                  {activeReport.painPoints.map((c) => renderCandidateCard(c))}
                </div>
              </section>
            ) : null}

            {/* Delight Points */}
            {activeReport.delightPoints.length > 0 ? (
              <section className='space-y-2'>
                <h3 className='flex items-center gap-1.5 text-xs font-semibold text-emerald-600 dark:text-emerald-400'>
                  <Icons.ecomThumbsUp className='size-3.5' />
                  候选好评爽点（{activeReport.delightPoints.length}）
                </h3>
                <div className='space-y-2.5'>
                  {activeReport.delightPoints.map((c) => renderCandidateCard(c))}
                </div>
              </section>
            ) : null}
          </>
        )}
      </div>

      {/* Footer */}
      {activeReport && activeReport.status === 'succeeded' && allCandidates.length > 0 ? (
        <div className='flex items-center justify-between gap-3 border-t border-border bg-muted/20 px-5 py-3 text-xs'>
          <span className='text-muted-foreground'>
            已选 <strong className='text-foreground'>{selectedCount}</strong> 条待采纳候选项
          </span>
          <div className='flex items-center gap-2'>
            <button
              type='button'
              onClick={() => dialogRef.current?.close()}
              className='rounded-md border border-border px-3 py-1.5 text-xs font-medium hover:bg-muted'
            >
              关闭
            </button>
            <button
              type='button'
              disabled={selectedCount === 0 || isApplying}
              onClick={() => void handleApplySelected()}
              className='inline-flex items-center gap-1.5 rounded-md bg-primary px-4 py-1.5 text-xs font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50'
            >
              {isApplying ? '采纳中…' : `采纳选中项（${selectedCount}）`}
            </button>
          </div>
        </div>
      ) : null}
    </dialog>
  );
}
