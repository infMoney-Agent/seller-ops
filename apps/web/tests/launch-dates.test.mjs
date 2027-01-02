import { expect, test } from './_test-compat.mjs';
import {
  lookupProducts,
  productCsv,
  coversMissingProfile
} from '../src/features/research/seller-product.ts';
import {
  productSourceFlags,
  createBatchFetchTask,
  mergeProductMonthlyCsvs,
  parseCsvFields,
  sanitizeTaskForStorage
} from '../src/features/research/batch-fetch-store.ts';

const asin = 'B09Q8F1XYZ';
const sibling = 'B0B96BHXBM';
const profile = {
  sellersprite_available_date: '2022-08-10',
  title: 'Test, "big"\nitem',
  price: 11.99,
  rating: 4.7,
  review_count: 3960
};
const monthly =
  'asin,stat_month,currency,monthly_sales,child_sales,source_as_of\n' +
  asin +
  ',2026-10,USD,300,100,2026-11-05T00:00:00Z';
const scope = { marketplace: 'US', userId: 1, workspaceId: 1, researchId: '2' };
const subject = {
  asin,
  product: { asin },
  monthlyPointCount: 12,
  roleLabel: '竞品',
  isPrimary: false
};
const config = { preset: 'missing', fetchAmazon: true, fetchMonthly: true, missingOnly: true };

test('one batch lookup, no sibling data and no separate commit', async () => {
  let requests = 0;
  const ids = Array.from({ length: 23 }, (_, i) => 'B' + String(i).padStart(9, '0'));
  const result = await lookupProducts([...ids, ids[0]], 'US', async (targets) => {
    requests++;
    expect(targets).toEqual(ids);
    return { profiles: Object.fromEntries([...ids, sibling].map((a) => [a, profile])) };
  });
  expect(requests).toBe(1);
  expect(result.size).toBe(23);
  expect(result.has(sibling)).toBe(false);
  expect(coversMissingProfile(subject, profile)).toBe(true);
  expect(coversMissingProfile(subject, { price: 1 })).toBe(false);
});

test('one product preview contains exact profile, parent and child data', () => {
  const result = productCsv(asin, monthly, profile);
  expect(result.rows).toBe(2);
  const [header, listing, month] = result.csvText.split('\r\n').map(parseCsvFields);
  expect(listing.length).toBe(header.length);
  expect(month.length).toBe(header.length);
  expect(listing[header.indexOf('sellersprite_profile')]).toBe('1');
  expect(listing[header.indexOf('sellersprite_available_date')]).toBe('2022-08-10');
  expect(listing[header.indexOf('title')]).toBe('Test, "big" item');
  expect(month[header.indexOf('monthly_sales')]).toBe('300');
  expect(month[header.indexOf('child_sales')]).toBe('100');
  expect(month[header.indexOf('sellersprite_profile')]).toBe('');
  expect(() => productCsv(sibling, monthly, profile)).toThrow();
  expect(productCsv(asin, monthly).rows).toBe(1);
  expect(productCsv(asin, '', profile).rows).toBe(1);
});

test('one merged preview aligns legacy, profile-only, and combined headers', () => {
  const result = mergeProductMonthlyCsvs([
    monthly.replace(asin, sibling),
    productCsv(asin, '', profile).csvText,
    productCsv(asin, monthly).csvText
  ]);
  const [header, old, listing, month] = result.csvText.split('\n').map(parseCsvFields);
  expect(result.keptRows).toBe(3);
  expect(old[header.indexOf('sellersprite_profile')]).toBe('');
  expect(listing[header.indexOf('price')]).toBe('11.99');
  expect(listing[header.indexOf('child_sales')]).toBe('');
  expect(month[header.indexOf('child_sales')]).toBe('100');
});

test('missing listing triggers unified queue even with 12 months, resume keeps one file', () => {
  const task = createBatchFetchTask(scope, config, [subject]);
  expect(task.items[0].monthly.status).toBe('pending');
  const csvText = productCsv(asin, monthly, profile).csvText;
  task.items[0].monthly = { status: 'collected', csvText, dataRows: 2, updatedAt: Date.now() };
  expect(sanitizeTaskForStorage(task).sanitized.items[0].monthly.csvText).toBe(csvText);
  expect(
    createBatchFetchTask(scope, { ...config, fetchMonthly: false }, [subject]).items[0].monthly
      .status
  ).toBe('skipped');
});

test('one snapshot per ASIN preserves unmodeled listing and trend fields across merged previews', () => {
  const listing = { asin, brand: 'Test, "Store"', fba: 3.7, variations: 5, totalUnits: 990 };
  const parent = { asin, chartData: { '2026-10': { asin, totalUnits: 300, otherValue: 21 } } };
  const child = { asin, trend: [{ date: '2026-10', unit: 100, price: 17.99 }] };
  const combined = productCsv(
    asin,
    monthly,
    { ...profile, seller_region: 'CN', listing },
    { parent, child }
  );
  const merged = mergeProductMonthlyCsvs([monthly.replace(asin, sibling), combined.csvText]);
  const [header, other, details, month] = merged.csvText.split('\n').map(parseCsvFields);
  const index = header.indexOf('sellersprite_snapshot');
  expect(JSON.parse(details[index])).toEqual({ listing, parent, child });
  expect(details[header.indexOf('seller_region')]).toBe('CN');
  expect(other[index]).toBe('');
  expect(month[index]).toBe('');
  expect(() => productCsv(asin, monthly, { listing: { asin: sibling } })).toThrow();
  expect(() => productCsv(asin, monthly, profile, { parent, child: { asin: sibling } })).toThrow();
});

test('source buttons start exactly one provider for each selected ASIN', () => {
  for (const source of ['amazon', 'sellersprite']) {
    const task = createBatchFetchTask(scope, { ...config, ...productSourceFlags(source) }, [
      subject
    ]);
    expect(task.items[0].monthly.status).toBe(source === 'sellersprite' ? 'pending' : 'skipped');
    expect(task.items[0].amazon.status).toBe(source === 'amazon' ? 'pending' : 'skipped');
  }
});
