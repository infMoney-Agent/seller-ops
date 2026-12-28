import {
  AdapterError,
  checkAmazonLoginStatus,
  fetchAmazonProduct
} from '../adapters/amazon/client.js';
import {
  checkSellerSpriteLoginStatus,
  fetchSellerSpriteKeywordMonthly,
  fetchSellerSpriteProductMonthly
} from '../adapters/sellersprite/client.js';
import { fetchLaunchDates } from '../adapters/sellersprite/launch-dates.js';
import { fetchSellerSpriteReviews } from '../adapters/sellersprite/reviews.js';
import type {
  AuthStatusResult,
  ExtensionRequest,
  ExtensionResponse,
  PendingPushItem,
  PingResult
} from '../protocol/messages.js';
import { EXTENSION_PROTOCOL_VERSION } from '../protocol/messages.js';
import { isEnabledPushType, isOriginAllowed, isSafeExternalLoginUrl } from '../protocol/validators.js';
import { loadSettings, syncDynamicContentScripts } from '../storage/settings.js';
import { captureKeywordTraffic } from '../adapters/sellersprite/traffic.js';

const PENDING_PUSH_STORAGE_KEY = 'sellerops_pending_push_queue_v1';

class SiteThrottleQueue {
  private chain: Promise<unknown> = Promise.resolve();
  private lastFinishedAt = 0;

  constructor(private readonly minIntervalMs: number) {}

  enqueue<T>(task: () => Promise<T>): Promise<T> {
    const run = async (): Promise<T> => {
      const wait = this.minIntervalMs - (Date.now() - this.lastFinishedAt);
      if (wait > 0) {
        await new Promise((r) => setTimeout(r, wait));
      }
      try {
        return await task();
      } finally {
        this.lastFinishedAt = Date.now();
      }
    };
    const next = this.chain.then(run, run);
    this.chain = next.catch(() => undefined);
    return next;
  }
}

const amazonQueue = new SiteThrottleQueue(1500);
const sellerSpriteQueue = new SiteThrottleQueue(1500);

let authCache: { data: AuthStatusResult; expiresAt: number } | null = null;

async function getPendingPushes(): Promise<PendingPushItem[]> {
  const store = await chrome.storage.session.get(PENDING_PUSH_STORAGE_KEY);
  const list = store?.[PENDING_PUSH_STORAGE_KEY];
  return Array.isArray(list) ? (list as PendingPushItem[]).filter(item => item && isEnabledPushType(item.type)) : [];
}

// Serialize queue reads and writes so concurrent imports cannot overwrite one another.
let pendingWrite: Promise<void> = Promise.resolve();

function updatePendingPushes<T>(change: (items: PendingPushItem[]) => T): Promise<T> {
  const operation = pendingWrite.then(async () => {
    const items = await getPendingPushes();
    const result = change(items);
    try {
      await chrome.storage.session.set({ [PENDING_PUSH_STORAGE_KEY]: items.slice(-10) });
    } catch (cause) {
      throw new Error('扩展暂存失败，请先完成已有导入，或在调研详情中直接采集评论。', { cause });
    }
    return result;
  });
  pendingWrite = operation.then(() => undefined, () => undefined);
  return operation;
}

export async function enqueuePendingPush(item: PendingPushItem, openPreviewTab = false): Promise<void> {
  // Amazon review collection is disabled; reject old content scripts and queued payloads.
  if (!item || !isEnabledPushType(item.type)) throw new Error('该采集类型已停用，请重新采集。');
  await updatePendingPushes((list) => { list.push(item); });

  const settings = await loadSettings();
  const targetOrigin = settings.primaryAppOrigin;
  const targetUrl = `${targetOrigin}/dashboard/ecom/research?tab=research&ext_push=${encodeURIComponent(item.id)}`;

  // A separate preview preserves any unfinished import in an existing app tab.
  // Navigation guarantees ResearchWorkspace is mounted before consuming the item.
  if (openPreviewTab) {
    await chrome.tabs.create({ url: targetUrl, active: true });
    return;
  }

  const existingTabs = await chrome.tabs.query({ url: `${targetOrigin}/*` });
  const appTab = existingTabs.find((t) => t.id !== undefined);

  if (appTab?.id !== undefined) {
    await chrome.tabs.update(appTab.id, { active: true });
    try {
      await chrome.tabs.sendMessage(appTab.id, {
        type: 'SELLEROPS_PENDING_PUSH_READY',
        payload: item
      });
    } catch {
      await chrome.tabs.update(appTab.id, { url: targetUrl });
    }
  } else {
    await chrome.tabs.create({ url: targetUrl, active: true });
  }
}

async function consumePendingPush(pushId?: string): Promise<PendingPushItem | null> {
  return updatePendingPushes((list) => {
    const index = pushId ? list.findIndex((i) => i.id === pushId) : list.length - 1;
    if (index < 0) return null;
    return list.splice(index, 1)[0] ?? null;
  });
}

async function handleExtensionRequest(request: ExtensionRequest): Promise<ExtensionResponse> {
  try {
    switch (request.action) {
      case 'PING': {
        const manifest = chrome.runtime.getManifest();
        const data: PingResult = {
          version: manifest.version,
          protocolVersion: EXTENSION_PROTOCOL_VERSION,
          capabilities: {
            amazonProduct: true,
            amazonReviews: false,
            sellerSpriteProductMonthly: true,
            sellerSpriteLaunchDates: true,
            sellerSpriteKeywordMonthly: true,
            sellerSpriteReviews: true
          }
        };
        return { ok: true, data };
      }

      case 'GET_AUTH_STATUS': {
        const force = Boolean(request.payload?.force);
        if (!force && authCache && Date.now() < authCache.expiresAt) {
          return { ok: true, data: authCache.data };
        }
        const [amazon, sellersprite] = await Promise.all([
          checkAmazonLoginStatus(),
          checkSellerSpriteLoginStatus()
        ]);
        const data: AuthStatusResult = { amazon, sellersprite };
        authCache = { data, expiresAt: Date.now() + 20_000 };
        return { ok: true, data };
      }

      case 'FETCH_AMAZON_PRODUCT': {
        const data = await amazonQueue.enqueue(() =>
          fetchAmazonProduct(request.payload.asin, request.payload.marketplace)
        );
        return { ok: true, data };
      }

      case 'FETCH_SELLERSPRITE_LAUNCH_DATES': {
        const { asins, marketplace } = request.payload;
        const data = await sellerSpriteQueue.enqueue(() => fetchLaunchDates(asins, marketplace));
        return { ok: true, data };
      }
      case 'FETCH_SELLERSPRITE_PRODUCT_MONTHLY': {
        const data = await sellerSpriteQueue.enqueue(() =>
          fetchSellerSpriteProductMonthly(request.payload.asin, request.payload.marketplace)
        );
        return { ok: true, data };
      }

      case 'FETCH_SELLERSPRITE_KEYWORD_MONTHLY': {
        const data = await sellerSpriteQueue.enqueue(() =>
          fetchSellerSpriteKeywordMonthly(request.payload.keyword, request.payload.marketplace, request.payload.sourceAsin)
        );
        return { ok: true, data };
      }

      case 'FETCH_SELLERSPRITE_REVIEWS': {
        const data = await sellerSpriteQueue.enqueue(() =>
          fetchSellerSpriteReviews(
            request.payload.asin,
            request.payload.marketplace,
            request.payload.page
          )
        );
        return { ok: true, data };
      }

      case 'OPEN_LOGIN_TAB': {
        const url = request.payload?.url || '';
        if (!isSafeExternalLoginUrl(url)) {
          return {
            ok: false,
            error: {
              code: 'INVALID_ARGUMENT',
              message: '仅允许打开亚马逊或卖家精灵官方登录页面'
            }
          };
        }
        authCache = null;
        await chrome.tabs.create({ url, active: true });
        return { ok: true, data: { opened: true } };
      }

      case 'CONSUME_PENDING_PUSH': {
        const item = await consumePendingPush(request.payload?.pushId);
        return { ok: true, data: { item } };
      }

      default:
        return {
          ok: false,
          error: {
            code: 'INVALID_ARGUMENT',
            message: '不支持的扩展指令'
          }
        };
    }
  } catch (err) {
    if (err instanceof AdapterError) {
      return { ok: false, error: err.payload };
    }
    return {
      ok: false,
      error: {
        code: 'INTERNAL_ERROR',
        message: err instanceof Error ? err.message : '扩展执行异常'
      }
    };
  }
}

chrome.runtime.onInstalled.addListener(() => {
  void loadSettings().then((s) => syncDynamicContentScripts(s.allowedOrigins));
});

chrome.runtime.onStartup.addListener(() => {
  void loadSettings().then((s) => syncDynamicContentScripts(s.allowedOrigins));
});

chrome.runtime.onMessage.addListener((message, sender, sendResponse) => {
  if (!message || typeof message !== 'object') return false;

  if (message.type === 'SELLEROPS_CAPTURE_KEYWORD_TRAFFIC') {
    const url=sender.url ? new URL(sender.url) : null;
    if(sender.id!==chrome.runtime.id || sender.frameId!==0 || url?.protocol!=='https:' ||
      !(url.hostname==='sellersprite.com'||url.hostname.endsWith('.sellersprite.com')) ||
      typeof message.asin!=='string'|| !/^[A-Z0-9]{10}$/.test(message.asin) ||
      !Array.isArray(message.keywords)||message.keywords.length<1||message.keywords.length>5 ||
      !message.keywords.every((k:unknown)=>typeof k==='string'&&k.length>0&&k.length<=255)) {
      sendResponse({ok:false,error:{message:'浏览占比读取请求无效。'}});return false;
    }
    void sellerSpriteQueue.enqueue(()=>captureKeywordTraffic(message.asin,message.keywords))
      .then(data=>sendResponse({ok:true,data}))
      .catch(()=>sendResponse({ok:false,error:{message:'未能完整读取浏览占比，页面可能尚未加载或缺少权限。'}}));
    return true;
  }

  if (message.type === 'SELLEROPS_CHART_BUNDLE_PUSH') {
    const url=sender.url ? new URL(sender.url) : null;
    const item=message.payload as Partial<PendingPushItem> | undefined;
    const validFiles=Array.isArray(item?.files) && item.files.length>=2 && item.files.length<=3 &&
      item.files.every(f=>['product_profile','product_monthly','keyword_monthly'].includes(f.kind)&&
        typeof f.fileName==='string'&&/^[A-Z0-9]{10}_(profile|monthly|keywords)\.csv$/.test(f.fileName)&&
        typeof f.csvText==='string'&&f.csvText.length<=1024*1024&&Number.isInteger(f.rowCount)&&f.rowCount>0&&f.rowCount<=5000)&&
      new Set(item.files.map(f=>f.kind)).size===item.files.length;
    const validKeywords=Array.isArray(item?.coreKeywords)&&item.coreKeywords.length<=5&&item.coreKeywords.every(k=>
      typeof k.keyword==='string'&&k.keyword.length>0&&k.keyword.length<=255&&Number.isInteger(k.rankOrder)&&k.rankOrder>=1&&k.rankOrder<=5&&
      (k.trafficShareBp==null||(Number.isInteger(k.trafficShareBp)&&k.trafficShareBp>=0&&k.trafficShareBp<=10000)));
    if(sender.id!==chrome.runtime.id || sender.frameId!==0 || url?.protocol!=='https:' ||
      !(url.hostname==='sellersprite.com'||url.hostname.endsWith('.sellersprite.com')) ||
      item?.type!=='sellersprite_bundle'||item.marketplace!=='US'||typeof item.asin!=='string'||!/^[A-Z0-9]{10}$/.test(item.asin)||
      typeof item.id!=='string'||!/^ss_chart_[a-f0-9-]{36}$/.test(item.id)||!validFiles||!validKeywords) {
      sendResponse({ok:false,error:{message:'联合推送数据无效，请重新采集预览。'}});return false;
    }
    void enqueuePendingPush(item as PendingPushItem,true)
      .then(()=>sendResponse({ok:true}))
      .catch(()=>sendResponse({ok:false,error:{message:'打开联合导入预览失败。'}}));
    return true;
  }

  if (message.type === 'SELLEROPS_CHART_PUSH') {
    const url = sender.url ? new URL(sender.url) : null;
    const item = message.payload as Partial<PendingPushItem> | undefined;
    if (sender.id !== chrome.runtime.id || sender.frameId !== 0 || url?.protocol !== 'https:' ||
      !(url.hostname === 'sellersprite.com' || url.hostname.endsWith('.sellersprite.com')) ||
      item?.type !== 'sellersprite_csv' || item.csvKind !== 'product_monthly' || item.marketplace !== 'US' ||
      typeof item.id !== 'string' || !/^ss_chart_[a-f0-9-]{36}$/.test(item.id) ||
      typeof item.asin !== 'string' || !/^[A-Z0-9]{10}$/.test(item.asin) ||
      typeof item.csvText !== 'string' || new TextEncoder().encode(item.csvText).byteLength > 1024 * 1024 ||
      typeof item.fileName !== 'string' || !/^sellersprite_[A-Z0-9]{10}_product_monthly\.csv$/.test(item.fileName) ||
      !Number.isInteger(item.rowCount) || !item.rowCount || item.rowCount < 1 || item.rowCount > 5000) {
      sendResponse({ ok: false, error: { code: 'INVALID_ARGUMENT', message: '图表推送来源或数据无效，请重新预览。' } });
      return false;
    }
    void enqueuePendingPush(item as PendingPushItem, true)
      .then(() => sendResponse({ ok: true }))
      .catch((err) => sendResponse({ ok: false, error: { code: 'INTERNAL_ERROR', message: err instanceof Error ? err.message : '打开导入预览失败。' } }));
    return true;
  }

  if (message.type === 'SELLEROPS_BRIDGE_REQUEST') {
    void (async () => {
      const settings = await loadSettings();
      const senderOrigin = sender.url ? new URL(sender.url).origin : '';
      if (!isOriginAllowed(senderOrigin, settings.allowedOrigins)) {
        sendResponse({
          ok: false,
          error: {
            code: 'PERMISSION_REQUIRED',
            message: '当前站点未在扩展白名单中，请在扩展设置页添加并授权该域名'
          }
        } satisfies ExtensionResponse);
        return;
      }
      const res = await handleExtensionRequest(message.request as ExtensionRequest);
      sendResponse(res);
    })();
    return true;
  }

  if (message.type === 'SELLEROPS_POPUP_REQUEST') {
    void handleExtensionRequest(message.request as ExtensionRequest).then(sendResponse);
    return true;
  }

  if (message.type === 'SELLEROPS_POPUP_PUSH') {
    void enqueuePendingPush(message.payload as PendingPushItem)
      .then(() => sendResponse({ ok: true }))
      .catch((err) =>
        sendResponse({
          ok: false,
          error: {
            code: 'INTERNAL_ERROR',
            message: err instanceof Error ? err.message : '推送失败'
          }
        })
      );
    return true;
  }

  return false;
});
