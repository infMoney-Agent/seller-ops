'use client';

/* oxlint-disable jsx-a11y/no-noninteractive-tabindex -- Named overflow regions need keyboard scrolling. */

import { useEffect, useId, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { Button } from '@/components/ui/button';
import type { ExtensionPendingPush } from '@/lib/extension-bridge';
import { cn } from '@/lib/utils';
import ImportRowDetail, {
  IMPORT_ACTION_BADGES,
  isSkippableEmptyMetricRow
} from './ImportRowDetail';
import {
  attachKeyword,
  commitImport,
  ensureResearch,
  getResearchDetail,
  previewImportFile,
  removeKeyword,
  resolveImportConflicts
} from '../service';
import { newOperationId, type ConflictChoice, type ResearchImportPreview } from '../types';

const labels = {
  product_profile: '商品资料',
  product_monthly: '父体与子体月度数据',
  keyword_monthly: '前五核心词月搜索量'
};
type FileEntry = NonNullable<ExtensionPendingPush['files']>[number];
type Batch = { file: FileEntry; preview: ResearchImportPreview };

export default function ResearchBundleImportDialog({
  item,
  onClose
}: {
  item: ExtensionPendingPush;
  onClose: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const closeRef = useRef<HTMLButtonElement>(null);
  const titleId = useId();
  const client = useQueryClient();
  const [batches, setBatches] = useState<Batch[]>([]);
  const [choices, setChoices] = useState<Record<string, ConflictChoice>>({});
  const [error, setError] = useState('');
  const [status, setStatus] = useState('正在生成全部数据的服务端预览，尚未导入…');
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [skippingKey, setSkippingKey] = useState<string | null>(null);
  const [done, setDone] = useState(false);
  const [replaceLinks, setReplaceLinks] = useState(false);
  const [committedIds, setCommittedIds] = useState<string[]>([]);
  const completed = useRef(new Set<string>());
  const marketplace = item.marketplace || 'US';

  useEffect(() => {
    ref.current?.showModal();
    closeRef.current?.focus();
    let alive = true;
    void (async () => {
      try {
        if (!item.files?.length || !item.asin) throw new Error('联合推送数据不完整，请重新采集。');
        const loaded: Batch[] = [];
        for (const file of item.files) {
          const preview = await previewImportFile({
            marketplace,
            kind: file.kind,
            file: new File([file.csvText], file.fileName, { type: 'text/csv;charset=utf-8' }),
            source: 'sellersprite'
          });
          loaded.push({ file, preview });
        }
        if (alive) {
          setBatches(loaded);
          setStatus('请核对各组预览；确认提交前不会更新商品资料、月度数据或关键词关联。');
        }
      } catch (err) {
        if (alive) setError(err instanceof Error ? err.message : '生成联合预览失败。');
      } finally {
        if (alive) setLoading(false);
      }
    })();
    return () => {
      alive = false;
    };
  }, [item, marketplace]);

  const unsaved = batches.some(({ preview }) =>
    preview.rows.some((row) => {
      const choice = choices[`${preview.batchId}:${row.rowNumber}`];
      return (
        choice &&
        row.resolution !==
          (choice === 'CONFLICT_CHOICE_KEEP_EXISTING' ? 'keep_existing' : 'use_incoming')
      );
    })
  );
  const unresolved = batches.some(({ preview }) =>
    preview.rows.some((row) => row.action === 'conflict' && !row.resolution)
  );
  const canCommit =
    batches.length === item.files?.length &&
    !loading &&
    !busy &&
    !done &&
    !unsaved &&
    !unresolved &&
    batches.every((b) => b.preview.errorCount === 0 && b.preview.previewToken);

  async function saveConflicts(batch: Batch) {
    setBusy(true);
    setError('');
    try {
      const resolutions = batch.preview.rows
        .filter((r) => choices[`${batch.preview.batchId}:${r.rowNumber}`])
        .map((r) => ({
          rowNumber: r.rowNumber,
          choice: choices[`${batch.preview.batchId}:${r.rowNumber}`]
        }));
      if (!resolutions.length) throw new Error('请先选择冲突处理方式。');
      const next = await resolveImportConflicts({
        marketplace,
        batchId: batch.preview.batchId,
        previewToken: batch.preview.previewToken!,
        resolutions
      });
      const preview = {
        ...next,
        previewToken: batch.preview.previewToken
      };
      setBatches((old) =>
        old.map((b) => (b.preview.batchId === preview.batchId ? { ...b, preview } : b))
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : '保存冲突处理失败。');
    } finally {
      setBusy(false);
    }
  }

  async function skipEmptyRow(batch: Batch, rowNumber: number, entityKey: string) {
    if (!batch.preview.previewToken || busy || done) return;
    const key = `${batch.preview.batchId}:${rowNumber}`;
    setBusy(true);
    setSkippingKey(key);
    setError('');
    try {
      const next = await resolveImportConflicts({
        marketplace,
        batchId: batch.preview.batchId,
        previewToken: batch.preview.previewToken,
        resolutions: [{ rowNumber, choice: 'CONFLICT_CHOICE_SKIP_EMPTY_ROW' }]
      });
      const preview = {
        ...next,
        previewToken: batch.preview.previewToken
      };
      setBatches((old) =>
        old.map((b) => (b.preview.batchId === preview.batchId ? { ...b, preview } : b))
      );
      setStatus(
        `已跳过「${labels[batch.file.kind]}」第 ${rowNumber} 行${entityKey ? `（${entityKey}）` : ''}，提交时不会写入数据库。`
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : '跳过空指标行失败。');
    } finally {
      setBusy(false);
      setSkippingKey(null);
    }
  }

  async function skipAllEmptyRowsInBatch(batch: Batch, rowNumbers: number[]) {
    if (!batch.preview.previewToken || busy || done || rowNumbers.length === 0) return;
    setBusy(true);
    setSkippingKey(`${batch.preview.batchId}:all`);
    setError('');
    try {
      const next = await resolveImportConflicts({
        marketplace,
        batchId: batch.preview.batchId,
        previewToken: batch.preview.previewToken,
        resolutions: rowNumbers.map((rowNumber) => ({
          rowNumber,
          choice: 'CONFLICT_CHOICE_SKIP_EMPTY_ROW' as const
        }))
      });
      const preview = {
        ...next,
        previewToken: batch.preview.previewToken
      };
      setBatches((old) =>
        old.map((b) => (b.preview.batchId === preview.batchId ? { ...b, preview } : b))
      );
      setStatus(
        `已批量跳过「${labels[batch.file.kind]}」中 ${rowNumbers.length} 行空指标错误，提交时不会写入数据库。`
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : '批量跳过空指标行失败。');
    } finally {
      setBusy(false);
      setSkippingKey(null);
    }
  }

  async function commitAll() {
    if (
      loading ||
      busy ||
      done ||
      unsaved ||
      unresolved ||
      batches.some((b) => b.preview.errorCount > 0)
    )
      return;
    setBusy(true);
    setError('');
    try {
      for (const batch of batches) {
        if (completed.current.has(batch.preview.batchId)) continue;
        setStatus(`正在提交：${labels[batch.file.kind]}…`);
        await commitImport({
          marketplace,
          batchId: batch.preview.batchId,
          previewToken: batch.preview.previewToken!
        });
        completed.current.add(batch.preview.batchId);
        setCommittedIds([...completed.current]);
      }
      let skipped = 0;
      if (item.coreKeywords?.length && item.asin) {
        const record = await ensureResearch(marketplace, item.asin);
        const detail = await getResearchDetail(marketplace, record.id, 24, undefined, undefined, {
          sections: ['keywords'],
          keywordSeriesMonths: 12
        });
        let version = detail.record.version;
        const ids = new Set(
          detail.subjectKeywords?.find((s) => s.asin === item.asin)?.keywordIds || []
        );
        let links = detail.keywords.filter((k) => ids.has(k.keyword.id));
        if (replaceLinks) {
          for (const link of links) {
            const result = await removeKeyword({
              marketplace,
              researchId: detail.record.id,
              subjectAsin: item.asin,
              expectedVersion: version,
              operationId: newOperationId(),
              keywordId: link.keyword.id
            });
            version = result.version;
          }
          links = [];
        }
        for (const keyword of item.coreKeywords) {
          const exists = links.some(
            (l) => l.keyword.text.trim().toLowerCase() === keyword.keyword.trim().toLowerCase()
          );
          if (exists || links.length >= 5) {
            skipped++;
            continue;
          }
          const result = await attachKeyword({
            marketplace,
            researchId: detail.record.id,
            subjectAsin: item.asin,
            expectedVersion: version,
            operationId: newOperationId(),
            keywordText: keyword.keyword,
            trafficShareBp: keyword.trafficShareBp,
            trafficAsOf: keyword.trafficAsOf
          });
          version = result.version;
          // Only the count and normalized text are needed for the local retry guard.
          links.push({
            keyword: { id: '', text: keyword.keyword },
            rankOrder: links.length + 1,
            visible: true,
            points: []
          });
        }
      }
      setDone(true);
      setStatus(
        `联合导入已完成。${skipped ? `保留了 ${skipped} 个已有或超出空位的关键词关联；关键词月度历史已导入。` : item.coreKeywords?.length ? '本次核心词及浏览占比已关联。' : ''}`
      );
      await client.invalidateQueries();
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : '提交失败。');
      setStatus('尚未完成全部步骤；已成功的批次会保留，重试时跳过。');
    } finally {
      setBusy(false);
    }
  }

  return (
    <dialog
      ref={ref}
      aria-labelledby={titleId}
      onCancel={(e) => {
        if (busy) e.preventDefault();
        else onClose();
      }}
      className={cn(
        'm-auto max-h-[90dvh] w-[min(96vw,1100px)] overflow-auto rounded-xl border bg-background p-5 text-foreground shadow-2xl',
        'overscroll-contain backdrop:bg-black/50 backdrop:overflow-hidden backdrop:overscroll-contain'
      )}
    >
      <h2 id={titleId} className='text-base font-semibold'>
        联合导入预览 · {item.asin}
      </h2>
      <p role='status' className='my-2 text-xs text-muted-foreground'>
        {status}
      </p>
      <p className='my-2 rounded-md bg-muted p-3 text-xs'>
        父体与子体分别保存；子体「+」作为下限值独立保存。仅保留月度
        ABA，页面未提供时保留数据库原值，周排名暂不导入。各批次按顺序提交，失败时可重试未完成步骤。
      </p>
      {error ? (
        <p role='alert' className='my-2 text-sm text-destructive'>
          {error}
        </p>
      ) : null}
      {item.coreKeywords?.length ? (
        <section className='my-3 space-y-2 rounded-md border p-3 text-xs'>
          <h3 className='font-medium'>核心词与浏览占比（{item.coreKeywords.length} 个）</h3>
          {item.coreKeywords.map((k) => (
            <p key={k.keyword}>
              {k.rankOrder}. {k.keyword} · 浏览占比{' '}
              {k.trafficShareBp == null
                ? '未提供，保留空白'
                : `${(k.trafficShareBp / 100).toFixed(2)}%`}
            </p>
          ))}
          <label className='flex items-center gap-2'>
            <input
              type='checkbox'
              aria-label='用本次核心词替换现有关联'
              checked={replaceLinks}
              disabled={busy || done || committedIds.length > 0}
              onChange={(e) => setReplaceLinks(e.target.checked)}
            />
            用本次核心词替换现有关联；不勾选则保留原有关联、显隐和占比，仅补充空位（最多 5 个）
          </label>
        </section>
      ) : null}
      {batches.map((batch) => {
        const skippableEmptyRowNums = batch.preview.rows
          .filter((r) => isSkippableEmptyMetricRow(r.action, r.issues))
          .map((r) => r.rowNumber);
        const batchCommitted = committedIds.includes(batch.preview.batchId);
        return (
          <section
            key={batch.preview.batchId}
            className='my-3 space-y-2 rounded-md border p-3 text-xs'
          >
            <div className='flex flex-wrap items-center justify-between gap-2'>
              <div>
                <h3 className='font-medium'>
                  {labels[batch.file.kind]} · 批次 #{batch.preview.batchId}
                  {batchCommitted ? ' · 已提交' : ''}
                </h3>
                <p>
                  共 {batch.preview.rowCount} 行 · 错误 {batch.preview.errorCount} 行 · 冲突{' '}
                  {batch.preview.conflictCount} 行
                </p>
              </div>
              {skippableEmptyRowNums.length > 0 &&
              batch.preview.previewToken &&
              !done &&
              !batchCommitted ? (
                <Button
                  variant='outline'
                  size='xs'
                  type='button'
                  disabled={busy || done}
                  onClick={() => void skipAllEmptyRowsInBatch(batch, skippableEmptyRowNums)}
                  className='rounded border border-destructive/40 bg-background px-2.5 py-1 text-[11px] font-medium text-destructive hover:bg-destructive/10 disabled:opacity-50'
                >
                  {skippingKey === `${batch.preview.batchId}:all`
                    ? '跳过中…'
                    : `批量跳过本组空指标行 (${skippableEmptyRowNums.length})`}
                </Button>
              ) : null}
            </div>
            <div
              role='region'
              aria-label={`${labels[batch.file.kind]}预览表`}
              tabIndex={0}
              className='max-h-60 overflow-auto rounded border'
            >
              <table className='w-full min-w-[680px] text-left text-xs'>
                <caption className='sr-only'>{labels[batch.file.kind]}全部预览数据</caption>
                <thead className='sticky top-0 bg-muted'>
                  <tr>
                    {['对象', '动作', '标准化字段 / 问题', '冲突处理'].map((label) => (
                      <th key={label} scope='col' className='p-2'>
                        {label}
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {batch.preview.rows.map((row) => {
                    const badge = IMPORT_ACTION_BADGES[row.action] || {
                      label: row.action,
                      className: 'bg-muted text-muted-foreground'
                    };
                    const rowKey = `${batch.preview.batchId}:${row.rowNumber}`;
                    const canSkipRow =
                      isSkippableEmptyMetricRow(row.action, row.issues) &&
                      Boolean(batch.preview.previewToken) &&
                      !done &&
                      !committedIds.includes(batch.preview.batchId);
                    return (
                      <tr key={row.rowNumber} className='border-t align-top'>
                        <td className='p-2 font-mono whitespace-nowrap'>{row.entityKey}</td>
                        <td className='p-2 whitespace-nowrap'>
                          <span
                            className={cn(
                              'inline-flex rounded px-1.5 py-0.5 text-[11px] font-medium',
                              badge.className
                            )}
                          >
                            {badge.label}
                          </span>
                        </td>
                        <td className='min-w-[280px] max-w-[500px] p-2'>
                          <ImportRowDetail
                            action={row.action}
                            issues={row.issues}
                            normalizedJson={row.normalizedJson}
                            rowNumber={row.rowNumber}
                            entityKey={row.entityKey}
                            apiResponses={batch.file.apiResponses}
                            onSkipEmptyRow={
                              canSkipRow
                                ? () => void skipEmptyRow(batch, row.rowNumber, row.entityKey)
                                : undefined
                            }
                            skipping={skippingKey === rowKey}
                            skipDisabled={busy || done}
                          />
                        </td>
                        <td className='p-2'>
                          {row.action === 'conflict' ? (
                            <select
                              aria-label={`批次 ${batch.preview.batchId} 第 ${row.rowNumber} 行冲突处理`}
                              disabled={
                                busy || done || committedIds.includes(batch.preview.batchId)
                              }
                              value={
                                choices[rowKey] ||
                                (row.resolution === 'keep_existing'
                                  ? 'CONFLICT_CHOICE_KEEP_EXISTING'
                                  : row.resolution === 'use_incoming'
                                    ? 'CONFLICT_CHOICE_USE_INCOMING'
                                    : '')
                              }
                              onChange={(e) =>
                                setChoices((old) => ({
                                  ...old,
                                  [rowKey]: e.target.value as ConflictChoice
                                }))
                              }
                              className='rounded border bg-background p-1'
                            >
                              <option value=''>请选择</option>
                              <option value='CONFLICT_CHOICE_KEEP_EXISTING'>保留现有</option>
                              <option value='CONFLICT_CHOICE_USE_INCOMING'>使用本次值</option>
                            </select>
                          ) : (
                            '—'
                          )}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
            {batch.preview.conflictCount > 0 && !committedIds.includes(batch.preview.batchId) ? (
              <Button
                type='button'
                variant='outline'
                size='sm'
                disabled={busy || done}
                onClick={() => void saveConflicts(batch)}
              >
                保存本组冲突处理
              </Button>
            ) : null}
          </section>
        );
      })}
      <div className='mt-4 flex justify-end gap-2'>
        <Button
          ref={closeRef}
          type='button'
          variant='outline'
          size='sm'
          disabled={busy}
          onClick={onClose}
        >
          关闭
        </Button>
        {!done ? (
          <Button type='button' size='sm' disabled={!canCommit} onClick={() => void commitAll()}>
            {busy ? '正在提交…' : committedIds.length ? '重试未完成步骤' : '确认提交全部数据'}
          </Button>
        ) : null}
      </div>
    </dialog>
  );
}
