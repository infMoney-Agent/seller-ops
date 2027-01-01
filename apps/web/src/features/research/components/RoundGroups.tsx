'use client';

import { useState } from 'react';
import { Button } from '@/components/ui/button';
import type { ResearchDetail, ResearchLabelGroup } from '../types';
import { saveResearchGroup } from '../service';

export function RoundGroups({
  detail,
  canWrite,
  refresh,
  history,
  owner,
  setOwner,
  benchmark,
  setBenchmark
}: {
  detail: ResearchDetail;
  canWrite: boolean;
  refresh: () => Promise<void>;
  history: (id: string) => void;
  owner: string;
  setOwner: (id: string) => void;
  benchmark: string;
  setBenchmark: (id: string) => void;
}) {
  const { record } = detail;
  const members = record.groupMembers || [];
  const groups = detail.labelGroups || [];
  const [draft, setDraft] = useState<ResearchLabelGroup | null>(null);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState('');
  const [confirm, setConfirm] = useState(false);
  const items = Array.from(
    new Set([record.targetAsin, ...(detail.competitors || []).map((c) => c.product.asin)])
  );
  function edit(g: ResearchLabelGroup) {
    setDraft(g);
    setConfirm(false);
    setMessage('');
  }
  async function save(archive = false) {
    if (!draft || busy) return;
    if (archive && !confirm) {
      setConfirm(true);
      return;
    }
    setBusy(true);
    setMessage('');
    try {
      await saveResearchGroup(record, draft, archive);
      setDraft(null);
      setBenchmark('');
      await refresh();
      setMessage(archive ? '分组已归档，原方案保留快照。' : '分组已保存。');
    } catch (e) {
      setMessage(e instanceof Error ? e.message : '保存失败，请刷新重试。');
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className='rounded-lg border p-3 text-xs space-y-2'>
      {record.archived ? (
        <div role='status' className='font-medium text-amber-700'>
          历史调研 #{record.id} ·
          只读。早期拆分仅留有成员关系，缺失的历史结论和竞品未还原。商品信息显示当前值。
        </div>
      ) : null}
      {detail.historicalGroupIds?.length ? (
        <div className='flex flex-wrap items-center gap-2'>
          历史组合
          {detail.historicalGroupIds.map((id) => (
            <Button type='button' size='sm' variant='outline' key={id} onClick={() => history(id)}>
              查看 #{id}
            </Button>
          ))}
        </div>
      ) : null}
      <div className='flex flex-wrap items-center gap-2'>
        <strong>商品分组</strong>
        {groups.map((g) => (
          <Button key={g.id} type='button' size='sm' variant='outline' onClick={() => edit(g)}>
            <span className='size-2 rounded-full' style={{ backgroundColor: g.color }} />
            {g.name} · {g.asins?.length || 0}
          </Button>
        ))}
        {canWrite ? (
          <Button
            type='button'
            size='sm'
            variant='outline'
            onClick={() =>
              edit({ id: '0', name: '', color: '#e11d48', sortOrder: groups.length, asins: [] })
            }
          >
            新建分组
          </Button>
        ) : null}
      </div>
      {draft ? (
        <fieldset className='space-y-2 rounded-md bg-muted/40 p-3' disabled={busy}>
          <legend className='font-medium'>{draft.id === '0' ? '新建分组' : '分组详情'}</legend>
          <div className='flex flex-wrap items-center gap-2'>
            <label>
              名称{' '}
              <input
                aria-label='分组名称'
                disabled={!canWrite}
                className='rounded border bg-background p-1'
                value={draft.name}
                maxLength={80}
                onChange={(e) => setDraft({ ...draft, name: e.target.value })}
              />
            </label>
            <label>
              颜色{' '}
              <input
                aria-label='分组颜色'
                disabled={!canWrite}
                type='color'
                value={draft.color}
                onChange={(e) => setDraft({ ...draft, color: e.target.value })}
              />
            </label>
            <label>
              排序{' '}
              <input
                aria-label='分组排序'
                disabled={!canWrite}
                className='w-16 rounded border bg-background p-1'
                type='number'
                min={0}
                value={draft.sortOrder || 0}
                onChange={(e) => setDraft({ ...draft, sortOrder: Number(e.target.value) })}
              />
            </label>
          </div>
          <div className='max-h-40 overflow-auto flex flex-wrap gap-3'>
            {items.map((asin) => (
              <label className='flex items-center gap-1' key={asin}>
                <input
                  aria-label={`选择商品 ${asin}`}
                  type='checkbox'
                  disabled={!canWrite}
                  checked={draft.asins?.includes(asin) || false}
                  onChange={(e) =>
                    setDraft({
                      ...draft,
                      asins: e.target.checked
                        ? [...(draft.asins || []), asin]
                        : (draft.asins || []).filter((a) => a !== asin)
                    })
                  }
                />
                {asin}
              </label>
            ))}
          </div>
          <div className='flex flex-wrap gap-2'>
            {canWrite ? (
              <Button
                type='button'
                size='sm'
                disabled={!draft.name.trim()}
                onClick={() => void save()}
              >
                保存分组
              </Button>
            ) : null}
            {canWrite && draft.id !== '0' ? (
              <Button type='button' size='sm' variant='outline' onClick={() => void save(true)}>
                {confirm ? '确认归档该组' : '归档分组'}
              </Button>
            ) : null}
            <Button type='button' size='sm' variant='outline' onClick={() => setDraft(null)}>
              关闭
            </Button>
          </div>
        </fieldset>
      ) : null}
      {canWrite ? (
        <div className='flex flex-wrap items-center gap-3'>
          {members.length ? (
            <label>
              新增方案和手工洞察归属{' '}
              <select
                className='rounded border bg-background p-1'
                value={owner}
                onChange={(e) => setOwner(e.target.value)}
              >
                {members.map((m) => (
                  <option value={m.id} key={m.id}>
                    {m.asin} · #{m.id}
                  </option>
                ))}
                <option value={record.id}>仅当前组合 · 拆分后归档</option>
              </select>
            </label>
          ) : null}
          {groups.length ? (
            <label>
              保存成本方案时的对标范围{' '}
              <select
                className='rounded border bg-background p-1'
                value={benchmark}
                onChange={(e) => setBenchmark(e.target.value)}
              >
                <option value=''>新方案用全盘，已有方案保持原设置</option>
                <option value='0'>全盘</option>
                {groups.map((g) => (
                  <option disabled={!g.asins?.length} value={g.id} key={g.id}>
                    {g.name}
                  </option>
                ))}
              </select>
            </label>
          ) : null}
        </div>
      ) : null}
      {message ? <p role='status'>{message}</p> : null}
    </div>
  );
}
