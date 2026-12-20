'use client';

import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { Button } from '@/components/ui/button';
import { Icons } from '@/components/icons';
import ProductIdentity from '@/components/product/ProductIdentity';
import { cn } from '@/lib/utils';
import {
  formatInteger,
  type CleanupCompetitorsAction,
  type CleanupScreeningSyncMode,
  type CompetitorItem
} from '../types';

const THRESHOLD_PRESETS = [100, 300, 500] as const;
const NEW_PRODUCT_DAYS = 180;

export function isNewProductLaunch(launchDate?: string, nowMs = Date.now()): boolean {
  if (!launchDate) return false;
  const parsed = Date.parse(launchDate);
  if (!Number.isFinite(parsed)) return false;
  return nowMs - parsed <= NEW_PRODUCT_DAYS * 24 * 60 * 60 * 1000;
}

export function getCompetitorAvgSales(comp: CompetitorItem): number | null {
  const raw = comp.stats?.avgMonthlySales;
  if (raw === undefined || raw === null || raw === '') return null;
  const n = Number(raw);
  return Number.isFinite(n) ? n : null;
}

export function countDefaultLowSalesCandidates(
  competitors: CompetitorItem[],
  groupMemberAsins: Set<string>,
  threshold = 300
): number {
  const nowMs = Date.now();
  let count = 0;
  for (const c of competitors) {
    if (groupMemberAsins.has(c.product.asin)) continue;
    const avg = getCompetitorAvgSales(c);
    if (avg === null) continue;
    if (avg < threshold && !isNewProductLaunch(c.product.launchDate, nowMs)) {
      count += 1;
    }
  }
  return count;
}

function screeningStatusBadge(comp: CompetitorItem): { label: string; className: string } | null {
  if (!comp.inScreening) return null;
  if (comp.manualStatus === 'kept') {
    return {
      label: '初筛保留',
      className: 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
    };
  }
  if (comp.manualStatus === 'rejected') {
    return {
      label: '初筛已排除',
      className: 'bg-amber-500/15 text-amber-700 dark:text-amber-300'
    };
  }
  return {
    label: '商品库待复核',
    className: 'bg-muted text-muted-foreground'
  };
}

export interface ResearchCompetitorCleanupDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  marketplace: string;
  competitors: CompetitorItem[];
  groupMemberAsins: Set<string>;
  submitting: boolean;
  error?: string;
  onConfirm: (params: {
    asins: string[];
    action: CleanupCompetitorsAction;
    screeningSync: CleanupScreeningSyncMode;
  }) => Promise<void>;
}

export function ResearchCompetitorCleanupDialog({
  open,
  onOpenChange,
  marketplace,
  competitors,
  groupMemberAsins,
  submitting,
  error,
  onConfirm
}: ResearchCompetitorCleanupDialogProps) {
  const [threshold, setThreshold] = useState<number>(300);
  const [skipNoData, setSkipNoData] = useState<boolean>(true);
  const [skipNew, setSkipNew] = useState<boolean>(true);
  const [action, setAction] = useState<CleanupCompetitorsAction>('remove');
  const [screeningSync, setScreeningSync] = useState<CleanupScreeningSyncMode>('delete');
  const [deselected, setDeselected] = useState<Record<string, boolean>>({});

  const nowMs = useMemo(() => (open ? Date.now() : 0), [open]);

  const { matched, skippedNoData, skippedNew, skippedMerge } = useMemo(() => {
    const out: CompetitorItem[] = [];
    let noData = 0;
    let newCnt = 0;
    let mergeCnt = 0;

    for (const c of competitors) {
      const avg = getCompetitorAvgSales(c);
      if (groupMemberAsins.has(c.product.asin)) {
        if (avg !== null && avg < threshold) mergeCnt += 1;
        continue;
      }
      if (avg === null) {
        if (skipNoData) {
          noData += 1;
          continue;
        }
        out.push(c);
        continue;
      }
      if (avg < threshold) {
        if (skipNew && isNewProductLaunch(c.product.launchDate, nowMs)) {
          newCnt += 1;
          continue;
        }
        out.push(c);
      }
    }
    return {
      matched: out,
      skippedNoData: noData,
      skippedNew: newCnt,
      skippedMerge: mergeCnt
    };
  }, [competitors, groupMemberAsins, threshold, skipNoData, skipNew, nowMs]);

  const selectedItems = useMemo(
    () => matched.filter((c) => !deselected[c.product.asin]),
    [matched, deselected]
  );

  const { eligibleLibraryCount, protectedKeptCount, protectedResearchCount } = useMemo(() => {
    let eligible = 0;
    let kept = 0;
    let hasRes = 0;
    for (const c of selectedItems) {
      if (!c.inScreening) continue;
      if (c.manualStatus === 'kept') {
        kept += 1;
        continue;
      }
      if (c.hasResearch) {
        hasRes += 1;
        continue;
      }
      eligible += 1;
    }
    return {
      eligibleLibraryCount: eligible,
      protectedKeptCount: kept,
      protectedResearchCount: hasRes
    };
  }, [selectedItems]);

  const protectedNotes = useMemo(() => {
    const parts: string[] = [];
    if (skippedNoData > 0) parts.push(`已跳过 ${skippedNoData} 款无销量数据`);
    if (skippedNew > 0) parts.push(`已跳过 ${skippedNew} 款近 6 个月新品`);
    if (skippedMerge > 0) parts.push(`已保护 ${skippedMerge} 款合并成员`);
    return parts.join(' · ');
  }, [skippedNoData, skippedNew, skippedMerge]);

  const syncSummary = useMemo(() => {
    if (screeningSync === 'none') {
      return '仅移出当前竞品池，不改动商品库。';
    }
    const protects: string[] = [];
    if (protectedKeptCount > 0) protects.push(`${protectedKeptCount} 款「保留」商品`);
    if (protectedResearchCount > 0) protects.push(`${protectedResearchCount} 款其他调研主品`);
    const protectText = protects.length > 0 ? `（已自动保护 ${protects.join('、')}）` : '';
    if (screeningSync === 'exclude') {
      return `将同步在商品库标记排除 ${eligibleLibraryCount} 款${protectText}。`;
    }
    return `将同步从商品库删除 ${eligibleLibraryCount} 款${protectText}。`;
  }, [screeningSync, eligibleLibraryCount, protectedKeptCount, protectedResearchCount]);

  const dialogRef = useRef<HTMLDialogElement>(null);
  const titleId = useId();

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;
    if (open && !dialog.open) {
      dialog.showModal();
    } else if (!open && dialog.open) {
      dialog.close();
    }
  }, [open]);

  function handleRequestClose() {
    if (!submitting) onOpenChange(false);
  }

  function resetDeselected() {
    setDeselected({});
  }

  return (
    <dialog
      ref={dialogRef}
      aria-labelledby={titleId}
      {...({ closedby: 'any' } as Record<string, string>)}
      onCancel={(event) => {
        event.preventDefault();
        handleRequestClose();
      }}
      onClose={() => {
        if (open) onOpenChange(false);
      }}
      className={cn(
        'm-auto max-h-[90dvh] w-[min(96vw,42rem)] max-w-2xl flex-col overflow-hidden rounded-xl border bg-background p-0 text-foreground shadow-2xl',
        'overscroll-contain backdrop:overflow-hidden backdrop:overscroll-contain backdrop:bg-black/50',
        'open:flex'
      )}
    >
      <header className='flex shrink-0 items-start justify-between gap-3 border-b px-5 py-4'>
        <div className='min-w-0'>
          <h2 id={titleId} className='text-base font-semibold'>
            清理低销量竞品
          </h2>
          <p className='mt-0.5 text-xs text-muted-foreground'>
            按月均销量阈值预览命中竞品，可逐条反选保留，并支持同步清理初筛商品库。
          </p>
        </div>
        <Button
          type='button'
          variant='ghost'
          size='icon-sm'
          aria-label='关闭弹窗'
          disabled={submitting}
          onClick={handleRequestClose}
        >
          <Icons.close className='size-4' />
        </Button>
      </header>

      <div className='flex-1 space-y-4 overflow-y-auto px-5 py-4 text-xs'>
        <div className='space-y-2'>
          <div className='font-medium text-foreground'>近 12 月月均销量阈值</div>
          <div className='flex flex-wrap items-center gap-2'>
            {THRESHOLD_PRESETS.map((preset) => (
              <Button
                key={preset}
                type='button'
                size='xs'
                variant={threshold === preset ? 'default' : 'outline'}
                disabled={submitting}
                onClick={() => {
                  setThreshold(preset);
                  resetDeselected();
                }}
              >
                &lt; {preset} 件/月
              </Button>
            ))}
            <label className='ml-1 inline-flex items-center gap-1.5 text-muted-foreground'>
              <span>自定义 &lt;</span>
              <input
                aria-label='自定义月销量上限'
                type='number'
                min={0}
                step={50}
                disabled={submitting}
                value={threshold}
                onChange={(e) => {
                  setThreshold(Math.max(0, Number(e.target.value) || 0));
                  resetDeselected();
                }}
                className='w-20 rounded-md border bg-background px-2 py-1 font-mono text-xs text-foreground'
              />
              <span>件/月</span>
            </label>
          </div>
        </div>

        <div className='space-y-2 rounded-lg border bg-muted/30 p-3'>
          <div className='font-medium text-foreground'>防误删保护</div>
          <div className='flex flex-wrap items-center gap-x-5 gap-y-2'>
            <label className='inline-flex cursor-pointer items-center gap-1.5'>
              <input
                aria-label='跳过暂无销量数据'
                type='checkbox'
                disabled={submitting}
                checked={skipNoData}
                onChange={(e) => {
                  setSkipNoData(e.target.checked);
                  resetDeselected();
                }}
              />
              <span>跳过「暂无销量数据」</span>
            </label>
            <label className='inline-flex cursor-pointer items-center gap-1.5'>
              <input
                aria-label='跳过近 6 个月新品'
                type='checkbox'
                disabled={submitting}
                checked={skipNew}
                onChange={(e) => {
                  setSkipNew(e.target.checked);
                  resetDeselected();
                }}
              />
              <span>跳过「近 6 个月新品」</span>
            </label>
            {groupMemberAsins.size > 0 ? (
              <span className='text-muted-foreground'>自动保护合并成员（需走拆分调研）</span>
            ) : null}
          </div>
        </div>

        <div className='space-y-2'>
          <div className='flex flex-wrap items-center justify-between gap-2'>
            <span className='font-medium text-foreground'>
              预览命中竞品（已勾选 <span className='font-mono'>{selectedItems.length}</span> /{' '}
              <span className='font-mono'>{matched.length}</span> 款）
            </span>
            {protectedNotes ? (
              <span className='text-muted-foreground'>{protectedNotes}</span>
            ) : null}
          </div>

          {matched.length === 0 ? (
            <div className='rounded-lg border p-5 text-center text-muted-foreground'>
              当前条件下没有命中的低销量竞品。
            </div>
          ) : (
            <div className='max-h-60 divide-y overflow-y-auto rounded-lg border'>
              {matched.map((comp) => {
                const asin = comp.product.asin;
                const checked = !deselected[asin];
                const avg = getCompetitorAvgSales(comp);
                const badge = screeningStatusBadge(comp);
                const isNew = isNewProductLaunch(comp.product.launchDate, nowMs);
                return (
                  <label
                    key={asin}
                    className={cn(
                      'flex cursor-pointer items-center justify-between gap-3 px-3 py-2.5 transition-colors hover:bg-muted/40',
                      !checked && 'opacity-60'
                    )}
                  >
                    <div className='flex min-w-0 flex-1 items-start gap-2.5'>
                      <input
                        aria-label={`选择竞品 ${asin}`}
                        type='checkbox'
                        disabled={submitting}
                        checked={checked}
                        onChange={(e) =>
                          setDeselected((prev) => ({
                            ...prev,
                            [asin]: !e.target.checked
                          }))
                        }
                        className='mt-1'
                      />
                      <ProductIdentity
                        variant='compact'
                        asin={asin}
                        marketplace={marketplace}
                        imageUrl={comp.product.imageUrl}
                        titleZh={comp.product.titleZh}
                        titleEn={comp.product.titleEn}
                        title={comp.product.title}
                        badges={
                          <>
                            {badge ? (
                              <span
                                className={cn('rounded px-1.5 py-0.5 text-[11px]', badge.className)}
                              >
                                {badge.label}
                              </span>
                            ) : null}
                            {isNew ? (
                              <span className='rounded bg-blue-500/15 px-1.5 py-0.5 text-[11px] text-blue-700 dark:text-blue-300'>
                                新品
                              </span>
                            ) : null}
                          </>
                        }
                      />
                    </div>
                    <div className='shrink-0 text-right font-mono tabular-nums'>
                      <div className='font-semibold text-amber-700 dark:text-amber-400'>
                        {avg === null ? '无数据' : `${formatInteger(avg)} 件/月`}
                      </div>
                      {comp.product.launchDate ? (
                        <div className='text-[11px] text-muted-foreground'>
                          {comp.product.launchDate}
                        </div>
                      ) : null}
                    </div>
                  </label>
                );
              })}
            </div>
          )}
        </div>

        <div className='space-y-3 rounded-lg border bg-muted/30 p-3.5'>
          <div className='space-y-1.5'>
            <div className='font-medium text-foreground'>清理方式</div>
            <div className='flex flex-wrap gap-4'>
              <label className='inline-flex cursor-pointer items-center gap-1.5'>
                <input
                  aria-label='移出竞品池'
                  type='radio'
                  name='cleanup-action'
                  disabled={submitting}
                  checked={action === 'remove'}
                  onChange={() => setAction('remove')}
                />
                <span>移出竞品池（推荐，底层数据保留）</span>
              </label>
              <label className='inline-flex cursor-pointer items-center gap-1.5'>
                <input
                  aria-label='仅取消纳入均价'
                  type='radio'
                  name='cleanup-action'
                  disabled={submitting}
                  checked={action === 'exclude_avg'}
                  onChange={() => setAction('exclude_avg')}
                />
                <span>仅取消纳入均价（保留在表内）</span>
              </label>
            </div>
          </div>

          {action === 'remove' ? (
            <div className='space-y-2 border-t pt-2.5'>
              <div className='font-medium text-foreground'>商品库联动处理</div>
              <div className='space-y-1.5'>
                <label className='flex cursor-pointer items-start gap-2'>
                  <input
                    aria-label='不改动商品库'
                    type='radio'
                    name='cleanup-screening-sync'
                    disabled={submitting}
                    checked={screeningSync === 'none'}
                    onChange={() => setScreeningSync('none')}
                    className='mt-0.5'
                  />
                  <span>不改动商品库</span>
                </label>
                <label className='flex cursor-pointer items-start gap-2'>
                  <input
                    aria-label='同步在商品库标记排除'
                    type='radio'
                    name='cleanup-screening-sync'
                    disabled={submitting}
                    checked={screeningSync === 'exclude'}
                    onChange={() => setScreeningSync('exclude')}
                    className='mt-0.5'
                  />
                  <span>同步在商品库标记「排除」（挑选器默认隐藏）</span>
                </label>
                <label className='flex cursor-pointer items-start gap-2'>
                  <input
                    aria-label='同步从商品库删除'
                    type='radio'
                    name='cleanup-screening-sync'
                    disabled={submitting}
                    checked={screeningSync === 'delete'}
                    onChange={() => setScreeningSync('delete')}
                    className='mt-0.5'
                  />
                  <span>
                    <strong className='font-medium text-destructive'>同步从商品库删除</strong>
                    （不再进入商品库分析与挑选）
                  </span>
                </label>
              </div>
              <p className='text-muted-foreground'>{syncSummary}</p>
            </div>
          ) : null}
        </div>

        {error ? (
          <p role='alert' className='text-destructive'>
            {error}
          </p>
        ) : null}
      </div>

      <footer className='flex shrink-0 items-center justify-end gap-2 border-t bg-muted/20 px-5 py-3'>
        <Button
          type='button'
          variant='outline'
          size='sm'
          disabled={submitting}
          onClick={handleRequestClose}
        >
          取消
        </Button>
        <Button
          type='button'
          variant={action === 'remove' && screeningSync === 'delete' ? 'destructive' : 'default'}
          size='sm'
          disabled={submitting || selectedItems.length === 0}
          onClick={() =>
            void onConfirm({
              asins: selectedItems.map((c) => c.product.asin),
              action,
              screeningSync: action === 'remove' ? screeningSync : 'none'
            })
          }
        >
          {submitting
            ? '处理中…'
            : action === 'remove'
              ? `确认移出 ${selectedItems.length} 款`
              : `确认取消 ${selectedItems.length} 款均价`}
        </Button>
      </footer>
    </dialog>
  );
}
