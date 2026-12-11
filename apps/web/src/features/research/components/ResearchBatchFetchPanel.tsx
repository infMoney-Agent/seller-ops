'use client';

import { useCallback, useEffect, useRef, useState } from 'react';
import { Icons } from '@/components/icons';
import {
  ExtensionBridgeError,
  fetchAmazonProductViaExtension,
  fetchSellerSpriteProductMonthlyViaExtension,
  openLoginTabViaExtension
} from '@/lib/extension-bridge';
import { cn } from '@/lib/utils';
import type {
  ConfirmResearchAmazonProductDiffsResult,
  FetchResearchProductFromAmazonResult,
  ResearchProduct
} from '../types';

export interface BatchSubjectItem {
  asin: string;
  roleLabel: string;
  isPrimary: boolean;
  product: ResearchProduct;
  monthlyPointCount: number;
}

interface PendingBatchDiffItem {
  asin: string;
  roleLabel: string;
  filledCount: number;
  confirmToken: string;
  pendingDiffs: FetchResearchProductFromAmazonResult['pendingDiffs'];
  confirmed?: boolean;
  error?: string;
}

interface BatchFailureItem {
  asin: string;
  roleLabel: string;
  isPrimary: boolean;
  step: 'amazon' | 'monthly';
  message: string;
  redirectedAsin?: string;
  resolution?: 'removed' | 'replaced' | 'kept';
  actionError?: string;
}

interface BatchNoDataItem {
  asin: string;
  roleLabel: string;
  step: 'amazon' | 'monthly';
  reason: string;
}

interface Props {
  open: boolean;
  preset?: 'all' | 'monthly' | 'missing';
  scopeLabel?: string;
  targetAsins?: string[];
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
  onImportMonthlyCsv?: (file: File, onCommitted?: () => void) => void;
  onMonthlyImportCompleted?: (count: number) => void;
  onRemoveCompetitor?: (asin: string) => Promise<void>;
  onReplaceCompetitor?: (oldAsin: string, newAsin: string) => Promise<void>;
  onClearScope?: () => void;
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

function countCsvDataRows(raw: string): number {
  const lines = raw
    .replace(/^\uFEFF/, '')
    .split(/\r?\n/)
    .filter((line) => line.trim().length > 0);
  return Math.max(0, lines.length - 1);
}

function parseCsvFields(line: string): string[] {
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

function mergeProductMonthlyCsvs(csvTexts: string[]): { csvText: string; keptRows: number } {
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
      headerLine = lines[0];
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
      keptLines.push(lines[i]);
    }
  }

  return {
    csvText: headerLine ? [headerLine, ...keptLines].join('\n') : '',
    keptRows: keptLines.length
  };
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

export function ResearchBatchFetchPanel({
  open,
  preset = 'all',
  scopeLabel,
  targetAsins,
  marketplace,
  researchId,
  subjects,
  onFetchAmazonToBackend,
  onConfirmAmazonDiffs,
  onImportMonthlyCsv,
  onMonthlyImportCompleted,
  onRemoveCompetitor,
  onReplaceCompetitor,
  onClearScope,
  onClose
}: Props) {
  const [fetchAmazon, setFetchAmazon] = useState(preset !== 'monthly');
  const [fetchMonthly, setFetchMonthly] = useState(true);
  const [missingOnly, setMissingOnly] = useState(preset === 'missing');

  const [status, setStatus] = useState<'idle' | 'running' | 'paused' | 'done'>('idle');

  const scopedSubjects =
    targetAsins && targetAsins.length > 0
      ? (() => {
          const allowSet = new Set(targetAsins.map((a) => a.toUpperCase()));
          return subjects.filter((s) => allowSet.has(s.asin.toUpperCase()));
        })()
      : subjects;

  useEffect(() => {
    if (!open || status !== 'idle') return;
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
  }, [open, preset, status]);
  const [currentAsin, setCurrentAsin] = useState('');
  const [currentStepLabel, setCurrentStepLabel] = useState('');
  const [totalCount, setTotalCount] = useState(0);
  const [completedCount, setCompletedCount] = useState(0);
  const [successCount, setSuccessCount] = useState(0);
  const [skippedAsins, setSkippedAsins] = useState<string[]>([]);
  const [filledTotal, setFilledTotal] = useState(0);
  const [noDataItems, setNoDataItems] = useState<BatchNoDataItem[]>([]);
  const [failures, setFailures] = useState<BatchFailureItem[]>([]);
  const [pendingDiffItems, setPendingDiffItems] = useState<PendingBatchDiffItem[]>([]);
  const [pauseReason, setPauseReason] = useState('');
  const [pauseActionUrl, setPauseActionUrl] = useState('');
  const [confirmingAll, setConfirmingAll] = useState(false);
  const [resolvingAsin, setResolvingAsin] = useState('');
  const [monthlyItems, setMonthlyItems] = useState<
    Array<{ asin: string; roleLabel: string; csvText: string; dataRows: number }>
  >([]);
  const [importedMonthlyAsins, setImportedMonthlyAsins] = useState<string[]>([]);

  const queueRef = useRef<BatchSubjectItem[]>([]);
  const cursorRef = useRef(0);
  const pausedRef = useRef(false);
  const cancelledRef = useRef(false);
  const runningRef = useRef(false);

  useEffect(() => {
    return () => {
      cancelledRef.current = true;
    };
  }, []);

  const runLoop = useCallback(async () => {
    if (runningRef.current) return;
    runningRef.current = true;
    pausedRef.current = false;
    cancelledRef.current = false;
    setStatus('running');
    setPauseReason('');
    setPauseActionUrl('');

    while (cursorRef.current < queueRef.current.length) {
      if (cancelledRef.current) {
        setStatus('idle');
        setCurrentAsin('');
        setCurrentStepLabel('');
        runningRef.current = false;
        return;
      }
      if (pausedRef.current) {
        setStatus('paused');
        runningRef.current = false;
        return;
      }

      const item = queueRef.current[cursorRef.current];
      setCurrentAsin(item.asin);

      const needAmazon = fetchAmazon && (!missingOnly || isMissingResearchProfile(item.product));
      const needMonthly = fetchMonthly && (!missingOnly || item.monthlyPointCount < 6);

      if (!needAmazon && !needMonthly) {
        setSkippedAsins((prev) => [...prev, item.asin]);
        setCompletedCount((c) => c + 1);
        cursorRef.current += 1;
        continue;
      }

      let itemSucceeded = true;
      let itemHasAnyData = false;

      if (needAmazon) {
        setCurrentStepLabel('采集 Amazon 商品资料');
        try {
          const captured = await fetchAmazonProductViaExtension(item.asin, marketplace);
          const res = await onFetchAmazonToBackend({
            marketplace,
            researchId,
            asin: item.asin,
            pageHtml: captured.pageHtml,
            pageUrl: captured.pageUrl,
            clientSource: captured.clientSource
          });
          const filled = (res.filledFields || []).length;
          const unchanged = (res.unchangedFields || []).length;
          const pending = (res.pendingDiffs || []).length;
          if (filled > 0) {
            setFilledTotal((c) => c + filled);
          }
          if (filled + unchanged + pending === 0) {
            setNoDataItems((prev) => [
              ...prev,
              {
                asin: item.asin,
                roleLabel: item.roleLabel,
                step: 'amazon',
                reason: 'Amazon 页面未解析到可用商品资料'
              }
            ]);
          } else {
            itemHasAnyData = true;
          }
          if (pending > 0 && res.confirmToken) {
            setPendingDiffItems((prev) => [
              ...prev.filter((d) => d.asin !== item.asin),
              {
                asin: item.asin,
                roleLabel: item.roleLabel,
                filledCount: filled,
                confirmToken: res.confirmToken,
                pendingDiffs: res.pendingDiffs
              }
            ]);
          }
        } catch (err) {
          if (
            err instanceof ExtensionBridgeError &&
            (err.code === 'LOGIN_REQUIRED' ||
              err.code === 'CAPTCHA_REQUIRED' ||
              err.code === 'RATE_LIMITED')
          ) {
            pausedRef.current = true;
            setPauseReason(`${item.asin} 需要登录或人机验证：${err.message}`);
            setPauseActionUrl(err.actionUrl || '');
            setStatus('paused');
            runningRef.current = false;
            return;
          }
          itemSucceeded = false;
          const msg = err instanceof Error ? err.message : 'Amazon 采集失败';
          setFailures((prev) => [
            ...prev,
            {
              asin: item.asin,
              roleLabel: item.roleLabel,
              isPrimary: item.isPrimary,
              step: 'amazon',
              message: msg,
              redirectedAsin: extractRedirectedAsin(msg, item.asin)
            }
          ]);
        }
      }

      if (needMonthly && !cancelledRef.current && !pausedRef.current) {
        setCurrentStepLabel('采集卖家精灵月度趋势');
        try {
          const csvRes = await fetchSellerSpriteProductMonthlyViaExtension(item.asin, marketplace);
          const dataRows = countCsvDataRows(csvRes.csvText || '');
          if (dataRows > 0) {
            setMonthlyItems((prev) => [
              ...prev.filter((entry) => entry.asin !== item.asin),
              { asin: item.asin, roleLabel: item.roleLabel, csvText: csvRes.csvText, dataRows }
            ]);
            itemHasAnyData = true;
          } else {
            setNoDataItems((prev) => [
              ...prev,
              {
                asin: item.asin,
                roleLabel: item.roleLabel,
                step: 'monthly',
                reason: '卖家精灵该单子体暂无任何月度销量数据'
              }
            ]);
          }
        } catch (err) {
          if (
            err instanceof ExtensionBridgeError &&
            (err.code === 'LOGIN_REQUIRED' ||
              err.code === 'CAPTCHA_REQUIRED' ||
              err.code === 'RATE_LIMITED')
          ) {
            pausedRef.current = true;
            setPauseReason(`${item.asin} 卖家精灵需要登录/验证：${err.message}`);
            setPauseActionUrl(err.actionUrl || '');
            setStatus('paused');
            runningRef.current = false;
            return;
          }
          itemSucceeded = false;
          setFailures((prev) => [
            ...prev,
            {
              asin: item.asin,
              roleLabel: item.roleLabel,
              isPrimary: item.isPrimary,
              step: 'monthly',
              message: err instanceof Error ? err.message : '月度趋势采集失败'
            }
          ]);
        }
      }

      if (itemSucceeded && itemHasAnyData) {
        setSuccessCount((c) => c + 1);
      }
      setCompletedCount((c) => c + 1);
      cursorRef.current += 1;

      if (
        cursorRef.current < queueRef.current.length &&
        !cancelledRef.current &&
        !pausedRef.current
      ) {
        // 串行随机节流 1.8s ~ 2.8s，降低连续抓取触发风控概率
        setCurrentStepLabel('节流等待中…');
        await sleep(1800 + Math.floor(Math.random() * 1000));
      }
    }

    setCurrentAsin('');
    setCurrentStepLabel('');
    setStatus('done');
    runningRef.current = false;
  }, [fetchAmazon, fetchMonthly, marketplace, missingOnly, onFetchAmazonToBackend, researchId]);

  const startBatch = (targetSubjects: BatchSubjectItem[]) => {
    if ((!fetchAmazon && !fetchMonthly) || targetSubjects.length === 0) return;
    queueRef.current = targetSubjects;
    cursorRef.current = 0;
    setTotalCount(targetSubjects.length);
    setCompletedCount(0);
    setSuccessCount(0);
    setSkippedAsins([]);
    setFilledTotal(0);
    setNoDataItems([]);
    setFailures([]);
    setPendingDiffItems([]);
    setMonthlyItems([]);
    setImportedMonthlyAsins([]);
    void runLoop();
  };

  const unresolvedFailures = failures.filter((f) => !f.resolution);

  const handleRetryFailed = () => {
    const failedSet = new Set(unresolvedFailures.map((f) => f.asin));
    const retryItems = subjects.filter((s) => failedSet.has(s.asin));
    if (retryItems.length === 0) return;
    startBatch(retryItems);
  };

  const handleRetrySingleAsin = (asin: string) => {
    const target = subjects.find((s) => s.asin === asin);
    if (!target) return;
    startBatch([target]);
  };

  const handleRemoveDelisted = async (asin: string) => {
    if (!onRemoveCompetitor) return;
    setResolvingAsin(asin);
    try {
      await onRemoveCompetitor(asin);
      setFailures((prev) =>
        prev.map((f) =>
          f.asin === asin ? { ...f, resolution: 'removed', actionError: undefined } : f
        )
      );
    } catch (err) {
      setFailures((prev) =>
        prev.map((f) =>
          f.asin === asin
            ? { ...f, actionError: err instanceof Error ? err.message : '商品库下架并移出竞品失败' }
            : f
        )
      );
    } finally {
      setResolvingAsin('');
    }
  };

  const handleReplaceRedirected = async (oldAsin: string, newAsin: string) => {
    if (!onReplaceCompetitor) return;
    setResolvingAsin(oldAsin);
    try {
      await onReplaceCompetitor(oldAsin, newAsin);
      setFailures((prev) =>
        prev.map((f) =>
          f.asin === oldAsin ? { ...f, resolution: 'replaced', actionError: undefined } : f
        )
      );
    } catch (err) {
      setFailures((prev) =>
        prev.map((f) =>
          f.asin === oldAsin
            ? { ...f, actionError: err instanceof Error ? err.message : '替换竞品失败' }
            : f
        )
      );
    } finally {
      setResolvingAsin('');
    }
  };

  const handleMarkKept = (asin: string) => {
    setFailures((prev) =>
      prev.map((f) => (f.asin === asin ? { ...f, resolution: 'kept', actionError: undefined } : f))
    );
  };

  const handleConfirmSingleDiff = async (item: PendingBatchDiffItem) => {
    try {
      await onConfirmAmazonDiffs({
        marketplace,
        researchId,
        asin: item.asin,
        confirmToken: item.confirmToken,
        selectedFields: item.pendingDiffs.map((d) => d.field)
      });
      setPendingDiffItems((prev) =>
        prev.map((p) => (p.asin === item.asin ? { ...p, confirmed: true, error: undefined } : p))
      );
    } catch (err) {
      setPendingDiffItems((prev) =>
        prev.map((p) =>
          p.asin === item.asin
            ? { ...p, error: err instanceof Error ? err.message : '确认失败' }
            : p
        )
      );
    }
  };

  const handleConfirmAllDiffs = async () => {
    const unconfirmed = pendingDiffItems.filter((p) => !p.confirmed);
    if (unconfirmed.length === 0) return;
    setConfirmingAll(true);
    try {
      for (const item of unconfirmed) {
        await handleConfirmSingleDiff(item);
      }
    } finally {
      setConfirmingAll(false);
    }
  };

  const importedMonthlySet = new Set(importedMonthlyAsins);
  const remainingMonthlyItems = monthlyItems.filter((item) => !importedMonthlySet.has(item.asin));
  const allMonthlyImported = monthlyItems.length > 0 && remainingMonthlyItems.length === 0;

  const markMonthlyImported = (asins: string[]) => {
    const nextSet = new Set([...importedMonthlyAsins, ...asins]);
    setImportedMonthlyAsins(Array.from(nextSet));
    const allDone = monthlyItems.length > 0 && monthlyItems.every((item) => nextSet.has(item.asin));
    if (allDone) {
      onMonthlyImportCompleted?.(monthlyItems.length);
      const hasPendingDiffs = pendingDiffItems.some((p) => !p.confirmed);
      const hasUnresolvedFailures = failures.some((f) => !f.resolution);
      if (!hasPendingDiffs && !hasUnresolvedFailures) {
        onClose();
      }
    }
  };

  const handleOpenMonthlyImport = (item: (typeof monthlyItems)[number]) => {
    if (!onImportMonthlyCsv || importedMonthlySet.has(item.asin)) return;
    const file = new File([item.csvText], `research-monthly-${item.asin}.csv`, {
      type: 'text/csv;charset=utf-8'
    });
    onImportMonthlyCsv(file, () => markMonthlyImported([item.asin]));
  };

  const handleOpenMergedMonthlyImport = () => {
    if (!onImportMonthlyCsv || remainingMonthlyItems.length === 0) return;
    const merged = mergeProductMonthlyCsvs(remainingMonthlyItems.map((item) => item.csvText));
    if (!merged.csvText || merged.keptRows === 0) return;
    const targetAsins = remainingMonthlyItems.map((item) => item.asin);
    const file = new File(
      [merged.csvText],
      `research-pool-monthly-${researchId}-${targetAsins.length}asins.csv`,
      { type: 'text/csv;charset=utf-8' }
    );
    onImportMonthlyCsv(file, () => markMonthlyImported(targetAsins));
  };

  if (!open) return null;

  const progressPct = totalCount > 0 ? Math.round((completedCount / totalCount) * 100) : 0;
  const unconfirmedDiffs = pendingDiffItems.filter((p) => !p.confirmed);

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
            串行节流防风控 · 空字段自动入库 · 冲突统一确认
          </span>
          {targetAsins && targetAsins.length > 0 && onClearScope && status === 'idle' ? (
            <button
              type='button'
              onClick={onClearScope}
              className='text-[11px] font-medium text-primary hover:underline'
            >
              切换为全池 ({subjects.length})
            </button>
          ) : null}
        </div>
        <button
          type='button'
          onClick={() => {
            cancelledRef.current = true;
            onClose();
          }}
          className='rounded p-1 text-muted-foreground hover:bg-muted hover:text-foreground'
          aria-label='关闭批量获取面板'
        >
          <Icons.close className='size-3.5' />
        </button>
      </div>

      {status === 'idle' ? (
        <div className='flex flex-wrap items-center justify-between gap-3'>
          <div className='flex flex-wrap items-center gap-4'>
            <label className='inline-flex cursor-pointer items-center gap-1.5'>
              <input
                type='checkbox'
                aria-label='批量获取 Amazon 基础资料'
                checked={fetchAmazon}
                onChange={(e) => setFetchAmazon(e.target.checked)}
              />
              <span>Amazon 基础资料</span>
            </label>
            <label className='inline-flex cursor-pointer items-center gap-1.5'>
              <input
                type='checkbox'
                aria-label='批量获取卖家精灵月度趋势'
                checked={fetchMonthly}
                onChange={(e) => setFetchMonthly(e.target.checked)}
              />
              <span>卖家精灵月度趋势（逐个预览并导入）</span>
            </label>
            <label className='inline-flex cursor-pointer items-center gap-1.5 text-muted-foreground'>
              <input
                type='checkbox'
                aria-label='仅获取缺失资料的商品'
                checked={missingOnly}
                onChange={(e) => setMissingOnly(e.target.checked)}
              />
              <span>仅获取缺失商品（月度不足 6 期或基础资料不全）</span>
            </label>
          </div>
          <button
            type='button'
            disabled={(!fetchAmazon && !fetchMonthly) || scopedSubjects.length === 0}
            onClick={() => startBatch(scopedSubjects)}
            className='rounded-md bg-primary px-3 py-1.5 font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50'
          >
            {scopeLabel ? `开始补齐 (${scopedSubjects.length})` : '开始批量获取'}
          </button>
        </div>
      ) : (
        <div className='space-y-2.5'>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <div className='flex flex-wrap items-center gap-2'>
              <span className='font-medium'>
                {status === 'running'
                  ? `进行中 ${completedCount} / ${totalCount}`
                  : status === 'paused'
                    ? `已暂停 ${completedCount} / ${totalCount}`
                    : `已完成 ${completedCount} / ${totalCount}`}
              </span>
              {currentAsin ? (
                <span className='font-mono text-muted-foreground'>
                  {currentAsin} · {currentStepLabel}
                </span>
              ) : null}
              <span className='text-muted-foreground'>
                （有数据 {successCount} · 无数据 {noDataItems.length} · 跳过 {skippedAsins.length} ·
                失败 {failures.length}
                {filledTotal > 0 ? ` · 自动补空 ${filledTotal} 字段` : ''}）
              </span>
            </div>
            <div className='flex items-center gap-1.5'>
              {status === 'running' ? (
                <button
                  type='button'
                  onClick={() => {
                    pausedRef.current = true;
                  }}
                  className='rounded border bg-background px-2.5 py-1 hover:bg-muted'
                >
                  暂停
                </button>
              ) : null}
              {status === 'paused' ? (
                <button
                  type='button'
                  onClick={() => void runLoop()}
                  className='rounded bg-primary px-2.5 py-1 text-primary-foreground hover:bg-primary/90'
                >
                  继续队列
                </button>
              ) : null}
              {status === 'running' || status === 'paused' ? (
                <button
                  type='button'
                  onClick={() => {
                    cancelledRef.current = true;
                    setStatus('done');
                  }}
                  className='rounded border px-2.5 py-1 text-destructive hover:bg-destructive/10'
                >
                  停止
                </button>
              ) : null}
              {status === 'done' && unresolvedFailures.length > 0 ? (
                <button
                  type='button'
                  onClick={handleRetryFailed}
                  className='rounded border bg-background px-2.5 py-1 font-medium hover:bg-muted'
                >
                  重试待处理失败项（{unresolvedFailures.length}）
                </button>
              ) : null}
              {status === 'done' ? (
                <button
                  type='button'
                  onClick={() => setStatus('idle')}
                  className='rounded border bg-background px-2.5 py-1 hover:bg-muted'
                >
                  重新配置
                </button>
              ) : null}
            </div>
          </div>

          <div className='h-1.5 w-full overflow-hidden rounded-full bg-muted'>
            <div
              className={cn(
                'h-full transition-all duration-300',
                status === 'paused' ? 'bg-amber-500' : 'bg-primary'
              )}
              style={{ width: `${progressPct}%` }}
            />
          </div>

          {pauseReason ? (
            <div className='flex flex-wrap items-center justify-between gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-amber-900 dark:text-amber-200'>
              <span>{pauseReason}</span>
              {pauseActionUrl ? (
                <button
                  type='button'
                  onClick={() => void openLoginTabViaExtension(pauseActionUrl)}
                  className='rounded border border-amber-500/40 bg-background px-2.5 py-1 font-medium text-foreground hover:bg-muted'
                >
                  前往登录 / 验证
                </button>
              ) : null}
            </div>
          ) : null}

          {monthlyItems.length > 0 && status === 'done' && onImportMonthlyCsv ? (
            <div className='space-y-2 rounded-md border border-emerald-500/35 bg-emerald-500/10 px-3 py-2 text-emerald-900 dark:text-emerald-200'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <p role='status' className='font-medium'>
                  {allMonthlyImported
                    ? `导入完成：全部 ${monthlyItems.length} 款商品的月度趋势已入库。`
                    : `已采集 ${monthlyItems.length} 款商品的月度趋势（待导入 ${remainingMonthlyItems.length} 款 · 共 ${remainingMonthlyItems.reduce((sum, item) => sum + item.dataRows, 0)} 期数据），支持一键整体导入，也可逐个预览确认。`}
                </p>
                {allMonthlyImported ? (
                  <span className='inline-flex items-center rounded bg-emerald-600/15 px-2.5 py-1 font-semibold text-emerald-800 dark:text-emerald-200'>
                    导入完成
                  </span>
                ) : remainingMonthlyItems.length > 1 ? (
                  <button
                    type='button'
                    onClick={handleOpenMergedMonthlyImport}
                    className='rounded bg-emerald-600 px-3 py-1 font-semibold text-white shadow-2xs hover:bg-emerald-700'
                  >
                    一键整体导入全部（{remainingMonthlyItems.length} 款）
                  </button>
                ) : null}
              </div>
              {!allMonthlyImported ? (
                <ul className='space-y-2'>
                  {monthlyItems.map((item) => {
                    const isImported = importedMonthlySet.has(item.asin);
                    return (
                      <li
                        key={item.asin}
                        className='flex flex-wrap items-center justify-between gap-2'
                      >
                        <span className={cn(isImported && 'opacity-70')}>
                          <span className='font-mono font-semibold'>{item.asin}</span>（
                          {item.roleLabel}）· {item.dataRows} 期数据
                        </span>
                        {isImported ? (
                          <span className='inline-flex items-center rounded border border-emerald-600/30 bg-emerald-500/15 px-2.5 py-1 font-medium text-emerald-800 dark:text-emerald-200'>
                            导入完成
                          </span>
                        ) : (
                          <button
                            type='button'
                            onClick={() => handleOpenMonthlyImport(item)}
                            aria-label={`预览并导入 ${item.asin} 的月度趋势`}
                            className={cn(
                              'rounded px-2.5 py-1 font-medium',
                              remainingMonthlyItems.length > 1
                                ? 'border border-emerald-600/40 bg-background text-emerald-800 hover:bg-emerald-500/15 dark:text-emerald-200'
                                : 'bg-emerald-600 text-white hover:bg-emerald-700'
                            )}
                          >
                            单个导入月度趋势
                          </button>
                        )}
                      </li>
                    );
                  })}
                </ul>
              ) : null}
            </div>
          ) : null}

          {unconfirmedDiffs.length > 0 ? (
            <div className='space-y-2 rounded-lg border bg-card p-3'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <span className='font-medium'>
                  待确认字段变更（{unconfirmedDiffs.length} 款商品存在已有字段更新）
                </span>
                <button
                  type='button'
                  disabled={confirmingAll}
                  onClick={() => void handleConfirmAllDiffs()}
                  className='rounded bg-primary px-2.5 py-1 font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50'
                >
                  {confirmingAll ? '应用中…' : '一键全部采用'}
                </button>
              </div>
              <div className='max-h-40 space-y-1.5 overflow-y-auto'>
                {pendingDiffItems.map((item) => (
                  <div
                    key={item.asin}
                    className='flex flex-wrap items-center justify-between gap-2 rounded border bg-muted/20 px-2.5 py-1.5'
                  >
                    <div className='min-w-0'>
                      <span className='font-mono font-medium'>{item.asin}</span>
                      <span className='ml-1.5 text-muted-foreground'>({item.roleLabel})</span>
                      <span className='ml-2 text-muted-foreground'>
                        变更字段：{item.pendingDiffs.map((d) => d.label || d.field).join('、')}
                      </span>
                      <details className='mt-1'>
                        <summary className='cursor-pointer'>
                          预览字段变更（{item.pendingDiffs.length} 项）
                        </summary>
                        <ul className='mt-1 space-y-1'>
                          {item.pendingDiffs.map((diff) => (
                            <li key={diff.field}>
                              {diff.label || diff.field}：原值 {diff.currentDisplay || '空'} → 新值{' '}
                              {diff.incomingDisplay || '空'}
                            </li>
                          ))}
                        </ul>
                      </details>
                      {item.error ? (
                        <span className='ml-2 text-destructive'>{item.error}</span>
                      ) : null}
                    </div>
                    {item.confirmed ? (
                      <span className='text-emerald-600'>已采用</span>
                    ) : (
                      <button
                        type='button'
                        disabled={confirmingAll}
                        onClick={() => void handleConfirmSingleDiff(item)}
                        className='rounded border bg-background px-2 py-0.5 hover:bg-muted disabled:opacity-50'
                      >
                        采用
                      </button>
                    )}
                  </div>
                ))}
              </div>
            </div>
          ) : null}

          {noDataItems.length > 0 ? (
            <div className='space-y-1.5 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-amber-950 dark:text-amber-200'>
              <div className='font-medium'>
                以下 {noDataItems.length} 个单子体全无数据（未写入）：
              </div>
              <ul className='max-h-32 space-y-1 overflow-y-auto text-[11px]'>
                {noDataItems.map((item, idx) => (
                  <li key={`${item.asin}-${item.step}-${idx}`}>
                    <span className='font-mono font-semibold'>{item.asin}</span>
                    <span className='ml-1 opacity-80'>({item.roleLabel})</span>：
                    <span>{item.reason}</span>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}

          {skippedAsins.length > 0 && status === 'done' ? (
            <details className='rounded-md border bg-muted/30 px-3 py-1.5 text-muted-foreground'>
              <summary className='cursor-pointer font-medium'>
                已跳过 {skippedAsins.length}{' '}
                款（已有较完整数据，取消“仅获取缺失商品”可强制全量同步）
              </summary>
              <p className='mt-1 font-mono text-[11px]'>{skippedAsins.join('、')}</p>
            </details>
          ) : null}

          {failures.length > 0 ? (
            <div className='space-y-2 rounded-lg border border-destructive/35 bg-destructive/[0.04] p-3'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <span className='font-medium text-destructive'>
                  异常 / 疑似下架或重定向商品（待人工确认 {unresolvedFailures.length} / 共{' '}
                  {failures.length} 条）
                </span>
                <span className='text-[11px] text-muted-foreground'>
                  核实后可从商品库下架并移出竞品、替换 ASIN 或确认保留；下架保留已有资料和历史
                </span>
              </div>
              <ul className='max-h-56 space-y-2 overflow-y-auto text-[11px]'>
                {failures.map((f, idx) => {
                  const busyRow = resolvingAsin === f.asin;
                  return (
                    <li
                      key={`${f.asin}-${f.step}-${idx}`}
                      className='flex flex-wrap items-center justify-between gap-2 rounded-md border bg-card px-2.5 py-2'
                    >
                      <div className='min-w-0 flex-1'>
                        <div>
                          <span className='font-mono font-semibold text-foreground'>{f.asin}</span>
                          <span className='ml-1 text-muted-foreground'>({f.roleLabel})</span>
                          <span className='ml-1.5 rounded bg-muted px-1 py-0.5 text-[10px] text-muted-foreground'>
                            {f.step === 'amazon' ? 'Amazon资料' : '月度趋势'}
                          </span>
                        </div>
                        <div className='mt-0.5 text-muted-foreground'>{f.message}</div>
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
                              <button
                                type='button'
                                disabled={busyRow || status === 'running'}
                                onClick={() =>
                                  void handleReplaceRedirected(f.asin, f.redirectedAsin!)
                                }
                                className='rounded bg-primary px-2 py-0.5 font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50'
                              >
                                {busyRow ? '替换中…' : `替换为 ${f.redirectedAsin}`}
                              </button>
                            ) : null}
                            {!f.isPrimary && onRemoveCompetitor ? (
                              <button
                                type='button'
                                disabled={busyRow || status === 'running'}
                                onClick={() => void handleRemoveDelisted(f.asin)}
                                className='rounded border border-destructive/40 bg-destructive/10 px-2 py-0.5 font-medium text-destructive hover:bg-destructive/20 disabled:opacity-50'
                              >
                                {busyRow ? '处理中…' : '从商品库下架并移出竞品'}
                              </button>
                            ) : null}
                            <button
                              type='button'
                              disabled={busyRow}
                              onClick={() => handleMarkKept(f.asin)}
                              className='rounded border bg-background px-2 py-0.5 text-muted-foreground hover:bg-muted hover:text-foreground disabled:opacity-50'
                            >
                              确认保留
                            </button>
                            <button
                              type='button'
                              disabled={busyRow || status === 'running'}
                              onClick={() => handleRetrySingleAsin(f.asin)}
                              className='rounded border bg-background px-2 py-0.5 hover:bg-muted disabled:opacity-50'
                            >
                              重试
                            </button>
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
      )}
    </div>
  );
}
