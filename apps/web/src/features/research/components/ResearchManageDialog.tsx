'use client';
import { useEffect, useId, useRef, useState } from 'react';
import { Button } from '@/components/ui/button';
import { Icons } from '@/components/icons';
import { cn } from '@/lib/utils';
import { manageResearch } from '../service';
import {
  newOperationId,
  STATUS_LABELS,
  formatInteger,
  type ResearchListItem,
  type ResearchStatus
} from '../types';

export type ManageSelection = { action: 'merge' | 'split' | 'withdraw'; items: ResearchListItem[] };

export function ResearchManageDialog({
  selection,
  close,
  refresh
}: {
  selection: ManageSelection;
  close: () => void;
  refresh: () => Promise<void>;
}) {
  const { action, items } = selection;
  const records = items.map((i) => i.record);
  const [primary, setPrimary] = useState(records[0].id);
  const [name, setName] = useState(items[0].keywords?.[0]?.text || records[0].targetAsin);
  const [status, setStatus] = useState<ResearchStatus>();
  const [agreed, setAgreed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const dialogRef = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const root = records.find((r) => r.id === primary)!;
  const merging = action === 'merge';
  const label = { merge: '合并调研', split: '拆分调研', withdraw: '放弃调研' }[action];
  const words = new Set(
    items.flatMap((i) => (i.keywords ?? []).map((k) => k.text.trim().toLowerCase()))
  );

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;
    if (!dialog.open) {
      dialog.showModal();
    }
    return () => {
      if (dialog.open) dialog.close();
    };
  }, []);

  function handleRequestClose() {
    if (!busy) close();
  }

  async function submit() {
    if (busy) return;
    setBusy(true);
    setError('');
    try {
      await manageResearch(root, {
        action,
        operationId: newOperationId(),
        members: records
          .filter((r) => r.id !== primary)
          .map(({ id, version }) => ({ id, version })),
        name: merging ? name.trim() : '',
        status
      });
      await refresh();
      close();
    } catch (e) {
      setError(e instanceof Error ? e.message : '操作失败，请刷新重试');
      setBusy(false);
    }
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
      className={cn(
        'm-auto max-h-[90dvh] w-[min(96vw,36rem)] max-w-xl flex-col overflow-hidden rounded-xl border bg-background p-0 text-foreground shadow-2xl',
        'overscroll-contain backdrop:overflow-hidden backdrop:overscroll-contain backdrop:bg-black/50',
        'open:flex'
      )}
    >
      <header className='flex shrink-0 items-start justify-between gap-3 border-b px-5 py-4'>
        <div className='min-w-0'>
          <h2 id={titleId} className='text-base font-semibold'>
            {label}
          </h2>
          <p className='mt-1 text-xs text-muted-foreground'>
            {merging
              ? '选择组合笔记的来源市场。合并后共用调研结论与笔记，利润、销量和初筛数据分别保留。'
              : action === 'withdraw'
                ? '确认后这款商品将从调研池移除并清空当前结论。保留商品库、初筛数据和历史记录，不会标记为「放弃」。'
                : '撤销统一结论及笔记，恢复以下商品合并前的调研状态和笔记。'}
          </p>
        </div>
        <Button
          type='button'
          variant='ghost'
          size='icon-sm'
          aria-label='关闭弹窗'
          disabled={busy}
          onClick={handleRequestClose}
        >
          <Icons.close className='size-4' />
        </Button>
      </header>
      <div className='flex-1 space-y-4 overflow-y-auto px-5 py-4 text-sm'>
        {merging ? (
          <>
            <fieldset disabled={busy} className='space-y-2'>
              <legend>笔记来源市场</legend>
              {records.map((r, index) => (
                <label
                  key={r.id}
                  className='flex flex-wrap items-center gap-3 rounded-lg border p-3 has-checked:bg-muted'
                >
                  <input
                    aria-label={'笔记来源市场 ' + (r.name || r.targetAsin) + ' #' + r.id}
                    type='radio'
                    name='primary'
                    checked={r.id === primary}
                    onChange={() => setPrimary(r.id)}
                  />
                  <b>
                    {r.name || r.targetAsin} · #{r.id}
                  </b>
                  {r.name ? <span>{r.targetAsin}</span> : null}
                  <span>{STATUS_LABELS[r.status]}</span>
                  <span className='text-xs'>
                    毛利率{' '}
                    {items[index].upstream.profitMarginBp == null
                      ? '—'
                      : (Number(items[index].upstream.profitMarginBp) / 100).toFixed(1) + '%'}{' '}
                    · 月均 {items[index].stats.avgMonthlySalesLowerBound ? '≥ ' : ''}
                    {formatInteger(items[index].stats.avgMonthlySales)} 件
                  </span>
                  <span className='ml-auto text-xs'>{r.noteSummary?.slice(0, 30)}</span>
                </label>
              ))}
              <p className='text-xs text-muted-foreground'>
                当前列表核心词去重后共 {words.size}{' '}
                个。组合沿用所选市场的趋势和差异化笔记，若状态变化则清空结论摘要。
              </p>
              <label className='block'>
                调研名称
                <input
                  className='mt-1 block w-full rounded border p-2'
                  aria-label='调研名称'
                  maxLength={80}
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                />
              </label>
              <label className='block'>
                统一状态
                <select
                  className='mt-1 block w-full rounded border bg-background p-2'
                  value={status ?? ''}
                  onChange={(e) => setStatus(e.target.value as ResearchStatus)}
                >
                  <option value=''>请选择统一状态</option>
                  {Object.entries(STATUS_LABELS).map(([k, v]) => (
                    <option key={k} value={k}>
                      {v}
                    </option>
                  ))}
                </select>
              </label>
              <label className='flex gap-2'>
                <input
                  aria-label='确认共用结论'
                  type='checkbox'
                  checked={agreed}
                  onChange={(e) => setAgreed(e.target.checked)}
                />
                确认这 {records.length} 款商品可以共用一个选品结论
              </label>
            </fieldset>
          </>
        ) : (
          <p>{root.groupMembers?.map((m) => m.asin).join('、') || root.targetAsin}</p>
        )}
        {error && (
          <p role='alert' className='text-destructive'>
            {error}
          </p>
        )}
      </div>
      <footer className='flex shrink-0 items-center justify-end gap-2 border-t bg-muted/20 px-5 py-3'>
        <Button variant='outline' disabled={busy} onClick={handleRequestClose}>
          取消
        </Button>
        <Button
          variant={action === 'withdraw' ? 'destructive' : 'default'}
          disabled={busy || (merging && (!status || !name.trim() || !agreed))}
          onClick={() => void submit()}
        >
          {busy ? '处理中…' : '确认' + label}
        </Button>
      </footer>
    </dialog>
  );
}
