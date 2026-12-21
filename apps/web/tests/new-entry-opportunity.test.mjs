import assert from 'node:assert/strict';
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import ts from 'typescript';

function makeCompetitor({
  asin,
  parentAsin,
  title = asin,
  role = 'ROLE_DIRECT',
  selected = true,
  sortOrder = 0,
  launchDate,
  priceMinor = '2799',
  reviewCount = '68',
  points = []
}) {
  return {
    product: {
      asin,
      parentAsin,
      title,
      currency: 'USD',
      priceMinor,
      launchDate,
      reviewCount
    },
    role,
    selected,
    sortOrder,
    stats: {
      validSalesMonths: points.length,
      trend: 'TREND_UPTREND',
      warnings: []
    },
    points: points.map((entry) => {
      if (Array.isArray(entry)) {
        const [month, sales] = entry;
        return {
          month,
          sales: sales === null || sales === undefined ? undefined : String(sales),
          avgPriceDerived: false,
          incomplete: false,
          source: 'test'
        };
      }
      return {
        avgPriceDerived: false,
        incomplete: false,
        source: 'test',
        ...entry
      };
    })
  };
}

const directory = await mkdtemp(join(tmpdir(), 'new-entry-opportunity-test-'));
try {
  const source = await readFile(
    new URL('../src/features/research/new-entry-opportunity.ts', import.meta.url),
    'utf8'
  );
  const modulePath = join(directory, 'new-entry-opportunity.mjs');
  await writeFile(
    modulePath,
    ts.transpileModule(source, {
      compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 }
    }).outputText
  );
  const { computeNewEntryOpportunity, filterNewEntryItems } = await import(
    pathToFileURL(modulePath).href
  );

  const competitors = [
    // Nora: 3 months old (2026-09 -> 2026-11), consecutive reached, low review (< 100), first reached month 2
    makeCompetitor({
      asin: 'B0EXMPL002',
      parentAsin: 'P_NORA',
      title: 'Nora',
      launchDate: '2026-09-05',
      priceMinor: '2799',
      reviewCount: '68',
      points: [
        ['2026-09', 180],
        ['2026-10', 420],
        ['2026-11', 612]
      ]
    }),
    // Same parent as Nora with lower sales -> should be deduped out
    makeCompetitor({
      asin: 'B0EXMPL002B',
      parentAsin: 'P_NORA',
      title: 'Nora Variant',
      launchDate: '2026-09-05',
      priceMinor: '2799',
      reviewCount: '68',
      points: [
        ['2026-09', 50],
        ['2026-10', 80],
        ['2026-11', 90]
      ]
    }),
    // Tavo: 4 months old (2026-08 -> 2026-11), consecutive reached, low review, first reached month 3
    makeCompetitor({
      asin: 'B0EXMPL003',
      title: 'Tavo',
      launchDate: '2026-08-10',
      priceMinor: '2699',
      reviewCount: '92',
      points: [
        ['2026-08', 120],
        ['2026-09', 240],
        ['2026-10', 380],
        ['2026-11', 518]
      ]
    }),
    // Current-only reached (2 months old, reached only in 2026-11)
    makeCompetitor({
      asin: 'B0EXMPL004',
      title: 'Luna',
      launchDate: '2026-10-01',
      priceMinor: '2999',
      reviewCount: '120',
      points: [
        ['2026-10', 210],
        ['2026-11', 430]
      ]
    }),
    // Not reached (1 month old)
    makeCompetitor({
      asin: 'B0EXMPL005',
      title: 'Kiro',
      launchDate: '2026-11-01',
      priceMinor: '2499',
      reviewCount: '15',
      points: [['2026-11', 100]]
    }),
    // Older than 6 months -> excluded from new products
    makeCompetitor({
      asin: 'B0OLD00001',
      title: 'Veteran',
      launchDate: '2025-10-01',
      points: [['2026-11', 1200]]
    }),
    // Non-direct role -> excluded
    makeCompetitor({
      asin: 'B0BENCH001',
      title: 'Benchmark',
      role: 'ROLE_BENCHMARK',
      launchDate: '2026-10-01',
      points: [['2026-11', 900]]
    }),
    // Unselected direct -> excluded
    makeCompetitor({
      asin: 'B0UNSEL001',
      title: 'Unselected',
      selected: false,
      launchDate: '2026-10-01',
      points: [['2026-11', 900]]
    }),
    // Missing launch date with recent sales -> tracked in missingLaunchDateCount & suspectedNewItems (NOT formal items)
    makeCompetitor({
      asin: 'B0NOLCH001',
      title: 'NoLaunch',
      launchDate: undefined,
      points: [['2026-11', 500]]
    }),
    // Missing launch date with price-only recent 2 months -> suspected new item (hasAnySales = false)
    makeCompetitor({
      asin: 'B0NOLCH002',
      title: 'PriceOnlyNew',
      launchDate: undefined,
      priceMinor: '999',
      points: [
        { month: '2026-10', avgPriceMinor: '999' },
        { month: '2026-11', avgPriceMinor: '783' }
      ]
    }),
    // Missing launch date but has old history (> 6 months ago) -> missingLaunchDateCount only, NOT suspectedNewItems
    makeCompetitor({
      asin: 'B0NOLCHOLD',
      title: 'OldNoLaunch',
      launchDate: undefined,
      points: [
        { month: '2025-12', avgPriceMinor: '1299' },
        { month: '2026-11', avgPriceMinor: '1299' }
      ]
    })
  ];

  const gap = computeNewEntryOpportunity({
    competitors: [
      makeCompetitor({
        asin: 'B0MONTHGAP',
        points: [
          { month: '2026-10', sales: '120' },
          { month: '2026-12', sales: '900', salesLowerBound: true }
        ]
      })
    ],
    endMonth: '2026-11',
    maxAgeMonths: 6,
    salesTarget: 300
  });
  assert.equal(gap.suspectedNewItems[0]?.latestSales, null);
  assert.equal(gap.suspectedNewItems[0]?.latestSalesLowerBound, false);
  assert.equal(gap.suspectedNewItems[0]?.recordedMonthsCount, 1);

  const res = computeNewEntryOpportunity({
    competitors,
    endMonth: '2026-11',
    maxAgeMonths: 6,
    salesTarget: 300
  });

  assert.equal(res.referenceMonth, '2026-11');
  assert.equal(res.referenceMonthLabel, '11 月');
  assert.equal(res.totalDirectSelected, 9);
  assert.equal(res.dedupedParentCount, 8);
  assert.equal(res.missingLaunchDateCount, 3);
  assert.deepEqual(res.missingLaunchDateAsins, ['B0NOLCH001', 'B0NOLCH002', 'B0NOLCHOLD']);
  assert.equal(res.totalNewProducts, 4);
  assert.equal(res.suspectedNewItems.length, 2);
  assert.equal(res.suspectedNewItems[0]?.asin, 'B0NOLCH001');
  assert.equal(res.suspectedNewItems[0]?.inferredAgeMonths, 1);
  assert.equal(res.suspectedNewItems[0]?.hasAnySales, true);
  assert.equal(res.suspectedNewItems[1]?.asin, 'B0NOLCH002');
  assert.equal(res.suspectedNewItems[1]?.earliestMonth, '2026-10');
  assert.equal(res.suspectedNewItems[1]?.inferredAgeMonths, 2);
  assert.equal(res.suspectedNewItems[1]?.recordedMonthsCount, 2);
  assert.equal(res.suspectedNewItems[1]?.hasAnySales, false);
  assert.equal(res.suspectedNewItems[1]?.latestSales, null);
  assert.equal(res.currentReachedCount, 3);
  assert.equal(res.consecutiveReachedCount, 2);
  assert.equal(res.lowReviewReachedCount, 2);

  assert.equal(res.recommended?.asin, 'B0EXMPL002');
  assert.equal(res.recommended?.mergedVariantCount, 2);
  assert.equal(res.recommended?.ageMonths, 3);
  assert.equal(res.recommended?.firstReachedMonthIndex, 2);
  assert.equal(res.recommended?.sparkline.length, 3);
  assert.equal(res.recommended?.avgMonthlySales, Math.round((180 + 420 + 612) / 3));
  assert.equal(res.avgLatestSales, Math.round((612 + 518 + 430 + 100) / 4));

  const tavo = res.items.find((i) => i.asin === 'B0EXMPL003');
  assert.equal(tavo?.ageMonths, 4);
  assert.equal(tavo?.firstReachedMonthIndex, 3);
  assert.equal(tavo?.sparkline.length, 4);
  assert.equal(tavo?.status, 'consecutive');

  const luna = res.items.find((i) => i.asin === 'B0EXMPL004');
  assert.equal(luna?.status, 'current_only');
  assert.equal(luna?.isLowReviewReached, false);

  assert.equal(filterNewEntryItems(res.items, 'current_reached').length, 3);
  assert.equal(filterNewEntryItems(res.items, 'consecutive').length, 2);
  assert.equal(filterNewEntryItems(res.items, 'low_review').length, 2);
  assert.equal(filterNewEntryItems(res.items, 'not_reached').length, 1);

  process.stdout.write('new-entry-opportunity.test.mjs passed\n');
} finally {
  await rm(directory, { recursive: true, force: true });
}
