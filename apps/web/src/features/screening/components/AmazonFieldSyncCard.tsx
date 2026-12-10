'use client';

import { useEffect, useId, useRef, useState } from 'react';
import { Icons } from '@/components/icons';

export interface AmazonSyncFieldChange {
  field: string;
  label: string;
  oldDisplay: string;
  newDisplay: string;
  rawText?: string;
}

export interface AmazonSyncFieldDiff {
  field: string;
  label: string;
  currentDisplay: string;
  incomingDisplay: string;
  incomingRaw?: string;
}

export interface AmazonSyncFetchView {
  asinLabel?: string;
  filledFields: AmazonSyncFieldChange[];
  unchangedFields: string[];
  pendingDiffs: AmazonSyncFieldDiff[];
  unavailableFields: string[];
  confirmToken: string;
  warnings: string[];
}

export interface AmazonSyncConfirmView {
  appliedFields: AmazonSyncFieldChange[];
  skippedFields: string[];
  staleDiffs: AmazonSyncFieldDiff[];
  nextConfirmToken: string;
  conflict: boolean;
}

interface AmazonFieldSyncCardProps {
  fetchResult: AmazonSyncFetchView | null;
  confirming: boolean;
  onConfirm: (confirmToken: string, selectedFields: string[]) => Promise<AmazonSyncConfirmView>;
  onDismiss: () => void;
  onApplied?: (applied: AmazonSyncFieldChange[]) => void;
  onApplyToDraft?: () => void;
}

export function AmazonFieldSyncCard({
  fetchResult,
  confirming,
  onConfirm,
  onDismiss,
  onApplied,
  onApplyToDraft
}: AmazonFieldSyncCardProps) {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const [diffs, setDiffs] = useState<AmazonSyncFieldDiff[]>([]);
  const [token, setToken] = useState('');
  const [selected, setSelected] = useState<Record<string, boolean>>({});
  const [dialogOpen, setDialogOpen] = useState(false);
  const [appliedSummary, setAppliedSummary] = useState<AmazonSyncFieldChange[]>([]);
  const [conflictNotice, setConflictNotice] = useState('');
  const [errorMsg, setErrorMsg] = useState('');

  // 仅在新的 fetchResult 引用（或 confirmToken）变化时初始化状态，避免父组件 loading 重渲染重置勾选/结果
  const fetchKey = fetchResult
    ? `${fetchResult.asinLabel || ''}:${fetchResult.confirmToken}:${fetchResult.filledFields.length}:${fetchResult.pendingDiffs.length}`
    : '';

  useEffect(() => {
    if (!fetchResult) {
      setDiffs([]);
      setToken('');
      setSelected({});
      setDialogOpen(false);
      setAppliedSummary([]);
      setConflictNotice('');
      setErrorMsg('');
      return;
    }
    const isEmptyToZero = (d: AmazonSyncFieldDiff) => {
      const cur = (d.currentDisplay || '').trim();
      const inc = (d.incomingDisplay || '').trim();
      const isEmpty = cur === '' || cur === '空' || cur === '-' || cur === '—' || cur === '无';
      const isZero = inc === '0' || inc === '0.0' || inc === '0.00' || inc === '$0.00';
      return isEmpty && isZero;
    };
    const nextDiffs = (fetchResult.pendingDiffs || []).filter((d) => !isEmptyToZero(d));
    setDiffs(nextDiffs);
    setToken(fetchResult.confirmToken || '');
    const initSel: Record<string, boolean> = {};
    for (const d of nextDiffs) {
      initSel[d.field] = true;
    }
    setSelected(initSel);
    setDialogOpen(nextDiffs.length > 0);
    setAppliedSummary([]);
    setConflictNotice('');
    setErrorMsg('');
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [fetchKey]);

  useEffect(() => {
    const el = dialogRef.current;
    if (!el) return;
    if (dialogOpen && diffs.length > 0) {
      if (!el.open) el.showModal();
    } else if (el.open) {
      el.close();
    }
  }, [dialogOpen, diffs.length]);

  if (!fetchResult) return null;

  const selectedList = diffs.filter((d) => selected[d.field]).map((d) => d.field);
  const allSelected = diffs.length > 0 && selectedList.length === diffs.length;

  async function handleConfirmSubmit() {
    if (selectedList.length === 0 || !token) return;
    setErrorMsg('');
    setConflictNotice('');
    try {
      const res = await onConfirm(token, selectedList);
      if (res.conflict && res.staleDiffs.length > 0) {
        setDiffs(res.staleDiffs);
        setToken(res.nextConfirmToken);
        const nextSel: Record<string, boolean> = {};
        for (const d of res.staleDiffs) nextSel[d.field] = true;
        setSelected(nextSel);
        setConflictNotice('部分选中字段在确认前已被其他操作修改，已刷新最新差异，请重新核对。');
        return;
      }
      const applied = res.appliedFields || [];
      setAppliedSummary(applied);
      setDiffs([]);
      setToken('');
      setDialogOpen(false);
      onApplied?.(applied);
      onDismiss();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : '确认更新失败，请重试');
    }
  }

  const handleCloseDialog = () => {
    setDialogOpen(false);
    // 若没有已补齐或已更新内容，直接收起整个结果条
    if (fetchResult.filledFields.length === 0 && appliedSummary.length === 0) {
      onDismiss();
    }
  };

  const hasInlineFeedback =
    fetchResult.filledFields.length > 0 ||
    appliedSummary.length > 0 ||
    fetchResult.warnings.length > 0 ||
    (!dialogOpen && diffs.length === 0);

  return (
    <>
      {/* 简洁内联结果提示（无差异时直接显示；确认后弹窗关闭并展示已更新内容） */}
      {hasInlineFeedback ? (
        <div className='space-y-2 rounded-lg border border-emerald-500/30 bg-emerald-500/[0.06] px-3 py-2 text-xs'>
          <div className='flex items-start justify-between gap-2'>
            <div className='space-y-1 text-emerald-900 dark:text-emerald-200'>
              {fetchResult.filledFields.length > 0 ? (
                <div>
                  已自动补齐 {fetchResult.filledFields.length} 项：
                  {fetchResult.filledFields.map((f) => `${f.label}（${f.newDisplay}）`).join('、')}
                </div>
              ) : null}
              {appliedSummary.length > 0 ? (
                <div>
                  已确认更新 {appliedSummary.length} 项：
                  {appliedSummary
                    .map((f) => `${f.label} ${f.oldDisplay} → ${f.newDisplay}`)
                    .join('；')}
                </div>
              ) : null}
              {fetchResult.filledFields.length === 0 &&
              appliedSummary.length === 0 &&
              diffs.length === 0 ? (
                <div>
                  获取完成，有效字段均与当前业务值一致
                  {fetchResult.unavailableFields.length > 0
                    ? `（另有 ${fetchResult.unavailableFields.length} 项页面未提供）`
                    : ''}
                  。
                </div>
              ) : null}
              {fetchResult.warnings.length > 0 ? (
                <div className='text-[11px] text-amber-800 dark:text-amber-300'>
                  提示：{fetchResult.warnings.join('；')}
                </div>
              ) : null}
            </div>
            <button
              type='button'
              onClick={onDismiss}
              aria-label='关闭提示'
              className='rounded p-0.5 text-muted-foreground hover:bg-muted hover:text-foreground'
            >
              <Icons.close className='size-3.5' />
            </button>
          </div>

          {onApplyToDraft && (fetchResult.filledFields.length > 0 || appliedSummary.length > 0) ? (
            <div>
              <button
                type='button'
                onClick={onApplyToDraft}
                className='rounded-md border border-primary/40 bg-primary/10 px-2.5 py-1 text-[11px] font-medium text-primary hover:bg-primary/15'
              >
                应用最新参数到当前利润草稿并重新试算
              </button>
            </div>
          ) : null}
        </div>
      ) : null}

      {/* 有差异时弹出的独立居中确认小弹窗 */}
      <dialog
        ref={dialogRef}
        aria-labelledby={titleId}
        onCancel={(e) => {
          e.preventDefault();
          handleCloseDialog();
        }}
        className='m-auto max-h-[85dvh] w-[min(94vw,760px)] max-w-none overflow-hidden rounded-2xl border border-border/80 bg-background p-0 text-foreground shadow-2xl overscroll-contain backdrop:overflow-hidden backdrop:bg-black/50 backdrop:backdrop-blur-[2px] backdrop:overscroll-contain'
      >
        <div className='flex max-h-[85dvh] flex-col'>
          <div className='flex items-start justify-between gap-3 border-b bg-card/60 px-5 py-4'>
            <div className='space-y-0.5'>
              <h3 id={titleId} className='text-sm font-semibold'>
                {fetchResult.asinLabel ? `${fetchResult.asinLabel} · ` : ''}
                确认更新亚马逊差异字段
              </h3>
              <p className='text-xs text-muted-foreground'>
                发现 {diffs.length} 项与当前业务值不同的字段，勾选后点击确认即可写入
                {fetchResult.filledFields.length > 0
                  ? `（另有 ${fetchResult.filledFields.length} 项空字段已自动补齐）`
                  : ''}
                {fetchResult.unavailableFields.length > 0
                  ? `；${fetchResult.unavailableFields.length} 项页面未提供`
                  : ''}
                。
              </p>
            </div>
            <button
              type='button'
              onClick={handleCloseDialog}
              aria-label='关闭差异确认弹窗'
              className='rounded-md p-1 text-muted-foreground hover:bg-muted hover:text-foreground'
            >
              <Icons.close className='size-4' />
            </button>
          </div>

          <div className='flex-1 space-y-3 overflow-y-auto px-5 py-4 text-xs'>
            {conflictNotice ? (
              <div className='rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-amber-900 dark:text-amber-200'>
                {conflictNotice}
              </div>
            ) : null}
            {errorMsg ? (
              <div className='rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2 text-destructive'>
                {errorMsg}
              </div>
            ) : null}

            <div className='overflow-x-auto rounded-xl border bg-card'>
              <table className='w-full border-collapse text-left text-xs'>
                <thead className='bg-muted/60 text-muted-foreground'>
                  <tr>
                    <th className='w-9 px-3 py-2.5'>
                      <input
                        type='checkbox'
                        aria-label='全选差异字段'
                        checked={allSelected}
                        onChange={(e) => {
                          const next: Record<string, boolean> = {};
                          for (const d of diffs) next[d.field] = e.target.checked;
                          setSelected(next);
                        }}
                      />
                    </th>
                    <th className='w-24 whitespace-nowrap px-3 py-2.5 font-medium'>字段</th>
                    <th className='px-3 py-2.5 font-medium'>当前值</th>
                    <th className='px-3 py-2.5 font-medium'>亚马逊获取值</th>
                  </tr>
                </thead>
                <tbody className='divide-y'>
                  {diffs.map((d) => (
                    <tr key={d.field} className='align-top hover:bg-muted/25'>
                      <td className='px-3 py-2.5'>
                        <input
                          type='checkbox'
                          aria-label={`选择更新 ${d.label}`}
                          checked={Boolean(selected[d.field])}
                          onChange={(e) =>
                            setSelected((prev) => ({ ...prev, [d.field]: e.target.checked }))
                          }
                        />
                      </td>
                      <td className='whitespace-nowrap px-3 py-2.5 font-medium text-foreground'>
                        {d.label}
                      </td>
                      <td className='max-w-[240px] break-words px-3 py-2.5 text-muted-foreground'>
                        {d.currentDisplay}
                      </td>
                      <td className='max-w-[260px] break-words px-3 py-2.5 font-medium text-foreground'>
                        {d.incomingDisplay}
                        {d.incomingRaw && d.incomingRaw !== d.incomingDisplay ? (
                          <div className='mt-0.5 text-[11px] font-normal text-muted-foreground'>
                            原文：{d.incomingRaw}
                          </div>
                        ) : null}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>

          <div className='flex items-center justify-end gap-2 border-t bg-card/60 px-5 py-3.5'>
            <button
              type='button'
              disabled={confirming}
              onClick={handleCloseDialog}
              className='rounded-lg border px-3.5 py-1.5 text-xs text-muted-foreground hover:bg-muted disabled:opacity-50'
            >
              取消
            </button>
            <button
              type='button'
              disabled={confirming || selectedList.length === 0}
              onClick={() => void handleConfirmSubmit()}
              className='inline-flex items-center gap-1.5 rounded-lg bg-primary px-4 py-1.5 text-xs font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50'
            >
              {confirming ? <Icons.spinner className='size-3.5 animate-spin' /> : null}
              确认更新（{selectedList.length}）
            </button>
          </div>
        </div>
      </dialog>
    </>
  );
}
