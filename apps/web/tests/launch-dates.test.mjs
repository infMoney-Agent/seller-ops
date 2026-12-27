import { expect, test } from 'bun:test';
import { dateTargets, canSkipAmazon, fillLaunchDates } from '../src/features/research/launch-dates.ts';
import { computeTaskStats, createBatchFetchTask, hasPendingAcquisition, sanitizeTaskForStorage } from '../src/features/research/batch-fetch-store.ts';

const subject = (asin, launchDate) => ({
  asin, isPrimary: false, roleLabel: 'competitor', monthlyPointCount: 12,
  product: { asin, priceMinor: '999', ratingHundredths: 470, launchDate }
});
const products = Array.from({length: 25}, (_, i) =>
  subject('B' + String(i).padStart(9, '0'), i < 2 ? '2022-08-10' : undefined));
const scope = { marketplace: 'US', userId: 1, workspaceId: 1, researchId: '2' };
const keys = products.map(p => p.asin);
const config = { preset: 'missing', fetchAmazon: true, fetchMonthly: true, missingOnly: true, launchDatesPending: true };
function mock() {
  const calls = [];
  return {
    calls,
    async lookup(asins) {
      calls.push(['lookup', asins.length]);
      return { dates: Object.fromEntries([...asins, 'B0OUTSIDE1'].map(a => [a, '2022-08-10'])) };
    },
    async preview({file, kind}) {
      expect(kind).toBe('product_profile');
      const [header, ...lines] = (await file.text()).split('\r\n');
      expect(header).toBe('asin,currency,sellersprite_available_date,source_as_of');
      calls.push(['preview', lines.length]);
      const rows = lines.map(line => {
        const [asin, currency, day] = line.split(',');
        expect(currency).toBe('USD');
        return {entityKey: asin, action: 'update', normalizedJson: JSON.stringify({
          asin, source: 'sellersprite_lookup', fields: {launch_date: day}
        })};
      });
      return {rows, status: 'ready', rowCount: rows.length, batchId: '42', previewToken: 'test'};
    },
    async commit() {
      const updated = calls.at(-1)[1];
      calls.push(['commit', updated]);
      return {status: 'committed', updated};
    }
  };
}
test('25 competitors: one lookup for 23 unique missing dates, no sibling writes', async () => {
  const api = mock();
  const missing = dateTargets([...products, products[2], subject('B0OUTSIDE1')], keys);
  const dates = await fillLaunchDates('US', missing, () => true, api);
  expect(api.calls).toEqual([['lookup', 23], ['preview', 23], ['commit', 23]]);
  expect(dates.size).toBe(23);
  expect(dates.has('B0OUTSIDE1')).toBe(false);
  expect(products.filter(p => canSkipAmazon(p, dates, true))).toHaveLength(23);
  expect(canSkipAmazon(products[2], dates, false)).toBe(false);
  expect(canSkipAmazon({...products[2], product: {priceMinor: '100'}}, dates, true)).toBe(false);
  expect(canSkipAmazon({...products[2], product: {ratingHundredths: 420}}, dates, true)).toBe(false);
});
test('skip complete lists, split at 60, no external request for non-US', async () => {
  const api = mock();
  await fillLaunchDates('US', dateTargets(products, keys.slice(0, 2)), () => true, api);
  await fillLaunchDates('DE', keys, () => true, api);
  expect(api.calls).toEqual([]);
  const ids = Array.from({length: 61}, (_, i) => 'B' + String(i).padStart(9, '0'));
  await fillLaunchDates('US', ids, () => true, api);
  expect(api.calls).toEqual([['lookup',60],['lookup',1],['preview',61],['commit',61]]);
});
test('no commit on cancellation, mismatched preview, or no usable date', async () => {
  let active = true;
  const api = mock();
  const original = api.preview;
  api.preview = async p => { active = false; return original(p); };
  await fillLaunchDates('US', keys, () => active, api);
  api.preview = async p => { const v = await original(p); v.rows[0].action = 'insert'; return v; };
  await expect(fillLaunchDates('US', keys, () => true, api)).rejects.toThrow('未提交');
  api.lookup = async () => ({dates: {B0OUTSIDE1: '2022-08-10'}});
  expect((await fillLaunchDates('US', keys, () => true, api)).size).toBe(0);
  expect(api.calls.some(([name]) => name === 'commit')).toBe(false);
});
test('date-only work remains resumable and saved dates count once', () => {
  const task = createBatchFetchTask(scope, {...config, fetchAmazon: false, fetchMonthly: false}, products);
  expect(hasPendingAcquisition(task)).toBe(true);
  task.config.launchDatesPending = false;
  task.items[0].launchDateSaved = true;
  const clean = sanitizeTaskForStorage(task).sanitized;
  expect(hasPendingAcquisition(clean)).toBe(false);
  expect(computeTaskStats(clean).persistedCount).toBe(1);
  expect(computeTaskStats(clean).skippedCount).toBe(24);
});
