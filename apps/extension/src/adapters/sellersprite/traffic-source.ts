import { normalizeASIN } from '../../protocol/validators.js';

const pageSize = 20;
const count = (value: unknown): value is number =>
  typeof value === 'number' && Number.isInteger(value) && value >= 0 && value <= 2147483647;

type Item = {
  asin?: string;
  marketId?: number;
  keywords?: number;
  badgeLabels?: string[];
  badgeDetails?: Record<string, unknown>;
  counter?: Record<string, unknown>;
};

// Only retain counts and the identity of the requested variant. The response
// includes siblings, and a keyword may appear in more than one channel.
function trafficCounts(asin: string, item: Item) {
  const { keywords, counter, badgeDetails } = item;
  if (!count(keywords) || !counter || typeof counter !== 'object' || Array.isArray(counter)) return;
  const breakdown = Object.fromEntries(Object.entries(counter).filter(
    ([key, value]) => /^[A-Z][A-Z_0-9]{0,63}$/.test(key) && count(value) && value <= keywords
  ));
  if (keywords > 0 && !Object.keys(breakdown).length) return;
  // SellerSprite uses sparse counters. An absent group in a complete
  // classification means zero, while a missing member means unknown.
  const absent = (name: string) => Array.isArray(item.badgeLabels) &&
    (keywords === 0 || item.badgeLabels.length > 0) &&
    !item.badgeLabels.includes(name) && !badgeDetails?.[name];
  function group(name: 'AD' | 'OFFICIAL') {
    if (!badgeDetails || typeof badgeDetails !== 'object' || Array.isArray(badgeDetails)) return;
    if (absent(name)) {
      if (name === 'AD' && Object.hasOwn(counter!, 'ADS')) return;
      if (name === 'OFFICIAL' && Object.hasOwn(counter!, 'AMAZON_CHOICE')) return;
      return 0;
    }
    const members = badgeDetails[name];
    if (!Array.isArray(members) || !members.length) return;
    let total = 0;
    for (const key of new Set(members)) {
      if (typeof key !== 'string' || !count(breakdown[key])) return;
      total += breakdown[key];
    }
    return count(total) ? total : undefined;
  }
  const organic = breakdown.NATURAL_SEARCHING ??
    (absent('SEARCH') && !Object.hasOwn(counter, 'NATURAL_SEARCHING') ? 0 : undefined);
  return {
    asin, marketId: 1, keywords, counter: breakdown,
    organicKeywords: organic, adKeywords: group('AD'), recommendedKeywords: group('OFFICIAL')
  };
}

export async function fetchTrafficSource(asin: string, parse: (res: Response, text: string, label: string) => unknown) {
  const signal = AbortSignal.timeout(8_000);
  const seen = new Set<string>();
  for (let page = 1; page <= 5; page++) {
    const query = new URLSearchParams({
      keywordOrAsin: asin, market: 'COM', pageNo: String(page), pageSize: String(pageSize),
      order: '1', desc: 'true', month: ''
    });
    const response = await fetch('https://www.sellersprite.com/v3/api/relation/ta/source?' + query, {
      method: 'GET', credentials: 'include', headers: { Accept: 'application/json' }, signal
    });
    const json = parse(response, await response.text(), '流量来源') as {
      code?: string; success?: boolean;
      data?: { unauthorized?: boolean; total?: number; pager?: { total?: number; items?: Item[] } }
    } | null;
    const pager = json?.data?.pager;
    if (json?.code !== 'OK' || json.success === false || json.data?.unauthorized || !Array.isArray(pager?.items)) return;
    const previous = seen.size;
    const matches = pager.items.filter(item => {
      if (item?.marketId !== 1 || typeof item.asin !== 'string') return false;
      const id = normalizeASIN(item.asin);
      if (id) seen.add(id);
      return id === asin;
    });
    if (matches.length) return matches.length === 1 ? trafficCounts(asin, matches[0]) : undefined;
    if (seen.size === previous || !(Number(pager.total ?? json.data?.total) > page * pageSize)) return;
  }
}
