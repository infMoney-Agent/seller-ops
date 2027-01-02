import { useEffect } from 'react';
import { useMutation, useQuery, useQueryClient, queryOptions } from '@tanstack/react-query';
import { useSellerSession } from '@/features/auth/session';
import {
  analyzeResearchReviews,
  applyReviewAnalysisInsights,
  attachKeyword,
  batchSetCompetitors,
  batchUpdateCompetitorValueMetrics,
  cleanupCompetitors,
  commitImport,
  confirmResearchAmazonProductDiffs,
  confirmResearchAmazonReviewDiffs,
  deleteCostPlan,
  deleteReviewInsight,
  ensureResearch,
  fetchResearchProductFromAmazon,
  fetchResearchReviewsFromAmazon,
  getLatestReviewAnalysis,
  getResearchDetail,
  listLogs,
  listResearch,
  listResearchReviews,
  removeCompetitor,
  removeKeyword,
  reorderKeywords,
  resolveImportConflicts,
  saveConclusion,
  saveCostPlan,
  saveReviewInsight,
  searchKeywords,
  setActiveCostPlan,
  setCompetitor,
  setKeywordVisibility,
  switchPrimarySubject,
  translateResearchContent
} from './service';
import type { ListResearchFilters, ResearchDetail, ResearchDetailSection } from './types';
import { applyCompetitorValueMetricsPatches } from './value-analysis';

export const researchKeys = {
  all: (workspaceId: number) => ['research', workspaceId] as const,
  lists: (workspaceId: number, marketplace: string) =>
    ['research', workspaceId, 'list', marketplace] as const,
  list: (workspaceId: number, filters: ListResearchFilters) =>
    ['research', workspaceId, 'list', filters.marketplace, filters] as const,
  detail: (
    workspaceId: number,
    marketplace: string,
    researchId: string,
    months: 12 | 24,
    endMonth?: string
  ) =>
    ['research', workspaceId, 'detail', marketplace, researchId, months, endMonth || ''] as const,
  detailSection: (
    workspaceId: number,
    marketplace: string,
    researchId: string,
    months: 12 | 24,
    endMonth: string | undefined,
    sectionKey: string
  ) =>
    [
      'research',
      workspaceId,
      'detail',
      marketplace,
      researchId,
      months,
      endMonth || '',
      sectionKey
    ] as const,
  logs: (workspaceId: number, marketplace: string, researchId: string) =>
    ['research', workspaceId, 'logs', marketplace, researchId] as const,
  keywords: (workspaceId: number, marketplace: string, query: string) =>
    ['research', workspaceId, 'keywords', marketplace, query] as const,
  reviewAnalysis: (workspaceId: number, marketplace: string, researchId: string, asin: string) =>
    [
      'research',
      workspaceId,
      'review-analysis',
      marketplace,
      researchId,
      asin.toUpperCase()
    ] as const
};

export function useResearchList(filters: ListResearchFilters, enabled = true) {
  const session = useSellerSession();
  return useQuery({
    queryKey: researchKeys.list(session.workspaceId, filters),
    queryFn: ({ signal }) => listResearch(filters, signal),
    enabled,
    staleTime: 30_000,
    placeholderData: (prev) => prev
  });
}

export function useResearchDetail(
  marketplace: string,
  researchId: string | null,
  months: 12 | 24,
  endMonth?: string,
  options?: {
    sections?: ResearchDetailSection[];
    keywordSeriesMonths?: 12 | 24 | 60;
    enabled?: boolean;
  }
) {
  const session = useSellerSession();
  const sectionsKey =
    options?.sections && options.sections.length > 0
      ? `${options.sections.join(',')}${options.keywordSeriesMonths ? `:${options.keywordSeriesMonths}` : ''}`
      : '';
  return useQuery({
    queryKey: sectionsKey
      ? researchKeys.detailSection(
          session.workspaceId,
          marketplace,
          researchId || '',
          months,
          endMonth,
          sectionsKey
        )
      : researchKeys.detail(session.workspaceId, marketplace, researchId || '', months, endMonth),
    queryFn: ({ signal }) =>
      getResearchDetail(marketplace, researchId!, months, endMonth, signal, options),
    enabled: Boolean(researchId) && (options?.enabled ?? true),
    staleTime: 30_000,
    refetchOnWindowFocus: false
  });
}

// The review pool does not depend on the sales window. Keep it under the
// section prefix so targeted invalidation covers all filters and cached pages.
type ReviewRequest = Omit<Parameters<typeof listResearchReviews>[0], 'signal'>;

function reviewQuery(workspaceId: number, params: ReviewRequest) {
  return queryOptions({
    queryKey: [
      'research',
      workspaceId,
      'detail',
      params.marketplace,
      params.researchId,
      'pool',
      '',
      'reviews',
      params
    ],
    queryFn: ({ signal }) => listResearchReviews({ ...params, signal }),
    staleTime: 60_000,
    gcTime: 180_000,
    refetchOnWindowFocus: false
  });
}

export function useReviewPool(params: ReviewRequest, enabled = true) {
  const { workspaceId } = useSellerSession();
  const client = useQueryClient();
  const query = useQuery({
    ...reviewQuery(workspaceId, params),
    enabled: enabled && Boolean(params.researchId)
  });
  const {
    marketplace,
    researchId,
    labelGroupId,
    pageSize,
    asin,
    insightType,
    rating,
    keyword,
    anchorId
  } = params;
  const page = query.data?.page ?? 0;
  const total = query.data?.stats.totalCount ?? 0;
  useEffect(() => {
    if (
      !enabled ||
      !page ||
      !pageSize ||
      page * pageSize >= total ||
      keyword ||
      anchorId ||
      query.isFetching
    )
      return;
    // 搜索、证据跳转、隐藏标签及节省流量模式不预取。
    const timer = window.setTimeout(() => {
      if (
        document.hidden ||
        (navigator as Navigator & { connection?: { saveData?: boolean } }).connection?.saveData
      )
        return;
      void client.prefetchQuery(
        reviewQuery(workspaceId, {
          marketplace,
          researchId,
          labelGroupId,
          asin,
          insightType,
          rating,
          keyword,
          page: page + 1,
          pageSize
        })
      );
    }, 1500);
    return () => window.clearTimeout(timer);
  }, [
    client,
    workspaceId,
    marketplace,
    researchId,
    labelGroupId,
    pageSize,
    asin,
    insightType,
    rating,
    keyword,
    anchorId,
    enabled,
    page,
    total,
    query.isFetching
  ]);
  return query;
}

export function useKeywordSearch(marketplace: string, query: string, enabled: boolean) {
  const session = useSellerSession();
  return useQuery({
    queryKey: researchKeys.keywords(session.workspaceId, marketplace, query),
    queryFn: ({ signal }) => searchKeywords(marketplace, query, undefined, 20, signal),
    enabled: enabled && query.trim().length > 0,
    staleTime: 30_000
  });
}

export function useLatestReviewAnalysis(
  marketplace: string,
  researchId: string,
  asin: string,
  enabled: boolean
) {
  const session = useSellerSession();
  const normAsin = asin.trim().toUpperCase();
  return useQuery({
    queryKey: researchKeys.reviewAnalysis(session.workspaceId, marketplace, researchId, normAsin),
    queryFn: ({ signal }) => getLatestReviewAnalysis(marketplace, researchId, normAsin, signal),
    enabled: enabled && Boolean(researchId) && normAsin.length > 0,
    staleTime: 30_000,
    refetchOnWindowFocus: false
  });
}

export function useEnsureResearch() {
  const session = useSellerSession();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({
      marketplace,
      asin,
      name,
      createNew
    }: {
      marketplace: string;
      asin: string;
      name?: string;
      createNew?: boolean;
    }) => ensureResearch(marketplace, asin, { name, createNew }),
    onSuccess: (_, vars) => {
      void qc.invalidateQueries({
        queryKey: researchKeys.lists(session.workspaceId, vars.marketplace)
      });
    }
  });
}

let openResearchDrawerCount = 0;

/**
 * 标记详情抽屉处于打开状态。
 * 抽屉打开期间，列表缓存仅标脏不立即后台重拉；一旦抽屉已关闭（计数归零），
 * 晚于关闭才返回的变更请求会自动触发 active 刷新，避免列表停留在旧数据。
 */
export function registerOpenResearchDrawer(): () => void {
  openResearchDrawerCount += 1;
  let released = false;
  return () => {
    if (released) return;
    released = true;
    openResearchDrawerCount = Math.max(0, openResearchDrawerCount - 1);
  };
}

export function useResearchMutations(marketplace: string, researchId: string) {
  const session = useSellerSession();
  const qc = useQueryClient();

  const invalidateDetailSections = (sections: ResearchDetailSection[]) => {
    const targetSet = new Set<string>(sections);
    return Promise.all([
      qc.invalidateQueries({
        queryKey: ['research', session.workspaceId, 'detail', marketplace, researchId],
        predicate: (query) => {
          if (query.queryKey.length <= 7) return true;
          const rawSection = String(query.queryKey[7] || '');
          const sectionParts = rawSection.split(':')[0]?.split(',') ?? [];
          return sectionParts.some((part) => targetSet.has(part));
        }
      }),
      targetSet.has('logs')
        ? qc.invalidateQueries({
            queryKey: researchKeys.logs(session.workspaceId, marketplace, researchId)
          })
        : Promise.resolve()
    ]);
  };

  const invalidateDetailAndLogs = () =>
    Promise.all([
      qc.invalidateQueries({
        queryKey: ['research', session.workspaceId, 'detail', marketplace, researchId]
      }),
      qc.invalidateQueries({
        queryKey: researchKeys.logs(session.workspaceId, marketplace, researchId)
      })
    ]);

  // 抽屉打开期间变更仅将列表缓存标脏（refetchType: 'none'），关闭时合并为单次刷新；
  // 若请求在抽屉关闭后才完成（openResearchDrawerCount === 0），立即触发 active 刷新。
  const markListsStale = (targetMarketplace = marketplace) =>
    qc.invalidateQueries({
      queryKey: researchKeys.lists(session.workspaceId, targetMarketplace),
      refetchType: openResearchDrawerCount > 0 ? 'none' : 'active'
    });

  const markLogsStale = () => {
    void qc.invalidateQueries({
      queryKey: researchKeys.logs(session.workspaceId, marketplace, researchId),
      refetchType: 'none'
    });
    void qc.invalidateQueries({
      queryKey: ['research', session.workspaceId, 'detail', marketplace, researchId],
      predicate: (query) => query.queryKey.at(-1) === 'logs'
    });
  };

  const invalidateRecord = () => Promise.all([invalidateDetailAndLogs(), markListsStale()]);
  const invalidateSectionsAndMarkLists = (sections: ResearchDetailSection[]) =>
    Promise.all([invalidateDetailSections(sections), markListsStale()]);

  return {
    setCompetitor: useMutation({
      mutationFn: setCompetitor,
      onSuccess: (res) => {
        if (res.targetSelected !== undefined) {
          const nextTargetSelected = res.targetSelected;
          qc.setQueriesData<ResearchDetail>(
            { queryKey: ['research', session.workspaceId, 'detail', marketplace, researchId] },
            (prev) => {
              if (!prev?.record) return prev;
              return {
                ...prev,
                record: {
                  ...prev.record,
                  version: res.version,
                  updatedAt: res.updatedAt ?? prev.record.updatedAt
                },
                targetSelected: nextTargetSelected
              };
            }
          );
          void markListsStale();
          markLogsStale();
          return;
        }
        // 后端已轻量返回新增/更新竞品与重算均价：直接局部合并详情缓存，避免阻塞等待全量 GetResearch 重查。
        if (res.competitor && res.comparison) {
          const nextCompetitor = res.competitor;
          const nextComparison = res.comparison;
          const detailPrefix = ['research', session.workspaceId, 'detail', marketplace, researchId];
          // 分区响应的空数组不代表池中没有此商品，依据已加载的竞品池判断是否新增。
          const alreadyPresent = qc
            .getQueriesData<ResearchDetail>({ queryKey: detailPrefix })
            .some(([, data]) =>
              data?.competitors?.some((c) => c.product.asin === nextCompetitor.product.asin)
            );
          qc.setQueriesData<ResearchDetail>(
            { queryKey: ['research', session.workspaceId, 'detail', marketplace, researchId] },
            (prev) => {
              if (!prev?.record) return prev;
              const asin = nextCompetitor.product.asin;
              const prevComps = prev.competitors || [];
              const idx = prevComps.findIndex((c) => c.product.asin === asin);
              const nextCompetitors =
                idx >= 0
                  ? prevComps.map((c, i) => (i === idx ? nextCompetitor : c))
                  : [...prevComps, nextCompetitor];
              nextCompetitors.sort((a, b) => a.sortOrder - b.sortOrder);

              const hasMissingComp =
                nextCompetitors.length === 0 || nextComparison.effectivePriceCount === 0;
              const filteredWarnings = (prev.warnings || []).filter(
                (w) => w !== 'missing_competitor_data'
              );
              const nextWarnings = hasMissingComp
                ? [...filteredWarnings, 'missing_competitor_data']
                : filteredWarnings;

              return {
                ...prev,
                record: {
                  ...prev.record,
                  version: res.version,
                  updatedAt: res.updatedAt ?? prev.record.updatedAt
                },
                competitors:
                  prevComps.length || !prev.counts?.competitorCount ? nextCompetitors : prevComps,
                comparison: nextComparison,
                warnings: nextWarnings,
                counts: prev.counts
                  ? {
                      ...prev.counts,
                      competitorCount: alreadyPresent
                        ? prev.counts.competitorCount
                        : Math.max(prev.counts.competitorCount + 1, nextCompetitors.length)
                    }
                  : prev.counts
              };
            }
          );
          void markListsStale();
          markLogsStale();
          // 仅当该竞品在库中已有关键词关联时，后台非阻塞补齐关键词池与概览计数（不重拉 60 个月竞品时序）。
          if (res.hasKeywords) {
            void invalidateDetailSections(['overview', 'keywords']);
          }
          return;
        }
        return invalidateRecord();
      }
    }),
    batchSetCompetitors: useMutation({
      mutationFn: batchSetCompetitors,
      onSuccess: invalidateRecord
    }),
    batchUpdateCompetitorValueMetrics: useMutation({
      mutationFn: batchUpdateCompetitorValueMetrics,
      onSuccess: (res, variables) => {
        // 性价比字段由请求 patch 与服务端 skippedAsins 即可完整确定：
        // 直接局部合并详情缓存并仅标脏日志，避免阻塞等待全量 GetResearch 与 ListAuditLogs 重查。
        qc.setQueriesData<ResearchDetail>(
          { queryKey: ['research', session.workspaceId, 'detail', marketplace, researchId] },
          (prev) =>
            prev?.record ? applyCompetitorValueMetricsPatches(prev, variables.items, res) : prev
        );
        markLogsStale();
        void markListsStale();
      }
    }),
    removeCompetitor: useMutation({
      mutationFn: removeCompetitor,
      onSuccess: async (_result, variables) => {
        await invalidateRecord();
        if (variables.delistFromLibrary) {
          await qc.invalidateQueries({ queryKey: ['screening', session.workspaceId] });
        }
      }
    }),
    cleanupCompetitors: useMutation({
      mutationFn: cleanupCompetitors,
      onSuccess: async (_result, variables) => {
        await invalidateRecord();
        if (variables.screeningSync !== 'none') {
          await qc.invalidateQueries({ queryKey: ['screening', session.workspaceId] });
        }
      }
    }),
    switchPrimarySubject: useMutation({
      mutationFn: switchPrimarySubject,
      onSuccess: invalidateRecord
    }),
    attachKeyword: useMutation({
      mutationFn: attachKeyword,
      onSuccess: () => invalidateSectionsAndMarkLists(['overview', 'keywords', 'logs'])
    }),
    removeKeyword: useMutation({
      mutationFn: removeKeyword,
      onSuccess: () => invalidateSectionsAndMarkLists(['overview', 'keywords', 'logs'])
    }),
    setKeywordVisibility: useMutation({
      mutationFn: setKeywordVisibility,
      onSuccess: () => invalidateSectionsAndMarkLists(['overview', 'keywords', 'logs'])
    }),
    reorderKeywords: useMutation({
      mutationFn: reorderKeywords,
      onSuccess: () => invalidateSectionsAndMarkLists(['overview', 'keywords', 'logs'])
    }),
    saveConclusion: useMutation({
      mutationFn: saveConclusion,
      onSuccess: async () => {
        await Promise.all([
          invalidateSectionsAndMarkLists(['overview', 'logs']),
          qc.invalidateQueries({
            queryKey: ['research', session.workspaceId, 'detail'],
            refetchType: 'none'
          }),
          qc.invalidateQueries({
            queryKey: ['research', session.workspaceId, 'logs'],
            refetchType: 'none'
          }),
          qc.invalidateQueries({ queryKey: ['screening', session.workspaceId] })
        ]);
      }
    }),
    saveCostPlan: useMutation({
      mutationFn: saveCostPlan,
      onSuccess: () => invalidateSectionsAndMarkLists(['overview', 'cost_plans', 'logs'])
    }),
    deleteCostPlan: useMutation({
      mutationFn: deleteCostPlan,
      onSuccess: () => invalidateSectionsAndMarkLists(['overview', 'cost_plans', 'logs'])
    }),
    setActiveCostPlan: useMutation({
      mutationFn: setActiveCostPlan,
      onSuccess: () => invalidateSectionsAndMarkLists(['overview', 'cost_plans', 'logs'])
    }),
    saveReviewInsight: useMutation({
      mutationFn: saveReviewInsight,
      onSuccess: () => invalidateSectionsAndMarkLists(['overview', 'reviews', 'logs'])
    }),
    deleteReviewInsight: useMutation({
      mutationFn: deleteReviewInsight,
      onSuccess: () => invalidateSectionsAndMarkLists(['overview', 'reviews', 'logs'])
    }),
    fetchProductFromAmazon: useMutation({
      mutationFn: fetchResearchProductFromAmazon,
      onSuccess: () => invalidateSectionsAndMarkLists(['overview', 'competitor_points', 'logs'])
    }),
    confirmAmazonProductDiffs: useMutation({
      mutationFn: confirmResearchAmazonProductDiffs,
      onSuccess: () => invalidateSectionsAndMarkLists(['overview', 'competitor_points', 'logs'])
    }),
    fetchProductBatch: useMutation({ mutationFn: fetchResearchProductFromAmazon }),
    refreshProductBatch: () =>
      invalidateSectionsAndMarkLists(['overview', 'competitor_points', 'logs']),
    fetchReviewsFromAmazon: useMutation({
      mutationFn: fetchResearchReviewsFromAmazon
    }),
    translateReviewBatch: useMutation({ mutationFn: translateResearchContent }),
    refreshReviewBatch: (titles = false) =>
      invalidateSectionsAndMarkLists(
        titles
          ? ['overview', 'competitor_points', 'reviews', 'logs']
          : ['overview', 'reviews', 'logs']
      ),
    confirmAmazonReviewDiffs: useMutation({
      mutationFn: confirmResearchAmazonReviewDiffs
    }),
    translateContent: useMutation({
      mutationFn: translateResearchContent,
      onSuccess: (_, v) =>
        v.includeKeywords && v.includeReviews === false && v.includeTitles === false
          ? invalidateSectionsAndMarkLists(['keywords', 'logs', 'overview'])
          : invalidateRecord()
    }),
    analyzeReviews: useMutation({
      mutationFn: analyzeResearchReviews,
      onSuccess: async (_result, variables) => {
        await Promise.all([
          qc.invalidateQueries({
            queryKey: researchKeys.reviewAnalysis(
              session.workspaceId,
              variables.marketplace,
              variables.researchId,
              variables.asin
            )
          }),
          markListsStale(variables.marketplace)
        ]);
      }
    }),
    applyReviewAnalysisInsights: useMutation({
      mutationFn: applyReviewAnalysisInsights,
      onSuccess: async () => {
        await Promise.all([
          invalidateSectionsAndMarkLists(['overview', 'reviews', 'logs']),
          qc.invalidateQueries({
            queryKey: ['research', session.workspaceId, 'review-analysis', marketplace, researchId]
          })
        ]);
      }
    })
  };
}

export function useCommitImport(_marketplace: string) {
  const session = useSellerSession();
  const qc = useQueryClient();
  return useMutation({
    mutationFn: commitImport,
    onSuccess: () => {
      void qc.invalidateQueries({
        queryKey: researchKeys.all(session.workspaceId)
      });
    }
  });
}

export function useResolveImportConflicts() {
  return useMutation({
    mutationFn: resolveImportConflicts
  });
}

export { listLogs, listResearchReviews };
