package model

import (
	"time"

	"gorm.io/datatypes"
	"gorm.io/gorm"
)

// 业务分型常量，用于隔离同表多业务读写。
const (
	ImportKindScreening = "screening"
	RecordKindScreening = "screening"
	RecordKindResearch  = "research"

	LogScopeScreeningReview = "screening_review"
	LogScopeResearchCommand = "research_command"

	CalcKindScreening        = "screening"
	CalcKindResearchCostPlan = "research_cost_plan"
)

// BaseModel 公共基础字段（运行态保留自动创建/更新时间语义）。
type BaseModel struct {
	ID        uint64         `gorm:"primaryKey;autoIncrement"`
	CreatedAt time.Time      `gorm:"type:datetime(3);not null;autoCreateTime"`
	UpdatedAt time.Time      `gorm:"type:datetime(3);not null;autoUpdateTime"`
	DeletedAt gorm.DeletedAt `gorm:"type:datetime(3);index"`
}

// ---------------------------------------------------------------------------
// 1. 认证与工作空间域（业务侧空间表；认证 seller_ops / Casdoor 保持隔离）
// ---------------------------------------------------------------------------

// Workspace 工作空间主表
type Workspace struct {
	BaseModel
	Code      string `gorm:"type:varchar(64);not null;uniqueIndex:uk_workspace_code"`
	Name      string `gorm:"type:varchar(128);not null"`
	Status    string `gorm:"type:varchar(32);not null;default:'active';index"` // active / disabled
	CreatedBy string `gorm:"type:varchar(64);not null"`
}

// TableName 返回物理表名 workspaces。
func (Workspace) TableName() string { return "workspaces" }

// WorkspaceMember 工作空间成员归属表
type WorkspaceMember struct {
	BaseModel
	WorkspaceID uint64 `gorm:"not null;uniqueIndex:uk_ws_user;index:idx_ws_member_ws"`
	UserID      string `gorm:"type:varchar(64);not null;uniqueIndex:uk_ws_user;index:idx_ws_member_user"`
	Role        string `gorm:"type:varchar(32);not null;default:'operator'"` // owner / admin / operator
	Status      string `gorm:"type:varchar(32);not null;default:'active'"`
}

// TableName 返回物理表名 workspace_members。
func (WorkspaceMember) TableName() string { return "workspace_members" }

// ---------------------------------------------------------------------------
// 2. 导入与导出任务域（合并初筛导入与调研导入预览/冲突）
// ---------------------------------------------------------------------------

// ImportTask 统一导入任务主表（合并初筛 import_tasks 与调研导入预览批次）。
type ImportTask struct {
	ID        uint64         `gorm:"primaryKey;autoIncrement;index:idx_imp_ws_mkt_created,priority:4"`
	CreatedAt time.Time      `gorm:"type:datetime(6);not null;autoCreateTime;index:idx_imp_ws_mkt_created,priority:3"`
	UpdatedAt time.Time      `gorm:"type:datetime(6);not null;autoUpdateTime"`
	DeletedAt gorm.DeletedAt `gorm:"type:datetime(3);index:idx_imp_deleted_at"`

	LegacySource          *string `gorm:"type:varchar(32);uniqueIndex:uk_imp_task_legacy,priority:1"`
	LegacyID              *uint64 `gorm:"uniqueIndex:uk_imp_task_legacy,priority:2"`
	ResearchBatchPublicID *uint64 `gorm:"uniqueIndex:uk_imp_task_research_public_id"`

	WorkspaceID uint64 `gorm:"not null;index:idx_import_task_ws_status,priority:1;index:idx_imp_ws_mkt_created,priority:1"`
	Marketplace string `gorm:"type:varchar(16);not null;default:'US';index:idx_imp_ws_mkt_created,priority:2"`
	ImportKind  string `gorm:"type:varchar(32);not null;default:'screening';index:idx_import_task_ws_status,priority:2"`

	TaskNo       string     `gorm:"type:varchar(64);not null;uniqueIndex:uk_import_task_no"`
	FileName     string     `gorm:"type:varchar(255);not null"`
	SourceType   string     `gorm:"type:varchar(32);not null;default:'excel'"`
	Status       string     `gorm:"type:varchar(32);not null;default:'pending';index:idx_import_task_ws_status,priority:3"`
	TotalRows    int        `gorm:"not null;default:0"`
	SuccessRows  int        `gorm:"not null;default:0"`
	FailedRows   int        `gorm:"not null;default:0"`
	SkippedRows  int        `gorm:"not null;default:0"`
	ErrorMessage string     `gorm:"type:text"`
	OperatorID   string     `gorm:"type:varchar(64);not null"`
	FinishedAt   *time.Time `gorm:"type:datetime(3)"`

	// 调研导入预览与冲突提交凭据列
	FileSHA256           string         `gorm:"type:char(64);not null;default:''"`
	MappingVersion       int32          `gorm:"not null"`
	MappingJSON          datatypes.JSON `gorm:"type:json"`
	NormalizationVersion int32          `gorm:"not null"`
	PreviewTokenHash     string         `gorm:"type:char(64);not null;default:''"`
	ExpiresAt            *time.Time     `gorm:"type:datetime(6)"`
	ConflictCount        int32          `gorm:"not null;default:0"`
	ConfirmedBy          *string        `gorm:"type:varchar(64)"`
	CommittedAt          *time.Time     `gorm:"type:datetime(6)"`
	SummaryJSON          datatypes.JSON `gorm:"type:json"`
}

// TableName 返回物理表名 import_tasks。
func (ImportTask) TableName() string { return "import_tasks" }

// ImportRecord 统一导入行明细表（合并初筛原始行快照与调研预览冲突行）。
type ImportRecord struct {
	ID        uint64         `gorm:"primaryKey;autoIncrement;index:idx_impr_ws_mkt_task_id,priority:4"`
	CreatedAt time.Time      `gorm:"type:datetime(3);not null;autoCreateTime"`
	UpdatedAt time.Time      `gorm:"type:datetime(3);not null;autoUpdateTime"`
	DeletedAt gorm.DeletedAt `gorm:"type:datetime(3);index:idx_impr_deleted_at"`

	LegacySource *string `gorm:"type:varchar(32);uniqueIndex:uk_imp_rec_legacy,priority:1"`
	LegacyID     *uint64 `gorm:"uniqueIndex:uk_imp_rec_legacy,priority:2"`

	RecordKind  string `gorm:"type:varchar(32);not null;default:'screening';index:idx_impr_kind"`
	WorkspaceID uint64 `gorm:"not null;index:idx_import_rec_ws_task,priority:1;index:idx_impr_ws_mkt_task_id,priority:1"`
	Marketplace string `gorm:"type:varchar(16);not null;default:'US';index:idx_impr_ws_mkt_task_id,priority:2"`
	TaskID      uint64 `gorm:"not null;uniqueIndex:uk_task_row,priority:1;index:idx_import_rec_ws_task,priority:2;index:idx_impr_ws_mkt_task_id,priority:3"`
	RowNo       int    `gorm:"not null;uniqueIndex:uk_task_row,priority:2"`

	ASIN         string         `gorm:"type:varchar(32);index"`
	RawPayload   datatypes.JSON `gorm:"type:json"`
	Status       string         `gorm:"type:varchar(32);not null;default:'success';index"`
	ErrorMessage string         `gorm:"type:text"`

	// 调研预览与冲突明细字段
	EntityKey      string         `gorm:"type:varchar(1200);not null;default:''"`
	NormalizedJSON datatypes.JSON `gorm:"type:json"`
	BaseRevision   *uint64        `gorm:""`
	Action         string         `gorm:"type:varchar(16);not null;default:''"`
	IssuesJSON     datatypes.JSON `gorm:"type:json"`
	Resolution     *string        `gorm:"type:varchar(16)"`
}

// TableName 返回物理表名 import_records。
func (ImportRecord) TableName() string { return "import_records" }

// ExportTask 导出任务表
type ExportTask struct {
	BaseModel
	WorkspaceID  uint64         `gorm:"not null;index:idx_export_task_ws"`
	TaskNo       string         `gorm:"type:varchar(64);not null;uniqueIndex:uk_export_task_no"`
	FilterParams datatypes.JSON `gorm:"type:json"`
	Status       string         `gorm:"type:varchar(32);not null;default:'pending';index"`
	ExportedRows int            `gorm:"not null;default:0"`
	FilePath     string         `gorm:"type:varchar(512)"`
	ErrorMessage string         `gorm:"type:text"`
	OperatorID   string         `gorm:"type:varchar(64);not null"`
	FinishedAt   *time.Time
}

// TableName 返回物理表名 export_tasks。
func (ExportTask) TableName() string { return "export_tasks" }

// ---------------------------------------------------------------------------
// 3. 商品客观档案与月度指标域
// ---------------------------------------------------------------------------

// Product 商品客观档案主表（合并初筛客观列与调研商品事实，保留原 screening_items.id 与独立调研列）。
type Product struct {
	ID        uint64         `gorm:"primaryKey;autoIncrement;index:idx_prod_ws_updated,priority:3"`
	CreatedAt time.Time      `gorm:"type:datetime(3);not null;autoCreateTime"`
	UpdatedAt time.Time      `gorm:"type:datetime(3);not null;autoUpdateTime;index:idx_prod_ws_updated,priority:2"`
	DeletedAt gorm.DeletedAt `gorm:"type:datetime(3);index:idx_prod_deleted_at"`

	WorkspaceID uint64 `gorm:"not null;uniqueIndex:uk_prod_ws_mkt_asin,priority:1;index:idx_prod_ws_parent,priority:1;index:idx_prod_ws_updated,priority:1;index:idx_prod_ws_in_screening,priority:1"`
	Marketplace string `gorm:"type:varchar(16);not null;default:'US';uniqueIndex:uk_prod_ws_mkt_asin,priority:2;index:idx_prod_ws_in_screening,priority:2"`
	ASIN        string `gorm:"type:varchar(32);not null;uniqueIndex:uk_prod_ws_mkt_asin,priority:3"`

	InScreening             bool    `gorm:"not null;index:idx_prod_ws_in_screening,priority:3"`
	HasResearchFact         bool    `gorm:"not null"`
	LegacyResearchProductID *uint64 `gorm:"uniqueIndex:uk_prod_legacy_research_id"`

	// 初筛客观商品属性
	ParentASIN        string         `gorm:"type:varchar(32);not null;default:'';index:idx_prod_ws_parent,priority:2"`
	IsParent          bool           `gorm:"not null;default:false;index"`
	ChildCount        int            `gorm:"not null;default:0"`
	TitleZh           string         `gorm:"type:varchar(512);not null;default:''"`
	TitleEn           string         `gorm:"type:varchar(512);not null;default:''"`
	Brand             string         `gorm:"type:varchar(128);not null;default:'';index"`
	BrandCategory     string         `gorm:"type:varchar(64);not null;default:'';index"`
	CategoryPath      string         `gorm:"type:varchar(512);not null;default:''"`
	CategoryZh        string         `gorm:"type:varchar(255);not null;default:''"`
	ImageURL          string         `gorm:"type:varchar(512);not null;default:''"`
	ListingPeriod     string         `gorm:"type:varchar(64);not null;default:''"`
	LatestPrice       float64        `gorm:"type:decimal(12,2);not null;default:0"`
	Currency          string         `gorm:"type:varchar(16);not null;default:'USD'"`
	LatestSales       int            `gorm:"not null;default:0"`
	ChildSales        *int           `gorm:""`
	Rating            float64        `gorm:"type:decimal(4,2);not null;default:0"`
	ReviewCount       int            `gorm:"not null;default:0"`
	ItemDimensions    string         `gorm:"type:varchar(128);not null;default:''"`
	PackageDimensions string         `gorm:"type:varchar(128);not null;default:''"`
	NetWeightGrams    float64        `gorm:"type:decimal(10,2);not null;default:0"`
	GrossWeightGrams  float64        `gorm:"type:decimal(10,2);not null;default:0"`
	LastImportTaskID  *uint64        `gorm:"index"`
	SourceData        datatypes.JSON `gorm:"type:json"`
	SourceFamilyRank  int            `gorm:"not null;default:0"`
	ProfitSourceData  datatypes.JSON `gorm:"type:json"`

	// 可选结构化变体与客观性价比扩展列（跨调研共享，可空）
	ColorName           *string  `gorm:"type:varchar(64)"`
	SizeSpec            *string  `gorm:"type:varchar(128)"`
	Material            *string  `gorm:"type:varchar(128)"`
	PackQty             *int     `gorm:""`
	NetPriceUSD         *float64 `gorm:"type:decimal(10,2)"`
	FBAFeeMinor         *int64   `gorm:""`
	AllTrafficKeywords  *int32   `gorm:""`
	OrganicKeywords     *int32   `gorm:""`
	AdKeywords          *int32   `gorm:""`
	RecommendedKeywords *int32   `gorm:""`

	// 调研商品事实独立列（与初筛列隔离，不互相静默覆盖）
	ResearchParentASIN  *string        `gorm:"type:char(10);index:idx_products_research_parent"`
	ResearchTitle       *string        `gorm:"type:varchar(1024)"`
	ResearchCurrency    *string        `gorm:"type:char(3)"`
	PriceMinor          *int64         `gorm:""`
	PriceAsOf           *time.Time     `gorm:"type:datetime(6)"`
	Fulfillment         *string        `gorm:"type:varchar(16)"`
	LaunchDate          *time.Time     `gorm:"type:date"`
	RatingHundredths    *int16         `gorm:""`
	ResearchReviewCount *int64         `gorm:""`
	FactSource          *string        `gorm:"type:varchar(32)"`
	FactSourceAsOf      *time.Time     `gorm:"type:datetime(6)"`
	FactImportBatchID   *uint64        `gorm:""`
	FactRevision        uint64         `gorm:"not null;default:1"`
	FieldProvenance     datatypes.JSON `gorm:"type:json"`
	ResearchCreatedAt   *time.Time     `gorm:"type:datetime(6)"`
	ResearchUpdatedAt   *time.Time     `gorm:"type:datetime(6)"`
}

// TableName 返回物理表名 products。
func (Product) TableName() string { return "products" }

// ProductMonthlyMetric 商品多月份售价与销量事实表（初筛与调研共用，唯一键含 marketplace）。
type ProductMonthlyMetric struct {
	BaseModel
	WorkspaceID              uint64         `gorm:"not null;uniqueIndex:uk_pm_ws_mkt_asin_month,priority:1;index:idx_pm_ws_mkt_month,priority:1;index:idx_pm_ws_mkt_item_month,priority:1"`
	ItemID                   uint64         `gorm:"not null;index:idx_pm_item;index:idx_pm_ws_mkt_item_month,priority:3"`
	Marketplace              string         `gorm:"type:varchar(16);not null;default:'US';uniqueIndex:uk_pm_ws_mkt_asin_month,priority:2;index:idx_pm_ws_mkt_month,priority:2;index:idx_pm_ws_mkt_item_month,priority:2"`
	ASIN                     string         `gorm:"type:varchar(32);not null;uniqueIndex:uk_pm_ws_mkt_asin_month,priority:3"`
	ParentASIN               string         `gorm:"type:varchar(32);not null;default:'';index:idx_pm_parent_asin"`
	StatMonth                string         `gorm:"type:char(7);not null;uniqueIndex:uk_pm_ws_mkt_asin_month,priority:4;index:idx_pm_ws_mkt_month,priority:3;index:idx_pm_ws_mkt_item_month,priority:4"`
	SellingPrice             float64        `gorm:"type:decimal(12,2);not null;default:0"`
	Currency                 string         `gorm:"type:varchar(16);not null;default:'USD'"`
	MonthlySales             int            `gorm:"not null;default:0"`
	ChildSales               *int           `gorm:""`
	ChildSalesIsLowerBound   bool           `gorm:"not null;default:false"`
	ChildRevenueMinor        *int64         `gorm:""`
	ChildRevenueIsLowerBound bool           `gorm:"not null;default:false"`
	MonthlyRevenueMinor      *int64         `gorm:""`
	BSRRank                  *int           `gorm:""`
	BSRCategory              *string        `gorm:"type:varchar(512)"`
	SourceTaskID             *uint64        `gorm:"index:idx_pm_source_task_id"`
	Source                   string         `gorm:"type:varchar(32);not null;default:'screening'"`
	SourceAsOf               *time.Time     `gorm:"type:datetime(6)"`
	ImportBatchID            *uint64        `gorm:""`
	Revision                 uint64         `gorm:"not null;default:1"`
	FieldProvenance          datatypes.JSON `gorm:"type:json"`
}

// TableName 返回物理表名 product_monthly_metrics。
func (ProductMonthlyMetric) TableName() string { return "product_monthly_metrics" }

// ScreeningItemMonthlyMetric 为 ProductMonthlyMetric 的兼容类型别名（指向同一物理表 product_monthly_metrics）。
type ScreeningItemMonthlyMetric = ProductMonthlyMetric

// ScreeningItem 初筛只读投影 DTO（由 products INNER JOIN product_evaluations 组装，不注册为独立物理表）。
type ScreeningItem struct {
	HasResearch      bool           `gorm:"column:has_research"`
	ResearchStatus   string         `gorm:"column:research_status"`
	ResearchNote     string         `gorm:"column:note_summary"`
	ProfitSourceData datatypes.JSON `gorm:"column:profit_source_data"`
	SourceData       datatypes.JSON `gorm:"column:source_data"`
	SourceFamilyRank int            `gorm:"column:source_family_rank"`
	BaseModel
	WorkspaceID        uint64         `gorm:"column:workspace_id"`
	ASIN               string         `gorm:"column:asin"`
	ParentASIN         string         `gorm:"column:parent_asin"`
	IsParent           bool           `gorm:"column:is_parent"`
	ChildCount         int            `gorm:"column:child_count"`
	TitleZh            string         `gorm:"column:title_zh"`
	TitleEn            string         `gorm:"column:title_en"`
	Brand              string         `gorm:"column:brand"`
	BrandCategory      string         `gorm:"column:brand_category"`
	CategoryPath       string         `gorm:"column:category_path"`
	CategoryZh         string         `gorm:"column:category_zh"`
	ImageURL           string         `gorm:"column:image_url"`
	ListingPeriod      string         `gorm:"column:listing_period"`
	LatestPrice        float64        `gorm:"column:latest_price"`
	Currency           string         `gorm:"column:currency"`
	LatestSales        int            `gorm:"column:latest_sales"`
	ChildSales         *int           `gorm:"column:child_sales"`
	Rating             float64        `gorm:"column:rating"`
	ReviewCount        int            `gorm:"column:review_count"`
	ItemDimensions     string         `gorm:"column:item_dimensions"`
	PackageDimensions  string         `gorm:"column:package_dimensions"`
	NetWeightGrams     float64        `gorm:"column:net_weight_grams"`
	GrossWeightGrams   float64        `gorm:"column:gross_weight_grams"`
	MachineResult      string         `gorm:"column:machine_result"`
	MachineRuleVersion string         `gorm:"column:machine_rule_version"`
	MachineReasons     datatypes.JSON `gorm:"column:machine_reasons"`
	ManualStatus       string         `gorm:"column:manual_status"`
	ManualReason       *string        `gorm:"column:manual_reason"`
	ManualNote         string         `gorm:"column:manual_note"`
	ReviewedBy         string         `gorm:"column:reviewed_by"`
	ReviewedAt         *time.Time     `gorm:"column:reviewed_at"`
	ProfitCalcStatus   string         `gorm:"column:profit_calc_status"`
	LatestCalcID       *uint64        `gorm:"column:latest_calc_id"`
	ProfitMargin       *float64       `gorm:"column:profit_margin"`
	EstimatedProfit    *float64       `gorm:"column:estimated_profit"`
	LastImportTaskID   *uint64        `gorm:"column:last_import_task_id"`
}

// ToProductAndEvaluation 将初筛组合投影拆分为可写入的 Product 与 ProductEvaluation 实体。
func (s ScreeningItem) ToProductAndEvaluation() (Product, ProductEvaluation) {
	p := Product{
		ID:                s.ID,
		CreatedAt:         s.CreatedAt,
		UpdatedAt:         s.UpdatedAt,
		DeletedAt:         s.DeletedAt,
		WorkspaceID:       s.WorkspaceID,
		Marketplace:       "US",
		ASIN:              s.ASIN,
		InScreening:       true,
		ParentASIN:        s.ParentASIN,
		IsParent:          s.IsParent,
		ChildCount:        s.ChildCount,
		TitleZh:           s.TitleZh,
		TitleEn:           s.TitleEn,
		Brand:             s.Brand,
		BrandCategory:     s.BrandCategory,
		CategoryPath:      s.CategoryPath,
		CategoryZh:        s.CategoryZh,
		ImageURL:          s.ImageURL,
		ListingPeriod:     s.ListingPeriod,
		LatestPrice:       s.LatestPrice,
		Currency:          s.Currency,
		LatestSales:       s.LatestSales,
		ChildSales:        s.ChildSales,
		Rating:            s.Rating,
		ReviewCount:       s.ReviewCount,
		ItemDimensions:    s.ItemDimensions,
		PackageDimensions: s.PackageDimensions,
		NetWeightGrams:    s.NetWeightGrams,
		GrossWeightGrams:  s.GrossWeightGrams,
		LastImportTaskID:  s.LastImportTaskID,
		SourceData:        s.SourceData,
		SourceFamilyRank:  s.SourceFamilyRank,
		ProfitSourceData:  s.ProfitSourceData,
	}
	if p.Currency == "" {
		p.Currency = "USD"
	}
	e := ProductEvaluation{
		ID:                 s.ID,
		CreatedAt:          s.CreatedAt,
		UpdatedAt:          s.UpdatedAt,
		DeletedAt:          s.DeletedAt,
		WorkspaceID:        s.WorkspaceID,
		Marketplace:        "US",
		ProductID:          s.ID,
		ASIN:               s.ASIN,
		InScreening:        true,
		MachineResult:      s.MachineResult,
		MachineRuleVersion: s.MachineRuleVersion,
		MachineReasons:     s.MachineReasons,
		ManualStatus:       s.ManualStatus,
		ManualReason:       s.ManualReason,
		ManualNote:         s.ManualNote,
		ReviewedBy:         s.ReviewedBy,
		ReviewedAt:         s.ReviewedAt,
		ProfitCalcStatus:   s.ProfitCalcStatus,
		LatestCalcID:       s.LatestCalcID,
		ProfitMargin:       s.ProfitMargin,
		EstimatedProfit:    s.EstimatedProfit,
		ResearchStatus:     "pending",
		ResearchVersion:    1,
	}
	if e.MachineResult == "" {
		e.MachineResult = "pending"
	}
	if e.ManualStatus == "" {
		e.ManualStatus = "pending"
	}
	if e.ProfitCalcStatus == "" {
		e.ProfitCalcStatus = "pending"
	}
	return p, e
}

// ---------------------------------------------------------------------------
// 4. 利润测算域（合并初筛版本化测算与调研多方案成本测算，按 calc_kind 隔离）
// ---------------------------------------------------------------------------

// ProfitCalculation 统一利润与成本测算记录表。
type ProfitCalculation struct {
	ID        uint64         `gorm:"primaryKey;autoIncrement"`
	CreatedAt time.Time      `gorm:"type:datetime(6);not null;autoCreateTime"`
	UpdatedAt time.Time      `gorm:"type:datetime(6);not null;autoUpdateTime"`
	DeletedAt gorm.DeletedAt `gorm:"type:datetime(3);index:idx_profit_deleted_at"`

	LegacySource     *string `gorm:"type:varchar(32);uniqueIndex:uk_profit_legacy,priority:1"`
	LegacyID         *uint64 `gorm:"uniqueIndex:uk_profit_legacy,priority:2"`
	CostPlanPublicID *uint64 `gorm:"uniqueIndex:uk_profit_cost_plan_public_id"`

	CalcKind     string `gorm:"type:varchar(32);not null;default:'screening';index:idx_profit_ws_kind_item,priority:2;index:idx_profit_ws_kind_active_item_ver,priority:2"`
	WorkspaceID  uint64 `gorm:"not null;index:idx_profit_ws_kind_item,priority:1;index:idx_profit_ws_mkt_eval,priority:1;index:idx_profit_ws_kind_active_item_ver,priority:1"`
	Marketplace  string `gorm:"type:varchar(16);not null;default:'US';index:idx_profit_ws_mkt_eval,priority:2"`
	ItemID       uint64 `gorm:"not null;default:0;index:idx_profit_ws_kind_item,priority:3;index:idx_profit_ws_kind_active_item_ver,priority:4"`
	EvaluationID uint64 `gorm:"default:null;index:idx_profit_ws_mkt_eval,priority:3"`
	// Only post-cutover screening rows occupy a slot. Legacy versions never do.
	ScreeningSlot *uint64 `gorm:"uniqueIndex:uk_screening_slot;check:chk_screening_slot,screening_slot IS NULL OR (calc_kind='screening' AND evaluation_id IS NOT NULL AND screening_slot=evaluation_id AND research_id IS NULL)"`
	ResearchID    *uint64 `gorm:"index:idx_plan_research;index:idx_plan_group,priority:1"`
	TargetGroupID *uint64 `gorm:"index:idx_plan_group,priority:2"`
	ASIN          string  `gorm:"type:varchar(32);not null;default:'';index"`

	// 初筛版本化利润测算字段（profit_margin 为比例，如 0.2530）
	Version         int            `gorm:"not null;default:1;index:idx_profit_ws_kind_active_item_ver,priority:5"`
	IsActive        bool           `gorm:"not null;index:idx_profit_ws_kind_active_item_ver,priority:3"`
	RefStatMonth    string         `gorm:"type:char(7);not null;default:''"`
	SellingPrice    float64        `gorm:"type:decimal(12,2);not null;default:0"`
	PurchaseCost    float64        `gorm:"type:decimal(12,2);not null;default:0"`
	FirstLegFreight float64        `gorm:"type:decimal(12,2);not null;default:0"`
	ReferralFee     float64        `gorm:"type:decimal(12,2);not null;default:0"`
	FulfillmentFee  float64        `gorm:"type:decimal(12,2);not null;default:0"`
	AdsAndOtherCost float64        `gorm:"type:decimal(12,2);not null;default:0"`
	ProfitMargin    float64        `gorm:"type:decimal(8,4);not null;default:0"`
	EstimatedProfit float64        `gorm:"type:decimal(12,2);not null;default:0"`
	Currency        string         `gorm:"type:varchar(16);not null;default:'USD'"`
	CalculatedBy    string         `gorm:"type:varchar(64);not null;default:''"`
	SourceData      datatypes.JSON `gorm:"type:json"`

	// 调研多方案 FBA/头程成本测算字段（net_margin_pct 为百分数，如 25.30）
	SortOrder    int32          `gorm:"not null;index:idx_profit_ws_mkt_eval,priority:4"`
	PlanName     string         `gorm:"type:varchar(128);not null;default:''"`
	SellPriceUSD float64        `gorm:"type:decimal(10,2);not null;default:0"`
	NetProfitUSD float64        `gorm:"type:decimal(10,2);not null;default:0"`
	NetMarginPct float64        `gorm:"type:decimal(8,2);not null;default:0"`
	RoiPct       float64        `gorm:"type:decimal(8,2);not null;default:0"`
	FbaSizeTier  string         `gorm:"type:varchar(64);not null;default:''"`
	InputJSON    datatypes.JSON `gorm:"type:json"`
	ComputedJSON datatypes.JSON `gorm:"type:json"`
}

// TableName 返回物理表名 profit_calculations。
func (ProfitCalculation) TableName() string { return "profit_calculations" }

// ---------------------------------------------------------------------------
// 5. 规则配置与后台任务域（系统支撑表，完整保留）
// ---------------------------------------------------------------------------

// ScreeningConfig 规则策略与利润模板配置表
type ScreeningConfig struct {
	BaseModel
	WorkspaceID uint64         `gorm:"not null;uniqueIndex:uk_cfg_ws_kind_ver;index:idx_cfg_ws_kind_active"`
	Kind        string         `gorm:"type:varchar(32);not null;uniqueIndex:uk_cfg_ws_kind_ver;index:idx_cfg_ws_kind_active"`
	Version     int            `gorm:"not null;uniqueIndex:uk_cfg_ws_kind_ver"`
	Name        string         `gorm:"type:varchar(128);not null"`
	Config      datatypes.JSON `gorm:"type:json;not null"`
	ConfigHash  string         `gorm:"type:char(64);not null"`
	Active      bool           `gorm:"not null;default:false;index:idx_cfg_ws_kind_active"`
	CreatedBy   string         `gorm:"type:varchar(64);not null"`
}

// TableName 返回物理表名 screening_configs。
func (ScreeningConfig) TableName() string { return "screening_configs" }

// ScreeningJob 统一后台任务与批量复核批次表
type ScreeningJob struct {
	BaseModel
	WorkspaceID    uint64         `gorm:"not null;index:idx_sjob_ws_kind_state"`
	Kind           string         `gorm:"type:varchar(32);not null;index:idx_sjob_ws_kind_state;index:idx_sjob_state_kind,priority:2"`
	State          string         `gorm:"type:varchar(32);not null;default:'queued';index:idx_sjob_ws_kind_state;index:idx_sjob_state_kind,priority:1"`
	IdempotencyKey string         `gorm:"type:varchar(200);not null;default:'';index"`
	Payload        datatypes.JSON `gorm:"type:json;not null"`
	Result         datatypes.JSON `gorm:"type:json"`
	UndoResult     datatypes.JSON `gorm:"type:json"`
	ErrorMessage   string         `gorm:"type:text"`
	Progress       int            `gorm:"not null;default:0"`
	Attempts       int            `gorm:"not null;default:0"`
	ExpiresAt      *time.Time     `gorm:"index"`
	CreatedBy      string         `gorm:"type:varchar(64);not null"`
}

// TableName 返回物理表名 screening_jobs。
func (ScreeningJob) TableName() string { return "screening_jobs" }

// AllModels 返回当前业务表模型。
func AllModels() []any {
	base := []any{
		&Workspace{},
		&WorkspaceMember{},
		&ImportTask{},
		&ImportRecord{},
		&ExportTask{},
		&Product{},
		&ProductMonthlyMetric{},
		&ProfitCalculation{},
		&ScreeningConfig{},
		&ScreeningJob{},
	}
	return append(base, EvaluationModels()...)
}
