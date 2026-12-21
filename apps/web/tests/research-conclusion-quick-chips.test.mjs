import assert from 'node:assert/strict';
import { describe, it } from 'node:test';
import {
  QUICK_RESEARCH_CONCLUSIONS,
  applyQuickConclusion,
  getQuickConclusionsForStatus,
  pruneConflictingQuickConclusions
} from '../src/features/research/conclusion-quick-chips.ts';

describe('ResearchConclusionQuickChips filtering and status sync', () => {
  it('shows all quick conclusions when status is STATUS_PENDING', () => {
    const items = getQuickConclusionsForStatus('STATUS_PENDING');
    assert.equal(items.length, QUICK_RESEARCH_CONCLUSIONS.length);
  });

  it('filters quick conclusions to only the selected status for approved, in-progress, and rejected', () => {
    for (const status of ['STATUS_APPROVED', 'STATUS_IN_PROGRESS', 'STATUS_REJECTED']) {
      const items = getQuickConclusionsForStatus(status);
      assert.ok(items.length > 0, `expected non-empty conclusions for ${status}`);
      assert.ok(
        items.every((item) => item.suggestedStatus === status),
        `expected all conclusions to match ${status}`
      );
    }
  });

  it('prunes conflicting preset phrases when switching status while keeping custom text', () => {
    const summary = '需求稳定且有差异化，建议立项开发；自定义备注内容';
    const next = pruneConflictingQuickConclusions(summary, 'STATUS_REJECTED');
    assert.equal(next, '自定义备注内容');
  });

  it('keeps matching preset phrases and original formatting when no conflict exists', () => {
    const summary = '销量持续下滑，类目需求萎缩； 自定义备注';
    assert.equal(pruneConflictingQuickConclusions(summary, 'STATUS_REJECTED'), summary);
    assert.equal(pruneConflictingQuickConclusions(summary, 'STATUS_PENDING'), summary);
  });

  it('toggles and replaces conflicting preset phrases cleanly via applyQuickConclusion', () => {
    const pickedReject = applyQuickConclusion(
      '需求稳定且有差异化，建议立项开发；保留手写',
      '销量持续下滑，类目需求萎缩',
      'STATUS_REJECTED'
    );
    assert.equal(pickedReject, '保留手写；销量持续下滑，类目需求萎缩');

    const toggledOff = applyQuickConclusion(
      pickedReject,
      '销量持续下滑，类目需求萎缩',
      'STATUS_REJECTED'
    );
    assert.equal(toggledOff, '保留手写');
  });
});
