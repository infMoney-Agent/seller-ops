import {
  extractAsinFromAmazonUrl,
  sanitizeAmazonHtml
} from '../adapters/amazon/html-sanitizer.js';
import {
  buildKeywordMonthlyCsv,
  buildProductMonthlyCsv
} from '../adapters/sellersprite/csv-builder.js';
import {
  mapDomTableToKeywordMonthlyRows,
  mapDomTableToProductMonthlyRows
} from '../adapters/sellersprite/client.js';
import type {
  AuthStatusResult,
  ExtensionResponse,
  PendingPushItem
} from '../protocol/messages.js';

const versionEl = document.getElementById('ext-version')!;
const amazonStatusEl = document.getElementById('amazon-status')!;
const amazonLoginBtn = document.getElementById('amazon-login-btn') as HTMLButtonElement;
const ssStatusEl = document.getElementById('ss-status')!;
const ssLoginBtn = document.getElementById('ss-login-btn') as HTMLButtonElement;
const pageTitleEl = document.getElementById('page-title')!;
const pageDescEl = document.getElementById('page-desc')!;
const pushBtn = document.getElementById('push-btn') as HTMLButtonElement;
const reviewsBtn = document.getElementById('reviews-btn') as HTMLButtonElement;
const actionMsgEl = document.getElementById('action-msg')!;
const refreshBtn = document.getElementById('refresh-btn') as HTMLButtonElement;
const optionsBtn = document.getElementById('options-btn') as HTMLButtonElement;

versionEl.textContent = `v${chrome.runtime.getManifest().version}`;

function setMsg(text: string, tone: '' | 'ok' | 'warn' = '') {
  actionMsgEl.textContent = text;
  actionMsgEl.className = `status-msg ${tone}`.trim();
}

function sendPopupRequest<T>(request: unknown): Promise<ExtensionResponse<T>> {
  return new Promise((resolve) => {
    chrome.runtime.sendMessage(
      { type: 'SELLEROPS_POPUP_REQUEST', request },
      (res: ExtensionResponse<T>) => resolve(res)
    );
  });
}

async function refreshAuthStatus(force = false) {
  amazonStatusEl.textContent = '检测中...';
  amazonStatusEl.className = 'badge';
  ssStatusEl.textContent = '检测中...';
  ssStatusEl.className = 'badge';

  const res = await sendPopupRequest<AuthStatusResult>({
    action: 'GET_AUTH_STATUS',
    payload: { force }
  });
  if (!res?.ok) {
    amazonStatusEl.textContent = '检测失败';
    ssStatusEl.textContent = '检测失败';
    return;
  }

  const { amazon, sellersprite } = res.data;
  amazonStatusEl.textContent = amazon.loggedIn ? '已登录' : '未登录';
  amazonStatusEl.className = `badge ${amazon.loggedIn ? 'ok' : 'warn'}`;
  amazonLoginBtn.hidden = amazon.loggedIn;
  amazonLoginBtn.onclick = () => {
    void sendPopupRequest({ action: 'OPEN_LOGIN_TAB', payload: { url: amazon.loginUrl } });
  };

  ssStatusEl.textContent = sellersprite.loggedIn ? '已登录' : '未登录';
  ssStatusEl.className = `badge ${sellersprite.loggedIn ? 'ok' : 'warn'}`;
  ssLoginBtn.hidden = sellersprite.loggedIn;
  ssLoginBtn.onclick = () => {
    void sendPopupRequest({ action: 'OPEN_LOGIN_TAB', payload: { url: sellersprite.loginUrl } });
  };
}

let activeTab: chrome.tabs.Tab | null = null;
let detectedMode: 'amazon' | 'sellersprite' | null = null;
let detectedAsin: string | null = null;

async function inspectCurrentTab() {
  const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
  activeTab = tab || null;
  const url = tab?.url || '';

  let hostname='';try{hostname=new URL(url).hostname;}catch{/* unsupported page */}
  if (hostname === 'www.amazon.com') {
    const asin = extractAsinFromAmazonUrl(url);
    if (asin) {
      reviewsBtn.hidden=false;
      detectedMode = 'amazon';
      detectedAsin = asin;
      pageTitleEl.textContent = `亚马逊商品：${asin}`;
      pageDescEl.textContent = '可直接读取当前页面 HTML 并推送至 Seller Ops 调研补齐商品资料。';
      pushBtn.disabled = new URL(url).pathname.includes('/product-reviews/');
      pushBtn.textContent = pushBtn.disabled ? '请使用下方评论导入按钮' : `推送 ${asin} 到 Seller Ops`;
      return;
    }
  }

  if (url.includes('sellersprite.com')) {
    detectedMode = 'sellersprite';
    pageTitleEl.textContent = '卖家精灵数据页';
    pageDescEl.textContent = '先打开商品的「查看图表 → 销量趋势」，读取全部月份并预览，确认后再送入调研导入预览。';
    pushBtn.disabled = false;
    pushBtn.textContent = '预览图表中的完整月度数据';
    return;
  }

  detectedMode = null;
  pageTitleEl.textContent = '当前页无需主动推送';
  pageDescEl.textContent = '在 Seller Ops 内点击同步按钮会自动调用扩展；或在亚马逊/卖家精灵页面打开本弹窗一键推送。';
  pushBtn.disabled = true;
}

pushBtn.addEventListener('click', async () => {
  if (!activeTab?.id || !detectedMode) return;
  pushBtn.disabled = true;
  setMsg('正在读取当前页面数据...');

  try {
    if (detectedMode === 'amazon' && detectedAsin) {
      const results = await chrome.scripting.executeScript({
        target: { tabId: activeTab.id },
        func: () => ({
          html: document.documentElement?.outerHTML || '',
          url: window.location.href
        })
      });
      const captured = results?.[0]?.result as { html: string; url: string } | undefined;
      if (!captured?.html) {
        setMsg('未能读取到当前亚马逊页面内容', 'warn');
        pushBtn.disabled = false;
        return;
      }
      const item: PendingPushItem = {
        id: `amz_${Date.now()}`,
        type: 'amazon_product',
        createdAt: new Date().toISOString(),
        marketplace: 'US',
        asin: detectedAsin,
        pageHtml: sanitizeAmazonHtml(captured.html),
        pageUrl: captured.url
      };
      await chrome.runtime.sendMessage({ type: 'SELLEROPS_POPUP_PUSH', payload: item });
      setMsg(`已推送 ${detectedAsin}，正在切换到 Seller Ops...`, 'ok');
      return;
    }

    if (detectedMode === 'sellersprite') {
      const pageUrl = new URL(activeTab.url || 'https://www.sellersprite.com');
      if (pageUrl.pathname.toLowerCase().includes('review')) {
        await chrome.scripting.executeScript({target:{tabId:activeTab.id},files:['content/sellersprite-chart.js']});
        const response=await chrome.tabs.sendMessage(activeTab.id,{type:'SELLEROPS_OPEN_RAW_REVIEWS'});
        if(!response?.ok)throw new Error(response?.error?.message||'请在经典评论列表页面读取原始评论。');
        window.close();
        return;
      }
      if (!pageUrl.pathname.includes('keyword')) {
        await chrome.scripting.executeScript({
          target: { tabId: activeTab.id }, files: ['content/sellersprite-chart.js']
        });
        const response = await chrome.tabs.sendMessage(activeTab.id, { type: 'SELLEROPS_OPEN_CHART_PREVIEW' });
        if (!response?.ok) throw new Error(response?.error?.message || '请先打开「查看图表 → 销量趋势」。');
        window.close();
        return;
      }
      const results = await chrome.scripting.executeScript({
        target: { tabId: activeTab.id },
        func: () => {
          const url = window.location.href;
          const tables = Array.from(document.querySelectorAll('table'));
          let bestHeaders: string[] = [];
          let bestRows: string[][] = [];
          for (const table of tables) {
            const headers = Array.from(table.querySelectorAll('thead th, tr:first-child th')).map(
              (th) => (th.textContent || '').trim()
            );
            const bodyRows = Array.from(table.querySelectorAll('tbody tr')).map((tr) =>
              Array.from(tr.querySelectorAll('td')).map((td) => (td.textContent || '').trim())
            );
            if (bodyRows.length > bestRows.length) {
              bestHeaders = headers;
              bestRows = bodyRows;
            }
          }
          const asinMatch = (url + ' ' + document.title).match(/\b(B0[A-Z0-9]{8})\b/i);
          const kwInput = document.querySelector<HTMLInputElement>('input[type="search"], input[name*="keyword"]');
          return {
            url,
            headers: bestHeaders,
            rows: bestRows,
            asin: asinMatch?.[1]?.toUpperCase() || '',
            keyword: kwInput?.value?.trim() || ''
          };
        }
      });

      const dom = results?.[0]?.result as
        | { url: string; headers: string[]; rows: string[][]; asin: string; keyword: string }
        | undefined;

      if (!dom || dom.rows.length === 0) {
        setMsg('当前卖家精灵页面未检测到可提取的月度表格，请先展开趋势表格后再试', 'warn');
        pushBtn.disabled = false;
        return;
      }

      const isKeywordPage =
        dom.url.toLowerCase().includes('keyword') ||
        dom.headers.some((h) => /搜索量|购买率|aba/i.test(h));

      let item: PendingPushItem | null = null;
      if (isKeywordPage) {
        const kw = dom.keyword || 'keyword';
        const rows = mapDomTableToKeywordMonthlyRows(kw, dom.headers, dom.rows);
        const built = buildKeywordMonthlyCsv(rows);
        if (built.rowCount === 0) {
          setMsg('表格中未识别到有效的月份与关键词指标列', 'warn');
          pushBtn.disabled = false;
          return;
        }
        item = {
          id: `ss_kw_${Date.now()}`,
          type: 'sellersprite_csv',
          createdAt: new Date().toISOString(),
          marketplace: 'US',
          csvKind: 'keyword_monthly',
          fileName: `sellersprite_keyword_monthly_${Date.now()}.csv`,
          csvText: built.csvText,
          rowCount: built.rowCount
        };
      } else {
        const asin = dom.asin || 'UNKNOWN000';
        const rows = mapDomTableToProductMonthlyRows(asin, dom.headers, dom.rows);
        const built = buildProductMonthlyCsv(rows);
        if (built.rowCount === 0) {
          setMsg('表格中未识别到有效的月份与销量指标列', 'warn');
          pushBtn.disabled = false;
          return;
        }
        item = {
          id: `ss_pm_${Date.now()}`,
          type: 'sellersprite_csv',
          createdAt: new Date().toISOString(),
          marketplace: 'US',
          asin: dom.asin || undefined,
          csvKind: 'product_monthly',
          fileName: `sellersprite_${asin}_product_monthly.csv`,
          csvText: built.csvText,
          rowCount: built.rowCount
        };
      }

      await chrome.runtime.sendMessage({ type: 'SELLEROPS_POPUP_PUSH', payload: item });
      setMsg(`已提取 ${item.rowCount} 行数据，正在切换到 Seller Ops...`, 'ok');
    }
  } catch (err) {
    setMsg(err instanceof Error ? err.message : '推送失败', 'warn');
    pushBtn.disabled = false;
  }
});

reviewsBtn.addEventListener('click', async () => {
  if (!detectedAsin) return;
  reviewsBtn.disabled = true;
  setMsg('正在打开亚马逊评论预览…');
  try {
    const response = await sendPopupRequest({action:'OPEN_AMAZON_REVIEW_PREVIEW',payload:{asin:detectedAsin}});
    if(!response?.ok) throw new Error(response?.error?.message || '无法打开评论预览。');
    window.close();
  } catch(err) { setMsg(err instanceof Error ? err.message : '打开评论失败','warn');reviewsBtn.disabled=false; }
});

refreshBtn.addEventListener('click', () => {
  void refreshAuthStatus(true);
});

optionsBtn.addEventListener('click', () => {
  void chrome.runtime.openOptionsPage();
});

void refreshAuthStatus(false);
void inspectCurrentTab();
