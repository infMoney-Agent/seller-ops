import assert from 'node:assert/strict';
import { describe, test } from 'node:test';
import {
  countDefaultCleanupCandidates,
  evaluateCleanupCandidates,
  getCompetitorCleanupMetrics
} from '../src/features/research/competitor-cleanup-rules.ts';

const NOW_MS = Date.parse('2026-12-21T00:00:00Z');

function makeCompetitor(overrides) {
  return {
    product: {
      asin: overrides.asin,
      currency: 'USD',
      priceMinor: overrides.priceMinor,
      launchDate: overrides.launchDate ?? '2024-01-15'
    },
    role: 'ROLE_DIRECT',
    selected: true,
    sortOrder: 0,
    stats: {
      avgMonthlySales: overrides.avgMonthlySales,
      avgMonthlySalesLowerBound: overrides.avgMonthlySalesLowerBound ?? false,
      validSalesMonths: 12,
      trend: 'TREND_STABLE',
      warnings: []
    },
    points: overrides.points ?? []
  };
}

describe('competitor cleanup comprehensive rules', () => {
  const highPriceLowSales = makeCompetitor({
    asin: 'B0BRKC5QLN',
    avgMonthlySales: '283',
    avgMonthlySalesLowerBound: true,
    points: [
      {
        month: '2026-10',
        sales: '283',
        avgPriceMinor: '3281',
        revenueMinor: '929500',
        salesLowerBound: true,
        revenueLowerBound: true,
        avgPriceDerived: false,
        incomplete: false,
        source: 'manual'
      }
    ]
  });

  const lowPriceLowSales = makeCompetitor({
    asin: 'B0LOW00001',
    avgMonthlySales: '180',
    points: [
      {
        month: '2026-10',
        sales: '180',
        avgPriceMinor: '999',
        revenueMinor: '179800',
        avgPriceDerived: false,
        incomplete: false,
        source: 'manual'
      }
    ]
  });

  const lowPriceMidSales = makeCompetitor({
    asin: 'B0CHEAP002',
    avgMonthlySales: '420',
    points: [
      {
        month: '2026-10',
        sales: '420',
        avgPriceMinor: '600',
        revenueMinor: '252000',
        avgPriceDerived: false,
        incomplete: false,
        source: 'manual'
      }
    ]
  });

  const newLowScale = makeCompetitor({
    asin: 'B0NEW00003',
    avgMonthlySales: '120',
    launchDate: '2026-10-01',
    priceMinor: '1200'
  });

  const noRevenueData = makeCompetitor({
    asin: 'B0NORV0004',
    avgMonthlySales: '150'
  });

  test('combined mode protects high-price low-sales competitor with revenue >= threshold', () => {
    const result = evaluateCleanupCandidates(
      [highPriceLowSales, lowPriceLowSales, lowPriceMidSales, newLowScale, noRevenueData],
      new Set(),
      {
        mode: 'combined',
        salesThreshold: 300,
        revenueThreshold: 5000,
        skipNoData: true,
        skipNew: true,
        nowMs: NOW_MS
      }
    );

    assert.deepEqual(
      result.matched.map((c) => c.product.asin),
      ['B0LOW00001']
    );
    assert.equal(result.skippedHighRevenue, 1);
    assert.equal(result.skippedNew, 1);
    assert.equal(result.skippedNoData, 1);

    const avedaMetrics = getCompetitorCleanupMetrics(highPriceLowSales);
    assert.equal(avedaMetrics.avgSales, 283);
    assert.equal(avedaMetrics.avgPriceUsd, 32.81);
    assert.equal(avedaMetrics.avgRevenueUsd, 9295);
    assert.equal(avedaMetrics.salesLowerBound, true);
    assert.equal(avedaMetrics.revenueLowerBound, true);
  });

  test('revenue_only mode matches low-revenue products even when unit sales >= 300', () => {
    const result = evaluateCleanupCandidates(
      [highPriceLowSales, lowPriceLowSales, lowPriceMidSales],
      new Set(),
      {
        mode: 'revenue_only',
        salesThreshold: 300,
        revenueThreshold: 3000,
        skipNoData: true,
        skipNew: true,
        nowMs: NOW_MS
      }
    );

    assert.deepEqual(
      result.matched.map((c) => c.product.asin),
      ['B0LOW00001', 'B0CHEAP002']
    );
    assert.equal(result.skippedHighRevenue, 0);
  });

  test('sales_only mode matches all low-sales products regardless of revenue', () => {
    const result = evaluateCleanupCandidates(
      [highPriceLowSales, lowPriceLowSales, lowPriceMidSales],
      new Set(),
      {
        mode: 'sales_only',
        salesThreshold: 300,
        revenueThreshold: 5000,
        skipNoData: true,
        skipNew: true,
        nowMs: NOW_MS
      }
    );

    assert.deepEqual(
      result.matched.map((c) => c.product.asin),
      ['B0BRKC5QLN', 'B0LOW00001']
    );
  });

  test('default candidate counter uses combined rule and protects group members', () => {
    const count = countDefaultCleanupCandidates(
      [highPriceLowSales, lowPriceLowSales, lowPriceMidSales],
      new Set(['B0LOW00001'])
    );
    assert.equal(count, 0);

    const countWithoutGroup = countDefaultCleanupCandidates(
      [highPriceLowSales, lowPriceLowSales, lowPriceMidSales],
      new Set()
    );
    assert.equal(countWithoutGroup, 1);
  });
});
