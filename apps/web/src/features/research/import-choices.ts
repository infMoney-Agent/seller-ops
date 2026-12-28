import type { ConflictChoice, ResearchImportRow } from './types';

// 重新预览同一文件时按 ASIN / 关键词及月份匹配，行号只用于新批次提交。
export function restoreConflictChoices(
  rows: ResearchImportRow[],
  previous: ResearchImportRow[] = [],
  choices: Record<number, ConflictChoice> = {}
) {
  const saved = new Map<string, ConflictChoice>();
  for (const row of previous) {
    if (!row.entityKey) continue;
    const choice =
      row.resolution === 'keep_existing'
        ? 'CONFLICT_CHOICE_KEEP_EXISTING'
        : row.resolution === 'use_incoming'
          ? 'CONFLICT_CHOICE_USE_INCOMING'
          : row.action === 'conflict'
            ? choices[row.rowNumber]
            : undefined;
    if (choice) saved.set(row.entityKey, choice);
  }
  const pending: Record<number, ConflictChoice> = {};
  for (const row of rows) {
    if (row.action !== 'conflict') continue;
    const choice = saved.get(row.entityKey);
    if (choice) pending[row.rowNumber] = choice;
  }
  return pending;
}
