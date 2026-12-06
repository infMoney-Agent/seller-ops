export interface AmazonReviewPreview {
  id: string;
  title: string;
  body: string;
  rating: string;
  date: string;
  author: string;
  variant: string;
}

// Self-contained for chrome.scripting.executeScript; read only review content,
// never the account header, forms, cookies, or unrelated page content.
export function readAmazonReviewPage() {
  const url = new URL(location.href);
  const asin = url.pathname.match(/\/product-reviews\/([A-Z0-9]{10})(?:\/|$)/i)?.[1]?.toUpperCase() || '';
  const nodes = Array.from(document.querySelectorAll<HTMLElement>('[data-hook="review"]'));
  const seen = new Set<string>();
  const reviews = nodes.flatMap((node) => {
    const id = node.id || node.querySelector('[id^="customer_review-"]')?.id.replace('customer_review-', '') || '';
    if (!/^[A-Z0-9]+$/i.test(id) || seen.has(id)) return [];
    const text = (selector: string) => node.querySelector<HTMLElement>(selector)?.innerText?.trim() || node.querySelector(selector)?.textContent?.trim() || '';
    const body = text('[data-hook="review-body"]');
    if (!body) return [];
    seen.add(id);
    const title = text('[data-hook="review-title"] > span:not(.a-letter-space)') || text('[data-hook="review-title"]').replace(/^\s*\d(?:[.,]\d)?\s*out of 5 stars\s*/i, '');
    return [{ id, title, body, rating: text('[data-hook="review-star-rating"] .a-icon-alt, [data-hook="cmps-review-star-rating"] .a-icon-alt'), date: text('[data-hook="review-date"]'), author: text('.a-profile-name'), variant: text('[data-hook="format-strip"]') }];
  });
  const warnings: string[] = [];
  const bodyText = document.body?.innerText || '';
  if (/we limit review access|restore the full reviews experience/i.test(bodyText)) warnings.push('亚马逊提示当前账号的评论访问受限，本次仅包含页面实际展示的评论，并非全部评论。');
  warnings.push('亚马逊评论可能由多个颜色、尺寸或其他变体共享；本次关联到页面 ASIN，请核对评论中的变体信息。');
  const container = document.createElement('div');
  container.id = 'cm_cr-review_list';
  const cloned = new Set<string>();
  for (const node of nodes) {
    if (!seen.has(node.id) || cloned.has(node.id)) continue;
    cloned.add(node.id);
    const clone = node.cloneNode(true) as HTMLElement;
    clone.querySelectorAll('script,style,noscript,iframe,form,svg,.a-popover-preload').forEach((el) => el.remove());
    for (const el of [clone, ...Array.from(clone.querySelectorAll('*'))]) {
      for (const attr of Array.from(el.attributes)) {
        if (/^on/i.test(attr.name) || /^(?:srcdoc|style)$/i.test(attr.name)) el.removeAttribute(attr.name);
      }
    }
    container.append(clone);
  }
  const next = document.querySelector<HTMLAnchorElement>('.a-pagination .a-last:not(.a-disabled) a, li.a-last:not(.a-disabled) a');
  let pagination='';
  if(next){
    const nextURL=new URL(next.href,url);
    if(nextURL.origin===url.origin && nextURL.pathname.match(/\/product-reviews\/([A-Z0-9]{10})(?:\/|$)/i)?.[1]?.toUpperCase()===asin){
      const list=document.createElement('ul');list.className='a-pagination';
      const last=document.createElement('li');last.className='a-last';
      const link=document.createElement('a');link.href=nextURL.href;link.textContent='Next page';last.append(link);list.append(last);pagination=list.outerHTML;
    }
  }
  return { asin, page: Math.max(1, Number(url.searchParams.get('pageNumber')) || 1), pageUrl: url.href, pageHtml: container.outerHTML+pagination, reviews, warnings, hasNextPage: Boolean(pagination), isLoginPage: /\/ap\/(?:signin|cvf)/.test(url.pathname) || Boolean(document.querySelector('input[type="password"]')), isCaptcha: Boolean(document.querySelector('#captchacharacters, form[action*="validateCaptcha"]')) || /robot check|enter the characters you see below/i.test(bodyText) };
}
