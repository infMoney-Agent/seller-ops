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

  const rows: ProductMonthlyRow[] = [];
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
      func: async (targetAsin: string) => {
        const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));
        const checkLogin = () => {
          const finalUrl = window.location.href.toLowerCase();
          const bodyText = (document.body?.innerText || '').slice(0, 2000);
          return (
            finalUrl.includes('/user/login') ||
            Boolean(document.querySelector('input[type="password"]')) ||
            bodyText.includes('扫码登录')
          );
        };

        const readPaneTable = () => {
          const pane =
            document.querySelector<HTMLElement>('#pane-sell') ||
            document.querySelector<HTMLElement>('#pane-amzunit');
          if (!pane) return null;
          const table = pane.querySelector('.el-table');
          const headerRow = table?.querySelector('.el-table__header-wrapper thead tr');
          const bodyRows = table?.querySelectorAll<HTMLTableRowElement>(
            '.el-table__body-wrapper tbody > tr'
          );
          if (!headerRow || !bodyRows?.length) return null;
          const headers = Array.from(headerRow.querySelectorAll('th')).map(
            (th) => th.textContent || ''
          );
          const hasMonth = headers.some((h) => /^\d{4}-(0[1-9]|1[0-2])$/.test(h.trim()));
          if (!hasMonth) return null;
          const metrics = Array.from(bodyRows, (row) =>
            Array.from(row.cells, (cell) => ({
              text: cell.textContent || '',
              warning: Boolean(
                cell.querySelector('[class*="warning"], [class*="warn"], [class*="exclamation"]')
              )
            }))
          );
          return { headers, metrics };
        };

        const findAndClickChartButton = () => {
          const rows = Array.from(document.querySelectorAll<HTMLTableRowElement>('tbody tr'));
          const targetRow =
            rows.find((r) => (r.textContent || '').toUpperCase().includes(targetAsin)) || rows[0];
          if (!targetRow) return false;

          const clickables = Array.from(
            targetRow.querySelectorAll<HTMLElement>(
              'a, button, span[role="button"], i, svg, .el-tooltip'
            )
          );
          const matchByLabel = clickables.find((el) => {
            const label = [
              el.getAttribute('title'),
              el.getAttribute('aria-label'),
              el.textContent,
              el.className?.toString?.()
            ]
              .filter(Boolean)
              .join(' ');
            return /查看图表|销量趋势|趋势图|chart|trend|icon-chart|icon-trend/i.test(label);
          });
          if (matchByLabel) {
            matchByLabel.click();
            return true;
          }

          // Fallback: click the first action icon in the rightmost operation cell (orange bar-chart icon)
          const cells = Array.from(targetRow.querySelectorAll<HTMLTableCellElement>('td'));
          const opCell = cells[cells.length - 1];
          const firstOpAction = opCell?.querySelector<HTMLElement>(
            'a, button, span.el-tooltip, i, svg'
          );
          if (firstOpAction) {
            firstOpAction.click();
            return true;
          }
          return false;
        };

        // Wait for product row to render, then click "查看图表"
        let clicked = false;
        const waitStart = Date.now();
        while (Date.now() - waitStart < 15_000) {
          if (checkLogin()) {
            return {
              isLoginPage: true,
              headers: [],
              metrics: [],
              fallbackHeaders: [],
              fallbackRows: []
            };
          }
          const existing = readPaneTable();
          if (existing) {
            return {
              isLoginPage: false,
              headers: existing.headers,
              metrics: existing.metrics,
              fallbackHeaders: [],
              fallbackRows: []
            };
          }
          if (!clicked) {
            clicked = findAndClickChartButton();
          }
          await sleep(400);
        }

        // Fallback: return any generic table on page
        const tables = Array.from(document.querySelectorAll('table'));
        let fallbackHeaders: string[] = [];
        let fallbackRows: string[][] = [];
        for (const table of tables) {
          const headers = Array.from(table.querySelectorAll('thead th, tr:first-child th')).map(
            (th) => (th.textContent || '').trim()
          );
          const bodyRows = Array.from(table.querySelectorAll('tbody tr')).map((tr) =>
            Array.from(tr.querySelectorAll('td')).map((td) => (td.textContent || '').trim())
          );
          if (bodyRows.length > fallbackRows.length) {
            fallbackHeaders = headers;
            fallbackRows = bodyRows;
          }
        }
        return {
          isLoginPage: checkLogin(),
          headers: [],
          metrics: [],
          fallbackHeaders,
          fallbackRows
        };
      }
    });

    const data = results?.[0]?.result as
      | {
          isLoginPage: boolean;
          headers: string[];
          metrics: ChartCell[][];
          fallbackHeaders: string[];
          fallbackRows: string[][];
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

  let strategy: 'fetch' | 'tab' = 'tab';
  let rows: ProductMonthlyRow[] = [];

  // 1. Auto-open competitor-lookup and click "查看图表" to capture full parent monthly table
  const pageUrl = `${SELLERSPRITE_BASE}/v3/competitor-lookup?market=${market}&monthName=bsr_sales_nearly&asin=${encodeURIComponent(asin)}`;
  const dom = await extractChartMonthlyFromCompetitorLookupTab(asin, pageUrl);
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
    } catch {
      // Fall through to generic table or direct trend API
    }
  }
  if (rows.length === 0 && dom.fallbackRows.length > 0) {
    rows = mapDomTableToProductMonthlyRows(asin, dom.fallbackHeaders, dom.fallbackRows);
  }

  // 2. Fallback to real same-origin unit trend API (/v3/api/trends/amz-unit-trend/1/{ASIN})
  if (rows.length === 0) {
    strategy = 'fetch';
    const json = await tryFetchSellerSpriteJson([
      `${SELLERSPRITE_BASE}/v3/api/trends/amz-unit-trend/1/${encodeURIComponent(asin)}`
    ]);
    if (json) {
      rows = extractProductMonthlyRowsFromJson(asin, json);
    }
  }

  if (rows.length === 0) {
    throw new AdapterError({
      code: 'PARSE_FAILED',
      message: `未在卖家精灵读取到 ${asin} 的月度历史数据，建议在卖家精灵打开该商品的「查看图表 → 销量趋势」后点击「推送到 Seller Ops」`,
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
