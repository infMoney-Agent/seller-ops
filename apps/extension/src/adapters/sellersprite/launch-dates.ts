import { AdapterError } from '../amazon/client.js';
import { normalizeASIN, normalizeMarketplace } from '../../protocol/validators.js';
import { parseSellerSpriteResponse } from './client.js';

const endpoint = 'https://www.sellersprite.com/v3/api/competing-lookup';
const calendar = new Intl.DateTimeFormat('sv-SE', {
  timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit'
});

// A literal calendar date is already complete. Only epoch values and zoned
// instants need conversion to the calendar used by the Chinese SellerSprite UI.
export function availableDate(value: unknown, now = Date.now()): string | undefined {
  if (typeof value !== 'number' && typeof value !== 'string') return;
  const raw = String(value).trim();
  let day: string;
  if (/^(?:\d{10}|\d{13})$/.test(raw)) {
    day = calendar.format(Number(raw) * (raw.length === 10 ? 1000 : 1));
  } else {
    const m = /^(\d{4})[-/](\d{1,2})[-/](\d{1,2})(?:[T ]([01]\d|2[0-3]):[0-5]\d(?::[0-5]\d(?:\.\d+)?)?(Z|[+-]\d\d:\d\d)?)?$/.exec(raw);
    if (!m) return;
    const check = new Date(Date.UTC(+m[1], +m[2] - 1, +m[3]));
    if (check.getUTCFullYear() !== +m[1] || check.getUTCMonth() !== +m[2] - 1 || check.getUTCDate() !== +m[3]) return;
    day = check.toISOString().slice(0, 10);
    if (m[5]) {
      const time = Date.parse(raw);
      if (!Number.isFinite(time)) return;
      day = calendar.format(time);
    }
  }
  if (day >= '1995-01-01' && day <= calendar.format(now)) return day;
}

export async function fetchLaunchDates(asins: string[], marketplace: string) {
  if (!normalizeMarketplace(marketplace) || !Array.isArray(asins) || !asins.length ||
      asins.length > 60 || asins.some(a => typeof a !== 'string' || !normalizeASIN(a))) {
    throw new AdapterError({ code: 'INVALID_ARGUMENT', provider: 'sellersprite', message: '仅支持美国站 1 至 60 个 ASIN' });
  }
  const wanted = new Set(asins.map(a => normalizeASIN(a)!));
  const dates = new Map<string, string>();
  const conflicts = new Set<string>();
  const seen = new Set<string>();
  const signal = AbortSignal.timeout(28_000);
  for (let page = 1; page <= 5; page++) {
    const res = await fetch(endpoint, {
      method: 'POST', credentials: 'include', signal,
      headers: { Accept: 'application/json', 'Content-Type': 'application/json;charset=UTF-8' },
      body: JSON.stringify({
        market: 'US', asins: [...wanted], page, size: 60, symbolFlag: false,
        filterSub: false, monthName: 'bsr_sales_nearly', selectType: 2, weightUnit: 'g',
        order: { field: 'amz_unit', desc: true }, lowPrice: 'N', salesGrowthType: '30d'
      })
    });
    const json = parseSellerSpriteResponse(res, await res.text(), '查竞品') as {
      code?: string; success?: boolean; data?: { items?: Record<string, unknown>[]; total?: number }
    } | null;
    const items = json?.data?.items;
    if (json?.success === false || json?.code !== 'OK' || !Array.isArray(items)) {
      throw new AdapterError({ code: 'PARSE_FAILED', provider: 'sellersprite', message: '查竞品未返回有效商品列表，请检查登录和查询额度' });
    }
    const previous = seen.size;
    for (const item of items) {
      if (typeof item?.asin !== 'string') continue;
      const asin = normalizeASIN(item.asin);
      if (!asin) continue;
      seen.add(asin);
      if (!wanted.has(asin) || conflicts.has(asin)) continue;
      if (item.marketId != null && Number(item.marketId) !== 1) continue;
      if (item.market != null && item.market !== 'US') continue;
      const day = availableDate(item.availableDate);
      if (!day) continue;
      if (dates.has(asin) && dates.get(asin) !== day) {
        conflicts.add(asin);
        dates.delete(asin);
      } else dates.set(asin, day);
    }
    // Expanded variants can fill a page. Never query a variant individually.
    if ([...wanted].every(a => seen.has(a)) || seen.size === previous ||
        !items.length || !(Number(json.data?.total) > page * 60)) break;
    if (page < 5) await new Promise(resolve => setTimeout(resolve, 1500));
  }
  return { dates: Object.fromEntries(dates) };
}
