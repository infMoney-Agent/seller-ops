import { fetchLaunchDatesViaExtension } from '../../lib/extension-bridge';
import { commitImport, previewImportFile } from './service';
import type { BatchSubjectInput } from './batch-fetch-store';

export function dateTargets(subjects: BatchSubjectInput[], scope: string[]) {
  const allowed = new Set(scope);
  return [...new Set(subjects.filter(s => allowed.has(s.asin) && !s.product.launchDate)
    .map(s => s.asin).filter(asin => /^[A-Z0-9]{10}$/.test(asin)))];
}

export function canSkipAmazon(subject: BatchSubjectInput | undefined, saved: Set<string>, missingOnly: boolean) {
  return Boolean(missingOnly && subject && saved.has(subject.asin) &&
    Number(subject.product.priceMinor) > 0 && subject.product.ratingHundredths !== undefined);
}

const api = { lookup: fetchLaunchDatesViaExtension, preview: previewImportFile, commit: commitImport };

// Only the extension contacts SellerSprite. The separate, date-only profile
// preview must match the requested rows exactly before it may be committed.
export async function fillLaunchDates(
  marketplace: string,
  targets: string[],
  active: () => boolean,
  client = api
) {
  const saved = new Set<string>();
  const dates = new Map<string, string>();
  const asins = [...new Set(targets.filter(a => /^[A-Z0-9]{10}$/.test(a)))];
  if (marketplace !== 'US' || !asins.length) return saved;
  for (let offset = 0; offset < asins.length; offset += 60) {
    if (!active()) return saved;
    const batch = asins.slice(offset, offset + 60);
    const result = await client.lookup(batch, marketplace);
    for (const asin of batch) {
      const day = result.dates?.[asin];
      if (typeof day === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(day)) dates.set(asin, day);
    }
  }
  if (!active() || !dates.size) return saved;
  const now = new Date().toISOString();
  const csv = ['asin,currency,sellersprite_available_date,source_as_of',
    ...Array.from(dates, ([asin, day]) => [asin, 'USD', day, now].join(','))
  ].join('\r\n');
  const file = new File([csv], 'sellersprite-launch-dates.csv', { type: 'text/csv;charset=utf-8' });
  const preview = await client.preview({ marketplace, kind: 'product_profile', file });
  if (!active()) return saved;
  if (preview.status !== 'ready' || !preview.previewToken || preview.conflictCount ||
      preview.errorCount || preview.rows.length !== dates.size || preview.rowCount !== dates.size) {
    throw new Error('上架日期预览未通过，未提交');
  }
  const changes = new Set<string>();
  const seen = new Set<string>();
  for (const row of preview.rows) {
    const asin = row.entityKey;
    const data = JSON.parse(row.normalizedJson);
    if (!dates.has(asin) || seen.has(asin) || data.asin !== asin || data.source !== 'sellersprite_lookup' ||
        (row.action !== 'noop' && row.action !== 'update')) {
      throw new Error('上架日期预览与请求不一致，未提交');
    }
    seen.add(asin);
    if (row.action === 'noop') continue;
    if (Object.keys(data.fields).length !== 1 || data.fields.launch_date !== dates.get(asin)) {
      throw new Error('上架日期或字段不一致，未提交');
    }
    changes.add(asin);
  }
  if (!changes.size || !active()) return saved;
  const result = await client.commit({ marketplace, batchId: preview.batchId, previewToken: preview.previewToken });
  if (result.status !== 'committed' || result.updated !== changes.size) {
    throw new Error('上架日期提交结果待核实，请刷新详情');
  }
  return changes;
}
