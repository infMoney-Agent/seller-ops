import { readChartMonthly, type ChartMonthlyRow } from './chart-monthly.js';
import { isZeroMoneyValue, moneyForCsv, priceForCsv } from './money.js';
import { buildKeywordMonthlyCsv, escapeCsvCell, isBlankOrNAMetric, type KeywordMonthlyRow } from './csv-builder.js';
import type { CoreKeywordCapture, ImportCsvFile } from '../../protocol/messages.js';

export interface BundleMonthlyRow extends ChartMonthlyRow { child?: ChartMonthlyRow }
export interface CapturedBundle {
  asin: string; title: string; parentAsin: string; rows: BundleMonthlyRow[];
  keywords: CoreKeywordCapture[]; keywordRows: KeywordMonthlyRow[];
  childError?: string; keywordError?: string;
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
    const history = parseCoreKeywordHistory(await response.json());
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
  const profile = [ ['asin','title','parent_asin','currency','source_as_of'], [bundle.asin,bundle.title,bundle.parentAsin,'USD',asOf] ].map(r=>r.map(escapeCsvCell).join(',')).join('\n')+'\n';
  const headers = ['asin','stat_month','currency','monthly_sales','monthly_revenue','avg_price','child_sales','child_revenue','child_sales_lower_bound','child_revenue_lower_bound','source_as_of'];
  const lines = [headers.join(',')];
  const normalizeAvgPrice = (val: number | string | null | undefined) =>
    val == null || val === '' || isZeroMoneyValue(val) ? null : val;
  for (const row of bundle.rows.filter(r=>selectedMonths.has(r.statMonth))) {
    const c = includeChild ? row.child : undefined;
    const avgPrice = normalizeAvgPrice(row.avgPrice) ?? normalizeAvgPrice(c?.avgPrice);
    const values = [bundle.asin,row.statMonth,'USD',row.monthlySales,row.monthlyRevenue,avgPrice,
      c?.salesLowerBound ? null : c?.monthlySales, c?.revenueLowerBound ? null : c?.monthlyRevenue,
      c?.salesLowerBound ? c.monthlySales : null, c?.revenueLowerBound ? c.monthlyRevenue : null,asOf];
    for (const index of [4, 7, 9]) values[index] = moneyForCsv(values[index]);
    values[5] = priceForCsv(values[5]);
    if (values.slice(3, 10).every(isBlankOrNAMetric)) continue;
    lines.push(values.map(escapeCsvCell).join(','));
  }
  if (lines.length < 2) throw new Error('请选择至少一个有数据的月份。');
  const files: ImportCsvFile[] = [
    { kind:'product_profile',fileName:`${bundle.asin}_profile.csv`,csvText:profile,rowCount:1 },
    { kind:'product_monthly',fileName:`${bundle.asin}_monthly.csv`,csvText:lines.join('\n')+'\n',rowCount:lines.length-1 }
  ];
  if (includeKeywords && bundle.keywordRows.length) {
    const built = buildKeywordMonthlyCsv(bundle.keywordRows);
    if (built.rowCount > 0) {
      files.push({kind:'keyword_monthly',fileName:`${bundle.asin}_keywords.csv`,...built});
    }
  }
  return files;
}
