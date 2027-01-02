'use client';

import { useEffect, useId, useMemo, useState, type FormEvent } from 'react';
import { Icons } from '@/components/icons';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import {
  LARGE_STANDARD_BRACKETS,
  SMALL_STANDARD_BRACKETS,
  createDefaultCostPlanInput,
  evaluateCostPlanClient
} from '../cost-calculator';
import {
  ResearchApiError,
  newOperationId,
  type CostComponent,
  type CostPlan,
  type CostPlanInput,
  type ShippingChannelInput
} from '../types';
import CartonPackingMiniCard from './CartonPackingMiniCard';

interface Props {
  marketplace: string;
  researchId: string;
  recordVersion: string;
  analysisAsin: string;
  defaultSellPriceUsd?: number;
  plans: CostPlan[];
  onSavePlan: (params: {
    analysisAsin?: string;
    marketplace: string;
    researchId: string;
    expectedVersion: string;
    operationId: string;
    planId?: string;
    input: CostPlanInput;
  }) => Promise<unknown>;
  onDeletePlan: (params: {
    marketplace: string;
    researchId: string;
    expectedVersion: string;
    operationId: string;
    planId: string;
  }) => Promise<unknown>;
  onSetActivePlan: (params: {
    marketplace: string;
    researchId: string;
    expectedVersion: string;
    operationId: string;
    planId: string;
  }) => Promise<unknown>;
  isSaving: boolean;
  isDeleting: boolean;
  isSettingActive: boolean;
  onConflict?: (err: ResearchApiError) => void;
}

function parseNum(raw: string): number {
  const n = Number(raw);
  return Number.isFinite(n) ? n : 0;
}

function parseOptionalNum(raw: string): number | undefined {
  if (raw.trim() === '') return undefined;
  const n = Number(raw);
  return Number.isFinite(n) && n >= 0 ? n : undefined;
}

function calcComponentsTotals(components: CostComponent[]): { weightG: number; costCny: number } {
  let weightG = 0;
  let costCny = 0;
  for (const c of components) {
    const wt = Number.isFinite(c.unitWeightG) && c.unitWeightG > 0 ? c.unitWeightG : 0;
    const qty = Number.isFinite(c.quantity) && c.quantity > 0 ? c.quantity : 0;
    const cost = Number.isFinite(c.unitCostCny) && c.unitCostCny > 0 ? c.unitCostCny : 0;
    weightG += wt * qty;
    costCny += cost * qty;
  }
  return {
    weightG: Math.round(weightG * 100) / 100,
    costCny: Math.round(costCny * 100) / 100
  };
}

function syncPurchaseCost(prev: CostPlanInput, nextComponents: CostComponent[]): number {
  const prevCost = calcComponentsTotals(prev.components).costCny;
  const nextCost = calcComponentsTotals(nextComponents).costCny;
  if (nextCost === prevCost) {
    return prev.purchaseCostCny;
  }
  const wasSynced = Math.abs(prev.purchaseCostCny - prevCost) < 0.005;
  const startedFillingCosts = prevCost === 0 && nextCost > 0;
  if (wasSynced || startedFillingCosts) {
    return nextCost;
  }
  return prev.purchaseCostCny;
}

function fmtUsd(v: number): string {
  return `$${v.toFixed(2)}`;
}

function fmtCny(v: number): string {
  return `¥${v.toLocaleString('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
}

function fmtPct(v: number): string {
  return `${v.toFixed(1)}%`;
}

export function ResearchCostPlanSection({
  marketplace,
  researchId,
  recordVersion,
  analysisAsin,
  defaultSellPriceUsd,
  plans,
  onSavePlan,
  onDeletePlan,
  onSetActivePlan,
  isSaving,
  isDeleting,
  isSettingActive,
  onConflict
}: Props) {
  const uid = useId();
  const headingId = `${uid}-heading`;
  const compareCaptionId = `${uid}-compare-caption`;
  const shippingCaptionId = `${uid}-shipping-caption`;
  const fbaRefCaptionId = `${uid}-fba-ref-caption`;

  // 'new' means unsaved draft plan; otherwise the saved plan.id
  const [selectedId, setSelectedId] = useState<string>(() => plans[0]?.id ?? 'new');
  const [draft, setDraft] = useState<CostPlanInput>(() =>
    plans[0]?.input
      ? structuredClone(plans[0].input)
      : createDefaultCostPlanInput(defaultSellPriceUsd, 1)
  );
  const [dirty, setDirty] = useState(false);
  const [draftAsin, setDraftAsin] = useState(analysisAsin);
  const [statusMessage, setStatusMessage] = useState<{ type: 'ok' | 'err'; text: string } | null>(
    null
  );
  const [nameError, setNameError] = useState<string | null>(null);
  const [showFbaRef, setShowFbaRef] = useState(false);

  // Sync when switching research record or when server plans arrive
  useEffect(() => {
    if (dirty) return;
    if (plans.length === 0) {
      setSelectedId('new');
      setDraftAsin(analysisAsin);
      setDraft(createDefaultCostPlanInput(defaultSellPriceUsd, 1));
      return;
    }
    const existing = plans.find((p) => p.id === selectedId);
    if (existing) {
      setDraft(structuredClone(existing.input));
    } else {
      const first = plans[0];
      setSelectedId(first.id);
      setDraft(structuredClone(first.input));
    }
  }, [plans, researchId, analysisAsin, defaultSellPriceUsd]); // eslint-disable-line react-hooks/exhaustive-deps

  const computed = useMemo(() => evaluateCostPlanClient(draft), [draft]);

  const updateDraft = (updater: (prev: CostPlanInput) => CostPlanInput) => {
    setDraft((prev) => updater(prev));
    setDirty(true);
    setStatusMessage(null);
  };

  const handleSelectPlan = (plan: CostPlan) => {
    setSelectedId(plan.id);
    setDraft(structuredClone(plan.input));
    setDirty(false);
    setNameError(null);
    setStatusMessage(null);
  };

  const handleNewPlan = () => {
    setSelectedId('new');
    setDraftAsin(analysisAsin);
    setDraft(createDefaultCostPlanInput(defaultSellPriceUsd, plans.length + 1));
    setDirty(true);
    setNameError(null);
    setStatusMessage(null);
  };

  const handleDuplicatePlan = () => {
    const copy = structuredClone(draft);
    copy.name = `${copy.name}（副本）`;
    copy.isActive = false;
    setSelectedId('new');
    setDraftAsin(analysisAsin);
    setDraft(copy);
    setDirty(true);
    setNameError(null);
    setStatusMessage({
      type: 'ok',
      text: '已复制当前方案为新草稿，修改参数后点击保存即可横向对比。'
    });
  };

  const handleComponentChange = (idx: number, patch: Partial<CostComponent>) => {
    updateDraft((prev) => {
      const next = [...prev.components];
      next[idx] = { ...next[idx], ...patch };
      return {
        ...prev,
        components: next,
        purchaseCostCny: syncPurchaseCost(prev, next)
      };
    });
  };

  const handleAddComponent = () => {
    updateDraft((prev) => ({
      ...prev,
      components: [...prev.components, { name: '', unitWeightG: 0, quantity: 1, unitCostCny: 0 }]
    }));
  };

  const handleRemoveComponent = (idx: number) => {
    updateDraft((prev) => {
      const next = prev.components.filter((_, i) => i !== idx);
      return {
        ...prev,
        components: next,
        purchaseCostCny: syncPurchaseCost(prev, next)
      };
    });
  };

  const handleChannelChange = (idx: number, patch: Partial<ShippingChannelInput>) => {
    updateDraft((prev) => {
      const next = prev.shippingChannels.map((ch, i) => {
        if (patch.selected) {
          return i === idx ? { ...ch, ...patch, selected: true } : { ...ch, selected: false };
        }
        return i === idx ? { ...ch, ...patch } : ch;
      });
      return { ...prev, shippingChannels: next };
    });
  };

  const handleAddChannel = () => {
    updateDraft((prev) => ({
      ...prev,
      shippingChannels: [
        ...prev.shippingChannels,
        {
          name: '新头程渠道',
          transitDays: '15-20天',
          volumetricFactor: 167,
          rateCnyPerKg: 10,
          selected: prev.shippingChannels.length === 0
        }
      ]
    }));
  };

  const handleRemoveChannel = (idx: number) => {
    updateDraft((prev) => {
      const next = prev.shippingChannels.filter((_, i) => i !== idx);
      if (next.length > 0 && !next.some((c) => c.selected)) {
        next[0] = { ...next[0], selected: true };
      }
      return { ...prev, shippingChannels: next };
    });
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    const trimmedName = draft.name.trim();
    if (!trimmedName) {
      setNameError('请输入方案名称（如：包装方式1: 12个+彩盒）');
      document.getElementById(`${uid}-name`)?.focus();
      return;
    }
    setNameError(null);
    setStatusMessage(null);
    try {
      const res = (await onSavePlan({
        marketplace,
        researchId,
        expectedVersion: recordVersion,
        operationId: newOperationId(),
        planId: selectedId === 'new' ? undefined : selectedId,
        analysisAsin: selectedId === 'new' ? draftAsin : undefined,
        input: { ...draft, name: trimmedName }
      })) as { plan?: CostPlan } | undefined;
      if (res?.plan?.id) {
        setSelectedId(res.plan.id);
      }
      setDirty(false);
      setStatusMessage({ type: 'ok', text: `已保存「${trimmedName}」并更新利润测算快照。` });
    } catch (err) {
      if (err instanceof ResearchApiError && err.status === 412 && onConflict) {
        onConflict(err);
      }
      setStatusMessage({
        type: 'err',
        text: err instanceof Error ? err.message : '保存详细成本方案失败。'
      });
    }
  };

  const handleDeleteCurrent = async () => {
    if (selectedId === 'new') return;
    setStatusMessage(null);
    try {
      await onDeletePlan({
        marketplace,
        researchId,
        expectedVersion: recordVersion,
        operationId: newOperationId(),
        planId: selectedId
      });
      setDirty(false);
      setSelectedId('new');
      setStatusMessage({ type: 'ok', text: '已删除该成本方案。' });
    } catch (err) {
      if (err instanceof ResearchApiError && err.status === 412 && onConflict) {
        onConflict(err);
      }
      setStatusMessage({
        type: 'err',
        text: err instanceof Error ? err.message : '删除失败。'
      });
    }
  };

  const handleSetActive = async (planId: string) => {
    setStatusMessage(null);
    try {
      await onSetActivePlan({
        marketplace,
        researchId,
        expectedVersion: recordVersion,
        operationId: newOperationId(),
        planId
      });
      setStatusMessage({ type: 'ok', text: '已设为主推成本方案。' });
    } catch (err) {
      if (err instanceof ResearchApiError && err.status === 412 && onConflict) {
        onConflict(err);
      }
      setStatusMessage({
        type: 'err',
        text: err instanceof Error ? err.message : '切换主推方案失败。'
      });
    }
  };

  // Cost breakdown segments for visual bar
  const breakdownItems = useMemo(() => {
    const rev = computed.netRevenueUsd > 0 ? computed.netRevenueUsd : 1;
    const raw = [
      { label: '采购+包材', usd: computed.productAndPkgUsd, color: 'bg-sky-500' },
      { label: '头程+附加', usd: computed.firstLegUsd, color: 'bg-cyan-500' },
      { label: 'FBA履约+仓租', usd: computed.fbaTotalUsd, color: 'bg-amber-500' },
      { label: '平台佣金', usd: computed.referralFeeUsd, color: 'bg-violet-500' },
      { label: '广告TACOS', usd: computed.adCostUsd, color: 'bg-rose-400' },
      {
        label: '退货+其他',
        usd: computed.returnLossUsd + (draft.otherUsd || 0),
        color: 'bg-slate-400'
      },
      {
        label: computed.netProfitUsd >= 0 ? '单件净利' : '单件亏损',
        usd: Math.max(0, computed.netProfitUsd),
        color: computed.netProfitUsd >= 0 ? 'bg-emerald-500' : 'bg-red-600'
      }
    ];
    return raw.map((item) => ({
      ...item,
      pct: Math.max(0, (item.usd / rev) * 100)
    }));
  }, [computed, draft.otherUsd]);

  const activeSavedPlan = plans.find((p) => p.id === selectedId);
  const profitHealthy = computed.netMarginPct >= 20;
  const profitNegative = computed.netProfitUsd < 0;
  const componentsTotals = useMemo(
    () => calcComponentsTotals(draft.components),
    [draft.components]
  );
  const purchaseCostSynced =
    componentsTotals.costCny > 0 &&
    Math.abs(draft.purchaseCostCny - componentsTotals.costCny) < 0.005;

  return (
    <section
      id='sec-detailed-profit'
      className='space-y-4 rounded-2xl border border-border/80 bg-card p-5 shadow-sm'
    >
      {/* Header */}
      <div className='flex flex-wrap items-start justify-between gap-3'>
        <div>
          <div className='flex flex-wrap items-center gap-2'>
            <h3 id={headingId} className='text-base font-bold tracking-tight'>
              详细利润与包装/头程测算
            </h3>
            <span className='rounded-full bg-indigo-500/10 px-2.5 py-0.5 text-[11px] font-semibold text-indigo-700 dark:text-indigo-300'>
              {computed.fbaSizeTier}
              {computed.fbaWeightBracket ? ` · ${computed.fbaWeightBracket}` : ''}
            </span>
          </div>
          <p role='status' className='text-xs text-muted-foreground'>
            测算商品{' '}
            {selectedId === 'new'
              ? draftAsin
              : plans.find((p) => p.id === selectedId)?.snapshotAsin || '—'}
            {selectedId === 'new' && dirty && draftAsin !== analysisAsin
              ? ' · 未保存草稿保留原商品，新建方案使用当前分析商品'
              : selectedId !== 'new'
                ? ' · 编辑保留原商品，新建方案使用当前分析商品'
                : ''}
          </p>
          <p className='mt-0.5 text-xs text-muted-foreground'>
            按配件重量、单件包装尺寸、外箱装箱与多头程渠道精确核算 FBA
            尾程、月度仓租与全链路净利，支持多包装方案横向对比。
          </p>
        </div>

        <div className='flex flex-wrap items-center gap-1.5'>
          <Button
            type='button'
            variant='outline'
            size='sm'
            onClick={handleNewPlan}
            className='text-xs'
          >
            <Icons.ecomPlus className='size-3.5' />
            新建方案
          </Button>
          <Button
            type='button'
            variant='outline'
            size='sm'
            onClick={handleDuplicatePlan}
            className='text-xs'
          >
            <Icons.ecomCopy className='size-3.5' />
            复制对比
          </Button>
        </div>
      </div>

      {/* Scheme Switcher Pills */}
      <div className='flex flex-wrap items-center gap-2 border-b pb-3'>
        {plans.map((p) => {
          const isCurrent = selectedId === p.id;
          return (
            // ui-guard-ignore: selectable cost plan switcher chip
            <button
              key={p.id}
              type='button'
              onClick={() => handleSelectPlan(p)}
              className={cn(
                'inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 text-xs font-medium transition-colors',
                isCurrent
                  ? 'border-primary bg-primary text-primary-foreground'
                  : 'border-border bg-background hover:bg-muted'
              )}
            >
              {p.input.isActive ? <Icons.ecomStar className='size-3.5 text-amber-400' /> : null}
              <span className='max-w-[200px] truncate'>{p.input.name}</span>
              <span
                className={cn(
                  'rounded px-1.5 py-0.5 text-[10px] font-semibold tabular-nums',
                  isCurrent
                    ? 'bg-primary-foreground/20 text-primary-foreground'
                    : p.computed.netMarginPct >= 20
                      ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                      : p.computed.netProfitUsd < 0
                        ? 'bg-red-500/15 text-red-700 dark:text-red-300'
                        : 'bg-amber-500/15 text-amber-700 dark:text-amber-300'
                )}
              >
                {fmtPct(p.computed.netMarginPct)}
              </span>
            </button>
          );
        })}
        {selectedId === 'new' ? (
          <span className='inline-flex items-center gap-1.5 rounded-lg border border-dashed border-primary/60 bg-primary/5 px-3 py-1.5 text-xs font-medium text-primary'>
            未保存新方案：{draft.name || '未命名'}
          </span>
        ) : null}
      </div>

      {/* Side-by-side Scheme Comparison Table (when >= 2 saved plans) */}
      {plans.length >= 2 ? (
        <div
          // oxlint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- Named overflow region keeps keyboard scrolling reachable.
          tabIndex={0}
          role='region'
          aria-labelledby={compareCaptionId}
          className='overflow-x-auto rounded-xl border bg-muted/20'
        >
          <table className='w-full border-separate border-spacing-0 text-xs'>
            <caption
              id={compareCaptionId}
              className='border-b bg-muted/40 px-3 py-2 text-left text-xs font-semibold text-foreground'
            >
              多包装方案横向对比（点击方案名称可切换编辑）
            </caption>
            <thead className='sticky top-0 z-10 bg-muted [&_th]:bg-muted'>
              <tr className='text-left text-[11px] text-muted-foreground'>
                <th
                  scope='col'
                  className='sticky left-0 z-20 border-b bg-muted px-3 py-2 font-medium'
                >
                  方案名称
                </th>
                <th scope='col' className='border-b px-2.5 py-2 text-right font-medium'>
                  单件重
                </th>
                <th scope='col' className='border-b px-2.5 py-2 font-medium'>
                  FBA 分段 / 配送费
                </th>
                <th scope='col' className='border-b px-2.5 py-2 text-right font-medium'>
                  头程(RMB/件)
                </th>
                <th scope='col' className='border-b px-2.5 py-2 text-right font-medium'>
                  到仓成本
                </th>
                <th scope='col' className='border-b px-2.5 py-2 text-right font-medium'>
                  单件净利
                </th>
                <th scope='col' className='border-b px-2.5 py-2 text-right font-medium'>
                  净利率
                </th>
                <th scope='col' className='border-b px-2.5 py-2 text-right font-medium'>
                  ROI
                </th>
                <th scope='col' className='border-b px-2.5 py-2 text-right font-medium'>
                  盈亏平衡ACOS
                </th>
                <th scope='col' className='border-b px-2.5 py-2 text-right font-medium'>
                  操作
                </th>
              </tr>
            </thead>
            <tbody className='divide-y'>
              {plans.map((p) => (
                <tr
                  key={p.id}
                  className={cn(
                    'transition-colors hover:bg-muted/40',
                    selectedId === p.id && 'bg-primary/5'
                  )}
                >
                  <th
                    scope='row'
                    className='sticky left-0 z-10 bg-card px-3 py-2 text-left font-medium'
                  >
                    {/* ui-guard-ignore: inline table plan name trigger */}
                    <button
                      type='button'
                      onClick={() => handleSelectPlan(p)}
                      className='inline-flex items-center gap-1 text-left hover:underline'
                    >
                      {p.input.isActive ? (
                        <Icons.ecomStar className='size-3.5 shrink-0 text-amber-500' />
                      ) : null}
                      <span className='max-w-[180px] truncate'>{p.input.name}</span>
                    </button>
                  </th>
                  <td className='px-2.5 py-2 text-right tabular-nums'>
                    {p.computed.unitWeightG.toFixed(1)}g
                  </td>
                  <td className='px-2.5 py-2'>
                    <span>{p.computed.fbaSizeTier}</span>
                    <span className='ml-1.5 font-semibold tabular-nums'>
                      {fmtUsd(p.computed.fbaFulfillmentFeeUsd)}
                    </span>
                  </td>
                  <td className='px-2.5 py-2 text-right tabular-nums'>
                    ¥{p.computed.selectedUnitFreightCny.toFixed(2)}
                    <span className='ml-1 text-[10px] text-muted-foreground'>
                      ({p.computed.selectedChannelName || '-'})
                    </span>
                  </td>
                  <td className='px-2.5 py-2 text-right tabular-nums'>
                    {fmtUsd(p.computed.landedCostUsd)}
                  </td>
                  <td
                    className={cn(
                      'px-2.5 py-2 text-right font-semibold tabular-nums',
                      p.computed.netProfitUsd >= 0
                        ? 'text-emerald-600 dark:text-emerald-400'
                        : 'text-red-600 dark:text-red-400'
                    )}
                  >
                    {fmtUsd(p.computed.netProfitUsd)}
                  </td>
                  <td className='px-2.5 py-2 text-right font-semibold tabular-nums'>
                    {fmtPct(p.computed.netMarginPct)}
                  </td>
                  <td className='px-2.5 py-2 text-right tabular-nums'>
                    {fmtPct(p.computed.roiPct)}
                  </td>
                  <td className='px-2.5 py-2 text-right tabular-nums'>
                    {fmtPct(p.computed.breakevenAcosPct)}
                  </td>
                  <td className='px-2.5 py-2 text-right'>
                    {p.input.isActive ? (
                      <span className='rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-medium text-amber-700 dark:text-amber-300'>
                        主推
                      </span>
                    ) : (
                      <Button
                        type='button'
                        variant='link'
                        size='xs'
                        disabled={isSettingActive}
                        onClick={() => void handleSetActive(p.id)}
                        className='h-auto px-0 text-[11px]'
                      >
                        设为主推
                      </Button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : null}

      {/* Real-time KPI Strip */}
      <div className='grid grid-cols-2 gap-2.5 sm:grid-cols-5'>
        <div
          className={cn(
            'rounded-xl border p-3',
            profitNegative
              ? 'border-red-500/40 bg-red-500/5'
              : profitHealthy
                ? 'border-emerald-500/40 bg-emerald-500/5'
                : 'border-amber-500/40 bg-amber-500/5'
          )}
        >
          <div className='text-[11px] text-muted-foreground'>单件净利润</div>
          <div
            className={cn(
              'mt-1 text-lg font-bold tabular-nums',
              profitNegative
                ? 'text-red-600 dark:text-red-400'
                : profitHealthy
                  ? 'text-emerald-600 dark:text-emerald-400'
                  : 'text-amber-600 dark:text-amber-400'
            )}
          >
            {fmtUsd(computed.netProfitUsd)}
          </div>
          <div className='text-[11px] text-muted-foreground tabular-nums'>
            {fmtCny(computed.netProfitCny)} / 件
          </div>
        </div>

        <div className='rounded-xl border bg-muted/20 p-3'>
          <div className='text-[11px] text-muted-foreground'>净利率 / 盈亏平衡ACOS</div>
          <div className='mt-1 text-lg font-bold tabular-nums'>{fmtPct(computed.netMarginPct)}</div>
          <div className='text-[11px] text-muted-foreground tabular-nums'>
            广告上限 {fmtPct(computed.breakevenAcosPct)}
          </div>
        </div>

        <div className='rounded-xl border bg-muted/20 p-3'>
          <div className='text-[11px] text-muted-foreground'>资金回报率 ROI</div>
          <div className='mt-1 text-lg font-bold tabular-nums'>{fmtPct(computed.roiPct)}</div>
          <div className='text-[11px] text-muted-foreground tabular-nums'>
            盈亏平衡售价 {fmtUsd(computed.breakevenPriceUsd)}
          </div>
        </div>

        <div className='rounded-xl border bg-muted/20 p-3'>
          <div className='text-[11px] text-muted-foreground'>单件到仓 + FBA 费用</div>
          <div className='mt-1 text-lg font-bold tabular-nums'>
            {fmtUsd(computed.landedCostUsd + computed.fbaTotalUsd)}
          </div>
          <div className='text-[11px] text-muted-foreground tabular-nums'>
            到仓 {fmtUsd(computed.landedCostUsd)} + FBA {fmtUsd(computed.fbaTotalUsd)}
          </div>
        </div>

        <div className='rounded-xl border bg-muted/20 p-3'>
          <div className='text-[11px] text-muted-foreground'>
            首批出货（{computed.totalUnits.toLocaleString('zh-CN')} 件）
          </div>
          <div className='mt-1 text-sm font-bold tabular-nums'>
            投入 {fmtCny(computed.batchTotalInvestmentCny)}
          </div>
          <div className='mt-0.5 text-[11px] text-emerald-600 dark:text-emerald-400 tabular-nums'>
            预计净利 {fmtCny(computed.batchTotalProfitCny)}
          </div>
        </div>
      </div>

      {/* Visual Cost Breakdown Bar */}
      <div className='space-y-1.5 rounded-xl border bg-muted/10 p-3'>
        <div className='flex flex-wrap items-center justify-between gap-2 text-[11px]'>
          <span className='font-medium'>
            单件成本结构（实际到手价 {fmtUsd(computed.netRevenueUsd)}
            {draft.packQty > 1 ? ` · 单片折算 ${fmtUsd(computed.unitEquivPriceUsd)}/个` : ''}）
          </span>
          <span className='text-muted-foreground tabular-nums'>
            总成本 {fmtUsd(computed.totalCostUsd)}
          </span>
        </div>
        <div className='flex h-2.5 w-full overflow-hidden rounded-full bg-muted'>
          {breakdownItems.map((seg) =>
            seg.pct > 0 ? (
              <div
                key={seg.label}
                style={{ width: `${Math.min(100, seg.pct)}%` }}
                className={cn('h-full transition-all', seg.color)}
                title={`${seg.label}: ${fmtUsd(seg.usd)} (${seg.pct.toFixed(1)}%)`}
              />
            ) : null
          )}
        </div>
        <div className='flex flex-wrap gap-x-3 gap-y-1 pt-0.5 text-[11px] text-muted-foreground'>
          {breakdownItems.map((seg) => (
            <span key={seg.label} className='inline-flex items-center gap-1 tabular-nums'>
              <span className={cn('inline-block size-2 rounded-full', seg.color)} />
              <span>{seg.label}</span>
              <strong className='font-medium text-foreground'>{fmtUsd(seg.usd)}</strong>
              <span>({seg.pct.toFixed(1)}%)</span>
            </span>
          ))}
        </div>
      </div>

      {/* Main Editable Form */}
      <form
        aria-labelledby={headingId}
        onSubmit={(e) => void handleSubmit(e)}
        className='space-y-4'
      >
        {/* Scheme Name & Notes */}
        <div className='grid gap-3 sm:grid-cols-3'>
          <div className='space-y-1'>
            <label
              id={`${uid}-name-label`}
              htmlFor={`${uid}-name`}
              className='block text-xs font-semibold'
            >
              方案名称{' '}
              <span aria-hidden='true' className='text-destructive'>
                *
              </span>
            </label>
            <input
              aria-labelledby={`${uid}-name-label`}
              id={`${uid}-name`}
              name='plan_name'
              type='text'
              required
              value={draft.name}
              aria-invalid={nameError ? 'true' : undefined}
              aria-describedby={nameError ? `${uid}-name-err` : undefined}
              onChange={(e) => {
                setNameError(null);
                updateDraft((p) => ({ ...p, name: e.target.value }));
              }}
              placeholder='如：包装方式1: 12个+纸卡+彩盒+真空'
              className='w-full rounded-md border bg-background px-2.5 py-1.5 text-xs'
            />
            {nameError ? (
              <p id={`${uid}-name-err`} className='text-[11px] text-destructive'>
                {nameError}
              </p>
            ) : null}
          </div>
          <div className='space-y-1 sm:col-span-2'>
            <label
              id={`${uid}-notes-label`}
              htmlFor={`${uid}-notes`}
              className='block text-xs font-semibold'
            >
              包装结构备注
            </label>
            <input
              aria-labelledby={`${uid}-notes-label`}
              id={`${uid}-notes`}
              name='plan_notes'
              type='text'
              value={draft.notes}
              onChange={(e) => updateDraft((p) => ({ ...p, notes: e.target.value }))}
              placeholder='如：#1盒 5.4×5.8×8.2+4cm；3个/盒，共4盒+热收缩'
              className='w-full rounded-md border bg-background px-2.5 py-1.5 text-xs'
            />
          </div>
        </div>

        {/* Fieldset 1: 配件/包材清单与采购成本 (BOM) */}
        <fieldset className='space-y-2.5 rounded-xl border p-3.5'>
          <legend className='px-1 text-xs font-semibold'>
            1. 配件、包材清单与采购成本（单件重：{computed.unitWeightG.toFixed(2)} g · 采购成本：¥
            {draft.purchaseCostCny.toFixed(2)}
            {draft.packQty > 1 ? ` · ${draft.packQty} 个/件` : ''}）
          </legend>
          <div className='flex flex-wrap items-center justify-between gap-2 text-[11px] text-muted-foreground'>
            <span>
              按配件单重 × 用量、单价 × 用量自动汇总单件重量与采购成本，也可在下方手动覆盖。
            </span>
            <Button
              type='button'
              variant='outline'
              size='xs'
              onClick={handleAddComponent}
              className='text-[11px]'
            >
              <Icons.ecomPlus className='size-3' />
              添加配件
            </Button>
          </div>

          <div className='space-y-1.5'>
            {draft.components.map((comp, idx) => (
              <div
                key={idx}
                className='grid grid-cols-12 items-center gap-2 rounded-lg bg-muted/20 p-2 text-xs'
              >
                <div className='col-span-4'>
                  <label
                    id={`${uid}-comp-name-${idx}-label`}
                    htmlFor={`${uid}-comp-name-${idx}`}
                    className='sr-only'
                  >
                    配件名称
                  </label>
                  <input
                    aria-labelledby={`${uid}-comp-name-${idx}-label`}
                    id={`${uid}-comp-name-${idx}`}
                    name={`comp_name_${idx}`}
                    type='text'
                    value={comp.name}
                    onChange={(e) => handleComponentChange(idx, { name: e.target.value })}
                    placeholder='配件/包材名称（如双齿发爪、天窗盒）'
                    className='w-full rounded border bg-background px-2 py-1 text-xs'
                  />
                </div>
                <div className='col-span-2'>
                  <label
                    id={`${uid}-comp-wt-${idx}-label`}
                    htmlFor={`${uid}-comp-wt-${idx}`}
                    className='block text-[10px] text-muted-foreground'
                  >
                    单重(g)
                  </label>
                  <input
                    aria-labelledby={`${uid}-comp-wt-${idx}-label`}
                    id={`${uid}-comp-wt-${idx}`}
                    name={`comp_weight_${idx}`}
                    type='text'
                    inputMode='decimal'
                    value={comp.unitWeightG}
                    onChange={(e) =>
                      handleComponentChange(idx, { unitWeightG: parseNum(e.target.value) })
                    }
                    className='w-full rounded border bg-background px-2 py-1 text-xs tabular-nums'
                  />
                </div>
                <div className='col-span-2'>
                  <label
                    id={`${uid}-comp-qty-${idx}-label`}
                    htmlFor={`${uid}-comp-qty-${idx}`}
                    className='block text-[10px] text-muted-foreground'
                  >
                    用量
                  </label>
                  <input
                    aria-labelledby={`${uid}-comp-qty-${idx}-label`}
                    id={`${uid}-comp-qty-${idx}`}
                    name={`comp_qty_${idx}`}
                    type='text'
                    inputMode='decimal'
                    value={comp.quantity}
                    onChange={(e) =>
                      handleComponentChange(idx, { quantity: parseNum(e.target.value) })
                    }
                    className='w-full rounded border bg-background px-2 py-1 text-xs tabular-nums'
                  />
                </div>
                <div className='col-span-2'>
                  <label
                    id={`${uid}-comp-cost-${idx}-label`}
                    htmlFor={`${uid}-comp-cost-${idx}`}
                    className='block text-[10px] text-muted-foreground'
                  >
                    单价(RMB)
                  </label>
                  <input
                    aria-labelledby={`${uid}-comp-cost-${idx}-label`}
                    id={`${uid}-comp-cost-${idx}`}
                    name={`comp_cost_${idx}`}
                    type='text'
                    inputMode='decimal'
                    value={comp.unitCostCny}
                    onChange={(e) =>
                      handleComponentChange(idx, { unitCostCny: parseNum(e.target.value) })
                    }
                    className='w-full rounded border bg-background px-2 py-1 text-xs tabular-nums'
                  />
                </div>
                <div className='col-span-2 flex items-center justify-end gap-2'>
                  <div className='text-right leading-tight tabular-nums'>
                    <div className='text-[11px] font-medium text-foreground'>
                      ¥{(comp.unitCostCny * comp.quantity).toFixed(2)}
                    </div>
                    <div className='text-[10px] text-muted-foreground'>
                      {(comp.unitWeightG * comp.quantity).toFixed(1)}g
                    </div>
                  </div>
                  <Button
                    type='button'
                    variant='ghost'
                    size='icon-xs'
                    onClick={() => handleRemoveComponent(idx)}
                    aria-label={`删除配件 ${comp.name || idx + 1}`}
                    className='text-muted-foreground hover:bg-destructive/10 hover:text-destructive'
                  >
                    <Icons.ecomTrash2 className='size-3.5' />
                  </Button>
                </div>
              </div>
            ))}
          </div>

          <div className='grid grid-cols-1 gap-3 rounded-lg bg-muted/20 p-2.5 sm:grid-cols-3'>
            <div className='space-y-1'>
              <label
                id={`${uid}-purchase-label`}
                htmlFor={`${uid}-purchase`}
                className='block text-[11px] font-medium'
              >
                采购成本 (RMB/件)
              </label>
              <input
                aria-labelledby={`${uid}-purchase-label`}
                id={`${uid}-purchase`}
                name='purchase_cost_cny'
                type='text'
                inputMode='decimal'
                aria-describedby={`${uid}-purchase-hint`}
                value={draft.purchaseCostCny}
                onChange={(e) =>
                  updateDraft((p) => ({ ...p, purchaseCostCny: parseNum(e.target.value) }))
                }
                className='w-full rounded-md border bg-background px-2.5 py-1.5 text-xs font-semibold tabular-nums'
              />
              <div
                id={`${uid}-purchase-hint`}
                className='flex flex-wrap items-center justify-between gap-1 text-[10px] text-muted-foreground tabular-nums'
              >
                {purchaseCostSynced ? (
                  <span>已按清单自动汇总 ¥{componentsTotals.costCny.toFixed(2)}</span>
                ) : componentsTotals.costCny > 0 ? (
                  <>
                    <span>清单汇总 ¥{componentsTotals.costCny.toFixed(2)}（已手动覆盖）</span>
                    <Button
                      type='button'
                      variant='link'
                      size='xs'
                      onClick={() =>
                        updateDraft((p) => ({ ...p, purchaseCostCny: componentsTotals.costCny }))
                      }
                      className='h-auto px-0 text-[10px]'
                    >
                      按清单同步
                    </Button>
                  </>
                ) : (
                  <span>填写上方单价后自动汇总，也可直接输入</span>
                )}
              </div>
            </div>

            <div className='space-y-1'>
              <label
                id={`${uid}-pack-label`}
                htmlFor={`${uid}-pack`}
                className='block text-[11px] font-medium'
              >
                每件内含数 (Pack)
              </label>
              <input
                aria-labelledby={`${uid}-pack-label`}
                id={`${uid}-pack`}
                name='pack_qty'
                type='text'
                inputMode='numeric'
                aria-describedby={`${uid}-pack-hint`}
                value={draft.packQty}
                onChange={(e) =>
                  updateDraft((p) => ({
                    ...p,
                    packQty: Math.max(1, Math.trunc(parseNum(e.target.value)))
                  }))
                }
                className='w-full rounded-md border bg-background px-2.5 py-1.5 text-xs tabular-nums'
              />
              <span id={`${uid}-pack-hint`} className='block text-[10px] text-muted-foreground'>
                多件装用于折算单个售价（如 12 件装填 12）
              </span>
            </div>

            <div className='space-y-1'>
              <label
                id={`${uid}-weight-override-label`}
                htmlFor={`${uid}-weight-override`}
                className='block text-[11px] font-medium'
              >
                手动覆盖单件重 (g)
              </label>
              <input
                aria-labelledby={`${uid}-weight-override-label`}
                id={`${uid}-weight-override`}
                name='unit_weight_override_g'
                type='text'
                inputMode='decimal'
                aria-describedby={`${uid}-weight-override-hint`}
                value={draft.unitWeightOverrideG ?? ''}
                onChange={(e) =>
                  updateDraft((p) => ({
                    ...p,
                    unitWeightOverrideG: parseOptionalNum(e.target.value)
                  }))
                }
                placeholder={`自动 ${componentsTotals.weightG.toFixed(1)}`}
                className='w-full rounded-md border bg-background px-2.5 py-1.5 text-xs tabular-nums'
              />
              <span
                id={`${uid}-weight-override-hint`}
                className='block text-[10px] text-muted-foreground tabular-nums'
              >
                留空则按清单自动汇总 {componentsTotals.weightG.toFixed(1)} g
              </span>
            </div>
          </div>
        </fieldset>

        {/* Fieldset 2: 单件包装规格、FBA 尾程配送费与月度仓租 */}
        <fieldset className='space-y-3 rounded-xl border p-3.5'>
          <legend className='px-1 text-xs font-semibold'>
            2. 单件包装规格、FBA 尾程配送费与月度仓租
          </legend>
          <div className='grid grid-cols-2 gap-3 sm:grid-cols-6'>
            <div className='space-y-1'>
              <label
                id={`${uid}-ul-label`}
                htmlFor={`${uid}-ul`}
                className='block text-[11px] font-medium'
              >
                单件长 (cm)
              </label>
              <input
                aria-labelledby={`${uid}-ul-label`}
                id={`${uid}-ul`}
                name='unit_length_cm'
                type='text'
                inputMode='decimal'
                value={draft.unitLengthCm}
                onChange={(e) =>
                  updateDraft((p) => ({
                    ...p,
                    cartonMixIndex: undefined,
                    unitsPerCartonOverride: undefined,
                    unitLengthCm: parseNum(e.target.value)
                  }))
                }
                className='w-full rounded-md border bg-background px-2 py-1.5 text-xs tabular-nums'
              />
              <span className='block text-[10px] text-muted-foreground tabular-nums'>
                {computed.unitLengthIn.toFixed(2)} in
              </span>
            </div>
            <div className='space-y-1'>
              <label
                id={`${uid}-uw-label`}
                htmlFor={`${uid}-uw`}
                className='block text-[11px] font-medium'
              >
                单件宽 (cm)
              </label>
              <input
                aria-labelledby={`${uid}-uw-label`}
                id={`${uid}-uw`}
                name='unit_width_cm'
                type='text'
                inputMode='decimal'
                value={draft.unitWidthCm}
                onChange={(e) =>
                  updateDraft((p) => ({
                    ...p,
                    cartonMixIndex: undefined,
                    unitsPerCartonOverride: undefined,
                    unitWidthCm: parseNum(e.target.value)
                  }))
                }
                className='w-full rounded-md border bg-background px-2 py-1.5 text-xs tabular-nums'
              />
              <span className='block text-[10px] text-muted-foreground tabular-nums'>
                {computed.unitWidthIn.toFixed(2)} in
              </span>
            </div>
            <div className='space-y-1'>
              <label
                id={`${uid}-uh-label`}
                htmlFor={`${uid}-uh`}
                className='block text-[11px] font-medium'
              >
                单件高 (cm)
              </label>
              <input
                aria-labelledby={`${uid}-uh-label`}
                id={`${uid}-uh`}
                name='unit_height_cm'
                type='text'
                inputMode='decimal'
                value={draft.unitHeightCm}
                onChange={(e) =>
                  updateDraft((p) => ({
                    ...p,
                    cartonMixIndex: undefined,
                    unitsPerCartonOverride: undefined,
                    unitHeightCm: parseNum(e.target.value)
                  }))
                }
                className='w-full rounded-md border bg-background px-2 py-1.5 text-xs tabular-nums'
              />
              <span className='block text-[10px] text-muted-foreground tabular-nums'>
                {computed.unitHeightIn.toFixed(2)} in
              </span>
            </div>
            <div className='space-y-1'>
              <label
                id={`${uid}-fba-ov-label`}
                htmlFor={`${uid}-fba-ov`}
                className='block text-[11px] font-medium text-amber-700 dark:text-amber-300'
              >
                FBA 配送费 ($)
              </label>
              <input
                aria-labelledby={`${uid}-fba-ov-label`}
                id={`${uid}-fba-ov`}
                name='fba_fee_override_usd'
                type='text'
                inputMode='decimal'
                value={draft.fbaFeeOverrideUsd ?? ''}
                onChange={(e) =>
                  updateDraft((p) => ({
                    ...p,
                    fbaFeeOverrideUsd: parseOptionalNum(e.target.value)
                  }))
                }
                placeholder={`自动 ${computed.fbaFulfillmentFeeUsd.toFixed(2)}`}
                className='w-full rounded-md border border-amber-400/60 bg-amber-50/30 px-2 py-1.5 text-xs font-semibold tabular-nums dark:bg-amber-950/20'
              />
              <span className='block text-[10px] text-muted-foreground tabular-nums'>
                计费重 {computed.fbaBillableWeightLb.toFixed(2)}lb (
                {computed.fbaBillableWeightG.toFixed(0)}g)
              </span>
            </div>
            <div className='space-y-1'>
              <label
                id={`${uid}-storage-ov-label`}
                htmlFor={`${uid}-storage-ov`}
                className='block text-[11px] font-medium text-amber-700 dark:text-amber-300'
              >
                月度仓租 ($)
              </label>
              <input
                aria-labelledby={`${uid}-storage-ov-label`}
                id={`${uid}-storage-ov`}
                name='storage_fee_override_usd'
                type='text'
                inputMode='decimal'
                value={draft.storageFeeOverrideUsd ?? ''}
                onChange={(e) =>
                  updateDraft((p) => ({
                    ...p,
                    storageFeeOverrideUsd: parseOptionalNum(e.target.value)
                  }))
                }
                placeholder={`自动 ${computed.fbaStorageFeeUsd.toFixed(2)}`}
                className='w-full rounded-md border border-amber-400/60 bg-amber-50/30 px-2 py-1.5 text-xs tabular-nums dark:bg-amber-950/20'
              />
              <span className='block text-[10px] text-muted-foreground tabular-nums'>
                体积 {computed.unitVolumeFt3.toFixed(4)} ft³
              </span>
            </div>
            <div className='space-y-1'>
              <label
                id={`${uid}-inbound-label`}
                htmlFor={`${uid}-inbound`}
                className='block text-[11px] font-medium'
              >
                入库配置费 ($)
              </label>
              <input
                aria-labelledby={`${uid}-inbound-label`}
                id={`${uid}-inbound`}
                name='inbound_placement_usd'
                type='text'
                inputMode='decimal'
                value={draft.inboundPlacementUsd}
                onChange={(e) =>
                  updateDraft((p) => ({ ...p, inboundPlacementUsd: parseNum(e.target.value) }))
                }
                className='w-full rounded-md border bg-background px-2 py-1.5 text-xs tabular-nums'
              />
              <span className='block text-[10px] text-muted-foreground'>选填</span>
            </div>
          </div>

          <div className='flex flex-wrap items-center justify-between gap-2 rounded-lg bg-muted/20 px-3 py-2 text-[11px]'>
            <div className='flex flex-wrap items-center gap-3'>
              <span className='font-medium'>仓租季节：</span>
              <label
                id={`${uid}-choice-1-label`}
                htmlFor={`${uid}-choice-1`}
                className='inline-flex cursor-pointer items-center gap-1'
              >
                <input
                  aria-labelledby={`${uid}-choice-1-label`}
                  id={`${uid}-choice-1`}
                  type='radio'
                  name={`${uid}-season`}
                  checked={draft.storageSeason !== 'peak'}
                  onChange={() => updateDraft((p) => ({ ...p, storageSeason: 'off_peak' }))}
                />
                <span>淡季 1-9月 ($0.78/ft³)</span>
              </label>
              <label
                id={`${uid}-choice-2-label`}
                htmlFor={`${uid}-choice-2`}
                className='inline-flex cursor-pointer items-center gap-1'
              >
                <input
                  aria-labelledby={`${uid}-choice-2-label`}
                  id={`${uid}-choice-2`}
                  type='radio'
                  name={`${uid}-season`}
                  checked={draft.storageSeason === 'peak'}
                  onChange={() => updateDraft((p) => ({ ...p, storageSeason: 'peak' }))}
                />
                <span>旺季 10-12月 ($2.40/ft³)</span>
              </label>
              <label htmlFor={`${uid}-days`} className='inline-flex items-center gap-1'>
                <span id={`${uid}-days-label`}>在库天数：</span>
                <input
                  aria-labelledby={`${uid}-days-label`}
                  id={`${uid}-days`}
                  name='storage_days'
                  type='text'
                  inputMode='numeric'
                  value={draft.storageDays}
                  onChange={(e) =>
                    updateDraft((p) => ({
                      ...p,
                      storageDays: Math.max(1, Math.trunc(parseNum(e.target.value)))
                    }))
                  }
                  className='w-14 rounded border bg-background px-1.5 py-0.5 text-xs tabular-nums'
                />
              </label>
            </div>

            {/* ui-guard-ignore: collapsible FBA reference table trigger */}
            <button
              type='button'
              aria-expanded={showFbaRef}
              aria-controls={`${uid}-fba-ref`}
              onClick={() => setShowFbaRef((v) => !v)}
              className='inline-flex items-center gap-1 text-primary hover:underline'
            >
              {showFbaRef ? (
                <Icons.chevronUp className='size-3.5' />
              ) : (
                <Icons.chevronDown className='size-3.5' />
              )}
              查看 FBA 尺寸分段与运费阶梯表
            </button>
          </div>

          {showFbaRef ? (
            <div
              id={`${uid}-fba-ref`}
              // oxlint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- Named overflow region keeps keyboard scrolling reachable.
              tabIndex={0}
              role='region'
              aria-labelledby={fbaRefCaptionId}
              className='max-h-64 overflow-auto rounded-lg border'
            >
              <table className='w-full border-separate border-spacing-0 text-[11px]'>
                <caption id={fbaRefCaptionId} className='sr-only'>
                  美国站 FBA 尺寸分段与尾程配送费阶梯参考表
                </caption>
                <thead className='sticky top-0 z-10 bg-muted'>
                  <tr className='text-left text-muted-foreground'>
                    <th scope='col' className='border-b px-2.5 py-1.5'>
                      尺寸分段
                    </th>
                    <th scope='col' className='border-b px-2.5 py-1.5'>
                      发货计费重量
                    </th>
                    <th scope='col' className='border-b px-2.5 py-1.5'>
                      次长边上限
                    </th>
                    <th scope='col' className='border-b px-2.5 py-1.5'>
                      最短边上限
                    </th>
                    <th scope='col' className='border-b px-2.5 py-1.5 text-right'>
                      FBA 运费
                    </th>
                  </tr>
                </thead>
                <tbody className='divide-y'>
                  {[...SMALL_STANDARD_BRACKETS, ...LARGE_STANDARD_BRACKETS].map((row, i) => {
                    const isMatch =
                      row.tier === computed.fbaSizeTier &&
                      row.weightLabel === computed.fbaWeightBracket;
                    return (
                      <tr key={i} className={cn(isMatch && 'bg-amber-500/15 font-semibold')}>
                        <td className='px-2.5 py-1'>{row.tier}</td>
                        <td className='px-2.5 py-1'>{row.weightLabel}</td>
                        <td className='px-2.5 py-1 text-muted-foreground'>{row.medianLimit}</td>
                        <td className='px-2.5 py-1 text-muted-foreground'>{row.shortestLimit}</td>
                        <td className='px-2.5 py-1 text-right tabular-nums'>
                          ${row.feeUsd.toFixed(2)}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          ) : null}
        </fieldset>

        {/* Fieldset 3: 外箱装箱与头程物流多渠道对比 */}
        <fieldset className='space-y-3 rounded-xl border p-3.5'>
          <legend className='px-1 text-xs font-semibold'>
            3. 外箱装箱与头程物流（单箱 {computed.unitsPerCarton} 件 · 每箱毛重{' '}
            {computed.cartonGrossWeightKg.toFixed(2)} kg · 单箱体积{' '}
            {computed.cartonVolumeCbm.toFixed(3)} m³）
          </legend>

          <div className='grid grid-cols-2 gap-2.5 sm:grid-cols-6'>
            <div className='space-y-1 sm:col-span-2'>
              <span className='block text-[11px] font-medium'>装箱层数（长 × 宽 × 高）</span>
              <div className='grid grid-cols-3 gap-1.5'>
                <input
                  aria-label='装箱长层数'
                  name='carton_layers_l'
                  type='text'
                  inputMode='numeric'
                  value={draft.cartonLayersL}
                  onChange={(e) =>
                    updateDraft((p) => ({
                      ...p,
                      cartonMixIndex: undefined,
                      unitsPerCartonOverride: undefined,
                      cartonLayersL: Math.max(0, Math.trunc(parseNum(e.target.value)))
                    }))
                  }
                  className='rounded-md border bg-background px-2 py-1.5 text-xs tabular-nums'
                />
                <input
                  aria-label='装箱宽层数'
                  name='carton_layers_w'
                  type='text'
                  inputMode='numeric'
                  value={draft.cartonLayersW}
                  onChange={(e) =>
                    updateDraft((p) => ({
                      ...p,
                      cartonMixIndex: undefined,
                      unitsPerCartonOverride: undefined,
                      cartonLayersW: Math.max(0, Math.trunc(parseNum(e.target.value)))
                    }))
                  }
                  className='rounded-md border bg-background px-2 py-1.5 text-xs tabular-nums'
                />
                <input
                  aria-label='装箱高层数'
                  name='carton_layers_h'
                  type='text'
                  inputMode='numeric'
                  value={draft.cartonLayersH}
                  onChange={(e) =>
                    updateDraft((p) => ({
                      ...p,
                      cartonMixIndex: undefined,
                      unitsPerCartonOverride: undefined,
                      cartonLayersH: Math.max(0, Math.trunc(parseNum(e.target.value)))
                    }))
                  }
                  className='rounded-md border bg-background px-2 py-1.5 text-xs tabular-nums'
                />
              </div>
              <span className='block text-[10px] text-muted-foreground'>
                {draft.cartonMixIndex !== undefined && '混排已启用，修改层数恢复规则排列。'}
                单箱件数：{computed.unitsPerCarton} 件
              </span>
            </div>

            <div className='space-y-1 sm:col-span-2'>
              <span className='block text-[11px] font-medium'>纸箱规格（长 × 宽 × 高 cm）</span>
              <div className='grid grid-cols-3 gap-1.5'>
                <input
                  aria-label='纸箱长cm'
                  name='carton_length_cm'
                  type='text'
                  inputMode='decimal'
                  value={draft.cartonLengthCm}
                  onChange={(e) =>
                    updateDraft((p) => ({
                      ...p,
                      cartonMixIndex: undefined,
                      unitsPerCartonOverride: undefined,
                      cartonLengthCm: parseNum(e.target.value)
                    }))
                  }
                  className='rounded-md border bg-background px-2 py-1.5 text-xs tabular-nums'
                />
                <input
                  aria-label='纸箱宽cm'
                  name='carton_width_cm'
                  type='text'
                  inputMode='decimal'
                  value={draft.cartonWidthCm}
                  onChange={(e) =>
                    updateDraft((p) => ({
                      ...p,
                      cartonMixIndex: undefined,
                      unitsPerCartonOverride: undefined,
                      cartonWidthCm: parseNum(e.target.value)
                    }))
                  }
                  className='rounded-md border bg-background px-2 py-1.5 text-xs tabular-nums'
                />
                <input
                  aria-label='纸箱高cm'
                  name='carton_height_cm'
                  type='text'
                  inputMode='decimal'
                  value={draft.cartonHeightCm}
                  onChange={(e) =>
                    updateDraft((p) => ({
                      ...p,
                      cartonMixIndex: undefined,
                      unitsPerCartonOverride: undefined,
                      cartonHeightCm: parseNum(e.target.value)
                    }))
                  }
                  className='rounded-md border bg-background px-2 py-1.5 text-xs tabular-nums'
                />
              </div>
              <span className='block text-[10px] text-muted-foreground tabular-nums'>
                单箱体积：{computed.cartonVolumeCbm.toFixed(3)} m³
              </span>
            </div>

            <div className='space-y-1'>
              <label
                id={`${uid}-tare-label`}
                htmlFor={`${uid}-tare`}
                className='block text-[11px] font-medium'
              >
                纸箱空重 (kg)
              </label>
              <input
                aria-labelledby={`${uid}-tare-label`}
                id={`${uid}-tare`}
                name='carton_tare_weight_kg'
                type='text'
                inputMode='decimal'
                value={draft.cartonTareWeightKg}
                onChange={(e) =>
                  updateDraft((p) => ({ ...p, cartonTareWeightKg: parseNum(e.target.value) }))
                }
                className='w-full rounded-md border bg-background px-2 py-1.5 text-xs tabular-nums'
              />
              <span className='block text-[10px] text-muted-foreground tabular-nums'>
                毛重 {computed.cartonGrossWeightKg.toFixed(2)} kg
              </span>
            </div>

            <div className='space-y-1'>
              <label
                id={`${uid}-cartons-label`}
                htmlFor={`${uid}-cartons`}
                className='block text-[11px] font-medium'
              >
                总箱数
              </label>
              <input
                aria-labelledby={`${uid}-cartons-label`}
                id={`${uid}-cartons`}
                name='carton_count'
                type='text'
                inputMode='numeric'
                value={draft.cartonCount}
                onChange={(e) =>
                  updateDraft((p) => ({
                    ...p,
                    cartonCount: Math.max(0, Math.trunc(parseNum(e.target.value)))
                  }))
                }
                className='w-full rounded-md border bg-background px-2 py-1.5 text-xs tabular-nums'
              />
              <span className='block text-[10px] text-muted-foreground tabular-nums'>
                出货 {computed.totalUnits.toLocaleString('zh-CN')} 件
              </span>
            </div>
          </div>

          <CartonPackingMiniCard
            unitLengthCm={draft.unitLengthCm}
            unitWidthCm={draft.unitWidthCm}
            unitHeightCm={draft.unitHeightCm}
            cartonLengthCm={draft.cartonLengthCm}
            cartonWidthCm={draft.cartonWidthCm}
            cartonHeightCm={draft.cartonHeightCm}
            cartonLayersL={draft.cartonLayersL}
            cartonLayersW={draft.cartonLayersW}
            cartonLayersH={draft.cartonLayersH}
            mixedIndex={draft.cartonMixIndex}
            onMixed={(index, count) =>
              updateDraft((p) => ({ ...p, cartonMixIndex: index, unitsPerCartonOverride: count }))
            }
            onApplyLayers={(l, w, h) =>
              updateDraft((p) => ({
                ...p,
                cartonMixIndex: undefined,
                unitsPerCartonOverride: undefined,
                cartonLayersL: l,
                cartonLayersW: w,
                cartonLayersH: h
              }))
            }
            onApplyCartonDims={(l, w, h) =>
              updateDraft((p) => ({
                ...p,
                cartonMixIndex: undefined,
                unitsPerCartonOverride: undefined,
                cartonLengthCm: l,
                cartonWidthCm: w,
                cartonHeightCm: h
              }))
            }
          />

          {/* Shipping Channels Table */}
          <div className='space-y-2'>
            <div className='flex items-center justify-between'>
              <span className='text-[11px] font-medium text-muted-foreground'>
                选择参与利润核算的头程运输方式（基数 167 对应 ÷6000 海运，200 对应 ÷5000 空派）
              </span>
              <Button
                type='button'
                variant='outline'
                size='xs'
                onClick={handleAddChannel}
                className='text-[11px]'
              >
                <Icons.ecomPlus className='size-3' />
                添加运输方式
              </Button>
            </div>

            <div
              // oxlint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- Named overflow region keeps keyboard scrolling reachable.
              tabIndex={0}
              role='region'
              aria-labelledby={shippingCaptionId}
              className='overflow-x-auto rounded-lg border'
            >
              <table className='w-full border-separate border-spacing-0 text-xs'>
                <caption id={shippingCaptionId} className='sr-only'>
                  头程运输方式对比与运费明细表
                </caption>
                <thead className='sticky top-0 z-10 bg-muted'>
                  <tr className='text-left text-[11px] text-muted-foreground'>
                    <th scope='col' className='border-b px-2 py-1.5'>
                      选用
                    </th>
                    <th scope='col' className='border-b px-2 py-1.5'>
                      运输方式
                    </th>
                    <th scope='col' className='border-b px-2 py-1.5'>
                      时效
                    </th>
                    <th scope='col' className='border-b px-2 py-1.5 text-right'>
                      基数
                    </th>
                    <th scope='col' className='border-b px-2 py-1.5 text-right'>
                      单价(RMB/kg)
                    </th>
                    <th scope='col' className='border-b px-2 py-1.5 text-right'>
                      单箱体积重
                    </th>
                    <th scope='col' className='border-b px-2 py-1.5 text-right'>
                      单箱计费重
                    </th>
                    <th scope='col' className='border-b px-2 py-1.5 text-right'>
                      计费总重
                    </th>
                    <th scope='col' className='border-b px-2 py-1.5 text-right'>
                      运费总额
                    </th>
                    <th scope='col' className='border-b px-2 py-1.5 text-right'>
                      单件运费
                    </th>
                    <th scope='col' className='border-b px-2 py-1.5' aria-label='操作' />
                  </tr>
                </thead>
                <tbody className='divide-y'>
                  {draft.shippingChannels.map((ch, idx) => {
                    const comp = computed.shippingChannels[idx];
                    return (
                      <tr key={idx} className={cn(ch.selected && 'bg-emerald-500/5')}>
                        <td className='px-2 py-1.5'>
                          <input
                            type='radio'
                            name={`${uid}-channel`}
                            checked={ch.selected}
                            aria-label={`选用 ${ch.name}`}
                            onChange={() => handleChannelChange(idx, { selected: true })}
                          />
                        </td>
                        <td className='px-2 py-1.5'>
                          <input
                            aria-label={`渠道名称 ${idx + 1}`}
                            type='text'
                            value={ch.name}
                            onChange={(e) => handleChannelChange(idx, { name: e.target.value })}
                            className='w-24 rounded border bg-background px-1.5 py-1 text-xs'
                          />
                        </td>
                        <td className='px-2 py-1.5'>
                          <input
                            aria-label={`渠道时效 ${idx + 1}`}
                            type='text'
                            value={ch.transitDays}
                            onChange={(e) =>
                              handleChannelChange(idx, { transitDays: e.target.value })
                            }
                            className='w-20 rounded border bg-background px-1.5 py-1 text-xs'
                          />
                        </td>
                        <td className='px-2 py-1.5 text-right'>
                          <input
                            aria-label={`体积重基数 ${idx + 1}`}
                            type='text'
                            inputMode='decimal'
                            value={ch.volumetricFactor}
                            onChange={(e) =>
                              handleChannelChange(idx, {
                                volumetricFactor: parseNum(e.target.value)
                              })
                            }
                            className='w-14 rounded border bg-background px-1.5 py-1 text-right text-xs tabular-nums'
                          />
                        </td>
                        <td className='px-2 py-1.5 text-right'>
                          <input
                            aria-label={`运费单价 ${idx + 1}`}
                            type='text'
                            inputMode='decimal'
                            value={ch.rateCnyPerKg}
                            onChange={(e) =>
                              handleChannelChange(idx, { rateCnyPerKg: parseNum(e.target.value) })
                            }
                            className='w-16 rounded border bg-background px-1.5 py-1 text-right text-xs tabular-nums'
                          />
                        </td>
                        <td className='px-2 py-1.5 text-right tabular-nums text-muted-foreground'>
                          {comp ? `${comp.cartonVolumetricWeightKg.toFixed(2)}kg` : '-'}
                        </td>
                        <td className='px-2 py-1.5 text-right tabular-nums'>
                          {comp ? `${comp.cartonBillableWeightKg.toFixed(2)}kg` : '-'}
                        </td>
                        <td className='px-2 py-1.5 text-right tabular-nums'>
                          {comp ? `${comp.totalBillableWeightKg.toFixed(2)}kg` : '-'}
                        </td>
                        <td className='px-2 py-1.5 text-right tabular-nums'>
                          {comp ? `¥${comp.totalFreightCny.toFixed(2)}` : '-'}
                        </td>
                        <td className='px-2 py-1.5 text-right font-semibold tabular-nums text-primary'>
                          {comp ? `¥${comp.unitFreightCny.toFixed(2)}` : '-'}
                        </td>
                        <td className='px-2 py-1.5 text-right'>
                          <Button
                            type='button'
                            variant='ghost'
                            size='icon-xs'
                            onClick={() => handleRemoveChannel(idx)}
                            aria-label={`删除渠道 ${ch.name}`}
                            className='text-muted-foreground hover:bg-destructive/10 hover:text-destructive'
                          >
                            <Icons.ecomTrash2 className='size-3.5' />
                          </Button>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          </div>
        </fieldset>

        {/* Fieldset 4: 售价、附加费用与营销/退货参数 */}
        <fieldset className='space-y-3 rounded-xl border p-3.5'>
          <legend className='px-1 text-xs font-semibold'>4. 售价、附加费用与广告/退货参数</legend>
          <div className='grid grid-cols-2 gap-3 sm:grid-cols-3'>
            <div className='space-y-1'>
              <label
                id={`${uid}-sell-label`}
                htmlFor={`${uid}-sell`}
                className='block text-[11px] font-semibold'
              >
                目标售价 ($)
              </label>
              <input
                aria-labelledby={`${uid}-sell-label`}
                id={`${uid}-sell`}
                name='sell_price_usd'
                type='text'
                inputMode='decimal'
                value={draft.sellPriceUsd}
                onChange={(e) =>
                  updateDraft((p) => ({ ...p, sellPriceUsd: parseNum(e.target.value) }))
                }
                className='w-full rounded-md border bg-background px-2.5 py-1.5 text-xs font-semibold tabular-nums'
              />
            </div>
            <div className='space-y-1'>
              <label
                id={`${uid}-coupon-label`}
                htmlFor={`${uid}-coupon`}
                className='block text-[11px] font-medium'
              >
                Coupon 折扣 ($)
              </label>
              <input
                aria-labelledby={`${uid}-coupon-label`}
                id={`${uid}-coupon`}
                name='coupon_usd'
                type='text'
                inputMode='decimal'
                value={draft.couponUsd}
                onChange={(e) =>
                  updateDraft((p) => ({ ...p, couponUsd: parseNum(e.target.value) }))
                }
                className='w-full rounded-md border bg-background px-2.5 py-1.5 text-xs tabular-nums'
              />
            </div>
            <div className='space-y-1'>
              <label
                id={`${uid}-fx-label`}
                htmlFor={`${uid}-fx`}
                className='block text-[11px] font-medium'
              >
                汇率 (CNY/USD)
              </label>
              <input
                aria-labelledby={`${uid}-fx-label`}
                id={`${uid}-fx`}
                name='exchange_rate'
                type='text'
                inputMode='decimal'
                value={draft.exchangeRate}
                onChange={(e) =>
                  updateDraft((p) => ({ ...p, exchangeRate: parseNum(e.target.value) }))
                }
                className='w-full rounded-md border bg-background px-2.5 py-1.5 text-xs tabular-nums'
              />
            </div>

            <div className='space-y-1'>
              <label
                id={`${uid}-pkg-label`}
                htmlFor={`${uid}-pkg`}
                className='block text-[11px] font-medium'
              >
                彩盒/包材费 (RMB/件)
              </label>
              <input
                aria-labelledby={`${uid}-pkg-label`}
                id={`${uid}-pkg`}
                name='packaging_cost_cny'
                type='text'
                inputMode='decimal'
                value={draft.packagingCostCny}
                onChange={(e) =>
                  updateDraft((p) => ({ ...p, packagingCostCny: parseNum(e.target.value) }))
                }
                className='w-full rounded-md border bg-background px-2.5 py-1.5 text-xs tabular-nums'
              />
            </div>
            <div className='space-y-1'>
              <label
                id={`${uid}-other-cny-label`}
                htmlFor={`${uid}-other-cny`}
                className='block text-[11px] font-medium'
              >
                国内运费/关税 (RMB/件)
              </label>
              <input
                aria-labelledby={`${uid}-other-cny-label`}
                id={`${uid}-other-cny`}
                name='other_landed_cny'
                type='text'
                inputMode='decimal'
                value={draft.otherLandedCny}
                onChange={(e) =>
                  updateDraft((p) => ({ ...p, otherLandedCny: parseNum(e.target.value) }))
                }
                className='w-full rounded-md border bg-background px-2.5 py-1.5 text-xs tabular-nums'
              />
            </div>
            <div className='space-y-1'>
              <label
                id={`${uid}-other-usd-label`}
                htmlFor={`${uid}-other-usd`}
                className='block text-[11px] font-medium'
              >
                其他美元费用 ($/件)
              </label>
              <input
                aria-labelledby={`${uid}-other-usd-label`}
                id={`${uid}-other-usd`}
                name='other_usd'
                type='text'
                inputMode='decimal'
                value={draft.otherUsd}
                onChange={(e) => updateDraft((p) => ({ ...p, otherUsd: parseNum(e.target.value) }))}
                className='w-full rounded-md border bg-background px-2.5 py-1.5 text-xs tabular-nums'
              />
            </div>

            <div className='space-y-1'>
              <label
                id={`${uid}-ref-label`}
                htmlFor={`${uid}-ref`}
                className='block text-[11px] font-medium'
              >
                亚马逊佣金 (%)
              </label>
              <input
                aria-labelledby={`${uid}-ref-label`}
                id={`${uid}-ref`}
                name='referral_fee_pct'
                type='text'
                inputMode='decimal'
                value={draft.referralFeePct}
                onChange={(e) =>
                  updateDraft((p) => ({ ...p, referralFeePct: parseNum(e.target.value) }))
                }
                className='w-full rounded-md border bg-background px-2.5 py-1.5 text-xs tabular-nums'
              />
            </div>
            <div className='space-y-1'>
              <label
                id={`${uid}-acos-label`}
                htmlFor={`${uid}-acos`}
                className='block text-[11px] font-medium'
              >
                预估广告 TACOS (%)
              </label>
              <input
                aria-labelledby={`${uid}-acos-label`}
                id={`${uid}-acos`}
                name='ad_acos_pct'
                type='text'
                inputMode='decimal'
                value={draft.adAcosPct}
                onChange={(e) =>
                  updateDraft((p) => ({ ...p, adAcosPct: parseNum(e.target.value) }))
                }
                className='w-full rounded-md border bg-background px-2.5 py-1.5 text-xs tabular-nums'
              />
            </div>
            <div className='space-y-1'>
              <label
                id={`${uid}-ret-label`}
                htmlFor={`${uid}-ret`}
                className='block text-[11px] font-medium'
              >
                预估退货率 (%)
              </label>
              <input
                aria-labelledby={`${uid}-ret-label`}
                id={`${uid}-ret`}
                name='return_rate_pct'
                type='text'
                inputMode='decimal'
                value={draft.returnRatePct}
                onChange={(e) =>
                  updateDraft((p) => ({ ...p, returnRatePct: parseNum(e.target.value) }))
                }
                className='w-full rounded-md border bg-background px-2.5 py-1.5 text-xs tabular-nums'
              />
            </div>
          </div>

          <div className='pt-0.5'>
            <label
              id={`${uid}-choice-3-label`}
              htmlFor={`${uid}-choice-3`}
              className='inline-flex cursor-pointer items-center gap-1.5 text-xs'
            >
              <input
                aria-labelledby={`${uid}-choice-3-label`}
                id={`${uid}-choice-3`}
                type='checkbox'
                checked={draft.isActive}
                onChange={(e) => updateDraft((p) => ({ ...p, isActive: e.target.checked }))}
              />
              <span>设为主推方案</span>
            </label>
          </div>
        </fieldset>

        {/* Action Bar & Status Feedback */}
        <div className='flex flex-wrap items-center justify-between gap-2 pt-1'>
          <div role='status' aria-live='polite' className='text-xs'>
            {statusMessage ? (
              <span
                className={cn(
                  statusMessage.type === 'ok'
                    ? 'text-emerald-600 dark:text-emerald-400'
                    : 'text-destructive'
                )}
              >
                {statusMessage.text}
              </span>
            ) : (
              <span className='text-muted-foreground'>
                {dirty ? '当前方案有未保存修改（上方指标已实时试算）' : '已与服务端同步'}
              </span>
            )}
          </div>

          <div className='flex items-center gap-2'>
            {activeSavedPlan ? (
              <Button
                type='button'
                variant='destructive'
                size='sm'
                disabled={isDeleting}
                onClick={() => void handleDeleteCurrent()}
                className='text-xs'
              >
                <Icons.ecomTrash2 className='size-3.5' />
                删除方案
              </Button>
            ) : null}
            <Button
              type='submit'
              variant='default'
              size='sm'
              disabled={isSaving}
              className='px-4 text-xs'
            >
              {isSaving ? (
                <Icons.spinner className='size-3.5 animate-spin' />
              ) : (
                <Icons.check className='size-3.5' />
              )}
              {selectedId === 'new' ? '保存为新方案' : '保存方案修改'}
            </Button>
          </div>
        </div>
      </form>
    </section>
  );
}
