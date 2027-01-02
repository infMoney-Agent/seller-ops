import assert from 'node:assert/strict';
import { test } from 'node:test';
import {
  analysisKey,
  rememberAnalysis,
  compareForAnalysis
} from '../src/features/research/current-analysis.ts';
const now = Date.UTC(2027, 0, 1);
const item = (asin, price, days = 1, currency = 'USD') => ({
  asin,
  priceMinor: String(price),
  currency,
  priceAsOf: new Date(now - days * 86400000).toISOString()
});
test('切换分析保留勾选，当前商品也参与均价，按分取整后算价差', () => {
  const detail = {
    product: item('A', 2000),
    targetSelected: true,
    competitors: [
      { product: item('B', 1000), selected: true },
      { product: item('C', 1001, 90), selected: true },
      { product: item('D', 3000), selected: false },
      { product: item('E', 0), selected: true },
      { product: item('F', 6000, 91), selected: true },
      { product: item('G', 5500, 1, 'EUR'), selected: true }
    ]
  };
  const original = structuredClone(detail);
  assert.deepEqual(compareForAnalysis(detail, 'A', now), {
    effectivePriceCount: 3,
    competitorAvgPriceMinor: '1334',
    priceGapBp: 4993,
    warnings: []
  });
  assert.deepEqual(compareForAnalysis(detail, 'B', now), {
    effectivePriceCount: 3,
    competitorAvgPriceMinor: '1334',
    priceGapBp: -2504,
    warnings: []
  });
  assert.equal(compareForAnalysis(detail, 'D', now).effectivePriceCount, 3);
  assert.deepEqual(compareForAnalysis(detail, 'F', now).warnings, ['missing_target_price']);
  assert.deepEqual(detail, original);
  assert.deepEqual(compareForAnalysis({ ...detail, competitors: [] }, 'A', now), {
    effectivePriceCount: 1,
    competitorAvgPriceMinor: '2000',
    priceGapBp: 0,
    warnings: []
  });
  detail.competitors[0].selected = false;
  assert.equal(compareForAnalysis(detail, 'B', now).competitorAvgPriceMinor, '1501');
  detail.competitors[0].selected = true;
  detail.targetSelected = false;
  assert.equal(compareForAnalysis(detail, 'A', now).priceGapBp, 9980);
  assert.equal(compareForAnalysis(detail, 'B', now).competitorAvgPriceMinor, '1001');
  assert.deepEqual(compareForAnalysis({ ...detail, competitors: [] }, 'A', now), {
    effectivePriceCount: 0,
    warnings: ['missing_competitor_price']
  });
});
test('按工作区、用户、站点和市场记忆，浏览器禁用存储时回退', () => {
  const store = new Map();
  const key = analysisKey(1, 2, 'US', '10');
  assert.equal(rememberAnalysis(key), '');
  globalThis.window = {
    localStorage: {
      setItem: (k, v) => store.set(k, v),
      getItem: (k) => store.get(k),
      removeItem: (k) => store.delete(k)
    }
  };
  try {
    rememberAnalysis(key, 'B');
    assert.equal(rememberAnalysis(key), 'B');
    for (const k of [
      analysisKey(2, 2, 'US', '10'),
      analysisKey(1, 3, 'US', '10'),
      analysisKey(1, 2, 'CA', '10'),
      analysisKey(1, 2, 'US', '11')
    ])
      assert.equal(rememberAnalysis(k), '');
    rememberAnalysis(key, '');
    assert.equal(rememberAnalysis(key), '');
    globalThis.window = {
      get localStorage() {
        throw Error('denied');
      }
    };
    assert.equal(rememberAnalysis(key, 'B'), '');
  } finally {
    delete globalThis.window;
  }
});
