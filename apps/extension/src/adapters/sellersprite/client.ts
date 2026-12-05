import { captureMonthlyChartInPage } from './chart-tab.js';
import type { SellerSpriteCsvResult } from '../../protocol/messages.js';
import { normalizeASIN, normalizeMarketplace } from '../../protocol/validators.js';
import { AdapterError, waitForTabComplete } from '../amazon/client.js';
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
            avgPrice: Array.isArray(priceArr) ? parseNumeric(priceArr[i]) : null,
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
        avgPrice: parseNumeric(item.avg_price ?? item.avgPrice ?? item.price),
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
      avgPrice: parseNumeric(item.avg_price ?? item.avgPrice ?? item.price),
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
    lower.includes('"code":401') ||
    lower.includes('请先登录')
  );
}

export async function checkSellerSpriteLoginStatus(): Promise<{
  loggedIn: boolean;
  checkedAt: string;
  loginUrl: string;
}> {
  const checkedAt = new Date().toISOString();
  try {
    const res = await fetch(`${SELLERSPRITE_BASE}/v2/extension/user/info`, {
      method: 'GET',
      credentials: 'include',
      redirect: 'follow'
    });
    const text = await res.text();
    if (!res.ok || isSellerSpriteAuthFailure(res.status, text, res.url)) {
      // Fallback check on workspace home page
      const home = await fetch(`${SELLERSPRITE_BASE}/v3/competitor-lookup`, {
        method: 'GET',
        credentials: 'include',
        redirect: 'follow'
      });
      const homeText = await home.text();
      const loggedIn = home.ok && !isSellerSpriteAuthFailure(home.status, homeText, home.url);
      return { loggedIn, checkedAt, loginUrl: SELLERSPRITE_LOGIN_URL };
    }
    return { loggedIn: true, checkedAt, loginUrl: SELLERSPRITE_LOGIN_URL };
  } catch {
    return { loggedIn: false, checkedAt, loginUrl: SELLERSPRITE_LOGIN_URL };
  }
}

async function tryFetchSellerSpriteJson(endpoints: string[]): Promise<unknown | null> {
  for (const endpoint of endpoints) {
    try {
      const res = await fetch(endpoint, {
        method: 'GET',
        credentials: 'include',
        redirect: 'follow',
        headers: { Accept: 'application/json, text/plain, */*' }
      });
      const text = await res.text();
      if (isSellerSpriteAuthFailure(res.status, text, res.url)) {
        throw new AdapterError({
          code: 'LOGIN_REQUIRED',
          message: '当前浏览器尚未登录卖家精灵或登录已过期，请登录后重试',
          actionUrl: SELLERSPRITE_LOGIN_URL,
          provider: 'sellersprite'
        });
      }
      if (!res.ok) continue;
      const json = JSON.parse(text) as unknown;
      if (json && typeof json === 'object') {
        return json;
      }
    } catch (err) {
      if (err instanceof AdapterError) throw err;
      // Try next candidate endpoint
    }
  }
  return null;
}

async function extractTableRowsFromSellerSpriteTab(
  targetUrl: string
): Promise<{ headers: string[]; rows: string[][]; finalUrl: string; isLoginPage: boolean }> {
  const tab = await chrome.tabs.create({ url: targetUrl, active: false });
  const tabId = tab.id;
  if (!tabId) {
    throw new AdapterError({
      code: 'INTERNAL_ERROR',
      message: '无法打开卖家精灵后台采集标签页',
      provider: 'sellersprite'
    });
  }

  try {
    await waitForTabComplete(tabId, 30_000);
    await new Promise((r) => setTimeout(r, 2500));

    const results = await chrome.scripting.executeScript({
      target: { tabId },
      func: () => {
        const finalUrl = window.location.href;
        const bodyText = (document.body?.innerText || '').slice(0, 2000);
        const isLoginPage =
          finalUrl.toLowerCase().includes('/user/login') ||
          Boolean(document.querySelector('input[type="password"]')) ||
          bodyText.includes('扫码登录');

        const tables = Array.from(document.querySelectorAll('table'));
        let bestHeaders: string[] = [];
        let bestRows: string[][] = [];

        for (const table of tables) {
          const headers = Array.from(table.querySelectorAll('thead th, tr:first-child th')).map(
            (th) => (th.textContent || '').trim()
          );
          const bodyRows = Array.from(table.querySelectorAll('tbody tr')).map((tr) =>
            Array.from(tr.querySelectorAll('td')).map((td) => (td.textContent || '').trim())
          );
          if (bodyRows.length > bestRows.length) {
            bestHeaders = headers;
            bestRows = bodyRows;
          }
        }
        return { headers: bestHeaders, rows: bestRows, finalUrl, isLoginPage };
      }
    });

    const data = results?.[0]?.result as
      | { headers: string[]; rows: string[][]; finalUrl: string; isLoginPage: boolean }
      | undefined;

    if (!data) {
      throw new AdapterError({
        code: 'PARSE_FAILED',
        message: '未能从卖家精灵页面读取到数据',
        provider: 'sellersprite'
      });
    }
    return data;
  } finally {
    try {
      await chrome.tabs.remove(tabId);
    } catch {
      // Ignore already closed tab
    }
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
      avgPrice: priceIdx >= 0 ? parseNumeric(r[priceIdx]) : null,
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

async function extractChartMonthlyFromCompetitorLookupTab(
  asin: string,
  targetUrl: string
): Promise<{
  isLoginPage: boolean;
  headers: string[];
  metrics: ChartCell[][];
  fallbackHeaders: string[];
  fallbackRows: string[][];
  tabDiag: string[];
}> {
  const tab = await chrome.tabs.create({ url: targetUrl, active: false });
  const tabId = tab.id;
  if (!tabId) {
    throw new AdapterError({
      code: 'INTERNAL_ERROR',
      message: '无法打开卖家精灵后台采集标签页',
      provider: 'sellersprite'
    });
  }

  try {
    await waitForTabComplete(tabId, 30_000);

    const results = await chrome.scripting.executeScript({
      target: { tabId },
      args: [asin],
      func: captureMonthlyChartInPage
    });

    const data = results?.[0]?.result as
      | {
          isLoginPage: boolean;
          headers: string[];
          metrics: ChartCell[][];
          fallbackHeaders: string[];
          fallbackRows: string[][];
          tabDiag: string[];
        }
      | undefined;

    if (!data) {
      throw new AdapterError({
        code: 'PARSE_FAILED',
        message: '未能从卖家精灵图表弹窗读取到数据',
        provider: 'sellersprite'
      });
    }
    return data;
  } finally {
    try {
      await chrome.tabs.remove(tabId);
    } catch {
      // Ignore already closed tab
    }
  }
}

function summarizeJsonForLog(rawText: string): string {
  const compact = rawText.replace(/\s+/g, ' ').trim();
  return compact.length > 260 ? `${compact.slice(0, 260)}...` : compact;
}

async function tryFetchSellerSpriteJsonWithDiag(
  endpoints: string[],
  diag: string[]
): Promise<unknown | null> {
  for (const endpoint of endpoints) {
    try {
      const res = await fetch(endpoint, {
        method: 'GET',
        credentials: 'include',
        redirect: 'follow',
        headers: { Accept: 'application/json, text/plain, */*' }
      });
      const text = await res.text();
      diag.push(`GET ${new URL(endpoint).pathname} => HTTP ${res.status} body=${summarizeJsonForLog(text)}`);
      console.info('[SellerOps:ss]', diag[diag.length - 1]);
      if (isSellerSpriteAuthFailure(res.status, text, res.url)) {
        throw new AdapterError({
          code: 'LOGIN_REQUIRED',
          message: '当前浏览器尚未登录卖家精灵或登录已过期，请登录后重试',
          actionUrl: SELLERSPRITE_LOGIN_URL,
          provider: 'sellersprite'
        });
      }
      if (!res.ok) continue;
      const json = JSON.parse(text) as unknown;
      if (json && typeof json === 'object') {
        return json;
      }
    } catch (err) {
      if (err instanceof AdapterError) throw err;
      diag.push(`GET ${endpoint} => ERR ${err instanceof Error ? err.message : String(err)}`);
      console.warn('[SellerOps:ss]', diag[diag.length - 1]);
    }
  }
  return null;
}

async function tryPostSellerSpriteFormJsonWithDiag(
  url: string,
  bodies: string[],
  diag: string[]
): Promise<unknown | null> {
  for (const body of bodies) {
    try {
      const res = await fetch(url, {
        method: 'POST',
        credentials: 'include',
        redirect: 'follow',
        headers: {
          Accept: 'application/json, text/plain, */*',
          'Content-Type': 'application/x-www-form-urlencoded;charset=UTF-8'
        },
        body
      });
      const text = await res.text();
      diag.push(`POST ${new URL(url).pathname} (${body}) => HTTP ${res.status} body=${summarizeJsonForLog(text)}`);
      console.info('[SellerOps:ss]', diag[diag.length - 1]);
      if (isSellerSpriteAuthFailure(res.status, text, res.url)) {
        throw new AdapterError({
          code: 'LOGIN_REQUIRED',
          message: '当前浏览器尚未登录卖家精灵或登录已过期，请登录后重试',
          actionUrl: SELLERSPRITE_LOGIN_URL,
          provider: 'sellersprite'
        });
      }
      if (!res.ok) continue;
      const json = JSON.parse(text) as unknown;
      if (json && typeof json === 'object') {
        return json;
      }
    } catch (err) {
      if (err instanceof AdapterError) throw err;
      diag.push(`POST ${url} (${body}) => ERR ${err instanceof Error ? err.message : String(err)}`);
      console.warn('[SellerOps:ss]', diag[diag.length - 1]);
    }
  }
  return null;
}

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

  let strategy: 'fetch' | 'tab' = 'fetch';
  let rows: ProductMonthlyRow[] = [];
  const diag: string[] = [];

  // 1. Fast path: directly POST SellerSprite's chart-monthly.json endpoint (no tab needed)
  const chartJson = await tryPostSellerSpriteFormJsonWithDiag(
    `${SELLERSPRITE_BASE}/v2/competitor-lookup/chart-monthly.json`,
    [
      `marketId=1&asin=${encodeURIComponent(asin)}`,
      `station=${market}&asin=${encodeURIComponent(asin)}`,
      `market=${market}&asin=${encodeURIComponent(asin)}`
    ],
    diag
  );
  if (chartJson) {
    rows = extractProductMonthlyRowsFromJson(asin, chartJson);
    diag.push(`chart-monthly parsed rows=${rows.length}`);
  }

  // 2. Secondary direct API: unit trend endpoint (/v3/api/trends/amz-unit-trend/1/{ASIN})
  if (rows.length === 0) {
    const unitJson = await tryFetchSellerSpriteJsonWithDiag(
      [`${SELLERSPRITE_BASE}/v3/api/trends/amz-unit-trend/1/${encodeURIComponent(asin)}`],
      diag
    );
    if (unitJson) {
      rows = extractProductMonthlyRowsFromJson(asin, unitJson);
      diag.push(`amz-unit-trend parsed rows=${rows.length}`);
    }
  }

  // 3. Fallback: auto-open competitor-lookup and click "查看图表" in background tab
  const pageUrl = `${SELLERSPRITE_BASE}/v3/competitor-lookup?market=${market}&monthName=bsr_sales_nearly&asin=${encodeURIComponent(asin)}&sellerops_auto_chart=1`;
  if (rows.length === 0) {
    strategy = 'tab';
    const dom = await extractChartMonthlyFromCompetitorLookupTab(asin, pageUrl);
    diag.push(...dom.tabDiag);
    console.info('[SellerOps:ss] tabDiag:', dom.tabDiag);
    if (dom.isLoginPage) {
      throw new AdapterError({
        code: 'LOGIN_REQUIRED',
        message: '请先在浏览器中登录卖家精灵后再同步商品月度数据',
        actionUrl: SELLERSPRITE_LOGIN_URL,
        provider: 'sellersprite'
      });
    }
    if (dom.headers.length > 0 && dom.metrics.length > 0) {
      try {
        rows = parseChartMonthly(asin, dom.headers, dom.metrics, true);
      } catch (err) {
        diag.push(`parseChartMonthly err=${err instanceof Error ? err.message : String(err)}`);
      }
    }
    if (rows.length === 0 && dom.fallbackRows.length > 0) {
      rows = mapDomTableToProductMonthlyRows(asin, dom.fallbackHeaders, dom.fallbackRows);
    }
  }

  if (rows.length === 0) {
    const diagSummary = diag.join(' | ');
    console.warn('[SellerOps:ss] product monthly capture failed:', diagSummary);
    throw new AdapterError({
      code: 'PARSE_FAILED',
      message: `未在卖家精灵读取到 ${asin} 的月度历史数据。[诊断日志: ${diagSummary}]`,
      actionUrl: pageUrl,
      provider: 'sellersprite'
    });
  }

  const built = buildProductMonthlyCsv(rows);
  return {
    kind: 'product_monthly',
    marketplace: market,
    fileName: `sellersprite_${asin}_product_monthly.csv`,
    csvText: built.csvText,
    rowCount: built.rowCount,
    source: 'sellersprite',
    strategy,
    capturedAt: new Date().toISOString()
  };
}

export async function fetchSellerSpriteKeywordMonthly(
  rawKeyword: string,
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
  const keyword = String(rawKeyword || '').trim();
  if (!keyword) {
    throw new AdapterError({
      code: 'INVALID_ARGUMENT',
      message: '请输入需要同步的 ASIN 或关键词',
      provider: 'sellersprite'
    });
  }

  let strategy: 'fetch' | 'tab' = 'fetch';
  let rows: KeywordMonthlyRow[] = [];

  // Fast path: when user enters an ASIN, directly fetch SellerSprite's core keyword trend API
  const maybeAsin = normalizeASIN(keyword);
  if (maybeAsin) {
    const json = await tryFetchSellerSpriteJson([
      `${SELLERSPRITE_BASE}/v3/api/product-research/keywordTrend/1?t=3&nrn=3&asin=${encodeURIComponent(maybeAsin)}`
    ]);
    if (json) {
      try {
        rows = parseCoreKeywordHistory(json).rows;
      } catch {
        rows = extractKeywordMonthlyRowsFromJson(maybeAsin, json);
      }
    }
  }

  if (rows.length === 0) {
    const endpoints = [
      `${SELLERSPRITE_BASE}/v2/keyword-miner/trend?market=${market}&keyword=${encodeURIComponent(keyword)}`,
      `${SELLERSPRITE_BASE}/v3/api/keyword-miner/history?market=${market}&keyword=${encodeURIComponent(keyword)}`
    ];
    const json = await tryFetchSellerSpriteJson(endpoints);
    if (json) {
      rows = extractKeywordMonthlyRowsFromJson(keyword, json);
    }
  }

  if (rows.length === 0) {
    strategy = 'tab';
    const pageUrl = `${SELLERSPRITE_BASE}/v3/keyword-miner?market=${market}&keyword=${encodeURIComponent(keyword)}`;
    const dom = await extractTableRowsFromSellerSpriteTab(pageUrl);
    if (dom.isLoginPage) {
      throw new AdapterError({
        code: 'LOGIN_REQUIRED',
        message: '请先在浏览器中登录卖家精灵后再同步关键词趋势',
        actionUrl: SELLERSPRITE_LOGIN_URL,
        provider: 'sellersprite'
      });
    }
    rows = mapDomTableToKeywordMonthlyRows(keyword, dom.headers, dom.rows);
  }

  if (rows.length === 0) {
    throw new AdapterError({
      code: 'PARSE_FAILED',
      message: `未在卖家精灵读取到「${keyword}」的关键词月度趋势，建议在卖家精灵打开该商品的「查看图表」后点击「推送到 Seller Ops」`,
      actionUrl: maybeAsin
        ? `${SELLERSPRITE_BASE}/v3/competitor-lookup?market=${market}&asin=${encodeURIComponent(maybeAsin)}`
        : `${SELLERSPRITE_BASE}/v3/keyword-miner?market=${market}&keyword=${encodeURIComponent(keyword)}`,
      provider: 'sellersprite'
    });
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
    strategy,
    capturedAt: new Date().toISOString()
  };
}
