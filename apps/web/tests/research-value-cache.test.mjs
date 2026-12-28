import { expect, test } from 'bun:test';
import { applyCompetitorValueMetricsPatches } from '../src/features/research/value-analysis';

const detail = {
  product: { asin: 'B0PRIMARY1' },
  record: { version: '4' },
  targetValueMetrics: { priceOverrideMinor: '1499', packQty: 3 },
  competitors: [{ product: { asin: 'B0DIRECT01' }, valueMetrics: { packQty: 2 } }]
};

test('主款和竞品保存使用同一套字段，跳过未保存的 ASIN', () => {
  const result = applyCompetitorValueMetricsPatches(
    detail,
    [
      { asin: 'b0primary1', priceOverrideMinor: '2099', totalSales: '28', material: '  棉  ' },
      { asin: 'B0DIRECT01', packQty: 99 }
    ],
    { result: { version: '5' }, skippedAsins: ['B0DIRECT01'] }
  );
  expect(result.record.version).toBe('5');
  expect(result.targetValueMetrics).toMatchObject({
    priceOverrideMinor: '2099',
    totalSales: '28',
    packQty: 3,
    material: '棉',
    materialSource: 'manual'
  });
  expect(result.competitors).toBe(detail.competitors);
  expect(detail.targetValueMetrics.priceOverrideMinor).toBe('1499');
});

test('主款取消覆盖售价后，独立的概览缓存也能立即回退', () => {
  const result = applyCompetitorValueMetricsPatches(
    { ...detail, competitors: [] },
    [{ asin: 'B0PRIMARY1', clearPriceOverride: true, clearPackQty: true }],
    { result: { version: '6' } }
  );
  expect(result.targetValueMetrics).toEqual({});
  expect(result.competitors).toEqual([]);
});
