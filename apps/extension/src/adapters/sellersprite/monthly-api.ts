import type { ProductMonthlyRow } from './csv-builder.js';
import { normalizePositivePrice } from './money.js';

function object(value: unknown): Record<string, unknown> {
  if (!value || typeof value !== 'object' || Array.isArray(value)) throw new Error('响应结构无效');
  return value as Record<string, unknown>;
}

export class MonthlyItemError extends Error {}

function metric(value: unknown, integer = false): number | null {
  if (value == null || value === '') return null;
  if (typeof value !== 'number' || !Number.isFinite(value) || value < 0 || (integer && !Number.isSafeInteger(value))) {
    throw new MonthlyItemError('接口指标不是有效的非负数');
  }
  return value;
}

function data(payload: unknown, asin: string): Record<string, unknown> {
  const response = object(payload);
  if (response.success === false || (response.code != null && response.code !== 'OK')) throw new Error('接口未成功返回数据');
  const result = object(response.data);
  if (result.asin !== asin) throw new MonthlyItemError('响应 ASIN 与当前商品不一致');
  return result;
}

const validMonth = (month: string) => /^\d{4}-(0[1-9]|1[0-2])$/.test(month);

export function parseParentMonths(asin: string, parentPayload: unknown) {
  const parent = data(parentPayload, asin);
  if (parent.marketId !== 1) throw new MonthlyItemError('父体响应站点不是美国站');
  const chart = object(parent.chartData);
  const rows = new Map<string, ProductMonthlyRow>();
  for (const [month, raw] of Object.entries(chart)) {
    if (!validMonth(month)) throw new MonthlyItemError('父体月份无效');
    const item = object(raw);
    if (item.asin != null && item.asin !== asin) throw new MonthlyItemError('父体月份 ASIN 不一致');
    rows.set(month, { asin, statMonth: month, currency: 'USD',
      monthlySales: metric(item.totalUnits, true), monthlyRevenue: metric(item.totalAmount),
      avgPrice: normalizePositivePrice(metric(item.averagePrice)), bsrRank: metric(item.bsrRank, true),
      bsrCategory: typeof item.bsrLabel === 'string' ? item.bsrLabel : '' });
  }
  return rows;
}

export function parseMonthlyApiResponses(asin: string, parentPayload: unknown, childPayload: unknown): ProductMonthlyRow[] {
  return mergeChildMonths(asin, parseParentMonths(asin, parentPayload), childPayload);
}

export function mergeChildMonths(asin: string, rows: Map<string, ProductMonthlyRow>, childPayload: unknown) {
  const child = data(childPayload, asin);
  if (!Array.isArray(child.trend)) throw new Error('子体趋势结构无效');
  if (!rows.size && !child.trend.length) return [];
  if (!rows.size) throw new MonthlyItemError('父体月度数据为空');
  if (!child.trend.length) throw new MonthlyItemError('子体月度数据为空');
  const seen = new Set<string>();
  for (const raw of child.trend) {
    const item = object(raw);
    const month = String(item.date);
    if (!validMonth(month) || seen.has(month)) throw new MonthlyItemError('子体月份无效或重复');
    seen.add(month);
    const row = rows.get(month) ?? { asin, statMonth: month, currency: 'USD' };
    // Amazon unit trends are purchase-band lower bounds, as in the existing
    // child chart import. Mark non-null values with *_is_lower_bound = true.
    row.childSales = metric(item.unit, true);
    row.childSalesIsLowerBound = row.childSales !== null;
    row.childRevenue = metric(item.amount);
    row.childRevenueIsLowerBound = row.childRevenue !== null;
    rows.set(month, row);
  }
  return Array.from(rows.values()).sort((a, b) => a.statMonth.localeCompare(b.statMonth));
}
