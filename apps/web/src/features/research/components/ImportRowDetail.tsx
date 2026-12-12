'use client';

import { cn } from '@/lib/utils';

const FIELD_LABELS: Record<string, string> = {
  parent_asin: '父 ASIN',
  title: '标题',
  price: '售价',
  fulfillment: '配送方式',
  launch_date: '上架日期',
  rating: '评分',
  review_count: '评论数',
  monthly_sales: '父体月销量',
  monthly_revenue: '父体月销售额',
  avg_price: '平均单价',
  child_sales: '子体销量',
  child_revenue: '子体销售额',
  child_sales_lower_bound: '子体销量下限',
  child_revenue_lower_bound: '子体销售额下限',
  bsr_rank: 'BSR 排名',
  bsr_category: 'BSR 类目',
  search_volume: '月搜索量',
  purchase_volume: '月购买量',
  purchase_rate: '购买率',
  aba_rank: 'ABA 排名'
};

const MINOR_USD_FIELDS = new Set([
  'price',
  'monthly_revenue',
  'avg_price',
  'child_revenue',
  'child_revenue_lower_bound'
]);

const LOWER_BOUND_FIELDS = new Set(['child_sales_lower_bound', 'child_revenue_lower_bound']);

const ISSUE_REASON_LABELS: Record<string, string> = {
  SOURCE_CONFLICT: '来源不同',
  STALE_SOURCE: '旧快照冲突',
  VALUE_CONFLICT: '数值差异',
  BSR_CATEGORY_CONFLICT: 'BSR 类目来源冲突'
};

const ISSUE_WARNING_LABELS: Record<string, string> = {
  ZERO_AVG_PRICE_IGNORED: '平均单价为 0，已按缺失处理（不覆盖已有价格）',
  ZERO_PRICE_IGNORED: '售价为 0，已按缺失处理（不覆盖已有价格）'
};

function formatFieldValue(field: string, value: unknown): string {
  if (value === null || value === undefined || value === '') return '空';
  const suffix = LOWER_BOUND_FIELDS.has(field) ? '+' : '';
  if (typeof value === 'number' && Number.isFinite(value)) {
    if (MINOR_USD_FIELDS.has(field)) {
      return `$${(value / 100).toLocaleString('en-US', {
        minimumFractionDigits: 2,
        maximumFractionDigits: 2
      })}${suffix}`;
    }
    if (field === 'rating') {
      return `${(value / 100).toFixed(2)}`;
    }
    if (field === 'purchase_rate') {
      return `${(value / 100).toFixed(2)}%`;
    }
    return `${value.toLocaleString('en-US')}${suffix}`;
  }
  const text = String(value);
  return text.length > 48 ? `${text.slice(0, 48)}…` : text;
}

function parseIssueMeta(issues: string[]): {
  conflictByField: Record<string, string>;
  otherIssues: string[];
} {
  const conflictByField: Record<string, string> = {};
  const otherIssues: string[] = [];
  for (const raw of issues) {
    if (raw === 'BSR_CATEGORY_CONFLICT') {
      conflictByField.bsr_category = ISSUE_REASON_LABELS[raw];
      continue;
    }
    const idx = raw.indexOf(':');
    if (idx > 0) {
      const code = raw.slice(0, idx);
      const field = raw.slice(idx + 1);
      if (ISSUE_REASON_LABELS[code]) {
        conflictByField[field] = ISSUE_REASON_LABELS[code];
        continue;
      }
    }
    otherIssues.push(ISSUE_WARNING_LABELS[raw] || raw);
  }
  return { conflictByField, otherIssues };
}

interface ParsedNormalized {
  fields: Record<string, unknown>;
  existing: Record<string, unknown>;
}

function parseNormalized(raw: string): ParsedNormalized | null {
  if (!raw) return null;
  try {
    const parsed = JSON.parse(raw) as {
      fields?: Record<string, unknown>;
      existing?: Record<string, unknown>;
    };
    return {
      fields: parsed.fields && typeof parsed.fields === 'object' ? parsed.fields : {},
      existing: parsed.existing && typeof parsed.existing === 'object' ? parsed.existing : {}
    };
  } catch {
    return null;
  }
}

function isEmptyValue(value: unknown): boolean {
  return value === null || value === undefined || value === '';
}

function isZeroValue(value: unknown): boolean {
  if (typeof value === 'number') return value === 0;
  if (typeof value === 'string') {
    const trimmed = value.trim();
    return trimmed === '0' || trimmed === '0.0' || trimmed === '0.00' || trimmed === '$0.00';
  }
  return false;
}

function isEmptyToZeroDiff(hasExisting: boolean, existing: unknown, incoming: unknown): boolean {
  return (!hasExisting || isEmptyValue(existing)) && isZeroValue(incoming);
}

export function isEmptyToZeroOnlyRow(
  action: string,
  issues: string[],
  normalizedJson: string
): boolean {
  if (action !== 'update' || issues.length > 0) return false;
  const parsed = parseNormalized(normalizedJson);
  if (!parsed) return false;
  const entries = Object.entries(parsed.fields).filter(([, v]) => v !== undefined);
  const changed = entries.filter(([field, incoming]) => {
    if (!(field in parsed.existing)) return true;
    return parsed.existing[field] !== incoming;
  });
  if (changed.length === 0) return false;
  return changed.every(([field, incoming]) =>
    isEmptyToZeroDiff(field in parsed.existing, parsed.existing[field], incoming)
  );
}

interface ImportRowDetailProps {
  action: string;
  issues: string[];
  normalizedJson: string;
}

export default function ImportRowDetail({ action, issues, normalizedJson }: ImportRowDetailProps) {
  const parsed = parseNormalized(normalizedJson);
  const { conflictByField, otherIssues } = parseIssueMeta(issues);

  if (action === 'error') {
    return (
      <div className='space-y-1 text-[11px] text-destructive'>
        {issues.length > 0 ? issues.join('；') : '数据校验失败'}
      </div>
    );
  }

  if (!parsed) {
    return (
      <div className='truncate font-mono text-[11px] text-muted-foreground'>{normalizedJson}</div>
    );
  }

  const entries = Object.entries(parsed.fields).filter(([, v]) => v !== undefined);
  const changedEntries = entries.filter(([field, incoming]) => {
    const hasExisting = field in parsed.existing;
    const existingVal = parsed.existing[field];
    if (!conflictByField[field] && isEmptyToZeroDiff(hasExisting, existingVal, incoming)) {
      return false;
    }
    if (!hasExisting) return action === 'update' || action === 'conflict';
    return existingVal !== incoming;
  });

  if (action === 'conflict' || action === 'update') {
    const diffsToShow =
      changedEntries.length > 0
        ? changedEntries
        : entries.filter(
            ([field, incoming]) =>
              Boolean(conflictByField[field]) ||
              !isEmptyToZeroDiff(field in parsed.existing, parsed.existing[field], incoming)
          );
    if (diffsToShow.length === 0 && otherIssues.length === 0) {
      return <span className='text-[11px] text-muted-foreground'>无有效变更</span>;
    }
    return (
      <div className='space-y-1.5 text-[11px]'>
        {otherIssues.length > 0 ? (
          <div className='text-amber-700 dark:text-amber-300'>{otherIssues.join('；')}</div>
        ) : null}
        <div className='flex flex-col gap-1'>
          {diffsToShow.map(([field, incoming]) => {
            const label = FIELD_LABELS[field] || field;
            const hasExisting = field in parsed.existing;
            const oldText = hasExisting ? formatFieldValue(field, parsed.existing[field]) : '空';
            const newText = formatFieldValue(field, incoming);
            const reason = conflictByField[field];
            const isConflict = Boolean(reason);
            return (
              <div
                key={field}
                className={cn(
                  'flex flex-wrap items-center gap-1.5 rounded px-1.5 py-0.5',
                  isConflict ? 'border border-amber-500/30 bg-amber-500/10' : 'bg-sky-500/10'
                )}
              >
                <span className='font-medium text-foreground'>{label}</span>
                <span className='font-mono text-muted-foreground line-through'>{oldText}</span>
                <span className='text-muted-foreground'>→</span>
                <span
                  className={cn(
                    'font-mono font-semibold',
                    isConflict
                      ? 'text-amber-700 dark:text-amber-300'
                      : 'text-sky-700 dark:text-sky-300'
                  )}
                >
                  {newText}
                </span>
                {reason ? (
                  <span className='rounded bg-amber-500/20 px-1 py-0 text-[10px] text-amber-800 dark:text-amber-200'>
                    {reason}
                  </span>
                ) : null}
              </div>
            );
          })}
        </div>
      </div>
    );
  }

  return (
    <div className='space-y-1.5 text-[11px]'>
      {otherIssues.length > 0 ? (
        <div className='text-amber-700 dark:text-amber-300'>{otherIssues.join('；')}</div>
      ) : null}
      <div className='flex flex-wrap items-center gap-1.5'>
        {entries.length > 0 ? (
          entries.map(([field, val]) => (
            <span
              key={field}
              className='inline-flex items-center gap-1 rounded bg-muted/70 px-1.5 py-0.5 text-muted-foreground'
            >
              <span>{FIELD_LABELS[field] || field}</span>
              <span className='font-mono font-medium text-foreground'>
                {formatFieldValue(field, val)}
              </span>
            </span>
          ))
        ) : (
          <span className='text-muted-foreground'>无变更字段</span>
        )}
      </div>
    </div>
  );
}
