import {
  EXTENSION_BRIDGE_SOURCE_EXT,
  EXTENSION_BRIDGE_SOURCE_WEB,
  EXTENSION_PROTOCOL_VERSION,
  type ApiResponseCapture,
  type AuthStatusResult,
  type ExtensionErrorCode as ProtocolExtensionErrorCode,
  type FetchAmazonProductResult,
  type FetchSellerSpriteReviewsResult,
  type PendingPushItem,
  type SellerSpriteProfile,
  type SellerSpriteCsvResult
} from '../../../../packages/extension-protocol';

export { EXTENSION_PROTOCOL_VERSION };
const SOURCE_WEB = EXTENSION_BRIDGE_SOURCE_WEB;
const SOURCE_EXT = EXTENSION_BRIDGE_SOURCE_EXT;

export type ExtensionErrorCode = ProtocolExtensionErrorCode | 'NOT_INSTALLED';

export interface ExtensionErrorPayload {
  code: ExtensionErrorCode;
  message: string;
  actionUrl?: string;
  provider?: 'amazon' | 'sellersprite';
}

export class ExtensionBridgeError extends Error {
  readonly code: ExtensionErrorCode;
  readonly actionUrl?: string;
  readonly provider?: 'amazon' | 'sellersprite';

  constructor(payload: ExtensionErrorPayload) {
    super(payload.message);
    this.name = 'ExtensionBridgeError';
    this.code = payload.code;
    this.actionUrl = payload.actionUrl;
    this.provider = payload.provider;
  }
}

export interface ExtensionStatus {
  installed: boolean;
  version?: string;
  protocolVersion?: number;
}

export interface ExtensionPackageMeta {
  version: string;
  fileName: string;
  downloadUrl: string;
  sizeBytes: number;
  sha256: string;
  builtAt: string;
}

export type ExtensionAmazonSnapshot = FetchAmazonProductResult;
export type ExtensionSellerSpriteReviewSnapshot = FetchSellerSpriteReviewsResult;
export type ExtensionSellerSpriteCsv = SellerSpriteCsvResult;
export type ExtensionPendingPush = PendingPushItem;
export type ExtensionApiResponseCapture = ApiResponseCapture;

type BridgeResponse<T> = { ok: true; data: T } | { ok: false; error: ExtensionErrorPayload };

let reqCounter = 0;

function sendBridgeRequest<T>(request: Record<string, unknown>, timeoutMs = 45_000): Promise<T> {
  if (typeof window === 'undefined') {
    return Promise.reject(
      new ExtensionBridgeError({
        code: 'NOT_INSTALLED',
        message: '仅浏览器环境支持调用扩展'
      })
    );
  }

  const requestId = `so_ext_${Date.now()}_${++reqCounter}`;

  return new Promise<T>((resolve, reject) => {
    const timer = window.setTimeout(() => {
      window.removeEventListener('message', onMessage);
      reject(
        new ExtensionBridgeError({
          code: 'TIMEOUT',
          message: '扩展响应超时，请确认已安装并启用 Seller Ops 数据采集助手'
        })
      );
    }, timeoutMs);

    const onMessage = (event: MessageEvent) => {
      if (event.source !== window || event.origin !== window.location.origin) return;
      const msg = event.data as {
        source?: string;
        protocolVersion?: number;
        requestId?: string;
        response?: BridgeResponse<T>;
      };
      if (
        !msg ||
        msg.source !== SOURCE_EXT ||
        msg.protocolVersion !== EXTENSION_PROTOCOL_VERSION ||
        msg.requestId !== requestId ||
        !msg.response
      ) {
        return;
      }

      window.clearTimeout(timer);
      window.removeEventListener('message', onMessage);

      if (msg.response.ok) {
        resolve(msg.response.data);
      } else {
        reject(new ExtensionBridgeError(msg.response.error));
      }
    };

    window.addEventListener('message', onMessage);
    window.postMessage(
      {
        source: SOURCE_WEB,
        protocolVersion: EXTENSION_PROTOCOL_VERSION,
        requestId,
        request
      },
      window.location.origin
    );
  });
}

export async function detectExtension(timeoutMs = 500): Promise<ExtensionStatus> {
  if (typeof window === 'undefined') return { installed: false };
  try {
    const data = await sendBridgeRequest<{ version: string; protocolVersion: number }>(
      { action: 'PING' },
      timeoutMs
    );
    return {
      installed: true,
      version: data.version,
      protocolVersion: data.protocolVersion
    };
  } catch {
    return { installed: false };
  }
}

export function fetchAmazonProductViaExtension(asin: string, marketplace = 'US') {
  return sendBridgeRequest<ExtensionAmazonSnapshot>({
    action: 'FETCH_AMAZON_PRODUCT',
    payload: { asin, marketplace }
  });
}

export function fetchSellerSpriteProfilesViaExtension(asins: string[], marketplace: string) {
  return sendBridgeRequest<{
    dates: Record<string, string>;
    profiles?: Record<string, SellerSpriteProfile>;
  }>({
    action: 'FETCH_SELLERSPRITE_LAUNCH_DATES',
    payload: { asins, marketplace }
  });
}

export function fetchSellerSpriteProductMonthlyViaExtension(asin: string, marketplace = 'US') {
  return sendBridgeRequest<ExtensionSellerSpriteCsv>({
    action: 'FETCH_SELLERSPRITE_PRODUCT_MONTHLY',
    payload: { asin, marketplace }
  });
}

export function fetchSellerSpriteKeywordMonthlyViaExtension(
  keyword: string,
  marketplace = 'US',
  sourceAsin?: string
) {
  return sendBridgeRequest<ExtensionSellerSpriteCsv>({
    action: 'FETCH_SELLERSPRITE_KEYWORD_MONTHLY',
    payload: { keyword, marketplace, sourceAsin }
  });
}

export async function fetchSellerSpriteReviewsViaExtension(
  asin: string,
  marketplace = 'US',
  page = 1
) {
  const status = await detectExtension(1500);
  const [major, minor, patch] = (status.version || '').split('.').map(Number);
  const supportsRawReviews =
    major > 0 || (major === 0 && (minor > 1 || (minor === 1 && patch >= 16)));
  if (!status.installed || !supportsRawReviews) {
    throw new ExtensionBridgeError({
      code: 'NOT_INSTALLED',
      message: `原始评论采集需要扩展 0.1.16 及以上版本（当前：${status.version || '未检测到'}）。请下载并重新加载扩展，再刷新页面。`,
      provider: 'sellersprite'
    });
  }
  return sendBridgeRequest<ExtensionSellerSpriteReviewSnapshot>(
    { action: 'FETCH_SELLERSPRITE_REVIEWS', payload: { asin, marketplace, page } },
    600_000
  );
}

export function openLoginTabViaExtension(url: string) {
  return sendBridgeRequest<{ opened: boolean }>(
    {
      action: 'OPEN_LOGIN_TAB',
      payload: { url }
    },
    5000
  );
}

export async function getExtensionAuthStatus(force = false): Promise<AuthStatusResult | null> {
  try {
    return await sendBridgeRequest<AuthStatusResult>(
      {
        action: 'GET_AUTH_STATUS',
        payload: { force }
      },
      8000
    );
  } catch {
    return null;
  }
}

export async function consumePendingExtensionPush(
  pushId?: string
): Promise<ExtensionPendingPush | null> {
  try {
    const res = await sendBridgeRequest<{ item: ExtensionPendingPush | null }>(
      { action: 'CONSUME_PENDING_PUSH', payload: { pushId } },
      2000
    );
    return res.item || null;
  } catch {
    return null;
  }
}

export function subscribeExtensionPushes(onPush: (item: ExtensionPendingPush) => void): () => void {
  if (typeof window === 'undefined') return () => undefined;

  const handler = (event: MessageEvent) => {
    if (event.source !== window || event.origin !== window.location.origin) return;
    const msg = event.data as {
      source?: string;
      protocolVersion?: number;
      event?: string;
      payload?: ExtensionPendingPush;
    };
    if (
      msg?.source === SOURCE_EXT &&
      msg.protocolVersion === EXTENSION_PROTOCOL_VERSION &&
      msg.event === 'PENDING_PUSH_READY' &&
      msg.payload
    ) {
      onPush(msg.payload);
    }
  };

  window.addEventListener('message', handler);
  return () => window.removeEventListener('message', handler);
}

export async function fetchExtensionPackageMeta(): Promise<ExtensionPackageMeta | null> {
  try {
    const res = await fetch('/api/ecom/extension/seller-ops-extension.json', {
      cache: 'no-store'
    });
    if (!res.ok) return null;
    return (await res.json()) as ExtensionPackageMeta;
  } catch {
    return null;
  }
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}
