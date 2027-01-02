'use client';

import { useId, useState } from 'react';
import { Button } from '@/components/ui/button';
import { extractAsins } from '@/lib/asin';
import type { ResearchDetail, ResearchLabelGroup } from '../types';
import { saveResearchGroup } from '../service';

export function RoundGroups({
  detail,
  activeGroupId,
  onSelectGroup,
  canWrite,
  refresh,
  history,
  owner,
  setOwner,
  benchmark,
  setBenchmark
}: {
  detail: ResearchDetail;
  activeGroupId: string;
  onSelectGroup?: (id: string) => void;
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
  const [asinPasteInput, setAsinPasteInput] = useState('');
  const [asinPasteStatus, setAsinPasteStatus] = useState('');
  const editorId = useId();
  const [collapsed, setCollapsed] = useState(false);
  const [pending, setPending] = useState<ResearchLabelGroup | null>(null);
  const [original, setOriginal] = useState<ResearchLabelGroup | null>(null);
  const dirty = Boolean(
    draft &&
    original &&
    (asinPasteInput.trim() ||
      draft.name !== original.name ||
      draft.color !== original.color ||
      draft.sortOrder !== original.sortOrder ||
      (draft.asins ?? []).length !== (original.asins ?? []).length ||
      draft.asins?.some((asin) => !original.asins?.includes(asin)))
  );
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState('');
  const [confirm, setConfirm] = useState(false);
  const items = Array.from(
    new Set([record.targetAsin, ...(detail.competitors || []).map((c) => c.product.asin)])
  );
  const itemByUpper = new Map(items.map((asin) => [asin.toUpperCase(), asin]));

  function applyPastedAsins(rawText: string) {
    if (!draft || !canWrite) return false;
    const parsed = extractAsins(rawText);
    if (parsed.length === 0) {
      if (rawText.trim()) {
        setAsinPasteStatus('未识别到有效 10 位 ASIN，请检查输入内容。');
      }
      return false;
    }
    const existingSet = new Set(draft.asins || []);
    const matched: string[] = [];
    const newlyAdded: string[] = [];
    const unmatched: string[] = [];
    for (const code of parsed) {
      const canonical = itemByUpper.get(code);
      if (!canonical) {
        unmatched.push(code);
        continue;
      }
      matched.push(canonical);
      if (!existingSet.has(canonical)) {
        existingSet.add(canonical);
        newlyAdded.push(canonical);
      }
    }
    if (newlyAdded.length > 0) {
      setDraft({ ...draft, asins: Array.from(existingSet) });
    }
    setAsinPasteInput('');
    if (matched.length === 0) {
      setAsinPasteStatus(`未在当前商品列表中找到匹配 ASIN（共识别 ${parsed.length} 个）。`);
    } else if (unmatched.length > 0) {
      const preview = unmatched.slice(0, 3).join('、') + (unmatched.length > 3 ? '…' : '');
      setAsinPasteStatus(
        `已自动勾选 ${matched.length} 个匹配 ASIN${newlyAdded.length < matched.length ? `（新增 ${newlyAdded.length} 个）` : ''}；${unmatched.length} 个不在当前商品中：${preview}`
      );
    } else {
      setAsinPasteStatus(
        `已自动勾选 ${matched.length} 个匹配 ASIN${newlyAdded.length < matched.length ? `（新增 ${newlyAdded.length} 个）` : ''}。`
      );
    }
    return true;
  }

  function toggleEditor(g: ResearchLabelGroup) {
    if (busy) return;
    setConfirm(false);
    if (draft?.id === g.id) {
      setPending(null);
      setCollapsed(!collapsed);
    } else if (dirty) {
      setPending(g);
      setCollapsed(false);
    } else {
      edit(g);
    }
  }
  function edit(g: ResearchLabelGroup | null) {
    setPending(null);
    setCollapsed(false);
    setOriginal(g);
    setDraft(g);
    setAsinPasteInput('');
    setAsinPasteStatus('');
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
      edit(null);
      setBenchmark('');
      await refresh();
      if (archive && activeGroupId === draft.id) onSelectGroup?.('');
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
        {onSelectGroup && groups.length > 0 ? (
          <Button
            type='button'
            size='sm'
            variant={activeGroupId ? 'outline' : 'default'}
            aria-pressed={!activeGroupId}
            onClick={() => onSelectGroup('')}
          >
            全部商品 ({items.length})
          </Button>
        ) : null}
        {groups.map((g) => {
          const selected = activeGroupId === g.id && Boolean(onSelectGroup);
          const isEditingThis = draft?.id === g.id && !collapsed;
          return (
            <div key={g.id} className='inline-flex items-center gap-1'>
              <Button
                type='button'
                size='sm'
                variant={selected ? 'default' : 'outline'}
                aria-pressed={onSelectGroup ? selected : undefined}
                disabled={!onSelectGroup}
                onClick={() => onSelectGroup?.(selected ? '' : g.id)}
              >
                <span
                  aria-hidden='true'
                  className='size-2 rounded-full'
                  style={{ backgroundColor: g.color }}
                />
                {g.name} · {g.asins?.length || 0}
              </Button>
              {canWrite ? (
                <Button
                  type='button'
                  size='xs'
                  variant={isEditingThis ? 'secondary' : 'ghost'}
                  aria-expanded={isEditingThis}
                  aria-controls={editorId}
                  disabled={busy}
                  aria-label={`${isEditingThis ? '收起编辑' : '编辑分组'} ${g.name}`}
                  onClick={() => toggleEditor(g)}
                >
                  {isEditingThis ? '收起' : '编辑'}
                </Button>
              ) : null}
            </div>
          );
        })}
        {canWrite ? (
          <Button
            type='button'
            size='sm'
            variant={draft?.id === '0' && !collapsed ? 'secondary' : 'outline'}
            disabled={busy}
            aria-expanded={draft?.id === '0' && !collapsed}
            aria-controls={editorId}
            onClick={() =>
              toggleEditor({
                id: '0',
                name: '',
                color: '#e11d48',
                sortOrder: groups.length,
                asins: []
              })
            }
          >
            {draft?.id === '0' && !collapsed ? '收起新建分组' : '新建分组'}
          </Button>
        ) : null}
      </div>
      {collapsed && dirty ? (
        <span role='status'>有未保存的分组修改，展开后可继续编辑。</span>
      ) : null}
      <div id={editorId} hidden={!draft || collapsed}>
        {pending ? (
          <div role='alert' className='flex flex-wrap items-center gap-2 text-amber-700'>
            当前分组有未保存的修改。要放弃修改并
            {pending.id === '0' ? '新建分组' : `编辑「${pending.name}」`}吗？
            <Button type='button' size='sm' variant='outline' onClick={() => setPending(null)}>
              继续编辑
            </Button>
            <Button type='button' size='sm' variant='destructive' onClick={() => edit(pending)}>
              放弃修改并切换
            </Button>
          </div>
        ) : null}
        {draft ? (
          <fieldset
            className='space-y-2 rounded-md bg-muted/40 p-3'
            disabled={busy || Boolean(pending)}
          >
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
            {canWrite ? (
              <div className='space-y-1'>
                <div className='flex flex-wrap items-center gap-2'>
                  <input
                    type='text'
                    aria-label='粘贴或输入多个 ASIN 自动勾选'
                    placeholder='直接粘贴多个 ASIN 自动解析勾选（支持换行/空格/逗号）'
                    className='min-w-[16rem] flex-1 rounded border bg-background px-2 py-1 text-xs'
                    value={asinPasteInput}
                    onChange={(e) => {
                      setAsinPasteInput(e.target.value);
                      if (asinPasteStatus) setAsinPasteStatus('');
                    }}
                    onPaste={(e) => {
                      const pasted = e.clipboardData?.getData('text');
                      if (!pasted) return;
                      const parsed = extractAsins(pasted);
                      if (parsed.length > 0) {
                        e.preventDefault();
                        applyPastedAsins(pasted);
                      }
                    }}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        e.preventDefault();
                        applyPastedAsins(asinPasteInput);
                      }
                    }}
                  />
                  <Button
                    type='button'
                    size='xs'
                    variant='outline'
                    disabled={!asinPasteInput.trim()}
                    onClick={() => applyPastedAsins(asinPasteInput)}
                  >
                    解析勾选
                  </Button>
                  {(draft.asins?.length || 0) > 0 ? (
                    <Button
                      type='button'
                      size='xs'
                      variant='ghost'
                      onClick={() => {
                        setDraft({ ...draft, asins: [] });
                        setAsinPasteStatus('已清空勾选。');
                      }}
                    >
                      清空已选 ({draft.asins?.length || 0})
                    </Button>
                  ) : null}
                </div>
                {asinPasteStatus ? (
                  <p role='status' className='text-[11px] text-muted-foreground'>
                    {asinPasteStatus}
                  </p>
                ) : null}
              </div>
            ) : null}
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
              <Button type='button' size='sm' variant='outline' onClick={() => edit(null)}>
                关闭
              </Button>
            </div>
          </fieldset>
        ) : null}
      </div>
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
