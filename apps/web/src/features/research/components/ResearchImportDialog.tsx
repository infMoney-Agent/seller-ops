'use client';

import { Button } from '@/components/ui/button';
import { useCallback, useEffect, useId, useRef, useState } from 'react';
import { Icons } from '@/components/icons';
import type { ExtensionApiResponseCapture } from '@/lib/extension-bridge';
import { cn } from '@/lib/utils';
import { previewImportFile } from '../service';
import { restoreConflictChoices } from '../import-choices';
import { useCommitImport, useResolveImportConflicts } from '../queries';
import {
  ResearchApiError,
  formatDateTimeShort,
  type CommitImportResult,
  type ConflictChoice,
  type ResearchImportKind,
  type ResearchImportPreview
} from '../types';
import ImportRowDetail, {
  IMPORT_ACTION_BADGES,
  getEmptyRowVerdict,
  isEmptyToZeroOnlyRow,
  isSkippableEmptyMetricRow
} from './ImportRowDetail';

const KIND_OPTIONS: Array<{
  value: ResearchImportKind;
  label: string;
  desc: string;
  templateUrl: string;
  sourceUrl: string;
  sourceLabel: string;
  sourceSteps: string;
}> = [
  {
    value: 'product_profile',
    label: '商品基础信息',
    desc: 'ASIN、父 ASIN、标题、价格、评分、评论数、上架日期',
    sourceUrl: 'https://www.sellersprite.com/v3/competitor-lookup',
    sourceLabel: '前往卖家精灵「查竞品」',
    sourceSteps:
      '选择美国站，输入 ASIN 查询，勾选商品后点击「导出」，获取标题、价格、评分等基础信息。',
    templateUrl: '/api/ecom/research/templates/product_profile.csv'
  },
  {
    value: 'product_monthly',
    label: '商品资料和月度销量',
    desc: 'ASIN、月份、月销量、月销售额、月均价、BSR 排名',
    sourceUrl: 'https://www.sellersprite.com/v3/competitor-lookup',
    sourceLabel: '前往卖家精灵「查竞品」',
    sourceSteps:
      '选择美国站并查询 ASIN，点击「查看图表」核对父体、子体销量趋势；通过「导出明细」获取历史月份数据。请区分父体销量与子体销量。',
    templateUrl: '/api/ecom/research/templates/product_monthly.csv'
  },
  {
    value: 'keyword_monthly',
    label: '关键词月度数据',
    desc: '关键词、月份、月搜索量、月购买量、购买率、ABA 排名',
    sourceUrl: 'https://www.sellersprite.com/v3/keyword-miner',
    sourceLabel: '前往卖家精灵「关键词挖掘」',
    sourceSteps:
      '选择美国站并查询关键词，点击月搜索量等指标查看历史趋势，再导出所需月份的数据。仅有周 ABA 排名时，请留空月度 ABA 排名。',
    templateUrl: '/api/ecom/research/templates/keyword_monthly.csv'
  }
];

const ACTION_BADGES = IMPORT_ACTION_BADGES;
const CONFLICT_OPTIONS = [
  { choice: 'CONFLICT_CHOICE_USE_INCOMING', label: '使用本次值' },
  { choice: 'CONFLICT_CHOICE_KEEP_EXISTING', label: '保留现有' }
] as const;
const ROW_OPTIONS = [CONFLICT_OPTIONS[1], CONFLICT_OPTIONS[0]];

interface ResearchImportDialogProps {
  open: boolean;
  marketplace: string;
  initialFile?: File | null;
  initialKind?: ResearchImportKind;
  initialApiResponses?: ExtensionApiResponseCapture[];
  onClose: () => void;
  onSubmitting?: (meta?: { batchId?: string }) => void;
  onCommitted?: () => void;
  onCommitFailed?: (message: string, meta?: { batchId?: string }) => void;
}

export default function ResearchImportDialog({
  open,
  marketplace,
  initialFile,
  initialKind,
  initialApiResponses,
  onClose,
  onSubmitting,
  onCommitted,
  onCommitFailed
}: ResearchImportDialogProps) {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const fileHelpId = useId();
  const [kind, setKind] = useState<ResearchImportKind>(initialKind || 'product_profile');
  const [file, setFile] = useState<File | null>(null);
  const [apiResponses, setApiResponses] = useState<ExtensionApiResponseCapture[] | undefined>(
    initialApiResponses
  );
  const [uploading, setUploading] = useState(false);
  const [preview, setPreview] = useState<ResearchImportPreview | null>(null);
  const [previewToken, setPreviewToken] = useState<string>('');
  const [stale, setStale] = useState(false);
  const [choices, setChoices] = useState<Record<number, ConflictChoice>>({});
  const [commitResult, setCommitResult] = useState<CommitImportResult | null>(null);
  const [error, setError] = useState('');
  const [statusMessage, setStatusMessage] = useState('');
  const [skippingRow, setSkippingRow] = useState<number | null>(null);
  const [batchSkipping, setBatchSkipping] = useState(false);
  const [rowFilter, setRowFilter] = useState<'all' | 'changed' | 'conflict' | 'error'>('all');
  const autoPreviewedRef = useRef<File | null>(null);

  const resolveMutation = useResolveImportConflicts();
  const commitMutation = useCommitImport(marketplace);

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;
    if (open && !dialog.open) {
      dialog.showModal();
    } else if (!open && dialog.open) {
      dialog.close();
    }
  }, [open]);

  function resetState() {
    setFile(null);
    setApiResponses(undefined);
    setPreview(null);
    setPreviewToken('');
    setStale(false);
    setChoices({});
    setRowFilter('all');
    setCommitResult(null);
    setError('');
    setStatusMessage('');
    setSkippingRow(null);
    setBatchSkipping(false);
    autoPreviewedRef.current = null;
  }

  function handleClose() {
    if (uploading || resolveMutation.isPending || commitMutation.isPending) return;
    resetState();
    onClose();
  }

  const runPreview = useCallback(
    async (
      targetKind: ResearchImportKind,
      targetFile: File,
      previous?: { preview: ResearchImportPreview; choices: Record<number, ConflictChoice> }
    ) => {
      setError('');
      setStatusMessage('');
      setUploading(true);
      setCommitResult(null);
      try {
        const res = await previewImportFile({
          marketplace,
          kind: targetKind,
          file: targetFile,
          source:
            targetFile === initialFile && targetKind === 'product_monthly'
              ? 'sellersprite'
              : undefined
        });
        setPreview(res);
        setRowFilter('all');
        setPreviewToken(res.previewToken || '');
        setStale(false);
        const drafts = restoreConflictChoices(res.rows, previous?.preview.rows, previous?.choices);
        setChoices(drafts);
        if (previous) {
          const count = Object.keys(drafts).length;
          setStatusMessage(
            count
              ? `已刷新预览，沿用 ${count} 行冲突选择。请复核后保存。`
              : '已刷新预览，请核对本次变更。'
          );
          if (res.conflictCount) setRowFilter('conflict');
        }
      } catch (err) {
        setError(err instanceof Error ? err.message : '导入预览失败。');
      } finally {
        setUploading(false);
      }
    },
    [marketplace, initialFile]
  );

  useEffect(() => {
    if (!open || !initialFile || autoPreviewedRef.current === initialFile) return;
    autoPreviewedRef.current = initialFile;
    const nextKind = initialKind || 'product_monthly';
    setKind(nextKind);
    setFile(initialFile);
    setApiResponses(initialApiResponses);
    void runPreview(nextKind, initialFile);
  }, [open, initialFile, initialKind, initialApiResponses, runPreview]);

  async function handlePreview() {
    if (!file) {
      setError('请先选择 CSV 或 XLSX 文件。');
      return;
    }
    setApiResponses(undefined);
    await runPreview(kind, file, preview ? { preview, choices } : undefined);
  }

  async function handleSaveResolutions() {
    if (!preview) return;
    if (busy || !resolutions.length) return;
    setError('');
    setStatusMessage('');
    try {
      const updated = await resolveMutation.mutateAsync({
        marketplace,
        batchId: preview.batchId,
        previewToken,
        resolutions
      });
      setPreview({ ...updated, previewToken });
      if (!updated.conflictCount && rowFilter === 'conflict') setRowFilter('all');
      setStatusMessage(`已保存 ${resolutions.length} 行冲突处理。`);
    } catch (err) {
      setError(err instanceof Error ? err.message : '保存冲突处理失败。');
    }
  }

  async function handleSkipEmptyRow(rowNumber: number, entityKey: string) {
    if (!preview || !previewToken) return;
    setError('');
    setStatusMessage('');
    setSkippingRow(rowNumber);
    try {
      const updated = await resolveMutation.mutateAsync({
        marketplace,
        batchId: preview.batchId,
        previewToken,
        resolutions: [{ rowNumber, choice: 'CONFLICT_CHOICE_SKIP_EMPTY_ROW' }]
      });
      setPreview({ ...updated, previewToken });
      setStatusMessage(
        `已跳过第 ${rowNumber} 行${entityKey ? `（${entityKey}）` : ''}，提交时不会写入数据库。`
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : '跳过空指标行失败。');
    } finally {
      setSkippingRow(null);
    }
  }

  async function handleBatchSkipEmptyRows(targetRows: Array<{ rowNumber: number }>, label: string) {
    if (!preview || !previewToken || targetRows.length === 0) return;
    setError('');
    setStatusMessage('');
    setBatchSkipping(true);
    try {
      const updated = await resolveMutation.mutateAsync({
        marketplace,
        batchId: preview.batchId,
        previewToken,
        resolutions: targetRows.map((r) => ({
          rowNumber: r.rowNumber,
          choice: 'CONFLICT_CHOICE_SKIP_EMPTY_ROW' as const
        }))
      });
      setPreview({ ...updated, previewToken });
      setStatusMessage(`已批量跳过 ${targetRows.length} 行（${label}），提交时不会写入数据库。`);
    } catch (err) {
      setError(err instanceof Error ? err.message : '批量跳过空指标行失败。');
    } finally {
      setBatchSkipping(false);
    }
  }

  async function handleCommit() {
    if (!preview || !canCommit) return;
    setError('');
    onSubmitting?.({ batchId: preview.batchId });
    try {
      await commitMutation.mutateAsync({
        marketplace,
        batchId: preview.batchId,
        previewToken
      });
      onCommitted?.();
      resetState();
      onClose();
    } catch (err) {
      const needsRefresh =
        err instanceof ResearchApiError &&
        (err.reason === 'PREVIEW_STALE' || err.reason === 'BATCH_EXPIRED');
      setStale(needsRefresh);
      const msg = needsRefresh
        ? '预览已过期或数据已变化。请重新预览原文件，核对冲突选择后再提交。'
        : err instanceof Error
          ? err.message
          : '提交导入失败。';
      setError(msg);
      onCommitFailed?.(msg, { batchId: preview.batchId });
    }
  }

  const currentKind = KIND_OPTIONS.find((k) => k.value === kind) || KIND_OPTIONS[0];
  const allLoadedRows = preview?.rows || [];
  const displayableRows = allLoadedRows.filter(
    (r) => !isEmptyToZeroOnlyRow(r.action, r.issues, r.normalizedJson)
  );
  const hiddenEmptyToZeroCount = allLoadedRows.length - displayableRows.length;
  const conflictRows = allLoadedRows.filter((r) => r.action === 'conflict');
  const errorRows = allLoadedRows.filter((r) => r.action === 'error');
  const changedDisplayableCount = displayableRows.filter(
    (r) => r.action !== 'noop' && r.action !== 'skipped'
  ).length;
  const allErrorsSkippable =
    errorRows.length > 0 && errorRows.every((r) => isSkippableEmptyMetricRow(r.action, r.issues));
  const hasSkippableErrors = errorRows.some((r) => isSkippableEmptyMetricRow(r.action, r.issues));
  const skippableEmptyRows = errorRows.filter((r) => isSkippableEmptyMetricRow(r.action, r.issues));
  const confirmedEmptyRows = skippableEmptyRows.filter(
    (r) => getEmptyRowVerdict(r.normalizedJson) === 'confirmed_empty'
  );
  const suspectedParseErrorRows = skippableEmptyRows.filter((r) => {
    const v = getEmptyRowVerdict(r.normalizedJson);
    return v === 'unmapped_non_empty' || v === 'no_metric_columns';
  });
  const visibleRows = displayableRows.filter((r) => {
    if (rowFilter === 'conflict') return r.action === 'conflict';
    if (rowFilter === 'error') return r.action === 'error';
    if (rowFilter === 'changed') return r.action !== 'noop' && r.action !== 'skipped';
    return true;
  });
  const busy = uploading || resolveMutation.isPending || commitMutation.isPending;
  const incomingCount = conflictRows.filter(
    (row) => choices[row.rowNumber] === 'CONFLICT_CHOICE_USE_INCOMING'
  ).length;
  const unselectedCount = conflictRows.filter((row) => !choices[row.rowNumber]).length;
  const keepCount = conflictRows.length - unselectedCount - incomingCount;
  const resolutions = conflictRows.flatMap(({ rowNumber, resolution }) => {
    const choice = choices[rowNumber];
    if (!choice) return [];
    const value = choice === 'CONFLICT_CHOICE_KEEP_EXISTING' ? 'keep_existing' : 'use_incoming';
    return value === resolution ? [] : [{ rowNumber, choice }];
  });
  function chooseConflict(choice: ConflictChoice, rowNumber?: number) {
    setError('');
    setStatusMessage('');
    if (rowNumber !== undefined) {
      setChoices((prev) => ({ ...prev, [rowNumber]: choice }));
    } else {
      setChoices(Object.fromEntries(conflictRows.map((row) => [row.rowNumber, choice])));
    }
  }
  const canCommit =
    Boolean(preview) &&
    !commitResult &&
    !busy &&
    !stale &&
    (preview?.errorCount || 0) === 0 &&
    !preview?.conflictCount &&
    unselectedCount === 0 &&
    resolutions.length === 0;

  return (
    // oxlint-disable-next-line jsx-a11y/no-noninteractive-element-interactions, jsx-a11y/click-events-have-key-events -- Native modal handles Escape via onCancel; backdrop clicks use the same guarded close.
    <dialog
      ref={dialogRef}
      aria-labelledby={titleId}
      onCancel={(e) => {
        e.preventDefault();
        handleClose();
      }}
      onClick={(e) => {
        if (e.target === dialogRef.current) handleClose();
      }}
      className={cn(
        'm-auto w-[min(92vw,920px)] max-h-[88dvh] rounded-xl border bg-background p-0 text-foreground shadow-2xl',
        'overscroll-contain backdrop:bg-black/50 backdrop:overscroll-contain'
      )}
    >
      <div className='flex max-h-[88dvh] flex-col'>
        <div className='flex items-center justify-between border-b px-5 py-4'>
          <div>
            <h2 id={titleId} className='text-base font-semibold'>
              导入商品调研数据（{marketplace}）
            </h2>
            <p className='mt-0.5 text-xs text-muted-foreground'>
              支持 CSV / XLSX（最大 15MB），采用「预览 → 冲突处理 →
              确认提交」闭环，绝不覆盖已有人工结论。
            </p>
          </div>
          <Button
            type='button'
            variant='ghost'
            size='icon-sm'
            onClick={handleClose}
            aria-label='关闭导入窗口'
            className='text-muted-foreground hover:text-foreground'
          >
            <Icons.close className='size-4' />
          </Button>
        </div>

        <div className='flex-1 space-y-4 overflow-y-auto px-5 py-4'>
          {error && !preview ? (
            <div
              role='alert'
              className='flex flex-wrap items-center justify-between gap-2 rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2.5 text-xs text-destructive'
            >
              <div className='flex items-start gap-2'>
                <Icons.alertCircle className='mt-0.5 size-4 shrink-0' />
                <span>{error}</span>
              </div>
            </div>
          ) : null}

          {commitResult ? (
            <div className='rounded-lg border border-emerald-500/40 bg-emerald-500/10 p-4 text-sm'>
              <div className='flex items-center gap-2 font-medium text-emerald-700 dark:text-emerald-300'>
                <Icons.circleCheck className='size-4' />
                导入提交成功（批次 #{commitResult.batchId}）
              </div>
              <div className='mt-2 grid grid-cols-3 gap-3 text-xs'>
                <div className='rounded-md bg-background/80 p-2.5'>
                  <div className='text-muted-foreground'>新增</div>
                  <div className='mt-0.5 text-base font-semibold'>{commitResult.inserted}</div>
                </div>
                <div className='rounded-md bg-background/80 p-2.5'>
                  <div className='text-muted-foreground'>更新</div>
                  <div className='mt-0.5 text-base font-semibold'>{commitResult.updated}</div>
                </div>
                <div className='rounded-md bg-background/80 p-2.5'>
                  <div className='text-muted-foreground'>跳过/无变化</div>
                  <div className='mt-0.5 text-base font-semibold'>{commitResult.unchanged}</div>
                </div>
              </div>
            </div>
          ) : null}

          {/* Step 1: Select Kind & Upload */}
          <div className='space-y-3 rounded-lg border p-4'>
            <div className='flex flex-wrap items-center justify-between gap-2'>
              <span className='text-sm font-medium'>1. 选择数据类型并上传文件</span>
              <a
                href={currentKind.templateUrl}
                download
                className='inline-flex items-center gap-1 text-xs font-medium text-primary hover:underline'
              >
                <Icons.ecomFileText className='size-3.5' />
                下载「{currentKind.label}」标准模板 CSV
              </a>
            </div>
            <div className='grid gap-2 sm:grid-cols-3'>
              {KIND_OPTIONS.map((opt) => (
                // ui-guard-ignore: import kind selectable card
                <button
                  key={opt.value}
                  type='button'
                  disabled={busy}
                  onClick={() => {
                    setKind(opt.value);
                    setStatusMessage('');
                    setPreview(null);
                    setStale(false);
                    setCommitResult(null);
                    setError('');
                  }}
                  className={cn(
                    'rounded-lg border p-3 text-left transition-colors',
                    kind === opt.value
                      ? 'border-primary bg-primary/5'
                      : 'border-border hover:bg-muted/50'
                  )}
                >
                  <div className='text-xs font-semibold'>{opt.label}</div>
                  <div className='mt-1 text-[11px] text-muted-foreground'>{opt.desc}</div>
                </button>
              ))}
            </div>
            <div className='space-y-2 rounded-md bg-muted/40 p-3 text-xs leading-relaxed'>
              <h3 className='font-medium'>没有扩展？手动获取数据文件</h3>
              <p>{currentKind.sourceSteps}</p>
              <a
                href={currentKind.sourceUrl}
                target='_blank'
                rel='noopener noreferrer'
                className='inline-flex min-h-6 items-center text-primary underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-offset-2'
              >
                {currentKind.sourceLabel}（新窗口）
              </a>
              <p id={fileHelpId} className='text-muted-foreground'>
                卖家精灵通常导出 Excel 文件。请按右上角标准模板的列名整理数据，再保存为 UTF-8 CSV 或
                XLSX 上传。
                标准模板仅提供格式，不含商品数据；金额保留两位小数，缺失数据留空。导出需登录卖家精灵并具有相应权限。
              </p>
            </div>
            <div className='flex flex-wrap items-center gap-3 pt-1'>
              <input
                aria-label='选择调研导入文件'
                aria-describedby={fileHelpId}
                type='file'
                disabled={busy}
                accept='.csv,.xlsx'
                onChange={(e) => {
                  setFile(e.target.files?.[0] || null);
                  setStatusMessage('');
                  setPreview(null);
                  setStale(false);
                  setCommitResult(null);
                  setError('');
                }}
                className='block flex-1 text-xs file:mr-3 file:rounded-md file:border file:border-border file:bg-muted file:px-3 file:py-1.5 file:text-xs file:font-medium hover:file:bg-muted/80'
              />
              <Button
                type='button'
                size='sm'
                disabled={!file || busy}
                onClick={() => void handlePreview()}
              >
                {uploading ? (
                  <Icons.spinner className='size-3.5 animate-spin' />
                ) : (
                  <Icons.ecomSearch className='size-3.5' />
                )}
                {preview ? '重新预览' : '生成预览'}
              </Button>
            </div>
          </div>

          {/* Step 2: Preview & Conflict Resolution */}
          {preview ? (
            <div className='space-y-3 rounded-lg border p-4'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <div className='text-sm font-medium'>2. 导入预览（批次 #{preview.batchId}）</div>
                <div className='text-xs text-muted-foreground'>
                  预览有效期至：{formatDateTimeShort(preview.expiresAt)}
                </div>
              </div>

              <div className='grid grid-cols-2 gap-2 sm:grid-cols-4'>
                <div className='rounded-md border bg-muted/30 px-3 py-2 text-xs'>
                  <div className='text-muted-foreground'>总行数</div>
                  <div className='mt-0.5 text-base font-semibold'>{preview.rowCount}</div>
                </div>
                <div className='rounded-md border bg-muted/30 px-3 py-2 text-xs'>
                  <div className='text-muted-foreground'>错误行</div>
                  <div
                    className={cn(
                      'mt-0.5 text-base font-semibold',
                      preview.errorCount > 0 ? 'text-destructive' : ''
                    )}
                  >
                    {preview.errorCount}
                  </div>
                </div>
                <div className='rounded-md border bg-muted/30 px-3 py-2 text-xs'>
                  <div className='text-muted-foreground'>冲突行</div>
                  <div
                    className={cn(
                      'mt-0.5 text-base font-semibold',
                      preview.conflictCount > 0 ? 'text-amber-600 dark:text-amber-400' : ''
                    )}
                  >
                    {preview.conflictCount}
                  </div>
                </div>
                <div className='rounded-md border bg-muted/30 px-3 py-2 text-xs'>
                  <div className='text-muted-foreground'>待选择 / 待保存</div>
                  <div className='mt-0.5 text-base font-semibold'>
                    {unselectedCount} / {resolutions.length}
                  </div>
                </div>
              </div>

              {conflictRows.length > 0 ? (
                <div className='flex flex-wrap items-center justify-between gap-2 rounded-md border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs'>
                  <span className='text-amber-800 dark:text-amber-200'>
                    使用本次值 {incomingCount} 行 · 保留现有 {keepCount} 行 · 待选择{' '}
                    {unselectedCount} 行
                  </span>
                  <div className='flex flex-wrap items-center gap-2'>
                    {CONFLICT_OPTIONS.map(({ choice, label }) => {
                      const selected = conflictRows.every(
                        (row) => choices[row.rowNumber] === choice
                      );
                      return (
                        <Button
                          key={choice}
                          type='button'
                          variant={selected ? 'default' : 'outline'}
                          size='xs'
                          aria-pressed={selected}
                          disabled={busy}
                          onClick={() => chooseConflict(choice)}
                        >
                          全部{label}
                        </Button>
                      );
                    })}
                    <Button
                      type='button'
                      size='xs'
                      disabled={busy || !resolutions.length}
                      onClick={() => void handleSaveResolutions()}
                      className='bg-amber-600 text-white hover:bg-amber-700'
                    >
                      {resolveMutation.isPending && !batchSkipping && skippingRow === null
                        ? '保存中...'
                        : `保存冲突处理（${resolutions.length}）`}
                    </Button>
                  </div>
                </div>
              ) : null}

              {skippableEmptyRows.length > 0 && previewToken && !commitResult ? (
                <div className='flex flex-wrap items-center justify-between gap-2 rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs'>
                  <div className='space-y-0.5'>
                    <div className='font-medium text-foreground'>
                      检测到 {skippableEmptyRows.length} 行空指标错误（EMPTY_METRIC_ROW）
                      {confirmedEmptyRows.length > 0 || suspectedParseErrorRows.length > 0 ? (
                        <span className='ml-1.5 font-normal text-muted-foreground'>
                          （{confirmedEmptyRows.length} 行确认为无数据
                          {suspectedParseErrorRows.length > 0
                            ? `，${suspectedParseErrorRows.length} 行疑似解析/映射异常，建议先展开核对`
                            : ''}
                          ）
                        </span>
                      ) : null}
                    </div>
                    <p className='text-[11px] text-muted-foreground'>
                      可展开单行「查看原始行数据
                      {apiResponses?.length ? '与接口返回' : ''}
                      」核对后，再逐行或批量跳过。
                    </p>
                  </div>
                  <div className='flex flex-wrap items-center gap-2'>
                    {confirmedEmptyRows.length > 0 &&
                    confirmedEmptyRows.length < skippableEmptyRows.length ? (
                      <Button
                        variant='outline'
                        size='xs'
                        type='button'
                        disabled={
                          batchSkipping || resolveMutation.isPending || commitMutation.isPending
                        }
                        onClick={() =>
                          void handleBatchSkipEmptyRows(confirmedEmptyRows, '确认为无数据行')
                        }
                        className='rounded border border-border bg-background px-2.5 py-1 text-[11px] font-medium text-foreground hover:bg-muted disabled:opacity-50'
                      >
                        {batchSkipping
                          ? '跳过中…'
                          : `仅跳过确认无数据行 (${confirmedEmptyRows.length})`}
                      </Button>
                    ) : null}
                    <Button
                      variant='outline'
                      size='xs'
                      type='button'
                      disabled={
                        batchSkipping || resolveMutation.isPending || commitMutation.isPending
                      }
                      onClick={() =>
                        void handleBatchSkipEmptyRows(skippableEmptyRows, '全部可跳过空指标行')
                      }
                      className='rounded border border-destructive/40 bg-background px-2.5 py-1 text-[11px] font-medium text-destructive hover:bg-destructive/10 disabled:opacity-50'
                    >
                      {batchSkipping
                        ? '跳过中…'
                        : `批量跳过全部空指标行 (${skippableEmptyRows.length})`}
                    </Button>
                  </div>
                </div>
              ) : null}

              {apiResponses && apiResponses.length > 0 ? (
                <details className='rounded-md border border-border bg-muted/20 px-3 py-2 text-xs'>
                  <summary className='cursor-pointer select-none font-medium text-foreground'>
                    查看本次同步的卖家精灵接口返回摘要（{apiResponses.length} 组）
                  </summary>
                  <div className='mt-2 space-y-2'>
                    {apiResponses.map((cap, idx) => (
                      <div key={`${cap.endpoint}-${idx}`} className='space-y-1'>
                        <div className='text-[11px] font-medium text-muted-foreground'>
                          {cap.endpoint}
                          {cap.byEntityKey
                            ? ` · 已捕获 ${Object.keys(cap.byEntityKey).length} 条原始月份记录`
                            : ''}
                        </div>
                        {cap.summary ? (
                          <pre
                            // oxlint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- Scrollable region requires keyboard access.
                            tabIndex={0}
                            role='region'
                            aria-label={`${cap.endpoint} 接口返回摘要`}
                            className='max-h-32 overflow-auto rounded bg-background p-2 font-mono text-[10px] leading-relaxed text-foreground'
                          >
                            <code>{cap.summary}</code>
                          </pre>
                        ) : null}
                      </div>
                    ))}
                  </div>
                </details>
              ) : null}

              <div className='flex flex-wrap items-center justify-between gap-2 text-xs'>
                <div className='flex flex-wrap items-center gap-1.5'>
                  {(
                    [
                      ['all', `全部 (${displayableRows.length})`],
                      ['changed', `仅看变化 (${changedDisplayableCount})`],
                      ['conflict', `仅看冲突 (${conflictRows.length})`],
                      ['error', `仅看错误 (${preview.errorCount})`]
                    ] as const
                  ).map(([key, label]) => (
                    <Button
                      key={key}
                      type='button'
                      size='xs'
                      variant={rowFilter === key ? 'secondary' : 'outline'}
                      onClick={() => setRowFilter(key)}
                      className={cn(
                        rowFilter === key && 'border-primary/40 bg-primary/10 text-primary'
                      )}
                    >
                      {label}
                    </Button>
                  ))}
                </div>
                <span className='text-[11px] text-muted-foreground'>
                  {hiddenEmptyToZeroCount > 0
                    ? `已折叠 ${hiddenEmptyToZeroCount} 行仅空值变 0 的更新；冲突行高亮展示「现有值 → 本次值」`
                    : '冲突行高亮展示「现有值 → 本次值」'}
                </span>
              </div>

              <div
                // oxlint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- Named overflow region keeps keyboard scrolling reachable.
                tabIndex={0}
                role='region'
                aria-label='导入预览数据表'
                className='max-h-80 overflow-auto rounded-md border'
              >
                <table className='w-full min-w-[720px] border-collapse text-left text-xs'>
                  <thead className='sticky top-0 z-10 bg-muted text-muted-foreground'>
                    <tr>
                      <th scope='col' className='px-3 py-2 font-medium'>
                        行号
                      </th>
                      <th scope='col' className='px-3 py-2 font-medium'>
                        对象键
                      </th>
                      <th scope='col' className='px-3 py-2 font-medium'>
                        动作
                      </th>
                      <th scope='col' className='px-3 py-2 font-medium'>
                        详情 / 差异对比
                      </th>
                      <th scope='col' className='px-3 py-2 font-medium'>
                        冲突处理
                      </th>
                    </tr>
                  </thead>
                  <tbody className='divide-y'>
                    {visibleRows.map((row) => {
                      const badge = ACTION_BADGES[row.action] || {
                        label: row.action,
                        className: 'bg-muted text-muted-foreground'
                      };
                      const chosen = choices[row.rowNumber];
                      const choiceLabel =
                        chosen && ROW_OPTIONS.find((o) => o.choice === chosen)?.label;
                      return (
                        <tr
                          key={row.rowNumber}
                          className={cn(
                            'align-top hover:bg-muted/30',
                            row.action === 'conflict' && 'bg-amber-500/5'
                          )}
                        >
                          <td className='px-3 py-2 font-mono'>{row.rowNumber}</td>
                          <td className='px-3 py-2 font-mono whitespace-nowrap'>
                            {row.entityKey || '-'}
                            {kind === 'product_monthly' && /^[A-Z0-9]{10}$/.test(row.entityKey) ? (
                              <span className='ml-2 text-muted-foreground'>商品资料</span>
                            ) : null}
                          </td>
                          <td className='px-3 py-2 whitespace-nowrap'>
                            <span
                              className={cn(
                                'inline-flex rounded px-1.5 py-0.5 text-[11px] font-medium',
                                badge.className
                              )}
                            >
                              {badge.label}
                            </span>
                          </td>
                          <td className='min-w-[300px] max-w-[420px] px-3 py-2'>
                            <ImportRowDetail
                              action={row.action}
                              issues={row.issues}
                              normalizedJson={row.normalizedJson}
                              rowNumber={row.rowNumber}
                              entityKey={row.entityKey}
                              apiResponses={apiResponses}
                              onSkipEmptyRow={
                                isSkippableEmptyMetricRow(row.action, row.issues) &&
                                previewToken &&
                                !commitResult
                                  ? () => void handleSkipEmptyRow(row.rowNumber, row.entityKey)
                                  : undefined
                              }
                              skipping={skippingRow === row.rowNumber}
                              skipDisabled={
                                batchSkipping ||
                                resolveMutation.isPending ||
                                commitMutation.isPending
                              }
                            />
                            {kind === 'product_monthly' && /^[A-Z0-9]{10}$/.test(row.entityKey) ? (
                              <SellerSpriteSnapshot
                                asin={row.entityKey}
                                json={row.normalizedJson}
                              />
                            ) : null}
                          </td>
                          <td className='px-3 py-2'>
                            {row.action === 'conflict' ? (
                              <div className='grid gap-1'>
                                <div className='flex items-center gap-1.5'>
                                  {ROW_OPTIONS.map(({ choice, label }) => (
                                    <Button
                                      key={choice}
                                      type='button'
                                      size='xs'
                                      aria-pressed={chosen === choice}
                                      variant={chosen === choice ? 'default' : 'outline'}
                                      disabled={busy}
                                      onClick={() => chooseConflict(choice, row.rowNumber)}
                                    >
                                      {label}
                                    </Button>
                                  ))}
                                </div>
                                <span className='text-[11px] text-muted-foreground'>
                                  {choiceLabel ? `${choiceLabel} · 待保存` : '待选择'}
                                </span>
                              </div>
                            ) : (
                              <span className='text-muted-foreground'>-</span>
                            )}
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            </div>
          ) : null}
        </div>

        <div className='flex flex-wrap items-center justify-between gap-2 border-t px-5 py-3'>
          <div className='min-w-0 flex-1 basis-60 text-xs text-muted-foreground'>
            {error && preview ? (
              <div role='alert' className='text-destructive'>
                {error}
              </div>
            ) : null}
            <div role='status' aria-atomic='true'>
              {statusMessage}
              {conflictRows.length > 0 && (
                <span>
                  待选择 {unselectedCount} 行，待保存 {resolutions.length} 行。
                  {resolutions.length ? '请点击「保存冲突处理」。' : '请为冲突行选择处理方式。'}
                </span>
              )}
            </div>
            {preview && preview.errorCount > 0
              ? allErrorsSkippable
                ? '存在空指标错误行，核对源数据确认无指标后可点击「确认无数据，跳过此行」，或修正后重新预览。'
                : hasSkippableErrors
                  ? '存在错误行，请修正文件后重新上传（空指标行可确认无数据后跳过）。'
                  : '存在错误行，请修正文件后重新上传。'
              : ''}
          </div>
          <div className='flex items-center gap-2'>
            <Button type='button' variant='outline' size='sm' onClick={handleClose}>
              关闭
            </Button>
            {stale && preview ? (
              <Button
                type='button'
                size='sm'
                disabled={busy || !file}
                onClick={() => void handlePreview()}
              >
                {uploading ? '正在刷新…' : '重新预览原文件'}
              </Button>
            ) : !commitResult ? (
              <Button
                type='button'
                size='sm'
                disabled={!canCommit}
                onClick={() => void handleCommit()}
              >
                {commitMutation.isPending ? (
                  <Icons.spinner className='size-3.5 animate-spin' />
                ) : (
                  <Icons.check className='size-3.5' />
                )}
                确认提交导入
              </Button>
            ) : null}
          </div>
        </div>
      </div>
    </dialog>
  );
}

function SellerSpriteSnapshot({ asin, json }: { asin: string; json: string }) {
  const [expanded, setExpanded] = useState(false);
  let snapshot: Record<string, Record<string, unknown>> | undefined;
  try {
    snapshot = JSON.parse(json).sellersprite_snapshot;
  } catch {
    return null;
  }
  if (!snapshot) return null;
  const listing = snapshot.listing;
  const traffic = snapshot.child?.trafficSource as Record<string, unknown> | undefined;
  const extras = [
    ['全部流量词', traffic?.keywords],
    ['自然搜索词', traffic?.organicKeywords],
    ['广告流量词（分项合计）', traffic?.adKeywords],
    ['搜索推荐词（分项合计）', traffic?.recommendedKeywords],
    ['品牌', listing?.brand],
    ['变体数', listing?.variations],
    ['FBA 费用（美元）', listing?.fba],
    ['近 30 天父体销量', listing?.totalUnits],
    ['近 30 天父体销售额（美元）', listing?.totalAmount]
  ].filter(([, value]) => typeof value === 'number' || (typeof value === 'string' && value.trim()));
  return (
    <details
      className='mt-1 text-xs text-muted-foreground'
      onToggle={(event) => setExpanded(event.currentTarget.open)}
    >
      <summary className='cursor-pointer py-1 text-foreground'>
        查看卖家精灵返回数据（随批次保存）
        {snapshot.child?.trafficUnavailable === true ? ' · 未获取到流量词，保留原值' : null}
      </summary>
      {expanded ? (
        <div className='space-y-2'>
          {extras.length ? (
            <dl className='grid grid-cols-[auto_1fr] gap-x-3 gap-y-1'>
              {extras.map(([name, value]) => (
                <div className='contents' key={String(name)}>
                  <dt>{String(name)}</dt>
                  <dd className='break-words text-foreground'>{String(value)}</dd>
                </div>
              ))}
            </dl>
          ) : null}
          {traffic ? (
            <p>广告和推荐分别按来源分项相加，同一个词可能重复。全部流量词取卖家精灵返回的总数。</p>
          ) : null}
          <p>仅预览上方列出的字段变更。其余返回值供核对，不覆盖商品库或月度指标。</p>
          <pre
            role='region'
            // oxlint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- Keyboard scrolling for raw response details.
            tabIndex={0}
            aria-label={`${asin} 卖家精灵商品返回数据`}
            className='max-h-56 overflow-auto whitespace-pre-wrap break-all rounded bg-muted p-2 text-[11px]'
          >
            {JSON.stringify(snapshot, null, 2)}
          </pre>
        </div>
      ) : null}
    </details>
  );
}
