package domain

import (
	"fmt"
	"time"
)

type Status string

const (
	StatusPending    Status = "pending"
	StatusInProgress Status = "in_progress"
	StatusApproved   Status = "approved"
	StatusRejected   Status = "rejected"
)

// ValidateStatus 校验状态。
func ValidateStatus(s Status) error {
	switch s {
	case StatusPending, StatusInProgress, StatusApproved, StatusRejected:
		return nil
	default:
		return InvalidArgument("无效的调研状态", FieldViolation{Field: "status", Description: "仅允许 pending/in_progress/approved/rejected"})
	}
}

type Role string

const (
	RoleBenchmark Role = "benchmark"
	RoleDirect    Role = "direct"
	RoleBudget    Role = "budget"
	RoleOther     Role = "other"
	RoleSibling   Role = "sibling"
)

// ValidateRole 校验角色。
func ValidateRole(r Role) error {
	switch r {
	case RoleBenchmark, RoleDirect, RoleBudget, RoleOther, RoleSibling:
		return nil
	default:
		return InvalidArgument("无效的竞品角色", FieldViolation{Field: "role", Description: "仅允许 benchmark/direct/budget/other/sibling"})
	}
}

type Trend string

const (
	TrendUnknown   Trend = "unknown"
	TrendUptrend   Trend = "uptrend"
	TrendStable    Trend = "stable"
	TrendDowntrend Trend = "downtrend"
)

type Fulfillment string

const (
	FulfillmentFBA     Fulfillment = "FBA"
	FulfillmentFBM     Fulfillment = "FBM"
	FulfillmentAMZ     Fulfillment = "AMZ"
	FulfillmentUnknown Fulfillment = "unknown"
)

// NormalizeFulfillment 归一化配送方式。
func NormalizeFulfillment(raw string) (Fulfillment, error) {
	switch raw {
	case "FBA", "fba":
		return FulfillmentFBA, nil
	case "FBM", "fbm":
		return FulfillmentFBM, nil
	case "AMZ", "amz", "Amazon", "AMAZON":
		return FulfillmentAMZ, nil
	case "unknown", "UNKNOWN":
		return FulfillmentUnknown, nil
	default:
		return "", InvalidArgument("无效的配送方式", FieldViolation{Field: "fulfillment", Description: "仅允许 FBA/FBM/AMZ/unknown"})
	}
}

// CompetitorValueMetrics 表达竞品性价比分析扩展指标。
type CompetitorValueMetrics struct {
	Spec                string
	Material            string
	PackQty             *int32
	PriceOverrideMinor  *int64
	TotalSales          *int64
	FBAFeeMinor         *int64
	VariationCount      *int32
	AllTrafficKeywords  *int32
	OrganicKeywords     *int32
	AdKeywords          *int32
	RecommendedKeywords *int32
	SpecSource          string
	MaterialSource      string
	PackQtySource       string
}

// IsEmpty 判断是否全为空值。
func (m *CompetitorValueMetrics) IsEmpty() bool {
	if m == nil {
		return true
	}
	return m.Spec == "" &&
		m.Material == "" &&
		m.PackQty == nil &&
		m.PriceOverrideMinor == nil &&
		m.TotalSales == nil &&
		m.FBAFeeMinor == nil &&
		m.VariationCount == nil &&
		m.AllTrafficKeywords == nil &&
		m.OrganicKeywords == nil &&
		m.AdKeywords == nil &&
		m.RecommendedKeywords == nil
}

// CompetitorRel 表达聚合内的对标竞品关系（仅承载关系属性与当前调研上下文覆盖售价）。
type CompetitorRel struct {
	ID                 uint64
	CompetitorASIN     string
	Role               Role
	IsSelected         bool
	SortOrder          int32
	PriceOverrideMinor *int64
}

// KeywordLinkRel 表达聚合内的核心词关联。
type KeywordLinkRel struct {
	ID             uint64
	KeywordID      uint64
	RankOrder      int32
	TrafficShareBP *int32
	TrafficAsOf    *time.Time
	IsVisible      bool
}

// ResearchAggregate 为命令侧领域聚合根。
type ResearchAggregate struct {
	Archived                      bool
	Name                          string
	Group                         *ResearchGroup
	ID                            uint64
	WorkspaceID                   uint64
	Marketplace                   string
	TargetASIN                    string
	TargetSelected                bool
	TargetValuePriceOverrideMinor *int64
	Status                        Status
	NoteTrend                     string
	NoteDiff                      string
	NoteSummary                   string
	Version                       uint64
	UpdatedBy                     string
	LastConcludedAt               *time.Time
	UpdatedAt                     time.Time
}

// ValidateSetCompetitor 校验对标竞品设置规则。
func (a *ResearchAggregate) ValidateSetCompetitor(existing []CompetitorRel, asin string, role Role, selected *bool, sortOrder *int32) (CompetitorRel, bool, error) {
	normASIN, err := NormalizeASIN(asin)
	if err != nil {
		return CompetitorRel{}, false, err
	}
	if normASIN == a.TargetASIN {
		return CompetitorRel{}, false, InvalidArgument("不能将目标 ASIN 自身添加为竞品", FieldViolation{Field: "asin", Description: "不能与目标 ASIN 相同"})
	}
	if err := ValidateRole(role); err != nil {
		return CompetitorRel{}, false, err
	}
	if selected == nil {
		return CompetitorRel{}, false, InvalidArgument("必须显式指定 selected 布尔值", FieldViolation{Field: "selected", Description: "必填"})
	}
	if sortOrder != nil && (*sortOrder < 1 || *sortOrder > MaxCompetitorsPerResearch) {
		return CompetitorRel{}, false, InvalidArgument("竞品排序值须在 1..50 之间", FieldViolation{Field: "sort_order", Description: "须在 1..50"})
	}

	var maxOrder int32
	for _, c := range existing {
		if c.SortOrder > maxOrder {
			maxOrder = c.SortOrder
		}
		if c.CompetitorASIN == normASIN {
			updated := c
			updated.Role = role
			updated.IsSelected = *selected
			if sortOrder != nil {
				updated.SortOrder = *sortOrder
			}
			return updated, true, nil
		}
	}
	if a.Group == nil && len(existing) >= MaxCompetitorsPerResearch {
		return CompetitorRel{}, false, InvalidArgument("单条调研最多关联 50 个竞品", FieldViolation{Field: "asin", Description: "已达 50 个上限"})
	}
	order := maxOrder + 1
	if order < 1 {
		order = 1
	}
	if order > MaxCompetitorsPerResearch {
		order = MaxCompetitorsPerResearch
	}
	if sortOrder != nil {
		order = *sortOrder
	}
	return CompetitorRel{
		CompetitorASIN: normASIN,
		Role:           role,
		IsSelected:     *selected,
		SortOrder:      order,
	}, false, nil
}

// ValidateAttachKeyword 校验核心词关联：最多 MaxKeywordsPerResearch 个；重复关联为 no-op，保留显隐、排序和占比。
func (a *ResearchAggregate) ValidateAttachKeyword(existing []KeywordLinkRel, keywordID uint64, trafficShareBP *int32, trafficAsOf *time.Time) (KeywordLinkRel, bool, error) {
	if keywordID == 0 {
		return KeywordLinkRel{}, false, InvalidArgument("keyword_id 无效", FieldViolation{Field: "keyword_id", Description: "必须为正整数"})
	}
	if trafficShareBP != nil && (*trafficShareBP < 0 || *trafficShareBP > 10000) {
		return KeywordLinkRel{}, false, InvalidArgument("流量占比须在 0..10000 bp 之间", FieldViolation{Field: "traffic_share_bp", Description: "超出范围"})
	}
	for _, l := range existing {
		if l.KeywordID == keywordID {
			// 重复关联默认 no-op，保留显隐、排序和占比，禁止自动恢复可见。
			return l, true, nil
		}
	}
	if len(existing) >= MaxKeywordsPerResearch {
		return KeywordLinkRel{}, false, InvalidArgument(
			fmt.Sprintf("单条调研最多关联 %d 个核心词", MaxKeywordsPerResearch),
			FieldViolation{Field: "keyword_id", Description: fmt.Sprintf("已达 %d 个上限", MaxKeywordsPerResearch)},
		)
	}
	return KeywordLinkRel{
		KeywordID:      keywordID,
		RankOrder:      int32(len(existing) + 1),
		TrafficShareBP: trafficShareBP,
		TrafficAsOf:    trafficAsOf,
		IsVisible:      true,
	}, false, nil
}

// ValidateReorderKeywords 校验重排列表必须恰好包含当前全部已关联 keyword_id 且无重复。
func (a *ResearchAggregate) ValidateReorderKeywords(existing []KeywordLinkRel, orderedIDs []uint64) ([]KeywordLinkRel, error) {
	if len(orderedIDs) != len(existing) {
		return nil, InvalidArgument("重排列表必须包含当前全部已关联关键词", FieldViolation{Field: "keyword_ids", Description: "数量与当前关联不一致"})
	}
	byKW := make(map[uint64]KeywordLinkRel, len(existing))
	for _, l := range existing {
		byKW[l.KeywordID] = l
	}
	seen := make(map[uint64]bool, len(orderedIDs))
	result := make([]KeywordLinkRel, 0, len(orderedIDs))
	for i, kid := range orderedIDs {
		if seen[kid] {
			return nil, InvalidArgument("重排列表存在重复关键词", FieldViolation{Field: "keyword_ids", Description: "存在重复 ID"})
		}
		link, ok := byKW[kid]
		if !ok {
			return nil, InvalidArgument("重排列表包含未关联的关键词", FieldViolation{Field: "keyword_ids", Description: "包含未关联 ID"})
		}
		seen[kid] = true
		link.RankOrder = int32(i + 1)
		result = append(result, link)
	}
	return result, nil
}

// ApplyConclusion 全量替换状态与三项笔记，仅本命令更新 LastConcludedAt。
func (a *ResearchAggregate) ApplyConclusion(status Status, noteTrend, noteDiff, noteSummary string, actorID string, now time.Time) error {
	if err := ValidateStatus(status); err != nil {
		return err
	}
	if err := ValidateNote("note_trend", noteTrend); err != nil {
		return err
	}
	if err := ValidateNote("note_diff", noteDiff); err != nil {
		return err
	}
	if err := ValidateNote("note_summary", noteSummary); err != nil {
		return err
	}
	ts := now.UTC()
	a.Status = status
	a.NoteTrend = noteTrend
	a.NoteDiff = noteDiff
	a.NoteSummary = noteSummary
	a.UpdatedBy = actorID
	a.LastConcludedAt = &ts
	a.UpdatedAt = ts
	return nil
}
