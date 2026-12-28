export const EXTENSION_PROTOCOL_VERSION = 1 as const;
export const EXTENSION_BRIDGE_SOURCE_WEB = 'sellerops-web' as const;
export const EXTENSION_BRIDGE_SOURCE_EXT = 'sellerops-extension' as const;
export const EXTENSION_UI_SLOT_ATTR = 'data-sellerops-ext-slot' as const;
export const EXTENSION_UI_ACTION_EVENT = 'sellerops:ext-slot-action' as const;

export type ExtensionUiSlotKind =
  | 'screening-product-profile'
  | 'research-product-profile'
  | 'research-reviews'
  | 'research-product-monthly'
  | 'research-keyword-monthly';

export type ExtensionUiSlotVariant = 'button' | 'primary' | 'link';

export interface ExtensionUiActionDetail {
  slot: ExtensionUiSlotKind;
  slotId: string;
  asin?: string;
  keyword?: string;
  marketplace?: string;
  researchId?: string;
  productId?: string;
  page?: number;
}

export type ExtensionErrorCode =
  | 'LOGIN_REQUIRED'
  | 'CAPTCHA_REQUIRED'
  | 'RATE_LIMITED'
  | 'NOT_FOUND'
  | 'PARSE_FAILED'
  | 'MONTHLY_ITEM_INVALID'
  | 'MONTHLY_RESPONSE_INVALID'
  | 'NETWORK_ERROR'
  | 'UNSUPPORTED_MARKETPLACE'
  | 'INVALID_ARGUMENT'
  | 'PERMISSION_REQUIRED'
  | 'TIMEOUT'
  | 'INTERNAL_ERROR';

export interface ExtensionErrorPayload {
  code: ExtensionErrorCode;
  message: string;
  actionUrl?: string;
  provider?: 'amazon' | 'sellersprite';
}

export interface ExtensionCapabilities {
  amazonProduct: boolean;
  amazonReviews: boolean;
  sellerSpriteProductMonthly: boolean;
  sellerSpriteLaunchDates?: boolean;
  sellerSpriteKeywordMonthly: boolean;
  sellerSpriteReviews: boolean;
}

export interface PingResult {
  version: string;
  protocolVersion: number;
  capabilities: ExtensionCapabilities;
}

export interface AuthStatusResult {
  amazon: {
    loggedIn: boolean;
    checkedAt: string;
    loginUrl: string;
  };
  sellersprite: {
    state?: 'authenticated' | 'unauthenticated' | 'unknown';
    loggedIn: boolean;
    checkedAt: string;
    loginUrl: string;
  };
}

export interface FetchAmazonProductPayload {
  asin: string;
  marketplace: string;
}

export interface FetchAmazonProductResult {
  asin: string;
  marketplace: string;
  pageHtml: string;
  pageUrl: string;
  clientSource: 'amazon_extension';
  strategy: 'fetch' | 'tab';
  byteLength: number;
  capturedAt: string;
}

export interface FetchSellerSpriteProductMonthlyPayload {
  asin: string;
  marketplace: string;
}

export interface FetchSellerSpriteKeywordMonthlyPayload {
  sourceAsin?: string;
  keyword: string;
  marketplace: string;
}

export interface ApiResponseCapture {
  endpoint: string;
  status?: number;
  capturedAt?: string;
  summary?: string;
  byEntityKey?: Record<string, unknown>;
  rawSample?: unknown;
}

export interface SellerSpriteCsvResult {
  productData?: { parent: Record<string, unknown>; child: Record<string, unknown> };
  kind: 'product_monthly' | 'keyword_monthly';
  marketplace: string;
  fileName: string;
  csvText: string;
  rowCount: number;
  source: 'sellersprite';
  strategy: 'fetch' | 'tab';
  capturedAt: string;
  coreKeywords?: CoreKeywordCapture[];
  apiResponses?: ApiResponseCapture[];
}

export interface FetchSellerSpriteReviewsPayload {
  asin: string;
  marketplace: string;
  page: number;
}

export interface FetchSellerSpriteReviewsResult {
  totalCount?: number;
  collectedPages?: number;
  diagnostics?: string[];
  warnings?: string[];
  asin: string;
  marketplace: string;
  page: number;
  pageHtml: string;
  pageHtmlBatches?: string[];
  pageUrl: string;
  clientSource: 'sellersprite_extension';
  reviewCount: number;
  hasNextPage: boolean;
  strategy: 'fetch' | 'tab';
  byteLength: number;
  capturedAt: string;
}

export interface OpenLoginTabPayload {
  url: string;
}

export interface ImportCsvFile {
  kind: 'product_profile' | 'product_monthly' | 'keyword_monthly';
  fileName: string;
  csvText: string;
  rowCount: number;
  apiResponses?: ApiResponseCapture[];
}

export interface CoreKeywordCapture {
  keyword: string;
  rankOrder: number;
  trafficShareBp?: number;
  trafficAsOf?: string;
}

export interface PendingPushItem {
  page?: number;
  reviewCount?: number;
  warnings?: string[];
  id: string;
  type:
    | 'amazon_product'
    | 'sellersprite_reviews'
    | 'sellersprite_csv'
    | 'sellersprite_bundle';
  createdAt: string;
  marketplace: string;
  asin?: string;
  pageHtml?: string;
  pageHtmlBatches?: string[];
  pageUrl?: string;
  csvKind?: 'product_monthly' | 'keyword_monthly';
  fileName?: string;
  csvText?: string;
  rowCount?: number;
  apiResponses?: ApiResponseCapture[];
  files?: ImportCsvFile[];
  coreKeywords?: CoreKeywordCapture[];
}

export type ExtensionRequest =
  | { action: 'PING' }
  | { action: 'GET_AUTH_STATUS'; payload?: { force?: boolean } }
  | { action: 'FETCH_AMAZON_PRODUCT'; payload: FetchAmazonProductPayload }
  | { action: 'FETCH_SELLERSPRITE_LAUNCH_DATES'; payload: { asins: string[]; marketplace: string } }
  | { action: 'FETCH_SELLERSPRITE_PRODUCT_MONTHLY'; payload: FetchSellerSpriteProductMonthlyPayload }
  | { action: 'FETCH_SELLERSPRITE_KEYWORD_MONTHLY'; payload: FetchSellerSpriteKeywordMonthlyPayload }
  | { action: 'FETCH_SELLERSPRITE_REVIEWS'; payload: FetchSellerSpriteReviewsPayload }
  | { action: 'OPEN_LOGIN_TAB'; payload: OpenLoginTabPayload }
  | { action: 'CONSUME_PENDING_PUSH'; payload?: { pushId?: string } };

export type ExtensionResponse<T = unknown> =
  | { ok: true; data: T }
  | { ok: false; error: ExtensionErrorPayload };

export interface BridgeRequestEnvelope {
  source: typeof EXTENSION_BRIDGE_SOURCE_WEB;
  protocolVersion: typeof EXTENSION_PROTOCOL_VERSION;
  requestId: string;
  request: ExtensionRequest;
}

export interface BridgeResponseEnvelope {
  source: typeof EXTENSION_BRIDGE_SOURCE_EXT;
  protocolVersion: typeof EXTENSION_PROTOCOL_VERSION;
  requestId: string;
  response: ExtensionResponse;
}

export interface BridgePushEnvelope {
  source: typeof EXTENSION_BRIDGE_SOURCE_EXT;
  protocolVersion: typeof EXTENSION_PROTOCOL_VERSION;
  event: 'PENDING_PUSH_READY';
  payload: PendingPushItem;
}

export interface BridgeSlotActionEnvelope {
  source: typeof EXTENSION_BRIDGE_SOURCE_EXT;
  protocolVersion: typeof EXTENSION_PROTOCOL_VERSION;
  event: 'UI_SLOT_ACTION';
  payload: ExtensionUiActionDetail;
}

/** Current US listing fields from an exact competing-lookup result. */
export interface SellerSpriteProfile {
  listing?: Record<string, unknown>;
  seller_region?: string;
  title?: string;
  parent_asin?: string;
  image_url?: string;
  seller_name?: string;
  fulfillment?: string;
  price?: number;
  rating?: number;
  review_count?: number;
  sellersprite_available_date?: string;
}
