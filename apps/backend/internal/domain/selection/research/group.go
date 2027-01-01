package domain

import "time"

// Members are ordered primary first. Prior conclusions are kept for explicit split.
type ResearchGroup struct {
	CompositeID uint64
	Name        string
	Members     []GroupMember
}
type GroupMember struct {
	ID                   uint64
	ASIN                 string
	Status               Status
	Trend, Diff, Summary string
	Concluded            *time.Time
}

// Snapshot 保留拆分时需要恢复的结论和笔记。
func (a *ResearchAggregate) Snapshot() GroupMember {
	return GroupMember{a.ID, a.TargetASIN, a.Status, a.NoteTrend, a.NoteDiff, a.NoteSummary, a.LastConcludedAt}
}

// Restore 恢复合并前的调研结论并解除分组。
func (a *ResearchAggregate) Restore(m GroupMember) {
	a.Status, a.NoteTrend, a.NoteDiff, a.NoteSummary, a.LastConcludedAt = m.Status, m.Trend, m.Diff, m.Summary, m.Concluded
	a.Group = nil
}
