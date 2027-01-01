import type {
  SellerSpriteProfile,
  SellerSpriteCsvResult
} from '../../../../../packages/extension-protocol';
import { fetchSellerSpriteProfilesViaExtension } from '../../lib/extension-bridge';
import { parseCsvFields, type BatchSubjectInput } from './batch-fetch-store';

const fields = [
  'sellersprite_available_date',
  'title',
  'parent_asin',
  'image_url',
  'seller_name',
  'seller_region',
  'fulfillment',
  'price',
  'rating',
  'review_count'
] as const;

export async function lookupProducts(
  targets: string[],
  marketplace: string,
  lookup = fetchSellerSpriteProfilesViaExtension
) {
  const asins = [...new Set(targets)];
  const profiles = new Map<string, SellerSpriteProfile>();
  if (!asins.length || marketplace !== 'US') return profiles;
  if (asins.length > 60) throw new Error('每次最多查询 60 个商品');
  const result = await lookup(asins, marketplace);
  for (const asin of asins) {
    const profile = result.profiles?.[asin];
    const day = result.dates?.[asin];
    if (profile) profiles.set(asin, profile);
    else if (day) profiles.set(asin, { sellersprite_available_date: day });
  }
  return profiles;
}

export function coversMissingProfile(subject?: BatchSubjectInput, profile?: SellerSpriteProfile) {
  if (!subject || !profile) return false;
  const p = subject.product;
  return Boolean(
    (p.launchDate || profile.sellersprite_available_date) &&
    (Number(p.priceMinor) > 0 || Number(profile.price) > 0) &&
    (p.ratingHundredths !== undefined || Number(profile.rating) > 0)
  );
}

function cell(value: unknown) {
  const text = String(value ?? '')
    .replace(/[\r\n]+/g, ' ')
    .trim();
  if (!text || text === '__NULL__') return '';
  const safe = /^[=+@-]/.test(text) ? "'" + text : text;
  return '"' + safe.replaceAll('"', '""') + '"';
}

// Generate one import file and one preview token. The profile is a separate
// row so its changes can be compared independently of any particular month.
export function productCsv(
  asin: string,
  monthly: string,
  profile?: SellerSpriteProfile,
  monthlyData?: SellerSpriteCsvResult['productData']
) {
  const [header, ...months] = monthly
    .replace(/^\uFEFF/, '')
    .split(/\r?\n/)
    .filter((s) => s.trim());
  const base = parseCsvFields(header || 'asin,stat_month,currency,source_as_of');
  const key = base.indexOf('asin');
  if (
    key < 0 ||
    !base.includes('stat_month') ||
    months.some((line) => parseCsvFields(line)[key] !== asin)
  ) {
    throw new Error('月度数据与当前 ASIN 不匹配');
  }
  const snapshot = { listing: profile?.listing, ...monthlyData };
  const sources = Object.values(snapshot).filter(Boolean);
  if (sources.some((source) => source?.asin !== asin))
    throw new Error('卖家精灵原始资料与当前 ASIN 不匹配');
  const columns = [
    ...base,
    'sellersprite_profile',
    ...fields,
    'price_as_of',
    'sellersprite_snapshot'
  ];
  const lines = [columns.join(',')];
  const values = fields.map((field) => cell(profile?.[field]));
  if (values.some(Boolean) || sources.length) {
    const asOf = new Date().toISOString();
    const row = base.map((name) => {
      if (name === 'asin') return asin;
      if (name === 'currency') return 'USD';
      if (name === 'source_as_of') return asOf;
      return '';
    });
    lines.push(
      [
        ...row,
        '1',
        ...values,
        profile?.price ? asOf : '',
        sources.length ? cell(JSON.stringify(snapshot)) : ''
      ].join(',')
    );
  }
  const suffix = ','.repeat(columns.length - base.length);
  for (const line of months) lines.push(line + suffix);
  return { csvText: lines.join('\r\n'), rows: lines.length - 1, months: months.length };
}
