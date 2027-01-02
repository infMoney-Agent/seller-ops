import { expect, test } from './_test-compat.mjs';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { productCsv } from '../src/features/research/seller-product.ts';
import {
  mergeProductMonthlyCsvs,
  parseCsvFields
} from '../src/features/research/batch-fetch-store.ts';
import ImportRowDetail, {
  isEmptyToZeroOnlyRow
} from '../src/features/research/components/ImportRowDetail.tsx';

test('one traffic snapshot stays with its ASIN after merging product previews', () => {
  const csvs = ['B0899DQ8H2', 'B08FSVQ24P'].map((asin, index) => {
    const monthly =
      'asin,stat_month,currency,monthly_sales,child_sales,source_as_of\n' +
      asin +
      ',2026-10,USD,300,100,2026-11-05T00:00:00Z';
    const trafficSource = { asin, marketId: 1, keywords: index ? 379 : 572 };
    return productCsv(asin, monthly, undefined, {
      parent: { asin },
      child: { asin, trafficSource }
    }).csvText;
  });
  const [header, ...rows] = mergeProductMonthlyCsvs(csvs).csvText.split('\n').map(parseCsvFields);
  const snapshots = rows.map((row) => row[header.indexOf('sellersprite_snapshot')]).filter(Boolean);
  expect(snapshots.map((s) => JSON.parse(s).child.trafficSource)).toEqual([
    { asin: 'B0899DQ8H2', marketId: 1, keywords: 572 },
    { asin: 'B08FSVQ24P', marketId: 1, keywords: 379 }
  ]);
});

test('preview shows a newly collected zero instead of hiding it as an empty metric', () => {
  const normalizedJson = JSON.stringify({ fields: { ad_keywords: 0 }, existing: {} });
  expect(isEmptyToZeroOnlyRow('update', [], normalizedJson)).toBe(false);
  const html = renderToStaticMarkup(
    createElement(ImportRowDetail, { action: 'update', issues: [], normalizedJson })
  );
  expect(html).toContain('广告流量词');
  expect(html).toContain('>0<');
});
