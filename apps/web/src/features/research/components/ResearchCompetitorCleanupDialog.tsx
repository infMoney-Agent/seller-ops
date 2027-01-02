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
import {
  COMBINED_THRESHOLD_PRESETS,
  DEFAULT_REVENUE_THRESHOLD,
  DEFAULT_SALES_THRESHOLD,
  REVENUE_THRESHOLD_PRESETS,
  SALES_THRESHOLD_PRESETS,
  countDefaultCleanupCandidates,
  evaluateCleanupCandidates,
  getCompetitorAvgSales,
  isNewProductLaunch,
  type CleanupFilterMode
} from '../competitor-cleanup-rules';

export { countDefaultCleanupCandidates, getCompetitorAvgSales, isNewProductLaunch };

const FILTER_MODE_OPTIONS: ReadonlyArray<{ value: CleanupFilterMode; label: string }> = [
  { value: 'combined', label: '综合（销量+销额）' },
  { value: 'revenue_only', label: '仅按销额' },
  { value: 'sales_only', label: '仅按销量' }
];

function formatUsdWhole(val: number): string {
  return `$${Math.round(val).toLocaleString('zh-CN')}`;
}

function formatUsdPrice(val: number): string {
  return `$${val.toFixed(2)}`;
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
    label: '待复核',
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
  const [filterMode, setFilterMode] = useState<CleanupFilterMode>('combined');
  const [salesThreshold, setSalesThreshold] = useState<number>(DEFAULT_SALES_THRESHOLD);
  const [revenueThreshold, setRevenueThreshold] = useState<number>(DEFAULT_REVENUE_THRESHOLD);
  const [skipNoData, setSkipNoData] = useState<boolean>(true);
  const [skipNew, setSkipNew] = useState<boolean>(true);
  const [action, setAction] = useState<CleanupCompetitorsAction>('remove');
  const [screeningSync, setScreeningSync] = useState<CleanupScreeningSyncMode>('delete');
  const [deselected, setDeselected] = useState<Record<string, boolean>>({});

  const nowMs = useMemo(() => (open ? Date.now() : 0), [open]);

  const { matched, metricsByAsin, skippedNoData, skippedNew, skippedHighRevenue, skippedMerge } =
    useMemo(
      () =>
        evaluateCleanupCandidates(competitors, groupMemberAsins, {
          mode: filterMode,
          salesThreshold,
          revenueThreshold,
          skipNoData,
          skipNew,
          nowMs
        }),
      [
        competitors,
        groupMemberAsins,
        filterMode,
        salesThreshold,
        revenueThreshold,
        skipNoData,
        skipNew,
        nowMs
      ]
    );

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
    if (skippedHighRevenue > 0) parts.push(`已保留 ${skippedHighRevenue} 款高销额`);
    if (skippedNoData > 0) parts.push(`跳过 ${skippedNoData} 款无完整数据`);
    if (skippedNew > 0) parts.push(`跳过 ${skippedNew} 款新品`);
    if (skippedMerge > 0) parts.push(`保护 ${skippedMerge} 款合并成员`);
    return parts.join(' · ');
  }, [skippedHighRevenue, skippedNoData, skippedNew, skippedMerge]);

  const syncSummary = useMemo(() => {
    if (screeningSync === 'none') return '仅移出当前竞品池';
    const protects: string[] = [];
    if (protectedKeptCount > 0) protects.push(`${protectedKeptCount} 款保留`);
    if (protectedResearchCount > 0) protects.push(`${protectedResearchCount} 款受市场保护的商品`);
    const protectText = protects.length > 0 ? `（自动保护 ${protects.join('、')}）` : '';
    if (screeningSync === 'exclude') {
      return `同步标记排除 ${eligibleLibraryCount} 款${protectText}`;
    }
    return `同步删除 ${eligibleLibraryCount} 款${protectText}`;
  }, [screeningSync, eligibleLibraryCount, protectedKeptCount, protectedResearchCount]);

  const dialogRef = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const salesInputId = useId();
  const revenueInputId = useId();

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

  function handleSubmit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (submitting || selectedItems.length === 0) return;
    void onConfirm({
      asins: selectedItems.map((c) => c.product.asin),
      action,
      screeningSync: action === 'remove' ? screeningSync : 'none'
    });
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
      <header className='flex shrink-0 items-center justify-between gap-3 border-b px-5 py-3.5'>
        <div className='min-w-0'>
          <h2 id={titleId} className='text-base font-semibold'>
            清理低体量竞品
          </h2>
          <p className='mt-0.5 text-xs text-muted-foreground'>
            按近 12 月销量与销售额综合筛选，自动保留高客单达标竞品，可逐条取消勾选。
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

      <form
        aria-labelledby={titleId}
        onSubmit={handleSubmit}
        className='flex min-h-0 flex-1 flex-col overflow-hidden'
      >
        <div className='flex-1 space-y-3.5 overflow-y-auto px-5 py-4 text-xs'>
          {/* 区块 1：紧凑筛选条件卡 */}
          <div className='space-y-2.5 rounded-lg border bg-muted/25 p-3'>
            <div className='flex flex-wrap items-center justify-between gap-2'>
              <span className='font-medium text-foreground'>筛选条件</span>
              <div
                role='radiogroup'
                aria-label='筛选维度'
                className='inline-flex rounded-md border bg-background p-0.5'
              >
                {FILTER_MODE_OPTIONS.map((opt) => {
                  const active = filterMode === opt.value;
                  return (
                    <Button
                      key={opt.value}
                      type='button'
                      size='xs'
                      variant={active ? 'default' : 'ghost'}
                      aria-pressed={active}
                      disabled={submitting}
                      onClick={() => {
                        setFilterMode(opt.value);
                        resetDeselected();
                      }}
                      className='h-6 px-2 text-xs'
                    >
                      {opt.label}
                    </Button>
                  );
                })}
              </div>
            </div>

            {filterMode === 'combined' ? (
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <div className='flex flex-wrap items-center gap-1.5'>
                  <label
                    htmlFor={salesInputId}
                    className='inline-flex items-center gap-1 text-muted-foreground'
                  >
                    <span>月销量 &lt;</span>
                    <input
                      id={salesInputId}
                      aria-label='月均销量上限'
                      name='sales-threshold'
                      type='number'
                      inputMode='numeric'
                      min={0}
                      step={50}
                      disabled={submitting}
                      value={salesThreshold}
                      onChange={(e) => {
                        setSalesThreshold(Math.max(0, Number(e.target.value) || 0));
                        resetDeselected();
                      }}
                      className='w-16 rounded-md border bg-background px-2 py-1 font-mono text-xs text-foreground'
                    />
                    <span>件</span>
                  </label>
                  <span className='px-0.5 font-medium text-muted-foreground'>且</span>
                  <label
                    htmlFor={revenueInputId}
                    className='inline-flex items-center gap-1 text-muted-foreground'
                  >
                    <span>月销额 &lt; $</span>
                    <input
                      id={revenueInputId}
                      aria-label='月均销售额上限'
                      name='revenue-threshold'
                      type='number'
                      inputMode='numeric'
                      min={0}
                      step={500}
                      disabled={submitting}
                      value={revenueThreshold}
                      onChange={(e) => {
                        setRevenueThreshold(Math.max(0, Number(e.target.value) || 0));
                        resetDeselected();
                      }}
                      className='w-20 rounded-md border bg-background px-2 py-1 font-mono text-xs text-foreground'
                    />
                  </label>
                </div>
                <div className='flex items-center gap-1'>
                  {COMBINED_THRESHOLD_PRESETS.map((preset) => {
                    const active =
                      salesThreshold === preset.sales && revenueThreshold === preset.revenue;
                    return (
                      <Button
                        key={preset.label}
                        type='button'
                        size='xs'
                        variant={active ? 'default' : 'outline'}
                        aria-pressed={active}
                        disabled={submitting}
                        onClick={() => {
                          setSalesThreshold(preset.sales);
                          setRevenueThreshold(preset.revenue);
                          resetDeselected();
                        }}
                        className='h-6 px-2 text-xs'
                      >
                        {preset.label}
                      </Button>
                    );
                  })}
                </div>
              </div>
            ) : filterMode === 'revenue_only' ? (
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <label
                  htmlFor={revenueInputId}
                  className='inline-flex items-center gap-1.5 text-muted-foreground'
                >
                  <span>月均销售额 &lt; $</span>
                  <input
                    id={revenueInputId}
                    aria-label='月均销售额上限'
                    name='revenue-threshold'
                    type='number'
                    inputMode='numeric'
                    min={0}
                    step={500}
                    disabled={submitting}
                    value={revenueThreshold}
                    onChange={(e) => {
                      setRevenueThreshold(Math.max(0, Number(e.target.value) || 0));
                      resetDeselected();
                    }}
                    className='w-24 rounded-md border bg-background px-2 py-1 font-mono text-xs text-foreground'
                  />
                  <span>/月</span>
                </label>
                <div className='flex flex-wrap items-center gap-1'>
                  {REVENUE_THRESHOLD_PRESETS.map((preset) => (
                    <Button
                      key={preset}
                      type='button'
                      size='xs'
                      variant={revenueThreshold === preset ? 'default' : 'outline'}
                      aria-pressed={revenueThreshold === preset}
                      disabled={submitting}
                      onClick={() => {
                        setRevenueThreshold(preset);
                        resetDeselected();
                      }}
                      className='h-6 px-2 text-xs'
                    >
                      {formatUsdWhole(preset)}
                    </Button>
                  ))}
                </div>
              </div>
            ) : (
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <label
                  htmlFor={salesInputId}
                  className='inline-flex items-center gap-1.5 text-muted-foreground'
                >
                  <span>月均销量 &lt;</span>
                  <input
                    id={salesInputId}
                    aria-label='月均销量上限'
                    name='sales-threshold'
                    type='number'
                    inputMode='numeric'
                    min={0}
                    step={50}
                    disabled={submitting}
                    value={salesThreshold}
                    onChange={(e) => {
                      setSalesThreshold(Math.max(0, Number(e.target.value) || 0));
                      resetDeselected();
                    }}
                    className='w-20 rounded-md border bg-background px-2 py-1 font-mono text-xs text-foreground'
                  />
                  <span>件/月</span>
                </label>
                <div className='flex flex-wrap items-center gap-1'>
                  {SALES_THRESHOLD_PRESETS.map((preset) => (
                    <Button
                      key={preset}
                      type='button'
                      size='xs'
                      variant={salesThreshold === preset ? 'default' : 'outline'}
                      aria-pressed={salesThreshold === preset}
                      disabled={submitting}
                      onClick={() => {
                        setSalesThreshold(preset);
                        resetDeselected();
                      }}
                      className='h-6 px-2 text-xs'
                    >
                      {preset} 件
                    </Button>
                  ))}
                </div>
              </div>
            )}

            <div className='flex flex-wrap items-center gap-x-4 gap-y-1.5 border-t pt-2 text-muted-foreground'>
              <label className='inline-flex cursor-pointer items-center gap-1.5 text-foreground'>
                <input
                  aria-label='跳过暂无完整数据'
                  name='skip-no-data'
                  type='checkbox'
                  disabled={submitting}
                  checked={skipNoData}
                  onChange={(e) => {
                    setSkipNoData(e.target.checked);
                    resetDeselected();
                  }}
                />
                <span>跳过无完整数据</span>
              </label>
              <label className='inline-flex cursor-pointer items-center gap-1.5 text-foreground'>
                <input
                  aria-label='跳过近 6 个月新品'
                  name='skip-new'
                  type='checkbox'
                  disabled={submitting}
                  checked={skipNew}
                  onChange={(e) => {
                    setSkipNew(e.target.checked);
                    resetDeselected();
                  }}
                />
                <span>跳过近 6 个月新品</span>
              </label>
              {groupMemberAsins.size > 0 ? <span>自动保护合并成员</span> : null}
            </div>
          </div>

          {/* 区块 2：命中预览列表 */}
          <div className='space-y-2'>
            <div className='flex flex-wrap items-center justify-between gap-2'>
              <span className='font-medium text-foreground'>
                命中竞品（已选 <span className='font-mono'>{selectedItems.length}</span> /{' '}
                <span className='font-mono'>{matched.length}</span> 款）
              </span>
              {protectedNotes ? (
                <span className='text-muted-foreground'>{protectedNotes}</span>
              ) : null}
            </div>

            {matched.length === 0 ? (
              <div className='rounded-lg border p-5 text-center text-muted-foreground'>
                当前条件下没有命中的低体量竞品。
              </div>
            ) : (
              <div className='max-h-60 divide-y overflow-y-auto rounded-lg border'>
                {matched.map((comp) => {
                  const asin = comp.product.asin;
                  const checked = !deselected[asin];
                  const metrics = metricsByAsin.get(asin);
                  const avgSales = metrics?.avgSales ?? null;
                  const avgPriceUsd = metrics?.avgPriceUsd ?? null;
                  const avgRevenueUsd = metrics?.avgRevenueUsd ?? null;
                  const badge = screeningStatusBadge(comp);
                  const isNew = isNewProductLaunch(comp.product.launchDate, nowMs);
                  return (
                    <label
                      key={asin}
                      className={cn(
                        'flex cursor-pointer items-center justify-between gap-3 px-3 py-2 transition-colors hover:bg-muted/40',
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
                          sellerRegion={comp.product.sellerRegion}
                          sellerName={comp.product.sellerName}
                          badges={
                            <>
                              {badge ? (
                                <span
                                  className={cn(
                                    'rounded px-1.5 py-0.5 text-[11px]',
                                    badge.className
                                  )}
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
                          {avgSales === null
                            ? '无销量'
                            : `${metrics?.salesLowerBound ? '≥ ' : ''}${formatInteger(avgSales)} 件/月`}
                        </div>
                        <div className='text-[11px] text-muted-foreground'>
                          {avgPriceUsd !== null ? formatUsdPrice(avgPriceUsd) : '无均价'}
                          {' · '}
                          <span className='text-emerald-700 dark:text-emerald-400'>
                            {avgRevenueUsd === null
                              ? '无销额'
                              : `${metrics?.revenueLowerBound ? '≥ ' : ''}${formatUsdWhole(avgRevenueUsd)}/月`}
                          </span>
                        </div>
                      </div>
                    </label>
                  );
                })}
              </div>
            )}
          </div>

          {/* 区块 3：紧凑处理方式 */}
          <div className='space-y-2 rounded-lg border bg-muted/25 px-3 py-2.5'>
            <fieldset className='flex flex-wrap items-center gap-x-4 gap-y-1.5'>
              <legend className='sr-only'>清理方式</legend>
              <span className='font-medium text-foreground'>处理方式</span>
              <label className='inline-flex cursor-pointer items-center gap-1.5'>
                <input
                  aria-label='移出竞品池'
                  type='radio'
                  name='cleanup-action'
                  value='remove'
                  disabled={submitting}
                  checked={action === 'remove'}
                  onChange={() => setAction('remove')}
                />
                <span>移出竞品池</span>
              </label>
              <label className='inline-flex cursor-pointer items-center gap-1.5'>
                <input
                  aria-label='仅取消纳入均价'
                  type='radio'
                  name='cleanup-action'
                  value='exclude_avg'
                  disabled={submitting}
                  checked={action === 'exclude_avg'}
                  onChange={() => setAction('exclude_avg')}
                />
                <span>仅取消均价</span>
              </label>
            </fieldset>

            {action === 'remove' ? (
              <fieldset className='flex flex-wrap items-center gap-x-4 gap-y-1.5 border-t pt-2'>
                <legend className='sr-only'>商品库联动处理</legend>
                <span className='font-medium text-foreground'>商品库</span>
                <label className='inline-flex cursor-pointer items-center gap-1.5'>
                  <input
                    aria-label='不改动商品库'
                    type='radio'
                    name='cleanup-screening-sync'
                    value='none'
                    disabled={submitting}
                    checked={screeningSync === 'none'}
                    onChange={() => setScreeningSync('none')}
                  />
                  <span>不改动</span>
                </label>
                <label className='inline-flex cursor-pointer items-center gap-1.5'>
                  <input
                    aria-label='同步标记排除'
                    type='radio'
                    name='cleanup-screening-sync'
                    value='exclude'
                    disabled={submitting}
                    checked={screeningSync === 'exclude'}
                    onChange={() => setScreeningSync('exclude')}
                  />
                  <span>标记排除</span>
                </label>
                <label className='inline-flex cursor-pointer items-center gap-1.5'>
                  <input
                    aria-label='同步从商品库删除'
                    type='radio'
                    name='cleanup-screening-sync'
                    value='delete'
                    disabled={submitting}
                    checked={screeningSync === 'delete'}
                    onChange={() => setScreeningSync('delete')}
                  />
                  <span className='font-medium text-destructive'>同步删除</span>
                </label>
                <span className='ml-auto text-[11px] text-muted-foreground'>{syncSummary}</span>
              </fieldset>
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
            type='submit'
            variant={action === 'remove' && screeningSync === 'delete' ? 'destructive' : 'default'}
            size='sm'
            disabled={submitting || selectedItems.length === 0}
          >
            {submitting
              ? '处理中…'
              : action === 'remove'
                ? `确认移出 ${selectedItems.length} 款`
                : `确认取消 ${selectedItems.length} 款均价`}
          </Button>
        </footer>
      </form>
    </dialog>
  );
}
