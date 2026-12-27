const REGION_ALIASES: Record<string, string> = {
  cn: 'CN',
  chn: 'CN',
  china: 'CN',
  'china mainland': 'CN',
  'mainland china': 'CN',
  "people's republic of china": 'CN',
  '中国': 'CN',
  '中国大陆': 'CN',
  '中国内地': 'CN',
  hk: 'HK',
  hkg: 'HK',
  'hong kong': 'HK',
  hongkong: 'HK',
  'hong kong sar': 'HK',
  '中国香港': 'HK',
  '香港': 'HK',
  tw: 'TW',
  twn: 'TW',
  taiwan: 'TW',
  '中国台湾': 'TW',
  '台湾': 'TW',
  mo: 'MO',
  macao: 'MO',
  macau: 'MO',
  '中国澳门': 'MO',
  '澳门': 'MO',
  us: 'US',
  usa: 'US',
  'u.s.': 'US',
  'u.s.a.': 'US',
  'united states': 'US',
  'united states of america': 'US',
  '美国': 'US',
  gb: 'GB',
  uk: 'GB',
  gbr: 'GB',
  'united kingdom': 'GB',
  'great britain': 'GB',
  england: 'GB',
  '英国': 'GB',
  de: 'DE',
  deu: 'DE',
  germany: 'DE',
  deutschland: 'DE',
  '德国': 'DE',
  jp: 'JP',
  jpn: 'JP',
  japan: 'JP',
  '日本': 'JP',
  ca: 'CA',
  can: 'CA',
  canada: 'CA',
  '加拿大': 'CA',
  au: 'AU',
  aus: 'AU',
  australia: 'AU',
  '澳大利亚': 'AU',
  fr: 'FR',
  fra: 'FR',
  france: 'FR',
  '法国': 'FR',
  it: 'IT',
  ita: 'IT',
  italy: 'IT',
  '意大利': 'IT',
  es: 'ES',
  esp: 'ES',
  spain: 'ES',
  '西班牙': 'ES',
  kr: 'KR',
  kor: 'KR',
  'south korea': 'KR',
  korea: 'KR',
  'republic of korea': 'KR',
  '韩国': 'KR',
  sg: 'SG',
  sgp: 'SG',
  singapore: 'SG',
  '新加坡': 'SG',
  vn: 'VN',
  vnm: 'VN',
  vietnam: 'VN',
  'viet nam': 'VN',
  '越南': 'VN',
  in: 'IN',
  ind: 'IN',
  india: 'IN',
  '印度': 'IN',
  mx: 'MX',
  mex: 'MX',
  mexico: 'MX',
  '墨西哥': 'MX',
  nl: 'NL',
  netherlands: 'NL',
  '荷兰': 'NL',
  pl: 'PL',
  poland: 'PL',
  '波兰': 'PL',
  il: 'IL',
  israel: 'IL',
  '以色列': 'IL',
  ae: 'AE',
  uae: 'AE',
  'united arab emirates': 'AE',
  '阿联酋': 'AE',
  tr: 'TR',
  turkey: 'TR',
  'türkiye': 'TR',
  '土耳其': 'TR',
  my: 'MY',
  malaysia: 'MY',
  '马来西亚': 'MY',
  th: 'TH',
  thailand: 'TH',
  '泰国': 'TH',
  ph: 'PH',
  philippines: 'PH',
  '菲律宾': 'PH',
  id: 'ID',
  indonesia: 'ID',
  '印度尼西亚': 'ID',
  '印尼': 'ID',
  nz: 'NZ',
  'new zealand': 'NZ',
  '新西兰': 'NZ',
  se: 'SE',
  sweden: 'SE',
  '瑞典': 'SE',
  ch: 'CH',
  switzerland: 'CH',
  '瑞士': 'CH',
  ie: 'IE',
  ireland: 'IE',
  '爱尔兰': 'IE',
  be: 'BE',
  belgium: 'BE',
  '比利时': 'BE',
  at: 'AT',
  austria: 'AT',
  '奥地利': 'AT'
};

export interface ExtractedSellerHint {
  sellerId?: string;
  sellerName?: string;
  isAmazonDirect?: boolean;
}

export function normalizeSellerRegionCode(raw: string | null | undefined): string | null {
  const cleaned = String(raw || '').replace(/[\u200e\u200f]/g, '').trim();
  if (!cleaned) return null;
  const key = cleaned.replace(/\s+/g, ' ').toLowerCase();
  if (REGION_ALIASES[key]) return REGION_ALIASES[key];
  if (/^[a-z]{2}$/i.test(cleaned)) return cleaned.toUpperCase();
  return null;
}

function stripTagsAndDecode(raw: string): string {
  return raw
    .replace(/<[^>]+>/g, ' ')
    .replace(/&amp;/gi, '&')
    .replace(/&lt;/gi, '<')
    .replace(/&gt;/gi, '>')
    .replace(/&quot;/gi, '"')
    .replace(/&#39;/gi, "'")
    .replace(/&nbsp;/gi, ' ')
    .replace(/[\u200e\u200f]/g, '')
    .replace(/\s+/g, ' ')
    .trim();
}

function escapeAttr(val: string): string {
  return val
    .replace(/&/g, '&amp;')
    .replace(/"/g, '&quot;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;');
}

/**
 * Extracts BuyBox seller ID & name from raw Amazon `/dp/{ASIN}` HTML.
 */
export function extractSellerHintFromProductHtml(rawHtml: string): ExtractedSellerHint {
  if (!rawHtml) return {};

  // 1. Primary BuyBox seller link (#sellerProfileTriggerId)
  const triggerAnchorRe =
    /<a\b[^>]*\bid=["']sellerProfileTriggerId["'][^>]*>([\s\S]*?)<\/a>/i;
  const triggerMatch = rawHtml.match(triggerAnchorRe);
  if (triggerMatch) {
    const tag = triggerMatch[0];
    const hrefMatch = tag.match(/\bhref=["']([^"']+)["']/i);
    const decodedHref = (hrefMatch?.[1] || '').replace(/&amp;/gi, '&');
    const sellerIdMatch = decodedHref.match(/[?&]seller=([A-Z0-9]{8,20})\b/i);
    const sellerName = stripTagsAndDecode(triggerMatch[1]);
    return {
      sellerId: sellerIdMatch?.[1]?.toUpperCase(),
      sellerName: sellerName || undefined,
      isAmazonDirect: /^amazon\.com$/i.test(sellerName)
    };
  }

  // 2. Fallback: merchantInfo / tabular-buybox section
  const buyboxMatch = rawHtml.match(
    /<div\b[^>]*\bid=["'](?:tabular-buybox|merchantInfoFeature_feature_div|merchant-info)["'][^>]*>[\s\S]{0,6000}/i
  );
  const scope = buyboxMatch ? buyboxMatch[0] : rawHtml;

  const sellerLinkRe =
    /<a\b[^>]*\bhref=["'][^"']*(?:[?&]|&amp;)seller=([A-Z0-9]{8,20})[^"']*["'][^>]*>([\s\S]*?)<\/a>/i;
  const linkMatch = scope.match(sellerLinkRe);
  if (linkMatch) {
    const sellerId = linkMatch[1].toUpperCase();
    const sellerName = stripTagsAndDecode(linkMatch[2]);
    return {
      sellerId,
      sellerName: sellerName || undefined,
      isAmazonDirect: /^amazon\.com$/i.test(sellerName)
    };
  }

  // 3. Direct Amazon retail (no third-party seller link)
  const scopeText = stripTagsAndDecode(scope).toLowerCase();
  if (
    scopeText.includes('sold by amazon.com') ||
    scopeText.includes('ships from and sold by amazon.com')
  ) {
    return {
      sellerName: 'Amazon.com',
      isAmazonDirect: true
    };
  }

  return {};
}

/**
 * Parses seller country/region code from Amazon seller profile page `/sp?seller=...`.
 */
export function parseSellerRegionFromProfileHtml(profileHtml: string): string | null {
  if (!profileHtml) return null;

  // Prefer the structured Business Address block inside #page-section-detail-seller-info
  const sectionIdx = profileHtml.search(/id=["']page-section-detail-seller-info["']/i);
  const scope =
    sectionIdx >= 0 ? profileHtml.slice(sectionIdx, sectionIdx + 8000) : profileHtml;

  const addrIdx = scope.search(/Business\s+Address\s*:/i);
  if (addrIdx >= 0) {
    const addrSlice = scope.slice(addrIdx, addrIdx + 2500);
    // Amazon renders each address line as <div class="a-row a-spacing-none indent-left"><span>LINE</span></div>
    const lineMatches = Array.from(
      addrSlice.matchAll(
        /<div\b[^>]*class=["'][^"']*indent-left[^"']*["'][^>]*>([\s\S]*?)<\/div>/gi
      )
    );
    const lines = lineMatches
      .map((m) => stripTagsAndDecode(m[1]))
      .filter((line) => line.length > 0);
    // Check from the last line upwards (country code is normally the final line)
    for (let i = lines.length - 1; i >= 0; i--) {
      const code = normalizeSellerRegionCode(lines[i]);
      if (code) return code;
    }
    // Fallback: inspect plain <span> nodes right after Business Address:
    const spanLines = Array.from(addrSlice.matchAll(/<span\b[^>]*>([\s\S]*?)<\/span>/gi))
      .map((m) => stripTagsAndDecode(m[1]))
      .filter((line) => line.length > 0 && !/^business\s+address:?$/i.test(line));
    for (let i = Math.min(spanLines.length - 1, 10); i >= 0; i--) {
      const code = normalizeSellerRegionCode(spanLines[i]);
      if (code) return code;
    }
  }

  return null;
}

/**
 * Injects lightweight `<meta name="sellerops-seller-*">` tags into sanitized Amazon HTML
 * so the backend parser can read seller region/name without changing RPC schemas.
 */
export function injectSellerMetaIntoHtml(
  sanitizedHtml: string,
  meta: { sellerRegion?: string | null; sellerName?: string | null }
): string {
  const tags: string[] = [];
  const region = normalizeSellerRegionCode(meta.sellerRegion);
  if (region) {
    tags.push(`<meta name="sellerops-seller-region" content="${escapeAttr(region)}">`);
  }
  const name = String(meta.sellerName || '').trim();
  if (name) {
    tags.push(`<meta name="sellerops-seller-name" content="${escapeAttr(name.slice(0, 160))}">`);
  }
  if (!tags.length) return sanitizedHtml;

  const snippet = tags.join('');
  if (/<head\b[^>]*>/i.test(sanitizedHtml)) {
    return sanitizedHtml.replace(/<head\b[^>]*>/i, (m) => `${m}${snippet}`);
  }
  return `${snippet}${sanitizedHtml}`;
}
