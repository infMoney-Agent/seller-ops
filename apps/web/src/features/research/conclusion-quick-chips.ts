import type { ResearchStatus } from './types';

export type SuggestedResearchStatus = Exclude<ResearchStatus, 'STATUS_PENDING'>;

export interface QuickResearchConclusion {
  label: string;
  suggestedStatus: SuggestedResearchStatus;
}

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

export function getQuickConclusionsForStatus(status: ResearchStatus): QuickResearchConclusion[] {
  if (status === 'STATUS_PENDING') {
    return QUICK_RESEARCH_CONCLUSIONS;
  }
  return QUICK_RESEARCH_CONCLUSIONS.filter((item) => item.suggestedStatus === status);
}

export function pruneConflictingQuickConclusions(
  currentSummary: string,
  targetStatus: ResearchStatus
): string {
  if (targetStatus === 'STATUS_PENDING') {
    return currentSummary;
  }
  const segments = splitNoteSegments(currentSummary);
  let removed = false;
  const compatible = segments.filter((part) => {
    const presetStatus = CONCLUSION_STATUS_BY_LABEL.get(part);
    if (presetStatus && presetStatus !== targetStatus) {
      removed = true;
      return false;
    }
    return true;
  });
  return removed ? compatible.join('；') : currentSummary;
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
  const compatible = splitNoteSegments(
    pruneConflictingQuickConclusions(currentSummary, suggestedStatus)
  );
  return [...compatible, label].join('；');
}
