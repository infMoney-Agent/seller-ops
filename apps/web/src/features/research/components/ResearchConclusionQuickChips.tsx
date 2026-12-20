'use client';

import { cn } from '@/lib/utils';
import type { ResearchStatus } from '../types';

export type SuggestedResearchStatus = Exclude<ResearchStatus, 'STATUS_PENDING'>;

export interface QuickResearchConclusion {
  label: string;
  suggestedStatus: SuggestedResearchStatus;
}

const STATUS_DOT_CLASS: Record<SuggestedResearchStatus, string> = {
  STATUS_APPROVED: 'bg-emerald-500',
  STATUS_IN_PROGRESS: 'bg-amber-500',
  STATUS_REJECTED: 'bg-rose-500'
};

const STATUS_HINT_LABEL: Record<SuggestedResearchStatus, string> = {
  STATUS_APPROVED: '建议开发',
  STATUS_IN_PROGRESS: '调研中',
  STATUS_REJECTED: '放弃'
};

export const QUICK_RESEARCH_CONCLUSIONS: QuickResearchConclusion[] = [
  { label: '需求稳定且有差异化，建议立项开发', suggestedStatus: 'STATUS_APPROVED' },
  { label: '评论痛点明确，微创新后具备切入机会', suggestedStatus: 'STATUS_APPROVED' },
  { label: '中高端价格带有空缺，利润空间达标', suggestedStatus: 'STATUS_APPROVED' },
  { label: '新品突围案例多，适合差异化跟进', suggestedStatus: 'STATUS_APPROVED' },
  { label: '待核实 1688 采购成本与模具费用', suggestedStatus: 'STATUS_IN_PROGRESS' },
  { label: '待排查外观专利与侵权合规风险', suggestedStatus: 'STATUS_IN_PROGRESS' },
  { label: '竞品数据待补全后二次复判', suggestedStatus: 'STATUS_IN_PROGRESS' },
  { label: '整体销量偏低，体量不足', suggestedStatus: 'STATUS_REJECTED' },
  { label: '对新品不够友好，突围门槛高', suggestedStatus: 'STATUS_REJECTED' },
  { label: '头部垄断严重，新品难突围', suggestedStatus: 'STATUS_REJECTED' },
  { label: '销量持续下滑，类目需求萎缩', suggestedStatus: 'STATUS_REJECTED' },
  { label: '同质化严重，无明显差异化空间', suggestedStatus: 'STATUS_REJECTED' },
  { label: '价格战激烈，利润空间不足', suggestedStatus: 'STATUS_REJECTED' },
  { label: '强季节性波动，备货与滞销风险高', suggestedStatus: 'STATUS_REJECTED' },
  { label: '专利/侵权或认证合规风险过高', suggestedStatus: 'STATUS_REJECTED' }
];

export const QUICK_TREND_NOTES: string[] = [
  '需求稳定增长',
  '全年稳定，季节性弱',
  '整体销量偏低，体量不足',
  '季节性明显，旺季集中',
  '销量同比下滑',
  '搜索量见顶回落'
];

export const QUICK_DIFF_NOTES: string[] = [
  '评论痛点集中，可针对性改进',
  '外观/材质/配件可微创新',
  '存在中高端价格带空缺',
  '对新品不友好，起量门槛高',
  '同质化严重，难拉开差距',
  '头部品牌垄断，新品占比低'
];

const CONCLUSION_STATUS_BY_LABEL = new Map<string, SuggestedResearchStatus>(
  QUICK_RESEARCH_CONCLUSIONS.map((item) => [item.label, item.suggestedStatus])
);

function splitNoteSegments(value: string): string[] {
  return value
    .split(/[；;]/)
    .map((part) => part.trim())
    .filter(Boolean);
}

export function hasNotePhrase(current: string, phrase: string): boolean {
  return splitNoteSegments(current).includes(phrase);
}

export function toggleNotePhrase(current: string, phrase: string): string {
  const segments = splitNoteSegments(current);
  if (segments.includes(phrase)) {
    return segments.filter((part) => part !== phrase).join('；');
  }
  return [...segments, phrase].join('；');
}

export function applyQuickConclusion(
  currentSummary: string,
  label: string,
  suggestedStatus: SuggestedResearchStatus
): string {
  const segments = splitNoteSegments(currentSummary);
  if (segments.includes(label)) {
    return segments.filter((part) => part !== label).join('；');
  }
  // Remove preset phrases from a conflicting status so switching e.g. 放弃 -> 建议开发 stays clean.
  const compatible = segments.filter((part) => {
    const presetStatus = CONCLUSION_STATUS_BY_LABEL.get(part);
    return !presetStatus || presetStatus === suggestedStatus;
  });
  return [...compatible, label].join('；');
}

export function ResearchConclusionQuickChips({
  currentSummary,
  disabled,
  onPick
}: {
  currentSummary: string;
  disabled?: boolean;
  onPick: (nextSummary: string, suggestedStatus: SuggestedResearchStatus) => void;
}) {
  return (
    <div className='space-y-1.5'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <span className='text-xs font-medium text-muted-foreground'>
          常用结论快捷填入（同类可多选拼接）
        </span>
        <span className='flex items-center gap-2.5 text-[11px] text-muted-foreground'>
          <span className='inline-flex items-center gap-1'>
            <span aria-hidden='true' className='size-1.5 rounded-full bg-emerald-500' />
            建议开发
          </span>
          <span className='inline-flex items-center gap-1'>
            <span aria-hidden='true' className='size-1.5 rounded-full bg-amber-500' />
            调研中
          </span>
          <span className='inline-flex items-center gap-1'>
            <span aria-hidden='true' className='size-1.5 rounded-full bg-rose-500' />
            放弃
          </span>
        </span>
      </div>
      <div role='group' aria-label='常用调研结论快捷标签' className='flex flex-wrap gap-1.5'>
        {QUICK_RESEARCH_CONCLUSIONS.map((chip) => {
          const active = hasNotePhrase(currentSummary, chip.label);
          return (
            // ui-guard-ignore: quick conclusion selectable chip
            <button
              key={chip.label}
              type='button'
              aria-pressed={active}
              disabled={disabled}
              title={`点击填入或取消，并切换为「${STATUS_HINT_LABEL[chip.suggestedStatus]}」`}
              onClick={() =>
                onPick(
                  applyQuickConclusion(currentSummary, chip.label, chip.suggestedStatus),
                  chip.suggestedStatus
                )
              }
              className={cn(
                'inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50',
                active
                  ? 'border-primary bg-primary/10 font-medium text-foreground'
                  : 'border-border bg-background text-muted-foreground hover:bg-muted hover:text-foreground'
              )}
            >
              <span
                aria-hidden='true'
                className={cn(
                  'size-1.5 shrink-0 rounded-full',
                  STATUS_DOT_CLASS[chip.suggestedStatus]
                )}
              />
              <span>{chip.label}</span>
            </button>
          );
        })}
      </div>
    </div>
  );
}

export function ResearchFieldQuickChips({
  ariaLabel,
  phrases,
  currentValue,
  disabled,
  onToggle
}: {
  ariaLabel: string;
  phrases: string[];
  currentValue: string;
  disabled?: boolean;
  onToggle: (nextValue: string) => void;
}) {
  return (
    <div role='group' aria-label={ariaLabel} className='flex flex-wrap gap-1'>
      {phrases.map((phrase) => {
        const active = hasNotePhrase(currentValue, phrase);
        return (
          // ui-guard-ignore: quick field phrase toggle chip
          <button
            key={phrase}
            type='button'
            aria-pressed={active}
            disabled={disabled}
            onClick={() => onToggle(toggleNotePhrase(currentValue, phrase))}
            className={cn(
              'rounded-full border px-2 py-0.5 text-[11px] transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50',
              active
                ? 'border-primary bg-primary/10 font-medium text-foreground'
                : 'border-border bg-background text-muted-foreground hover:bg-muted hover:text-foreground'
            )}
          >
            {phrase}
          </button>
        );
      })}
    </div>
  );
}
