'use client';

import { Button } from '@/components/ui/button';
/* oxlint-disable jsx-a11y/no-noninteractive-tabindex -- Scrollable <pre role="region"> blocks require tabindex="0" for keyboard scrolling per Modern Web Guidance html guide. */

import type { ExtensionApiResponseCapture } from '@/lib/extension-bridge';
import { cn } from '@/lib/utils';

const FIELD_LABELS: Record<string, string> = {
  parent_asin: '父 ASIN',
  title: '标题',
  seller_name: '卖家名称',
  seller_region: '卖家地区',
  image_url: '商品图片',
  price_as_of: '价格采集时间',
  price: '售价',
  fulfillment: '配送方式',
  launch_date: '上架日期',
  rating: '评分',
  review_count: '评论数',
  all_traffic_keywords: '全部流量词',
  organic_keywords: '自然搜索词',
  ad_keywords: '广告流量词（分项合计）',
  recommended_keywords: '搜索推荐词（分项合计）',
  monthly_sales: '父体月销量',
  monthly_revenue: '父体月销售额',
  avg_price: '平均单价',
  child_sales: '子体销量',
  child_revenue: '子体销售额',
  bsr_rank: 'BSR 排名',
  bsr_category: 'BSR 类目',
  search_volume: '月搜索量',
  purchase_volume: '月购买量',
  purchase_rate: '购买率',
  aba_rank: 'ABA 排名'
};

const TRAFFIC_FIELDS = new Set([
  'all_traffic_keywords',
  'organic_keywords',
  'ad_keywords',
  'recommended_keywords'
]);

const MINOR_USD_FIELDS = new Set(['price', 'monthly_revenue', 'avg_price', 'child_revenue']);

const LOWER_BOUND_FLAG_BY_FIELD: Record<string, string> = {
  child_sales: 'child_sales_is_lower_bound',
  child_revenue: 'child_revenue_is_lower_bound'
};

const LOWER_BOUND_FLAG_FIELDS = new Set(Object.values(LOWER_BOUND_FLAG_BY_FIELD));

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

export const EMPTY_METRIC_ROW_ISSUE = 'EMPTY_METRIC_ROW';

const SKIPPABLE_EMPTY_ROW_ALLOWED_ISSUES = new Set([
  EMPTY_METRIC_ROW_ISSUE,
  'ZERO_AVG_PRICE_IGNORED',
  'ZERO_PRICE_IGNORED'
]);

export const IMPORT_ACTION_BADGES: Record<string, { label: string; className: string }> = {
  insert: { label: '新增', className: 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300' },
  update: { label: '更新', className: 'bg-sky-500/15 text-sky-700 dark:text-sky-300' },
  noop: { label: '无变化', className: 'bg-muted text-muted-foreground' },
  skipped: { label: '已跳过', className: 'bg-muted text-muted-foreground' },
  conflict: { label: '冲突', className: 'bg-amber-500/15 text-amber-700 dark:text-amber-300' },
  error: { label: '错误', className: 'bg-destructive/15 text-destructive' }
};

export function isSkippableEmptyMetricRow(action: string, issues: string[]): boolean {
  return (
    action === 'error' &&
    issues.includes(EMPTY_METRIC_ROW_ISSUE) &&
    issues.every((issue) => SKIPPABLE_EMPTY_ROW_ALLOWED_ISSUES.has(issue))
  );
}

function isLowerBoundFlag(source: Record<string, unknown>, field: string): boolean {
  const flagField = LOWER_BOUND_FLAG_BY_FIELD[field];
  return flagField ? Boolean(source[flagField]) : false;
}

function formatFieldValue(field: string, value: unknown, isLowerBound = false): string {
  if (value === null || value === undefined || value === '') return '空';
  const suffix = isLowerBound ? '+' : '';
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

export type EmptyRowVerdict = 'confirmed_empty' | 'unmapped_non_empty' | 'no_metric_columns';

interface EmptyRowDiagnostic {
  verdict?: string;
  present_metric_cols?: number;
  metric_raw_values?: Record<string, string>;
  unmapped_non_empty?: Record<string, string>;
}

interface ParsedNormalized {
  fields: Record<string, unknown>;
  existing: Record<string, unknown>;
  rawCells?: Record<string, string>;
  emptyDiagnostic?: EmptyRowDiagnostic;
}

function parseNormalized(raw: string): ParsedNormalized | null {
  if (!raw) return null;
  try {
    const parsed = JSON.parse(raw) as {
      fields?: Record<string, unknown>;
      existing?: Record<string, unknown>;
      raw_cells?: Record<string, string>;
      empty_diagnostic?: EmptyRowDiagnostic;
    };
    return {
      fields: parsed.fields && typeof parsed.fields === 'object' ? parsed.fields : {},
      existing: parsed.existing && typeof parsed.existing === 'object' ? parsed.existing : {},
      rawCells:
        parsed.raw_cells && typeof parsed.raw_cells === 'object' ? parsed.raw_cells : undefined,
      emptyDiagnostic:
        parsed.empty_diagnostic && typeof parsed.empty_diagnostic === 'object'
          ? parsed.empty_diagnostic
          : undefined
    };
  } catch {
    return null;
  }
}

export function getEmptyRowVerdict(normalizedJson: string): EmptyRowVerdict | null {
  const verdict = parseNormalized(normalizedJson)?.emptyDiagnostic?.verdict;
  if (
    verdict === 'confirmed_empty' ||
    verdict === 'unmapped_non_empty' ||
    verdict === 'no_metric_columns'
  ) {
    return verdict;
  }
  return null;
}

function findMatchedApiPayload(
  apiResponses: ExtensionApiResponseCapture[] | undefined,
  entityKey: string | undefined
): Array<{ endpoint: string; payload: unknown; isRowMatch: boolean }> {
  if (!apiResponses?.length) return [];
  const candidates = entityKey
    ? Array.from(new Set([entityKey, entityKey.toLowerCase(), entityKey.toUpperCase()]))
    : [];
  const matched: Array<{ endpoint: string; payload: unknown; isRowMatch: boolean }> = [];
  for (const capture of apiResponses) {
    let found: unknown;
    if (capture.byEntityKey && candidates.length > 0) {
      for (const key of candidates) {
        if (key in capture.byEntityKey) {
          found = capture.byEntityKey[key];
          break;
        }
      }
    }
    if (found !== undefined) {
      matched.push({ endpoint: capture.endpoint, payload: found, isRowMatch: true });
    } else if (capture.summary || capture.rawSample !== undefined) {
      matched.push({
        endpoint: capture.endpoint,
        payload: capture.rawSample ?? capture.summary,
        isRowMatch: false
      });
    }
  }
  return matched;
}

function formatJsonPreview(value: unknown): string {
  if (typeof value === 'string') return value;
  try {
    const serialized = JSON.stringify(value, null, 2);
    return serialized.length > 2000 ? `${serialized.slice(0, 2000)}\n…（已截断）` : serialized;
  } catch {
    return String(value);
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
  const entries = Object.entries(parsed.fields).filter(
    ([field, v]) => v !== undefined && !LOWER_BOUND_FLAG_FIELDS.has(field)
  );
  const changed = entries.filter(([field, incoming]) => {
    if (!(field in parsed.existing)) return true;
    if (parsed.existing[field] !== incoming) return true;
    return isLowerBoundFlag(parsed.existing, field) !== isLowerBoundFlag(parsed.fields, field);
  });
  if (changed.length === 0) return false;
  return changed.every(
    ([field, incoming]) =>
      !TRAFFIC_FIELDS.has(field) &&
      isEmptyToZeroDiff(field in parsed.existing, parsed.existing[field], incoming)
  );
}

interface ImportRowDetailProps {
  action: string;
  issues: string[];
  normalizedJson: string;
  rowNumber?: number;
  entityKey?: string;
  apiResponses?: ExtensionApiResponseCapture[];
  onSkipEmptyRow?: () => void;
  skipping?: boolean;
  skipDisabled?: boolean;
}

export default function ImportRowDetail({
  action,
  issues,
  normalizedJson,
  rowNumber,
  entityKey,
  apiResponses,
  onSkipEmptyRow,
  skipping = false,
  skipDisabled = false
}: ImportRowDetailProps) {
  const parsed = parseNormalized(normalizedJson);
  const { conflictByField, otherIssues } = parseIssueMeta(issues);

  if (action === 'error') {
    const canSkip = isSkippableEmptyMetricRow(action, issues) && Boolean(onSkipEmptyRow);
    const skipAriaLabel =
      rowNumber !== undefined
        ? `确认无数据，跳过此行（第 ${rowNumber} 行${entityKey ? ` ${entityKey}` : ''}）`
        : '确认无数据，跳过此行';
    const diag = parsed?.emptyDiagnostic;
    const rawCells = parsed?.rawCells;
    const matchedApi = findMatchedApiPayload(apiResponses, entityKey);
    const unmappedEntries = diag?.unmapped_non_empty ? Object.entries(diag.unmapped_non_empty) : [];
    const hasDiagnosticDetails = Boolean(
      (rawCells && Object.keys(rawCells).length > 0) || matchedApi.length > 0
    );

    return (
      <div className='space-y-1.5 text-[11px]'>
        <div className='flex flex-wrap items-center gap-2'>
          <span className='text-destructive'>
            {issues.length > 0 ? issues.join('；') : '数据校验失败'}
          </span>
          {diag?.verdict === 'confirmed_empty' ? (
            <span className='inline-flex rounded bg-muted px-1.5 py-0.5 text-[10px] font-medium text-foreground'>
              确认为无数据
            </span>
          ) : diag?.verdict === 'unmapped_non_empty' ? (
            <span className='inline-flex rounded bg-amber-500/15 px-1.5 py-0.5 text-[10px] font-medium text-amber-700 dark:text-amber-300'>
              疑似解析/映射异常
            </span>
          ) : diag?.verdict === 'no_metric_columns' ? (
            <span className='inline-flex rounded bg-destructive/15 px-1.5 py-0.5 text-[10px] font-medium text-destructive'>
              未识别到指标列
            </span>
          ) : null}
          {canSkip ? (
            <Button
              variant='outline'
              size='xs'
              type='button'
              disabled={skipping || skipDisabled}
              onClick={onSkipEmptyRow}
              aria-label={skipAriaLabel}
              className='inline-flex min-h-6 items-center rounded border border-destructive/40 bg-background px-2 py-0.5 text-[11px] font-medium text-foreground transition-colors hover:bg-muted focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary disabled:opacity-50'
            >
              {skipping ? '跳过中…' : '确认无数据，跳过此行'}
            </Button>
          ) : null}
        </div>
        {diag?.verdict === 'confirmed_empty' ? (
          <p className='text-[11px] text-muted-foreground'>
            已识别到 {diag.present_metric_cols ?? 0} 个指标列，该行原始值均为空（空白 / -- /
            N/A），且无未映射的非空列，可安全跳过。
          </p>
        ) : diag?.verdict === 'unmapped_non_empty' ? (
          <p className='text-[11px] text-amber-700 dark:text-amber-300'>
            检测到未映射的非空原始列（
            {unmappedEntries
              .slice(0, 4)
              .map(([k, v]) => `${k}=${v}`)
              .join('、')}
            {unmappedEntries.length > 4 ? ` 等 ${unmappedEntries.length} 列` : ''}
            ），请核对表头是否变更，避免误跳过。
          </p>
        ) : diag?.verdict === 'no_metric_columns' ? (
          <p className='text-[11px] text-destructive'>
            该行未包含任何可识别的目标指标列，请检查导入类型或源文件表头是否正确。
          </p>
        ) : canSkip ? (
          <p className='text-[11px] text-muted-foreground'>
            人工确认该行无指标后可跳过，不写入数据库；若源数据实际有指标，请修正采集或解析后重新预览。
          </p>
        ) : null}
        {hasDiagnosticDetails ? (
          <details className='rounded border border-border/70 bg-muted/30 px-2 py-1'>
            <summary className='cursor-pointer select-none text-[11px] font-medium text-foreground'>
              {matchedApi.length > 0 ? '查看原始行数据与接口返回' : '查看原始行数据'}
            </summary>
            <div className='mt-1.5 space-y-2'>
              {rawCells && Object.keys(rawCells).length > 0 ? (
                <div>
                  <div className='mb-0.5 text-[10px] font-medium text-muted-foreground'>
                    导入文件原始单元格
                  </div>
                  <pre
                    role='region'
                    aria-label={`第 ${rowNumber ?? ''} 行原始单元格数据`}
                    tabIndex={0}
                    className='max-h-36 overflow-auto rounded bg-background p-1.5 font-mono text-[10px] leading-relaxed text-foreground'
                  >
                    <code>{formatJsonPreview(rawCells)}</code>
                  </pre>
                </div>
              ) : null}
              {matchedApi.map((entry, idx) => (
                <div key={`${entry.endpoint}-${idx}`}>
                  <div className='mb-0.5 text-[10px] font-medium text-muted-foreground'>
                    {entry.isRowMatch
                      ? `卖家精灵接口原始返回（${entry.endpoint}）`
                      : `接口返回摘要（${entry.endpoint}）`}
                  </div>
                  <pre
                    role='region'
                    aria-label={`第 ${rowNumber ?? ''} 行接口返回结果`}
                    tabIndex={0}
                    className='max-h-36 overflow-auto rounded bg-background p-1.5 font-mono text-[10px] leading-relaxed text-foreground'
                  >
                    <code>{formatJsonPreview(entry.payload)}</code>
                  </pre>
                </div>
              ))}
            </div>
          </details>
        ) : null}
      </div>
    );
  }

  if (action === 'skipped') {
    return (
      <div className='space-y-0.5 text-[11px] text-muted-foreground'>
        <div>已确认无数据并跳过，提交时不写入数据库。</div>
        {issues.length > 0 ? (
          <div className='font-mono text-[10px] opacity-80'>{issues.join('；')}</div>
        ) : null}
      </div>
    );
  }

  if (!parsed) {
    return (
      <div className='truncate font-mono text-[11px] text-muted-foreground'>{normalizedJson}</div>
    );
  }

  const entries = Object.entries(parsed.fields).filter(
    ([field, v]) => v !== undefined && !LOWER_BOUND_FLAG_FIELDS.has(field)
  );
  const changedEntries = entries.filter(([field, incoming]) => {
    const hasExisting = field in parsed.existing;
    const existingVal = parsed.existing[field];
    if (
      !TRAFFIC_FIELDS.has(field) &&
      !conflictByField[field] &&
      isEmptyToZeroDiff(hasExisting, existingVal, incoming)
    ) {
      return false;
    }
    if (!hasExisting) return action === 'update' || action === 'conflict';
    if (existingVal !== incoming) return true;
    return isLowerBoundFlag(parsed.existing, field) !== isLowerBoundFlag(parsed.fields, field);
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
            const oldText = hasExisting
              ? formatFieldValue(
                  field,
                  parsed.existing[field],
                  isLowerBoundFlag(parsed.existing, field)
                )
              : '空';
            const newText = formatFieldValue(
              field,
              incoming,
              isLowerBoundFlag(parsed.fields, field)
            );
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
                {formatFieldValue(field, val, isLowerBoundFlag(parsed.fields, field))}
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
