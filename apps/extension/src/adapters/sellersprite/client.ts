import { fetchTrafficSource } from './traffic-source.js';
import { productData } from './product-data.js';
import { MonthlyItemError, parseParentMonths, mergeChildMonths } from './monthly-api.js';
import { normalizePositivePrice } from './money.js';
import type {
  ApiResponseCapture,
  CoreKeywordCapture,
  SellerSpriteCsvResult
} from '../../protocol/messages.js';
import { normalizeASIN, normalizeMarketplace } from '../../protocol/validators.js';
import { AdapterError } from '../amazon/client.js';
import { parseCoreKeywordHistory } from './bundle.js';
import { parseChartMonthly, type ChartCell } from './chart-monthly.js';
import {
  buildKeywordMonthlyCsv,
  buildProductMonthlyCsv,
  normalizeStatMonth,
  type KeywordMonthlyRow,
  type ProductMonthlyRow
} from './csv-builder.js';

const SELLERSPRITE_BASE = 'https://www.sellersprite.com';
const SELLERSPRITE_LOGIN_URL = 'https://www.sellersprite.com/w/user/login';

function parseNumeric(val: unknown): number | null {
  if (typeof val === 'number' && Number.isFinite(val)) return val;
  if (typeof val !== 'string') return null;
  const cleaned = val.replace(/[$,%\s,]/g, '');
  if (!cleaned) return null;
  const num = Number(cleaned);
  return Number.isFinite(num) ? num : null;
}

export function extractProductMonthlyRowsFromJson(
  asin: string,
  payload: unknown
): ProductMonthlyRow[] {
  const rows: ProductMonthlyRow[] = [];

  // 1. Support columnar chart-monthly.json format:
  //    { data: { months/dates/xAxis: [...], sales/units: [...], revenue/amt: [...], price/avgPrice: [...] } }
  const tryColumnar = (node: unknown) => {
    if (!node || typeof node !== 'object' || Array.isArray(node)) return;
    const obj = node as Record<string, unknown>;
    const rawMonths =
      (Array.isArray(obj.months) && obj.months) ||
      (Array.isArray(obj.dates) && obj.dates) ||
      (Array.isArray(obj.times) && obj.times) ||
      (Array.isArray(obj.xAxis) && obj.xAxis) ||
      (Array.isArray(obj.labels) && obj.labels) ||
      null;
    if (rawMonths && rawMonths.length > 0) {
      const salesArr = (obj.sales ?? obj.units ?? obj.monthlySales ?? obj.sold ?? obj.unitList) as
        | unknown[]
        | undefined;
      const revArr = (obj.revenue ??
        obj.revenues ??
        obj.amt ??
        obj.monthlyRevenue ??
        obj.salesAmount ??
        obj.amtList) as unknown[] | undefined;
      const priceArr = (obj.price ?? obj.prices ?? obj.avgPrice ?? obj.priceList) as
        | unknown[]
        | undefined;
      const bsrArr = (obj.bsr ?? obj.bsrs ?? obj.ranks ?? obj.bsrRank) as unknown[] | undefined;
      if (
        Array.isArray(salesArr) ||
        Array.isArray(revArr) ||
        Array.isArray(priceArr) ||
        Array.isArray(bsrArr)
      ) {
        rawMonths.forEach((mVal, i) => {
          const statMonth = normalizeStatMonth(String(mVal ?? ''));
          if (!statMonth) return;
          rows.push({
            asin,
            statMonth,
            currency: String(obj.currency || 'USD'),
            monthlySales: Array.isArray(salesArr) ? parseNumeric(salesArr[i]) : null,
            monthlyRevenue: Array.isArray(revArr) ? parseNumeric(revArr[i]) : null,
            avgPrice: Array.isArray(priceArr) ? normalizePositivePrice(parseNumeric(priceArr[i])) : null,
            bsrRank: Array.isArray(bsrArr) ? parseNumeric(bsrArr[i]) : null
          });
        });
        if (rows.length > 0) return;
      }
    }
    if (obj.data && typeof obj.data === 'object') {
      tryColumnar(obj.data);
    }
  };
  tryColumnar(payload);
  if (rows.length > 0) return rows;

  // 2. Support map-by-month object format: { data: { "2025-01": { sales, revenue, price }, ... } }
  const tryMonthMap = (node: unknown) => {
    if (!node || typeof node !== 'object' || Array.isArray(node)) return;
    const obj = node as Record<string, unknown>;
    let matched = 0;
    for (const [k, v] of Object.entries(obj)) {
      const statMonth = normalizeStatMonth(k);
      if (!statMonth || !v || typeof v !== 'object' || Array.isArray(v)) continue;
      const item = v as Record<string, unknown>;
      matched += 1;
      rows.push({
        asin,
        statMonth,
        currency: String(item.currency || 'USD'),
        monthlySales: parseNumeric(
          item.monthly_sales ?? item.monthlySales ?? item.sales ?? item.units ?? item.sold ?? item.unit
        ),
        monthlyRevenue: parseNumeric(
          item.monthly_revenue ?? item.monthlyRevenue ?? item.revenue ?? item.amt ?? item.salesAmount
        ),
        avgPrice: normalizePositivePrice(parseNumeric(item.avg_price ?? item.avgPrice ?? item.price)),
        bsrRank: parseNumeric(item.bsr_rank ?? item.bsrRank ?? item.bsr ?? item.rank)
      });
    }
    if (matched === 0 && obj.data && typeof obj.data === 'object') {
      tryMonthMap(obj.data);
    }
  };
  tryMonthMap(payload);
  if (rows.length > 0) return rows;

  // 3. Support row-oriented array formats
  const candidates: Array<Record<string, unknown>> = [];

  const collect = (node: unknown) => {
    if (!node || typeof node !== 'object') return;
    if (Array.isArray(node)) {
      for (const item of node) {
        if (item && typeof item === 'object' && !Array.isArray(item)) {
          candidates.push(item as Record<string, unknown>);
        }
      }
      return;
    }
    const obj = node as Record<string, unknown>;
    for (const key of ['items', 'list', 'rows', 'trends', 'history', 'monthly', 'data']) {
      if (key in obj) collect(obj[key]);
    }
  };
  collect(payload);

  for (const item of candidates) {
    const rawMonth = String(
      item.stat_month ??
        item.statMonth ??
        item.month ??
        item.date ??
        item.time ??
        item.ym ??
        ''
    );
    const statMonth = normalizeStatMonth(rawMonth);
    if (!statMonth) continue;

    rows.push({
      asin,
      statMonth,
      currency: String(item.currency || 'USD'),
      monthlySales: parseNumeric(
        item.monthly_sales ?? item.monthlySales ?? item.sales ?? item.units ?? item.sold
      ),
      monthlyRevenue: parseNumeric(
        item.monthly_revenue ?? item.monthlyRevenue ?? item.revenue ?? item.amt ?? item.salesAmount
      ),
      avgPrice: normalizePositivePrice(parseNumeric(item.avg_price ?? item.avgPrice ?? item.price)),
      bsrRank: parseNumeric(item.bsr_rank ?? item.bsrRank ?? item.bsr ?? item.rank),
      bsrCategory:
        typeof (item.bsr_category ?? item.bsrCategory ?? item.category) === 'string'
          ? String(item.bsr_category ?? item.bsrCategory ?? item.category)
          : ''
    });
  }
  return rows;
}

export function extractKeywordMonthlyRowsFromJson(
  keyword: string,
  payload: unknown
): KeywordMonthlyRow[] {
  const candidates: Array<Record<string, unknown>> = [];

  const collect = (node: unknown) => {
    if (!node || typeof node !== 'object') return;
    if (Array.isArray(node)) {
      for (const item of node) {
        if (item && typeof item === 'object' && !Array.isArray(item)) {
          candidates.push(item as Record<string, unknown>);
        }
      }
      return;
    }
    const obj = node as Record<string, unknown>;
    for (const key of ['items', 'list', 'rows', 'trends', 'history', 'monthly', 'data']) {
      if (key in obj) collect(obj[key]);
    }
  };
  collect(payload);

  const rows: KeywordMonthlyRow[] = [];
  for (const item of candidates) {
    const rawMonth = String(
      item.stat_month ??
        item.statMonth ??
        item.month ??
        item.date ??
        item.time ??
        item.ym ??
        ''
    );
    const statMonth = normalizeStatMonth(rawMonth);
    if (!statMonth) continue;

    rows.push({
      keyword: String(item.keyword || keyword).trim(),
      statMonth,
      searchVolume: parseNumeric(
        item.search_volume ?? item.searchVolume ?? item.searches ?? item.search
      ),
      purchaseVolume: parseNumeric(
        item.purchase_volume ?? item.purchaseVolume ?? item.purchases ?? item.orders
      ),
      purchaseRate: parseNumeric(
        item.purchase_rate ?? item.purchaseRate ?? item.conversionRate ?? item.cvr
      ),
      abaRank: parseNumeric(item.aba_rank ?? item.abaRank ?? item.rank)
    });
  }
  return rows;
}

function isSellerSpriteAuthFailure(status: number, bodyText: string, finalUrl: string): boolean {
  if (status === 401 || status === 403) return true;
  const urlLower = finalUrl.toLowerCase();
  const lower = bodyText.toLowerCase();
  return (
    urlLower.includes('/user/login') ||
    lower.includes('"code":"unauthenticated"') ||
    lower.includes('"code":"err_global_session_expired"') ||
    lower.includes('"code":"err_user_not_login"') ||
    lower.includes('"code":"err_require_guest_access"') ||
    lower.includes('"code":"not_login"') ||
    lower.includes('"code":"login_required"') ||
    lower.includes('"code":401') ||
    lower.includes('请先登录') ||
    lower.includes('请登录') ||
    lower.includes('未登录') ||
    lower.includes('登录已过期') ||
    lower.includes('登录失效')
  );
}

type LoginState = 'authenticated' | 'unauthenticated' | 'unknown';

export function parseSellerSpriteResponse(res: Response, text: string, label = '月度'): unknown {
  const failure = (
    code: 'LOGIN_REQUIRED' | 'CAPTCHA_REQUIRED' | 'PERMISSION_REQUIRED' | 'RATE_LIMITED' | 'NETWORK_ERROR',
    message: string,
    actionUrl?: string
  ) => new AdapterError({ code, message, provider: 'sellersprite', actionUrl });

  let json: Record<string, unknown> | null = null;
  try {
    json = JSON.parse(text);
  } catch { /* Login redirects and gateway errors may return HTML. */ }
  const code = String(json?.code ?? '').toUpperCase();
  // Only inspect envelope messages. Product data can contain unrelated login text.
  const message = json ? String(json.message ?? json.msg ?? '') : text;
  if (res.status === 429 || code === 'RATE_LIMITED' || code === '429') {
    throw failure('RATE_LIMITED', '请求过于频繁，请稍后继续队列');
  }
  if (res.status >= 500 || res.status === 408) {
    throw failure('NETWORK_ERROR', `${label}接口读取失败（HTTP ${res.status}）`);
  }
  if (code === 'CAPTCHA_REQUIRED' || /\/captcha\b/i.test(res.url) || /请完成人机验证/.test(message)) {
    throw failure('CAPTCHA_REQUIRED', '请完成卖家精灵人机验证', SELLERSPRITE_LOGIN_URL);
  }
  if (
    res.status === 401 || res.url.toLowerCase().includes('/user/login') ||
    /请先登录|请登录|未登录|登录已过期|登录失效/.test(message) ||
    ['UNAUTHENTICATED', 'ERR_GLOBAL_SESSION_EXPIRED', 'ERR_USER_NOT_LOGIN',
      'ERR_REQUIRE_GUEST_ACCESS', 'NOT_LOGIN', 'LOGIN_REQUIRED', '401'].includes(code)
  ) {
    throw failure('LOGIN_REQUIRED', '卖家精灵尚未登录或登录已过期，请登录后继续队列', SELLERSPRITE_LOGIN_URL);
  }
  if (res.status === 403 || ['403', 'FORBIDDEN', 'PERMISSION_DENIED', 'PERMISSION_REQUIRED'].includes(code)) {
    throw failure('PERMISSION_REQUIRED', '访问被拒绝，请检查卖家精灵账号权限或访问限制');
  }
  return res.ok ? json : null;
}

export async function checkSellerSpriteLoginStatus() {
  const checkedAt = new Date().toISOString();
  const result = (state: LoginState) => ({
    state, loggedIn: state === 'authenticated', checkedAt, loginUrl: SELLERSPRITE_LOGIN_URL
  });
  try {
    const res = await fetch(`${SELLERSPRITE_BASE}/v3/api/trends/amz-unit-trend/1/B000000000`, {
      credentials: 'include', signal: AbortSignal.timeout(5_000),
      headers: { Accept: 'application/json, text/plain, */*' }
    });
    const json = parseSellerSpriteResponse(res, await res.text()) as {
      success?: boolean; code?: string; data?: { asin?: string; trend?: unknown };
    } | null;
    const valid = json?.success !== false && (json?.code == null || json.code === 'OK') &&
      json?.data?.asin === 'B000000000' && Array.isArray(json.data.trend);
    return result(valid ? 'authenticated' : 'unknown');
  } catch (err) {
    return result(err instanceof AdapterError && err.payload.code === 'LOGIN_REQUIRED'
      ? 'unauthenticated' : 'unknown');
  }
}

export function mapDomTableToProductMonthlyRows(
  asin: string,
  headers: string[],
  rows: string[][]
): ProductMonthlyRow[] {
  const findCol = (patterns: RegExp[]) =>
    headers.findIndex((h) => patterns.some((re) => re.test(h)));

  const monthIdx = findCol([/月份|时间|date|month/i]);
  const salesIdx = findCol([/月销量|销量|sales|units/i]);
  const revIdx = findCol([/月销售额|销售额|revenue/i]);
  const priceIdx = findCol([/价格|均价|price/i]);
  const bsrIdx = findCol([/bsr|大类排名|排名/i]);

  if (monthIdx < 0) return [];
  const out: ProductMonthlyRow[] = [];

  for (const r of rows) {
    const statMonth = normalizeStatMonth(r[monthIdx] || '');
    if (!statMonth) continue;
    out.push({
      asin,
      statMonth,
      currency: 'USD',
      monthlySales: salesIdx >= 0 ? parseNumeric(r[salesIdx]) : null,
      monthlyRevenue: revIdx >= 0 ? parseNumeric(r[revIdx]) : null,
      avgPrice: priceIdx >= 0 ? normalizePositivePrice(parseNumeric(r[priceIdx])) : null,
      bsrRank: bsrIdx >= 0 ? parseNumeric(r[bsrIdx]) : null
    });
  }
  return out;
}

export function mapDomTableToKeywordMonthlyRows(
  keyword: string,
  headers: string[],
  rows: string[][]
): KeywordMonthlyRow[] {
  const findCol = (patterns: RegExp[]) =>
    headers.findIndex((h) => patterns.some((re) => re.test(h)));

  const monthIdx = findCol([/月份|时间|date|month/i]);
  const searchIdx = findCol([/搜索量|月搜索|search/i]);
  const purchaseIdx = findCol([/购买量|月购买|purchase/i]);
  const rateIdx = findCol([/购买率|转化率|rate|cvr/i]);
  const abaIdx = findCol([/aba/i]);

  if (monthIdx < 0) return [];
  const out: KeywordMonthlyRow[] = [];

  for (const r of rows) {
    const statMonth = normalizeStatMonth(r[monthIdx] || '');
    if (!statMonth) continue;
    out.push({
      keyword,
      statMonth,
      searchVolume: searchIdx >= 0 ? parseNumeric(r[searchIdx]) : null,
      purchaseVolume: purchaseIdx >= 0 ? parseNumeric(r[purchaseIdx]) : null,
      purchaseRate: rateIdx >= 0 ? parseNumeric(r[rateIdx]) : null,
      abaRank: abaIdx >= 0 ? parseNumeric(r[abaIdx]) : null
    });
  }
  return out;
}

function summarizeJsonForLog(rawText: string): string {
  const compact = rawText.replace(/\s+/g, ' ').trim();
  return compact.length > 260 ? `${compact.slice(0, 260)}...` : compact;
}

async function fetchMonthlyJson(url: string, diag: string[], body?: URLSearchParams): Promise<unknown> {
  const method = body ? 'POST' : 'GET';
  let res: Response;
  let text: string;
  try {
    res = await fetch(url, {
      method, credentials: 'include', signal: AbortSignal.timeout(16_000),
      headers: {
        Accept: 'application/json, text/plain, */*',
        ...(body ? { 'Content-Type': 'application/x-www-form-urlencoded;charset=UTF-8' } : {})
      },
      body: body?.toString()
    });
    text = await res.text();
  } catch {
    throw new AdapterError({ code: 'NETWORK_ERROR', provider: 'sellersprite', message: '月度接口读取失败，请检查网络连接' });
  }
  const payload = parseSellerSpriteResponse(res, text);
  diag.push(`${method} ${new URL(url).pathname} => HTTP ${res.status} body=${summarizeJsonForLog(text)}`);
  return payload;
}

function buildProductMonthlyApiCapture(
  asin: string,
  chartJson: unknown,
  unitJson: unknown,
  diag: string[],
  capturedAt: string
): ApiResponseCapture[] {
  const byEntityKey: Record<string, Record<string, unknown>> = {};
  const chartData = (chartJson as { data?: { chartData?: Record<string, unknown> } } | null)?.data
    ?.chartData;
  if (chartData && typeof chartData === 'object' && !Array.isArray(chartData)) {
    for (const [month, item] of Object.entries(chartData)) {
      if (!/^\d{4}-(0[1-9]|1[0-2])$/.test(month)) continue;
      const key = `${asin}|${month}`;
      byEntityKey[key] = { ...(byEntityKey[key] || {}), parent: item };
    }
  }
  const childTrend = (unitJson as { data?: { trend?: Array<Record<string, unknown>> } } | null)?.data
    ?.trend;
  if (Array.isArray(childTrend)) {
    for (const item of childTrend) {
      if (!item || typeof item !== 'object') continue;
      const month = String(item.date || '');
      if (!/^\d{4}-(0[1-9]|1[0-2])$/.test(month)) continue;
      const key = `${asin}|${month}`;
      byEntityKey[key] = { ...(byEntityKey[key] || {}), child: item };
    }
  }
  return [
    {
      endpoint: '/v2/competitor-lookup/chart-monthly.json + /v3/api/trends/amz-unit-trend/1',
      capturedAt,
      summary: diag.join('\n'),
      ...(Object.keys(byEntityKey).length > 0 ? { byEntityKey } : {})
    }
  ];
}

function buildCoreKeywordApiCapture(
  endpoint: string,
  payload: unknown,
  diag: string[],
  capturedAt: string
): ApiResponseCapture {
  const byEntityKey: Record<string, unknown> = {};
  const list = (
    payload as {
      data?: Array<{ keyword?: unknown; months?: unknown[]; searches?: unknown[] }>;
    } | null
  )?.data;
  if (Array.isArray(list)) {
    for (const entry of list.slice(0, 5)) {
      const kw = typeof entry?.keyword === 'string' ? entry.keyword.trim().toLowerCase() : '';
      if (!kw || !Array.isArray(entry.months) || !Array.isArray(entry.searches)) continue;
      entry.months.forEach((m, idx) => {
        const month = String(m || '');
        if (!/^\d{4}-(0[1-9]|1[0-2])$/.test(month)) return;
        byEntityKey[`${kw}|${month}`] = {
          keyword: entry.keyword,
          month,
          searches: entry.searches?.[idx] ?? null
        };
      });
    }
  }
  return {
    endpoint,
    capturedAt,
    summary: diag.join('\n') || undefined,
    ...(Object.keys(byEntityKey).length > 0 ? { byEntityKey } : { rawSample: payload })
  };
}

// A transient child failure is retried by the web queue after 2 / 5 s.
// Reuse only that request's verified parent, never a completed monthly import.
let retryParent: { asin: string; data: unknown; expires: number } | undefined;

export async function fetchSellerSpriteProductMonthly(
  rawAsin: string,
  rawMarketplace: string
): Promise<SellerSpriteCsvResult> {
  const market = normalizeMarketplace(rawMarketplace);
  if (!market) {
    throw new AdapterError({
      code: 'UNSUPPORTED_MARKETPLACE',
      message: '首期仅支持 US 站点',
      provider: 'sellersprite'
    });
  }
  const asin = normalizeASIN(rawAsin);
  if (!asin) {
    throw new AdapterError({
      code: 'INVALID_ARGUMENT',
      message: '无效的 ASIN 格式',
      provider: 'sellersprite'
    });
  }

  const diag: string[] = [];
  const retry = retryParent;
  retryParent = undefined;
  const reused = retry?.asin === asin && retry.expires > Date.now();
  if (reused) diag.push('子体网络重试，复用已校验的父体响应');
  const chartJson = reused ? retry.data : await fetchMonthlyJson(
    `${SELLERSPRITE_BASE}/v2/competitor-lookup/chart-monthly.json`, diag,
    new URLSearchParams({ asin, marketId: '1' })
  );
  let unitJson: unknown;
  let rows: ProductMonthlyRow[];
  try {
    const parent = parseParentMonths(asin, chartJson);
    unitJson = await fetchMonthlyJson(
      `${SELLERSPRITE_BASE}/v3/api/trends/amz-unit-trend/1/${encodeURIComponent(asin)}`, diag
    );
    rows = mergeChildMonths(asin, parent, unitJson);
  } catch (err) {
    if (err instanceof AdapterError) {
      if (err.payload.code === 'NETWORK_ERROR') {
        retryParent = { asin, data: chartJson, expires: reused ? retry.expires : Date.now() + 45_000 };
      }
      throw err;
    }
    const itemError = err instanceof MonthlyItemError;
    if (!itemError && (await checkSellerSpriteLoginStatus()).state === 'unauthenticated') {
      throw new AdapterError({
        code: 'LOGIN_REQUIRED', message: '卖家精灵尚未登录或登录已过期，请登录后继续队列',
        actionUrl: SELLERSPRITE_LOGIN_URL, provider: 'sellersprite'
      });
    }
    throw new AdapterError({
      code: itemError ? 'MONTHLY_ITEM_INVALID' : 'MONTHLY_RESPONSE_INVALID',
      message: `月度接口读取失败：${err instanceof Error ? err.message : String(err)}`,
      provider: 'sellersprite'
    });
  }

  const built = buildProductMonthlyCsv(rows);
  // Keep the existing child snapshot envelope so older web/import versions
  // can still preview the monthly data and retain the optional counts.
  const child = productData((unitJson as {data: Record<string,unknown>}).data);
  const traffic = await fetchTrafficSource(asin, parseSellerSpriteResponse).catch(() => undefined);
  if (traffic) {
    child.trafficSource = traffic;
    diag.push(`流量来源：全部流量词 ${traffic.keywords}`);
  } else {
    delete child.trafficSource;
    child.trafficUnavailable = true;
    diag.push('流量来源：未获取到当前 ASIN 的流量词，保留原值');
  }
  const capturedAt = new Date().toISOString();
  return {
    kind: 'product_monthly',
    marketplace: market,
    fileName: `sellersprite_${asin}_product_monthly.csv`,
    csvText: built.csvText,
    rowCount: built.rowCount,
    source: 'sellersprite',
    strategy: 'fetch',
    capturedAt,
    productData: {
      parent: productData((chartJson as {data: Record<string,unknown>}).data),
      child
    },
    apiResponses: buildProductMonthlyApiCapture(asin, chartJson, unitJson, diag, capturedAt)
  };
}

export async function fetchSellerSpriteKeywordMonthly(
  rawKeyword: string,
  rawMarketplace: string,
  sourceAsin?: string
): Promise<SellerSpriteCsvResult> {
  const market = normalizeMarketplace(rawMarketplace);
  if (!market) {
    throw new AdapterError({
      code: 'UNSUPPORTED_MARKETPLACE',
      message: '首期仅支持 US 站点',
      provider: 'sellersprite'
    });
  }
  const keyword = String(rawKeyword || '').trim();
  if (!keyword) {
    throw new AdapterError({
      code: 'INVALID_ARGUMENT',
      message: '请输入需要同步的 ASIN 或关键词',
      provider: 'sellersprite'
    });
  }

  const started = Date.now();
  const capturedAt = new Date(started).toISOString();
  const maybeAsin = normalizeASIN(keyword);
  const asin = maybeAsin || normalizeASIN(sourceAsin || '');
  const diag: string[] = [];
  const apiResponses: ApiResponseCapture[] = [];
  let rows: KeywordMonthlyRow[] = [];
  let coreKeywords: CoreKeywordCapture[] | undefined;
  const endpoints: string[] = [];
  if (asin) endpoints.push(`/v3/api/product-research/keywordTrend/1?t=3&nrn=3&asin=${asin}`);
  if (!maybeAsin || !/^(B0[A-Z0-9]{8}|[0-9]{9}[0-9X])$/i.test(keyword)) {
    endpoints.push(
      `/v2/keyword-miner/trend?market=${market}&keyword=${encodeURIComponent(keyword)}`,
      `/v3/api/keyword-miner/history?market=${market}&keyword=${encodeURIComponent(keyword)}`
    );
  }

  let receivedResponse = false;
  try {
    for (const path of endpoints) {
      const endpoint = path.split('?')[0];
      const core = endpoint.includes('/keywordTrend/');
      let status = '';
      try {
        const response = await fetch(SELLERSPRITE_BASE + path, {
          credentials: 'include',
          headers: { Accept: 'application/json' },
          signal: AbortSignal.timeout(10_000)
        });
        status = `HTTP ${response.status}`;
        const body = await response.text();
        if (response.status === 429) {
          diag.push(endpoint + ' ' + status);
          throw new AdapterError({ code: 'RATE_LIMITED', provider: 'sellersprite', message: '卖家精灵请求过于频繁，请稍后重试。' });
        }
        if (isSellerSpriteAuthFailure(response.status, body, response.url)) {
          diag.push(endpoint + ' ' + status + ' 登录或验证');
          throw new AdapterError({
            code: 'LOGIN_REQUIRED', provider: 'sellersprite', actionUrl: SELLERSPRITE_LOGIN_URL,
            message: '卖家精灵要求登录或验证，请完成后重试。'
          });
        }
        if (!response.ok) {
          diag.push(endpoint + ' ' + status);
          continue;
        }
        const json = JSON.parse(body);
        receivedResponse = true;
        if (core) {
          const history = parseCoreKeywordHistory(json);
          rows = history.rows;
          if (maybeAsin) coreKeywords = history.keywords;
        } else {
          coreKeywords = undefined;
          rows = extractKeywordMonthlyRowsFromJson(keyword, json);
        }
        rows = rows.filter(row => ((core && maybeAsin) || row.keyword.toLowerCase() === keyword.toLowerCase())
          && Number(row.searchVolume) > 0);
        diag.push(`${endpoint} ${status} 有效行 ${rows.length}`);
        if (!rows.length) continue;
        apiResponses.push(core
          ? buildCoreKeywordApiCapture(endpoint, json, diag, capturedAt)
          : { endpoint, capturedAt, summary: diag.join('\n'), rawSample: json });
        break;
      } catch (error) {
        if (error instanceof AdapterError) throw error;
        const reason = error instanceof SyntaxError ? '非 JSON' :
          error instanceof Error && error.name === 'TimeoutError' ? '超时' :
          status ? '响应不完整或格式异常' : '网络异常';
        diag.push(`${endpoint} ${status} ${reason}`);
      }
    }
    if (!rows.length) {
      throw new AdapterError({
        code: receivedResponse ? 'PARSE_FAILED' : 'NETWORK_ERROR',
        message: (receivedResponse ? `「${keyword}」未匹配到有效的月搜索量。` : '卖家精灵趋势接口不可用，请稍后重试。') +
          '可在扩展设置中查看「关键词趋势诊断」。',
        provider: 'sellersprite'
      });
    }
  } finally {
    const entry = `${capturedAt} · ${Date.now() - started} ms\n${diag.join('\n')}`;
    console.info('[SellerOps:ss]', entry);
    try {
      const { trendLog = [] } = await chrome.storage.local.get('trendLog');
      await chrome.storage.local.set({ trendLog: [entry, ...trendLog].slice(0, 30) });
    } catch {
      console.warn('[SellerOps:ss] 无法保存关键词趋势诊断');
    }
  }

  const built = buildKeywordMonthlyCsv(rows);
  const safeSlug = keyword.replace(/[^a-zA-Z0-9_-]+/g, '_').slice(0, 32) || 'keyword';
  return {
    kind: 'keyword_monthly',
    marketplace: market,
    fileName: `sellersprite_${safeSlug}_keyword_monthly.csv`,
    csvText: built.csvText,
    rowCount: built.rowCount,
    source: 'sellersprite',
    strategy: 'fetch',
    capturedAt,
    ...(coreKeywords ? { coreKeywords } : {}),
    ...(apiResponses.length > 0 ? { apiResponses } : {})
  };
}
