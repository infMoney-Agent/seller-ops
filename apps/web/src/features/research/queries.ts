import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useSellerSession } from '@/features/auth/session';
import {
  analyzeResearchReviews,
  applyReviewAnalysisInsights,
  attachKeyword,
  batchSetCompetitors,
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
import type { ListResearchFilters } from './types';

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
  endMonth?: string
) {
  const session = useSellerSession();
  return useQuery({
    queryKey: researchKeys.detail(
      session.workspaceId,
      marketplace,
      researchId || '',
      months,
      endMonth
    ),
    queryFn: ({ signal }) => getResearchDetail(marketplace, researchId!, months, endMonth, signal),
    enabled: Boolean(researchId),
    staleTime: 30_000
  });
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
    mutationFn: ({ marketplace, asin }: { marketplace: string; asin: string }) =>
      ensureResearch(marketplace, asin),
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

  const invalidateRecord = () => Promise.all([invalidateDetailAndLogs(), markListsStale()]);

  return {
    setCompetitor: useMutation({
      mutationFn: setCompetitor,
      onSuccess: invalidateRecord
    }),
    batchSetCompetitors: useMutation({
      mutationFn: batchSetCompetitors,
      onSuccess: invalidateRecord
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
      onSuccess: invalidateDetailAndLogs
    }),
    removeKeyword: useMutation({
      mutationFn: removeKeyword,
      onSuccess: invalidateDetailAndLogs
    }),
    setKeywordVisibility: useMutation({
      mutationFn: setKeywordVisibility,
      onSuccess: invalidateDetailAndLogs
    }),
    reorderKeywords: useMutation({
      mutationFn: reorderKeywords,
      onSuccess: invalidateDetailAndLogs
    }),
    saveConclusion: useMutation({
      mutationFn: saveConclusion,
      onSuccess: async () => {
        await Promise.all([
          invalidateRecord(),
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
      onSuccess: invalidateDetailAndLogs
    }),
    deleteCostPlan: useMutation({
      mutationFn: deleteCostPlan,
      onSuccess: invalidateDetailAndLogs
    }),
    setActiveCostPlan: useMutation({
      mutationFn: setActiveCostPlan,
      onSuccess: invalidateDetailAndLogs
    }),
    saveReviewInsight: useMutation({
      mutationFn: saveReviewInsight,
      onSuccess: invalidateRecord
    }),
    deleteReviewInsight: useMutation({
      mutationFn: deleteReviewInsight,
      onSuccess: invalidateRecord
    }),
    fetchProductFromAmazon: useMutation({
      mutationFn: fetchResearchProductFromAmazon,
      onSuccess: invalidateRecord
    }),
    confirmAmazonProductDiffs: useMutation({
      mutationFn: confirmResearchAmazonProductDiffs,
      onSuccess: invalidateRecord
    }),
    fetchReviewsFromAmazon: useMutation({
      mutationFn: fetchResearchReviewsFromAmazon,
      onSuccess: invalidateRecord
    }),
    confirmAmazonReviewDiffs: useMutation({
      mutationFn: confirmResearchAmazonReviewDiffs,
      onSuccess: invalidateRecord
    }),
    translateContent: useMutation({
      mutationFn: translateResearchContent,
      onSuccess: invalidateRecord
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
          invalidateRecord(),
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
