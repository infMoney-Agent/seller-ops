package model

import (
	"time"

	"gorm.io/datatypes"
)

// ---------------------------------------------------------------------------
// 6. 商品深入调研域（9 张独立 research_* 表；商品月度销量/售价共用 screening_item_monthly_metrics）
// ---------------------------------------------------------------------------

// ResearchProduct 商品当前资料事实表
type ResearchProduct struct {
	ID               uint64         `gorm:"primaryKey;autoIncrement"`
	WorkspaceID      uint64         `gorm:"not null;uniqueIndex:uk_res_prod_ws_mkt_asin"`
	Marketplace      string         `gorm:"type:varchar(16);not null;uniqueIndex:uk_res_prod_ws_mkt_asin"`
	ASIN             string         `gorm:"type:char(10);not null;uniqueIndex:uk_res_prod_ws_mkt_asin"`
	ParentASIN       *string        `gorm:"type:char(10)"`
	Title            *string        `gorm:"type:varchar(1024)"`
	Currency         string         `gorm:"type:char(3);not null"`
	PriceMinor       *int64         `gorm:""`
	PriceAsOf        *time.Time     `gorm:"type:datetime(6)"`
	Fulfillment      *string        `gorm:"type:varchar(16)"`
	LaunchDate       *time.Time     `gorm:"type:date"`
	RatingHundredths *int16         `gorm:""`
	ReviewCount      *int64         `gorm:""`
	Source           string         `gorm:"type:varchar(32);not null"`
	SourceAsOf       *time.Time     `gorm:"type:datetime(6)"`
	ImportBatchID    *uint64        `gorm:""`
	Revision         uint64         `gorm:"not null;default:1"`
	FieldProvenance  datatypes.JSON `gorm:"type:json;not null"`
	CreatedAt        time.Time      `gorm:"type:datetime(6);not null;autoCreateTime"`
	UpdatedAt        time.Time      `gorm:"type:datetime(6);not null;autoUpdateTime"`
}

func (ResearchProduct) TableName() string { return "research_products" }

// ResearchKeyword 空间内共享词库
type ResearchKeyword struct {
	ID                uint64         `gorm:"primaryKey;autoIncrement;uniqueIndex:uk_res_kw_ws_mkt_id,priority:3"`
	WorkspaceID       uint64         `gorm:"not null;uniqueIndex:uk_res_kw_ws_mkt_norm,priority:1;uniqueIndex:uk_res_kw_ws_mkt_id,priority:1"`
	Marketplace       string         `gorm:"type:varchar(16);not null;uniqueIndex:uk_res_kw_ws_mkt_norm,priority:2;uniqueIndex:uk_res_kw_ws_mkt_id,priority:2"`
	Keyword           string         `gorm:"type:varchar(255);not null"`
	KeywordNormalized string         `gorm:"type:varchar(255) COLLATE utf8mb4_bin;not null;uniqueIndex:uk_res_kw_ws_mkt_norm,priority:3"`
	Source            string         `gorm:"type:varchar(32);not null"`
	SourceAsOf        *time.Time     `gorm:"type:datetime(6)"`
	ImportBatchID     *uint64        `gorm:""`
	Revision          uint64         `gorm:"not null;default:1"`
	FieldProvenance   datatypes.JSON `gorm:"type:json;not null"`
	CreatedAt         time.Time      `gorm:"type:datetime(6);not null;autoCreateTime"`
	UpdatedAt         time.Time      `gorm:"type:datetime(6);not null;autoUpdateTime"`
}

func (ResearchKeyword) TableName() string { return "research_keywords" }

// ResearchKeywordMonthlyMetric 关键词月度序列事实表
type ResearchKeywordMonthlyMetric struct {
	ID              uint64         `gorm:"primaryKey;autoIncrement"`
	WorkspaceID     uint64         `gorm:"not null;uniqueIndex:uk_res_km_ws_mkt_kw_month;index:idx_res_km_ws_mkt_month"`
	Marketplace     string         `gorm:"type:varchar(16);not null;uniqueIndex:uk_res_km_ws_mkt_kw_month;index:idx_res_km_ws_mkt_month"`
	KeywordID       uint64         `gorm:"not null;uniqueIndex:uk_res_km_ws_mkt_kw_month"`
	StatMonth       time.Time      `gorm:"type:date;not null;uniqueIndex:uk_res_km_ws_mkt_kw_month;index:idx_res_km_ws_mkt_month"`
	SearchVolume    *int64         `gorm:""`
	PurchaseVolume  *int64         `gorm:""`
	PurchaseRateBP  *int32         `gorm:""`
	ABARank         *int64         `gorm:""`
	Source          string         `gorm:"type:varchar(32);not null"`
	SourceAsOf      *time.Time     `gorm:"type:datetime(6)"`
	ImportBatchID   *uint64        `gorm:""`
	Revision        uint64         `gorm:"not null;default:1"`
	FieldProvenance datatypes.JSON `gorm:"type:json;not null"`
	CreatedAt       time.Time      `gorm:"type:datetime(6);not null;autoCreateTime"`
	UpdatedAt       time.Time      `gorm:"type:datetime(6);not null;autoUpdateTime"`
}

func (ResearchKeywordMonthlyMetric) TableName() string { return "research_keyword_monthly_metrics" }

// ResearchRecord 人工调研聚合根
type ResearchRecord struct {
	ID              uint64     `gorm:"primaryKey;autoIncrement;uniqueIndex:uk_res_rec_ws_mkt_id,priority:3;index:idx_res_rec_ws_mkt_status_id,priority:4"`
	WorkspaceID     uint64     `gorm:"not null;uniqueIndex:uk_res_rec_ws_mkt_asin,priority:1;uniqueIndex:uk_res_rec_ws_mkt_id,priority:1;index:idx_res_rec_ws_mkt_status_id,priority:1"`
	Marketplace     string     `gorm:"type:varchar(16);not null;uniqueIndex:uk_res_rec_ws_mkt_asin,priority:2;uniqueIndex:uk_res_rec_ws_mkt_id,priority:2;index:idx_res_rec_ws_mkt_status_id,priority:2"`
	TargetASIN      string     `gorm:"type:char(10);not null;uniqueIndex:uk_res_rec_ws_mkt_asin,priority:3"`
	Status          string     `gorm:"type:varchar(32);not null;default:'pending';index:idx_res_rec_ws_mkt_status_id,priority:3"`
	NoteTrend       string     `gorm:"type:text;not null"`
	NoteDiff        string     `gorm:"type:text;not null"`
	NoteSummary     string     `gorm:"type:text;not null"`
	Version         uint64     `gorm:"not null;default:1"`
	UpdatedBy       string     `gorm:"type:varchar(64);not null"`
	LastConcludedAt *time.Time `gorm:"type:datetime(6)"`
	CreatedAt       time.Time  `gorm:"type:datetime(6);not null;autoCreateTime"`
	UpdatedAt       time.Time  `gorm:"type:datetime(6);not null;autoUpdateTime"`
}

func (ResearchRecord) TableName() string { return "research_records" }

// ResearchCompetitor 对标竞品关系表（IsSelected 不设 GORM default 标签，避免吞掉显式 false）
type ResearchCompetitor struct {
	ID             uint64    `gorm:"primaryKey;autoIncrement;index:idx_res_comp_ws_mkt_rec_sort,priority:5"`
	WorkspaceID    uint64    `gorm:"not null;uniqueIndex:uk_res_comp_ws_mkt_rec_asin,priority:1;index:idx_res_comp_ws_mkt_rec_sort,priority:1"`
	Marketplace    string    `gorm:"type:varchar(16);not null;uniqueIndex:uk_res_comp_ws_mkt_rec_asin,priority:2;index:idx_res_comp_ws_mkt_rec_sort,priority:2"`
	ResearchID     uint64    `gorm:"not null;uniqueIndex:uk_res_comp_ws_mkt_rec_asin,priority:3;index:idx_res_comp_ws_mkt_rec_sort,priority:3"`
	CompetitorASIN string    `gorm:"type:char(10);not null;uniqueIndex:uk_res_comp_ws_mkt_rec_asin,priority:4"`
	Role           string    `gorm:"type:varchar(32);not null"`
	IsSelected     bool      `gorm:"not null"`
	SortOrder      int32     `gorm:"not null;index:idx_res_comp_ws_mkt_rec_sort,priority:4"`
	CreatedAt      time.Time `gorm:"type:datetime(6);not null;autoCreateTime"`
	UpdatedAt      time.Time `gorm:"type:datetime(6);not null;autoUpdateTime"`
}

func (ResearchCompetitor) TableName() string { return "research_competitors" }

// ResearchKeywordLink 核心词关联表（IsVisible 不设 GORM default 标签，避免吞掉显式 false）
type ResearchKeywordLink struct {
	ID             uint64     `gorm:"primaryKey;autoIncrement;index:idx_res_kwl_ws_mkt_rec_rank,priority:5"`
	WorkspaceID    uint64     `gorm:"not null;uniqueIndex:uk_res_kwl_ws_mkt_rec_kw,priority:1;index:idx_res_kwl_ws_mkt_rec_rank,priority:1"`
	Marketplace    string     `gorm:"type:varchar(16);not null;uniqueIndex:uk_res_kwl_ws_mkt_rec_kw,priority:2;index:idx_res_kwl_ws_mkt_rec_rank,priority:2"`
	ResearchID     uint64     `gorm:"not null;uniqueIndex:uk_res_kwl_ws_mkt_rec_kw,priority:3;index:idx_res_kwl_ws_mkt_rec_rank,priority:3"`
	KeywordID      uint64     `gorm:"not null;uniqueIndex:uk_res_kwl_ws_mkt_rec_kw,priority:4"`
	RankOrder      int32      `gorm:"not null;index:idx_res_kwl_ws_mkt_rec_rank,priority:4"`
	TrafficShareBP *int32     `gorm:""`
	TrafficAsOf    *time.Time `gorm:"type:date"`
	IsVisible      bool       `gorm:"not null"`
	CreatedAt      time.Time  `gorm:"type:datetime(6);not null;autoCreateTime"`
	UpdatedAt      time.Time  `gorm:"type:datetime(6);not null;autoUpdateTime"`
}

func (ResearchKeywordLink) TableName() string { return "research_keyword_links" }

// ResearchLog 审计与命令幂等凭据表
type ResearchLog struct {
	ID               uint64         `gorm:"primaryKey;autoIncrement;index:idx_res_log_ws_mkt_rec_id,priority:4"`
	WorkspaceID      uint64         `gorm:"not null;uniqueIndex:uk_res_log_ws_mkt_rec_op,priority:1;index:idx_res_log_ws_mkt_rec_id,priority:1"`
	Marketplace      string         `gorm:"type:varchar(16);not null;uniqueIndex:uk_res_log_ws_mkt_rec_op,priority:2;index:idx_res_log_ws_mkt_rec_id,priority:2"`
	ResearchID       uint64         `gorm:"not null;uniqueIndex:uk_res_log_ws_mkt_rec_op,priority:3;index:idx_res_log_ws_mkt_rec_id,priority:3"`
	OperationID      string         `gorm:"type:varchar(64);not null;uniqueIndex:uk_res_log_ws_mkt_rec_op,priority:4"`
	CommandType      string         `gorm:"type:varchar(64);not null"`
	RequestHash      string         `gorm:"type:char(64);not null"`
	ActorID          string         `gorm:"type:varchar(64);not null"`
	ActorDisplayName string         `gorm:"type:varchar(128);not null"`
	BeforeJSON       datatypes.JSON `gorm:"type:json;not null"`
	AfterJSON        datatypes.JSON `gorm:"type:json;not null"`
	ResultJSON       datatypes.JSON `gorm:"type:json;not null"`
	ResultVersion    uint64         `gorm:"not null"`
	CreatedAt        time.Time      `gorm:"type:datetime(6);not null;autoCreateTime"`
}

func (ResearchLog) TableName() string { return "research_logs" }

// ResearchImportBatch 导入预览和提交凭据表
type ResearchImportBatch struct {
	ID                   uint64         `gorm:"primaryKey;autoIncrement;index:idx_res_imp_ws_mkt_created,priority:4"`
	WorkspaceID          uint64         `gorm:"not null;index:idx_res_imp_ws_mkt_created,priority:1"`
	Marketplace          string         `gorm:"type:varchar(16);not null;index:idx_res_imp_ws_mkt_created,priority:2"`
	Kind                 string         `gorm:"type:varchar(32);not null"`
	FileName             string         `gorm:"type:varchar(255);not null"`
	FileSHA256           string         `gorm:"type:char(64);not null"`
	MappingVersion       int32          `gorm:"not null;default:1"`
	MappingJSON          datatypes.JSON `gorm:"type:json;not null"`
	NormalizationVersion int32          `gorm:"not null;default:1"`
	Status               string         `gorm:"type:varchar(32);not null"`
	PreviewTokenHash     string         `gorm:"type:char(64);not null"`
	ExpiresAt            time.Time      `gorm:"type:datetime(6);not null"`
	RowCount             int32          `gorm:"not null;default:0"`
	ErrorCount           int32          `gorm:"not null;default:0"`
	ConflictCount        int32          `gorm:"not null;default:0"`
	CreatedBy            string         `gorm:"type:varchar(64);not null"`
	ConfirmedBy          *string        `gorm:"type:varchar(64)"`
	CommittedAt          *time.Time     `gorm:"type:datetime(6)"`
	SummaryJSON          datatypes.JSON `gorm:"type:json;not null"`
	CreatedAt            time.Time      `gorm:"type:datetime(6);not null;autoCreateTime;index:idx_res_imp_ws_mkt_created,priority:3"`
	UpdatedAt            time.Time      `gorm:"type:datetime(6);not null;autoUpdateTime"`
}

func (ResearchImportBatch) TableName() string { return "research_import_batches" }

// ResearchImportRow 规范化预览明细表
type ResearchImportRow struct {
	ID             uint64         `gorm:"primaryKey;autoIncrement;index:idx_res_impr_ws_mkt_batch_id,priority:4"`
	WorkspaceID    uint64         `gorm:"not null;index:idx_res_impr_ws_mkt_batch_id,priority:1"`
	Marketplace    string         `gorm:"type:varchar(16);not null;index:idx_res_impr_ws_mkt_batch_id,priority:2"`
	BatchID        uint64         `gorm:"not null;uniqueIndex:uk_res_impr_batch_row,priority:1;index:idx_res_impr_ws_mkt_batch_id,priority:3"`
	RowNumber      int32          `gorm:"not null;uniqueIndex:uk_res_impr_batch_row,priority:2"`
	EntityKey      string         `gorm:"type:varchar(1200);not null"`
	NormalizedJSON datatypes.JSON `gorm:"type:json;not null"`
	BaseRevision   *uint64        `gorm:""`
	Action         string         `gorm:"type:varchar(16);not null"`
	IssuesJSON     datatypes.JSON `gorm:"type:json;not null"`
	Resolution     *string        `gorm:"type:varchar(16)"`
}

func (ResearchImportRow) TableName() string { return "research_import_rows" }

// ResearchCostPlan 商品调研详细利润与包装/头程测算方案表（IsActive 不设 GORM default 标签）
type ResearchCostPlan struct {
	ID           uint64         `gorm:"primaryKey;autoIncrement"`
	WorkspaceID  uint64         `gorm:"not null;index:idx_res_cost_ws_mkt_rec,priority:1"`
	Marketplace  string         `gorm:"type:varchar(16);not null;index:idx_res_cost_ws_mkt_rec,priority:2"`
	ResearchID   uint64         `gorm:"not null;index:idx_res_cost_ws_mkt_rec,priority:3"`
	SortOrder    int32          `gorm:"not null;default:1;index:idx_res_cost_ws_mkt_rec,priority:4"`
	Name         string         `gorm:"type:varchar(128);not null"`
	IsActive     bool           `gorm:"not null"`
	SellPriceUSD float64        `gorm:"type:decimal(10,2);not null;default:0"`
	NetProfitUSD float64        `gorm:"type:decimal(10,2);not null;default:0"`
	NetMarginPct float64        `gorm:"type:decimal(8,2);not null;default:0"`
	RoiPct       float64        `gorm:"type:decimal(8,2);not null;default:0"`
	FbaSizeTier  string         `gorm:"type:varchar(64);not null;default:''"`
	InputJSON    datatypes.JSON `gorm:"type:json;not null"`
	ComputedJSON datatypes.JSON `gorm:"type:json;not null"`
	CreatedAt    time.Time      `gorm:"type:datetime(6);not null;autoCreateTime"`
	UpdatedAt    time.Time      `gorm:"type:datetime(6);not null;autoUpdateTime"`
}

func (ResearchCostPlan) TableName() string { return "research_cost_plans" }

// ResearchReviewInsight 商品调研统一评论与人工洞察表（普通评论/差评痛点/好评爽点共用一表）
type ResearchReviewInsight struct {
	ID               uint64     `gorm:"primaryKey;autoIncrement"`
	WorkspaceID      uint64     `gorm:"not null;index:idx_res_rev_ws_mkt_rec,priority:1;index:idx_res_rev_ws_asin_ext,priority:1"`
	Marketplace      string     `gorm:"type:varchar(16);not null;index:idx_res_rev_ws_mkt_rec,priority:2;index:idx_res_rev_ws_asin_ext,priority:2"`
	ResearchID       uint64     `gorm:"not null;index:idx_res_rev_ws_mkt_rec,priority:3;index:idx_res_rev_ws_asin_ext,priority:3"`
	CompetitorASIN   string     `gorm:"column:competitor_asin;type:varchar(16);not null;default:'';index:idx_res_rev_ws_asin_ext,priority:4"`
	InsightType      string     `gorm:"type:varchar(24);not null;index:idx_res_rev_ws_mkt_rec,priority:4"` // review / pain_point / delight_point
	Tag              string     `gorm:"type:varchar(128);not null;default:''"`
	MentionCount     int32      `gorm:"not null;default:0"`
	MentionRatioPct  float64    `gorm:"type:decimal(6,2);not null;default:0"`
	SampleQuote      string     `gorm:"type:text;not null"`
	ActionAdvice     string     `gorm:"type:varchar(512);not null;default:''"`
	SortOrder        int32      `gorm:"not null;default:1"`
	ReviewTitle      string     `gorm:"type:varchar(512);not null;default:''"`
	Rating           *int16     `gorm:""`
	AuthorName       string     `gorm:"type:varchar(128);not null;default:''"`
	ReviewDate       string     `gorm:"type:varchar(64);not null;default:''"`
	VerifiedPurchase *bool      `gorm:""`
	HelpfulVotes     *int32     `gorm:""`
	ExternalReviewID string     `gorm:"type:varchar(64);not null;default:'';index:idx_res_rev_ws_asin_ext,priority:5"`
	ReviewURL        string     `gorm:"type:varchar(1024);not null;default:''"`
	Source           string     `gorm:"type:varchar(32);not null;default:'manual'"`
	ObservedAt       *time.Time `gorm:"type:datetime(6)"`
	CreatedAt        time.Time  `gorm:"type:datetime(6);not null;autoCreateTime"`
	UpdatedAt        time.Time  `gorm:"type:datetime(6);not null;autoUpdateTime"`
}

func (ResearchReviewInsight) TableName() string { return "research_review_insights" }

// ResearchModels 返回商品深入调研模块的独立表模型。
func ResearchModels() []any {
	return []any{
		&ResearchProduct{},
		&ResearchKeyword{},
		&ResearchKeywordMonthlyMetric{},
		&ResearchRecord{},
		&ResearchCompetitor{},
		&ResearchKeywordLink{},
		&ResearchLog{},
		&ResearchImportBatch{},
		&ResearchImportRow{},
		&ResearchCostPlan{},
		&ResearchReviewInsight{},
	}
}
