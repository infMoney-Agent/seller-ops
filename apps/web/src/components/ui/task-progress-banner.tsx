'use client';

import type { ReactNode } from 'react';

import { Icons } from '@/components/icons';
import { Progress } from '@/components/ui/progress';
import { cn } from '@/lib/utils';

export type TaskProgressStatus = 'running' | 'paused' | 'done' | 'stopped';

interface TaskProgressBannerProps {
  status: TaskProgressStatus;
  title: ReactNode;
  meta?: ReactNode;
  ariaLabel: string;
  /** Pass null/undefined for an indeterminate progress bar. */
  value?: number | null;
  max?: number;
  showPercent?: boolean;
  actions?: ReactNode;
  children?: ReactNode;
  className?: string;
}

const containerToneMap: Record<TaskProgressStatus, string> = {
  running: 'border-primary/25 bg-primary/[0.04]',
  paused: 'border-amber-500/35 bg-amber-500/[0.06]',
  done: 'border-emerald-500/30 bg-emerald-500/[0.05]',
  stopped: 'border-border bg-muted/30'
};

const progressToneMap: Record<TaskProgressStatus, 'default' | 'warning' | 'success' | 'muted'> = {
  running: 'default',
  paused: 'warning',
  done: 'success',
  stopped: 'muted'
};

export function TaskProgressBanner({
  status,
  title,
  meta,
  ariaLabel,
  value = null,
  max = 100,
  showPercent = true,
  actions,
  children,
  className
}: TaskProgressBannerProps) {
  const safeMax = Math.max(1, max);
  const clampedValue =
    value === null || value === undefined ? null : Math.min(safeMax, Math.max(0, value));
  const percent = clampedValue === null ? null : Math.round((clampedValue / safeMax) * 100);

  return (
    <div
      role='status'
      aria-live='polite'
      className={cn(
        'space-y-2.5 rounded-xl border p-3 text-xs transition-colors',
        containerToneMap[status],
        className
      )}
    >
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div className='flex min-w-0 flex-wrap items-center gap-1.5'>
          {status === 'running' ? (
            <Icons.spinner className='size-3.5 shrink-0 animate-spin text-primary' />
          ) : status === 'paused' ? (
            <Icons.warning className='size-3.5 shrink-0 text-amber-600 dark:text-amber-400' />
          ) : status === 'done' ? (
            <Icons.circleCheck className='size-3.5 shrink-0 text-emerald-600 dark:text-emerald-400' />
          ) : (
            <Icons.ecomPause className='size-3.5 shrink-0 text-muted-foreground' />
          )}
          <span className='font-medium text-foreground'>{title}</span>
          {meta ? <span className='text-muted-foreground tabular-nums'>{meta}</span> : null}
        </div>

        <div className='flex shrink-0 flex-wrap items-center gap-1.5'>
          {showPercent && percent !== null ? (
            <span className='mr-0.5 font-medium text-muted-foreground tabular-nums'>
              {percent}%
            </span>
          ) : null}
          {actions}
        </div>
      </div>

      <Progress
        aria-label={ariaLabel}
        value={clampedValue}
        max={safeMax}
        tone={progressToneMap[status]}
      />

      {children}
    </div>
  );
}
