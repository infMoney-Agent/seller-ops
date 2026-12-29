'use client';

/* oxlint-disable jsx-a11y/no-noninteractive-tabindex -- Named scroll regions require keyboard scrolling. */

import { useEffect, useId, useMemo, useRef, useState, type ChangeEvent } from 'react';
import { Icons } from '@/components/icons';
import {
  AsinTools,
  ProductImagePreview,
  SellerRegionBadge
} from '@/components/product/ProductIdentity';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import type {
  CompetitorItem,
  CompetitorRole,
  CompetitorValueMetrics,
  CompetitorValueMetricsPatch,
  CostPlan,
  CostPlanInput,
  MonthlyPoint,
  ResearchProduct,
  ResearchStats
} from '../types';
import {
  buildCostPlanInputFromTrial,
  buildNiceTicks,
  buildValueAnalysisCsv,
  buildValuePlans,
  computeMarketValueStats,
  computeValueRows,
  evaluateValuePlan,
  extractAttributesFromTitle,
  fmtShortSales,
  normalizeMetricInput,
  parseValueMetricsCsv,
  usdToMinor,
  type ComputedValueRow,
  type MarketValueStats,
  type TrialPlanDraft,
  type ValuePlanItem
} from '../value-analysis';

export interface ResearchValueAnalysisPanelProps {
  marketplace: string;
  researchId: string;
  targetProduct: ResearchProduct;
  targetStats?: ResearchStats;
  targetPoints?: MonthlyPoint[];
  targetValueMetrics?: CompetitorValueMetrics;
  targetSelected: boolean;
  activeAsin?: string;
  competitors: CompetitorItem[];
  costPlans: CostPlan[];
  isSavingMetrics: boolean;
  isSavingCostPlan: boolean;
  isUpdatingCompetitor: boolean;
  onBatchUpdateValueMetrics: (items: CompetitorValueMetricsPatch[]) => Promise<{
    updatedCount: number;
    skippedAsins: string[];
  }>;
  onToggleCompetitorSelected: (
    asin: string,
    role: CompetitorRole,
    selected: boolean
  ) => Promise<void>;
  onSaveCostPlan: (params: { planId?: string; input: CostPlanInput }) => Promise<void>;
  onOpenProfitTab: () => void;
}

type ViewMode = 'core' | 'all' | 'traffic';
type ChartMode = 'scatter' | 'bar';
type SortKey =
  | 'value_desc'
  | 'value_asc'
  | 'price_asc'
  | 'price_desc'
  | 'unit_asc'
  | 'unit_desc'
  | 'asinSales_desc'
  | 'asinSales_asc'
  | 'totalSales_desc'
  | 'totalSales_asc';

type SortColumn = 'value' | 'price' | 'unit' | 'asinSales' | 'totalSales';

interface HoverTooltipState {
  kind: 'comp' | 'plan';
  id: string;
  x: number;
  y: number;
}

const fmtUsd = (n: number | null | undefined, digits = 2) =>
  n != null && Number.isFinite(n) ? `$${n.toFixed(digits)}` : '—';

const fmtInt = (n: number | null | undefined) =>
  n != null && Number.isFinite(n) ? Math.round(n).toLocaleString('zh-CN') : '—';

type CellSourceKind = 'manual' | 'auto_extract' | 'csv_import' | 'price_override' | 'price_auto';

const CELL_SOURCE_META: Record<
  CellSourceKind,
  { label: string; title: string; badgeClass: string }
> = {
  manual: {
    label: '人工',
    title: '人工填写或修改',
    badgeClass: 'bg-blue-500/12 text-blue-700 dark:text-blue-300'
  },
  auto_extract: {
    label: '自动',
    title: '标题规则自动识别，手动修改后将转为人工',
    badgeClass: 'bg-amber-500/15 text-amber-700 dark:text-amber-300'
  },
  csv_import: {
    label: '导入',
    title: 'CSV 批量导入回填',
    badgeClass: 'bg-cyan-500/12 text-cyan-700 dark:text-cyan-300'
  },
  price_override: {
    label: '人工',
    title: '人工覆盖售价（清空可恢复商品抓取价）',
    badgeClass: 'bg-blue-500/12 text-blue-700 dark:text-blue-300'
  },
  price_auto: {
    label: '采集',
    title: '商品数据自动采集售价',
    badgeClass: 'bg-muted text-muted-foreground'
  }
};

function normalizeCellSourceKind(source?: string): CellSourceKind | null {
  if (source === 'manual' || source === 'auto_extract' || source === 'csv_import') {
    return source;
  }
  return null;
}

function renderCellSourceTag(kind: CellSourceKind | null, align: 'left' | 'right' = 'left') {
  if (!kind) return null;
  const meta = CELL_SOURCE_META[kind];
  return (
    <div className={cn('mt-0.5 flex', align === 'right' ? 'justify-end' : 'justify-start')}>
      <span
        title={meta.title}
        className={cn(
          'inline-flex items-center rounded px-1 py-px text-[10px] leading-tight font-medium select-none',
          meta.badgeClass
        )}
      >
        {meta.label}
      </span>
    </div>
  );
}

function trialStorageKey(marketplace: string, researchId: string) {
  return `seller-ops:research-value-trials:${marketplace}:${researchId}`;
}

function loadTrialPlans(marketplace: string, researchId: string): TrialPlanDraft[] {
  if (typeof window === 'undefined') return [];
  try {
    const raw = window.localStorage.getItem(trialStorageKey(marketplace, researchId));
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.filter(
      (x): x is TrialPlanDraft =>
        typeof x?.id === 'string' &&
        typeof x?.name === 'string' &&
        typeof x?.qty === 'number' &&
        x.qty > 0 &&
        typeof x?.price === 'number' &&
        x.price > 0
    );
  } catch {
    return [];
  }
}

function saveTrialPlans(marketplace: string, researchId: string, plans: TrialPlanDraft[]) {
  if (typeof window === 'undefined') return;
  try {
    window.localStorage.setItem(trialStorageKey(marketplace, researchId), JSON.stringify(plans));
  } catch {
    // ignore quota errors
  }
}

interface MultiSelectFilterDropdownProps {
  label: string;
  allLabel: string;
  options: Array<[string, number]>;
  selected: string[];
  totalCount: number;
  onToggle: (value: string) => void;
  onClear: () => void;
}

function MultiSelectFilterDropdown({
  label,
  allLabel,
  options,
  selected,
  totalCount,
  onToggle,
  onClear
}: MultiSelectFilterDropdownProps) {
  const [open, setOpen] = useState(false);
  const detailsRef = useRef<HTMLDetailsElement>(null);
  const baseId = useId();
  const selectedSet = useMemo(() => new Set(selected), [selected]);

  useEffect(() => {
    if (!open) return;
    const handlePointerDown = (e: PointerEvent) => {
      if (detailsRef.current && !detailsRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    const handleKeyDown = (e: globalThis.KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        setOpen(false);
        detailsRef.current?.querySelector('summary')?.focus();
      }
    };
    document.addEventListener('pointerdown', handlePointerDown);
    document.addEventListener('keydown', handleKeyDown, true);
    return () => {
      document.removeEventListener('pointerdown', handlePointerDown);
      document.removeEventListener('keydown', handleKeyDown, true);
    };
  }, [open]);

  const countMap = useMemo(() => new Map(options), [options]);
  const triggerText =
    selected.length === 0
      ? `${allLabel} (${totalCount})`
      : selected.length === 1
        ? `${selected[0]} (${countMap.get(selected[0]) ?? 0})`
        : `${label}已选 ${selected.length} 项`;

  return (
    <details
      ref={detailsRef}
      open={open}
      onToggle={(e) => {
        const nextOpen = (e.currentTarget as HTMLDetailsElement).open;
        if (nextOpen !== open) setOpen(nextOpen);
      }}
      className='relative'
    >
      <summary
        aria-label={`按${label}多选筛选`}
        title={selected.length > 0 ? selected.join('、') : allLabel}
        className={cn(
          'inline-flex cursor-pointer list-none items-center gap-1.5 rounded-md border px-2 py-1 text-xs transition-colors select-none [&::-webkit-details-marker]:hidden',
          selected.length > 0
            ? 'border-primary/60 bg-primary/[0.06] font-medium text-foreground'
            : 'bg-background text-foreground hover:bg-muted/40'
        )}
      >
        <span className='max-w-44 truncate'>{triggerText}</span>
        <Icons.chevronDown
          className={cn(
            'size-3.5 shrink-0 text-muted-foreground transition-transform',
            open && 'rotate-180'
          )}
        />
      </summary>

      {open ? (
        <div className='absolute left-0 top-full z-30 mt-1 w-60 rounded-lg border bg-popover p-2 text-xs text-popover-foreground shadow-md'>
          <div className='mb-1.5 flex items-center justify-between border-b border-border/60 pb-1.5 text-[11px] text-muted-foreground'>
            <span>
              {selected.length > 0
                ? `已选 ${selected.length} 项${label}`
                : `选择${label}（可多选）`}
            </span>
            {selected.length > 0 ? (
              <Button
                type='button'
                variant='ghost'
                size='xs'
                className='h-5 px-1.5 text-[11px]'
                onClick={() => onClear()}
              >
                清空
              </Button>
            ) : null}
          </div>

          {options.length === 0 ? (
            <div className='px-1.5 py-2 text-[11px] text-muted-foreground'>暂无可筛选{label}</div>
          ) : (
            <div className='max-h-56 space-y-0.5 overflow-y-auto pr-0.5'>
              {options.map(([opt, cnt], idx) => {
                const checked = selectedSet.has(opt);
                const optId = `${baseId}-opt-${idx}`;
                return (
                  <label
                    key={opt}
                    htmlFor={optId}
                    className={cn(
                      'flex cursor-pointer items-center justify-between gap-2 rounded-md px-1.5 py-1 transition-colors',
                      checked ? 'bg-primary/10 text-foreground' : 'hover:bg-muted/60'
                    )}
                  >
                    <span className='flex min-w-0 items-center gap-1.5'>
                      <input
                        id={optId}
                        type='checkbox'
                        aria-labelledby={`${optId}-label`}
                        checked={checked}
                        onChange={() => onToggle(opt)}
                        className='size-3.5 shrink-0 accent-primary'
                      />
                      <span id={`${optId}-label`} className='truncate' title={opt}>
                        {opt}
                      </span>
                    </span>
                    <span className='shrink-0 text-[11px] text-muted-foreground tabular-nums'>
                      ({cnt})
                    </span>
                  </label>
                );
              })}
            </div>
          )}
        </div>
      ) : null}
    </details>
  );
}

export function ResearchValueAnalysisPanel({
  marketplace,
  researchId,
  targetProduct,
  targetStats,
  targetPoints,
  targetValueMetrics,
  targetSelected,
  activeAsin,
  competitors,
  costPlans,
  isSavingMetrics,
  isSavingCostPlan,
  isUpdatingCompetitor,
  onBatchUpdateValueMetrics,
  onToggleCompetitorSelected,
  onSaveCostPlan,
  onOpenProfitTab
}: ResearchValueAnalysisPanelProps) {
  const [trialPlans, setTrialPlans] = useState<TrialPlanDraft[]>(() =>
    loadTrialPlans(marketplace, researchId)
  );
  const [costPlanDrafts, setCostPlanDrafts] = useState<
    Record<string, { name: string; qty: number; price: number }>
  >({});
  const [activePlanId, setActivePlanId] = useState<string>('');
  const [selectedSpecs, setSelectedSpecs] = useState<string[]>([]);
  const [selectedMaterials, setSelectedMaterials] = useState<string[]>([]);
  const [selectedCombos, setSelectedCombos] = useState<string[]>([]);
  const [missingOnly, setMissingOnly] = useState<boolean>(false);
  const [searchText, setSearchText] = useState<string>('');
  const [sortBy, setSortBy] = useState<SortKey>('value_desc');
  const [sortStatus, setSortStatus] = useState('');
  const [viewMode, setViewMode] = useState<ViewMode>('core');
  const [chartMode, setChartMode] = useState<ChartMode>('scatter');
  const [showChart, setShowChart] = useState<boolean>(true);
  const [selectedAsin, setSelectedAsin] = useState<string | null>(null);
  const [notice, setNotice] = useState<string>('');
  const [errorMsg, setErrorMsg] = useState<string>('');
  const [tableNotice, setTableNotice] = useState<string>('');
  const [tableError, setTableError] = useState<string>('');
  const [isAutoExtracting, setIsAutoExtracting] = useState<boolean>(false);
  const [cellDrafts, setCellDrafts] = useState<Record<string, string>>({});
  const [savingCells, setSavingCells] = useState<Record<string, boolean>>({});
  const [cellErrors, setCellErrors] = useState<Record<string, string>>({});
  const [tooltip, setTooltip] = useState<HoverTooltipState | null>(null);
  const [hoveredNodeKey, setHoveredNodeKey] = useState<string | null>(null);
  const [promotingPlanId, setPromotingPlanId] = useState<string | null>(null);

  const tableErrorId = useId();
  const autoExtractLockRef = useRef<boolean>(false);
  const cancellingCellRef = useRef<string | null>(null);
  const csvInputRef = useRef<HTMLInputElement>(null);
  const chartWrapRef = useRef<HTMLDivElement>(null);
  const rowRefs = useRef<Record<string, HTMLTableRowElement | null>>({});

  // Reset local state when switching research record
  useEffect(() => {
    setTrialPlans(loadTrialPlans(marketplace, researchId));
    setCostPlanDrafts({});
    setActivePlanId('');
    setSelectedSpecs([]);
    setSelectedMaterials([]);
    setSelectedCombos([]);
    setMissingOnly(false);
    setSearchText('');
    setSelectedAsin(null);
    setNotice('');
    setErrorMsg('');
    setTableNotice('');
    setTableError('');
    setIsAutoExtracting(false);
    autoExtractLockRef.current = false;
    setCellDrafts({});
    setSavingCells({});
    setCellErrors({});
  }, [marketplace, researchId]);

  useEffect(() => {
    saveTrialPlans(marketplace, researchId, trialPlans);
  }, [marketplace, researchId, trialPlans]);

  // Build merged plans list (CostPlans + TrialPlans), applying unsaved local overrides for CostPlans
  const plans = useMemo<ValuePlanItem[]>(() => {
    const base = buildValuePlans(costPlans, trialPlans);
    return base.map((p) => {
      if (p.source === 'cost_plan' && costPlanDrafts[p.id]) {
        const d = costPlanDrafts[p.id];
        return { ...p, name: d.name, qty: d.qty, price: d.price };
      }
      return p;
    });
  }, [costPlans, trialPlans, costPlanDrafts]);

  // If no CostPlan and no TrialPlan yet, derive a sensible default activePlan or let user add one
  const activePlan = useMemo<ValuePlanItem | null>(() => {
    if (plans.length === 0) return null;
    const found = plans.find((p) => p.id === activePlanId);
    if (found) return found;
    const activeCp = costPlans.find((c) => c.input.isActive);
    if (activeCp) {
      const matched = plans.find((p) => p.costPlanId === activeCp.id);
      if (matched) return matched;
    }
    return plans[0];
  }, [plans, activePlanId, costPlans]);

  const allComputedRows = useMemo(
    () =>
      computeValueRows(competitors, activePlan, {
        product: targetProduct,
        stats: targetStats,
        points: targetPoints,
        valueMetrics: targetValueMetrics,
        selected: targetSelected
      }),
    [
      competitors,
      activePlan,
      targetProduct,
      targetStats,
      targetPoints,
      targetValueMetrics,
      targetSelected
    ]
  );

  // Attribute counts & quick cohort combos
  const { specCounts, materialCounts, comboCounts, missingQtyCount } = useMemo(() => {
    const sMap = new Map<string, number>();
    const mMap = new Map<string, number>();
    const cMap = new Map<string, number>();
    let missing = 0;
    for (const r of allComputedRows) {
      if (!r.hasQty) missing++;
      if (r.spec) sMap.set(r.spec, (sMap.get(r.spec) || 0) + 1);
      if (r.material) mMap.set(r.material, (mMap.get(r.material) || 0) + 1);
      if (r.spec && r.material) {
        const key = `${r.spec}|||${r.material}`;
        cMap.set(key, (cMap.get(key) || 0) + 1);
      }
    }
    return {
      specCounts: Array.from(sMap.entries()).toSorted((a, b) => b[1] - a[1]),
      materialCounts: Array.from(mMap.entries()).toSorted((a, b) => b[1] - a[1]),
      comboCounts: Array.from(cMap.entries()).toSorted((a, b) => b[1] - a[1]),
      missingQtyCount: missing
    };
  }, [allComputedRows]);

  // Drop stale selections automatically if inline edits remove an option value
  const effectiveSelectedSpecs = useMemo(() => {
    if (selectedSpecs.length === 0) return [];
    const valid = new Set(specCounts.map(([s]) => s));
    return selectedSpecs.filter((s) => valid.has(s));
  }, [selectedSpecs, specCounts]);

  const effectiveSelectedMaterials = useMemo(() => {
    if (selectedMaterials.length === 0) return [];
    const valid = new Set(materialCounts.map(([m]) => m));
    return selectedMaterials.filter((m) => valid.has(m));
  }, [selectedMaterials, materialCounts]);

  const effectiveSelectedCombos = useMemo(() => {
    if (selectedCombos.length === 0) return [];
    const valid = new Set(comboCounts.map(([c]) => c));
    return selectedCombos.filter((c) => valid.has(c));
  }, [selectedCombos, comboCounts]);

  // Cohort-filtered rows (drives plans win rate, baseline strip, chart, and table)
  const cohortRows = useMemo(() => {
    const specSet = effectiveSelectedSpecs.length > 0 ? new Set(effectiveSelectedSpecs) : null;
    const matSet =
      effectiveSelectedMaterials.length > 0 ? new Set(effectiveSelectedMaterials) : null;
    const comboSet = effectiveSelectedCombos.length > 0 ? new Set(effectiveSelectedCombos) : null;
    return allComputedRows.filter((r) => {
      if (missingOnly && r.hasQty) return false;
      if (comboSet) {
        return comboSet.has(`${r.spec}|||${r.material}`);
      }
      if (specSet && !specSet.has(r.spec)) return false;
      if (matSet && !matSet.has(r.material)) return false;
      return true;
    });
  }, [
    allComputedRows,
    missingOnly,
    effectiveSelectedSpecs,
    effectiveSelectedMaterials,
    effectiveSelectedCombos
  ]);

  const hasCohortFilter =
    effectiveSelectedSpecs.length > 0 ||
    effectiveSelectedMaterials.length > 0 ||
    effectiveSelectedCombos.length > 0 ||
    missingOnly;

  const clearCohortFilters = () => {
    setSelectedSpecs([]);
    setSelectedMaterials([]);
    setSelectedCombos([]);
    setMissingOnly(false);
  };

  const toggleSpecFilter = (spec: string) => {
    setMissingOnly(false);
    setSelectedCombos([]);
    setSelectedSpecs((prev) =>
      prev.includes(spec) ? prev.filter((item) => item !== spec) : [...prev, spec]
    );
  };

  const toggleMaterialFilter = (material: string) => {
    setMissingOnly(false);
    setSelectedCombos([]);
    setSelectedMaterials((prev) =>
      prev.includes(material) ? prev.filter((item) => item !== material) : [...prev, material]
    );
  };

  const toggleComboFilter = (comboKey: string) => {
    setMissingOnly(false);
    setSelectedSpecs([]);
    setSelectedMaterials([]);
    setSelectedCombos((prev) =>
      prev.includes(comboKey) ? prev.filter((item) => item !== comboKey) : [...prev, comboKey]
    );
  };

  const market = useMemo<MarketValueStats | null>(
    () => computeMarketValueStats(cohortRows),
    [cohortRows]
  );

  const tableRows = useMemo(() => {
    const q = searchText.trim().toLowerCase();
    const filtered = q
      ? cohortRows.filter(
          (r) =>
            r.asin.toLowerCase().includes(q) ||
            r.title.toLowerCase().includes(q) ||
            r.spec.toLowerCase().includes(q) ||
            r.material.toLowerCase().includes(q) ||
            (r.comp.product.sellerRegion || '').toLowerCase().includes(q)
        )
      : [...cohortRows];

    const sortFns: Record<SortKey, (a: ComputedValueRow, b: ComputedValueRow) => number> = {
      value_desc: (a, b) => (b.valueScore ?? -Infinity) - (a.valueScore ?? -Infinity),
      value_asc: (a, b) => (a.valueScore ?? Infinity) - (b.valueScore ?? Infinity),
      price_asc: (a, b) => (a.price ?? Infinity) - (b.price ?? Infinity),
      price_desc: (a, b) => (b.price ?? -Infinity) - (a.price ?? -Infinity),
      unit_asc: (a, b) => (a.unitPrice ?? Infinity) - (b.unitPrice ?? Infinity),
      unit_desc: (a, b) => (b.unitPrice ?? -Infinity) - (a.unitPrice ?? -Infinity),
      asinSales_desc: (a, b) => (b.asinSales ?? -Infinity) - (a.asinSales ?? -Infinity),
      asinSales_asc: (a, b) => (a.asinSales ?? Infinity) - (b.asinSales ?? Infinity),
      totalSales_desc: (a, b) => (b.totalSales ?? -Infinity) - (a.totalSales ?? -Infinity),
      totalSales_asc: (a, b) => (a.totalSales ?? Infinity) - (b.totalSales ?? Infinity)
    };
    filtered.sort(sortFns[sortBy]);
    return filtered;
  }, [cohortRows, searchText, sortBy]);

  const getColumnAriaSort = (col: SortColumn): 'ascending' | 'descending' | undefined => {
    if (sortBy === `${col}_asc`) return 'ascending';
    if (sortBy === `${col}_desc`) return 'descending';
    return undefined;
  };

  const getColumnSortIndicator = (col: SortColumn): string => {
    if (sortBy === `${col}_asc`) return '↑';
    if (sortBy === `${col}_desc`) return '↓';
    return '↕';
  };

  const handleToggleColumnSort = (col: SortColumn, label: string, defaultDir: 'asc' | 'desc') => {
    const ascKey = `${col}_asc` as SortKey;
    const descKey = `${col}_desc` as SortKey;
    const nextKey: SortKey =
      sortBy === ascKey
        ? descKey
        : sortBy === descKey
          ? ascKey
          : defaultDir === 'asc'
            ? ascKey
            : descKey;
    setSortBy(nextKey);
    const dirLabel = nextKey.endsWith('_asc') ? '升序' : '降序';
    setSortStatus(`已按${label}${dirLabel}排序，共 ${tableRows.length} 行`);
  };

  const handleAddTrialPlan = () => {
    const defaultPrice =
      market?.weightedPrice && market.weightedPrice > 0
        ? Number((market.weightedPrice * 0.95).toFixed(2))
        : targetProduct.priceMinor
          ? Number((Number(targetProduct.priceMinor) / 100).toFixed(2))
          : 11.99;
    const idx = plans.length + 1;
    const newId = `trial:${Date.now()}`;
    const nextPlan: TrialPlanDraft = {
      id: newId,
      name: `试算方案 ${String.fromCharCode(64 + ((idx - 1) % 26) + 1)}`,
      qty: idx === 1 ? 6 : idx === 2 ? 10 : 12,
      price: defaultPrice
    };
    setTrialPlans((prev) => [...prev, nextPlan]);
    setActivePlanId(newId);
    setNotice('');
  };

  const handleEditPlanField = (
    plan: ValuePlanItem,
    field: 'name' | 'qty' | 'price',
    rawValue: string
  ) => {
    if (plan.source === 'trial') {
      setTrialPlans((prev) =>
        prev.map((tp) => {
          if (tp.id !== plan.id) return tp;
          if (field === 'qty') {
            const v = parseInt(rawValue, 10);
            return Number.isFinite(v) && v > 0 ? { ...tp, qty: v } : tp;
          }
          if (field === 'price') {
            const v = parseFloat(rawValue);
            return Number.isFinite(v) && v > 0 ? { ...tp, price: v } : tp;
          }
          return { ...tp, name: rawValue };
        })
      );
    } else {
      setCostPlanDrafts((prev) => {
        const cur = prev[plan.id] || { name: plan.name, qty: plan.qty, price: plan.price };
        const next = { ...cur };
        if (field === 'qty') {
          const v = parseInt(rawValue, 10);
          if (Number.isFinite(v) && v > 0) next.qty = v;
        } else if (field === 'price') {
          const v = parseFloat(rawValue);
          if (Number.isFinite(v) && v > 0) next.price = v;
        } else {
          next.name = rawValue;
        }
        return { ...prev, [plan.id]: next };
      });
    }
  };

  const handleDeleteTrialPlan = (id: string) => {
    setTrialPlans((prev) => prev.filter((tp) => tp.id !== id));
    if (activePlanId === id) setActivePlanId('');
  };

  const handlePromoteTrialToCostPlan = async (plan: ValuePlanItem) => {
    setErrorMsg('');
    setNotice('');
    setPromotingPlanId(plan.id);
    try {
      const baseCostInput =
        costPlans.find((c) => c.input.isActive)?.input || costPlans[0]?.input || undefined;
      const input = buildCostPlanInputFromTrial(
        { name: plan.name, qty: plan.qty, price: plan.price },
        baseCostInput
      );
      await onSaveCostPlan({ input });
      setTrialPlans((prev) => prev.filter((tp) => tp.id !== plan.id));
      setNotice(`已将「${plan.name}」转入利润测算方案，可在「利润测算」Tab 补充采购与头程成本。`);
    } catch (e) {
      setErrorMsg(e instanceof Error ? e.message : '转入利润测算失败');
    } finally {
      setPromotingPlanId(null);
    }
  };

  const handleSyncCostPlanDraft = async (plan: ValuePlanItem) => {
    if (!plan.costPlanId || !plan.costPlanInput) return;
    setErrorMsg('');
    setNotice('');
    setPromotingPlanId(plan.id);
    try {
      await onSaveCostPlan({
        planId: plan.costPlanId,
        input: {
          ...plan.costPlanInput,
          name: plan.name.trim() || plan.costPlanInput.name,
          packQty: Math.max(1, Math.trunc(plan.qty)),
          sellPriceUsd: Number(plan.price.toFixed(2))
        }
      });
      setCostPlanDrafts((prev) => {
        const next = { ...prev };
        delete next[plan.id];
        return next;
      });
      setNotice(`已同步更新利润测算方案「${plan.name}」。`);
    } catch (e) {
      setErrorMsg(e instanceof Error ? e.message : '同步利润测算失败');
    } finally {
      setPromotingPlanId(null);
    }
  };

  const clearCellDraft = (cellKey: string) => {
    setCellDrafts((prev) => {
      if (!(cellKey in prev)) return prev;
      const next = { ...prev };
      delete next[cellKey];
      return next;
    });
  };

  const clearCellError = (cellKey: string) => {
    setCellErrors((prev) => {
      if (!(cellKey in prev)) return prev;
      const next = { ...prev };
      delete next[cellKey];
      return next;
    });
  };

  const handleCellDraftChange = (cellKey: string, value: string) => {
    setCellDrafts((prev) => ({ ...prev, [cellKey]: value }));
    clearCellError(cellKey);
  };

  const handleCancelCellDraft = (cellKey: string) => {
    cancellingCellRef.current = cellKey;
    clearCellDraft(cellKey);
    clearCellError(cellKey);
  };

  type EditableCellField =
    | 'spec'
    | 'material'
    | 'qty'
    | 'price'
    | 'totalSales'
    | 'fbaFee'
    | 'variationCount'
    | 'allTrafficKeywords'
    | 'organicKeywords'
    | 'adKeywords'
    | 'recommendedKeywords';

  const handleSaveSingleCell = async (
    row: ComputedValueRow,
    field: EditableCellField,
    rawValue: string
  ) => {
    const cellKey = `${row.asin}:${field}`;
    if (cancellingCellRef.current === cellKey) {
      cancellingCellRef.current = null;
      return;
    }
    if (savingCells[cellKey]) return;

    const failCell = (msg: string, rollback: boolean) => {
      if (rollback) clearCellDraft(cellKey);
      setCellErrors((prev) => ({ ...prev, [cellKey]: msg }));
      setTableNotice('');
      setTableError(msg);
    };

    const patch: CompetitorValueMetricsPatch = { asin: row.asin, source: 'manual' };
    if (field === 'spec') {
      const v = rawValue.trim();
      if (v === row.spec) {
        clearCellDraft(cellKey);
        clearCellError(cellKey);
        return;
      }
      patch.spec = v;
    } else if (field === 'material') {
      const v = rawValue.trim();
      if (v === row.material) {
        clearCellDraft(cellKey);
        clearCellError(cellKey);
        return;
      }
      patch.material = v;
    } else if (field === 'qty') {
      const trimmed = rawValue.trim();
      if (!trimmed) {
        if (!row.hasQty) {
          clearCellDraft(cellKey);
          clearCellError(cellKey);
          return;
        }
        patch.clearPackQty = true;
      } else {
        if (!/^\d+$/.test(trimmed)) {
          failCell(`${row.asin} 销售数量必须为正整数（已恢复原值）。`, true);
          return;
        }
        const n = Number(trimmed);
        if (!Number.isSafeInteger(n) || n <= 0) {
          failCell(`${row.asin} 销售数量必须为正整数（已恢复原值）。`, true);
          return;
        }
        if (n === row.packQty) {
          clearCellDraft(cellKey);
          clearCellError(cellKey);
          return;
        }
        patch.packQty = n;
      }
    } else if (field === 'price') {
      const trimmed = rawValue.trim();
      if (!trimmed) {
        if (!row.hasPriceOverride) {
          clearCellDraft(cellKey);
          clearCellError(cellKey);
          return;
        }
        patch.clearPriceOverride = true;
      } else {
        const n = Number(trimmed);
        if (!Number.isFinite(n) || n < 0) {
          failCell(`${row.asin} 销售总价格式无效（已恢复原值）。`, true);
          return;
        }
        if (row.price != null && Math.abs(n - row.price) < 0.001) {
          clearCellDraft(cellKey);
          clearCellError(cellKey);
          return;
        }
        patch.priceOverrideMinor = usdToMinor(n);
      }
    } else if (field === 'totalSales') {
      const trimmed = normalizeMetricInput(rawValue);
      if (trimmed === null) {
        failCell(`${row.asin} 请输入整数或有效的千分位数字（已恢复原值）。`, true);
        return;
      }
      if (!trimmed) {
        if (row.totalSales == null) {
          clearCellDraft(cellKey);
          clearCellError(cellKey);
          return;
        }
        patch.clearTotalSales = true;
      } else {
        if (!/^\d+$/.test(trimmed)) {
          failCell(`${row.asin} 总销量必须为正整数（已恢复原值）。`, true);
          return;
        }
        const n = Number(trimmed);
        if (!Number.isSafeInteger(n) || n <= 0) {
          failCell(`${row.asin} 总销量必须为正整数（已恢复原值）。`, true);
          return;
        }
        if (n === row.totalSales) {
          clearCellDraft(cellKey);
          clearCellError(cellKey);
          return;
        }
        patch.totalSales = String(n);
      }
    } else if (field === 'fbaFee') {
      const trimmed = normalizeMetricInput(rawValue, true);
      if (trimmed === null) {
        failCell(`${row.asin} FBA 费用请输入最多两位小数的金额（已恢复原值）。`, true);
        return;
      }
      if (!trimmed) {
        if (row.fbaFee == null) {
          clearCellDraft(cellKey);
          clearCellError(cellKey);
          return;
        }
        patch.clearFbaFee = true;
      } else {
        const n = Number(trimmed);
        if (!Number.isFinite(n) || n < 0) {
          failCell(`${row.asin} FBA 费用格式无效（已恢复原值）。`, true);
          return;
        }
        if (row.fbaFee != null && Math.abs(n - row.fbaFee) < 0.001) {
          clearCellDraft(cellKey);
          clearCellError(cellKey);
          return;
        }
        patch.fbaFeeMinor = usdToMinor(n);
      }
    } else if (field === 'variationCount') {
      const trimmed = normalizeMetricInput(rawValue);
      if (trimmed === null) {
        failCell(`${row.asin} 请输入整数或有效的千分位数字（已恢复原值）。`, true);
        return;
      }
      if (!trimmed) {
        if (row.variationCount == null) {
          clearCellDraft(cellKey);
          clearCellError(cellKey);
          return;
        }
        patch.clearVariationCount = true;
      } else {
        if (!/^\d+$/.test(trimmed)) {
          failCell(`${row.asin} 变体数必须为正整数（已恢复原值）。`, true);
          return;
        }
        const n = Number(trimmed);
        if (!Number.isSafeInteger(n) || n <= 0 || n > 2147483647) {
          failCell(`${row.asin} 变体数必须为正整数（已恢复原值）。`, true);
          return;
        }
        if (n === row.variationCount) {
          clearCellDraft(cellKey);
          clearCellError(cellKey);
          return;
        }
        patch.variationCount = n;
      }
    } else {
      const kwMeta: Record<
        'allTrafficKeywords' | 'organicKeywords' | 'adKeywords' | 'recommendedKeywords',
        {
          label: string;
          current: number | null;
          setVal: (n: number) => void;
          setClear: () => void;
        }
      > = {
        allTrafficKeywords: {
          label: '全部流量词',
          current: row.allTrafficKeywords,
          setVal: (n) => {
            patch.allTrafficKeywords = n;
          },
          setClear: () => {
            patch.clearAllTrafficKeywords = true;
          }
        },
        organicKeywords: {
          label: '自然搜索词',
          current: row.organicKeywords,
          setVal: (n) => {
            patch.organicKeywords = n;
          },
          setClear: () => {
            patch.clearOrganicKeywords = true;
          }
        },
        adKeywords: {
          label: '广告流量词',
          current: row.adKeywords,
          setVal: (n) => {
            patch.adKeywords = n;
          },
          setClear: () => {
            patch.clearAdKeywords = true;
          }
        },
        recommendedKeywords: {
          label: '搜索推荐词',
          current: row.recommendedKeywords,
          setVal: (n) => {
            patch.recommendedKeywords = n;
          },
          setClear: () => {
            patch.clearRecommendedKeywords = true;
          }
        }
      };
      const meta = kwMeta[field];
      const trimmed = normalizeMetricInput(rawValue);
      if (trimmed === null) {
        failCell(`${row.asin} 请输入整数或有效的千分位数字（已恢复原值）。`, true);
        return;
      }
      if (!trimmed) {
        if (meta.current == null) {
          clearCellDraft(cellKey);
          clearCellError(cellKey);
          return;
        }
        meta.setClear();
      } else {
        if (!/^\d+$/.test(trimmed)) {
          failCell(`${row.asin} ${meta.label}必须为非负整数（已恢复原值）。`, true);
          return;
        }
        const n = Number(trimmed);
        if (!Number.isSafeInteger(n) || n < 0 || n > 2147483647) {
          failCell(`${row.asin} ${meta.label}必须为非负整数（已恢复原值）。`, true);
          return;
        }
        if (n === meta.current) {
          clearCellDraft(cellKey);
          clearCellError(cellKey);
          return;
        }
        meta.setVal(n);
      }
    }

    setTableError('');
    clearCellError(cellKey);
    setSavingCells((prev) => ({ ...prev, [cellKey]: true }));
    try {
      const res = await onBatchUpdateValueMetrics([patch]);
      if (res.updatedCount === 0 || res.skippedAsins.includes(row.asin)) {
        failCell(`${row.asin} 未能保存（服务端跳过更新，已恢复原值）。`, true);
        return;
      }
      clearCellDraft(cellKey);
      clearCellError(cellKey);
    } catch (e) {
      const msg = e instanceof Error ? e.message : '保存竞品性价比字段失败';
      failCell(`${row.asin} 保存失败（已恢复原值）：${msg}`, true);
    } finally {
      setSavingCells((prev) => {
        if (!(cellKey in prev)) return prev;
        const next = { ...prev };
        delete next[cellKey];
        return next;
      });
    }
  };

  const handleAutoExtractFromTitles = async () => {
    if (autoExtractLockRef.current || isSavingMetrics) return;
    autoExtractLockRef.current = true;
    setIsAutoExtracting(true);
    setTableError('');
    setTableNotice('');
    try {
      const patches: CompetitorValueMetricsPatch[] = [];
      for (const r of allComputedRows) {
        if (r.hasQty && r.spec && r.material) continue;
        const sourceTitle = [r.comp.product.titleEn, r.comp.product.title, r.comp.product.titleZh]
          .filter(Boolean)
          .join(' ');
        const extracted = extractAttributesFromTitle(sourceTitle);
        const patch: CompetitorValueMetricsPatch = { asin: r.asin, source: 'auto_extract' };
        let changed = false;
        if (!r.hasQty && extracted.packQty) {
          patch.packQty = extracted.packQty;
          changed = true;
        }
        if (!r.spec && extracted.spec) {
          patch.spec = extracted.spec;
          changed = true;
        }
        if (!r.material && extracted.material) {
          patch.material = extracted.material;
          changed = true;
        }
        if (changed) patches.push(patch);
      }

      if (patches.length === 0) {
        setTableNotice('当前商品标题中未匹配到新的待补属性，可直接在表格行内补充或导入 CSV。');
        return;
      }

      const res = await onBatchUpdateValueMetrics(patches);
      const skipHint =
        res.skippedAsins.length > 0 ? `（另有 ${res.skippedAsins.length} 个 ASIN 未更新）` : '';
      if (res.updatedCount === 0) {
        setTableError(`本次识别到 ${patches.length} 款商品，但均未能保存${skipHint}。`);
      } else {
        setTableNotice(
          `已从商品标题规则识别并补全 ${res.updatedCount} 款商品的规格 / 材质 / 数量${skipHint}。`
        );
      }
    } catch (e) {
      setTableError(e instanceof Error ? e.message : '自动识别保存失败');
    } finally {
      autoExtractLockRef.current = false;
      setIsAutoExtracting(false);
    }
  };

  const handleImportCsvFile = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setTableError('');
    setTableNotice('');
    try {
      const text = await file.text();
      const patches = parseValueMetricsCsv(text);
      if (patches.length === 0) {
        setTableError('未在 CSV 中识别到有效 ASIN 行，请确认包含「ASIN码」或「ASIN」列。');
        return;
      }
      const res = await onBatchUpdateValueMetrics(patches.slice(0, 100));
      const skipHint =
        res.skippedAsins.length > 0
          ? `（另有 ${res.skippedAsins.length} 个 ASIN 无可更新字段或不在当前商品池中已跳过）`
          : '';
      if (res.updatedCount === 0) {
        setTableError(`CSV 未更新任何商品字段${skipHint}。`);
      } else {
        setTableNotice(`已从 CSV 回填 ${res.updatedCount} 款商品的性价比与流量字段${skipHint}。`);
      }
    } catch (err) {
      setTableError(err instanceof Error ? err.message : '导入 CSV 失败');
    }
  };

  const handleExportCsv = () => {
    const csv = buildValueAnalysisCsv(tableRows, activePlan);
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    const planLabel = activePlan ? `${activePlan.name}_${activePlan.qty}件` : '默认';
    a.download = `性价比分析_${targetProduct.asin}_${planLabel}.csv`;
    a.click();
    URL.revokeObjectURL(url);
  };

  const handleSelectAsinFromChart = (asin: string) => {
    setSelectedAsin((prev) => {
      const next = prev === asin ? null : asin;
      if (next) {
        const tr = rowRefs.current[next];
        if (tr) tr.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
      }
      return next;
    });
  };

  // Scatter chart geometry calculation
  const scatterData = useMemo(() => {
    const active = cohortRows.filter(
      (r) => r.comp.selected && r.hasQty && r.price != null && r.unitPrice != null
    );
    if (active.length === 0) return null;

    const validPlans = plans.filter((p) => p.qty > 0 && p.price > 0);
    const allPrices = [...active.map((r) => r.price!), ...validPlans.map((p) => p.price)];
    const allUnits = [
      ...active.map((r) => r.unitPrice!),
      ...validPlans.map((p) => p.price / p.qty)
    ];

    const xScale = buildNiceTicks(
      Math.max(0, Math.min(...allPrices) - 1.2),
      Math.max(...allPrices) + 1.8,
      7,
      [1, 2, 2.5, 5, 10, 20, 50]
    );
    const yScale = buildNiceTicks(
      Math.max(0, Math.min(...allUnits) * 0.78),
      Math.max(...allUnits) * 1.12,
      5,
      [0.1, 0.2, 0.25, 0.3, 0.5, 1, 2, 5, 10]
    );
    const maxSales = Math.max(1, ...active.map((r) => r.asinSales || 100));

    const W = 880;
    const H = 310;
    const pad = { top: 34, right: 24, bottom: 44, left: 64 };
    const plotW = W - pad.left - pad.right;
    const plotH = H - pad.top - pad.bottom;

    const xPos = (v: number) =>
      pad.left + ((v - xScale.min) / (xScale.max - xScale.min || 1)) * plotW;
    const yPos = (v: number) =>
      pad.top + plotH - ((v - yScale.min) / (yScale.max - yScale.min || 1)) * plotH;
    const rSize = (sales: number | null) => 9 + Math.sqrt((sales || 100) / maxSales) * 15;

    const sweetX1 = market ? xPos(market.sweetMin) : 0;
    const sweetX2 = market ? xPos(market.sweetMax) : 0;
    const avgUnitY = market ? yPos(market.weightedUnit) : 0;

    const placedBoxes: Array<{ x1: number; y1: number; x2: number; y2: number }> = market
      ? [
          {
            x1: (sweetX1 + sweetX2) / 2 - 95,
            y1: pad.top + 2,
            x2: (sweetX1 + sweetX2) / 2 + 95,
            y2: pad.top + 24
          }
        ]
      : [];
    const occupiedCircles = [
      ...active.map((r) => ({
        cx: xPos(r.price!),
        cy: yPos(r.unitPrice!),
        r: rSize(r.asinSales) + 2
      })),
      ...validPlans.map((p) => ({ cx: xPos(p.price), cy: yPos(p.price / p.qty), r: 12 }))
    ];

    const overlaps = (
      box: { x1: number; y1: number; x2: number; y2: number },
      ignoreIdx: number
    ) => {
      if (
        box.x1 < pad.left + 2 ||
        box.x2 > pad.left + plotW - 2 ||
        box.y1 < pad.top + 2 ||
        box.y2 > pad.top + plotH - 2
      ) {
        return 1000;
      }
      let penalty = 0;
      for (const b of placedBoxes) {
        if (box.x1 < b.x2 && box.x2 > b.x1 && box.y1 < b.y2 && box.y2 > b.y1) penalty += 120;
      }
      for (let i = 0; i < occupiedCircles.length; i++) {
        if (i === ignoreIdx) continue;
        const c = occupiedCircles[i];
        const nearX = Math.max(box.x1, Math.min(c.cx, box.x2));
        const nearY = Math.max(box.y1, Math.min(c.cy, box.y2));
        if (Math.hypot(c.cx - nearX, c.cy - nearY) < c.r) penalty += 50;
      }
      return penalty;
    };

    const placeLabel = (
      cx: number,
      cy: number,
      rad: number,
      text: string,
      ignoreIdx: number,
      preferBottom: boolean
    ) => {
      const w = Math.max(54, text.length * 7.2 + 10);
      const h = 16;
      const candidates = preferBottom
        ? [
            { x: cx, y: cy + rad + 15, anchor: 'middle' as const },
            { x: cx, y: cy - rad - 8, anchor: 'middle' as const },
            { x: cx + rad + 8, y: cy + 4, anchor: 'start' as const },
            { x: cx - rad - 8, y: cy + 4, anchor: 'end' as const }
          ]
        : [
            { x: cx, y: cy - rad - 8, anchor: 'middle' as const },
            { x: cx, y: cy + rad + 15, anchor: 'middle' as const },
            { x: cx - rad - 8, y: cy + 4, anchor: 'end' as const },
            { x: cx + rad + 8, y: cy + 4, anchor: 'start' as const },
            { x: cx - rad - 6, y: cy - rad - 10, anchor: 'end' as const },
            { x: cx + rad + 6, y: cy - rad - 10, anchor: 'start' as const },
            { x: cx, y: cy - rad - 24, anchor: 'middle' as const },
            { x: cx, y: cy + rad + 30, anchor: 'middle' as const }
          ];

      let best = { ...candidates[0], box: { x1: 0, y1: 0, x2: 0, y2: 0 }, far: false };
      let bestScore = Infinity;
      for (let idx = 0; idx < candidates.length; idx++) {
        const c = candidates[idx];
        const x1 = c.anchor === 'middle' ? c.x - w / 2 : c.anchor === 'start' ? c.x : c.x - w;
        const box = { x1, y1: c.y - h + 3, x2: x1 + w, y2: c.y + 3 };
        const score = overlaps(box, ignoreIdx) + idx * 2;
        if (score < bestScore) {
          bestScore = score;
          best = { ...c, box, far: idx >= 6 };
        }
      }
      placedBoxes.push(best.box);
      return best;
    };

    const planNodes = validPlans.map((plan, pIdx) => {
      const cx = xPos(plan.price);
      const cy = yPos(plan.price / plan.qty);
      const isCurrent = activePlan?.id === plan.id;
      const label = `${plan.qty}件/$${plan.price.toFixed(2)}`;
      const pos = placeLabel(cx, cy, isCurrent ? 12 : 9, label, active.length + pIdx, true);
      return { plan, cx, cy, isCurrent, label, pos };
    });

    const sortedComp = active
      .map((r, i) => ({ r, i }))
      .toSorted((a, b) => (b.r.asinSales || 0) - (a.r.asinSales || 0));

    const compNodes = sortedComp.map(({ r, i }) => {
      const cx = xPos(r.price!);
      const cy = yPos(r.unitPrice!);
      const rad = rSize(r.asinSales);
      const label = `${r.packQty}件·$${r.price!.toFixed(2)}`;
      const pos = placeLabel(cx, cy, rad, label, i, false);
      return { row: r, cx, cy, rad, label, pos };
    });

    return {
      W,
      H,
      pad,
      plotW,
      plotH,
      xScale,
      yScale,
      xPos,
      yPos,
      sweetX1,
      sweetX2,
      avgUnitY,
      planNodes,
      compNodes
    };
  }, [cohortRows, market, plans, activePlan]);

  const activeTooltipComp =
    tooltip?.kind === 'comp' ? cohortRows.find((r) => r.asin === tooltip.id) || null : null;
  const activeTooltipPlan =
    tooltip?.kind === 'plan' ? plans.find((p) => p.id === tooltip.id) || null : null;

  const showCoreCols = viewMode === 'core' || viewMode === 'all';
  const showOpsCols = viewMode === 'traffic' || viewMode === 'all';

  return (
    <div className='space-y-3.5'>
      {/* Inline status / error alerts (dialog-safe, no root toast) */}
      {notice ? (
        <div
          role='status'
          className='flex items-center justify-between gap-2 rounded-lg border border-emerald-500/35 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-800 dark:text-emerald-200'
        >
          <span>{notice}</span>
          <Button type='button' variant='ghost' size='xs' onClick={() => setNotice('')}>
            关闭
          </Button>
        </div>
      ) : null}
      {errorMsg ? (
        <div
          role='alert'
          className='flex items-center justify-between gap-2 rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive'
        >
          <span>{errorMsg}</span>
          <Button type='button' variant='ghost' size='xs' onClick={() => setErrorMsg('')}>
            关闭
          </Button>
        </div>
      ) : null}

      {/* 1. 我方产品方案（自动同步利润测算方案 + 轻量试算方案） */}
      <section className='space-y-2.5 rounded-lg border bg-card p-3'>
        <div className='flex flex-wrap items-center justify-between gap-2'>
          <div className='flex flex-wrap items-center gap-2'>
            <h3 className='text-xs font-semibold text-foreground'>我方产品方案</h3>
            <span className='text-[11px] text-muted-foreground'>
              点击卡片切换下方折算基准 · 自动读取「利润测算」方案并支持轻量试算
            </span>
          </div>
          <div className='flex items-center gap-1.5'>
            <Button type='button' variant='outline' size='xs' onClick={onOpenProfitTab}>
              前往利润测算
            </Button>
            <Button type='button' variant='outline' size='xs' onClick={handleAddTrialPlan}>
              <Icons.ecomPlus className='size-3.5' />
              新增试算方案
            </Button>
          </div>
        </div>

        {plans.length === 0 ? (
          <div className='flex flex-wrap items-center justify-between gap-2 rounded-md border border-dashed bg-muted/20 px-3 py-3 text-xs text-muted-foreground'>
            <span>
              暂无我方方案。可先添加一个轻量试算方案（如 6 件 / $9.90、10 件 /
              $15.90），测出满意价格后一键转入「利润测算」。
            </span>
            <Button type='button' size='xs' onClick={handleAddTrialPlan}>
              <Icons.ecomPlus className='size-3.5' />
              新建第一个试算方案
            </Button>
          </div>
        ) : (
          <div className='grid grid-cols-1 gap-2.5 md:grid-cols-3'>
            {plans.map((plan) => {
              const isCurrent = activePlan?.id === plan.id;
              const ev = evaluateValuePlan(plan, market);
              const isDirtyCostPlan =
                plan.source === 'cost_plan' && Boolean(costPlanDrafts[plan.id]);
              const inSweetSpot =
                market != null && plan.price >= market.sweetMin && plan.price <= market.sweetMax;
              const pricePosLabel = !market
                ? '—'
                : plan.price < market.sweetMin
                  ? '低于主销带'
                  : inSweetSpot
                    ? '命中主销带'
                    : '高于主销带';
              const pricePosCls = !market
                ? 'text-muted-foreground'
                : plan.price < market.sweetMin
                  ? 'text-emerald-600 dark:text-emerald-400'
                  : inSweetSpot
                    ? 'text-primary'
                    : 'text-amber-600 dark:text-amber-400';

              const marginCls =
                plan.netMarginPct == null
                  ? 'text-muted-foreground'
                  : plan.netMarginPct >= 25
                    ? 'text-emerald-600 dark:text-emerald-400'
                    : plan.netMarginPct >= 15
                      ? 'text-amber-600 dark:text-amber-400'
                      : 'text-destructive';

              return (
                <div
                  key={plan.id}
                  role='button'
                  tabIndex={0}
                  aria-label={`选择基准方案 ${plan.name}`}
                  onClick={(e) => {
                    if ((e.target as HTMLElement).closest('input,button')) return;
                    setActivePlanId(plan.id);
                  }}
                  onKeyDown={(e) => {
                    if ((e.target as HTMLElement).closest('input,button')) return;
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault();
                      setActivePlanId(plan.id);
                    }
                  }}
                  className={cn(
                    'cursor-pointer rounded-lg border p-2.5 transition-colors',
                    isCurrent
                      ? 'border-primary bg-primary/[0.03] ring-1 ring-primary/40'
                      : 'border-border bg-background/60 hover:border-muted-foreground/50'
                  )}
                >
                  <div className='mb-2 flex items-center justify-between gap-1.5'>
                    <div className='flex min-w-0 flex-1 items-center gap-1.5'>
                      <span
                        className='inline-block size-2.5 shrink-0 rotate-45'
                        style={{ backgroundColor: plan.colorHex }}
                      />
                      <input
                        type='text'
                        aria-label='方案名称'
                        value={plan.name}
                        onChange={(e) => handleEditPlanField(plan, 'name', e.target.value)}
                        className='min-w-0 flex-1 rounded border border-transparent bg-transparent px-1 py-0.5 text-xs font-semibold text-foreground hover:border-border focus:border-primary focus:bg-background focus:outline-none'
                      />
                    </div>
                    <div className='flex shrink-0 items-center gap-1'>
                      {isCurrent ? (
                        <span className='rounded bg-primary px-1.5 py-0.5 text-[10px] font-medium text-primary-foreground'>
                          当前基准
                        </span>
                      ) : null}
                      {plan.source === 'trial' ? (
                        <Button
                          type='button'
                          variant='ghost'
                          size='xs'
                          disabled={isSavingCostPlan}
                          onClick={() => void handlePromoteTrialToCostPlan(plan)}
                          title='保存为正式利润测算方案'
                        >
                          {promotingPlanId === plan.id ? '转入中…' : '转入利润'}
                        </Button>
                      ) : isDirtyCostPlan ? (
                        <Button
                          type='button'
                          variant='secondary'
                          size='xs'
                          disabled={isSavingCostPlan}
                          onClick={() => void handleSyncCostPlanDraft(plan)}
                        >
                          {promotingPlanId === plan.id ? '保存中…' : '同步保存'}
                        </Button>
                      ) : null}
                      {plan.source === 'trial' ? (
                        <Button
                          type='button'
                          variant='ghost'
                          size='icon-xs'
                          aria-label={`删除 ${plan.name}`}
                          onClick={() => handleDeleteTrialPlan(plan.id)}
                        >
                          <Icons.trash className='size-3 text-muted-foreground' />
                        </Button>
                      ) : null}
                    </div>
                  </div>

                  <div className='mb-2 grid grid-cols-2 gap-1.5'>
                    <label className='flex items-center justify-between rounded border bg-card px-2 py-1 text-[11px] text-muted-foreground'>
                      <span>数量</span>
                      <span className='flex items-center gap-0.5'>
                        <input
                          type='number'
                          aria-label={`${plan.name} 数量`}
                          min={1}
                          step={1}
                          value={plan.qty}
                          onChange={(e) => handleEditPlanField(plan, 'qty', e.target.value)}
                          className='w-12 bg-transparent text-right font-mono text-xs text-foreground tabular-nums focus:outline-none'
                        />
                        <span>件</span>
                      </span>
                    </label>
                    <label className='flex items-center justify-between rounded border bg-card px-2 py-1 text-[11px] text-muted-foreground'>
                      <span>总价</span>
                      <span className='flex items-center gap-0.5'>
                        <span>$</span>
                        <input
                          type='number'
                          aria-label={`${plan.name} 总价`}
                          min={0.5}
                          step={0.1}
                          value={plan.price}
                          onChange={(e) => handleEditPlanField(plan, 'price', e.target.value)}
                          className='w-14 bg-transparent text-right font-mono text-xs text-foreground tabular-nums focus:outline-none'
                        />
                      </span>
                    </label>
                  </div>

                  <div className='grid grid-cols-3 gap-1.5 border-t pt-2 text-xs'>
                    <div>
                      <div className='text-[10px] text-muted-foreground'>单价 / 胜率</div>
                      <div className='font-mono font-semibold tabular-nums'>
                        {fmtUsd(ev.unitPrice, 2)}
                        <span className='text-[10px] font-normal text-muted-foreground'>/件</span>
                      </div>
                      <div className='text-[10px] text-muted-foreground tabular-nums'>
                        {ev.totalCount
                          ? `胜 ${Math.round(ev.winRate)}% (${ev.winCount}/${ev.totalCount})`
                          : '暂无样本'}
                      </div>
                    </div>
                    <div className='border-l pl-1.5'>
                      <div className='text-[10px] text-muted-foreground'>总价定位</div>
                      <div className='font-mono font-semibold tabular-nums'>
                        {fmtUsd(plan.price, 2)}
                      </div>
                      <div className={cn('truncate text-[10px]', pricePosCls)}>{pricePosLabel}</div>
                    </div>
                    <div className='border-l pl-1.5'>
                      <div className='text-[10px] text-muted-foreground'>预估净利</div>
                      <div className={cn('font-mono font-semibold tabular-nums', marginCls)}>
                        {plan.netMarginPct != null ? `${plan.netMarginPct.toFixed(1)}%` : '未测算'}
                      </div>
                      <div className='truncate text-[10px] text-muted-foreground'>
                        {plan.source === 'cost_plan'
                          ? plan.netProfitUsd != null
                            ? `${fmtUsd(plan.netProfitUsd, 2)}/单`
                            : '利润测算同步'
                          : '轻量试算'}
                      </div>
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </section>

      {/* 2. 同规格 + 材质筛选 + 单行紧凑市场基准条 */}
      <section className='space-y-2 rounded-lg border bg-card px-3.5 py-2.5'>
        <div className='flex flex-wrap items-center justify-between gap-2.5'>
          <div className='flex flex-wrap items-center gap-2 text-xs'>
            <span className='font-semibold whitespace-nowrap text-foreground'>同规格 + 材质</span>
            <MultiSelectFilterDropdown
              label='规格'
              allLabel='全部规格'
              options={specCounts}
              selected={effectiveSelectedSpecs}
              totalCount={allComputedRows.length}
              onToggle={toggleSpecFilter}
              onClear={() => setSelectedSpecs([])}
            />
            <MultiSelectFilterDropdown
              label='材质'
              allLabel='全部材质'
              options={materialCounts}
              selected={effectiveSelectedMaterials}
              totalCount={allComputedRows.length}
              onToggle={toggleMaterialFilter}
              onClear={() => setSelectedMaterials([])}
            />
            {hasCohortFilter ? (
              <Button type='button' variant='ghost' size='xs' onClick={clearCohortFilters}>
                清除筛选
              </Button>
            ) : null}
            {missingQtyCount > 0 ? (
              <Button
                type='button'
                variant={missingOnly ? 'secondary' : 'outline'}
                size='xs'
                onClick={() => {
                  const next = !missingOnly;
                  setMissingOnly(next);
                  if (next) {
                    setSelectedSpecs([]);
                    setSelectedMaterials([]);
                    setSelectedCombos([]);
                  }
                }}
                className='border-amber-500/40 text-amber-700 dark:text-amber-300'
              >
                {missingOnly
                  ? `仅看缺数量 (${missingQtyCount}) ✓`
                  : `待补数量 (${missingQtyCount})`}
              </Button>
            ) : null}
          </div>

          <div className='flex flex-wrap items-center gap-x-4 gap-y-1 text-xs tabular-nums'>
            {market ? (
              <>
                <span className='text-muted-foreground'>
                  有效样本{' '}
                  <strong className='font-mono text-foreground'>{market.activeRows.length}</strong>{' '}
                  款
                </span>
                <span className='text-muted-foreground'>
                  加权总价{' '}
                  <strong className='font-mono text-foreground'>
                    {fmtUsd(market.weightedPrice)}
                  </strong>{' '}
                  <span className='hidden md:inline'>
                    (主销带 {fmtUsd(market.sweetMin)}~{fmtUsd(market.sweetMax)})
                  </span>
                </span>
                <span className='text-muted-foreground'>
                  加权单价{' '}
                  <strong className='font-mono text-foreground'>
                    {fmtUsd(market.weightedUnit, 3)}/件
                  </strong>
                </span>
                {activePlan ? (
                  <span className='text-muted-foreground'>
                    折算均价({activePlan.qty}件){' '}
                    <strong className='font-mono text-foreground'>
                      {fmtUsd(market.avgValueScore)}
                    </strong>
                  </span>
                ) : null}
              </>
            ) : (
              <span className='text-muted-foreground'>
                暂无有效市场样本，请检查纳入状态、售价和销售数量。
              </span>
            )}
          </div>
        </div>

        {comboCounts.length > 0 ? (
          <div className='flex flex-wrap items-center gap-1.5 border-t border-border/60 pt-2 text-xs'>
            <span className='text-[11px] text-muted-foreground'>快捷分组（可多选）：</span>
            <Button
              type='button'
              variant={!hasCohortFilter ? 'default' : 'outline'}
              size='xs'
              aria-pressed={!hasCohortFilter}
              className='h-6 rounded-full px-2.5 text-[11px]'
              onClick={clearCohortFilters}
            >
              全部 ({allComputedRows.length})
            </Button>
            {comboCounts.map(([key, cnt]) => {
              const [s, m] = key.split('|||');
              const selected = !missingOnly && effectiveSelectedCombos.includes(key);
              return (
                <Button
                  key={key}
                  type='button'
                  variant={selected ? 'default' : 'outline'}
                  size='xs'
                  aria-pressed={selected}
                  className='h-6 rounded-full px-2.5 text-[11px]'
                  onClick={() => toggleComboFilter(key)}
                >
                  {s} · {m} ({cnt})
                </Button>
              );
            })}
          </div>
        ) : null}
      </section>

      {/* 3. 双维定位图 / 同规格折算条形图 */}
      <section className='rounded-lg border bg-card p-3.5'>
        <div className='mb-2 flex flex-wrap items-center justify-between gap-2'>
          <div className='inline-flex items-center rounded-md border bg-muted/50 p-0.5 text-xs'>
            <Button
              type='button'
              variant={chartMode === 'scatter' ? 'secondary' : 'ghost'}
              size='xs'
              onClick={() => setChartMode('scatter')}
            >
              双维定位图（总价金额 × 单个价格）
            </Button>
            <Button
              type='button'
              variant={chartMode === 'bar' ? 'secondary' : 'ghost'}
              size='xs'
              onClick={() => setChartMode('bar')}
            >
              同规格折算价条形图{activePlan ? `（按 ${activePlan.qty} 件）` : ''}
            </Button>
          </div>
          <div className='flex items-center gap-2 text-xs'>
            <span className='hidden text-[11px] text-muted-foreground sm:inline'>
              点击气泡可定位下方对应竞品行 · 点击菱形切换方案基准
            </span>
            <Button
              type='button'
              variant='ghost'
              size='xs'
              onClick={() => setShowChart((prev) => !prev)}
            >
              {showChart ? '收起图表' : '展开图表'}
            </Button>
          </div>
        </div>

        {showChart ? (
          chartMode === 'scatter' ? (
            scatterData ? (
              <div ref={chartWrapRef} className='relative w-full overflow-x-auto'>
                <svg
                  viewBox={`0 0 ${scatterData.W} ${scatterData.H}`}
                  className='h-auto w-full min-w-[640px] select-none'
                  role='img'
                  aria-label='竞品总价金额与单个价格双维定位图'
                >
                  <text
                    x={scatterData.pad.left}
                    y={15}
                    textAnchor='start'
                    fill='currentColor'
                    className='fill-muted-foreground text-[12px] font-medium'
                  >
                    ↑ 单个价格 ($/件) · 越靠下性价比越高
                  </text>

                  {/* 主销总价带高亮 */}
                  {market && (
                    <g>
                      <rect
                        x={scatterData.sweetX1}
                        y={scatterData.pad.top}
                        width={Math.max(4, scatterData.sweetX2 - scatterData.sweetX1)}
                        height={scatterData.plotH}
                        className='fill-primary/[0.07]'
                        rx={2}
                      />
                      <rect
                        x={(scatterData.sweetX1 + scatterData.sweetX2) / 2 - 92}
                        y={scatterData.pad.top + 5}
                        width={184}
                        height={19}
                        rx={9}
                        className='fill-card stroke-primary/30'
                      />
                      <text
                        x={(scatterData.sweetX1 + scatterData.sweetX2) / 2}
                        y={scatterData.pad.top + 18}
                        textAnchor='middle'
                        className='fill-primary text-[12px] font-medium'
                      >
                        主销总价带 ${market.sweetMin.toFixed(2)}~${market.sweetMax.toFixed(2)}
                      </text>
                    </g>
                  )}

                  {/* X / Y 网格线 */}
                  {scatterData.xScale.ticks.map((val) => {
                    const x = scatterData.xPos(val);
                    return (
                      <g key={`x-${val}`}>
                        <line
                          x1={x}
                          y1={scatterData.pad.top}
                          x2={x}
                          y2={scatterData.pad.top + scatterData.plotH}
                          className='stroke-border/70'
                          strokeDasharray='3 3'
                        />
                        <text
                          x={x}
                          y={scatterData.pad.top + scatterData.plotH + 17}
                          textAnchor='middle'
                          className='fill-muted-foreground font-mono text-[12px]'
                        >
                          ${Number.isInteger(val) ? val : val.toFixed(1)}
                        </text>
                      </g>
                    );
                  })}
                  {scatterData.yScale.ticks.map((val) => {
                    const y = scatterData.yPos(val);
                    return (
                      <g key={`y-${val}`}>
                        <line
                          x1={scatterData.pad.left}
                          y1={y}
                          x2={scatterData.pad.left + scatterData.plotW}
                          y2={y}
                          className='stroke-border/70'
                          strokeDasharray='3 3'
                        />
                        <text
                          x={scatterData.pad.left - 10}
                          y={y + 4}
                          textAnchor='end'
                          className='fill-muted-foreground font-mono text-[12px]'
                        >
                          ${val.toFixed(2)}
                        </text>
                      </g>
                    );
                  })}

                  {/* 市场加权单价水平参考线 */}
                  {market && (
                    <g>
                      <line
                        x1={scatterData.pad.left}
                        y1={scatterData.avgUnitY}
                        x2={scatterData.pad.left + scatterData.plotW}
                        y2={scatterData.avgUnitY}
                        stroke='#d97706'
                        strokeOpacity={0.7}
                        strokeWidth={1.2}
                        strokeDasharray='5 4'
                      />
                      <text
                        x={scatterData.pad.left + scatterData.plotW - 4}
                        y={scatterData.avgUnitY - 5}
                        textAnchor='end'
                        fill='#d97706'
                        className='text-[12px]'
                        style={{ paintOrder: 'stroke', stroke: 'var(--card)', strokeWidth: 3 }}
                      >
                        市场加权单价 ${market.weightedUnit.toFixed(2)}/件
                      </text>

                      {/* 黄金甜点区角标 */}
                      <text
                        x={scatterData.sweetX1 + 8}
                        y={scatterData.pad.top + scatterData.plotH - 8}
                        textAnchor='start'
                        fill='#16a34a'
                        className='text-[12px] font-medium'
                      >
                        ★ 黄金甜点区（主销总价 + 高性价比）
                      </text>
                    </g>
                  )}

                  {/* 坐标轴线 */}
                  <line
                    x1={scatterData.pad.left}
                    y1={scatterData.pad.top + scatterData.plotH}
                    x2={scatterData.pad.left + scatterData.plotW}
                    y2={scatterData.pad.top + scatterData.plotH}
                    className='stroke-border'
                    strokeWidth={1.2}
                  />
                  <line
                    x1={scatterData.pad.left}
                    y1={scatterData.pad.top}
                    x2={scatterData.pad.left}
                    y2={scatterData.pad.top + scatterData.plotH}
                    className='stroke-border'
                    strokeWidth={1.2}
                  />
                  <text
                    x={scatterData.pad.left + scatterData.plotW / 2}
                    y={scatterData.H - 5}
                    textAnchor='middle'
                    className='fill-muted-foreground text-[12px]'
                  >
                    销售总价金额 ($) →（越靠左客单门槛越低）
                  </text>

                  {/* 竞品气泡 */}
                  {scatterData.compNodes.map(({ row, cx, cy, rad, label, pos }) => {
                    const nodeKey = `comp:${row.asin}`;
                    const dimmed = hoveredNodeKey != null && hoveredNodeKey !== nodeKey;
                    const isSelected = selectedAsin === row.asin;
                    const shortSales = fmtShortSales(row.asinSales);
                    return (
                      <g
                        key={row.asin}
                        className='cursor-pointer transition-opacity'
                        style={{ opacity: dimmed ? 0.35 : 1 }}
                        onMouseEnter={(e) => {
                          setHoveredNodeKey(nodeKey);
                          const rect = chartWrapRef.current?.getBoundingClientRect();
                          if (rect) {
                            setTooltip({
                              kind: 'comp',
                              id: row.asin,
                              x: e.clientX - rect.left,
                              y: e.clientY - rect.top
                            });
                          }
                        }}
                        onMouseMove={(e) => {
                          const rect = chartWrapRef.current?.getBoundingClientRect();
                          if (rect) {
                            setTooltip({
                              kind: 'comp',
                              id: row.asin,
                              x: e.clientX - rect.left,
                              y: e.clientY - rect.top
                            });
                          }
                        }}
                        onMouseLeave={() => {
                          setHoveredNodeKey(null);
                          setTooltip(null);
                        }}
                        onClick={() => handleSelectAsinFromChart(row.asin)}
                      >
                        {pos.far ? (
                          <line
                            x1={cx}
                            y1={cy + (pos.y < cy ? -rad : rad)}
                            x2={pos.x}
                            y2={pos.y + (pos.y < cy ? 3 : -12)}
                            className='stroke-border'
                            strokeWidth={1}
                          />
                        ) : null}
                        {isSelected ? (
                          <circle
                            cx={cx}
                            cy={cy}
                            r={rad + 5}
                            fill='none'
                            className='stroke-primary'
                            strokeWidth={2}
                          />
                        ) : activeAsin === row.asin ? (
                          <circle
                            cx={cx}
                            cy={cy}
                            r={rad + 4}
                            fill='none'
                            className='stroke-blue-600 dark:stroke-blue-400'
                            strokeWidth={1.8}
                            strokeDasharray='3 2'
                          />
                        ) : null}
                        <circle
                          cx={cx}
                          cy={cy}
                          r={rad}
                          className={
                            isSelected
                              ? 'fill-primary/25 stroke-primary'
                              : activeAsin === row.asin
                                ? 'fill-blue-500/20 stroke-blue-600 dark:stroke-blue-400'
                                : row.isPrimary
                                  ? 'fill-slate-800/20 stroke-slate-800 dark:fill-slate-200/20 dark:stroke-slate-200'
                                  : 'fill-muted-foreground/20 stroke-foreground/50'
                          }
                          strokeWidth={
                            isSelected || activeAsin === row.asin || row.isPrimary ? 2 : 1.3
                          }
                        />
                        {rad >= 14 && shortSales ? (
                          <text
                            x={cx}
                            y={cy + 4}
                            textAnchor='middle'
                            className='pointer-events-none fill-foreground/80 font-mono text-[11px] font-semibold'
                          >
                            {shortSales}
                          </text>
                        ) : null}
                        <text
                          x={pos.x}
                          y={pos.y}
                          textAnchor={pos.anchor}
                          className={cn(
                            'pointer-events-none text-[12px]',
                            isSelected ? 'fill-primary font-semibold' : 'fill-muted-foreground'
                          )}
                          style={{
                            paintOrder: 'stroke',
                            stroke: 'var(--card)',
                            strokeWidth: 3,
                            strokeLinejoin: 'round'
                          }}
                        >
                          {label}
                        </text>
                      </g>
                    );
                  })}

                  {/* 我方方案菱形 */}
                  {scatterData.planNodes.map(({ plan, cx, cy, isCurrent, label, pos }) => {
                    const nodeKey = `plan:${plan.id}`;
                    const dimmed = hoveredNodeKey != null && hoveredNodeKey !== nodeKey;
                    const sz = isCurrent ? 9.5 : 7.5;
                    const pts = `${cx},${cy - sz} ${cx + sz},${cy} ${cx},${cy + sz} ${cx - sz},${cy}`;
                    return (
                      <g
                        key={plan.id}
                        className='cursor-pointer transition-opacity'
                        style={{ opacity: dimmed ? 0.35 : 1 }}
                        onMouseEnter={(e) => {
                          setHoveredNodeKey(nodeKey);
                          const rect = chartWrapRef.current?.getBoundingClientRect();
                          if (rect) {
                            setTooltip({
                              kind: 'plan',
                              id: plan.id,
                              x: e.clientX - rect.left,
                              y: e.clientY - rect.top
                            });
                          }
                        }}
                        onMouseMove={(e) => {
                          const rect = chartWrapRef.current?.getBoundingClientRect();
                          if (rect) {
                            setTooltip({
                              kind: 'plan',
                              id: plan.id,
                              x: e.clientX - rect.left,
                              y: e.clientY - rect.top
                            });
                          }
                        }}
                        onMouseLeave={() => {
                          setHoveredNodeKey(null);
                          setTooltip(null);
                        }}
                        onClick={() => setActivePlanId(plan.id)}
                      >
                        {isCurrent ? (
                          <circle
                            cx={cx}
                            cy={cy}
                            r={15}
                            fill={plan.colorHex}
                            fillOpacity={0.14}
                            stroke={plan.colorHex}
                            strokeWidth={1.5}
                            strokeDasharray='3 2'
                          />
                        ) : null}
                        <polygon
                          points={pts}
                          fill={plan.colorHex}
                          stroke='var(--card)'
                          strokeWidth={1.8}
                        />
                        <text
                          x={pos.x}
                          y={pos.y}
                          textAnchor={pos.anchor}
                          className={cn(
                            'pointer-events-none fill-foreground text-[12px]',
                            isCurrent ? 'font-bold' : 'font-semibold'
                          )}
                          style={{
                            paintOrder: 'stroke',
                            stroke: 'var(--card)',
                            strokeWidth: 3.5,
                            strokeLinejoin: 'round'
                          }}
                        >
                          {label}
                        </text>
                      </g>
                    );
                  })}
                </svg>

                {/* Floating HTML Tooltip */}
                {tooltip && (activeTooltipComp || activeTooltipPlan) ? (
                  <div
                    className='pointer-events-none absolute z-30 w-56 rounded-lg border bg-card p-2.5 text-xs shadow-lg'
                    style={{
                      left: Math.min(
                        Math.max(8, tooltip.x + 14),
                        Math.max(8, (chartWrapRef.current?.clientWidth || 600) - 240)
                      ),
                      top: Math.max(8, tooltip.y - 12)
                    }}
                  >
                    {activeTooltipComp ? (
                      <>
                        <div className='flex items-center justify-between gap-1 font-mono font-semibold text-foreground'>
                          <span className='flex flex-wrap items-center gap-1'>
                            <span>{activeTooltipComp.asin}</span>
                            {activeTooltipComp.isPrimary ? (
                              <span className='rounded bg-slate-800 px-1 py-0.5 font-sans text-[10px] font-medium text-white dark:bg-slate-200 dark:text-slate-900'>
                                调研主款
                              </span>
                            ) : null}
                            {activeAsin === activeTooltipComp.asin ? (
                              <span className='rounded bg-blue-600 px-1 py-0.5 font-sans text-[10px] font-semibold text-white'>
                                对比基准
                              </span>
                            ) : null}
                          </span>
                          <span className='font-sans text-[11px] font-normal text-muted-foreground'>
                            {activeTooltipComp.packQty}件装
                          </span>
                        </div>
                        <div className='mt-0.5 truncate text-[11px] text-muted-foreground'>
                          {activeTooltipComp.title}
                        </div>
                        <div className='mt-2 grid grid-cols-2 gap-1.5 border-t pt-2 tabular-nums'>
                          <div>
                            <span className='text-[10px] text-muted-foreground'>销售总价</span>
                            <div className='font-mono font-semibold'>
                              {fmtUsd(activeTooltipComp.price)}
                            </div>
                          </div>
                          <div>
                            <span className='text-[10px] text-muted-foreground'>单个价格</span>
                            <div className='font-mono font-semibold'>
                              {fmtUsd(activeTooltipComp.unitPrice, 3)}/件
                            </div>
                          </div>
                          <div>
                            <span className='text-[10px] text-muted-foreground'>ASIN 月销</span>
                            <div className='font-mono font-medium'>
                              {fmtInt(activeTooltipComp.asinSales)}
                            </div>
                          </div>
                          <div>
                            <span className='text-[10px] text-muted-foreground'>
                              折算({activePlan?.qty ?? 1}件)
                            </span>
                            <div className='font-mono font-medium'>
                              {fmtUsd(activeTooltipComp.valueScore)}
                            </div>
                          </div>
                        </div>
                      </>
                    ) : activeTooltipPlan ? (
                      <>
                        <div className='flex items-center gap-1.5 font-semibold text-foreground'>
                          <span
                            className='inline-block size-2.5 shrink-0 rotate-45'
                            style={{ backgroundColor: activeTooltipPlan.colorHex }}
                          />
                          <span className='truncate'>{activeTooltipPlan.name}</span>
                        </div>
                        <div className='mt-2 grid grid-cols-2 gap-1.5 border-t pt-2 tabular-nums'>
                          <div>
                            <span className='text-[10px] text-muted-foreground'>方案总价</span>
                            <div className='font-mono font-semibold'>
                              {fmtUsd(activeTooltipPlan.price)} ({activeTooltipPlan.qty}件)
                            </div>
                          </div>
                          <div>
                            <span className='text-[10px] text-muted-foreground'>单个价格</span>
                            <div className='font-mono font-semibold'>
                              {fmtUsd(activeTooltipPlan.price / activeTooltipPlan.qty, 3)}/件
                            </div>
                          </div>
                          <div>
                            <span className='text-[10px] text-muted-foreground'>净利率</span>
                            <div className='font-mono font-medium'>
                              {activeTooltipPlan.netMarginPct != null
                                ? `${activeTooltipPlan.netMarginPct.toFixed(1)}%`
                                : '未测算'}
                            </div>
                          </div>
                          <div>
                            <span className='text-[10px] text-muted-foreground'>胜率</span>
                            <div className='font-mono font-medium'>
                              {market
                                ? `${Math.round(evaluateValuePlan(activeTooltipPlan, market).winRate)}%`
                                : '暂无样本'}
                            </div>
                          </div>
                        </div>
                      </>
                    ) : null}
                  </div>
                ) : null}
              </div>
            ) : (
              <div className='py-6 text-center text-xs text-muted-foreground'>
                暂无已补全「销售数量」与售价的纳入竞品，补全后将自动生成双维定位图。
              </div>
            )
          ) : (
            /* 同规格折算价横向对比条形图 */
            (() => {
              const active = tableRows.filter((r) => r.comp.selected && r.valueScore != null);
              if (active.length === 0) {
                return (
                  <div className='py-6 text-center text-xs text-muted-foreground'>
                    暂无已补全「销售数量」的纳入竞品。
                  </div>
                );
              }
              const refPrice = activePlan?.price ?? 0;
              const maxVal =
                Math.max(refPrice * 1.15, ...active.map((r) => r.valueScore || 0)) * 1.05 || 1;
              const targetPct = Math.min(100, (refPrice / maxVal) * 100);

              return (
                <div className='space-y-1.5 pt-1'>
                  {active.map((r) => {
                    const pct = Math.min(100, ((r.valueScore || 0) / maxVal) * 100);
                    const isWin = activePlan ? (r.valueScore || 0) >= activePlan.price : true;
                    return (
                      <div
                        key={r.asin}
                        role='button'
                        tabIndex={0}
                        onClick={() => handleSelectAsinFromChart(r.asin)}
                        onKeyDown={(e) => {
                          if (e.key === 'Enter' || e.key === ' ') {
                            e.preventDefault();
                            handleSelectAsinFromChart(r.asin);
                          }
                        }}
                        className={cn(
                          'grid cursor-pointer grid-cols-12 items-center gap-2 rounded px-1 py-0.5 text-xs',
                          selectedAsin === r.asin ? 'bg-primary/10' : 'hover:bg-muted/40'
                        )}
                      >
                        <div className='col-span-4 flex items-center gap-1.5 truncate sm:col-span-3'>
                          <span className='font-mono font-medium'>{r.asin}</span>
                          {r.isPrimary ? (
                            <span className='shrink-0 rounded bg-slate-800 px-1 py-0.5 text-[10px] font-medium text-white dark:bg-slate-200 dark:text-slate-900'>
                              主款
                            </span>
                          ) : null}
                          {activeAsin === r.asin ? (
                            <span className='shrink-0 rounded bg-blue-600 px-1 py-0.5 text-[10px] font-semibold text-white'>
                              对比基准
                            </span>
                          ) : null}
                          <span className='hidden truncate text-muted-foreground sm:inline'>
                            ({r.packQty}件·{fmtUsd(r.price)})
                          </span>
                        </div>
                        <div className='relative col-span-5 h-5 rounded border bg-background sm:col-span-6'>
                          <div
                            className={cn(
                              'h-full rounded-l opacity-80',
                              isWin ? 'bg-emerald-500' : 'bg-rose-500'
                            )}
                            style={{ width: `${pct.toFixed(1)}%` }}
                          />
                          {activePlan ? (
                            <div
                              className='pointer-events-none absolute top-0 bottom-0 z-10 border-l-2 border-dashed border-foreground'
                              style={{ left: `${targetPct.toFixed(1)}%` }}
                            />
                          ) : null}
                        </div>
                        <div className='col-span-3 flex items-center justify-end gap-2 tabular-nums'>
                          <span className='font-mono font-semibold'>{fmtUsd(r.valueScore)}</span>
                          {r.diffVsPlan != null ? (
                            <span
                              className={cn(
                                'hidden text-[11px] md:inline',
                                isWin
                                  ? 'text-emerald-600 dark:text-emerald-400'
                                  : 'text-rose-600 dark:text-rose-400'
                              )}
                            >
                              {isWin
                                ? `便宜 ${fmtUsd(r.diffVsPlan)}`
                                : `贵 ${fmtUsd(Math.abs(r.diffVsPlan))}`}
                            </span>
                          ) : null}
                        </div>
                      </div>
                    );
                  })}
                  {activePlan ? (
                    <div className='grid grid-cols-12 items-center gap-2 pt-1 text-xs text-muted-foreground'>
                      <div className='col-span-4 sm:col-span-3' />
                      <div className='relative col-span-5 h-4 sm:col-span-6'>
                        <span
                          className='absolute -translate-x-1/2 font-mono whitespace-nowrap text-foreground'
                          style={{ left: `${targetPct.toFixed(1)}%` }}
                        >
                          ▲ {activePlan.name} {fmtUsd(activePlan.price)}
                        </span>
                      </div>
                      <div className='col-span-3 text-right'>按 {activePlan.qty} 件折算</div>
                    </div>
                  ) : null}
                </div>
              );
            })()
          )
        ) : null}
      </section>

      {/* 4. 竞品性价比明细表 */}
      <section className='overflow-hidden rounded-lg border bg-card'>
        <div className='flex flex-wrap items-center justify-between gap-2.5 border-b p-3'>
          <div className='flex flex-wrap items-center gap-2'>
            <div className='inline-flex items-center rounded-md border bg-muted/50 p-0.5 text-xs'>
              <Button
                type='button'
                variant={viewMode === 'core' ? 'secondary' : 'ghost'}
                size='xs'
                onClick={() => setViewMode('core')}
              >
                核心性价比
              </Button>
              <Button
                type='button'
                variant={viewMode === 'all' ? 'secondary' : 'ghost'}
                size='xs'
                onClick={() => setViewMode('all')}
              >
                全部字段
              </Button>
              <Button
                type='button'
                variant={viewMode === 'traffic' ? 'secondary' : 'ghost'}
                size='xs'
                onClick={() => setViewMode('traffic')}
              >
                流量与运营
              </Button>
            </div>

            <input
              type='text'
              aria-label='搜索竞品'
              placeholder='搜索 ASIN / 名称 / 规格 / 材质…'
              value={searchText}
              onChange={(e) => setSearchText(e.target.value)}
              className='w-48 rounded-md border bg-background px-2.5 py-1 text-xs text-foreground focus:border-primary focus:outline-none'
            />

            <select
              aria-label='排序方式'
              value={sortBy}
              onChange={(e) => setSortBy(e.target.value as SortKey)}
              className='rounded-md border bg-background px-2 py-1 text-xs text-foreground focus:border-primary focus:outline-none'
            >
              <option value='value_desc'>折算价：高 → 低</option>
              <option value='value_asc'>折算价：低 → 高</option>
              <option value='price_asc'>销售总价：低 → 高</option>
              <option value='price_desc'>销售总价：高 → 低</option>
              <option value='unit_asc'>单个价格：低 → 高</option>
              <option value='unit_desc'>单个价格：高 → 低</option>
              <option value='asinSales_desc'>ASIN 销量：高 → 低</option>
              <option value='asinSales_asc'>ASIN 销量：低 → 高</option>
              <option value='totalSales_desc'>总销量：高 → 低</option>
              <option value='totalSales_asc'>总销量：低 → 高</option>
            </select>
          </div>

          <div className='flex flex-wrap items-center gap-1.5'>
            <Button
              type='button'
              variant='outline'
              size='xs'
              disabled={isSavingMetrics || isAutoExtracting || allComputedRows.length === 0}
              onClick={() => void handleAutoExtractFromTitles()}
            >
              <Icons.sparkles className='size-3.5 text-amber-500' />
              {isAutoExtracting ? '识别中…' : isSavingMetrics ? '保存中…' : '智能识别待补属性'}
            </Button>
            <input
              ref={csvInputRef}
              type='file'
              aria-label='导入性价比 CSV 文件'
              accept='.csv,text/csv'
              className='hidden'
              onChange={(e) => void handleImportCsvFile(e)}
            />
            <Button
              type='button'
              variant='outline'
              size='xs'
              disabled={isSavingMetrics || isAutoExtracting || allComputedRows.length === 0}
              onClick={() => csvInputRef.current?.click()}
            >
              <Icons.upload className='size-3.5' />
              导入 CSV
            </Button>
            <Button
              type='button'
              variant='outline'
              size='xs'
              disabled={tableRows.length === 0}
              onClick={handleExportCsv}
            >
              <Icons.download className='size-3.5' />
              导出 21 列 CSV
            </Button>
          </div>
        </div>

        {tableNotice ? (
          <div
            role='status'
            className='flex items-center justify-between gap-2 border-b border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-800 dark:text-emerald-200'
          >
            <span>{tableNotice}</span>
            <Button type='button' variant='ghost' size='xs' onClick={() => setTableNotice('')}>
              关闭
            </Button>
          </div>
        ) : null}
        {tableError ? (
          <div
            id={tableErrorId}
            role='alert'
            className='flex items-center justify-between gap-2 border-b border-destructive/35 bg-destructive/10 px-3 py-2 text-xs text-destructive'
          >
            <span>{tableError}</span>
            <Button
              type='button'
              variant='ghost'
              size='xs'
              onClick={() => {
                setTableError('');
                setCellErrors({});
              }}
            >
              关闭
            </Button>
          </div>
        ) : null}

        <div className='flex flex-wrap items-center gap-x-3 gap-y-1 border-b bg-muted/20 px-3 py-1.5 text-[11px] text-muted-foreground'>
          <span>字段来源：</span>
          <span className='inline-flex items-center gap-1'>
            <span className='rounded bg-blue-500/12 px-1 py-px text-[10px] font-medium text-blue-700 dark:text-blue-300'>
              人工
            </span>
            <span>手动填写 / 覆盖</span>
          </span>
          <span className='inline-flex items-center gap-1'>
            <span className='rounded bg-amber-500/15 px-1 py-px text-[10px] font-medium text-amber-700 dark:text-amber-300'>
              自动
            </span>
            <span>标题自动识别</span>
          </span>
          <span className='inline-flex items-center gap-1'>
            <span className='rounded bg-cyan-500/12 px-1 py-px text-[10px] font-medium text-cyan-700 dark:text-cyan-300'>
              导入
            </span>
            <span>CSV 导入</span>
          </span>
          <span className='inline-flex items-center gap-1'>
            <span className='rounded bg-muted px-1 py-px text-[10px] font-medium text-muted-foreground'>
              采集
            </span>
            <span>商品默认抓取价</span>
          </span>
        </div>

        <p role='status' className='sr-only'>
          {sortStatus}
        </p>
        <div
          tabIndex={0}
          role='region'
          aria-label='竞品性价比分析表'
          className='max-h-[520px] overflow-auto'
        >
          <table className='w-full min-w-[820px] border-separate border-spacing-0 text-left text-xs'>
            <thead className='sticky top-0 z-20 bg-muted text-muted-foreground'>
              <tr>
                <th scope='col' className='w-11 border-b px-2 py-2 text-center font-medium'>
                  纳入
                </th>
                <th
                  scope='col'
                  className='sticky left-0 z-30 min-w-[260px] border-r border-b bg-muted px-2.5 py-2 font-medium'
                >
                  商品 / ASIN
                </th>
                {showCoreCols ? (
                  <>
                    <th scope='col' className='min-w-[90px] border-b px-2 py-2 font-medium'>
                      规格
                    </th>
                    <th scope='col' className='min-w-[100px] border-b px-2 py-2 font-medium'>
                      材质
                    </th>
                    <th
                      scope='col'
                      className='min-w-[74px] border-b px-2 py-2 text-right font-medium'
                    >
                      销售数量
                    </th>
                    <th
                      scope='col'
                      aria-sort={getColumnAriaSort('price')}
                      className='min-w-[88px] border-b p-0 text-right font-semibold text-foreground'
                    >
                      {/* ui-guard-ignore: sortable table column header trigger */}
                      <button
                        type='button'
                        onClick={() => handleToggleColumnSort('price', '销售总价', 'asc')}
                        className='inline-flex min-h-8 w-full items-center justify-end gap-1 px-2 py-2 font-semibold text-foreground hover:underline focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-ring'
                      >
                        <span>销售总价</span>
                        <span aria-hidden='true' className='text-muted-foreground'>
                          {getColumnSortIndicator('price')}
                        </span>
                      </button>
                    </th>
                    <th
                      scope='col'
                      aria-sort={getColumnAriaSort('unit')}
                      className='min-w-[88px] border-b p-0 text-right font-semibold text-foreground'
                    >
                      {/* ui-guard-ignore: sortable table column header trigger */}
                      <button
                        type='button'
                        onClick={() => handleToggleColumnSort('unit', '单个价格', 'asc')}
                        className='inline-flex min-h-8 w-full items-center justify-end gap-1 px-2.5 py-2 font-semibold text-foreground hover:underline focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-ring'
                      >
                        <span>单个价格</span>
                        <span aria-hidden='true' className='text-muted-foreground'>
                          {getColumnSortIndicator('unit')}
                        </span>
                      </button>
                    </th>
                    <th
                      scope='col'
                      aria-sort={getColumnAriaSort('value')}
                      className='min-w-[112px] border-b p-0 text-right font-semibold text-foreground'
                    >
                      {/* ui-guard-ignore: sortable table column header trigger */}
                      <button
                        type='button'
                        onClick={() => handleToggleColumnSort('value', '折算价', 'desc')}
                        className='inline-flex min-h-8 w-full items-center justify-end gap-1 px-2.5 py-2 font-semibold text-foreground hover:underline focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-ring'
                      >
                        <span>折算价{activePlan ? `(${activePlan.qty}件)` : ''}</span>
                        <span aria-hidden='true' className='text-muted-foreground'>
                          {getColumnSortIndicator('value')}
                        </span>
                      </button>
                    </th>
                    <th
                      scope='col'
                      className='min-w-[84px] border-b px-2.5 py-2 text-right font-medium'
                    >
                      对比差价
                    </th>
                  </>
                ) : null}
                {showOpsCols ? (
                  <>
                    <th
                      scope='col'
                      aria-sort={getColumnAriaSort('totalSales')}
                      className='min-w-[84px] border-b p-0 text-right font-medium'
                    >
                      {/* ui-guard-ignore: sortable table column header trigger */}
                      <button
                        type='button'
                        onClick={() => handleToggleColumnSort('totalSales', '总销量', 'desc')}
                        className='inline-flex min-h-8 w-full items-center justify-end gap-1 px-2.5 py-2 font-medium text-foreground hover:underline focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-ring'
                      >
                        <span>总销量</span>
                        <span aria-hidden='true' className='text-muted-foreground'>
                          {getColumnSortIndicator('totalSales')}
                        </span>
                      </button>
                    </th>
                    <th
                      scope='col'
                      aria-sort={getColumnAriaSort('asinSales')}
                      className='min-w-[92px] border-b p-0 text-right font-medium'
                    >
                      {/* ui-guard-ignore: sortable table column header trigger */}
                      <button
                        type='button'
                        onClick={() => handleToggleColumnSort('asinSales', 'ASIN 销量', 'desc')}
                        className='inline-flex min-h-8 w-full items-center justify-end gap-1 px-2.5 py-2 font-medium text-foreground hover:underline focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-ring'
                      >
                        <span>ASIN销量</span>
                        <span aria-hidden='true' className='text-muted-foreground'>
                          {getColumnSortIndicator('asinSales')}
                        </span>
                      </button>
                    </th>
                    <th
                      scope='col'
                      className='min-w-[60px] border-b px-2.5 py-2 text-right font-medium'
                    >
                      FBA
                    </th>
                    <th
                      scope='col'
                      className='min-w-[50px] border-b px-2.5 py-2 text-right font-medium'
                    >
                      变体
                    </th>
                    <th scope='col' className='min-w-[90px] border-b px-2.5 py-2 font-medium'>
                      上架日期
                    </th>
                    <th
                      scope='col'
                      className='min-w-[76px] border-b px-2.5 py-2 text-right font-medium'
                    >
                      全部流量词
                    </th>
                    <th
                      scope='col'
                      className='min-w-[76px] border-b px-2.5 py-2 text-right font-medium'
                    >
                      自然搜索词
                    </th>
                    <th
                      scope='col'
                      className='min-w-[76px] border-b px-2.5 py-2 text-right font-medium'
                    >
                      广告流量词
                    </th>
                    <th
                      scope='col'
                      className='min-w-[76px] border-b px-2.5 py-2 text-right font-medium'
                    >
                      搜索推荐词
                    </th>
                  </>
                ) : (
                  <>
                    <th
                      scope='col'
                      className='min-w-[80px] border-b px-2.5 py-2 text-right font-medium'
                    >
                      ASIN销量
                    </th>
                    <th
                      scope='col'
                      className='min-w-[60px] border-b px-2.5 py-2 text-right font-medium'
                    >
                      FBA
                    </th>
                    <th scope='col' className='min-w-[90px] border-b px-2.5 py-2 font-medium'>
                      上架日期
                    </th>
                  </>
                )}
              </tr>
            </thead>
            <tbody className='divide-y'>
              {tableRows.length === 0 ? (
                <tr>
                  <td colSpan={18} className='px-4 py-8 text-center text-xs text-muted-foreground'>
                    {allComputedRows.length === 0
                      ? '当前调研尚未添加商品，请先添加竞品 ASIN。'
                      : '当前筛选条件下暂无匹配商品。'}
                  </td>
                </tr>
              ) : (
                tableRows.map((row) => {
                  const isSel = selectedAsin === row.asin;
                  const isBenchmark = Boolean(activeAsin && row.asin === activeAsin);
                  const isWin = row.diffVsPlan != null && row.diffVsPlan >= 0;
                  const roleBadgeClass = row.isPrimary
                    ? 'bg-slate-800 text-white dark:bg-slate-200 dark:text-slate-900 font-medium'
                    : row.roleLabel === '同父体子体'
                      ? 'border border-purple-200 bg-purple-50 text-purple-700 dark:border-purple-800 dark:bg-purple-950/50 dark:text-purple-200'
                      : 'bg-muted text-muted-foreground';
                  return (
                    <tr
                      key={row.asin}
                      ref={(el) => {
                        rowRefs.current[row.asin] = el;
                      }}
                      onClick={(e) => {
                        if ((e.target as HTMLElement).closest('input,button,a,label')) return;
                        setSelectedAsin((prev) => (prev === row.asin ? null : row.asin));
                      }}
                      className={cn(
                        'cursor-pointer transition-colors hover:bg-muted/30',
                        !row.comp.selected && 'opacity-55',
                        isBenchmark &&
                          !isSel &&
                          'bg-blue-50/70 hover:bg-blue-50 dark:bg-blue-950/35 dark:hover:bg-blue-950/50',
                        isSel && 'bg-primary/[0.08]'
                      )}
                    >
                      <td className='border-b p-0 text-center align-middle'>
                        <label
                          className={cn(
                            'inline-flex min-h-11 min-w-11 items-center justify-center',
                            isUpdatingCompetitor ? 'cursor-not-allowed' : 'cursor-pointer'
                          )}
                        >
                          <input
                            type='checkbox'
                            className='cursor-pointer disabled:cursor-not-allowed disabled:opacity-50'
                            aria-label={`纳入性价比分析 ${row.asin}`}
                            checked={row.comp.selected}
                            disabled={isUpdatingCompetitor}
                            onChange={(e) =>
                              void onToggleCompetitorSelected(
                                row.asin,
                                row.comp.role,
                                e.target.checked
                              )
                            }
                          />
                        </label>
                      </td>
                      <th
                        scope='row'
                        className={cn(
                          'sticky left-0 z-10 border-r border-b px-2.5 py-2 text-left align-top font-normal',
                          isSel
                            ? 'bg-accent'
                            : isBenchmark
                              ? 'bg-blue-50 dark:bg-blue-950'
                              : 'bg-card'
                        )}
                      >
                        <div className='flex items-start gap-2'>
                          <ProductImagePreview
                            asin={row.asin}
                            imageUrl={row.comp.product.imageUrl}
                            title={row.title}
                            size={44}
                            className='size-[44px] rounded-md p-0.5'
                            triggerClassName='rounded-md'
                            placeholderClassName='size-[44px] rounded-md'
                            fallbackIconClassName='size-3.5'
                          />
                          <div className='min-w-0 flex-1 space-y-0.5'>
                            <div className='flex flex-wrap items-center gap-1.5 font-mono font-medium'>
                              <span>{row.asin}</span>
                              <AsinTools asin={row.asin} marketplace={marketplace} />
                              <SellerRegionBadge
                                sellerRegion={row.comp.product.sellerRegion}
                                sellerName={row.comp.product.sellerName}
                              />
                              <span
                                className={cn(
                                  'rounded px-1.5 py-0.5 font-sans text-[10px]',
                                  roleBadgeClass
                                )}
                              >
                                {row.roleLabel}
                              </span>
                              {isBenchmark ? (
                                <span className='rounded bg-blue-600 px-1.5 py-0.5 font-sans text-[10px] font-semibold text-white'>
                                  对比基准
                                </span>
                              ) : null}
                            </div>
                            <div
                              className='max-w-[190px] truncate text-[11px] text-muted-foreground'
                              title={row.title}
                            >
                              {row.title}
                            </div>
                          </div>
                        </div>
                      </th>

                      {showCoreCols ? (
                        <>
                          {(() => {
                            const specKey = `${row.asin}:spec`;
                            const matKey = `${row.asin}:material`;
                            const qtyKey = `${row.asin}:qty`;
                            const priceKey = `${row.asin}:price`;
                            const specVal = specKey in cellDrafts ? cellDrafts[specKey] : row.spec;
                            const matVal = matKey in cellDrafts ? cellDrafts[matKey] : row.material;
                            const qtyVal =
                              qtyKey in cellDrafts
                                ? cellDrafts[qtyKey]
                                : row.packQty != null
                                  ? String(row.packQty)
                                  : '';
                            const priceVal =
                              priceKey in cellDrafts
                                ? cellDrafts[priceKey]
                                : row.price != null
                                  ? row.price.toFixed(2)
                                  : '';
                            const specSourceKind = row.spec
                              ? normalizeCellSourceKind(row.specSource)
                              : null;
                            const matSourceKind = row.material
                              ? normalizeCellSourceKind(row.materialSource)
                              : null;
                            const qtySourceKind = row.hasQty
                              ? normalizeCellSourceKind(row.packQtySource)
                              : null;
                            const priceSourceKind: CellSourceKind | null =
                              row.price != null
                                ? row.hasPriceOverride
                                  ? 'price_override'
                                  : 'price_auto'
                                : null;
                            return (
                              <>
                                <td className='border-b px-1.5 py-1.5 align-middle'>
                                  <input
                                    type='text'
                                    aria-label={`${row.asin} 规格`}
                                    aria-invalid={cellErrors[specKey] ? 'true' : 'false'}
                                    aria-describedby={
                                      cellErrors[specKey] && tableError ? tableErrorId : undefined
                                    }
                                    value={specVal}
                                    disabled={Boolean(savingCells[specKey])}
                                    placeholder='待填'
                                    onChange={(e) => handleCellDraftChange(specKey, e.target.value)}
                                    onBlur={(e) =>
                                      void handleSaveSingleCell(row, 'spec', e.target.value)
                                    }
                                    onKeyDown={(e) => {
                                      if (e.key === 'Enter') e.currentTarget.blur();
                                      if (e.key === 'Escape') {
                                        handleCancelCellDraft(specKey);
                                        e.currentTarget.blur();
                                      }
                                    }}
                                    className={cn(
                                      'w-full rounded border bg-transparent px-1.5 py-1 text-xs hover:border-border focus:border-primary focus:bg-background focus:outline-none disabled:opacity-60',
                                      cellErrors[specKey]
                                        ? 'border-destructive bg-destructive/5'
                                        : 'border-transparent'
                                    )}
                                  />
                                  {renderCellSourceTag(specSourceKind, 'left')}
                                </td>
                                <td className='border-b px-1.5 py-1.5 align-middle'>
                                  <input
                                    type='text'
                                    aria-label={`${row.asin} 材质`}
                                    aria-invalid={cellErrors[matKey] ? 'true' : 'false'}
                                    aria-describedby={
                                      cellErrors[matKey] && tableError ? tableErrorId : undefined
                                    }
                                    value={matVal}
                                    disabled={Boolean(savingCells[matKey])}
                                    placeholder='待填'
                                    onChange={(e) => handleCellDraftChange(matKey, e.target.value)}
                                    onBlur={(e) =>
                                      void handleSaveSingleCell(row, 'material', e.target.value)
                                    }
                                    onKeyDown={(e) => {
                                      if (e.key === 'Enter') e.currentTarget.blur();
                                      if (e.key === 'Escape') {
                                        handleCancelCellDraft(matKey);
                                        e.currentTarget.blur();
                                      }
                                    }}
                                    className={cn(
                                      'w-full rounded border bg-transparent px-1.5 py-1 text-xs hover:border-border focus:border-primary focus:bg-background focus:outline-none disabled:opacity-60',
                                      cellErrors[matKey]
                                        ? 'border-destructive bg-destructive/5'
                                        : 'border-transparent'
                                    )}
                                  />
                                  {renderCellSourceTag(matSourceKind, 'left')}
                                </td>
                                <td className='border-b px-1.5 py-1.5 align-middle'>
                                  <input
                                    type='number'
                                    min={1}
                                    step={1}
                                    aria-label={`${row.asin} 销售数量`}
                                    aria-invalid={cellErrors[qtyKey] ? 'true' : 'false'}
                                    aria-describedby={
                                      cellErrors[qtyKey] && tableError ? tableErrorId : undefined
                                    }
                                    value={qtyVal}
                                    disabled={Boolean(savingCells[qtyKey])}
                                    placeholder='待填'
                                    onChange={(e) => handleCellDraftChange(qtyKey, e.target.value)}
                                    onBlur={(e) =>
                                      void handleSaveSingleCell(row, 'qty', e.target.value)
                                    }
                                    onKeyDown={(e) => {
                                      if (e.key === 'Enter') e.currentTarget.blur();
                                      if (e.key === 'Escape') {
                                        handleCancelCellDraft(qtyKey);
                                        e.currentTarget.blur();
                                      }
                                    }}
                                    className={cn(
                                      'w-full rounded border bg-transparent px-1.5 py-1 text-right font-mono text-xs tabular-nums hover:border-border focus:border-primary focus:bg-background focus:outline-none disabled:opacity-60',
                                      cellErrors[qtyKey]
                                        ? 'border-destructive bg-destructive/5'
                                        : row.hasQty
                                          ? 'border-transparent'
                                          : 'border-amber-500/50 bg-amber-500/5'
                                    )}
                                  />
                                  {renderCellSourceTag(qtySourceKind, 'right')}
                                </td>
                                <td className='border-b px-1.5 py-1.5 align-middle'>
                                  <input
                                    type='number'
                                    min={0}
                                    step={0.01}
                                    aria-label={`${row.asin} 销售总价`}
                                    aria-invalid={cellErrors[priceKey] ? 'true' : 'false'}
                                    aria-describedby={
                                      cellErrors[priceKey] && tableError ? tableErrorId : undefined
                                    }
                                    value={priceVal}
                                    disabled={Boolean(savingCells[priceKey])}
                                    placeholder='待填'
                                    onChange={(e) =>
                                      handleCellDraftChange(priceKey, e.target.value)
                                    }
                                    onBlur={(e) =>
                                      void handleSaveSingleCell(row, 'price', e.target.value)
                                    }
                                    onKeyDown={(e) => {
                                      if (e.key === 'Enter') e.currentTarget.blur();
                                      if (e.key === 'Escape') {
                                        handleCancelCellDraft(priceKey);
                                        e.currentTarget.blur();
                                      }
                                    }}
                                    className={cn(
                                      'w-full rounded border bg-transparent px-1.5 py-1 text-right font-mono text-xs font-medium tabular-nums hover:border-border focus:border-primary focus:bg-background focus:outline-none disabled:opacity-60',
                                      cellErrors[priceKey]
                                        ? 'border-destructive bg-destructive/5'
                                        : 'border-transparent'
                                    )}
                                  />
                                  {renderCellSourceTag(priceSourceKind, 'right')}
                                </td>
                              </>
                            );
                          })()}
                          <td className='border-b px-2.5 py-2 text-right align-middle font-mono font-medium tabular-nums'>
                            {fmtUsd(row.unitPrice, 3)}
                          </td>
                          <td className='border-b px-2.5 py-2 text-right align-middle font-mono font-semibold tabular-nums'>
                            {fmtUsd(row.valueScore, 2)}
                          </td>
                          <td className='border-b px-2.5 py-2 text-right align-middle whitespace-nowrap'>
                            {!row.hasQty ? (
                              <span className='inline-flex rounded bg-amber-500/15 px-1.5 py-0.5 text-[11px] text-amber-700 dark:text-amber-300'>
                                待补数量
                              </span>
                            ) : row.diffVsPlan != null ? (
                              <span
                                className={cn(
                                  'inline-flex rounded px-1.5 py-0.5 font-mono text-xs tabular-nums',
                                  isWin
                                    ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                                    : 'bg-rose-500/15 text-rose-700 dark:text-rose-300'
                                )}
                              >
                                {isWin ? '+' : ''}
                                {fmtUsd(row.diffVsPlan, 2)}
                              </span>
                            ) : (
                              '—'
                            )}
                          </td>
                        </>
                      ) : null}

                      {(() => {
                        const renderNumericCell = (
                          field:
                            | 'totalSales'
                            | 'fbaFee'
                            | 'variationCount'
                            | 'allTrafficKeywords'
                            | 'organicKeywords'
                            | 'adKeywords'
                            | 'recommendedKeywords',
                          label: string,
                          displayValue: string,
                          options?: {
                            inputMode?: 'numeric' | 'decimal';
                            placeholder?: string;
                            muted?: boolean;
                          }
                        ) => {
                          const cellKey = `${row.asin}:${field}`;
                          const val = cellKey in cellDrafts ? cellDrafts[cellKey] : displayValue;
                          return (
                            <td className='border-b px-1.5 py-1.5 align-middle'>
                              <input
                                type='text'
                                inputMode={options?.inputMode ?? 'numeric'}
                                enterKeyHint='done'
                                autoComplete='off'
                                spellCheck={false}
                                aria-label={`${row.asin} ${label}`}
                                aria-invalid={cellErrors[cellKey] ? 'true' : 'false'}
                                aria-describedby={
                                  cellErrors[cellKey] && tableError ? tableErrorId : undefined
                                }
                                value={val}
                                disabled={Boolean(savingCells[cellKey])}
                                placeholder={options?.placeholder ?? '—'}
                                onChange={(e) => handleCellDraftChange(cellKey, e.target.value)}
                                onBlur={(e) =>
                                  void handleSaveSingleCell(row, field, e.target.value)
                                }
                                onKeyDown={(e) => {
                                  if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                                    e.currentTarget.blur();
                                  }
                                  if (e.key === 'Escape') {
                                    handleCancelCellDraft(cellKey);
                                    e.currentTarget.blur();
                                  }
                                }}
                                className={cn(
                                  'w-full rounded border bg-transparent px-1.5 py-1 text-right font-mono text-xs tabular-nums placeholder:text-muted-foreground/60 hover:border-border focus:border-primary focus:bg-background focus-visible:outline-2 focus-visible:outline-offset-[-1px] focus-visible:outline-ring disabled:opacity-60',
                                  options?.muted && 'text-muted-foreground focus:text-foreground',
                                  cellErrors[cellKey]
                                    ? 'border-destructive bg-destructive/5'
                                    : 'border-transparent'
                                )}
                              />
                            </td>
                          );
                        };

                        if (showOpsCols) {
                          return (
                            <>
                              {renderNumericCell(
                                'totalSales',
                                '总销量',
                                row.totalSales != null ? String(Math.round(row.totalSales)) : ''
                              )}
                              <td className='border-b px-2.5 py-2 text-right align-middle font-mono font-medium tabular-nums'>
                                {fmtInt(row.asinSales)}
                              </td>
                              {renderNumericCell(
                                'fbaFee',
                                'FBA 费用',
                                row.fbaFee != null ? row.fbaFee.toFixed(2) : '',
                                { inputMode: 'decimal' }
                              )}
                              {renderNumericCell(
                                'variationCount',
                                '变体数',
                                row.variationCount != null ? String(row.variationCount) : ''
                              )}
                              <td className='border-b px-2.5 py-2 align-middle font-mono whitespace-nowrap text-muted-foreground tabular-nums'>
                                {row.launchDate || '—'}
                              </td>
                              {renderNumericCell(
                                'allTrafficKeywords',
                                '全部流量词',
                                row.allTrafficKeywords != null ? String(row.allTrafficKeywords) : ''
                              )}
                              {renderNumericCell(
                                'organicKeywords',
                                '自然搜索词',
                                row.organicKeywords != null ? String(row.organicKeywords) : ''
                              )}
                              {renderNumericCell(
                                'adKeywords',
                                '广告流量词',
                                row.adKeywords != null ? String(row.adKeywords) : ''
                              )}
                              {renderNumericCell(
                                'recommendedKeywords',
                                '搜索推荐词',
                                row.recommendedKeywords != null
                                  ? String(row.recommendedKeywords)
                                  : '',
                                { muted: true }
                              )}
                            </>
                          );
                        }

                        return (
                          <>
                            <td className='border-b px-2.5 py-2 text-right align-middle font-mono font-medium tabular-nums'>
                              {fmtInt(row.asinSales)}
                            </td>
                            {renderNumericCell(
                              'fbaFee',
                              'FBA 费用',
                              row.fbaFee != null ? row.fbaFee.toFixed(2) : '',
                              { inputMode: 'decimal', muted: true }
                            )}
                            <td className='border-b px-2.5 py-2 align-middle font-mono whitespace-nowrap text-muted-foreground tabular-nums'>
                              {row.launchDate || '—'}
                            </td>
                          </>
                        );
                      })()}
                    </tr>
                  );
                })
              )}
            </tbody>
          </table>
        </div>
      </section>
    </div>
  );
}
