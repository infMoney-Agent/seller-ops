import { ExtensionBridgeError } from '../src/lib/extension-bridge.ts';
import {
  monthlyFailureKind,
  createMonthlyStreak,
  fetchWithMonthlyRetry,
  skipPausedMonthly
} from '../src/features/research/monthly-queue.ts';
import { describe, expect, test } from './_test-compat.mjs';
import {
  BATCH_FETCH_LOCK_TTL_MS,
  BATCH_FETCH_MAX_TASK_BYTES,
  BATCH_FETCH_SCHEMA_VERSION,
  acquireExclusiveBatchFetchLock,
  buildBatchFetchScopeKey,
  clearAllBatchFetchStorage,
  computeTaskStats,
  createBatchFetchTask,
  deleteBatchFetchTask,
  getBatchFetchStorageKey,
  hasPendingAcquisition,
  hasResumableWork,
  isAmazonStepFetchComplete,
  isBatchFetchLockedByOtherTab,
  isConfirmTokenErrorMessage,
  isConfirmTokenExpired,
  isItemAcquisitionComplete,
  isSessionExpiredError,
  isTaskFullySettled,
  loadBatchFetchTask,
  parseConfirmTokenExpiryMs,
  purgeForeignOrExpiredBatchFetchTasks,
  reconcileMonthlySubmittingBatches,
  resolveMonthlyCommitFailure,
  sanitizeTaskForStorage,
  saveBatchFetchTask
} from '../src/features/research/batch-fetch-store.ts';

function createMemoryStorage(options = {}) {
  const map = new Map();
  let failOnceQuota = Boolean(options.failOnceQuota);
  return {
    get length() {
      return map.size;
    },
    key(index) {
      return Array.from(map.keys())[index] ?? null;
    },
    getItem(key) {
      return map.has(key) ? map.get(key) : null;
    },
    setItem(key, value) {
      if (failOnceQuota) {
        failOnceQuota = false;
        const err = new Error('QuotaExceededError');
        err.name = 'QuotaExceededError';
        throw err;
      }
      map.set(key, String(value));
    },
    removeItem(key) {
      map.delete(key);
    }
  };
}

/**
 * In-memory spec-compliant Web Locks mock with atomic `ifAvailable: true`.
 */
function createMockWebLocks() {
  const held = new Set();
  return {
    async request(name, options, callback) {
      if (options?.ifAvailable && held.has(name)) {
        return callback(null);
      }
      held.add(name);
      try {
        return await callback({ name, mode: options?.mode || 'exclusive' });
      } finally {
        held.delete(name);
      }
    },
    async query() {
      return { held: Array.from(held).map((name) => ({ name })) };
    }
  };
}

function makeMockIdbReq(executor) {
  const listeners = new Map();
  const req = {
    result: undefined,
    error: null,
    addEventListener(type, fn) {
      if (!listeners.has(type)) listeners.set(type, []);
      listeners.get(type).push(fn);
    }
  };
  const emit = (type) => {
    for (const fn of listeners.get(type) || []) fn();
  };
  executor(
    (val) => {
      req.result = val;
      emit('success');
    },
    (err) => {
      req.error = err;
      emit('error');
    }
  );
  return req;
}

/**
 * In-memory IndexedDB mock that strictly serializes `readwrite` transactions
 * (mirroring W3C IndexedDB transaction isolation across browser tabs).
 */
function createSerializedMockIndexedDB(options = {}) {
  const stores = new Map();
  let rwChain = Promise.resolve();

  return {
    open(_name, _version) {
      if (options.failOpen) {
        throw new Error('SecurityError: IndexedDB disabled');
      }
      const openListeners = new Map();
      const emitOpen = (type) => {
        for (const fn of openListeners.get(type) || []) fn();
      };
      const openReq = {
        result: null,
        error: null,
        addEventListener(type, fn) {
          if (!openListeners.has(type)) openListeners.set(type, []);
          openListeners.get(type).push(fn);
        }
      };
      queueMicrotask(() => {
        const db = {
          objectStoreNames: {
            contains(storeName) {
              return stores.has(storeName);
            }
          },
          createObjectStore(storeName) {
            if (!stores.has(storeName)) stores.set(storeName, new Map());
          },
          transaction(storeName, mode) {
            if (!stores.has(storeName)) stores.set(storeName, new Map());
            const storeMap = stores.get(storeName);
            const txListeners = new Map();
            const emitTx = (type) => {
              for (const fn of txListeners.get(type) || []) fn();
            };
            let aborted = false;
            const tx = {
              error: null,
              addEventListener(type, fn) {
                if (!txListeners.has(type)) txListeners.set(type, []);
                txListeners.get(type).push(fn);
              },
              abort() {
                aborted = true;
                emitTx('abort');
              },
              objectStore() {
                return {
                  get(key) {
                    return makeMockIdbReq((resolve) => {
                      queueMicrotask(() => resolve(storeMap.get(key)));
                    });
                  },
                  put(val) {
                    return makeMockIdbReq((resolve) => {
                      queueMicrotask(() => {
                        storeMap.set(val.key, structuredClone(val));
                        resolve(val.key);
                      });
                    });
                  },
                  delete(key) {
                    return makeMockIdbReq((resolve) => {
                      queueMicrotask(() => {
                        storeMap.delete(key);
                        resolve(undefined);
                      });
                    });
                  }
                };
              }
            };

            // Serialize readwrite transactions so concurrent callers run strictly one after another
            if (mode === 'readwrite') {
              let releaseTurn;
              const prev = rwChain;
              rwChain = new Promise((r) => {
                releaseTurn = r;
              });
              const origObjectStore = tx.objectStore.bind(tx);
              tx.objectStore = () => {
                const raw = origObjectStore();
                return {
                  get(key) {
                    return makeMockIdbReq((resolve) => {
                      prev.then(() => {
                        const r = raw.get(key);
                        r.addEventListener('success', () => resolve(r.result));
                      });
                    });
                  },
                  put(val) {
                    return makeMockIdbReq((resolve) => {
                      prev.then(() => {
                        const r = raw.put(val);
                        r.addEventListener('success', () => resolve(r.result));
                      });
                    });
                  },
                  delete(key) {
                    return makeMockIdbReq((resolve) => {
                      prev.then(() => {
                        const r = raw.delete(key);
                        r.addEventListener('success', () => resolve(r.result));
                      });
                    });
                  }
                };
              };
              prev.then(() => {
                setTimeout(() => {
                  if (!aborted) emitTx('complete');
                  releaseTurn();
                }, 0);
              });
            } else {
              setTimeout(() => {
                if (!aborted) emitTx('complete');
              }, 0);
            }
            return tx;
          },
          close() {}
        };
        openReq.result = db;
        emitOpen('upgradeneeded');
        emitOpen('success');
      });
      return openReq;
    }
  };
}

const baseScope = {
  workspaceId: 101,
  userId: 42,
  marketplace: 'US',
  researchId: 'res-9001'
};

function makeSubject(asin, opts = {}) {
  return {
    asin,
    roleLabel: opts.isPrimary ? '主款' : '竞品',
    isPrimary: Boolean(opts.isPrimary),
    product: {
      asin,
      priceMinor: opts.completeProfile ? '1999' : undefined,
      launchDate: opts.completeProfile ? '2025-01-01' : undefined,
      ratingHundredths: opts.completeProfile ? 450 : undefined
    },
    monthlyPointCount: opts.monthlyPointCount ?? 0
  };
}

function makeSignedToken(expUnixSec) {
  const payload = Buffer.from(JSON.stringify({ v: 1, exp: expUnixSec })).toString('base64url');
  return `${payload}.fake_hmac_signature`;
}

describe('batch-fetch-store persistence and resume', () => {
  test('persists partial progress and skips completed steps on resume', () => {
    const storage = createMemoryStorage();
    const now = 1_700_000_000_000;
    const subjects = [
      makeSubject('B000000001', { isPrimary: true }),
      makeSubject('B000000002'),
      makeSubject('B000000003')
    ];

    const task = createBatchFetchTask(
      baseScope,
      { fetchAmazon: true, fetchMonthly: true, missingOnly: false, preset: 'all' },
      subjects,
      now
    );

    task.items[0].amazon = { status: 'persisted', filledCount: 3, updatedAt: now + 100 };
    task.items[0].monthly = {
      status: 'persisted',
      csvText: 'asin,stat_month,sales\nB000000001,2026-01,100',
      dataRows: 1,
      updatedAt: now + 200
    };
    task.items[1].amazon = { status: 'persisted', filledCount: 2, updatedAt: now + 300 };
    task.status = 'paused';
    task.cursor = 1;

    const saveRes = saveBatchFetchTask(task, storage, now + 400);
    expect(saveRes.saved).toBe(true);

    const loaded = loadBatchFetchTask(baseScope, storage, now + 500);
    expect(loaded).not.toBeNull();
    expect(loaded.items[0].amazon.status).toBe('persisted');
    expect(loaded.items[0].monthly.status).toBe('persisted');
    expect(loaded.items[0].monthly.csvText).toBeUndefined();

    expect(isItemAcquisitionComplete(loaded.items[0])).toBe(true);
    expect(isAmazonStepFetchComplete(loaded.items[1].amazon.status)).toBe(true);
    expect(loaded.items[1].monthly.status).toBe('pending');
    expect(isItemAcquisitionComplete(loaded.items[1])).toBe(false);
    expect(loaded.items[2].amazon.status).toBe('pending');
    expect(hasPendingAcquisition(loaded)).toBe(true);
    expect(hasResumableWork(loaded)).toBe(true);
  });

  test('distinguishes collected, pending_confirm, submitting, and persisted states', () => {
    const now = 1_700_000_000_000;
    const task = createBatchFetchTask(
      baseScope,
      { fetchAmazon: true, fetchMonthly: true, missingOnly: false, preset: 'all' },
      [makeSubject('B000000010'), makeSubject('B000000011')],
      now
    );

    task.items[0].amazon = {
      status: 'pending_confirm',
      filledCount: 1,
      confirmToken: makeSignedToken(Math.floor(now / 1000) + 600),
      confirmTokenExpiresAt: now + 585_000,
      pendingDiffs: [
        { field: 'price_minor', label: '售价', currentDisplay: '$19.99', incomingDisplay: '$21.99' }
      ],
      updatedAt: now
    };
    task.items[0].monthly = {
      status: 'collected',
      csvText: 'asin,stat_month,sales\nB000000010,2026-01,50',
      dataRows: 1,
      updatedAt: now
    };
    task.items[1].amazon = { status: 'confirming', filledCount: 0, updatedAt: now };
    task.items[1].monthly = {
      status: 'submitting',
      importBatchId: 'batch-123',
      dataRows: 2,
      updatedAt: now
    };
    task.status = 'done';

    const stats = computeTaskStats(task);
    expect(stats.pendingConfirmCount).toBe(1);
    expect(stats.collectedMonthlyCount).toBe(1);
    expect(stats.submittingCount).toBe(2);
    expect(stats.persistedCount).toBe(0);
    expect(isTaskFullySettled(task)).toBe(false);
    expect(hasResumableWork(task)).toBe(true);
  });

  test('reconciles monthly submitting strictly by server importBatchId without false positives', () => {
    const now = 1_700_000_000_000;
    const csv = 'asin,stat_month,sales\nB000000020,2026-01,100';

    const task = createBatchFetchTask(
      baseScope,
      { fetchAmazon: false, fetchMonthly: true, missingOnly: false, preset: 'monthly' },
      [
        makeSubject('B000000020'),
        makeSubject('B000000021'),
        makeSubject('B000000022'),
        makeSubject('B000000023')
      ],
      now
    );

    // 1. Committed batch -> proven persisted
    task.items[0].monthly = {
      status: 'submitting',
      importBatchId: 'batch-ok',
      csvText: csv,
      dataRows: 1,
      updatedAt: now
    };
    // 2. Preview (uncommitted) batch -> safely reverted to collected
    task.items[1].monthly = {
      status: 'submitting',
      importBatchId: 'batch-preview',
      csvText: csv,
      dataRows: 1,
      updatedAt: now
    };
    // 3. Unknown / failed lookup -> MUST stay submitting (unverified), NEVER marked persisted!
    task.items[2].monthly = {
      status: 'submitting',
      importBatchId: 'batch-unknown',
      csvText: csv,
      dataRows: 1,
      updatedAt: now
    };
    // 4. Missing batchId -> MUST stay submitting (unverified), NEVER marked persisted!
    task.items[3].monthly = {
      status: 'submitting',
      csvText: csv,
      dataRows: 1,
      updatedAt: now
    };

    const reconciled = reconcileMonthlySubmittingBatches(
      task,
      {
        'batch-ok': 'committed',
        'batch-preview': 'preview',
        'batch-unknown': null
      },
      now + 5_000
    );

    expect(reconciled.verifiedAsins).toEqual(['B000000020']);
    expect(reconciled.revertedAsins).toEqual(['B000000021']);
    expect(reconciled.unverifiedAsins).toEqual(['B000000022', 'B000000023']);

    expect(reconciled.task.items[0].monthly.status).toBe('persisted');
    expect(reconciled.task.items[0].monthly.csvText).toBeUndefined();
    expect(reconciled.task.items[0].monthly.importBatchId).toBeUndefined();

    expect(reconciled.task.items[1].monthly.status).toBe('collected');
    expect(reconciled.task.items[1].monthly.csvText).toBe(csv);

    expect(reconciled.task.items[2].monthly.status).toBe('submitting');
    expect(reconciled.task.items[2].monthly.importBatchId).toBe('batch-unknown');
    expect(reconciled.task.items[2].monthly.error).toContain('结果未知');

    expect(reconciled.task.items[3].monthly.status).toBe('submitting');
    expect(reconciled.task.items[3].monthly.error).toContain('缺少批次编号');
  });

  test('onCommitFailed callback verifies importBatchId when server committed but client fetch threw', async () => {
    const storage = createMemoryStorage();
    const now = 1_700_000_000_000;
    const csv = 'asin,stat_month,sales\nB000000025,2026-01,100';

    const makeCollectedTask = () => {
      const t = createBatchFetchTask(
        baseScope,
        { fetchAmazon: false, fetchMonthly: true, missingOnly: false, preset: 'monthly' },
        [makeSubject('B000000025')],
        now
      );
      t.items[0].monthly = {
        status: 'collected',
        csvText: csv,
        dataRows: 1,
        updatedAt: now
      };
      t.status = 'done';
      return t;
    };

    // Simulate ResearchImportDialog.handleCommit -> onSubmitting -> fetch throws -> onCommitFailed
    async function runDialogCommitCallbackFlow({ batchId, serverStatusAfterThrow, throwOnCheck }) {
      let currentTask = makeCollectedTask();
      const checkedBatchIds = [];

      const onSubmitting = (meta) => {
        currentTask = {
          ...currentTask,
          items: currentTask.items.map((item) => ({
            ...item,
            monthly: {
              ...item.monthly,
              status: 'submitting',
              importBatchId: meta?.batchId,
              updatedAt: now + 10
            }
          }))
        };
        saveBatchFetchTask(currentTask, storage, now + 10);
      };

      const onCommitFailed = async (message, meta) => {
        const res = await resolveMonthlyCommitFailure({
          task: currentTask,
          asins: ['B000000025'],
          errorMessage: message,
          batchIdFallback: meta?.batchId,
          checkImportBatchStatus: async (id) => {
            checkedBatchIds.push(id);
            if (throwOnCheck) throw new Error('network timeout');
            return serverStatusAfterThrow;
          },
          now: now + 20
        });
        currentTask = res.task;
        saveBatchFetchTask(currentTask, storage, now + 20);
        return res;
      };

      onSubmitting({ batchId });
      // Client fetch throws (e.g., response dropped after server already committed)
      let failureRes;
      try {
        throw new TypeError('Failed to fetch');
      } catch (err) {
        failureRes = await onCommitFailed(err instanceof Error ? err.message : '提交导入失败', {
          batchId
        });
      }
      return { currentTask, failureRes, checkedBatchIds };
    }

    // Case 1: Server committed, client fetch threw -> MUST verify committed and mark persisted (NOT collected)
    const committedFlow = await runDialogCommitCallbackFlow({
      batchId: 'batch-lost-response',
      serverStatusAfterThrow: 'committed',
      throwOnCheck: false
    });
    expect(committedFlow.checkedBatchIds).toEqual(['batch-lost-response']);
    expect(committedFlow.failureRes.verifiedAsins).toEqual(['B000000025']);
    expect(committedFlow.currentTask.items[0].monthly.status).toBe('persisted');
    expect(committedFlow.currentTask.items[0].monthly.csvText).toBeUndefined();
    expect(committedFlow.currentTask.items[0].monthly.importBatchId).toBeUndefined();

    // Case 2: Server explicitly uncommitted ('preview') -> safely reverts to collected
    const uncommittedFlow = await runDialogCommitCallbackFlow({
      batchId: 'batch-still-preview',
      serverStatusAfterThrow: 'preview',
      throwOnCheck: false
    });
    expect(uncommittedFlow.checkedBatchIds).toEqual(['batch-still-preview']);
    expect(uncommittedFlow.failureRes.revertedAsins).toEqual(['B000000025']);
    expect(uncommittedFlow.currentTask.items[0].monthly.status).toBe('collected');
    expect(uncommittedFlow.currentTask.items[0].monthly.csvText).toBe(csv);
    expect(uncommittedFlow.currentTask.items[0].monthly.error).toContain('Failed to fetch');

    // Case 3: Status lookup also times out -> MUST keep submitting + importBatchId + csvText (never silently collected)
    const timeoutFlow = await runDialogCommitCallbackFlow({
      batchId: 'batch-check-timeout',
      serverStatusAfterThrow: null,
      throwOnCheck: true
    });
    expect(timeoutFlow.checkedBatchIds).toEqual(['batch-check-timeout']);
    expect(timeoutFlow.failureRes.unverifiedAsins).toEqual(['B000000025']);
    expect(timeoutFlow.currentTask.items[0].monthly.status).toBe('submitting');
    expect(timeoutFlow.currentTask.items[0].monthly.importBatchId).toBe('batch-check-timeout');
    expect(timeoutFlow.currentTask.items[0].monthly.csvText).toBe(csv);
    expect(timeoutFlow.currentTask.items[0].monthly.error).toContain('Failed to fetch');
    expect(timeoutFlow.currentTask.items[0].monthly.error).toContain('结果未知');

    // Reloading from storage preserves submitting + batchId + csvText for subsequent verification
    const reloaded = loadBatchFetchTask(baseScope, storage, now + 30);
    expect(reloaded).not.toBeNull();
    expect(reloaded.items[0].monthly.status).toBe('submitting');
    expect(reloaded.items[0].monthly.importBatchId).toBe('batch-check-timeout');
    expect(reloaded.items[0].monthly.csvText).toBe(csv);
  });

  test('deferred async verification never revives cancelled task, overwrites new task, or clobbers newer progress', async () => {
    const storage = createMemoryStorage();
    const now = 1_700_000_000_000;
    const csv = 'asin,stat_month,sales\nB000000026,2026-01,100';
    const scopeKey = buildBatchFetchScopeKey(baseScope);

    const makeTwoItemSubmittingTask = () => {
      const t = createBatchFetchTask(
        baseScope,
        { fetchAmazon: false, fetchMonthly: true, missingOnly: false, preset: 'monthly' },
        [makeSubject('B000000026'), makeSubject('B000000027')],
        now
      );
      t.items[0].monthly = {
        status: 'submitting',
        importBatchId: 'batch-deferred-1',
        csvText: csv,
        dataRows: 1,
        updatedAt: now
      };
      t.items[1].monthly = {
        status: 'collected',
        csvText: 'asin,stat_month,sales\nB000000027,2026-01,80',
        dataRows: 1,
        updatedAt: now
      };
      t.status = 'done';
      return t;
    };

    // 1. Cancel while verification promise is pending -> must NOT revive cancelled task
    {
      let activeTask = makeTwoItemSubmittingTask();
      let cancelled = false;
      saveBatchFetchTask(activeTask, storage, now);

      let resolveDeferred;
      const deferred = new Promise((r) => {
        resolveDeferred = r;
      });

      const pendingCheck = resolveMonthlyCommitFailure({
        task: activeTask,
        asins: ['B000000026'],
        errorMessage: 'Failed to fetch',
        checkImportBatchStatus: () => deferred,
        guard: {
          expectedTaskId: activeTask.taskId,
          expectedScopeKey: scopeKey,
          getCurrentTask: () => activeTask,
          getCurrentScopeKey: () => scopeKey,
          isCancelledOrUnmounted: () => cancelled
        },
        now: now + 50
      });

      // User cancels task while async check is still in-flight
      cancelled = true;
      activeTask = null;
      deleteBatchFetchTask(baseScope, storage);

      resolveDeferred('committed');
      const res = await pendingCheck;
      expect(res.applied).toBe(false);
      if (res.applied) saveBatchFetchTask(res.task, storage, now + 60);
      expect(loadBatchFetchTask(baseScope, storage, now + 70)).toBeNull();
    }

    // 2. Start a new task (different taskId) while old check is pending -> must NOT overwrite new task
    {
      const oldTask = makeTwoItemSubmittingTask();
      let activeTask = oldTask;
      saveBatchFetchTask(activeTask, storage, now);

      let resolveDeferred;
      const deferred = new Promise((r) => {
        resolveDeferred = r;
      });

      const pendingCheck = resolveMonthlyCommitFailure({
        task: oldTask,
        asins: ['B000000026'],
        errorMessage: 'Failed to fetch',
        checkImportBatchStatus: () => deferred,
        guard: {
          expectedTaskId: oldTask.taskId,
          expectedScopeKey: scopeKey,
          getCurrentTask: () => activeTask,
          getCurrentScopeKey: () => scopeKey,
          isCancelledOrUnmounted: () => false
        },
        now: now + 50
      });

      // User starts a brand-new task while old check is in-flight
      const newTask = createBatchFetchTask(
        baseScope,
        { fetchAmazon: true, fetchMonthly: false, missingOnly: false, preset: 'all' },
        [makeSubject('B000000099')],
        now + 10
      );
      activeTask = newTask;
      saveBatchFetchTask(newTask, storage, now + 10);

      resolveDeferred('committed');
      const res = await pendingCheck;
      expect(res.applied).toBe(false);
      const stored = loadBatchFetchTask(baseScope, storage, now + 70);
      expect(stored?.taskId).toBe(newTask.taskId);
      expect(stored?.items[0].asin).toBe('B000000099');
    }

    // 3. Scope changes while check is pending -> must abort writeback
    {
      const oldTask = makeTwoItemSubmittingTask();
      let currentScopeKey = scopeKey;
      let resolveDeferred;
      const deferred = new Promise((r) => {
        resolveDeferred = r;
      });

      const pendingCheck = resolveMonthlyCommitFailure({
        task: oldTask,
        asins: ['B000000026'],
        errorMessage: 'Failed to fetch',
        checkImportBatchStatus: () => deferred,
        guard: {
          expectedTaskId: oldTask.taskId,
          expectedScopeKey: scopeKey,
          getCurrentTask: () => oldTask,
          getCurrentScopeKey: () => currentScopeKey,
          isCancelledOrUnmounted: () => false
        },
        now: now + 50
      });

      currentScopeKey = buildBatchFetchScopeKey({ ...baseScope, researchId: 'res-other' });
      resolveDeferred('committed');
      const res = await pendingCheck;
      expect(res.applied).toBe(false);
    }

    // 4. Same task progresses another item (B000000027) while B000000026 check is pending -> merges onto latest without clobbering
    {
      const initialTask = makeTwoItemSubmittingTask();
      let activeTask = initialTask;

      let resolveDeferred;
      const deferred = new Promise((r) => {
        resolveDeferred = r;
      });

      const pendingCheck = resolveMonthlyCommitFailure({
        task: initialTask,
        asins: ['B000000026'],
        errorMessage: 'Failed to fetch',
        checkImportBatchStatus: () => deferred,
        guard: {
          expectedTaskId: initialTask.taskId,
          expectedScopeKey: scopeKey,
          getCurrentTask: () => activeTask,
          getCurrentScopeKey: () => scopeKey,
          isCancelledOrUnmounted: () => false
        },
        now: now + 50
      });

      // Meanwhile, B000000027 is persisted on the same task
      activeTask = {
        ...activeTask,
        items: activeTask.items.map((item) =>
          item.asin === 'B000000027'
            ? { ...item, monthly: { status: 'persisted', dataRows: 1, updatedAt: now + 20 } }
            : item
        ),
        updatedAt: now + 20
      };

      resolveDeferred('committed');
      const res = await pendingCheck;
      expect(res.applied).toBe(true);
      expect(res.task.items[0].monthly.status).toBe('persisted');
      // Newer progress on B000000027 MUST be preserved!
      expect(res.task.items[1].monthly.status).toBe('persisted');
    }
  });

  test('detects confirm token expiry and session expiration errors', () => {
    const now = 1_700_000_000_000;
    const expiredToken = makeSignedToken(Math.floor(now / 1000) - 30);
    const validToken = makeSignedToken(Math.floor(now / 1000) + 600);

    const expiredMs = parseConfirmTokenExpiryMs(expiredToken, now);
    const validMs = parseConfirmTokenExpiryMs(validToken, now);

    expect(
      isConfirmTokenExpired({ confirmToken: expiredToken, confirmTokenExpiresAt: expiredMs }, now)
    ).toBe(true);
    expect(
      isConfirmTokenExpired({ confirmToken: validToken, confirmTokenExpiresAt: validMs }, now)
    ).toBe(false);
    expect(isConfirmTokenErrorMessage('确认凭证已过期（超过 10 分钟），请重新获取')).toBe(true);
    expect(isConfirmTokenErrorMessage('网络超时')).toBe(false);

    expect(isSessionExpiredError({ status: 401, message: '请求失败' })).toBe(true);
    expect(isSessionExpiredError(new Error('登录已过期，请重新登录。'))).toBe(true);
    expect(isSessionExpiredError(new Error('商品不存在'))).toBe(false);
  });

  test('enforces tenant/user/site/research isolation and logout cleanup', async () => {
    const storage = createMemoryStorage();
    const webLocks = createMockWebLocks();
    const now = 1_700_000_000_000;
    const task = createBatchFetchTask(
      baseScope,
      { fetchAmazon: true, fetchMonthly: false, missingOnly: false, preset: 'all' },
      [makeSubject('B000000030')],
      now
    );
    saveBatchFetchTask(task, storage, now);

    expect(loadBatchFetchTask(baseScope, storage, now + 100)).not.toBeNull();
    expect(loadBatchFetchTask({ ...baseScope, workspaceId: 202 }, storage, now + 100)).toBeNull();
    expect(loadBatchFetchTask({ ...baseScope, userId: 99 }, storage, now + 100)).toBeNull();
    expect(loadBatchFetchTask({ ...baseScope, marketplace: 'DE' }, storage, now + 100)).toBeNull();
    expect(
      loadBatchFetchTask({ ...baseScope, researchId: 'res-9999' }, storage, now + 100)
    ).toBeNull();

    const purged = purgeForeignOrExpiredBatchFetchTasks(
      { workspaceId: 101, userId: 99 },
      storage,
      now + 200
    );
    expect(purged).toBe(1);
    expect(loadBatchFetchTask(baseScope, storage, now + 300)).toBeNull();

    saveBatchFetchTask(task, storage, now + 400);
    const lockRes = await acquireExclusiveBatchFetchLock(baseScope, 'tab-a', task.taskId, {
      storage,
      webLocks,
      now: now + 400
    });
    expect(lockRes.acquired).toBe(true);
    await lockRes.handle?.release();

    const cleared = clearAllBatchFetchStorage(storage);
    expect(cleared).toBe(1);
    expect(storage.length).toBe(0);
  });

  test('atomic cross-tab mutual exclusion via Web Locks API', async () => {
    const storage = createMemoryStorage();
    const webLocks = createMockWebLocks();
    const now = 1_700_000_000_000;

    // Concurrent acquisition from two tabs: strictly one succeeds
    const [resA, resB] = await Promise.all([
      acquireExclusiveBatchFetchLock(baseScope, 'tab-A', 'task-1', { storage, webLocks, now }),
      acquireExclusiveBatchFetchLock(baseScope, 'tab-B', 'task-1', { storage, webLocks, now })
    ]);

    const winners = [resA, resB].filter((r) => r.acquired);
    const losers = [resA, resB].filter((r) => !r.acquired);
    expect(winners.length).toBe(1);
    expect(losers.length).toBe(1);
    expect(winners[0].handle?.mechanism).toBe('web-locks');
    expect(losers[0].reason).toBe('LOCKED_BY_OTHER_TAB');

    expect(await isBatchFetchLockedByOtherTab(baseScope, 'tab-C', { storage, webLocks, now })).toBe(
      true
    );

    // After winner releases, Tab B can acquire
    await winners[0].handle?.release();
    expect(await isBatchFetchLockedByOtherTab(baseScope, 'tab-B', { storage, webLocks, now })).toBe(
      false
    );
    const retry = await acquireExclusiveBatchFetchLock(baseScope, 'tab-B', 'task-1', {
      storage,
      webLocks,
      now
    });
    expect(retry.acquired).toBe(true);
    await retry.handle?.release();
  });

  test('atomic cross-tab mutual exclusion via IndexedDB readwrite fallback when Web Locks is absent (HTTP)', async () => {
    const storage = createMemoryStorage();
    const indexedDB = createSerializedMockIndexedDB();
    const now = 1_700_000_000_000;

    // Simultaneous acquisition without Web Locks: serialized IndexedDB readwrite tx allows strictly 1
    const [resA, resB] = await Promise.all([
      acquireExclusiveBatchFetchLock(baseScope, 'tab-A', 'task-1', {
        storage,
        webLocks: null,
        indexedDB,
        now
      }),
      acquireExclusiveBatchFetchLock(baseScope, 'tab-B', 'task-1', {
        storage,
        webLocks: null,
        indexedDB,
        now
      })
    ]);

    const winners = [resA, resB].filter((r) => r.acquired);
    const losers = [resA, resB].filter((r) => !r.acquired);
    expect(winners.length).toBe(1);
    expect(losers.length).toBe(1);
    expect(winners[0].handle?.mechanism).toBe('indexeddb-tx');
    expect(losers[0].reason).toBe('LOCKED_BY_OTHER_TAB');

    expect(
      await isBatchFetchLockedByOtherTab(baseScope, 'tab-C', {
        storage,
        webLocks: null,
        indexedDB,
        now: now + 1_000
      })
    ).toBe(true);

    // Winner can renew while lease is valid
    expect(await winners[0].handle?.renew(now + 4_000)).toBe(true);

    // After lease expires without renewal, Tab B can acquire and winner's renew fails
    const afterExpiryNow = now + 4_000 + BATCH_FETCH_LOCK_TTL_MS + 100;
    const takeOver = await acquireExclusiveBatchFetchLock(baseScope, 'tab-B', 'task-1', {
      storage,
      webLocks: null,
      indexedDB,
      now: afterExpiryNow
    });
    expect(takeOver.acquired).toBe(true);
    expect(await winners[0].handle?.renew(afterExpiryNow + 100)).toBe(false);

    await takeOver.handle?.release();
    expect(
      await isBatchFetchLockedByOtherTab(baseScope, 'tab-A', {
        storage,
        webLocks: null,
        indexedDB,
        now: afterExpiryNow + 200
      })
    ).toBe(false);
  });

  test('fails closed (never silently acquired=true) when both Web Locks and IndexedDB are unavailable', async () => {
    const storage = createMemoryStorage();
    const now = 1_700_000_000_000;

    // Both missing
    const noLock = await acquireExclusiveBatchFetchLock(baseScope, 'tab-A', 'task-1', {
      storage,
      webLocks: null,
      indexedDB: null,
      now
    });
    expect(noLock.acquired).toBe(false);
    expect(noLock.reason).toBe('LOCK_UNAVAILABLE');

    // IndexedDB throws SecurityError
    const brokenIdb = createSerializedMockIndexedDB({ failOpen: true });
    const failedIdb = await acquireExclusiveBatchFetchLock(baseScope, 'tab-A', 'task-1', {
      storage,
      webLocks: null,
      indexedDB: brokenIdb,
      now
    });
    expect(failedIdb.acquired).toBe(false);
    expect(failedIdb.reason).toBe('LOCK_UNAVAILABLE');
  });

  test('cancelled tasks are removed and never resumed', () => {
    const storage = createMemoryStorage();
    const now = 1_700_000_000_000;
    const task = createBatchFetchTask(
      baseScope,
      { fetchAmazon: true, fetchMonthly: true, missingOnly: false, preset: 'all' },
      [makeSubject('B000000040')],
      now
    );
    saveBatchFetchTask(task, storage, now);
    expect(loadBatchFetchTask(baseScope, storage, now + 100)).not.toBeNull();

    task.status = 'cancelled';
    saveBatchFetchTask(task, storage, now + 200);
    expect(loadBatchFetchTask(baseScope, storage, now + 300)).toBeNull();

    storage.setItem(getBatchFetchStorageKey(baseScope), JSON.stringify(task));
    expect(loadBatchFetchTask(baseScope, storage, now + 400)).toBeNull();
    expect(storage.getItem(getBatchFetchStorageKey(baseScope))).toBeNull();
  });

  test('rejects corrupt cursor, config, nested states, old version, expired, and enforces size/secret hygiene', () => {
    const storage = createMemoryStorage();
    const now = 1_700_000_000_000;
    const key = getBatchFetchStorageKey(baseScope);

    const validTask = createBatchFetchTask(
      baseScope,
      { fetchAmazon: true, fetchMonthly: true, missingOnly: false, preset: 'all' },
      [makeSubject('B000000050')],
      now
    );

    const corruptPayloads = [
      '{bad json',
      JSON.stringify({ ...validTask, version: BATCH_FETCH_SCHEMA_VERSION - 1 }),
      JSON.stringify({ ...validTask, expiresAt: now - 1 }),
      JSON.stringify({ ...validTask, cursor: -1 }),
      JSON.stringify({ ...validTask, cursor: 999 }),
      JSON.stringify({ ...validTask, cursor: '0' }),
      JSON.stringify({
        ...validTask,
        config: { fetchAmazon: 'yes', fetchMonthly: true, missingOnly: false, preset: 'all' }
      }),
      JSON.stringify({
        ...validTask,
        config: { fetchAmazon: true, fetchMonthly: true, missingOnly: false, preset: 'invalid' }
      }),
      JSON.stringify({ ...validTask, pauseActionUrl: 'javascript:alert(1)' }),
      JSON.stringify({
        ...validTask,
        items: [
          {
            ...validTask.items[0],
            amazon: { ...validTask.items[0].amazon, pendingDiffs: 'not-array' }
          }
        ]
      }),
      JSON.stringify({
        ...validTask,
        items: [
          { ...validTask.items[0], monthly: { ...validTask.items[0].monthly, csvText: 12345 } }
        ]
      }),
      JSON.stringify({
        ...validTask,
        items: [{ ...validTask.items[0], monthly: { ...validTask.items[0].monthly, dataRows: -5 } }]
      })
    ];

    for (const payload of corruptPayloads) {
      storage.setItem(key, payload);
      expect(loadBatchFetchTask(baseScope, storage, now)).toBeNull();
      expect(storage.getItem(key)).toBeNull();
    }

    // Never persists pageHtml / credentials, and truncates oversized CSV safely
    const hugeCsv = 'asin,stat_month,sales\n' + 'B000000050,2026-01,100\n'.repeat(10_000);
    const dirtyTask = {
      ...validTask,
      items: [
        {
          ...validTask.items[0],
          pageHtml: '<html><body>huge html</body></html>',
          cookie: 'session=secret',
          monthly: {
            status: 'collected',
            csvText: hugeCsv,
            dataRows: 10_000,
            updatedAt: now
          }
        }
      ]
    };
    const { sanitized, truncated } = sanitizeTaskForStorage(dirtyTask, BATCH_FETCH_MAX_TASK_BYTES);
    expect(truncated).toBe(true);
    expect(sanitized.items[0].monthly.csvText).toBeUndefined();
    expect(sanitized.items[0].monthly.csvTruncated).toBe(true);
    expect(JSON.stringify(sanitized)).not.toContain('huge html');
    expect(JSON.stringify(sanitized)).not.toContain('session=secret');

    // QuotaExceededError recovery
    const quotaStorage = createMemoryStorage({ failOnceQuota: true });
    const res = saveBatchFetchTask(validTask, quotaStorage, now);
    expect(res.saved).toBe(true);
  });
});

const failure = (code, message = '') => new ExtensionBridgeError({ code, message });

describe('monthly queue', () => {
  test('typed errors take priority over text and legacy login advice is not a login failure', () => {
    for (const [code, kind] of [
      ['RATE_LIMITED', 'rate'],
      ['LOGIN_REQUIRED', 'login'],
      ['CAPTCHA_REQUIRED', 'captcha'],
      ['PERMISSION_REQUIRED', 'permission'],
      ['MONTHLY_ITEM_INVALID', 'item'],
      ['MONTHLY_RESPONSE_INVALID', 'response'],
      ['TIMEOUT', 'network']
    ])
      expect(monthlyFailureKind(failure(code, '请先登录'))).toBe(kind);
    expect(
      monthlyFailureKind(
        failure('PARSE_FAILED', '父体月度数据为空。请检查卖家精灵登录与权限后重试。')
      )
    ).toBe('item');
    expect(monthlyFailureKind(failure('PARSE_FAILED', '响应结构无效'))).toBe('legacy');
    expect(monthlyFailureKind(new Error('卖家精灵登录已过期'))).toBe('login');
  });

  test('pause only on third distinct consecutive ASIN of the same kind', () => {
    const record = createMonthlyStreak();
    for (const kind of ['response', 'network', 'legacy']) {
      for (const asin of ['A', 'A', 'B']) expect(record(asin, kind)).toBe(false);
      expect(record('C', kind)).toBe(true);
      expect(record('D', 'success')).toBe(false);
      expect(record('E', kind)).toBe(false);
    }
    for (const asin of ['A', 'B', 'C']) expect(record(asin, 'item')).toBe(false);
  });

  test('retry transient failures only and stop when cancelled during backoff', async () => {
    const waits = [];
    let calls = 0;
    const request = async () => {
      calls++;
      throw failure('NETWORK_ERROR');
    };
    await expect(
      fetchWithMonthlyRetry(
        request,
        async (ms) => waits.push(ms),
        () => false
      )
    ).rejects.toMatchObject({ code: 'NETWORK_ERROR' });
    expect(calls).toBe(3);
    expect(waits).toEqual([2000, 5000]);
    let stopped = false;
    await fetchWithMonthlyRetry(
      request,
      async () => {
        stopped = true;
      },
      () => stopped
    );
    expect(calls).toBe(4);
    await expect(
      fetchWithMonthlyRetry(
        async () => {
          throw failure('LOGIN_REQUIRED');
        },
        async (ms) => waits.push(ms),
        () => false
      )
    ).rejects.toMatchObject({ code: 'LOGIN_REQUIRED' });
    expect(waits).toHaveLength(2);
  });

  test('skip only eligible pending monthly step after persistence', () => {
    const asin = 'B000000002';
    const task = createBatchFetchTask(
      baseScope,
      { fetchAmazon: true, fetchMonthly: true, missingOnly: false, preset: 'all' },
      [makeSubject('B000000001'), makeSubject(asin)]
    );
    task.status = 'paused';
    task.cursor = 1;
    task.items[1].amazon = { status: 'persisted', filledCount: 1, updatedAt: Date.now() };
    expect(skipPausedMonthly(task, asin)).toBe(task);
    task.skippableMonthlyAsin = asin;
    const saved = sanitizeTaskForStorage(task).sanitized;
    expect(skipPausedMonthly(saved, 'B000000001')).toBe(saved);
    const next = skipPausedMonthly(saved, asin);
    expect(next.items[1].monthly.status).toBe('failed');
    expect(next.items[1].amazon.status).toBe('persisted');
    expect(next.items[0].monthly.status).toBe('pending');
    expect(next.skippableMonthlyAsin).toBeUndefined();
  });
});
