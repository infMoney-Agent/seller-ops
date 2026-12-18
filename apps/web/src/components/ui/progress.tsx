'use client';

import { Progress as ProgressPrimitive } from '@base-ui/react/progress';
import { cva, type VariantProps } from 'class-variance-authority';

import { cn } from '@/lib/utils';

const progressTrackVariants = cva(
  'ui-progress-track relative flex w-full items-center overflow-hidden rounded-full bg-muted',
  {
    variants: {
      size: {
        sm: 'h-1',
        default: 'h-1.5'
      }
    },
    defaultVariants: {
      size: 'default'
    }
  }
);

const progressIndicatorVariants = cva(
  'h-full rounded-full transition-[width] duration-300 ease-out',
  {
    variants: {
      tone: {
        default: 'bg-primary',
        warning: 'bg-amber-500',
        success: 'bg-emerald-600 dark:bg-emerald-500',
        muted: 'bg-muted-foreground/60'
      }
    },
    defaultVariants: {
      tone: 'default'
    }
  }
);

type ProgressProps = Omit<ProgressPrimitive.Root.Props, 'value'> &
  VariantProps<typeof progressTrackVariants> &
  VariantProps<typeof progressIndicatorVariants> & {
    value?: number | null;
    trackClassName?: string;
    indicatorClassName?: string;
  };

function Progress({
  className,
  children,
  value = null,
  size = 'default',
  tone = 'default',
  trackClassName,
  indicatorClassName,
  ...props
}: ProgressProps) {
  const isIndeterminate = value === null || value === undefined;

  return (
    <ProgressPrimitive.Root
      value={value}
      data-slot='progress'
      className={cn('flex flex-wrap gap-2', className)}
      {...props}
    >
      {children}
      <ProgressTrack size={size} className={trackClassName}>
        <ProgressIndicator
          tone={tone}
          className={cn(isIndeterminate && 'ui-progress-indeterminate', indicatorClassName)}
        />
      </ProgressTrack>
    </ProgressPrimitive.Root>
  );
}

function ProgressTrack({
  className,
  size,
  ...props
}: ProgressPrimitive.Track.Props & VariantProps<typeof progressTrackVariants>) {
  return (
    <ProgressPrimitive.Track
      className={cn(progressTrackVariants({ size }), className)}
      data-slot='progress-track'
      {...props}
    />
  );
}

function ProgressIndicator({
  className,
  tone,
  ...props
}: ProgressPrimitive.Indicator.Props & VariantProps<typeof progressIndicatorVariants>) {
  return (
    <ProgressPrimitive.Indicator
      data-slot='progress-indicator'
      className={cn(progressIndicatorVariants({ tone }), className)}
      {...props}
    />
  );
}

function ProgressLabel({ className, ...props }: ProgressPrimitive.Label.Props) {
  return (
    <ProgressPrimitive.Label
      className={cn('text-sm font-medium', className)}
      data-slot='progress-label'
      {...props}
    />
  );
}

function ProgressValue({ className, ...props }: ProgressPrimitive.Value.Props) {
  return (
    <ProgressPrimitive.Value
      className={cn('ml-auto text-sm text-muted-foreground tabular-nums', className)}
      data-slot='progress-value'
      {...props}
    />
  );
}

export { Progress, ProgressTrack, ProgressIndicator, ProgressLabel, ProgressValue };
