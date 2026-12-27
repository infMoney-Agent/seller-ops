'use client';

import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import { Icons } from '@/components/icons';
import ProductIdentity from '@/components/product/ProductIdentity';
import { Button } from '@/components/ui/button';
import { TaskProgressBanner } from '@/components/ui/task-progress-banner';
import {
  ExtensionBridgeError,
  fetchAmazonProductViaExtension,
  fetchSellerSpriteProductMonthlyViaExtension,
  getExtensionAuthStatus,
  openLoginTabViaExtension
} from '@/lib/extension-bridge';

const SELLERSPRITE_LOGIN_URL = 'https://www.sellersprite.com/w/user/login';

import {
  createMonthlyStreak,
  fetchWithMonthlyRetry,
  monthlyFailureKind,
  skipPausedMonthly
} from '../monthly-queue';
import { canSkipAmazon, dateTargets, fillLaunchDates } from '../launch-dates';
import { cn } from '@/lib/utils';
import {
  BATCH_FETCH_LOCK_HEARTBEAT_MS,
  acquireExclusiveBatchFetchLock,
  buildBatchFetchScopeKey,
  computeTaskStats,
  countCsvDataRows,
  createBatchFetchTask,
  deleteBatchFetchTask,
  fetchImportBatchStatuses,
  generateBatchTaskId,
  getBatchFetchChannelName,
  getBatchFetchLockKey,
  getBatchFetchStorageKey,
  hasPendingAcquisition,
  hasResumableWork,
  isBatchFetchLockedByOtherTab,
  isConfirmTokenErrorMessage,
  isConfirmTokenExpired,
  isItemAcquisitionComplete,
  isMissingBatchSubject,
  isMissingResearchProfile,
  isSessionExpiredError,
  isTaskFullySettled,
  isValidScope,
  loadBatchFetchTask,
  mergeProductMonthlyCsvs,
  parseConfirmTokenExpiryMs,
  purgeForeignOrExpiredBatchFetchTasks,
  reconcileMonthlySubmittingBatches,
  releaseBatchFetchLock,
  resolveMonthlyCommitFailure,
  saveBatchFetchTask,
  type BatchFetchLockHandle,
  type BatchFetchScope,
  type BatchFetchTaskItem,
  type BatchFetchTaskRecord,
  type BatchSubjectInput
} from '../batch-fetch-store';
import type {
  ConfirmResearchAmazonProductDiffsResult,
  FetchResearchProductFromAmazonResult
} from '../types';

export { isMissingBatchSubject, isMissingResearchProfile };

export type BatchSubjectItem = BatchSubjectInput;

export interface MonthlyImportLifecycleCallbacks {
  onSubmitting?: (meta?: { batchId?: string }) => void;
  onCommitFailed?: (message: string, meta?: { batchId?: string }) => void;
}

interface Props {
  open: boolean;
  preset?: 'all' | 'monthly' | 'missing';
  scopeLabel?: string;
  targetAsins?: string[];
  workspaceId: number;
  userId: number;
  marketplace: string;
  researchId: string;
  subjects: BatchSubjectItem[];
  onFetchAmazonToBackend: (params: {
    marketplace: string;
    researchId: string;
    asin: string;
    pageHtml: string;
    pageUrl: string;
    clientSource: string;
  }) => Promise<FetchResearchProductFromAmazonResult>;
  onConfirmAmazonDiffs: (params: {
    marketplace: string;
    researchId: string;
    asin: string;
    confirmToken: string;
    selectedFields: string[];
  }) => Promise<ConfirmResearchAmazonProductDiffsResult>;
  onImportMonthlyCsv?: (
    file: File,
    onCommitted?: () => void,
    lifecycle?: MonthlyImportLifecycleCallbacks
  ) => void;
  onMonthlyImportCompleted?: (count: number) => void;
  onRefreshDetail?: () => Promise<void>;
  onCheckImportBatchStatus?: (batchId: string) => Promise<string | null>;
  onRemoveCompetitor?: (asin: string) => Promise<void>;
  onReplaceCompetitor?: (oldAsin: string, newAsin: string) => Promise<void>;
  onClearScope?: () => void;
  onTaskStateChange?: (hasResumable: boolean) => void;
  onClose: () => void;
}

function amazonDpUrl(marketplace: string, asin: string): string {
  const hosts: Record<string, string> = {
    US: 'www.amazon.com',
    CA: 'www.amazon.ca',
    UK: 'www.amazon.co.uk',
    DE: 'www.amazon.de',
    FR: 'www.amazon.fr',
    IT: 'www.amazon.it',
    ES: 'www.amazon.es',
    JP: 'www.amazon.co.jp'
  };
  const host = hosts[marketplace.toUpperCase()] || 'www.amazon.com';
  return `https://${host}/dp/${encodeURIComponent(asin)}`;
}

function extractRedirectedAsin(message: string, requestedAsin: string): string | undefined {
  const match = /页面返回商品\s*ASIN[（(]([A-Z0-9]{10})[）)]/i.exec(message);
  if (!match) return undefined;
  const candidate = match[1].toUpperCase();
  return candidate && candidate !== requestedAsin.toUpperCase() ? candidate : undefined;
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => {
    window.setTimeout(resolve, ms);
  });
}

function formatSavedTime(ts: number): string {
  try {
    return new Date(ts).toLocaleTimeString('zh-CN', {
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit'
    });
  } catch {
    return '';
  }
}

export function ResearchBatchFetchPanel({
  open,
  preset = 'all',
  scopeLabel,
  targetAsins,
  workspaceId,
  userId,
  marketplace,
  researchId,
  subjects,
  onFetchAmazonToBackend,
  onConfirmAmazonDiffs,
  onImportMonthlyCsv,
  onMonthlyImportCompleted,
  onRefreshDetail,
  onCheckImportBatchStatus,
  onRemoveCompetitor,
  onReplaceCompetitor,
  onClearScope,
  onTaskStateChange,
  onClose
}: Props) {
  const baseId = useId();
  const scope = useMemo<BatchFetchScope>(
    () => ({ workspaceId, userId, marketplace, researchId }),
    [workspaceId, userId, marketplace, researchId]
  );

  const [fetchAmazon, setFetchAmazon] = useState(preset !== 'monthly');
  const [fillDates, setFillDates] = useState(true);
  const [fetchMonthly, setFetchMonthly] = useState(true);
  const [missingOnly, setMissingOnly] = useState(preset === 'missing');

  const [task, setTask] = useState<BatchFetchTaskRecord | null>(null);
  const [savedTaskPrompt, setSavedTaskPrompt] = useState<BatchFetchTaskRecord | null>(null);
  const [lockedByOtherTab, setLockedByOtherTab] = useState(false);
  const [lockUnavailableError, setLockUnavailableError] = useState('');
  const [storageWarning, setStorageWarning] = useState('');
  const [statusNotice, setStatusNotice] = useState('');

  const [currentAsin, setCurrentAsin] = useState('');
  const [currentStepLabel, setCurrentStepLabel] = useState('');
  const [confirmingAll, setConfirmingAll] = useState(false);
  const [rebuildingAsin, setRebuildingAsin] = useState('');
  const [verifyingResume, setVerifyingResume] = useState(false);
  const [resolvingAsin, setResolvingAsin] = useState('');

  const tabIdRef = useRef<string>('');
  if (!tabIdRef.current) {
    tabIdRef.current = generateBatchTaskId();
  }

  const taskRef = useRef<BatchFetchTaskRecord | null>(null);
  const savedTaskPromptRef = useRef<BatchFetchTaskRecord | null>(null);
  savedTaskPromptRef.current = savedTaskPrompt;
  const scopeKeyRef = useRef<string>('');
  scopeKeyRef.current = isValidScope(scope) ? buildBatchFetchScopeKey(scope) : '';
  const mountedRef = useRef(true);
  const subjectsRef = useRef<BatchSubjectItem[]>(subjects);
  subjectsRef.current = subjects;

  const pausedRef = useRef(false);
  const cancelledRef = useRef(false);
  const runningRef = useRef(false);
  const lockHandleRef = useRef<BatchFetchLockHandle | null>(null);
  const heartbeatRef = useRef<number | null>(null);
  const channelRef = useRef<BroadcastChannel | null>(null);

  const scopedSubjects = useMemo(() => {
    if (targetAsins && targetAsins.length > 0) {
      const allowSet = new Set(targetAsins.map((a) => a.toUpperCase()));
      return subjects.filter((s) => allowSet.has(s.asin.toUpperCase()));
    }
    return subjects;
  }, [subjects, targetAsins]);

  const subjectByAsin = useMemo(() => {
    const map = new Map<string, BatchSubjectItem>();
    for (const s of subjects) {
      map.set(s.asin.trim().toUpperCase(), s);
    }
    return map;
  }, [subjects]);

  const broadcastSync = useCallback((type: 'updated' | 'cancelled' | 'lock') => {
    try {
      channelRef.current?.postMessage({ type, tabId: tabIdRef.current, at: Date.now() });
    } catch {
      // ignore channel errors
    }
  }, []);

  const stopHeartbeat = useCallback(() => {
    if (heartbeatRef.current !== null) {
      window.clearInterval(heartbeatRef.current);
      heartbeatRef.current = null;
    }
  }, []);

  const releaseLock = useCallback(() => {
    stopHeartbeat();
    if (lockHandleRef.current) {
      void lockHandleRef.current.release();
      lockHandleRef.current = null;
    }
    if (isValidScope(scope)) {
      releaseBatchFetchLock(scope, tabIdRef.current);
      broadcastSync('lock');
    }
  }, [broadcastSync, scope, stopHeartbeat]);

  const commitTask = useCallback(
    (next: BatchFetchTaskRecord | null, options?: { persist?: boolean }) => {
      taskRef.current = next;
      setTask(next);
      const shouldPersist = options?.persist !== false;
      if (!shouldPersist || !isValidScope(scope)) return;

      if (!next || next.status === 'cancelled') {
        deleteBatchFetchTask(scope);
        onTaskStateChange?.(false);
        broadcastSync('cancelled');
        return;
      }

      if (next.status === 'done' && isTaskFullySettled(next)) {
        deleteBatchFetchTask(scope);
        onTaskStateChange?.(false);
        broadcastSync('updated');
        return;
      }

      const saveRes = saveBatchFetchTask(next);
      if (saveRes.truncated) {
        setStorageWarning(
          '部分月度暂存数据超出浏览器本地存储上限，已保留任务进度与其余数据，超限商品可在恢复后重新采集。'
        );
      } else if (!saveRes.saved && saveRes.error) {
        setStorageWarning(`任务进度持久化受限：${saveRes.error}`);
      }
      onTaskStateChange?.(hasResumableWork(next));
      broadcastSync('updated');
    },
    [broadcastSync, onTaskStateChange, scope]
  );

  const mutateTaskItem = useCallback(
    (asin: string, updater: (item: BatchFetchTaskItem) => BatchFetchTaskItem) => {
      const cur = taskRef.current;
      if (!cur) return null;
      const target = asin.toUpperCase();
      const next: BatchFetchTaskRecord = {
        ...cur,
        updatedAt: Date.now(),
        items: cur.items.map((item) => (item.asin.toUpperCase() === target ? updater(item) : item))
      };
      commitTask(next);
      return next;
    },
    [commitTask]
  );

  // Sync preset when idle
  useEffect(() => {
    if (!open || task !== null) return;
    if (preset === 'monthly') {
      setFetchAmazon(false);
      setFetchMonthly(true);
      setMissingOnly(false);
    } else if (preset === 'missing') {
      setFetchAmazon(true);
      setFetchMonthly(true);
      setMissingOnly(true);
    } else {
      setFetchAmazon(true);
      setFetchMonthly(true);
      setMissingOnly(false);
    }
  }, [open, preset, task]);

  // Load persisted task & purge foreign/expired tasks when scope changes or panel opens
  useEffect(() => {
    if (!isValidScope(scope)) return;
    purgeForeignOrExpiredBatchFetchTasks({ workspaceId: scope.workspaceId, userId: scope.userId });

    let active = true;
    void isBatchFetchLockedByOtherTab(scope, tabIdRef.current, {
      ownLockActive: Boolean(lockHandleRef.current)
    }).then((otherLocked) => {
      if (active) setLockedByOtherTab(otherLocked);
    });

    if (!open) {
      return () => {
        active = false;
      };
    }
    if (taskRef.current && taskRef.current.scope.researchId === scope.researchId) {
      return () => {
        active = false;
      };
    }

    const stored = loadBatchFetchTask(scope);
    if (stored && hasResumableWork(stored)) {
      setSavedTaskPrompt(stored);
      onTaskStateChange?.(true);
    } else {
      setSavedTaskPrompt(null);
      if (stored) {
        deleteBatchFetchTask(scope);
      }
      onTaskStateChange?.(false);
    }
    return () => {
      active = false;
    };
  }, [onTaskStateChange, open, scope]);

  // Cross-tab lock and storage synchronization
  useEffect(() => {
    if (typeof window === 'undefined' || !isValidScope(scope)) return;
    const storageKey = getBatchFetchStorageKey(scope);
    const lockKey = getBatchFetchLockKey(scope);

    const refreshFromOtherTab = () => {
      void isBatchFetchLockedByOtherTab(scope, tabIdRef.current, {
        ownLockActive: Boolean(lockHandleRef.current)
      }).then((otherLocked) => {
        setLockedByOtherTab(otherLocked);
        if (otherLocked && runningRef.current) {
          pausedRef.current = true;
        }
      });

      if (!runningRef.current) {
        const latest = loadBatchFetchTask(scope);
        if (!latest || !hasResumableWork(latest)) {
          setSavedTaskPrompt(null);
          if (taskRef.current && taskRef.current.status !== 'done') {
            taskRef.current = null;
            setTask(null);
            setStatusNotice('该批量采集任务已在另一标签页取消或完成。');
          }
          onTaskStateChange?.(false);
        } else {
          if (taskRef.current) {
            taskRef.current = latest;
            setTask(latest);
          } else {
            setSavedTaskPrompt(latest);
          }
          onTaskStateChange?.(true);
        }
      }
    };

    const onStorage = (e: StorageEvent) => {
      if (e.key === storageKey || e.key === lockKey || e.key === null) {
        refreshFromOtherTab();
      }
    };

    window.addEventListener('storage', onStorage);

    let channel: BroadcastChannel | null = null;
    const onChannelMessage = (event: MessageEvent<{ tabId?: string }>) => {
      if (event.data?.tabId === tabIdRef.current) return;
      refreshFromOtherTab();
    };
    if (typeof BroadcastChannel !== 'undefined') {
      try {
        channel = new BroadcastChannel(getBatchFetchChannelName(scope));
        channelRef.current = channel;
        channel.addEventListener('message', onChannelMessage);
      } catch {
        channel = null;
      }
    }

    const onPageHide = () => {
      if (runningRef.current && taskRef.current) {
        const pausedTask: BatchFetchTaskRecord = {
          ...taskRef.current,
          status: 'paused',
          updatedAt: Date.now()
        };
        saveBatchFetchTask(pausedTask);
      }
      releaseLock();
    };
    window.addEventListener('pagehide', onPageHide);

    return () => {
      window.removeEventListener('storage', onStorage);
      window.removeEventListener('pagehide', onPageHide);
      if (channel) {
        channel.removeEventListener('message', onChannelMessage);
        channel.close();
        channelRef.current = null;
      }
    };
  }, [onTaskStateChange, releaseLock, scope]);

  // Clean up on unmount: pause in-flight loop and release lock (do NOT delete persisted task so refresh can resume)
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      pausedRef.current = true;
      stopHeartbeat();
      if (lockHandleRef.current) {
        void lockHandleRef.current.release();
        lockHandleRef.current = null;
      }
      if (isValidScope(scope)) {
        releaseBatchFetchLock(scope, tabIdRef.current);
      }
    };
  }, [scope, stopHeartbeat]);

  const runLoop = useCallback(
    async (skipAsin?: string) => {
      if (runningRef.current) return;
      const initial = taskRef.current;
      if (!initial || initial.status === 'cancelled') return;

      runningRef.current = true;
      // Acquire atomic exclusive cross-tab lock (Web Locks primary + IndexedDB readwrite tx fallback; fail-closed if unavailable)
      const lockRes = await acquireExclusiveBatchFetchLock(scope, tabIdRef.current, initial.taskId);
      if (!lockRes.acquired || !lockRes.handle) {
        runningRef.current = false;
        if (lockRes.reason === 'LOCK_UNAVAILABLE') {
          setLockUnavailableError(
            '当前浏览器环境不支持跨标签页互斥锁（Web Locks 与 IndexedDB 均不可用），为避免重复采集与重复提交，已阻止并发执行。'
          );
        } else {
          setLockedByOtherTab(true);
        }
        return;
      }
      if (!mountedRef.current || taskRef.current !== initial) {
        runningRef.current = false;
        await lockRes.handle.release();
        return;
      }
      const runTaskId = initial.taskId;
      const runLock = lockRes.handle;
      const isRunOwned = () =>
        mountedRef.current &&
        !cancelledRef.current &&
        taskRef.current?.taskId === runTaskId &&
        lockHandleRef.current === runLock;
      const isRunActive = () => isRunOwned() && !pausedRef.current;

      lockHandleRef.current = runLock;
      setLockedByOtherTab(false);
      setLockUnavailableError('');
      broadcastSync('lock');

      pausedRef.current = false;
      cancelledRef.current = false;
      setStorageWarning('');
      setStatusNotice('');

      stopHeartbeat();
      heartbeatRef.current = window.setInterval(() => {
        const cur = taskRef.current;
        if (!cur || !runningRef.current || !lockHandleRef.current) return;
        void lockHandleRef.current.renew().then((ok) => {
          if (!ok) {
            pausedRef.current = true;
            setLockedByOtherTab(true);
          }
        });
      }, BATCH_FETCH_LOCK_HEARTBEAT_MS);

      commitTask({
        ...(skipAsin ? skipPausedMonthly(initial, skipAsin) : initial),
        skippableMonthlyAsin: undefined,
        status: 'running',
        pauseReason: undefined,
        pauseActionUrl: undefined,
        updatedAt: Date.now()
      });

      try {
        // Real requests already validate the session. Only legacy parse errors need a Web probe.
        const recordMonthly = createMonthlyStreak();
        const amazonDates = new Set<string>();
        const lookupFirst = initial.config.missingOnly || !initial.config.fetchAmazon;
        const supplement = async () => {
          if (!initial.config.launchDatesPending || !isRunActive()) return;
          const targets = dateTargets(subjectsRef.current, initial.items.map(i => i.asin))
            .filter(asin => !amazonDates.has(asin));
          let saved = new Set<string>();
          if (!targets.length) setStatusNotice('当前范围内没有需要补齐的上架日期。');
          if (targets.length) {
            setCurrentStepLabel(`卖家精灵查询 ${targets.length} 款商品的上架日期`);
            try {
              saved = await fillLaunchDates(marketplace, targets, isRunActive);
              if (!isRunActive()) return;
              setStatusNotice(`卖家精灵补齐上架日期 ${saved.size} / ${targets.length} 款。未匹配的日期保留原值。`);
            } catch (error) {
              if (!isRunActive()) return;
              if (error instanceof ExtensionBridgeError && taskRef.current &&
                  ['RATE_LIMITED', 'LOGIN_REQUIRED', 'CAPTCHA_REQUIRED', 'PERMISSION_REQUIRED'].includes(error.code)) {
                pausedRef.current = true;
                commitTask({
                  ...taskRef.current,
                  status: 'paused',
                  pauseReason: `查竞品暂停。${error.message}`,
                  pauseActionUrl: error.actionUrl,
                  updatedAt: Date.now()
                });
                return;
              }
              setStatusNotice(`上架日期补齐未完成，其他采集继续。${error instanceof Error ? error.message : ''}`);
            }
          }
          const current = taskRef.current;
          if (!isRunActive() || !current) return;
          const byAsin = new Map(subjectsRef.current.map(s => [s.asin, s]));
          commitTask({
            ...current,
            config: { ...current.config, launchDatesPending: false },
            items: current.items.map(item => {
              if (!saved.has(item.asin)) return item;
              const skip = item.amazon.status === 'pending' &&
                canSkipAmazon(byAsin.get(item.asin), saved, current.config.missingOnly);
              return {
                ...item,
                launchDateSaved: true,
                amazon: skip ? { ...item.amazon, status: 'skipped', updatedAt: Date.now() } : item.amazon
              };
            })
          });
          if (saved.size) await onRefreshDetail?.().catch(() => undefined);
        };
        // Missing-only can eliminate Amazon requests. Full refresh gives Amazon
        // the first chance to supply dates while collecting prices and ratings.
        if (lookupFirst) {
          await supplement();
          if (taskRef.current?.status === 'paused' || cancelledRef.current) return;
        }
        let idx = 0;
        while (taskRef.current && idx < taskRef.current.items.length) {
          if (!isRunOwned()) {
            return;
          }
          if (pausedRef.current) {
            commitTask({
              ...taskRef.current,
              status: 'paused',
              cursor: idx,
              updatedAt: Date.now()
            });
            return;
          }

          const curTask = taskRef.current;
          const item = curTask.items[idx];
          if (!item) break;

          const needAmazon =
            item.amazon.status === 'pending' || item.amazon.status === 'submitting';
          const needMonthly = item.monthly.status === 'pending';

          if (!needAmazon && !needMonthly) {
            idx += 1;
            continue;
          }

          setCurrentAsin(item.asin);
          commitTask({ ...curTask, cursor: idx, updatedAt: Date.now() });

          if (needAmazon) {
            const isVerifyingPrevious = item.amazon.status === 'submitting';
            setCurrentStepLabel(
              isVerifyingPrevious ? '核验上次 Amazon 采集结果' : '采集 Amazon 商品资料'
            );
            try {
              const captured = await fetchAmazonProductViaExtension(item.asin, marketplace);
              if (!isRunActive()) return;
              const stillOwned = await runLock.renew();
              if (!stillOwned || !isRunActive()) {
                if (!stillOwned && isRunOwned()) {
                  pausedRef.current = true;
                  setLockedByOtherTab(true);
                }
                return;
              }

              // Mark submitting before backend call (never persist pageHtml!)
              mutateTaskItem(item.asin, (entry) => ({
                ...entry,
                amazon: {
                  ...entry.amazon,
                  status: 'submitting',
                  error: undefined,
                  updatedAt: Date.now()
                }
              }));

              const res = await onFetchAmazonToBackend({
                marketplace,
                researchId,
                asin: item.asin,
                pageHtml: captured.pageHtml,
                pageUrl: captured.pageUrl,
                clientSource: captured.clientSource
              });
              if (!isRunOwned()) return;

              if (res.product?.launchDate || res.filledFields?.some(f => f.field === 'launch_date')) {
                amazonDates.add(item.asin);
              }
              const filled = (res.filledFields || []).length;
              const unchanged = (res.unchangedFields || []).length;
              const pending = (res.pendingDiffs || []).length;

              mutateTaskItem(item.asin, (entry) => {
                if (pending > 0 && res.confirmToken) {
                  return {
                    ...entry,
                    amazon: {
                      status: 'pending_confirm',
                      filledCount: filled,
                      confirmToken: res.confirmToken,
                      confirmTokenExpiresAt: parseConfirmTokenExpiryMs(res.confirmToken),
                      pendingDiffs: res.pendingDiffs,
                      updatedAt: Date.now()
                    }
                  };
                }
                if (filled + unchanged === 0) {
                  return {
                    ...entry,
                    amazon: {
                      status: 'no_data',
                      filledCount: 0,
                      noDataReason: 'Amazon 页面未解析到可用商品资料',
                      updatedAt: Date.now()
                    }
                  };
                }
                return {
                  ...entry,
                  amazon: {
                    status: 'persisted',
                    filledCount: filled,
                    updatedAt: Date.now()
                  }
                };
              });
            } catch (err) {
              if (!isRunOwned()) return;
              if (
                err instanceof ExtensionBridgeError &&
                (err.code === 'LOGIN_REQUIRED' ||
                  err.code === 'CAPTCHA_REQUIRED' ||
                  err.code === 'RATE_LIMITED')
              ) {
                pausedRef.current = true;
                mutateTaskItem(item.asin, (entry) => ({
                  ...entry,
                  amazon: {
                    ...entry.amazon,
                    status: 'pending',
                    updatedAt: Date.now()
                  }
                }));
                if (taskRef.current) {
                  commitTask({
                    ...taskRef.current,
                    status: 'paused',
                    cursor: idx,
                    pauseReason: `${item.asin} 需要登录或人机验证：${err.message}`,
                    pauseActionUrl: err.actionUrl || undefined,
                    updatedAt: Date.now()
                  });
                }
                return;
              }
              if (isSessionExpiredError(err)) {
                pausedRef.current = true;
                mutateTaskItem(item.asin, (entry) => ({
                  ...entry,
                  amazon: {
                    ...entry.amazon,
                    status: 'pending',
                    updatedAt: Date.now()
                  }
                }));
                if (taskRef.current) {
                  commitTask({
                    ...taskRef.current,
                    status: 'paused',
                    cursor: idx,
                    pauseReason: '系统登录已过期，请重新登录后恢复批量采集任务（已完成步骤已保留）',
                    pauseActionUrl: undefined,
                    updatedAt: Date.now()
                  });
                }
                return;
              }
              const msg = err instanceof Error ? err.message : 'Amazon 采集失败';
              mutateTaskItem(item.asin, (entry) => ({
                ...entry,
                amazon: {
                  status: 'failed',
                  filledCount: entry.amazon.filledCount || 0,
                  error: msg,
                  redirectedAsin: extractRedirectedAsin(msg, item.asin),
                  updatedAt: Date.now()
                }
              }));
            }
          }

          if (needMonthly && isRunActive()) {
            setCurrentStepLabel('采集卖家精灵月度趋势');
            try {
              const stopped = () => !isRunActive();
              const csvRes = await fetchWithMonthlyRetry(
                () => fetchSellerSpriteProductMonthlyViaExtension(item.asin, marketplace),
                async (ms) => {
                  setCurrentStepLabel(`网络异常，${ms / 1000} 秒后重试月度趋势`);
                  for (let elapsed = 0; elapsed < ms && !stopped(); elapsed += 250)
                    await sleep(250);
                  if (!stopped()) setCurrentStepLabel('重试卖家精灵月度趋势');
                },
                stopped
              );
              if (!isRunActive()) return;
              if (!csvRes) continue;
              const stillOwned = await runLock.renew();
              if (!stillOwned || !isRunActive()) {
                if (!stillOwned && isRunOwned()) {
                  pausedRef.current = true;
                  setLockedByOtherTab(true);
                }
                return;
              }
              recordMonthly(item.asin, 'success');
              const dataRows = countCsvDataRows(csvRes.csvText || '');
              if (dataRows > 0) {
                mutateTaskItem(item.asin, (entry) => ({
                  ...entry,
                  monthly: {
                    status: 'collected',
                    csvText: csvRes.csvText,
                    dataRows,
                    csvTruncated: false,
                    updatedAt: Date.now()
                  }
                }));
              } else {
                mutateTaskItem(item.asin, (entry) => ({
                  ...entry,
                  monthly: {
                    status: 'no_data',
                    dataRows: 0,
                    noDataReason: '卖家精灵该单子体暂无任何月度销量数据',
                    updatedAt: Date.now()
                  }
                }));
              }
            } catch (err) {
              if (!isRunOwned()) return;
              const kind = monthlyFailureKind(err);
              const bridge = err instanceof ExtensionBridgeError ? err : undefined;
              const message = err instanceof Error ? err.message : '月度趋势采集失败';
              let reason = '';
              let actionUrl: string | undefined;
              let skippable = false;
              if (kind === 'login' || kind === 'captcha') {
                reason = `${item.asin} ${message}`;
                actionUrl = bridge?.actionUrl || SELLERSPRITE_LOGIN_URL;
              } else if (kind === 'rate') {
                reason = '卖家精灵请求过于频繁，请稍后点击「继续队列」。';
              } else if (kind === 'permission') {
                reason = '卖家精灵拒绝访问，请检查账号权限或访问限制后继续队列。';
              } else if (kind === 'legacy') {
                const status = (await getExtensionAuthStatus(true))?.sellersprite;
                if (!isRunOwned()) return;
                if (
                  status &&
                  (status.state === 'unauthenticated' || (!status.state && !status.loggedIn))
                ) {
                  reason = '卖家精灵登录可能已过期，请检查登录状态后继续队列。';
                  actionUrl = status.loginUrl || SELLERSPRITE_LOGIN_URL;
                  skippable = !status.state;
                }
              } else if (kind === 'other' && isSessionExpiredError(err)) {
                reason = '系统登录已过期，请重新登录后恢复批量采集任务';
              }
              if (!reason && recordMonthly(item.asin, kind)) {
                reason = `连续 3 个商品${kind === 'network' ? '网络重试失败' : '月度接口响应异常'}，当前商品 ${item.asin}。前两项已记为失败，可稍后重试。最新错误：${message}`;
                skippable = kind !== 'network';
              }
              if (reason && taskRef.current) {
                pausedRef.current = true;
                commitTask({
                  ...taskRef.current,
                  status: 'paused',
                  cursor: idx,
                  pauseReason: reason,
                  pauseActionUrl: actionUrl,
                  skippableMonthlyAsin: skippable ? item.asin : undefined,
                  updatedAt: Date.now()
                });
                return;
              }
              mutateTaskItem(item.asin, (entry) => ({
                ...entry,
                monthly: {
                  status: 'failed',
                  dataRows: 0,
                  error: err instanceof Error ? err.message : '月度趋势采集失败',
                  updatedAt: Date.now()
                }
              }));
            }
          }

          if (!isRunOwned()) return;
          if (pausedRef.current) continue;
          idx += 1;

          if (
            taskRef.current &&
            taskRef.current.items
              .slice(idx)
              .some((nextItem) => !isItemAcquisitionComplete(nextItem)) &&
            !cancelledRef.current &&
            !pausedRef.current
          ) {
            setCurrentStepLabel('节流等待中…');
            await sleep(1800 + Math.floor(Math.random() * 1000));
          }
        }

        if (!lookupFirst) await supplement();
        if (isRunOwned() && taskRef.current?.status === 'running' &&
            pausedRef.current && !cancelledRef.current) {
          commitTask({ ...taskRef.current, status: 'paused', updatedAt: Date.now() });
        }
        if (taskRef.current && isRunActive()) {
          commitTask({
            ...taskRef.current,
            status: 'done',
            cursor: taskRef.current.items.length,
            pauseReason: undefined,
            pauseActionUrl: undefined,
            updatedAt: Date.now()
          });
        }
      } finally {
        if (lockHandleRef.current === runLock) {
          setCurrentAsin('');
          setCurrentStepLabel('');
          runningRef.current = false;
          releaseLock();
        } else {
          void runLock.release();
        }
      }
    },
    [
      broadcastSync,
      commitTask,
      marketplace,
      mutateTaskItem,
      onFetchAmazonToBackend,
      onRefreshDetail,
      releaseLock,
      researchId,
      scope,
      stopHeartbeat
    ]
  );

  const fetchSubmittingBatchStatusMap = useCallback(
    async (candidate: BatchFetchTaskRecord) => {
      const batchIds = Array.from(
        new Set(
          candidate.items
            .filter((item) => item.monthly.status === 'submitting' && item.monthly.importBatchId)
            .map((item) => item.monthly.importBatchId!)
        )
      );
      return fetchImportBatchStatuses(batchIds, onCheckImportBatchStatus);
    },
    [onCheckImportBatchStatus]
  );

  const datesEnabled = fillDates && marketplace === 'US';
  const startBatch = async (targetSubjects: BatchSubjectItem[]) => {
    if ((!fetchAmazon && !fetchMonthly && !datesEnabled) || targetSubjects.length === 0) return;
    const expectedScopeKey = scopeKeyRef.current;
    const otherLocked = await isBatchFetchLockedByOtherTab(scope, tabIdRef.current, {
      ownLockActive: Boolean(lockHandleRef.current)
    });
    if (!mountedRef.current || scopeKeyRef.current !== expectedScopeKey) return;
    if (otherLocked) {
      setLockedByOtherTab(true);
      return;
    }
    cancelledRef.current = false;
    setSavedTaskPrompt(null);
    setStorageWarning('');
    setStatusNotice('');
    const newTask = createBatchFetchTask(
      scope,
      {
        fetchAmazon,
        fetchMonthly,
        launchDatesPending: datesEnabled,
        missingOnly,
        preset,
        scopeLabel,
        targetAsins
      },
      targetSubjects
    );
    commitTask(newTask);
    void runLoop();
  };

  const handleResumeSavedTask = async (autoContinueQueue: boolean) => {
    const candidate = savedTaskPromptRef.current || taskRef.current;
    if (!candidate) return;
    const expectedTaskId = candidate.taskId;
    const expectedScopeKey = scopeKeyRef.current;
    const resumingFromPrompt = Boolean(savedTaskPromptRef.current && !taskRef.current);

    cancelledRef.current = false;
    const otherLocked = await isBatchFetchLockedByOtherTab(scope, tabIdRef.current, {
      ownLockActive: Boolean(lockHandleRef.current)
    });
    if (!mountedRef.current || cancelledRef.current || scopeKeyRef.current !== expectedScopeKey) {
      return;
    }
    if (otherLocked) {
      setLockedByOtherTab(true);
      return;
    }

    setVerifyingResume(true);
    setStatusNotice('');
    let statusMap: Record<string, string | null> = {};
    try {
      const [, fetchedStatusMap] = await Promise.all([
        onRefreshDetail ? onRefreshDetail().catch(() => undefined) : Promise.resolve(),
        fetchSubmittingBatchStatusMap(candidate)
      ]);
      statusMap = fetchedStatusMap;
    } finally {
      if (mountedRef.current) {
        setVerifyingResume(false);
      }
    }

    // Re-validate lifecycle, scope, and task identity after async verification
    if (!mountedRef.current || cancelledRef.current || scopeKeyRef.current !== expectedScopeKey) {
      return;
    }
    const latestCandidate = resumingFromPrompt
      ? taskRef.current
        ? null
        : savedTaskPromptRef.current
      : taskRef.current;
    if (
      !latestCandidate ||
      latestCandidate.taskId !== expectedTaskId ||
      latestCandidate.status === 'cancelled'
    ) {
      return;
    }

    const reconciled = reconcileMonthlySubmittingBatches(latestCandidate, statusMap);

    const restoredTask: BatchFetchTaskRecord = {
      ...reconciled.task,
      status: hasPendingAcquisition(reconciled.task) ? 'paused' : 'done',
      updatedAt: Date.now()
    };

    setSavedTaskPrompt(null);
    setFetchAmazon(restoredTask.config.fetchAmazon);
    setFetchMonthly(restoredTask.config.fetchMonthly);
    setMissingOnly(restoredTask.config.missingOnly);
    commitTask(restoredTask);

    if (reconciled.verifiedAsins.length > 0) {
      setStatusNotice(
        `已按服务端导入批次核验 ${reconciled.verifiedAsins.length} 款商品已成功入库，无需重复提交。`
      );
    } else if (reconciled.revertedAsins.length > 0) {
      setStatusNotice(
        `服务端确认 ${reconciled.revertedAsins.length} 款商品的上次导入批次尚未提交，已退回待预览状态。`
      );
    } else if (reconciled.unverifiedAsins.length > 0) {
      setStatusNotice(
        `${reconciled.unverifiedAsins.length} 款商品上次月度导入批次结果未知，已保留为待核验状态，不会误报成功或自动重放。`
      );
    }

    if (autoContinueQueue && hasPendingAcquisition(restoredTask)) {
      void runLoop();
    }
  };

  const handleReverifyMonthlyBatches = async () => {
    const cur = taskRef.current;
    if (!cur) return;
    const expectedTaskId = cur.taskId;
    const expectedScopeKey = scopeKeyRef.current;

    setVerifyingResume(true);
    let statusMap: Record<string, string | null> = {};
    try {
      statusMap = await fetchSubmittingBatchStatusMap(cur);
    } finally {
      if (mountedRef.current) {
        setVerifyingResume(false);
      }
    }

    // Re-validate lifecycle, scope, and task identity and merge onto latest taskRef.current
    if (!mountedRef.current || cancelledRef.current || scopeKeyRef.current !== expectedScopeKey) {
      return;
    }
    const latest = taskRef.current;
    if (!latest || latest.taskId !== expectedTaskId || latest.status === 'cancelled') {
      return;
    }

    const reconciled = reconcileMonthlySubmittingBatches(latest, statusMap);
    commitTask(reconciled.task);
    if (reconciled.verifiedAsins.length > 0) {
      setStatusNotice(
        `服务端已确认 ${reconciled.verifiedAsins.length} 款商品的导入批次已成功入库。`
      );
    } else if (reconciled.revertedAsins.length > 0) {
      setStatusNotice(
        `服务端确认 ${reconciled.revertedAsins.length} 款商品的导入批次尚未提交，可重新预览导入。`
      );
    } else if (reconciled.unverifiedAsins.length > 0) {
      setStatusNotice(
        `仍无法确认 ${reconciled.unverifiedAsins.length} 款商品的导入批次状态，请人工核对服务端数据后再决定是否重新预览。`
      );
    }
  };

  const handleDiscardSavedTask = () => {
    cancelledRef.current = true;
    pausedRef.current = false;
    releaseLock();
    setSavedTaskPrompt(null);
    setStorageWarning('');
    setStatusNotice('');
    commitTask(null);
  };

  const handleCancelTask = () => {
    cancelledRef.current = true;
    pausedRef.current = false;
    releaseLock();
    setCurrentAsin('');
    setCurrentStepLabel('');
    setSavedTaskPrompt(null);
    setStorageWarning('');
    setStatusNotice('已取消当前批量采集任务，未提交步骤不会继续自动提交或恢复。');
    commitTask(null);
  };

  const handleRebuildAmazonPreview = async (asin: string) => {
    if (!taskRef.current) return;
    setRebuildingAsin(asin);
    setStatusNotice('');
    try {
      const captured = await fetchAmazonProductViaExtension(asin, marketplace);
      if (cancelledRef.current) return;

      mutateTaskItem(asin, (entry) => ({
        ...entry,
        amazon: {
          ...entry.amazon,
          status: 'submitting',
          error: undefined,
          updatedAt: Date.now()
        }
      }));

      const res = await onFetchAmazonToBackend({
        marketplace,
        researchId,
        asin,
        pageHtml: captured.pageHtml,
        pageUrl: captured.pageUrl,
        clientSource: captured.clientSource
      });
      if (cancelledRef.current) return;

      const filled = (res.filledFields || []).length;
      const pending = (res.pendingDiffs || []).length;

      if (pending > 0 && res.confirmToken) {
        mutateTaskItem(asin, (entry) => ({
          ...entry,
          amazon: {
            status: 'pending_confirm',
            filledCount: (entry.amazon.filledCount || 0) + filled,
            confirmToken: res.confirmToken,
            confirmTokenExpiresAt: parseConfirmTokenExpiryMs(res.confirmToken),
            pendingDiffs: res.pendingDiffs,
            error: undefined,
            updatedAt: Date.now()
          }
        }));
        setStatusNotice(`${asin} 已重建确认预览，请核对最新差异后手动采用。`);
      } else {
        mutateTaskItem(asin, (entry) => ({
          ...entry,
          amazon: {
            status: 'persisted',
            filledCount: (entry.amazon.filledCount || 0) + filled,
            updatedAt: Date.now()
          }
        }));
        setStatusNotice(`${asin} 服务端数据已是最新，无需再次确认差异。`);
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : '重建确认预览失败';
      mutateTaskItem(asin, (entry) => ({
        ...entry,
        amazon: {
          ...entry.amazon,
          status: 'pending_confirm',
          error: msg,
          updatedAt: Date.now()
        }
      }));
    } finally {
      setRebuildingAsin('');
    }
  };

  const handleConfirmSingleDiff = async (item: BatchFetchTaskItem) => {
    const pendingDiffs = item.amazon.pendingDiffs || [];
    if (pendingDiffs.length === 0) return;

    // If token is already expired locally, rebuild preview instead of blindly submitting
    if (isConfirmTokenExpired(item.amazon)) {
      await handleRebuildAmazonPreview(item.asin);
      return;
    }

    const selectedFields = pendingDiffs.map((d) => d.field);
    mutateTaskItem(item.asin, (entry) => ({
      ...entry,
      amazon: {
        ...entry.amazon,
        status: 'confirming',
        selectedFieldsInFlight: selectedFields,
        error: undefined,
        updatedAt: Date.now()
      }
    }));

    try {
      const res = await onConfirmAmazonDiffs({
        marketplace,
        researchId,
        asin: item.asin,
        confirmToken: item.amazon.confirmToken || '',
        selectedFields
      });
      if (cancelledRef.current) return;

      if (res.conflict && (res.staleDiffs || []).length > 0 && res.nextConfirmToken) {
        mutateTaskItem(item.asin, (entry) => ({
          ...entry,
          amazon: {
            ...entry.amazon,
            status: 'pending_confirm',
            confirmToken: res.nextConfirmToken,
            confirmTokenExpiresAt: parseConfirmTokenExpiryMs(res.nextConfirmToken),
            pendingDiffs: res.staleDiffs,
            selectedFieldsInFlight: undefined,
            error: '服务端字段已变化，已更新最新差异，请核对后重新确认',
            updatedAt: Date.now()
          }
        }));
        return;
      }

      mutateTaskItem(item.asin, (entry) => ({
        ...entry,
        amazon: {
          status: 'persisted',
          filledCount: entry.amazon.filledCount || 0,
          updatedAt: Date.now()
        }
      }));
    } catch (err) {
      const msg = err instanceof Error ? err.message : '确认失败';
      if (isConfirmTokenErrorMessage(msg)) {
        mutateTaskItem(item.asin, (entry) => ({
          ...entry,
          amazon: {
            ...entry.amazon,
            status: 'pending_confirm',
            confirmTokenExpiresAt: 0,
            selectedFieldsInFlight: undefined,
            error: '确认凭证已过期或失效，请点击“重建预览”后再人工确认',
            updatedAt: Date.now()
          }
        }));
        return;
      }
      if (isSessionExpiredError(err)) {
        mutateTaskItem(item.asin, (entry) => ({
          ...entry,
          amazon: {
            ...entry.amazon,
            status: 'pending_confirm',
            selectedFieldsInFlight: undefined,
            error: '登录已过期，请重新登录后再确认',
            updatedAt: Date.now()
          }
        }));
        return;
      }
      mutateTaskItem(item.asin, (entry) => ({
        ...entry,
        amazon: {
          ...entry.amazon,
          status: 'pending_confirm',
          selectedFieldsInFlight: undefined,
          error: msg,
          updatedAt: Date.now()
        }
      }));
    }
  };

  const handleConfirmAllDiffs = async () => {
    const cur = taskRef.current;
    if (!cur) return;
    const targets = cur.items.filter(
      (item) =>
        (item.amazon.status === 'pending_confirm' || item.amazon.status === 'confirming') &&
        (item.amazon.pendingDiffs?.length || 0) > 0
    );
    if (targets.length === 0) return;
    setConfirmingAll(true);
    try {
      for (const item of targets) {
        if (cancelledRef.current) break;
        await handleConfirmSingleDiff(item);
      }
    } finally {
      setConfirmingAll(false);
    }
  };

  const handleRetryFailed = () => {
    const cur = taskRef.current;
    if (!cur) return;
    let resetCount = 0;
    const nextItems = cur.items.map((item) => {
      let nextAmazon = item.amazon;
      let nextMonthly = item.monthly;
      if (item.amazon.status === 'failed' && !item.amazon.resolution) {
        resetCount += 1;
        nextAmazon = {
          status: 'pending',
          filledCount: item.amazon.filledCount || 0,
          updatedAt: Date.now()
        };
      }
      if (
        (item.monthly.status === 'failed' && !item.monthly.resolution) ||
        (item.monthly.status === 'collected' && item.monthly.csvTruncated && !item.monthly.csvText)
      ) {
        resetCount += 1;
        nextMonthly = {
          status: 'pending',
          dataRows: 0,
          updatedAt: Date.now()
        };
      }
      return { ...item, amazon: nextAmazon, monthly: nextMonthly };
    });
    if (resetCount === 0) return;
    commitTask({
      ...cur,
      status: 'paused',
      cursor: 0,
      pauseReason: undefined,
      pauseActionUrl: undefined,
      items: nextItems,
      updatedAt: Date.now()
    });
    void runLoop();
  };

  const handleRetrySingleAsin = (asin: string, step?: 'amazon' | 'monthly') => {
    const cur = taskRef.current;
    if (!cur) return;
    const target = asin.toUpperCase();
    const nextItems = cur.items.map((item) => {
      if (item.asin.toUpperCase() !== target) return item;
      const retryAmazon = step === 'amazon' || (!step && item.amazon.status === 'failed');
      const retryMonthly =
        step === 'monthly' ||
        (!step &&
          (item.monthly.status === 'failed' ||
            (item.monthly.status === 'collected' && item.monthly.csvTruncated)));
      return {
        ...item,
        amazon: retryAmazon
          ? {
              status: 'pending' as const,
              filledCount: item.amazon.filledCount || 0,
              updatedAt: Date.now()
            }
          : item.amazon,
        monthly: retryMonthly
          ? {
              status: 'pending' as const,
              dataRows: 0,
              updatedAt: Date.now()
            }
          : item.monthly
      };
    });
    commitTask({
      ...cur,
      status: 'paused',
      cursor: 0,
      pauseReason: undefined,
      pauseActionUrl: undefined,
      items: nextItems,
      updatedAt: Date.now()
    });
    void runLoop();
  };

  const handleRemoveDelisted = async (asin: string, step: 'amazon' | 'monthly') => {
    if (!onRemoveCompetitor) return;
    setResolvingAsin(asin);
    try {
      await onRemoveCompetitor(asin);
      mutateTaskItem(asin, (entry) => ({
        ...entry,
        [step]: {
          ...entry[step],
          resolution: 'removed' as const,
          actionError: undefined,
          updatedAt: Date.now()
        }
      }));
    } catch (err) {
      const msg = err instanceof Error ? err.message : '商品库下架并移出竞品失败';
      mutateTaskItem(asin, (entry) => ({
        ...entry,
        [step]: {
          ...entry[step],
          actionError: msg,
          updatedAt: Date.now()
        }
      }));
    } finally {
      setResolvingAsin('');
    }
  };

  const handleReplaceRedirected = async (
    oldAsin: string,
    newAsin: string,
    step: 'amazon' | 'monthly'
  ) => {
    if (!onReplaceCompetitor) return;
    setResolvingAsin(oldAsin);
    try {
      await onReplaceCompetitor(oldAsin, newAsin);
      mutateTaskItem(oldAsin, (entry) => ({
        ...entry,
        [step]: {
          ...entry[step],
          resolution: 'replaced' as const,
          actionError: undefined,
          updatedAt: Date.now()
        }
      }));
    } catch (err) {
      const msg = err instanceof Error ? err.message : '替换竞品失败';
      mutateTaskItem(oldAsin, (entry) => ({
        ...entry,
        [step]: {
          ...entry[step],
          actionError: msg,
          updatedAt: Date.now()
        }
      }));
    } finally {
      setResolvingAsin('');
    }
  };

  const handleMarkKept = (asin: string, step: 'amazon' | 'monthly') => {
    mutateTaskItem(asin, (entry) => ({
      ...entry,
      [step]: {
        ...entry[step],
        resolution: 'kept' as const,
        actionError: undefined,
        updatedAt: Date.now()
      }
    }));
  };

  const markMonthlySubmitting = (asins: string[], meta?: { batchId?: string }) => {
    const cur = taskRef.current;
    if (!cur) return;
    const set = new Set(asins.map((a) => a.toUpperCase()));
    const next: BatchFetchTaskRecord = {
      ...cur,
      updatedAt: Date.now(),
      items: cur.items.map((item) => {
        if (!set.has(item.asin.toUpperCase())) return item;
        return {
          ...item,
          monthly: {
            ...item.monthly,
            status: 'submitting',
            importBatchId: meta?.batchId || item.monthly.importBatchId,
            error: undefined,
            updatedAt: Date.now()
          }
        };
      })
    };
    commitTask(next);
  };

  const markMonthlyCommitFailed = async (
    asins: string[],
    message: string,
    meta?: { batchId?: string }
  ) => {
    const cur = taskRef.current;
    if (!cur) return;
    const expectedTaskId = cur.taskId;
    const expectedScopeKey = scopeKeyRef.current;

    setVerifyingResume(true);
    try {
      const resolved = await resolveMonthlyCommitFailure({
        task: cur,
        asins,
        errorMessage: message,
        batchIdFallback: meta?.batchId,
        checkImportBatchStatus: onCheckImportBatchStatus,
        guard: {
          expectedTaskId,
          expectedScopeKey,
          getCurrentTask: () => taskRef.current,
          getCurrentScopeKey: () => scopeKeyRef.current,
          isCancelledOrUnmounted: () => !mountedRef.current || cancelledRef.current
        }
      });
      if (!resolved.applied) return;

      commitTask(resolved.task);

      if (resolved.verifiedAsins.length > 0) {
        setStatusNotice(
          `虽然提交响应异常，但服务端已确认批次入库（${resolved.verifiedAsins.length} 款商品），已标记已入库且无需重复导入。`
        );
        const monthlyCollectedOrDone = resolved.task.items.filter(
          (item) =>
            item.monthly.status === 'collected' ||
            item.monthly.status === 'submitting' ||
            item.monthly.status === 'persisted'
        );
        const allMonthlyDone =
          monthlyCollectedOrDone.length > 0 &&
          monthlyCollectedOrDone.every((item) => item.monthly.status === 'persisted');
        if (allMonthlyDone) {
          onMonthlyImportCompleted?.(monthlyCollectedOrDone.length);
          if (isTaskFullySettled(resolved.task)) {
            onClose();
          }
        }
      } else if (resolved.unverifiedAsins.length > 0) {
        setStatusNotice(
          `提交响应异常且暂无法从服务端确认批次状态（${resolved.unverifiedAsins.length} 款商品），已保留提交中状态与批次编号，请核验后再决定是否重新预览。`
        );
      }
    } finally {
      if (mountedRef.current) {
        setVerifyingResume(false);
      }
    }
  };

  const markMonthlyPersisted = (asins: string[]) => {
    const cur = taskRef.current;
    if (!cur) return;
    const set = new Set(asins.map((a) => a.toUpperCase()));
    const next: BatchFetchTaskRecord = {
      ...cur,
      updatedAt: Date.now(),
      items: cur.items.map((item) => {
        if (!set.has(item.asin.toUpperCase())) return item;
        return {
          ...item,
          monthly: {
            ...item.monthly,
            status: 'persisted',
            csvText: undefined,
            csvTruncated: false,
            error: undefined,
            updatedAt: Date.now()
          }
        };
      })
    };
    commitTask(next);

    const monthlyCollectedOrDone = next.items.filter(
      (item) =>
        item.monthly.status === 'collected' ||
        item.monthly.status === 'submitting' ||
        item.monthly.status === 'persisted'
    );
    const allMonthlyDone =
      monthlyCollectedOrDone.length > 0 &&
      monthlyCollectedOrDone.every((item) => item.monthly.status === 'persisted');
    if (allMonthlyDone) {
      onMonthlyImportCompleted?.(monthlyCollectedOrDone.length);
      if (isTaskFullySettled(next)) {
        onClose();
      }
    }
  };

  const handleOpenMonthlyImport = (item: BatchFetchTaskItem) => {
    if (!onImportMonthlyCsv || item.monthly.status === 'persisted' || !item.monthly.csvText) return;
    const file = new File([item.monthly.csvText], `research-monthly-${item.asin}.csv`, {
      type: 'text/csv;charset=utf-8'
    });
    onImportMonthlyCsv(file, () => markMonthlyPersisted([item.asin]), {
      onSubmitting: (meta) => markMonthlySubmitting([item.asin], meta),
      onCommitFailed: (msg, meta) => void markMonthlyCommitFailed([item.asin], msg, meta)
    });
  };

  const handleOpenMergedMonthlyImport = (items: BatchFetchTaskItem[]) => {
    const readyItems = items.filter(
      (item) => item.monthly.status === 'collected' && Boolean(item.monthly.csvText)
    );
    if (!onImportMonthlyCsv || readyItems.length === 0) return;
    const merged = mergeProductMonthlyCsvs(readyItems.map((item) => item.monthly.csvText || ''));
    if (!merged.csvText || merged.keptRows === 0) return;
    const targetAsinList = readyItems.map((item) => item.asin);
    const file = new File(
      [merged.csvText],
      `research-pool-monthly-${researchId}-${targetAsinList.length}asins.csv`,
      { type: 'text/csv;charset=utf-8' }
    );
    onImportMonthlyCsv(file, () => markMonthlyPersisted(targetAsinList), {
      onSubmitting: (meta) => markMonthlySubmitting(targetAsinList, meta),
      onCommitFailed: (msg, meta) => void markMonthlyCommitFailed(targetAsinList, msg, meta)
    });
  };

  if (!open) return null;

  const stats = task ? computeTaskStats(task) : null;
  const savedStats = savedTaskPrompt ? computeTaskStats(savedTaskPrompt) : null;

  const monthlyItems = (task?.items || []).filter(
    (item) =>
      item.monthly.status === 'collected' ||
      item.monthly.status === 'submitting' ||
      item.monthly.status === 'persisted'
  );
  const remainingMonthlyItems = monthlyItems.filter((item) => item.monthly.status !== 'persisted');
  const readyMonthlyItems = remainingMonthlyItems.filter(
    (item) => item.monthly.status === 'collected' && Boolean(item.monthly.csvText)
  );
  const allMonthlyImported = monthlyItems.length > 0 && remainingMonthlyItems.length === 0;

  const pendingDiffItems = (task?.items || []).filter(
    (item) =>
      (item.amazon.status === 'pending_confirm' || item.amazon.status === 'confirming') &&
      (item.amazon.pendingDiffs?.length || 0) > 0
  );

  const noDataItems = (task?.items || []).flatMap((item) => {
    const rows: Array<{
      asin: string;
      roleLabel: string;
      step: 'amazon' | 'monthly';
      reason: string;
    }> = [];
    if (item.amazon.status === 'no_data') {
      rows.push({
        asin: item.asin,
        roleLabel: item.roleLabel,
        step: 'amazon',
        reason: item.amazon.noDataReason || 'Amazon 页面未解析到可用商品资料'
      });
    }
    if (item.monthly.status === 'no_data') {
      rows.push({
        asin: item.asin,
        roleLabel: item.roleLabel,
        step: 'monthly',
        reason: item.monthly.noDataReason || '卖家精灵该单子体暂无任何月度销量数据'
      });
    }
    return rows;
  });

  const skippedAsins = (task?.items || [])
    .filter((item) => !item.launchDateSaved && item.amazon.status === 'skipped' && item.monthly.status === 'skipped')
    .map((item) => item.asin);

  const failureItems = (task?.items || []).flatMap((item) => {
    const rows: Array<{
      asin: string;
      roleLabel: string;
      isPrimary: boolean;
      step: 'amazon' | 'monthly';
      message: string;
      redirectedAsin?: string;
      resolution?: 'removed' | 'replaced' | 'kept';
      actionError?: string;
    }> = [];
    if (item.amazon.status === 'failed') {
      rows.push({
        asin: item.asin,
        roleLabel: item.roleLabel,
        isPrimary: item.isPrimary,
        step: 'amazon',
        message: item.amazon.error || 'Amazon 采集失败',
        redirectedAsin: item.amazon.redirectedAsin,
        resolution: item.amazon.resolution,
        actionError: item.amazon.actionError
      });
    }
    if (item.monthly.status === 'failed') {
      rows.push({
        asin: item.asin,
        roleLabel: item.roleLabel,
        isPrimary: item.isPrimary,
        step: 'monthly',
        message: item.monthly.error || '月度趋势采集失败',
        resolution: item.monthly.resolution,
        actionError: item.monthly.actionError
      });
    }
    return rows;
  });

  const unresolvedFailures = failureItems.filter((f) => !f.resolution);
  const amazonFailures = failureItems.filter((f) => f.step === 'amazon');
  const unresolvedAmazonFailures = amazonFailures.filter((f) => !f.resolution);
  const monthlyFailures = failureItems.filter((f) => f.step === 'monthly');
  const unresolvedMonthlyFailures = monthlyFailures.filter((f) => !f.resolution);
  const allFailed = Boolean(
    task &&
    task.status === 'done' &&
    failureItems.length > 0 &&
    stats &&
    stats.successCount === 0 &&
    pendingDiffItems.length === 0 &&
    monthlyItems.length === 0
  );
  const distinctFailureReasons = Array.from(
    new Set(failureItems.map((f) => f.message.trim()).filter(Boolean))
  ).slice(0, 2);
  const canContinueQueue = Boolean(task && task.status === 'paused' && hasPendingAcquisition(task));

  return (
    <div className='mb-5 space-y-3 rounded-xl border border-primary/25 bg-primary/[0.03] p-4 text-xs'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex flex-wrap items-center gap-2'>
          <span className='font-semibold text-foreground'>
            {scopeLabel
              ? `${scopeLabel}批量补齐（共 ${scopedSubjects.length} 款商品）`
              : `全池批量获取（共 ${scopedSubjects.length} 款商品）`}
          </span>
          <span className='rounded bg-muted px-1.5 py-0.5 text-[11px] text-muted-foreground'>
            串行节流防风控 · 刷新可续跑 · 空字段自动入库 · 冲突人工确认
          </span>
          {targetAsins && targetAsins.length > 0 && onClearScope && !task ? (
            <Button
              type='button'
              variant='link'
              size='xs'
              onClick={onClearScope}
              className='h-auto px-0 text-[11px]'
            >
              切换为全池 ({subjects.length})
            </Button>
          ) : null}
        </div>
        <Button
          type='button'
          variant='ghost'
          size='icon-xs'
          onClick={() => {
            if (runningRef.current) {
              pausedRef.current = true;
            }
            onClose();
          }}
          className='text-muted-foreground hover:text-foreground'
          aria-label='关闭批量获取面板'
        >
          <Icons.close className='size-3.5' aria-hidden='true' />
        </Button>
      </div>

      {lockedByOtherTab ? (
        <div
          role='alert'
          className='flex flex-wrap items-center justify-between gap-2 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-destructive'
        >
          <span>
            另一标签页正在执行或恢复此批量采集任务，为避免重复采集和重复提交，当前标签页已禁止并发执行。
          </span>
        </div>
      ) : null}

      {lockUnavailableError ? (
        <div
          role='alert'
          className='rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-destructive'
        >
          {lockUnavailableError}
        </div>
      ) : null}

      {storageWarning ? (
        <div
          role='status'
          className='rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-amber-900 dark:text-amber-200'
        >
          {storageWarning}
        </div>
      ) : null}

      {statusNotice ? (
        <div
          role='status'
          className='rounded-md border border-emerald-500/35 bg-emerald-500/10 px-3 py-2 text-emerald-900 dark:text-emerald-200'
        >
          {statusNotice}
        </div>
      ) : null}

      {!task && savedTaskPrompt && savedStats ? (
        <div className='space-y-2.5 rounded-lg border border-primary/35 bg-card p-3'>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <div className='space-y-0.5'>
              <div className='font-medium text-foreground'>
                检测到未完成的批量采集任务（更新于 {formatSavedTime(savedTaskPrompt.updatedAt)}）
              </div>
              <div className='text-muted-foreground'>
                进度 {savedStats.completedCount} / {savedStats.totalCount}
                {savedStats.persistedCount > 0 ? ` · 已入库 ${savedStats.persistedCount}` : ''}
                {savedStats.collectedMonthlyCount > 0
                  ? ` · 已采集待导入 ${savedStats.collectedMonthlyCount}`
                  : ''}
                {savedStats.pendingConfirmCount > 0
                  ? ` · 待人工确认 ${savedStats.pendingConfirmCount}`
                  : ''}
                {savedStats.submittingCount > 0
                  ? ` · 提交结果待核验 ${savedStats.submittingCount}`
                  : ''}
                {savedStats.unresolvedFailureCount > 0
                  ? ` · 待处理失败 ${savedStats.unresolvedFailureCount}`
                  : ''}
              </div>
            </div>
            <div className='flex flex-wrap items-center gap-1.5'>
              <Button
                type='button'
                size='sm'
                disabled={lockedByOtherTab || verifyingResume}
                onClick={() => void handleResumeSavedTask(hasPendingAcquisition(savedTaskPrompt))}
              >
                {verifyingResume
                  ? '核验服务端状态中…'
                  : hasPendingAcquisition(savedTaskPrompt)
                    ? '恢复并继续未完成步骤'
                    : '恢复待确认 / 待导入结果'}
              </Button>
              {hasPendingAcquisition(savedTaskPrompt) ? (
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  disabled={lockedByOtherTab || verifyingResume}
                  onClick={() => void handleResumeSavedTask(false)}
                >
                  仅查看已采集结果
                </Button>
              ) : null}
              <Button
                type='button'
                variant='destructive'
                size='sm'
                disabled={verifyingResume}
                onClick={handleDiscardSavedTask}
              >
                放弃任务
              </Button>
            </div>
          </div>
          <p className='text-[11px] text-muted-foreground'>
            恢复将跳过已完成步骤，不会重复提交已入库商品；所有待确认字段变更和月度导入仍需人工确认。
          </p>
        </div>
      ) : null}

      {!task ? (
        <div className='flex flex-wrap items-center justify-between gap-3'>
          <div className='flex flex-wrap items-center gap-4'>
            <label
              htmlFor={`${baseId}-amazon`}
              className='inline-flex cursor-pointer items-center gap-1.5'
            >
              <input
                id={`${baseId}-amazon`}
                type='checkbox'
                aria-label='批量获取 Amazon 基础资料'
                checked={fetchAmazon}
                onChange={(e) => setFetchAmazon(e.target.checked)}
              />
              <span>Amazon 基础资料</span>
            </label>
            <label
              htmlFor={`${baseId}-monthly`}
              className='inline-flex cursor-pointer items-center gap-1.5'
            >
              <input
                id={`${baseId}-monthly`}
                type='checkbox'
                aria-label='批量获取卖家精灵月度趋势'
                checked={fetchMonthly}
                onChange={(e) => setFetchMonthly(e.target.checked)}
              />
              <span>卖家精灵月度趋势（逐个预览并导入）</span>
            </label>
            {marketplace === 'US' ? (
              <label className='inline-flex cursor-pointer items-center gap-1.5'>
                <input
                  type='checkbox'
                  aria-label='卖家精灵补齐空缺上架日期并自动保存'
                  checked={fillDates}
                  onChange={(e) => setFillDates(e.target.checked)}
                />
                卖家精灵补齐上架日期（仅空值，自动保存）
              </label>
            ) : null}
            <label
              htmlFor={`${baseId}-missing`}
              className='inline-flex cursor-pointer items-center gap-1.5 text-muted-foreground'
            >
              <input
                id={`${baseId}-missing`}
                type='checkbox'
                aria-label='仅获取缺失资料的商品'
                checked={missingOnly}
                onChange={(e) => setMissingOnly(e.target.checked)}
              />
              <span>仅获取缺失商品（月度不足 6 期或基础资料不全）</span>
            </label>
          </div>
          <Button
            type='button'
            size='sm'
            disabled={
              (!fetchAmazon && !fetchMonthly && !datesEnabled) || scopedSubjects.length === 0 || lockedByOtherTab
            }
            onClick={() => startBatch(scopedSubjects)}
          >
            {!fetchAmazon && !fetchMonthly && datesEnabled
              ? '仅补齐上架日期'
              : scopeLabel ? `开始补齐 (${scopedSubjects.length})` : '开始批量获取'}
          </Button>
        </div>
      ) : stats ? (
        <div className='space-y-2.5'>
          <TaskProgressBanner
            status={
              task.status === 'running'
                ? 'running'
                : task.status === 'paused' || allFailed
                  ? 'paused'
                  : 'done'
            }
            ariaLabel='批量采集进度'
            value={stats.completedCount}
            max={Math.max(1, stats.totalCount)}
            title={
              task.status === 'running'
                ? `进行中 ${stats.completedCount} / ${stats.totalCount}`
                : task.status === 'paused'
                  ? `已暂停 ${stats.completedCount} / ${stats.totalCount}`
                  : allFailed
                    ? `已结束（全部失败 ${failureItems.length} / ${stats.totalCount}）`
                    : `已完成 ${stats.completedCount} / ${stats.totalCount}`
            }
            meta={
              <>
                {currentAsin ? (
                  <span className='mr-1 font-mono'>
                    {currentAsin} · {currentStepLabel}
                  </span>
                ) : null}
                <span>
                  （有数据 {stats.successCount} · 已入库 {stats.persistedCount} · 待确认{' '}
                  {pendingDiffItems.length} · 待导入 {remainingMonthlyItems.length} · 无数据{' '}
                  {noDataItems.length} · 跳过 {skippedAsins.length} · 失败 {failureItems.length}
                  {stats.filledTotal > 0 ? ` · 自动补空 ${stats.filledTotal} 字段` : ''}）
                </span>
              </>
            }
            actions={
              <>
                {task.status === 'running' ? (
                  <Button
                    type='button'
                    variant='outline'
                    size='xs'
                    onClick={() => {
                      pausedRef.current = true;
                    }}
                  >
                    暂停
                  </Button>
                ) : null}
                {canContinueQueue ? (
                  <Button
                    type='button'
                    size='xs'
                    disabled={lockedByOtherTab}
                    onClick={() => void runLoop()}
                  >
                    继续队列
                  </Button>
                ) : null}
                {task.status === 'running' || task.status === 'paused' ? (
                  <Button type='button' variant='destructive' size='xs' onClick={handleCancelTask}>
                    取消任务
                  </Button>
                ) : null}
                {task.status !== 'running' && unresolvedFailures.length > 0 ? (
                  <Button
                    type='button'
                    variant='outline'
                    size='xs'
                    disabled={lockedByOtherTab}
                    onClick={handleRetryFailed}
                  >
                    重试待处理失败项（{unresolvedFailures.length}）
                  </Button>
                ) : null}
                {task.status === 'done' ? (
                  <Button
                    type='button'
                    variant='outline'
                    size='xs'
                    onClick={handleDiscardSavedTask}
                  >
                    重新配置
                  </Button>
                ) : null}
              </>
            }
          >
            {task.pauseReason ? (
              <div
                role='alert'
                className='flex flex-wrap items-center justify-between gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-amber-900 dark:text-amber-200'
              >
                <span>{task.pauseReason}</span>
                {canContinueQueue &&
                task.skippableMonthlyAsin &&
                task.items[task.cursor]?.asin === task.skippableMonthlyAsin &&
                task.items[task.cursor].monthly.status === 'pending' ? (
                  <Button
                    type='button'
                    variant='outline'
                    size='xs'
                    disabled={lockedByOtherTab}
                    onClick={() => void runLoop(task.skippableMonthlyAsin)}
                  >
                    跳过当前商品并继续
                  </Button>
                ) : null}
                {task.pauseActionUrl ? (
                  <Button
                    type='button'
                    variant='outline'
                    size='xs'
                    onClick={() => void openLoginTabViaExtension(task.pauseActionUrl!)}
                  >
                    前往登录 / 验证
                  </Button>
                ) : null}
              </div>
            ) : allFailed ? (
              <div
                role='alert'
                className='flex flex-wrap items-center justify-between gap-2 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-destructive'
              >
                <span>
                  本次批量获取全部失败：
                  {distinctFailureReasons.join('；') || '请检查扩展与目标站点登录状态后重试。'}
                </span>
                {monthlyFailures.length > 0 ? (
                  <Button
                    type='button'
                    variant='outline'
                    size='xs'
                    onClick={() => void openLoginTabViaExtension(SELLERSPRITE_LOGIN_URL)}
                  >
                    前往卖家精灵登录
                  </Button>
                ) : null}
              </div>
            ) : null}
          </TaskProgressBanner>

          {monthlyItems.length > 0 && task.status !== 'running' && onImportMonthlyCsv ? (
            <div className='space-y-2 rounded-md border border-emerald-500/35 bg-emerald-500/10 px-3 py-2 text-emerald-900 dark:text-emerald-200'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <p role='status' className='font-medium'>
                  {allMonthlyImported
                    ? `导入完成：全部 ${monthlyItems.length} 款商品的月度趋势已入库。`
                    : `已采集 ${monthlyItems.length} 款商品的月度趋势（待导入 ${remainingMonthlyItems.length} 款 · 共 ${remainingMonthlyItems.reduce((sum, item) => sum + item.monthly.dataRows, 0)} 期数据），支持一键整体导入，也可逐个预览确认。`}
                </p>
                {allMonthlyImported ? (
                  <span className='inline-flex items-center rounded bg-emerald-600/15 px-2.5 py-1 font-semibold text-emerald-800 dark:text-emerald-200'>
                    已入库
                  </span>
                ) : readyMonthlyItems.length > 1 ? (
                  <Button
                    type='button'
                    size='xs'
                    onClick={() => handleOpenMergedMonthlyImport(readyMonthlyItems)}
                    className='bg-emerald-600 font-semibold text-white shadow-2xs hover:bg-emerald-700'
                  >
                    一键整体导入全部（{readyMonthlyItems.length} 款）
                  </Button>
                ) : null}
              </div>
              {!allMonthlyImported ? (
                <ul className='space-y-2'>
                  {monthlyItems.map((item) => {
                    const mStatus = item.monthly.status;
                    const subj = subjectByAsin.get(item.asin.trim().toUpperCase());
                    return (
                      <li
                        key={item.asin}
                        className='flex flex-wrap items-start justify-between gap-2'
                      >
                        <div
                          className={cn('min-w-0 flex-1', mStatus === 'persisted' && 'opacity-70')}
                        >
                          <ProductIdentity
                            variant='compact'
                            asin={item.asin}
                            marketplace={marketplace}
                            imageUrl={subj?.product.imageUrl}
                            titleZh={subj?.product.titleZh}
                            titleEn={subj?.product.titleEn}
                            title={subj?.product.title}
                            sellerRegion={subj?.product.sellerRegion}
                            sellerName={subj?.product.sellerName}
                            badges={
                              <>
                                <span className='rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground'>
                                  {item.roleLabel} · {item.monthly.dataRows} 期
                                </span>
                                <span className='rounded bg-background/80 px-1.5 py-0.5 text-[10px] font-medium'>
                                  {mStatus === 'persisted'
                                    ? '已成功入库'
                                    : mStatus === 'submitting'
                                      ? '提交中'
                                      : item.monthly.csvTruncated
                                        ? '暂存超限 · 需重新采集'
                                        : '已采集 · 待确认导入'}
                                </span>
                              </>
                            }
                          />
                          {item.monthly.error ? (
                            <div className='mt-1 text-[11px] text-destructive'>
                              {item.monthly.error}
                            </div>
                          ) : null}
                        </div>
                        {mStatus === 'persisted' ? (
                          <span className='inline-flex items-center rounded border border-emerald-600/30 bg-emerald-500/15 px-2.5 py-1 font-medium text-emerald-800 dark:text-emerald-200'>
                            已入库
                          </span>
                        ) : mStatus === 'submitting' ? (
                          <div className='flex flex-wrap items-center gap-1.5'>
                            {item.monthly.importBatchId && onCheckImportBatchStatus ? (
                              <Button
                                type='button'
                                variant='outline'
                                size='xs'
                                disabled={verifyingResume}
                                onClick={() => void handleReverifyMonthlyBatches()}
                                aria-label={`核验 ${item.asin} 的导入批次状态`}
                                className='border-amber-600/40 text-amber-900 hover:bg-amber-500/15 dark:text-amber-200'
                              >
                                {verifyingResume ? '核验中…' : '核验批次状态'}
                              </Button>
                            ) : null}
                            {item.monthly.csvText ? (
                              <Button
                                type='button'
                                variant='outline'
                                size='xs'
                                onClick={() => handleOpenMonthlyImport(item)}
                                aria-label={`人工核对后重新预览 ${item.asin}`}
                                className='border-emerald-600/40 text-emerald-800 hover:bg-emerald-500/15 dark:text-emerald-200'
                              >
                                人工核对后重新预览
                              </Button>
                            ) : (
                              <span className='inline-flex items-center rounded border border-amber-600/30 bg-amber-500/15 px-2.5 py-1 font-medium text-amber-800 dark:text-amber-200'>
                                结果待核验
                              </span>
                            )}
                          </div>
                        ) : item.monthly.csvTruncated || !item.monthly.csvText ? (
                          <Button
                            type='button'
                            variant='outline'
                            size='xs'
                            disabled={lockedByOtherTab}
                            onClick={() => handleRetrySingleAsin(item.asin, 'monthly')}
                            aria-label={`重新采集 ${item.asin} 的月度趋势`}
                            className='border-amber-600/40 text-amber-900 hover:bg-amber-500/15 dark:text-amber-200'
                          >
                            重新采集
                          </Button>
                        ) : (
                          <Button
                            type='button'
                            variant={readyMonthlyItems.length > 1 ? 'outline' : 'default'}
                            size='xs'
                            onClick={() => handleOpenMonthlyImport(item)}
                            aria-label={`单个导入月度趋势 ${item.asin}`}
                            className={
                              readyMonthlyItems.length > 1
                                ? 'border-emerald-600/40 text-emerald-800 hover:bg-emerald-500/15 dark:text-emerald-200'
                                : 'bg-emerald-600 text-white hover:bg-emerald-700'
                            }
                          >
                            单个导入月度趋势
                          </Button>
                        )}
                      </li>
                    );
                  })}
                </ul>
              ) : null}
            </div>
          ) : null}

          {pendingDiffItems.length > 0 ? (
            <div className='space-y-2 rounded-lg border bg-card p-3'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <span className='font-medium'>
                  待确认字段变更（{pendingDiffItems.length} 款商品存在已有字段更新）
                </span>
                <Button
                  type='button'
                  size='xs'
                  disabled={confirmingAll || Boolean(rebuildingAsin)}
                  onClick={() => void handleConfirmAllDiffs()}
                >
                  {confirmingAll ? '应用中…' : '一键全部采用'}
                </Button>
              </div>
              <div className='max-h-48 space-y-1.5 overflow-y-auto'>
                {pendingDiffItems.map((item) => {
                  const diffs = item.amazon.pendingDiffs || [];
                  const expired = isConfirmTokenExpired(item.amazon);
                  const isConfirming = item.amazon.status === 'confirming';
                  const isRebuilding = rebuildingAsin === item.asin;
                  const subj = subjectByAsin.get(item.asin.trim().toUpperCase());
                  return (
                    <div
                      key={item.asin}
                      className='flex flex-wrap items-start justify-between gap-2 rounded border bg-muted/20 px-2.5 py-2'
                    >
                      <div className='min-w-0 flex-1 space-y-1'>
                        <ProductIdentity
                          variant='compact'
                          asin={item.asin}
                          marketplace={marketplace}
                          imageUrl={subj?.product.imageUrl}
                          titleZh={subj?.product.titleZh}
                          titleEn={subj?.product.titleEn}
                          title={subj?.product.title}
                          sellerRegion={subj?.product.sellerRegion}
                          sellerName={subj?.product.sellerName}
                          badges={
                            <>
                              <span className='rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground'>
                                {item.roleLabel}
                              </span>
                              <span className='rounded bg-muted px-1.5 py-0.5 text-[10px] font-medium text-muted-foreground'>
                                {isConfirming
                                  ? '提交中 · 结果待核验'
                                  : expired
                                    ? '确认凭证已过期'
                                    : '待人工确认'}
                              </span>
                            </>
                          }
                        />
                        <div className='text-[11px] text-muted-foreground'>
                          变更字段：{diffs.map((d) => d.label || d.field).join('、')}
                        </div>
                        <details className='mt-1'>
                          <summary className='cursor-pointer'>
                            预览字段变更（{diffs.length} 项）
                          </summary>
                          <ul className='mt-1 space-y-1'>
                            {diffs.map((diff) => (
                              <li key={diff.field}>
                                {diff.label || diff.field}：原值 {diff.currentDisplay || '空'} →
                                新值 {diff.incomingDisplay || '空'}
                              </li>
                            ))}
                          </ul>
                        </details>
                        {item.amazon.error ? (
                          <div className='mt-1 text-destructive'>{item.amazon.error}</div>
                        ) : null}
                      </div>
                      <div className='flex items-center gap-1.5'>
                        {expired ? (
                          <Button
                            type='button'
                            variant='outline'
                            size='xs'
                            disabled={confirmingAll || isRebuilding}
                            onClick={() => void handleRebuildAmazonPreview(item.asin)}
                            aria-label={`重建预览 ${item.asin}`}
                            className='border-amber-500/40 bg-amber-500/10 text-amber-900 hover:bg-amber-500/20 dark:text-amber-200'
                          >
                            {isRebuilding ? '重建中…' : '重建预览'}
                          </Button>
                        ) : (
                          <Button
                            type='button'
                            variant='outline'
                            size='xs'
                            disabled={confirmingAll || isRebuilding}
                            onClick={() => void handleConfirmSingleDiff(item)}
                            aria-label={
                              isConfirming
                                ? `核验并采用 ${item.asin}`
                                : `采用 ${item.asin} 的字段变更`
                            }
                          >
                            {isConfirming ? '核验并采用' : '采用'}
                          </Button>
                        )}
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>
          ) : null}

          {noDataItems.length > 0 ? (
            <div className='space-y-1.5 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-amber-950 dark:text-amber-200'>
              <div className='font-medium'>
                以下 {noDataItems.length} 个单子体全无数据（未写入）：
              </div>
              <ul className='max-h-44 space-y-2 overflow-y-auto text-[11px]'>
                {noDataItems.map((item, idx) => {
                  const subj = subjectByAsin.get(item.asin.trim().toUpperCase());
                  return (
                    <li key={`${item.asin}-${item.step}-${idx}`} className='space-y-0.5'>
                      <ProductIdentity
                        variant='compact'
                        asin={item.asin}
                        marketplace={marketplace}
                        imageUrl={subj?.product.imageUrl}
                        titleZh={subj?.product.titleZh}
                        titleEn={subj?.product.titleEn}
                        title={subj?.product.title}
                        sellerRegion={subj?.product.sellerRegion}
                        sellerName={subj?.product.sellerName}
                        badges={
                          <span className='rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px]'>
                            {item.roleLabel}
                          </span>
                        }
                      />
                      <div className='pl-[52px] text-[11px] opacity-85'>{item.reason}</div>
                    </li>
                  );
                })}
              </ul>
            </div>
          ) : null}

          {skippedAsins.length > 0 && task.status === 'done' ? (
            <details className='rounded-md border bg-muted/30 px-3 py-1.5 text-muted-foreground'>
              <summary className='cursor-pointer font-medium'>
                已跳过 {skippedAsins.length}{' '}
                款（已有较完整数据，取消“仅获取缺失商品”可强制全量同步）
              </summary>
              <p className='mt-1 font-mono text-[11px]'>{skippedAsins.join('、')}</p>
            </details>
          ) : null}

          {monthlyFailures.length > 0 ? (
            <div className='space-y-2 rounded-lg border border-destructive/35 bg-destructive/[0.04] p-3'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <span className='font-medium text-destructive'>
                  月度趋势获取失败（待处理 {unresolvedMonthlyFailures.length} / 共{' '}
                  {monthlyFailures.length} 条）
                </span>
                <div className='flex flex-wrap items-center gap-2'>
                  <span className='text-[11px] text-muted-foreground'>
                    通常由卖家精灵未登录、会话过期或接口权限不足导致，不影响商品是否下架
                  </span>
                  <Button
                    type='button'
                    variant='outline'
                    size='xs'
                    onClick={() => void openLoginTabViaExtension(SELLERSPRITE_LOGIN_URL)}
                  >
                    前往卖家精灵登录
                  </Button>
                </div>
              </div>
              <ul className='max-h-56 space-y-2 overflow-y-auto text-[11px]'>
                {monthlyFailures.map((f, idx) => {
                  const busyRow = resolvingAsin === f.asin;
                  const subj = subjectByAsin.get(f.asin.trim().toUpperCase());
                  return (
                    <li
                      key={`${f.asin}-${f.step}-${idx}`}
                      className='flex flex-wrap items-start justify-between gap-2 rounded-md border bg-card px-2.5 py-2'
                    >
                      <div className='min-w-0 flex-1 space-y-1'>
                        <ProductIdentity
                          variant='compact'
                          asin={f.asin}
                          marketplace={marketplace}
                          imageUrl={subj?.product.imageUrl}
                          titleZh={subj?.product.titleZh}
                          titleEn={subj?.product.titleEn}
                          title={subj?.product.title}
                          sellerRegion={subj?.product.sellerRegion}
                          sellerName={subj?.product.sellerName}
                          badges={
                            <>
                              <span className='rounded bg-muted px-1 py-0.5 text-[10px] text-muted-foreground'>
                                {f.roleLabel}
                              </span>
                              <span className='rounded bg-muted px-1 py-0.5 text-[10px] text-muted-foreground'>
                                月度趋势
                              </span>
                            </>
                          }
                        />
                        <div className='text-destructive'>{f.message}</div>
                        {f.actionError ? (
                          <div className='mt-0.5 text-destructive'>{f.actionError}</div>
                        ) : null}
                      </div>
                      <div className='flex flex-wrap items-center gap-1.5'>
                        {f.resolution === 'kept' ? (
                          <span className='rounded bg-muted px-2 py-0.5 font-medium text-muted-foreground'>
                            已忽略
                          </span>
                        ) : (
                          <>
                            <Button
                              type='button'
                              variant='outline'
                              size='xs'
                              disabled={busyRow}
                              onClick={() => handleMarkKept(f.asin, f.step)}
                              aria-label={`忽略 ${f.asin} 月度失败`}
                              className='text-muted-foreground hover:text-foreground'
                            >
                              暂不处理
                            </Button>
                            <Button
                              type='button'
                              variant='outline'
                              size='xs'
                              disabled={busyRow || task.status === 'running' || lockedByOtherTab}
                              onClick={() => handleRetrySingleAsin(f.asin, f.step)}
                              aria-label={`重试 ${f.asin}`}
                            >
                              重试
                            </Button>
                          </>
                        )}
                      </div>
                    </li>
                  );
                })}
              </ul>
            </div>
          ) : null}

          {amazonFailures.length > 0 ? (
            <div className='space-y-2 rounded-lg border border-destructive/35 bg-destructive/[0.04] p-3'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <span className='font-medium text-destructive'>
                  异常 / 疑似下架或重定向商品（待人工确认 {unresolvedAmazonFailures.length} / 共{' '}
                  {amazonFailures.length} 条）
                </span>
                <span className='text-[11px] text-muted-foreground'>
                  核实后可从商品库下架并移出竞品、替换 ASIN 或确认保留；下架保留已有资料和历史
                </span>
              </div>
              <ul className='max-h-56 space-y-2 overflow-y-auto text-[11px]'>
                {amazonFailures.map((f, idx) => {
                  const busyRow = resolvingAsin === f.asin;
                  const subj = subjectByAsin.get(f.asin.trim().toUpperCase());
                  return (
                    <li
                      key={`${f.asin}-${f.step}-${idx}`}
                      className='flex flex-wrap items-start justify-between gap-2 rounded-md border bg-card px-2.5 py-2'
                    >
                      <div className='min-w-0 flex-1 space-y-1'>
                        <ProductIdentity
                          variant='compact'
                          asin={f.asin}
                          marketplace={marketplace}
                          imageUrl={subj?.product.imageUrl}
                          titleZh={subj?.product.titleZh}
                          titleEn={subj?.product.titleEn}
                          title={subj?.product.title}
                          sellerRegion={subj?.product.sellerRegion}
                          sellerName={subj?.product.sellerName}
                          badges={
                            <>
                              <span className='rounded bg-muted px-1 py-0.5 text-[10px] text-muted-foreground'>
                                {f.roleLabel}
                              </span>
                              <span className='rounded bg-muted px-1 py-0.5 text-[10px] text-muted-foreground'>
                                {f.step === 'amazon' ? 'Amazon资料' : '月度趋势'}
                              </span>
                            </>
                          }
                        />
                        <div className='text-muted-foreground'>{f.message}</div>
                        {f.actionError ? (
                          <div className='mt-0.5 text-destructive'>{f.actionError}</div>
                        ) : null}
                      </div>
                      <div className='flex flex-wrap items-center gap-1.5'>
                        <a
                          href={amazonDpUrl(marketplace, f.asin)}
                          target='_blank'
                          rel='noopener noreferrer'
                          className='rounded border bg-background px-2 py-0.5 text-foreground hover:bg-muted'
                        >
                          打开页面核实
                        </a>
                        {f.redirectedAsin ? (
                          <a
                            href={amazonDpUrl(marketplace, f.redirectedAsin)}
                            target='_blank'
                            rel='noopener noreferrer'
                            className='rounded border bg-background px-2 py-0.5 text-foreground hover:bg-muted'
                          >
                            看新 ASIN ({f.redirectedAsin})
                          </a>
                        ) : null}
                        {f.resolution === 'removed' ? (
                          <span className='rounded bg-emerald-500/15 px-2 py-0.5 font-medium text-emerald-700 dark:text-emerald-300'>
                            已从商品库下架并移出竞品
                          </span>
                        ) : f.resolution === 'replaced' ? (
                          <span className='rounded bg-emerald-500/15 px-2 py-0.5 font-medium text-emerald-700 dark:text-emerald-300'>
                            已替换为 {f.redirectedAsin}
                          </span>
                        ) : f.resolution === 'kept' ? (
                          <span className='rounded bg-muted px-2 py-0.5 font-medium text-muted-foreground'>
                            已人工确认保留
                          </span>
                        ) : (
                          <>
                            {f.redirectedAsin && !f.isPrimary && onReplaceCompetitor ? (
                              <Button
                                type='button'
                                size='xs'
                                disabled={busyRow || task.status === 'running'}
                                onClick={() =>
                                  void handleReplaceRedirected(f.asin, f.redirectedAsin!, f.step)
                                }
                              >
                                {busyRow ? '替换中…' : `替换为 ${f.redirectedAsin}`}
                              </Button>
                            ) : null}
                            {!f.isPrimary && onRemoveCompetitor ? (
                              <Button
                                type='button'
                                variant='destructive'
                                size='xs'
                                disabled={busyRow || task.status === 'running'}
                                onClick={() => void handleRemoveDelisted(f.asin, f.step)}
                              >
                                {busyRow ? '处理中…' : '从商品库下架并移出竞品'}
                              </Button>
                            ) : null}
                            <Button
                              type='button'
                              variant='outline'
                              size='xs'
                              disabled={busyRow}
                              onClick={() => handleMarkKept(f.asin, f.step)}
                              aria-label={`确认保留 ${f.asin}`}
                              className='text-muted-foreground hover:text-foreground'
                            >
                              确认保留
                            </Button>
                            <Button
                              type='button'
                              variant='outline'
                              size='xs'
                              disabled={busyRow || task.status === 'running' || lockedByOtherTab}
                              onClick={() => handleRetrySingleAsin(f.asin, f.step)}
                              aria-label={`重试 ${f.asin}`}
                            >
                              重试
                            </Button>
                          </>
                        )}
                      </div>
                    </li>
                  );
                })}
              </ul>
            </div>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
