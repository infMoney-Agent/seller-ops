import { v4 as randomUUID } from 'uuid';
const base = '/api/ecom/screening';
export function workspaceHeader(): Record<string, string> {
  const workspace =
    document.querySelector<HTMLElement>('[data-seller-workspace]')?.dataset.sellerWorkspace;
  return workspace ? { 'X-Seller-Workspace': workspace } : {};
}
export async function request<T>(
  path: string,
  method = 'GET',
  body?: unknown,
  signal?: AbortSignal,
  priority: RequestPriority = 'auto',
  writeOptions?: { idempotencyKey?: string; keepalive?: boolean; workspaceId?: string }
): Promise<T> {
  const upload = body instanceof FormData;
  const options: RequestInit = {
    method,
    signal,
    priority,
    ...(writeOptions?.keepalive ? { keepalive: true } : {}),
    cache: 'no-store',
    headers: {
      ...workspaceHeader(),
      ...(writeOptions?.workspaceId !== undefined
        ? { 'X-Seller-Workspace': writeOptions.workspaceId }
        : {}),
      ...(method !== 'GET'
        ? { 'Idempotency-Key': writeOptions?.idempotencyKey || randomUUID() }
        : {}),
      ...(body && !upload ? { 'Content-Type': 'application/json' } : {})
    }
  };
  if (method !== 'GET' && body !== undefined) options.body = upload ? body : JSON.stringify(body);
  const response = await fetch(base + path, options);
  if (!response.ok) {
    const error = (await response.json().catch(() => null)) as {
      message?: string;
      detail?: string;
    } | null;
    throw new Error(error?.message || error?.detail || `操作失败（${response.status}）`);
  }
  return response.json() as Promise<T>;
}
export async function download(path: string, filename: string) {
  const response = await fetch(base + path, { headers: workspaceHeader(), cache: 'no-store' });
  if (!response.ok) {
    const error = (await response.json().catch(() => null)) as { message?: string } | null;
    throw new Error(error?.message || '下载失败');
  }
  const url = URL.createObjectURL(await response.blob());
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export interface ScreeningAmazonFieldChange {
  field: string;
  label: string;
  oldDisplay: string;
  newDisplay: string;
  rawText?: string;
}

export interface ScreeningAmazonFieldDiff {
  field: string;
  label: string;
  currentDisplay: string;
  incomingDisplay: string;
  incomingRaw?: string;
}

export interface ScreeningAmazonFetchResult {
  product?: Record<string, unknown>;
  filledFields: ScreeningAmazonFieldChange[];
  unchangedFields: string[];
  pendingDiffs: ScreeningAmazonFieldDiff[];
  unavailableFields: string[];
  confirmToken: string;
  warnings: string[];
  source: string;
  observedAt: string;
}

export interface ScreeningAmazonConfirmResult {
  product?: Record<string, unknown>;
  appliedFields: ScreeningAmazonFieldChange[];
  skippedFields: string[];
  staleDiffs: ScreeningAmazonFieldDiff[];
  nextConfirmToken: string;
  conflict: boolean;
}

export interface AmazonSnapshotPayload {
  pageHtml?: string;
  pageUrl?: string;
  clientSource?: string;
}

export function fetchScreeningProductFromAmazon(
  productId: string,
  snapshot?: AmazonSnapshotPayload
) {
  return request<ScreeningAmazonFetchResult>(
    `/products/${encodeURIComponent(productId)}/amazon/fetch`,
    'POST',
    snapshot?.pageHtml
      ? {
          pageHtml: snapshot.pageHtml,
          pageUrl: snapshot.pageUrl,
          clientSource: snapshot.clientSource || 'amazon_extension'
        }
      : {}
  );
}

export function confirmScreeningAmazonDiffs(
  productId: string,
  confirmToken: string,
  selectedFields: string[]
) {
  return request<ScreeningAmazonConfirmResult>(
    `/products/${encodeURIComponent(productId)}/amazon/confirm`,
    'POST',
    { confirmToken, selectedFields }
  );
}
