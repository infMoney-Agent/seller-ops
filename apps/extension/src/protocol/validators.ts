const ASIN_RE = /^[A-Z0-9]{10}$/;

export function normalizeASIN(raw: string): string | null {
  const cleaned = String(raw || '').trim().toUpperCase();
  return ASIN_RE.test(cleaned) ? cleaned : null;
}

export function normalizeMarketplace(raw: string): 'US' | null {
  const cleaned = String(raw || 'US').trim().toUpperCase();
  if (cleaned === 'US' || cleaned === 'ATVPDKIKX0DER') {
    return 'US';
  }
  return null;
}

export function normalizeOrigin(rawUrl: string): string | null {
  try {
    const u = new URL(String(rawUrl || '').trim());
    if (u.protocol !== 'http:' && u.protocol !== 'https:') {
      return null;
    }
    return u.origin;
  } catch {
    return null;
  }
}

export function isOriginAllowed(origin: string, allowedOrigins: string[]): boolean {
  const normalized = normalizeOrigin(origin);
  if (!normalized) return false;
  return allowedOrigins.some((candidate) => normalizeOrigin(candidate) === normalized);
}

export function isSafeExternalLoginUrl(rawUrl: string): boolean {
  try {
    const u = new URL(rawUrl);
    if (u.protocol !== 'https:') return false;
    const host = u.hostname.toLowerCase();
    return (
      host === 'amazon.com' ||
      host.endsWith('.amazon.com') ||
      host === 'sellersprite.com' ||
      host.endsWith('.sellersprite.com')
    );
  } catch {
    return false;
  }
}

// Keep archived Amazon review pushes out of the live import queue.
export function isEnabledPushType(type: unknown): boolean {
  return ['amazon_product', 'sellersprite_reviews', 'sellersprite_csv', 'sellersprite_bundle'].includes(String(type));
}
