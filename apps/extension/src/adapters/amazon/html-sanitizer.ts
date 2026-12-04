export const MAX_SAFE_HTML_BYTES = 1_800_000; // Leave headroom under backend's 2 MiB limit

export type PageBlockReason = 'LOGIN_REQUIRED' | 'CAPTCHA_REQUIRED' | 'NOT_FOUND' | null;

export function detectAmazonBlockReason(rawHtml: string, finalUrl?: string): PageBlockReason {
  const lower = rawHtml.toLowerCase();
  const urlLower = (finalUrl || '').toLowerCase();

  if (
    lower.includes('validatecaptcha') ||
    lower.includes('robot check') ||
    lower.includes('enter the characters you see below') ||
    urlLower.includes('/errors/validatecaptcha')
  ) {
    return 'CAPTCHA_REQUIRED';
  }

  const hasSignInForm =
    urlLower.includes('/ap/signin') ||
    lower.includes('id="ap_email"') ||
    lower.includes("id='ap_email'") ||
    lower.includes('name="signin"') ||
    lower.includes("name='signin'");

  const hasProductTitle =
    lower.includes('id="producttitle"') || lower.includes("id='producttitle'");

  if (hasSignInForm && !hasProductTitle) {
    return 'LOGIN_REQUIRED';
  }

  if (
    lower.includes("sorry! we couldn't find that page") ||
    lower.includes('dogs of amazon')
  ) {
    return 'NOT_FOUND';
  }

  return null;
}

/**
 * Strips non-content heavy tags (<script>, <style>, <svg>, <noscript>, <iframe>, comments,
 * and inline base64 blobs) while preserving all semantic DOM nodes required by backend
 * `amazonscraper.ParseProductHTML` and `ParseReviewPageHTML`.
 */
export function sanitizeAmazonHtml(rawHtml: string): string {
  if (!rawHtml) return '';

  let cleaned = rawHtml
    .replace(/<!--[\s\S]*?-->/g, '')
    .replace(/<script\b[^>]*>[\s\S]*?<\/script>/gi, '')
    .replace(/<style\b[^>]*>[\s\S]*?<\/style>/gi, '')
    .replace(/<noscript\b[^>]*>[\s\S]*?<\/noscript>/gi, '')
    .replace(/<svg\b[^>]*>[\s\S]*?<\/svg>/gi, '')
    .replace(/<iframe\b[^>]*>[\s\S]*?<\/iframe>/gi, '')
    .replace(/data:image\/[^"'\s>]+/gi, '')
    .replace(/\s{2,}/g, ' ')
    .trim();

  const encoder = new TextEncoder();
  if (encoder.encode(cleaned).byteLength <= MAX_SAFE_HTML_BYTES) {
    return cleaned;
  }

  // Fallback: keep <head> canonical/title + core <body> content trimmed within budget
  const headMatch = cleaned.match(/<head\b[^>]*>[\s\S]*?<\/head>/i);
  const canonicalMatch = headMatch?.[0].match(/<link[^>]+rel=["']canonical["'][^>]*>/i);
  const bodyMatch = cleaned.match(/<body\b[^>]*>([\s\S]*?)<\/body>/i);
  const bodyInner = bodyMatch ? bodyMatch[1] : cleaned;

  const minimalHead = canonicalMatch ? `<head>${canonicalMatch[0]}</head>` : '<head></head>';
  const prefix = `<!doctype html><html>${minimalHead}<body>`;
  const suffix = '</body></html>';
  const budget = MAX_SAFE_HTML_BYTES - encoder.encode(prefix + suffix).byteLength;

  // Trim safely by character length approximation then refine
  let sliceLen = Math.min(bodyInner.length, budget);
  let slice = bodyInner.slice(0, sliceLen);
  while (encoder.encode(slice).byteLength > budget && sliceLen > 1000) {
    sliceLen = Math.floor(sliceLen * 0.9);
    slice = bodyInner.slice(0, sliceLen);
  }
  cleaned = prefix + slice + suffix;
  return cleaned;
}

export function extractAsinFromAmazonUrl(rawUrl: string): string | null {
  try {
    const u = new URL(rawUrl);
    if (!u.hostname.toLowerCase().includes('amazon.')) return null;
    const patterns = [
      /\/dp\/([A-Z0-9]{10})(?:[/?#]|$)/i,
      /\/gp\/product\/([A-Z0-9]{10})(?:[/?#]|$)/i,
      /\/product-reviews\/([A-Z0-9]{10})(?:[/?#]|$)/i
    ];
    for (const re of patterns) {
      const m = u.pathname.match(re);
      if (m?.[1]) return m[1].toUpperCase();
    }
    return null;
  } catch {
    return null;
  }
}
