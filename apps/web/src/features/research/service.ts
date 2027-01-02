import { newOperationId } from '../research/types';
import {
  ResearchApiError,
  type AnalyzeResearchReviewsResult,
  type ApplyReviewAnalysisCandidateInput,
  type ApplyReviewAnalysisInsightsResult,
  type AuditLogItem,
  type CommitImportResult,
  type ComparisonSummary,
  type CompetitorItem,
  type CompetitorRole,
  type ConfirmResearchAmazonProductDiffsResult,
  type ConfirmResearchAmazonReviewDiffsResult,
  type ConflictChoice,
  type CostPlan,
  type CostPlanInput,
  type FetchResearchProductFromAmazonResult,
  type FetchResearchReviewsFromAmazonResult,
  type ListResearchFilters,
  type ListResearchReviewsResult,
  type MutationResult,
  type ResearchDetail,
  type ResearchImportKind,
  type ResearchImportPreview,
  type ResearchKeyword,
  type ResearchListResponse,
  type ResearchRecord,
  type ResearchStatus,
  type ReviewAnalysisReport,
  type ReviewInsight,
  type ReviewInsightInput,
  type TranslateResearchContentResult
} from './types';

async function researchFetch<T>(path: string, init: RequestInit = {}): Promise<T> {
  const res = await fetch(`/api/ecom/research/${path}`, {
    credentials: 'same-origin',
    cache: 'no-store',
    ...init,
    headers: {
      ...(init.body && !(init.body instanceof FormData)
        ? { 'Content-Type': 'application/json' }
        : {}),
      ...init.headers
    }
  });
  const text = await res.text();
  let json: Record<string, unknown> = {};
  if (text) {
    try {
      json = JSON.parse(text) as Record<string, unknown>;
    } catch {
      json = { message: text };
    }
  }
  if (!res.ok) {
    throw new ResearchApiError(
      String(json.message || '请求失败'),
      res.status,
      String(json.reason || 'UNKNOWN_ERROR'),
      json.current_version ? String(json.current_version) : undefined,
      json.field_violations as Record<string, string> | undefined
    );
  }
  return json as T;
}

export async function ensureResearch(
  marketplace: string,
  asin: string,
  options?: { name?: string; createNew?: boolean }
): Promise<ResearchRecord> {
  const res = await researchFetch<{ record: ResearchRecord }>('ensure', {
    method: 'POST',
    body: JSON.stringify({
      marketplace,
      asin,
      ...(options?.name ? { name: options.name } : {}),
      ...(options?.createNew ? { createNew: true } : {})
    })
  });
  return res.record;
}

export async function listResearch(
  filters: ListResearchFilters,
  signal?: AbortSignal
): Promise<ResearchListResponse> {
  const params = new URLSearchParams();
  params.set('marketplace', filters.marketplace || 'US');
  params.set('months', String(filters.months || 12));
  if (filters.endMonth) params.set('end_month', filters.endMonth);
  if (filters.keyword?.trim()) params.set('keyword', filters.keyword.trim());
  for (const st of filters.statuses || []) {
    params.append('status', st);
  }
  if (filters.manualStatus) params.set('manual_status', filters.manualStatus);
  if (filters.highMarginOnly) params.set('high_margin_only', 'true');
  if (filters.minProfitMarginBp !== undefined) {
    params.set('min_profit_margin_bp', String(filters.minProfitMarginBp));
  }
  filters.trendLevels?.forEach((level) => params.append('trend_level', level));
  if (filters.uptrendOnly) params.set('uptrend_only', 'true');
  if (filters.sortBy) params.set('sort_by', filters.sortBy);
  if (filters.descending !== undefined) {
    params.set('descending', filters.descending ? 'true' : 'false');
  }
  params.set('page', String(filters.page || 1));
  params.set('page_size', String(filters.pageSize || 20));
  return researchFetch<ResearchListResponse>(`list?${params.toString()}`, {
    method: 'GET',
    signal
  });
}

export async function getResearchDetail(
  marketplace: string,
  researchId: string,
  months: 12 | 24,
  endMonth?: string,
  signal?: AbortSignal,
  options?: {
    sections?: import('./types').ResearchDetailSection[];
    keywordSeriesMonths?: 12 | 24 | 60;
  }
): Promise<ResearchDetail> {
  const params = new URLSearchParams({
    marketplace: marketplace || 'US',
    months: String(months || 12)
  });
  if (endMonth) params.set('end_month', endMonth);
  if (options?.sections && options.sections.length > 0) {
    params.set('sections', options.sections.join(','));
  }
  if (options?.keywordSeriesMonths) {
    params.set('keyword_series_months', String(options.keywordSeriesMonths));
  }
  const res = await researchFetch<{ detail: ResearchDetail }>(
    `records/${encodeURIComponent(researchId)}?${params.toString()}`,
    { method: 'GET', signal }
  );
  return res.detail;
}

export async function searchKeywords(
  marketplace: string,
  query: string,
  cursor?: string,
  pageSize = 20,
  signal?: AbortSignal
): Promise<{ items: ResearchKeyword[]; nextCursor?: string }> {
  const params = new URLSearchParams({
    marketplace: marketplace || 'US',
    q: query,
    page_size: String(pageSize)
  });
  if (cursor) params.set('cursor', cursor);
  return researchFetch<{ items: ResearchKeyword[]; nextCursor?: string }>(
    `keywords/search?${params.toString()}`,
    { method: 'GET', signal }
  );
}

export interface SetCompetitorResult extends MutationResult {
  competitor?: CompetitorItem;
  comparison?: ComparisonSummary;
  hasKeywords?: boolean;
  targetSelected?: boolean;
}

export async function setCompetitor(params: {
  marketplace: string;
  researchId: string;
  expectedVersion: string;
  operationId: string;
  asin: string;
  role: CompetitorRole;
  selected?: boolean;
  sortOrder?: number;
  months?: 12 | 24;
  endMonth?: string;
}): Promise<SetCompetitorResult> {
  const res = await researchFetch<{
    result: MutationResult;
    competitor?: CompetitorItem;
    comparison?: ComparisonSummary;
    hasKeywords?: boolean;
    targetSelected?: boolean;
  }>(`records/${encodeURIComponent(params.researchId)}/competitors`, {
    method: 'POST',
    body: JSON.stringify({
      marketplace: params.marketplace,
      expectedVersion: params.expectedVersion,
      operationId: params.operationId,
      asin: params.asin,
      role: params.role,
      ...(params.selected !== undefined ? { selected: params.selected } : {}),
      ...(params.sortOrder !== undefined ? { sortOrder: params.sortOrder } : {}),
      ...(params.months !== undefined ? { months: params.months } : {}),
      ...(params.endMonth ? { endMonth: params.endMonth } : {})
    })
  });
  return {
    ...res.result,
    competitor: res.competitor,
    comparison: res.comparison,
    hasKeywords: res.hasKeywords,
    targetSelected: res.targetSelected
  };
}

export interface BatchCompetitorItemInput {
  asin: string;
  role: CompetitorRole;
  selected: boolean;
}

export interface BatchSetCompetitorsResponse {
  result: MutationResult;
  addedCount: number;
  updatedCount: number;
  skippedAsins: string[];
}

export async function batchSetCompetitors(params: {
  marketplace: string;
  researchId: string;
  expectedVersion: string;
  operationId: string;
  items: BatchCompetitorItemInput[];
}): Promise<BatchSetCompetitorsResponse> {
  return researchFetch<BatchSetCompetitorsResponse>(
    `records/${encodeURIComponent(params.researchId)}/competitors/batch`,
    {
      method: 'POST',
      body: JSON.stringify({
        marketplace: params.marketplace,
        expectedVersion: params.expectedVersion,
        operationId: params.operationId,
        items: params.items
      })
    }
  );
}

export async function batchUpdateCompetitorValueMetrics(params: {
  marketplace: string;
  researchId: string;
  expectedVersion: string;
  operationId: string;
  items: import('./types').CompetitorValueMetricsPatch[];
}): Promise<import('./types').BatchUpdateCompetitorValueMetricsResponse> {
  return researchFetch<import('./types').BatchUpdateCompetitorValueMetricsResponse>(
    `records/${encodeURIComponent(params.researchId)}/competitors/value-metrics`,
    {
      method: 'POST',
      body: JSON.stringify({
        marketplace: params.marketplace,
        expectedVersion: params.expectedVersion,
        operationId: params.operationId,
        items: params.items
      })
    }
  );
}

export async function removeCompetitor(params: {
  marketplace: string;
  researchId: string;
  expectedVersion: string;
  operationId: string;
  asin: string;
  delistFromLibrary?: boolean;
}): Promise<MutationResult> {
  const res = await researchFetch<{ result: MutationResult }>(
    `records/${encodeURIComponent(params.researchId)}/competitors/${encodeURIComponent(params.asin)}`,
    {
      method: 'DELETE',
      body: JSON.stringify({
        marketplace: params.marketplace,
        expectedVersion: params.expectedVersion,
        operationId: params.operationId,
        delistFromLibrary: params.delistFromLibrary ?? false
      })
    }
  );
  return res.result;
}

export interface SwitchPrimarySubjectResponse {
  result: MutationResult;
  targetAsin: string;
  previousTargetAsin: string;
}

export async function switchPrimarySubject(params: {
  marketplace: string;
  researchId: string;
  expectedVersion: string;
  operationId: string;
  targetAsin: string;
}): Promise<SwitchPrimarySubjectResponse> {
  return researchFetch<SwitchPrimarySubjectResponse>(
    `records/${encodeURIComponent(params.researchId)}/primary-subject`,
    {
      method: 'POST',
      body: JSON.stringify({
        marketplace: params.marketplace,
        expectedVersion: params.expectedVersion,
        operationId: params.operationId,
        targetAsin: params.targetAsin
      })
    }
  );
}

export async function attachKeyword(params: {
  marketplace: string;
  researchId: string;
  expectedVersion: string;
  operationId: string;
  keywordId?: string;
  keywordText?: string;
  trafficShareBp?: number;
  trafficAsOf?: string;
  subjectAsin?: string;
}): Promise<MutationResult> {
  const res = await researchFetch<{ result: MutationResult }>(
    `records/${encodeURIComponent(params.researchId)}/keywords`,
    {
      method: 'POST',
      body: JSON.stringify({
        marketplace: params.marketplace,
        expectedVersion: params.expectedVersion,
        operationId: params.operationId,
        keywordId: params.keywordId || '0',
        ...(params.keywordText ? { keywordText: params.keywordText } : {}),
        ...(params.trafficShareBp !== undefined ? { trafficShareBp: params.trafficShareBp } : {}),
        ...(params.trafficAsOf ? { trafficAsOf: params.trafficAsOf } : {}),
        ...(params.subjectAsin ? { subjectAsin: params.subjectAsin } : {})
      })
    }
  );
  return res.result;
}

export async function removeKeyword(params: {
  marketplace: string;
  researchId: string;
  expectedVersion: string;
  operationId: string;
  keywordId: string;
  subjectAsin?: string;
}): Promise<MutationResult> {
  const res = await researchFetch<{ result: MutationResult }>(
    `records/${encodeURIComponent(params.researchId)}/keywords/${encodeURIComponent(params.keywordId)}`,
    {
      method: 'DELETE',
      body: JSON.stringify({
        marketplace: params.marketplace,
        expectedVersion: params.expectedVersion,
        operationId: params.operationId,
        ...(params.subjectAsin ? { subjectAsin: params.subjectAsin } : {})
      })
    }
  );
  return res.result;
}

export async function setKeywordVisibility(params: {
  marketplace: string;
  researchId: string;
  expectedVersion: string;
  operationId: string;
  keywordId: string;
  visible: boolean;
}): Promise<MutationResult> {
  const res = await researchFetch<{ result: MutationResult }>(
    `records/${encodeURIComponent(params.researchId)}/keywords/${encodeURIComponent(params.keywordId)}/visibility`,
    {
      method: 'PATCH',
      body: JSON.stringify({
        marketplace: params.marketplace,
        expectedVersion: params.expectedVersion,
        operationId: params.operationId,
        visible: params.visible
      })
    }
  );
  return res.result;
}

export async function reorderKeywords(params: {
  subjectAsin?: string;
  marketplace: string;
  researchId: string;
  expectedVersion: string;
  operationId: string;
  keywordIds: string[];
}): Promise<MutationResult> {
  const res = await researchFetch<{ result: MutationResult }>(
    `records/${encodeURIComponent(params.researchId)}/keywords/reorder`,
    {
      method: 'PUT',
      body: JSON.stringify({
        marketplace: params.marketplace,
        expectedVersion: params.expectedVersion,
        operationId: params.operationId,
        subjectAsin: params.subjectAsin,
        keywordIds: params.keywordIds
      })
    }
  );
  return res.result;
}

export async function saveConclusion(params: {
  marketplace: string;
  researchId: string;
  expectedVersion: string;
  operationId: string;
  status: ResearchStatus;
  noteTrend: string;
  noteDiff: string;
  noteSummary: string;
  rejectCompetitorAsins?: string[];
}): Promise<MutationResult> {
  const res = await researchFetch<{ result: MutationResult }>(
    `records/${encodeURIComponent(params.researchId)}/conclusion`,
    {
      method: 'PUT',
      body: JSON.stringify({
        marketplace: params.marketplace,
        expectedVersion: params.expectedVersion,
        operationId: params.operationId,
        status: params.status,
        noteTrend: params.noteTrend,
        noteDiff: params.noteDiff,
        noteSummary: params.noteSummary,
        rejectCompetitorAsins: params.rejectCompetitorAsins ?? []
      })
    }
  );
  return res.result;
}

export async function saveCostPlan(params: {
  analysisAsin?: string;
  ownerResearchId?: string;
  targetGroupId?: string;
  updateBenchmark?: boolean;
  marketplace: string;
  researchId: string;
  expectedVersion: string;
  operationId: string;
  planId?: string;
  input: CostPlanInput;
}): Promise<{ result: MutationResult; plan: CostPlan }> {
  const endpoint = params.planId
    ? `records/${encodeURIComponent(params.researchId)}/cost-plans/${encodeURIComponent(params.planId)}`
    : `records/${encodeURIComponent(params.researchId)}/cost-plans`;
  return researchFetch<{ result: MutationResult; plan: CostPlan }>(endpoint, {
    method: params.planId ? 'PUT' : 'POST',
    body: JSON.stringify({
      marketplace: params.marketplace,
      expectedVersion: params.expectedVersion,
      operationId: params.operationId,
      ownerResearchId: params.ownerResearchId,
      targetGroupId: params.targetGroupId,
      analysisAsin: params.planId ? undefined : params.analysisAsin,
      updateBenchmark: params.updateBenchmark,
      ...(params.planId ? { planId: params.planId } : {}),
      input: params.input
    })
  });
}

export async function deleteCostPlan(params: {
  marketplace: string;
  researchId: string;
  expectedVersion: string;
  operationId: string;
  planId: string;
}): Promise<MutationResult> {
  const res = await researchFetch<{ result: MutationResult }>(
    `records/${encodeURIComponent(params.researchId)}/cost-plans/${encodeURIComponent(params.planId)}`,
    {
      method: 'DELETE',
      body: JSON.stringify({
        marketplace: params.marketplace,
        expectedVersion: params.expectedVersion,
        operationId: params.operationId
      })
    }
  );
  return res.result;
}

export async function setActiveCostPlan(params: {
  marketplace: string;
  researchId: string;
  expectedVersion: string;
  operationId: string;
  planId: string;
}): Promise<MutationResult> {
  const res = await researchFetch<{ result: MutationResult }>(
    `records/${encodeURIComponent(params.researchId)}/cost-plans/${encodeURIComponent(params.planId)}/active`,
    {
      method: 'POST',
      body: JSON.stringify({
        marketplace: params.marketplace,
        expectedVersion: params.expectedVersion,
        operationId: params.operationId
      })
    }
  );
  return res.result;
}

export async function saveReviewInsight(params: {
  ownerResearchId?: string;
  marketplace: string;
  researchId: string;
  expectedVersion: string;
  operationId: string;
  insightId?: string;
  input: ReviewInsightInput;
}): Promise<{ result: MutationResult; insight: ReviewInsight }> {
  const endpoint = params.insightId
    ? `records/${encodeURIComponent(params.researchId)}/review-insights/${encodeURIComponent(params.insightId)}`
    : `records/${encodeURIComponent(params.researchId)}/review-insights`;
  return researchFetch<{ result: MutationResult; insight: ReviewInsight }>(endpoint, {
    method: params.insightId ? 'PUT' : 'POST',
    body: JSON.stringify({
      marketplace: params.marketplace,
      expectedVersion: params.expectedVersion,
      operationId: params.operationId,
      ownerResearchId: params.ownerResearchId,
      ...(params.insightId ? { insightId: params.insightId } : {}),
      input: params.input
    })
  });
}

export async function deleteReviewInsight(params: {
  marketplace: string;
  researchId: string;
  expectedVersion: string;
  operationId: string;
  insightId: string;
}): Promise<MutationResult> {
  const res = await researchFetch<{ result: MutationResult }>(
    `records/${encodeURIComponent(params.researchId)}/review-insights/${encodeURIComponent(params.insightId)}`,
    {
      method: 'DELETE',
      body: JSON.stringify({
        marketplace: params.marketplace,
        expectedVersion: params.expectedVersion,
        operationId: params.operationId
      })
    }
  );
  return res.result;
}

export async function listLogs(
  marketplace: string,
  researchId: string,
  cursor?: string,
  pageSize = 20,
  signal?: AbortSignal
): Promise<{ items: AuditLogItem[]; nextCursor?: string }> {
  const params = new URLSearchParams({
    marketplace: marketplace || 'US',
    page_size: String(pageSize)
  });
  if (cursor) params.set('cursor', cursor);
  return researchFetch<{ items: AuditLogItem[]; nextCursor?: string }>(
    `records/${encodeURIComponent(researchId)}/logs?${params.toString()}`,
    { method: 'GET', signal }
  );
}

interface RawPreviewHTTP {
  batch_id: string | number;
  preview_token?: string;
  status: string;
}

export async function loadAllImportPreviewRows(
  marketplace: string,
  preview: ResearchImportPreview
): Promise<ResearchImportPreview> {
  const rows = [...preview.rows];
  for (let page = 2; rows.length < preview.rowCount; page++) {
    const next = await getImportPreview(marketplace, preview.batchId, page, 100);
    if (!next.rows.length) {
      throw new Error('导入预览分页不完整，请重新生成预览。');
    }
    rows.push(...next.rows);
  }
  return { ...preview, rows };
}

export async function previewImportFile(params: {
  marketplace: string;
  kind: ResearchImportKind;
  file: File;
  source?: string;
}): Promise<ResearchImportPreview> {
  const marketplace = params.marketplace || 'US';
  const form = new FormData();
  form.set('marketplace', marketplace);
  form.set('kind', params.kind);
  // The Go CSV parser reads source from mapping_json. Leave manual uploads
  // on their existing default mapping.
  if (params.source) {
    form.set('mapping_json', JSON.stringify({ version: 1, source: params.source }));
  }
  form.set('file', params.file);
  const raw = await researchFetch<RawPreviewHTTP>('imports/preview', {
    method: 'POST',
    body: form
  });
  const batchId = String(raw.batch_id);
  const firstPage = await getImportPreview(marketplace, batchId, 1, 100);
  const preview = await loadAllImportPreviewRows(marketplace, firstPage);
  return {
    ...preview,
    batchId,
    previewToken: raw.preview_token,
    status: preview.status || raw.status
  };
}

export async function getImportPreview(
  marketplace: string,
  batchId: string,
  page = 1,
  pageSize = 50
): Promise<ResearchImportPreview> {
  const params = new URLSearchParams({
    marketplace: marketplace || 'US',
    page: String(page),
    page_size: String(pageSize)
  });
  const res = await researchFetch<{ preview: ResearchImportPreview }>(
    `imports/${encodeURIComponent(batchId)}?${params.toString()}`,
    { method: 'GET' }
  );
  return res.preview;
}

export async function resolveImportConflicts(params: {
  marketplace: string;
  batchId: string;
  previewToken: string;
  resolutions: Array<{ rowNumber: number; choice: ConflictChoice }>;
}): Promise<ResearchImportPreview> {
  const marketplace = params.marketplace || 'US';
  const chunkSize = 100;
  let latestPreview: ResearchImportPreview | null = null;
  for (let i = 0; i < params.resolutions.length; i += chunkSize) {
    const chunk = params.resolutions.slice(i, i + chunkSize);
    const res = await researchFetch<{ preview: ResearchImportPreview }>(
      `imports/${encodeURIComponent(params.batchId)}/resolve`,
      {
        method: 'POST',
        body: JSON.stringify({
          marketplace,
          previewToken: params.previewToken,
          resolutions: chunk
        })
      }
    );
    latestPreview = res.preview;
  }
  if (!latestPreview) {
    throw new Error('请先选择需要处理的预览行。');
  }
  return loadAllImportPreviewRows(marketplace, latestPreview);
}

export async function commitImport(params: {
  marketplace: string;
  batchId: string;
  previewToken: string;
}): Promise<CommitImportResult> {
  return researchFetch<CommitImportResult>(`imports/${encodeURIComponent(params.batchId)}/commit`, {
    method: 'POST',
    body: JSON.stringify({
      marketplace: params.marketplace,
      previewToken: params.previewToken
    })
  });
}

export async function fetchResearchProductFromAmazon(params: {
  marketplace: string;
  researchId: string;
  asin: string;
  pageHtml?: string;
  pageUrl?: string;
  clientSource?: string;
}): Promise<FetchResearchProductFromAmazonResult> {
  return researchFetch<FetchResearchProductFromAmazonResult>(
    `records/${encodeURIComponent(params.researchId)}/products/${encodeURIComponent(params.asin)}/amazon/fetch`,
    {
      method: 'POST',
      body: JSON.stringify({
        marketplace: params.marketplace,
        ...(params.pageHtml ? { pageHtml: params.pageHtml } : {}),
        ...(params.pageUrl ? { pageUrl: params.pageUrl } : {}),
        ...(params.clientSource ? { clientSource: params.clientSource } : {})
      })
    }
  );
}

export async function confirmResearchAmazonProductDiffs(params: {
  marketplace: string;
  researchId: string;
  asin: string;
  confirmToken: string;
  selectedFields: string[];
}): Promise<ConfirmResearchAmazonProductDiffsResult> {
  return researchFetch<ConfirmResearchAmazonProductDiffsResult>(
    `records/${encodeURIComponent(params.researchId)}/products/${encodeURIComponent(params.asin)}/amazon/confirm`,
    {
      method: 'POST',
      body: JSON.stringify({
        marketplace: params.marketplace,
        confirmToken: params.confirmToken,
        selectedFields: params.selectedFields
      })
    }
  );
}

export async function fetchResearchReviewsFromAmazon(params: {
  marketplace: string;
  researchId: string;
  asin: string;
  page?: number;
  pageHtml?: string;
  pageUrl?: string;
  clientSource?: string;
}): Promise<FetchResearchReviewsFromAmazonResult> {
  return researchFetch<FetchResearchReviewsFromAmazonResult>(
    `records/${encodeURIComponent(params.researchId)}/reviews/amazon/fetch`,
    {
      method: 'POST',
      body: JSON.stringify({
        marketplace: params.marketplace,
        asin: params.asin,
        page: params.page ?? 1,
        ...(params.pageHtml ? { pageHtml: params.pageHtml } : {}),
        ...(params.pageUrl ? { pageUrl: params.pageUrl } : {}),
        ...(params.clientSource ? { clientSource: params.clientSource } : {})
      })
    }
  );
}

export async function confirmResearchAmazonReviewDiffs(params: {
  marketplace: string;
  researchId: string;
  asin: string;
  confirmToken: string;
  selectedReviewIds: string[];
}): Promise<ConfirmResearchAmazonReviewDiffsResult> {
  return researchFetch<ConfirmResearchAmazonReviewDiffsResult>(
    `records/${encodeURIComponent(params.researchId)}/reviews/amazon/confirm`,
    {
      method: 'POST',
      body: JSON.stringify({
        marketplace: params.marketplace,
        asin: params.asin,
        confirmToken: params.confirmToken,
        selectedReviewIds: params.selectedReviewIds
      })
    }
  );
}

export async function listResearchReviews(params: {
  labelGroupId?: string;
  page?: number;
  pageSize?: number;
  summaryOnly?: boolean;
  translationQueue?: boolean;
  anchorId?: string;
  signal?: AbortSignal;
  marketplace: string;
  researchId: string;
  asin?: string;
  insightType?: string;
  rating?: number;
  keyword?: string;
}): Promise<ListResearchReviewsResult> {
  const qs = new URLSearchParams({ marketplace: params.marketplace });
  if (params.labelGroupId) qs.set('label_group_id', params.labelGroupId);
  if (params.asin) qs.set('asin', params.asin);
  if (params.page) qs.set('page', String(params.page));
  if (params.pageSize) qs.set('page_size', String(params.pageSize));
  if (params.summaryOnly) qs.set('summary_only', '1');
  if (params.translationQueue) qs.set('translation_queue', '1');
  if (params.anchorId) qs.set('anchor_id', params.anchorId);
  if (params.insightType) qs.set('insight_type', params.insightType);
  if (params.rating) qs.set('rating', String(params.rating));
  if (params.keyword) qs.set('keyword', params.keyword);
  return researchFetch<ListResearchReviewsResult>(
    `records/${encodeURIComponent(params.researchId)}/reviews?${qs.toString()}`,
    { method: 'GET', signal: params.signal }
  );
}

export async function translateResearchContent(params: {
  marketplace: string;
  researchId: string;
  includeTitles?: boolean;
  includeReviews?: boolean;
  includeKeywords?: boolean;
  reviewIds?: string[];
}): Promise<TranslateResearchContentResult> {
  return researchFetch<TranslateResearchContentResult>(
    `records/${encodeURIComponent(params.researchId)}/translate`,
    {
      method: 'POST',
      body: JSON.stringify({
        marketplace: params.marketplace,
        ...(params.includeTitles !== undefined ? { includeTitles: params.includeTitles } : {}),
        ...(params.includeReviews !== undefined ? { includeReviews: params.includeReviews } : {}),
        ...(params.includeKeywords !== undefined
          ? { includeKeywords: params.includeKeywords }
          : {}),
        ...(params.reviewIds?.length ? { reviewIds: params.reviewIds } : {})
      })
    }
  );
}

export async function analyzeResearchReviews(params: {
  marketplace: string;
  researchId: string;
  asin: string;
  minRating?: number;
  maxRating?: number;
  requestId: string;
}): Promise<AnalyzeResearchReviewsResult> {
  return researchFetch<AnalyzeResearchReviewsResult>(
    `records/${encodeURIComponent(params.researchId)}/review-analysis`,
    {
      method: 'POST',
      body: JSON.stringify({
        marketplace: params.marketplace,
        asin: params.asin,
        requestId: params.requestId,
        ...(params.minRating !== undefined ? { minRating: params.minRating } : {}),
        ...(params.maxRating !== undefined ? { maxRating: params.maxRating } : {})
      })
    }
  );
}

export async function getLatestReviewAnalysis(
  marketplace: string,
  researchId: string,
  asin: string,
  signal?: AbortSignal
): Promise<ReviewAnalysisReport | null> {
  const qs = new URLSearchParams({
    marketplace: marketplace || 'US',
    asin
  });
  const res = await researchFetch<{ report?: ReviewAnalysisReport }>(
    `records/${encodeURIComponent(researchId)}/review-analysis/latest?${qs.toString()}`,
    { method: 'GET', signal }
  );
  return res.report ?? null;
}

export async function applyReviewAnalysisInsights(params: {
  marketplace: string;
  researchId: string;
  expectedVersion: string;
  operationId: string;
  analysisId: string;
  candidates: ApplyReviewAnalysisCandidateInput[];
}): Promise<ApplyReviewAnalysisInsightsResult> {
  return researchFetch<ApplyReviewAnalysisInsightsResult>(
    `records/${encodeURIComponent(params.researchId)}/review-analysis/apply`,
    {
      method: 'POST',
      body: JSON.stringify({
        marketplace: params.marketplace,
        expectedVersion: params.expectedVersion,
        operationId: params.operationId,
        analysisId: params.analysisId,
        candidates: params.candidates
      })
    }
  );
}

export function manageResearch(
  record: ResearchRecord,
  input: {
    action: 'withdraw' | 'merge' | 'split' | 'rename';
    members: Pick<ResearchRecord, 'id' | 'version'>[];
    name: string;
    status?: ResearchStatus;
    operationId: string;
  }
) {
  return researchFetch<{ result: MutationResult }>(
    `records/${encodeURIComponent(record.id)}/manage`,
    {
      method: 'PUT',
      body: JSON.stringify({
        ...input,
        marketplace: record.marketplace,
        expectedVersion: record.version
      })
    }
  );
}

export function cleanupCompetitors(params: {
  researchId: string;
  marketplace: string;
  expectedVersion: string;
  operationId: string;
  asins: string[];
  action: 'remove' | 'exclude_avg';
  screeningSync: 'none' | 'exclude' | 'delete';
}) {
  return researchFetch<{
    result: MutationResult;
    affectedCount: number;
    screeningAffectedCount: number;
    protectedKeptCount: number;
    protectedResearchCount: number;
  }>(`records/${encodeURIComponent(params.researchId)}/competitors/cleanup`, {
    method: 'POST',
    body: JSON.stringify({
      marketplace: params.marketplace,
      expectedVersion: params.expectedVersion,
      operationId: params.operationId,
      asins: params.asins,
      action: params.action,
      screeningSync: params.screeningSync
    })
  });
}

export function saveResearchGroup(
  record: ResearchRecord,
  group: import('./types').ResearchLabelGroup,
  archive: boolean
) {
  return researchFetch<{ result: MutationResult }>(
    `records/${encodeURIComponent(record.id)}/groups`,
    {
      method: 'PUT',
      body: JSON.stringify({
        marketplace: record.marketplace,
        expectedVersion: record.version,
        operationId: newOperationId(),
        group,
        archive
      })
    }
  );
}
