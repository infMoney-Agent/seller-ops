import { expect, test } from './_test-compat.mjs';
import {
  computeValueRows,
  computeMarketValueStats,
  evaluateValuePlan
} from '../src/features/research/value-analysis.ts';
import { restoreConflictChoices } from '../src/features/research/import-choices.ts';
import { childSales, childSalesValue } from '../src/features/screening/sales.ts';

test('单变体估算只展示，不作为实测值', () => {
  const estimated = {
    monthly_sales: 2000,
    sales_scope: 'child',
    sales_quantity_kind: 'single_variant_estimate'
  };
  expect(childSales(estimated)).toBe('2,000（单变体估算）');
  expect(childSalesValue(estimated)).toBeNull();
});

const item = (asin, priceMinor, avgMonthlySales) => ({
  product: { asin, priceMinor },
  role: 'ROLE_DIRECT',
  selected: true,
  stats: { avgMonthlySales },
  valueMetrics: { packQty: 1 }
});

test('主款退出市场统计后保留对照行，均价和胜率只计算纳入的竞品', () => {
  const plan = { price: 15, qty: 1 };
  const target = item('B000000001', '1000', '300');
  const competitor = item('B000000002', '2000', '100');
  const market = computeMarketValueStats(computeValueRows([competitor], plan, target));
  expect(market.weightedPrice).toBe(12.5);
  expect(evaluateValuePlan(plan, market).winRate).toBe(50);
  target.selected = false;
  const rows = computeValueRows([competitor], plan, target);
  expect(rows[0]).toMatchObject({ isPrimary: true, unitPrice: 10, diffVsPlan: -5 });
  const without = computeMarketValueStats(rows);
  expect(without.weightedPrice).toBe(20);
  expect(evaluateValuePlan(plan, without)).toMatchObject({
    winRate: 100,
    winSalesShare: 100,
    totalCount: 1
  });
  expect(computeMarketValueStats(computeValueRows([], plan, target))).toBeNull();
});

test('同一文件重新预览只按实体和月份恢复仍冲突的选择，不能套用旧行号', () => {
  const before = [
    { entityKey: 'A|2026-01', rowNumber: 1, action: 'update', resolution: 'use_incoming' },
    { entityKey: 'A|2026-02', rowNumber: 2, action: 'noop', resolution: 'keep_existing' },
    { entityKey: 'B|2026-01', rowNumber: 3, action: 'conflict' },
    { entityKey: 'C|2026-01', rowNumber: 4, action: 'skipped', resolution: 'skip_empty_row' }
  ];
  const after = [
    { entityKey: 'A|2026-03', rowNumber: 1, action: 'conflict' },
    { entityKey: 'A|2026-01', rowNumber: 2, action: 'conflict' },
    { entityKey: 'C|2026-01', rowNumber: 3, action: 'conflict' },
    { entityKey: 'B|2026-01', rowNumber: 4, action: 'conflict' },
    { entityKey: 'A|2026-02', rowNumber: 5, action: 'conflict' }
  ];
  expect(restoreConflictChoices(after, before, { 3: 'CONFLICT_CHOICE_KEEP_EXISTING' })).toEqual({
    2: 'CONFLICT_CHOICE_USE_INCOMING',
    4: 'CONFLICT_CHOICE_KEEP_EXISTING',
    5: 'CONFLICT_CHOICE_KEEP_EXISTING'
  });
  expect(restoreConflictChoices(after)).toEqual({});
  expect(restoreConflictChoices([{ ...after[1], action: 'noop' }], before)).toEqual({});
});
