import { normalizeASIN } from '../../protocol/validators.js';
import type { ProductMonthlyRow } from './csv-builder.js';
import { isZeroMoneyValue, ZERO_AVG_PRICE_WARNING } from './money.js';

export interface ChartCell {
  text: string;
  warning?: boolean;
}

export interface ChartMonthlyRow extends ProductMonthlyRow {
  warnings: string[];
  salesLowerBound?: boolean;
  revenueLowerBound?: boolean;
}

// The month header and metric rows are separate Element UI tables. Keep column
// positions, including the hidden fixed-label column; never filter by visibility.
export function parseChartMonthly(
  rawAsin: string,
  headers: string[],
  metrics: ChartCell[][],
  allowLowerBounds = false
): ChartMonthlyRow[] {
  const asin = normalizeASIN(rawAsin);
  if (!asin) throw new Error('无法识别图表弹窗内的商品 ASIN，请重新打开查看图表。');
  const months = headers.flatMap((text, index) => {
    const month = text.trim();
    return /^\d{4}-(0[1-9]|1[0-2])$/.test(month) ? [{ month, index }] : [];
  });
  if (!months.length) throw new Error('月度表尚未加载，请等待图表加载完成后重试。');
  if (new Set(months.map((m) => m.month)).size !== months.length) {
    throw new Error('月份列重复，无法确认完整数据，请重新打开图表。');
  }
  const find = (label: string) => {
    const matches = metrics.filter((row) => row[0]?.text.replace(/\s/g, '') === label);
    if (matches.length !== 1) throw new Error(`未能完整识别「${label}」，请等待销量趋势表加载完成。`);
    return matches[0];
  };
  const sales = find('月销量');
  const revenue = find('月销售额');
  const price = find('平均单价');
  const expected = months[months.length - 1].index + 1;
  if ([sales, revenue, price].some((row) => row.length !== expected)) {
    throw new Error('月份与指标列数不一致，已停止推送以避免遗漏或错位。请重新打开图表后重试。');
  }
  const read = (cell: ChartCell, integer: boolean, month: string, label: string): number | null => {
    const raw = cell.text.trim();
    if (/^(?:|[-—–]|N\/?A|null)$/i.test(raw)) return null;
    const value = raw.replace(/[$,\s]/g, '').replace(allowLowerBounds ? /\+$/ : /$^/, '');
    if (!/^\d+(?:\.\d+)?$/.test(value)) {
      throw new Error(`${month}「${label}」不是精确数值（${raw}），已停止推送。`);
    }
    const number = Number(value);
    if (!Number.isFinite(number) || number < 0 || (integer && !Number.isSafeInteger(number))) {
      throw new Error(`${month}「${label}」数值无效，已停止推送。`);
    }
    return number;
  };
  return months.map(({ month, index }) => {
    const rawAvgPrice = read(price[index], false, month, '平均单价');
    const zeroAvgPrice = isZeroMoneyValue(rawAvgPrice);
    const warnings: string[] = [];
    if ([sales[index], revenue[index], price[index]].some((c) => c.warning)) {
      warnings.push('原页面有警示标记，请核对该月份');
    }
    if (zeroAvgPrice) {
      warnings.push(ZERO_AVG_PRICE_WARNING);
    }
    return {
      asin,
      statMonth: month,
      currency: 'USD',
      monthlySales: read(sales[index], true, month, '月销量'),
      monthlyRevenue: read(revenue[index], false, month, '月销售额'),
      avgPrice: zeroAvgPrice ? null : rawAvgPrice,
      salesLowerBound: allowLowerBounds && /\+$/.test(sales[index].text.trim()),
      revenueLowerBound: allowLowerBounds && /\+$/.test(revenue[index].text.trim()),
      warnings
    };
  });
}

export function extractHttpsImageUrl(container: Element | null | undefined): string {
  if (!container) return '';
  const imgs = Array.from(container.querySelectorAll<HTMLImageElement>('img'));
  for (const img of imgs) {
    for (const attr of ['data-old-hires', 'data-src', 'data-original', 'src']) {
      const raw = (img.getAttribute(attr) || '').trim();
      if (!raw.startsWith('https://')) continue;
      if (/sprite|icon|avatar|flag|logo/i.test(raw)) continue;
      return raw;
    }
  }
  return '';
}

export function readChartMonthly(pane: HTMLElement, allowLowerBounds = false): { asin: string; title: string; imageUrl: string; rows: ChartMonthlyRow[] } {
  // Read the product identity from this pane, never from the background search.
  const info = pane.querySelector('.product-info');
  const link = info?.querySelector<HTMLAnchorElement>('a[href*="amazon.com/dp/"]');
  const asin = link?.getAttribute('href')?.match(/\/dp\/([A-Z0-9]{10})(?:[/?#]|$)/i)?.[1] || '';
  const country = info?.querySelector('use')?.getAttribute('xlink:href') ||
    info?.querySelector('use')?.getAttribute('href');
  if (country !== '#icon-us') throw new Error('当前仅支持美国站，请核对图表弹窗内的站点。');
  const table = pane.querySelector('.el-table');
  const header = table?.querySelector('.el-table__header-wrapper thead tr');
  const bodyRows = table?.querySelectorAll<HTMLTableRowElement>('.el-table__body-wrapper tbody > tr');
  if (!header || !bodyRows?.length) throw new Error('月度表尚未加载，请在「销量趋势」中等待表格出现后重试。');
  const headers = Array.from(header.querySelectorAll('th')).map((cell) => cell.textContent || '');
  const metrics = Array.from(bodyRows, (row) => Array.from(row.cells, (cell) => ({
    text: cell.textContent || '',
    warning: Boolean(cell.querySelector('[class*="warning"], [class*="warn"], [class*="exclamation"]'))
  })));
  // Detect partial rendering instead of exporting only the visible columns.
  const declared = table?.querySelectorAll('.el-table__header-wrapper colgroup col:not([name="gutter"])').length || 0;
  if (declared && declared !== headers.filter((h) => h.trim()).length) {
    throw new Error('检测到未完整加载的月份列，请等待表格加载完成后重试。');
  }
  const rows = parseChartMonthly(asin, headers, metrics, allowLowerBounds);
  const imageUrl = extractHttpsImageUrl(info);
  return { asin: rows[0].asin, title: info?.querySelector('.media-body-t')?.textContent?.trim() || '', imageUrl, rows };
}
