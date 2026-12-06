import type { FetchSellerSpriteReviewsResult } from '../../protocol/messages.js';
import { normalizeASIN, normalizeMarketplace } from '../../protocol/validators.js';
import { AdapterError } from '../amazon/client.js';

const SELLERSPRITE_BASE = 'https://www.sellersprite.com';
const SELLERSPRITE_LOGIN_URL = 'https://www.sellersprite.com/w/user/login';
const RAW_REVIEWS_PATH = '/v3/api/review-analysis/comment';

export interface SellerSpriteReviewItem {
  id: string;
  asin: string;
  title: string;
  body: string;
  rating: number | null;
  author: string;
  reviewDate: string;
  verified: boolean;
  helpfulVotes: number | null;
  reviewUrl?: string;
  variant?: string;
}

function escapeHtml(raw: string): string {
  return String(raw || '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;');
}

function isAuthFailure(status: number, text: string, finalUrl: string): boolean {
  if (status === 401 || status === 403) return true;
  const u = (finalUrl || '').toLowerCase();
  const lower = text.toLowerCase();
  return (
    u.includes('/user/login') ||
    lower.includes('"code":"unauthenticated"') ||
    lower.includes('"code":401') ||
    lower.includes('请先登录')
  );
}

function parseRating(val: unknown): number | null {
  if (typeof val === 'number' && Number.isFinite(val) && val >= 1 && val <= 5) {
    return Math.round(val);
  }
  if (typeof val === 'string') {
    const m = val.match(/([1-5](?:\.\d+)?)/);
    if (m) {
      const n = Number(m[1]);
      if (Number.isFinite(n) && n >= 1 && n <= 5) return Math.round(n);
    }
  }
  return null;
}

function parseNonNegInt(val: unknown): number | null {
  if (typeof val === 'number' && Number.isFinite(val) && val >= 0) {
    return Math.floor(val);
  }
  if (typeof val === 'string') {
    if (/^one\b/i.test(val.trim())) return 1;
    const m = val.replace(/,/g, '').match(/(\d+)/);
    if (m) {
      const n = Number(m[1]);
      if (Number.isFinite(n) && n >= 0) return n;
    }
  }
  return null;
}

function parseBoolean(val: unknown): boolean {
  if (typeof val === 'boolean') return val;
  if (typeof val === 'number') return val === 1;
  if (typeof val === 'string') {
    return /^(true|1|yes|vp|verified|已验证|是)$/i.test(val.trim());
  }
  return false;
}

async function postRawReviewJson(
  path: string,
  payload: Record<string, unknown>,
  diag: string[],
  request: typeof fetch = fetch
): Promise<unknown> {
  const url = `${SELLERSPRITE_BASE}${path}`;
  if (path !== RAW_REVIEWS_PATH) throw new Error('仅允许读取原始评论列表。');
  const res = await request(url, {
    method: 'POST',
    credentials: 'include',
    redirect: 'follow',
    headers: {
      Accept: 'application/json, text/plain, */*',
      'Content-Type': 'application/json;charset=UTF-8'
    },
    body: JSON.stringify(payload),
    signal: AbortSignal.timeout(20_000)
  });
  const text = await res.text();
  diag.push(`POST ${path} page=${payload.pageNum} => HTTP ${res.status}`);
  if (isAuthFailure(res.status, text, res.url)) {
    throw new AdapterError({
      code: 'LOGIN_REQUIRED',
      message: '当前浏览器尚未登录卖家精灵或登录已过期，请登录后重试',
      actionUrl: SELLERSPRITE_LOGIN_URL,
      provider: 'sellersprite'
    });
  }
  if (res.status === 429) throw new AdapterError({code:'RATE_LIMITED',provider:'sellersprite',message:'卖家精灵请求过于频繁，已停止，请稍后重试。'});
  if (!res.ok) {
    throw new AdapterError({
      code: 'NETWORK_ERROR',
      message: `卖家精灵接口 ${path} 返回 HTTP ${res.status}`,
      provider: 'sellersprite'
    });
  }
  let json: {code?: string | number; data?: unknown};
  try { json = JSON.parse(text); } catch { throw new AdapterError({code:'PARSE_FAILED',provider:'sellersprite',message:'卖家精灵没有返回有效的评论 JSON。'}); }
  if (['ERR_GLOBAL_SESSION_EXPIRED','ERR_USER_NOT_LOGIN','ERR_REQUIRE_GUEST_ACCESS'].includes(String(json.code))) throw new AdapterError({code:'LOGIN_REQUIRED',provider:'sellersprite',message:'请先登录卖家精灵后重试。',actionUrl:SELLERSPRITE_LOGIN_URL});
  if (json.code !== 'OK' && json.code !== 0) throw new AdapterError({code:'PARSE_FAILED',provider:'sellersprite',message:`卖家精灵原始评论读取失败（${String(json.code || '未知状态')}），未调用 AI 分析。`});
  return json;
}

function reviewText(value: unknown): string {
  // These are inert strings, never inserted as executable HTML. Preserve line breaks.
  return String(value ?? '').replace(/<br\s*\/?\s*>/gi,'\n').replace(/<\/(?:p|div)>/gi,'\n')
    .replace(/<[^>]*>/g,'').replace(/&#(x[0-9a-f]+|\d+);/gi,(_all,n:string)=>{
      const code = n[0].toLowerCase()==='x'?parseInt(n.slice(1),16):Number(n);
      return code>0 && code<=0x10ffff ? String.fromCodePoint(code) : '';
    }).replace(/&(?:amp|lt|gt|quot|apos|nbsp);/g,s=>({'&amp;':'&','&lt;':'<','&gt;':'>','&quot;':'"','&apos;':"'",'&nbsp;':' '})[s] || s).trim();
}

/**
 * Recursively collects unique `review_id` values from a `/v3/api/review-voc/task-detail` response.
 */
export function collectReviewIdsFromTaskDetail(payload: unknown): string[] {
  const ids = new Set<string>();
  const walk = (node: unknown) => {
    if (!node || typeof node !== 'object') return;
    if (Array.isArray(node)) {
      for (const el of node) walk(el);
      return;
    }
    const obj = node as Record<string, unknown>;
    for (const key of ['review_id', 'reviewId']) {
      const val = obj[key];
      if (typeof val === 'string' && val.trim()) {
        ids.add(val.trim());
      }
    }
    for (const val of Object.values(obj)) {
      if (val && typeof val === 'object') walk(val);
    }
  };
  walk(payload);
  return Array.from(ids);
}

/**
 * Extracts normalized review items from `/v3/api/review-voc/reviews` (or task-detail embedded reviews).
 */
export function extractSellerSpriteReviewsFromJson(
  asin: string,
  payload: unknown
): { reviews: SellerSpriteReviewItem[]; hasNextPage: boolean } {
  const rawItems: Array<Record<string, unknown>> = [];
  let hasNextPage = false;

  const inspect = (node: unknown) => {
    if (!node || typeof node !== 'object') return;
    if (Array.isArray(node)) {
      for (const el of node) {
        if (el && typeof el === 'object' && !Array.isArray(el)) {
          rawItems.push(el as Record<string, unknown>);
        }
      }
      return;
    }
    const obj = node as Record<string, unknown>;
    if (typeof obj.hasNext === 'boolean') hasNextPage = obj.hasNext;
    if (typeof obj.hasNextPage === 'boolean') hasNextPage = obj.hasNextPage;
    for (const key of ['reviews', 'items', 'list', 'rows', 'records', 'data']) {
      if (key in obj) inspect(obj[key]);
    }
  };
  inspect(payload);

  const seen = new Set<string>();
  const reviews: SellerSpriteReviewItem[] = [];

  for (let i = 0; i < rawItems.length; i += 1) {
    const item = rawItems[i];
    const body = reviewText(
      item.raw_review ??
        item.review_text ??
        item.text ??
        item.content ??
        item.body ??
        item.reviewContent ??
        ''
    );
    if (!body) continue;

    const rawId = String(item.review_id ?? item.reviewId ?? item.id ?? '').trim();
    const id = rawId.replace(/^[A-Z]{2}[_:-]?(?=R[A-Z0-9]+$)/,'');
    if (!/^R[A-Z0-9]+$/.test(id)) continue;
    if (seen.has(id)) continue;
    seen.add(id);

    const title = reviewText(item.title ?? item.reviewTitle ?? item.review_title ?? '');
    const rating = parseRating(item.rating ?? item.star ?? item.score);
    const author = String(
      item.author ?? item.reviewer ?? item.authorName ?? item.userName ?? ''
    ).trim();
    const rawDate = String(
      item.parsedDate ?? item.date ?? item.reviewDate ?? item.review_date ?? ''
    ).trim();
    const reviewDate = /^\d{13}$/.test(rawDate) ? new Date(Number(rawDate)).toISOString().slice(0,10) : rawDate;
    const verified = parseBoolean(
      item.verified ?? item.vp ?? item.isVp ?? item.verifiedPurchase ?? item.verified_purchase
    );
    const helpfulVotes = parseNonNegInt(
      item.likes ?? item.helpful ?? item.helpfulVotes ?? item.helpful_votes ?? item.voteCount
    );
    const reviewUrl = String(item.reviewUrl ?? item.review_url ?? item.url ?? '').trim() || undefined;

    reviews.push({
      id,
      asin: String(item.asin ?? item.childAsin ?? asin).trim().toUpperCase() || asin,
      title,
      body,
      rating,
      author,
      reviewDate,
      verified,
      helpfulVotes,
      reviewUrl,
      variant: Array.isArray(item.skus) ? item.skus.map(String).join(' | ') : String(item.variant ?? '')
    });
  }

  return { reviews, hasNextPage };
}

/**
 * Extracts review rows from a rendered SellerSprite review page DOM table (for Popup manual push).
 */
export function mapDomTableToSellerSpriteReviews(
  asin: string,
  headers: string[],
  rows: string[][]
): SellerSpriteReviewItem[] {
  const findCol = (patterns: RegExp[]) =>
    headers.findIndex((h) => patterns.some((re) => re.test(h)));

  const bodyIdx = findCol([/评论内容|正文|内容|review\s*body|content/i]);
  const titleIdx = findCol([/评论标题|标题|title/i]);
  const ratingIdx = findCol([/星级|评分|rating|star/i]);
  const dateIdx = findCol([/评论时间|日期|时间|date/i]);
  const authorIdx = findCol([/评论者|作者|用户|author|reviewer/i]);
  const vpIdx = findCol([/vp|verified|验证/i]);
  const helpfulIdx = findCol([/赞|helpful|有用/i]);
  const idIdx = findCol([/review\s*id|评论id|id/i]);

  if (bodyIdx < 0 && titleIdx < 0) return [];

  const out: SellerSpriteReviewItem[] = [];
  for (let i = 0; i < rows.length; i += 1) {
    const r = rows[i];
    const body = (bodyIdx >= 0 ? r[bodyIdx] : r[titleIdx] || '').trim();
    if (!body) continue;
    const rawId = idIdx >= 0 ? (r[idIdx] || '').trim() : '';
    out.push({
      id: rawId || `SSDOM_${asin}_${i + 1}`,
      asin,
      title: titleIdx >= 0 ? (r[titleIdx] || '').trim() : '',
      body,
      rating: ratingIdx >= 0 ? parseRating(r[ratingIdx]) : null,
      author: authorIdx >= 0 ? (r[authorIdx] || '').trim() : '',
      reviewDate: dateIdx >= 0 ? (r[dateIdx] || '').trim() : '',
      verified: vpIdx >= 0 ? parseBoolean(r[vpIdx]) : false,
      helpfulVotes: helpfulIdx >= 0 ? parseNonNegInt(r[helpfulIdx]) : null
    });
  }
  return out;
}

/**
 * Serializes normalized SellerSprite reviews into the canonical `[data-hook="review"]`
 * HTML snapshot consumed by backend `amazonscraper.ParseReviewPageSnapshot` and
 * frontend `ResearchAmazonReviewImportDialog`.
 */
export function buildSellerSpriteReviewSnapshotHtml(
  reviews: SellerSpriteReviewItem[],
  hasNextPage = false,
  nextPage = 2
): string {
  const nodes = reviews.map((rev) => {
    const idAttr = escapeHtml(rev.id);
    const titleText = escapeHtml(rev.title || rev.body.slice(0, 60));
    const bodyText = escapeHtml(rev.body);
    const authorText = escapeHtml(rev.author);
    const dateText = escapeHtml(rev.reviewDate);
    const ratingBlock =
      rev.rating != null
        ? `<i data-hook="review-star-rating"><span class="a-icon-alt">${rev.rating}.0 out of 5 stars</span></i>`
        : '';
    const vpBlock = rev.verified ? `<span data-hook="avp-badge">Verified Purchase</span>` : '';
    const helpfulBlock =
      rev.helpfulVotes != null && rev.helpfulVotes > 0
        ? `<span data-hook="helpful-vote-statement">${rev.helpfulVotes} people found this helpful</span>`
        : '';
    const hrefAttr = escapeHtml(
      rev.reviewUrl || `https://www.amazon.com/gp/customer-reviews/${encodeURIComponent(rev.id)}`
    );

    return [
      `<li id="${idAttr}" data-hook="review">`,
      `<a data-hook="review-title" href="${hrefAttr}"><span>${titleText}</span></a>`,
      ratingBlock,
      `<span class="a-profile-name">${authorText}</span>`,
      `<span data-hook="review-date">${dateText}</span>`,
      vpBlock,
      `<span data-hook="review-body">${bodyText}</span>`,
      /^[A-Z0-9]{10}$/.test(rev.asin) ? `<a data-hook="format-strip" href="https://www.amazon.com/product-reviews/${rev.asin}">${escapeHtml(rev.variant || '')}</a>` : '',
      helpfulBlock,
      `</li>`
    ].join('');
  });

  const pager = hasNextPage
    ? `<div id="cm_cr-pagination_bar"><ul><li class="a-last"><a href="?pageNumber=${nextPage}">Next</a></li></ul></div>`
    : '';

  return `<!doctype html><html><body><ul id="cm_cr-review_list">${nodes.join('')}</ul>${pager}</body></html>`;
}

export interface RawReviewCollection {
  reviews: SellerSpriteReviewItem[];
  total: number;
  pages: number;
  diagnostics: string[];
}

/** Read only the saved, original comment endpoint. No analysis/task APIs. */
export async function collectSellerSpriteRawReviews(
  rawAsin: string,
  rawMarketplace = 'US',
  options: {request?: typeof fetch; pageSize?: number; delayMs?: number; onProgress?: (count:number,total:number,page:number)=>void} = {}
): Promise<RawReviewCollection> {
  const asin = normalizeASIN(rawAsin);
  const market = normalizeMarketplace(rawMarketplace);
  if (!asin || !market) throw new AdapterError({code:'INVALID_ARGUMENT',provider:'sellersprite',message:'仅支持有效 ASIN 和 US 站点。'});
  const result: RawReviewCollection = {reviews:[],total:0,pages:0,diagnostics:[]};
  const seen = new Set<string>();
  const size = Math.max(1,Math.min(100,Math.floor(options.pageSize || 100)));
  let consumed = 0;
  for (let page = 1; page <= 100; page++) {
    if (page > 1) await new Promise(r=>setTimeout(r,options.delayMs ?? 700));
    const response = await postRawReviewJson(RAW_REVIEWS_PATH,{
      asin,market,pageNum:page,pageSize:size,keyword:'',
      order:{fieldName:'date',sort:1},starList:[],typeList:[],variations:[]
    },result.diagnostics,options.request);
    const data = (response as {data?: {items?: unknown[];total?: number}}).data;
    if (!data || !Array.isArray(data.items) || !Number.isSafeInteger(data.total) || Number(data.total)<0) throw new AdapterError({code:'PARSE_FAILED',provider:'sellersprite',message:'原始评论列表结构发生变化，已停止，未将分析内容当作评论。'});
    const total = Number(data.total);
    if (page === 1) result.total=total;
    else if (total !== result.total) throw new AdapterError({code:'PARSE_FAILED',provider:'sellersprite',message:'读取期间评论总数发生变化，请重新同步，避免漏页。'});
    result.pages++;
    if (!total) throw new AdapterError({code:'NOT_FOUND',provider:'sellersprite',message:`卖家精灵尚未保存 ${asin} 的原始评论；没有创建或调用 AI 分析任务。`});
    const parsed = extractSellerSpriteReviewsFromJson(asin,response).reviews;
    let added = 0;
    for (const row of parsed) if (!seen.has(row.id)) {seen.add(row.id);result.reviews.push(row);added++;}
    consumed += data.items.length;
    result.diagnostics.push(`page=${page} returned=${data.items.length} parsed=${parsed.length} added=${added} unique=${result.reviews.length} total=${total}`);
    options.onProgress?.(result.reviews.length,total,page);
    if (!data.items.length || (!added && consumed < total)) throw new AdapterError({code:'PARSE_FAILED',provider:'sellersprite',message:'原始评论接口返回空页或重复页，已停止，未误报采集完整。'});
    if (consumed >= total) {
      if (!result.reviews.length) throw new AdapterError({code:'PARSE_FAILED',provider:'sellersprite',message:'接口返回了记录，但未识别到有效的原始评论 ID 和正文。'});
      return result;
    }
  }
  throw new AdapterError({code:'PARSE_FAILED',provider:'sellersprite',message:'达到 100 页安全上限，未验证读取完整；未提交部分数据。'});
}

/** Existing bridge callers receive one merged import batch; paging is internal. */
export async function fetchSellerSpriteReviews(rawAsin:string,rawMarketplace:string,_rawPage:number): Promise<FetchSellerSpriteReviewsResult> {
  const asin = normalizeASIN(rawAsin);
  const market = normalizeMarketplace(rawMarketplace);
  const collection = await collectSellerSpriteRawReviews(rawAsin,rawMarketplace);
  const pageHtml = buildSellerSpriteReviewSnapshotHtml(collection.reviews);
  const byteLength = new TextEncoder().encode(pageHtml).byteLength;
  if (byteLength>1_750_000) throw new AdapterError({code:'PARSE_FAILED',provider:'sellersprite',message:'原始评论正文超过单次导入容量，未截断或提交部分评论。'});
  return {asin:asin!,marketplace:market!,page:1,pageHtml,
    pageUrl:`${SELLERSPRITE_BASE}/v3/review-analysis?asin=${asin}`,
    clientSource:'sellersprite_extension',reviewCount:collection.reviews.length,
    hasNextPage:false,strategy:'fetch',byteLength,capturedAt:new Date().toISOString(),
    totalCount:collection.total,collectedPages:collection.pages,
    diagnostics:collection.diagnostics,
    warnings:[`来源：卖家精灵已保存的原始评论；接口记录 ${collection.total} 条，读取 ${collection.pages} 页，按原始评论 ID 去重后 ${collection.reviews.length} 条。未调用 AI 分析，不代表亚马逊商品全部评论。`]
  };
}
