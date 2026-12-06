package migrationv2

import (
	"time"

	"gorm.io/datatypes"
	"gorm.io/gorm"
	"seller-ops/backend/internal/model"
)

// TargetTableCount 定义隔离验证候选目标表总数（15 张核心域表 + 2 张系统支撑表）。
const TargetTableCount = 17

// ProductV2 目标商品客观档案主表（合并 screening_items 客观列与 research_products，保留原 screening_items.id）。
type ProductV2 struct {
	ID        uint64         `gorm:"primaryKey;autoIncrement;index:idx_prod_ws_updated,priority:3"`
	CreatedAt time.Time      `gorm:"type:datetime(3);not null;autoCreateTime:false"`
	UpdatedAt time.Time      `gorm:"type:datetime(3);not null;autoUpdateTime:false;index:idx_prod_ws_updated,priority:2"`
	DeletedAt gorm.DeletedAt `gorm:"type:datetime(3);index:idx_prod_deleted_at"`

	WorkspaceID uint64 `gorm:"not null;uniqueIndex:uk_prod_ws_mkt_asin,priority:1;index:idx_prod_ws_parent,priority:1;index:idx_prod_ws_updated,priority:1;index:idx_prod_ws_in_screening,priority:1"`
	Marketplace string `gorm:"type:varchar(16);not null;default:'US';uniqueIndex:uk_prod_ws_mkt_asin,priority:2;index:idx_prod_ws_in_screening,priority:2"`
	ASIN        string `gorm:"type:varchar(32);not null;uniqueIndex:uk_prod_ws_mkt_asin,priority:3"`

	// 存在性隔离标记：严格区分“是否在初筛商品库”与“是否存在独立调研事实行（即使可空字段全为 NULL）”。
	InScreening     bool `gorm:"not null;index:idx_prod_ws_in_screening,priority:3"`
	HasResearchFact bool `gorm:"not null"`

	// 调研侧独立永久公开主键空间（兼容历史 research_products.id 与未来新增调研事实）。
	LegacyResearchProductID *uint64 `gorm:"uniqueIndex:uk_prod_legacy_research_id"`

	// 初筛客观商品属性（保持原精度与语义）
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

	// 可选结构化变体扩展列（默认 NULL，未知不填 0/1）
	ColorName   *string  `gorm:"type:varchar(64)"`
	SizeSpec    *string  `gorm:"type:varchar(64)"`
	PackQty     *int     `gorm:""`
	NetPriceUSD *float64 `gorm:"type:decimal(10,2)"`

	// 调研事实独立列（与初筛列完全隔离，避免同 ASIN 不同值互相覆盖）
	ResearchParentASIN  *string        `gorm:"type:char(10)"`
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

// TableName 返回目标物理表名 products。
func (ProductV2) TableName() string { return "products" }

// ProductMonthlyMetricV2 目标商品月度事实表（升级多站点唯一键，保留 item_id=0 兼容）。
type ProductMonthlyMetricV2 struct {
	ID                          uint64         `gorm:"primaryKey;autoIncrement"`
	CreatedAt                   time.Time      `gorm:"type:datetime(3);not null;autoCreateTime:false"`
	UpdatedAt                   time.Time      `gorm:"type:datetime(3);not null;autoUpdateTime:false"`
	DeletedAt                   gorm.DeletedAt `gorm:"type:datetime(3);index"`
	WorkspaceID                 uint64         `gorm:"not null;uniqueIndex:uk_pm_ws_mkt_asin_month,priority:1;index:idx_pm_ws_mkt_month,priority:1"`
	ItemID                      uint64         `gorm:"not null;index:idx_pm_item"`
	Marketplace                 string         `gorm:"type:varchar(16);not null;default:'US';uniqueIndex:uk_pm_ws_mkt_asin_month,priority:2;index:idx_pm_ws_mkt_month,priority:2"`
	ASIN                        string         `gorm:"type:varchar(32);not null;uniqueIndex:uk_pm_ws_mkt_asin_month,priority:3"`
	ParentASIN                  string         `gorm:"type:varchar(32);not null;default:'';index:idx_pm_parent_asin"`
	StatMonth                   string         `gorm:"type:char(7);not null;uniqueIndex:uk_pm_ws_mkt_asin_month,priority:4;index:idx_pm_ws_mkt_month,priority:3"`
	SellingPrice                float64        `gorm:"type:decimal(12,2);not null;default:0"`
	Currency                    string         `gorm:"type:varchar(16);not null;default:'USD'"`
	MonthlySales                int            `gorm:"not null;default:0"`
	ChildSales                  *int           `gorm:""`
	ChildRevenueMinor           *int64         `gorm:""`
	ChildSalesLowerBound        *int64         `gorm:""`
	ChildRevenueLowerBoundMinor *int64         `gorm:""`
	MonthlyRevenueMinor         *int64         `gorm:""`
	BSRRank                     *int           `gorm:""`
	BSRCategory                 *string        `gorm:"type:varchar(512)"`
	SourceTaskID                *uint64        `gorm:"index:idx_pm_source_task_id"`
	Source                      string         `gorm:"type:varchar(32);not null;default:'screening'"`
	SourceAsOf                  *time.Time     `gorm:"type:datetime(6)"`
	ImportBatchID               *uint64        `gorm:""`
	Revision                    uint64         `gorm:"not null;default:1"`
	FieldProvenance             datatypes.JSON `gorm:"type:json"`
}

// TableName 返回目标物理表名 product_monthly_metrics。
func (ProductMonthlyMetricV2) TableName() string { return "product_monthly_metrics" }

// ProductEvaluationV2 目标选品评估与调研主档（与 products 1:1 锚定，保留三条独立状态轴与永久公开调研 ID 空间）。
type ProductEvaluationV2 struct {
	ID        uint64         `gorm:"primaryKey;autoIncrement;index:idx_eval_ws_mkt_res_status,priority:5"`
	CreatedAt time.Time      `gorm:"type:datetime(3);not null;autoCreateTime:false"`
	UpdatedAt time.Time      `gorm:"type:datetime(3);not null;autoUpdateTime:false"`
	DeletedAt gorm.DeletedAt `gorm:"type:datetime(3);index:idx_eval_deleted_at"`

	WorkspaceID uint64 `gorm:"not null;uniqueIndex:uk_eval_ws_mkt_prod,priority:1;uniqueIndex:uk_eval_ws_mkt_asin,priority:1;index:idx_eval_ws_status,priority:1;index:idx_eval_ws_mkt_res_status,priority:1"`
	Marketplace string `gorm:"type:varchar(16);not null;default:'US';uniqueIndex:uk_eval_ws_mkt_prod,priority:2;uniqueIndex:uk_eval_ws_mkt_asin,priority:2;index:idx_eval_ws_mkt_res_status,priority:2"`
	ProductID   uint64 `gorm:"not null;uniqueIndex:uk_eval_ws_mkt_prod,priority:3"`
	ASIN        string `gorm:"type:varchar(32);not null;uniqueIndex:uk_eval_ws_mkt_asin,priority:3"`

	InScreening bool `gorm:"not null"`
	HasResearch bool `gorm:"not null;index:idx_eval_ws_mkt_res_status,priority:3"`

	// 调研侧永久公开 ID 空间：历史调研记录沿用原 research_records.id，未来新增调研记录从 MAX+1 顺序分配；研究 API 唯一使用该键，无模糊回退。
	ResearchPublicID *uint64 `gorm:"uniqueIndex:uk_eval_research_public_id"`

	// 轴 1：机筛权威状态
	MachineResult      string         `gorm:"type:varchar(32);not null;default:'pending';index:idx_eval_ws_status,priority:2"`
	MachineRuleVersion string         `gorm:"type:varchar(64);not null;default:''"`
	MachineReasons     datatypes.JSON `gorm:"type:json"`

	// 轴 2：人工复核权威状态
	ManualStatus string     `gorm:"type:varchar(32);not null;default:'pending';index:idx_eval_ws_status,priority:3"`
	ManualNote   string     `gorm:"type:varchar(512);not null;default:''"`
	ReviewedBy   string     `gorm:"type:varchar(64);not null;default:''"`
	ReviewedAt   *time.Time `gorm:"type:datetime(3)"`

	// 初筛利润同步缓存（避免列表 N+1 回查）
	ProfitCalcStatus string   `gorm:"type:varchar(32);not null;default:'pending';index"`
	LatestCalcID     *uint64  `gorm:"index"`
	ProfitMargin     *float64 `gorm:"type:decimal(8,4)"`
	EstimatedProfit  *float64 `gorm:"type:decimal(12,2)"`

	// 轴 3：深度调研权威状态与独立时间戳
	ResearchStatus    string     `gorm:"type:varchar(32);not null;default:'pending';index:idx_eval_ws_mkt_res_status,priority:4"`
	NoteTrend         string     `gorm:"type:text;not null"`
	NoteDiff          string     `gorm:"type:text;not null"`
	NoteSummary       string     `gorm:"type:text;not null"`
	ResearchVersion   uint64     `gorm:"not null;default:1"`
	ResearchUpdatedBy string     `gorm:"type:varchar(64);not null;default:''"`
	LastConcludedAt   *time.Time `gorm:"type:datetime(6)"`
	ResearchCreatedAt *time.Time `gorm:"type:datetime(6)"`
	ResearchUpdatedAt *time.Time `gorm:"type:datetime(6)"`
}

// TableName 返回目标物理表名 product_evaluations。
func (ProductEvaluationV2) TableName() string { return "product_evaluations" }

// ProductEvaluationLogV2 统一审计与命令幂等表（合并 screening_review_logs 与 research_logs，独立公开调研日志 ID 空间）。
type ProductEvaluationLogV2 struct {
	ID        uint64         `gorm:"primaryKey;autoIncrement;index:idx_eval_log_ws_mkt_eval_id,priority:4"`
	CreatedAt time.Time      `gorm:"type:datetime(6);not null;autoCreateTime:false"`
	UpdatedAt time.Time      `gorm:"type:datetime(6);not null;autoUpdateTime:false"`
	DeletedAt gorm.DeletedAt `gorm:"type:datetime(3);index:idx_eval_log_deleted_at"`

	LegacySource *string `gorm:"type:varchar(32);uniqueIndex:uk_eval_log_legacy,priority:1"`
	LegacyID     *uint64 `gorm:"uniqueIndex:uk_eval_log_legacy,priority:2"`

	// 调研命令日志永久公开 ID 空间（历史沿用 research_logs.id，未来新增从 MAX+1 分配，保障 logCursorPayload 游标永久连续）。
	ResearchLogPublicID *uint64 `gorm:"uniqueIndex:uk_eval_log_research_public_id"`

	LogScope     string `gorm:"type:varchar(32);not null;index:idx_eval_log_scope"` // screening_review / research_command
	WorkspaceID  uint64 `gorm:"not null;uniqueIndex:uk_eval_log_ws_mkt_eval_op,priority:1;index:idx_eval_log_ws_mkt_eval_id,priority:1;index:idx_eval_log_ws_prod,priority:1"`
	Marketplace  string `gorm:"type:varchar(16);not null;default:'US';uniqueIndex:uk_eval_log_ws_mkt_eval_op,priority:2;index:idx_eval_log_ws_mkt_eval_id,priority:2"`
	EvaluationID uint64 `gorm:"not null;uniqueIndex:uk_eval_log_ws_mkt_eval_op,priority:3;index:idx_eval_log_ws_mkt_eval_id,priority:3"`
	ProductID    uint64 `gorm:"not null;index:idx_eval_log_ws_prod,priority:2"`
	ASIN         string `gorm:"type:varchar(32);not null;index"`

	// 初筛人工复核侧字段
	BatchID    string `gorm:"type:varchar(64);not null;default:'';index"`
	ActionType string `gorm:"type:varchar(32);not null;default:''"`
	PrevStatus string `gorm:"type:varchar(32);not null;default:''"`
	NextStatus string `gorm:"type:varchar(32);not null;default:''"`
	Note       string `gorm:"type:varchar(512);not null;default:''"`
	OperatorID string `gorm:"type:varchar(64);not null;default:'';index"`

	// 调研命令幂等与审计凭据侧字段（OperationID 在复核行置 NULL，调研行非空保证幂等唯一）
	OperationID      *string        `gorm:"type:varchar(64);uniqueIndex:uk_eval_log_ws_mkt_eval_op,priority:4"`
	CommandType      string         `gorm:"type:varchar(64);not null;default:''"`
	RequestHash      string         `gorm:"type:char(64);not null;default:''"`
	ActorDisplayName string         `gorm:"type:varchar(128);not null;default:''"`
	BeforeJSON       datatypes.JSON `gorm:"type:json"`
	AfterJSON        datatypes.JSON `gorm:"type:json"`
	ResultJSON       datatypes.JSON `gorm:"type:json"`
	ResultVersion    uint64         `gorm:"not null;default:0"`
}

// TableName 返回目标物理表名 product_evaluation_logs。
func (ProductEvaluationLogV2) TableName() string { return "product_evaluation_logs" }

// ProductEvaluationCompetitorV2 轻量竞品关系表（原 research_competitors）。
type ProductEvaluationCompetitorV2 struct {
	ID             uint64    `gorm:"primaryKey;autoIncrement;index:idx_eval_comp_ws_mkt_eval_sort,priority:5"`
	WorkspaceID    uint64    `gorm:"not null;uniqueIndex:uk_eval_comp_ws_mkt_eval_asin,priority:1;index:idx_eval_comp_ws_mkt_eval_sort,priority:1"`
	Marketplace    string    `gorm:"type:varchar(16);not null;uniqueIndex:uk_eval_comp_ws_mkt_eval_asin,priority:2;index:idx_eval_comp_ws_mkt_eval_sort,priority:2"`
	EvaluationID   uint64    `gorm:"not null;uniqueIndex:uk_eval_comp_ws_mkt_eval_asin,priority:3;index:idx_eval_comp_ws_mkt_eval_sort,priority:3"`
	CompetitorASIN string    `gorm:"type:char(10);not null;uniqueIndex:uk_eval_comp_ws_mkt_eval_asin,priority:4"`
	Role           string    `gorm:"type:varchar(32);not null"`
	IsSelected     bool      `gorm:"not null"`
	SortOrder      int32     `gorm:"not null;index:idx_eval_comp_ws_mkt_eval_sort,priority:4"`
	CreatedAt      time.Time `gorm:"type:datetime(6);not null;autoCreateTime:false"`
	UpdatedAt      time.Time `gorm:"type:datetime(6);not null;autoUpdateTime:false"`
}

// TableName 返回目标物理表名 product_evaluation_competitors。
func (ProductEvaluationCompetitorV2) TableName() string { return "product_evaluation_competitors" }

// ProductEvaluationReviewV2 评论与人工洞察表（原 research_review_insights，保留三类 insight_type）。
type ProductEvaluationReviewV2 struct {
	ID               uint64     `gorm:"primaryKey;autoIncrement"`
	WorkspaceID      uint64     `gorm:"not null;index:idx_eval_rev_ws_mkt_eval,priority:1;index:idx_eval_rev_ws_asin_ext,priority:1"`
	Marketplace      string     `gorm:"type:varchar(16);not null;index:idx_eval_rev_ws_mkt_eval,priority:2;index:idx_eval_rev_ws_asin_ext,priority:2"`
	EvaluationID     uint64     `gorm:"not null;index:idx_eval_rev_ws_mkt_eval,priority:3;index:idx_eval_rev_ws_asin_ext,priority:3"`
	CompetitorASIN   string     `gorm:"column:competitor_asin;type:varchar(16);not null;default:'';index:idx_eval_rev_ws_asin_ext,priority:4"`
	InsightType      string     `gorm:"type:varchar(24);not null;index:idx_eval_rev_ws_mkt_eval,priority:4"` // review / pain_point / delight_point
	Tag              string     `gorm:"type:varchar(128);not null;default:''"`
	MentionCount     int32      `gorm:"not null;default:0"`
	MentionRatioPct  float64    `gorm:"type:decimal(6,2);not null;default:0"`
	SampleQuote      string     `gorm:"type:text;not null"`
	ActionAdvice     string     `gorm:"type:varchar(512);not null;default:''"`
	SortOrder        int32      `gorm:"not null"`
	ReviewTitle      string     `gorm:"type:varchar(512);not null;default:''"`
	Rating           *int16     `gorm:""`
	AuthorName       string     `gorm:"type:text;not null"`
	ReviewDate       string     `gorm:"type:varchar(64);not null;default:''"`
	VerifiedPurchase *bool      `gorm:""`
	HelpfulVotes     *int32     `gorm:""`
	ExternalReviewID string     `gorm:"type:varchar(64);not null;default:'';index:idx_eval_rev_ws_asin_ext,priority:5"`
	ReviewURL        string     `gorm:"type:varchar(1024);not null;default:''"`
	Source           string     `gorm:"type:varchar(32);not null;default:'manual'"`
	ObservedAt       *time.Time `gorm:"type:datetime(6)"`
	CreatedAt        time.Time  `gorm:"type:datetime(6);not null;autoCreateTime:false"`
	UpdatedAt        time.Time  `gorm:"type:datetime(6);not null;autoUpdateTime:false"`
}

// TableName 返回目标物理表名 product_evaluation_reviews。
func (ProductEvaluationReviewV2) TableName() string { return "product_evaluation_reviews" }

// ProductEvaluationKeywordV2 评估与关键词关联表（原 research_keyword_links）。
type ProductEvaluationKeywordV2 struct {
	ID             uint64     `gorm:"primaryKey;autoIncrement;index:idx_eval_kwl_ws_mkt_eval_rank,priority:5"`
	WorkspaceID    uint64     `gorm:"not null;uniqueIndex:uk_eval_kwl_ws_mkt_eval_kw,priority:1;index:idx_eval_kwl_ws_mkt_eval_rank,priority:1"`
	Marketplace    string     `gorm:"type:varchar(16);not null;uniqueIndex:uk_eval_kwl_ws_mkt_eval_kw,priority:2;index:idx_eval_kwl_ws_mkt_eval_rank,priority:2"`
	EvaluationID   uint64     `gorm:"not null;uniqueIndex:uk_eval_kwl_ws_mkt_eval_kw,priority:3;index:idx_eval_kwl_ws_mkt_eval_rank,priority:3"`
	KeywordID      uint64     `gorm:"not null;uniqueIndex:uk_eval_kwl_ws_mkt_eval_kw,priority:4"`
	RankOrder      int32      `gorm:"not null;index:idx_eval_kwl_ws_mkt_eval_rank,priority:4"`
	TrafficShareBP *int32     `gorm:""`
	TrafficAsOf    *time.Time `gorm:"type:date"`
	IsVisible      bool       `gorm:"not null"`
	CreatedAt      time.Time  `gorm:"type:datetime(6);not null;autoCreateTime:false"`
	UpdatedAt      time.Time  `gorm:"type:datetime(6);not null;autoUpdateTime:false"`
}

// TableName 返回目标物理表名 product_evaluation_keywords。
func (ProductEvaluationKeywordV2) TableName() string { return "product_evaluation_keywords" }

// KeywordV2 独立共享关键词资产表（原 research_keywords，保留 utf8mb4_bin）。
type KeywordV2 struct {
	ID                uint64         `gorm:"primaryKey;autoIncrement;uniqueIndex:uk_kw_ws_mkt_id,priority:3"`
	WorkspaceID       uint64         `gorm:"not null;uniqueIndex:uk_kw_ws_mkt_norm,priority:1;uniqueIndex:uk_kw_ws_mkt_id,priority:1"`
	Marketplace       string         `gorm:"type:varchar(16);not null;uniqueIndex:uk_kw_ws_mkt_norm,priority:2;uniqueIndex:uk_kw_ws_mkt_id,priority:2"`
	Keyword           string         `gorm:"type:varchar(255);not null"`
	KeywordNormalized string         `gorm:"type:varchar(255) COLLATE utf8mb4_bin;not null;uniqueIndex:uk_kw_ws_mkt_norm,priority:3"`
	Source            string         `gorm:"type:varchar(32);not null"`
	SourceAsOf        *time.Time     `gorm:"type:datetime(6)"`
	ImportBatchID     *uint64        `gorm:""`
	Revision          uint64         `gorm:"not null;default:1"`
	FieldProvenance   datatypes.JSON `gorm:"type:json;not null"`
	CreatedAt         time.Time      `gorm:"type:datetime(6);not null;autoCreateTime:false"`
	UpdatedAt         time.Time      `gorm:"type:datetime(6);not null;autoUpdateTime:false"`
}

// TableName 返回目标物理表名 keywords。
func (KeywordV2) TableName() string { return "keywords" }

// KeywordMonthlyMetricV2 关键词月度趋势表（原 research_keyword_monthly_metrics）。
type KeywordMonthlyMetricV2 struct {
	ID              uint64         `gorm:"primaryKey;autoIncrement"`
	WorkspaceID     uint64         `gorm:"not null;uniqueIndex:uk_km_ws_mkt_kw_month,priority:1;index:idx_km_ws_mkt_month,priority:1"`
	Marketplace     string         `gorm:"type:varchar(16);not null;uniqueIndex:uk_km_ws_mkt_kw_month,priority:2;index:idx_km_ws_mkt_month,priority:2"`
	KeywordID       uint64         `gorm:"not null;uniqueIndex:uk_km_ws_mkt_kw_month,priority:3"`
	StatMonth       time.Time      `gorm:"type:date;not null;uniqueIndex:uk_km_ws_mkt_kw_month,priority:4;index:idx_km_ws_mkt_month,priority:3"`
	SearchVolume    *int64         `gorm:""`
	PurchaseVolume  *int64         `gorm:""`
	PurchaseRateBP  *int32         `gorm:""`
	ABARank         *int64         `gorm:""`
	Source          string         `gorm:"type:varchar(32);not null"`
	SourceAsOf      *time.Time     `gorm:"type:datetime(6)"`
	ImportBatchID   *uint64        `gorm:""`
	Revision        uint64         `gorm:"not null;default:1"`
	FieldProvenance datatypes.JSON `gorm:"type:json;not null"`
	CreatedAt       time.Time      `gorm:"type:datetime(6);not null;autoCreateTime:false"`
	UpdatedAt       time.Time      `gorm:"type:datetime(6);not null;autoUpdateTime:false"`
}

// TableName 返回目标物理表名 keyword_monthly_metrics。
func (KeywordMonthlyMetricV2) TableName() string { return "keyword_monthly_metrics" }

// ImportTaskV2 统一导入任务表（合并初筛 import_tasks 与调研 research_import_batches，独立调研批次公开 ID 空间）。
type ImportTaskV2 struct {
	ID        uint64         `gorm:"primaryKey;autoIncrement;index:idx_imp_ws_mkt_created,priority:4"`
	CreatedAt time.Time      `gorm:"type:datetime(6);not null;autoCreateTime:false;index:idx_imp_ws_mkt_created,priority:3"`
	UpdatedAt time.Time      `gorm:"type:datetime(6);not null;autoUpdateTime:false"`
	DeletedAt gorm.DeletedAt `gorm:"type:datetime(3);index:idx_imp_deleted_at"`

	LegacySource *string `gorm:"type:varchar(32);uniqueIndex:uk_imp_task_legacy,priority:1"`
	LegacyID     *uint64 `gorm:"uniqueIndex:uk_imp_task_legacy,priority:2"`

	// 调研导入批次永久公开 ID 空间（历史沿用 research_import_batches.id，未来新增从 MAX+1 分配）。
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

// TableName 返回目标物理表名 import_tasks。
func (ImportTaskV2) TableName() string { return "import_tasks" }

// ImportRecordV2 统一导入行明细表（合并初筛 import_records 与调研 research_import_rows）。
type ImportRecordV2 struct {
	ID        uint64         `gorm:"primaryKey;autoIncrement;index:idx_impr_ws_mkt_task_id,priority:4"`
	CreatedAt time.Time      `gorm:"type:datetime(3);not null;autoCreateTime:false"`
	UpdatedAt time.Time      `gorm:"type:datetime(3);not null;autoUpdateTime:false"`
	DeletedAt gorm.DeletedAt `gorm:"type:datetime(3);index:idx_impr_deleted_at"`

	LegacySource *string `gorm:"type:varchar(32);uniqueIndex:uk_imp_rec_legacy,priority:1"`
	LegacyID     *uint64 `gorm:"uniqueIndex:uk_imp_rec_legacy,priority:2"`

	RecordKind  string `gorm:"type:varchar(32);not null;default:'screening';index:idx_impr_kind"` // screening / research
	WorkspaceID uint64 `gorm:"not null;index:idx_import_rec_ws_task,priority:1;index:idx_impr_ws_mkt_task_id,priority:1"`
	Marketplace string `gorm:"type:varchar(16);not null;default:'US';index:idx_impr_ws_mkt_task_id,priority:2"`
	TaskID      uint64 `gorm:"not null;uniqueIndex:uk_task_row,priority:1;index:idx_import_rec_ws_task,priority:2;index:idx_impr_ws_mkt_task_id,priority:3"`
	RowNo       int    `gorm:"not null;uniqueIndex:uk_task_row,priority:2"`

	// 初筛原始行字段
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

// TableName 返回目标物理表名 import_records。
func (ImportRecordV2) TableName() string { return "import_records" }

// ProfitCalculationV2 统一利润与成本测算表（合并初筛 profit_calculations 与调研 research_cost_plans，公式/单位/公开 ID 空间严格隔离）。
type ProfitCalculationV2 struct {
	ID        uint64         `gorm:"primaryKey;autoIncrement"`
	CreatedAt time.Time      `gorm:"type:datetime(6);not null;autoCreateTime:false"`
	UpdatedAt time.Time      `gorm:"type:datetime(6);not null;autoUpdateTime:false"`
	DeletedAt gorm.DeletedAt `gorm:"type:datetime(3);index:idx_profit_deleted_at"`

	LegacySource *string `gorm:"type:varchar(32);uniqueIndex:uk_profit_legacy,priority:1"`
	LegacyID     *uint64 `gorm:"uniqueIndex:uk_profit_legacy,priority:2"`

	// 调研多方案成本永久公开 ID 空间（历史沿用 research_cost_plans.id，未来新增从 MAX+1 分配）。
	CostPlanPublicID *uint64 `gorm:"uniqueIndex:uk_profit_cost_plan_public_id"`

	CalcKind     string `gorm:"type:varchar(32);not null;default:'screening';index:idx_profit_ws_kind_item,priority:2"` // screening / research_cost_plan
	WorkspaceID  uint64 `gorm:"not null;index:idx_profit_ws_kind_item,priority:1;index:idx_profit_ws_mkt_eval,priority:1"`
	Marketplace  string `gorm:"type:varchar(16);not null;default:'US';index:idx_profit_ws_mkt_eval,priority:2"`
	ItemID       uint64 `gorm:"not null;default:0;index:idx_profit_ws_kind_item,priority:3"`
	EvaluationID uint64 `gorm:"not null;default:0;index:idx_profit_ws_mkt_eval,priority:3"`
	ASIN         string `gorm:"type:varchar(32);not null;default:'';index"`

	// 初筛版本化利润测算字段（profit_margin 为比例，如 0.2530）
	Version         int            `gorm:"not null;default:1"`
	IsActive        bool           `gorm:"not null"`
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

// TableName 返回目标物理表名 profit_calculations。
func (ProfitCalculationV2) TableName() string { return "profit_calculations" }

// AllTargetModels 返回全部 17 张候选目标表的 GORM 模型定义。
func AllTargetModels() []any {
	return []any{
		&model.Workspace{},
		&model.WorkspaceMember{},
		&ImportTaskV2{},
		&ImportRecordV2{},
		&model.ExportTask{},
		&ProductV2{},
		&ProductMonthlyMetricV2{},
		&ProductEvaluationV2{},
		&ProductEvaluationLogV2{},
		&ProductEvaluationCompetitorV2{},
		&ProductEvaluationReviewV2{},
		&ProductEvaluationKeywordV2{},
		&KeywordV2{},
		&KeywordMonthlyMetricV2{},
		&ProfitCalculationV2{},
		&model.ScreeningConfig{},
		&model.ScreeningJob{},
	}
}

// TargetTableNames 返回 17 张候选目标表名列表。
func TargetTableNames() []string {
	return []string{
		"workspaces",
		"workspace_members",
		"import_tasks",
		"import_records",
		"export_tasks",
		"products",
		"product_monthly_metrics",
		"product_evaluations",
		"product_evaluation_logs",
		"product_evaluation_competitors",
		"product_evaluation_reviews",
		"product_evaluation_keywords",
		"keywords",
		"keyword_monthly_metrics",
		"profit_calculations",
		"screening_configs",
		"screening_jobs",
	}
}
