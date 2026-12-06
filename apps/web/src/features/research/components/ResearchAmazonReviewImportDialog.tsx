'use client';

/* oxlint-disable jsx-a11y/no-autofocus -- Native modal initially focuses the safe Cancel action per dialog guidance. */

import { useEffect, useId, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import type { ExtensionPendingPush } from '@/lib/extension-bridge';
import { ensureResearch, fetchResearchReviewsFromAmazon, getResearchDetail } from '../service';

interface PreviewRow {
  id: string;
  title: string;
  body: string;
  rating: string;
  date: string;
}
const normalizeBody = (body: string) => body.replace(/\s+/g, ' ').trim();

export default function ResearchAmazonReviewImportDialog({
  item,
  onClose
}: {
  item: ExtensionPendingPush;
  onClose: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const client = useQueryClient();
  const [rows, setRows] = useState<PreviewRow[]>([]);
  const [busy, setBusy] = useState(false);
  const [done, setDone] = useState(false);
  const [status, setStatus] = useState('请核对评论，确认前不会写入调研。');
  const [error, setError] = useState('');
  useEffect(() => {
    const doc = new DOMParser().parseFromString(item.pageHtml || '', 'text/html');
    const seen = new Set<string>();
    const values = Array.from(doc.querySelectorAll('[data-hook="review"]')).flatMap((node) => {
      const id = node.id;
      const text = (selector: string) => node.querySelector(selector)?.textContent?.trim() || '';
      const body = text('[data-hook="review-body"]');
      if (!id || seen.has(id) || !body) return [];
      seen.add(id);
      return [
        {
          id,
          title:
            text('[data-hook="review-title"] > span:not(.a-letter-space)') ||
            text('[data-hook="review-title"]'),
          body,
          rating: text(
            '[data-hook="review-star-rating"] .a-icon-alt, [data-hook="cmps-review-star-rating"] .a-icon-alt'
          ),
          date: text('[data-hook="review-date"]')
        }
      ];
    });
    setRows(values);
    if (!values.length) setError('未识别到有效评论，请返回扩展重新读取。');
    ref.current?.showModal();
  }, [item]);
  async function importReviews() {
    if (!item.asin || !rows.length || busy || done) return;
    setBusy(true);
    setError('');
    try {
      setStatus('正在检查已有评论…');
      const record = await ensureResearch(item.marketplace, item.asin);
      const detail = await getResearchDetail(item.marketplace, record.id, 12);
      const previous = (detail.reviewInsights || []).filter(
        (r) => r.competitorAsin?.toUpperCase() === item.asin
      );
      const ids = new Set(previous.map((r) => r.externalReviewId).filter(Boolean));
      const bodies = new Set(
        previous.map((r) => normalizeBody(r.sampleQuote || '')).filter(Boolean)
      );
      const incoming = rows.filter(
        (row) => !ids.has(row.id) && !bodies.has(normalizeBody(row.body))
      );
      const skipped = rows.length - incoming.length;
      if (!incoming.length) {
        setDone(true);
        setStatus(`这 ${rows.length} 条评论均已存在，已跳过，原有分类、标签及人工结论保持不变。`);
        return;
      }
      const keep = new Set(incoming.map((r) => r.id));
      const doc = new DOMParser().parseFromString(item.pageHtml || '', 'text/html');
      doc.querySelectorAll('[data-hook="review"]').forEach((node) => {
        if (!keep.has(node.id)) node.remove();
      });
      setStatus(`正在导入 ${incoming.length} 条新评论…`);
      const result = await fetchResearchReviewsFromAmazon({
        marketplace: item.marketplace,
        researchId: record.id,
        asin: item.asin,
        page: item.page || 1,
        pageHtml: doc.body.innerHTML,
        pageUrl: item.pageUrl,
        clientSource:
          item.type === 'sellersprite_reviews' ? 'sellersprite_extension' : 'amazon_extension'
      });
      await client.invalidateQueries({ queryKey: ['research'] });
      setDone(true);
      setStatus(
        `已导入 ${result.insertedCount} 条新评论，跳过 ${skipped} 条已有评论。${result.pendingDiffs.length ? `${result.pendingDiffs.length} 条并发差异未覆盖。` : ''}`
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : '导入评论失败，请重试。');
      setStatus('未完成导入，请查看错误信息。');
    } finally {
      setBusy(false);
    }
  }
  return (
    <dialog
      ref={ref}
      aria-labelledby={titleId}
      onClose={onClose}
      onCancel={(e) => {
        if (busy) {
          e.preventDefault();
          setStatus('正在处理导入，请稍候再关闭。');
        }
      }}
      className='m-auto max-h-[88dvh] w-[min(960px,94vw)] overflow-auto rounded-xl border bg-background p-6 text-foreground shadow-xl backdrop:bg-black/50 [&:modal]:overscroll-contain [&::backdrop]:overflow-hidden [&::backdrop]:overscroll-contain'
    >
      <h2 id={titleId} className='text-lg font-semibold'>
        {item.type === 'sellersprite_reviews' ? '导入卖家精灵评论' : '导入亚马逊评论'} · {item.asin}
      </h2>
      <p className='mt-2 text-sm text-muted-foreground'>
        美国站 · 第 {item.page || 1} 页 · {rows.length} 条。仅新增评论；已存在的评论会按 ID
        或正文跳过，保留原有人工分类和洞察。
      </p>
      {item.warnings?.map((warning, index) => (
        <p key={index} className='mt-2 rounded-md bg-amber-500/10 p-2 text-sm'>
          {warning}
        </p>
      ))}
      <div className='my-4 max-h-[45dvh] overflow-auto rounded-lg border'>
        {rows.map((row) => (
          <article key={row.id} className='border-b p-3 last:border-b-0'>
            <h3 className='font-medium'>{row.title}</h3>
            <p className='mt-1 text-xs text-muted-foreground'>
              {row.rating} · {row.date} · {row.id}
            </p>
            <p className='mt-2 whitespace-pre-wrap text-sm'>{row.body}</p>
          </article>
        ))}
      </div>
      <p role='status' className='text-sm'>
        {status}
      </p>
      {error ? (
        <p role='alert' className='mt-2 text-sm text-destructive'>
          {error}
        </p>
      ) : null}
      <div className='mt-4 flex justify-end gap-2'>
        <button
          type='button'
          autoFocus
          disabled={busy}
          onClick={() => ref.current?.close()}
          className='rounded-md border px-4 py-2 text-sm disabled:opacity-50'
        >
          {done ? '关闭' : '取消'}
        </button>
        <button
          type='button'
          disabled={busy || done || !rows.length}
          onClick={() => void importReviews()}
          className='rounded-md bg-primary px-4 py-2 text-sm text-primary-foreground disabled:opacity-50'
        >
          {busy ? '正在导入…' : done ? '已处理' : '确认导入新评论'}
        </button>
      </div>
    </dialog>
  );
}
