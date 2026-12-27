import type {
  ExtensionErrorPayload,
  FetchAmazonProductResult
} from '../../protocol/messages.js';
import { normalizeASIN, normalizeMarketplace } from '../../protocol/validators.js';
import { detectAmazonBlockReason, sanitizeAmazonHtml } from './html-sanitizer.js';
import {
  extractSellerHintFromProductHtml,
  injectSellerMetaIntoHtml,
  parseSellerRegionFromProfileHtml
} from './seller-region.js';

const AMAZON_US_BASE = 'https://www.amazon.com';
const AMAZON_SIGNIN_URL = 'https://www.amazon.com/ap/signin';
const SELLER_REGION_CACHE_TTL_MS = 30 * 60 * 1000;
const SELLER_REGION_CACHE_MAX = 500;

const sellerRegionCache = new Map<
  string,
  { sellerRegion: string | null; expiresAt: number }
>();

export class AdapterError extends Error {
  readonly payload: ExtensionErrorPayload;

  constructor(payload: ExtensionErrorPayload) {
    super(payload.message);
    this.name = 'AdapterError';
    this.payload = payload;
  }
}

async function fetchHtmlViaCredentials(
  targetUrl: string,
  timeoutMs = 25_000
): Promise<{ html: string; finalUrl: string; status: number }> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);
  try {
    const res = await fetch(targetUrl, {
      method: 'GET',
      credentials: 'include',
      redirect: 'follow',
      signal: controller.signal,
      headers: {
        Accept: 'text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8'
      }
    });
    const html = await res.text();
    return {
      html,
      finalUrl: res.url || targetUrl,
      status: res.status
    };
  } catch (err) {
    const isAbort = err instanceof Error && err.name === 'AbortError';
    throw new AdapterError({
      code: isAbort ? 'TIMEOUT' : 'NETWORK_ERROR',
      message: isAbort ? '请求亚马逊页面超时，请检查网络后重试' : '无法连接到亚马逊，请检查网络或代理设置',
      provider: 'amazon'
    });
  } finally {
    clearTimeout(timer);
  }
}

async function captureHtmlViaBackgroundTab(
  targetUrl: string,
  waitMs = 1500
): Promise<{ html: string; finalUrl: string }> {
  const tab = await chrome.tabs.create({ url: targetUrl, active: false });
  const tabId = tab.id;
  if (!tabId) {
    throw new AdapterError({
      code: 'INTERNAL_ERROR',
      message: '无法创建后台采集标签页',
      provider: 'amazon'
    });
  }

  try {
    await waitForTabComplete(tabId, 30_000);
    if (waitMs > 0) {
      await new Promise((r) => setTimeout(r, waitMs));
    }
    const results = await chrome.scripting.executeScript({
      target: { tabId },
      func: () => ({
        html: document.documentElement?.outerHTML || '',
        finalUrl: window.location.href
      })
    });
    const payload = results?.[0]?.result as { html: string; finalUrl: string } | undefined;
    if (!payload?.html) {
      throw new AdapterError({
        code: 'PARSE_FAILED',
        message: '后台标签页未能读取到亚马逊页面内容',
        provider: 'amazon'
      });
    }
    return payload;
  } finally {
    try {
      await chrome.tabs.remove(tabId);
    } catch {
      // Tab might have already been closed.
    }
  }
}

export function waitForTabComplete(tabId: number, timeoutMs: number): Promise<void> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => {
      chrome.tabs.onUpdated.removeListener(listener);
      reject(
        new AdapterError({
          code: 'TIMEOUT',
          message: '后台标签页加载超时，请重试',
          provider: 'amazon'
        })
      );
    }, timeoutMs);

    const listener = (updatedId: number, info: chrome.tabs.TabChangeInfo) => {
      if (updatedId === tabId && info.status === 'complete') {
        clearTimeout(timer);
        chrome.tabs.onUpdated.removeListener(listener);
        resolve();
      }
    };
    chrome.tabs.onUpdated.addListener(listener);
    // A fast tab can finish before the listener is registered. Register first,
    // then inspect its current state so neither completion path can be missed.
    void chrome.tabs.get(tabId).then((tab) => {
      if (tab.status === 'complete') listener(tabId, { status: 'complete' });
    }, (err: unknown) => {
      clearTimeout(timer);
      chrome.tabs.onUpdated.removeListener(listener);
      reject(err);
    });
  });
}

function throwIfBlocked(rawHtml: string, finalUrl: string, fallbackActionUrl: string): void {
  const block = detectAmazonBlockReason(rawHtml, finalUrl);
  if (block === 'CAPTCHA_REQUIRED') {
    throw new AdapterError({
      code: 'CAPTCHA_REQUIRED',
      message: '亚马逊要求完成人机验证，请点击前往页面完成验证后重试',
      actionUrl: fallbackActionUrl,
      provider: 'amazon'
    });
  }
  if (block === 'LOGIN_REQUIRED') {
    throw new AdapterError({
      code: 'LOGIN_REQUIRED',
      message: '当前浏览器尚未登录亚马逊或登录已过期，请登录后重试',
      actionUrl: AMAZON_SIGNIN_URL,
      provider: 'amazon'
    });
  }
  if (block === 'NOT_FOUND') {
    throw new AdapterError({
      code: 'NOT_FOUND',
      message: '未找到对应的亚马逊商品页面，请核对 ASIN',
      provider: 'amazon'
    });
  }
}

function hasProductMarker(html: string): boolean {
  const lower = html.toLowerCase();
  return lower.includes('id="producttitle"') || lower.includes("id='producttitle'");
}

async function resolveSellerRegionBySellerId(sellerId: string): Promise<string | null> {
  const now = Date.now();
  const cached = sellerRegionCache.get(sellerId);
  if (cached && cached.expiresAt > now) {
    return cached.sellerRegion;
  }
  try {
    const res = await fetchHtmlViaCredentials(
      `${AMAZON_US_BASE}/sp?seller=${encodeURIComponent(sellerId)}`,
      8_000
    );
    if (res.status !== 200 || detectAmazonBlockReason(res.html, res.finalUrl)) {
      return null;
    }
    const region = parseSellerRegionFromProfileHtml(res.html);
    if (sellerRegionCache.size >= SELLER_REGION_CACHE_MAX) {
      const oldestKey = sellerRegionCache.keys().next().value;
      if (oldestKey) sellerRegionCache.delete(oldestKey);
    }
    sellerRegionCache.set(sellerId, {
      sellerRegion: region,
      expiresAt: now + SELLER_REGION_CACHE_TTL_MS
    });
    return region;
  } catch {
    // Best-effort enrichment: never fail the primary product fetch.
    return null;
  }
}

export async function fetchAmazonProduct(
  rawAsin: string,
  rawMarketplace: string
): Promise<FetchAmazonProductResult> {
  const market = normalizeMarketplace(rawMarketplace);
  if (!market) {
    throw new AdapterError({
      code: 'UNSUPPORTED_MARKETPLACE',
      message: '首期仅支持 US 站点',
      provider: 'amazon'
    });
  }
  const asin = normalizeASIN(rawAsin);
  if (!asin) {
    throw new AdapterError({
      code: 'INVALID_ARGUMENT',
      message: '无效的 ASIN 格式（需为 10 位字母数字）',
      provider: 'amazon'
    });
  }

  const targetUrl = `${AMAZON_US_BASE}/dp/${asin}`;
  let strategy: 'fetch' | 'tab' = 'fetch';
  let rawHtml = '';
  let finalUrl = targetUrl;

  try {
    const fetched = await fetchHtmlViaCredentials(targetUrl);
    rawHtml = fetched.html;
    finalUrl = fetched.finalUrl;
    if (fetched.status === 404) {
      throw new AdapterError({
        code: 'NOT_FOUND',
        message: '未找到对应的亚马逊商品页面',
        provider: 'amazon'
      });
    }
    throwIfBlocked(rawHtml, finalUrl, targetUrl);
    if (!hasProductMarker(rawHtml)) {
      strategy = 'tab';
      const tabResult = await captureHtmlViaBackgroundTab(targetUrl);
      rawHtml = tabResult.html;
      finalUrl = tabResult.finalUrl;
      throwIfBlocked(rawHtml, finalUrl, targetUrl);
    }
  } catch (err) {
    if (err instanceof AdapterError && (err.payload.code === 'LOGIN_REQUIRED' || err.payload.code === 'CAPTCHA_REQUIRED' || err.payload.code === 'NOT_FOUND')) {
      throw err;
    }
    strategy = 'tab';
    const tabResult = await captureHtmlViaBackgroundTab(targetUrl);
    rawHtml = tabResult.html;
    finalUrl = tabResult.finalUrl;
    throwIfBlocked(rawHtml, finalUrl, targetUrl);
  }

  let sanitized = sanitizeAmazonHtml(rawHtml);
  const sellerHint = extractSellerHintFromProductHtml(rawHtml);
  let sellerRegion: string | null = null;
  if (sellerHint.isAmazonDirect) {
    sellerRegion = market;
  } else if (sellerHint.sellerId) {
    sellerRegion = await resolveSellerRegionBySellerId(sellerHint.sellerId);
  }
  if (sellerRegion || sellerHint.sellerName) {
    sanitized = injectSellerMetaIntoHtml(sanitized, {
      sellerRegion,
      sellerName: sellerHint.sellerName
    });
  }
  const byteLength = new TextEncoder().encode(sanitized).byteLength;

  return {
    asin,
    marketplace: market,
    pageHtml: sanitized,
    pageUrl: finalUrl,
    clientSource: 'amazon_extension',
    strategy,
    byteLength,
    capturedAt: new Date().toISOString()
  };
}

export async function checkAmazonLoginStatus(): Promise<{
  loggedIn: boolean;
  checkedAt: string;
  loginUrl: string;
}> {
  const checkedAt = new Date().toISOString();
  try {
    const res = await fetch(`${AMAZON_US_BASE}/gp/css/homepage.html`, {
      method: 'GET',
      credentials: 'include',
      redirect: 'follow'
    });
    const finalUrl = (res.url || '').toLowerCase();
    const html = (await res.text()).toLowerCase();
    const loggedIn =
      res.ok &&
      !finalUrl.includes('/ap/signin') &&
      !html.includes('id="ap_email"') &&
      !html.includes('name="signin"');
    return { loggedIn, checkedAt, loginUrl: AMAZON_SIGNIN_URL };
  } catch {
    return { loggedIn: false, checkedAt, loginUrl: AMAZON_SIGNIN_URL };
  }
}
