import type { ResearchAmazonFieldDiff, ResearchProduct } from './types';

export const BATCH_FETCH_SCHEMA_VERSION = 1;
export const BATCH_FETCH_STORAGE_PREFIX = 'sellerops:research-batch-fetch:v1:';
export const BATCH_FETCH_LOCK_PREFIX = 'sellerops:research-batch-fetch-lock:v1:';
export const BATCH_FETCH_WEBLOCK_PREFIX = 'sellerops:research-batch-fetch-weblock:v1:';
export const BATCH_FETCH_IDB_NAME = 'sellerops_research_batch_locks_v1';
export const BATCH_FETCH_IDB_STORE = 'locks';
export const BATCH_FETCH_CHANNEL_PREFIX = 'sellerops:research-batch-fetch-sync:v1:';

export const BATCH_FETCH_TTL_MS = 24 * 60 * 60 * 1000; // 24h
export const BATCH_FETCH_LOCK_TTL_MS = 12_000; // 12s lease (fallback / UI visibility)
export const BATCH_FETCH_LOCK_HEARTBEAT_MS = 3_500;
export const BATCH_FETCH_MAX_TASK_BYTES = 1_200_000; // ~1.2 MB
export const BATCH_FETCH_MAX_CSV_BYTES_PER_ITEM = 150_000; // ~150 KB per ASIN CSV
export const DEFAULT_CONFIRM_TOKEN_TTL_MS = 9.5 * 60 * 1000; // Server TTL is 10m

export interface StorageLike {
  readonly length: number;
  key(index: number): string | null;
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
  removeItem(key: string): void;
}

export interface WebLocksLike {
  request<T>(
    name: string,
    options: { mode?: 'exclusive' | 'shared'; ifAvailable?: boolean },
    callback: (lock: { name: string; mode: string } | null) => Promise<T> | T
  ): Promise<T>;
  query?: () => Promise<{ held?: Array<{ name?: string }> }>;
}

export interface BatchFetchScope {
  workspaceId: number;
  userId: number;
  marketplace: string;
  researchId: string;
}

export type AmazonStepStatus =
  | 'pending'
  | 'skipped'
  | 'submitting'
  | 'pending_confirm'
  | 'confirming'
  | 'persisted'
  | 'no_data'
  | 'failed'
  | 'cancelled';

export type MonthlyStepStatus =
  | 'pending'
  | 'skipped'
  | 'collected'
  | 'submitting'
  | 'persisted'
  | 'no_data'
  | 'failed'
  | 'cancelled';

export type BatchFetchTaskStatus = 'running' | 'paused' | 'done' | 'cancelled';

export type FailureResolution = 'removed' | 'replaced' | 'kept';

export interface BatchFetchAmazonState {
  status: AmazonStepStatus;
  filledCount: number;
  confirmToken?: string;
  confirmTokenExpiresAt?: number;
  pendingDiffs?: ResearchAmazonFieldDiff[];
  error?: string;
  redirectedAsin?: string;
  resolution?: FailureResolution;
  actionError?: string;
  noDataReason?: string;
  selectedFieldsInFlight?: string[];
  updatedAt: number;
}

export interface BatchFetchMonthlyState {
  status: MonthlyStepStatus;
  csvText?: string;
  dataRows: number;
  /** Server-persisted import batch ID recorded right before commitImport is sent */
  importBatchId?: string;
  csvTruncated?: boolean;
  error?: string;
  resolution?: FailureResolution;
  actionError?: string;
  noDataReason?: string;
  updatedAt: number;
}

export interface BatchFetchTaskItem {
  asin: string;
  roleLabel: string;
  isPrimary: boolean;
  launchDateSaved?: boolean;
  amazon: BatchFetchAmazonState;
  monthly: BatchFetchMonthlyState;
}

export type ProductSource = 'amazon' | 'sellersprite';

// Keep the persisted flags readable by older queues. New runs have one source.
export function productSourceFlags(source: ProductSource) {
  return { fetchAmazon: source === 'amazon', fetchMonthly: source === 'sellersprite' };
}

export interface BatchFetchTaskConfig {
  fetchAmazon: boolean;
  fetchMonthly: boolean;
  missingOnly: boolean;
  preset: 'all' | 'monthly' | 'missing';
  scopeLabel?: string;
  targetAsins?: string[];
}

export interface BatchFetchTaskRecord {
  version: number;
  taskId: string;
  scope: BatchFetchScope;
  config: BatchFetchTaskConfig;
  status: BatchFetchTaskStatus;
  cursor: number;
  pauseReason?: string;
  pauseActionUrl?: string;
  skippableMonthlyAsin?: string;
  items: BatchFetchTaskItem[];
  createdAt: number;
  updatedAt: number;
  expiresAt: number;
}

export interface BatchFetchTabLock {
  version: number;
  tabId: string;
  taskId: string;
  scope: BatchFetchScope;
  acquiredAt: number;
  heartbeatAt: number;
  expiresAt: number;
}

export interface BatchFetchLockHandle {
  mechanism: 'web-locks' | 'indexeddb-tx';
  renew: (now?: number) => Promise<boolean>;
  release: () => Promise<void>;
}

export type AcquireLockFailureReason = 'LOCKED_BY_OTHER_TAB' | 'LOCK_UNAVAILABLE';

export interface AcquireLockResult {
  acquired: boolean;
  reason?: AcquireLockFailureReason;
  handle?: BatchFetchLockHandle;
}

export interface BatchSubjectInput {
  asin: string;
  roleLabel: string;
  isPrimary: boolean;
  product: ResearchProduct;
  monthlyPointCount: number;
}

export function isMissingResearchProfile(product: ResearchProduct): boolean {
  return !product.priceMinor || !product.launchDate || product.ratingHundredths === undefined;
}

export function isMissingBatchSubject(item: {
  product: ResearchProduct;
  monthlyPointCount: number;
}): boolean {
  return isMissingResearchProfile(item.product) || item.monthlyPointCount < 6;
}

export function getBrowserStorage(): StorageLike | null {
  if (typeof window === 'undefined') return null;
  try {
    return window.localStorage;
  } catch {
    return null;
  }
}

export function getBrowserWebLocks(): WebLocksLike | null {
  if (typeof navigator === 'undefined') return null;
  const candidate = (navigator as unknown as { locks?: WebLocksLike }).locks;
  if (candidate && typeof candidate.request === 'function') {
    return candidate;
  }
  return null;
}

export function getBrowserIndexedDB(): IDBFactory | null {
  if (typeof globalThis === 'undefined') return null;
  try {
    const candidate = (globalThis as unknown as { indexedDB?: IDBFactory }).indexedDB;
    if (candidate && typeof candidate.open === 'function') {
      return candidate;
    }
    return null;
  } catch {
    return null;
  }
}

export function isValidScope(scope: BatchFetchScope | null | undefined): scope is BatchFetchScope {
  if (!scope || typeof scope !== 'object') return false;
  return (
    Number.isSafeInteger(scope.workspaceId) &&
    scope.workspaceId > 0 &&
    Number.isSafeInteger(scope.userId) &&
    scope.userId > 0 &&
    typeof scope.marketplace === 'string' &&
    scope.marketplace.trim().length > 0 &&
    typeof scope.researchId === 'string' &&
    scope.researchId.trim().length > 0
  );
}

export function normalizeScope(scope: BatchFetchScope): BatchFetchScope {
  return {
    workspaceId: scope.workspaceId,
    userId: scope.userId,
    marketplace: scope.marketplace.trim().toUpperCase(),
    researchId: scope.researchId.trim()
  };
}

export function buildBatchFetchScopeKey(scope: BatchFetchScope): string {
  const norm = normalizeScope(scope);
  return `ws:${norm.workspaceId}:u:${norm.userId}:m:${encodeURIComponent(norm.marketplace)}:r:${encodeURIComponent(norm.researchId)}`;
}

export function getBatchFetchStorageKey(scope: BatchFetchScope): string {
  return `${BATCH_FETCH_STORAGE_PREFIX}${buildBatchFetchScopeKey(scope)}`;
}

export function getBatchFetchLockKey(scope: BatchFetchScope): string {
  return `${BATCH_FETCH_LOCK_PREFIX}${buildBatchFetchScopeKey(scope)}`;
}

export function getBatchFetchWebLockName(scope: BatchFetchScope): string {
  return `${BATCH_FETCH_WEBLOCK_PREFIX}${buildBatchFetchScopeKey(scope)}`;
}

export function getBatchFetchChannelName(scope: BatchFetchScope): string {
  return `${BATCH_FETCH_CHANNEL_PREFIX}${buildBatchFetchScopeKey(scope)}`;
}

export function generateBatchTaskId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  return `bf_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 10)}`;
}

export function countCsvDataRows(raw: string): number {
  const lines = raw
    .replace(/^\uFEFF/, '')
    .split(/\r?\n/)
    .filter((line) => line.trim().length > 0);
  return Math.max(0, lines.length - 1);
}

export function parseCsvFields(line: string): string[] {
  const out: string[] = [];
  let cur = '';
  let inQuotes = false;
  for (let i = 0; i < line.length; i++) {
    const ch = line[i];
    if (inQuotes) {
      if (ch === '"') {
        if (line[i + 1] === '"') {
          cur += '"';
          i++;
        } else {
          inQuotes = false;
        }
      } else {
        cur += ch;
      }
    } else if (ch === '"') {
      inQuotes = true;
    } else if (ch === ',') {
      out.push(cur);
      cur = '';
    } else {
      cur += ch;
    }
  }
  out.push(cur);
  return out;
}

export function mergeProductMonthlyCsvs(csvTexts: string[]): { csvText: string; keptRows: number } {
  // Restored tasks can contain older monthly-only headers. Align each
  // input by name so a profile never shifts into a monthly metric.
  const columns: string[] = [];
  for (const raw of csvTexts) {
    const header = raw.replace(/^\uFEFF/, '').split(/\r?\n/, 1)[0];
    if (!header.trim()) continue;
    for (const name of parseCsvFields(header).map((h) => h.trim().toLowerCase())) {
      if (!columns.includes(name)) columns.push(name);
    }
  }
  let headerLine = '';
  let asinIdx = 0;
  let monthIdx = 1;
  const seenKeys = new Set<string>();
  const keptLines: string[] = [];

  for (const raw of csvTexts) {
    const lines = raw
      .replace(/^\uFEFF/, '')
      .split(/\r?\n/)
      .filter((line) => line.trim().length > 0);
    if (lines.length <= 1) continue;
    const headers = parseCsvFields(lines[0]).map((h) => h.trim().toLowerCase());
    const findIdx = (names: string[], fallback: number) => {
      const idx = headers.findIndex((h) => names.includes(h));
      return idx >= 0 ? idx : fallback;
    };
    const curAsinIdx = findIdx(['asin'], 0);
    const curMonthIdx = findIdx(['stat_month', 'month', '月份'], 1);
    if (!headerLine) {
      headerLine = columns.join(',');
      asinIdx = curAsinIdx;
      monthIdx = curMonthIdx;
    }
    for (let i = 1; i < lines.length; i++) {
      const cols = parseCsvFields(lines[i]);
      const asin = (cols[curAsinIdx] ?? cols[asinIdx] ?? '').trim().toUpperCase();
      const month = (cols[curMonthIdx] ?? cols[monthIdx] ?? '').trim();
      const dedupKey = asin && month ? `${asin}|${month}` : lines[i];
      if (seenKeys.has(dedupKey)) continue;
      seenKeys.add(dedupKey);
      if (lines[0] === headerLine) keptLines.push(lines[i]);
      else
        keptLines.push(
          columns
            .map((name) => {
              const value = cols[headers.indexOf(name)] ?? '';
              return /[",]/.test(value) ? '"' + value.replaceAll('"', '""') + '"' : value;
            })
            .join(',')
        );
    }
  }

  return {
    csvText: headerLine ? [headerLine, ...keptLines].join('\n') : '',
    keptRows: keptLines.length
  };
}

function decodeBase64UrlToUtf8(input: string): string | null {
  try {
    const base64 = input.replace(/-/g, '+').replace(/_/g, '/');
    const padLen = (4 - (base64.length % 4)) % 4;
    const padded = base64 + '='.repeat(padLen);
    if (typeof atob === 'function') {
      return atob(padded);
    }
    if (typeof Buffer !== 'undefined') {
      return Buffer.from(padded, 'base64').toString('utf8');
    }
    return null;
  } catch {
    return null;
  }
}

export function parseConfirmTokenExpiryMs(confirmToken: string, now = Date.now()): number {
  const trimmed = confirmToken.trim();
  const dotIdx = trimmed.indexOf('.');
  if (dotIdx > 0) {
    const decoded = decodeBase64UrlToUtf8(trimmed.slice(0, dotIdx));
    if (decoded) {
      try {
        const parsed = JSON.parse(decoded) as { exp?: unknown };
        if (typeof parsed.exp === 'number' && Number.isFinite(parsed.exp) && parsed.exp > 0) {
          // Leave 15s clock-skew buffer
          return parsed.exp * 1000 - 15_000;
        }
      } catch {
        // fall through to default
      }
    }
  }
  return now + DEFAULT_CONFIRM_TOKEN_TTL_MS;
}

export function isConfirmTokenExpired(
  amazon: Pick<BatchFetchAmazonState, 'confirmToken' | 'confirmTokenExpiresAt'>,
  now = Date.now()
): boolean {
  if (!amazon.confirmToken) return true;
  if (typeof amazon.confirmTokenExpiresAt === 'number') {
    return amazon.confirmTokenExpiresAt <= now;
  }
  return false;
}

export function isConfirmTokenErrorMessage(message: string): boolean {
  return /确认凭证.*(过期|无效|校验失败|不匹配|解析失败)|confirm\s*token/i.test(message);
}

export function isSessionExpiredError(err: unknown): boolean {
  if (!err || typeof err !== 'object') return false;
  const candidate = err as { status?: unknown; message?: unknown; reason?: unknown };
  if (candidate.status === 401) return true;
  if (candidate.reason === 'UNAUTHENTICATED' || candidate.reason === 'SESSION_EXPIRED') {
    return true;
  }
  if (typeof candidate.message === 'string') {
    return /登录已过期|请先登录|sign in required|session expired/i.test(candidate.message);
  }
  return false;
}

export function createBatchFetchTask(
  scope: BatchFetchScope,
  config: BatchFetchTaskConfig,
  subjects: BatchSubjectInput[],
  now = Date.now()
): BatchFetchTaskRecord {
  const normScope = normalizeScope(scope);
  const items: BatchFetchTaskItem[] = subjects.map((subject) => {
    const needAmazon =
      config.fetchAmazon && (!config.missingOnly || isMissingResearchProfile(subject.product));
    const needMonthly =
      config.fetchMonthly && (!config.missingOnly || isMissingBatchSubject(subject));
    return {
      asin: subject.asin.trim().toUpperCase(),
      roleLabel: subject.roleLabel,
      isPrimary: subject.isPrimary,
      amazon: {
        status: needAmazon ? 'pending' : 'skipped',
        filledCount: 0,
        updatedAt: now
      },
      monthly: {
        status: needMonthly ? 'pending' : 'skipped',
        dataRows: 0,
        updatedAt: now
      }
    };
  });

  return {
    version: BATCH_FETCH_SCHEMA_VERSION,
    taskId: generateBatchTaskId(),
    scope: normScope,
    config: {
      fetchAmazon: config.fetchAmazon,
      fetchMonthly: config.fetchMonthly,
      missingOnly: config.missingOnly,
      preset: config.preset,
      ...(config.scopeLabel ? { scopeLabel: config.scopeLabel } : {}),
      ...(config.targetAsins && config.targetAsins.length > 0
        ? { targetAsins: config.targetAsins.map((a) => a.trim().toUpperCase()) }
        : {})
    },
    status: 'running',
    cursor: 0,
    items,
    createdAt: now,
    updatedAt: now,
    expiresAt: now + BATCH_FETCH_TTL_MS
  };
}

export function isAmazonStepFetchComplete(status: AmazonStepStatus): boolean {
  return status !== 'pending' && status !== 'submitting';
}

export function isMonthlyStepFetchComplete(status: MonthlyStepStatus): boolean {
  return status !== 'pending';
}

export function isItemAcquisitionComplete(item: BatchFetchTaskItem): boolean {
  return (
    isAmazonStepFetchComplete(item.amazon.status) && isMonthlyStepFetchComplete(item.monthly.status)
  );
}

export function hasPendingAcquisition(task: BatchFetchTaskRecord): boolean {
  if (task.status === 'cancelled') return false;
  return task.items.some((item) => !isItemAcquisitionComplete(item));
}

export function hasResumableWork(task: BatchFetchTaskRecord): boolean {
  if (task.status === 'cancelled') return false;
  return task.items.some((item) => {
    if (!isItemAcquisitionComplete(item)) return true;
    if (item.amazon.status === 'pending_confirm' || item.amazon.status === 'confirming') {
      return true;
    }
    if (item.monthly.status === 'collected' || item.monthly.status === 'submitting') {
      return true;
    }
    if (item.amazon.status === 'failed' && !item.amazon.resolution) return true;
    if (item.monthly.status === 'failed' && !item.monthly.resolution) return true;
    return false;
  });
}

export function isTaskFullySettled(task: BatchFetchTaskRecord): boolean {
  if (task.status === 'cancelled') return true;
  return !hasResumableWork(task);
}

export function computeTaskStats(task: BatchFetchTaskRecord) {
  let completedCount = 0;
  let successCount = 0;
  let filledTotal = 0;
  let skippedCount = 0;
  let pendingConfirmCount = 0;
  let collectedMonthlyCount = 0;
  let submittingCount = 0;
  let persistedCount = 0;
  let unresolvedFailureCount = 0;

  for (const item of task.items) {
    if (isItemAcquisitionComplete(item)) {
      completedCount += 1;
    }
    if (
      !item.launchDateSaved &&
      item.amazon.status === 'skipped' &&
      item.monthly.status === 'skipped'
    ) {
      skippedCount += 1;
    }
    filledTotal += (item.amazon.filledCount || 0) + Number(Boolean(item.launchDateSaved));
    if (item.amazon.status === 'pending_confirm') pendingConfirmCount += 1;
    if (item.amazon.status === 'confirming' || item.amazon.status === 'submitting') {
      submittingCount += 1;
    }
    if (item.monthly.status === 'collected') collectedMonthlyCount += 1;
    if (item.monthly.status === 'submitting') submittingCount += 1;
    if (
      item.launchDateSaved ||
      item.amazon.status === 'persisted' ||
      item.monthly.status === 'persisted'
    ) {
      persistedCount += 1;
    }
    if (item.amazon.status === 'failed' && !item.amazon.resolution) unresolvedFailureCount += 1;
    if (item.monthly.status === 'failed' && !item.monthly.resolution) unresolvedFailureCount += 1;

    const amazonHasData =
      item.amazon.status === 'persisted' ||
      item.amazon.status === 'pending_confirm' ||
      item.amazon.status === 'confirming';
    const monthlyHasData =
      item.monthly.status === 'collected' ||
      item.monthly.status === 'submitting' ||
      item.monthly.status === 'persisted';
    const hasFailure = item.amazon.status === 'failed' || item.monthly.status === 'failed';
    if (!hasFailure && (item.launchDateSaved || amazonHasData || monthlyHasData)) {
      successCount += 1;
    }
  }

  return {
    totalCount: task.items.length,
    completedCount,
    successCount,
    filledTotal,
    skippedCount,
    pendingConfirmCount,
    collectedMonthlyCount,
    submittingCount,
    persistedCount,
    unresolvedFailureCount
  };
}

/**
 * Reconciles monthly items stuck in `submitting` strictly using server-persisted import batch
 * statuses keyed by `importBatchId`.
 * - ONLY marks `persisted` when the exact batch ID is explicitly confirmed `"committed"` by server.
 * - Reverts to `collected` when server explicitly reports a non-committed preview state.
 * - Keeps `submitting` (requiring explicit manual verification) whenever the batch ID is absent
 *   or server status could not be proven (never guesses from month count or blindly replays).
 */
export function reconcileMonthlySubmittingBatches(
  task: BatchFetchTaskRecord,
  batchStatusById: Record<string, string | null | undefined>,
  now = Date.now()
): {
  task: BatchFetchTaskRecord;
  verifiedAsins: string[];
  revertedAsins: string[];
  unverifiedAsins: string[];
} {
  const verifiedAsins: string[] = [];
  const revertedAsins: string[] = [];
  const unverifiedAsins: string[] = [];
  let changed = false;

  const UNCOMMITTED_SERVER_STATUSES = new Set([
    'preview',
    'previewed',
    'pending',
    'ready',
    'draft',
    'conflict',
    'failed',
    'expired'
  ]);

  const nextItems = task.items.map((item) => {
    if (item.monthly.status !== 'submitting') return item;
    changed = true;
    const batchId = item.monthly.importBatchId?.trim();
    const rawStatus = batchId ? batchStatusById[batchId] : null;
    const normalizedStatus = typeof rawStatus === 'string' ? rawStatus.trim().toLowerCase() : '';

    if (normalizedStatus === 'committed') {
      verifiedAsins.push(item.asin);
      return {
        ...item,
        monthly: {
          ...item.monthly,
          status: 'persisted' as const,
          csvText: undefined,
          importBatchId: undefined,
          csvTruncated: false,
          error: undefined,
          updatedAt: now
        }
      };
    }

    if (normalizedStatus && UNCOMMITTED_SERVER_STATUSES.has(normalizedStatus)) {
      revertedAsins.push(item.asin);
      return {
        ...item,
        monthly: {
          ...item.monthly,
          status: item.monthly.csvText ? ('collected' as const) : ('failed' as const),
          importBatchId: undefined,
          error: item.monthly.csvText
            ? '服务端确认上次导入批次尚未提交，请重新预览并手动确认导入'
            : '服务端确认上次导入批次尚未提交且本地暂存已释放，请重试采集后再导入',
          updatedAt: now
        }
      };
    }

    // Cannot prove whether the server committed this batch — NEVER mark persisted and NEVER auto-replay!
    unverifiedAsins.push(item.asin);
    return {
      ...item,
      monthly: {
        ...item.monthly,
        status: 'submitting' as const,
        error: batchId
          ? `导入批次 ${batchId} 结果未知（暂无法从服务端确认是否已入库），请先核验批次状态或人工核对后再决定是否重新预览`
          : '上次导入提交结果未知（缺少批次编号），请人工核对服务端数据后再决定是否重新预览导入',
        updatedAt: now
      }
    };
  });

  if (!changed) {
    return { task, verifiedAsins, revertedAsins, unverifiedAsins };
  }

  return {
    task: {
      ...task,
      items: nextItems,
      updatedAt: now
    },
    verifiedAsins,
    revertedAsins,
    unverifiedAsins
  };
}

export interface MonthlyVerificationGuard {
  expectedTaskId: string;
  expectedScopeKey: string;
  getCurrentTask: () => BatchFetchTaskRecord | null;
  getCurrentScopeKey: () => string;
  isCancelledOrUnmounted: () => boolean;
}

/**
 * Fetches server import batch statuses for the given batch IDs.
 * Failures for individual batch IDs resolve to `null` (unknown) rather than throwing.
 */
export async function fetchImportBatchStatuses(
  batchIds: string[],
  checkImportBatchStatus?: (batchId: string) => Promise<string | null>
): Promise<Record<string, string | null>> {
  const statusMap: Record<string, string | null> = {};
  if (!checkImportBatchStatus || batchIds.length === 0) return statusMap;
  await Promise.all(
    batchIds.map(async (batchId) => {
      try {
        statusMap[batchId] = await checkImportBatchStatus(batchId);
      } catch {
        statusMap[batchId] = null;
      }
    })
  );
  return statusMap;
}

/**
 * Handles a client-side commit error callback for monthly import without blindly assuming
 * the server failed: queries the persisted `importBatchId` first.
 * - Server explicitly reports `committed` -> `persisted` (clears CSV & batchId)
 * - Server explicitly reports uncommitted (`preview`/`ready`/etc.) -> `collected`
 * - Lookup fails / unknown / missing `batchId` -> keeps `submitting` + `importBatchId` + CSV
 * When `guard` is provided, re-validates taskId, scope, and cancelled/unmounted state AFTER
 * the async lookup and merges onto the latest current task (never overwriting newer progress
 * or reviving a cancelled/replaced task).
 */
export async function resolveMonthlyCommitFailure(params: {
  task: BatchFetchTaskRecord;
  asins: string[];
  errorMessage: string;
  batchIdFallback?: string;
  checkImportBatchStatus?: (batchId: string) => Promise<string | null>;
  guard?: MonthlyVerificationGuard;
  now?: number;
}): Promise<{
  applied: boolean;
  task: BatchFetchTaskRecord;
  verifiedAsins: string[];
  revertedAsins: string[];
  unverifiedAsins: string[];
}> {
  const targetSet = new Set(params.asins.map((a) => a.trim().toUpperCase()));

  const batchIds = Array.from(
    new Set(
      params.task.items
        .filter(
          (item) => targetSet.has(item.asin.toUpperCase()) && item.monthly.status === 'submitting'
        )
        .map((item) => item.monthly.importBatchId || params.batchIdFallback || '')
        .filter((id) => Boolean(id.trim()))
    )
  );

  const statusMap = await fetchImportBatchStatuses(batchIds, params.checkImportBatchStatus);

  // Re-validate task identity, scope, and lifecycle AFTER the async lookup settles
  let baseTask = params.task;
  if (params.guard) {
    if (params.guard.isCancelledOrUnmounted()) {
      return {
        applied: false,
        task: params.task,
        verifiedAsins: [],
        revertedAsins: [],
        unverifiedAsins: []
      };
    }
    if (params.guard.getCurrentScopeKey() !== params.guard.expectedScopeKey) {
      return {
        applied: false,
        task: params.task,
        verifiedAsins: [],
        revertedAsins: [],
        unverifiedAsins: []
      };
    }
    const latest = params.guard.getCurrentTask();
    if (!latest || latest.taskId !== params.guard.expectedTaskId || latest.status === 'cancelled') {
      return {
        applied: false,
        task: params.task,
        verifiedAsins: [],
        revertedAsins: [],
        unverifiedAsins: []
      };
    }
    // Merge onto latest task state so newer progress on other items is never clobbered
    baseTask = latest;
  }

  const now = params.now ?? Date.now();

  const preparedItems = baseTask.items.map((item) => {
    if (!targetSet.has(item.asin.toUpperCase()) || item.monthly.status !== 'submitting') {
      return item;
    }
    const batchId = item.monthly.importBatchId || params.batchIdFallback;
    if (!batchId || batchId === item.monthly.importBatchId) return item;
    return {
      ...item,
      monthly: {
        ...item.monthly,
        importBatchId: batchId,
        updatedAt: now
      }
    };
  });

  // Reconcile only the targeted ASINs so unrelated submitting items are untouched
  const targetOnlyTask: BatchFetchTaskRecord = {
    ...baseTask,
    items: preparedItems.filter((item) => targetSet.has(item.asin.toUpperCase()))
  };
  const reconciled = reconcileMonthlySubmittingBatches(targetOnlyTask, statusMap, now);
  const reconciledByAsin = new Map(
    reconciled.task.items.map((item) => [item.asin.toUpperCase(), item])
  );

  const nextItems = preparedItems.map((item) => {
    const updated = reconciledByAsin.get(item.asin.toUpperCase());
    if (!updated) return item;
    if (updated.monthly.status === 'collected' && params.errorMessage) {
      return {
        ...updated,
        monthly: {
          ...updated.monthly,
          error: params.errorMessage
        }
      };
    }
    if (updated.monthly.status === 'submitting' && params.errorMessage) {
      return {
        ...updated,
        monthly: {
          ...updated.monthly,
          error: `${params.errorMessage}；${updated.monthly.error || '服务端状态待核验'}`
        }
      };
    }
    return updated;
  });

  return {
    applied: true,
    task: {
      ...baseTask,
      items: nextItems,
      updatedAt: now
    },
    verifiedAsins: reconciled.verifiedAsins,
    revertedAsins: reconciled.revertedAsins,
    unverifiedAsins: reconciled.unverifiedAsins
  };
}

function utf8ByteLength(str: string): number {
  if (typeof TextEncoder !== 'undefined') {
    return new TextEncoder().encode(str).byteLength;
  }
  return str.length * 2;
}

export function sanitizeTaskForStorage(
  task: BatchFetchTaskRecord,
  maxBytes = BATCH_FETCH_MAX_TASK_BYTES
): { sanitized: BatchFetchTaskRecord; truncated: boolean } {
  let truncated = false;
  const items: BatchFetchTaskItem[] = task.items.map((item) => {
    const keepAmazonConfirm =
      item.amazon.status === 'pending_confirm' || item.amazon.status === 'confirming';
    const keepMonthlyCsv =
      item.monthly.status === 'collected' || item.monthly.status === 'submitting';

    let csvText = keepMonthlyCsv ? item.monthly.csvText : undefined;
    let csvTruncated = keepMonthlyCsv ? item.monthly.csvTruncated : false;
    if (csvText && utf8ByteLength(csvText) > BATCH_FETCH_MAX_CSV_BYTES_PER_ITEM) {
      csvText = undefined;
      csvTruncated = true;
      truncated = true;
    }

    const amazon: BatchFetchAmazonState = {
      status: item.amazon.status,
      filledCount: item.amazon.filledCount || 0,
      ...(keepAmazonConfirm && item.amazon.confirmToken
        ? {
            confirmToken: item.amazon.confirmToken,
            confirmTokenExpiresAt: item.amazon.confirmTokenExpiresAt
          }
        : {}),
      ...(keepAmazonConfirm && item.amazon.pendingDiffs
        ? {
            pendingDiffs: item.amazon.pendingDiffs.map((d) => ({
              field: d.field,
              label: d.label,
              currentDisplay: d.currentDisplay,
              incomingDisplay: d.incomingDisplay
            }))
          }
        : {}),
      ...(item.amazon.error ? { error: item.amazon.error } : {}),
      ...(item.amazon.redirectedAsin ? { redirectedAsin: item.amazon.redirectedAsin } : {}),
      ...(item.amazon.resolution ? { resolution: item.amazon.resolution } : {}),
      ...(item.amazon.actionError ? { actionError: item.amazon.actionError } : {}),
      ...(item.amazon.noDataReason ? { noDataReason: item.amazon.noDataReason } : {}),
      ...(item.amazon.status === 'confirming' && item.amazon.selectedFieldsInFlight
        ? { selectedFieldsInFlight: item.amazon.selectedFieldsInFlight }
        : {}),
      updatedAt: item.amazon.updatedAt
    };

    const monthly: BatchFetchMonthlyState = {
      status: item.monthly.status,
      dataRows: item.monthly.dataRows || 0,
      ...(csvText ? { csvText } : {}),
      ...(item.monthly.status === 'submitting' && item.monthly.importBatchId
        ? { importBatchId: item.monthly.importBatchId }
        : {}),
      ...(csvTruncated ? { csvTruncated: true } : {}),
      ...(item.monthly.error ? { error: item.monthly.error } : {}),
      ...(item.monthly.resolution ? { resolution: item.monthly.resolution } : {}),
      ...(item.monthly.actionError ? { actionError: item.monthly.actionError } : {}),
      ...(item.monthly.noDataReason ? { noDataReason: item.monthly.noDataReason } : {}),
      updatedAt: item.monthly.updatedAt
    };

    return {
      asin: item.asin,
      roleLabel: item.roleLabel,
      isPrimary: item.isPrimary,
      ...(item.launchDateSaved ? { launchDateSaved: true } : {}),
      amazon,
      monthly
    };
  });

  const sanitized: BatchFetchTaskRecord = {
    version: BATCH_FETCH_SCHEMA_VERSION,
    taskId: task.taskId,
    scope: normalizeScope(task.scope),
    config: {
      fetchAmazon: task.config.fetchAmazon,
      fetchMonthly: task.config.fetchMonthly,
      missingOnly: task.config.missingOnly,
      preset: task.config.preset,
      ...(task.config.scopeLabel ? { scopeLabel: task.config.scopeLabel } : {}),
      ...(task.config.targetAsins ? { targetAsins: task.config.targetAsins } : {})
    },
    status: task.status,
    cursor: Math.max(0, Math.min(Math.trunc(task.cursor), items.length)),
    ...(task.pauseReason ? { pauseReason: task.pauseReason } : {}),
    ...(task.pauseActionUrl ? { pauseActionUrl: task.pauseActionUrl } : {}),
    ...(task.status === 'paused' &&
    task.skippableMonthlyAsin === items[task.cursor]?.asin &&
    items[task.cursor]?.monthly.status === 'pending'
      ? { skippableMonthlyAsin: task.skippableMonthlyAsin }
      : {}),
    items,
    createdAt: task.createdAt,
    updatedAt: task.updatedAt,
    expiresAt: task.expiresAt
  };

  // If total payload still exceeds maxBytes, evict largest csvText payloads until within budget
  while (utf8ByteLength(JSON.stringify(sanitized)) > maxBytes) {
    let largestIdx = -1;
    let largestLen = 0;
    for (let i = 0; i < sanitized.items.length; i++) {
      const text = sanitized.items[i].monthly.csvText;
      if (text && text.length > largestLen) {
        largestLen = text.length;
        largestIdx = i;
      }
    }
    if (largestIdx < 0) break;
    sanitized.items[largestIdx].monthly.csvText = undefined;
    sanitized.items[largestIdx].monthly.csvTruncated = true;
    truncated = true;
  }

  return { sanitized, truncated };
}

const VALID_AMAZON_STATUSES = new Set<AmazonStepStatus>([
  'pending',
  'skipped',
  'submitting',
  'pending_confirm',
  'confirming',
  'persisted',
  'no_data',
  'failed',
  'cancelled'
]);

const VALID_MONTHLY_STATUSES = new Set<MonthlyStepStatus>([
  'pending',
  'skipped',
  'collected',
  'submitting',
  'persisted',
  'no_data',
  'failed',
  'cancelled'
]);

const VALID_TASK_STATUSES = new Set<BatchFetchTaskStatus>([
  'running',
  'paused',
  'done',
  'cancelled'
]);

const VALID_PRESETS = new Set(['all', 'monthly', 'missing']);
const VALID_RESOLUTIONS = new Set<FailureResolution>(['removed', 'replaced', 'kept']);

function isNonNegativeSafeInt(val: unknown): val is number {
  return typeof val === 'number' && Number.isSafeInteger(val) && val >= 0;
}

function isFiniteNumber(val: unknown): val is number {
  return typeof val === 'number' && Number.isFinite(val);
}

function isOptionalString(val: unknown): val is string | undefined {
  return val === undefined || typeof val === 'string';
}

function isOptionalStringArray(val: unknown): val is string[] | undefined {
  return val === undefined || (Array.isArray(val) && val.every((x) => typeof x === 'string'));
}

function isValidPendingDiff(d: unknown): d is ResearchAmazonFieldDiff {
  if (!d || typeof d !== 'object') return false;
  const obj = d as Record<string, unknown>;
  return (
    typeof obj.field === 'string' &&
    obj.field.length > 0 &&
    typeof obj.label === 'string' &&
    typeof obj.currentDisplay === 'string' &&
    typeof obj.incomingDisplay === 'string'
  );
}

function isValidAmazonState(val: unknown): val is BatchFetchAmazonState {
  if (!val || typeof val !== 'object') return false;
  const a = val as Record<string, unknown>;
  if (!VALID_AMAZON_STATUSES.has(a.status as AmazonStepStatus)) return false;
  if (!isNonNegativeSafeInt(a.filledCount)) return false;
  if (!isFiniteNumber(a.updatedAt)) return false;
  if (!isOptionalString(a.confirmToken)) return false;
  if (a.confirmTokenExpiresAt !== undefined && !isFiniteNumber(a.confirmTokenExpiresAt)) {
    return false;
  }
  if (
    a.pendingDiffs !== undefined &&
    (!Array.isArray(a.pendingDiffs) || !a.pendingDiffs.every(isValidPendingDiff))
  ) {
    return false;
  }
  if (!isOptionalString(a.error)) return false;
  if (!isOptionalString(a.redirectedAsin)) return false;
  if (a.resolution !== undefined && !VALID_RESOLUTIONS.has(a.resolution as FailureResolution)) {
    return false;
  }
  if (!isOptionalString(a.actionError)) return false;
  if (!isOptionalString(a.noDataReason)) return false;
  if (!isOptionalStringArray(a.selectedFieldsInFlight)) return false;
  return true;
}

function isValidMonthlyState(val: unknown): val is BatchFetchMonthlyState {
  if (!val || typeof val !== 'object') return false;
  const m = val as Record<string, unknown>;
  if (!VALID_MONTHLY_STATUSES.has(m.status as MonthlyStepStatus)) return false;
  if (!isNonNegativeSafeInt(m.dataRows)) return false;
  if (!isFiniteNumber(m.updatedAt)) return false;
  if (!isOptionalString(m.csvText)) return false;
  if (
    m.importBatchId !== undefined &&
    (typeof m.importBatchId !== 'string' || !m.importBatchId.trim())
  ) {
    return false;
  }
  if (m.csvTruncated !== undefined && typeof m.csvTruncated !== 'boolean') return false;
  if (!isOptionalString(m.error)) return false;
  if (m.resolution !== undefined && !VALID_RESOLUTIONS.has(m.resolution as FailureResolution)) {
    return false;
  }
  if (!isOptionalString(m.actionError)) return false;
  if (!isOptionalString(m.noDataReason)) return false;
  return true;
}

function isValidConfig(val: unknown): val is BatchFetchTaskConfig {
  if (!val || typeof val !== 'object') return false;
  const c = val as Record<string, unknown>;
  if (typeof c.fetchAmazon !== 'boolean') return false;
  if (typeof c.fetchMonthly !== 'boolean') return false;
  if (typeof c.missingOnly !== 'boolean') return false;
  if (typeof c.preset !== 'string' || !VALID_PRESETS.has(c.preset)) return false;
  if (!isOptionalString(c.scopeLabel)) return false;
  if (!isOptionalStringArray(c.targetAsins)) return false;
  return true;
}

function parseAndValidateTask(
  raw: string,
  expectedScope: BatchFetchScope,
  now: number
): BatchFetchTaskRecord | null {
  try {
    const parsed = JSON.parse(raw) as Partial<BatchFetchTaskRecord>;
    if (!parsed || typeof parsed !== 'object') return null;
    if (parsed.version !== BATCH_FETCH_SCHEMA_VERSION) return null;
    if (typeof parsed.taskId !== 'string' || !parsed.taskId.trim()) return null;
    if (!parsed.scope || !isValidScope(parsed.scope)) return null;

    const normExpected = normalizeScope(expectedScope);
    const normActual = normalizeScope(parsed.scope);
    if (
      normActual.workspaceId !== normExpected.workspaceId ||
      normActual.userId !== normExpected.userId ||
      normActual.marketplace !== normExpected.marketplace ||
      normActual.researchId !== normExpected.researchId
    ) {
      return null;
    }

    if (!isFiniteNumber(parsed.createdAt) || !isFiniteNumber(parsed.updatedAt)) return null;
    if (!isFiniteNumber(parsed.expiresAt) || parsed.expiresAt <= now) return null;
    if (!parsed.status || !VALID_TASK_STATUSES.has(parsed.status)) return null;
    if (parsed.status === 'cancelled') return null;
    if (!isValidConfig(parsed.config)) return null;
    if (!isOptionalString(parsed.pauseReason)) return null;
    if (
      parsed.pauseActionUrl !== undefined &&
      (typeof parsed.pauseActionUrl !== 'string' ||
        (parsed.pauseActionUrl.length > 0 && !/^https?:\/\//i.test(parsed.pauseActionUrl)))
    ) {
      return null;
    }
    if (!Array.isArray(parsed.items)) return null;
    if (!isNonNegativeSafeInt(parsed.cursor) || parsed.cursor > parsed.items.length) return null;

    for (const item of parsed.items) {
      if (!item || typeof item !== 'object') return null;
      if (typeof item.asin !== 'string' || !item.asin.trim()) return null;
      if (typeof item.roleLabel !== 'string') return null;
      if (typeof item.isPrimary !== 'boolean') return null;
      if (item.launchDateSaved !== undefined && typeof item.launchDateSaved !== 'boolean')
        return null;
      if (!isValidAmazonState(item.amazon)) return null;
      if (!isValidMonthlyState(item.monthly)) return null;
    }

    return parsed as BatchFetchTaskRecord;
  } catch {
    return null;
  }
}

export function loadBatchFetchTask(
  scope: BatchFetchScope,
  storage: StorageLike | null = getBrowserStorage(),
  now = Date.now()
): BatchFetchTaskRecord | null {
  if (!storage || !isValidScope(scope)) return null;
  const key = getBatchFetchStorageKey(scope);
  try {
    const raw = storage.getItem(key);
    if (!raw) return null;
    const validated = parseAndValidateTask(raw, scope, now);
    if (!validated) {
      storage.removeItem(key);
      return null;
    }
    return validated;
  } catch {
    return null;
  }
}

export function deleteBatchFetchTask(
  scope: BatchFetchScope,
  storage: StorageLike | null = getBrowserStorage()
): void {
  if (!storage || !isValidScope(scope)) return;
  try {
    storage.removeItem(getBatchFetchStorageKey(scope));
  } catch {
    // ignore storage errors
  }
}

export function saveBatchFetchTask(
  task: BatchFetchTaskRecord,
  storage: StorageLike | null = getBrowserStorage(),
  now = Date.now()
): { saved: boolean; truncated: boolean; error?: string } {
  if (!storage || !isValidScope(task.scope)) {
    return { saved: false, truncated: false, error: '当前环境不支持本地持久化' };
  }
  const key = getBatchFetchStorageKey(task.scope);
  if (task.status === 'cancelled') {
    deleteBatchFetchTask(task.scope, storage);
    return { saved: true, truncated: false };
  }
  const updated: BatchFetchTaskRecord = {
    ...task,
    updatedAt: now,
    expiresAt: now + BATCH_FETCH_TTL_MS
  };
  const { sanitized, truncated } = sanitizeTaskForStorage(updated);
  const serialized = JSON.stringify(sanitized);

  try {
    storage.setItem(key, serialized);
    return { saved: true, truncated };
  } catch {
    purgeForeignOrExpiredBatchFetchTasks(
      { workspaceId: task.scope.workspaceId, userId: task.scope.userId },
      storage,
      now
    );
    try {
      storage.setItem(key, serialized);
      return { saved: true, truncated };
    } catch {
      const minimal = sanitizeTaskForStorage(updated, 64_000).sanitized;
      for (const item of minimal.items) {
        if (item.monthly.csvText) {
          item.monthly.csvText = undefined;
          item.monthly.csvTruncated = true;
        }
      }
      try {
        storage.setItem(key, JSON.stringify(minimal));
        return { saved: true, truncated: true };
      } catch (err) {
        return {
          saved: false,
          truncated: true,
          error: err instanceof Error ? err.message : '浏览器本地存储空间不足'
        };
      }
    }
  }
}

export function purgeForeignOrExpiredBatchFetchTasks(
  currentIdentity: { workspaceId: number; userId: number },
  storage: StorageLike | null = getBrowserStorage(),
  now = Date.now()
): number {
  if (!storage) return 0;
  const keysToRemove: string[] = [];
  try {
    for (let i = 0; i < storage.length; i++) {
      const key = storage.key(i);
      if (!key) continue;
      if (!key.startsWith(BATCH_FETCH_STORAGE_PREFIX) && !key.startsWith(BATCH_FETCH_LOCK_PREFIX)) {
        continue;
      }
      const raw = storage.getItem(key);
      if (!raw) {
        keysToRemove.push(key);
        continue;
      }
      try {
        const parsed = JSON.parse(raw) as {
          version?: unknown;
          expiresAt?: unknown;
          status?: unknown;
          scope?: Partial<BatchFetchScope>;
        };
        const isExpired = typeof parsed.expiresAt !== 'number' || parsed.expiresAt <= now;
        const isBadVersion = parsed.version !== BATCH_FETCH_SCHEMA_VERSION;
        const isCancelled = parsed.status === 'cancelled';
        const isForeign =
          !parsed.scope ||
          parsed.scope.workspaceId !== currentIdentity.workspaceId ||
          parsed.scope.userId !== currentIdentity.userId;
        if (isExpired || isBadVersion || isCancelled || isForeign) {
          keysToRemove.push(key);
        }
      } catch {
        keysToRemove.push(key);
      }
    }
    for (const key of keysToRemove) {
      storage.removeItem(key);
    }
  } catch {
    // ignore storage errors
  }
  return keysToRemove.length;
}

export function clearAllBatchFetchStorage(
  storage: StorageLike | null = getBrowserStorage()
): number {
  if (!storage) return 0;
  const keysToRemove: string[] = [];
  try {
    for (let i = 0; i < storage.length; i++) {
      const key = storage.key(i);
      if (
        key &&
        (key.startsWith(BATCH_FETCH_STORAGE_PREFIX) || key.startsWith(BATCH_FETCH_LOCK_PREFIX))
      ) {
        keysToRemove.push(key);
      }
    }
    for (const key of keysToRemove) {
      storage.removeItem(key);
    }
  } catch {
    // ignore storage errors
  }
  return keysToRemove.length;
}

export function getBatchFetchLock(
  scope: BatchFetchScope,
  storage: StorageLike | null = getBrowserStorage(),
  now = Date.now()
): BatchFetchTabLock | null {
  if (!storage || !isValidScope(scope)) return null;
  const key = getBatchFetchLockKey(scope);
  try {
    const raw = storage.getItem(key);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<BatchFetchTabLock>;
    if (
      !parsed ||
      parsed.version !== BATCH_FETCH_SCHEMA_VERSION ||
      typeof parsed.tabId !== 'string' ||
      !parsed.tabId ||
      typeof parsed.expiresAt !== 'number' ||
      parsed.expiresAt <= now
    ) {
      storage.removeItem(key);
      return null;
    }
    return parsed as BatchFetchTabLock;
  } catch {
    try {
      storage.removeItem(key);
    } catch {
      // ignore
    }
    return null;
  }
}

function writeStorageLease(
  scope: BatchFetchScope,
  tabId: string,
  taskId: string,
  storage: StorageLike | null,
  now: number
): void {
  if (!storage || !isValidScope(scope)) return;
  const existing = getBatchFetchLock(scope, storage, now);
  const nextLock: BatchFetchTabLock = {
    version: BATCH_FETCH_SCHEMA_VERSION,
    tabId,
    taskId,
    scope: normalizeScope(scope),
    acquiredAt: existing?.tabId === tabId ? existing.acquiredAt : now,
    heartbeatAt: now,
    expiresAt: now + BATCH_FETCH_LOCK_TTL_MS
  };
  try {
    storage.setItem(getBatchFetchLockKey(scope), JSON.stringify(nextLock));
  } catch {
    // ignore storage errors when Web Lock already guarantees exclusivity
  }
}

export function releaseBatchFetchLock(
  scope: BatchFetchScope,
  tabId: string,
  storage: StorageLike | null = getBrowserStorage()
): void {
  if (!storage || !isValidScope(scope)) return;
  const key = getBatchFetchLockKey(scope);
  try {
    const raw = storage.getItem(key);
    if (!raw) return;
    const parsed = JSON.parse(raw) as Partial<BatchFetchTabLock>;
    if (parsed.tabId === tabId) {
      storage.removeItem(key);
    }
  } catch {
    // ignore
  }
}

interface IndexedDbLockRecord extends BatchFetchTabLock {
  key: string;
}

function openBatchLockDb(idb: IDBFactory): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    let req: IDBOpenDBRequest;
    try {
      req = idb.open(BATCH_FETCH_IDB_NAME, 1);
    } catch (err) {
      reject(err);
      return;
    }
    req.addEventListener('upgradeneeded', () => {
      const db = req.result;
      if (!db.objectStoreNames.contains(BATCH_FETCH_IDB_STORE)) {
        db.createObjectStore(BATCH_FETCH_IDB_STORE, { keyPath: 'key' });
      }
    });
    req.addEventListener('success', () => resolve(req.result));
    req.addEventListener('error', () => reject(req.error || new Error('IndexedDB open failed')));
    req.addEventListener('blocked', () => reject(new Error('IndexedDB open blocked')));
  });
}

async function runIdbLockTransaction<T>(
  idb: IDBFactory,
  mode: IDBTransactionMode,
  fn: (store: IDBObjectStore) => Promise<T>
): Promise<T> {
  const db = await openBatchLockDb(idb);
  try {
    return await new Promise<T>((resolve, reject) => {
      const tx = db.transaction(BATCH_FETCH_IDB_STORE, mode);
      const store = tx.objectStore(BATCH_FETCH_IDB_STORE);
      let resultValue: T;
      let hasResult = false;
      tx.addEventListener('complete', () => {
        if (hasResult) resolve(resultValue);
      });
      tx.addEventListener('error', () =>
        reject(tx.error || new Error('IndexedDB transaction failed'))
      );
      tx.addEventListener('abort', () =>
        reject(tx.error || new Error('IndexedDB transaction aborted'))
      );
      fn(store)
        .then((val) => {
          resultValue = val;
          hasResult = true;
        })
        .catch((err) => {
          try {
            tx.abort();
          } catch {
            // ignore abort error
          }
          reject(err);
        });
    });
  } finally {
    db.close();
  }
}

function idbRequest<T>(req: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    req.addEventListener('success', () => resolve(req.result));
    req.addEventListener('error', () => reject(req.error || new Error('IndexedDB request failed')));
  });
}

async function idbGetActiveLock(
  idb: IDBFactory,
  scope: BatchFetchScope,
  now: number
): Promise<IndexedDbLockRecord | null> {
  const key = getBatchFetchLockKey(scope);
  return runIdbLockTransaction(idb, 'readonly', async (store) => {
    const rec = (await idbRequest(store.get(key))) as IndexedDbLockRecord | undefined;
    if (
      !rec ||
      rec.version !== BATCH_FETCH_SCHEMA_VERSION ||
      typeof rec.tabId !== 'string' ||
      !rec.tabId ||
      typeof rec.expiresAt !== 'number' ||
      rec.expiresAt <= now
    ) {
      return null;
    }
    return rec;
  });
}

async function idbTryAcquireLock(
  idb: IDBFactory,
  scope: BatchFetchScope,
  tabId: string,
  taskId: string,
  now: number
): Promise<boolean> {
  const key = getBatchFetchLockKey(scope);
  return runIdbLockTransaction(idb, 'readwrite', async (store) => {
    const existing = (await idbRequest(store.get(key))) as IndexedDbLockRecord | undefined;
    if (
      existing &&
      existing.version === BATCH_FETCH_SCHEMA_VERSION &&
      existing.tabId !== tabId &&
      typeof existing.expiresAt === 'number' &&
      existing.expiresAt > now
    ) {
      return false;
    }
    const nextRec: IndexedDbLockRecord = {
      key,
      version: BATCH_FETCH_SCHEMA_VERSION,
      tabId,
      taskId,
      scope: normalizeScope(scope),
      acquiredAt: existing?.tabId === tabId ? existing.acquiredAt : now,
      heartbeatAt: now,
      expiresAt: now + BATCH_FETCH_LOCK_TTL_MS
    };
    await idbRequest(store.put(nextRec));
    return true;
  });
}

async function idbRenewOwnedLock(
  idb: IDBFactory,
  scope: BatchFetchScope,
  tabId: string,
  taskId: string,
  now: number
): Promise<boolean> {
  const key = getBatchFetchLockKey(scope);
  return runIdbLockTransaction(idb, 'readwrite', async (store) => {
    const existing = (await idbRequest(store.get(key))) as IndexedDbLockRecord | undefined;
    if (!existing || existing.tabId !== tabId || existing.expiresAt <= now) {
      return false;
    }
    const nextRec: IndexedDbLockRecord = {
      ...existing,
      taskId,
      heartbeatAt: now,
      expiresAt: now + BATCH_FETCH_LOCK_TTL_MS
    };
    await idbRequest(store.put(nextRec));
    return true;
  });
}

async function idbReleaseOwnedLock(
  idb: IDBFactory,
  scope: BatchFetchScope,
  tabId: string
): Promise<void> {
  const key = getBatchFetchLockKey(scope);
  await runIdbLockTransaction(idb, 'readwrite', async (store) => {
    const existing = (await idbRequest(store.get(key))) as IndexedDbLockRecord | undefined;
    if (existing && existing.tabId === tabId) {
      await idbRequest(store.delete(key));
    }
  });
}

/**
 * Checks whether another tab currently holds the exclusive lock for this scope,
 * checking Web Locks API (`navigator.locks.query`), IndexedDB lock store, and `localStorage` lease.
 */
export async function isBatchFetchLockedByOtherTab(
  scope: BatchFetchScope,
  tabId: string,
  options?: {
    storage?: StorageLike | null;
    webLocks?: WebLocksLike | null;
    indexedDB?: IDBFactory | null;
    ownLockActive?: boolean;
    now?: number;
  }
): Promise<boolean> {
  if (!isValidScope(scope)) return false;
  if (options?.ownLockActive) return false;
  const storage = options?.storage !== undefined ? options.storage : getBrowserStorage();
  const webLocks = options?.webLocks !== undefined ? options.webLocks : getBrowserWebLocks();
  const idb = options?.indexedDB !== undefined ? options.indexedDB : getBrowserIndexedDB();
  const now = options?.now ?? Date.now();

  if (webLocks && typeof webLocks.query === 'function') {
    try {
      const state = await webLocks.query();
      const lockName = getBatchFetchWebLockName(scope);
      if ((state.held || []).some((entry) => entry.name === lockName)) {
        return true;
      }
    } catch {
      // fall through
    }
  }

  if (idb) {
    try {
      const active = await idbGetActiveLock(idb, scope, now);
      if (active && active.tabId !== tabId) return true;
    } catch {
      // fall through
    }
  }

  const lease = getBatchFetchLock(scope, storage, now);
  return Boolean(lease && lease.tabId !== tabId);
}

/**
 * Acquires an exclusive cross-tab lock for `scope` with strict fail-closed semantics:
 * 1. Primary (HTTPS / localhost): Web Locks API (`navigator.locks.request` with `ifAvailable: true`),
 *    which is engine-atomic and auto-releases on crash/refresh.
 * 2. Fallback (HTTP / non-secure contexts where `navigator.locks` is absent): IndexedDB `readwrite`
 *    serialized transaction lease, atomic across all tabs in the same origin, verified on renew.
 * 3. Fail-closed: if neither Web Locks nor IndexedDB is available (or fails), returns
 *    `{ acquired: false, reason: 'LOCK_UNAVAILABLE' }` — NEVER silently grants `acquired: true`.
 */
export async function acquireExclusiveBatchFetchLock(
  scope: BatchFetchScope,
  tabId: string,
  taskId: string,
  options?: {
    storage?: StorageLike | null;
    webLocks?: WebLocksLike | null;
    indexedDB?: IDBFactory | null;
    now?: number;
  }
): Promise<AcquireLockResult> {
  if (!isValidScope(scope)) {
    return { acquired: false, reason: 'LOCK_UNAVAILABLE' };
  }

  const storage = options?.storage !== undefined ? options.storage : getBrowserStorage();
  const webLocks = options?.webLocks !== undefined ? options.webLocks : getBrowserWebLocks();
  const idb = options?.indexedDB !== undefined ? options.indexedDB : getBrowserIndexedDB();
  const now = options?.now ?? Date.now();

  if (webLocks) {
    const lockName = getBatchFetchWebLockName(scope);
    return new Promise<AcquireLockResult>((resolve) => {
      let settled = false;
      let releaseWebLock: (() => void) | null = null;
      let released = false;

      void webLocks
        .request(lockName, { mode: 'exclusive', ifAvailable: true }, (lock) => {
          if (!lock) {
            if (!settled) {
              settled = true;
              resolve({ acquired: false, reason: 'LOCKED_BY_OTHER_TAB' });
            }
            return;
          }

          writeStorageLease(scope, tabId, taskId, storage, now);

          return new Promise<void>((holdResolve) => {
            releaseWebLock = () => {
              if (released) return;
              released = true;
              releaseBatchFetchLock(scope, tabId, storage);
              holdResolve();
            };

            const handle: BatchFetchLockHandle = {
              mechanism: 'web-locks',
              renew: async (renewNow = Date.now()) => {
                if (released) return false;
                writeStorageLease(scope, tabId, taskId, storage, renewNow);
                return true;
              },
              release: async () => {
                releaseWebLock?.();
              }
            };

            if (!settled) {
              settled = true;
              resolve({ acquired: true, handle });
            }
          });
        })
        .catch(() => {
          if (!settled) {
            settled = true;
            resolve({ acquired: false, reason: 'LOCK_UNAVAILABLE' });
          }
        });
    });
  }

  // Fallback for HTTP / non-secure contexts: atomic IndexedDB readwrite transaction lease
  if (idb) {
    try {
      const acquired = await idbTryAcquireLock(idb, scope, tabId, taskId, now);
      if (!acquired) {
        return { acquired: false, reason: 'LOCKED_BY_OTHER_TAB' };
      }
      writeStorageLease(scope, tabId, taskId, storage, now);

      let released = false;
      const handle: BatchFetchLockHandle = {
        mechanism: 'indexeddb-tx',
        renew: async (renewNow = Date.now()) => {
          if (released) return false;
          try {
            const ok = await idbRenewOwnedLock(idb, scope, tabId, taskId, renewNow);
            if (ok) {
              writeStorageLease(scope, tabId, taskId, storage, renewNow);
            }
            return ok;
          } catch {
            return false;
          }
        },
        release: async () => {
          if (released) return;
          released = true;
          releaseBatchFetchLock(scope, tabId, storage);
          try {
            await idbReleaseOwnedLock(idb, scope, tabId);
          } catch {
            // ignore cleanup errors
          }
        }
      };
      return { acquired: true, handle };
    } catch {
      return { acquired: false, reason: 'LOCK_UNAVAILABLE' };
    }
  }

  // Fail closed when neither Web Locks nor IndexedDB is available
  return { acquired: false, reason: 'LOCK_UNAVAILABLE' };
}
