import 'server-only';
import { createHmac, randomUUID } from 'node:crypto';
import { Code, ConnectError } from '@connectrpc/connect';
import { fromJson, toJson, type JsonObject, type Message } from '@bufbuild/protobuf';
import {
  AnalyzeResearchReviewsRequestSchema,
  AnalyzeResearchReviewsResponseSchema,
  ApplyReviewAnalysisInsightsRequestSchema,
  ApplyReviewAnalysisInsightsResponseSchema,
  AttachKeywordRequestSchema,
  AttachKeywordResponseSchema,
  BatchSetCompetitorsRequestSchema,
  BatchSetCompetitorsResponseSchema,
  BatchUpdateCompetitorValueMetricsRequestSchema,
  BatchUpdateCompetitorValueMetricsResponseSchema,
  CommitImportRequestSchema,
  CommitImportResponseSchema,
  ConfirmAmazonProductDiffsRequestSchema,
  ConfirmAmazonProductDiffsResponseSchema,
  ConfirmAmazonReviewDiffsRequestSchema,
  ConfirmAmazonReviewDiffsResponseSchema,
  DeleteCostPlanRequestSchema,
  DeleteCostPlanResponseSchema,
  DeleteReviewInsightRequestSchema,
  DeleteReviewInsightResponseSchema,
  EnsureResearchRequestSchema,
  EnsureResearchResponseSchema,
  FetchProductFromAmazonRequestSchema,
  FetchProductFromAmazonResponseSchema,
  FetchReviewsFromAmazonRequestSchema,
  FetchReviewsFromAmazonResponseSchema,
  GetImportPreviewRequestSchema,
  GetImportPreviewResponseSchema,
  GetLatestReviewAnalysisRequestSchema,
  GetLatestReviewAnalysisResponseSchema,
  GetResearchRequestSchema,
  GetResearchResponseSchema,
  ListLogsRequestSchema,
  ListLogsResponseSchema,
  ListResearchRequestSchema,
  ListResearchResponseSchema,
  ListReviewsRequestSchema,
  ListReviewsResponseSchema,
  RemoveCompetitorRequestSchema,
  RemoveCompetitorResponseSchema,
  RemoveKeywordRequestSchema,
  RemoveKeywordResponseSchema,
  ReorderKeywordsRequestSchema,
  ReorderKeywordsResponseSchema,
  ResearchService,
  ResolveImportConflictsRequestSchema,
  ResolveImportConflictsResponseSchema,
  SaveResearchGroupRequestSchema,
  SaveResearchGroupResponseSchema,
  ManageResearchRequestSchema,
  ManageResearchResponseSchema,
  CleanupCompetitorsRequestSchema,
  CleanupCompetitorsResponseSchema,
  SaveConclusionRequestSchema,
  SaveConclusionResponseSchema,
  SaveCostPlanRequestSchema,
  SaveCostPlanResponseSchema,
  SaveReviewInsightRequestSchema,
  SaveReviewInsightResponseSchema,
  SearchKeywordsRequestSchema,
  SearchKeywordsResponseSchema,
  SetActiveCostPlanRequestSchema,
  SetActiveCostPlanResponseSchema,
  SetCompetitorRequestSchema,
  SetCompetitorResponseSchema,
  SetKeywordVisibilityRequestSchema,
  SetKeywordVisibilityResponseSchema,
  SwitchPrimarySubjectRequestSchema,
  SwitchPrimarySubjectResponseSchema,
  TranslateResearchContentRequestSchema,
  TranslateResearchContentResponseSchema
} from '@/gen/sellerops/research/v1/research_pb';
import { ErrorDetailSchema } from '@/gen/sellerops/common/v1/error_pb';
import { getInternalConnectClient } from '@/lib/connect-transport';
import type { SellerSession } from '@/features/auth/session';

const SCREENING_API_URL = () => process.env.SCREENING_API_URL || 'http://127.0.0.1:18090';
const TO_JSON_OPTS = { alwaysEmitImplicit: true } as const;

export function signResearchHeaders(
  method: string,
  targetPath: string,
  session: SellerSession,
  secret: string
): Record<string, string> {
  const stamp = String(Math.floor(Date.now() / 1000));
  const signature = createHmac('sha256', secret)
    .update(
      [
        stamp,
        method,
        targetPath,
        String(session.id),
        String(session.workspaceId),
        session.role
      ].join('\n')
    )
    .digest('hex');
  return {
    'x-seller-user': String(session.id),
    'x-seller-workspace': String(session.workspaceId),
    'x-seller-role': session.role,
    'x-screening-time': stamp,
    'x-screening-signature': signature
  };
}

export function researchTimeoutMs(method: string, path: string) {
  return method === 'POST' && /^records\/[1-9]\d*\/review-analysis$/.test(path) ? 285000 : 120000;
}

function getClient(timeoutMs: number) {
  return getInternalConnectClient(ResearchService, SCREENING_API_URL(), timeoutMs);
}

function rpcCallOptions(
  rpcName: string,
  session: SellerSession,
  secret: string,
  signal: AbortSignal
) {
  const procedure = '/' + ResearchService.typeName + '/' + rpcName;
  return {
    signal,
    headers: signResearchHeaders('POST', procedure, session, secret)
  };
}

async function readJsonBody(request: Request): Promise<JsonObject> {
  const text = await request.text();
  if (!text.trim()) return {};
  try {
    const parsed = JSON.parse(text);
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      return parsed as JsonObject;
    }
    throw new ConnectError('请求体必须为 JSON 对象', Code.InvalidArgument);
  } catch (err) {
    if (err instanceof ConnectError) throw err;
    throw new ConnectError('请求体不是有效的 JSON', Code.InvalidArgument);
  }
}

function parseIntParam(value: string | null, fallback?: number): number | undefined {
  if (value === null || value === '') return fallback;
  const n = Number(value);
  return Number.isFinite(n) ? Math.trunc(n) : fallback;
}

function parseBoolParam(value: string | null): boolean {
  return value === 'true' || value === '1';
}

function buildRecordKey(marketplace: string | null | undefined, researchId: string): JsonObject {
  return {
    marketplace: (marketplace || 'US').toUpperCase(),
    researchId
  };
}

function buildMutationMeta(
  marketplace: string | undefined,
  researchId: string,
  body: JsonObject
): JsonObject {
  return {
    key: buildRecordKey(marketplace, researchId),
    ownerResearchId: String(body.ownerResearchId || '0'),
    expectedVersion: String(body.expectedVersion ?? body.expected_version ?? '0'),
    operationId: String(body.operationId ?? body.operation_id ?? '')
  };
}

const uintId = '([1-9][0-9]{0,19})';

export async function dispatchResearchRPC(
  request: Request,
  url: URL,
  path: string,
  session: SellerSession,
  secret: string,
  signal: AbortSignal
): Promise<{ status: number; body: unknown } | null> {
  const client = getClient(researchTimeoutMs(request.method, path));
  const method = request.method;
  const mp = url.searchParams.get('marketplace') || 'US';

  // POST ensure
  if (method === 'POST' && path === 'ensure') {
    const body = await readJsonBody(request);
    const req = fromJson(
      EnsureResearchRequestSchema,
      {
        marketplace: String(body.marketplace || mp).toUpperCase(),
        asin: String(body.asin || ''),
        ...(typeof body.name === 'string' && body.name.trim() ? { name: body.name.trim() } : {}),
        ...(body.createNew === true ? { createNew: true } : {})
      },
      { ignoreUnknownFields: true }
    );
    const res = await client.ensureResearch(
      req,
      rpcCallOptions('EnsureResearch', session, secret, signal)
    );
    return { status: 200, body: toJson(EnsureResearchResponseSchema, res, TO_JSON_OPTS) };
  }

  // GET list
  if (method === 'GET' && path === 'list') {
    const statusesRaw = url.searchParams.getAll('status').filter(Boolean);
    const windowMonths = parseIntParam(url.searchParams.get('months'), 12) ?? 12;
    const endMonth = url.searchParams.get('end_month') || undefined;
    const manualStatus = url.searchParams.get('manual_status') || undefined;
    const minMarginRaw = parseIntParam(url.searchParams.get('min_profit_margin_bp'));
    const payload: JsonObject = {
      marketplace: mp.toUpperCase(),
      window: endMonth ? { months: windowMonths, endMonth } : { months: windowMonths },
      keyword: url.searchParams.get('keyword') || '',
      statuses: statusesRaw,
      highMarginOnly: parseBoolParam(url.searchParams.get('high_margin_only')),
      trendLevels: url.searchParams.getAll('trend_level'),
      uptrendOnly: parseBoolParam(url.searchParams.get('uptrend_only')),
      sortBy: url.searchParams.get('sort_by') || 'updated_at',
      descending: url.searchParams.has('descending')
        ? parseBoolParam(url.searchParams.get('descending'))
        : true,
      page: parseIntParam(url.searchParams.get('page'), 1) ?? 1,
      pageSize: parseIntParam(url.searchParams.get('page_size'), 20) ?? 20
    };
    if (manualStatus) payload.manualStatus = manualStatus;
    if (minMarginRaw !== undefined) payload.minProfitMarginBp = minMarginRaw;

    const req = fromJson(ListResearchRequestSchema, payload, { ignoreUnknownFields: true });
    const res = await client.listResearch(
      req,
      rpcCallOptions('ListResearch', session, secret, signal)
    );
    return { status: 200, body: toJson(ListResearchResponseSchema, res, TO_JSON_OPTS) };
  }

  // GET keywords/search
  if (method === 'GET' && path === 'keywords/search') {
    const cursor = url.searchParams.get('cursor') || undefined;
    const payload: JsonObject = {
      marketplace: mp.toUpperCase(),
      query: url.searchParams.get('q') || url.searchParams.get('query') || '',
      pageSize: parseIntParam(url.searchParams.get('page_size'), 20) ?? 20
    };
    if (cursor) payload.cursor = cursor;
    const req = fromJson(SearchKeywordsRequestSchema, payload, { ignoreUnknownFields: true });
    const res = await client.searchKeywords(
      req,
      rpcCallOptions('SearchKeywords', session, secret, signal)
    );
    return { status: 200, body: toJson(SearchKeywordsResponseSchema, res, TO_JSON_OPTS) };
  }

  // GET records/{id}
  let m = method === 'GET' ? new RegExp(`^records/${uintId}$`).exec(path) : null;
  if (m) {
    const windowMonths = parseIntParam(url.searchParams.get('months'), 12) ?? 12;
    const endMonth = url.searchParams.get('end_month') || undefined;
    const sectionMap: Record<string, string> = {
      overview: 'DETAIL_SECTION_OVERVIEW',
      competitors: 'DETAIL_SECTION_COMPETITORS',
      competitor_points: 'DETAIL_SECTION_COMPETITOR_POINTS',
      keywords: 'DETAIL_SECTION_KEYWORDS',
      reviews: 'DETAIL_SECTION_REVIEWS',
      cost_plans: 'DETAIL_SECTION_COST_PLANS',
      logs: 'DETAIL_SECTION_LOGS'
    };
    const rawSections = url.searchParams
      .getAll('sections')
      .flatMap((v) => v.split(','))
      .map((v) => v.trim().toLowerCase())
      .filter(Boolean);
    const protoSections = rawSections
      .map((s) => sectionMap[s])
      .filter((s): s is string => Boolean(s));
    const keywordSeriesMonths = parseIntParam(url.searchParams.get('keyword_series_months'));
    const payload: JsonObject = {
      key: buildRecordKey(mp, m[1]),
      window: endMonth ? { months: windowMonths, endMonth } : { months: windowMonths }
    };
    if (protoSections.length > 0) {
      payload.sections = protoSections;
    }
    if (keywordSeriesMonths !== undefined && keywordSeriesMonths > 0) {
      payload.keywordSeriesMonths = keywordSeriesMonths;
    }
    const req = fromJson(GetResearchRequestSchema, payload, { ignoreUnknownFields: true });
    const res = await client.getResearch(
      req,
      rpcCallOptions('GetResearch', session, secret, signal)
    );
    return { status: 200, body: toJson(GetResearchResponseSchema, res, TO_JSON_OPTS) };
  }

  // POST records/{id}/competitors/batch
  m = method === 'POST' ? new RegExp(`^records/${uintId}/competitors/batch$`).exec(path) : null;
  if (m) {
    const body = await readJsonBody(request);
    const rawItems = Array.isArray(body.items) ? body.items : [];
    const payload: JsonObject = {
      meta: buildMutationMeta(String(body.marketplace || mp), m[1], body),
      items: rawItems
        .filter((it): it is JsonObject =>
          Boolean(it && typeof it === 'object' && !Array.isArray(it))
        )
        .map((it) => ({
          asin: String(it.asin || ''),
          role: it.role || 'ROLE_DIRECT',
          selected: Boolean(it.selected)
        }))
    };
    const req = fromJson(BatchSetCompetitorsRequestSchema, payload, { ignoreUnknownFields: true });
    const res = await client.batchSetCompetitors(
      req,
      rpcCallOptions('BatchSetCompetitors', session, secret, signal)
    );
    return { status: 200, body: toJson(BatchSetCompetitorsResponseSchema, res, TO_JSON_OPTS) };
  }

  // POST records/{id}/competitors
  m = method === 'POST' ? new RegExp(`^records/${uintId}/competitors$`).exec(path) : null;
  if (m) {
    const body = await readJsonBody(request);
    const payload: JsonObject = {
      meta: buildMutationMeta(String(body.marketplace || mp), m[1], body),
      asin: String(body.asin || ''),
      role: body.role || 'ROLE_DIRECT'
    };
    if (body.selected !== undefined) payload.selected = Boolean(body.selected);
    if (body.sortOrder !== undefined || body.sort_order !== undefined) {
      payload.sortOrder = Number(body.sortOrder ?? body.sort_order);
    }
    if (body.months !== undefined || body.endMonth !== undefined || body.end_month !== undefined) {
      const win: JsonObject = {};
      if (body.months !== undefined) win.months = Number(body.months);
      const em = body.endMonth ?? body.end_month;
      if (em) win.endMonth = String(em);
      payload.window = win;
    }
    const req = fromJson(SetCompetitorRequestSchema, payload, { ignoreUnknownFields: true });
    const res = await client.setCompetitor(
      req,
      rpcCallOptions('SetCompetitor', session, secret, signal)
    );
    return { status: 200, body: toJson(SetCompetitorResponseSchema, res, TO_JSON_OPTS) };
  }

  // DELETE records/{id}/competitors/{asin}
  m = method === 'DELETE' ? new RegExp(`^records/${uintId}/competitors/([^/]+)$`).exec(path) : null;
  if (m) {
    const body = await readJsonBody(request);
    const req = fromJson(
      RemoveCompetitorRequestSchema,
      {
        meta: buildMutationMeta(String(body.marketplace || mp), m[1], body),
        asin: decodeURIComponent(m[2]),
        delistFromLibrary: body.delistFromLibrary === true
      },
      { ignoreUnknownFields: true }
    );
    const res = await client.removeCompetitor(
      req,
      rpcCallOptions('RemoveCompetitor', session, secret, signal)
    );
    return { status: 200, body: toJson(RemoveCompetitorResponseSchema, res, TO_JSON_OPTS) };
  }

  // POST records/{id}/primary-subject
  m = method === 'POST' ? new RegExp(`^records/${uintId}/primary-subject$`).exec(path) : null;
  if (m) {
    const body = await readJsonBody(request);
    const req = fromJson(
      SwitchPrimarySubjectRequestSchema,
      {
        meta: buildMutationMeta(String(body.marketplace || mp), m[1], body),
        targetAsin: String(body.targetAsin ?? body.target_asin ?? '')
      },
      { ignoreUnknownFields: true }
    );
    const res = await client.switchPrimarySubject(
      req,
      rpcCallOptions('SwitchPrimarySubject', session, secret, signal)
    );
    return {
      status: 200,
      body: toJson(SwitchPrimarySubjectResponseSchema, res, TO_JSON_OPTS)
    };
  }

  // POST records/{id}/keywords
  m = method === 'POST' ? new RegExp(`^records/${uintId}/keywords$`).exec(path) : null;
  if (m) {
    const body = await readJsonBody(request);
    const payload: JsonObject = {
      meta: buildMutationMeta(String(body.marketplace || mp), m[1], body),
      keywordId: String(body.keywordId ?? body.keyword_id ?? '0')
    };
    const kwText = body.keywordText ?? body.keyword_text;
    if (typeof kwText === 'string' && kwText.trim() !== '') {
      payload.keywordText = kwText;
    }
    if (body.trafficShareBp !== undefined || body.traffic_share_bp !== undefined) {
      payload.trafficShareBp = Number(body.trafficShareBp ?? body.traffic_share_bp);
    }
    if (body.trafficAsOf !== undefined || body.traffic_as_of !== undefined) {
      payload.trafficAsOf = String(body.trafficAsOf ?? body.traffic_as_of);
    }
    const subjectAsin = body.subjectAsin ?? body.subject_asin;
    if (typeof subjectAsin === 'string' && subjectAsin.trim() !== '') {
      payload.subjectAsin = subjectAsin.trim();
    }
    const req = fromJson(AttachKeywordRequestSchema, payload, { ignoreUnknownFields: true });
    const res = await client.attachKeyword(
      req,
      rpcCallOptions('AttachKeyword', session, secret, signal)
    );
    return { status: 200, body: toJson(AttachKeywordResponseSchema, res, TO_JSON_OPTS) };
  }

  // DELETE records/{id}/keywords/{keywordId}
  m = method === 'DELETE' ? new RegExp(`^records/${uintId}/keywords/${uintId}$`).exec(path) : null;
  if (m) {
    const body = await readJsonBody(request);
    const payload: JsonObject = {
      meta: buildMutationMeta(String(body.marketplace || mp), m[1], body),
      keywordId: m[2]
    };
    const subjectAsin = body.subjectAsin ?? body.subject_asin;
    if (typeof subjectAsin === 'string' && subjectAsin.trim() !== '') {
      payload.subjectAsin = subjectAsin.trim();
    }
    const req = fromJson(RemoveKeywordRequestSchema, payload, { ignoreUnknownFields: true });
    const res = await client.removeKeyword(
      req,
      rpcCallOptions('RemoveKeyword', session, secret, signal)
    );
    return { status: 200, body: toJson(RemoveKeywordResponseSchema, res, TO_JSON_OPTS) };
  }

  // PATCH records/{id}/keywords/{keywordId}/visibility
  m =
    method === 'PATCH'
      ? new RegExp(`^records/${uintId}/keywords/${uintId}/visibility$`).exec(path)
      : null;
  if (m) {
    const body = await readJsonBody(request);
    const payload: JsonObject = {
      meta: buildMutationMeta(String(body.marketplace || mp), m[1], body),
      keywordId: m[2]
    };
    if (body.visible !== undefined) payload.visible = Boolean(body.visible);
    const req = fromJson(SetKeywordVisibilityRequestSchema, payload, {
      ignoreUnknownFields: true
    });
    const res = await client.setKeywordVisibility(
      req,
      rpcCallOptions('SetKeywordVisibility', session, secret, signal)
    );
    return { status: 200, body: toJson(SetKeywordVisibilityResponseSchema, res, TO_JSON_OPTS) };
  }

  // PUT records/{id}/keywords/reorder
  m = method === 'PUT' ? new RegExp(`^records/${uintId}/keywords/reorder$`).exec(path) : null;
  if (m) {
    const body = await readJsonBody(request);
    const ids = Array.isArray(body.keywordIds ?? body.keyword_ids)
      ? ((body.keywordIds ?? body.keyword_ids) as unknown[]).map((v) => String(v))
      : [];
    const req = fromJson(
      ReorderKeywordsRequestSchema,
      {
        meta: buildMutationMeta(String(body.marketplace || mp), m[1], body),
        subjectAsin: String(body.subjectAsin || ''),
        keywordIds: ids
      },
      { ignoreUnknownFields: true }
    );
    const res = await client.reorderKeywords(
      req,
      rpcCallOptions('ReorderKeywords', session, secret, signal)
    );
    return { status: 200, body: toJson(ReorderKeywordsResponseSchema, res, TO_JSON_OPTS) };
  }
  m = method === 'PUT' ? new RegExp(`^records/${uintId}/groups$`).exec(path) : null;
  if (m) {
    const body = await readJsonBody(request);
    const req = fromJson(SaveResearchGroupRequestSchema, {
      meta: buildMutationMeta(String(body.marketplace || mp), m[1], body),
      group: body.group as JsonObject,
      archive: body.archive === true
    });
    const res = await client.saveResearchGroup(
      req,
      rpcCallOptions('SaveResearchGroup', session, secret, signal)
    );
    return { status: 200, body: toJson(SaveResearchGroupResponseSchema, res, TO_JSON_OPTS) };
  }
  m = method === 'PUT' ? new RegExp(`^records/${uintId}/manage$`).exec(path) : null;
  if (m) {
    const body = await readJsonBody(request);
    const req = fromJson(ManageResearchRequestSchema, {
      meta: buildMutationMeta(String(body.marketplace || mp), m[1], body),
      action: String(body.action ?? ''),
      name: String(body.name ?? ''),
      members: Array.isArray(body.members) ? body.members : [],
      status: body.status || 'STATUS_UNSPECIFIED'
    });
    const res = await client.manageResearch(
      req,
      rpcCallOptions('ManageResearch', session, secret, signal)
    );
    return { status: 200, body: toJson(ManageResearchResponseSchema, res, TO_JSON_OPTS) };
  }

  // POST records/{id}/competitors/value-metrics
  m =
    method === 'POST'
      ? new RegExp(`^records/${uintId}/competitors/value-metrics$`).exec(path)
      : null;
  if (m) {
    const body = await readJsonBody(request);
    const req = fromJson(
      BatchUpdateCompetitorValueMetricsRequestSchema,
      {
        meta: buildMutationMeta(String(body.marketplace || mp), m[1], body),
        items: Array.isArray(body.items) ? (body.items as JsonObject[]) : []
      },
      { ignoreUnknownFields: true }
    );
    const res = await client.batchUpdateCompetitorValueMetrics(
      req,
      rpcCallOptions('BatchUpdateCompetitorValueMetrics', session, secret, signal)
    );
    return {
      status: 200,
      body: toJson(BatchUpdateCompetitorValueMetricsResponseSchema, res, TO_JSON_OPTS)
    };
  }

  // POST records/{id}/competitors/cleanup
  m = method === 'POST' ? new RegExp(`^records/${uintId}/competitors/cleanup$`).exec(path) : null;
  if (m) {
    const body = await readJsonBody(request);
    const req = fromJson(CleanupCompetitorsRequestSchema, {
      meta: buildMutationMeta(String(body.marketplace || mp), m[1], body),
      asins: Array.isArray(body.asins) ? body.asins.map((v: unknown) => String(v)) : [],
      action: String(body.action ?? 'remove'),
      screeningSync: String(body.screeningSync ?? body.screening_sync ?? 'none')
    });
    const res = await client.cleanupCompetitors(
      req,
      rpcCallOptions('CleanupCompetitors', session, secret, signal)
    );
    return { status: 200, body: toJson(CleanupCompetitorsResponseSchema, res, TO_JSON_OPTS) };
  }

  // PUT records/{id}/conclusion
  m = method === 'PUT' ? new RegExp(`^records/${uintId}/conclusion$`).exec(path) : null;
  if (m) {
    const body = await readJsonBody(request);
    const rawRejectAsins = body.rejectCompetitorAsins ?? body.reject_competitor_asins;
    const rejectCompetitorAsins = Array.isArray(rawRejectAsins)
      ? rawRejectAsins.map((v) => String(v || '').trim()).filter(Boolean)
      : [];
    const req = fromJson(
      SaveConclusionRequestSchema,
      {
        meta: buildMutationMeta(String(body.marketplace || mp), m[1], body),
        status: body.status || 'STATUS_PENDING',
        noteTrend: String(body.noteTrend ?? body.note_trend ?? ''),
        noteDiff: String(body.noteDiff ?? body.note_diff ?? ''),
        noteSummary: String(body.noteSummary ?? body.note_summary ?? ''),
        rejectCompetitorAsins
      },
      { ignoreUnknownFields: true }
    );
    const res = await client.saveConclusion(
      req,
      rpcCallOptions('SaveConclusion', session, secret, signal)
    );
    return { status: 200, body: toJson(SaveConclusionResponseSchema, res, TO_JSON_OPTS) };
  }

  // POST records/{id}/cost-plans  or  PUT records/{id}/cost-plans/{planId}
  m =
    method === 'POST'
      ? new RegExp(`^records/${uintId}/cost-plans$`).exec(path)
      : method === 'PUT'
        ? new RegExp(`^records/${uintId}/cost-plans/${uintId}$`).exec(path)
        : null;
  if (m) {
    const body = await readJsonBody(request);
    const planId = m[2] ?? (body.planId != null ? String(body.planId) : undefined);
    const payload: JsonObject = {
      meta: buildMutationMeta(String(body.marketplace || mp), m[1], body),
      input: (body.input as JsonObject) || {}
    };
    if (planId) payload.planId = planId;
    payload.targetGroupId = String(body.targetGroupId || '0');
    payload.updateBenchmark = body.updateBenchmark === true;
    if (!planId && typeof body.analysisAsin === 'string') payload.analysisAsin = body.analysisAsin;
    const req = fromJson(SaveCostPlanRequestSchema, payload, { ignoreUnknownFields: true });
    const res = await client.saveCostPlan(
      req,
      rpcCallOptions('SaveCostPlan', session, secret, signal)
    );
    return { status: 200, body: toJson(SaveCostPlanResponseSchema, res, TO_JSON_OPTS) };
  }

  // DELETE records/{id}/cost-plans/{planId}
  m =
    method === 'DELETE' ? new RegExp(`^records/${uintId}/cost-plans/${uintId}$`).exec(path) : null;
  if (m) {
    const body = await readJsonBody(request);
    const req = fromJson(
      DeleteCostPlanRequestSchema,
      {
        meta: buildMutationMeta(String(body.marketplace || mp), m[1], body),
        planId: m[2]
      },
      { ignoreUnknownFields: true }
    );
    const res = await client.deleteCostPlan(
      req,
      rpcCallOptions('DeleteCostPlan', session, secret, signal)
    );
    return { status: 200, body: toJson(DeleteCostPlanResponseSchema, res, TO_JSON_OPTS) };
  }

  // POST records/{id}/cost-plans/{planId}/active
  m =
    method === 'POST'
      ? new RegExp(`^records/${uintId}/cost-plans/${uintId}/active$`).exec(path)
      : null;
  if (m) {
    const body = await readJsonBody(request);
    const req = fromJson(
      SetActiveCostPlanRequestSchema,
      {
        meta: buildMutationMeta(String(body.marketplace || mp), m[1], body),
        planId: m[2]
      },
      { ignoreUnknownFields: true }
    );
    const res = await client.setActiveCostPlan(
      req,
      rpcCallOptions('SetActiveCostPlan', session, secret, signal)
    );
    return { status: 200, body: toJson(SetActiveCostPlanResponseSchema, res, TO_JSON_OPTS) };
  }

  // POST records/{id}/review-insights  or  PUT records/{id}/review-insights/{insightId}
  m =
    method === 'POST'
      ? new RegExp(`^records/${uintId}/review-insights$`).exec(path)
      : method === 'PUT'
        ? new RegExp(`^records/${uintId}/review-insights/${uintId}$`).exec(path)
        : null;
  if (m) {
    const body = await readJsonBody(request);
    const insightId = m[2] ?? (body.insightId != null ? String(body.insightId) : undefined);
    const payload: JsonObject = {
      meta: buildMutationMeta(String(body.marketplace || mp), m[1], body),
      input: (body.input as JsonObject) || {}
    };
    if (insightId) payload.insightId = insightId;
    const req = fromJson(SaveReviewInsightRequestSchema, payload, { ignoreUnknownFields: true });
    const res = await client.saveReviewInsight(
      req,
      rpcCallOptions('SaveReviewInsight', session, secret, signal)
    );
    return { status: 200, body: toJson(SaveReviewInsightResponseSchema, res, TO_JSON_OPTS) };
  }

  // DELETE records/{id}/review-insights/{insightId}
  m =
    method === 'DELETE'
      ? new RegExp(`^records/${uintId}/review-insights/${uintId}$`).exec(path)
      : null;
  if (m) {
    const body = await readJsonBody(request);
    const req = fromJson(
      DeleteReviewInsightRequestSchema,
      {
        meta: buildMutationMeta(String(body.marketplace || mp), m[1], body),
        insightId: m[2]
      },
      { ignoreUnknownFields: true }
    );
    const res = await client.deleteReviewInsight(
      req,
      rpcCallOptions('DeleteReviewInsight', session, secret, signal)
    );
    return { status: 200, body: toJson(DeleteReviewInsightResponseSchema, res, TO_JSON_OPTS) };
  }

  // GET records/{id}/logs
  m = method === 'GET' ? new RegExp(`^records/${uintId}/logs$`).exec(path) : null;
  if (m) {
    const cursor = url.searchParams.get('cursor') || undefined;
    const payload: JsonObject = {
      key: buildRecordKey(mp, m[1]),
      pageSize: parseIntParam(url.searchParams.get('page_size'), 20) ?? 20
    };
    if (cursor) payload.cursor = cursor;
    const req = fromJson(ListLogsRequestSchema, payload, { ignoreUnknownFields: true });
    const res = await client.listLogs(req, rpcCallOptions('ListLogs', session, secret, signal));
    return { status: 200, body: toJson(ListLogsResponseSchema, res, TO_JSON_OPTS) };
  }

  // GET imports/{batchId}
  m = method === 'GET' ? new RegExp(`^imports/${uintId}$`).exec(path) : null;
  if (m) {
    const req = fromJson(
      GetImportPreviewRequestSchema,
      {
        marketplace: mp.toUpperCase(),
        batchId: m[1],
        page: parseIntParam(url.searchParams.get('page'), 1) ?? 1,
        pageSize: parseIntParam(url.searchParams.get('page_size'), 50) ?? 50
      },
      { ignoreUnknownFields: true }
    );
    const res = await client.getImportPreview(
      req,
      rpcCallOptions('GetImportPreview', session, secret, signal)
    );
    return { status: 200, body: toJson(GetImportPreviewResponseSchema, res, TO_JSON_OPTS) };
  }

  // POST imports/{batchId}/resolve
  m = method === 'POST' ? new RegExp(`^imports/${uintId}/resolve$`).exec(path) : null;
  if (m) {
    const body = await readJsonBody(request);
    const req = fromJson(
      ResolveImportConflictsRequestSchema,
      {
        marketplace: String(body.marketplace || mp).toUpperCase(),
        batchId: m[1],
        previewToken: String(body.previewToken ?? body.preview_token ?? ''),
        resolutions: (body.resolutions as JsonObject[]) || []
      },
      { ignoreUnknownFields: true }
    );
    const res = await client.resolveImportConflicts(
      req,
      rpcCallOptions('ResolveImportConflicts', session, secret, signal)
    );
    return { status: 200, body: toJson(ResolveImportConflictsResponseSchema, res, TO_JSON_OPTS) };
  }

  // POST imports/{batchId}/commit
  m = method === 'POST' ? new RegExp(`^imports/${uintId}/commit$`).exec(path) : null;
  if (m) {
    const body = await readJsonBody(request);
    const req = fromJson(
      CommitImportRequestSchema,
      {
        marketplace: String(body.marketplace || mp).toUpperCase(),
        batchId: m[1],
        previewToken: String(body.previewToken ?? body.preview_token ?? '')
      },
      { ignoreUnknownFields: true }
    );
    const res = await client.commitImport(
      req,
      rpcCallOptions('CommitImport', session, secret, signal)
    );
    return { status: 200, body: toJson(CommitImportResponseSchema, res, TO_JSON_OPTS) };
  }

  // POST records/{id}/products/{asin}/amazon/fetch
  m =
    method === 'POST'
      ? new RegExp(`^records/${uintId}/products/([A-Za-z0-9]{10})/amazon/fetch$`).exec(path)
      : null;
  if (m) {
    const body = await readJsonBody(request);
    const req = fromJson(
      FetchProductFromAmazonRequestSchema,
      {
        key: { marketplace: String(body.marketplace || mp).toUpperCase(), researchId: m[1] },
        asin: m[2].toUpperCase(),
        ...(typeof body.pageHtml === 'string' && body.pageHtml ? { pageHtml: body.pageHtml } : {}),
        ...(typeof body.pageUrl === 'string' && body.pageUrl ? { pageUrl: body.pageUrl } : {}),
        ...(typeof body.clientSource === 'string' && body.clientSource
          ? { clientSource: body.clientSource }
          : {})
      },
      { ignoreUnknownFields: true }
    );
    const res = await client.fetchProductFromAmazon(
      req,
      rpcCallOptions('FetchProductFromAmazon', session, secret, signal)
    );
    return { status: 200, body: toJson(FetchProductFromAmazonResponseSchema, res, TO_JSON_OPTS) };
  }

  // POST records/{id}/products/{asin}/amazon/confirm
  m =
    method === 'POST'
      ? new RegExp(`^records/${uintId}/products/([A-Za-z0-9]{10})/amazon/confirm$`).exec(path)
      : null;
  if (m) {
    const body = await readJsonBody(request);
    const req = fromJson(
      ConfirmAmazonProductDiffsRequestSchema,
      {
        key: { marketplace: String(body.marketplace || mp).toUpperCase(), researchId: m[1] },
        asin: m[2].toUpperCase(),
        confirmToken: String(body.confirmToken ?? body.confirm_token ?? ''),
        selectedFields: (body.selectedFields ?? body.selected_fields ?? []) as string[]
      },
      { ignoreUnknownFields: true }
    );
    const res = await client.confirmAmazonProductDiffs(
      req,
      rpcCallOptions('ConfirmAmazonProductDiffs', session, secret, signal)
    );
    return {
      status: 200,
      body: toJson(ConfirmAmazonProductDiffsResponseSchema, res, TO_JSON_OPTS)
    };
  }

  // POST records/{id}/reviews/amazon/fetch
  m = method === 'POST' ? new RegExp(`^records/${uintId}/reviews/amazon/fetch$`).exec(path) : null;
  if (m) {
    const body = await readJsonBody(request);
    const req = fromJson(
      FetchReviewsFromAmazonRequestSchema,
      {
        key: { marketplace: String(body.marketplace || mp).toUpperCase(), researchId: m[1] },
        asin: String(body.asin || '').toUpperCase(),
        page: Number(body.page || 1),
        ...(typeof body.pageHtml === 'string' && body.pageHtml ? { pageHtml: body.pageHtml } : {}),
        ...(typeof body.pageUrl === 'string' && body.pageUrl ? { pageUrl: body.pageUrl } : {}),
        ...(typeof body.clientSource === 'string' && body.clientSource
          ? { clientSource: body.clientSource }
          : {})
      },
      { ignoreUnknownFields: true }
    );
    const res = await client.fetchReviewsFromAmazon(
      req,
      rpcCallOptions('FetchReviewsFromAmazon', session, secret, signal)
    );
    return { status: 200, body: toJson(FetchReviewsFromAmazonResponseSchema, res, TO_JSON_OPTS) };
  }

  // POST records/{id}/reviews/amazon/confirm
  m =
    method === 'POST' ? new RegExp(`^records/${uintId}/reviews/amazon/confirm$`).exec(path) : null;
  if (m) {
    const body = await readJsonBody(request);
    const req = fromJson(
      ConfirmAmazonReviewDiffsRequestSchema,
      {
        key: { marketplace: String(body.marketplace || mp).toUpperCase(), researchId: m[1] },
        asin: String(body.asin || '').toUpperCase(),
        confirmToken: String(body.confirmToken ?? body.confirm_token ?? ''),
        selectedReviewIds: (body.selectedReviewIds ?? body.selected_review_ids ?? []) as string[]
      },
      { ignoreUnknownFields: true }
    );
    const res = await client.confirmAmazonReviewDiffs(
      req,
      rpcCallOptions('ConfirmAmazonReviewDiffs', session, secret, signal)
    );
    return {
      status: 200,
      body: toJson(ConfirmAmazonReviewDiffsResponseSchema, res, TO_JSON_OPTS)
    };
  }

  // GET records/{id}/reviews
  m = method === 'GET' ? new RegExp(`^records/${uintId}/reviews$`).exec(path) : null;
  if (m) {
    const req = fromJson(
      ListReviewsRequestSchema,
      {
        page: parseIntParam(url.searchParams.get('page'), 0) ?? 0,
        pageSize: parseIntParam(url.searchParams.get('page_size'), 0) ?? 0,
        summaryOnly: url.searchParams.get('summary_only') === '1',
        labelGroupId: url.searchParams.get('label_group_id') || '0',
        translationQueue: url.searchParams.get('translation_queue') === '1',
        anchorId: url.searchParams.get('anchor_id') || '0',
        key: { marketplace: mp, researchId: m[1] },
        asin: (url.searchParams.get('asin') || '').toUpperCase(),
        insightType: url.searchParams.get('insight_type') || '',
        rating: parseIntParam(url.searchParams.get('rating'), 0) ?? 0,
        keyword: url.searchParams.get('keyword') || ''
      },
      { ignoreUnknownFields: true }
    );
    const res = await client.listReviews(
      req,
      rpcCallOptions('ListReviews', session, secret, signal)
    );
    return { status: 200, body: toJson(ListReviewsResponseSchema, res, TO_JSON_OPTS) };
  }

  // POST records/{id}/translate
  m = method === 'POST' ? new RegExp(`^records/${uintId}/translate$`).exec(path) : null;
  if (m) {
    const body = await readJsonBody(request);
    const req = fromJson(
      TranslateResearchContentRequestSchema,
      {
        key: { marketplace: String(body.marketplace || mp).toUpperCase(), researchId: m[1] },
        ...(typeof body.includeTitles === 'boolean' ? { includeTitles: body.includeTitles } : {}),
        ...(typeof body.includeReviews === 'boolean'
          ? { includeReviews: body.includeReviews }
          : {}),
        ...(typeof body.includeKeywords === 'boolean'
          ? { includeKeywords: body.includeKeywords }
          : {}),
        ...(Array.isArray(body.reviewIds) ? { reviewIds: body.reviewIds.map(String) } : {})
      },
      { ignoreUnknownFields: true }
    );
    const res = await client.translateResearchContent(
      req,
      rpcCallOptions('TranslateResearchContent', session, secret, signal)
    );
    return {
      status: 200,
      body: toJson(TranslateResearchContentResponseSchema, res, TO_JSON_OPTS)
    };
  }

  // POST records/{id}/review-analysis
  m = method === 'POST' ? new RegExp(`^records/${uintId}/review-analysis$`).exec(path) : null;
  if (m) {
    const body = await readJsonBody(request);
    const payload: JsonObject = {
      key: buildRecordKey(String(body.marketplace || mp), m[1]),
      asin: String(body.asin || ''),
      requestId: String(body.requestId ?? body.request_id ?? '')
    };
    const minRating = body.minRating ?? body.min_rating;
    const maxRating = body.maxRating ?? body.max_rating;
    if (typeof minRating === 'number' && Number.isFinite(minRating)) {
      payload.minRating = Math.trunc(minRating);
    }
    if (typeof maxRating === 'number' && Number.isFinite(maxRating)) {
      payload.maxRating = Math.trunc(maxRating);
    }
    const req = fromJson(AnalyzeResearchReviewsRequestSchema, payload, {
      ignoreUnknownFields: true
    });
    const res = await client.analyzeResearchReviews(
      req,
      rpcCallOptions('AnalyzeResearchReviews', session, secret, signal)
    );
    return {
      status: 200,
      body: toJson(AnalyzeResearchReviewsResponseSchema, res, TO_JSON_OPTS)
    };
  }

  // GET records/{id}/review-analysis/latest
  m = method === 'GET' ? new RegExp(`^records/${uintId}/review-analysis/latest$`).exec(path) : null;
  if (m) {
    const req = fromJson(
      GetLatestReviewAnalysisRequestSchema,
      {
        key: buildRecordKey(mp, m[1]),
        asin: url.searchParams.get('asin') || ''
      },
      { ignoreUnknownFields: true }
    );
    const res = await client.getLatestReviewAnalysis(
      req,
      rpcCallOptions('GetLatestReviewAnalysis', session, secret, signal)
    );
    return {
      status: 200,
      body: toJson(GetLatestReviewAnalysisResponseSchema, res, TO_JSON_OPTS)
    };
  }

  // POST records/{id}/review-analysis/apply
  m = method === 'POST' ? new RegExp(`^records/${uintId}/review-analysis/apply$`).exec(path) : null;
  if (m) {
    const body = await readJsonBody(request);
    const rawCandidates = Array.isArray(body.candidates) ? body.candidates : [];
    const candidates = rawCandidates
      .filter((item): item is JsonObject => Boolean(item) && typeof item === 'object')
      .map((item) => {
        const out: JsonObject = {
          candidateId: String(item.candidateId ?? item.candidate_id ?? '')
        };
        if (typeof item.tag === 'string') out.tag = item.tag;
        if (typeof item.sampleQuote === 'string') out.sampleQuote = item.sampleQuote;
        else if (typeof item.sample_quote === 'string') out.sampleQuote = item.sample_quote;
        if (typeof item.actionAdvice === 'string') out.actionAdvice = item.actionAdvice;
        else if (typeof item.action_advice === 'string') out.actionAdvice = item.action_advice;
        return out;
      });
    const req = fromJson(
      ApplyReviewAnalysisInsightsRequestSchema,
      {
        meta: buildMutationMeta(String(body.marketplace || mp), m[1], body),
        analysisId: String(body.analysisId ?? body.analysis_id ?? '0'),
        candidates
      },
      { ignoreUnknownFields: true }
    );
    const res = await client.applyReviewAnalysisInsights(
      req,
      rpcCallOptions('ApplyReviewAnalysisInsights', session, secret, signal)
    );
    return {
      status: 200,
      body: toJson(ApplyReviewAnalysisInsightsResponseSchema, res, TO_JSON_OPTS)
    };
  }

  return null;
}

function isTimeoutLike(err: unknown): boolean {
  if (err instanceof ConnectError) {
    if (err.code === Code.DeadlineExceeded) return true;
    if (err.code === Code.Canceled && /timeout/i.test(err.rawMessage || err.message)) return true;
  }
  if (err instanceof Error) {
    return err.name === 'TimeoutError' || /aborted due to timeout/i.test(err.message);
  }
  return false;
}

export function researchConnectFailure(error: unknown): {
  status: number;
  body: Record<string, unknown>;
} {
  if (isTimeoutLike(error)) {
    return {
      status: 504,
      body: {
        reason: 'REQUEST_TIMEOUT',
        message: '请求处理超时，已翻译或已处理的内容可刷新页面查看，请稍后重试剩余条目。'
      }
    };
  }
  if (!(error instanceof ConnectError)) {
    return {
      status: 502,
      body: { reason: 'BACKEND_UNAVAILABLE', message: '商品调研服务暂时不可用。' }
    };
  }
  const statusMap: Partial<Record<Code, number>> = {
    [Code.Unauthenticated]: 401,
    [Code.PermissionDenied]: 403,
    [Code.NotFound]: 404,
    [Code.AlreadyExists]: 409,
    [Code.Aborted]: 409,
    [Code.FailedPrecondition]: 412,
    [Code.ResourceExhausted]: 413,
    [Code.InvalidArgument]: 422,
    [Code.DeadlineExceeded]: 504,
    [Code.Internal]: 500
  };
  const status = statusMap[error.code] ?? 502;
  const detail = error.findDetails(ErrorDetailSchema)[0];
  const currentVersion = error.metadata.get('x-research-current-version') || undefined;
  const fieldViolationsRaw = error.metadata.get('x-research-field-violations');
  let fieldViolations: Record<string, string> | undefined;
  if (fieldViolationsRaw) {
    try {
      fieldViolations = JSON.parse(fieldViolationsRaw) as Record<string, string>;
    } catch {
      fieldViolations = undefined;
    }
  }
  return {
    status,
    body: {
      reason: detail?.reason || 'UNKNOWN_ERROR',
      message: error.rawMessage || '请求处理失败。',
      request_id: detail?.requestId || randomUUID(),
      ...(currentVersion ? { current_version: currentVersion } : {}),
      ...(fieldViolations ? { field_violations: fieldViolations } : {})
    }
  };
}

export type _UnusedMessage = Message;
