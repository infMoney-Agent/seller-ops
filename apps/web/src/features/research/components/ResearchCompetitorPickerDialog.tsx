'use client';

import { useCallback, useEffect, useId, useMemo, useRef, useState, type ReactNode } from 'react';
import { Icons } from '@/components/icons';
import { normalizeAsinSearchPaste } from '@/lib/asin';
import { cn } from '@/lib/utils';
import { useScreeningQuery } from '@/features/screening/queries';
import type { Product, ReviewCategory, ReviewWorkspace } from '@/features/screening/types';
import ReviewCategoryTree from '@/features/screening/components/ReviewCategoryTree';
import ReviewProductCard from '@/features/screening/components/ReviewProductCard';
import { Button, FamilyToggleButton } from '@/features/screening/components/shared';
import type { BatchCompetitorItemInput } from '../service';
import { ROLE_LABELS, type CompetitorItem, type CompetitorRole } from '../types';

const MAX_COMPETITORS = 50;

const ROLE_ORDER: CompetitorRole[] = [
  'ROLE_DIRECT',
  'ROLE_BENCHMARK',
  'ROLE_BUDGET',
  'ROLE_OTHER',
  'ROLE_SIBLING'
];

const SALES_MIN_OPTIONS = [
  { value: '', label: '销量不限' },
  { value: '100', label: '子体月销 ≥ 100' },
  { value: '300', label: '子体月销 ≥ 300' },
  { value: '500', label: '子体月销 ≥ 500' },
  { value: '1000', label: '子体月销 ≥ 1,000' }
];

const REVIEW_STATUS_OPTIONS = [
  { value: '', label: '全部状态（不含已排除）' },
  { value: 'kept', label: '仅已保留' },
  { value: 'pending', label: '仅待复核' },
  { value: 'unsure', label: '仅待定' }
];

interface SelectedCompetitorDraft {
  asin: string;
  role: CompetitorRole;
  selected: boolean;
}

export interface ResearchCompetitorPickerDialogProps {
  open: boolean;
  marketplace: string;
  targetAsin: string;
  targetParentAsin?: string;
  targetCategoryPath?: string[];
  combined?: boolean;
  existingCompetitors: CompetitorItem[];
  submitting: boolean;
  onClose: () => void;
  onConfirm: (items: BatchCompetitorItemInput[]) => Promise<void>;
}

export default function ResearchCompetitorPickerDialog({
  open,
  marketplace,
  targetAsin,
  targetParentAsin,
  targetCategoryPath,
  combined,
  existingCompetitors,
  submitting,
  onClose,
  onConfirm
}: ResearchCompetitorPickerDialogProps) {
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
    if (submitting) return;
    onClose();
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
        if (open) onClose();
      }}
      className={cn(
        'm-auto h-[88dvh] max-h-[88dvh] w-[min(96vw,76rem)] max-w-6xl flex-col overflow-hidden rounded-xl border bg-background p-0 text-foreground shadow-2xl',
        'overscroll-contain backdrop:overflow-hidden backdrop:overscroll-contain backdrop:bg-black/50',
        'open:flex'
      )}
    >
      <header className='flex shrink-0 items-center justify-between gap-3 border-b px-5 py-3.5'>
        <div className='min-w-0'>
          <h2 id={titleId} className='text-base font-semibold'>
            从商品库挑选竞品
          </h2>
          <p className='mt-0.5 text-xs text-muted-foreground'>
            复用初筛类目树与商品卡片，按子体月销降序浏览未排除商品并批量关联至{' '}
            <span className='font-mono font-medium text-foreground'>{targetAsin}</span>
          </p>
        </div>
        <Button
          type='button'
          variant='ghost'
          size='icon'
          aria-label='关闭竞品挑选窗口'
          disabled={submitting}
          onClick={handleRequestClose}
          className='text-muted-foreground hover:text-foreground'
        >
          <Icons.close className='size-4' />
        </Button>
      </header>

      {open ? (
        marketplace.toUpperCase() !== 'US' ? (
          <div className='flex flex-1 flex-col items-center justify-center gap-3 p-8 text-center'>
            <p className='text-sm font-medium'>
              当前初筛商品库仅包含美国站（US）数据，{marketplace} 站点暂不支持从商品库挑选。
            </p>
            <p className='text-xs text-muted-foreground'>
              请返回竞品对比表，通过手动输入竞品 ASIN 或导入表格添加竞品。
            </p>
            <Button variant='outline' onClick={handleRequestClose}>
              返回
            </Button>
          </div>
        ) : (
          <CompetitorPickerContent
            targetAsin={targetAsin}
            targetParentAsin={targetParentAsin}
            targetCategoryPath={targetCategoryPath}
            combined={combined}
            existingCompetitors={existingCompetitors}
            submitting={submitting}
            onClose={handleRequestClose}
            onConfirm={onConfirm}
          />
        )
      ) : null}
    </dialog>
  );
}

function CompetitorPickerContent({
  targetAsin,
  targetParentAsin,
  targetCategoryPath,
  combined,
  existingCompetitors,
  submitting,
  onClose,
  onConfirm
}: {
  targetAsin: string;
  targetParentAsin?: string;
  targetCategoryPath?: string[];
  combined?: boolean;
  existingCompetitors: CompetitorItem[];
  submitting: boolean;
  onClose: () => void;
  onConfirm: (items: BatchCompetitorItemInput[]) => Promise<void>;
}) {
  const initialPath = useMemo(
    () => (targetCategoryPath && targetCategoryPath.length > 0 ? [...targetCategoryPath] : []),
    [targetCategoryPath]
  );

  const [categoryPath, setCategoryPath] = useState<string[]>(initialPath);
  const [searchInput, setSearchInput] = useState('');
  const [debouncedQuery, setDebouncedQuery] = useState('');
  const [reviewStatus, setReviewStatus] = useState('');
  const [childSalesMin, setChildSalesMin] = useState('');
  const [memberPage, setMemberPage] = useState(1);

  const [defaultRole, setDefaultRole] = useState<CompetitorRole>('ROLE_DIRECT');
  const [defaultIncludeAvg, setDefaultIncludeAvg] = useState(true);
  const [draftMap, setDraftMap] = useState<Record<string, SelectedCompetitorDraft>>({});
  const [submitError, setSubmitError] = useState('');

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebouncedQuery(searchInput.trim());
      setMemberPage(1);
    }, 300);
    return () => window.clearTimeout(timer);
  }, [searchInput]);

  const existingRoleByAsin = useMemo(() => {
    const map = new Map<string, CompetitorRole>();
    for (const c of existingCompetitors) {
      map.set(c.product.asin.toUpperCase(), c.role);
    }
    return map;
  }, [existingCompetitors]);

  const remainingCapacity = Math.max(
    0,
    combined ? MAX_COMPETITORS : MAX_COMPETITORS - existingCompetitors.length
  );
  const selectedDrafts = useMemo(() => Object.values(draftMap), [draftMap]);

  const baseParams = useMemo(() => {
    const params = new URLSearchParams();
    params.set('browse_mode', 'catalog');
    if (debouncedQuery) params.set('q', debouncedQuery);
    if (reviewStatus) params.set('review_status', reviewStatus);
    if (childSalesMin) params.set('child_sales_min', childSalesMin);
    return params;
  }, [debouncedQuery, reviewStatus, childSalesMin]);

  const workspaceParams = useMemo(() => {
    const params = new URLSearchParams(baseParams);
    params.set('member_page', String(memberPage));
    params.set('include_family_items', '0');
    if (categoryPath.length > 0) {
      params.set('category_path', JSON.stringify(categoryPath));
    }
    return params;
  }, [baseParams, memberPage, categoryPath]);

  const categoryQueryString = baseParams.toString();
  const workspaceQueryString = workspaceParams.toString();

  const categories = useScreeningQuery<{ items: ReviewCategory[] }>(
    '/review-categories?' + categoryQueryString
  );
  const workspace = useScreeningQuery<ReviewWorkspace>('/review-workspace?' + workspaceQueryString);
  const data = workspace.data;
  const items = data?.items || [];

  // 若目标类目叶节点因无未排除商品而不在类目树中，自动回退到最近存在的上级类目
  const didFallbackInitialRef = useRef(false);
  useEffect(() => {
    if (
      didFallbackInitialRef.current ||
      !categories.data?.items.length ||
      initialPath.length === 0
    ) {
      return;
    }
    didFallbackInitialRef.current = true;
    const hasPath = (nodes: ReviewCategory[], target: string[]): boolean => {
      const targetKey = JSON.stringify(target);
      return nodes.some(
        (node) => JSON.stringify(node.path) === targetKey || hasPath(node.children, target)
      );
    };
    if (hasPath(categories.data.items, initialPath)) return;
    for (let len = initialPath.length - 1; len >= 1; len--) {
      const ancestor = initialPath.slice(0, len);
      if (hasPath(categories.data.items, ancestor)) {
        setCategoryPath(ancestor);
        return;
      }
    }
    setCategoryPath([]);
  }, [categories.data, initialPath]);

  const selectCategory = useCallback((path: string[]) => {
    setCategoryPath(path);
    setMemberPage(1);
  }, []);

  const isSameParent = useCallback(
    (p: Product) =>
      Boolean(
        targetParentAsin &&
        p.parent_asin &&
        p.parent_asin.toUpperCase() === targetParentAsin.toUpperCase()
      ),
    [targetParentAsin]
  );

  const toggleProduct = useCallback(
    (p: Product, checked: boolean) => {
      const asin = p.asin.toUpperCase();
      if (asin === targetAsin.toUpperCase() || existingRoleByAsin.has(asin)) return;
      setSubmitError('');
      setDraftMap((prev) => {
        if (!checked) {
          if (!prev[asin]) return prev;
          const next = { ...prev };
          delete next[asin];
          return next;
        }
        if (prev[asin]) return prev;
        if (Object.keys(prev).length >= remainingCapacity) {
          setSubmitError(
            `当前已有 ${existingCompetitors.length} 个竞品，最多还可新增 ${remainingCapacity} 个。`
          );
          return prev;
        }
        const sameParent = isSameParent(p);
        return {
          ...prev,
          [asin]: {
            asin,
            role: sameParent ? 'ROLE_SIBLING' : defaultRole,
            selected: sameParent ? false : defaultIncludeAvg
          }
        };
      });
    },
    [
      targetAsin,
      existingRoleByAsin,
      remainingCapacity,
      existingCompetitors.length,
      isSameParent,
      defaultRole,
      defaultIncludeAvg
    ]
  );

  const updateDraftRole = useCallback((asin: string, role: CompetitorRole) => {
    setDraftMap((prev) => {
      const current = prev[asin];
      if (!current) return prev;
      return {
        ...prev,
        [asin]: {
          ...current,
          role,
          selected: role === 'ROLE_SIBLING' ? false : current.selected
        }
      };
    });
  }, []);

  const updateDraftSelected = useCallback((asin: string, selected: boolean) => {
    setDraftMap((prev) => {
      const current = prev[asin];
      if (!current) return prev;
      return {
        ...prev,
        [asin]: { ...current, selected }
      };
    });
  }, []);

  async function handleSubmit() {
    if (selectedDrafts.length === 0 || submitting) return;
    setSubmitError('');
    try {
      await onConfirm(selectedDrafts);
      onClose();
    } catch (err) {
      setSubmitError(err instanceof Error ? err.message : '批量添加竞品失败，请稍后重试。');
    }
  }

  const totalDisplay = data?.group?.display_products ?? data?.group?.products ?? 0;
  const totalPages = Math.max(1, Math.ceil(totalDisplay / 50));
  const hasFilters = Boolean(searchInput || reviewStatus || childSalesMin);

  return (
    <>
      <div className='flex min-h-0 flex-1 flex-col overflow-hidden md:grid md:grid-cols-[16rem_minmax(0,1fr)]'>
        {/* 左侧：复用初筛类目树 */}
        <aside className='flex min-h-0 flex-col border-b bg-muted/20 p-3 md:border-e md:border-b-0'>
          <div className='mb-2 flex items-center justify-between gap-2'>
            <h3 className='text-xs font-semibold text-foreground'>商品类目</h3>
            {initialPath.length > 0 &&
            JSON.stringify(categoryPath) !== JSON.stringify(initialPath) ? (
              <Button
                type='button'
                variant='link'
                size='xs'
                onClick={() => selectCategory(initialPath)}
                className='h-auto p-0 text-[11px]'
              >
                回到目标类目
              </Button>
            ) : null}
          </div>
          <div className='min-h-0 flex-1 overflow-y-auto overscroll-contain'>
            <ReviewCategoryTree
              query={categoryQueryString}
              selected={categoryPath}
              busy={submitting}
              countMode='total'
              initialHeight={380}
              onSelect={selectCategory}
            />
          </div>
        </aside>

        {/* 右侧：筛选栏 + 候选商品列表 */}
        <div className='flex min-h-0 flex-1 flex-col overflow-hidden'>
          <div className='flex shrink-0 flex-wrap items-center gap-2 border-b bg-muted/10 px-4 py-2.5'>
            <div className='relative min-w-[12rem] flex-1'>
              <Icons.search className='pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground' />
              <input
                type='search'
                aria-label='搜索候选竞品 ASIN（支持多个）或标题'
                value={searchInput}
                onChange={(e) => setSearchInput(e.target.value)}
                onPaste={(e) => {
                  const pasted = e.clipboardData?.getData('text');
                  if (!pasted) return;
                  const next = normalizeAsinSearchPaste(
                    pasted,
                    searchInput,
                    e.currentTarget.selectionStart,
                    e.currentTarget.selectionEnd
                  );
                  if (next !== null) {
                    e.preventDefault();
                    setSearchInput(next);
                  }
                }}
                placeholder='搜索 ASIN（支持多个）或中英文标题…'
                className='h-8 w-full rounded-md border bg-background ps-8 pe-2.5 text-xs focus-visible:outline-2 focus-visible:outline-primary'
              />
            </div>
            <select
              aria-label='初筛状态筛选'
              value={reviewStatus}
              onChange={(e) => {
                setReviewStatus(e.target.value);
                setMemberPage(1);
              }}
              className='h-8 rounded-md border bg-background px-2 text-xs'
            >
              {REVIEW_STATUS_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </select>
            <select
              aria-label='最低子体月销筛选'
              value={childSalesMin}
              onChange={(e) => {
                setChildSalesMin(e.target.value);
                setMemberPage(1);
              }}
              className='h-8 rounded-md border bg-background px-2 text-xs'
            >
              {SALES_MIN_OPTIONS.map((opt) => (
                <option key={opt.value} value={opt.value}>
                  {opt.label}
                </option>
              ))}
            </select>
            {hasFilters ? (
              <Button
                type='button'
                variant='outline'
                size='default'
                onClick={() => {
                  setSearchInput('');
                  setDebouncedQuery('');
                  setReviewStatus('');
                  setChildSalesMin('');
                  setMemberPage(1);
                }}
                className='text-xs text-muted-foreground hover:text-foreground'
              >
                重置筛选
              </Button>
            ) : null}
          </div>

          <div className='flex shrink-0 flex-wrap items-center justify-between gap-2 border-b bg-background px-4 py-2 text-xs'>
            <div className='min-w-0 truncate font-medium'>
              {categoryPath.length > 0
                ? data?.group?.title || categoryPath.join(' / ')
                : '全部类目商品'}
            </div>
            <div className='flex items-center gap-3 text-muted-foreground' role='status'>
              {workspace.isLoading ? (
                <span>正在加载候选商品…</span>
              ) : (
                <span>
                  共 {(data?.counts?.products ?? 0).toLocaleString()} 个子体 ·{' '}
                  {totalDisplay.toLocaleString()} 个父体/独立品（按子体月销降序）
                </span>
              )}
              {categoryPath.length > 0 ? (
                <Button
                  type='button'
                  variant='link'
                  size='xs'
                  onClick={() => selectCategory([])}
                  className='h-auto p-0'
                >
                  查全库
                </Button>
              ) : null}
            </div>
          </div>

          <div className='min-h-0 flex-1 overflow-y-auto overscroll-contain p-4 [scrollbar-gutter:stable]'>
            {workspace.isError ? (
              <p
                role='alert'
                className='rounded-lg border border-destructive/30 bg-destructive/5 p-4 text-xs text-destructive'
              >
                {workspace.error.message}
              </p>
            ) : workspace.isLoading ? (
              <p
                role='status'
                className='rounded-lg border p-8 text-center text-xs text-muted-foreground'
              >
                正在加载初筛商品库候选商品…
              </p>
            ) : items.length === 0 ? (
              <div className='rounded-lg border p-8 text-center text-xs text-muted-foreground'>
                <p>当前类目与筛选条件下暂无候选商品。</p>
                {categoryPath.length > 0 ? (
                  <Button
                    type='button'
                    variant='link'
                    size='xs'
                    onClick={() => selectCategory([])}
                    className='mt-2 h-auto p-0'
                  >
                    切换至「全部商品」继续查找
                  </Button>
                ) : null}
              </div>
            ) : (
              <div className='space-y-3'>
                <div className='min-w-0 overflow-clip rounded-lg border'>
                  {items.map((product) => (
                    <PickerFamilyRow
                      key={product.id}
                      product={product}
                      familyQuery={workspaceQueryString}
                      targetAsin={targetAsin}
                      targetParentAsin={targetParentAsin}
                      existingRoleByAsin={existingRoleByAsin}
                      draftMap={draftMap}
                      remainingCapacity={remainingCapacity}
                      busy={submitting || workspace.isFetching}
                      onToggle={toggleProduct}
                      onChangeRole={updateDraftRole}
                      onChangeSelected={updateDraftSelected}
                    />
                  ))}
                </div>

                {totalDisplay > 50 ? (
                  <div className='flex flex-wrap items-center justify-between gap-2 rounded-lg border px-3 py-2 text-xs'>
                    <Button
                      size='sm'
                      variant='outline'
                      disabled={submitting || workspace.isFetching || memberPage <= 1}
                      onClick={() => setMemberPage((p) => Math.max(1, p - 1))}
                    >
                      上一页
                    </Button>
                    <span className='text-muted-foreground'>
                      第 {data?.page ?? memberPage} / {totalPages} 页 · 每页 50 个父体/独立品
                    </span>
                    <Button
                      size='sm'
                      variant='outline'
                      disabled={submitting || workspace.isFetching || memberPage >= totalPages}
                      onClick={() => setMemberPage((p) => p + 1)}
                    >
                      下一页
                    </Button>
                  </div>
                ) : null}
              </div>
            )}
          </div>
        </div>
      </div>

      {/* 底部粘性操作栏 */}
      <footer className='shrink-0 border-t bg-muted/20 px-5 py-3'>
        {submitError ? (
          <p role='alert' className='mb-2 text-xs text-destructive'>
            {submitError}
          </p>
        ) : null}
        <div className='flex flex-wrap items-center justify-between gap-3'>
          <div className='flex flex-wrap items-center gap-3 text-xs'>
            <span className='font-medium' role='status'>
              已有 {existingCompetitors.length} / {MAX_COMPETITORS} 个 · 本次已选{' '}
              <span className='font-semibold text-primary'>{selectedDrafts.length}</span> 个
              （剩余可选 {Math.max(0, remainingCapacity - selectedDrafts.length)} 个）
            </span>
            <label className='inline-flex items-center gap-1.5 text-muted-foreground'>
              <span>默认角色</span>
              <select
                aria-label='新勾选项默认竞品角色'
                value={defaultRole}
                onChange={(e) => setDefaultRole(e.target.value as CompetitorRole)}
                className='h-7 rounded border bg-background px-1.5 text-xs text-foreground'
              >
                {ROLE_ORDER.map((r) => (
                  <option key={r} value={r}>
                    {ROLE_LABELS[r]}
                  </option>
                ))}
              </select>
            </label>
            <label className='inline-flex cursor-pointer items-center gap-1.5 text-muted-foreground'>
              <input
                type='checkbox'
                aria-label='新勾选项默认纳入均价'
                className='size-3.5 accent-primary'
                checked={defaultIncludeAvg}
                onChange={(e) => setDefaultIncludeAvg(e.target.checked)}
              />
              <span>新勾选项默认纳入均价</span>
            </label>
            {selectedDrafts.length > 0 ? (
              <Button
                type='button'
                variant='link'
                size='xs'
                disabled={submitting}
                onClick={() => setDraftMap({})}
                className='h-auto p-0 text-muted-foreground hover:text-foreground'
              >
                清空已选
              </Button>
            ) : null}
          </div>
          <div className='flex items-center gap-2'>
            <Button size='sm' variant='outline' disabled={submitting} onClick={onClose}>
              取消
            </Button>
            <Button
              size='sm'
              disabled={submitting || selectedDrafts.length === 0}
              onClick={() => void handleSubmit()}
            >
              {submitting
                ? '正在添加…'
                : `批量添加竞品${selectedDrafts.length > 0 ? ` (${selectedDrafts.length})` : ''}`}
            </Button>
          </div>
        </div>
      </footer>
    </>
  );
}

function PickerFamilyRow({
  product,
  familyQuery,
  targetAsin,
  targetParentAsin,
  existingRoleByAsin,
  draftMap,
  remainingCapacity,
  busy,
  onToggle,
  onChangeRole,
  onChangeSelected
}: {
  product: Product;
  familyQuery: string;
  targetAsin: string;
  targetParentAsin?: string;
  existingRoleByAsin: Map<string, CompetitorRole>;
  draftMap: Record<string, SelectedCompetitorDraft>;
  remainingCapacity: number;
  busy: boolean;
  onToggle: (p: Product, checked: boolean) => void;
  onChangeRole: (asin: string, role: CompetitorRole) => void;
  onChangeSelected: (asin: string, selected: boolean) => void;
}) {
  const [open, setOpen] = useState(false);
  const [page, setPage] = useState(1);
  const contentID = useId();

  const params = new URLSearchParams(familyQuery);
  params.delete('include_family_items');
  params.set('family_product_id', product.id);
  params.set('member_page', String(page));

  const family = useScreeningQuery<ReviewWorkspace>(
    open ? '/review-workspace?' + params.toString() : null
  );
  const members = family.data?.items || [];
  const selectedCount = Object.keys(draftMap).length;

  function renderCard(p: Product, imageFooter?: ReactNode) {
    const asin = p.asin.toUpperCase();
    const isTarget = asin === targetAsin.toUpperCase();
    const existingRole = existingRoleByAsin.get(asin);
    const isSameParent = Boolean(
      targetParentAsin &&
      p.parent_asin &&
      p.parent_asin.toUpperCase() === targetParentAsin.toUpperCase()
    );
    const draft = draftMap[asin];
    const checked = Boolean(draft);
    const disabled =
      busy || isTarget || Boolean(existingRole) || (!checked && selectedCount >= remainingCapacity);

    const statusTags = (
      <>
        {isTarget ? (
          <span className='rounded bg-primary/15 px-1.5 py-0.5 text-[10px] font-medium text-primary'>
            当前调研品
          </span>
        ) : null}
        {existingRole ? (
          <span className='rounded bg-emerald-500/15 px-1.5 py-0.5 text-[10px] font-medium text-emerald-700 dark:text-emerald-300'>
            已添加 · {ROLE_LABELS[existingRole]}
          </span>
        ) : null}
        {!isTarget && isSameParent ? (
          <span className='rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-medium text-amber-700 dark:text-amber-300'>
            同父体
          </span>
        ) : null}
        {draft ? (
          <span className='inline-flex items-center gap-1.5 rounded border border-primary/30 bg-primary/5 px-1.5 py-0.5'>
            <select
              aria-label={`${p.asin} 竞品角色`}
              value={draft.role}
              disabled={busy}
              onChange={(e) => onChangeRole(asin, e.target.value as CompetitorRole)}
              className='rounded bg-background px-1 py-0.5 text-[11px] font-medium'
            >
              {ROLE_ORDER.map((r) => (
                <option key={r} value={r}>
                  {ROLE_LABELS[r]}
                </option>
              ))}
            </select>
            <label className='inline-flex cursor-pointer items-center gap-1 text-[11px] text-muted-foreground'>
              <input
                type='checkbox'
                aria-label={`${p.asin} 纳入均价`}
                className='size-3 accent-primary'
                checked={draft.selected}
                disabled={busy}
                onChange={(e) => onChangeSelected(asin, e.target.checked)}
              />
              纳入均价
            </label>
          </span>
        ) : null}
      </>
    );

    return (
      <ReviewProductCard
        key={p.id}
        product={p}
        row
        imageFooter={imageFooter}
        asinActions={statusTags}
        checked={checked}
        disabled={disabled}
        onCheck={(nextChecked) => onToggle(p, nextChecked)}
      />
    );
  }

  return (
    <div className='min-w-0'>
      {renderCard(
        product,
        (product.family_count || 1) > 1 ? (
          <FamilyToggleButton
            expanded={open}
            count={product.family_count || 1}
            parentAsin={product.parent_asin}
            controlsId={contentID}
            disabled={busy}
            onClick={() => setOpen((prev) => !prev)}
          />
        ) : null
      )}
      {open ? (
        <div
          id={contentID}
          className='border-b bg-muted/20 ps-6'
          data-picker-family-members={product.id}
        >
          {family.isLoading ? (
            <p role='status' className='px-3 py-2 text-xs text-muted-foreground'>
              正在加载同父体变体…
            </p>
          ) : family.isError ? (
            <p role='alert' className='px-3 py-2 text-xs text-destructive'>
              {family.error.message}
            </p>
          ) : (
            <>
              {members.filter((m) => m.id !== product.id).map((member) => renderCard(member))}
              {(family.data?.group?.products ?? 0) > 50 ? (
                <div className='flex items-center justify-between gap-2 border-t px-3 py-2 text-xs'>
                  <Button
                    size='sm'
                    variant='outline'
                    disabled={busy || page <= 1}
                    onClick={() => setPage((p) => Math.max(1, p - 1))}
                  >
                    上一页变体
                  </Button>
                  <span className='text-muted-foreground'>第 {page} 页</span>
                  <Button
                    size='sm'
                    variant='outline'
                    disabled={busy || page * 50 >= (family.data?.group?.products ?? 0)}
                    onClick={() => setPage((p) => p + 1)}
                  >
                    下一页变体
                  </Button>
                </div>
              ) : null}
            </>
          )}
        </div>
      ) : null}
    </div>
  );
}
