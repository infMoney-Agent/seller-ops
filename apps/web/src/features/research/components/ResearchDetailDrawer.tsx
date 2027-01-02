'use client';

/* oxlint-disable jsx-a11y/no-noninteractive-tabindex -- Named scroll regions require keyboard scrolling. */

import { analysisKey, rememberAnalysis, compareForAnalysis } from '../current-analysis';
import {
  Fragment,
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type PointerEvent as ReactPointerEvent
} from 'react';
import dynamic from 'next/dynamic';
import { useQueryClient } from '@tanstack/react-query';
import ExtensionSlot from '@/components/ExtensionSlot';
import ResearchProductSources from './ResearchProductSources';
import { Icons } from '@/components/icons';
import { Button } from '@/components/ui/button';
import { RoundGroups } from './RoundGroups';
import {
  ExtensionBridgeError,
  fetchAmazonProductViaExtension,
  fetchSellerSpriteKeywordMonthlyViaExtension,
  fetchSellerSpriteProductMonthlyViaExtension,
  fetchSellerSpriteReviewsViaExtension,
  openLoginTabViaExtension
} from '@/lib/extension-bridge';
import { cn } from '@/lib/utils';
import { useDebounce } from '@/hooks/use-debounce';
import {
  listLogs,
  registerOpenResearchDrawer,
  researchKeys,
  useKeywordSearch,
  useReviewPool,
  useResearchDetail,
  useResearchMutations
} from '../queries';
import { AmazonFieldSyncCard } from '@/features/screening/components/AmazonFieldSyncCard';
import ProductIdentity, {
  AsinHeaderCopyButton,
  AsinTools,
  ParentAsinBadge,
  ProductImagePreview,
  SellerRegionBadge
} from '@/components/product/ProductIdentity';
import { FamilyToggleButton } from '@/features/screening/components/shared';
import {
  groupCompetitorsByParent,
  loadPreferredCompetitorChildren,
  savePreferredCompetitorChildren
} from '../competitor-groups';
import { useSellerSession } from '@/features/auth/session';
import { manageResearch } from '../service';
import {
  deleteBatchFetchTask,
  hasResumableWork,
  isMissingBatchSubject,
  isMissingResearchProfile,
  loadBatchFetchTask,
  purgeForeignOrExpiredBatchFetchTasks
} from '../batch-fetch-store';
import type { BatchSubjectItem, MonthlyImportLifecycleCallbacks } from './ResearchBatchFetchPanel';
import {
  DEFAULT_MAX_AGE_MONTHS,
  DEFAULT_SALES_TARGET,
  computeLaunchAgeMonths,
  diffMonths,
  findEarliestRecordedMonth
} from '../new-entry-opportunity';
import { countDefaultCleanupCandidates, getCompetitorAvgSales } from '../competitor-cleanup-rules';
import {
  QUICK_DIFF_NOTES,
  QUICK_TREND_NOTES,
  pruneConflictingQuickConclusions,
  ResearchConclusionQuickChips,
  ResearchFieldQuickChips
} from './ResearchConclusionQuickChips';

const sectionLoadingFallback = () => (
  <div className='text-muted-foreground flex items-center justify-center py-12 text-sm'>
    正在加载模块…
  </div>
);

const ResearchCostPlanSection = dynamic(
  () => import('./ResearchCostPlanSection').then((m) => m.ResearchCostPlanSection),
  { loading: sectionLoadingFallback }
);
const ResearchValueAnalysisPanel = dynamic(
  () => import('./ResearchValueAnalysisPanel').then((m) => m.ResearchValueAnalysisPanel),
  { loading: sectionLoadingFallback }
);
const ResearchCompetitorPickerDialog = dynamic(() => import('./ResearchCompetitorPickerDialog'));
const ResearchBatchFetchPanel = dynamic(
  () => import('./ResearchBatchFetchPanel').then((m) => m.ResearchBatchFetchPanel),
  { loading: sectionLoadingFallback }
);
const ResearchNewEntryOpportunityPanel = dynamic(
  () =>
    import('./ResearchNewEntryOpportunityPanel').then((m) => m.ResearchNewEntryOpportunityPanel),
  { loading: sectionLoadingFallback }
);
const NewEntryFilterControls = dynamic(() =>
  import('./ResearchNewEntryOpportunityPanel').then((m) => m.NewEntryFilterControls)
);
const ResearchCompetitorCleanupDialog = dynamic(() =>
  import('./ResearchCompetitorCleanupDialog').then((m) => m.ResearchCompetitorCleanupDialog)
);
const ResearchManageDialog = dynamic(() =>
  import('./ResearchManageDialog').then((m) => m.ResearchManageDialog)
);
const ResearchReviewSection = dynamic(
  () => import('./ResearchReviewSection').then((m) => m.ResearchReviewSection),
  { loading: sectionLoadingFallback }
);
const ResearchSalesComparisonChart = dynamic(
  () => import('./ResearchSalesComparisonChart').then((m) => m.ResearchSalesComparisonChart),
  { loading: sectionLoadingFallback }
);
const KeywordTrendChart = dynamic(
  () => import('./ResearchKeywordTrendChart').then((m) => m.KeywordTrendChart),
  { loading: sectionLoadingFallback }
);
import {
  KEYWORD_COLORS,
  MAX_COMPETITORS,
  MAX_RESEARCH_KEYWORDS,
  ROLE_ORDER,
  STATUS_ORDER,
  buildMonthSlots,
  countValidMonthlyPoints,
  mergeKeywordMonthlyCsvs,
  parseBatchCompetitorAsins
} from '../detail-helpers';
import { lookupProducts, productCsv } from '../seller-product';
import { getImportPreview, type BatchCompetitorItemInput } from '../service';
import {
  COMMAND_LABELS,
  ROLE_LABELS,
  ResearchApiError,
  STATUS_LABELS,
  UPSTREAM_STATUS_LABELS,
  recentSalesLabel,
  salesFeatures,
  salesChangeLabel,
  salesTrendHint,
  salesTrendLabel,
  WARNING_LABELS,
  formatBpPercent,
  formatDateTimeShort,
  formatInteger,
  formatMinorUSD,
  formatRating,
  newOperationId,
  type AuditLogItem,
  type CompetitorItem,
  type CompetitorRole,
  type FetchResearchProductFromAmazonResult,
  type ResearchStatus
} from '../types';

export type DetailTabKey =
  | 'overview'
  | 'keywords'
  | 'competitors'
  | 'value_analysis'
  | 'reviews'
  | 'profit'
  | 'conclusion';

const DETAIL_TABS: Array<{ key: DetailTabKey; label: string }> = [
  { key: 'overview', label: '销量走势' },
  { key: 'keywords', label: '关键词趋势' },
  { key: 'competitors', label: '竞品对比' },
  { key: 'value_analysis', label: '性价比分析' },
  { key: 'reviews', label: '评论洞察' },
  { key: 'profit', label: '利润测算' },
  { key: 'conclusion', label: '结论与日志' }
];

interface ResearchDetailDrawerProps {
  open: boolean;
  marketplace: string;
  researchId: string | null;
  initialTab?: DetailTabKey;
  months: 12 | 24;
  endMonth?: string;
  onImportCsvFile?: (
    kind: 'product_monthly' | 'keyword_monthly',
    file: File,
    onCommitted?: () => void,
    lifecycle?: MonthlyImportLifecycleCallbacks,
    apiResponses?: import('@/lib/extension-bridge').ExtensionApiResponseCapture[]
  ) => void;
  onClose: () => void;
}

export default function ResearchDetailDrawer({
  open,
  marketplace,
  researchId,
  initialTab = 'overview',
  months,
  endMonth,
  onImportCsvFile,
  onClose
}: ResearchDetailDrawerProps) {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const bodyScrollRef = useRef<HTMLDivElement>(null);
  const tabRefs = useRef<Partial<Record<DetailTabKey, HTMLButtonElement | null>>>({});
  const pressedOutsideRef = useRef(false);
  const titleId = useId();
  const tabBaseId = useId();

  const [activeTab, setActiveTab] = useState<DetailTabKey>(initialTab);
  // 已访问的编辑面板用原生 hidden 隔离页内搜索，同时保留草稿和在途任务。
  const [visited, setVisited] = useState<DetailTabKey[]>([initialTab]);
  const [competitorSubView, setCompetitorSubView] = useState<'table' | 'new_entry'>('table');
  const [newEntryMaxAgeMonths, setNewEntryMaxAgeMonths] = useState<number>(DEFAULT_MAX_AGE_MONTHS);
  const [newEntrySalesTarget, setNewEntrySalesTarget] = useState<number>(DEFAULT_SALES_TARGET);
  const [newEntrySalesTargetInput, setNewEntrySalesTargetInput] = useState<string>(
    String(DEFAULT_SALES_TARGET)
  );
  const compSubTabRefs = useRef<Partial<Record<'table' | 'new_entry', HTMLButtonElement | null>>>(
    {}
  );
  const [chartRange, setChartRange] = useState<12 | 24 | 60>(months);
  useEffect(() => {
    setChartRange(months);
  }, [months]);

  useEffect(() => {
    if (open) {
      setActiveTab(initialTab);
      setVisited([initialTab]);
      setCompetitorSubView('table');
    }
  }, [open, researchId, initialTab]);

  const selectTab = (next: DetailTabKey, shouldFocus = false) => {
    setActiveTab(next);
    setVisited((prev) => (prev.includes(next) ? prev : [...prev, next]));
    setActionError('');
    if (bodyScrollRef.current) {
      bodyScrollRef.current.scrollTop = 0;
    }
    const btn = tabRefs.current[next];
    if (btn) {
      btn.scrollIntoView({ block: 'nearest', inline: 'nearest' });
      if (shouldFocus) btn.focus();
    }
  };

  const [historyId, setHistoryId] = useState('');
  const [owner, setOwner] = useState('');
  const [benchmark, setBenchmark] = useState('');
  const [activeLabelGroupId, setActiveLabelGroupId] = useState('');
  const [editingMarketName, setEditingMarketName] = useState(false);
  const [marketNameDraft, setMarketNameDraft] = useState('');
  const [savingMarketName, setSavingMarketName] = useState(false);
  useEffect(() => {
    setHistoryId('');
    setOwner('');
    setBenchmark('');
    setActiveLabelGroupId('');
    setEditingMarketName(false);
    setMarketNameDraft('');
  }, [open, researchId]);
  const activeResearchId = open ? historyId || researchId : null;
  const detailQuery = useResearchDetail(marketplace, activeResearchId, months, endMonth, {
    // 一次取回样本与走势，保证从任意页签打开都能恢复当前分析商品。
    sections: ['overview', 'competitor_points']
  });
  const keywordsQuery = useResearchDetail(marketplace, activeResearchId, months, endMonth, {
    sections: ['keywords'],
    keywordSeriesMonths: chartRange,
    enabled: Boolean(activeResearchId && activeTab === 'keywords')
  });
  const reviewsQuery = useReviewPool(
    { marketplace, researchId: activeResearchId || '', summaryOnly: true },
    activeTab === 'reviews'
  );
  const costPlansQuery = useResearchDetail(marketplace, activeResearchId, months, endMonth, {
    sections: ['cost_plans'],
    enabled: Boolean(activeResearchId && (activeTab === 'profit' || activeTab === 'value_analysis'))
  });
  const logsQuery = useResearchDetail(marketplace, activeResearchId, months, endMonth, {
    sections: ['logs'],
    enabled: Boolean(activeResearchId && activeTab === 'conclusion')
  });

  const detail = useMemo(() => {
    const base = detailQuery.data;
    if (!base) return undefined;
    return {
      ...base,
      competitors: base.competitors ?? [],
      keywords: keywordsQuery.data?.keywords ?? base.keywords ?? [],
      subjectKeywords: keywordsQuery.data?.subjectKeywords ?? base.subjectKeywords,
      reviewInsights: reviewsQuery.data?.reviews ?? base.reviewInsights,
      costPlans: costPlansQuery.data?.costPlans ?? base.costPlans,
      recentLogs: logsQuery.data?.recentLogs ?? base.recentLogs ?? []
    };
  }, [
    detailQuery.data,
    keywordsQuery.data,
    reviewsQuery.data,
    costPlansQuery.data,
    logsQuery.data
  ]);
  const waitingFor = (
    ...queries: {
      data?: unknown;
      refetch: () => Promise<unknown>;
      error: Error | null;
      isError: boolean;
    }[]
  ) => {
    const failed = queries.find((query) => !query.data && query.isError);
    if (failed) {
      return (
        <div
          role='alert'
          className='flex items-center gap-3 rounded-lg border border-destructive/40 p-4 text-sm'
        >
          {failed.error?.message || '此处数据加载失败。'}
          <Button type='button' variant='outline' size='sm' onClick={() => void failed.refetch()}>
            重试
          </Button>
        </div>
      );
    }
    return queries.some((query) => !query.data) ? sectionLoadingFallback() : null;
  };
  const latestRecordVersionRef = useRef<string>('');
  const valueMetricsQueueRef = useRef<Promise<unknown>>(Promise.resolve());

  useEffect(() => {
    latestRecordVersionRef.current = detail?.record.version || '';
  }, [detail?.record.id, detail?.record.version]);
  const ownerId = detail?.record.groupMembers?.length
    ? owner || detail.record.groupMembers[0].id
    : detail?.record.id;
  const planScope = {
    ownerResearchId: ownerId,
    targetGroupId: benchmark || '0',
    updateBenchmark: benchmark !== ''
  };
  const mutations = useResearchMutations(marketplace, activeResearchId || '0');

  useEffect(() => {
    if (!open) return;
    return registerOpenResearchDrawer();
  }, [open]);

  // Conclusion draft state
  const [statusDraft, setStatusDraft] = useState<ResearchStatus>('STATUS_PENDING');
  const [noteTrend, setNoteTrend] = useState('');
  const [noteDiff, setNoteDiff] = useState('');
  const [noteSummary, setNoteSummary] = useState('');
  const [rejectCompAsins, setRejectCompAsins] = useState<string[]>([]);
  const [loadedRecordKey, setLoadedRecordKey] = useState('');
  const [conflictBanner, setConflictBanner] = useState<{
    message: string;
    currentVersion?: string;
  } | null>(null);
  const [actionErrorState, setActionErrorState] = useState<{
    message: string;
    actionUrl?: string;
  } | null>(null);
  const setActionError = useCallback((message: string, actionUrl?: string) => {
    setActionErrorState(message ? { message, actionUrl: actionUrl || undefined } : null);
  }, []);
  const [actionNotice, setActionNotice] = useState('');
  const [amazonSyncAsin, setAmazonSyncAsin] = useState('');
  const [amazonSyncResult, setAmazonSyncResult] =
    useState<FetchResearchProductFromAmazonResult | null>(null);
  const [amazonFetchingAsin, setAmazonFetchingAsin] = useState('');
  const sourceDialogRef = useRef<HTMLDialogElement>(null);
  const sourceTitleId = useId();
  const [sourceAsin, setSourceAsin] = useState('');
  useEffect(() => {
    const dialog = sourceDialogRef.current;
    if (!dialog) return;
    if (open && sourceAsin && !dialog.open) dialog.showModal();
    if ((!open || !sourceAsin) && dialog.open) dialog.close();
  }, [open, sourceAsin]);
  const session = useSellerSession();
  const canWriteResearch =
    !detail?.record.archived && (session.role === 'owner' || session.role === 'member');

  const [batchFetchOpen, setBatchFetchOpen] = useState(false);
  const [batchFetchMounted, setBatchFetchMounted] = useState(false);
  if (batchFetchOpen && !batchFetchMounted) {
    setBatchFetchMounted(true);
  }
  const [batchFetchPreset, setBatchFetchPreset] = useState<'all' | 'monthly' | 'missing'>('all');
  const [batchFetchTargetAsins, setBatchFetchTargetAsins] = useState<string[]>([]);
  const [batchFetchScopeLabel, setBatchFetchScopeLabel] = useState('');
  const [hasSavedBatchTask, setHasSavedBatchTask] = useState(false);

  const openBatchFetch = useCallback(
    (
      preset: 'all' | 'monthly' | 'missing',
      options?: { targetAsins?: string[]; scopeLabel?: string }
    ) => {
      setActionError('');
      setBatchFetchPreset(preset);
      setBatchFetchTargetAsins(options?.targetAsins || []);
      setBatchFetchScopeLabel(options?.scopeLabel || '');
      setBatchFetchOpen(true);
      if (bodyScrollRef.current) {
        bodyScrollRef.current.scrollTop = 0;
      }
    },
    [setActionError]
  );

  useEffect(() => {
    setSourceAsin('');
    setBatchFetchOpen(false);
    setBatchFetchTargetAsins([]);
    setBatchFetchScopeLabel('');
  }, [researchId]);

  useEffect(() => {
    if (!open || !researchId) {
      setHasSavedBatchTask(false);
      return;
    }
    purgeForeignOrExpiredBatchFetchTasks({
      workspaceId: session.workspaceId,
      userId: session.id
    });
    const saved = loadBatchFetchTask({
      workspaceId: session.workspaceId,
      userId: session.id,
      marketplace,
      researchId
    });
    setHasSavedBatchTask(Boolean(saved && hasResumableWork(saved)));
  }, [marketplace, open, researchId, session.id, session.workspaceId]);

  const subjectPool = useMemo(() => {
    if (!detail) return [];
    const primary = {
      asin: detail.product.asin,
      isPrimary: true,
      roleLabel: '直接竞品',
      upstream: detail.upstream,
      product: detail.product,
      points: detail.points,
      stats12m: detail.stats12m,
      stats24m: detail.stats24m
    };
    const comps = detail.competitors.map((c) => ({
      asin: c.product.asin,
      isPrimary: false,
      roleLabel: ROLE_LABELS[c.role] || c.role,
      upstream: c.upstream,
      product: c.product,
      points: c.points || [],
      stats12m: c.stats,
      stats24m: c.stats
    }));
    return [primary, ...comps];
  }, [detail]);
  const selectionKey = analysisKey(
    session.workspaceId,
    session.id,
    marketplace,
    open && !detail?.record.archived ? detail?.record.id : undefined
  );
  const [choice, setChoice] = useState({ key: '', asin: '' });
  useEffect(() => {
    setChoice({ key: selectionKey, asin: rememberAnalysis(selectionKey) });
  }, [selectionKey]);
  const activeAsin = selectionKey === choice.key ? choice.asin : '';

  const labelGroups = useMemo(() => detail?.labelGroups || [], [detail?.labelGroups]);
  const activeLabelGroup = useMemo(
    () =>
      activeLabelGroupId ? labelGroups.find((g) => g.id === activeLabelGroupId) || null : null,
    [activeLabelGroupId, labelGroups]
  );
  const activeLabelGroupAsinSet = useMemo(() => {
    if (!activeLabelGroup) return null;
    return new Set((activeLabelGroup.asins || []).map((a) => a.trim().toUpperCase()));
  }, [activeLabelGroup]);
  const supportsGroupFilter = activeTab === 'competitors' || activeTab === 'reviews';
  const analysisOptions = useMemo(
    () =>
      supportsGroupFilter && activeLabelGroupAsinSet
        ? subjectPool.filter((s) => activeLabelGroupAsinSet.has(s.asin.toUpperCase()))
        : subjectPool,
    [supportsGroupFilter, activeLabelGroupAsinSet, subjectPool]
  );
  const activeSubject = useMemo(() => {
    if (analysisOptions.length === 0) return null;
    if (activeAsin) {
      const matched = analysisOptions.find((s) => s.asin === activeAsin);
      if (matched) return matched;
    }
    return analysisOptions[0];
  }, [activeAsin, analysisOptions]);
  const analysisAsin = activeSubject?.asin ?? '';
  const filteredCompetitorsForGroup = useMemo(() => {
    const all = detail?.competitors ?? [];
    if (!activeLabelGroupAsinSet) return all;
    return all.filter((c) => activeLabelGroupAsinSet.has(c.product.asin.toUpperCase()));
  }, [detail?.competitors, activeLabelGroupAsinSet]);
  const targetIncludedInActiveGroup = useMemo(() => {
    if (!detail) return false;
    if (!activeLabelGroupAsinSet) return true;
    return activeLabelGroupAsinSet.has(detail.product.asin.toUpperCase());
  }, [detail, activeLabelGroupAsinSet]);
  const comparison = useMemo(() => {
    if (!detail) return undefined;
    if (!activeLabelGroupAsinSet) return compareForAnalysis(detail, analysisAsin);
    return compareForAnalysis(
      {
        ...detail,
        targetSelected: targetIncludedInActiveGroup ? detail.targetSelected : false,
        competitors: filteredCompetitorsForGroup
      },
      analysisAsin
    );
  }, [
    detail,
    analysisAsin,
    activeLabelGroupAsinSet,
    targetIncludedInActiveGroup,
    filteredCompetitorsForGroup
  ]);
  const ownerPlans = useMemo(
    () =>
      (detail?.costPlans || []).filter((p) => !p.ownerResearchId || p.ownerResearchId === ownerId),
    [detail?.costPlans, ownerId]
  );
  useEffect(() => {
    if (
      activeAsin &&
      detail &&
      !subjectPool.some((s) => s.asin === activeAsin) &&
      subjectPool.length >= (detail.counts?.competitorCount ?? 0) + 1
    ) {
      rememberAnalysis(selectionKey, '');
      setChoice({ key: selectionKey, asin: '' });
    }
  }, [activeAsin, detail, selectionKey, subjectPool]);

  const subjectKeywordMap = useMemo(() => {
    const map = new Map<string, string[]>();
    if (!detail) return map;
    if (detail.subjectKeywords && detail.subjectKeywords.length > 0) {
      for (const sk of detail.subjectKeywords) {
        map.set(sk.asin, sk.keywordIds);
      }
      return map;
    }
    // 兼容旧数据：从 sourceAsins 或默认商品回退构造
    for (const link of detail.keywords) {
      const owners =
        link.sourceAsins && link.sourceAsins.length > 0 ? link.sourceAsins : [detail.product.asin];
      for (const asin of owners) {
        const list = map.get(asin) || [];
        list.push(link.keyword.id);
        map.set(asin, list);
      }
    }
    return map;
  }, [detail]);

  const activeSubjectKeywordIds = useMemo(() => {
    if (!activeSubject) return [];
    return subjectKeywordMap.get(activeSubject.asin) || [];
  }, [activeSubject, subjectKeywordMap]);
  const orderedKeywords = useMemo(() => {
    const rank = new Map(activeSubjectKeywordIds.map((id, index) => [id, index]));
    return (detail?.keywords ?? []).toSorted(
      (a, b) => (rank.get(a.keyword.id) ?? Infinity) - (rank.get(b.keyword.id) ?? Infinity)
    );
  }, [detail?.keywords, activeSubjectKeywordIds]);
  const activeSubjectAllSet = useMemo(
    () => new Set(activeSubjectKeywordIds),
    [activeSubjectKeywordIds]
  );

  const activeSubjectHighlightSet = useMemo(
    () => new Set(activeSubjectKeywordIds.slice(0, 5)),
    [activeSubjectKeywordIds]
  );

  // 页面级曲线显隐覆盖，切换商品时不修改持久化 visible
  const [keywordVisibilityOverrides, setKeywordVisibilityOverrides] = useState<
    Record<string, boolean>
  >({});

  // 跨标签页（销量走势 ↔ 评论洞察）联动的对比商品勾选状态
  const [comparedAsins, setComparedAsins] = useState<string[]>([]);
  const comparedInitializedForRef = useRef<string | null>(null);

  useEffect(() => {
    if (!open) {
      comparedInitializedForRef.current = null;
    }
  }, [open]);

  const computeDefaultComparedAsins = useCallback(
    (pool: typeof subjectPool, primaryAsin: string): string[] => {
      if (pool.length === 0) return [];
      if (pool.length <= 3) return pool.map((s) => s.asin);
      const mainAsin = primaryAsin || pool[0].asin;
      const topPeers = pool
        .filter((s) => s.asin !== mainAsin)
        .toSorted((a, b) => {
          const sa = Number(a.stats12m?.avgMonthlySales);
          const sb = Number(b.stats12m?.avgMonthlySales);
          const va = Number.isFinite(sa) ? sa : -1;
          const vb = Number.isFinite(sb) ? sb : -1;
          return vb - va;
        })
        .slice(0, 2);
      return [mainAsin, ...topPeers.map((p) => p.asin)];
    },
    []
  );

  useEffect(() => {
    if (!detail || subjectPool.length === 0) return;
    const recordId = detail.record.id;
    const poolStage = `${recordId}:${subjectPool.length > 1 ? 'full' : 'primary'}`;
    const mainAsin = activeSubject?.asin || detail.product.asin;
    if (comparedInitializedForRef.current !== poolStage) {
      const prevRecordId = comparedInitializedForRef.current?.split(':')[0];
      comparedInitializedForRef.current = poolStage;
      if (prevRecordId !== recordId || subjectPool.length > 1) {
        setComparedAsins(computeDefaultComparedAsins(subjectPool, mainAsin));
        return;
      }
    }
    const validSet = new Set(subjectPool.map((s) => s.asin));
    setComparedAsins((prev) => {
      const kept = prev.filter((a) => validSet.has(a));
      if (!kept.includes(mainAsin)) return [...kept, mainAsin];
      if (kept.length === prev.length) return prev;
      if (kept.length > 0) return kept;
      return computeDefaultComparedAsins(subjectPool, mainAsin);
    });
  }, [detail, subjectPool, activeSubject?.asin, computeDefaultComparedAsins]);

  const handleSetComparedAsins = useCallback((nextAsins: string[]) => {
    setComparedAsins(Array.from(new Set(nextAsins)));
  }, []);

  const handleToggleComparedAsin = useCallback((asin: string) => {
    setComparedAsins((prev) =>
      prev.includes(asin) ? prev.filter((a) => a !== asin) : [...prev, asin]
    );
  }, []);

  const handleSelectSubject = useCallback(
    (asin: string) => {
      if (!subjectPool.some((v) => v.asin === asin)) return;
      rememberAnalysis(selectionKey, asin);
      setChoice({ key: selectionKey, asin });
      setComparedAsins((prev) => (prev.includes(asin) ? prev : [...prev, asin]));
    },
    [selectionKey, subjectPool]
  );

  const salesChartSubjects = useMemo(
    () =>
      subjectPool.map((s) => ({
        asin: s.asin,
        title: s.product.title,
        titleZh: s.product.titleZh,
        titleEn: s.product.titleEn,
        imageUrl: s.product.imageUrl || (s.isPrimary ? detail?.upstream.imageUrl : undefined),
        sellerRegion: s.product.sellerRegion,
        sellerName: s.product.sellerName,
        launchDate: s.product.launchDate,
        roleLabel: s.roleLabel,
        isPrimary: s.isPrimary,
        points: s.points
      })),
    [detail?.upstream.imageUrl, subjectPool]
  );

  const reviewCompetitorOptions = useMemo(() => {
    if (!detail) return [];
    return [
      {
        asin: detail.product.asin,
        marketplace,
        label: detail.product.asin,
        roleLabel: '直接竞品',
        isTarget: analysisAsin === detail.product.asin,
        imageUrl: detail.product.imageUrl || detail.upstream.imageUrl,
        title: detail.product.title,
        titleZh: detail.product.titleZh,
        titleEn: detail.product.titleEn,
        priceText: detail.product.priceMinor
          ? formatMinorUSD(detail.product.priceMinor)
          : undefined,
        ratingText:
          detail.product.ratingHundredths !== undefined
            ? formatRating(detail.product.ratingHundredths)
            : undefined,
        reviewCountText: detail.product.reviewCount
          ? formatInteger(detail.product.reviewCount)
          : undefined
      },
      ...detail.competitors.map((c) => {
        const roleLabel = ROLE_LABELS[c.role] || c.role;
        return {
          asin: c.product.asin,
          marketplace,
          label: `${c.product.asin}（${roleLabel}）`,
          roleLabel,
          isTarget: analysisAsin === c.product.asin,
          imageUrl: c.product.imageUrl,
          title: c.product.title,
          titleZh: c.product.titleZh,
          titleEn: c.product.titleEn,
          priceText: c.product.priceMinor ? formatMinorUSD(c.product.priceMinor) : undefined,
          ratingText:
            c.product.ratingHundredths !== undefined
              ? formatRating(c.product.ratingHundredths)
              : undefined,
          reviewCountText: c.product.reviewCount ? formatInteger(c.product.reviewCount) : undefined
        };
      })
    ];
  }, [detail, marketplace, analysisAsin]);

  useEffect(() => {
    setKeywordVisibilityOverrides((prev) => (Object.keys(prev).length === 0 ? prev : {}));
  }, [activeSubject?.asin, detail?.record.id]);

  const effectiveVisibleKeywordIds = useMemo(() => {
    const set = new Set<string>();
    if (!detail) return set;
    for (const kw of detail.keywords) {
      const id = kw.keyword.id;
      const override = keywordVisibilityOverrides[id];
      if (override !== undefined) {
        if (override) set.add(id);
      } else if (activeSubjectHighlightSet.has(id)) set.add(id);
    }
    return set;
  }, [detail, activeSubjectHighlightSet, keywordVisibilityOverrides]);

  const batchSubjects = useMemo<BatchSubjectItem[]>(
    () =>
      subjectPool.map((s) => ({
        asin: s.asin,
        roleLabel: s.roleLabel,
        isPrimary: s.isPrimary,
        product: s.product,
        monthlyPointCount: countValidMonthlyPoints(s.points)
      })),
    [subjectPool]
  );

  const missingCompetitorSummary = useMemo(() => {
    if (!detail) {
      return {
        asins: [] as string[],
        missingSet: new Set<string>(),
        missingProfileCount: 0,
        missingMonthlyCount: 0
      };
    }
    const asins: string[] = [];
    const missingSet = new Set<string>();
    let missingProfileCount = 0;
    let missingMonthlyCount = 0;
    for (const comp of filteredCompetitorsForGroup) {
      const monthlyCount = countValidMonthlyPoints(comp.points || []);
      const missingProfile = isMissingResearchProfile(comp.product);
      const missingMonthly = monthlyCount < 6;
      if (missingProfile) missingProfileCount += 1;
      if (missingMonthly) missingMonthlyCount += 1;
      if (isMissingBatchSubject({ product: comp.product, monthlyPointCount: monthlyCount })) {
        asins.push(comp.product.asin);
        missingSet.add(comp.product.asin);
      }
    }
    return {
      asins,
      missingSet,
      missingProfileCount,
      missingMonthlyCount
    };
  }, [detail, filteredCompetitorsForGroup]);

  // Sync draft when opening a different record or after clean save
  useEffect(() => {
    if (!detail) return;
    const key = `${detail.record.id}:${detail.record.version}`;
    if (!loadedRecordKey || loadedRecordKey.split(':')[0] !== detail.record.id) {
      setStatusDraft(detail.record.status);
      setNoteTrend(detail.record.noteTrend || '');
      setNoteDiff(detail.record.noteDiff || '');
      setNoteSummary(detail.record.noteSummary || '');
      setRejectCompAsins([]);
      setLoadedRecordKey(key);
      setConflictBanner(null);
      setActionError('');
      setActionNotice('');
    }
  }, [detail, loadedRecordKey, setActionError]);

  const eligibleRejectAsins = useMemo(
    () =>
      new Set(
        (detail?.competitors ?? [])
          .filter((comp) => !comp.hasResearch && comp.researchStatus !== 'STATUS_REJECTED')
          .map((comp) => comp.product.asin)
      ),
    [detail?.competitors]
  );
  const selectedRejectAsins = useMemo(
    () =>
      statusDraft === 'STATUS_REJECTED'
        ? [...eligibleRejectAsins].filter((asin) => rejectCompAsins.includes(asin))
        : [],
    [eligibleRejectAsins, rejectCompAsins, statusDraft]
  );

  const isConclusionDirty = useMemo(() => {
    if (!detail) return false;
    return (
      statusDraft !== detail.record.status ||
      noteTrend !== (detail.record.noteTrend || '') ||
      noteDiff !== (detail.record.noteDiff || '') ||
      noteSummary !== (detail.record.noteSummary || '') ||
      selectedRejectAsins.length > 0
    );
  }, [detail, statusDraft, noteTrend, noteDiff, noteSummary, selectedRejectAsins.length]);

  // Competitor add form
  const [compAsin, setCompAsin] = useState('');
  const [compRole, setCompRole] = useState<CompetitorRole>('ROLE_DIRECT');
  const [compPickerOpen, setCompPickerOpen] = useState(false);
  const [compBatchDraft, setCompBatchDraft] = useState<string[]>([]);
  const [compBatchMeta, setCompBatchMeta] = useState<{
    skippedExisting: number;
    skippedTarget: boolean;
    invalidTokens: string[];
  } | null>(null);
  const [compBatchIncludeAvg, setCompBatchIncludeAvg] = useState(true);
  const [actionNoticeFetchAsins, setActionNoticeFetchAsins] = useState<string[]>([]);
  const [expandedCompParents, setExpandedCompParents] = useState<Record<string, boolean>>({});
  const [preferredCompChildByParent, setPreferredCompChildByParent] = useState<
    Record<string, string>
  >({});
  const [compCleanupOpen, setCompCleanupOpen] = useState(false);
  const [compCleanupMounted, setCompCleanupMounted] = useState(false);
  if (compCleanupOpen && !compCleanupMounted) {
    setCompCleanupMounted(true);
  }
  const [compCleanupError, setCompCleanupError] = useState('');
  const [compTableSort, setCompTableSort] = useState<{
    key: 'price' | 'sales';
    dir: 'asc' | 'desc';
  } | null>(null);
  const [compTableSortStatus, setCompTableSortStatus] = useState('');
  const [splitDialogOpen, setSplitDialogOpen] = useState(false);
  const qc = useQueryClient();
  const refreshDetail = () =>
    qc.invalidateQueries({
      queryKey: ['research', session.workspaceId, 'detail', marketplace, researchId]
    });

  const groupMemberAsinSet = useMemo(() => {
    const out = new Set<string>();
    const members = detail?.record.groupMembers;
    if (!members || members.length <= 1) return out;
    for (const m of members) {
      if (m.asin && m.asin !== detail?.record.targetAsin) {
        out.add(m.asin);
      }
    }
    return out;
  }, [detail?.record.groupMembers, detail?.record.targetAsin]);

  const lowScaleCandidateCount = useMemo(
    () => countDefaultCleanupCandidates(filteredCompetitorsForGroup, groupMemberAsinSet),
    [filteredCompetitorsForGroup, groupMemberAsinSet]
  );

  const filteredReviewCompetitorOptions = useMemo(() => {
    if (!activeLabelGroupAsinSet) return reviewCompetitorOptions;
    return reviewCompetitorOptions.filter((opt) =>
      activeLabelGroupAsinSet.has(opt.asin.toUpperCase())
    );
  }, [reviewCompetitorOptions, activeLabelGroupAsinSet]);

  const filteredReviewInsights = useMemo(() => {
    const all = detail?.reviewInsights || [];
    if (!activeLabelGroupAsinSet) return all;
    return all.filter(
      (ins) => ins.competitorAsin && activeLabelGroupAsinSet.has(ins.competitorAsin.toUpperCase())
    );
  }, [detail?.reviewInsights, activeLabelGroupAsinSet]);

  const filteredReviewBuckets = useMemo(() => {
    const all = reviewsQuery.data?.buckets || [];
    if (!activeLabelGroupAsinSet) return all;
    return all.filter((b) => activeLabelGroupAsinSet.has(b.asin.toUpperCase()));
  }, [reviewsQuery.data?.buckets, activeLabelGroupAsinSet]);

  const filteredComparedAsins = useMemo(() => {
    if (!activeLabelGroupAsinSet) return comparedAsins;
    const kept = comparedAsins.filter((a) => activeLabelGroupAsinSet.has(a.toUpperCase()));
    if (kept.length > 0) return kept;
    return filteredReviewCompetitorOptions
      .slice(0, Math.min(3, filteredReviewCompetitorOptions.length))
      .map((o) => o.asin);
  }, [comparedAsins, activeLabelGroupAsinSet, filteredReviewCompetitorOptions]);

  const visibleProductCount = activeLabelGroup
    ? filteredCompetitorsForGroup.length + Number(targetIncludedInActiveGroup)
    : (detail?.competitors.length ?? 0);

  const competitorGroups = useMemo(() => {
    const groups = groupCompetitorsByParent(
      filteredCompetitorsForGroup,
      preferredCompChildByParent
    );
    if (!compTableSort) return groups;
    const { key, dir } = compTableSort;
    const missingFallback = dir === 'asc' ? Infinity : -Infinity;
    const readMetric = (comp: CompetitorItem): number => {
      if (key === 'price') {
        const raw = comp.product.priceMinor != null ? Number(comp.product.priceMinor) : NaN;
        return Number.isFinite(raw) && raw > 0 ? raw : missingFallback;
      }
      return getCompetitorAvgSales(comp) ?? missingFallback;
    };
    return groups.toSorted((a, b) => {
      const va = readMetric(a.representative);
      const vb = readMetric(b.representative);
      return dir === 'asc' ? va - vb : vb - va;
    });
  }, [filteredCompetitorsForGroup, preferredCompChildByParent, compTableSort]);

  const handleSortCompetitorTable = useCallback(
    (key: 'price' | 'sales', label: string) => {
      setCompTableSort((prev) => {
        const nextDir: 'asc' | 'desc' =
          prev?.key === key
            ? prev.dir === 'asc'
              ? 'desc'
              : 'asc'
            : key === 'price'
              ? 'asc'
              : 'desc';
        setCompTableSortStatus(
          `已按${label}${nextDir === 'asc' ? '升序' : '降序'}排序，共 ${competitorGroups.length} 组竞品`
        );
        return { key, dir: nextDir };
      });
    },
    [competitorGroups.length]
  );

  const handleToggleExpandParent = useCallback((parentAsin: string) => {
    setExpandedCompParents((prev) => ({ ...prev, [parentAsin]: !prev[parentAsin] }));
  }, []);

  const handleSelectDisplayChild = useCallback(
    (parentAsin: string, asin: string) => {
      setPreferredCompChildByParent((prev) => {
        const next = { ...prev, [parentAsin]: asin };
        if (researchId) {
          savePreferredCompetitorChildren(researchId, next);
        }
        return next;
      });
    },
    [researchId]
  );

  // Keyword search & batch bind form
  const [kwQuery, setKwQuery] = useState('');
  const debouncedKwQuery = useDebounce(kwQuery, 250);
  const [kwBatchOpen, setKwBatchOpen] = useState(false);
  const [kwBatchText, setKwBatchText] = useState('');
  const [kwBatchBusy, setKwBatchBusy] = useState(false);
  const kwSearch = useKeywordSearch(marketplace, debouncedKwQuery, open && Boolean(researchId));

  // Extra logs pagination
  const [extraLogs, setExtraLogs] = useState<AuditLogItem[]>([]);
  const [logsCursor, setLogsCursor] = useState<string | undefined>(undefined);
  const [loadingLogs, setLoadingLogs] = useState(false);

  useEffect(() => {
    setExtraLogs([]);
    setLogsCursor(undefined);
    setCompPickerOpen(false);
    setCompBatchDraft([]);
    setCompBatchMeta(null);
    setActionNoticeFetchAsins([]);
    setExpandedCompParents({});
    setPreferredCompChildByParent(researchId ? loadPreferredCompetitorChildren(researchId) : {});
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
    setActionNoticeFetchAsins([]);
    setCompPickerOpen(false);
    setCompBatchDraft([]);
    setCompBatchMeta(null);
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
        noteSummary,
        rejectCompetitorAsins: selectedRejectAsins
      });
      const rejectedCount = selectedRejectAsins.length;
      setRejectCompAsins([]);
      setLoadedRecordKey(`${detail.record.id}:${res.version}`);
      setActionNotice(
        rejectedCount > 0
          ? `调研结论已保存，并顺手放弃 ${rejectedCount} 个同质竞品（不影响其初筛结论）。`
          : '调研结论已保存。'
      );
    } catch (err) {
      handleMutationError(err);
    }
  }

  function tryStageBatchCompetitorAsins(rawText: string): boolean {
    if (!detail) return false;
    const existingSet = new Set(detail.competitors.map((c) => c.product.asin.toUpperCase()));
    const parsed = parseBatchCompetitorAsins(rawText, detail.record.targetAsin, existingSet);
    if (parsed.totalTokens < 2) return false;

    setActionError('');
    setActionNotice('');
    setActionNoticeFetchAsins([]);

    if (parsed.validNew.length === 0) {
      const reasons: string[] = [];
      if (parsed.skippedExisting.length > 0) {
        reasons.push(`${parsed.skippedExisting.length} 个已在竞品池`);
      }
      if (parsed.skippedTarget) {
        reasons.push('已跳过已在样本池的商品');
      }
      if (parsed.invalidTokens.length > 0) {
        reasons.push(`${parsed.invalidTokens.length} 个格式无效（需 10 位字母/数字）`);
      }
      setActionError(`未识别到可新增的竞品 ASIN（${reasons.join('，')}）。`);
      setCompBatchDraft([]);
      setCompBatchMeta(null);
      return true;
    }

    setCompBatchDraft(parsed.validNew);
    setCompBatchMeta({
      skippedExisting: parsed.skippedExisting.length,
      skippedTarget: parsed.skippedTarget,
      invalidTokens: parsed.invalidTokens
    });
    setCompBatchIncludeAvg(compRole !== 'ROLE_SIBLING');
    return true;
  }

  async function handleAddCompetitor() {
    if (!detail) return;
    const raw = compAsin.trim();
    if (!raw) {
      setActionError('请输入竞品 ASIN。');
      return;
    }
    if (/[\s,，;；\r\n]/.test(raw) && tryStageBatchCompetitorAsins(raw)) {
      setCompAsin('');
      return;
    }
    const asin = raw.toUpperCase();
    setActionError('');
    setActionNotice('');
    setActionNoticeFetchAsins([]);
    try {
      await mutations.setCompetitor.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        asin,
        role: compRole,
        selected: compRole !== 'ROLE_SIBLING',
        months,
        endMonth
      });
      setCompAsin('');
      setActionNotice(`已添加竞品 ${asin}。`);
      setActionNoticeFetchAsins([asin]);
    } catch (err) {
      handleMutationError(err);
    }
  }

  async function handleConfirmBatchPasteCompetitors() {
    if (!detail || compBatchDraft.length === 0) return;
    const remainingCapacity = Math.max(
      0,
      detail.record.groupMembers?.length
        ? MAX_COMPETITORS
        : MAX_COMPETITORS - detail.competitors.length
    );
    if (remainingCapacity === 0) {
      setActionError(`当前竞品已达 ${MAX_COMPETITORS} 个上限，请先移除部分竞品后再添加。`);
      return;
    }
    const toSubmit = compBatchDraft.slice(0, remainingCapacity);
    const items: BatchCompetitorItemInput[] = toSubmit.map((asin) => ({
      asin,
      role: compRole,
      selected: compRole === 'ROLE_SIBLING' ? false : compBatchIncludeAvg
    }));
    setActionError('');
    setActionNotice('');
    setActionNoticeFetchAsins([]);
    try {
      const res = await mutations.batchSetCompetitors.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        items
      });
      setCompBatchDraft([]);
      setCompBatchMeta(null);
      const parts: string[] = [];
      if (res.addedCount > 0) parts.push(`新增 ${res.addedCount} 个`);
      if (res.updatedCount > 0) parts.push(`更新 ${res.updatedCount} 个`);
      setActionNotice(
        parts.length > 0 ? `已批量粘贴${parts.join('、')}竞品。` : '竞品列表无变化。'
      );
      if (res.addedCount > 0) {
        setActionNoticeFetchAsins(toSubmit);
      }
    } catch (err) {
      handleMutationError(err);
    }
  }

  async function handleBatchAddCompetitors(items: BatchCompetitorItemInput[]) {
    if (!detail || items.length === 0) return;
    setActionError('');
    setActionNotice('');
    setActionNoticeFetchAsins([]);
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
      if (res.addedCount > 0) {
        setActionNoticeFetchAsins(items.map((item) => item.asin));
      }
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
        selected: next,
        months,
        endMonth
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
        selected,
        months,
        endMonth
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

  async function handleConfirmCleanupCompetitors(params: {
    asins: string[];
    action: 'remove' | 'exclude_avg';
    screeningSync: 'none' | 'exclude' | 'delete';
  }) {
    if (!detail) return;
    setCompCleanupError('');
    setActionError('');
    try {
      const res = await mutations.cleanupCompetitors.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        asins: params.asins,
        action: params.action,
        screeningSync: params.screeningSync
      });
      setCompCleanupOpen(false);
      if (params.action === 'exclude_avg') {
        setActionNotice(`已取消 ${res.affectedCount} 款低体量竞品纳入均价计算`);
      } else {
        const syncPart =
          res.screeningAffectedCount > 0
            ? params.screeningSync === 'delete'
              ? `，同步从商品库删除 ${res.screeningAffectedCount} 款`
              : `，同步在商品库标记排除 ${res.screeningAffectedCount} 款`
            : '';
        setActionNotice(`已移出 ${res.affectedCount} 款低体量竞品${syncPart}`);
      }
    } catch (err) {
      setCompCleanupError(err instanceof Error ? err.message : '批量清理失败，请重试');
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
          selected: oldComp?.selected ?? true,
          months,
          endMonth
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

  function triggerAutoTranslateKeywords(targetResearchId: string) {
    void mutations.translateContent
      .mutateAsync({
        marketplace,
        researchId: targetResearchId,
        includeTitles: false,
        includeReviews: false,
        includeKeywords: true
      })
      .catch(() => {
        // 自动补翻失败时静默降级，用户可随时点击「翻译关键词」重试
      });
  }

  async function handleAttachKeyword(keywordId?: string, keywordText?: string) {
    if (!detail) return;
    const text = keywordText?.trim();
    if (!keywordId && !text) {
      setActionError('请输入要绑定的关键词。');
      return;
    }
    const targetAsin = activeSubject?.asin || detail.product.asin;
    setActionError('');
    setActionNotice('');
    try {
      await mutations.attachKeyword.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        ...(keywordId ? { keywordId } : { keywordText: text }),
        subjectAsin: targetAsin
      });
      setKwQuery('');
      setActionNotice(
        text ? `已为 ${targetAsin} 绑定关键词「${text}」。` : `已为 ${targetAsin} 关联关键词。`
      );
      if (!text || /[A-Za-z]/.test(text)) {
        triggerAutoTranslateKeywords(detail.record.id);
      }
    } catch (err) {
      handleMutationError(err);
    }
  }

  async function handleBatchAttachKeywords(
    rawText: string,
    options?: { subjectAsin?: string; startVersion?: string; silent?: boolean }
  ): Promise<{ version: string; boundCount: number }> {
    if (!detail) return { version: options?.startVersion || '', boundCount: 0 };
    const targetAsin = options?.subjectAsin || activeSubject?.asin || detail.product.asin;
    const parts = Array.from(
      new Set(
        rawText
          .split(/[\r\n,，;；]+/)
          .map((s) => s.trim())
          .filter(Boolean)
      )
    );
    if (parts.length === 0) {
      if (!options?.silent) {
        setActionError(
          `请输入至少一个关键词（每行一个，单个商品最多 ${MAX_RESEARCH_KEYWORDS} 个）。`
        );
      }
      return { version: options?.startVersion || detail.record.version, boundCount: 0 };
    }
    const subjectExistingIds = new Set(subjectKeywordMap.get(targetAsin) || []);
    const remaining = Math.max(0, MAX_RESEARCH_KEYWORDS - subjectExistingIds.size);
    if (remaining === 0) {
      if (!options?.silent) {
        setActionError(
          `商品 ${targetAsin} 最多绑定 ${MAX_RESEARCH_KEYWORDS} 个关键词，请先移除已有关键词。`
        );
      }
      return { version: options?.startVersion || detail.record.version, boundCount: 0 };
    }
    const existingSet = new Set(
      detail.keywords
        .filter((k) => subjectExistingIds.has(k.keyword.id))
        .map((k) => k.keyword.text.trim().toLowerCase())
    );
    const toBind = parts.filter((p) => !existingSet.has(p.toLowerCase())).slice(0, remaining);
    if (toBind.length === 0) {
      if (!options?.silent) {
        setActionNotice(`输入的关键词均已绑定到 ${targetAsin}。`);
        setKwBatchOpen(false);
        setKwBatchText('');
      }
      return { version: options?.startVersion || detail.record.version, boundCount: 0 };
    }
    if (!options?.silent) {
      setActionError('');
      setActionNotice('');
      setKwBatchBusy(true);
    }
    let version = options?.startVersion || detail.record.version;
    let boundCount = 0;
    try {
      for (const text of toBind) {
        const res = await mutations.attachKeyword.mutateAsync({
          marketplace,
          researchId: detail.record.id,
          expectedVersion: version,
          operationId: newOperationId(),
          keywordText: text,
          subjectAsin: targetAsin
        });
        version = res.version;
        boundCount++;
      }
      if (boundCount > 0 && toBind.some((kw) => /[A-Za-z]/.test(kw))) {
        triggerAutoTranslateKeywords(detail.record.id);
      }
      if (!options?.silent) {
        setKwBatchText('');
        setKwBatchOpen(false);
        setKwQuery('');
        const skipped = parts.length - toBind.length;
        setActionNotice(
          skipped > 0
            ? `已为 ${targetAsin} 批量绑定 ${boundCount} 个关键词（跳过重复或超出上限的 ${skipped} 个）。`
            : `已为 ${targetAsin} 批量绑定 ${boundCount} 个关键词。`
        );
      }
    } catch (err) {
      handleMutationError(err);
    } finally {
      if (!options?.silent) {
        setKwBatchBusy(false);
      }
    }
    return { version, boundCount };
  }

  function handleToggleKeywordVisible(keywordId: string, next: boolean) {
    setKeywordVisibilityOverrides((prev) => ({
      ...prev,
      [keywordId]: next
    }));
  }

  function handleShowOnlySubjectKeywords() {
    setKeywordVisibilityOverrides({});
  }

  function handleShowAllPoolKeywords() {
    if (!detail) return;
    const next: Record<string, boolean> = {};
    for (const kw of detail.keywords) {
      next[kw.keyword.id] = true;
    }
    setKeywordVisibilityOverrides(next);
  }

  async function handleMoveKeyword(index: number, delta: -1 | 1) {
    if (!detail || !analysisAsin) return;
    const primaryLinks = activeSubjectKeywordIds;
    const link = orderedKeywords[index];
    if (!link) return;
    const pIdx = primaryLinks.indexOf(link.keyword.id);
    const pTarget = pIdx + delta;
    if (pIdx < 0 || pTarget < 0 || pTarget >= primaryLinks.length) return;
    const next = [...primaryLinks];
    [next[pIdx], next[pTarget]] = [next[pTarget], next[pIdx]];
    setActionError('');
    try {
      await mutations.reorderKeywords.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        subjectAsin: analysisAsin,
        keywordIds: next
      });
    } catch (err) {
      handleMutationError(err);
    }
  }

  async function handleRemoveKeyword(keywordId: string) {
    if (!detail) return;
    const targetAsin = activeSubject?.asin || detail.product.asin;
    setActionError('');
    try {
      await mutations.removeKeyword.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        keywordId,
        subjectAsin: targetAsin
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
      ...(detail.warnings || []).filter(
        (w) => !['missing_target_price', 'missing_competitor_price'].includes(w)
      ),
      ...(comparison?.warnings || [])
    ]);
    return Array.from(set);
  }, [detail, comparison]);

  const [monthlySyncingKey, setMonthlySyncingKey] = useState('');
  const productBusy = Boolean(amazonFetchingAsin || monthlySyncingKey);
  const fetchingProduct = (asin: string) =>
    amazonFetchingAsin === asin || monthlySyncingKey === 'product_monthly:' + asin;
  function chooseProductSource(asin: string) {
    if (!productBusy && asin) setSourceAsin(asin);
  }

  async function handleFetchAmazonProduct(asin: string) {
    if (!detail) return;
    setActionError('');
    setActionNotice('');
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
        setActionError(err.message, err.actionUrl);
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
    setActionError('');
    setActionNotice('');
    let batches: string[];
    let pageUrl: string;
    let clientSource: string;
    let captureWarnings: string[];
    try {
      const captured = await fetchSellerSpriteReviewsViaExtension(
        params.asin,
        params.marketplace,
        params.page ?? 1
      );
      batches = (
        captured.pageHtmlBatches?.length ? captured.pageHtmlBatches : [captured.pageHtml]
      ).filter((html) => html && html.trim().length > 0);
      pageUrl = captured.pageUrl;
      clientSource = captured.clientSource;
      captureWarnings = captured.warnings ?? [];
    } catch (err) {
      if (err instanceof ExtensionBridgeError && err.actionUrl) {
        setActionError(err.message, err.actionUrl);
      }
      throw err;
    }

    if (!batches.length) throw new Error('没有可导入的评论内容，请重新采集。');
    if (batches.length === 1) {
      return mutations.fetchReviewsFromAmazon.mutateAsync({
        ...request,
        pageHtml: batches[0] || '',
        pageUrl,
        clientSource
      });
    }

    let merged: Awaited<ReturnType<typeof mutations.fetchReviewsFromAmazon.mutateAsync>> | null =
      null;
    const warningSet = new Set<string>(captureWarnings);
    let skippedDiffCount = 0;

    for (let i = 0; i < batches.length; i++) {
      setActionNotice(`正在分批导入评论：第 ${i + 1}/${batches.length} 批…`);
      let res: Awaited<ReturnType<typeof mutations.fetchReviewsFromAmazon.mutateAsync>>;
      try {
        res = await mutations.fetchReviewsFromAmazon.mutateAsync({
          ...request,
          pageHtml: batches[i],
          pageUrl,
          clientSource
        });
      } catch (err) {
        setActionNotice('');
        const reason = err instanceof Error ? err.message : '导入失败';
        throw new Error(
          i > 0
            ? `已完成前 ${i}/${batches.length} 批评论导入，第 ${i + 1} 批失败：${reason}`
            : reason,
          { cause: err }
        );
      }

      for (const w of res.warnings || []) warningSet.add(w);

      if (!merged) {
        merged = {
          ...res,
          overwrittenManualReviews: [...(res.overwrittenManualReviews || [])],
          pendingDiffs: [...(res.pendingDiffs || [])],
          warnings: []
        };
      } else {
        merged.insertedCount += res.insertedCount || 0;
        merged.overwrittenManualCount += res.overwrittenManualCount || 0;
        merged.updatedScrapedCount += res.updatedScrapedCount || 0;
        merged.overwrittenManualReviews.push(...(res.overwrittenManualReviews || []));
        merged.hasNextPage = res.hasNextPage;
        merged.nextPage = res.nextPage;
        if (res.observedAt) merged.observedAt = res.observedAt;
        if (res.pendingDiffs?.length) {
          if (merged.pendingDiffs.length === 0) {
            merged.pendingDiffs = [...res.pendingDiffs];
            merged.confirmToken = res.confirmToken;
          } else {
            skippedDiffCount += res.pendingDiffs.length;
          }
        }
      }
    }

    setActionNotice('');
    if (skippedDiffCount > 0) {
      warningSet.add(
        `另有 ${skippedDiffCount} 条待确认差异分布在后续批次，请确认当前差异后重新同步以处理剩余差异。`
      );
    }
    return {
      ...merged!,
      warnings: Array.from(warningSet)
    };
  }

  function keywordSourceAsin(word: string) {
    const sources = detail?.keywords.find(
      (link) => link.keyword.text.trim().toLowerCase() === word.toLowerCase()
    )?.sourceAsins;
    const current = activeSubject?.asin || detail?.product.asin;
    return current && sources?.includes(current) ? current : sources?.[0] || current;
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
    setMonthlySyncingKey(syncKey);
    try {
      const asin = trimmed.toUpperCase();
      const profile =
        targetKind === 'product_monthly'
          ? (await lookupProducts([asin], marketplace)).get(asin)
          : undefined;
      const csvRes =
        targetKind === 'product_monthly'
          ? await fetchSellerSpriteProductMonthlyViaExtension(asin, marketplace)
          : await fetchSellerSpriteKeywordMonthlyViaExtension(
              trimmed,
              marketplace,
              keywordSourceAsin(trimmed)
            );
      if (
        targetKind === 'keyword_monthly' &&
        detail &&
        csvRes.coreKeywords &&
        csvRes.coreKeywords.length > 0 &&
        activeSubjectKeywordIds.length < MAX_RESEARCH_KEYWORDS
      ) {
        await handleBatchAttachKeywords(csvRes.coreKeywords.map((k) => k.keyword).join('\n'), {
          subjectAsin: activeSubject?.asin || detail.product.asin,
          silent: true
        });
      }
      if (targetKind === 'keyword_monthly') {
        const merged = mergeKeywordMonthlyCsvs([csvRes.csvText || '']);
        if (merged.keptRows === 0) {
          setActionError(`关键词「${trimmed}」在卖家精灵暂无有效（月搜索量 > 0）的月度趋势数据。`);
          return;
        }
        const generatedFile = new File([merged.csvText], csvRes.fileName, {
          type: 'text/csv;charset=utf-8'
        });
        onImportCsvFile?.(targetKind, generatedFile, undefined, undefined, csvRes.apiResponses);
      } else {
        const combined = productCsv(asin, csvRes.csvText, profile, csvRes.productData);
        if (!combined.rows) {
          setActionError(`卖家精灵未返回 ${asin} 的商品资料或月度销量。`);
          return;
        }
        if (!profile) setActionNotice('查竞品未返回该 ASIN 的资料，本次仅预览月度销量。');
        else if (!combined.months) setActionNotice('暂无月度销量，本次仅预览商品资料。');
        const generatedFile = new File([combined.csvText], csvRes.fileName, {
          type: 'text/csv;charset=utf-8'
        });
        onImportCsvFile?.(targetKind, generatedFile, undefined, undefined, csvRes.apiResponses);
      }
    } catch (err) {
      if (err instanceof ExtensionBridgeError) {
        setActionError(err.message, err.actionUrl);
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

    setBatchFetchOpen(false);
    setActionError('');
    setActionNotice('');
    setMonthlySyncingKey('keyword_monthly:__pool__');

    const rawCsvs: string[] = [];
    const coreKeywordsByAsin = new Map<string, string[]>();
    const coreKeywordsByParent = new Map<string, string[]>();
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
        // 同父体下已有成功拉到关键词的子体时跳过重复查询，但复用同父体反查词绑定回当前分析商品
        if (parentAsin && succeededParents.has(parentAsin)) {
          skippedSameParentAsins.push(asin);
          const shared = coreKeywordsByParent.get(parentAsin);
          if (shared && shared.length > 0) {
            coreKeywordsByAsin.set(asin, shared);
          }
          continue;
        }
        setActionNotice(`正在同步全池关键词趋势（${idx + 1}/${orderedSubjects.length}：${asin}）…`);
        try {
          const csvRes = await fetchSellerSpriteKeywordMonthlyViaExtension(asin, marketplace);
          if (csvRes.coreKeywords && csvRes.coreKeywords.length > 0) {
            const seenLower = new Set<string>();
            const subjectKws: string[] = [];
            for (const item of csvRes.coreKeywords) {
              const kw = item.keyword?.trim();
              const lower = kw?.toLowerCase() || '';
              if (kw && !seenLower.has(lower)) {
                seenLower.add(lower);
                subjectKws.push(kw);
              }
            }
            if (subjectKws.length > 0) {
              coreKeywordsByAsin.set(asin, subjectKws);
              if (parentAsin) {
                coreKeywordsByParent.set(parentAsin, subjectKws);
              }
            }
          }
          const single = mergeKeywordMonthlyCsvs([csvRes.csvText || '']);
          if (single.keptRows === 0) {
            emptyAsins.push(asin);
          } else {
            rawCsvs.push(csvRes.csvText);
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
            setActionError(err.message, err.actionUrl);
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

      if (coreKeywordsByAsin.size > 0) {
        let curVersion = detail.record.version;
        for (const [asin, kws] of coreKeywordsByAsin.entries()) {
          if (kws.length === 0) continue;
          const res = await handleBatchAttachKeywords(kws.join('\n'), {
            subjectAsin: asin,
            startVersion: curVersion,
            silent: true
          });
          if (res.version) {
            curVersion = res.version;
          }
        }
      }

      const merged = mergeKeywordMonthlyCsvs(rawCsvs);
      if (merged.keptRows > 0) {
        const mergedFile = new File(
          [merged.csvText],
          `research-pool-keywords-${detail.record.id}-${okAsins.length}asins.csv`,
          { type: 'text/csv;charset=utf-8' }
        );
        const extras: string[] = [];
        if (skippedSameParentAsins.length > 0) {
          extras.push(`同父体去重跳过 ${skippedSameParentAsins.length} 款`);
        }
        if (merged.droppedZeroRows > 0) {
          extras.push(`已过滤 ${merged.droppedZeroRows} 条月搜索量为 0 的行`);
        }
        if (merged.droppedDupRows > 0) {
          extras.push(`已去重 ${merged.droppedDupRows} 条重复月度行`);
        }
        if (emptyAsins.length > 0) {
          extras.push(`无数据跳过：${emptyAsins.join('、')}`);
        }
        setActionNotice(
          `已从 ${okAsins.length} 款商品同步 ${merged.keptRows} 条有效关键词月度趋势${extras.length > 0 ? `（${extras.join('；')}）` : ''}。`
        );
        onImportCsvFile?.('keyword_monthly', mergedFile);
      } else if (!abortedByAuth) {
        setActionError(
          `全部 ${orderedSubjects.length} 款商品均未在卖家精灵读取到有效（月搜索量 > 0）的关键词月度趋势${lastErrorMessage ? `：${lastErrorMessage}` : ''}。`,
          lastActionUrl || undefined
        );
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

    setBatchFetchOpen(false);
    setActionError('');
    setActionNotice('');
    setMonthlySyncingKey('keyword_monthly:__pending__');

    const rawCsvs: string[] = [];
    const collectedApiResponses: import('@/lib/extension-bridge').ExtensionApiResponseCapture[] =
      [];
    const okWords: string[] = [];
    const emptyWords: string[] = [];
    let abortedByAuth = false;

    try {
      for (let i = 0; i < pendingKeywords.length; i++) {
        const kw = pendingKeywords[i];
        setActionNotice(`正在同步待补齐关键词（${i + 1}/${pendingKeywords.length}：${kw}）…`);
        try {
          const csvRes = await fetchSellerSpriteKeywordMonthlyViaExtension(
            kw,
            marketplace,
            keywordSourceAsin(kw)
          );
          if (csvRes.apiResponses?.length) {
            collectedApiResponses.push(...csvRes.apiResponses);
          }
          const single = mergeKeywordMonthlyCsvs([csvRes.csvText || '']);
          if (single.keptRows === 0) {
            emptyWords.push(kw);
          } else {
            rawCsvs.push(csvRes.csvText);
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
            setActionError(err.message, err.actionUrl);
            break;
          }
          emptyWords.push(kw);
        }
        if (i < pendingKeywords.length - 1) {
          await new Promise((r) => window.setTimeout(r, 1200));
        }
      }

      const merged = mergeKeywordMonthlyCsvs(rawCsvs);
      if (merged.keptRows > 0) {
        const mergedFile = new File(
          [merged.csvText],
          `research-pending-keywords-${detail.record.id}-${okWords.length}kws.csv`,
          { type: 'text/csv;charset=utf-8' }
        );
        setActionNotice(
          emptyWords.length > 0
            ? `已同步 ${okWords.length}/${pendingKeywords.length} 个关键词（${merged.keptRows} 条有效月度数据，无数据已跳过：${emptyWords.join('、')}）。`
            : `已同步全部 ${okWords.length} 个待补齐关键词（${merged.keptRows} 条有效月度数据）。`
        );
        onImportCsvFile?.(
          'keyword_monthly',
          mergedFile,
          undefined,
          undefined,
          collectedApiResponses.length > 0 ? collectedApiResponses : undefined
        );
      } else if (!abortedByAuth) {
        setActionError(
          `待补齐关键词（${pendingKeywords.join('、')}）在卖家精灵均暂无有效月度趋势数据。`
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
    const counts = detail.counts;
    switch (key) {
      case 'keywords':
        return String(
          keywordsQuery.data
            ? detail.keywords.length
            : (counts?.keywordCount ?? detail.keywords.length)
        );
      case 'competitors':
        return String(visibleProductCount);
      case 'value_analysis': {
        const filled =
          ((detail.targetValueMetrics?.packQty ?? 0) > 0 ? 1 : 0) +
          detail.competitors.filter((c) => (c.valueMetrics?.packQty ?? 0) > 0).length;
        return filled > 0 ? String(filled) : null;
      }
      case 'reviews':
        if (activeLabelGroup)
          return reviewsQuery.data
            ? String(filteredReviewBuckets.reduce((n, b) => n + b.count, 0))
            : null;
        return String(reviewsQuery.data?.stats.totalCount ?? counts?.reviewInsightCount ?? 0);
      case 'profit':
        return String(
          costPlansQuery.data
            ? (detail.costPlans || []).length
            : (counts?.costPlanCount ?? (detail.costPlans || []).length)
        );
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
        if (e.target !== dialogRef.current) return;
        e.preventDefault();
        handleRequestClose();
      }}
      onPointerDown={(e) => {
        pressedOutsideRef.current = e.target === dialogRef.current && isPointerOutsideDialog(e);
      }}
      onPointerUp={(e) => {
        if (
          e.target === dialogRef.current &&
          pressedOutsideRef.current &&
          isPointerOutsideDialog(e)
        ) {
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
          {(() => {
            const headerAsin = activeSubject?.asin || detail?.record.targetAsin || '';
            const displayProduct = activeSubject?.product || detail?.product;
            const headerImageUrl =
              displayProduct?.imageUrl ||
              (!activeSubject || activeSubject.isPrimary ? detail?.upstream.imageUrl : undefined);
            const canBackfillTitle =
              Boolean(detail) &&
              !displayProduct?.titleZh?.trim() &&
              Boolean((displayProduct?.titleEn || displayProduct?.title || '').trim());
            const primaryTitle =
              displayProduct?.titleZh ||
              displayProduct?.title ||
              displayProduct?.titleEn ||
              headerAsin ||
              '加载中...';
            return (
              <div className='flex min-w-0 flex-1 items-start gap-3'>
                {headerAsin ? (
                  <ProductImagePreview
                    asin={headerAsin}
                    imageUrl={headerImageUrl}
                    title={primaryTitle}
                    size={56}
                    className='size-14 rounded-lg p-0.5'
                    triggerClassName='rounded-lg'
                    placeholderClassName='size-14 gap-1 rounded-lg'
                    placeholderLabel='无主图'
                    fallbackIconClassName='size-5'
                  />
                ) : null}
                <div className='min-w-0 flex-1'>
                  {detail ? (
                    <div className='mb-1 flex flex-wrap items-center gap-1.5'>
                      <span className='rounded bg-primary/10 px-1.5 py-0.5 text-[11px] font-semibold text-primary'>
                        市场
                      </span>
                      {editingMarketName ? (
                        <>
                          <input
                            aria-label='编辑市场名称'
                            type='text'
                            value={marketNameDraft}
                            onChange={(e) => setMarketNameDraft(e.target.value)}
                            maxLength={128}
                            placeholder='输入细分市场名称（如：毛巾市场）'
                            className='w-56 rounded border bg-background px-2 py-0.5 text-xs'
                            disabled={savingMarketName}
                          />
                          <Button
                            type='button'
                            size='xs'
                            disabled={savingMarketName}
                            onClick={async () => {
                              if (!detail) return;
                              setSavingMarketName(true);
                              try {
                                await manageResearch(detail.record, {
                                  action: 'rename',
                                  members: [],
                                  name: marketNameDraft.trim(),
                                  operationId: newOperationId()
                                });
                                setEditingMarketName(false);
                                await detailQuery.refetch();
                                void qc.invalidateQueries({
                                  queryKey: researchKeys.lists(session.workspaceId, marketplace)
                                });
                              } finally {
                                setSavingMarketName(false);
                              }
                            }}
                          >
                            保存
                          </Button>
                          <Button
                            type='button'
                            size='xs'
                            variant='ghost'
                            disabled={savingMarketName}
                            onClick={() => setEditingMarketName(false)}
                          >
                            取消
                          </Button>
                        </>
                      ) : (
                        <>
                          <span className='text-sm font-semibold text-foreground'>
                            {detail.record.name || detail.record.groupName || '未命名市场'}
                          </span>
                          {canWriteResearch && !detail.record.archived ? (
                            <Button
                              type='button'
                              size='xs'
                              variant='ghost'
                              className='h-6 px-1.5 text-[11px] text-muted-foreground hover:text-foreground'
                              onClick={() => {
                                setMarketNameDraft(
                                  detail.record.name || detail.record.groupName || ''
                                );
                                setEditingMarketName(true);
                              }}
                            >
                              {detail.record.name || detail.record.groupName
                                ? '重命名'
                                : '命名市场'}
                            </Button>
                          ) : null}
                        </>
                      )}
                    </div>
                  ) : null}
                  <div className='flex flex-wrap items-center gap-2'>
                    <h2 id={titleId} className='font-mono text-base font-semibold'>
                      {headerAsin || '加载中...'}
                    </h2>
                    {headerAsin ? <AsinTools asin={headerAsin} marketplace={marketplace} /> : null}
                    <SellerRegionBadge
                      sellerRegion={(activeSubject?.product || detail?.product)?.sellerRegion}
                      sellerName={(activeSubject?.product || detail?.product)?.sellerName}
                    />
                    <span
                      aria-live='polite'
                      className='text-xs font-medium text-blue-700 dark:text-blue-300'
                    >
                      当前分析商品<span className='sr-only'>{analysisAsin}</span>
                    </span>
                    {analysisOptions.length > 1 && activeSubject ? (
                      <div className='flex items-center gap-1.5'>
                        <select
                          aria-label='切换当前分析商品'
                          title='仅记住你在本浏览器中的选择，其他成员不受影响'
                          value={activeSubject.asin}
                          onChange={(e) => handleSelectSubject(e.target.value)}
                          className='max-w-[260px] rounded-md border bg-background px-2 py-0.5 text-xs font-medium text-foreground'
                        >
                          {analysisOptions.map((item) => (
                            <option key={item.asin} value={item.asin}>
                              {item.asin} · {item.roleLabel}
                              {item.product.priceMinor
                                ? ` · ${formatMinorUSD(item.product.priceMinor)}`
                                : ''}
                            </option>
                          ))}
                        </select>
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
                      <span className='text-[11px] text-muted-foreground'>
                        v{detail.record.version}
                      </span>
                    ) : null}
                  </div>
                  {(() => {
                    const zhTitle = displayProduct?.titleZh?.trim() || '';
                    const enTitle =
                      displayProduct?.titleEn?.trim() ||
                      (displayProduct?.title?.trim() && displayProduct.title.trim() !== zhTitle
                        ? displayProduct.title.trim()
                        : '');
                    return (
                      <>
                        <div className='mt-1 flex items-center gap-2'>
                          <p
                            lang={zhTitle ? 'zh-CN' : undefined}
                            className={cn(
                              'line-clamp-1 text-xs',
                              zhTitle ? 'text-foreground/90 font-medium' : 'text-muted-foreground'
                            )}
                            title={zhTitle || '暂无中文标题'}
                          >
                            {zhTitle || '-'}
                          </p>
                          {canBackfillTitle && detail ? (
                            <Button
                              type='button'
                              variant='outline'
                              size='xs'
                              disabled={mutations.translateContent.isPending}
                              onClick={() =>
                                void mutations.translateContent.mutateAsync({
                                  marketplace,
                                  researchId: detail.record.id,
                                  includeTitles: true,
                                  includeReviews: false
                                })
                              }
                              className='h-5 shrink-0 px-1.5 text-[10px]'
                            >
                              {mutations.translateContent.isPending ? (
                                <Icons.spinner className='size-2.5 animate-spin' />
                              ) : (
                                <Icons.sparkles className='size-2.5 text-amber-500' />
                              )}
                              翻译标题
                            </Button>
                          ) : null}
                        </div>
                        {enTitle ? (
                          <p
                            lang='en'
                            className='mt-0.5 line-clamp-1 text-[11px] text-muted-foreground'
                            title={enTitle}
                          >
                            {enTitle}
                          </p>
                        ) : null}
                      </>
                    );
                  })()}
                </div>
              </div>
            );
          })()}
          <div className='flex shrink-0 items-center gap-2'>
            {detail && activeSubject ? (
              <>
                <ExtensionSlot
                  slot='research-product-profile'
                  asin={activeSubject.asin}
                  marketplace={marketplace}
                  researchId={detail.record.id}
                  label='获取商品数据'
                  busy={fetchingProduct(activeSubject.asin)}
                  disabled={productBusy}
                  onAction={() => chooseProductSource(activeSubject.asin)}
                />
                {subjectPool.length > 1 ? (
                  <ExtensionSlot
                    slot='research-product-profile'
                    asin={detail.product.asin}
                    marketplace={marketplace}
                    researchId={detail.record.id}
                    label={`批量获取全池 (${subjectPool.length})`}
                    busy={false}
                    disabled={productBusy}
                    onAction={() => openBatchFetch('all')}
                  />
                ) : null}
              </>
            ) : null}
            <Button
              type='button'
              variant='ghost'
              size='icon-sm'
              onClick={handleRequestClose}
              aria-label='关闭调研详情'
              className='text-muted-foreground hover:text-foreground'
            >
              <Icons.close className='size-4' />
            </Button>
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
                const focusedKey = DETAIL_TABS.find(
                  (t) => tabRefs.current[t.key] === document.activeElement
                )?.key;
                const idx = DETAIL_TABS.findIndex((t) => t.key === (focusedKey ?? activeTab));
                if (idx < 0) return;
                let nextIdx: number | null = null;
                if (e.key === 'ArrowRight') {
                  nextIdx = (idx + 1) % DETAIL_TABS.length;
                } else if (e.key === 'ArrowLeft') {
                  nextIdx = (idx - 1 + DETAIL_TABS.length) % DETAIL_TABS.length;
                } else if (e.key === 'Home') {
                  nextIdx = 0;
                } else if (e.key === 'End') {
                  nextIdx = DETAIL_TABS.length - 1;
                }
                if (nextIdx !== null) {
                  e.preventDefault();
                  const nextBtn = tabRefs.current[DETAIL_TABS[nextIdx].key];
                  nextBtn?.scrollIntoView({ block: 'nearest', inline: 'nearest' });
                  nextBtn?.focus();
                }
              }}
            >
              {DETAIL_TABS.map((tab) => {
                const selected = activeTab === tab.key;
                const badge = tabBadge(tab.key);
                return (
                  // ui-guard-ignore: drawer navigation tab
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
              {actionErrorState || actionNotice || allWarnings.length > 0 ? (
                <div className='mb-5 space-y-3'>
                  {actionErrorState ? (
                    <div
                      role='alert'
                      className='flex flex-wrap items-center justify-between gap-2 rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive'
                    >
                      <div className='flex items-start gap-2'>
                        <Icons.alertCircle aria-hidden='true' className='mt-0.5 size-4 shrink-0' />
                        <span>{actionErrorState.message}</span>
                      </div>
                      <div className='flex items-center gap-1.5'>
                        {actionErrorState.actionUrl ? (
                          <Button
                            type='button'
                            variant='outline'
                            size='xs'
                            onClick={() =>
                              void openLoginTabViaExtension(actionErrorState.actionUrl!)
                            }
                            className='border-destructive/40 text-foreground'
                          >
                            前往登录 / 验证
                          </Button>
                        ) : null}
                        <Button
                          type='button'
                          variant='ghost'
                          size='xs'
                          aria-label='关闭错误提示'
                          onClick={() => setActionError('')}
                          className='min-h-6 min-w-6 px-1 text-destructive hover:bg-destructive/15 hover:text-destructive'
                        >
                          <Icons.close aria-hidden='true' className='size-3.5' />
                        </Button>
                      </div>
                    </div>
                  ) : null}
                  {actionNotice ? (
                    <div
                      role='status'
                      className='flex flex-wrap items-center justify-between gap-2 rounded-lg border border-emerald-500/40 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-700 dark:text-emerald-300'
                    >
                      <div className='flex items-start gap-2'>
                        <Icons.circleCheck className='mt-0.5 size-4 shrink-0' />
                        <span>{actionNotice}</span>
                      </div>
                      {(() => {
                        const pendingAdded = actionNoticeFetchAsins.filter((a) =>
                          missingCompetitorSummary.missingSet.has(a)
                        );
                        if (pendingAdded.length === 0) return null;
                        return (
                          <Button
                            type='button'
                            variant='outline'
                            size='xs'
                            onClick={() => {
                              setActionNoticeFetchAsins([]);
                              openBatchFetch('missing', {
                                targetAsins: pendingAdded,
                                scopeLabel: '刚添加的竞品'
                              });
                            }}
                            className='border-emerald-500/40 text-foreground'
                          >
                            立即补齐刚添加的 {pendingAdded.length} 个竞品
                          </Button>
                        );
                      })()}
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

              {hasSavedBatchTask && !batchFetchOpen ? (
                <div
                  role='status'
                  className='mb-5 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-primary/35 bg-primary/[0.04] px-3.5 py-2.5 text-xs'
                >
                  <span className='font-medium text-foreground'>
                    检测到本调研存在未完成的批量采集任务，可从上次中断步骤继续（已完成步骤将自动跳过）。
                  </span>
                  <div className='flex items-center gap-1.5'>
                    <Button type='button' size='xs' onClick={() => openBatchFetch('all')}>
                      恢复批量采集任务
                    </Button>
                    <Button
                      type='button'
                      variant='destructive'
                      size='xs'
                      onClick={() => {
                        deleteBatchFetchTask({
                          workspaceId: session.workspaceId,
                          userId: session.id,
                          marketplace,
                          researchId: detail.record.id
                        });
                        setHasSavedBatchTask(false);
                      }}
                    >
                      放弃任务
                    </Button>
                  </div>
                </div>
              ) : null}

              {batchFetchMounted ? (
                <ResearchBatchFetchPanel
                  open={batchFetchOpen}
                  preset={batchFetchPreset}
                  scopeLabel={batchFetchScopeLabel || undefined}
                  targetAsins={batchFetchTargetAsins.length > 0 ? batchFetchTargetAsins : undefined}
                  workspaceId={session.workspaceId}
                  userId={session.id}
                  marketplace={marketplace}
                  researchId={detail.record.id}
                  subjects={batchSubjects}
                  onProductBatchEnd={() => void mutations.refreshProductBatch()}
                  onFetchAmazonToBackend={(params) =>
                    mutations.fetchProductBatch.mutateAsync(params)
                  }
                  onConfirmAmazonDiffs={(params) =>
                    mutations.confirmAmazonProductDiffs.mutateAsync(params)
                  }
                  onImportMonthlyCsv={
                    onImportCsvFile
                      ? (file, onCommitted, lifecycle) =>
                          onImportCsvFile('product_monthly', file, onCommitted, lifecycle)
                      : undefined
                  }
                  onMonthlyImportCompleted={(count) => {
                    setActionNotice(`已导入 ${count} 款商品的卖家精灵数据。`);
                    setActionNoticeFetchAsins([]);
                  }}
                  onRefreshDetail={async () => {
                    await mutations.refreshProductBatch();
                  }}
                  onCheckImportBatchStatus={async (batchId) => {
                    try {
                      const preview = await getImportPreview(marketplace, batchId, 1, 1);
                      return preview.status || null;
                    } catch {
                      return null;
                    }
                  }}
                  onRemoveCompetitor={handleRemoveCompetitorStrict}
                  onReplaceCompetitor={handleReplaceCompetitor}
                  onClearScope={() => {
                    setBatchFetchTargetAsins([]);
                    setBatchFetchScopeLabel('');
                  }}
                  onTaskStateChange={setHasSavedBatchTask}
                  onClose={() => {
                    setBatchFetchOpen(false);
                    setBatchFetchTargetAsins([]);
                    setBatchFetchScopeLabel('');
                  }}
                />
              ) : null}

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

              {historyId ? (
                <Button type='button' size='sm' variant='outline' onClick={() => setHistoryId('')}>
                  返回原调研
                </Button>
              ) : null}
              <RoundGroups
                key={detail.record.id}
                detail={detail}
                activeGroupId={activeLabelGroup?.id || ''}
                onSelectGroup={supportsGroupFilter ? setActiveLabelGroupId : undefined}
                canWrite={canWriteResearch}
                history={setHistoryId}
                owner={ownerId || ''}
                setOwner={setOwner}
                benchmark={benchmark}
                setBenchmark={setBenchmark}
                refresh={async () => {
                  await qc.invalidateQueries({
                    queryKey: ['research', session.workspaceId, 'detail']
                  });
                }}
              />
              {/* Tab 1: Overview & Sales Trend */}
              <div
                role='tabpanel'
                aria-labelledby={`${tabBaseId}-tab-overview`}
                hidden={hiddenAttr('overview')}
              >
                {activeTab === 'overview'
                  ? (waitingFor(detailQuery) ?? (
                      <div className='space-y-5'>
                        {/* Section 1: Target & Upstream Summary */}
                        {(() => {
                          const currentProduct = activeSubject?.product || detail.product;
                          return (
                            <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
                              <div className='rounded-lg border p-3 text-xs'>
                                <div className='text-muted-foreground'>当前分析商品售价</div>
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
                                {(currentProduct.netWeightGrams ?? 0) > 0 ||
                                (currentProduct.grossWeightGrams ?? 0) > 0 ? (
                                  <div className='mt-1 text-[11px] text-muted-foreground'>
                                    净重{' '}
                                    {(currentProduct.netWeightGrams ?? 0) > 0
                                      ? `${currentProduct.netWeightGrams}g`
                                      : '缺失'}{' '}
                                    · 毛重{' '}
                                    {(currentProduct.grossWeightGrams ?? 0) > 0
                                      ? `${currentProduct.grossWeightGrams}g`
                                      : '缺失'}
                                    {(currentProduct.netWeightGrams ?? 0) > 0 &&
                                    (currentProduct.grossWeightGrams ?? 0) > 0 &&
                                    (currentProduct.grossWeightGrams as number) <
                                      (currentProduct.netWeightGrams as number) ? (
                                      <span className='ml-1 font-medium text-amber-600 dark:text-amber-400'>
                                        （毛重小于净重，请复核）
                                      </span>
                                    ) : null}
                                  </div>
                                ) : null}
                              </div>
                              <div className='rounded-lg border p-3 text-xs'>
                                <div className='text-muted-foreground'>上游初筛状态（只读）</div>
                                <div className='mt-1 text-base font-semibold'>
                                  {activeSubject?.upstream?.matched
                                    ? UPSTREAM_STATUS_LABELS[
                                        activeSubject?.upstream?.manualStatus || ''
                                      ] || '已关联初筛'
                                    : '未关联初筛'}
                                </div>
                                <div className='mt-1 text-[11px] text-muted-foreground'>
                                  <ParentAsinBadge parentAsin={currentProduct.parentAsin} />
                                </div>
                              </div>
                              <div className='rounded-lg border p-3 text-xs'>
                                <div className='text-muted-foreground'>上游毛利率 / 单件利润</div>
                                <div className='mt-1 text-base font-semibold'>
                                  {formatBpPercent(activeSubject?.upstream?.profitMarginBp)} /{' '}
                                  {formatMinorUSD(activeSubject?.upstream?.unitProfitMinor)}
                                </div>
                                <div className='mt-1 text-[11px] text-muted-foreground'>
                                  测算时间：
                                  {formatDateTimeShort(activeSubject?.upstream?.calculatedAt)}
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
                              <div className='inline-flex shrink-0 rounded-xl border border-border/60 bg-muted/60 p-1 text-xs'>
                                {([12, 24, 60] as const).map((r) => (
                                  // ui-guard-ignore: segmented chart range toggle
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

                          {countValidMonthlyPoints(activeSubject?.points || detail.points) === 0 ? (
                            <div className='rounded-lg border border-amber-500/35 bg-amber-500/10 px-3.5 py-2.5 text-xs text-amber-950 dark:text-amber-200'>
                              当前单子体{' '}
                              <span className='font-mono font-semibold'>
                                {activeSubject?.asin || detail.record.targetAsin}
                              </span>{' '}
                              暂无任何月度销量数据（可能尚未同步，或该子体在卖家精灵全无销量记录）。
                            </div>
                          ) : null}

                          <ResearchSalesComparisonChart
                            subjects={salesChartSubjects}
                            marketplace={marketplace}
                            activeAsin={activeSubject?.asin || detail.record.targetAsin}
                            endMonth={detail.endMonth}
                            range={chartRange}
                            launchDate={(activeSubject?.product || detail.product).launchDate}
                            yoyBp={(activeSubject?.stats12m || detail.stats12m).yoyBp}
                            peakValleyRatioBp={
                              chartRange === 24
                                ? (activeSubject?.stats24m || detail.stats24m).peakValleyRatioBp
                                : (activeSubject?.stats12m || detail.stats12m).peakValleyRatioBp
                            }
                            selectedAsins={comparedAsins}
                            onSelectedAsinsChange={handleSetComparedAsins}
                            onSelectSubject={handleSelectSubject}
                          />
                        </section>
                      </div>
                    ))
                  : null}
              </div>

              {/* Tab 2: Keywords */}
              <div
                role='tabpanel'
                aria-labelledby={`${tabBaseId}-tab-keywords`}
                hidden={hiddenAttr('keywords')}
              >
                {activeTab === 'keywords'
                  ? (waitingFor(detailQuery, keywordsQuery) ?? (
                      <div className='space-y-5'>
                        {/* Section 3: Keywords (max 5) */}
                        <section className='space-y-4 rounded-2xl border border-border/80 bg-card p-5 shadow-sm'>
                          <div className='flex flex-wrap items-center justify-between gap-2'>
                            <div className='flex flex-wrap items-center gap-2'>
                              <h3 className='text-base font-bold tracking-tight'>
                                {subjectPool.length > 1
                                  ? `核心关键词搜索趋势（全池 ${detail.keywords.length} 词 · 当前分析商品 ${activeSubjectKeywordIds.length} / ${MAX_RESEARCH_KEYWORDS}）`
                                  : `核心关键词搜索趋势（${detail.keywords.length} / ${MAX_RESEARCH_KEYWORDS}）`}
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
                                      detail.keywords.find((k) => k.points.length === 0)?.keyword
                                        .text || detail.product.asin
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
                                  disabled={activeSubjectKeywordIds.length >= MAX_RESEARCH_KEYWORDS}
                                  className='w-full rounded-md border bg-background px-2.5 py-1 text-xs'
                                />
                                {kwQuery.trim() &&
                                kwQuery.trim() === debouncedKwQuery.trim() &&
                                kwSearch.data ? (
                                  <div className='absolute right-0 left-0 z-20 mt-1 max-h-52 overflow-y-auto rounded-md border bg-popover p-1 shadow-lg'>
                                    {kwSearch.data.items.map((kw) => {
                                      const already = activeSubjectAllSet.has(kw.id);
                                      return (
                                        // ui-guard-ignore: keyword autocomplete option
                                        <button
                                          key={kw.id}
                                          type='button'
                                          disabled={already || mutations.attachKeyword.isPending}
                                          onClick={() => void handleAttachKeyword(kw.id)}
                                          className='flex w-full items-center justify-between rounded px-2 py-1.5 text-left text-xs hover:bg-muted disabled:opacity-50'
                                        >
                                          <span className='min-w-0 truncate'>
                                            <span lang='en' className='font-medium'>
                                              {kw.text}
                                            </span>
                                            {kw.textZh?.trim() ? (
                                              <span
                                                lang='zh-CN'
                                                className='ml-1.5 text-[11px] font-normal text-muted-foreground'
                                              >
                                                {kw.textZh.trim()}
                                              </span>
                                            ) : null}
                                          </span>
                                          <span className='ml-2 shrink-0 text-[11px] text-muted-foreground'>
                                            {already
                                              ? '当前分析商品已绑定'
                                              : kw.latestSearchVolume
                                                ? `搜 ${formatInteger(kw.latestSearchVolume)}`
                                                : '待导入数据 · 绑定'}
                                          </span>
                                        </button>
                                      );
                                    })}
                                    {!kwSearch.data.items.some(
                                      (k) =>
                                        k.text.trim().toLowerCase() === kwQuery.trim().toLowerCase()
                                    ) ? (
                                      // ui-guard-ignore: keyword autocomplete create option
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
                              <Button
                                type='button'
                                size='xs'
                                disabled={
                                  !kwQuery.trim() ||
                                  activeSubjectKeywordIds.length >= MAX_RESEARCH_KEYWORDS ||
                                  mutations.attachKeyword.isPending ||
                                  kwBatchBusy
                                }
                                onClick={() => void handleAttachKeyword(undefined, kwQuery)}
                              >
                                绑定
                              </Button>
                              <ExtensionSlot
                                slot='research-keyword-monthly'
                                keyword={
                                  kwQuery.trim() || activeSubject?.asin || detail.product.asin
                                }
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
                                    void handleSyncSellerSpriteMonthly(
                                      'keyword_monthly',
                                      kwQuery.trim()
                                    );
                                  } else {
                                    void handleSyncPoolKeywordMonthly();
                                  }
                                }}
                              />
                              <Button
                                type='button'
                                variant='outline'
                                size='xs'
                                disabled={
                                  activeSubjectKeywordIds.length >= MAX_RESEARCH_KEYWORDS ||
                                  kwBatchBusy
                                }
                                onClick={() => setKwBatchOpen((v) => !v)}
                              >
                                批量粘贴
                              </Button>
                              {(() => {
                                const untranslatedCount = detail.keywords.filter(
                                  (k) =>
                                    !k.keyword.textZh?.trim() && /[A-Za-z]/.test(k.keyword.text)
                                ).length;
                                if (untranslatedCount === 0) return null;
                                return (
                                  <Button
                                    type='button'
                                    variant='outline'
                                    size='xs'
                                    disabled={mutations.translateContent.isPending}
                                    onClick={async () => {
                                      setActionError('');
                                      setActionNotice('');
                                      setActionNoticeFetchAsins([]);
                                      try {
                                        const res = await mutations.translateContent.mutateAsync({
                                          marketplace,
                                          researchId: detail.record.id,
                                          includeTitles: false,
                                          includeReviews: false,
                                          includeKeywords: true
                                        });
                                        const count = res.translatedKeywordsCount ?? 0;
                                        if (count > 0) {
                                          setActionNotice(`已翻译 ${count} 个关键词。`);
                                          if (res.failedCount > 0) {
                                            setActionError(
                                              res.warnings?.[0] ||
                                                `有 ${res.failedCount} 个关键词翻译失败，请稍后重试。`
                                            );
                                          }
                                        } else if (res.failedCount > 0) {
                                          setActionError(
                                            res.warnings?.[0] ||
                                              `有 ${res.failedCount} 个关键词翻译失败，请稍后重试。`
                                          );
                                        } else {
                                          setActionNotice('当前关键词均已翻译或无需翻译。');
                                        }
                                      } catch (err) {
                                        setActionError(
                                          err instanceof Error ? err.message : '翻译关键词失败'
                                        );
                                      }
                                    }}
                                  >
                                    {mutations.translateContent.isPending ? (
                                      <Icons.spinner className='size-3 animate-spin' />
                                    ) : (
                                      <Icons.sparkles className='size-3 text-amber-500' />
                                    )}
                                    翻译关键词 ({untranslatedCount})
                                  </Button>
                                );
                              })()}
                            </div>
                          </div>

                          {kwBatchOpen ? (
                            <div className='space-y-2 rounded-md border bg-muted/30 p-3'>
                              <div className='flex items-center justify-between text-xs'>
                                <span className='font-medium'>
                                  批量绑定到 {activeSubject?.asin || detail.product.asin}
                                  （每行一个或逗号分隔，还可绑定{' '}
                                  {Math.max(
                                    0,
                                    MAX_RESEARCH_KEYWORDS - activeSubjectKeywordIds.length
                                  )}{' '}
                                  个）
                                </span>
                                <Button
                                  type='button'
                                  variant='ghost'
                                  size='xs'
                                  onClick={() => setKwBatchOpen(false)}
                                  className='h-auto px-1.5 py-0.5 text-muted-foreground hover:text-foreground'
                                >
                                  收起
                                </Button>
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
                                <Button
                                  type='button'
                                  variant='outline'
                                  size='xs'
                                  disabled={kwBatchBusy}
                                  onClick={() => {
                                    setKwBatchText('');
                                    setKwBatchOpen(false);
                                  }}
                                >
                                  取消
                                </Button>
                                <Button
                                  type='button'
                                  size='xs'
                                  disabled={!kwBatchText.trim() || kwBatchBusy}
                                  onClick={() => void handleBatchAttachKeywords(kwBatchText)}
                                >
                                  {kwBatchBusy ? (
                                    <Icons.spinner className='size-3 animate-spin' />
                                  ) : null}
                                  一键批量绑定
                                </Button>
                              </div>
                            </div>
                          ) : null}

                          <KeywordTrendChart
                            keywords={orderedKeywords}
                            endMonth={detail.endMonth}
                            months={chartRange}
                            busy={false}
                            visibleKeywordIds={effectiveVisibleKeywordIds}
                            highlightedKeywordIds={activeSubjectHighlightSet}
                            activeSubjectAsin={activeSubject?.asin}
                            hasPoolSubjects={subjectPool.length > 1}
                            onShowOnlySubject={handleShowOnlySubjectKeywords}
                            onShowAllKeywords={handleShowAllPoolKeywords}
                            onToggleVisible={(id, next) => handleToggleKeywordVisible(id, next)}
                          />

                          {detail.keywords.length > 0 ? (
                            <div
                              tabIndex={0}
                              role='region'
                              aria-labelledby={`${tabBaseId}-keywords-table-caption`}
                              className='overflow-x-auto rounded-xl border focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary'
                            >
                              <table className='w-full min-w-[700px] text-left text-xs'>
                                <caption
                                  id={`${tabBaseId}-keywords-table-caption`}
                                  className='sr-only'
                                >
                                  核心关键词搜索量与曲线管理
                                </caption>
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
                                      <th
                                        key={title}
                                        scope='col'
                                        className='px-3 py-2.5 font-medium'
                                      >
                                        {title}
                                      </th>
                                    ))}
                                  </tr>
                                </thead>
                                <tbody className='divide-y'>
                                  {orderedKeywords.map((link, idx) => {
                                    const isVisible = effectiveVisibleKeywordIds.has(
                                      link.keyword.id
                                    );
                                    const isHighlighted = activeSubjectHighlightSet.has(
                                      link.keyword.id
                                    );
                                    const belongsToActiveSubject = activeSubjectAllSet.has(
                                      link.keyword.id
                                    );
                                    const primaryIds = activeSubjectKeywordIds;
                                    const primaryIdx = primaryIds.indexOf(link.keyword.id);
                                    const sourceAsins = link.sourceAsins || [];
                                    const recent = link.points.filter(
                                      (p) =>
                                        p.month <= detail.endMonth &&
                                        buildMonthSlots(detail.endMonth, 12).includes(p.month) &&
                                        p.searchVolume !== undefined
                                    );
                                    const average = recent.length
                                      ? Math.round(
                                          recent.reduce(
                                            (sum, p) => sum + Number(p.searchVolume),
                                            0
                                          ) / recent.length
                                        )
                                      : undefined;
                                    return (
                                      <tr
                                        key={link.keyword.id}
                                        className={cn(
                                          'hover:bg-muted/25',
                                          isHighlighted &&
                                            'bg-primary/[0.04] dark:bg-primary/[0.08]',
                                          !isVisible && !isHighlighted && 'text-muted-foreground'
                                        )}
                                      >
                                        <td className='px-3 py-3 font-mono text-muted-foreground'>
                                          #{idx + 1}
                                        </td>
                                        <th scope='row' className='px-3 py-3 font-medium'>
                                          <div className='flex flex-wrap items-center gap-1.5'>
                                            <span className='inline-flex items-center gap-2'>
                                              <span
                                                className='size-2.5 shrink-0 rounded-full'
                                                style={{
                                                  backgroundColor:
                                                    KEYWORD_COLORS[idx % KEYWORD_COLORS.length]
                                                }}
                                              />
                                              <span lang='en'>{link.keyword.text}</span>
                                            </span>
                                            {link.keyword.textZh?.trim() ? (
                                              <span
                                                lang='zh-CN'
                                                className='text-[11px] font-normal text-muted-foreground'
                                              >
                                                {link.keyword.textZh.trim()}
                                              </span>
                                            ) : null}
                                            {isHighlighted && subjectPool.length > 1 ? (
                                              <span className='inline-flex items-center rounded bg-primary/15 px-1.5 py-0.5 text-[10px] font-semibold text-primary'>
                                                当前分析商品
                                              </span>
                                            ) : null}
                                          </div>
                                          <div className='mt-1 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[10px] font-normal text-muted-foreground'>
                                            <span>
                                              {link.points.length
                                                ? '已有 ' + link.points.length + ' 个月数据'
                                                : '待导入月度数据'}
                                            </span>
                                            {subjectPool.length > 1 && sourceAsins.length > 0 ? (
                                              <span>
                                                ·{' '}
                                                {sourceAsins.length > 1
                                                  ? `${sourceAsins.length} 款商品共用`
                                                  : `归属 ${sourceAsins[0]}`}
                                              </span>
                                            ) : null}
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
                                            <Button
                                              type='button'
                                              variant='outline'
                                              size='xs'
                                              aria-pressed={isVisible}
                                              aria-label={`${isVisible ? '隐藏' : '显示'}关键词 ${link.keyword.text} 曲线`}
                                              onClick={() =>
                                                handleToggleKeywordVisible(
                                                  link.keyword.id,
                                                  !isVisible
                                                )
                                              }
                                              className='text-[11px]'
                                            >
                                              {isVisible ? '已显示' : '已隐藏'}
                                            </Button>
                                            {primaryIdx >= 0 ? (
                                              <>
                                                <Button
                                                  type='button'
                                                  variant='outline'
                                                  size='icon-xs'
                                                  aria-label={'上移关键词 ' + link.keyword.text}
                                                  disabled={
                                                    primaryIdx === 0 ||
                                                    mutations.reorderKeywords.isPending
                                                  }
                                                  onClick={() => void handleMoveKeyword(idx, -1)}
                                                >
                                                  ↑
                                                </Button>
                                                <Button
                                                  type='button'
                                                  variant='outline'
                                                  size='icon-xs'
                                                  aria-label={'下移关键词 ' + link.keyword.text}
                                                  disabled={
                                                    primaryIdx === primaryIds.length - 1 ||
                                                    mutations.reorderKeywords.isPending
                                                  }
                                                  onClick={() => void handleMoveKeyword(idx, 1)}
                                                >
                                                  ↓
                                                </Button>
                                              </>
                                            ) : null}
                                            {belongsToActiveSubject ? (
                                              <Button
                                                type='button'
                                                variant='ghost'
                                                size='xs'
                                                aria-label={`从当前分析商品移除关键词 ${link.keyword.text}`}
                                                disabled={mutations.removeKeyword.isPending}
                                                onClick={() =>
                                                  void handleRemoveKeyword(link.keyword.id)
                                                }
                                                className='text-[11px] text-destructive hover:bg-destructive/10 hover:text-destructive'
                                              >
                                                移除
                                              </Button>
                                            ) : null}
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
                    ))
                  : null}
              </div>

              {/* Tab 3: Competitors */}
              <div
                role='tabpanel'
                aria-labelledby={`${tabBaseId}-tab-competitors`}
                hidden={hiddenAttr('competitors')}
              >
                {activeTab === 'competitors'
                  ? (waitingFor(detailQuery) ?? (
                      <div className='space-y-4'>
                        {/* Sub-view switcher + New Entry filters */}
                        <div className='flex flex-wrap items-center justify-between gap-3'>
                          <div
                            role='tablist'
                            tabIndex={-1}
                            aria-label='竞品分析视图切换'
                            onKeyDown={(e) => {
                              if (
                                e.key !== 'ArrowLeft' &&
                                e.key !== 'ArrowRight' &&
                                e.key !== 'Home' &&
                                e.key !== 'End'
                              ) {
                                return;
                              }
                              e.preventDefault();
                              const next: 'table' | 'new_entry' =
                                e.key === 'Home'
                                  ? 'table'
                                  : e.key === 'End'
                                    ? 'new_entry'
                                    : competitorSubView === 'table'
                                      ? 'new_entry'
                                      : 'table';
                              setCompetitorSubView(next);
                              compSubTabRefs.current[next]?.focus();
                            }}
                            className='inline-flex items-center rounded-lg border bg-muted/60 p-0.5'
                          >
                            <button
                              ref={(el) => {
                                compSubTabRefs.current.table = el;
                              }}
                              id={`${tabBaseId}-comp-subtab-table`}
                              type='button'
                              role='tab'
                              aria-selected={competitorSubView === 'table'}
                              tabIndex={competitorSubView === 'table' ? 0 : -1}
                              onClick={() => setCompetitorSubView('table')}
                              className={cn(
                                'inline-flex items-center gap-1 rounded-md border px-3 py-1.5 text-xs font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/50',
                                competitorSubView === 'table'
                                  ? 'border-border/80 bg-background text-primary shadow-xs'
                                  : 'border-transparent text-muted-foreground hover:text-foreground'
                              )}
                            >
                              <span>竞品对比</span>
                              <span className='tabular-nums'>· {visibleProductCount}</span>
                            </button>
                            <button
                              ref={(el) => {
                                compSubTabRefs.current.new_entry = el;
                              }}
                              id={`${tabBaseId}-comp-subtab-new-entry`}
                              type='button'
                              role='tab'
                              aria-selected={competitorSubView === 'new_entry'}
                              tabIndex={competitorSubView === 'new_entry' ? 0 : -1}
                              onClick={() => setCompetitorSubView('new_entry')}
                              className={cn(
                                'inline-flex items-center rounded-md border px-3 py-1.5 text-xs font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/50',
                                competitorSubView === 'new_entry'
                                  ? 'border-border/80 bg-background text-primary shadow-xs'
                                  : 'border-transparent text-muted-foreground hover:text-foreground'
                              )}
                            >
                              新品进入机会
                            </button>
                          </div>

                          {competitorSubView === 'new_entry' ? (
                            <NewEntryFilterControls
                              maxAgeMonths={newEntryMaxAgeMonths}
                              salesTargetInput={newEntrySalesTargetInput}
                              onChangeMaxAgeMonths={(m) => setNewEntryMaxAgeMonths(m)}
                              onChangeSalesTargetInput={(raw) => {
                                setNewEntrySalesTargetInput(raw);
                                const parsed = Number(raw);
                                if (Number.isFinite(parsed) && parsed >= 1) {
                                  setNewEntrySalesTarget(Math.round(parsed));
                                }
                              }}
                              onBlurSalesTargetInput={() => {
                                const parsed = Number(newEntrySalesTargetInput);
                                const safe =
                                  Number.isFinite(parsed) && parsed >= 1
                                    ? Math.round(parsed)
                                    : DEFAULT_SALES_TARGET;
                                setNewEntrySalesTarget(safe);
                                setNewEntrySalesTargetInput(String(safe));
                              }}
                              onReset={() => {
                                setNewEntryMaxAgeMonths(DEFAULT_MAX_AGE_MONTHS);
                                setNewEntrySalesTarget(DEFAULT_SALES_TARGET);
                                setNewEntrySalesTargetInput(String(DEFAULT_SALES_TARGET));
                              }}
                              isDefault={
                                newEntryMaxAgeMonths === DEFAULT_MAX_AGE_MONTHS &&
                                newEntrySalesTarget === DEFAULT_SALES_TARGET
                              }
                            />
                          ) : null}
                        </div>

                        {competitorSubView === 'new_entry' ? (
                          <div
                            role='tabpanel'
                            aria-labelledby={`${tabBaseId}-comp-subtab-new-entry`}
                          >
                            <ResearchNewEntryOpportunityPanel
                              competitors={filteredCompetitorsForGroup}
                              marketplace={marketplace}
                              endMonth={detail.endMonth}
                              maxAgeMonths={newEntryMaxAgeMonths}
                              salesTarget={newEntrySalesTarget}
                              onExpandMaxAgeMonths={(next) => setNewEntryMaxAgeMonths(next)}
                              onSwitchToCompetitorTable={() => setCompetitorSubView('table')}
                              onBackfillMissingLaunchDate={(asins) =>
                                openBatchFetch('missing', {
                                  targetAsins: asins,
                                  scopeLabel: '缺失上架日期竞品'
                                })
                              }
                              onViewTrend={(asin) => {
                                handleSelectSubject(asin);
                                selectTab('overview');
                              }}
                            />
                          </div>
                        ) : (
                          <div
                            role='tabpanel'
                            aria-labelledby={`${tabBaseId}-comp-subtab-table`}
                            className='space-y-5'
                          >
                            {detail.record.groupMembers && detail.record.groupMembers.length > 1 ? (
                              <div className='flex flex-wrap items-center justify-between gap-3 rounded-lg border bg-muted/30 px-4 py-3 text-xs'>
                                <div className='min-w-0 space-y-0.5'>
                                  <div className='flex flex-wrap items-center gap-2'>
                                    <span className='rounded bg-primary px-1.5 py-0.5 text-[11px] font-medium text-primary-foreground'>
                                      合并调研组
                                    </span>
                                    <span className='font-semibold text-foreground'>
                                      {detail.record.groupName || '合并调研'}
                                    </span>
                                    <span className='text-muted-foreground'>
                                      共 {detail.record.groupMembers.length} 款（
                                      {detail.record.groupMembers.map((m) => m.asin).join('、')}）
                                    </span>
                                  </div>
                                  <p className='text-[11px] text-muted-foreground'>
                                    合并成员已自动并入下方竞品对比池共同分析，保存结论会同步全组。
                                  </p>
                                </div>
                                {canWriteResearch ? (
                                  <Button
                                    type='button'
                                    variant='outline'
                                    size='xs'
                                    onClick={() => setSplitDialogOpen(true)}
                                  >
                                    拆分调研
                                  </Button>
                                ) : null}
                              </div>
                            ) : null}

                            {/* Section 4: Competitors (max 50) */}
                            <section className='space-y-3 rounded-lg border p-4'>
                              <div className='flex flex-wrap items-center justify-between gap-2'>
                                <div>
                                  <h3 className='text-sm font-semibold'>
                                    竞品对比（
                                    {activeLabelGroup
                                      ? `分组「${activeLabelGroup.name}」：${(targetIncludedInActiveGroup ? 1 : 0) + filteredCompetitorsForGroup.length} 款`
                                      : `${detail.competitors.length} / 50`}
                                    {competitorGroups.length < filteredCompetitorsForGroup.length
                                      ? ` · 同父体折叠后 ${competitorGroups.length} 组`
                                      : ''}
                                    ）
                                  </h3>
                                  <div className='mt-0.5 text-xs text-muted-foreground'>
                                    <span title='勾选的商品均可参与计算，仅统计 90 天内同币种的有效正价格'>
                                      选中商品均价：
                                      {formatMinorUSD(comparison?.competitorAvgPriceMinor)}
                                      （有效价格样本 {comparison?.effectivePriceCount ?? 0}） ·
                                      价格差：
                                      {formatBpPercent(comparison?.priceGapBp, true)}
                                    </span>
                                  </div>
                                </div>
                                <div className='flex flex-wrap items-center gap-1.5'>
                                  <Button
                                    variant='outline'
                                    type='button'
                                    size='xs'
                                    disabled={
                                      mutations.batchSetCompetitors.isPending ||
                                      detail.competitors.length >= 50
                                    }
                                    onClick={() => setCompPickerOpen(true)}
                                    className='inline-flex items-center gap-1 rounded-md border border-primary/40 bg-primary/10 px-2.5 py-1 text-xs font-medium text-primary hover:bg-primary/15 disabled:opacity-50'
                                  >
                                    <Icons.search className='size-3.5' />
                                    从商品库挑选
                                  </Button>
                                  {canWriteResearch && detail.competitors.length > 0 ? (
                                    <Button
                                      variant='outline'
                                      type='button'
                                      size='xs'
                                      disabled={mutations.cleanupCompetitors.isPending}
                                      onClick={() => {
                                        setCompCleanupError('');
                                        setCompCleanupOpen(true);
                                      }}
                                      className='inline-flex items-center gap-1.5 text-xs text-amber-700 hover:text-amber-800 dark:text-amber-400'
                                    >
                                      <span>清理低体量竞品</span>
                                      {lowScaleCandidateCount > 0 ? (
                                        <span className='rounded-full bg-amber-500/15 px-1.5 py-0.5 font-mono text-[11px] font-semibold'>
                                          {lowScaleCandidateCount}
                                        </span>
                                      ) : null}
                                    </Button>
                                  ) : null}
                                  <input
                                    type='text'
                                    aria-label='竞品 ASIN（支持回车添加或粘贴多个 ASIN）'
                                    autoCorrect='off'
                                    autoCapitalize='none'
                                    spellCheck={false}
                                    enterKeyHint='done'
                                    value={compAsin}
                                    onChange={(e) => setCompAsin(e.target.value)}
                                    onKeyDown={(e) => {
                                      if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                                        e.preventDefault();
                                        void handleAddCompetitor();
                                      }
                                    }}
                                    onPaste={(e) => {
                                      const pasted = e.clipboardData.getData('text');
                                      if (
                                        /[\r\n,，;；\s]/.test(pasted.trim()) &&
                                        tryStageBatchCompetitorAsins(pasted)
                                      ) {
                                        e.preventDefault();
                                      }
                                    }}
                                    placeholder='输入 ASIN 回车，或粘贴多个…'
                                    className='w-48 rounded-md border bg-background px-2 py-1 font-mono text-xs'
                                  />
                                  <select
                                    aria-label='竞品角色'
                                    value={compRole}
                                    onChange={(e) => {
                                      const nextRole = e.target.value as CompetitorRole;
                                      setCompRole(nextRole);
                                      if (nextRole === 'ROLE_SIBLING') {
                                        setCompBatchIncludeAvg(false);
                                      }
                                    }}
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
                                      mutations.setCompetitor.isPending ||
                                      mutations.batchSetCompetitors.isPending ||
                                      (!detail.record.groupMembers?.length &&
                                        detail.competitors.length >= MAX_COMPETITORS)
                                    }
                                    onClick={() => void handleAddCompetitor()}
                                    className='rounded-md bg-primary px-2.5 py-1 text-xs font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50'
                                  >
                                    添加
                                  </button>
                                </div>
                              </div>

                              {/* 批量粘贴多 ASIN 预览确认条 */}
                              {compBatchDraft.length > 0 ? (
                                <div
                                  role='region'
                                  aria-label='批量粘贴竞品预览'
                                  className='space-y-2.5 rounded-lg border border-primary/35 bg-primary/[0.04] p-3 text-xs'
                                >
                                  <div className='flex flex-wrap items-center justify-between gap-2'>
                                    <div className='flex flex-wrap items-center gap-2'>
                                      <span className='font-semibold text-foreground'>
                                        已识别 {compBatchDraft.length} 个新竞品 ASIN
                                      </span>
                                      {(() => {
                                        const remaining = Math.max(
                                          0,
                                          detail.record.groupMembers?.length
                                            ? MAX_COMPETITORS
                                            : MAX_COMPETITORS - detail.competitors.length
                                        );
                                        if (compBatchDraft.length > remaining) {
                                          return (
                                            <span className='rounded bg-amber-500/15 px-1.5 py-0.5 text-[11px] font-medium text-amber-700 dark:text-amber-300'>
                                              剩余容量 {remaining} 个，确认后仅添加前 {remaining} 个
                                            </span>
                                          );
                                        }
                                        return null;
                                      })()}
                                      {compBatchMeta &&
                                      (compBatchMeta.skippedExisting > 0 ||
                                        compBatchMeta.skippedTarget ||
                                        compBatchMeta.invalidTokens.length > 0) ? (
                                        <span className='text-[11px] text-muted-foreground'>
                                          {[
                                            compBatchMeta.skippedExisting > 0
                                              ? `已跳过 ${compBatchMeta.skippedExisting} 个已存在`
                                              : '',
                                            compBatchMeta.skippedTarget
                                              ? '已跳过已在样本池的商品'
                                              : '',
                                            compBatchMeta.invalidTokens.length > 0
                                              ? `忽略 ${compBatchMeta.invalidTokens.length} 个无效格式`
                                              : ''
                                          ]
                                            .filter(Boolean)
                                            .join(' · ')}
                                        </span>
                                      ) : null}
                                    </div>
                                    <div className='flex flex-wrap items-center gap-2'>
                                      <label className='inline-flex cursor-pointer items-center gap-1.5 text-[11px] text-muted-foreground'>
                                        <input
                                          type='checkbox'
                                          aria-label='批量粘贴竞品默认纳入均价'
                                          className='size-3.5 accent-primary'
                                          checked={
                                            compRole !== 'ROLE_SIBLING' && compBatchIncludeAvg
                                          }
                                          disabled={compRole === 'ROLE_SIBLING'}
                                          onChange={(e) => setCompBatchIncludeAvg(e.target.checked)}
                                        />
                                        <span>纳入均价</span>
                                      </label>
                                      <button
                                        type='button'
                                        disabled={mutations.batchSetCompetitors.isPending}
                                        onClick={() => {
                                          setCompBatchDraft([]);
                                          setCompBatchMeta(null);
                                        }}
                                        className='rounded-md border bg-background px-2.5 py-1 text-xs text-muted-foreground hover:bg-muted hover:text-foreground disabled:opacity-50'
                                      >
                                        取消
                                      </button>
                                      <button
                                        type='button'
                                        disabled={
                                          mutations.batchSetCompetitors.isPending ||
                                          (!detail.record.groupMembers?.length &&
                                            detail.competitors.length >= MAX_COMPETITORS)
                                        }
                                        onClick={() => void handleConfirmBatchPasteCompetitors()}
                                        className='rounded-md bg-primary px-3 py-1 text-xs font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50'
                                      >
                                        {mutations.batchSetCompetitors.isPending
                                          ? '正在导入…'
                                          : `确认批量添加 (${Math.min(compBatchDraft.length, Math.max(0, detail.record.groupMembers?.length ? MAX_COMPETITORS : MAX_COMPETITORS - detail.competitors.length))})`}
                                      </button>
                                    </div>
                                  </div>
                                  <div className='flex flex-wrap gap-1.5'>
                                    {compBatchDraft.map((asin) => (
                                      <span
                                        key={asin}
                                        className='inline-flex items-center gap-1 rounded border bg-background px-2 py-0.5 font-mono text-[11px]'
                                      >
                                        <span>{asin}</span>
                                        <button
                                          type='button'
                                          aria-label={`移除待导入竞品 ${asin}`}
                                          disabled={mutations.batchSetCompetitors.isPending}
                                          onClick={() =>
                                            setCompBatchDraft((prev) =>
                                              prev.filter((item) => item !== asin)
                                            )
                                          }
                                          className='text-muted-foreground hover:text-destructive'
                                        >
                                          ×
                                        </button>
                                      </span>
                                    ))}
                                  </div>
                                </div>
                              ) : null}

                              {/* 缺失数据就地补齐引导条 */}
                              {missingCompetitorSummary.asins.length > 0 ? (
                                <div
                                  role='status'
                                  className='flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-500/35 bg-amber-500/10 px-3 py-2 text-xs text-amber-950 dark:text-amber-200'
                                >
                                  <div className='flex items-start gap-2'>
                                    <Icons.warning className='mt-0.5 size-3.5 shrink-0' />
                                    <span>
                                      当前有{' '}
                                      <strong className='font-semibold'>
                                        {missingCompetitorSummary.asins.length}
                                      </strong>{' '}
                                      款竞品数据不完整（
                                      {[
                                        missingCompetitorSummary.missingProfileCount > 0
                                          ? `${missingCompetitorSummary.missingProfileCount} 款缺售价/基础资料`
                                          : '',
                                        missingCompetitorSummary.missingMonthlyCount > 0
                                          ? `${missingCompetitorSummary.missingMonthlyCount} 款月度销量不足 6 期`
                                          : ''
                                      ]
                                        .filter(Boolean)
                                        .join(' · ')}
                                      ），补齐后将自动重算均价与价格差。
                                    </span>
                                  </div>
                                  <button
                                    type='button'
                                    onClick={() =>
                                      openBatchFetch('missing', {
                                        targetAsins: missingCompetitorSummary.asins,
                                        scopeLabel: '缺失数据竞品'
                                      })
                                    }
                                    className='shrink-0 rounded-md bg-primary px-2.5 py-1 text-xs font-medium text-primary-foreground hover:bg-primary/90'
                                  >
                                    一键补齐缺失竞品 ({missingCompetitorSummary.asins.length})
                                  </button>
                                </div>
                              ) : null}

                              <p role='status' className='sr-only'>
                                {compTableSortStatus}
                              </p>
                              <div
                                tabIndex={0}
                                role='region'
                                aria-label='竞品对比表'
                                className='overflow-x-auto rounded-md border'
                              >
                                <table className='w-full min-w-[780px] border-collapse text-left text-xs'>
                                  <thead className='bg-muted text-muted-foreground'>
                                    <tr>
                                      <th scope='col' className='px-2.5 py-2 font-medium'>
                                        纳入均价
                                      </th>
                                      <th scope='col' className='px-2.5 py-2 font-medium'>
                                        <span className='inline-flex items-center gap-1'>
                                          <span>商品 / ASIN</span>
                                          <AsinHeaderCopyButton
                                            allAsins={[
                                              ...(targetIncludedInActiveGroup
                                                ? [detail.product.asin]
                                                : []),
                                              ...competitorGroups.flatMap((g) =>
                                                g.members.map((m) => m.product.asin)
                                              )
                                            ]}
                                            selectedAsins={[
                                              ...(targetIncludedInActiveGroup &&
                                              (detail.targetSelected ?? true)
                                                ? [detail.product.asin]
                                                : []),
                                              ...competitorGroups.flatMap((g) =>
                                                g.members
                                                  .filter((m) => m.selected)
                                                  .map((m) => m.product.asin)
                                              )
                                            ]}
                                          />
                                        </span>
                                      </th>
                                      <th scope='col' className='px-2.5 py-2 font-medium'>
                                        角色
                                      </th>
                                      <th
                                        scope='col'
                                        aria-sort={
                                          compTableSort?.key === 'price'
                                            ? compTableSort.dir === 'asc'
                                              ? 'ascending'
                                              : 'descending'
                                            : undefined
                                        }
                                        className='p-0 font-medium'
                                      >
                                        {/* ui-guard-ignore: sortable table column header trigger */}
                                        <button
                                          type='button'
                                          onClick={() => handleSortCompetitorTable('price', '售价')}
                                          className='inline-flex min-h-8 w-full items-center gap-1 px-2.5 py-2 text-left font-medium text-foreground hover:underline focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-ring'
                                        >
                                          <span>售价</span>
                                          <span
                                            aria-hidden='true'
                                            className='text-muted-foreground'
                                          >
                                            {compTableSort?.key === 'price'
                                              ? compTableSort.dir === 'asc'
                                                ? '↑'
                                                : '↓'
                                              : '↕'}
                                          </span>
                                        </button>
                                      </th>
                                      <th scope='col' className='px-2.5 py-2 font-medium'>
                                        评分/评论
                                      </th>
                                      <th
                                        scope='col'
                                        aria-sort={
                                          compTableSort?.key === 'sales'
                                            ? compTableSort.dir === 'asc'
                                              ? 'ascending'
                                              : 'descending'
                                            : undefined
                                        }
                                        className='p-0 font-medium'
                                      >
                                        {/* ui-guard-ignore: sortable table column header trigger */}
                                        <button
                                          type='button'
                                          onClick={() =>
                                            handleSortCompetitorTable('sales', '月均销量')
                                          }
                                          className='inline-flex min-h-8 w-full items-center gap-1 px-2.5 py-2 text-left font-medium text-foreground hover:underline focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-ring'
                                        >
                                          <span>月均销量</span>
                                          <span
                                            aria-hidden='true'
                                            className='text-muted-foreground'
                                          >
                                            {compTableSort?.key === 'sales'
                                              ? compTableSort.dir === 'asc'
                                                ? '↑'
                                                : '↓'
                                              : '↕'}
                                          </span>
                                        </button>
                                      </th>
                                      <th scope='col' className='px-2.5 py-2 font-medium'>
                                        趋势
                                      </th>
                                      <th scope='col' className='px-2.5 py-2 font-medium'>
                                        操作
                                      </th>
                                    </tr>
                                  </thead>
                                  <tbody className='divide-y'>
                                    {targetIncludedInActiveGroup
                                      ? (() => {
                                          const targetStats =
                                            chartRange === 24 ? detail.stats24m : detail.stats12m;
                                          const isTargetBenchmark =
                                            (activeSubject?.asin || detail.product.asin) ===
                                            detail.product.asin;
                                          const targetPrimaryTitle =
                                            detail.product.titleZh ||
                                            detail.product.title ||
                                            detail.product.titleEn ||
                                            '暂无标题';
                                          const targetSecondaryEn =
                                            detail.product.titleEn &&
                                            detail.product.titleEn.trim() !==
                                              targetPrimaryTitle.trim()
                                              ? detail.product.titleEn
                                              : '';
                                          const targetLaunchAgeMonths = computeLaunchAgeMonths(
                                            detail.product.launchDate,
                                            detail.endMonth
                                          );
                                          const targetRecordedMonthly = !detail.product.launchDate
                                            ? findEarliestRecordedMonth(detail.points)
                                            : null;
                                          const targetRecordedDelta =
                                            targetRecordedMonthly && detail.endMonth
                                              ? diffMonths(
                                                  targetRecordedMonthly.earliestMonth,
                                                  detail.endMonth
                                                )
                                              : null;
                                          const targetSuspectedRecentMonths =
                                            targetRecordedDelta !== null && targetRecordedDelta >= 0
                                              ? targetRecordedDelta + 1
                                              : null;

                                          return (
                                            <tr
                                              key={`primary-${detail.product.asin}`}
                                              className={cn(
                                                'transition-colors',
                                                isTargetBenchmark
                                                  ? 'bg-blue-50/70 hover:bg-blue-50 dark:bg-blue-950/35 dark:hover:bg-blue-950/50'
                                                  : 'bg-muted/20 hover:bg-muted/35'
                                              )}
                                            >
                                              <td className='px-2.5 py-2 align-middle text-center text-[11px] text-muted-foreground'>
                                                <input
                                                  type='checkbox'
                                                  aria-label={'纳入均价 ' + detail.product.asin}
                                                  checked={detail.targetSelected ?? true}
                                                  disabled={
                                                    !canWriteResearch ||
                                                    mutations.setCompetitor.isPending
                                                  }
                                                  onChange={(e) =>
                                                    void handleToggleCompetitorSelected(
                                                      detail.product.asin,
                                                      'ROLE_DIRECT',
                                                      e.target.checked
                                                    )
                                                  }
                                                />
                                              </td>
                                              <th
                                                scope='row'
                                                aria-label={'商品 ' + detail.product.asin}
                                                className='px-2.5 py-2 text-left align-top font-normal'
                                              >
                                                <div className='flex min-h-[78px] items-start gap-2.5'>
                                                  <div className='flex w-14 shrink-0 flex-col items-center gap-1'>
                                                    <ProductImagePreview
                                                      asin={detail.product.asin}
                                                      imageUrl={
                                                        detail.product.imageUrl ||
                                                        detail.upstream.imageUrl
                                                      }
                                                      title={targetPrimaryTitle}
                                                      size={52}
                                                      className='size-[52px] rounded-md p-0.5'
                                                      triggerClassName='rounded-md'
                                                      placeholderClassName='size-[52px] rounded-md'
                                                      fallbackIconClassName='size-4'
                                                    />
                                                  </div>
                                                  <div className='min-w-0 flex-1 space-y-0.5'>
                                                    <div className='flex flex-wrap items-center gap-1.5 font-mono font-medium'>
                                                      <span>{detail.product.asin}</span>
                                                      <AsinTools
                                                        asin={detail.product.asin}
                                                        marketplace={marketplace}
                                                      />
                                                      <SellerRegionBadge
                                                        sellerRegion={detail.product.sellerRegion}
                                                        sellerName={detail.product.sellerName}
                                                      />
                                                      {isTargetBenchmark ? (
                                                        <span className='rounded bg-blue-600 px-1.5 py-0.5 font-sans text-[10px] font-semibold text-white'>
                                                          当前分析商品
                                                        </span>
                                                      ) : null}
                                                      {detail.product.launchDate ? (
                                                        targetLaunchAgeMonths !== null &&
                                                        targetLaunchAgeMonths <= 6 ? (
                                                          <span
                                                            className='rounded bg-emerald-500/15 px-1 py-0.5 font-sans text-[10px] font-medium text-emerald-700 dark:text-emerald-300'
                                                            title={`上架日期：${detail.product.launchDate}`}
                                                          >
                                                            新品 · 上架 {targetLaunchAgeMonths} 月
                                                          </span>
                                                        ) : (
                                                          <span
                                                            className='rounded bg-muted px-1 py-0.5 font-sans text-[10px] text-muted-foreground'
                                                            title={`上架日期：${detail.product.launchDate}`}
                                                          >
                                                            上架{' '}
                                                            {detail.product.launchDate.slice(0, 7)}
                                                          </span>
                                                        )
                                                      ) : targetSuspectedRecentMonths !== null &&
                                                        targetSuspectedRecentMonths <= 3 ? (
                                                        <span
                                                          className='rounded bg-amber-500/15 px-1 py-0.5 font-sans text-[10px] font-medium text-amber-800 dark:text-amber-300'
                                                          title={`缺少上架日期，最早月度记录为 ${targetRecordedMonthly?.earliestMonth}${targetRecordedMonthly?.hasAnySales ? '' : '（目前仅有价格记录）'}`}
                                                        >
                                                          疑似新品 · 仅近{' '}
                                                          {targetSuspectedRecentMonths} 月有记录
                                                        </span>
                                                      ) : (
                                                        <span className='rounded bg-muted px-1 py-0.5 font-sans text-[10px] text-muted-foreground'>
                                                          缺上架日期
                                                        </span>
                                                      )}
                                                    </div>
                                                    <div
                                                      className='line-clamp-2 max-w-[230px] text-[11px] leading-4 text-muted-foreground'
                                                      title={targetPrimaryTitle}
                                                    >
                                                      {targetPrimaryTitle}
                                                    </div>
                                                    {targetSecondaryEn ? (
                                                      <div
                                                        className='line-clamp-2 max-w-[230px] text-[10px] leading-[14px] text-muted-foreground/80'
                                                        title={targetSecondaryEn}
                                                      >
                                                        {targetSecondaryEn}
                                                      </div>
                                                    ) : null}
                                                  </div>
                                                </div>
                                              </th>
                                              <td className='px-2.5 py-2'>
                                                <span className='text-xs'>直接竞品</span>
                                              </td>
                                              <td className='px-2.5 py-2'>
                                                <div>
                                                  {formatMinorUSD(detail.product.priceMinor)}
                                                </div>
                                                <div className='text-[10px] text-muted-foreground'>
                                                  {formatDateTimeShort(detail.product.priceAsOf)}
                                                </div>
                                              </td>
                                              <td className='px-2.5 py-2'>
                                                {formatRating(detail.product.ratingHundredths)} /{' '}
                                                {formatInteger(detail.product.reviewCount)}
                                              </td>
                                              <td className='px-2.5 py-2'>
                                                {targetStats.avgMonthlySalesLowerBound ? '≥ ' : ''}
                                                {formatInteger(targetStats.avgMonthlySales)}
                                              </td>
                                              <td className='px-2.5 py-2'>
                                                <span
                                                  title={salesTrendHint(
                                                    targetStats,
                                                    detail.points || []
                                                  )}
                                                >
                                                  {salesTrendLabel(targetStats)}
                                                  <span className='block text-xs'>
                                                    {recentSalesLabel(targetStats)}
                                                  </span>
                                                  <span className='block text-xs text-muted-foreground'>
                                                    {salesFeatures(targetStats)}
                                                  </span>
                                                  <span className='block text-xs text-muted-foreground'>
                                                    {salesChangeLabel(targetStats)}
                                                  </span>
                                                </span>
                                              </td>
                                              <td className='px-2.5 py-2'>
                                                <div className='flex flex-wrap items-center gap-2'>
                                                  {!isTargetBenchmark && (
                                                    <Button
                                                      type='button'
                                                      variant='link'
                                                      size='xs'
                                                      aria-label={'切换分析 ' + detail.product.asin}
                                                      onClick={() =>
                                                        handleSelectSubject(detail.product.asin)
                                                      }
                                                    >
                                                      切换分析
                                                    </Button>
                                                  )}
                                                  <ExtensionSlot
                                                    slot='research-product-profile'
                                                    variant='link'
                                                    asin={detail.product.asin}
                                                    marketplace={marketplace}
                                                    researchId={detail.record.id}
                                                    label='获取商品数据'
                                                    busy={fetchingProduct(detail.product.asin)}
                                                    disabled={productBusy}
                                                    onAction={() =>
                                                      chooseProductSource(detail.product.asin)
                                                    }
                                                  />
                                                </div>
                                              </td>
                                            </tr>
                                          );
                                        })()
                                      : null}
                                    {competitorGroups.length === 0 ? (
                                      !targetIncludedInActiveGroup || !activeLabelGroup ? (
                                        <tr>
                                          <td
                                            colSpan={8}
                                            className='px-3 py-6 text-center text-muted-foreground'
                                          >
                                            {activeLabelGroup
                                              ? `分组「${activeLabelGroup.name}」内暂无商品，可在上方「商品分组」中添加。`
                                              : '暂无竞品，请输入竞品 ASIN 添加。'}
                                          </td>
                                        </tr>
                                      ) : null
                                    ) : (
                                      competitorGroups.map((group) => {
                                        const parentKey = group.parentAsin;
                                        const isExpanded = Boolean(
                                          group.isFoldable &&
                                          parentKey &&
                                          (expandedCompParents[parentKey] ||
                                            group.members.some(
                                              (m) =>
                                                m.product.asin === analysisAsin &&
                                                m.product.asin !== group.representative.product.asin
                                            ))
                                        );

                                        const renderCompetitorRow = (
                                          comp: CompetitorItem,
                                          opts: {
                                            isGroupRepresentative: boolean;
                                            isExpandedSibling: boolean;
                                          }
                                        ) => {
                                          const sameParent =
                                            Boolean(detail.product.parentAsin) &&
                                            detail.product.parentAsin === comp.product.parentAsin;
                                          const isCurrentSubject =
                                            activeSubject?.asin === comp.product.asin;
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
                                          const launchAgeMonths = computeLaunchAgeMonths(
                                            comp.product.launchDate,
                                            detail.endMonth
                                          );
                                          const recordedMonthly = !comp.product.launchDate
                                            ? findEarliestRecordedMonth(comp.points)
                                            : null;
                                          const recordedDelta =
                                            recordedMonthly && detail.endMonth
                                              ? diffMonths(
                                                  recordedMonthly.earliestMonth,
                                                  detail.endMonth
                                                )
                                              : null;
                                          const suspectedRecentMonths =
                                            recordedDelta !== null && recordedDelta >= 0
                                              ? recordedDelta + 1
                                              : null;

                                          return (
                                            <tr
                                              key={comp.product.asin}
                                              className={cn(
                                                'hover:bg-muted/30',
                                                opts.isExpandedSibling && 'bg-muted/20',
                                                isCurrentSubject &&
                                                  'bg-blue-50/70 hover:bg-blue-50 dark:bg-blue-950/35 dark:hover:bg-blue-950/50'
                                              )}
                                            >
                                              <td
                                                className={cn(
                                                  'px-2.5 py-2 align-middle',
                                                  opts.isExpandedSibling &&
                                                    'border-l-2 border-l-primary/45 pl-4'
                                                )}
                                              >
                                                <input
                                                  type='checkbox'
                                                  aria-label={'纳入均价 ' + comp.product.asin}
                                                  checked={comp.selected}
                                                  disabled={
                                                    !canWriteResearch ||
                                                    mutations.setCompetitor.isPending
                                                  }
                                                  onChange={(e) =>
                                                    void handleToggleCompetitorSelected(
                                                      comp.product.asin,
                                                      comp.role,
                                                      e.target.checked
                                                    )
                                                  }
                                                />
                                              </td>
                                              <td
                                                aria-label={`商品 ${comp.product.asin}`}
                                                className='px-2.5 py-2 align-top'
                                              >
                                                <div
                                                  className={cn(
                                                    'flex min-h-[78px] items-start gap-2.5',
                                                    opts.isExpandedSibling && 'pl-2'
                                                  )}
                                                >
                                                  <div className='flex w-14 shrink-0 flex-col items-center gap-1'>
                                                    <ProductImagePreview
                                                      asin={comp.product.asin}
                                                      imageUrl={comp.product.imageUrl}
                                                      title={primaryTitle}
                                                      size={52}
                                                      className='size-[52px] rounded-md p-0.5'
                                                      triggerClassName='rounded-md'
                                                      placeholderClassName='size-[52px] rounded-md'
                                                      fallbackIconClassName='size-4'
                                                    />
                                                    {opts.isGroupRepresentative &&
                                                    group.isFoldable &&
                                                    parentKey ? (
                                                      <FamilyToggleButton
                                                        expanded={isExpanded}
                                                        count={group.members.length}
                                                        parentAsin={parentKey}
                                                        onClick={() =>
                                                          handleToggleExpandParent(parentKey)
                                                        }
                                                      />
                                                    ) : null}
                                                  </div>
                                                  <div className='min-w-0 flex-1 space-y-0.5'>
                                                    <div className='flex flex-wrap items-center gap-1.5 font-mono font-medium'>
                                                      <span>{comp.product.asin}</span>
                                                      <AsinTools
                                                        asin={comp.product.asin}
                                                        marketplace={marketplace}
                                                      />
                                                      <SellerRegionBadge
                                                        sellerRegion={comp.product.sellerRegion}
                                                        sellerName={comp.product.sellerName}
                                                      />
                                                      {isCurrentSubject ? (
                                                        <span className='rounded bg-blue-600 px-1.5 py-0.5 font-sans text-[10px] font-semibold text-white'>
                                                          当前分析商品
                                                        </span>
                                                      ) : null}
                                                      {sameParent ? (
                                                        <span className='rounded bg-amber-500/15 px-1 py-0.5 font-sans text-[10px] text-amber-700 dark:text-amber-300'>
                                                          同父ASIN
                                                        </span>
                                                      ) : null}
                                                      {opts.isGroupRepresentative && isExpanded ? (
                                                        <span className='rounded bg-emerald-500/15 px-1 py-0.5 font-sans text-[10px] text-emerald-700 dark:text-emerald-300'>
                                                          折叠时显示
                                                        </span>
                                                      ) : null}
                                                      {opts.isGroupRepresentative &&
                                                      group.isFoldable &&
                                                      !isExpanded &&
                                                      group.hiddenSelectedCount > 0 ? (
                                                        <span
                                                          className='rounded bg-primary/10 px-1 py-0.5 font-sans text-[10px] font-medium text-primary'
                                                          title={`折叠中另有 ${group.hiddenSelectedCount} 款已纳入均价`}
                                                        >
                                                          +{group.hiddenSelectedCount} 纳入均价
                                                        </span>
                                                      ) : null}
                                                      {missingCompetitorSummary.missingSet.has(
                                                        comp.product.asin
                                                      ) ? (
                                                        <span className='rounded bg-amber-500/15 px-1 py-0.5 font-sans text-[10px] text-amber-700 dark:text-amber-300'>
                                                          待补齐
                                                        </span>
                                                      ) : null}
                                                      {comp.product.launchDate ? (
                                                        launchAgeMonths !== null &&
                                                        launchAgeMonths <= 6 ? (
                                                          <span
                                                            className='rounded bg-emerald-500/15 px-1 py-0.5 font-sans text-[10px] font-medium text-emerald-700 dark:text-emerald-300'
                                                            title={`上架日期：${comp.product.launchDate}`}
                                                          >
                                                            新品 · 上架 {launchAgeMonths} 月
                                                          </span>
                                                        ) : (
                                                          <span
                                                            className='rounded bg-muted px-1 py-0.5 font-sans text-[10px] text-muted-foreground'
                                                            title={`上架日期：${comp.product.launchDate}`}
                                                          >
                                                            上架{' '}
                                                            {comp.product.launchDate.slice(0, 7)}
                                                          </span>
                                                        )
                                                      ) : suspectedRecentMonths !== null &&
                                                        suspectedRecentMonths <= 3 ? (
                                                        <span
                                                          className='rounded bg-amber-500/15 px-1 py-0.5 font-sans text-[10px] font-medium text-amber-800 dark:text-amber-300'
                                                          title={`缺少上架日期，最早月度记录为 ${recordedMonthly?.earliestMonth}${recordedMonthly?.hasAnySales ? '' : '（目前仅有价格记录）'}`}
                                                        >
                                                          疑似新品 · 仅近 {suspectedRecentMonths}{' '}
                                                          月有记录
                                                        </span>
                                                      ) : (
                                                        <span className='rounded bg-muted px-1 py-0.5 font-sans text-[10px] text-muted-foreground'>
                                                          缺上架日期
                                                        </span>
                                                      )}
                                                    </div>
                                                    <div
                                                      className='line-clamp-2 max-w-[230px] text-[11px] leading-4 text-muted-foreground'
                                                      title={primaryTitle}
                                                    >
                                                      {primaryTitle}
                                                    </div>
                                                    {secondaryEn ? (
                                                      <div
                                                        className='line-clamp-2 max-w-[230px] text-[10px] leading-[14px] text-muted-foreground/80'
                                                        title={secondaryEn}
                                                      >
                                                        {secondaryEn}
                                                      </div>
                                                    ) : null}
                                                  </div>
                                                </div>
                                              </td>
                                              <td className='px-2.5 py-2'>
                                                <select
                                                  aria-label={`${comp.product.asin} 竞品角色`}
                                                  value={comp.role}
                                                  disabled={
                                                    !canWriteResearch ||
                                                    mutations.setCompetitor.isPending
                                                  }
                                                  onChange={(e) =>
                                                    void handleChangeCompetitorRole(
                                                      comp.product.asin,
                                                      e.target.value as CompetitorRole,
                                                      detail.competitors.find(
                                                        (item) =>
                                                          item.product.asin === comp.product.asin
                                                      )?.selected ?? comp.selected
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
                                              <td className='px-2.5 py-2'>
                                                <span
                                                  title={salesTrendHint(
                                                    comp.stats,
                                                    comp.points || []
                                                  )}
                                                >
                                                  {salesTrendLabel(comp.stats)}
                                                  <span className='block text-xs'>
                                                    {recentSalesLabel(comp.stats)}
                                                  </span>
                                                  <span className='block text-xs text-muted-foreground'>
                                                    {salesFeatures(comp.stats)}
                                                  </span>
                                                  <span className='block text-xs text-muted-foreground'>
                                                    {salesChangeLabel(comp.stats)}
                                                  </span>
                                                </span>
                                              </td>
                                              <td className='px-2.5 py-2'>
                                                <div className='flex flex-wrap items-center gap-2'>
                                                  {opts.isExpandedSibling && parentKey ? (
                                                    <button
                                                      type='button'
                                                      onClick={() =>
                                                        handleSelectDisplayChild(
                                                          parentKey,
                                                          comp.product.asin
                                                        )
                                                      }
                                                      className='rounded border border-primary/35 bg-primary/10 px-1.5 py-0.5 text-[11px] font-medium text-primary hover:bg-primary/15'
                                                    >
                                                      折叠时显示此款
                                                    </button>
                                                  ) : null}
                                                  {!isCurrentSubject && (
                                                    <Button
                                                      type='button'
                                                      variant='link'
                                                      size='xs'
                                                      aria-label={'切换分析 ' + comp.product.asin}
                                                      onClick={() =>
                                                        handleSelectSubject(comp.product.asin)
                                                      }
                                                    >
                                                      切换分析
                                                    </Button>
                                                  )}
                                                  <ExtensionSlot
                                                    slot='research-product-profile'
                                                    variant='link'
                                                    asin={comp.product.asin}
                                                    marketplace={marketplace}
                                                    researchId={detail.record.id}
                                                    label='获取商品数据'
                                                    busy={fetchingProduct(comp.product.asin)}
                                                    disabled={productBusy}
                                                    onAction={() =>
                                                      chooseProductSource(comp.product.asin)
                                                    }
                                                  />
                                                  {groupMemberAsinSet.has(comp.product.asin) ? (
                                                    <span
                                                      className='text-[11px] text-muted-foreground'
                                                      title='合并成员需通过上方「拆分调研」解除'
                                                    >
                                                      合并成员
                                                    </span>
                                                  ) : (
                                                    <button
                                                      type='button'
                                                      disabled={
                                                        mutations.removeCompetitor.isPending
                                                      }
                                                      onClick={() =>
                                                        void handleRemoveCompetitor(
                                                          comp.product.asin
                                                        )
                                                      }
                                                      className='text-destructive hover:underline'
                                                    >
                                                      移除
                                                    </button>
                                                  )}
                                                </div>
                                              </td>
                                            </tr>
                                          );
                                        };

                                        return (
                                          <Fragment key={group.groupKey}>
                                            {renderCompetitorRow(group.representative, {
                                              isGroupRepresentative: group.isFoldable,
                                              isExpandedSibling: false
                                            })}
                                            {isExpanded
                                              ? group.others.map((sibling) =>
                                                  renderCompetitorRow(sibling, {
                                                    isGroupRepresentative: false,
                                                    isExpandedSibling: true
                                                  })
                                                )
                                              : null}
                                          </Fragment>
                                        );
                                      })
                                    )}
                                  </tbody>
                                </table>
                              </div>
                            </section>
                          </div>
                        )}
                      </div>
                    ))
                  : null}
              </div>

              {/* Tab 3.5: Value Analysis (性价比分析) */}
              <div
                role='tabpanel'
                aria-labelledby={`${tabBaseId}-tab-value_analysis`}
                hidden={hiddenAttr('value_analysis')}
              >
                {visited.includes('value_analysis')
                  ? (waitingFor(detailQuery, costPlansQuery) ?? (
                      <ResearchValueAnalysisPanel
                        key={JSON.stringify([
                          session.workspaceId,
                          session.id,
                          marketplace,
                          detail.record.id
                        ])}
                        marketplace={marketplace}
                        researchId={detail.record.id}
                        targetProduct={detail.product}
                        targetStats={months === 24 ? detail.stats24m : detail.stats12m}
                        targetPoints={detail.points}
                        targetValueMetrics={detail.targetValueMetrics}
                        targetSelected={detail.targetSelected ?? true}
                        activeAsin={activeSubject?.asin || detail.record.targetAsin}
                        competitors={detail.competitors}
                        costPlans={ownerPlans}
                        onSelectProduct={handleSelectSubject}
                        isSavingMetrics={mutations.batchUpdateCompetitorValueMetrics.isPending}
                        isSavingCostPlan={mutations.saveCostPlan.isPending}
                        isUpdatingCompetitor={
                          !canWriteResearch || mutations.setCompetitor.isPending
                        }
                        onBatchUpdateValueMetrics={(items) => {
                          const run = async () => {
                            setActionError('');
                            const expectedVersion =
                              latestRecordVersionRef.current || detail.record.version;
                            const res =
                              await mutations.batchUpdateCompetitorValueMetrics.mutateAsync({
                                marketplace,
                                researchId: detail.record.id,
                                expectedVersion,
                                operationId: newOperationId(),
                                items
                              });
                            if (res.result?.version) {
                              latestRecordVersionRef.current = res.result.version;
                            }
                            return {
                              updatedCount: res.updatedCount,
                              skippedAsins: res.skippedAsins || []
                            };
                          };
                          const queued = valueMetricsQueueRef.current.then(run, run);
                          valueMetricsQueueRef.current = queued.then(
                            () => undefined,
                            () => undefined
                          );
                          return queued;
                        }}
                        onToggleCompetitorSelected={handleToggleCompetitorSelected}
                        onSaveCostPlan={async ({ planId, input, analysisAsin: sourceAsin }) => {
                          setActionError('');
                          await mutations.saveCostPlan.mutateAsync({
                            ...planScope,
                            analysisAsin: sourceAsin ?? analysisAsin,
                            marketplace,
                            researchId: detail.record.id,
                            expectedVersion: detail.record.version,
                            operationId: newOperationId(),
                            planId,
                            input
                          });
                        }}
                        onOpenProfitTab={() => selectTab('profit', true)}
                      />
                    ))
                  : null}
              </div>

              {/* Tab 4: Reviews */}
              <div
                role='tabpanel'
                aria-labelledby={`${tabBaseId}-tab-reviews`}
                hidden={hiddenAttr('reviews')}
              >
                {visited.includes('reviews')
                  ? (waitingFor(reviewsQuery) ?? (
                      <div className='space-y-5'>
                        {/* Section 4.2: Competitor Review Analysis (Pain Points & Delight Points) */}
                        <ResearchReviewSection
                          key={detail.record.id}
                          labelGroupId={activeLabelGroup?.id}
                          marketplace={marketplace}
                          researchId={detail.record.id}
                          recordVersion={detail.record.version}
                          insights={filteredReviewInsights}
                          buckets={filteredReviewBuckets}
                          enabled={activeTab === 'reviews'}
                          onBatchComplete={mutations.refreshReviewBatch}
                          activeAsin={
                            filteredReviewCompetitorOptions.find((o) => o.asin === analysisAsin)
                              ?.asin ?? filteredReviewCompetitorOptions[0]?.asin
                          }
                          onSelectSubject={handleSelectSubject}
                          competitorOptions={filteredReviewCompetitorOptions}
                          compareAsins={filteredComparedAsins}
                          onToggleCompareAsin={handleToggleComparedAsin}
                          onSaveInsight={(params) => {
                            setActionError('');
                            return mutations.saveReviewInsight.mutateAsync({
                              ...params,
                              ownerResearchId: ownerId
                            });
                          }}
                          onDeleteInsight={(params) => {
                            setActionError('');
                            return mutations.deleteReviewInsight.mutateAsync(params);
                          }}
                          onFetchReviews={handleFetchReviews}
                          onConfirmReviewDiffs={(params) => {
                            setActionError('');
                            return mutations.confirmAmazonReviewDiffs.mutateAsync(params);
                          }}
                          onTranslateContent={(params) => {
                            setActionError('');
                            return mutations.translateReviewBatch.mutateAsync(params);
                          }}
                          onAnalyzeReviews={(params) => {
                            setActionError('');
                            return mutations.analyzeReviews.mutateAsync(params);
                          }}
                          onApplyReviewAnalysisInsights={(params) => {
                            setActionError('');
                            return mutations.applyReviewAnalysisInsights.mutateAsync(params);
                          }}
                          isSaving={mutations.saveReviewInsight.isPending}
                          isDeleting={mutations.deleteReviewInsight.isPending}
                          isFetchingReviews={mutations.fetchReviewsFromAmazon.isPending}
                          isConfirmingReviewDiffs={mutations.confirmAmazonReviewDiffs.isPending}
                          isTranslatingContent={
                            mutations.translateContent.isPending ||
                            mutations.translateReviewBatch.isPending
                          }
                          isAnalyzingReviews={mutations.analyzeReviews.isPending}
                          isApplyingReviewAnalysis={mutations.applyReviewAnalysisInsights.isPending}
                          onConflict={(err) => {
                            void refreshDetail();
                            setConflictBanner({
                              message: err.message,
                              currentVersion: err.currentVersion
                            });
                          }}
                        />
                      </div>
                    ))
                  : null}
              </div>

              {/* Tab 5: Profit & Cost Calculator */}
              <div
                role='tabpanel'
                aria-labelledby={`${tabBaseId}-tab-profit`}
                hidden={hiddenAttr('profit')}
              >
                {visited.includes('profit')
                  ? (waitingFor(costPlansQuery) ?? (
                      <div className='space-y-5'>
                        {/* Section 4.5: Detailed Profit, Packaging & First-Leg Cost Calculator */}
                        {detail.costPlans?.length ? (
                          <div className='text-xs space-y-1'>
                            {detail.costPlans.map((p) => (
                              <div key={p.id}>
                                {p.input.name} · 所属调研 #{p.ownerResearchId} · 测算商品{' '}
                                {p.snapshotAsin || '—'}{' '}
                                {p.benchmarkSnapshot ? (
                                  <details>
                                    <summary className='cursor-pointer'>查看对标快照</summary>
                                    <code className='break-all'>{p.benchmarkSnapshot}</code>
                                  </details>
                                ) : null}
                              </div>
                            ))}
                          </div>
                        ) : null}
                        <ResearchCostPlanSection
                          key={detail.record.id + '-' + ownerId}
                          analysisAsin={analysisAsin}
                          marketplace={marketplace}
                          researchId={detail.record.id}
                          recordVersion={detail.record.version}
                          defaultSellPriceUsd={
                            (activeSubject?.product || detail.product).priceMinor
                              ? Number((activeSubject?.product || detail.product).priceMinor) / 100
                              : undefined
                          }
                          plans={ownerPlans}
                          onSavePlan={(params) => {
                            setActionError('');
                            return mutations.saveCostPlan.mutateAsync({ ...params, ...planScope });
                          }}
                          onDeletePlan={(params) => {
                            setActionError('');
                            return mutations.deleteCostPlan.mutateAsync(params);
                          }}
                          onSetActivePlan={(params) => {
                            setActionError('');
                            return mutations.setActiveCostPlan.mutateAsync(params);
                          }}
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
                    ))
                  : null}
              </div>

              {/* Tab 6: Conclusion & Audit Logs */}
              <div
                role='tabpanel'
                aria-labelledby={`${tabBaseId}-tab-conclusion`}
                hidden={hiddenAttr('conclusion')}
              >
                {activeTab === 'conclusion'
                  ? (waitingFor(detailQuery, logsQuery) ?? (
                      <div className='space-y-5'>
                        {/* Section 5: Manual Conclusion (Optimistic Lock) */}
                        <section className='space-y-3 rounded-lg border p-4'>
                          <div className='flex flex-wrap items-center justify-between gap-2'>
                            <h3 className='text-sm font-semibold'>人工调研结论</h3>
                            {!!detail?.record.groupMembers?.length && (
                              <p className='text-xs text-amber-700'>
                                保存会同步更新「{detail.record.groupName}」内所有商品的结论和笔记（
                                {detail.record.groupMembers.map((m) => m.asin).join('、')}）。
                              </p>
                            )}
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
                              <Button
                                type='button'
                                variant='outline'
                                size='xs'
                                onClick={() => {
                                  setConflictBanner(null);
                                  void refreshDetail();
                                }}
                                className='text-[11px]'
                              >
                                刷新最新数据（保留草稿）
                              </Button>
                            </div>
                          ) : null}

                          <div className='flex flex-wrap gap-2'>
                            {STATUS_ORDER.map((st) => (
                              // ui-guard-ignore: segmented status selector chip
                              <button
                                key={st}
                                type='button'
                                aria-pressed={statusDraft === st}
                                disabled={mutations.saveConclusion.isPending}
                                onClick={() => {
                                  setStatusDraft(st);
                                  setNoteSummary((prev) =>
                                    pruneConflictingQuickConclusions(prev, st)
                                  );
                                }}
                                className={cn(
                                  'rounded-md border px-3 py-1.5 text-xs font-medium transition-colors disabled:pointer-events-none disabled:opacity-50',
                                  statusDraft === st
                                    ? 'border-primary bg-primary text-primary-foreground'
                                    : 'hover:bg-muted'
                                )}
                              >
                                {STATUS_LABELS[st]}
                              </button>
                            ))}
                          </div>

                          <ResearchConclusionQuickChips
                            selectedStatus={statusDraft}
                            currentSummary={noteSummary}
                            disabled={mutations.saveConclusion.isPending}
                            onPick={(pickedSummary, suggestedStatus) => {
                              setNoteSummary(pickedSummary);
                              setStatusDraft(suggestedStatus);
                            }}
                          />

                          <div className='grid gap-3 md:grid-cols-3'>
                            <div className='space-y-1.5 text-xs'>
                              <label
                                id={`${tabBaseId}-note-trend-label`}
                                htmlFor={`${tabBaseId}-note-trend`}
                                className='block font-medium'
                              >
                                趋势判断
                              </label>
                              <textarea
                                id={`${tabBaseId}-note-trend`}
                                aria-labelledby={`${tabBaseId}-note-trend-label`}
                                name='noteTrend'
                                rows={3}
                                disabled={mutations.saveConclusion.isPending}
                                value={noteTrend}
                                onChange={(e) => setNoteTrend(e.target.value)}
                                placeholder='记录销量季节性、同比增长与生命周期判断（清空并保存可清除）'
                                className='w-full rounded-md border bg-background p-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring'
                              />
                              <ResearchFieldQuickChips
                                ariaLabel='趋势判断快捷标签'
                                phrases={QUICK_TREND_NOTES}
                                currentValue={noteTrend}
                                disabled={mutations.saveConclusion.isPending}
                                onToggle={setNoteTrend}
                              />
                            </div>
                            <div className='space-y-1.5 text-xs'>
                              <label
                                id={`${tabBaseId}-note-diff-label`}
                                htmlFor={`${tabBaseId}-note-diff`}
                                className='block font-medium'
                              >
                                差异化判断
                              </label>
                              <textarea
                                id={`${tabBaseId}-note-diff`}
                                aria-labelledby={`${tabBaseId}-note-diff-label`}
                                name='noteDiff'
                                rows={3}
                                disabled={mutations.saveConclusion.isPending}
                                value={noteDiff}
                                onChange={(e) => setNoteDiff(e.target.value)}
                                placeholder='记录与头部竞品在功能、价格带、评论痛点上的差异化机会'
                                className='w-full rounded-md border bg-background p-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring'
                              />
                              <ResearchFieldQuickChips
                                ariaLabel='差异化判断快捷标签'
                                phrases={QUICK_DIFF_NOTES}
                                currentValue={noteDiff}
                                disabled={mutations.saveConclusion.isPending}
                                onToggle={setNoteDiff}
                              />
                            </div>
                            <div className='space-y-1.5 text-xs'>
                              <label
                                id={`${tabBaseId}-note-summary-label`}
                                htmlFor={`${tabBaseId}-note-summary`}
                                className='block font-medium'
                              >
                                综合结论
                              </label>
                              <textarea
                                id={`${tabBaseId}-note-summary`}
                                aria-labelledby={`${tabBaseId}-note-summary-label`}
                                name='noteSummary'
                                rows={3}
                                disabled={mutations.saveConclusion.isPending}
                                value={noteSummary}
                                onChange={(e) => setNoteSummary(e.target.value)}
                                placeholder='总结是否立项、目标定价与下一步动作（可点击上方常用结论快捷填入）'
                                className='w-full rounded-md border bg-background p-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring'
                              />
                            </div>
                          </div>

                          {statusDraft === 'STATUS_REJECTED' && detail.competitors.length > 0 && (
                            <fieldset
                              disabled={mutations.saveConclusion.isPending}
                              className='space-y-2 rounded-md border border-rose-200/80 bg-rose-50/40 p-3 dark:border-rose-900/60 dark:bg-rose-950/20'
                            >
                              <legend className='px-1 text-xs font-medium text-rose-800 dark:text-rose-200'>
                                顺手放弃同质竞品（仅标记调研结论为放弃，不影响初筛结论）
                              </legend>
                              <div className='flex flex-wrap items-center gap-2'>
                                <Button
                                  type='button'
                                  variant='outline'
                                  size='xs'
                                  disabled={selectedRejectAsins.length === eligibleRejectAsins.size}
                                  onClick={() => setRejectCompAsins([...eligibleRejectAsins])}
                                >
                                  全选可放弃竞品
                                </Button>
                                <Button
                                  type='button'
                                  variant='outline'
                                  size='xs'
                                  disabled={!eligibleRejectAsins.size}
                                  onClick={() =>
                                    setRejectCompAsins((prev) =>
                                      [...eligibleRejectAsins].filter(
                                        (asin) => !prev.includes(asin)
                                      )
                                    )
                                  }
                                >
                                  反选
                                </Button>
                                <Button
                                  type='button'
                                  variant='ghost'
                                  size='xs'
                                  disabled={!selectedRejectAsins.length}
                                  onClick={() => setRejectCompAsins([])}
                                >
                                  清空选择
                                </Button>
                                <span
                                  role='status'
                                  className='ml-auto text-xs tabular-nums text-muted-foreground'
                                >
                                  {eligibleRejectAsins.size
                                    ? `已选 ${selectedRejectAsins.length} / ${eligibleRejectAsins.size}`
                                    : '暂无可放弃的竞品'}
                                </span>
                              </div>
                              <div className='grid gap-1.5 sm:grid-cols-2'>
                                {detail.competitors.map((comp) => {
                                  const asin = comp.product.asin;
                                  const hasOwnResearch = Boolean(comp.hasResearch);
                                  const alreadyRejected =
                                    !hasOwnResearch && comp.researchStatus === 'STATUS_REJECTED';
                                  const disabled = !eligibleRejectAsins.has(asin);
                                  const checked = selectedRejectAsins.includes(asin);
                                  const inputId = `reject-comp-${detail.record.id}-${asin}`;
                                  const labelId = `${inputId}-label`;
                                  const statusHint = hasOwnResearch
                                    ? `已有独立调研 · ${STATUS_LABELS[comp.researchStatus || 'STATUS_PENDING']}`
                                    : alreadyRejected
                                      ? '已标记放弃'
                                      : null;
                                  return (
                                    <div
                                      key={asin}
                                      className={cn(
                                        'flex items-start gap-2 rounded border bg-background px-2.5 py-1.5 text-xs',
                                        disabled && 'opacity-65'
                                      )}
                                    >
                                      <input
                                        id={inputId}
                                        type='checkbox'
                                        name='rejectCompetitorAsins'
                                        value={asin}
                                        aria-labelledby={labelId}
                                        disabled={disabled}
                                        checked={checked}
                                        onChange={(e) => {
                                          const nextChecked = e.target.checked;
                                          setRejectCompAsins((prev) =>
                                            nextChecked
                                              ? prev.includes(asin)
                                                ? prev
                                                : [...prev, asin]
                                              : prev.filter((item) => item !== asin)
                                          );
                                        }}
                                        className='mt-0.5 size-3.5 shrink-0 accent-rose-600'
                                      />
                                      <label
                                        id={labelId}
                                        htmlFor={inputId}
                                        className={cn(
                                          'min-w-0 flex-1',
                                          disabled ? 'cursor-not-allowed' : 'cursor-pointer'
                                        )}
                                      >
                                        <ProductIdentity
                                          variant='compact'
                                          asin={asin}
                                          marketplace={marketplace}
                                          imageUrl={comp.product.imageUrl}
                                          titleZh={comp.product.titleZh}
                                          titleEn={comp.product.titleEn}
                                          title={comp.product.title}
                                          sellerRegion={comp.product.sellerRegion}
                                          sellerName={comp.product.sellerName}
                                          badges={
                                            <>
                                              <span className='rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground'>
                                                {ROLE_LABELS[comp.role] || comp.role}
                                              </span>
                                              {statusHint ? (
                                                <span className='text-[10px] text-muted-foreground'>
                                                  {statusHint}
                                                </span>
                                              ) : null}
                                            </>
                                          }
                                        />
                                      </label>
                                    </div>
                                  );
                                })}
                              </div>
                            </fieldset>
                          )}

                          <div className='flex items-center justify-between'>
                            <span className='text-[11px] text-muted-foreground'>
                              {isConclusionDirty ? '有未保存的修改' : '与服务端一致'}
                            </span>
                            <Button
                              type='button'
                              size='sm'
                              disabled={mutations.saveConclusion.isPending}
                              onClick={() => void handleSaveConclusion()}
                            >
                              {mutations.saveConclusion.isPending ? (
                                <Icons.spinner className='size-3.5 animate-spin' />
                              ) : (
                                <Icons.check className='size-3.5' />
                              )}
                              保存人工结论
                            </Button>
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
                            <Button
                              type='button'
                              variant='link'
                              size='xs'
                              disabled={loadingLogs}
                              onClick={() => void handleLoadMoreLogs()}
                              className='h-auto px-0'
                            >
                              {loadingLogs ? '加载中...' : '加载更多历史日志'}
                            </Button>
                          ) : null}
                        </section>
                      </div>
                    ))
                  : null}
              </div>
            </>
          ) : null}
        </div>
      </div>
      {detail && compPickerOpen ? (
        <ResearchCompetitorPickerDialog
          open
          marketplace={marketplace}
          targetAsin={detail.record.targetAsin}
          targetParentAsin={detail.product.parentAsin}
          targetCategoryPath={detail.upstream.categoryPath}
          combined={!!detail.record.groupMembers?.length}
          existingCompetitors={detail.competitors}
          submitting={mutations.batchSetCompetitors.isPending}
          onClose={() => setCompPickerOpen(false)}
          onConfirm={handleBatchAddCompetitors}
        />
      ) : null}
      <dialog
        ref={sourceDialogRef}
        aria-labelledby={sourceTitleId}
        onClose={() => setSourceAsin('')}
        className='m-auto w-[min(94vw,540px)] rounded-xl border bg-card p-5 text-card-foreground shadow-xl backdrop:bg-black/45'
      >
        <div className='mb-3 flex items-center justify-between gap-2'>
          <h3 id={sourceTitleId} className='text-base font-semibold'>
            获取商品数据{' '}
            <span className='font-mono text-sm text-muted-foreground'>{sourceAsin}</span>
          </h3>
          <Button
            type='button'
            size='icon-sm'
            variant='ghost'
            aria-label='取消获取'
            onClick={() => sourceDialogRef.current?.close()}
          >
            <Icons.close className='size-4' />
          </Button>
        </div>
        <ResearchProductSources
          disabled={productBusy}
          onChoose={(source) => {
            const asin = sourceAsin;
            if (!asin || productBusy || !sourceDialogRef.current?.open) return;
            sourceDialogRef.current.close();
            if (source === 'amazon') void handleFetchAmazonProduct(asin);
            else void handleSyncSellerSpriteMonthly('product_monthly', asin);
          }}
        />
      </dialog>
      {detail && compCleanupMounted ? (
        <ResearchCompetitorCleanupDialog
          open={compCleanupOpen}
          onOpenChange={setCompCleanupOpen}
          marketplace={marketplace}
          competitors={filteredCompetitorsForGroup}
          groupMemberAsins={groupMemberAsinSet}
          submitting={mutations.cleanupCompetitors.isPending}
          error={compCleanupError}
          onConfirm={handleConfirmCleanupCompetitors}
        />
      ) : null}
      {splitDialogOpen &&
      detail &&
      detail.record.groupMembers &&
      detail.record.groupMembers.length > 1 ? (
        <ResearchManageDialog
          selection={{
            action: 'split',
            items: [
              {
                record: detail.record,
                product: detail.product,
                upstream: detail.upstream,
                stats: detail.stats12m,
                comparison: detail.comparison,
                competitorCount: detail.competitors.length,
                keywords: detail.keywords.map((k) => k.keyword),
                sparkline: []
              }
            ]
          }}
          close={() => setSplitDialogOpen(false)}
          refresh={async () => {
            await Promise.all([
              qc.invalidateQueries({ queryKey: ['research', session.workspaceId, 'detail'] }),
              qc.invalidateQueries({ queryKey: ['research', session.workspaceId, 'list'] })
            ]);
          }}
        />
      ) : null}
    </dialog>
  );
}
