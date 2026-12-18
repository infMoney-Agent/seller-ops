import { moneyForCsv, priceForCsv } from './money.js';

export interface ProductMonthlyRow {
  asin: string;
  statMonth: string; // YYYY-MM
  currency?: string;
  monthlySales?: number | string | null;
  monthlyRevenue?: number | string | null;
  avgPrice?: number | string | null;
  bsrRank?: number | string | null;
  bsrCategory?: string | null;
  childSales?: number | null;
  childSalesIsLowerBound?: boolean;
  childRevenue?: number | null;
  childRevenueIsLowerBound?: boolean;
  sourceAsOf?: string | null;
}

export interface KeywordMonthlyRow {
  keyword: string;
  statMonth: string; // YYYY-MM
  searchVolume?: number | string | null;
  purchaseVolume?: number | string | null;
  purchaseRate?: number | string | null;
  abaRank?: number | string | null;
  sourceAsOf?: string | null;
}

const FORMULA_PREFIX_RE = /^[=+\-@]/;

export function isBlankOrNAMetric(value: unknown): boolean {
  if (value === null || value === undefined) return true;
  const u = String(value).trim().toUpperCase();
  return u === '' || u === '--' || u === '-' || u === 'N/A' || u === 'NA';
}

export function escapeCsvCell(value: unknown): string {
  if (value === null || value === undefined) return '';
  let text = String(value).replace(/\r\n/g, '\n').replace(/\r/g, '\n').trim();
  if (!text) return '';
  // Guard against spreadsheet formula injection (backend sellersprite_acl rejects formula cells)
  if (FORMULA_PREFIX_RE.test(text) && !/^-\d+(\.\d+)?$/.test(text)) {
    text = `'${text}`;
  }
  if (text.includes(',') || text.includes('"') || text.includes('\n')) {
    return `"${text.replace(/"/g, '""')}"`;
  }
  return text;
}

export function normalizeStatMonth(raw: string): string | null {
  const s = String(raw || '').trim();
  const ym = s.match(/^(\d{4})[-/.年](\d{1,2})/);
  if (ym) {
    const year = ym[1];
    const month = ym[2].padStart(2, '0');
    const mNum = Number(month);
    if (mNum >= 1 && mNum <= 12) return `${year}-${month}`;
  }
  const compact = s.match(/^(\d{4})(\d{2})$/);
  if (compact) {
    const mNum = Number(compact[2]);
    if (mNum >= 1 && mNum <= 12) return `${compact[1]}-${compact[2]}`;
  }
  return null;
}

export function buildProductMonthlyCsv(rows: ProductMonthlyRow[]): {
  csvText: string;
  rowCount: number;
} {
  const includeChild = rows.some(row => row.childSales !== undefined || row.childRevenue !== undefined);
  const header = [
    'asin',
    'stat_month',
    'currency',
    'monthly_sales',
    'monthly_revenue',
    'avg_price',
    'bsr_rank',
    'bsr_category',
    ...(includeChild ? ['child_sales', 'child_sales_is_lower_bound', 'child_revenue', 'child_revenue_is_lower_bound'] : []),
    'source_as_of'
  ];
  const lines = [header.join(',')];
  const today = new Date().toISOString();
  let count = 0;

  for (const row of rows) {
    const asin = String(row.asin || '').trim().toUpperCase();
    const statMonth = normalizeStatMonth(row.statMonth);
    if (!asin || !statMonth) continue;

    const monthlyRevenue = moneyForCsv(row.monthlyRevenue);
    const avgPrice = priceForCsv(row.avgPrice);
    const childRevenue = includeChild ? moneyForCsv(row.childRevenue) : '';
    const childSalesFlag =
      includeChild && !isBlankOrNAMetric(row.childSales) ? String(Boolean(row.childSalesIsLowerBound)) : '';
    const childRevenueFlag =
      includeChild && !isBlankOrNAMetric(childRevenue) ? String(Boolean(row.childRevenueIsLowerBound)) : '';
    const hasMetric =
      !isBlankOrNAMetric(row.monthlySales) ||
      !isBlankOrNAMetric(monthlyRevenue) ||
      !isBlankOrNAMetric(avgPrice) ||
      !isBlankOrNAMetric(row.bsrRank) ||
      !isBlankOrNAMetric(row.bsrCategory) ||
      (includeChild &&
        (!isBlankOrNAMetric(row.childSales) ||
          !isBlankOrNAMetric(childRevenue)));
    if (!hasMetric) continue;

    lines.push(
      [
        asin,
        statMonth,
        row.currency || 'USD',
        row.monthlySales ?? '',
        monthlyRevenue,
        avgPrice,
        row.bsrRank ?? '',
        row.bsrCategory ?? '',
        ...(includeChild ? [row.childSales, childSalesFlag, childRevenue, childRevenueFlag] : []),
        row.sourceAsOf || today
      ]
        .map(escapeCsvCell)
        .join(',')
    );
    count += 1;
  }

  return {
    csvText: lines.join('\n') + '\n',
    rowCount: count
  };
}

export function buildKeywordMonthlyCsv(rows: KeywordMonthlyRow[]): {
  csvText: string;
  rowCount: number;
} {
  const header = [
    'keyword',
    'stat_month',
    'search_volume',
    'purchase_volume',
    'purchase_rate',
    'aba_rank',
    'source_as_of'
  ];
  const lines = [header.join(',')];
  const today = new Date().toISOString();
  let count = 0;

  for (const row of rows) {
    const keyword = String(row.keyword || '').trim();
    const statMonth = normalizeStatMonth(row.statMonth);
    if (!keyword || !statMonth) continue;

    const hasMetric =
      !isBlankOrNAMetric(row.searchVolume) ||
      !isBlankOrNAMetric(row.purchaseVolume) ||
      !isBlankOrNAMetric(row.purchaseRate) ||
      !isBlankOrNAMetric(row.abaRank);
    if (!hasMetric) continue;

    lines.push(
      [
        keyword,
        statMonth,
        row.searchVolume ?? '',
        row.purchaseVolume ?? '',
        row.purchaseRate ?? '',
        row.abaRank ?? '',
        row.sourceAsOf || today
      ]
        .map(escapeCsvCell)
        .join(',')
    );
    count += 1;
  }

  return {
    csvText: lines.join('\n') + '\n',
    rowCount: count
  };
}
