'use client';

/* oxlint-disable jsx-a11y/no-autofocus -- Native modal initially focuses the safe Cancel action per dialog guidance. */

import { useEffect, useId, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { Button } from '@/components/ui/button';
import type { ExtensionPendingPush } from '@/lib/extension-bridge';
import { ensureResearch, fetchResearchReviewsFromAmazon, listResearchReviews } from '../service';

interface PreviewRow {
  id: string;
  title: string;
  body: string;
  rating: string;
  date: string;
}
const normalizeBody = (body: string) => body.replace(/\s+/g, ' ').trim();
const MAX_IMPORT_BATCH_BYTES = 1_500_000;
const BATCH_HTML_PREFIX = '<!doctype html><html><body><ul id="cm_cr-review_list">';
const BATCH_HTML_SUFFIX = '</ul></body></html>';

function getItemHtmlBatches(item: ExtensionPendingPush): string[] {
  if (item.pageHtmlBatches?.length) {
    return item.pageHtmlBatches.filter((html) => html && html.trim().length > 0);
  }
  return item.pageHtml ? [item.pageHtml] : [];
}

function packReviewNodesToHtmlBatches(
  nodes: Element[],
  maxBytes = MAX_IMPORT_BATCH_BYTES
): string[] {
  const encoder = new TextEncoder();
  const wrapperBytes = encoder.encode(`${BATCH_HTML_PREFIX}${BATCH_HTML_SUFFIX}`).byteLength;
  const batches: string[] = [];
  let current: string[] = [];
  let currentBytes = wrapperBytes;

  for (const node of nodes) {
    const html = node.outerHTML;
    const nodeBytes = encoder.encode(html).byteLength;
    if (current.length > 0 && currentBytes + nodeBytes > maxBytes) {
      batches.push(`${BATCH_HTML_PREFIX}${current.join('')}${BATCH_HTML_SUFFIX}`);
      current = [html];
      currentBytes = wrapperBytes + nodeBytes;
    } else {
      current.push(html);
      currentBytes += nodeBytes;
    }
  }
  if (current.length > 0) {
    batches.push(`${BATCH_HTML_PREFIX}${current.join('')}${BATCH_HTML_SUFFIX}`);
  }
  return batches;
}

export default function ResearchSellerSpriteReviewImportDialog({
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
    const parser = new DOMParser();
    const seen = new Set<string>();
    const values = getItemHtmlBatches(item).flatMap((html) => {
      const doc = parser.parseFromString(html, 'text/html');
      return Array.from(doc.querySelectorAll('[data-hook="review"]')).flatMap((node) => {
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
      const ids = new Set<string>();
      const bodies = new Set<string>();
      for (let page = 1; ; page++) {
        const result = await listResearchReviews({
          marketplace: item.marketplace,
          researchId: record.id,
          asin: item.asin,
          page,
          pageSize: 100
        });
        for (const row of result.reviews) {
          if (row.externalReviewId) ids.add(row.externalReviewId);
          const body = normalizeBody(row.sampleQuote || '');
          if (body) bodies.add(body);
        }
        if (!result.reviews.length || page * 100 >= result.stats.totalCount) break;
      }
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
      const parser = new DOMParser();
      const keptNodes: Element[] = [];
      const seenKept = new Set<string>();
      for (const html of getItemHtmlBatches(item)) {
        const doc = parser.parseFromString(html, 'text/html');
        doc.querySelectorAll('[data-hook="review"]').forEach((node) => {
          if (keep.has(node.id) && !seenKept.has(node.id)) {
            seenKept.add(node.id);
            keptNodes.push(node);
          }
        });
      }
      const batches = packReviewNodesToHtmlBatches(keptNodes);
      let totalInserted = 0;
      let totalPendingDiffs = 0;
      for (let i = 0; i < batches.length; i++) {
        setStatus(
          batches.length > 1
            ? `正在导入第 ${i + 1}/${batches.length} 批（共 ${incoming.length} 条新评论）…`
            : `正在导入 ${incoming.length} 条新评论…`
        );
        const result = await fetchResearchReviewsFromAmazon({
          marketplace: item.marketplace,
          researchId: record.id,
          asin: item.asin,
          page: item.page || 1,
          pageHtml: batches[i],
          pageUrl: item.pageUrl,
          clientSource: 'sellersprite_extension'
        });
        totalInserted += result.insertedCount || 0;
        totalPendingDiffs += result.pendingDiffs?.length || 0;
      }
      await client.invalidateQueries({ queryKey: ['research'] });
      setDone(true);
      setStatus(
        `已导入 ${totalInserted} 条新评论，跳过 ${skipped} 条已有评论。${totalPendingDiffs ? `${totalPendingDiffs} 条并发差异未覆盖。` : ''}`
      );
      onClose();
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
        导入卖家精灵评论 · {item.asin}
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
        <Button
          type='button'
          variant='outline'
          autoFocus
          disabled={busy}
          onClick={() => ref.current?.close()}
        >
          {done ? '关闭' : '取消'}
        </Button>
        <Button
          type='button'
          disabled={busy || done || !rows.length}
          onClick={() => void importReviews()}
        >
          {busy ? '正在导入…' : done ? '已处理' : '确认导入新评论'}
        </Button>
      </div>
    </dialog>
  );
}
