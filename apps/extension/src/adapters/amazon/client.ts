import { readAmazonReviewPage } from './reviews.js';
import type {
  ExtensionErrorPayload,
  FetchAmazonProductResult,
  FetchAmazonReviewsResult
} from '../../protocol/messages.js';
import { normalizeASIN, normalizeMarketplace } from '../../protocol/validators.js';
import { detectAmazonBlockReason, sanitizeAmazonHtml } from './html-sanitizer.js';

const AMAZON_US_BASE = 'https://www.amazon.com';
const AMAZON_SIGNIN_URL = 'https://www.amazon.com/ap/signin';

export class AdapterError extends Error {
  readonly payload: ExtensionErrorPayload;

  constructor(payload: ExtensionErrorPayload) {
    super(payload.message);
    this.name = 'AdapterError';
    this.payload = payload;
  }
}

async function fetchHtmlViaCredentials(
  targetUrl: string
): Promise<{ html: string; finalUrl: string; status: number }> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 25_000);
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

function hasReviewMarker(html: string): boolean {
  const lower = html.toLowerCase();
  return (
    lower.includes('data-hook="review"') ||
    lower.includes("data-hook='review'") ||
    lower.includes('id="cm_cr-review_list"')
  );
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

  const sanitized = sanitizeAmazonHtml(rawHtml);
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

export async function fetchAmazonReviews(
  rawAsin: string,
  rawMarketplace: string,
  rawPage: number
): Promise<FetchAmazonReviewsResult> {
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
      message: '无效的 ASIN 格式',
      provider: 'amazon'
    });
  }
  const page = Math.max(1, Math.min(5, Math.floor(Number(rawPage) || 1)));
  const targetUrl = `${AMAZON_US_BASE}/product-reviews/${asin}?pageNumber=${page}&sortBy=recent`;

  const existing = await chrome.tabs.query({url:'https://www.amazon.com/product-reviews/*'});
  let tab = existing.find(t => {
    if(!t.url)return false;const u=new URL(t.url);
    return u.pathname.match(/\/product-reviews\/([A-Z0-9]{10})(?:\/|$)/i)?.[1]?.toUpperCase()===asin && (Number(u.searchParams.get('pageNumber'))||1)===page;
  });
  const created=!tab?.id;
  if(created)tab=await chrome.tabs.create({url:targetUrl,active:false});
  const tabId=tab?.id;if(!tabId)throw new AdapterError({code:'INTERNAL_ERROR',provider:'amazon',message:'无法打开评论页。'});
  try {
    await waitForTabComplete(tabId,30_000);
    for(let attempt=0;attempt<30;attempt++){
      const results=await chrome.scripting.executeScript({target:{tabId},func:readAmazonReviewPage});
      const data=results[0]?.result;
      if(data?.isLoginPage)throw new AdapterError({code:'LOGIN_REQUIRED',provider:'amazon',message:'请先在浏览器登录亚马逊后重试。',actionUrl:targetUrl});
      if(data?.isCaptcha)throw new AdapterError({code:'CAPTCHA_REQUIRED',provider:'amazon',message:'亚马逊要求完成页面验证，请完成后重试。',actionUrl:targetUrl});
      if(data?.reviews.length){
        if(data.asin!==asin)throw new AdapterError({code:'PARSE_FAILED',provider:'amazon',message:'评论页商品与请求不一致，请重新打开正确商品。'});
        const sanitized=sanitizeAmazonHtml(data.pageHtml);
        return {asin,marketplace:market,page,pageHtml:sanitized,pageUrl:data.pageUrl,clientSource:'amazon_extension',strategy:'tab',byteLength:new TextEncoder().encode(sanitized).byteLength,capturedAt:new Date().toISOString()};
      }
      await new Promise(resolve=>setTimeout(resolve,300));
    }
    throw new AdapterError({code:'PARSE_FAILED',provider:'amazon',message:'当前亚马逊页面未读到评论，可能尚未加载或访问受限。',actionUrl:targetUrl});
  } finally {if(created)await chrome.tabs.remove(tabId).catch(()=>{});}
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
