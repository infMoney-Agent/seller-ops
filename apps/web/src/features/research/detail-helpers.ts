import type { CompetitorRole, MonthlyPoint, ResearchStatus } from './types';

export const STATUS_ORDER: ResearchStatus[] = [
  'STATUS_PENDING',
  'STATUS_IN_PROGRESS',
  'STATUS_APPROVED',
  'STATUS_REJECTED'
];

export const MAX_COMPETITORS = 50;
export const ASIN_PATTERN = /^[A-Z0-9]{10}$/;

export function parseBatchCompetitorAsins(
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

export const ROLE_ORDER: CompetitorRole[] = [
  'ROLE_SIBLING',
  'ROLE_BENCHMARK',
  'ROLE_DIRECT',
  'ROLE_BUDGET',
  'ROLE_OTHER'
];

export const MAX_RESEARCH_KEYWORDS = 30;

export const KEYWORD_COLORS = ['#f59e0b', '#3b82f6', '#10b981', '#8b5cf6', '#f43f5e'];
export const KEYWORD_PILL_STYLES = [
  'border-amber-200 bg-amber-50 text-amber-800 dark:border-amber-800/60 dark:bg-amber-950/40 dark:text-amber-200',
  'border-sky-200 bg-sky-50 text-sky-800 dark:border-sky-800/60 dark:bg-sky-950/40 dark:text-sky-200',
  'border-emerald-200 bg-emerald-50 text-emerald-800 dark:border-emerald-800/60 dark:bg-emerald-950/40 dark:text-emerald-200',
  'border-indigo-200 bg-indigo-50 text-indigo-800 dark:border-indigo-800/60 dark:bg-indigo-950/40 dark:text-indigo-200',
  'border-rose-200 bg-rose-50 text-rose-800 dark:border-rose-800/60 dark:bg-rose-950/40 dark:text-rose-200'
];

export function countValidMonthlyPoints(points: MonthlyPoint[]): number {
  return points.filter((p) => p.sales !== undefined || p.avgPriceMinor !== undefined).length;
}

export function parseCsvFields(line: string): string[] {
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

export function mergeKeywordMonthlyCsvs(csvTexts: string[]): {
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

export function shortMonthLabel(ym: string): string {
  return ym.length === 7 ? ym.slice(2) : ym;
}

export function formatWanAxis(val: number): string {
  if (val <= 0) return '0';
  if (val >= 10000) return `${Number((val / 10000).toFixed(1))}万`;
  return val.toLocaleString('zh-CN');
}

export function buildMonthSlots(endMonth: string, count: number): string[] {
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
