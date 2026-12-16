import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import { groupCompetitorsByParent } from '../src/features/research/competitor-groups.ts';

function makeComp(overrides) {
  return {
    product: {
      asin: overrides.asin,
      parentAsin: overrides.parentAsin,
      imageUrl: overrides.imageUrl,
      currency: 'USD'
    },
    role: overrides.role ?? 'ROLE_DIRECT',
    selected: overrides.selected ?? false,
    sortOrder: 0,
    stats: {
      avgMonthlySales: overrides.avgMonthlySales,
      validSalesMonths: 6,
      trend: 'TREND_UNKNOWN',
      warnings: []
    }
  };
}

describe('groupCompetitorsByParent', () => {
  it('folds competitors with the same parentAsin and picks highest sales by default', () => {
    const list = [
      makeComp({
        asin: 'B0G72XDHVR',
        parentAsin: 'B0PARENT1',
        avgMonthlySales: '2366',
        role: 'ROLE_SIBLING'
      }),
      makeComp({
        asin: 'B0G72JP4DF',
        parentAsin: 'B0PARENT1',
        avgMonthlySales: '2466',
        role: 'ROLE_SIBLING'
      }),
      makeComp({
        asin: 'B0HJWYR3NQ',
        parentAsin: 'B0OTHER1',
        avgMonthlySales: '700',
        selected: true
      }),
      makeComp({
        asin: 'B0NO_PARENT',
        avgMonthlySales: '200',
        selected: true
      })
    ];

    const groups = groupCompetitorsByParent(list);
    assert.equal(groups.length, 3);

    assert.equal(groups[0].isFoldable, true);
    assert.equal(groups[0].parentAsin, 'B0PARENT1');
    assert.equal(groups[0].representative.product.asin, 'B0G72JP4DF');
    assert.deepEqual(
      groups[0].others.map((c) => c.product.asin),
      ['B0G72XDHVR']
    );
    assert.equal(groups[0].selectedCount, 0);
    assert.equal(groups[0].hiddenSelectedCount, 0);

    assert.equal(groups[1].isFoldable, false);
    assert.equal(groups[1].parentAsin, null);
    assert.equal(groups[1].representative.product.asin, 'B0HJWYR3NQ');

    assert.equal(groups[2].isFoldable, false);
    assert.equal(groups[2].representative.product.asin, 'B0NO_PARENT');
  });

  it('honors user-selected display child and tracks hidden selected count', () => {
    const list = [
      makeComp({
        asin: 'B0A1',
        parentAsin: 'b0p1',
        avgMonthlySales: '3000',
        selected: true
      }),
      makeComp({
        asin: 'B0A2',
        parentAsin: 'B0P1',
        avgMonthlySales: '1000',
        selected: false
      }),
      makeComp({
        asin: 'B0A3',
        parentAsin: 'B0P1',
        avgMonthlySales: '500',
        selected: true
      })
    ];

    const groups = groupCompetitorsByParent(list, { B0P1: 'b0a2' });
    assert.equal(groups.length, 1);
    assert.equal(groups[0].representative.product.asin, 'B0A2');
    assert.deepEqual(
      groups[0].others.map((c) => c.product.asin),
      ['B0A1', 'B0A3']
    );
    assert.equal(groups[0].selectedCount, 2);
    assert.equal(groups[0].hiddenSelectedCount, 2);
  });

  it('falls back to default representative if preferred ASIN was removed', () => {
    const list = [
      makeComp({ asin: 'B0A1', parentAsin: 'B0P1', avgMonthlySales: '500' }),
      makeComp({ asin: 'B0A2', parentAsin: 'B0P1', avgMonthlySales: '1200' })
    ];

    const groups = groupCompetitorsByParent(list, { B0P1: 'B0REMOVED' });
    assert.equal(groups[0].representative.product.asin, 'B0A2');
  });
});
