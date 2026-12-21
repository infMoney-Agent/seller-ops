'use client';

import { cn } from '@/lib/utils';
import {
  QUICK_DIFF_NOTES,
  QUICK_RESEARCH_CONCLUSIONS,
  QUICK_TREND_NOTES,
  applyQuickConclusion,
  getQuickConclusionsForStatus,
  hasNotePhrase,
  pruneConflictingQuickConclusions,
  toggleNotePhrase,
  type QuickResearchConclusion,
  type SuggestedResearchStatus
} from '../conclusion-quick-chips';
import type { ResearchStatus } from '../types';

export {
  QUICK_DIFF_NOTES,
  QUICK_RESEARCH_CONCLUSIONS,
  QUICK_TREND_NOTES,
  applyQuickConclusion,
  getQuickConclusionsForStatus,
  hasNotePhrase,
  pruneConflictingQuickConclusions,
  toggleNotePhrase,
  type QuickResearchConclusion,
  type SuggestedResearchStatus
};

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

export function ResearchConclusionQuickChips({
  selectedStatus,
  currentSummary,
  disabled,
  onPick
}: {
  selectedStatus: ResearchStatus;
  currentSummary: string;
  disabled?: boolean;
  onPick: (nextSummary: string, suggestedStatus: SuggestedResearchStatus) => void;
}) {
  const visibleConclusions = getQuickConclusionsForStatus(selectedStatus);
  const isFilteredByStatus = selectedStatus !== 'STATUS_PENDING';

  return (
    <div className='space-y-1.5'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <span className='text-xs font-medium text-muted-foreground'>
          常用结论快捷填入（同类可多选拼接）
        </span>
        {isFilteredByStatus ? (
          <span className='inline-flex items-center gap-1 text-[11px] text-muted-foreground'>
            <span>仅显示</span>
            <span
              aria-hidden='true'
              className={cn('size-1.5 rounded-full', STATUS_DOT_CLASS[selectedStatus])}
            />
            <span className='font-medium text-foreground'>{STATUS_HINT_LABEL[selectedStatus]}</span>
          </span>
        ) : (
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
        )}
      </div>
      <div
        role='group'
        aria-label={
          isFilteredByStatus
            ? `常用调研结论快捷标签（${STATUS_HINT_LABEL[selectedStatus]}）`
            : '常用调研结论快捷标签'
        }
        className='flex flex-wrap gap-1.5'
      >
        {visibleConclusions.map((chip) => {
          const active = hasNotePhrase(currentSummary, chip.label);
          return (
            // ui-guard-ignore: quick conclusion selectable chip
            <button
              key={chip.label}
              type='button'
              aria-pressed={active}
              disabled={disabled}
              title={
                isFilteredByStatus
                  ? `点击填入或取消「${chip.label}」`
                  : `点击填入或取消，并切换为「${STATUS_HINT_LABEL[chip.suggestedStatus]}」`
              }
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
