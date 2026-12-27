import { extractHttpsImageUrl, readChartMonthly, type ChartMonthlyRow } from './chart-monthly.js';
import { isZeroMoneyValue, moneyForCsv, priceForCsv } from './money.js';
import { buildKeywordMonthlyCsv, escapeCsvCell, isBlankOrNAMetric, type KeywordMonthlyRow } from './csv-builder.js';
import { normalizeSellerRegionCode } from '../amazon/seller-region.js';
import type { ApiResponseCapture, CoreKeywordCapture, ImportCsvFile } from '../../protocol/messages.js';

export interface BundleMonthlyRow extends ChartMonthlyRow { child?: ChartMonthlyRow }
export interface CapturedBundle {
  asin: string; title: string; parentAsin: string; imageUrl?: string;
  sellerRegion?: string; sellerName?: string;
  rows: BundleMonthlyRow[];
  keywords: CoreKeywordCapture[]; keywordRows: KeywordMonthlyRow[];
  childError?: string; keywordError?: string;
  keywordApiPayload?: unknown;
}

/**
 * Extracts seller region & name from a SellerSprite competitor/product table row DOM when present.
 */
export function extractSellerMetaFromTableRow(row: Element | null | undefined): {
  sellerRegion?: string;
  sellerName?: string;
} {
  if (!row) return {};
  const text = row.textContent || '';

  // 1. Explicit text labels such as "卖家所属地：CN" or "卖家：XXX"
  let sellerRegion =
    normalizeSellerRegionCode(
      text.match(/(?:卖家所属地|所属地|卖家国家)\s*[:：]\s*([^\s,，/|]+)/i)?.[1]
    ) || undefined;
  const sellerName =
    text.match(/卖家(?:名称)?\s*[:：]\s*([^\n\r]+)/)?.[1]?.trim().slice(0, 160) || undefined;

  // 2. Flag icon inside seller-specific cells (avoid marketplace icon in the first product cell)
  if (!sellerRegion) {
    const cells = Array.from(row.querySelectorAll('td'));
    for (let i = 1; i < cells.length; i++) {
      const cell = cells[i];
      const cellClass = (cell.className || '').toLowerCase();
      const cellText = (cell.textContent || '').trim();
      const useEl = cell.querySelector('use');
      const href = useEl?.getAttribute('xlink:href') || useEl?.getAttribute('href') || '';
      const iconCode = href.match(/#icon-([a-z]{2})\b/i)?.[1];
      if (iconCode) {
        const norm = normalizeSellerRegionCode(iconCode);
        if (norm) {
          sellerRegion = norm;
          break;
        }
      }
      const flagImg = cell.querySelector<HTMLImageElement>('img[src*="flag"], img[alt*="flag"], img[class*="flag"]');
      const imgCode =
        flagImg?.getAttribute('src')?.match(/\/([a-z]{2})\.(?:svg|png|webp)\b/i)?.[1] ||
        flagImg?.getAttribute('title') ||
        flagImg?.getAttribute('alt');
      if (imgCode) {
        const norm = normalizeSellerRegionCode(imgCode);
        if (norm) {
          sellerRegion = norm;
          break;
        }
      }
      if (cellClass.includes('seller') || cellClass.includes('nation') || cellClass.includes('country')) {
        const norm = normalizeSellerRegionCode(cellText);
        if (norm) {
          sellerRegion = norm;
          break;
        }
      }
    }
  }

  return { sellerRegion, sellerName };
}

export async function waitForMonthly(pane: HTMLElement, asin?: string, child = false): Promise<ReturnType<typeof readChartMonthly>> {
  const until = Date.now() + 20_000;
  let last = '图表未加载';
  do {
    try {
      const data = readChartMonthly(pane, child);
      if (!asin || data.asin === asin) return data;
      last = '子体图表与当前商品不一致';
    } catch (err) { last = err instanceof Error ? err.message : last; }
    await new Promise(resolve => setTimeout(resolve, 250));
  } while (Date.now() < until && pane.isConnected);
  throw new Error(last);
}

export function parseCoreKeywordHistory(payload: unknown): { keywords: CoreKeywordCapture[]; rows: KeywordMonthlyRow[] } {
  const response = payload as { code?: string; data?: Array<{ keyword?: unknown; months?: unknown[]; searches?: unknown[] }> };
  if (response?.code !== 'OK' || !Array.isArray(response.data)) throw new Error('核心关键词数据不可用，请确认卖家精灵登录状态与权限。');
  const keywords: CoreKeywordCapture[] = [];
  const rows: KeywordMonthlyRow[] = [];
  const seen = new Set<string>();
  for (const entry of response.data.slice(0, 5)) {
    const keyword = typeof entry.keyword === 'string' ? entry.keyword.trim() : '';
    if (!keyword || keyword.length > 255 || seen.has(keyword.toLowerCase())) throw new Error('核心关键词名称无效或重复。');
    if (!entry.months?.length || entry.months.length !== entry.searches?.length) throw new Error(`「${keyword}」月份与搜索量未完整加载。`);
    seen.add(keyword.toLowerCase());
    const keyMonths = new Set<string>();
    entry.months.forEach((value, i) => {
      const month = String(value);
      const searches = entry.searches![i];
      if (!/^\d{4}-(0[1-9]|1[0-2])$/.test(month) || keyMonths.has(month)) throw new Error('核心词月份格式无效或重复。');
      keyMonths.add(month);
      if (searches == null || searches === '') return;
      if (typeof searches !== 'number' || !Number.isSafeInteger(searches) || searches < 0) throw new Error('核心词搜索量不是精确的非负整数。');
      // 2026-12-04 decision: retain MONTHLY ABA semantics. The reverse-keyword
      // page exposes WEEKLY ABA ranks; never map them into monthly aba_rank.
      // Missing monthly ranks are omitted, preserving existing database values.
      // TODO: introduce separately dated weekly snapshots if later requested.
      rows.push({ keyword, statMonth: month, searchVolume: searches });
    });
    keywords.push({ keyword, rankOrder: keywords.length + 1 });
  }
  if (!keywords.length || !rows.length) throw new Error('当前商品没有可读取的核心关键词月度历史。');
  return { keywords, rows };
}

export async function captureBundle(activePane: HTMLElement): Promise<CapturedBundle> {
  const drawer = activePane.closest('.el-drawer') || document;
  const originalTab = drawer.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]');
  const sellTab = drawer.querySelector<HTMLElement>('#tab-sell');
  sellTab?.click();
  const parentPane = drawer.querySelector<HTMLElement>('#pane-sell');
  if (!parentPane) throw new Error('未找到销量趋势，请重新打开查看图表。');
  const parent = await waitForMonthly(parentPane);
  const bundle: CapturedBundle = { ...parent, parentAsin: '', keywords: [], keywordRows: [] };
  const productRow = Array.from(document.querySelectorAll('tbody tr')).find(r =>
    new RegExp(`(?:^|[^父])ASIN\\s*[:：]\\s*${parent.asin}\\b`).test(r.textContent || ''));
  bundle.parentAsin = productRow?.textContent?.match(/父ASIN\s*[:：]\s*([A-Z0-9]{10})/i)?.[1]?.toUpperCase() || '';
  if (!bundle.imageUrl) {
    bundle.imageUrl = extractHttpsImageUrl(productRow);
  }
  const sellerMeta = extractSellerMetaFromTableRow(productRow);
  if (sellerMeta.sellerRegion) bundle.sellerRegion = sellerMeta.sellerRegion;
  if (sellerMeta.sellerName) bundle.sellerName = sellerMeta.sellerName;
  try {
    drawer.querySelector<HTMLElement>('#tab-amzunit')?.click();
    const childPane = drawer.querySelector<HTMLElement>('#pane-amzunit');
    if (!childPane) throw new Error('未找到子体销量趋势。');
    const child = await waitForMonthly(childPane, parent.asin, true);
    const children = new Map(child.rows.map(r => [r.statMonth, r]));
    bundle.rows = parent.rows.map(r => ({ ...r, child: children.get(r.statMonth) }));
    // Retain child months even if the parent table has a different date range.
    const parentMonths = new Set(bundle.rows.map(r => r.statMonth));
    for (const row of child.rows) if (!parentMonths.has(row.statMonth)) bundle.rows.push({ asin: parent.asin, statMonth: row.statMonth, currency: 'USD', warnings: [...row.warnings], child: row });
    bundle.rows.sort((a,b) => a.statMonth.localeCompare(b.statMonth));
  } catch (err) { bundle.childError = err instanceof Error ? err.message : '子体数据读取失败'; }
  finally { originalTab?.click(); }
  try {
    // This is the exact same-origin endpoint used by the site's visible core
    // keyword chart. Credentials remain local; no third-party tokens are read.
    const url = `/v3/api/product-research/keywordTrend/1?t=3&nrn=3&asin=${encodeURIComponent(parent.asin)}`;
    const response = await fetch(url, { credentials: 'include' });
    if (!response.ok) throw new Error('核心关键词读取失败，请确认卖家精灵登录状态。');
    const keywordPayload = await response.json();
    bundle.keywordApiPayload = keywordPayload;
    const history = parseCoreKeywordHistory(keywordPayload);
    bundle.keywords = history.keywords;
    bundle.keywordRows = history.rows;
    if (!(await chrome.storage.local.get('allowTrafficTab')).allowTrafficTab) {
      bundle.keywordError = '未采集浏览占比，保留已有值。可在扩展设置中启用临时标签页采集。';
      return bundle;
    }
    const traffic = await chrome.runtime.sendMessage({ type: 'SELLEROPS_CAPTURE_KEYWORD_TRAFFIC', asin: parent.asin, keywords: bundle.keywords.map(k => k.keyword) });
    if (traffic?.ok) for (const keyword of bundle.keywords) {
      const found = traffic.data.find((r: { keyword: string }) => r.keyword.toLowerCase() === keyword.keyword.toLowerCase());
      if (found) { keyword.trafficShareBp = found.trafficShareBp; keyword.trafficAsOf = new Date().toISOString().slice(0,10); }
    }
    if (!traffic?.ok || bundle.keywords.some(k => k.trafficShareBp == null)) bundle.keywordError = '部分浏览占比未读到，将保留空白或数据库现有值。月度搜索量已完整读取。';
  } catch (err) { bundle.keywordError = err instanceof Error ? err.message : '关键词读取失败'; }
  return bundle;
}

export function buildBundleFiles(bundle: CapturedBundle, selectedMonths: Set<string>, includeChild: boolean, includeKeywords: boolean): ImportCsvFile[] {
  const asOf = new Date().toISOString();
  const profileHeader = [
    'asin',
    'title',
    'parent_asin',
    ...(bundle.imageUrl ? ['image_url'] : []),
    ...(bundle.sellerRegion ? ['seller_region'] : []),
    ...(bundle.sellerName ? ['seller_name'] : []),
    'currency',
    'source_as_of'
  ];
  const profileRow = [
    bundle.asin,
    bundle.title,
    bundle.parentAsin,
    ...(bundle.imageUrl ? [bundle.imageUrl] : []),
    ...(bundle.sellerRegion ? [bundle.sellerRegion] : []),
    ...(bundle.sellerName ? [bundle.sellerName] : []),
    'USD',
    asOf
  ];
  const profile = [profileHeader, profileRow].map(r => r.map(escapeCsvCell).join(',')).join('\n') + '\n';
  const headers = ['asin','stat_month','currency','monthly_sales','monthly_revenue','avg_price','child_sales','child_sales_is_lower_bound','child_revenue','child_revenue_is_lower_bound','source_as_of'];
  const lines = [headers.join(',')];
  const normalizeAvgPrice = (val: number | string | null | undefined) =>
    val == null || val === '' || isZeroMoneyValue(val) ? null : val;
  const monthlyByKey: Record<string, unknown> = {};
  for (const row of bundle.rows.filter(r=>selectedMonths.has(r.statMonth))) {
    monthlyByKey[`${bundle.asin}|${row.statMonth}`] = {
      parent: {
        monthlySales: row.monthlySales ?? null,
        monthlyRevenue: row.monthlyRevenue ?? null,
        avgPrice: row.avgPrice ?? null,
        warnings: row.warnings
      },
      ...(includeChild && row.child
        ? {
            child: {
              monthlySales: row.child.monthlySales ?? null,
              monthlyRevenue: row.child.monthlyRevenue ?? null,
              avgPrice: row.child.avgPrice ?? null,
              salesLowerBound: row.child.salesLowerBound ?? false,
              revenueLowerBound: row.child.revenueLowerBound ?? false,
              warnings: row.child.warnings
            }
          }
        : {})
    };
    const c = includeChild ? row.child : undefined;
    const monthlyRevenue = moneyForCsv(row.monthlyRevenue);
    const avgPrice = priceForCsv(normalizeAvgPrice(row.avgPrice) ?? normalizeAvgPrice(c?.avgPrice));
    const childSales = c?.monthlySales ?? null;
    const childSalesFlag = !isBlankOrNAMetric(childSales) ? String(Boolean(c?.salesLowerBound)) : '';
    const childRevenue = moneyForCsv(c?.monthlyRevenue);
    const childRevenueFlag = !isBlankOrNAMetric(childRevenue) ? String(Boolean(c?.revenueLowerBound)) : '';
    if ([row.monthlySales, monthlyRevenue, avgPrice, childSales, childRevenue].every(isBlankOrNAMetric)) continue;
    const values = [
      bundle.asin,
      row.statMonth,
      'USD',
      row.monthlySales,
      monthlyRevenue,
      avgPrice,
      childSales,
      childSalesFlag,
      childRevenue,
      childRevenueFlag,
      asOf
    ];
    lines.push(values.map(escapeCsvCell).join(','));
  }
  if (lines.length < 2) throw new Error('请选择至少一个有数据的月份。');
  const monthlyApiResponses: ApiResponseCapture[] =
    Object.keys(monthlyByKey).length > 0
      ? [{ endpoint: 'sellersprite:chart-drawer', capturedAt: asOf, byEntityKey: monthlyByKey }]
      : [];
  const files: ImportCsvFile[] = [
    { kind:'product_profile',fileName:`${bundle.asin}_profile.csv`,csvText:profile,rowCount:1 },
    {
      kind:'product_monthly',
      fileName:`${bundle.asin}_monthly.csv`,
      csvText:lines.join('\n')+'\n',
      rowCount:lines.length-1,
      ...(monthlyApiResponses.length > 0 ? { apiResponses: monthlyApiResponses } : {})
    }
  ];
  if (includeKeywords && bundle.keywordRows.length) {
    const built = buildKeywordMonthlyCsv(bundle.keywordRows);
    if (built.rowCount > 0) {
      const kwByKey: Record<string, unknown> = {};
      const kwList = (
        bundle.keywordApiPayload as {
          data?: Array<{ keyword?: unknown; months?: unknown[]; searches?: unknown[] }>;
        } | null
      )?.data;
      if (Array.isArray(kwList)) {
        for (const entry of kwList.slice(0, 5)) {
          const kw = typeof entry?.keyword === 'string' ? entry.keyword.trim().toLowerCase() : '';
          if (!kw || !Array.isArray(entry.months) || !Array.isArray(entry.searches)) continue;
          entry.months.forEach((m, idx) => {
            const month = String(m || '');
            if (/^\d{4}-(0[1-9]|1[0-2])$/.test(month)) {
              kwByKey[`${kw}|${month}`] = {
                keyword: entry.keyword,
                month,
                searches: entry.searches?.[idx] ?? null
              };
            }
          });
        }
      }
      const kwApiResponses: ApiResponseCapture[] =
        Object.keys(kwByKey).length > 0
          ? [
              {
                endpoint: '/v3/api/product-research/keywordTrend/1',
                capturedAt: asOf,
                byEntityKey: kwByKey
              }
            ]
          : [];
      files.push({
        kind:'keyword_monthly',
        fileName:`${bundle.asin}_keywords.csv`,
        ...built,
        ...(kwApiResponses.length > 0 ? { apiResponses: kwApiResponses } : {})
      });
    }
  }
  return files;
}
