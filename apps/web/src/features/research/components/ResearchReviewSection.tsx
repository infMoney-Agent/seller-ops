'use client';

import { useEffect, useId, useMemo, useRef, useState, type FormEvent } from 'react';
import ExtensionSlot from '@/components/ExtensionSlot';
import { Icons } from '@/components/icons';
import { ExtensionBridgeError } from '@/lib/extension-bridge';
import { cn } from '@/lib/utils';
import {
  ResearchApiError,
  newOperationId,
  type AnalyzeResearchReviewsResult,
  type ApplyReviewAnalysisCandidateInput,
  type ApplyReviewAnalysisInsightsResult,
  type ConfirmResearchAmazonReviewDiffsResult,
  type FetchResearchReviewsFromAmazonResult,
  type ResearchAmazonReviewDiff,
  type ReviewInsight,
  type ReviewInsightInput,
  type ReviewInsightType,
  type TranslateResearchContentResult
} from '../types';
import { ResearchReviewAnalysisDrawer } from './ResearchReviewAnalysisDrawer';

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
  activeAsin?: string;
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
  onFetchReviews?: (params: {
    marketplace: string;
    researchId: string;
    asin: string;
    page?: number;
    source?: 'amazon' | 'sellersprite';
  }) => Promise<FetchResearchReviewsFromAmazonResult>;
  onConfirmReviewDiffs?: (params: {
    marketplace: string;
    researchId: string;
    asin: string;
    confirmToken: string;
    selectedReviewIds: string[];
  }) => Promise<ConfirmResearchAmazonReviewDiffsResult>;
  onTranslateContent?: (params: {
    marketplace: string;
    researchId: string;
    includeTitles?: boolean;
    includeReviews?: boolean;
    reviewIds?: string[];
  }) => Promise<TranslateResearchContentResult>;
  onAnalyzeReviews?: (params: {
    marketplace: string;
    researchId: string;
    asin: string;
    minRating?: number;
    maxRating?: number;
    requestId: string;
  }) => Promise<AnalyzeResearchReviewsResult>;
  onApplyReviewAnalysisInsights?: (params: {
    marketplace: string;
    researchId: string;
    expectedVersion: string;
    operationId: string;
    analysisId: string;
    candidates: ApplyReviewAnalysisCandidateInput[];
  }) => Promise<ApplyReviewAnalysisInsightsResult>;
  isSaving: boolean;
  isDeleting: boolean;
  isFetchingReviews?: boolean;
  isConfirmingReviewDiffs?: boolean;
  isTranslatingContent?: boolean;
  isAnalyzingReviews?: boolean;
  isApplyingReviewAnalysis?: boolean;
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
  activeAsin,
  onSaveInsight,
  onDeleteInsight,
  onFetchReviews,
  onConfirmReviewDiffs,
  onTranslateContent,
  onAnalyzeReviews,
  onApplyReviewAnalysisInsights,
  isSaving,
  isDeleting,
  isFetchingReviews = false,
  isConfirmingReviewDiffs = false,
  isTranslatingContent = false,
  isAnalyzingReviews = false,
  isApplyingReviewAnalysis = false,
  onConflict
}: Props) {
  const uid = useId();
  const headingId = `${uid}-heading`;
  const formHeadingId = `${uid}-form-heading`;

  const [filter, setFilter] = useState<'all' | ReviewInsightType>('all');
  const [asinFilter, setAsinFilter] = useState('');
  const [ratingFilter, setRatingFilter] = useState<number>(0);
  const [keywordFilter, setKeywordFilter] = useState('');
  const [fetchAsin, setFetchAsin] = useState(() => activeAsin || competitorOptions[0]?.asin || '');
  useEffect(() => {
    if (activeAsin) {
      setFetchAsin(activeAsin);
    }
  }, [activeAsin]);
  const [reviewSource, setReviewSource] = useState<'amazon' | 'sellersprite'>('sellersprite');
  const [collectingSource, setCollectingSource] = useState<'amazon' | 'sellersprite' | null>(null);
  const fetchingReviews = isFetchingReviews || collectingSource !== null;
  const [fetchResult, setFetchResult] = useState<FetchResearchReviewsFromAmazonResult | null>(null);
  const [pendingReviewDiffs, setPendingReviewDiffs] = useState<ResearchAmazonReviewDiff[]>([]);
  const [reviewConfirmToken, setReviewConfirmToken] = useState('');
  const [selectedDiffIds, setSelectedDiffIds] = useState<Record<string, boolean>>({});
  const [showOverwrittenManuals, setShowOverwrittenManuals] = useState(false);
  const [batchReviewState, setBatchReviewState] = useState<{
    running: boolean;
    current: number;
    total: number;
    currentAsin: string;
    okCount: number;
    insertedTotal: number;
    emptyAsins: string[];
    failures: Array<{ asin: string; message: string }>;
    pendingDiffs: Array<{
      asin: string;
      confirmToken: string;
      diffs: ResearchAmazonReviewDiff[];
      confirmed?: boolean;
    }>;
  } | null>(null);
  const batchCancelRef = useRef(false);
  const [confirmingBatchDiffs, setConfirmingBatchDiffs] = useState(false);

  const [formOpen, setFormOpen] = useState(false);
  const [analysisDrawerOpen, setAnalysisDrawerOpen] = useState(false);
  const [highlightedReviewId, setHighlightedReviewId] = useState<string | null>(null);
  const [editingId, setEditingId] = useState<string | undefined>(undefined);
  const [form, setForm] = useState<ReviewInsightInput>(EMPTY_FORM);
  const [tagError, setTagError] = useState<string | null>(null);
  const [statusMessage, setStatusMessage] = useState<{ type: 'ok' | 'err'; text: string } | null>(
    null
  );

  const effectiveFetchAsin = fetchAsin || competitorOptions[0]?.asin || '';
  const hasUnsavedDraft =
    formOpen &&
    (form.tag.trim() !== '' || form.sampleQuote.trim() !== '' || form.actionAdvice.trim() !== '');

  const counts = useMemo(() => {
    let pain = 0;
    let delight = 0;
    let review = 0;
    for (const r of insights) {
      if (r.insightType === 'pain_point') pain++;
      else if (r.insightType === 'delight_point') delight++;
      else review++;
    }
    return { all: insights.length, pain, delight, review };
  }, [insights]);

  const sampleStats = useMemo(() => {
    const dist: Record<number, number> = { 1: 0, 2: 0, 3: 0, 4: 0, 5: 0 };
    let rated = 0;
    let vpKnown = 0;
    let vpTrue = 0;
    for (const r of insights) {
      if (r.rating !== undefined && r.rating >= 1 && r.rating <= 5) {
        rated++;
        dist[r.rating]++;
      }
      if (r.verifiedPurchase !== undefined) {
        vpKnown++;
        if (r.verifiedPurchase) vpTrue++;
      }
    }
    return { dist, rated, vpKnown, vpTrue };
  }, [insights]);

  const topPain = useMemo(() => insights.find((r) => r.insightType === 'pain_point'), [insights]);
  const topDelight = useMemo(
    () => insights.find((r) => r.insightType === 'delight_point'),
    [insights]
  );

  const visibleInsights = useMemo(() => {
    const kw = keywordFilter.trim().toLowerCase();
    return insights.filter((r) => {
      if (filter !== 'all' && r.insightType !== filter) return false;
      if (asinFilter && (r.competitorAsin || '').toUpperCase() !== asinFilter.toUpperCase()) {
        return false;
      }
      if (ratingFilter >= 1 && ratingFilter <= 5 && r.rating !== ratingFilter) {
        return false;
      }
      if (kw) {
        const hay =
          `${r.reviewTitle || ''} ${r.reviewTitleZh || ''} ${r.sampleQuote || ''} ${r.sampleQuoteZh || ''} ${r.tag || ''} ${r.actionAdvice || ''} ${r.authorName || ''}`.toLowerCase();
        if (!hay.includes(kw)) return false;
      }
      return true;
    });
  }, [insights, filter, asinFilter, ratingFilter, keywordFilter]);

  const confirmDiscardDraft = () => {
    if (!hasUnsavedDraft) return true;
    return window.confirm('当前编辑表单有未保存内容，确定切换并放弃当前草稿吗？');
  };

  const openCreateForm = () => {
    if (!confirmDiscardDraft()) return;
    setEditingId(undefined);
    setForm({
      ...EMPTY_FORM,
      insightType: filter === 'delight_point' ? 'delight_point' : 'pain_point'
    });
    setTagError(null);
    setStatusMessage(null);
    setFormOpen(true);
  };

  const openEditForm = (item: ReviewInsight, overrideType?: ReviewInsightType) => {
    if (editingId !== item.id && !confirmDiscardDraft()) return;
    setEditingId(item.id);
    setForm({
      competitorAsin: item.competitorAsin || '',
      insightType: overrideType || item.insightType,
      tag: item.tag || '',
      mentionCount: item.mentionCount,
      mentionRatioPct: item.mentionRatioPct,
      sampleQuote: item.sampleQuote || '',
      actionAdvice: item.actionAdvice || ''
    });
    setTagError(null);
    setStatusMessage(null);
    setFormOpen(true);
  };

  async function handleFetchReviews(page: number, source = reviewSource) {
    if (!onFetchReviews || !effectiveFetchAsin || fetchingReviews) return;
    if (!confirmDiscardDraft()) return;
    setStatusMessage(null);
    setReviewSource(source);
    setCollectingSource(source);
    setFetchResult(null);
    setPendingReviewDiffs([]);
    setReviewConfirmToken('');
    try {
      const res = await onFetchReviews({
        marketplace,
        researchId,
        asin: effectiveFetchAsin,
        page,
        source
      });
      setFetchResult(res);
      setPendingReviewDiffs(res.pendingDiffs || []);
      setReviewConfirmToken(res.confirmToken || '');
      const sel: Record<string, boolean> = {};
      for (const d of res.pendingDiffs || []) sel[d.reviewId] = true;
      setSelectedDiffIds(sel);
      setShowOverwrittenManuals(false);
      if (
        (res.insertedCount || 0) === 0 &&
        (res.updatedScrapedCount || 0) === 0 &&
        (res.overwrittenManualCount || 0) === 0 &&
        (res.pendingDiffs || []).length === 0
      ) {
        setStatusMessage({
          type: 'err',
          text: `单子体「${effectiveFetchAsin}」在卖家精灵暂无可采集评论（或均已同步）。`
        });
      }
    } catch (err) {
      setStatusMessage({
        type: 'err',
        text: err instanceof Error ? err.message : '获取评论失败。'
      });
    } finally {
      setCollectingSource(null);
    }
  }

  async function handleBatchFetchReviews() {
    if (!onFetchReviews || competitorOptions.length === 0) return;
    if (!confirmDiscardDraft()) return;
    batchCancelRef.current = false;
    setStatusMessage(null);
    setFetchResult(null);
    setPendingReviewDiffs([]);
    setReviewConfirmToken('');

    const asins = Array.from(new Set(competitorOptions.map((o) => o.asin).filter(Boolean)));
    const emptyAsins: string[] = [];
    const failures: Array<{ asin: string; message: string }> = [];
    const pendingDiffs: Array<{
      asin: string;
      confirmToken: string;
      diffs: ResearchAmazonReviewDiff[];
      confirmed?: boolean;
    }> = [];
    let okCount = 0;
    let insertedTotal = 0;

    setBatchReviewState({
      running: true,
      current: 0,
      total: asins.length,
      currentAsin: asins[0] || '',
      okCount: 0,
      insertedTotal: 0,
      emptyAsins: [],
      failures: [],
      pendingDiffs: []
    });

    for (let i = 0; i < asins.length; i++) {
      if (batchCancelRef.current) break;
      const asin = asins[i];
      setBatchReviewState({
        running: true,
        current: i,
        total: asins.length,
        currentAsin: asin,
        okCount,
        insertedTotal,
        emptyAsins: [...emptyAsins],
        failures: [...failures],
        pendingDiffs: [...pendingDiffs]
      });
      try {
        const res = await onFetchReviews({
          marketplace,
          researchId,
          asin,
          page: 1,
          source: 'sellersprite'
        });
        if (
          (res.insertedCount || 0) === 0 &&
          (res.updatedScrapedCount || 0) === 0 &&
          (res.overwrittenManualCount || 0) === 0 &&
          (res.pendingDiffs || []).length === 0
        ) {
          emptyAsins.push(asin);
        } else {
          okCount += 1;
          insertedTotal += res.insertedCount || 0;
          if ((res.pendingDiffs || []).length > 0 && res.confirmToken) {
            pendingDiffs.push({
              asin,
              confirmToken: res.confirmToken,
              diffs: res.pendingDiffs
            });
          }
        }
      } catch (err) {
        if (
          err instanceof ExtensionBridgeError &&
          (err.code === 'LOGIN_REQUIRED' ||
            err.code === 'CAPTCHA_REQUIRED' ||
            err.code === 'RATE_LIMITED')
        ) {
          setStatusMessage({ type: 'err', text: `${asin}：${err.message}` });
          break;
        }
        failures.push({
          asin,
          message: err instanceof Error ? err.message : '获取评论失败'
        });
      }
      if (i < asins.length - 1 && !batchCancelRef.current) {
        await new Promise((r) => window.setTimeout(r, 1500));
      }
    }

    setBatchReviewState({
      running: false,
      current: asins.length,
      total: asins.length,
      currentAsin: '',
      okCount,
      insertedTotal,
      emptyAsins,
      failures,
      pendingDiffs
    });
  }

  async function handleConfirmAllBatchReviewDiffs() {
    if (!onConfirmReviewDiffs || !batchReviewState) return;
    const unconfirmed = batchReviewState.pendingDiffs.filter((d) => !d.confirmed);
    if (unconfirmed.length === 0) return;
    setConfirmingBatchDiffs(true);
    try {
      for (const item of unconfirmed) {
        await onConfirmReviewDiffs({
          marketplace,
          researchId,
          asin: item.asin,
          confirmToken: item.confirmToken,
          selectedReviewIds: item.diffs.map((d) => d.reviewId)
        });
        setBatchReviewState((prev) =>
          prev
            ? {
                ...prev,
                pendingDiffs: prev.pendingDiffs.map((d) =>
                  d.asin === item.asin ? { ...d, confirmed: true } : d
                )
              }
            : null
        );
      }
      setStatusMessage({
        type: 'ok',
        text: `已批量确认覆盖 ${unconfirmed.length} 款商品的差异评论。`
      });
    } catch (err) {
      setStatusMessage({
        type: 'err',
        text: err instanceof Error ? err.message : '批量确认差异评论失败。'
      });
    } finally {
      setConfirmingBatchDiffs(false);
    }
  }

  async function handleConfirmReviewDiffs() {
    if (!onConfirmReviewDiffs || !reviewConfirmToken || !effectiveFetchAsin) return;
    const ids = pendingReviewDiffs
      .filter((d) => selectedDiffIds[d.reviewId])
      .map((d) => d.reviewId);
    if (ids.length === 0) return;
    setStatusMessage(null);
    try {
      const res = await onConfirmReviewDiffs({
        marketplace,
        researchId,
        asin: effectiveFetchAsin,
        confirmToken: reviewConfirmToken,
        selectedReviewIds: ids
      });
      if (res.conflict && res.staleDiffs.length > 0) {
        setPendingReviewDiffs(res.staleDiffs);
        setReviewConfirmToken(res.nextConfirmToken);
        const sel: Record<string, boolean> = {};
        for (const d of res.staleDiffs) sel[d.reviewId] = true;
        setSelectedDiffIds(sel);
        setStatusMessage({
          type: 'err',
          text: '部分评论在确认前已被修改，已刷新最新差异，请重新核对。'
        });
        return;
      }
      setPendingReviewDiffs([]);
      setReviewConfirmToken('');
      setFetchResult(null);
      setStatusMessage({
        type: 'ok',
        text: `已覆盖 ${res.appliedReviewIds.length} 条差异评论。`
      });
    } catch (err) {
      setStatusMessage({
        type: 'err',
        text: err instanceof Error ? err.message : '确认覆盖评论失败。'
      });
    }
  }

  const closeForm = () => {
    setFormOpen(false);
    setEditingId(undefined);
    setTagError(null);
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    const trimmedTag = form.tag.trim();
    if (form.insightType !== 'review' && !trimmedTag) {
      setTagError('痛点/爽点必须填写标签关键词（如：边缘脱线 / 洗后掉毛）');
      document.getElementById(`${uid}-tag`)?.focus();
      return;
    }
    if (form.insightType === 'review' && !form.sampleQuote.trim()) {
      setTagError('普通评论正文不能为空');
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

  const [translateProgress, setTranslateProgress] = useState<{
    running: boolean;
    completedBatches: number;
    totalBatches: number;
    translatedTitles: number;
    translatedReviews: number;
    failedCount: number;
    stopped: boolean;
  } | null>(null);
  const translateCancelRef = useRef(false);
  const translatingNow = Boolean(isTranslatingContent) || Boolean(translateProgress?.running);

  const handleTranslateUntranslated = async () => {
    if (!onTranslateContent || translatingNow) return;
    setStatusMessage(null);
    translateCancelRef.current = false;

    const TRANSLATE_REVIEW_BATCH_SIZE = 25;
    const untranslatedReviewIds = insights
      .filter((item) => {
        const needTitle = !item.reviewTitleZh?.trim() && /[A-Za-z]/.test(item.reviewTitle ?? '');
        const needQuote = !item.sampleQuoteZh?.trim() && /[A-Za-z]/.test(item.sampleQuote ?? '');
        return needTitle || needQuote;
      })
      .map((item) => item.id);

    const batches: Array<{
      includeTitles: boolean;
      includeReviews: boolean;
      reviewIds?: string[];
    }> = [];
    if (untranslatedReviewIds.length === 0) {
      batches.push({ includeTitles: true, includeReviews: false });
    } else {
      for (let i = 0; i < untranslatedReviewIds.length; i += TRANSLATE_REVIEW_BATCH_SIZE) {
        batches.push({
          includeTitles: i === 0,
          includeReviews: true,
          reviewIds: untranslatedReviewIds.slice(i, i + TRANSLATE_REVIEW_BATCH_SIZE)
        });
      }
    }

    setTranslateProgress({
      running: true,
      completedBatches: 0,
      totalBatches: batches.length,
      translatedTitles: 0,
      translatedReviews: 0,
      failedCount: 0,
      stopped: false
    });

    let totalTitles = 0;
    let totalReviews = 0;
    let totalFailed = 0;
    let providerUsed = '';
    const warnings: string[] = [];
    let completedBatches = 0;
    let stopped = false;
    let batchErrorMessage: string | null = null;

    try {
      for (const batch of batches) {
        if (translateCancelRef.current) {
          stopped = true;
          break;
        }
        const res = await onTranslateContent({
          marketplace,
          researchId,
          includeTitles: batch.includeTitles,
          includeReviews: batch.includeReviews,
          reviewIds: batch.reviewIds
        });
        completedBatches += 1;
        totalTitles += res.translatedTitlesCount;
        totalReviews += res.translatedReviewsCount;
        totalFailed += res.failedCount;
        if (!providerUsed && res.providerUsed) {
          providerUsed = res.providerUsed;
        }
        if (res.warnings?.length) {
          warnings.push(...res.warnings);
        }
        setTranslateProgress({
          running: true,
          completedBatches,
          totalBatches: batches.length,
          translatedTitles: totalTitles,
          translatedReviews: totalReviews,
          failedCount: totalFailed,
          stopped: false
        });
      }
    } catch (err) {
      batchErrorMessage = err instanceof Error ? err.message : '批量翻译失败，请稍后重试。';
    } finally {
      setTranslateProgress({
        running: false,
        completedBatches,
        totalBatches: batches.length,
        translatedTitles: totalTitles,
        translatedReviews: totalReviews,
        failedCount: totalFailed,
        stopped
      });
    }

    const providerLabel = providerUsed ? `（通道：${providerUsed}）` : '';
    const parts: string[] = [];
    if (totalTitles > 0) parts.push(`${totalTitles} 条商品标题`);
    if (totalReviews > 0) parts.push(`${totalReviews} 条评论`);

    if (batchErrorMessage) {
      const donePrefix =
        parts.length > 0
          ? `已完成 ${completedBatches}/${batches.length} 批（已翻译 ${parts.join('、')}），后续批次中断：`
          : '';
      setStatusMessage({
        type: 'err',
        text: `${donePrefix}${batchErrorMessage}`
      });
      return;
    }

    if (stopped) {
      setStatusMessage({
        type: 'ok',
        text:
          parts.length > 0
            ? `已停止翻译（已完成 ${completedBatches}/${batches.length} 批，已保存 ${parts.join('、')}${providerLabel}，可再次点击「一键翻译」继续补翻剩余条目）。`
            : '已停止翻译。'
      });
      return;
    }

    if (totalTitles === 0 && totalReviews === 0) {
      if (totalFailed > 0) {
        setStatusMessage({
          type: 'err',
          text: `翻译未成功（失败 ${totalFailed} 项）${warnings[0] ? `：${warnings[0]}` : '，请稍后重试。'}`
        });
      } else {
        setStatusMessage({
          type: 'ok',
          text: '当前调研下的英文标题与评论均已翻译，无需重复补翻。'
        });
      }
      return;
    }

    const failSuffix = totalFailed > 0 ? `，另有 ${totalFailed} 项翻译失败` : '';
    setStatusMessage({
      type: 'ok',
      text: `已翻译 ${parts.join('、')}${providerLabel}${failSuffix}。`
    });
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
            <button
              type='button'
              onClick={() => setFilter('review')}
              className={cn(
                'rounded-md px-2.5 py-1 font-medium transition-colors',
                filter === 'review'
                  ? 'bg-background text-blue-600 shadow-2xs dark:text-blue-400'
                  : 'text-muted-foreground hover:text-foreground'
              )}
            >
              普通评论 ({counts.review})
            </button>
          </div>

          {onAnalyzeReviews && onApplyReviewAnalysisInsights ? (
            <button
              type='button'
              onClick={() => setAnalysisDrawerOpen(true)}
              className='inline-flex items-center gap-1 rounded-md border border-indigo-500/40 bg-indigo-500/10 px-2.5 py-1.5 text-xs font-medium text-indigo-700 hover:bg-indigo-500/20 dark:text-indigo-300'
            >
              <Icons.sparkles className='size-3.5' />
              AI 分析评论
            </button>
          ) : null}

          {onTranslateContent ? (
            <button
              type='button'
              disabled={translatingNow}
              onClick={() => void handleTranslateUntranslated()}
              className='inline-flex items-center gap-1 rounded-md border border-border bg-background px-2.5 py-1.5 text-xs font-medium text-foreground hover:bg-muted disabled:opacity-50'
            >
              {translatingNow ? (
                <Icons.spinner className='size-3.5 animate-spin' />
              ) : (
                <Icons.sparkles className='size-3.5 text-amber-500' />
              )}
              {translateProgress?.running
                ? `翻译中 ${translateProgress.completedBatches}/${translateProgress.totalBatches}…`
                : translatingNow
                  ? '翻译中…'
                  : '一键翻译'}
            </button>
          ) : null}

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

      {translateProgress?.running ? (
        <div
          role='status'
          aria-live='polite'
          className='space-y-1.5 rounded-lg border border-amber-500/30 bg-amber-500/[0.05] px-3 py-2 text-xs'
        >
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <span className='font-medium text-foreground'>
              正在分批翻译（第{' '}
              {Math.min(translateProgress.completedBatches + 1, translateProgress.totalBatches)}/
              {translateProgress.totalBatches} 批 · 已翻 {translateProgress.translatedReviews}{' '}
              条评论
              {translateProgress.translatedTitles > 0
                ? `、${translateProgress.translatedTitles} 条标题`
                : ''}
              ）
            </span>
            <button
              type='button'
              onClick={() => {
                translateCancelRef.current = true;
              }}
              className='rounded border border-destructive/40 px-2 py-0.5 text-[11px] font-medium text-destructive hover:bg-destructive/10'
            >
              停止
            </button>
          </div>
          <progress
            value={translateProgress.completedBatches}
            max={translateProgress.totalBatches}
            aria-label='评论翻译进度'
            className='w-full accent-primary'
          />
        </div>
      ) : null}

      {/* Original review collection sources and filters */}
      <div
        className='space-y-2.5 rounded-xl border border-border/60 bg-muted/20 p-3 text-xs'
        aria-busy={fetchingReviews}
      >
        {fetchingReviews ? <progress aria-label='原始评论采集进度' className='h-1 w-full' /> : null}
        {batchReviewState ? (
          <div className='space-y-2 rounded-lg border border-primary/25 bg-primary/[0.03] p-2.5 text-xs'>
            <div className='flex flex-wrap items-center justify-between gap-2'>
              <div>
                <span className='font-medium'>
                  {batchReviewState.running
                    ? `批量获取评论中 ${batchReviewState.current}/${batchReviewState.total}（${batchReviewState.currentAsin}）`
                    : `批量评论采集完成（有评论 ${batchReviewState.okCount} 款 · 新增 ${batchReviewState.insertedTotal} 条 · 无评论 ${batchReviewState.emptyAsins.length} 款 · 失败 ${batchReviewState.failures.length} 款）`}
                </span>
              </div>
              <div className='flex items-center gap-1.5'>
                {batchReviewState.running ? (
                  <button
                    type='button'
                    onClick={() => {
                      batchCancelRef.current = true;
                    }}
                    className='rounded border px-2 py-0.5 text-destructive hover:bg-destructive/10'
                  >
                    停止
                  </button>
                ) : (
                  <button
                    type='button'
                    onClick={() => setBatchReviewState(null)}
                    className='rounded border bg-background px-2 py-0.5 hover:bg-muted'
                  >
                    收起
                  </button>
                )}
              </div>
            </div>
            {batchReviewState.emptyAsins.length > 0 ? (
              <div className='rounded border border-amber-500/35 bg-amber-500/10 px-2.5 py-1.5 text-[11px] text-amber-950 dark:text-amber-200'>
                以下 {batchReviewState.emptyAsins.length} 个单子体暂无可采集评论：
                <span className='ml-1 font-mono'>{batchReviewState.emptyAsins.join('、')}</span>
              </div>
            ) : null}
            {batchReviewState.pendingDiffs.some((d) => !d.confirmed) ? (
              <div className='flex flex-wrap items-center justify-between gap-2 rounded border bg-card px-2.5 py-1.5'>
                <span>
                  有 {batchReviewState.pendingDiffs.filter((d) => !d.confirmed).length}{' '}
                  款商品存在评论差异待确认
                </span>
                <button
                  type='button'
                  disabled={confirmingBatchDiffs}
                  onClick={() => void handleConfirmAllBatchReviewDiffs()}
                  className='rounded bg-primary px-2.5 py-0.5 font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50'
                >
                  {confirmingBatchDiffs ? '应用中…' : '一键覆盖全部差异'}
                </button>
              </div>
            ) : null}
            {batchReviewState.failures.length > 0 ? (
              <div className='rounded border border-destructive/30 bg-destructive/5 px-2.5 py-1.5 text-[11px] text-destructive'>
                失败（{batchReviewState.failures.length}）：
                {batchReviewState.failures.map((f) => `${f.asin}(${f.message})`).join('；')}
              </div>
            ) : null}
          </div>
        ) : null}
        <div className='flex flex-wrap items-center justify-between gap-2'>
          {onFetchReviews ? (
            <div className='flex flex-wrap items-center gap-2'>
              <select
                aria-label='选择要采集评论的商品 ASIN'
                value={effectiveFetchAsin}
                onChange={(e) => setFetchAsin(e.target.value)}
                className='h-7 rounded-md border bg-background px-2 text-xs'
              >
                {competitorOptions.map((opt) => (
                  <option key={opt.asin} value={opt.asin}>
                    {opt.label}
                  </option>
                ))}
              </select>
              <ExtensionSlot
                slot='research-reviews'
                variant='primary'
                asin={effectiveFetchAsin}
                marketplace={marketplace}
                researchId={researchId}
                page={1}
                busy={fetchingReviews && collectingSource === 'sellersprite'}
                disabled={
                  fetchingReviews || Boolean(batchReviewState?.running) || !effectiveFetchAsin
                }
                onAction={() => void handleFetchReviews(1, 'sellersprite')}
              />
              {competitorOptions.length > 1 ? (
                <ExtensionSlot
                  slot='research-reviews'
                  variant='button'
                  asin={effectiveFetchAsin}
                  marketplace={marketplace}
                  researchId={researchId}
                  page={1}
                  label={`批量获取全池评论 (${competitorOptions.length})`}
                  busy={Boolean(batchReviewState?.running)}
                  disabled={fetchingReviews || Boolean(batchReviewState?.running)}
                  onAction={() => void handleBatchFetchReviews()}
                />
              ) : null}
              {fetchResult?.hasNextPage && fetchResult.nextPage > 0 ? (
                <ExtensionSlot
                  slot='research-reviews'
                  variant='button'
                  asin={effectiveFetchAsin}
                  marketplace={marketplace}
                  researchId={researchId}
                  page={fetchResult.nextPage}
                  label={`继续获取第 ${fetchResult.nextPage} 页`}
                  busy={fetchingReviews}
                  disabled={fetchingReviews}
                  onAction={() => void handleFetchReviews(fetchResult.nextPage, 'sellersprite')}
                />
              ) : null}
            </div>
          ) : null}

          <div className='flex flex-wrap items-center gap-1.5'>
            <select
              aria-label='按商品 ASIN 筛选评论'
              value={asinFilter}
              onChange={(e) => setAsinFilter(e.target.value)}
              className='h-7 rounded-md border bg-background px-2 text-xs'
            >
              <option value=''>全部商品</option>
              {competitorOptions.map((opt) => (
                <option key={opt.asin} value={opt.asin}>
                  {opt.asin}
                </option>
              ))}
            </select>
            <select
              aria-label='按星级筛选评论'
              value={ratingFilter}
              onChange={(e) => setRatingFilter(Number(e.target.value))}
              className='h-7 rounded-md border bg-background px-2 text-xs'
            >
              <option value={0}>全部星级</option>
              {[5, 4, 3, 2, 1].map((s) => (
                <option key={s} value={s}>
                  {s}★
                </option>
              ))}
            </select>
            <input
              type='search'
              aria-label='按关键词搜索评论'
              value={keywordFilter}
              onChange={(e) => setKeywordFilter(e.target.value)}
              placeholder='搜索正文/标签/作者...'
              className='h-7 w-40 rounded-md border bg-background px-2 text-xs'
            />
          </div>
        </div>

        {sampleStats.rated > 0 || sampleStats.vpKnown > 0 ? (
          <div className='flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-muted-foreground'>
            <span>当前已采集样本星级分布（有效 {sampleStats.rated} 条）：</span>
            {[5, 4, 3, 2, 1].map((s) => (
              <span key={s} className='tabular-nums'>
                {s}★ {sampleStats.dist[s]}
              </span>
            ))}
            {sampleStats.vpKnown > 0 ? (
              <span className='tabular-nums'>
                · VP 占比 {((sampleStats.vpTrue / sampleStats.vpKnown) * 100).toFixed(0)}%（
                {sampleStats.vpTrue}/{sampleStats.vpKnown}）
              </span>
            ) : null}
          </div>
        ) : null}

        {fetchResult ? (
          <div className='space-y-2 rounded-lg border border-blue-500/30 bg-blue-500/[0.04] p-2.5 text-[11px]'>
            <div className='flex flex-wrap items-center justify-between gap-2'>
              <span>
                第 {fetchResult.page} 页获取完成
                {fetchResult.isDetailSample ? '（详情页展示样本）' : ''}：新增{' '}
                <strong>{fetchResult.insertedCount}</strong> 条，覆盖{' '}
                <strong>{fetchResult.overwrittenManualCount}</strong> 条人工记录，更新{' '}
                <strong>{fetchResult.updatedScrapedCount}</strong> 条采集记录，
                <strong>{pendingReviewDiffs.length}</strong> 条差异待确认。
              </span>
              {fetchResult.overwrittenManualReviews.length > 0 ? (
                <button
                  type='button'
                  onClick={() => setShowOverwrittenManuals((v) => !v)}
                  className='text-primary hover:underline'
                >
                  {showOverwrittenManuals ? '收起被覆盖的人工记录' : '查看被覆盖的人工记录'}
                </button>
              ) : null}
            </div>
            {fetchResult.warnings.length > 0 ? (
              <div className='text-amber-800 dark:text-amber-300'>
                提示：{fetchResult.warnings.join('；')}
              </div>
            ) : null}
            {showOverwrittenManuals && fetchResult.overwrittenManualReviews.length > 0 ? (
              <ul className='list-disc space-y-1 pl-4 text-muted-foreground'>
                {fetchResult.overwrittenManualReviews.map((om) => (
                  <li key={om.reviewId}>
                    原分类 {om.previousInsightType}
                    {om.previousTag ? `（${om.previousTag}）` : ''}：{om.sampleQuote.slice(0, 100)}
                  </li>
                ))}
              </ul>
            ) : null}
            {pendingReviewDiffs.length > 0 ? (
              <div className='space-y-2 pt-1'>
                {pendingReviewDiffs.map((d) => (
                  <label
                    key={d.reviewId}
                    htmlFor={`${uid}-review-diff-${d.reviewId}`}
                    aria-labelledby={`${uid}-review-diff-${d.reviewId}-label`}
                    className='flex items-start gap-2 rounded-md border bg-card p-2'
                  >
                    <input
                      id={`${uid}-review-diff-${d.reviewId}`}
                      type='checkbox'
                      aria-labelledby={`${uid}-review-diff-${d.reviewId}-label`}
                      checked={Boolean(selectedDiffIds[d.reviewId])}
                      onChange={(e) =>
                        setSelectedDiffIds((prev) => ({ ...prev, [d.reviewId]: e.target.checked }))
                      }
                    />
                    <div className='min-w-0 flex-1 space-y-1'>
                      <div id={`${uid}-review-diff-${d.reviewId}-label`} className='font-medium'>
                        评论 #{d.reviewId}
                        {d.externalReviewId ? ` (${d.externalReviewId})` : ''}
                      </div>
                      <div className='text-muted-foreground'>
                        当前：{d.currentRating ? `${d.currentRating}★ ` : ''}
                        {d.currentTitle ? `【${d.currentTitle}】` : ''}
                        {d.currentBody}
                      </div>
                      <div className='text-foreground'>
                        最新：{d.incomingRating ? `${d.incomingRating}★ ` : ''}
                        {d.incomingTitle ? `【${d.incomingTitle}】` : ''}
                        {d.incomingBody}
                      </div>
                    </div>
                  </label>
                ))}
                <div className='flex justify-end gap-2'>
                  <button
                    type='button'
                    onClick={() => {
                      setPendingReviewDiffs([]);
                      setReviewConfirmToken('');
                    }}
                    className='rounded border px-2 py-1 text-muted-foreground hover:bg-muted'
                  >
                    忽略差异
                  </button>
                  <button
                    type='button'
                    disabled={isConfirmingReviewDiffs}
                    onClick={() => void handleConfirmReviewDiffs()}
                    className='rounded bg-primary px-2.5 py-1 font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50'
                  >
                    {isConfirmingReviewDiffs ? '覆盖中...' : '确认覆盖选中评论'}
                  </button>
                </div>
              </div>
            ) : null}
          </div>
        ) : null}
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
            <label
              id={`${uid}-choice-1-label`}
              htmlFor={`${uid}-choice-1`}
              className='inline-flex cursor-pointer items-center gap-1.5 font-medium text-rose-700 dark:text-rose-300'
            >
              <input
                aria-labelledby={`${uid}-choice-1-label`}
                id={`${uid}-choice-1`}
                type='radio'
                name={`${uid}-type`}
                checked={form.insightType === 'pain_point'}
                onChange={() => setForm((p) => ({ ...p, insightType: 'pain_point' }))}
              />
              <span>差评痛点（产品改进切入点）</span>
            </label>
            <label
              id={`${uid}-choice-2-label`}
              htmlFor={`${uid}-choice-2`}
              className='inline-flex cursor-pointer items-center gap-1.5 font-medium text-emerald-700 dark:text-emerald-300'
            >
              <input
                aria-labelledby={`${uid}-choice-2-label`}
                id={`${uid}-choice-2`}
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
              <label
                id={`${uid}-tag-label`}
                htmlFor={`${uid}-tag`}
                className='block text-[11px] font-semibold'
              >
                标签关键词{' '}
                <span aria-hidden='true' className='text-destructive'>
                  *
                </span>
              </label>
              <input
                aria-labelledby={`${uid}-tag-label`}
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
              <label
                id={`${uid}-ratio-label`}
                htmlFor={`${uid}-ratio`}
                className='block text-[11px] font-medium'
              >
                提及占比 (%)
              </label>
              <input
                aria-labelledby={`${uid}-ratio-label`}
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
              <label
                id={`${uid}-count-label`}
                htmlFor={`${uid}-count`}
                className='block text-[11px] font-medium'
              >
                提及条数
              </label>
              <input
                aria-labelledby={`${uid}-count-label`}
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
              <label
                id={`${uid}-advice-label`}
                htmlFor={`${uid}-advice`}
                className='block text-[11px] font-medium'
              >
                对应改进 / 卖点落地建议
              </label>
              <input
                aria-labelledby={`${uid}-advice-label`}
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
              <label
                id={`${uid}-quote-label`}
                htmlFor={`${uid}-quote`}
                className='block text-[11px] font-medium'
              >
                典型买家评论原声摘录（选填）
              </label>
              <textarea
                aria-labelledby={`${uid}-quote-label`}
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
            const isDelight = item.insightType === 'delight_point';
            const isRawReview = !isPain && !isDelight;
            const barWidth = Math.min(100, Math.max(0, item.mentionRatioPct));
            return (
              <article
                key={item.id}
                id={`review-item-${item.id}`}
                className={cn(
                  'flex flex-col justify-between gap-2.5 rounded-xl border p-3.5 text-xs transition-colors',
                  highlightedReviewId === item.id &&
                    'ring-2 ring-indigo-500 ring-offset-2 ring-offset-background',
                  isPain
                    ? 'border-rose-500/25 bg-rose-500/[0.03]'
                    : isDelight
                      ? 'border-emerald-500/25 bg-emerald-500/[0.03]'
                      : 'border-border/70 bg-muted/15'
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
                      {item.competitorAsin ? (
                        <span className='rounded bg-muted px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground'>
                          {item.competitorAsin}
                        </span>
                      ) : null}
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
                      ) : item.source ? (
                        <span className='text-[10px] text-muted-foreground'>
                          {item.source === 'manual' ? '人工' : '亚马逊采集'}
                        </span>
                      ) : null}
                    </div>

                    <div className='flex shrink-0 items-center gap-2'>
                      {isRawReview ? (
                        <>
                          <button
                            type='button'
                            onClick={() => openEditForm(item, 'pain_point')}
                            className='text-[11px] text-rose-600 hover:underline dark:text-rose-400'
                          >
                            设为痛点
                          </button>
                          <button
                            type='button'
                            onClick={() => openEditForm(item, 'delight_point')}
                            className='text-[11px] text-emerald-600 hover:underline dark:text-emerald-400'
                          >
                            设为爽点
                          </button>
                        </>
                      ) : null}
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

                  {/* Tag & Ratio or Review Title */}
                  {!isRawReview ? (
                    <>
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
                      <div className='h-1.5 w-full overflow-hidden rounded-full bg-muted'>
                        <div
                          style={{ width: `${barWidth}%` }}
                          className={cn(
                            'h-full rounded-full',
                            isPain ? 'bg-rose-500' : 'bg-emerald-500'
                          )}
                        />
                      </div>
                    </>
                  ) : item.reviewTitle || item.reviewTitleZh ? (
                    <div className='space-y-0.5'>
                      {item.reviewTitleZh ? (
                        <h4 className='text-sm font-semibold leading-snug'>{item.reviewTitleZh}</h4>
                      ) : null}
                      {item.reviewTitle ? (
                        <p
                          lang='en'
                          className={cn(
                            'leading-snug',
                            item.reviewTitleZh
                              ? 'text-xs text-muted-foreground'
                              : 'text-sm font-semibold text-foreground'
                          )}
                        >
                          {item.reviewTitle}
                        </p>
                      ) : null}
                    </div>
                  ) : null}

                  {/* Review meta (author / date / link) */}
                  {item.authorName || item.reviewDate || item.reviewUrl ? (
                    <div className='flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[10px] text-muted-foreground'>
                      {item.authorName ? <span>{item.authorName}</span> : null}
                      {item.reviewDate ? <span>{item.reviewDate}</span> : null}
                      {item.helpfulVotes !== undefined && item.helpfulVotes > 0 ? (
                        <span>{item.helpfulVotes} 人觉得有用</span>
                      ) : null}
                      {item.reviewUrl ? (
                        <a
                          href={item.reviewUrl}
                          target='_blank'
                          rel='noreferrer'
                          className='text-primary hover:underline'
                        >
                          查看原文
                        </a>
                      ) : null}
                    </div>
                  ) : null}

                  {/* Sample quote (bilingual display: Chinese translation above English original) */}
                  {item.sampleQuote || item.sampleQuoteZh ? (
                    <blockquote className='space-y-1.5 rounded-lg border-l-2 border-muted-foreground/40 bg-background/70 px-2.5 py-1.5 text-[11px]'>
                      {item.sampleQuoteZh ? (
                        <p className='leading-relaxed text-foreground'>{item.sampleQuoteZh}</p>
                      ) : null}
                      {item.sampleQuote ? (
                        <p
                          lang='en'
                          className={cn(
                            'italic leading-relaxed text-muted-foreground',
                            item.sampleQuoteZh ? 'border-t border-border/50 pt-1 text-[10.5px]' : ''
                          )}
                        >
                          “{item.sampleQuote}”
                        </p>
                      ) : null}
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

      {onAnalyzeReviews && onApplyReviewAnalysisInsights ? (
        <ResearchReviewAnalysisDrawer
          open={analysisDrawerOpen}
          onClose={() => setAnalysisDrawerOpen(false)}
          marketplace={marketplace}
          researchId={researchId}
          recordVersion={recordVersion}
          insights={insights}
          productOptions={competitorOptions}
          initialAsin={asinFilter || undefined}
          initialRating={ratingFilter >= 1 && ratingFilter <= 5 ? ratingFilter : undefined}
          onAnalyze={onAnalyzeReviews}
          onApplyInsights={onApplyReviewAnalysisInsights}
          isAnalyzing={isAnalyzingReviews}
          isApplying={isApplyingReviewAnalysis}
          onLocateReview={(reviewId) => {
            setFilter('all');
            setRatingFilter(0);
            setKeywordFilter('');
            setHighlightedReviewId(reviewId);
            window.setTimeout(() => {
              const el = document.getElementById(`review-item-${reviewId}`);
              el?.scrollIntoView({ behavior: 'smooth', block: 'center' });
            }, 60);
            window.setTimeout(() => {
              setHighlightedReviewId((prev) => (prev === reviewId ? null : prev));
            }, 3500);
          }}
          onConflict={onConflict}
        />
      ) : null}
    </section>
  );
}
