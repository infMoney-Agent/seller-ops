'use client';

/* oxlint-disable jsx-a11y/no-noninteractive-tabindex -- Named scroll regions require keyboard scrolling. */

import {
  Fragment,
  startTransition,
  useCallback,
  useEffect,
  useLayoutEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type PointerEvent as ReactPointerEvent
} from 'react';
import ExtensionSlot from '@/components/ExtensionSlot';
import { Icons } from '@/components/icons';
import {
  ExtensionBridgeError,
  fetchAmazonProductViaExtension,
  fetchSellerSpriteKeywordMonthlyViaExtension,
  fetchSellerSpriteProductMonthlyViaExtension,
  fetchSellerSpriteReviewsViaExtension,
  openLoginTabViaExtension
} from '@/lib/extension-bridge';
import { cn } from '@/lib/utils';
import { listLogs, useKeywordSearch, useResearchDetail, useResearchMutations } from '../queries';
import { AmazonFieldSyncCard } from '@/features/screening/components/AmazonFieldSyncCard';
import ProductImagePreview from '@/features/screening/components/ProductImagePreview';
import { ResearchCostPlanSection } from './ResearchCostPlanSection';
import ResearchCompetitorPickerDialog from './ResearchCompetitorPickerDialog';
import {
  groupCompetitorsByParent,
  loadPreferredCompetitorChildren,
  savePreferredCompetitorChildren
} from '../competitor-groups';
import { useSellerSession } from '@/features/auth/session';
import {
  deleteBatchFetchTask,
  hasResumableWork,
  loadBatchFetchTask,
  purgeForeignOrExpiredBatchFetchTasks
} from '../batch-fetch-store';
import {
  ResearchBatchFetchPanel,
  isMissingBatchSubject,
  isMissingResearchProfile,
  type BatchSubjectItem,
  type MonthlyImportLifecycleCallbacks
} from './ResearchBatchFetchPanel';
import { ResearchReviewSection } from './ResearchReviewSection';
import { ResearchSalesComparisonChart } from './ResearchSalesComparisonChart';
import {
  DEFAULT_MAX_AGE_MONTHS,
  DEFAULT_SALES_TARGET,
  NewEntryFilterControls,
  ResearchNewEntryOpportunityPanel
} from './ResearchNewEntryOpportunityPanel';
import { getImportPreview, type BatchCompetitorItemInput } from '../service';
import {
  COMMAND_LABELS,
  ROLE_LABELS,
  ResearchApiError,
  STATUS_LABELS,
  UPSTREAM_STATUS_LABELS,
  TREND_LABELS,
  WARNING_LABELS,
  formatBpPercent,
  formatDateTimeShort,
  formatInteger,
  formatMinorUSD,
  formatRating,
  newOperationId,
  type AuditLogItem,
  type CompetitorItem,
  type CompetitorRole,
  type FetchResearchProductFromAmazonResult,
  type KeywordLink,
  type MonthlyPoint,
  type ResearchStatus
} from '../types';

const STATUS_ORDER: ResearchStatus[] = [
  'STATUS_PENDING',
  'STATUS_IN_PROGRESS',
  'STATUS_APPROVED',
  'STATUS_REJECTED'
];

const MAX_COMPETITORS = 50;
const ASIN_PATTERN = /^[A-Z0-9]{10}$/;

function parseBatchCompetitorAsins(
  raw: string,
  targetAsin: string,
  existingAsins: Set<string>
): {
  validNew: string[];
  skippedExisting: string[];
  skippedTarget: boolean;
  invalidTokens: string[];
  totalTokens: number;
} {
  const tokens = raw
    .split(/[\s,，;；\r\n]+/)
    .map((s) => s.trim().toUpperCase())
    .filter(Boolean);
  const target = targetAsin.toUpperCase();
  const seen = new Set<string>();
  const validNew: string[] = [];
  const skippedExisting: string[] = [];
  const invalidTokens: string[] = [];
  let skippedTarget = false;

  for (const token of tokens) {
    if (seen.has(token)) continue;
    seen.add(token);
    if (!ASIN_PATTERN.test(token)) {
      invalidTokens.push(token);
      continue;
    }
    if (token === target) {
      skippedTarget = true;
      continue;
    }
    if (existingAsins.has(token)) {
      skippedExisting.push(token);
      continue;
    }
    validNew.push(token);
  }

  return {
    validNew,
    skippedExisting,
    skippedTarget,
    invalidTokens,
    totalTokens: tokens.length
  };
}

const ROLE_ORDER: CompetitorRole[] = [
  'ROLE_SIBLING',
  'ROLE_BENCHMARK',
  'ROLE_DIRECT',
  'ROLE_BUDGET',
  'ROLE_OTHER'
];

const MAX_RESEARCH_KEYWORDS = 30;

const KEYWORD_COLORS = ['#f59e0b', '#3b82f6', '#10b981', '#8b5cf6', '#f43f5e'];
const KEYWORD_PILL_STYLES = [
  'border-amber-200 bg-amber-50 text-amber-800 dark:border-amber-800/60 dark:bg-amber-950/40 dark:text-amber-200',
  'border-sky-200 bg-sky-50 text-sky-800 dark:border-sky-800/60 dark:bg-sky-950/40 dark:text-sky-200',
  'border-emerald-200 bg-emerald-50 text-emerald-800 dark:border-emerald-800/60 dark:bg-emerald-950/40 dark:text-emerald-200',
  'border-indigo-200 bg-indigo-50 text-indigo-800 dark:border-indigo-800/60 dark:bg-indigo-950/40 dark:text-indigo-200',
  'border-rose-200 bg-rose-50 text-rose-800 dark:border-rose-800/60 dark:bg-rose-950/40 dark:text-rose-200'
];

function countValidMonthlyPoints(points: MonthlyPoint[]): number {
  return points.filter((p) => p.sales !== undefined || p.avgPriceMinor !== undefined).length;
}

function parseCsvFields(line: string): string[] {
  const fields: string[] = [];
  let cur = '';
  let inQuotes = false;
  for (let i = 0; i < line.length; i++) {
    const ch = line[i];
    if (inQuotes) {
      if (ch === '"') {
        if (line[i + 1] === '"') {
          cur += '"';
          i += 1;
        } else {
          inQuotes = false;
        }
      } else {
        cur += ch;
      }
    } else if (ch === '"') {
      inQuotes = true;
    } else if (ch === ',') {
      fields.push(cur);
      cur = '';
    } else {
      cur += ch;
    }
  }
  fields.push(cur);
  return fields;
}

function isEmptyOrZeroCell(raw: string | undefined): boolean {
  const trimmed = (raw || '').trim();
  if (!trimmed) return true;
  const num = Number(trimmed.replace(/,/g, ''));
  return Number.isFinite(num) && num === 0;
}

function mergeKeywordMonthlyCsvs(csvTexts: string[]): {
  csvText: string;
  keptRows: number;
  droppedZeroRows: number;
  droppedDupRows: number;
} {
  let headerLine = '';
  let kwIdx = 0;
  let monthIdx = 1;
  let svIdx = 2;
  let pvIdx = 3;
  let abaIdx = 5;
  const seenKeys = new Set<string>();
  const keptLines: string[] = [];
  let droppedZeroRows = 0;
  let droppedDupRows = 0;

  for (const raw of csvTexts) {
    const lines = raw
      .replace(/^\uFEFF/, '')
      .split(/\r?\n/)
      .filter((line) => line.trim().length > 0);
    if (lines.length <= 1) continue;
    const headers = parseCsvFields(lines[0]).map((h) => h.trim().toLowerCase());
    if (!headerLine) {
      headerLine = lines[0];
      const findIdx = (names: string[], fallback: number) => {
        const idx = headers.findIndex((h) => names.includes(h));
        return idx >= 0 ? idx : fallback;
      };
      kwIdx = findIdx(['keyword', '关键词'], 0);
      monthIdx = findIdx(['stat_month', 'month', '月份'], 1);
      svIdx = findIdx(['search_volume', '月搜索量'], 2);
      pvIdx = findIdx(['purchase_volume', '月购买量'], 3);
      abaIdx = findIdx(['aba_rank', 'aba排名', 'aba 排名'], 5);
    }
    for (let i = 1; i < lines.length; i++) {
      const cols = parseCsvFields(lines[i]);
      const kw = (cols[kwIdx] || '').trim().toLowerCase();
      const month = (cols[monthIdx] || '').trim();
      if (!kw || !month) continue;
      // 月搜索量为 0（且无购买量/ABA排名）不入库，过滤掉无效 0 值行
      if (
        isEmptyOrZeroCell(cols[svIdx]) &&
        isEmptyOrZeroCell(cols[pvIdx]) &&
        isEmptyOrZeroCell(cols[abaIdx])
      ) {
        droppedZeroRows += 1;
        continue;
      }
      // 按 (keyword, stat_month) 去重，避免不同 ASIN 带不同 source_as_of 导致主键重复报错
      const key = `${kw}|${month}`;
      if (seenKeys.has(key)) {
        droppedDupRows += 1;
        continue;
      }
      seenKeys.add(key);
      keptLines.push(lines[i]);
    }
  }

  if (!headerLine || keptLines.length === 0) {
    return { csvText: '', keptRows: 0, droppedZeroRows, droppedDupRows };
  }
  return {
    csvText: '\uFEFF' + [headerLine, ...keptLines].join('\n'),
    keptRows: keptLines.length,
    droppedZeroRows,
    droppedDupRows
  };
}

function shortMonthLabel(ym: string): string {
  return ym.length === 7 ? ym.slice(2) : ym;
}

function formatWanAxis(val: number): string {
  if (val <= 0) return '0';
  if (val >= 10000) return `${Number((val / 10000).toFixed(1))}万`;
  return val.toLocaleString('zh-CN');
}

function buildMonthSlots(endMonth: string, count: number): string[] {
  const match = /^(\d{4})-(\d{2})$/.exec(endMonth);
  if (!match) return [];
  let year = Number(match[1]);
  let month = Number(match[2]);
  const out: string[] = [];
  for (let i = 0; i < count; i++) {
    out.unshift(`${year}-${String(month).padStart(2, '0')}`);
    month -= 1;
    if (month === 0) {
      month = 12;
      year -= 1;
    }
  }
  return out;
}

function KeywordTrendChart({
  keywords,
  endMonth,
  months,
  onToggleVisible,
  busy,
  visibleKeywordIds,
  highlightedKeywordIds,
  activeSubjectAsin,
  hasPoolSubjects,
  onShowOnlySubject,
  onShowAllKeywords
}: {
  keywords: KeywordLink[];
  endMonth: string;
  months: 12 | 24 | 60;
  onToggleVisible: (keywordId: string, next: boolean) => void;
  busy: boolean;
  visibleKeywordIds: Set<string>;
  highlightedKeywordIds: Set<string>;
  activeSubjectAsin?: string;
  hasPoolSubjects?: boolean;
  onShowOnlySubject?: () => void;
  onShowAllKeywords?: () => void;
}) {
  const visible = useMemo(
    () => keywords.filter((k) => visibleKeywordIds.has(k.keyword.id)),
    [keywords, visibleKeywordIds]
  );
  const slots = useMemo(() => buildMonthSlots(endMonth, months), [endMonth, months]);
  const [hoveredMonth, setHoveredMonth] = useState<string>('');

  const maxVol = useMemo(() => {
    let max = 0;
    for (const kw of visible) {
      for (const p of kw.points) {
        if (slots.includes(p.month) && p.searchVolume !== undefined) {
          const n = Number(p.searchVolume);
          if (Number.isFinite(n) && n > max) max = n;
        }
      }
    }
    return max * 1.12;
  }, [visible, slots]);

  const width = 800;
  const height = 245;
  const padLeft = 62;
  const padRight = 24;
  const padTop = 22;
  const padBottom = 34;
  const innerW = width - padLeft - padRight;
  const innerH = height - padTop - padBottom;
  const step = slots.length > 1 ? innerW / (slots.length - 1) : 0;
  const labelStep = slots.length <= 12 ? 1 : slots.length <= 24 ? 2 : 6;
  const yTicks = [0, 0.25, 0.5, 0.75, 1].map((r) => ({
    y: padTop + innerH * (1 - r),
    label: formatWanAxis(maxVol * r)
  }));

  const showSubjectFilterBar =
    Boolean(hasPoolSubjects) &&
    highlightedKeywordIds.size > 0 &&
    keywords.length > highlightedKeywordIds.size;

  return (
    <div className='space-y-2.5'>
      {showSubjectFilterBar ? (
        <div className='flex flex-wrap items-center justify-between gap-2 rounded-lg border border-primary/20 bg-primary/[0.04] px-3 py-1.5 text-xs'>
          <div className='flex flex-wrap items-center gap-1.5 text-muted-foreground'>
            <span className='inline-flex items-center rounded bg-primary/15 px-1.5 py-0.5 text-[11px] font-semibold text-primary'>
              当前主体 {activeSubjectAsin}
            </span>
            <span>
              高亮显示所属核心词{' '}
              <strong className='text-foreground'>{highlightedKeywordIds.size}</strong> 个，全池共{' '}
              <strong className='text-foreground'>{keywords.length}</strong> 个去重关键词
            </span>
          </div>
          <div className='flex items-center gap-1.5'>
            <button
              type='button'
              onClick={onShowOnlySubject}
              className='rounded-md border border-primary/30 bg-background px-2 py-0.5 text-[11px] font-medium text-primary hover:bg-primary/10'
            >
              仅看当前主体 ({highlightedKeywordIds.size})
            </button>
            <button
              type='button'
              onClick={onShowAllKeywords}
              className='rounded-md border bg-background px-2 py-0.5 text-[11px] font-medium text-foreground hover:bg-muted'
            >
              显示全池 ({keywords.length})
            </button>
          </div>
        </div>
      ) : null}

      {/* Interactive colored pill toggles matching Demo */}
      {keywords.length > 0 ? (
        <div className='flex flex-wrap items-center justify-center gap-2 py-1'>
          {keywords.map((kw, idx) => {
            const color = KEYWORD_COLORS[idx % KEYWORD_COLORS.length];
            const pillStyle = KEYWORD_PILL_STYLES[idx % KEYWORD_PILL_STYLES.length];
            const isVisible = visibleKeywordIds.has(kw.keyword.id);
            const isHighlighted = highlightedKeywordIds.has(kw.keyword.id);
            return (
              <button
                key={kw.keyword.id}
                type='button'
                disabled={busy}
                aria-pressed={isVisible}
                onClick={() => onToggleVisible(kw.keyword.id, !isVisible)}
                className={cn(
                  'inline-flex items-center gap-1.5 min-h-8 rounded-full border px-3 py-1.5 text-xs font-medium transition-colors',
                  isVisible
                    ? pillStyle
                    : isHighlighted
                      ? 'border-primary/40 bg-primary/[0.06] text-foreground/80 line-through'
                      : 'border-dashed border-border/80 bg-muted/30 text-muted-foreground/80',
                  isHighlighted && 'ring-1 ring-primary/45 shadow-xs'
                )}
              >
                <span
                  className='inline-block size-2 rounded-full border-2 bg-white'
                  style={{ borderColor: isVisible || isHighlighted ? color : 'currentColor' }}
                />
                <span>{kw.keyword.text}</span>
                {isHighlighted && hasPoolSubjects ? (
                  <span className='rounded bg-primary/15 px-1 py-0.5 text-[10px] leading-none font-semibold text-primary no-underline'>
                    主体
                  </span>
                ) : null}
              </button>
            );
          })}
        </div>
      ) : null}

      {/* Hover hint / live comparison bar */}
      <div className='min-h-11 rounded-xl border border-border/50 bg-muted/35 px-3.5 py-2.5 text-xs leading-relaxed text-muted-foreground'>
        {hoveredMonth && visible.length > 0 ? (
          <div className='flex flex-wrap items-center gap-3'>
            <strong className='font-mono text-foreground'>{hoveredMonth}</strong>
            {visible.map((kw) => {
              const idx = keywords.findIndex((item) => item.keyword.id === kw.keyword.id);
              const pt = kw.points.find((p) => p.month === hoveredMonth);
              return (
                <span key={kw.keyword.id} className='inline-flex items-center gap-1'>
                  <span
                    className='inline-block size-2 rounded-full'
                    style={{ backgroundColor: KEYWORD_COLORS[idx % KEYWORD_COLORS.length] }}
                  />
                  <span>{kw.keyword.text}：</span>
                  <strong className='text-foreground'>
                    {pt?.searchVolume !== undefined ? formatInteger(pt.searchVolume) : '无数据'}
                  </strong>
                </span>
              );
            })}
          </div>
        ) : (
          <span>
            将鼠标移至下方折线图任意月份节点，可对比各核心词当月搜索量；点击上方大词图例胶囊可暂时隐藏大词以放大观察细分词趋势
          </span>
        )}
      </div>

      {visible.length === 0 ? (
        <div className='rounded-md border border-dashed py-8 text-center text-xs text-muted-foreground'>
          当前没有可见的关键词曲线，请点击上方关键词胶囊或绑定关键词。
        </div>
      ) : (
        <div className='overflow-x-auto'>
          <svg
            viewBox={`0 0 ${width} ${height}`}
            className='h-auto w-full min-w-[560px] select-none'
            role='img'
            aria-label='核心关键词月度搜索量趋势，可使用下方月份选择器查看各词精确数值'
            onMouseLeave={() => setHoveredMonth('')}
          >
            {yTicks.map((t, i) => (
              <g key={i}>
                <line
                  x1={padLeft}
                  y1={t.y}
                  x2={width - padRight}
                  y2={t.y}
                  stroke='currentColor'
                  strokeOpacity={0.08}
                />
                <text
                  x={padLeft - 6}
                  y={t.y + 3}
                  textAnchor='end'
                  fill='#0284c7'
                  fillOpacity={0.75}
                  fontSize={10}
                >
                  {t.label}
                </text>
              </g>
            ))}

            {visible.map((kw) => {
              const origIdx = keywords.findIndex((k) => k.keyword.id === kw.keyword.id);
              const color = KEYWORD_COLORS[(origIdx >= 0 ? origIdx : 0) % KEYWORD_COLORS.length];
              const map = new Map<string, number>();
              for (const p of kw.points) {
                if (p.searchVolume !== undefined) map.set(p.month, Number(p.searchVolume));
              }
              const segs: string[] = [];
              let cur = '';
              slots.forEach((m, idx) => {
                const v = map.get(m);
                if (v === undefined || maxVol <= 0) {
                  if (cur) {
                    segs.push(cur);
                    cur = '';
                  }
                  return;
                }
                const x = padLeft + idx * step;
                const y = padTop + innerH - (v / maxVol) * innerH;
                cur += cur
                  ? ` L ${x.toFixed(1)} ${y.toFixed(1)}`
                  : `M ${x.toFixed(1)} ${y.toFixed(1)}`;
              });
              if (cur) segs.push(cur);

              return (
                <g key={kw.keyword.id}>
                  {segs.map((d, i) => (
                    <path
                      key={i}
                      d={d}
                      fill='none'
                      stroke={color}
                      strokeWidth={2.2}
                      strokeLinecap='round'
                      strokeLinejoin='round'
                    />
                  ))}
                  {slots.map((m, idx) => {
                    const v = map.get(m);
                    if (v === undefined || maxVol <= 0) return null;
                    const x = padLeft + idx * step;
                    const y = padTop + innerH - (v / maxVol) * innerH;
                    return (
                      <circle
                        key={`${kw.keyword.id}-${m}`}
                        cx={x}
                        cy={y}
                        r={hoveredMonth === m ? 4.5 : 3.2}
                        fill='#ffffff'
                        stroke={color}
                        strokeWidth={2}
                        pointerEvents='none'
                      />
                    );
                  })}
                </g>
              );
            })}

            {hoveredMonth && slots.includes(hoveredMonth) ? (
              <line
                x1={padLeft + slots.indexOf(hoveredMonth) * step}
                x2={padLeft + slots.indexOf(hoveredMonth) * step}
                y1={padTop}
                y2={padTop + innerH}
                stroke='currentColor'
                strokeOpacity={0.35}
                strokeDasharray='3 3'
                pointerEvents='none'
              />
            ) : null}
            {/* Hover hit zones & X-axis labels */}
            {slots.map((m, idx) => {
              const x = padLeft + idx * step;
              return (
                <g key={m} onMouseEnter={() => setHoveredMonth(m)}>
                  <rect
                    x={x - Math.max(step / 2, 8)}
                    y={padTop}
                    width={Math.max(step, 16)}
                    height={innerH}
                    fill={hoveredMonth === m ? 'currentColor' : 'transparent'}
                    fillOpacity={hoveredMonth === m ? 0.04 : 0}
                  />
                  {idx % labelStep === 0 || idx === slots.length - 1 ? (
                    <text
                      x={x}
                      y={height - 7}
                      textAnchor='middle'
                      fill='currentColor'
                      fillOpacity={hoveredMonth === m ? 0.9 : 0.5}
                      fontSize={10}
                    >
                      {shortMonthLabel(m)}
                    </text>
                  ) : null}
                </g>
              );
            })}
          </svg>
        </div>
      )}
      {keywords.length > 0 ? (
        <label className='flex items-center justify-end gap-2 text-[11px] text-muted-foreground'>
          查看月份
          <select
            aria-label='关键词图月份'
            value={hoveredMonth}
            onChange={(e) => setHoveredMonth(e.target.value)}
            className='min-h-7 rounded-lg border bg-card px-2 text-foreground'
          >
            <option value=''>选择月份查看搜索量</option>
            {slots.map((month) => (
              <option key={month} value={month}>
                {month}
              </option>
            ))}
          </select>
        </label>
      ) : null}
    </div>
  );
}

export type DetailTabKey =
  | 'overview'
  | 'keywords'
  | 'competitors'
  | 'reviews'
  | 'profit'
  | 'conclusion';

const DETAIL_TABS: Array<{ key: DetailTabKey; label: string }> = [
  { key: 'overview', label: '销量走势' },
  { key: 'keywords', label: '关键词趋势' },
  { key: 'competitors', label: '竞品对比' },
  { key: 'reviews', label: '评论洞察' },
  { key: 'profit', label: '利润测算' },
  { key: 'conclusion', label: '结论与日志' }
];

interface ResearchDetailDrawerProps {
  open: boolean;
  marketplace: string;
  researchId: string | null;
  initialTab?: DetailTabKey;
  months: 12 | 24;
  endMonth?: string;
  onImportCsvFile?: (
    kind: 'product_monthly' | 'keyword_monthly',
    file: File,
    onCommitted?: () => void,
    lifecycle?: MonthlyImportLifecycleCallbacks
  ) => void;
  onClose: () => void;
}

export default function ResearchDetailDrawer({
  open,
  marketplace,
  researchId,
  initialTab = 'overview',
  months,
  endMonth,
  onImportCsvFile,
  onClose
}: ResearchDetailDrawerProps) {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const bodyScrollRef = useRef<HTMLDivElement>(null);
  const tabRefs = useRef<Partial<Record<DetailTabKey, HTMLButtonElement | null>>>({});
  const panelRefs = useRef<Partial<Record<DetailTabKey, HTMLDivElement | null>>>({});
  const pressedOutsideRef = useRef(false);
  const titleId = useId();
  const tabBaseId = useId();
  const switchPrimaryDialogRef = useRef<HTMLDialogElement>(null);
  const switchPrimaryCancelBtnRef = useRef<HTMLButtonElement>(null);
  const switchPrimaryTitleId = useId();

  const [activeTab, setActiveTab] = useState<DetailTabKey>(initialTab);
  const [competitorSubView, setCompetitorSubView] = useState<'table' | 'new_entry'>('table');
  const [newEntryMaxAgeMonths, setNewEntryMaxAgeMonths] = useState<number>(DEFAULT_MAX_AGE_MONTHS);
  const [newEntrySalesTarget, setNewEntrySalesTarget] = useState<number>(DEFAULT_SALES_TARGET);
  const [newEntrySalesTargetInput, setNewEntrySalesTargetInput] = useState<string>(
    String(DEFAULT_SALES_TARGET)
  );
  const compSubTabRefs = useRef<Partial<Record<'table' | 'new_entry', HTMLButtonElement | null>>>(
    {}
  );
  const [chartRange, setChartRange] = useState<12 | 24 | 60>(months);
  useEffect(() => {
    setChartRange(months);
  }, [months]);

  useEffect(() => {
    if (open) {
      setActiveTab(initialTab);
      setCompetitorSubView('table');
    }
  }, [open, researchId, initialTab]);

  const selectTab = (next: DetailTabKey, shouldFocus = false) => {
    setActiveTab(next);
    if (bodyScrollRef.current) {
      bodyScrollRef.current.scrollTop = 0;
    }
    const btn = tabRefs.current[next];
    if (btn) {
      btn.scrollIntoView({ block: 'nearest', inline: 'nearest' });
      if (shouldFocus) btn.focus();
    }
  };

  // Delegate from the persistent scroller so cold, asynchronous loads are covered.
  useEffect(() => {
    const body = bodyScrollRef.current;
    if (!body) return;
    const onBeforeMatch = (event: Event) => {
      const matched = DETAIL_TABS.find((tab) => panelRefs.current[tab.key] === event.target);
      if (matched) setActiveTab(matched.key);
    };
    body.addEventListener('beforematch', onBeforeMatch);
    return () => body.removeEventListener('beforematch', onBeforeMatch);
  }, []);

  const detailQuery = useResearchDetail(marketplace, open ? researchId : null, months, endMonth);
  const detail = detailQuery.data;

  // React serializes hidden as a boolean. Set the enumerated value on the DOM
  // before paint; the boolean JSX attribute still provides a safe initial state.
  useLayoutEffect(() => {
    for (const tab of DETAIL_TABS) {
      const panel = panelRefs.current[tab.key];
      if (!panel) continue;
      if (activeTab === tab.key) panel.removeAttribute('hidden');
      else panel.setAttribute('hidden', 'until-found');
    }
  }, [activeTab, detail]);
  const mutations = useResearchMutations(marketplace, researchId || '0');

  // Conclusion draft state
  const [statusDraft, setStatusDraft] = useState<ResearchStatus>('STATUS_PENDING');
  const [noteTrend, setNoteTrend] = useState('');
  const [noteDiff, setNoteDiff] = useState('');
  const [noteSummary, setNoteSummary] = useState('');
  const [rejectCompAsins, setRejectCompAsins] = useState<string[]>([]);
  const [loadedRecordKey, setLoadedRecordKey] = useState('');
  const [conflictBanner, setConflictBanner] = useState<{
    message: string;
    currentVersion?: string;
  } | null>(null);
  const [actionError, setActionError] = useState('');
  const [actionNotice, setActionNotice] = useState('');
  const [amazonSyncAsin, setAmazonSyncAsin] = useState('');
  const [amazonSyncResult, setAmazonSyncResult] =
    useState<FetchResearchProductFromAmazonResult | null>(null);
  const [amazonFetchingAsin, setAmazonFetchingAsin] = useState('');
  const [activeAsin, setActiveAsin] = useState('');
  const [pendingPrimarySwitchAsin, setPendingPrimarySwitchAsin] = useState<string | null>(null);
  const [switchingPrimaryAsin, setSwitchingPrimaryAsin] = useState<string | null>(null);
  const [switchPrimaryError, setSwitchPrimaryError] = useState('');
  const session = useSellerSession();
  const canWriteResearch = session.role === 'owner' || session.role === 'member';

  useEffect(() => {
    const dlg = switchPrimaryDialogRef.current;
    if (!dlg) return;
    if (pendingPrimarySwitchAsin) {
      if (!dlg.open) {
        dlg.showModal();
        switchPrimaryCancelBtnRef.current?.focus();
      }
    } else if (dlg.open) {
      dlg.close();
    }
  }, [pendingPrimarySwitchAsin]);
  const [batchFetchOpen, setBatchFetchOpen] = useState(false);
  const [batchFetchPreset, setBatchFetchPreset] = useState<'all' | 'monthly' | 'missing'>('all');
  const [batchFetchTargetAsins, setBatchFetchTargetAsins] = useState<string[]>([]);
  const [batchFetchScopeLabel, setBatchFetchScopeLabel] = useState('');
  const [hasSavedBatchTask, setHasSavedBatchTask] = useState(false);

  const openBatchFetch = useCallback(
    (
      preset: 'all' | 'monthly' | 'missing',
      options?: { targetAsins?: string[]; scopeLabel?: string }
    ) => {
      setBatchFetchPreset(preset);
      setBatchFetchTargetAsins(options?.targetAsins || []);
      setBatchFetchScopeLabel(options?.scopeLabel || '');
      setBatchFetchOpen(true);
      if (bodyScrollRef.current) {
        bodyScrollRef.current.scrollTop = 0;
      }
    },
    []
  );

  useEffect(() => {
    setActiveAsin('');
    setBatchFetchOpen(false);
    setBatchFetchTargetAsins([]);
    setBatchFetchScopeLabel('');
  }, [researchId]);

  useEffect(() => {
    if (!open || !researchId) {
      setHasSavedBatchTask(false);
      return;
    }
    purgeForeignOrExpiredBatchFetchTasks({
      workspaceId: session.workspaceId,
      userId: session.id
    });
    const saved = loadBatchFetchTask({
      workspaceId: session.workspaceId,
      userId: session.id,
      marketplace,
      researchId
    });
    setHasSavedBatchTask(Boolean(saved && hasResumableWork(saved)));
  }, [marketplace, open, researchId, session.id, session.workspaceId]);

  const subjectPool = useMemo(() => {
    if (!detail) return [];
    const primary = {
      asin: detail.product.asin,
      isPrimary: true,
      roleLabel: '主款',
      product: detail.product,
      points: detail.points,
      stats12m: detail.stats12m,
      stats24m: detail.stats24m
    };
    const comps = detail.competitors.map((c) => ({
      asin: c.product.asin,
      isPrimary: false,
      roleLabel: ROLE_LABELS[c.role] || c.role,
      product: c.product,
      points: c.points || [],
      stats12m: c.stats,
      stats24m: c.stats
    }));
    return [primary, ...comps];
  }, [detail]);

  const activeSubject = useMemo(() => {
    if (subjectPool.length === 0) return null;
    if (activeAsin) {
      const matched = subjectPool.find((s) => s.asin === activeAsin);
      if (matched) return matched;
    }
    return subjectPool[0];
  }, [activeAsin, subjectPool]);

  const subjectKeywordMap = useMemo(() => {
    const map = new Map<string, string[]>();
    if (!detail) return map;
    if (detail.subjectKeywords && detail.subjectKeywords.length > 0) {
      for (const sk of detail.subjectKeywords) {
        map.set(sk.asin, sk.keywordIds);
      }
      return map;
    }
    // 兼容旧数据：从 sourceAsins 或主款回退构造
    for (const link of detail.keywords) {
      const owners =
        link.sourceAsins && link.sourceAsins.length > 0 ? link.sourceAsins : [detail.product.asin];
      for (const asin of owners) {
        const list = map.get(asin) || [];
        list.push(link.keyword.id);
        map.set(asin, list);
      }
    }
    return map;
  }, [detail]);

  const activeSubjectKeywordIds = useMemo(() => {
    if (!activeSubject) return [];
    return subjectKeywordMap.get(activeSubject.asin) || [];
  }, [activeSubject, subjectKeywordMap]);

  const activeSubjectAllSet = useMemo(
    () => new Set(activeSubjectKeywordIds),
    [activeSubjectKeywordIds]
  );

  const activeSubjectHighlightSet = useMemo(
    () => new Set(activeSubjectKeywordIds.slice(0, 5)),
    [activeSubjectKeywordIds]
  );

  // 页面级曲线显隐覆盖，切换主体时不修改持久化 visible
  const [keywordVisibilityOverrides, setKeywordVisibilityOverrides] = useState<
    Record<string, boolean>
  >({});

  const handleSelectSubject = useCallback((asin: string) => {
    startTransition(() => {
      setActiveAsin(asin);
    });
  }, []);

  const handleRequestSwitchPrimarySubject = useCallback((asin: string) => {
    setSwitchPrimaryError('');
    setPendingPrimarySwitchAsin(asin);
  }, []);

  const salesChartSubjects = useMemo(
    () =>
      subjectPool.map((s) => ({
        asin: s.asin,
        title: s.product.title,
        roleLabel: s.roleLabel,
        isPrimary: s.isPrimary,
        points: s.points
      })),
    [subjectPool]
  );

  const reviewCompetitorOptions = useMemo(() => {
    if (!detail) return [];
    return [
      {
        asin: detail.product.asin,
        label: `${detail.product.asin}（目标商品）`,
        roleLabel: '目标商品',
        isTarget: true,
        title: detail.product.title,
        titleZh: detail.product.titleZh,
        priceText: detail.product.priceMinor
          ? formatMinorUSD(detail.product.priceMinor)
          : undefined,
        ratingText:
          detail.product.ratingHundredths !== undefined
            ? formatRating(detail.product.ratingHundredths)
            : undefined,
        reviewCountText: detail.product.reviewCount
          ? formatInteger(detail.product.reviewCount)
          : undefined
      },
      ...detail.competitors.map((c) => {
        const roleLabel = ROLE_LABELS[c.role] || c.role;
        return {
          asin: c.product.asin,
          label: `${c.product.asin}（${roleLabel}）`,
          roleLabel,
          isTarget: false,
          title: c.product.title,
          titleZh: c.product.titleZh,
          priceText: c.product.priceMinor ? formatMinorUSD(c.product.priceMinor) : undefined,
          ratingText:
            c.product.ratingHundredths !== undefined
              ? formatRating(c.product.ratingHundredths)
              : undefined,
          reviewCountText: c.product.reviewCount ? formatInteger(c.product.reviewCount) : undefined
        };
      })
    ];
  }, [detail]);

  useEffect(() => {
    setKeywordVisibilityOverrides((prev) => (Object.keys(prev).length === 0 ? prev : {}));
  }, [activeSubject?.asin, detail?.record.id]);

  const effectiveVisibleKeywordIds = useMemo(() => {
    const set = new Set<string>();
    if (!detail) return set;
    const hasSubjectHighlight = activeSubjectHighlightSet.size > 0;
    for (const kw of detail.keywords) {
      const id = kw.keyword.id;
      const override = keywordVisibilityOverrides[id];
      if (override !== undefined) {
        if (override) set.add(id);
      } else if (hasSubjectHighlight) {
        if (activeSubjectHighlightSet.has(id)) set.add(id);
      } else if (kw.visible) {
        set.add(id);
      }
    }
    return set;
  }, [detail, activeSubjectHighlightSet, keywordVisibilityOverrides]);

  const batchSubjects = useMemo<BatchSubjectItem[]>(
    () =>
      subjectPool.map((s) => ({
        asin: s.asin,
        roleLabel: s.roleLabel,
        isPrimary: s.isPrimary,
        product: s.product,
        monthlyPointCount: countValidMonthlyPoints(s.points)
      })),
    [subjectPool]
  );

  const missingCompetitorSummary = useMemo(() => {
    if (!detail) {
      return {
        asins: [] as string[],
        missingSet: new Set<string>(),
        missingProfileCount: 0,
        missingMonthlyCount: 0
      };
    }
    const asins: string[] = [];
    const missingSet = new Set<string>();
    let missingProfileCount = 0;
    let missingMonthlyCount = 0;
    for (const comp of detail.competitors) {
      const monthlyCount = countValidMonthlyPoints(comp.points || []);
      const missingProfile = isMissingResearchProfile(comp.product);
      const missingMonthly = monthlyCount < 6;
      if (missingProfile) missingProfileCount += 1;
      if (missingMonthly) missingMonthlyCount += 1;
      if (isMissingBatchSubject({ product: comp.product, monthlyPointCount: monthlyCount })) {
        asins.push(comp.product.asin);
        missingSet.add(comp.product.asin);
      }
    }
    return {
      asins,
      missingSet,
      missingProfileCount,
      missingMonthlyCount
    };
  }, [detail]);

  // Sync draft when opening a different record or after clean save
  useEffect(() => {
    if (!detail) return;
    const key = `${detail.record.id}:${detail.record.version}`;
    if (!loadedRecordKey || loadedRecordKey.split(':')[0] !== detail.record.id) {
      setStatusDraft(detail.record.status);
      setNoteTrend(detail.record.noteTrend || '');
      setNoteDiff(detail.record.noteDiff || '');
      setNoteSummary(detail.record.noteSummary || '');
      setRejectCompAsins([]);
      setLoadedRecordKey(key);
      setConflictBanner(null);
      setActionError('');
      setActionNotice('');
    }
  }, [detail, loadedRecordKey]);

  const isConclusionDirty = useMemo(() => {
    if (!detail) return false;
    return (
      statusDraft !== detail.record.status ||
      noteTrend !== (detail.record.noteTrend || '') ||
      noteDiff !== (detail.record.noteDiff || '') ||
      noteSummary !== (detail.record.noteSummary || '') ||
      (statusDraft === 'STATUS_REJECTED' && rejectCompAsins.length > 0)
    );
  }, [detail, statusDraft, noteTrend, noteDiff, noteSummary, rejectCompAsins]);

  // Competitor add form
  const [compAsin, setCompAsin] = useState('');
  const [compRole, setCompRole] = useState<CompetitorRole>('ROLE_DIRECT');
  const [compPickerOpen, setCompPickerOpen] = useState(false);
  const [compBatchDraft, setCompBatchDraft] = useState<string[]>([]);
  const [compBatchMeta, setCompBatchMeta] = useState<{
    skippedExisting: number;
    skippedTarget: boolean;
    invalidTokens: string[];
  } | null>(null);
  const [compBatchIncludeAvg, setCompBatchIncludeAvg] = useState(true);
  const [actionNoticeFetchAsins, setActionNoticeFetchAsins] = useState<string[]>([]);
  const [expandedCompParents, setExpandedCompParents] = useState<Record<string, boolean>>({});
  const [preferredCompChildByParent, setPreferredCompChildByParent] = useState<
    Record<string, string>
  >({});

  const competitorGroups = useMemo(
    () => groupCompetitorsByParent(detail?.competitors ?? [], preferredCompChildByParent),
    [detail?.competitors, preferredCompChildByParent]
  );

  const handleToggleExpandParent = useCallback((parentAsin: string) => {
    setExpandedCompParents((prev) => ({ ...prev, [parentAsin]: !prev[parentAsin] }));
  }, []);

  const handleSelectDisplayChild = useCallback(
    (parentAsin: string, asin: string) => {
      setPreferredCompChildByParent((prev) => {
        const next = { ...prev, [parentAsin]: asin };
        if (researchId) {
          savePreferredCompetitorChildren(researchId, next);
        }
        return next;
      });
    },
    [researchId]
  );

  // Keyword search & batch bind form
  const [kwQuery, setKwQuery] = useState('');
  const [kwBatchOpen, setKwBatchOpen] = useState(false);
  const [kwBatchText, setKwBatchText] = useState('');
  const [kwBatchBusy, setKwBatchBusy] = useState(false);
  const kwSearch = useKeywordSearch(marketplace, kwQuery, open && Boolean(researchId));

  // Extra logs pagination
  const [extraLogs, setExtraLogs] = useState<AuditLogItem[]>([]);
  const [logsCursor, setLogsCursor] = useState<string | undefined>(undefined);
  const [loadingLogs, setLoadingLogs] = useState(false);

  useEffect(() => {
    setExtraLogs([]);
    setLogsCursor(undefined);
    setCompPickerOpen(false);
    setCompBatchDraft([]);
    setCompBatchMeta(null);
    setActionNoticeFetchAsins([]);
    setExpandedCompParents({});
    setPreferredCompChildByParent(researchId ? loadPreferredCompetitorChildren(researchId) : {});
  }, [researchId]);

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;
    if (open && !dialog.open) {
      dialog.showModal();
    } else if (!open && dialog.open) {
      dialog.close();
    }
  }, [open]);

  function handleRequestClose() {
    if (isConclusionDirty) {
      const ok = window.confirm('人工结论尚有未保存的修改，确定关闭并放弃当前草稿吗？');
      if (!ok) return;
    }
    setLoadedRecordKey('');
    setConflictBanner(null);
    setActionError('');
    setActionNotice('');
    setActionNoticeFetchAsins([]);
    setCompPickerOpen(false);
    setCompBatchDraft([]);
    setCompBatchMeta(null);
    onClose();
  }

  function handleMutationError(err: unknown) {
    if (err instanceof ResearchApiError && err.reason === 'VERSION_CONFLICT') {
      setConflictBanner({
        message: '数据已被其他成员或操作更新，请刷新最新数据后再保存（您的草稿内容已保留）。',
        currentVersion: err.currentVersion
      });
      return;
    }
    setActionError(err instanceof Error ? err.message : '操作失败');
  }

  async function handleSaveConclusion() {
    if (!detail) return;
    setActionError('');
    setActionNotice('');
    setConflictBanner(null);
    try {
      const res = await mutations.saveConclusion.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        status: statusDraft,
        noteTrend,
        noteDiff,
        noteSummary,
        rejectCompetitorAsins: statusDraft === 'STATUS_REJECTED' ? rejectCompAsins : []
      });
      const rejectedCount = statusDraft === 'STATUS_REJECTED' ? rejectCompAsins.length : 0;
      setRejectCompAsins([]);
      setLoadedRecordKey(`${detail.record.id}:${res.version}`);
      setActionNotice(
        rejectedCount > 0
          ? `调研结论已保存，并顺手放弃 ${rejectedCount} 个同质竞品（不影响其初筛结论）。`
          : '调研结论已保存。'
      );
    } catch (err) {
      handleMutationError(err);
    }
  }

  function tryStageBatchCompetitorAsins(rawText: string): boolean {
    if (!detail) return false;
    const existingSet = new Set(detail.competitors.map((c) => c.product.asin.toUpperCase()));
    const parsed = parseBatchCompetitorAsins(rawText, detail.record.targetAsin, existingSet);
    if (parsed.totalTokens < 2) return false;

    setActionError('');
    setActionNotice('');
    setActionNoticeFetchAsins([]);

    if (parsed.validNew.length === 0) {
      const reasons: string[] = [];
      if (parsed.skippedExisting.length > 0) {
        reasons.push(`${parsed.skippedExisting.length} 个已在竞品池`);
      }
      if (parsed.skippedTarget) {
        reasons.push('已跳过当前调研主体');
      }
      if (parsed.invalidTokens.length > 0) {
        reasons.push(`${parsed.invalidTokens.length} 个格式无效（需 10 位字母/数字）`);
      }
      setActionError(`未识别到可新增的竞品 ASIN（${reasons.join('，')}）。`);
      setCompBatchDraft([]);
      setCompBatchMeta(null);
      return true;
    }

    setCompBatchDraft(parsed.validNew);
    setCompBatchMeta({
      skippedExisting: parsed.skippedExisting.length,
      skippedTarget: parsed.skippedTarget,
      invalidTokens: parsed.invalidTokens
    });
    setCompBatchIncludeAvg(compRole !== 'ROLE_SIBLING');
    return true;
  }

  async function handleAddCompetitor() {
    if (!detail) return;
    const raw = compAsin.trim();
    if (!raw) {
      setActionError('请输入竞品 ASIN。');
      return;
    }
    if (/[\s,，;；\r\n]/.test(raw) && tryStageBatchCompetitorAsins(raw)) {
      setCompAsin('');
      return;
    }
    const asin = raw.toUpperCase();
    setActionError('');
    setActionNotice('');
    setActionNoticeFetchAsins([]);
    try {
      await mutations.setCompetitor.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        asin,
        role: compRole,
        selected: compRole !== 'ROLE_SIBLING'
      });
      setCompAsin('');
      setActionNotice(`已添加竞品 ${asin}。`);
      setActionNoticeFetchAsins([asin]);
    } catch (err) {
      handleMutationError(err);
    }
  }

  async function handleConfirmBatchPasteCompetitors() {
    if (!detail || compBatchDraft.length === 0) return;
    const remainingCapacity = Math.max(0, MAX_COMPETITORS - detail.competitors.length);
    if (remainingCapacity === 0) {
      setActionError(`当前竞品已达 ${MAX_COMPETITORS} 个上限，请先移除部分竞品后再添加。`);
      return;
    }
    const toSubmit = compBatchDraft.slice(0, remainingCapacity);
    const items: BatchCompetitorItemInput[] = toSubmit.map((asin) => ({
      asin,
      role: compRole,
      selected: compRole === 'ROLE_SIBLING' ? false : compBatchIncludeAvg
    }));
    setActionError('');
    setActionNotice('');
    setActionNoticeFetchAsins([]);
    try {
      const res = await mutations.batchSetCompetitors.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        items
      });
      setCompBatchDraft([]);
      setCompBatchMeta(null);
      const parts: string[] = [];
      if (res.addedCount > 0) parts.push(`新增 ${res.addedCount} 个`);
      if (res.updatedCount > 0) parts.push(`更新 ${res.updatedCount} 个`);
      setActionNotice(
        parts.length > 0 ? `已批量粘贴${parts.join('、')}竞品。` : '竞品列表无变化。'
      );
      if (res.addedCount > 0) {
        setActionNoticeFetchAsins(toSubmit);
      }
    } catch (err) {
      handleMutationError(err);
    }
  }

  async function handleBatchAddCompetitors(items: BatchCompetitorItemInput[]) {
    if (!detail || items.length === 0) return;
    setActionError('');
    setActionNotice('');
    setActionNoticeFetchAsins([]);
    try {
      const res = await mutations.batchSetCompetitors.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        items
      });
      const parts: string[] = [];
      if (res.addedCount > 0) parts.push(`新增 ${res.addedCount} 个`);
      if (res.updatedCount > 0) parts.push(`更新 ${res.updatedCount} 个`);
      setActionNotice(
        parts.length > 0 ? `已从商品库${parts.join('、')}竞品。` : '竞品列表无变化。'
      );
      if (res.addedCount > 0) {
        setActionNoticeFetchAsins(items.map((item) => item.asin));
      }
    } catch (err) {
      handleMutationError(err);
      throw err;
    }
  }

  async function handleToggleCompetitorSelected(asin: string, role: CompetitorRole, next: boolean) {
    if (!detail) return;
    setActionError('');
    try {
      await mutations.setCompetitor.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        asin,
        role,
        selected: next
      });
    } catch (err) {
      handleMutationError(err);
    }
  }

  async function handleChangeCompetitorRole(
    asin: string,
    nextRole: CompetitorRole,
    selected: boolean
  ) {
    if (!detail) return;
    setActionError('');
    try {
      await mutations.setCompetitor.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        asin,
        role: nextRole,
        selected
      });
    } catch (err) {
      handleMutationError(err);
    }
  }

  async function handleRemoveCompetitor(asin: string) {
    if (!detail) return;
    setActionError('');
    try {
      await mutations.removeCompetitor.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        asin
      });
    } catch (err) {
      handleMutationError(err);
    }
  }

  async function handleConfirmSwitchPrimarySubject() {
    if (!detail || !pendingPrimarySwitchAsin) return;
    const targetAsin = pendingPrimarySwitchAsin;
    setSwitchPrimaryError('');
    setActionError('');
    setActionNotice('');
    setSwitchingPrimaryAsin(targetAsin);
    try {
      const res = await mutations.switchPrimarySubject.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        targetAsin
      });
      setActiveAsin(res.targetAsin);
      setPendingPrimarySwitchAsin(null);
      setActionNotice(
        `已将调研主款切换为 ${res.targetAsin}，原主款 ${res.previousTargetAsin} 已保留在竞品池中。`
      );
    } catch (err) {
      const msg = err instanceof Error ? err.message : '切换调研主款失败';
      setSwitchPrimaryError(msg);
      handleMutationError(err);
    } finally {
      setSwitchingPrimaryAsin(null);
    }
  }

  async function handleRemoveCompetitorStrict(asin: string) {
    if (!detail) return;
    setActionError('');
    try {
      await mutations.removeCompetitor.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        asin,
        delistFromLibrary: true
      });
    } catch (err) {
      handleMutationError(err);
      throw err;
    }
  }

  async function handleReplaceCompetitor(oldAsin: string, newAsin: string) {
    if (!detail) return;
    setActionError('');
    try {
      const oldComp = detail.competitors.find((c) => c.product.asin === oldAsin);
      const role = oldComp?.role || 'ROLE_DIRECT';
      const alreadyExists =
        detail.product.asin === newAsin ||
        detail.competitors.some((c) => c.product.asin === newAsin);
      let nextVersion = detail.record.version;
      if (!alreadyExists) {
        const added = await mutations.setCompetitor.mutateAsync({
          marketplace,
          researchId: detail.record.id,
          expectedVersion: nextVersion,
          operationId: newOperationId(),
          asin: newAsin,
          role,
          selected: oldComp?.selected ?? true
        });
        nextVersion = added.version;
      }
      if (oldComp) {
        await mutations.removeCompetitor.mutateAsync({
          marketplace,
          researchId: detail.record.id,
          expectedVersion: nextVersion,
          operationId: newOperationId(),
          asin: oldAsin
        });
      }
    } catch (err) {
      handleMutationError(err);
      throw err;
    }
  }

  async function handleAttachKeyword(keywordId?: string, keywordText?: string) {
    if (!detail) return;
    const text = keywordText?.trim();
    if (!keywordId && !text) {
      setActionError('请输入要绑定的关键词。');
      return;
    }
    const targetAsin = activeSubject?.asin || detail.product.asin;
    setActionError('');
    setActionNotice('');
    try {
      await mutations.attachKeyword.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        ...(keywordId ? { keywordId } : { keywordText: text }),
        subjectAsin: targetAsin
      });
      setKwQuery('');
      setActionNotice(
        text ? `已为 ${targetAsin} 绑定关键词「${text}」。` : `已为 ${targetAsin} 关联关键词。`
      );
    } catch (err) {
      handleMutationError(err);
    }
  }

  async function handleBatchAttachKeywords(
    rawText: string,
    options?: { subjectAsin?: string; startVersion?: string; silent?: boolean }
  ): Promise<{ version: string; boundCount: number }> {
    if (!detail) return { version: options?.startVersion || '', boundCount: 0 };
    const targetAsin = options?.subjectAsin || activeSubject?.asin || detail.product.asin;
    const parts = Array.from(
      new Set(
        rawText
          .split(/[\r\n,，;；]+/)
          .map((s) => s.trim())
          .filter(Boolean)
      )
    );
    if (parts.length === 0) {
      if (!options?.silent) {
        setActionError(
          `请输入至少一个关键词（每行一个，单主体最多 ${MAX_RESEARCH_KEYWORDS} 个）。`
        );
      }
      return { version: options?.startVersion || detail.record.version, boundCount: 0 };
    }
    const subjectExistingIds = new Set(subjectKeywordMap.get(targetAsin) || []);
    const remaining = Math.max(0, MAX_RESEARCH_KEYWORDS - subjectExistingIds.size);
    if (remaining === 0) {
      if (!options?.silent) {
        setActionError(
          `主体 ${targetAsin} 最多绑定 ${MAX_RESEARCH_KEYWORDS} 个关键词，请先移除已有关键词。`
        );
      }
      return { version: options?.startVersion || detail.record.version, boundCount: 0 };
    }
    const existingSet = new Set(
      detail.keywords
        .filter((k) => subjectExistingIds.has(k.keyword.id))
        .map((k) => k.keyword.text.trim().toLowerCase())
    );
    const toBind = parts.filter((p) => !existingSet.has(p.toLowerCase())).slice(0, remaining);
    if (toBind.length === 0) {
      if (!options?.silent) {
        setActionNotice(`输入的关键词均已绑定到 ${targetAsin}。`);
        setKwBatchOpen(false);
        setKwBatchText('');
      }
      return { version: options?.startVersion || detail.record.version, boundCount: 0 };
    }
    if (!options?.silent) {
      setActionError('');
      setActionNotice('');
      setKwBatchBusy(true);
    }
    let version = options?.startVersion || detail.record.version;
    let boundCount = 0;
    try {
      for (const text of toBind) {
        const res = await mutations.attachKeyword.mutateAsync({
          marketplace,
          researchId: detail.record.id,
          expectedVersion: version,
          operationId: newOperationId(),
          keywordText: text,
          subjectAsin: targetAsin
        });
        version = res.version;
        boundCount++;
      }
      if (!options?.silent) {
        setKwBatchText('');
        setKwBatchOpen(false);
        setKwQuery('');
        const skipped = parts.length - toBind.length;
        setActionNotice(
          skipped > 0
            ? `已为 ${targetAsin} 批量绑定 ${boundCount} 个关键词（跳过重复或超出上限的 ${skipped} 个）。`
            : `已为 ${targetAsin} 批量绑定 ${boundCount} 个关键词。`
        );
      }
    } catch (err) {
      handleMutationError(err);
    } finally {
      if (!options?.silent) {
        setKwBatchBusy(false);
      }
    }
    return { version, boundCount };
  }

  function handleToggleKeywordVisible(keywordId: string, next: boolean) {
    setKeywordVisibilityOverrides((prev) => ({
      ...prev,
      [keywordId]: next
    }));
  }

  function handleShowOnlySubjectKeywords() {
    setKeywordVisibilityOverrides({});
  }

  function handleShowAllPoolKeywords() {
    if (!detail) return;
    const next: Record<string, boolean> = {};
    for (const kw of detail.keywords) {
      next[kw.keyword.id] = true;
    }
    setKeywordVisibilityOverrides(next);
  }

  async function handleMoveKeyword(index: number, delta: -1 | 1) {
    if (!detail || (activeSubject && !activeSubject.isPrimary)) return;
    const primaryIds = subjectKeywordMap.get(detail.product.asin) || [];
    const primaryLinks = detail.keywords.filter((k) => primaryIds.includes(k.keyword.id));
    const link = detail.keywords[index];
    if (!link) return;
    const pIdx = primaryLinks.findIndex((k) => k.keyword.id === link.keyword.id);
    const pTarget = pIdx + delta;
    if (pIdx < 0 || pTarget < 0 || pTarget >= primaryLinks.length) return;
    const next = primaryLinks.map((k) => k.keyword.id);
    [next[pIdx], next[pTarget]] = [next[pTarget], next[pIdx]];
    setActionError('');
    try {
      await mutations.reorderKeywords.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        keywordIds: next
      });
    } catch (err) {
      handleMutationError(err);
    }
  }

  async function handleRemoveKeyword(keywordId: string) {
    if (!detail) return;
    const targetAsin = activeSubject?.asin || detail.product.asin;
    setActionError('');
    try {
      await mutations.removeKeyword.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        expectedVersion: detail.record.version,
        operationId: newOperationId(),
        keywordId,
        subjectAsin: targetAsin
      });
    } catch (err) {
      handleMutationError(err);
    }
  }

  async function handleLoadMoreLogs() {
    if (!detail || loadingLogs) return;
    setLoadingLogs(true);
    try {
      const existing = extraLogs.length > 0 ? extraLogs : detail.recentLogs;
      const lastId = logsCursor || existing[existing.length - 1]?.id;
      const res = await listLogs(marketplace, detail.record.id, lastId, 20);
      setExtraLogs((prev) => {
        const base = prev.length > 0 ? prev : detail.recentLogs;
        const seen = new Set(base.map((l) => l.id));
        return [...base, ...res.items.filter((i) => !seen.has(i.id))];
      });
      setLogsCursor(res.nextCursor);
    } catch (err) {
      setActionError(err instanceof Error ? err.message : '加载审计日志失败');
    } finally {
      setLoadingLogs(false);
    }
  }

  const allLogs = extraLogs.length > 0 ? extraLogs : detail?.recentLogs || [];
  const allWarnings = useMemo(() => {
    if (!detail) return [];
    const set = new Set<string>([
      ...(detail.warnings || []),
      ...(detail.comparison?.warnings || [])
    ]);
    return Array.from(set);
  }, [detail]);

  const [extActionUrl, setExtActionUrl] = useState('');
  const [monthlySyncingKey, setMonthlySyncingKey] = useState('');

  async function handleFetchAmazonProduct(asin: string) {
    if (!detail) return;
    setActionError('');
    setActionNotice('');
    setExtActionUrl('');
    setAmazonFetchingAsin(asin);
    try {
      const captured = await fetchAmazonProductViaExtension(asin, marketplace);
      const snapshot = {
        pageHtml: captured.pageHtml,
        pageUrl: captured.pageUrl,
        clientSource: captured.clientSource
      };
      const res = await mutations.fetchProductFromAmazon.mutateAsync({
        marketplace,
        researchId: detail.record.id,
        asin,
        ...snapshot
      });
      setAmazonSyncAsin(asin);
      setAmazonSyncResult(res);
    } catch (err) {
      if (err instanceof ExtensionBridgeError) {
        setActionError(err.message);
        if (err.actionUrl) setExtActionUrl(err.actionUrl);
      } else {
        setActionError(err instanceof Error ? err.message : '获取商品资料失败。');
      }
    } finally {
      setAmazonFetchingAsin('');
    }
  }

  async function handleFetchReviews(params: {
    marketplace: string;
    researchId: string;
    asin: string;
    page?: number;
    source?: 'amazon' | 'sellersprite';
  }) {
    const { source: _source, ...request } = params;
    setExtActionUrl('');
    let snapshot: { pageHtml: string; pageUrl: string; clientSource: string };
    try {
      const captured = await fetchSellerSpriteReviewsViaExtension(
        params.asin,
        params.marketplace,
        params.page ?? 1
      );
      snapshot = {
        pageHtml: captured.pageHtml,
        pageUrl: captured.pageUrl,
        clientSource: captured.clientSource
      };
    } catch (err) {
      if (err instanceof ExtensionBridgeError && err.actionUrl) {
        setExtActionUrl(err.actionUrl);
        setActionError(err.message);
      }
      throw err;
    }
    return mutations.fetchReviewsFromAmazon.mutateAsync({
      ...request,
      ...snapshot
    });
  }

  async function handleSyncSellerSpriteMonthly(
    targetKind: 'product_monthly' | 'keyword_monthly',
    targetValue: string
  ) {
    const trimmed = targetValue.trim();
    if (!trimmed) return;
    const syncKey = `${targetKind}:${trimmed}`;
    setActionError('');
    setActionNotice('');
    setExtActionUrl('');
    setMonthlySyncingKey(syncKey);
    try {
      const csvRes =
        targetKind === 'product_monthly'
          ? await fetchSellerSpriteProductMonthlyViaExtension(trimmed, marketplace)
          : await fetchSellerSpriteKeywordMonthlyViaExtension(trimmed, marketplace);
      if (
        targetKind === 'keyword_monthly' &&
        detail &&
        csvRes.coreKeywords &&
        csvRes.coreKeywords.length > 0 &&
        activeSubjectKeywordIds.length < MAX_RESEARCH_KEYWORDS
      ) {
        await handleBatchAttachKeywords(csvRes.coreKeywords.map((k) => k.keyword).join('\n'), {
          subjectAsin: activeSubject?.asin || detail.product.asin,
          silent: true
        });
      }
      if (targetKind === 'keyword_monthly') {
        const merged = mergeKeywordMonthlyCsvs([csvRes.csvText || '']);
        if (merged.keptRows === 0) {
          setActionError(`关键词「${trimmed}」在卖家精灵暂无有效（月搜索量 > 0）的月度趋势数据。`);
          return;
        }
        const generatedFile = new File([merged.csvText], csvRes.fileName, {
          type: 'text/csv;charset=utf-8'
        });
        onImportCsvFile?.(targetKind, generatedFile);
      } else {
        const dataRows = (csvRes.csvText || '')
          .replace(/^\uFEFF/, '')
          .split(/\r?\n/)
          .filter((line) => line.trim().length > 0);
        if (dataRows.length <= 1) {
          setActionError(`单子体「${trimmed}」在卖家精灵暂无任何月度销量数据。`);
          return;
        }
        const generatedFile = new File([csvRes.csvText], csvRes.fileName, {
          type: 'text/csv;charset=utf-8'
        });
        onImportCsvFile?.(targetKind, generatedFile);
      }
    } catch (err) {
      if (err instanceof ExtensionBridgeError) {
        setActionError(err.message);
        if (err.actionUrl) setExtActionUrl(err.actionUrl);
      } else {
        setActionError(err instanceof Error ? err.message : '同步月度趋势失败。');
      }
    } finally {
      setMonthlySyncingKey('');
    }
  }

  async function handleSyncPoolKeywordMonthly() {
    if (!detail || subjectPool.length === 0) return;
    const orderedSubjects = [
      ...(activeSubject ? [activeSubject] : []),
      ...subjectPool.filter((s) => !activeSubject || s.asin !== activeSubject.asin)
    ];
    if (orderedSubjects.length === 0) return;

    setBatchFetchOpen(false);
    setActionError('');
    setActionNotice('');
    setExtActionUrl('');
    setMonthlySyncingKey('keyword_monthly:__pool__');

    const rawCsvs: string[] = [];
    const coreKeywordsByAsin = new Map<string, string[]>();
    const coreKeywordsByParent = new Map<string, string[]>();
    const succeededParents = new Set<string>();
    const okAsins: string[] = [];
    const emptyAsins: string[] = [];
    const skippedSameParentAsins: string[] = [];
    let lastActionUrl = '';
    let lastErrorMessage = '';
    let abortedByAuth = false;

    try {
      for (let idx = 0; idx < orderedSubjects.length; idx++) {
        const subject = orderedSubjects[idx];
        const asin = subject.asin;
        const parentAsin = subject.product.parentAsin?.trim() || '';
        // 同父体下已有成功拉到关键词的子体时跳过重复查询，但复用同父体反查词绑定回当前主体
        if (parentAsin && succeededParents.has(parentAsin)) {
          skippedSameParentAsins.push(asin);
          const shared = coreKeywordsByParent.get(parentAsin);
          if (shared && shared.length > 0) {
            coreKeywordsByAsin.set(asin, shared);
          }
          continue;
        }
        setActionNotice(`正在同步全池关键词趋势（${idx + 1}/${orderedSubjects.length}：${asin}）…`);
        try {
          const csvRes = await fetchSellerSpriteKeywordMonthlyViaExtension(asin, marketplace);
          if (csvRes.coreKeywords && csvRes.coreKeywords.length > 0) {
            const seenLower = new Set<string>();
            const subjectKws: string[] = [];
            for (const item of csvRes.coreKeywords) {
              const kw = item.keyword?.trim();
              const lower = kw?.toLowerCase() || '';
              if (kw && !seenLower.has(lower)) {
                seenLower.add(lower);
                subjectKws.push(kw);
              }
            }
            if (subjectKws.length > 0) {
              coreKeywordsByAsin.set(asin, subjectKws);
              if (parentAsin) {
                coreKeywordsByParent.set(parentAsin, subjectKws);
              }
            }
          }
          const single = mergeKeywordMonthlyCsvs([csvRes.csvText || '']);
          if (single.keptRows === 0) {
            emptyAsins.push(asin);
          } else {
            rawCsvs.push(csvRes.csvText);
            okAsins.push(asin);
            if (parentAsin) succeededParents.add(parentAsin);
          }
        } catch (err) {
          if (
            err instanceof ExtensionBridgeError &&
            (err.code === 'LOGIN_REQUIRED' ||
              err.code === 'CAPTCHA_REQUIRED' ||
              err.code === 'RATE_LIMITED')
          ) {
            abortedByAuth = true;
            setActionError(err.message);
            if (err.actionUrl) setExtActionUrl(err.actionUrl);
            break;
          }
          emptyAsins.push(asin);
          if (err instanceof ExtensionBridgeError) {
            lastErrorMessage = err.message;
            if (err.actionUrl) lastActionUrl = err.actionUrl;
          } else if (err instanceof Error) {
            lastErrorMessage = err.message;
          }
        }
        if (idx < orderedSubjects.length - 1) {
          await new Promise((r) => window.setTimeout(r, 1200));
        }
      }

      if (coreKeywordsByAsin.size > 0) {
        let curVersion = detail.record.version;
        for (const [asin, kws] of coreKeywordsByAsin.entries()) {
          if (kws.length === 0) continue;
          const res = await handleBatchAttachKeywords(kws.join('\n'), {
            subjectAsin: asin,
            startVersion: curVersion,
            silent: true
          });
          if (res.version) {
            curVersion = res.version;
          }
        }
      }

      const merged = mergeKeywordMonthlyCsvs(rawCsvs);
      if (merged.keptRows > 0) {
        const mergedFile = new File(
          [merged.csvText],
          `research-pool-keywords-${detail.record.id}-${okAsins.length}asins.csv`,
          { type: 'text/csv;charset=utf-8' }
        );
        const extras: string[] = [];
        if (skippedSameParentAsins.length > 0) {
          extras.push(`同父体去重跳过 ${skippedSameParentAsins.length} 款`);
        }
        if (merged.droppedZeroRows > 0) {
          extras.push(`已过滤 ${merged.droppedZeroRows} 条月搜索量为 0 的行`);
        }
        if (merged.droppedDupRows > 0) {
          extras.push(`已去重 ${merged.droppedDupRows} 条重复月度行`);
        }
        if (emptyAsins.length > 0) {
          extras.push(`无数据跳过：${emptyAsins.join('、')}`);
        }
        setActionNotice(
          `已从 ${okAsins.length} 款商品同步 ${merged.keptRows} 条有效关键词月度趋势${extras.length > 0 ? `（${extras.join('；')}）` : ''}。`
        );
        onImportCsvFile?.('keyword_monthly', mergedFile);
      } else if (!abortedByAuth) {
        setActionError(
          `全部 ${orderedSubjects.length} 款商品均未在卖家精灵读取到有效（月搜索量 > 0）的关键词月度趋势${lastErrorMessage ? `：${lastErrorMessage}` : ''}。`
        );
        if (lastActionUrl) setExtActionUrl(lastActionUrl);
      }
    } finally {
      setMonthlySyncingKey('');
    }
  }

  async function handleSyncPendingKeywords() {
    if (!detail) return;
    // 先按小写去重待补齐关键词，避免重复查询相同词
    const seen = new Set<string>();
    const pendingKeywords: string[] = [];
    for (const k of detail.keywords) {
      if (k.points.length > 0) continue;
      const text = k.keyword.text.trim();
      const lower = text.toLowerCase();
      if (text && !seen.has(lower)) {
        seen.add(lower);
        pendingKeywords.push(text);
      }
    }
    if (pendingKeywords.length === 0) return;

    setBatchFetchOpen(false);
    setActionError('');
    setActionNotice('');
    setExtActionUrl('');
    setMonthlySyncingKey('keyword_monthly:__pending__');

    const rawCsvs: string[] = [];
    const okWords: string[] = [];
    const emptyWords: string[] = [];
    let abortedByAuth = false;

    try {
      for (let i = 0; i < pendingKeywords.length; i++) {
        const kw = pendingKeywords[i];
        setActionNotice(`正在同步待补齐关键词（${i + 1}/${pendingKeywords.length}：${kw}）…`);
        try {
          const csvRes = await fetchSellerSpriteKeywordMonthlyViaExtension(kw, marketplace);
          const single = mergeKeywordMonthlyCsvs([csvRes.csvText || '']);
          if (single.keptRows === 0) {
            emptyWords.push(kw);
          } else {
            rawCsvs.push(csvRes.csvText);
            okWords.push(kw);
          }
        } catch (err) {
          if (
            err instanceof ExtensionBridgeError &&
            (err.code === 'LOGIN_REQUIRED' ||
              err.code === 'CAPTCHA_REQUIRED' ||
              err.code === 'RATE_LIMITED')
          ) {
            abortedByAuth = true;
            setActionError(err.message);
            if (err.actionUrl) setExtActionUrl(err.actionUrl);
            break;
          }
          emptyWords.push(kw);
        }
        if (i < pendingKeywords.length - 1) {
          await new Promise((r) => window.setTimeout(r, 1200));
        }
      }

      const merged = mergeKeywordMonthlyCsvs(rawCsvs);
      if (merged.keptRows > 0) {
        const mergedFile = new File(
          [merged.csvText],
          `research-pending-keywords-${detail.record.id}-${okWords.length}kws.csv`,
          { type: 'text/csv;charset=utf-8' }
        );
        setActionNotice(
          emptyWords.length > 0
            ? `已同步 ${okWords.length}/${pendingKeywords.length} 个关键词（${merged.keptRows} 条有效月度数据，无数据已跳过：${emptyWords.join('、')}）。`
            : `已同步全部 ${okWords.length} 个待补齐关键词（${merged.keptRows} 条有效月度数据）。`
        );
        onImportCsvFile?.('keyword_monthly', mergedFile);
      } else if (!abortedByAuth) {
        setActionError(
          `待补齐关键词（${pendingKeywords.join('、')}）在卖家精灵均暂无有效月度趋势数据。`
        );
      }
    } finally {
      setMonthlySyncingKey('');
    }
  }

  const isPointerOutsideDialog = (e: ReactPointerEvent<HTMLDialogElement>) => {
    const el = dialogRef.current;
    if (!el) return false;
    const r = el.getBoundingClientRect();
    return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
  };

  const tabBadge = (key: DetailTabKey): string | null => {
    if (!detail) return null;
    switch (key) {
      case 'keywords':
        return String(detail.keywords.length);
      case 'competitors':
        return String(detail.competitors.length);
      case 'reviews':
        return String((detail.reviewInsights || []).length);
      case 'profit':
        return String((detail.costPlans || []).length);
      default:
        return null;
    }
  };

  const hiddenAttr = (key: DetailTabKey) => activeTab !== key;

  return (
    <dialog
      ref={dialogRef}
      aria-labelledby={titleId}
      onCancel={(e) => {
        if (e.target !== dialogRef.current) return;
        e.preventDefault();
        handleRequestClose();
      }}
      onPointerDown={(e) => {
        pressedOutsideRef.current = e.target === dialogRef.current && isPointerOutsideDialog(e);
      }}
      onPointerUp={(e) => {
        if (
          e.target === dialogRef.current &&
          pressedOutsideRef.current &&
          isPointerOutsideDialog(e)
        ) {
          handleRequestClose();
        }
        pressedOutsideRef.current = false;
      }}
      className={cn(
        'm-auto h-[min(90dvh,920px)] max-h-[90dvh] w-[min(96vw,1160px)] max-w-none overflow-hidden rounded-2xl border border-border/80 bg-background p-0 text-foreground shadow-2xl',
        'overscroll-contain backdrop:overflow-hidden backdrop:bg-black/55 backdrop:backdrop-blur-[2px] backdrop:overscroll-contain'
      )}
    >
      <div className='flex h-full flex-col'>
        {/* Sticky Modal Header */}
        <div className='flex items-start justify-between gap-3 border-b bg-card/60 px-6 py-4'>
          <div className='min-w-0'>
            <div className='flex flex-wrap items-center gap-2'>
              <h2 id={titleId} className='font-mono text-base font-semibold'>
                {activeSubject?.asin || detail?.record.targetAsin || '加载中...'}
              </h2>
              {subjectPool.length > 1 && activeSubject ? (
                <div className='flex items-center gap-1.5'>
                  <select
                    aria-label='切换展示主体'
                    value={activeSubject.asin}
                    onChange={(e) => setActiveAsin(e.target.value)}
                    className='max-w-[260px] rounded-md border bg-background px-2 py-0.5 text-xs font-medium text-foreground'
                  >
                    {subjectPool.map((item) => (
                      <option key={item.asin} value={item.asin}>
                        {item.asin} · {item.roleLabel}
                        {item.product.priceMinor
                          ? ` · ${formatMinorUSD(item.product.priceMinor)}`
                          : ''}
                      </option>
                    ))}
                  </select>
                  {!activeSubject.isPrimary ? (
                    <button
                      type='button'
                      onClick={() => setActiveAsin('')}
                      className='rounded border bg-background px-1.5 py-0.5 text-[11px] text-muted-foreground hover:bg-muted hover:text-foreground'
                    >
                      返回主款
                    </button>
                  ) : null}
                </div>
              ) : null}
              <span className='rounded bg-muted px-1.5 py-0.5 text-[11px] font-medium'>
                {marketplace} · USD
              </span>
              {detail ? (
                <span className='rounded bg-primary/10 px-2 py-0.5 text-[11px] font-medium text-primary'>
                  {STATUS_LABELS[detail.record.status] || detail.record.status}
                </span>
              ) : null}
              {detail ? (
                <span className='text-[11px] text-muted-foreground'>v{detail.record.version}</span>
              ) : null}
            </div>
            {(() => {
              const displayProduct = activeSubject?.product || detail?.product;
              const primaryTitle =
                displayProduct?.titleZh ||
                displayProduct?.title ||
                displayProduct?.titleEn ||
                '暂无商品标题';
              const secondaryEn =
                displayProduct?.titleEn && displayProduct.titleEn.trim() !== primaryTitle.trim()
                  ? displayProduct.titleEn
                  : '';
              const canBackfillTitle =
                Boolean(detail) &&
                !displayProduct?.titleZh?.trim() &&
                Boolean((displayProduct?.titleEn || displayProduct?.title || '').trim());
              return (
                <>
                  <div className='mt-1 flex items-center gap-2'>
                    <p className='line-clamp-1 text-xs text-foreground/90' title={primaryTitle}>
                      {primaryTitle}
                    </p>
                    {canBackfillTitle && detail ? (
                      <button
                        type='button'
                        disabled={mutations.translateContent.isPending}
                        onClick={() =>
                          void mutations.translateContent.mutateAsync({
                            marketplace,
                            researchId: detail.record.id,
                            includeTitles: true,
                            includeReviews: false
                          })
                        }
                        className='inline-flex shrink-0 items-center gap-1 rounded border border-border/80 bg-muted/40 px-1.5 py-0.5 text-[10px] font-medium text-foreground hover:bg-muted disabled:opacity-50'
                      >
                        {mutations.translateContent.isPending ? (
                          <Icons.spinner className='size-2.5 animate-spin' />
                        ) : (
                          <Icons.sparkles className='size-2.5 text-amber-500' />
                        )}
                        翻译标题
                      </button>
                    ) : null}
                  </div>
                  {secondaryEn ? (
                    <p
                      lang='en'
                      className='mt-0.5 line-clamp-1 text-[11px] text-muted-foreground'
                      title={secondaryEn}
                    >
                      {secondaryEn}
                    </p>
                  ) : null}
                </>
              );
            })()}
          </div>
          <div className='flex shrink-0 items-center gap-2'>
            {detail && activeSubject ? (
              <>
                <ExtensionSlot
                  slot='research-product-profile'
                  asin={activeSubject.asin}
                  marketplace={marketplace}
                  researchId={detail.record.id}
                  label={activeSubject.isPrimary ? '获取商品资料' : '获取当前主体'}
                  busy={amazonFetchingAsin === activeSubject.asin}
                  disabled={amazonFetchingAsin !== ''}
                  onAction={() => void handleFetchAmazonProduct(activeSubject.asin)}
                />
                {subjectPool.length > 1 ? (
                  <ExtensionSlot
                    slot='research-product-profile'
                    asin={detail.product.asin}
                    marketplace={marketplace}
                    researchId={detail.record.id}
                    label={`批量获取全池 (${subjectPool.length})`}
                    busy={false}
                    disabled={amazonFetchingAsin !== ''}
                    onAction={() => openBatchFetch('all')}
                  />
                ) : null}
              </>
            ) : null}
            <button
              type='button'
              onClick={handleRequestClose}
              aria-label='关闭调研详情'
              className='rounded-md p-1.5 text-muted-foreground hover:bg-muted hover:text-foreground'
            >
              <Icons.close className='size-4' />
            </button>
          </div>
        </div>

        {/* Single-row Horizontal Tab Bar */}
        {detail ? (
          <div className='border-b bg-muted/25 px-6'>
            <div
              role='tablist'
              tabIndex={-1}
              aria-label='调研详情分栏'
              className='flex flex-nowrap items-center gap-1 overflow-x-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden'
              onKeyDown={(e) => {
                const idx = DETAIL_TABS.findIndex((t) => t.key === activeTab);
                if (idx < 0) return;
                if (e.key === 'ArrowRight') {
                  e.preventDefault();
                  selectTab(DETAIL_TABS[(idx + 1) % DETAIL_TABS.length].key, true);
                } else if (e.key === 'ArrowLeft') {
                  e.preventDefault();
                  selectTab(
                    DETAIL_TABS[(idx - 1 + DETAIL_TABS.length) % DETAIL_TABS.length].key,
                    true
                  );
                } else if (e.key === 'Home') {
                  e.preventDefault();
                  selectTab(DETAIL_TABS[0].key, true);
                } else if (e.key === 'End') {
                  e.preventDefault();
                  selectTab(DETAIL_TABS[DETAIL_TABS.length - 1].key, true);
                }
              }}
            >
              {DETAIL_TABS.map((tab) => {
                const selected = activeTab === tab.key;
                const badge = tabBadge(tab.key);
                return (
                  <button
                    key={tab.key}
                    ref={(el) => {
                      tabRefs.current[tab.key] = el;
                    }}
                    id={`${tabBaseId}-tab-${tab.key}`}
                    type='button'
                    role='tab'
                    aria-selected={selected}
                    tabIndex={selected ? 0 : -1}
                    onClick={() => selectTab(tab.key)}
                    className={cn(
                      'research-modal-tab relative inline-flex shrink-0 cursor-pointer items-center gap-1.5 px-3.5 py-2.5 text-xs font-medium whitespace-nowrap transition-colors',
                      selected ? 'text-foreground' : 'text-muted-foreground hover:text-foreground'
                    )}
                  >
                    <span>{tab.label}</span>
                    {badge !== null ? (
                      <span
                        className={cn(
                          'rounded-full px-1.5 py-0.2 text-[10px] tabular-nums',
                          selected ? 'bg-primary/12 text-primary' : 'bg-muted text-muted-foreground'
                        )}
                      >
                        {badge}
                      </span>
                    ) : null}
                    {tab.key === 'conclusion' && isConclusionDirty ? (
                      <span
                        title='有未保存的结论修改'
                        className='inline-block h-1.5 w-1.5 rounded-full bg-amber-500'
                      />
                    ) : null}
                  </button>
                );
              })}
            </div>
          </div>
        ) : null}

        {/* Scrollable Body */}
        <div ref={bodyScrollRef} className='flex-1 overflow-y-auto px-6 py-5'>
          {detailQuery.isLoading ? (
            <div className='flex items-center justify-center py-16 text-sm text-muted-foreground'>
              <Icons.spinner className='mr-2 size-4 animate-spin' />
              正在加载调研详情...
            </div>
          ) : detailQuery.isError ? (
            <div className='rounded-lg border border-destructive/40 bg-destructive/10 p-4 text-xs text-destructive'>
              {(detailQuery.error as Error)?.message || '加载调研详情失败。'}
            </div>
          ) : detail ? (
            <>
              {actionError || actionNotice || allWarnings.length > 0 ? (
                <div className='mb-5 space-y-3'>
                  {actionError ? (
                    <div className='flex flex-wrap items-center justify-between gap-2 rounded-lg border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive'>
                      <div className='flex items-start gap-2'>
                        <Icons.alertCircle className='mt-0.5 size-4 shrink-0' />
                        <span>{actionError}</span>
                      </div>
                      {extActionUrl ? (
                        <button
                          type='button'
                          onClick={() => void openLoginTabViaExtension(extActionUrl)}
                          className='rounded-md border border-destructive/40 bg-background px-2.5 py-1 text-xs font-medium text-foreground hover:bg-muted'
                        >
                          前往登录 / 验证
                        </button>
                      ) : null}
                    </div>
                  ) : null}
                  {actionNotice ? (
                    <div
                      role='status'
                      className='flex flex-wrap items-center justify-between gap-2 rounded-lg border border-emerald-500/40 bg-emerald-500/10 px-3 py-2 text-xs text-emerald-700 dark:text-emerald-300'
                    >
                      <div className='flex items-start gap-2'>
                        <Icons.circleCheck className='mt-0.5 size-4 shrink-0' />
                        <span>{actionNotice}</span>
                      </div>
                      {(() => {
                        const pendingAdded = actionNoticeFetchAsins.filter((a) =>
                          missingCompetitorSummary.missingSet.has(a)
                        );
                        if (pendingAdded.length === 0) return null;
                        return (
                          <button
                            type='button'
                            onClick={() => {
                              setActionNoticeFetchAsins([]);
                              openBatchFetch('missing', {
                                targetAsins: pendingAdded,
                                scopeLabel: '刚添加的竞品'
                              });
                            }}
                            className='rounded-md border border-emerald-500/40 bg-background px-2.5 py-1 text-xs font-medium text-foreground hover:bg-muted'
                          >
                            立即补齐刚添加的 {pendingAdded.length} 个竞品
                          </button>
                        );
                      })()}
                    </div>
                  ) : null}

                  {/* Non-blocking evidence warnings */}
                  {allWarnings.length > 0 ? (
                    <div className='rounded-lg border border-amber-500/35 bg-amber-500/10 px-3.5 py-2.5 text-xs text-amber-900 dark:text-amber-200'>
                      <div className='flex items-center gap-1.5 font-medium'>
                        <Icons.warning className='size-3.5 shrink-0' />
                        证据提示（仅提醒，不阻断人工结论保存）
                      </div>
                      <ul className='mt-1 list-disc space-y-0.5 pl-5 text-[11px]'>
                        {allWarnings.map((w) => (
                          <li key={w}>{WARNING_LABELS[w] || w}</li>
                        ))}
                      </ul>
                    </div>
                  ) : null}
                </div>
              ) : null}

              {hasSavedBatchTask && !batchFetchOpen ? (
                <div
                  role='status'
                  className='mb-5 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-primary/35 bg-primary/[0.04] px-3.5 py-2.5 text-xs'
                >
                  <span className='font-medium text-foreground'>
                    检测到本调研存在未完成的批量采集任务，可从上次中断步骤继续（已完成步骤将自动跳过）。
                  </span>
                  <div className='flex items-center gap-1.5'>
                    <button
                      type='button'
                      onClick={() => openBatchFetch('all')}
                      className='rounded-md bg-primary px-2.5 py-1 font-medium text-primary-foreground hover:bg-primary/90'
                    >
                      恢复批量采集任务
                    </button>
                    <button
                      type='button'
                      onClick={() => {
                        deleteBatchFetchTask({
                          workspaceId: session.workspaceId,
                          userId: session.id,
                          marketplace,
                          researchId: detail.record.id
                        });
                        setHasSavedBatchTask(false);
                      }}
                      className='rounded-md border bg-background px-2.5 py-1 text-destructive hover:bg-destructive/10'
                    >
                      放弃任务
                    </button>
                  </div>
                </div>
              ) : null}

              <ResearchBatchFetchPanel
                open={batchFetchOpen}
                preset={batchFetchPreset}
                scopeLabel={batchFetchScopeLabel || undefined}
                targetAsins={batchFetchTargetAsins.length > 0 ? batchFetchTargetAsins : undefined}
                workspaceId={session.workspaceId}
                userId={session.id}
                marketplace={marketplace}
                researchId={detail.record.id}
                subjects={batchSubjects}
                onFetchAmazonToBackend={(params) =>
                  mutations.fetchProductFromAmazon.mutateAsync(params)
                }
                onConfirmAmazonDiffs={(params) =>
                  mutations.confirmAmazonProductDiffs.mutateAsync(params)
                }
                onImportMonthlyCsv={
                  onImportCsvFile
                    ? (file, onCommitted, lifecycle) =>
                        onImportCsvFile('product_monthly', file, onCommitted, lifecycle)
                    : undefined
                }
                onMonthlyImportCompleted={(count) => {
                  setActionNotice(`已导入 ${count} 款商品的月度趋势数据。`);
                  setActionNoticeFetchAsins([]);
                }}
                onRefreshDetail={async () => {
                  await detailQuery.refetch();
                }}
                onCheckImportBatchStatus={async (batchId) => {
                  try {
                    const preview = await getImportPreview(marketplace, batchId, 1, 1);
                    return preview.status || null;
                  } catch {
                    return null;
                  }
                }}
                onRemoveCompetitor={handleRemoveCompetitorStrict}
                onReplaceCompetitor={handleReplaceCompetitor}
                onClearScope={() => {
                  setBatchFetchTargetAsins([]);
                  setBatchFetchScopeLabel('');
                }}
                onTaskStateChange={setHasSavedBatchTask}
                onClose={() => {
                  setBatchFetchOpen(false);
                  setBatchFetchTargetAsins([]);
                  setBatchFetchScopeLabel('');
                }}
              />

              {amazonSyncResult ? (
                <div className='mb-5'>
                  <AmazonFieldSyncCard
                    fetchResult={{
                      asinLabel: amazonSyncAsin,
                      filledFields: amazonSyncResult.filledFields || [],
                      unchangedFields: amazonSyncResult.unchangedFields || [],
                      pendingDiffs: amazonSyncResult.pendingDiffs || [],
                      unavailableFields: amazonSyncResult.unavailableFields || [],
                      confirmToken: amazonSyncResult.confirmToken || '',
                      warnings: amazonSyncResult.warnings || []
                    }}
                    confirming={mutations.confirmAmazonProductDiffs.isPending}
                    onConfirm={async (confirmToken, selectedFields) => {
                      const res = await mutations.confirmAmazonProductDiffs.mutateAsync({
                        marketplace,
                        researchId: detail.record.id,
                        asin: amazonSyncAsin,
                        confirmToken,
                        selectedFields
                      });
                      return {
                        appliedFields: res.appliedFields || [],
                        skippedFields: res.skippedFields || [],
                        staleDiffs: res.staleDiffs || [],
                        nextConfirmToken: res.nextConfirmToken || '',
                        conflict: Boolean(res.conflict)
                      };
                    }}
                    onDismiss={() => {
                      setAmazonSyncResult(null);
                      setAmazonSyncAsin('');
                    }}
                  />
                </div>
              ) : null}

              {/* Tab 1: Overview & Sales Trend */}
              <div
                ref={(el) => {
                  panelRefs.current.overview = el;
                }}
                role='tabpanel'
                aria-labelledby={`${tabBaseId}-tab-overview`}
                hidden={hiddenAttr('overview')}
              >
                <div className='space-y-5'>
                  {/* Section 1: Target & Upstream Summary */}
                  {(() => {
                    const currentProduct = activeSubject?.product || detail.product;
                    const isPrimarySubject = !activeSubject || activeSubject.isPrimary;
                    return (
                      <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
                        <div className='rounded-lg border p-3 text-xs'>
                          <div className='text-muted-foreground'>
                            {isPrimarySubject
                              ? '目标售价'
                              : `当前主体售价（${activeSubject.roleLabel}）`}
                          </div>
                          <div className='mt-1 text-base font-semibold'>
                            {formatMinorUSD(currentProduct.priceMinor)}
                          </div>
                          <div className='mt-1 text-[11px] text-muted-foreground'>
                            价格更新：{formatDateTimeShort(currentProduct.priceAsOf)}
                          </div>
                        </div>
                        <div className='rounded-lg border p-3 text-xs'>
                          <div className='text-muted-foreground'>评分 / 评论 / 履约</div>
                          <div className='mt-1 text-base font-semibold'>
                            {formatRating(currentProduct.ratingHundredths)} ·{' '}
                            {formatInteger(currentProduct.reviewCount)}
                          </div>
                          <div className='mt-1 text-[11px] text-muted-foreground'>
                            {currentProduct.fulfillment || '暂无履约'} · 上架{' '}
                            {currentProduct.launchDate || '暂无'}
                          </div>
                        </div>
                        <div className='rounded-lg border p-3 text-xs'>
                          <div className='text-muted-foreground'>上游初筛状态（只读）</div>
                          <div className='mt-1 text-base font-semibold'>
                            {detail.upstream.matched
                              ? UPSTREAM_STATUS_LABELS[detail.upstream.manualStatus || ''] ||
                                '已关联初筛'
                              : '未关联初筛'}
                          </div>
                          <div className='mt-1 text-[11px] text-muted-foreground'>
                            父 ASIN：{currentProduct.parentAsin || '暂无'}
                          </div>
                        </div>
                        <div className='rounded-lg border p-3 text-xs'>
                          <div className='text-muted-foreground'>上游毛利率 / 单件利润</div>
                          <div className='mt-1 text-base font-semibold'>
                            {formatBpPercent(detail.upstream.profitMarginBp)} /{' '}
                            {formatMinorUSD(detail.upstream.unitProfitMinor)}
                          </div>
                          <div className='mt-1 text-[11px] text-muted-foreground'>
                            测算时间：{formatDateTimeShort(detail.upstream.calculatedAt)}
                          </div>
                        </div>
                      </div>
                    );
                  })()}

                  {/* Section 2: Sales & Price Trend */}
                  <section className='space-y-4 rounded-2xl border border-border/80 bg-card p-5 shadow-sm'>
                    <div className='flex flex-wrap items-center justify-between gap-2'>
                      <div className='flex flex-wrap items-center gap-2'>
                        <div>
                          <h3 className='text-base font-bold tracking-tight'>
                            历史销量与价格 / 销售额走势
                          </h3>
                          <p className='mt-1 text-xs leading-relaxed text-muted-foreground'>
                            按月核验长期销量、季节性峰谷与成交变化 · 截至 {detail.endMonth}
                          </p>
                        </div>
                        {(activeSubject?.product || detail.product).launchDate ? (
                          <span className='rounded-md border border-teal-600/20 bg-teal-500/10 px-2 py-0.5 text-[11px] font-medium text-teal-800 dark:border-teal-400/25 dark:bg-teal-400/15 dark:text-teal-300'>
                            上架日期：{(activeSubject?.product || detail.product).launchDate}
                            （上架前无数据属正常）
                          </span>
                        ) : null}
                      </div>
                      <div className='flex flex-wrap items-center gap-2'>
                        <ExtensionSlot
                          slot='research-product-monthly'
                          asin={(activeSubject?.product || detail.product).asin}
                          marketplace={marketplace}
                          researchId={detail.record.id}
                          label={
                            !activeSubject || activeSubject.isPrimary
                              ? '同步销量走势'
                              : '同步当前主体销量'
                          }
                          busy={
                            monthlySyncingKey ===
                            `product_monthly:${(activeSubject?.product || detail.product).asin}`
                          }
                          disabled={monthlySyncingKey !== ''}
                          onAction={() =>
                            void handleSyncSellerSpriteMonthly(
                              'product_monthly',
                              (activeSubject?.product || detail.product).asin
                            )
                          }
                        />
                        {subjectPool.length > 1 ? (
                          <ExtensionSlot
                            slot='research-product-monthly'
                            asin={detail.product.asin}
                            marketplace={marketplace}
                            researchId={detail.record.id}
                            label={`批量同步全部销量 (${subjectPool.length})`}
                            busy={false}
                            disabled={monthlySyncingKey !== ''}
                            onAction={() => openBatchFetch('monthly')}
                          />
                        ) : null}
                        <div className='inline-flex shrink-0 rounded-xl border border-border/60 bg-muted/60 p-1 text-xs'>
                          {([12, 24, 60] as const).map((r) => (
                            <button
                              key={r}
                              type='button'
                              aria-pressed={chartRange === r}
                              onClick={() => setChartRange(r)}
                              className={cn(
                                'min-h-8 rounded-lg px-3 py-1.5 transition-colors',
                                chartRange === r
                                  ? 'bg-card font-semibold text-foreground shadow-sm'
                                  : 'text-muted-foreground hover:text-foreground'
                              )}
                            >
                              近 {r} 个月
                            </button>
                          ))}
                        </div>
                      </div>
                    </div>

                    {countValidMonthlyPoints(activeSubject?.points || detail.points) === 0 ? (
                      <div className='rounded-lg border border-amber-500/35 bg-amber-500/10 px-3.5 py-2.5 text-xs text-amber-950 dark:text-amber-200'>
                        当前单子体{' '}
                        <span className='font-mono font-semibold'>
                          {activeSubject?.asin || detail.record.targetAsin}
                        </span>{' '}
                        暂无任何月度销量数据（可能尚未同步，或该子体在卖家精灵全无销量记录）。
                      </div>
                    ) : null}

                    <ResearchSalesComparisonChart
                      subjects={salesChartSubjects}
                      activeAsin={activeSubject?.asin || detail.record.targetAsin}
                      endMonth={detail.endMonth}
                      range={chartRange}
                      launchDate={(activeSubject?.product || detail.product).launchDate}
                      yoyBp={(activeSubject?.stats12m || detail.stats12m).yoyBp}
                      peakValleyRatioBp={
                        chartRange === 24
                          ? (activeSubject?.stats24m || detail.stats24m).peakValleyRatioBp
                          : (activeSubject?.stats12m || detail.stats12m).peakValleyRatioBp
                      }
                      onSelectSubject={handleSelectSubject}
                      switchingPrimaryAsin={switchingPrimaryAsin}
                      onSwitchPrimarySubject={
                        canWriteResearch ? handleRequestSwitchPrimarySubject : undefined
                      }
                    />
                  </section>
                </div>
              </div>

              {/* Tab 2: Keywords */}
              <div
                ref={(el) => {
                  panelRefs.current.keywords = el;
                }}
                role='tabpanel'
                aria-labelledby={`${tabBaseId}-tab-keywords`}
                hidden={hiddenAttr('keywords')}
              >
                {activeTab === 'keywords' ? (
                  <div className='space-y-5'>
                    {/* Section 3: Keywords (max 5) */}
                    <section className='space-y-4 rounded-2xl border border-border/80 bg-card p-5 shadow-sm'>
                      <div className='flex flex-wrap items-center justify-between gap-2'>
                        <div className='flex flex-wrap items-center gap-2'>
                          <h3 className='text-base font-bold tracking-tight'>
                            {subjectPool.length > 1
                              ? `核心关键词搜索趋势（全池 ${detail.keywords.length} 词 · 当前主体 ${activeSubjectKeywordIds.length} / ${MAX_RESEARCH_KEYWORDS}）`
                              : `核心关键词搜索趋势（${detail.keywords.length} / ${MAX_RESEARCH_KEYWORDS}）`}
                          </h3>
                          {detail.keywords.some((k) => k.points.length === 0) ? (
                            <div className='flex flex-wrap items-center gap-1.5'>
                              <span className='rounded bg-amber-500/15 px-2 py-0.5 text-[11px] font-medium text-amber-700 dark:text-amber-300'>
                                {detail.keywords.filter((k) => k.points.length === 0).length}{' '}
                                个关键词待导入月度数据
                              </span>
                              <ExtensionSlot
                                slot='research-keyword-monthly'
                                variant='link'
                                keyword={
                                  detail.keywords.find((k) => k.points.length === 0)?.keyword
                                    .text || detail.product.asin
                                }
                                marketplace={marketplace}
                                researchId={detail.record.id}
                                label={`一键补齐待同步词 (${detail.keywords.filter((k) => k.points.length === 0).length})`}
                                busy={monthlySyncingKey === 'keyword_monthly:__pending__'}
                                disabled={monthlySyncingKey !== ''}
                                onAction={() => void handleSyncPendingKeywords()}
                              />
                            </div>
                          ) : null}
                        </div>
                        <div className='flex items-center gap-1.5'>
                          <div className='relative w-64'>
                            <input
                              type='text'
                              aria-label='搜索或添加核心关键词'
                              value={kwQuery}
                              onChange={(e) => setKwQuery(e.target.value)}
                              onKeyDown={(e) => {
                                if (e.key === 'Enter' && kwQuery.trim()) {
                                  e.preventDefault();
                                  void handleAttachKeyword(undefined, kwQuery);
                                }
                              }}
                              onPaste={(e) => {
                                const pasted = e.clipboardData.getData('text');
                                if (/[\r\n,，;；]/.test(pasted)) {
                                  e.preventDefault();
                                  setKwBatchText(pasted);
                                  setKwBatchOpen(true);
                                }
                              }}
                              placeholder='输入关键词直接绑定，或直接粘贴多行...'
                              disabled={activeSubjectKeywordIds.length >= MAX_RESEARCH_KEYWORDS}
                              className='w-full rounded-md border bg-background px-2.5 py-1 text-xs'
                            />
                            {kwQuery.trim() && kwSearch.data ? (
                              <div className='absolute right-0 left-0 z-20 mt-1 max-h-52 overflow-y-auto rounded-md border bg-popover p-1 shadow-lg'>
                                {kwSearch.data.items.map((kw) => {
                                  const already = activeSubjectAllSet.has(kw.id);
                                  return (
                                    <button
                                      key={kw.id}
                                      type='button'
                                      disabled={already || mutations.attachKeyword.isPending}
                                      onClick={() => void handleAttachKeyword(kw.id)}
                                      className='flex w-full items-center justify-between rounded px-2 py-1.5 text-left text-xs hover:bg-muted disabled:opacity-50'
                                    >
                                      <span className='truncate font-medium'>{kw.text}</span>
                                      <span className='ml-2 shrink-0 text-[11px] text-muted-foreground'>
                                        {already
                                          ? '当前主体已绑定'
                                          : kw.latestSearchVolume
                                            ? `搜 ${formatInteger(kw.latestSearchVolume)}`
                                            : '待导入数据 · 绑定'}
                                      </span>
                                    </button>
                                  );
                                })}
                                {!kwSearch.data.items.some(
                                  (k) =>
                                    k.text.trim().toLowerCase() === kwQuery.trim().toLowerCase()
                                ) ? (
                                  <button
                                    type='button'
                                    disabled={mutations.attachKeyword.isPending}
                                    onClick={() => void handleAttachKeyword(undefined, kwQuery)}
                                    className='flex w-full items-center justify-between rounded px-2 py-1.5 text-left text-xs font-medium text-primary hover:bg-muted disabled:opacity-50'
                                  >
                                    <span className='truncate'>
                                      + 直接新建并绑定「{kwQuery.trim()}」
                                    </span>
                                    <span className='ml-2 shrink-0 text-[10px] text-muted-foreground'>
                                      稍后可补导入数据
                                    </span>
                                  </button>
                                ) : null}
                              </div>
                            ) : null}
                          </div>
                          <button
                            type='button'
                            disabled={
                              !kwQuery.trim() ||
                              activeSubjectKeywordIds.length >= MAX_RESEARCH_KEYWORDS ||
                              mutations.attachKeyword.isPending ||
                              kwBatchBusy
                            }
                            onClick={() => void handleAttachKeyword(undefined, kwQuery)}
                            className='rounded-md bg-primary px-2.5 py-1 text-xs font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50'
                          >
                            绑定
                          </button>
                          <ExtensionSlot
                            slot='research-keyword-monthly'
                            keyword={kwQuery.trim() || activeSubject?.asin || detail.product.asin}
                            marketplace={marketplace}
                            researchId={detail.record.id}
                            label={
                              kwQuery.trim()
                                ? '同步关键词趋势'
                                : subjectPool.length > 1
                                  ? `同步全池关键词 (${subjectPool.length})`
                                  : '同步关键词趋势'
                            }
                            busy={monthlySyncingKey.startsWith('keyword_monthly:')}
                            disabled={
                              monthlySyncingKey !== '' ||
                              (!kwQuery.trim() && subjectPool.length === 0)
                            }
                            onAction={() => {
                              if (kwQuery.trim()) {
                                void handleSyncSellerSpriteMonthly(
                                  'keyword_monthly',
                                  kwQuery.trim()
                                );
                              } else {
                                void handleSyncPoolKeywordMonthly();
                              }
                            }}
                          />
                          <button
                            type='button'
                            disabled={
                              activeSubjectKeywordIds.length >= MAX_RESEARCH_KEYWORDS || kwBatchBusy
                            }
                            onClick={() => setKwBatchOpen((v) => !v)}
                            className='rounded-md border px-2.5 py-1 text-xs font-medium hover:bg-muted disabled:opacity-50'
                          >
                            批量粘贴
                          </button>
                        </div>
                      </div>

                      {kwBatchOpen ? (
                        <div className='space-y-2 rounded-md border bg-muted/30 p-3'>
                          <div className='flex items-center justify-between text-xs'>
                            <span className='font-medium'>
                              批量绑定到 {activeSubject?.asin || detail.product.asin}
                              （每行一个或逗号分隔，还可绑定{' '}
                              {Math.max(
                                0,
                                MAX_RESEARCH_KEYWORDS - activeSubjectKeywordIds.length
                              )}{' '}
                              个）
                            </span>
                            <button
                              type='button'
                              onClick={() => setKwBatchOpen(false)}
                              className='text-muted-foreground hover:text-foreground'
                            >
                              收起
                            </button>
                          </div>
                          <textarea
                            rows={5}
                            aria-label='批量添加核心关键词'
                            value={kwBatchText}
                            onChange={(e) => setKwBatchText(e.target.value)}
                            placeholder={
                              '每行粘贴一个关键词，例如：\npaper towels\nmicrofiber towel\nmicrofiber cleaning cloth\nkitchen towels\ndish towels'
                            }
                            className='w-full rounded-md border bg-background p-2 font-mono text-xs'
                          />
                          <div className='flex justify-end gap-2'>
                            <button
                              type='button'
                              disabled={kwBatchBusy}
                              onClick={() => {
                                setKwBatchText('');
                                setKwBatchOpen(false);
                              }}
                              className='rounded-md border px-2.5 py-1 text-xs hover:bg-muted'
                            >
                              取消
                            </button>
                            <button
                              type='button'
                              disabled={!kwBatchText.trim() || kwBatchBusy}
                              onClick={() => void handleBatchAttachKeywords(kwBatchText)}
                              className='inline-flex items-center gap-1 rounded-md bg-primary px-3 py-1 text-xs font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50'
                            >
                              {kwBatchBusy ? (
                                <Icons.spinner className='size-3 animate-spin' />
                              ) : null}
                              一键批量绑定
                            </button>
                          </div>
                        </div>
                      ) : null}

                      <KeywordTrendChart
                        keywords={detail.keywords}
                        endMonth={detail.endMonth}
                        months={chartRange}
                        busy={false}
                        visibleKeywordIds={effectiveVisibleKeywordIds}
                        highlightedKeywordIds={activeSubjectHighlightSet}
                        activeSubjectAsin={activeSubject?.asin}
                        hasPoolSubjects={subjectPool.length > 1}
                        onShowOnlySubject={handleShowOnlySubjectKeywords}
                        onShowAllKeywords={handleShowAllPoolKeywords}
                        onToggleVisible={(id, next) => handleToggleKeywordVisible(id, next)}
                      />

                      {detail.keywords.length > 0 ? (
                        <div
                          tabIndex={0}
                          role='region'
                          aria-labelledby={`${tabBaseId}-keywords-table-caption`}
                          className='overflow-x-auto rounded-xl border focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary'
                        >
                          <table className='w-full min-w-[700px] text-left text-xs'>
                            <caption id={`${tabBaseId}-keywords-table-caption`} className='sr-only'>
                              核心关键词搜索量与曲线管理
                            </caption>
                            <thead className='border-b bg-muted/40 text-[11px] text-muted-foreground'>
                              <tr>
                                {[
                                  '词序',
                                  '核心关键词',
                                  '最新月搜索量',
                                  '近12月均搜',
                                  '本品流量占比',
                                  '曲线与排序'
                                ].map((title) => (
                                  <th key={title} scope='col' className='px-3 py-2.5 font-medium'>
                                    {title}
                                  </th>
                                ))}
                              </tr>
                            </thead>
                            <tbody className='divide-y'>
                              {detail.keywords.map((link, idx) => {
                                const isVisible = effectiveVisibleKeywordIds.has(link.keyword.id);
                                const isHighlighted = activeSubjectHighlightSet.has(
                                  link.keyword.id
                                );
                                const belongsToActiveSubject = activeSubjectAllSet.has(
                                  link.keyword.id
                                );
                                const isPrimarySubject = !activeSubject || activeSubject.isPrimary;
                                const primaryIds = subjectKeywordMap.get(detail.product.asin) || [];
                                const primaryIdx = primaryIds.indexOf(link.keyword.id);
                                const sourceAsins = link.sourceAsins || [];
                                const recent = link.points.filter(
                                  (p) =>
                                    p.month <= detail.endMonth &&
                                    buildMonthSlots(detail.endMonth, 12).includes(p.month) &&
                                    p.searchVolume !== undefined
                                );
                                const average = recent.length
                                  ? Math.round(
                                      recent.reduce((sum, p) => sum + Number(p.searchVolume), 0) /
                                        recent.length
                                    )
                                  : undefined;
                                return (
                                  <tr
                                    key={link.keyword.id}
                                    className={cn(
                                      'hover:bg-muted/25',
                                      isHighlighted && 'bg-primary/[0.04] dark:bg-primary/[0.08]',
                                      !isVisible && !isHighlighted && 'text-muted-foreground'
                                    )}
                                  >
                                    <td className='px-3 py-3 font-mono text-muted-foreground'>
                                      #{idx + 1}
                                    </td>
                                    <th scope='row' className='px-3 py-3 font-medium'>
                                      <div className='flex flex-wrap items-center gap-1.5'>
                                        <span className='inline-flex items-center gap-2'>
                                          <span
                                            className='size-2.5 shrink-0 rounded-full'
                                            style={{
                                              backgroundColor:
                                                KEYWORD_COLORS[idx % KEYWORD_COLORS.length]
                                            }}
                                          />
                                          {link.keyword.text}
                                        </span>
                                        {isHighlighted && subjectPool.length > 1 ? (
                                          <span className='inline-flex items-center rounded bg-primary/15 px-1.5 py-0.5 text-[10px] font-semibold text-primary'>
                                            当前主体
                                          </span>
                                        ) : null}
                                      </div>
                                      <div className='mt-1 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[10px] font-normal text-muted-foreground'>
                                        <span>
                                          {link.points.length
                                            ? '已有 ' + link.points.length + ' 个月数据'
                                            : '待导入月度数据'}
                                        </span>
                                        {subjectPool.length > 1 && sourceAsins.length > 0 ? (
                                          <span>
                                            ·{' '}
                                            {sourceAsins.length > 1
                                              ? `${sourceAsins.length} 款主体共用`
                                              : `归属 ${sourceAsins[0]}`}
                                          </span>
                                        ) : null}
                                      </div>
                                    </th>
                                    <td className='px-3 py-3 tabular-nums'>
                                      <div className='font-semibold'>
                                        {formatInteger(link.keyword.latestSearchVolume)}
                                      </div>
                                      <div className='mt-1 text-[10px] text-muted-foreground'>
                                        {link.keyword.latestMonth || '暂无月份'}
                                      </div>
                                    </td>
                                    <td className='px-3 py-3 tabular-nums'>
                                      {formatInteger(average)}
                                      <div className='mt-1 text-[10px] text-muted-foreground'>
                                        {recent.length}/12 有效月
                                      </div>
                                    </td>
                                    <td className='px-3 py-3 tabular-nums'>
                                      {formatBpPercent(link.trafficShareBp)}
                                    </td>
                                    <td className='px-3 py-3'>
                                      <div className='flex items-center gap-1.5'>
                                        <ExtensionSlot
                                          slot='research-keyword-monthly'
                                          variant='link'
                                          keyword={link.keyword.text}
                                          marketplace={marketplace}
                                          researchId={detail.record.id}
                                          busy={
                                            monthlySyncingKey ===
                                            `keyword_monthly:${link.keyword.text}`
                                          }
                                          disabled={monthlySyncingKey !== ''}
                                          onAction={() =>
                                            void handleSyncSellerSpriteMonthly(
                                              'keyword_monthly',
                                              link.keyword.text
                                            )
                                          }
                                        />
                                        <button
                                          type='button'
                                          aria-pressed={isVisible}
                                          aria-label={`${isVisible ? '隐藏' : '显示'}关键词 ${link.keyword.text} 曲线`}
                                          onClick={() =>
                                            handleToggleKeywordVisible(link.keyword.id, !isVisible)
                                          }
                                          className='min-h-7 rounded-md border px-2 text-[11px] hover:bg-muted disabled:opacity-40'
                                        >
                                          {isVisible ? '已显示' : '已隐藏'}
                                        </button>
                                        {isPrimarySubject && primaryIdx >= 0 ? (
                                          <>
                                            <button
                                              type='button'
                                              aria-label={'上移关键词 ' + link.keyword.text}
                                              disabled={
                                                primaryIdx === 0 ||
                                                mutations.reorderKeywords.isPending
                                              }
                                              onClick={() => void handleMoveKeyword(idx, -1)}
                                              className='min-h-7 min-w-7 rounded-md border hover:bg-muted disabled:opacity-40'
                                            >
                                              ↑
                                            </button>
                                            <button
                                              type='button'
                                              aria-label={'下移关键词 ' + link.keyword.text}
                                              disabled={
                                                primaryIdx === primaryIds.length - 1 ||
                                                mutations.reorderKeywords.isPending
                                              }
                                              onClick={() => void handleMoveKeyword(idx, 1)}
                                              className='min-h-7 min-w-7 rounded-md border hover:bg-muted disabled:opacity-40'
                                            >
                                              ↓
                                            </button>
                                          </>
                                        ) : null}
                                        {belongsToActiveSubject ? (
                                          <button
                                            type='button'
                                            aria-label={`从当前主体移除关键词 ${link.keyword.text}`}
                                            disabled={mutations.removeKeyword.isPending}
                                            onClick={() =>
                                              void handleRemoveKeyword(link.keyword.id)
                                            }
                                            className='min-h-7 rounded-md px-2 text-[11px] text-destructive hover:bg-destructive/10 disabled:opacity-40'
                                          >
                                            移除
                                          </button>
                                        ) : null}
                                      </div>
                                    </td>
                                  </tr>
                                );
                              })}
                            </tbody>
                          </table>
                        </div>
                      ) : null}
                    </section>
                  </div>
                ) : null}
              </div>

              {/* Tab 3: Competitors */}
              <div
                ref={(el) => {
                  panelRefs.current.competitors = el;
                }}
                role='tabpanel'
                aria-labelledby={`${tabBaseId}-tab-competitors`}
                hidden={hiddenAttr('competitors')}
              >
                {activeTab === 'competitors' ? (
                  <div className='space-y-4'>
                    {/* Sub-view switcher + New Entry filters */}
                    <div className='flex flex-wrap items-center justify-between gap-3'>
                      <div
                        role='tablist'
                        tabIndex={-1}
                        aria-label='竞品分析视图切换'
                        onKeyDown={(e) => {
                          if (
                            e.key !== 'ArrowLeft' &&
                            e.key !== 'ArrowRight' &&
                            e.key !== 'Home' &&
                            e.key !== 'End'
                          ) {
                            return;
                          }
                          e.preventDefault();
                          const next: 'table' | 'new_entry' =
                            e.key === 'Home'
                              ? 'table'
                              : e.key === 'End'
                                ? 'new_entry'
                                : competitorSubView === 'table'
                                  ? 'new_entry'
                                  : 'table';
                          setCompetitorSubView(next);
                          compSubTabRefs.current[next]?.focus();
                        }}
                        className='inline-flex items-center rounded-lg border bg-muted/60 p-0.5'
                      >
                        <button
                          ref={(el) => {
                            compSubTabRefs.current.table = el;
                          }}
                          id={`${tabBaseId}-comp-subtab-table`}
                          type='button'
                          role='tab'
                          aria-selected={competitorSubView === 'table'}
                          tabIndex={competitorSubView === 'table' ? 0 : -1}
                          onClick={() => setCompetitorSubView('table')}
                          className={cn(
                            'inline-flex items-center gap-1 rounded-md border px-3 py-1.5 text-xs font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/50',
                            competitorSubView === 'table'
                              ? 'border-border/80 bg-background text-primary shadow-xs'
                              : 'border-transparent text-muted-foreground hover:text-foreground'
                          )}
                        >
                          <span>竞品对比</span>
                          <span className='tabular-nums'>· {detail.competitors.length}</span>
                        </button>
                        <button
                          ref={(el) => {
                            compSubTabRefs.current.new_entry = el;
                          }}
                          id={`${tabBaseId}-comp-subtab-new-entry`}
                          type='button'
                          role='tab'
                          aria-selected={competitorSubView === 'new_entry'}
                          tabIndex={competitorSubView === 'new_entry' ? 0 : -1}
                          onClick={() => setCompetitorSubView('new_entry')}
                          className={cn(
                            'inline-flex items-center rounded-md border px-3 py-1.5 text-xs font-medium transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/50',
                            competitorSubView === 'new_entry'
                              ? 'border-border/80 bg-background text-primary shadow-xs'
                              : 'border-transparent text-muted-foreground hover:text-foreground'
                          )}
                        >
                          新品进入机会
                        </button>
                      </div>

                      {competitorSubView === 'new_entry' ? (
                        <NewEntryFilterControls
                          maxAgeMonths={newEntryMaxAgeMonths}
                          salesTargetInput={newEntrySalesTargetInput}
                          onChangeMaxAgeMonths={(m) => setNewEntryMaxAgeMonths(m)}
                          onChangeSalesTargetInput={(raw) => {
                            setNewEntrySalesTargetInput(raw);
                            const parsed = Number(raw);
                            if (Number.isFinite(parsed) && parsed >= 1) {
                              setNewEntrySalesTarget(Math.round(parsed));
                            }
                          }}
                          onBlurSalesTargetInput={() => {
                            const parsed = Number(newEntrySalesTargetInput);
                            const safe =
                              Number.isFinite(parsed) && parsed >= 1
                                ? Math.round(parsed)
                                : DEFAULT_SALES_TARGET;
                            setNewEntrySalesTarget(safe);
                            setNewEntrySalesTargetInput(String(safe));
                          }}
                          onReset={() => {
                            setNewEntryMaxAgeMonths(DEFAULT_MAX_AGE_MONTHS);
                            setNewEntrySalesTarget(DEFAULT_SALES_TARGET);
                            setNewEntrySalesTargetInput(String(DEFAULT_SALES_TARGET));
                          }}
                          isDefault={
                            newEntryMaxAgeMonths === DEFAULT_MAX_AGE_MONTHS &&
                            newEntrySalesTarget === DEFAULT_SALES_TARGET
                          }
                        />
                      ) : null}
                    </div>

                    {competitorSubView === 'new_entry' ? (
                      <div role='tabpanel' aria-labelledby={`${tabBaseId}-comp-subtab-new-entry`}>
                        <ResearchNewEntryOpportunityPanel
                          competitors={detail.competitors}
                          endMonth={detail.endMonth}
                          maxAgeMonths={newEntryMaxAgeMonths}
                          salesTarget={newEntrySalesTarget}
                          onExpandMaxAgeMonths={(next) => setNewEntryMaxAgeMonths(next)}
                          onSwitchToCompetitorTable={() => setCompetitorSubView('table')}
                          onViewTrend={(asin) => {
                            setActiveAsin(asin);
                            selectTab('overview');
                          }}
                        />
                      </div>
                    ) : (
                      <div
                        role='tabpanel'
                        aria-labelledby={`${tabBaseId}-comp-subtab-table`}
                        className='space-y-5'
                      >
                        {/* Section 4: Competitors (max 50) */}
                        <section className='space-y-3 rounded-lg border p-4'>
                          <div className='flex flex-wrap items-center justify-between gap-2'>
                            <div>
                              <h3 className='text-sm font-semibold'>
                                竞品对比（{detail.competitors.length} / 50
                                {competitorGroups.length < detail.competitors.length
                                  ? ` · 同父体折叠后 ${competitorGroups.length} 组`
                                  : ''}
                                ）
                              </h3>
                              <div className='mt-0.5 text-xs text-muted-foreground'>
                                选中竞品均价：
                                {formatMinorUSD(detail.comparison.competitorAvgPriceMinor)}
                                （有效价格样本 {detail.comparison.effectivePriceCount}） · 价格差：
                                {formatBpPercent(detail.comparison.priceGapBp, true)}
                              </div>
                            </div>
                            <div className='flex flex-wrap items-center gap-1.5'>
                              <button
                                type='button'
                                disabled={
                                  mutations.batchSetCompetitors.isPending ||
                                  detail.competitors.length >= 50
                                }
                                onClick={() => setCompPickerOpen(true)}
                                className='inline-flex items-center gap-1 rounded-md border border-primary/40 bg-primary/10 px-2.5 py-1 text-xs font-medium text-primary hover:bg-primary/15 disabled:opacity-50'
                              >
                                <Icons.search className='size-3.5' />
                                从商品库挑选
                              </button>
                              <input
                                type='text'
                                aria-label='竞品 ASIN（支持回车添加或粘贴多个 ASIN）'
                                autoCorrect='off'
                                autoCapitalize='none'
                                spellCheck={false}
                                enterKeyHint='done'
                                value={compAsin}
                                onChange={(e) => setCompAsin(e.target.value)}
                                onKeyDown={(e) => {
                                  if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                                    e.preventDefault();
                                    void handleAddCompetitor();
                                  }
                                }}
                                onPaste={(e) => {
                                  const pasted = e.clipboardData.getData('text');
                                  if (
                                    /[\r\n,，;；\s]/.test(pasted.trim()) &&
                                    tryStageBatchCompetitorAsins(pasted)
                                  ) {
                                    e.preventDefault();
                                  }
                                }}
                                placeholder='输入 ASIN 回车，或粘贴多个…'
                                className='w-48 rounded-md border bg-background px-2 py-1 font-mono text-xs'
                              />
                              <select
                                aria-label='竞品角色'
                                value={compRole}
                                onChange={(e) => {
                                  const nextRole = e.target.value as CompetitorRole;
                                  setCompRole(nextRole);
                                  if (nextRole === 'ROLE_SIBLING') {
                                    setCompBatchIncludeAvg(false);
                                  }
                                }}
                                className='rounded-md border bg-background px-2 py-1 text-xs'
                              >
                                {ROLE_ORDER.map((r) => (
                                  <option key={r} value={r}>
                                    {ROLE_LABELS[r]}
                                  </option>
                                ))}
                              </select>
                              <button
                                type='button'
                                disabled={
                                  mutations.setCompetitor.isPending ||
                                  mutations.batchSetCompetitors.isPending ||
                                  detail.competitors.length >= MAX_COMPETITORS
                                }
                                onClick={() => void handleAddCompetitor()}
                                className='rounded-md bg-primary px-2.5 py-1 text-xs font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50'
                              >
                                添加
                              </button>
                            </div>
                          </div>

                          {/* 批量粘贴多 ASIN 预览确认条 */}
                          {compBatchDraft.length > 0 ? (
                            <div
                              role='region'
                              aria-label='批量粘贴竞品预览'
                              className='space-y-2.5 rounded-lg border border-primary/35 bg-primary/[0.04] p-3 text-xs'
                            >
                              <div className='flex flex-wrap items-center justify-between gap-2'>
                                <div className='flex flex-wrap items-center gap-2'>
                                  <span className='font-semibold text-foreground'>
                                    已识别 {compBatchDraft.length} 个新竞品 ASIN
                                  </span>
                                  {(() => {
                                    const remaining = Math.max(
                                      0,
                                      MAX_COMPETITORS - detail.competitors.length
                                    );
                                    if (compBatchDraft.length > remaining) {
                                      return (
                                        <span className='rounded bg-amber-500/15 px-1.5 py-0.5 text-[11px] font-medium text-amber-700 dark:text-amber-300'>
                                          剩余容量 {remaining} 个，确认后仅添加前 {remaining} 个
                                        </span>
                                      );
                                    }
                                    return null;
                                  })()}
                                  {compBatchMeta &&
                                  (compBatchMeta.skippedExisting > 0 ||
                                    compBatchMeta.skippedTarget ||
                                    compBatchMeta.invalidTokens.length > 0) ? (
                                    <span className='text-[11px] text-muted-foreground'>
                                      {[
                                        compBatchMeta.skippedExisting > 0
                                          ? `已跳过 ${compBatchMeta.skippedExisting} 个已存在`
                                          : '',
                                        compBatchMeta.skippedTarget ? '已跳过主体' : '',
                                        compBatchMeta.invalidTokens.length > 0
                                          ? `忽略 ${compBatchMeta.invalidTokens.length} 个无效格式`
                                          : ''
                                      ]
                                        .filter(Boolean)
                                        .join(' · ')}
                                    </span>
                                  ) : null}
                                </div>
                                <div className='flex flex-wrap items-center gap-2'>
                                  <label className='inline-flex cursor-pointer items-center gap-1.5 text-[11px] text-muted-foreground'>
                                    <input
                                      type='checkbox'
                                      aria-label='批量粘贴竞品默认纳入均价'
                                      className='size-3.5 accent-primary'
                                      checked={compRole !== 'ROLE_SIBLING' && compBatchIncludeAvg}
                                      disabled={compRole === 'ROLE_SIBLING'}
                                      onChange={(e) => setCompBatchIncludeAvg(e.target.checked)}
                                    />
                                    <span>纳入均价</span>
                                  </label>
                                  <button
                                    type='button'
                                    disabled={mutations.batchSetCompetitors.isPending}
                                    onClick={() => {
                                      setCompBatchDraft([]);
                                      setCompBatchMeta(null);
                                    }}
                                    className='rounded-md border bg-background px-2.5 py-1 text-xs text-muted-foreground hover:bg-muted hover:text-foreground disabled:opacity-50'
                                  >
                                    取消
                                  </button>
                                  <button
                                    type='button'
                                    disabled={
                                      mutations.batchSetCompetitors.isPending ||
                                      detail.competitors.length >= MAX_COMPETITORS
                                    }
                                    onClick={() => void handleConfirmBatchPasteCompetitors()}
                                    className='rounded-md bg-primary px-3 py-1 text-xs font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50'
                                  >
                                    {mutations.batchSetCompetitors.isPending
                                      ? '正在导入…'
                                      : `确认批量添加 (${Math.min(compBatchDraft.length, Math.max(0, MAX_COMPETITORS - detail.competitors.length))})`}
                                  </button>
                                </div>
                              </div>
                              <div className='flex flex-wrap gap-1.5'>
                                {compBatchDraft.map((asin) => (
                                  <span
                                    key={asin}
                                    className='inline-flex items-center gap-1 rounded border bg-background px-2 py-0.5 font-mono text-[11px]'
                                  >
                                    <span>{asin}</span>
                                    <button
                                      type='button'
                                      aria-label={`移除待导入竞品 ${asin}`}
                                      disabled={mutations.batchSetCompetitors.isPending}
                                      onClick={() =>
                                        setCompBatchDraft((prev) =>
                                          prev.filter((item) => item !== asin)
                                        )
                                      }
                                      className='text-muted-foreground hover:text-destructive'
                                    >
                                      ×
                                    </button>
                                  </span>
                                ))}
                              </div>
                            </div>
                          ) : null}

                          {/* 缺失数据就地补齐引导条 */}
                          {missingCompetitorSummary.asins.length > 0 ? (
                            <div
                              role='status'
                              className='flex flex-wrap items-center justify-between gap-2 rounded-lg border border-amber-500/35 bg-amber-500/10 px-3 py-2 text-xs text-amber-950 dark:text-amber-200'
                            >
                              <div className='flex items-start gap-2'>
                                <Icons.warning className='mt-0.5 size-3.5 shrink-0' />
                                <span>
                                  当前有{' '}
                                  <strong className='font-semibold'>
                                    {missingCompetitorSummary.asins.length}
                                  </strong>{' '}
                                  款竞品数据不完整（
                                  {[
                                    missingCompetitorSummary.missingProfileCount > 0
                                      ? `${missingCompetitorSummary.missingProfileCount} 款缺售价/基础资料`
                                      : '',
                                    missingCompetitorSummary.missingMonthlyCount > 0
                                      ? `${missingCompetitorSummary.missingMonthlyCount} 款月度销量不足 6 期`
                                      : ''
                                  ]
                                    .filter(Boolean)
                                    .join(' · ')}
                                  ），补齐后将自动重算均价与价格差。
                                </span>
                              </div>
                              <button
                                type='button'
                                onClick={() =>
                                  openBatchFetch('missing', {
                                    targetAsins: missingCompetitorSummary.asins,
                                    scopeLabel: '缺失数据竞品'
                                  })
                                }
                                className='shrink-0 rounded-md bg-primary px-2.5 py-1 text-xs font-medium text-primary-foreground hover:bg-primary/90'
                              >
                                一键补齐缺失竞品 ({missingCompetitorSummary.asins.length})
                              </button>
                            </div>
                          ) : null}

                          <div
                            tabIndex={0}
                            role='region'
                            aria-label='竞品对比表'
                            className='overflow-x-auto rounded-md border'
                          >
                            <table className='w-full min-w-[780px] border-collapse text-left text-xs'>
                              <thead className='bg-muted text-muted-foreground'>
                                <tr>
                                  <th scope='col' className='px-2.5 py-2 font-medium'>
                                    纳入均价
                                  </th>
                                  <th scope='col' className='px-2.5 py-2 font-medium'>
                                    商品 / ASIN
                                  </th>
                                  <th scope='col' className='px-2.5 py-2 font-medium'>
                                    角色
                                  </th>
                                  <th scope='col' className='px-2.5 py-2 font-medium'>
                                    售价
                                  </th>
                                  <th scope='col' className='px-2.5 py-2 font-medium'>
                                    评分/评论
                                  </th>
                                  <th scope='col' className='px-2.5 py-2 font-medium'>
                                    月均销量
                                  </th>
                                  <th scope='col' className='px-2.5 py-2 font-medium'>
                                    趋势
                                  </th>
                                  <th scope='col' className='px-2.5 py-2 font-medium'>
                                    操作
                                  </th>
                                </tr>
                              </thead>
                              <tbody className='divide-y'>
                                {competitorGroups.length === 0 ? (
                                  <tr>
                                    <td
                                      colSpan={8}
                                      className='px-3 py-6 text-center text-muted-foreground'
                                    >
                                      暂无竞品，请输入竞品 ASIN 添加。
                                    </td>
                                  </tr>
                                ) : (
                                  competitorGroups.map((group) => {
                                    const parentKey = group.parentAsin;
                                    const isExpanded = Boolean(
                                      group.isFoldable &&
                                      parentKey &&
                                      expandedCompParents[parentKey]
                                    );

                                    const renderCompetitorRow = (
                                      comp: CompetitorItem,
                                      opts: {
                                        isGroupRepresentative: boolean;
                                        isExpandedSibling: boolean;
                                      }
                                    ) => {
                                      const sameParent =
                                        Boolean(detail.product.parentAsin) &&
                                        detail.product.parentAsin === comp.product.parentAsin;
                                      const isCurrentSubject =
                                        activeSubject?.asin === comp.product.asin;
                                      const primaryTitle =
                                        comp.product.titleZh ||
                                        comp.product.title ||
                                        comp.product.titleEn ||
                                        '暂无标题';
                                      const secondaryEn =
                                        comp.product.titleEn &&
                                        comp.product.titleEn.trim() !== primaryTitle.trim()
                                          ? comp.product.titleEn
                                          : '';

                                      return (
                                        <tr
                                          key={comp.product.asin}
                                          className={cn(
                                            'hover:bg-muted/30',
                                            opts.isExpandedSibling && 'bg-muted/20',
                                            isCurrentSubject && 'bg-primary/[0.04]'
                                          )}
                                        >
                                          <td
                                            className={cn(
                                              'px-2.5 py-2 align-middle',
                                              opts.isExpandedSibling &&
                                                'border-l-2 border-l-primary/45 pl-4'
                                            )}
                                          >
                                            <input
                                              type='checkbox'
                                              aria-label={'选择竞品 ' + comp.product.asin}
                                              checked={comp.selected}
                                              disabled={mutations.setCompetitor.isPending}
                                              onChange={(e) =>
                                                void handleToggleCompetitorSelected(
                                                  comp.product.asin,
                                                  comp.role,
                                                  e.target.checked
                                                )
                                              }
                                            />
                                          </td>
                                          <td className='px-2.5 py-2'>
                                            <div
                                              className={cn(
                                                'flex items-start gap-2.5',
                                                opts.isExpandedSibling && 'pl-2'
                                              )}
                                            >
                                              <ProductImagePreview
                                                asin={comp.product.asin}
                                                imageUrl={comp.product.imageUrl}
                                                title={primaryTitle}
                                                size={44}
                                                className='size-11 rounded-md p-0.5'
                                                triggerClassName='rounded-md'
                                                placeholderClassName='size-11 rounded-md'
                                                fallbackIconClassName='size-4'
                                              />
                                              <div className='min-w-0 flex-1'>
                                                <div className='flex flex-wrap items-center gap-1.5 font-mono font-medium'>
                                                  <span>{comp.product.asin}</span>
                                                  {sameParent ? (
                                                    <span className='rounded bg-amber-500/15 px-1 py-0.5 font-sans text-[10px] text-amber-700 dark:text-amber-300'>
                                                      同父ASIN
                                                    </span>
                                                  ) : null}
                                                  {opts.isGroupRepresentative && isExpanded ? (
                                                    <span className='rounded bg-emerald-500/15 px-1 py-0.5 font-sans text-[10px] text-emerald-700 dark:text-emerald-300'>
                                                      当前展示
                                                    </span>
                                                  ) : null}
                                                  {missingCompetitorSummary.missingSet.has(
                                                    comp.product.asin
                                                  ) ? (
                                                    <span className='rounded bg-amber-500/15 px-1 py-0.5 font-sans text-[10px] text-amber-700 dark:text-amber-300'>
                                                      待补齐
                                                    </span>
                                                  ) : null}
                                                </div>
                                                <div
                                                  className='max-w-[210px] truncate text-[11px] text-muted-foreground'
                                                  title={primaryTitle}
                                                >
                                                  {primaryTitle}
                                                </div>
                                                {secondaryEn ? (
                                                  <div
                                                    className='max-w-[210px] truncate text-[10px] text-muted-foreground/80'
                                                    title={secondaryEn}
                                                  >
                                                    {secondaryEn}
                                                  </div>
                                                ) : null}
                                                {opts.isGroupRepresentative &&
                                                group.isFoldable &&
                                                parentKey ? (
                                                  <div className='mt-1 flex flex-wrap items-center gap-1.5'>
                                                    <button
                                                      type='button'
                                                      aria-expanded={isExpanded}
                                                      onClick={() =>
                                                        handleToggleExpandParent(parentKey)
                                                      }
                                                      className='inline-flex items-center gap-1 rounded border border-border/80 bg-muted/50 px-1.5 py-0.5 text-[11px] font-medium text-foreground/85 hover:bg-muted'
                                                    >
                                                      {isExpanded ? (
                                                        <Icons.chevronDown
                                                          className='size-3 shrink-0'
                                                          aria-hidden='true'
                                                        />
                                                      ) : (
                                                        <Icons.chevronRight
                                                          className='size-3 shrink-0'
                                                          aria-hidden='true'
                                                        />
                                                      )}
                                                      <span>
                                                        {isExpanded
                                                          ? `收起同父体（共 ${group.members.length} 款）`
                                                          : `同父体 ${group.members.length} 款 · 展开选子体`}
                                                      </span>
                                                    </button>
                                                    {!isExpanded &&
                                                    group.hiddenSelectedCount > 0 ? (
                                                      <span className='rounded bg-primary/10 px-1.5 py-0.5 text-[10px] font-medium text-primary'>
                                                        折叠中另有 {group.hiddenSelectedCount}{' '}
                                                        款已纳入均价
                                                      </span>
                                                    ) : null}
                                                  </div>
                                                ) : null}
                                              </div>
                                            </div>
                                          </td>
                                          <td className='px-2.5 py-2'>
                                            <select
                                              aria-label={`${comp.product.asin} 竞品角色`}
                                              value={comp.role}
                                              disabled={mutations.setCompetitor.isPending}
                                              onChange={(e) =>
                                                void handleChangeCompetitorRole(
                                                  comp.product.asin,
                                                  e.target.value as CompetitorRole,
                                                  comp.selected
                                                )
                                              }
                                              className='rounded border bg-background px-1.5 py-0.5 text-[11px]'
                                            >
                                              {ROLE_ORDER.map((r) => (
                                                <option key={r} value={r}>
                                                  {ROLE_LABELS[r]}
                                                </option>
                                              ))}
                                            </select>
                                          </td>
                                          <td className='px-2.5 py-2'>
                                            <div>{formatMinorUSD(comp.product.priceMinor)}</div>
                                            <div className='text-[10px] text-muted-foreground'>
                                              {formatDateTimeShort(comp.product.priceAsOf)}
                                            </div>
                                          </td>
                                          <td className='px-2.5 py-2'>
                                            {formatRating(comp.product.ratingHundredths)} /{' '}
                                            {formatInteger(comp.product.reviewCount)}
                                          </td>
                                          <td className='px-2.5 py-2'>
                                            {comp.stats.avgMonthlySalesLowerBound ? '≥ ' : ''}
                                            {formatInteger(comp.stats.avgMonthlySales)}
                                          </td>
                                          <td className='px-2.5 py-2'>
                                            {TREND_LABELS[comp.stats.trend]}
                                          </td>
                                          <td className='px-2.5 py-2'>
                                            <div className='flex flex-wrap items-center gap-2'>
                                              {opts.isExpandedSibling && parentKey ? (
                                                <button
                                                  type='button'
                                                  onClick={() =>
                                                    handleSelectDisplayChild(
                                                      parentKey,
                                                      comp.product.asin
                                                    )
                                                  }
                                                  className='rounded border border-primary/35 bg-primary/10 px-1.5 py-0.5 text-[11px] font-medium text-primary hover:bg-primary/15'
                                                >
                                                  设为展示
                                                </button>
                                              ) : null}
                                              {isCurrentSubject ? (
                                                <span className='rounded bg-primary/10 px-1.5 py-0.5 text-[10px] font-medium text-primary'>
                                                  当前主体
                                                </span>
                                              ) : (
                                                <button
                                                  type='button'
                                                  onClick={() => {
                                                    setActiveAsin(comp.product.asin);
                                                    selectTab('overview');
                                                  }}
                                                  className='text-primary hover:underline'
                                                >
                                                  切为主体
                                                </button>
                                              )}
                                              <ExtensionSlot
                                                slot='research-product-profile'
                                                variant='link'
                                                asin={comp.product.asin}
                                                marketplace={marketplace}
                                                researchId={detail.record.id}
                                                busy={amazonFetchingAsin === comp.product.asin}
                                                disabled={amazonFetchingAsin !== ''}
                                                onAction={() =>
                                                  void handleFetchAmazonProduct(comp.product.asin)
                                                }
                                              />
                                              <button
                                                type='button'
                                                disabled={mutations.removeCompetitor.isPending}
                                                onClick={() =>
                                                  void handleRemoveCompetitor(comp.product.asin)
                                                }
                                                className='text-destructive hover:underline'
                                              >
                                                移除
                                              </button>
                                            </div>
                                          </td>
                                        </tr>
                                      );
                                    };

                                    return (
                                      <Fragment key={group.groupKey}>
                                        {renderCompetitorRow(group.representative, {
                                          isGroupRepresentative: group.isFoldable,
                                          isExpandedSibling: false
                                        })}
                                        {isExpanded
                                          ? group.others.map((sibling) =>
                                              renderCompetitorRow(sibling, {
                                                isGroupRepresentative: false,
                                                isExpandedSibling: true
                                              })
                                            )
                                          : null}
                                      </Fragment>
                                    );
                                  })
                                )}
                              </tbody>
                            </table>
                          </div>
                        </section>
                      </div>
                    )}
                  </div>
                ) : null}
              </div>

              {/* Tab 4: Reviews */}
              <div
                ref={(el) => {
                  panelRefs.current.reviews = el;
                }}
                role='tabpanel'
                aria-labelledby={`${tabBaseId}-tab-reviews`}
                hidden={hiddenAttr('reviews')}
              >
                {activeTab === 'reviews' ? (
                  <div className='space-y-5'>
                    {/* Section 4.2: Competitor Review Analysis (Pain Points & Delight Points) */}
                    <ResearchReviewSection
                      marketplace={marketplace}
                      researchId={detail.record.id}
                      recordVersion={detail.record.version}
                      insights={detail.reviewInsights || []}
                      activeAsin={activeSubject?.asin}
                      competitorOptions={reviewCompetitorOptions}
                      onSaveInsight={(params) => mutations.saveReviewInsight.mutateAsync(params)}
                      onDeleteInsight={(params) =>
                        mutations.deleteReviewInsight.mutateAsync(params)
                      }
                      onFetchReviews={(params) => handleFetchReviews(params)}
                      onConfirmReviewDiffs={(params) =>
                        mutations.confirmAmazonReviewDiffs.mutateAsync(params)
                      }
                      onTranslateContent={(params) =>
                        mutations.translateContent.mutateAsync(params)
                      }
                      onAnalyzeReviews={(params) => mutations.analyzeReviews.mutateAsync(params)}
                      onApplyReviewAnalysisInsights={(params) =>
                        mutations.applyReviewAnalysisInsights.mutateAsync(params)
                      }
                      isSaving={mutations.saveReviewInsight.isPending}
                      isDeleting={mutations.deleteReviewInsight.isPending}
                      isFetchingReviews={mutations.fetchReviewsFromAmazon.isPending}
                      isConfirmingReviewDiffs={mutations.confirmAmazonReviewDiffs.isPending}
                      isTranslatingContent={mutations.translateContent.isPending}
                      isAnalyzingReviews={mutations.analyzeReviews.isPending}
                      isApplyingReviewAnalysis={mutations.applyReviewAnalysisInsights.isPending}
                      onConflict={(err) => {
                        void detailQuery.refetch();
                        setConflictBanner({
                          message: err.message,
                          currentVersion: err.currentVersion
                        });
                      }}
                    />
                  </div>
                ) : null}
              </div>

              {/* Tab 5: Profit & Cost Calculator */}
              <div
                ref={(el) => {
                  panelRefs.current.profit = el;
                }}
                role='tabpanel'
                aria-labelledby={`${tabBaseId}-tab-profit`}
                hidden={hiddenAttr('profit')}
              >
                {activeTab === 'profit' ? (
                  <div className='space-y-5'>
                    {/* Section 4.5: Detailed Profit, Packaging & First-Leg Cost Calculator */}
                    <ResearchCostPlanSection
                      marketplace={marketplace}
                      researchId={detail.record.id}
                      recordVersion={detail.record.version}
                      defaultSellPriceUsd={
                        (activeSubject?.product || detail.product).priceMinor
                          ? Number((activeSubject?.product || detail.product).priceMinor) / 100
                          : undefined
                      }
                      plans={detail.costPlans || []}
                      onSavePlan={(params) => mutations.saveCostPlan.mutateAsync(params)}
                      onDeletePlan={(params) => mutations.deleteCostPlan.mutateAsync(params)}
                      onSetActivePlan={(params) => mutations.setActiveCostPlan.mutateAsync(params)}
                      isSaving={mutations.saveCostPlan.isPending}
                      isDeleting={mutations.deleteCostPlan.isPending}
                      isSettingActive={mutations.setActiveCostPlan.isPending}
                      onConflict={(err) =>
                        setConflictBanner({
                          message: err.message,
                          currentVersion: err.currentVersion
                        })
                      }
                    />
                  </div>
                ) : null}
              </div>

              {/* Tab 6: Conclusion & Audit Logs */}
              <div
                ref={(el) => {
                  panelRefs.current.conclusion = el;
                }}
                role='tabpanel'
                aria-labelledby={`${tabBaseId}-tab-conclusion`}
                hidden={hiddenAttr('conclusion')}
              >
                <div className='space-y-5'>
                  {/* Section 5: Manual Conclusion (Optimistic Lock) */}
                  <section className='space-y-3 rounded-lg border p-4'>
                    <div className='flex flex-wrap items-center justify-between gap-2'>
                      <h3 className='text-sm font-semibold'>人工调研结论</h3>
                      <span className='text-[11px] text-muted-foreground'>
                        上次结论时间：{formatDateTimeShort(detail.record.lastConcludedAt)}
                      </span>
                    </div>

                    {conflictBanner ? (
                      <div className='flex flex-wrap items-center justify-between gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-900 dark:text-amber-200'>
                        <span>
                          {conflictBanner.message}
                          {conflictBanner.currentVersion
                            ? `（最新版本号 v${conflictBanner.currentVersion}）`
                            : ''}
                        </span>
                        <button
                          type='button'
                          onClick={() => {
                            setConflictBanner(null);
                            void detailQuery.refetch();
                          }}
                          className='rounded border bg-background px-2.5 py-1 text-[11px] font-medium hover:bg-muted'
                        >
                          刷新最新数据（保留草稿）
                        </button>
                      </div>
                    ) : null}

                    <div className='flex flex-wrap gap-2'>
                      {STATUS_ORDER.map((st) => (
                        <button
                          key={st}
                          type='button'
                          aria-pressed={statusDraft === st}
                          onClick={() => setStatusDraft(st)}
                          className={cn(
                            'rounded-md border px-3 py-1.5 text-xs font-medium transition-colors',
                            statusDraft === st
                              ? 'border-primary bg-primary text-primary-foreground'
                              : 'hover:bg-muted'
                          )}
                        >
                          {STATUS_LABELS[st]}
                        </button>
                      ))}
                    </div>

                    <div className='grid gap-3 md:grid-cols-3'>
                      <label className='space-y-1 text-xs'>
                        <span className='font-medium'>趋势判断</span>
                        <textarea
                          rows={3}
                          aria-label='趋势判断'
                          value={noteTrend}
                          onChange={(e) => setNoteTrend(e.target.value)}
                          placeholder='记录销量季节性、同比增长与生命周期判断（清空并保存可清除）'
                          className='w-full rounded-md border bg-background p-2 text-xs'
                        />
                      </label>
                      <label className='space-y-1 text-xs'>
                        <span className='font-medium'>差异化判断</span>
                        <textarea
                          rows={3}
                          aria-label='差异化判断'
                          value={noteDiff}
                          onChange={(e) => setNoteDiff(e.target.value)}
                          placeholder='记录与头部竞品在功能、价格带、评论痛点上的差异化机会'
                          className='w-full rounded-md border bg-background p-2 text-xs'
                        />
                      </label>
                      <label className='space-y-1 text-xs'>
                        <span className='font-medium'>综合结论</span>
                        <textarea
                          rows={3}
                          aria-label='综合结论'
                          value={noteSummary}
                          onChange={(e) => setNoteSummary(e.target.value)}
                          placeholder='总结是否立项、目标定价与下一步动作'
                          className='w-full rounded-md border bg-background p-2 text-xs'
                        />
                      </label>
                    </div>

                    {statusDraft === 'STATUS_REJECTED' && detail.competitors.length > 0 && (
                      <fieldset className='space-y-2 rounded-md border border-rose-200/80 bg-rose-50/40 p-3 dark:border-rose-900/60 dark:bg-rose-950/20'>
                        <legend className='px-1 text-xs font-medium text-rose-800 dark:text-rose-200'>
                          顺手放弃同质竞品（仅标记调研结论为放弃，不影响初筛结论）
                        </legend>
                        <div className='grid gap-1.5 sm:grid-cols-2'>
                          {detail.competitors.map((comp) => {
                            const asin = comp.product.asin;
                            const hasOwnResearch = Boolean(comp.hasResearch);
                            const alreadyRejected =
                              !hasOwnResearch && comp.researchStatus === 'STATUS_REJECTED';
                            const disabled = hasOwnResearch || alreadyRejected;
                            const checked = rejectCompAsins.includes(asin);
                            const inputId = `reject-comp-${detail.record.id}-${asin}`;
                            const labelId = `${inputId}-label`;
                            const statusHint = hasOwnResearch
                              ? `已有独立调研 · ${STATUS_LABELS[comp.researchStatus || 'STATUS_PENDING']}`
                              : alreadyRejected
                                ? '已标记放弃'
                                : null;
                            return (
                              <div
                                key={asin}
                                className={cn(
                                  'flex items-start gap-2 rounded border bg-background px-2.5 py-1.5 text-xs',
                                  disabled && 'opacity-65'
                                )}
                              >
                                <input
                                  id={inputId}
                                  type='checkbox'
                                  name='rejectCompetitorAsins'
                                  value={asin}
                                  aria-labelledby={labelId}
                                  disabled={disabled}
                                  checked={checked}
                                  onChange={(e) => {
                                    const nextChecked = e.target.checked;
                                    setRejectCompAsins((prev) =>
                                      nextChecked
                                        ? prev.includes(asin)
                                          ? prev
                                          : [...prev, asin]
                                        : prev.filter((item) => item !== asin)
                                    );
                                  }}
                                  className='mt-0.5 size-3.5 shrink-0 accent-rose-600'
                                />
                                <label
                                  id={labelId}
                                  htmlFor={inputId}
                                  className={cn(
                                    'min-w-0 flex-1 space-y-0.5',
                                    disabled ? 'cursor-not-allowed' : 'cursor-pointer'
                                  )}
                                >
                                  <span className='flex flex-wrap items-center gap-1.5'>
                                    <span className='font-mono font-medium'>{asin}</span>
                                    <span className='rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground'>
                                      {ROLE_LABELS[comp.role] || comp.role}
                                    </span>
                                    {statusHint && (
                                      <span className='text-[10px] text-muted-foreground'>
                                        {statusHint}
                                      </span>
                                    )}
                                  </span>
                                  {(comp.product.titleZh || comp.product.title) && (
                                    <span className='block truncate text-[11px] text-muted-foreground'>
                                      {comp.product.titleZh || comp.product.title}
                                    </span>
                                  )}
                                </label>
                              </div>
                            );
                          })}
                        </div>
                      </fieldset>
                    )}

                    <div className='flex items-center justify-between'>
                      <span className='text-[11px] text-muted-foreground'>
                        {isConclusionDirty ? '有未保存的修改' : '与服务端一致'}
                      </span>
                      <button
                        type='button'
                        disabled={mutations.saveConclusion.isPending}
                        onClick={() => void handleSaveConclusion()}
                        className='inline-flex items-center gap-1.5 rounded-md bg-primary px-4 py-1.5 text-xs font-medium text-primary-foreground hover:bg-primary/90 disabled:opacity-50'
                      >
                        {mutations.saveConclusion.isPending ? (
                          <Icons.spinner className='size-3.5 animate-spin' />
                        ) : (
                          <Icons.check className='size-3.5' />
                        )}
                        保存人工结论
                      </button>
                    </div>
                  </section>

                  {/* Section 6: Audit Log Timeline */}
                  <section className='space-y-2 rounded-lg border p-4'>
                    <h3 className='text-sm font-semibold'>操作审计日志</h3>
                    {allLogs.length === 0 ? (
                      <div className='text-xs text-muted-foreground'>暂无操作记录。</div>
                    ) : (
                      <div className='divide-y text-xs'>
                        {allLogs.map((log) => (
                          <div
                            key={log.id}
                            className='flex flex-wrap items-center justify-between gap-2 py-2'
                          >
                            <div>
                              <span className='font-medium'>
                                {COMMAND_LABELS[log.commandType] || log.commandType}
                              </span>
                              <span className='ml-2 text-muted-foreground'>
                                by {log.actorDisplayName} · v{log.resultVersion}
                              </span>
                            </div>
                            <span className='text-[11px] text-muted-foreground'>
                              {formatDateTimeShort(log.createdAt)}
                            </span>
                          </div>
                        ))}
                      </div>
                    )}
                    {allLogs.length >= 10 && logsCursor !== '' ? (
                      <button
                        type='button'
                        disabled={loadingLogs}
                        onClick={() => void handleLoadMoreLogs()}
                        className='text-xs font-medium text-primary hover:underline disabled:opacity-50'
                      >
                        {loadingLogs ? '加载中...' : '加载更多历史日志'}
                      </button>
                    ) : null}
                  </section>
                </div>
              </div>
            </>
          ) : null}
        </div>
      </div>
      {detail ? (
        <ResearchCompetitorPickerDialog
          open={compPickerOpen}
          marketplace={marketplace}
          targetAsin={detail.record.targetAsin}
          targetParentAsin={detail.product.parentAsin}
          targetCategoryPath={detail.upstream.categoryPath}
          existingCompetitors={detail.competitors}
          submitting={mutations.batchSetCompetitors.isPending}
          onClose={() => setCompPickerOpen(false)}
          onConfirm={handleBatchAddCompetitors}
        />
      ) : null}
      <dialog
        ref={switchPrimaryDialogRef}
        aria-labelledby={switchPrimaryTitleId}
        onClose={(e) => {
          e.currentTarget.returnValue = '';
          if (!switchingPrimaryAsin) {
            setPendingPrimarySwitchAsin(null);
            setSwitchPrimaryError('');
          }
        }}
        className='m-auto w-[min(92vw,440px)] rounded-xl border border-border bg-card p-5 text-card-foreground shadow-xl overscroll-contain backdrop:overflow-hidden backdrop:bg-black/45 backdrop:overscroll-contain'
      >
        <div className='space-y-4'>
          <div className='space-y-1.5'>
            <h3 id={switchPrimaryTitleId} className='text-sm font-semibold text-foreground'>
              确认切换调研主款
            </h3>
            <p className='text-xs leading-relaxed text-muted-foreground'>
              确定将{' '}
              <span className='font-mono font-semibold text-foreground'>
                {pendingPrimarySwitchAsin}
              </span>{' '}
              设为当前调研的持久化主款吗？原主款{' '}
              <span className='font-mono font-semibold text-foreground'>
                {detail?.record.targetAsin}
              </span>{' '}
              将自动退回竞品池保留。
            </p>
            <p className='text-[11px] leading-relaxed text-muted-foreground'>
              竞品池、月度销量、评论分析、各主体关键词与成本方案均会保留，双方原有的初筛状态与利润记录不受影响。
            </p>
          </div>
          {switchPrimaryError ? (
            <div
              role='alert'
              className='rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive'
            >
              {switchPrimaryError}
            </div>
          ) : null}
          <div className='flex items-center justify-end gap-2'>
            <button
              ref={switchPrimaryCancelBtnRef}
              type='button'
              disabled={Boolean(switchingPrimaryAsin)}
              onClick={() => {
                setPendingPrimarySwitchAsin(null);
                setSwitchPrimaryError('');
              }}
              className='min-h-8 rounded-lg border border-border bg-background px-3 py-1.5 text-xs font-medium text-foreground transition hover:bg-muted disabled:opacity-50'
            >
              取消
            </button>
            <button
              type='button'
              disabled={Boolean(switchingPrimaryAsin)}
              onClick={() => void handleConfirmSwitchPrimarySubject()}
              className='min-h-8 rounded-lg bg-primary px-3 py-1.5 text-xs font-medium text-primary-foreground transition hover:bg-primary/90 disabled:opacity-50'
            >
              {switchingPrimaryAsin ? '切换中...' : '确认切换为主款'}
            </button>
          </div>
        </div>
      </dialog>
    </dialog>
  );
}
