export const REVIEW_STARS = ['one_star', 'two_star', 'three_star', 'four_star', 'five_star'] as const;
export type ReviewStar = typeof REVIEW_STARS[number] | 'all_stars';
export interface CollectedReview {
  id: string; title: string; body: string; rating: string; date: string;
  author: string; variant: string; asin: string; verified: boolean; helpful: string;
}
export interface CollectionProgress { star: ReviewStar; page: number; requests: number; count: number; message: string; }
export interface CollectionResult {
  reviews: CollectedReview[]; warnings: string[]; diagnostics: string[];
  requests: number; pages: number; complete: boolean; cancelled: boolean;
}

// Only explicitly selected text fields are exported. No account DOM, CSRF token,
// session cookies, review author profile URLs, images or report-review links.
export function parseReviewNodes(doc: Document): CollectedReview[] {
  const seen = new Set<string>();
  return Array.from(doc.querySelectorAll('[data-hook="review"]')).flatMap(node => {
    const id = node.id.replace(/^customer_review-/, '') || node.querySelector('[id^="customer_review-"]')?.id.replace('customer_review-', '') || '';
    const text = (selector: string) => {
      const el = node.querySelector(selector)?.cloneNode(true) as HTMLElement | undefined;
      el?.querySelectorAll('br').forEach(br => br.replaceWith('\n'));
      return el?.textContent?.trim() || '';
    };
    const body = text('[data-hook="review-body"], [data-hook="reviewRichContentContainer"]');
    if (!/^[A-Z0-9]+$/i.test(id) || !body || seen.has(id)) return [];
    seen.add(id);
    const href = node.querySelector('[data-hook="format-strip"]')?.getAttribute('href') || '';
    const asin = href.match(/\/(?:product-reviews|customer-reviews|dp)\/([A-Z0-9]{10})(?:[/?]|$)/i)?.[1]?.toUpperCase() || '';
    return [{ id, body, asin, title: text('[data-hook="review-title"] > span:not(.a-letter-space)') || text('[data-hook="review-title"]').replace(/^\s*\d(?:[.,]\d)?\s*out of 5 stars\s*/i, ''),
      rating: text('[data-hook="review-star-rating"] .a-icon-alt, [data-hook="cmps-review-star-rating"] .a-icon-alt'),
      date: text('[data-hook="review-date"]'), author: text('.a-profile-name'), variant: text('[data-hook="format-strip"]'),
      verified: Boolean(node.querySelector('[data-hook="avp-badge"]')), helpful: text('[data-hook="helpful-vote-statement"]') }];
  });
}

export function buildReviewSnapshot(reviews: CollectedReview[]): string {
  const list = document.createElement('ul'); list.id = 'cm_cr-review_list';
  for (const review of reviews) {
    const row = document.createElement('li'); row.id = review.id; row.dataset.hook = 'review';
    const add = (tag: string, hook: string, value: string) => { const el = document.createElement(tag); el.dataset.hook = hook; el.textContent = value; row.append(el); return el; };
    const title = add('a', 'review-title', ''); title.setAttribute('href', 'https://www.amazon.com/gp/customer-reviews/' + review.id);
    const span = document.createElement('span'); span.textContent = review.title; title.append(span);
    const rating = add('i', 'review-star-rating', ''); const stars = document.createElement('span'); stars.className = 'a-icon-alt'; stars.textContent = review.rating; rating.append(stars);
    add('span', 'review-date', review.date); add('span', 'review-body', review.body);
    const author = document.createElement('span'); author.className = 'a-profile-name'; author.textContent = review.author; row.append(author);
    const variant = add('a', 'format-strip', review.variant);
    if (/^[A-Z0-9]{10}$/.test(review.asin)) variant.setAttribute('href', 'https://www.amazon.com/product-reviews/' + review.asin);
    if (review.verified) add('span', 'avp-badge', 'Verified Purchase');
    add('span', 'helpful-vote-statement', review.helpful); list.append(row);
  }
  return list.outerHTML;
}

function nextToken(doc: Document): string | null {
  const raw = doc.querySelector('[data-hook="show-more-button"]')?.getAttribute('data-reviews-state-param');
  if (!raw) return null;
  try { const value = JSON.parse(raw).nextPageToken; return typeof value === 'string' && value.length ? value : null; } catch { return null; }
}

export function parseReviewStream(raw: string): {reviews: CollectedReview[]; token: string | null; hasNextPage: boolean; restricted: boolean} {
  const doc = document.implementation.createHTMLDocument('');
  const chunks: unknown[] = [];
  for (const part of raw.split('&&&')) { if (part.trim()) { try { chunks.push(JSON.parse(part)); } catch { throw new Error('评论接口返回格式变化，已停止，未将响应误当作评论。'); } } }
  let matched = false;
  for (const item of chunks) {
    if (!Array.isArray(item) || typeof item[2] !== 'string') continue;
    if (item[1] === '#cm_cr-review_list' && (item[0] === 'append' || item[0] === 'update')) { doc.body.insertAdjacentHTML('beforeend', item[2]); matched = true; }
    if (item[1] === '#cm_cr-pagination_bar' && item[0] === 'update') {
      const pagination = document.createElement('div'); pagination.id = 'cm_cr-pagination_bar';
      pagination.innerHTML = item[2]; doc.body.append(pagination);
    }
  }
  if (!matched) throw new Error('评论接口未返回评论列表，可能访问受限或页面协议变化；已停止。');
  return { reviews: parseReviewNodes(doc), token: nextToken(doc),
    hasNextPage: Boolean(doc.querySelector('#cm_cr-pagination_bar .a-last:not(.a-disabled) a[href]')),
    restricted: /we limit review access|restore the full reviews experience/i.test(doc.body.textContent || '') };
}

export async function collectAmazonReviews(asin: string, options: {
  stars?: ReviewStar[]; signal: AbortSignal; onProgress?: (progress: CollectionProgress) => void;
  request?: typeof fetch; delayMs?: number;
}): Promise<CollectionResult> {
  if (location.origin !== 'https://www.amazon.com' || !/^[A-Z0-9]{10}$/.test(asin)) throw new Error('仅支持亚马逊美国站的有效 ASIN。');
  const request = options.request || fetch;
  const result: CollectionResult = { reviews: [], warnings: [], diagnostics: [], requests: 0, pages: 0, complete: true, cancelled: false };
  const ids = new Set<string>();
  const delay = async () => {
    options.signal.throwIfAborted();
    await new Promise<void>((resolve, reject) => {
      const abort = () => { clearTimeout(timer); reject(new DOMException('Aborted', 'AbortError')); };
      const timer = setTimeout(() => { options.signal.removeEventListener('abort', abort); resolve(); }, options.delayMs ?? 700);
      options.signal.addEventListener('abort', abort, {once: true});
    });
  };
  const get = async (url: string, init: RequestInit, label: string) => {
    await delay(); result.requests++;
    const controller = new AbortController();
    const abort = () => controller.abort(); options.signal.addEventListener('abort', abort, {once: true});
    const timer = setTimeout(() => controller.abort(), 20000);
    try {
      const response = await request(url, {...init, credentials: 'include', signal: controller.signal});
      result.diagnostics.push(`${label} => HTTP ${response.status}`);
      if (response.status === 429) throw new Error('亚马逊接口限流（429），已停止，请稍后重试。');
      if (!response.ok) throw new Error(`亚马逊接口返回 HTTP ${response.status}，已停止。`);
      const raw = await response.text();
      if (/\/ap\/(signin|cvf)/.test(response.url) || /<form[^>]+name=["']?signIn|id=["']ap_email/i.test(raw)) throw new Error('亚马逊登录已失效，请登录后重新采集。');
      if (/validateCaptcha|robot check|captchacharacters/i.test(raw)) throw new Error('亚马逊要求页面验证，已停止，请完成验证后重试。');
      return raw;
    } catch (error) {
      if (controller.signal.aborted && !options.signal.aborted) throw new Error('评论接口请求超时，已停止；已取得的数据仍可预览。');
      throw error;
    } finally { clearTimeout(timer); options.signal.removeEventListener('abort', abort); }
  };
  let stars = options.stars?.length ? [...new Set(options.stars)] : ['all_stars' as ReviewStar];
  if (stars.some(star => star !== 'all_stars' && !REVIEW_STARS.includes(star))) throw new Error('无效星级。');
  const explicitStars = Boolean(options.stars?.length);
  try {
    for (let group = 0; group < stars.length; group++) {
      const star = stars[group];
      options.onProgress?.({star, page: 0, requests: result.requests, count: result.reviews.length, message: '正在读取评论首页与分页信息…'});
      const firstURL = new URL(`/product-reviews/${asin}/ref=cm_cr_getr_d_show_all`, location.origin);
      firstURL.search = new URLSearchParams({ie:'UTF8',showViewpoints:'1',pageNumber:'1',reviewerType:'all_reviews',filterByStar:star,sortBy:'recent'}).toString();
      const html = await get(firstURL.href, {method:'GET'}, `GET 评论首页 ${star}`);
      const doc = new DOMParser().parseFromString(html, 'text/html');
      if (/we limit review access|restore the full reviews experience/i.test(doc.body.textContent || '')) {
        result.complete = false;
        result.warnings.push('亚马逊提示此账号的评论可见范围受限；结果仅代表接口实际返回的样本，未验证已采全。');
      }
      const countText = doc.querySelector('[data-hook="cr-filter-info-review-rating-count"]')?.textContent || '';
      const countMatch = countText.match(/([\d,]+)\s+(?:total\s+)?(?:reviews?|with reviews?)/i);
      const count = countMatch ? Number(countMatch[1].replaceAll(',', '')) : null;
      if (!explicitStars && star === 'all_stars' && (count === null || count > 100)) { stars = [...REVIEW_STARS]; group = -1; continue; }
      if (count === 0) { result.diagnostics.push(`${star} => 0 reviews`); continue; }
      const state = doc.querySelector('#cr-state-object')?.getAttribute('data-state');
      let csrf = '';
      try { csrf = state ? JSON.parse(state).reviewsCsrfToken || '' : ''; } catch { /* handled below */ }
      if (!csrf) throw new Error('评论页未提供接口校验令牌，可能访问受限或页面已改版。当前页评论仍可单独导入。');
      let token: string | null = null;
      const tokens = new Set<string>();
      const groupIDs = new Set<string>();
      for (let page = 1; page <= 10; page++) {
        const reftag = page === 1 ? 'cm_cr_arp_d_viewopt_sr' : 'cm_cr_getr_d_paging_btm';
        const form = new URLSearchParams({asin,sortBy:'recent',reviewerType:'',formatType:'',mediaType:'',filterByStar:star,filterByAge:'',pageNumber:String(page),filterByLanguage:'',filterByKeyword:'',shouldAppend:'undefined',deviceType:'desktop',canShowIntHeader:'undefined',reviewsShown:'undefined',reftag,pageSize:'10',scope:'reviewsAjax'+(page-1)});
        if (token) form.set('nextPageToken', token);
        options.onProgress?.({star,page,requests:result.requests,count:result.reviews.length,message:`正在采集 ${star === 'all_stars' ? '全部星级' : (REVIEW_STARS.indexOf(star as typeof REVIEW_STARS[number])+1)+' 星'}第 ${page} 页…`});
        const raw = await get(`${location.origin}/portal/customer-reviews/ajax/reviews/get/ref=${reftag}`, {method:'POST',headers:{'Content-Type':'application/x-www-form-urlencoded','anti-csrftoken-a2z':csrf},body:form}, `POST ${star} page=${page}`);
        const parsed = parseReviewStream(raw); result.pages++;
        if (parsed.restricted) { result.complete = false; result.warnings.push('评论接口提示访问受限；未验证已采全。'); }
        let added = 0, newInGroup = 0, rejected = 0;
        for (const review of parsed.reviews) {
          // HTTP 200 can contain the same mixed-star fallback for every filter.
          // Never label those rows as the requested star or silently import them.
          const rating = Number(review.rating.match(/^\s*([1-5])(?:[.,]0)?\s*(?:out of 5|\/\s*5)/i)?.[1]);
          if (star !== 'all_stars' && rating !== REVIEW_STARS.indexOf(star) + 1) { rejected++; continue; }
          if (!groupIDs.has(review.id) && groupIDs.size < 100) { groupIDs.add(review.id); newInGroup++; }
          if (groupIDs.has(review.id) && !ids.has(review.id) && result.reviews.length < 500) {
            ids.add(review.id); result.reviews.push(review); added++;
          }
        }
        if (rejected) {
          result.complete = false;
          result.warnings.push('亚马逊返回了不符合所选星级或无法识别星级的评论，星级筛选未可靠生效；这些评论已排除。');
        }
        const hasNext = Boolean(parsed.token) || parsed.hasNextPage;
        result.diagnostics.push(`${star} page=${page}: returned=${parsed.reviews.length}, rejected=${rejected}, added=${added}, next=${hasNext}, paging=${parsed.token ? 'token' : parsed.hasNextPage ? 'pageNumber' : 'none'}`);
        if (!parsed.reviews.length || !hasNext) {
          if (!hasNext && count !== null && count > groupIDs.size && !rejected) {
            result.complete = false;
            result.warnings.push('页面显示的评论数多于实际取得的评论，但接口未提供下一页；结果为部分样本。');
          }
          break;
        }
        if (newInGroup === 0 || (parsed.token && tokens.has(parsed.token))) { result.complete = false; result.warnings.push('接口返回重复页或重复分页令牌，已停止当前星级，避免循环。'); break; }
        if (parsed.token) tokens.add(parsed.token);
        token = parsed.token;
        if (page === 10) { result.complete = false; result.warnings.push('已达到单组最多 10 页（约 100 条）的采集上限，并非商品全部评论。'); }
      }
    }
  } catch (error) {
    result.complete = false;
    if (options.signal.aborted) { result.cancelled = true; result.warnings.push('采集已取消，以下为取消前取得的部分评论。'); }
    else result.warnings.push(error instanceof Error ? error.message : '采集失败，请重试。');
  }
  result.warnings = [...new Set(result.warnings)].slice(0, 7);
  return result;
}
