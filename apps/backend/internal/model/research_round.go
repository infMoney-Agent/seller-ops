package model

import (
	"gorm.io/datatypes"
	"time"
)

// Research owns a round. PublicID is stable across changes of the target product.
type Research struct {
	ID                    uint64     `gorm:"primaryKey;uniqueIndex:uk_research_scope_id,priority:3"`
	WorkspaceID           uint64     `gorm:"not null;uniqueIndex:uk_research_scope_id,priority:1;uniqueIndex:uk_active_target,priority:1;index:idx_research_target,priority:1;index:idx_research_list,priority:1"`
	Marketplace           string     `gorm:"type:varchar(16);not null;uniqueIndex:uk_research_scope_id,priority:2;uniqueIndex:uk_active_target,priority:2;index:idx_research_target,priority:2;index:idx_research_list,priority:2"`
	PublicID              uint64     `gorm:"not null;uniqueIndex:uk_research_public"`
	Name                  string     `gorm:"type:varchar(128);not null;default:''"`
	Kind                  string     `gorm:"type:varchar(16);not null;default:'single';check:chk_round_kind,kind IN ('single','merged')"`
	TargetProductID       uint64     `gorm:"not null;index:idx_research_target,priority:3"`
	ActiveTargetProductID *uint64    `gorm:"->;type:bigint unsigned GENERATED ALWAYS AS (IF(kind='single' AND archived_at IS NULL,target_product_id,NULL)) STORED;uniqueIndex:uk_active_target,priority:3"`
	Status                string     `gorm:"type:varchar(32);not null;index:idx_research_list,priority:4"`
	NoteTrend             string     `gorm:"type:text;not null"`
	NoteDiff              string     `gorm:"type:text;not null"`
	NoteSummary           string     `gorm:"type:text;not null"`
	Version               uint64     `gorm:"not null"`
	CreatedBy             string     `gorm:"type:varchar(64);not null"`
	UpdatedBy             string     `gorm:"type:varchar(64);not null"`
	ConcludedAt           *time.Time `gorm:"type:datetime(6)"`
	CreatedAt             time.Time  `gorm:"type:datetime(6);not null"`
	UpdatedAt             time.Time  `gorm:"type:datetime(6);not null;index:idx_research_list,priority:5"`
	ArchivedAt            *time.Time `gorm:"type:datetime(6);index:idx_research_target,priority:4;index:idx_research_list,priority:3"`
}

func (Research) TableName() string { return "researches" }

type ResearchItem struct {
	ID                 uint64 `gorm:"primaryKey;uniqueIndex:uk_item_owner,priority:2"`
	ResearchID         uint64 `gorm:"not null;uniqueIndex:uk_item_product,priority:1;uniqueIndex:uk_item_owner,priority:1;index:idx_item_sort,priority:1;index:idx_product_research,priority:2"`
	ProductID          uint64 `gorm:"not null;uniqueIndex:uk_item_product,priority:2;index:idx_product_research,priority:1"`
	Role               string `gorm:"type:varchar(32);not null"`
	IsSelected         bool   `gorm:"not null"`
	PriceOverrideMinor *int64
	SortOrder          int32 `gorm:"not null;index:idx_item_sort,priority:2"`
	CreatedAt          time.Time
	UpdatedAt          time.Time
	RemovedAt          *time.Time
}
type ResearchRelation struct {
	ID               uint64         `gorm:"primaryKey"`
	WorkspaceID      uint64         `gorm:"not null"`
	Marketplace      string         `gorm:"type:varchar(16);not null"`
	ParentResearchID uint64         `gorm:"not null;uniqueIndex:uk_merge_pair,priority:1;uniqueIndex:uk_merge_order,priority:1;index:idx_merge_members,priority:1;check:chk_distinct_round,parent_research_id <> child_research_id"`
	ChildResearchID  uint64         `gorm:"not null;uniqueIndex:uk_merge_pair,priority:2;index:idx_child_history,priority:1"`
	SortOrder        int32          `gorm:"not null;uniqueIndex:uk_merge_order,priority:2;index:idx_merge_members,priority:3"`
	SourceVersion    uint64         `gorm:"not null"`
	BeforeJSON       datatypes.JSON `gorm:"type:json;not null"`
	CreatedBy        string         `gorm:"type:varchar(64);not null"`
	CreatedAt        time.Time      `gorm:"index:idx_child_history,priority:2"`
	EndedAt          *time.Time     `gorm:"index:idx_merge_members,priority:2"`
	ActiveChildID    *uint64        `gorm:"->;type:bigint unsigned GENERATED ALWAYS AS (IF(ended_at IS NULL,child_research_id,NULL)) STORED;uniqueIndex:uk_active_child"`
}
type ResearchGroup struct {
	ID         uint64 `gorm:"primaryKey;uniqueIndex:uk_group_owner,priority:2"`
	ResearchID uint64 `gorm:"not null;uniqueIndex:uk_group_owner,priority:1;uniqueIndex:uk_group_active_name,priority:1;index:idx_group_sort,priority:1"`
	Name       string `gorm:"type:varchar(80);not null"`
	Color      string `gorm:"type:varchar(24);not null"`
	SortOrder  int32  `gorm:"not null;index:idx_group_sort,priority:3"`
	CreatedBy  string `gorm:"type:varchar(64);not null"`
	CreatedAt  time.Time
	UpdatedAt  time.Time
	ArchivedAt *time.Time `gorm:"index:idx_group_sort,priority:2"`
	LiveName   *string    `gorm:"->;type:varchar(80) GENERATED ALWAYS AS (IF(archived_at IS NULL,name,NULL)) STORED;uniqueIndex:uk_group_active_name,priority:2"`
}
type ResearchGroupMember struct {
	ResearchID     uint64 `gorm:"not null;index:idx_member_group,priority:1;index:idx_member_item,priority:1"`
	GroupID        uint64 `gorm:"primaryKey;autoIncrement:false;index:idx_member_group,priority:2"`
	ResearchItemID uint64 `gorm:"primaryKey;autoIncrement:false;index:idx_member_item,priority:2"`
	CreatedAt      time.Time
}

func RoundModels() []any {
	return []any{&Research{}, &ResearchItem{}, &ResearchRelation{}, &ResearchGroup{}, &ResearchGroupMember{}}
}
