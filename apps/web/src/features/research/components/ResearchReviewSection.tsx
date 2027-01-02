'use client';

import {
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type FormEvent,
  type KeyboardEvent
} from 'react';
import ExtensionSlot from '@/components/ExtensionSlot';
import { Icons } from '@/components/icons';
import { Button } from '@/components/ui/button';
import { Progress } from '@/components/ui/progress';
import { TaskProgressBanner } from '@/components/ui/task-progress-banner';
import { ExtensionBridgeError } from '@/lib/extension-bridge';
import { cn } from '@/lib/utils';
import {
  computeStarStats,
  reviewCounts,
  buildConsolidatedInsights,
  buildProductSummaries,
  type ProductReviewSummary,
  type ReviewProductOption
} from '../review-comparison';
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
import { listResearchReviews } from '../service';
import type { ReviewBucket } from '../types';
import dynamic from 'next/dynamic';
import {
  ConsolidatedInsightsPanel,
  ProductFeatureMatrix,
  ReviewQuotesPanel,
  SideBySideComparePanel,
  SingleProductDetailPanel
} from './ResearchReviewComparisonPanels';

const ResearchReviewAnalysisDrawer = dynamic(() =>
  import('./ResearchReviewAnalysisDrawer').then((m) => m.ResearchReviewAnalysisDrawer)
);

type ReviewWorkspaceTab = 'consolidated' | 'single' | 'compare' | 'quotes';

const WORKSPACE_TABS: Array<{ id: ReviewWorkspaceTab; label: string }> = [
  { id: 'consolidated', label: '综合洞察' },
  { id: 'single', label: '单品详情' },
  { id: 'compare', label: '并排对比' },
  { id: 'quotes', label: '评论引文' }
];

interface Props {
  labelGroupId?: string;
  marketplace: string;
  researchId: string;
  recordVersion: string;
  insights: ReviewInsight[];
  buckets: ReviewBucket[];
  enabled: boolean;
  onBatchComplete: (titles?: boolean) => Promise<unknown>;
  competitorOptions: ReviewProductOption[];
  activeAsin?: string;
  onSelectSubject?: (asin: string) => void;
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
  compareAsins?: string[];
  onToggleCompareAsin?: (asin: string) => void;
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
  labelGroupId,
  marketplace,
  researchId,
  recordVersion,
  insights,
  buckets,
  enabled,
  onBatchComplete,
  competitorOptions,
  activeAsin,
  onSelectSubject,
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
  compareAsins: controlledCompareAsins,
  onToggleCompareAsin,
  onConflict
}: Props) {
  const uid = useId();
  const headingId = `${uid}-heading`;
  const formHeadingId = `${uid}-form-heading`;

  const [activeTab, setActiveTab] = useState<ReviewWorkspaceTab>('single');
  const [focusedAsin, setFocusedAsin] = useState(
    () => activeAsin || competitorOptions[0]?.asin || ''
  );
  const [internalCompareAsins, setInternalCompareAsins] = useState<string[]>([]);
  const compareAsins = controlledCompareAsins ?? internalCompareAsins;
  const [expandedQuoteIds, setExpandedQuoteIds] = useState<Record<string, boolean>>({});
  const [analysisTargetAsin, setAnalysisTargetAsin] = useState<string | undefined>(undefined);
  const tabButtonRefs = useRef<Partial<Record<ReviewWorkspaceTab, HTMLButtonElement | null>>>({});
  const workspaceRef = useRef<HTMLDivElement>(null);

  const [filter, setFilter] = useState<'all' | ReviewInsightType>('all');
  const [asinFilter, setAsinFilter] = useState(labelGroupId ? '' : activeAsin || '');
  const [ratingFilter, setRatingFilter] = useState<number>(0);
  const [keywordFilter, setKeywordFilter] = useState('');
  const [fetchAsin, setFetchAsin] = useState(() => activeAsin || competitorOptions[0]?.asin || '');
  useEffect(() => {
    if (activeAsin) {
      setFetchAsin(activeAsin);
      setFocusedAsin(activeAsin);
    }
    setAsinFilter(labelGroupId ? '' : activeAsin || '');
  }, [activeAsin, labelGroupId]);
  const [reviewSource, setReviewSource] = useState<'amazon' | 'sellersprite'>('sellersprite');
  const [collectingSource, setCollectingSource] = useState<'amazon' | 'sellersprite' | null>(null);
  const [fetchingAsin, setFetchingAsin] = useState<string | null>(null);
  const [fetchingPage, setFetchingPage] = useState<number>(1);
  const fetchingReviews = isFetchingReviews || collectingSource !== null;
  const [fetchResult, setFetchResult] = useState<FetchResearchReviewsFromAmazonResult | null>(null);
  const [pendingReviewDiffs, setPendingReviewDiffs] = useState<ResearchAmazonReviewDiff[]>([]);
  const [reviewConfirmToken, setReviewConfirmToken] = useState('');
  const [confirmAsin, setConfirmAsin] = useState('');
  const [selectedDiffIds, setSelectedDiffIds] = useState<Record<string, boolean>>({});
  const [showOverwrittenManuals, setShowOverwrittenManuals] = useState(false);
  const [batchReviewState, setBatchReviewState] = useState<{
    scope: 'selected' | 'all';
    running: boolean;
    stopped?: boolean;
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
  const [analysisDrawerMounted, setAnalysisDrawerMounted] = useState(false);
  if (analysisDrawerOpen && !analysisDrawerMounted) {
    setAnalysisDrawerMounted(true);
  }
  const [highlightedReviewId, setHighlightedReviewId] = useState<string | null>(null);
  const [editingId, setEditingId] = useState<string | undefined>(undefined);
  const [form, setForm] = useState<ReviewInsightInput>(EMPTY_FORM);
  const [tagError, setTagError] = useState<string | null>(null);
  const [statusMessage, setStatusMessage] = useState<{ type: 'ok' | 'err'; text: string } | null>(
    null
  );

  const optionAsinSet = useMemo(
    () => new Set(competitorOptions.map((o) => o.asin.toUpperCase())),
    [competitorOptions]
  );
  const effectiveFetchAsin =
    fetchAsin && optionAsinSet.has(fetchAsin.toUpperCase())
      ? fetchAsin
      : competitorOptions[0]?.asin || '';
  const effectiveAsinFilter =
    asinFilter && optionAsinSet.has(asinFilter.toUpperCase()) ? asinFilter : '';
  const hasUnsavedDraft =
    formOpen &&
    (form.tag.trim() !== '' || form.sampleQuote.trim() !== '' || form.actionAdvice.trim() !== '');

  const productSummaries = useMemo(
    () => buildProductSummaries(competitorOptions, insights, buckets),
    [competitorOptions, insights, buckets]
  );

  const summaryMap = useMemo(() => {
    const map = new Map<string, ProductReviewSummary>();
    for (const s of productSummaries) {
      map.set(s.asin.trim().toUpperCase(), s);
    }
    return map;
  }, [productSummaries]);

  const consolidatedModel = useMemo(
    () => buildConsolidatedInsights(productSummaries, insights),
    [productSummaries, insights]
  );

  // Ensure focusedAsin stays valid when competitorOptions change
  const effectiveFocusedAsin = useMemo(() => {
    if (focusedAsin && summaryMap.has(focusedAsin.toUpperCase())) {
      return focusedAsin;
    }
    return productSummaries[0]?.asin || '';
  }, [focusedAsin, summaryMap, productSummaries]);

  const focusedSummary = useMemo(
    () => summaryMap.get(effectiveFocusedAsin.toUpperCase()),
    [summaryMap, effectiveFocusedAsin]
  );

  // Initialize compareAsins (uncontrolled fallback only) when options load
  useEffect(() => {
    if (controlledCompareAsins !== undefined) return;
    const validSet = new Set(productSummaries.map((s) => s.asin));
    setInternalCompareAsins((prev) => {
      const kept = prev.filter((a) => validSet.has(a));
      if (kept.length >= 2) return kept;
      if (productSummaries.length === 0) return [];
      const withInsights = productSummaries.filter((s) => s.hasInsights).map((s) => s.asin);
      const fallback = productSummaries.map((s) => s.asin);
      const merged = Array.from(new Set([...kept, ...withInsights, ...fallback]));
      return merged.slice(0, Math.min(3, merged.length));
    });
  }, [controlledCompareAsins, productSummaries]);

  const counts = useMemo(() => reviewCounts(buckets), [buckets]);
  const sampleStats = useMemo(() => computeStarStats(buckets), [buckets]);

  const scrollToWorkspace = () => {
    const prefersReduced =
      typeof window !== 'undefined' &&
      window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    window.requestAnimationFrame(() => {
      workspaceRef.current?.scrollIntoView({
        behavior: prefersReduced ? 'auto' : 'smooth',
        block: 'start'
      });
    });
  };

  const handleSelectProductCard = (asin: string) => {
    setFocusedAsin(asin);
    onSelectSubject?.(asin);
    setActiveTab('single');
    scrollToWorkspace();
  };

  const handleOpenCompareTab = () => {
    setActiveTab('compare');
    scrollToWorkspace();
  };

  const handleToggleCompare = (asin: string) => {
    if (onToggleCompareAsin) {
      onToggleCompareAsin(asin);
      return;
    }
    setInternalCompareAsins((prev) =>
      prev.includes(asin) ? prev.filter((a) => a !== asin) : [...prev, asin]
    );
  };

  const handleOpenAnalyzeForAsin = (asin?: string) => {
    setAnalysisTargetAsin(asin);
    setAnalysisDrawerOpen(true);
  };

  const highlightTimerRef = useRef<number | null>(null);
  useEffect(() => {
    return () => {
      if (highlightTimerRef.current !== null) {
        window.clearTimeout(highlightTimerRef.current);
      }
    };
  }, []);

  const [jumpSequence, setJumpSequence] = useState(0);
  const jumpToQuoteItem = (reviewId: string) => {
    setJumpSequence((n) => n + 1);
    setActiveTab('quotes');
    setFilter('all');
    setAsinFilter('');
    setRatingFilter(0);
    setKeywordFilter('');
    setExpandedQuoteIds((prev) => ({ ...prev, [reviewId]: true }));
    setHighlightedReviewId(reviewId);
    if (highlightTimerRef.current !== null) {
      window.clearTimeout(highlightTimerRef.current);
    }
    highlightTimerRef.current = window.setTimeout(() => {
      highlightTimerRef.current = null;
      setHighlightedReviewId((prev) => (prev === reviewId ? null : prev));
    }, 3500);
  };

  const handleToggleQuoteExpand = useCallback((id: string, open: boolean) => {
    setExpandedQuoteIds((prev) => (prev[id] === open ? prev : { ...prev, [id]: open }));
  }, []);

  const handleToggleQuoteExpandAll = useCallback((expand: boolean, ids: string[]) => {
    setExpandedQuoteIds((prev) => {
      const next = { ...prev };
      for (const id of ids) next[id] = expand;
      return next;
    });
  }, []);

  const handleTabKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const idx = WORKSPACE_TABS.findIndex((t) => t.id === activeTab);
    if (idx < 0) return;
    let nextIdx: number | null = null;
    if (e.key === 'ArrowRight') nextIdx = (idx + 1) % WORKSPACE_TABS.length;
    else if (e.key === 'ArrowLeft')
      nextIdx = (idx - 1 + WORKSPACE_TABS.length) % WORKSPACE_TABS.length;
    else if (e.key === 'Home') nextIdx = 0;
    else if (e.key === 'End') nextIdx = WORKSPACE_TABS.length - 1;
    if (nextIdx !== null) {
      e.preventDefault();
      const nextTab = WORKSPACE_TABS[nextIdx].id;
      setActiveTab(nextTab);
      tabButtonRefs.current[nextTab]?.focus();
    }
  };

  const confirmDiscardDraft = () => {
    if (!hasUnsavedDraft) return true;
    return window.confirm('当前编辑表单有未保存内容，确定切换并放弃当前草稿吗？');
  };

  const openCreateForm = (presetAsin?: string, presetType?: ReviewInsightType) => {
    if (!confirmDiscardDraft()) return;
    setEditingId(undefined);
    setForm({
      ...EMPTY_FORM,
      competitorAsin: presetAsin ?? activeAsin ?? '',
      insightType: presetType || (filter === 'delight_point' ? 'delight_point' : 'pain_point')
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

  async function handleFetchReviews(page: number, source = reviewSource, targetAsin?: string) {
    const asinToFetch = targetAsin || effectiveFetchAsin;
    if (!onFetchReviews || !asinToFetch || fetchingReviews || batchReviewState?.running) return;
    if (!confirmDiscardDraft()) return;
    if (targetAsin) {
      setFetchAsin(targetAsin);
    }
    setStatusMessage(null);
    setBatchReviewState(null);
    setReviewSource(source);
    setCollectingSource(source);
    setFetchingAsin(asinToFetch);
    setFetchingPage(page);
    setFetchResult(null);
    setPendingReviewDiffs([]);
    setReviewConfirmToken('');
    try {
      const res = await onFetchReviews({
        marketplace,
        researchId,
        asin: asinToFetch,
        page,
        source
      });
      setFetchResult(res);
      setPendingReviewDiffs(res.pendingDiffs || []);
      setReviewConfirmToken(res.confirmToken || '');
      setConfirmAsin(asinToFetch);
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
          text: `单子体「${asinToFetch}」在卖家精灵暂无可采集评论（或均已同步）。`
        });
      }
    } catch (err) {
      // 带 actionUrl 的插件登录/验证异常已由抽屉顶部横幅承接（含“前往登录 / 验证”按钮），避免重复展示
      if (!(err instanceof ExtensionBridgeError && err.actionUrl)) {
        setStatusMessage({
          type: 'err',
          text: err instanceof Error ? err.message : '获取评论失败。'
        });
      }
    } finally {
      void onBatchComplete();
      setCollectingSource(null);
      setFetchingAsin(null);
    }
  }

  async function handleBatchFetchReviews(
    scope: 'selected' | 'all' = 'all',
    targetAsins?: string[]
  ) {
    if (!onFetchReviews || fetchingReviews || batchReviewState?.running) return;
    const rawList = targetAsins ?? competitorOptions.map((o) => o.asin);
    const asins = Array.from(new Set(rawList.filter(Boolean)));
    if (asins.length === 0) return;
    if (!confirmDiscardDraft()) return;
    batchCancelRef.current = false;
    setStatusMessage(null);
    setFetchResult(null);
    setPendingReviewDiffs([]);
    setReviewConfirmToken('');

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
    let processedCount = 0;
    let stopped = false;

    setBatchReviewState({
      scope,
      running: true,
      stopped: false,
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
      if (batchCancelRef.current) {
        stopped = true;
        break;
      }
      const asin = asins[i];
      setBatchReviewState({
        scope,
        running: true,
        stopped: false,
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
        processedCount = i + 1;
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
          if (!err.actionUrl) {
            setStatusMessage({ type: 'err', text: `${asin}：${err.message}` });
          }
          stopped = true;
          break;
        }
        processedCount = i + 1;
        failures.push({
          asin,
          message: err instanceof Error ? err.message : '获取评论失败'
        });
      }
      if (i < asins.length - 1 && !batchCancelRef.current) {
        await new Promise((r) => window.setTimeout(r, 1500));
      }
    }

    void onBatchComplete();
    if (batchCancelRef.current && processedCount < asins.length) {
      stopped = true;
    }

    setBatchReviewState({
      scope,
      running: false,
      stopped,
      current: stopped ? processedCount : asins.length,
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
      void onBatchComplete();
      setConfirmingBatchDiffs(false);
    }
  }

  async function handleConfirmReviewDiffs() {
    if (!onConfirmReviewDiffs || !reviewConfirmToken || !confirmAsin) return;
    const ids = pendingReviewDiffs
      .filter((d) => selectedDiffIds[d.reviewId])
      .map((d) => d.reviewId);
    if (ids.length === 0) return;
    setStatusMessage(null);
    try {
      const res = await onConfirmReviewDiffs({
        marketplace,
        researchId,
        asin: confirmAsin,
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
    } finally {
      void onBatchComplete();
    }
  }

  const closeForm = () => {
    setFormOpen(false);
    setEditingId(undefined);
    setTagError(null);
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (labelGroupId && !optionAsinSet.has((form.competitorAsin || '').toUpperCase())) {
      setTagError('请选择当前分组内的来源商品。');
      return;
    }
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

  const openEditFormRef = useRef(openEditForm);
  const handleDeleteRef = useRef(handleDelete);
  useEffect(() => {
    openEditFormRef.current = openEditForm;
    handleDeleteRef.current = handleDelete;
  });

  const stableQuoteEdit = useCallback((item: ReviewInsight, overrideType?: ReviewInsightType) => {
    openEditFormRef.current(item, overrideType);
  }, []);

  const stableQuoteDelete = useCallback((item: ReviewInsight) => {
    void handleDeleteRef.current(item);
  }, []);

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

  useEffect(() => {
    return () => {
      batchCancelRef.current = true;
      translateCancelRef.current = true;
    };
  }, []);
  const [loadingQueue, setLoadingQueue] = useState(false);
  const translatingNow =
    loadingQueue || Boolean(isTranslatingContent) || Boolean(translateProgress?.running);

  const handleTranslateUntranslated = async () => {
    if (!onTranslateContent || translatingNow) return;
    setStatusMessage(null);
    translateCancelRef.current = false;

    const TRANSLATE_REVIEW_BATCH_SIZE = 25;
    let untranslatedReviewIds: string[];
    setLoadingQueue(true);
    try {
      const queue = await listResearchReviews({
        marketplace,
        researchId,
        labelGroupId,
        translationQueue: true
      });
      untranslatedReviewIds = queue.pendingIds;
      if (translateCancelRef.current) return;
    } catch (err) {
      setStatusMessage({
        type: 'err',
        text: err instanceof Error ? err.message : '待翻译评论加载失败'
      });
      return;
    } finally {
      setLoadingQueue(false);
    }

    const batches: Array<{
      includeTitles: boolean;
      includeReviews: boolean;
      reviewIds?: string[];
    }> = [];
    if (untranslatedReviewIds.length === 0) {
      if (labelGroupId) {
        setStatusMessage({ type: 'ok', text: '本组没有待翻译的评论。' });
        return;
      }
      batches.push({ includeTitles: true, includeReviews: false });
    } else {
      for (let i = 0; i < untranslatedReviewIds.length; i += TRANSLATE_REVIEW_BATCH_SIZE) {
        batches.push({
          includeTitles: !labelGroupId && i === 0,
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
      void onBatchComplete(true);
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
          {onAnalyzeReviews && onApplyReviewAnalysisInsights ? (
            <button
              type='button'
              onClick={() => handleOpenAnalyzeForAsin(effectiveFocusedAsin || undefined)}
              className='inline-flex items-center gap-1 rounded-md border border-indigo-500/40 bg-indigo-500/10 px-2.5 py-1.5 text-xs font-medium text-indigo-700 hover:bg-indigo-500/20 dark:text-indigo-300'
            >
              <Icons.sparkles className='size-3.5' />
              AI 分析评论
            </button>
          ) : null}

          {onTranslateContent ? (
            <Button
              type='button'
              variant='outline'
              size='sm'
              disabled={translatingNow}
              onClick={() => void handleTranslateUntranslated()}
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
            </Button>
          ) : null}

          <Button
            type='button'
            size='sm'
            aria-expanded={formOpen}
            aria-controls={`${uid}-form`}
            onClick={() => (formOpen && !editingId ? closeForm() : openCreateForm())}
          >
            <Icons.ecomPlus className='size-3.5' />
            录入洞察
          </Button>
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
          <Progress
            value={translateProgress.completedBatches}
            max={translateProgress.totalBatches}
            aria-label='评论翻译进度'
            className='w-full'
          />
        </div>
      ) : null}

      {/* Original review collection sources and filters */}
      <div className='space-y-2.5 rounded-xl border border-border/60 bg-muted/20 p-3 text-xs'>
        {batchReviewState ? (
          <TaskProgressBanner
            status={
              batchReviewState.running ? 'running' : batchReviewState.stopped ? 'stopped' : 'done'
            }
            ariaLabel='批量评论采集进度'
            value={
              batchReviewState.running || batchReviewState.stopped
                ? batchReviewState.current
                : batchReviewState.total
            }
            max={Math.max(1, batchReviewState.total)}
            title={
              batchReviewState.running
                ? `${batchReviewState.scope === 'selected' ? '获取选定商品评论中' : '获取全量评论中'} ${batchReviewState.current}/${batchReviewState.total}`
                : batchReviewState.stopped
                  ? `${batchReviewState.scope === 'selected' ? '选定商品评论采集已停止' : '全量评论采集已停止'}（已完成 ${batchReviewState.current}/${batchReviewState.total}）`
                  : `${batchReviewState.scope === 'selected' ? '选定商品评论采集完成' : '全量评论采集完成'}`
            }
            meta={
              batchReviewState.running
                ? `· ${batchReviewState.currentAsin}`
                : `· 有评论 ${batchReviewState.okCount} 款 · 新增 ${batchReviewState.insertedTotal} 条 · 无评论 ${batchReviewState.emptyAsins.length} 款 · 失败 ${batchReviewState.failures.length} 款`
            }
            actions={
              batchReviewState.running ? (
                <Button
                  type='button'
                  variant='destructive'
                  size='xs'
                  onClick={() => {
                    batchCancelRef.current = true;
                  }}
                >
                  停止
                </Button>
              ) : (
                <Button
                  type='button'
                  variant='outline'
                  size='xs'
                  onClick={() => setBatchReviewState(null)}
                >
                  收起
                </Button>
              )
            }
          >
            {batchReviewState.emptyAsins.length > 0 ? (
              <div className='rounded-md border border-amber-500/35 bg-amber-500/10 px-2.5 py-1.5 text-xs text-amber-950 dark:text-amber-200'>
                以下 {batchReviewState.emptyAsins.length} 个单子体暂无可采集评论：
                <span className='ml-1 font-mono'>{batchReviewState.emptyAsins.join('、')}</span>
              </div>
            ) : null}
            {batchReviewState.pendingDiffs.some((d) => !d.confirmed) ? (
              <div className='flex flex-wrap items-center justify-between gap-2 rounded-md border bg-card px-2.5 py-1.5'>
                <span>
                  有 {batchReviewState.pendingDiffs.filter((d) => !d.confirmed).length}{' '}
                  款商品存在评论差异待确认
                </span>
                <Button
                  type='button'
                  size='xs'
                  disabled={confirmingBatchDiffs}
                  onClick={() => void handleConfirmAllBatchReviewDiffs()}
                >
                  {confirmingBatchDiffs ? '应用中…' : '一键覆盖全部差异'}
                </Button>
              </div>
            ) : null}
            {batchReviewState.failures.length > 0 ? (
              <div className='rounded-md border border-destructive/30 bg-destructive/5 px-2.5 py-1.5 text-xs text-destructive'>
                失败（{batchReviewState.failures.length}）：
                {batchReviewState.failures.map((f) => `${f.asin}(${f.message})`).join('；')}
              </div>
            ) : null}
          </TaskProgressBanner>
        ) : fetchingReviews ? (
          <TaskProgressBanner
            status='running'
            ariaLabel='原始评论采集进度'
            title={
              fetchingAsin
                ? `正在获取 ${fetchingAsin} 第 ${fetchingPage} 页评论…`
                : '正在获取原始评论…'
            }
            meta='· 完成后将自动更新评论样本'
          />
        ) : null}
        <div className='flex flex-wrap items-center justify-between gap-2'>
          {onFetchReviews ? (
            <div className='flex flex-wrap items-center gap-2'>
              <ExtensionSlot
                slot='research-reviews'
                variant='primary'
                asin={compareAsins[0] || effectiveFetchAsin}
                marketplace={marketplace}
                researchId={researchId}
                page={1}
                label={`获取选定商品评论 (${compareAsins.length})`}
                busy={Boolean(batchReviewState?.running && batchReviewState.scope === 'selected')}
                disabled={
                  fetchingReviews || Boolean(batchReviewState?.running) || compareAsins.length === 0
                }
                onAction={() => void handleBatchFetchReviews('selected', compareAsins)}
              />
              <ExtensionSlot
                slot='research-reviews'
                variant='button'
                asin={effectiveFetchAsin}
                marketplace={marketplace}
                researchId={researchId}
                page={1}
                label={`${labelGroupId ? '获取组内评论' : '获取全量评论'} (${competitorOptions.length})`}
                busy={Boolean(batchReviewState?.running && batchReviewState.scope === 'all')}
                disabled={
                  fetchingReviews ||
                  Boolean(batchReviewState?.running) ||
                  competitorOptions.length === 0
                }
                onAction={() => void handleBatchFetchReviews('all')}
              />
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

          {sampleStats.rated > 0 || sampleStats.vpKnown > 0 ? (
            <div className='flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] text-muted-foreground'>
              <span>
                {labelGroupId ? '组内' : '全池'}样本星级（有效 {sampleStats.rated} 条）：
              </span>
              {[5, 4, 3, 2, 1].map((s) => (
                <span key={s} className='tabular-nums'>
                  {s}★ {sampleStats.dist[s]}
                </span>
              ))}
              {sampleStats.vpKnown > 0 ? (
                <span className='tabular-nums'>
                  · VP {((sampleStats.vpTrue / sampleStats.vpKnown) * 100).toFixed(0)}%（
                  {sampleStats.vpTrue}/{sampleStats.vpKnown}）
                </span>
              ) : null}
            </div>
          ) : null}
        </div>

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
                <Button
                  type='button'
                  variant='link'
                  size='xs'
                  onClick={() => setShowOverwrittenManuals((v) => !v)}
                  className='h-auto px-0 text-[11px]'
                >
                  {showOverwrittenManuals ? '收起被覆盖的人工记录' : '查看被覆盖的人工记录'}
                </Button>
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
                  <Button
                    type='button'
                    variant='outline'
                    size='xs'
                    onClick={() => {
                      setPendingReviewDiffs([]);
                      setReviewConfirmToken('');
                    }}
                    className='text-muted-foreground'
                  >
                    忽略差异
                  </Button>
                  <Button
                    type='button'
                    size='xs'
                    disabled={isConfirmingReviewDiffs}
                    onClick={() => void handleConfirmReviewDiffs()}
                  >
                    {isConfirmingReviewDiffs ? '覆盖中...' : '确认覆盖选中评论'}
                  </Button>
                </div>
              </div>
            ) : null}
          </div>
        ) : null}
      </div>

      {/* Top: Product Feature Matrix */}
      <ProductFeatureMatrix
        summaries={productSummaries}
        focusedAsin={effectiveFocusedAsin}
        compareAsins={compareAsins}
        marketplace={marketplace}
        researchId={researchId}
        fetchingAsin={fetchingAsin}
        isFetchingAny={fetchingReviews || Boolean(batchReviewState?.running)}
        onSelectProduct={handleSelectProductCard}
        onToggleCompare={handleToggleCompare}
        onOpenCompareTab={handleOpenCompareTab}
        onOpenAnalyzeForAsin={
          onAnalyzeReviews && onApplyReviewAnalysisInsights ? handleOpenAnalyzeForAsin : undefined
        }
        onFetchReviewsForAsin={
          onFetchReviews ? (asin) => void handleFetchReviews(1, 'sellersprite', asin) : undefined
        }
      />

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
            <Button
              type='button'
              variant='ghost'
              size='xs'
              onClick={closeForm}
              className='h-auto px-1.5 py-0.5 text-[11px] text-muted-foreground hover:text-foreground'
            >
              取消
            </Button>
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
                来源竞品 ASIN{labelGroupId ? '（组内）' : '（选填）'}
              </label>
              <select
                id={`${uid}-asin`}
                name='competitor_asin'
                value={form.competitorAsin}
                onChange={(e) => setForm((p) => ({ ...p, competitorAsin: e.target.value }))}
                className='w-full rounded-md border bg-background px-2 py-1.5 text-xs'
              >
                {labelGroupId ? (
                  <option value='' disabled>
                    请选择组内商品
                  </option>
                ) : (
                  <option value=''>全部竞品通用</option>
                )}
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
            <Button type='button' variant='outline' size='sm' onClick={closeForm}>
              取消
            </Button>
            <Button type='submit' size='sm' disabled={isSaving}>
              {isSaving ? (
                <Icons.spinner className='size-3.5 animate-spin' />
              ) : (
                <Icons.check className='size-3.5' />
              )}
              {editingId ? '保存修改' : '保存洞察'}
            </Button>
          </div>
        </form>
      ) : null}

      {/* Status Feedback */}
      {statusMessage ? (
        <div
          role={statusMessage.type === 'err' ? 'alert' : 'status'}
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

      {/* Bottom: 4-Tab Review Analysis Workspace */}
      <div ref={workspaceRef} className='scroll-mt-4 space-y-4'>
        <div
          role='tablist'
          tabIndex={-1}
          aria-label='评论分析视图切换'
          onKeyDown={handleTabKeyDown}
          className='flex items-center gap-1 overflow-x-auto whitespace-nowrap border-b border-border'
        >
          {WORKSPACE_TABS.map((tab) => {
            const selected = activeTab === tab.id;
            const badgeText =
              tab.id === 'consolidated'
                ? String(counts.structured)
                : tab.id === 'single'
                  ? effectiveFocusedAsin || undefined
                  : tab.id === 'compare'
                    ? `${compareAsins.length}款`
                    : String(counts.all);
            return (
              <button
                key={tab.id}
                ref={(el) => {
                  tabButtonRefs.current[tab.id] = el;
                }}
                id={`${uid}-tab-${tab.id}`}
                type='button'
                role='tab'
                aria-selected={selected}
                tabIndex={selected ? 0 : -1}
                onClick={() => setActiveTab(tab.id)}
                className={cn(
                  'relative inline-flex shrink-0 items-center gap-1.5 px-3 py-2 text-xs font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/50',
                  selected
                    ? 'text-foreground after:absolute after:inset-x-0 after:bottom-0 after:border-b-2 after:border-primary'
                    : 'text-muted-foreground hover:text-foreground'
                )}
              >
                <span>{tab.label}</span>
                {badgeText ? (
                  <span
                    className={cn(
                      'rounded-full px-1.5 py-0.5 text-[10px] tabular-nums',
                      selected ? 'bg-primary/12 text-primary' : 'bg-muted text-muted-foreground'
                    )}
                  >
                    {badgeText}
                  </span>
                ) : null}
              </button>
            );
          })}
        </div>

        {/* Tab 1: Consolidated Insights */}
        <div
          role='tabpanel'
          aria-labelledby={`${uid}-tab-consolidated`}
          hidden={activeTab !== 'consolidated'}
        >
          {activeTab === 'consolidated' ? (
            <ConsolidatedInsightsPanel
              model={consolidatedModel}
              summaryMap={summaryMap}
              isDeleting={isDeleting}
              onSelectProduct={handleSelectProductCard}
              onEdit={(item) => openEditForm(item)}
              onDelete={(item) => void handleDelete(item)}
              onViewQuote={(item) => jumpToQuoteItem(item.id)}
            />
          ) : null}
        </div>

        {/* Tab 2: Single Product Detail */}
        <div role='tabpanel' aria-labelledby={`${uid}-tab-single`} hidden={activeTab !== 'single'}>
          {activeTab === 'single' ? (
            <SingleProductDetailPanel
              summaries={productSummaries}
              focusedSummary={focusedSummary}
              commonKeySet={consolidatedModel.commonKeySet}
              isDeleting={isDeleting}
              marketplace={marketplace}
              researchId={researchId}
              fetchingAsin={fetchingAsin}
              isFetchingAny={fetchingReviews || Boolean(batchReviewState?.running)}
              onSelectProduct={handleSelectProductCard}
              onFetchReviewsForAsin={
                onFetchReviews
                  ? (asin) => void handleFetchReviews(1, 'sellersprite', asin)
                  : undefined
              }
              onOpenAnalyzeForAsin={
                onAnalyzeReviews && onApplyReviewAnalysisInsights
                  ? handleOpenAnalyzeForAsin
                  : undefined
              }
              onOpenCreateForAsin={(asin, type) => openCreateForm(asin, type)}
              onEdit={(item) => openEditForm(item)}
              onDelete={(item) => void handleDelete(item)}
              onViewQuote={(item) => jumpToQuoteItem(item.id)}
            />
          ) : null}
        </div>

        {/* Tab 3: Side-by-Side Comparison */}
        <div
          role='tabpanel'
          aria-labelledby={`${uid}-tab-compare`}
          hidden={activeTab !== 'compare'}
        >
          {activeTab === 'compare' ? (
            <SideBySideComparePanel
              summaries={productSummaries}
              compareAsins={compareAsins}
              onToggleCompare={handleToggleCompare}
              onSelectProduct={handleSelectProductCard}
              onViewQuote={(item) => jumpToQuoteItem(item.id)}
            />
          ) : null}
        </div>

        {/* Tab 4: Review Quotes & Evidence */}
        <div role='tabpanel' aria-labelledby={`${uid}-tab-quotes`} hidden={activeTab !== 'quotes'}>
          {activeTab === 'quotes' ? (
            <ReviewQuotesPanel
              labelGroupId={labelGroupId}
              key={jumpSequence}
              marketplace={marketplace}
              researchId={researchId}
              buckets={buckets}
              enabled={enabled}
              summaries={productSummaries}
              summaryMap={summaryMap}
              typeFilter={filter}
              asinFilter={effectiveAsinFilter}
              ratingFilter={ratingFilter}
              keywordFilter={keywordFilter}
              highlightedReviewId={highlightedReviewId}
              expandedIds={expandedQuoteIds}
              isDeleting={isDeleting}
              onChangeTypeFilter={setFilter}
              onChangeAsinFilter={setAsinFilter}
              onChangeRatingFilter={setRatingFilter}
              onChangeKeywordFilter={setKeywordFilter}
              onToggleExpand={handleToggleQuoteExpand}
              onToggleExpandAll={handleToggleQuoteExpandAll}
              onEdit={stableQuoteEdit}
              onDelete={stableQuoteDelete}
            />
          ) : null}
        </div>
      </div>

      {analysisDrawerMounted && onAnalyzeReviews && onApplyReviewAnalysisInsights ? (
        <ResearchReviewAnalysisDrawer
          open={analysisDrawerOpen}
          onClose={() => setAnalysisDrawerOpen(false)}
          marketplace={marketplace}
          researchId={researchId}
          recordVersion={recordVersion}
          buckets={buckets}
          productOptions={competitorOptions}
          initialAsin={
            analysisTargetAsin ||
            effectiveAsinFilter ||
            (activeAsin && optionAsinSet.has(activeAsin.toUpperCase()) ? activeAsin : '') ||
            competitorOptions[0]?.asin ||
            undefined
          }
          initialRating={ratingFilter >= 1 && ratingFilter <= 5 ? ratingFilter : undefined}
          onAnalyze={onAnalyzeReviews}
          onApplyInsights={onApplyReviewAnalysisInsights}
          isAnalyzing={isAnalyzingReviews}
          isApplying={isApplyingReviewAnalysis}
          onLocateReview={jumpToQuoteItem}
          onConflict={onConflict}
        />
      ) : null}
    </section>
  );
}
