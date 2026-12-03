package migrationv2

import (
	"time"

	"gorm.io/datatypes"
	"gorm.io/gorm"
)

// LegacyBaseModel 对应旧 23 表架构的公共基础字段。
type LegacyBaseModel struct {
	ID        uint64         `gorm:"primaryKey;autoIncrement"`
	CreatedAt time.Time      `gorm:"not null"`
	UpdatedAt time.Time      `gorm:"not null"`
	DeletedAt gorm.DeletedAt `gorm:"index"`
}

// LegacyWorkspace 对应旧 workspaces 表。
type LegacyWorkspace struct {
	LegacyBaseModel
	Code      string `gorm:"type:varchar(64);not null"`
	Name      string `gorm:"type:varchar(128);not null"`
	Status    string `gorm:"type:varchar(32);not null"`
	CreatedBy string `gorm:"type:varchar(64);not null"`
}

// TableName 返回旧表名 workspaces。
func (LegacyWorkspace) TableName() string { return "workspaces" }

// LegacyWorkspaceMember 对应旧 workspace_members 表。
type LegacyWorkspaceMember struct {
	LegacyBaseModel
	WorkspaceID uint64 `gorm:"not null"`
	UserID      string `gorm:"type:varchar(64);not null"`
	Role        string `gorm:"type:varchar(32);not null"`
	Status      string `gorm:"type:varchar(32);not null"`
}

// TableName 返回旧表名 workspace_members。
func (LegacyWorkspaceMember) TableName() string { return "workspace_members" }

// LegacyImportTask 对应旧 import_tasks 表。
type LegacyImportTask struct {
	LegacyBaseModel
	WorkspaceID  uint64 `gorm:"not null"`
	TaskNo       string `gorm:"type:varchar(64);not null"`
	FileName     string `gorm:"type:varchar(255);not null"`
	SourceType   string `gorm:"type:varchar(32);not null"`
	Status       string `gorm:"type:varchar(32);not null"`
	TotalRows    int    `gorm:"not null"`
	SuccessRows  int    `gorm:"not null"`
	FailedRows   int    `gorm:"not null"`
	SkippedRows  int    `gorm:"not null"`
	ErrorMessage string `gorm:"type:text"`
	OperatorID   string `gorm:"type:varchar(64);not null"`
	FinishedAt   *time.Time
}

// TableName 返回旧表名 import_tasks。
func (LegacyImportTask) TableName() string { return "import_tasks" }

// LegacyImportRecord 对应旧 import_records 表。
type LegacyImportRecord struct {
	LegacyBaseModel
	WorkspaceID  uint64         `gorm:"not null"`
	TaskID       uint64         `gorm:"not null"`
	RowNo        int            `gorm:"not null"`
	ASIN         string         `gorm:"type:varchar(32)"`
	RawPayload   datatypes.JSON `gorm:"type:json;not null"`
	Status       string         `gorm:"type:varchar(32);not null"`
	ErrorMessage string         `gorm:"type:text"`
}

// TableName 返回旧表名 import_records。
func (LegacyImportRecord) TableName() string { return "import_records" }

// LegacyExportTask 对应旧 export_tasks 表。
type LegacyExportTask struct {
	LegacyBaseModel
	WorkspaceID  uint64         `gorm:"not null"`
	TaskNo       string         `gorm:"type:varchar(64);not null"`
	FilterParams datatypes.JSON `gorm:"type:json"`
	Status       string         `gorm:"type:varchar(32);not null"`
	ExportedRows int            `gorm:"not null"`
	FilePath     string         `gorm:"type:varchar(512)"`
	ErrorMessage string         `gorm:"type:text"`
	OperatorID   string         `gorm:"type:varchar(64);not null"`
	FinishedAt   *time.Time
}

// TableName 返回旧表名 export_tasks。
func (LegacyExportTask) TableName() string { return "export_tasks" }

// LegacyScreeningItem 对应旧 screening_items 表。
type LegacyScreeningItem struct {
	ProfitSourceData datatypes.JSON `gorm:"type:json"`
	SourceData       datatypes.JSON `gorm:"type:json"`
	SourceFamilyRank int            `gorm:"not null"`
	LegacyBaseModel
	WorkspaceID        uint64         `gorm:"not null"`
	ASIN               string         `gorm:"type:varchar(32);not null"`
	ParentASIN         string         `gorm:"type:varchar(32);not null"`
	IsParent           bool           `gorm:"not null"`
	ChildCount         int            `gorm:"not null"`
	TitleZh            string         `gorm:"type:varchar(512);not null"`
	TitleEn            string         `gorm:"type:varchar(512);not null"`
	Brand              string         `gorm:"type:varchar(128);not null"`
	BrandCategory      string         `gorm:"type:varchar(64);not null"`
	CategoryPath       string         `gorm:"type:varchar(512);not null"`
	CategoryZh         string         `gorm:"type:varchar(255);not null"`
	ImageURL           string         `gorm:"type:varchar(512);not null"`
	ListingPeriod      string         `gorm:"type:varchar(64);not null"`
	LatestPrice        float64        `gorm:"type:decimal(12,2);not null"`
	Currency           string         `gorm:"type:varchar(16);not null"`
	LatestSales        int            `gorm:"not null"`
	ChildSales         *int           `gorm:""`
	Rating             float64        `gorm:"type:decimal(4,2);not null"`
	ReviewCount        int            `gorm:"not null"`
	ItemDimensions     string         `gorm:"type:varchar(128);not null"`
	PackageDimensions  string         `gorm:"type:varchar(128);not null"`
	NetWeightGrams     float64        `gorm:"type:decimal(10,2);not null"`
	GrossWeightGrams   float64        `gorm:"type:decimal(10,2);not null"`
	MachineResult      string         `gorm:"type:varchar(32);not null"`
	MachineRuleVersion string         `gorm:"type:varchar(64);not null"`
	MachineReasons     datatypes.JSON `gorm:"type:json"`
	ManualStatus       string         `gorm:"type:varchar(32);not null"`
	ManualNote         string         `gorm:"type:varchar(512);not null"`
	ReviewedBy         string         `gorm:"type:varchar(64);not null"`
	ReviewedAt         *time.Time
	ProfitCalcStatus   string   `gorm:"type:varchar(32);not null"`
	LatestCalcID       *uint64  `gorm:""`
	ProfitMargin       *float64 `gorm:"type:decimal(8,4)"`
	EstimatedProfit    *float64 `gorm:"type:decimal(12,2)"`
	LastImportTaskID   *uint64  `gorm:""`
}

// TableName 返回旧表名 screening_items。
func (LegacyScreeningItem) TableName() string { return "screening_items" }

// LegacyScreeningItemMonthlyMetric 对应旧 screening_item_monthly_metrics 表。
type LegacyScreeningItemMonthlyMetric struct {
	LegacyBaseModel
	WorkspaceID         uint64         `gorm:"not null"`
	ItemID              uint64         `gorm:"not null"`
	Marketplace         string         `gorm:"type:varchar(16);not null"`
	ASIN                string         `gorm:"type:varchar(32);not null"`
	ParentASIN          string         `gorm:"type:varchar(32);not null"`
	StatMonth           string         `gorm:"type:char(7);not null"`
	SellingPrice        float64        `gorm:"type:decimal(12,2);not null"`
	Currency            string         `gorm:"type:varchar(16);not null"`
	MonthlySales        int            `gorm:"not null"`
	ChildSales          *int           `gorm:""`
	MonthlyRevenueMinor *int64         `gorm:""`
	BSRRank             *int           `gorm:""`
	BSRCategory         *string        `gorm:"type:varchar(512)"`
	SourceTaskID        *uint64        `gorm:""`
	Source              string         `gorm:"type:varchar(32);not null"`
	SourceAsOf          *time.Time     `gorm:"type:datetime(6)"`
	ImportBatchID       *uint64        `gorm:""`
	Revision            uint64         `gorm:"not null"`
	FieldProvenance     datatypes.JSON `gorm:"type:json"`
}

// TableName 返回旧表名 screening_item_monthly_metrics。
func (LegacyScreeningItemMonthlyMetric) TableName() string { return "screening_item_monthly_metrics" }

// LegacyScreeningReviewLog 对应旧 screening_review_logs 表。
type LegacyScreeningReviewLog struct {
	LegacyBaseModel
	WorkspaceID uint64 `gorm:"not null"`
	ItemID      uint64 `gorm:"not null"`
	ASIN        string `gorm:"type:varchar(32);not null"`
	BatchID     string `gorm:"type:varchar(64);not null"`
	ActionType  string `gorm:"type:varchar(32);not null"`
	PrevStatus  string `gorm:"type:varchar(32);not null"`
	NextStatus  string `gorm:"type:varchar(32);not null"`
	Note        string `gorm:"type:varchar(512);not null"`
	OperatorID  string `gorm:"type:varchar(64);not null"`
}

// TableName 返回旧表名 screening_review_logs。
func (LegacyScreeningReviewLog) TableName() string { return "screening_review_logs" }

// LegacyProfitCalculation 对应旧 profit_calculations 表。
type LegacyProfitCalculation struct {
	SourceData datatypes.JSON `gorm:"type:json"`
	LegacyBaseModel
	WorkspaceID     uint64  `gorm:"not null"`
	ItemID          uint64  `gorm:"not null"`
	ASIN            string  `gorm:"type:varchar(32);not null"`
	Version         int     `gorm:"not null"`
	IsActive        bool    `gorm:"not null"`
	RefStatMonth    string  `gorm:"type:char(7);not null"`
	SellingPrice    float64 `gorm:"type:decimal(12,2);not null"`
	PurchaseCost    float64 `gorm:"type:decimal(12,2);not null"`
	FirstLegFreight float64 `gorm:"type:decimal(12,2);not null"`
	ReferralFee     float64 `gorm:"type:decimal(12,2);not null"`
	FulfillmentFee  float64 `gorm:"type:decimal(12,2);not null"`
	AdsAndOtherCost float64 `gorm:"type:decimal(12,2);not null"`
	ProfitMargin    float64 `gorm:"type:decimal(8,4);not null"`
	EstimatedProfit float64 `gorm:"type:decimal(12,2);not null"`
	Currency        string  `gorm:"type:varchar(16);not null"`
	CalculatedBy    string  `gorm:"type:varchar(64);not null"`
}

// TableName 返回旧表名 profit_calculations。
func (LegacyProfitCalculation) TableName() string { return "profit_calculations" }

// LegacyScreeningConfig 对应旧 screening_configs 表。
type LegacyScreeningConfig struct {
	LegacyBaseModel
	WorkspaceID uint64         `gorm:"not null"`
	Kind        string         `gorm:"type:varchar(32);not null"`
	Version     int            `gorm:"not null"`
	Name        string         `gorm:"type:varchar(128);not null"`
	Config      datatypes.JSON `gorm:"type:json;not null"`
	ConfigHash  string         `gorm:"type:char(64);not null"`
	Active      bool           `gorm:"not null"`
	CreatedBy   string         `gorm:"type:varchar(64);not null"`
}

// TableName 返回旧表名 screening_configs。
func (LegacyScreeningConfig) TableName() string { return "screening_configs" }

// LegacyScreeningJob 对应旧 screening_jobs 表。
type LegacyScreeningJob struct {
	LegacyBaseModel
	WorkspaceID    uint64         `gorm:"not null"`
	Kind           string         `gorm:"type:varchar(32);not null"`
	State          string         `gorm:"type:varchar(32);not null"`
	IdempotencyKey string         `gorm:"type:varchar(200);not null"`
	Payload        datatypes.JSON `gorm:"type:json;not null"`
	Result         datatypes.JSON `gorm:"type:json"`
	UndoResult     datatypes.JSON `gorm:"type:json"`
	ErrorMessage   string         `gorm:"type:text"`
	Progress       int            `gorm:"not null"`
	Attempts       int            `gorm:"not null"`
	ExpiresAt      *time.Time
	CreatedBy      string `gorm:"type:varchar(64);not null"`
}

// TableName 返回旧表名 screening_jobs。
func (LegacyScreeningJob) TableName() string { return "screening_jobs" }

// LegacyResearchProduct 对应旧 research_products 表。
type LegacyResearchProduct struct {
	ID               uint64         `gorm:"primaryKey;autoIncrement"`
	WorkspaceID      uint64         `gorm:"not null"`
	Marketplace      string         `gorm:"type:varchar(16);not null"`
	ASIN             string         `gorm:"type:char(10);not null"`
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
	Revision         uint64         `gorm:"not null"`
	FieldProvenance  datatypes.JSON `gorm:"type:json;not null"`
	CreatedAt        time.Time      `gorm:"type:datetime(6);not null"`
	UpdatedAt        time.Time      `gorm:"type:datetime(6);not null"`
}

// TableName 返回旧表名 research_products。
func (LegacyResearchProduct) TableName() string { return "research_products" }

// LegacyResearchKeyword 对应旧 research_keywords 表。
type LegacyResearchKeyword struct {
	ID                uint64         `gorm:"primaryKey;autoIncrement"`
	WorkspaceID       uint64         `gorm:"not null"`
	Marketplace       string         `gorm:"type:varchar(16);not null"`
	Keyword           string         `gorm:"type:varchar(255);not null"`
	KeywordNormalized string         `gorm:"type:varchar(255) COLLATE utf8mb4_bin;not null"`
	Source            string         `gorm:"type:varchar(32);not null"`
	SourceAsOf        *time.Time     `gorm:"type:datetime(6)"`
	ImportBatchID     *uint64        `gorm:""`
	Revision          uint64         `gorm:"not null"`
	FieldProvenance   datatypes.JSON `gorm:"type:json;not null"`
	CreatedAt         time.Time      `gorm:"type:datetime(6);not null"`
	UpdatedAt         time.Time      `gorm:"type:datetime(6);not null"`
}

// TableName 返回旧表名 research_keywords。
func (LegacyResearchKeyword) TableName() string { return "research_keywords" }

// LegacyResearchKeywordMonthlyMetric 对应旧 research_keyword_monthly_metrics 表。
type LegacyResearchKeywordMonthlyMetric struct {
	ID              uint64         `gorm:"primaryKey;autoIncrement"`
	WorkspaceID     uint64         `gorm:"not null"`
	Marketplace     string         `gorm:"type:varchar(16);not null"`
	KeywordID       uint64         `gorm:"not null"`
	StatMonth       time.Time      `gorm:"type:date;not null"`
	SearchVolume    *int64         `gorm:""`
	PurchaseVolume  *int64         `gorm:""`
	PurchaseRateBP  *int32         `gorm:""`
	ABARank         *int64         `gorm:""`
	Source          string         `gorm:"type:varchar(32);not null"`
	SourceAsOf      *time.Time     `gorm:"type:datetime(6)"`
	ImportBatchID   *uint64        `gorm:""`
	Revision        uint64         `gorm:"not null"`
	FieldProvenance datatypes.JSON `gorm:"type:json;not null"`
	CreatedAt       time.Time      `gorm:"type:datetime(6);not null"`
	UpdatedAt       time.Time      `gorm:"type:datetime(6);not null"`
}

// TableName 返回旧表名 research_keyword_monthly_metrics。
func (LegacyResearchKeywordMonthlyMetric) TableName() string {
	return "research_keyword_monthly_metrics"
}

// LegacyResearchRecord 对应旧 research_records 表。
type LegacyResearchRecord struct {
	ID              uint64     `gorm:"primaryKey;autoIncrement"`
	WorkspaceID     uint64     `gorm:"not null"`
	Marketplace     string     `gorm:"type:varchar(16);not null"`
	TargetASIN      string     `gorm:"type:char(10);not null"`
	Status          string     `gorm:"type:varchar(32);not null"`
	NoteTrend       string     `gorm:"type:text;not null"`
	NoteDiff        string     `gorm:"type:text;not null"`
	NoteSummary     string     `gorm:"type:text;not null"`
	Version         uint64     `gorm:"not null"`
	UpdatedBy       string     `gorm:"type:varchar(64);not null"`
	LastConcludedAt *time.Time `gorm:"type:datetime(6)"`
	CreatedAt       time.Time  `gorm:"type:datetime(6);not null"`
	UpdatedAt       time.Time  `gorm:"type:datetime(6);not null"`
}

// TableName 返回旧表名 research_records。
func (LegacyResearchRecord) TableName() string { return "research_records" }

// LegacyResearchCompetitor 对应旧 research_competitors 表。
type LegacyResearchCompetitor struct {
	ID             uint64    `gorm:"primaryKey;autoIncrement"`
	WorkspaceID    uint64    `gorm:"not null"`
	Marketplace    string    `gorm:"type:varchar(16);not null"`
	ResearchID     uint64    `gorm:"not null"`
	CompetitorASIN string    `gorm:"type:char(10);not null"`
	Role           string    `gorm:"type:varchar(32);not null"`
	IsSelected     bool      `gorm:"not null"`
	SortOrder      int32     `gorm:"not null"`
	CreatedAt      time.Time `gorm:"type:datetime(6);not null"`
	UpdatedAt      time.Time `gorm:"type:datetime(6);not null"`
}

// TableName 返回旧表名 research_competitors。
func (LegacyResearchCompetitor) TableName() string { return "research_competitors" }

// LegacyResearchKeywordLink 对应旧 research_keyword_links 表。
type LegacyResearchKeywordLink struct {
	ID             uint64     `gorm:"primaryKey;autoIncrement"`
	WorkspaceID    uint64     `gorm:"not null"`
	Marketplace    string     `gorm:"type:varchar(16);not null"`
	ResearchID     uint64     `gorm:"not null"`
	KeywordID      uint64     `gorm:"not null"`
	RankOrder      int32      `gorm:"not null"`
	TrafficShareBP *int32     `gorm:""`
	TrafficAsOf    *time.Time `gorm:"type:date"`
	IsVisible      bool       `gorm:"not null"`
	CreatedAt      time.Time  `gorm:"type:datetime(6);not null"`
	UpdatedAt      time.Time  `gorm:"type:datetime(6);not null"`
}

// TableName 返回旧表名 research_keyword_links。
func (LegacyResearchKeywordLink) TableName() string { return "research_keyword_links" }

// LegacyResearchLog 对应旧 research_logs 表。
type LegacyResearchLog struct {
	ID               uint64         `gorm:"primaryKey;autoIncrement"`
	WorkspaceID      uint64         `gorm:"not null"`
	Marketplace      string         `gorm:"type:varchar(16);not null"`
	ResearchID       uint64         `gorm:"not null"`
	OperationID      string         `gorm:"type:varchar(64);not null"`
	CommandType      string         `gorm:"type:varchar(64);not null"`
	RequestHash      string         `gorm:"type:char(64);not null"`
	ActorID          string         `gorm:"type:varchar(64);not null"`
	ActorDisplayName string         `gorm:"type:varchar(128);not null"`
	BeforeJSON       datatypes.JSON `gorm:"type:json;not null"`
	AfterJSON        datatypes.JSON `gorm:"type:json;not null"`
	ResultJSON       datatypes.JSON `gorm:"type:json;not null"`
	ResultVersion    uint64         `gorm:"not null"`
	CreatedAt        time.Time      `gorm:"type:datetime(6);not null"`
}

// TableName 返回旧表名 research_logs。
func (LegacyResearchLog) TableName() string { return "research_logs" }

// LegacyResearchImportBatch 对应旧 research_import_batches 表。
type LegacyResearchImportBatch struct {
	ID                   uint64         `gorm:"primaryKey;autoIncrement"`
	WorkspaceID          uint64         `gorm:"not null"`
	Marketplace          string         `gorm:"type:varchar(16);not null"`
	Kind                 string         `gorm:"type:varchar(32);not null"`
	FileName             string         `gorm:"type:varchar(255);not null"`
	FileSHA256           string         `gorm:"type:char(64);not null"`
	MappingVersion       int32          `gorm:"not null"`
	MappingJSON          datatypes.JSON `gorm:"type:json;not null"`
	NormalizationVersion int32          `gorm:"not null"`
	Status               string         `gorm:"type:varchar(32);not null"`
	PreviewTokenHash     string         `gorm:"type:char(64);not null"`
	ExpiresAt            time.Time      `gorm:"type:datetime(6);not null"`
	RowCount             int32          `gorm:"not null"`
	ErrorCount           int32          `gorm:"not null"`
	ConflictCount        int32          `gorm:"not null"`
	CreatedBy            string         `gorm:"type:varchar(64);not null"`
	ConfirmedBy          *string        `gorm:"type:varchar(64)"`
	CommittedAt          *time.Time     `gorm:"type:datetime(6)"`
	SummaryJSON          datatypes.JSON `gorm:"type:json;not null"`
	CreatedAt            time.Time      `gorm:"type:datetime(6);not null"`
	UpdatedAt            time.Time      `gorm:"type:datetime(6);not null"`
}

// TableName 返回旧表名 research_import_batches。
func (LegacyResearchImportBatch) TableName() string { return "research_import_batches" }

// LegacyResearchImportRow 对应旧 research_import_rows 表。
type LegacyResearchImportRow struct {
	ID             uint64         `gorm:"primaryKey;autoIncrement"`
	WorkspaceID    uint64         `gorm:"not null"`
	Marketplace    string         `gorm:"type:varchar(16);not null"`
	BatchID        uint64         `gorm:"not null"`
	RowNumber      int32          `gorm:"not null"`
	EntityKey      string         `gorm:"type:varchar(1200);not null"`
	NormalizedJSON datatypes.JSON `gorm:"type:json;not null"`
	BaseRevision   *uint64        `gorm:""`
	Action         string         `gorm:"type:varchar(16);not null"`
	IssuesJSON     datatypes.JSON `gorm:"type:json;not null"`
	Resolution     *string        `gorm:"type:varchar(16)"`
}

// TableName 返回旧表名 research_import_rows。
func (LegacyResearchImportRow) TableName() string { return "research_import_rows" }

// LegacyResearchCostPlan 对应旧 research_cost_plans 表。
type LegacyResearchCostPlan struct {
	ID           uint64         `gorm:"primaryKey;autoIncrement"`
	WorkspaceID  uint64         `gorm:"not null"`
	Marketplace  string         `gorm:"type:varchar(16);not null"`
	ResearchID   uint64         `gorm:"not null"`
	SortOrder    int32          `gorm:"not null"`
	Name         string         `gorm:"type:varchar(128);not null"`
	IsActive     bool           `gorm:"not null"`
	SellPriceUSD float64        `gorm:"type:decimal(10,2);not null"`
	NetProfitUSD float64        `gorm:"type:decimal(10,2);not null"`
	NetMarginPct float64        `gorm:"type:decimal(8,2);not null"`
	RoiPct       float64        `gorm:"type:decimal(8,2);not null"`
	FbaSizeTier  string         `gorm:"type:varchar(64);not null"`
	InputJSON    datatypes.JSON `gorm:"type:json;not null"`
	ComputedJSON datatypes.JSON `gorm:"type:json;not null"`
	CreatedAt    time.Time      `gorm:"type:datetime(6);not null"`
	UpdatedAt    time.Time      `gorm:"type:datetime(6);not null"`
}

// TableName 返回旧表名 research_cost_plans。
func (LegacyResearchCostPlan) TableName() string { return "research_cost_plans" }

// LegacyResearchReviewInsight 对应旧 research_review_insights 表。
type LegacyResearchReviewInsight struct {
	ID               uint64     `gorm:"primaryKey;autoIncrement"`
	WorkspaceID      uint64     `gorm:"not null"`
	Marketplace      string     `gorm:"type:varchar(16);not null"`
	ResearchID       uint64     `gorm:"not null"`
	CompetitorASIN   string     `gorm:"column:competitor_asin;type:varchar(16);not null"`
	InsightType      string     `gorm:"type:varchar(24);not null"`
	Tag              string     `gorm:"type:varchar(128);not null"`
	MentionCount     int32      `gorm:"not null"`
	MentionRatioPct  float64    `gorm:"type:decimal(6,2);not null"`
	SampleQuote      string     `gorm:"type:text;not null"`
	ActionAdvice     string     `gorm:"type:varchar(512);not null"`
	SortOrder        int32      `gorm:"not null"`
	ReviewTitle      string     `gorm:"type:varchar(512);not null"`
	Rating           *int16     `gorm:""`
	AuthorName       string     `gorm:"type:varchar(128);not null"`
	ReviewDate       string     `gorm:"type:varchar(64);not null"`
	VerifiedPurchase *bool      `gorm:""`
	HelpfulVotes     *int32     `gorm:""`
	ExternalReviewID string     `gorm:"type:varchar(64);not null"`
	ReviewURL        string     `gorm:"type:varchar(1024);not null"`
	Source           string     `gorm:"type:varchar(32);not null"`
	ObservedAt       *time.Time `gorm:"type:datetime(6)"`
	CreatedAt        time.Time  `gorm:"type:datetime(6);not null"`
	UpdatedAt        time.Time  `gorm:"type:datetime(6);not null"`
}

// TableName 返回旧表名 research_review_insights。
func (LegacyResearchReviewInsight) TableName() string { return "research_review_insights" }
