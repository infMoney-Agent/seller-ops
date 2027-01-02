package model

import (
	"encoding/json"
	"time"

	"gorm.io/datatypes"
	"gorm.io/gorm"
)

// ---------------------------------------------------------------------------
// 6. 选品评估、竞品关系、评论洞察与共享词库域（7 张目标表）
// ---------------------------------------------------------------------------

// ProductEvaluation 选品评估与调研主档（与 products 1:1 锚定，保留三条独立权威状态轴与永久公开调研 ID 空间）。
type ProductEvaluation struct {
	LinkedRejectedAt       *time.Time
	LinkedRejectedBy       *string `gorm:"type:varchar(64)"`
	LinkedRejectionNote    *string `gorm:"type:text"`
	LinkedSourceResearchID *uint64 `gorm:"index:idx_linked_source"`

	ID        uint64         `gorm:"primaryKey;autoIncrement;index:idx_eval_ws_mkt_res_status,priority:5"`
	CreatedAt time.Time      `gorm:"type:datetime(3);not null;autoCreateTime"`
	UpdatedAt time.Time      `gorm:"type:datetime(3);not null;autoUpdateTime"`
	DeletedAt gorm.DeletedAt `gorm:"type:datetime(3);index:idx_eval_deleted_at"`

	WorkspaceID uint64 `gorm:"not null;uniqueIndex:uk_eval_ws_mkt_prod,priority:1;uniqueIndex:uk_eval_ws_mkt_asin,priority:1;index:idx_eval_ws_status,priority:1;index:idx_eval_ws_mkt_res_status,priority:1;index:idx_eval_ws_mkt_res_upd,priority:1"`
	Marketplace string `gorm:"type:varchar(16);not null;default:'US';uniqueIndex:uk_eval_ws_mkt_prod,priority:2;uniqueIndex:uk_eval_ws_mkt_asin,priority:2;index:idx_eval_ws_mkt_res_status,priority:2;index:idx_eval_ws_mkt_res_upd,priority:2"`
	ProductID   uint64 `gorm:"not null;uniqueIndex:uk_eval_ws_mkt_prod,priority:3"`
	ASIN        string `gorm:"type:varchar(32);not null;uniqueIndex:uk_eval_ws_mkt_asin,priority:3"`

	InScreening      bool    `gorm:"not null"`
	HasResearch      bool    `gorm:"not null;index:idx_eval_ws_mkt_res_status,priority:3;index:idx_eval_ws_mkt_res_upd,priority:3"`
	ResearchPublicID *uint64 `gorm:"uniqueIndex:uk_eval_research_public_id;index:idx_eval_ws_mkt_res_upd,priority:5"`

	// 轴 1：机筛权威状态
	MachineResult      string         `gorm:"type:varchar(32);not null;default:'pending';index:idx_eval_ws_status,priority:2"`
	MachineRuleVersion string         `gorm:"type:varchar(64);not null;default:''"`
	MachineReasons     datatypes.JSON `gorm:"type:json"`

	// 轴 2：人工复核权威状态
	ManualStatus string     `gorm:"type:varchar(32);not null;default:'pending';index:idx_eval_ws_status,priority:3"`
	ManualReason *string    `gorm:"type:varchar(255)"` // NULL 表示旧记录，空串表示已明确清空原因。
	ManualNote   string     `gorm:"type:text;not null;default:('')"`
	ReviewedBy   string     `gorm:"type:varchar(64);not null;default:''"`
	ReviewedAt   *time.Time `gorm:"type:datetime(3)"`

	// 初筛利润同步缓存
	ProfitCalcStatus string   `gorm:"type:varchar(32);not null;default:'pending';index"`
	LatestCalcID     *uint64  `gorm:"index"`
	ProfitMargin     *float64 `gorm:"type:decimal(8,4)"`
	EstimatedProfit  *float64 `gorm:"type:decimal(12,2)"`

	// 轴 3：深度调研权威状态与独立时间戳
	ResearchStatus                string     `gorm:"type:varchar(32);not null;default:'pending';index:idx_eval_ws_mkt_res_status,priority:4"`
	NoteTrend                     string     `gorm:"type:text;not null"`
	NoteDiff                      string     `gorm:"type:text;not null"`
	NoteSummary                   string     `gorm:"type:text;not null"`
	TargetSelected                bool       `gorm:"not null;default:true"`
	TargetValuePriceOverrideMinor *int64     `gorm:""`
	ResearchVersion               uint64     `gorm:"not null;default:1"`
	ResearchUpdatedBy             string     `gorm:"type:varchar(64);not null;default:''"`
	LastConcludedAt               *time.Time `gorm:"type:datetime(6)"`
	ResearchCreatedAt             *time.Time `gorm:"type:datetime(6)"`
	ResearchUpdatedAt             *time.Time `gorm:"type:datetime(6);index:idx_eval_ws_mkt_res_upd,priority:4"`
}

// TableName 返回物理表名 product_evaluations。
func (ProductEvaluation) TableName() string { return "product_evaluations" }

// ProductEvaluationLog 统一审计与命令幂等凭据表（合并初筛复核日志与调研命令日志）。
type ProductEvaluationLog struct {
	ID        uint64         `gorm:"primaryKey;autoIncrement;index:idx_eval_log_ws_mkt_eval_id,priority:4"`
	CreatedAt time.Time      `gorm:"type:datetime(6);not null;autoCreateTime"`
	UpdatedAt time.Time      `gorm:"type:datetime(6);not null;autoUpdateTime"`
	DeletedAt gorm.DeletedAt `gorm:"type:datetime(3);index:idx_eval_log_deleted_at"`

	LegacySource        *string `gorm:"type:varchar(32);uniqueIndex:uk_eval_log_legacy,priority:1"`
	LegacyID            *uint64 `gorm:"uniqueIndex:uk_eval_log_legacy,priority:2"`
	ResearchLogPublicID *uint64 `gorm:"uniqueIndex:uk_eval_log_research_public_id"`

	LogScope     string  `gorm:"type:varchar(32);not null;index:idx_eval_log_scope"`
	WorkspaceID  uint64  `gorm:"not null;uniqueIndex:uk_eval_log_ws_mkt_eval_op,priority:1;index:idx_eval_log_ws_mkt_eval_id,priority:1;index:idx_eval_log_ws_prod,priority:1"`
	Marketplace  string  `gorm:"type:varchar(16);not null;default:'US';uniqueIndex:uk_eval_log_ws_mkt_eval_op,priority:2;index:idx_eval_log_ws_mkt_eval_id,priority:2"`
	ResearchID   *uint64 `gorm:"uniqueIndex:uk_log_research_op,priority:1;index:idx_log_research"`
	EvaluationID uint64  `gorm:"default:null;uniqueIndex:uk_eval_log_ws_mkt_eval_op,priority:3;index:idx_eval_log_ws_mkt_eval_id,priority:3"`
	ProductID    uint64  `gorm:"not null;index:idx_eval_log_ws_prod,priority:2"`
	ASIN         string  `gorm:"type:varchar(32);not null;index"`

	// 初筛复核流水列
	BatchID    string `gorm:"type:varchar(64);not null;default:'';index"`
	ActionType string `gorm:"type:varchar(32);not null;default:''"`
	PrevStatus string `gorm:"type:varchar(32);not null;default:''"`
	NextStatus string `gorm:"type:varchar(32);not null;default:''"`
	Note       string `gorm:"type:text;not null;default:('')"`
	OperatorID string `gorm:"type:varchar(64);not null;default:'';index"`

	// 调研命令幂等与审计凭据列
	OperationID      *string        `gorm:"uniqueIndex:uk_log_research_op,priority:2;type:varchar(64);uniqueIndex:uk_eval_log_ws_mkt_eval_op,priority:4"`
	CommandType      string         `gorm:"type:varchar(64);not null;default:''"`
	RequestHash      string         `gorm:"type:char(64);not null;default:''"`
	ActorDisplayName string         `gorm:"type:varchar(128);not null;default:''"`
	BeforeJSON       datatypes.JSON `gorm:"type:json"`
	AfterJSON        datatypes.JSON `gorm:"type:json"`
	ResultJSON       datatypes.JSON `gorm:"type:json"`
	ResultVersion    uint64         `gorm:"not null;default:0"`
}

// TableName 返回物理表名 product_evaluation_logs。
func (ProductEvaluationLog) TableName() string { return "product_evaluation_logs" }

// ProductEvaluationCompetitor 轻量对标竞品关系表（IsSelected 不设 default 避免吞显式 false）。
type ProductEvaluationCompetitor struct {
	ID             uint64 `gorm:"primaryKey;autoIncrement;index:idx_eval_comp_ws_mkt_eval_sort,priority:5"`
	WorkspaceID    uint64 `gorm:"not null;uniqueIndex:uk_eval_comp_ws_mkt_eval_asin,priority:1;index:idx_eval_comp_ws_mkt_eval_sort,priority:1"`
	Marketplace    string `gorm:"type:varchar(16);not null;uniqueIndex:uk_eval_comp_ws_mkt_eval_asin,priority:2;index:idx_eval_comp_ws_mkt_eval_sort,priority:2"`
	EvaluationID   uint64 `gorm:"not null;uniqueIndex:uk_eval_comp_ws_mkt_eval_asin,priority:3;index:idx_eval_comp_ws_mkt_eval_sort,priority:3"`
	CompetitorASIN string `gorm:"type:char(10);not null;uniqueIndex:uk_eval_comp_ws_mkt_eval_asin,priority:4"`
	Role           string `gorm:"type:varchar(32);not null"`
	IsSelected     bool   `gorm:"not null"`
	SortOrder      int32  `gorm:"not null;index:idx_eval_comp_ws_mkt_eval_sort,priority:4"`
	// 仅保留调研上下文主观覆盖售价；商品客观性价比属性（规格/材质/包装数/销量/FBA费/变体数/流量词数）统一归属 products 事实表。
	ValuePriceOverrideMinor *int64    `gorm:""`
	CreatedAt               time.Time `gorm:"type:datetime(6);not null;autoCreateTime"`
	UpdatedAt               time.Time `gorm:"type:datetime(6);not null;autoUpdateTime"`
}

// TableName 返回物理表名 product_evaluation_competitors。
func (ProductEvaluationCompetitor) TableName() string { return "product_evaluation_competitors" }

// ProductEvaluationReview 评论与人工洞察表（保留 review/pain_point/delight_point 三类及采集元数据）。
type ProductEvaluationReview struct {
	ID               uint64     `gorm:"primaryKey;autoIncrement"`
	WorkspaceID      uint64     `gorm:"not null;index:idx_review_type,priority:1;index:idx_review_external,priority:1"`
	Marketplace      string     `gorm:"type:varchar(16);not null;index:idx_review_type,priority:2;index:idx_review_external,priority:2"`
	ResearchID       uint64     `gorm:"not null;index:idx_review_type,priority:3;index:idx_review_external,priority:3"`
	CompetitorASIN   string     `gorm:"column:competitor_asin;type:varchar(16);not null;default:'';index:idx_review_external,priority:4"`
	InsightType      string     `gorm:"type:varchar(24);not null;index:idx_review_type,priority:4"`
	Tag              string     `gorm:"type:varchar(128);not null;default:''"`
	MentionCount     int32      `gorm:"not null;default:0"`
	MentionRatioPct  float64    `gorm:"type:decimal(6,2);not null;default:0"`
	SampleQuote      string     `gorm:"type:text;not null"`
	SampleQuoteZh    string     `gorm:"type:text"`
	ActionAdvice     string     `gorm:"type:varchar(512);not null;default:''"`
	SortOrder        int32      `gorm:"not null"`
	ReviewTitle      string     `gorm:"type:varchar(512);not null;default:''"`
	ReviewTitleZh    string     `gorm:"type:varchar(512);not null;default:''"`
	Rating           *int16     `gorm:""`
	AuthorName       string     `gorm:"type:text;not null"`
	ReviewDate       string     `gorm:"type:varchar(64);not null;default:''"`
	VerifiedPurchase *bool      `gorm:""`
	HelpfulVotes     *int32     `gorm:""`
	ExternalReviewID string     `gorm:"type:varchar(64);not null;default:'';index:idx_review_external,priority:5"`
	ReviewURL        string     `gorm:"type:varchar(1024);not null;default:''"`
	Source           string     `gorm:"type:varchar(32);not null;default:'manual'"`
	ObservedAt       *time.Time `gorm:"type:datetime(6)"`
	CreatedAt        time.Time  `gorm:"type:datetime(6);not null;autoCreateTime"`
	UpdatedAt        time.Time  `gorm:"type:datetime(6);not null;autoUpdateTime"`
}

// TableName 返回物理表名 product_evaluation_reviews。
func (ProductEvaluationReview) TableName() string { return "product_evaluation_reviews" }

// ProductEvaluationReviewAnalysis 调研评论 AI 分析报告与请求状态表。
type ProductEvaluationReviewAnalysis struct {
	ID                  uint64         `gorm:"primaryKey;autoIncrement;index:idx_analysis_latest,priority:7"`
	WorkspaceID         uint64         `gorm:"not null;uniqueIndex:uk_analysis_request,priority:1;index:idx_analysis_latest,priority:1"`
	Marketplace         string         `gorm:"type:varchar(16);not null;uniqueIndex:uk_analysis_request,priority:2;index:idx_analysis_latest,priority:2"`
	ResearchID          uint64         `gorm:"not null;uniqueIndex:uk_analysis_request,priority:3;index:idx_analysis_latest,priority:3"`
	ASIN                string         `gorm:"type:varchar(32);not null;index:idx_analysis_latest,priority:4"`
	RequestID           string         `gorm:"type:varchar(64);not null;uniqueIndex:uk_analysis_request,priority:4"`
	Status              string         `gorm:"type:varchar(24);not null;default:'running';index:idx_analysis_latest,priority:5"`
	ActiveDedupeKey     *string        `gorm:"type:varchar(64);uniqueIndex:uk_eval_ra_active_dedupe"`
	FilterJSON          datatypes.JSON `gorm:"type:json;not null"`
	SampleFingerprint   string         `gorm:"type:char(64);not null;default:''"`
	TotalReviewCount    int32          `gorm:"not null;default:0"`
	EligibleReviewCount int32          `gorm:"not null;default:0"`
	AnalyzedReviewCount int32          `gorm:"not null;default:0"`
	ResultJSON          datatypes.JSON `gorm:"type:json"`
	ErrorMessage        string         `gorm:"type:varchar(512);not null;default:''"`
	Provider            string         `gorm:"type:varchar(32);not null;default:''"`
	Model               string         `gorm:"type:varchar(128);not null;default:''"`
	PromptTokens        *int32         `gorm:""`
	CompletionTokens    *int32         `gorm:""`
	CreatedBy           string         `gorm:"type:varchar(64);not null;default:''"`
	CreatedAt           time.Time      `gorm:"type:datetime(6);not null;autoCreateTime;index:idx_analysis_latest,priority:6"`
	UpdatedAt           time.Time      `gorm:"type:datetime(6);not null;autoUpdateTime"`
}

// TableName 返回物理表名 product_evaluation_review_analyses。
func (ProductEvaluationReviewAnalysis) TableName() string {
	return "product_evaluation_review_analyses"
}

// ProductEvaluationReviewAnalysisAdoption 评论 AI 分析候选项采纳关联表（人工删除洞察后仍保留防重复采纳凭据）。
type ProductEvaluationReviewAnalysisAdoption struct {
	ID          uint64    `gorm:"primaryKey;autoIncrement"`
	WorkspaceID uint64    `gorm:"not null;index:idx_adoption_analysis,priority:1"`
	Marketplace string    `gorm:"type:varchar(16);not null;index:idx_adoption_analysis,priority:2"`
	ResearchID  uint64    `gorm:"not null;index:idx_adoption_analysis,priority:3"`
	AnalysisID  uint64    `gorm:"not null;uniqueIndex:uk_eval_raa_analysis_cand,priority:1;index:idx_adoption_analysis,priority:4"`
	CandidateID string    `gorm:"type:varchar(64);not null;uniqueIndex:uk_eval_raa_analysis_cand,priority:2"`
	InsightID   uint64    `gorm:"not null"`
	AdoptedBy   string    `gorm:"type:varchar(64);not null;default:''"`
	AdoptedAt   time.Time `gorm:"type:datetime(6);not null"`
}

// TableName 返回物理表名 product_evaluation_review_analysis_adoptions。
func (ProductEvaluationReviewAnalysisAdoption) TableName() string {
	return "product_evaluation_review_analysis_adoptions"
}

// ProductEvaluationKeyword 评估与核心词关联表（IsVisible 不设 default 避免吞显式 false）。
type ProductEvaluationKeyword struct {
	ID             uint64     `gorm:"primaryKey;autoIncrement;index:idx_eval_kwl_ws_mkt_eval_rank,priority:5"`
	WorkspaceID    uint64     `gorm:"not null;uniqueIndex:uk_eval_kwl_ws_mkt_eval_kw,priority:1;index:idx_eval_kwl_ws_mkt_eval_rank,priority:1"`
	Marketplace    string     `gorm:"type:varchar(16);not null;uniqueIndex:uk_eval_kwl_ws_mkt_eval_kw,priority:2;index:idx_eval_kwl_ws_mkt_eval_rank,priority:2"`
	EvaluationID   uint64     `gorm:"not null;uniqueIndex:uk_eval_kwl_ws_mkt_eval_kw,priority:3;index:idx_eval_kwl_ws_mkt_eval_rank,priority:3"`
	KeywordID      uint64     `gorm:"not null;uniqueIndex:uk_eval_kwl_ws_mkt_eval_kw,priority:4"`
	RankOrder      int32      `gorm:"not null;index:idx_eval_kwl_ws_mkt_eval_rank,priority:4"`
	TrafficShareBP *int32     `gorm:""`
	TrafficAsOf    *time.Time `gorm:"type:date"`
	IsVisible      bool       `gorm:"not null"`
	CreatedAt      time.Time  `gorm:"type:datetime(6);not null;autoCreateTime"`
	UpdatedAt      time.Time  `gorm:"type:datetime(6);not null;autoUpdateTime"`
}

// TableName 返回物理表名 product_evaluation_keywords。
func (ProductEvaluationKeyword) TableName() string { return "product_evaluation_keywords" }

// Keyword 共享关键词资产表（保留 utf8mb4_bin 二进制唯一键）。
type Keyword struct {
	ID                uint64         `gorm:"primaryKey;autoIncrement;uniqueIndex:uk_kw_ws_mkt_id,priority:3"`
	WorkspaceID       uint64         `gorm:"not null;uniqueIndex:uk_kw_ws_mkt_norm,priority:1;uniqueIndex:uk_kw_ws_mkt_id,priority:1"`
	Marketplace       string         `gorm:"type:varchar(16);not null;uniqueIndex:uk_kw_ws_mkt_norm,priority:2;uniqueIndex:uk_kw_ws_mkt_id,priority:2"`
	Keyword           string         `gorm:"type:varchar(255);not null"`
	KeywordNormalized string         `gorm:"type:varchar(255) COLLATE utf8mb4_bin;not null;uniqueIndex:uk_kw_ws_mkt_norm,priority:3"`
	KeywordZh         *string        `gorm:"type:varchar(255)"`
	Source            string         `gorm:"type:varchar(32);not null"`
	SourceAsOf        *time.Time     `gorm:"type:datetime(6)"`
	ImportBatchID     *uint64        `gorm:""`
	Revision          uint64         `gorm:"not null;default:1"`
	FieldProvenance   datatypes.JSON `gorm:"type:json;not null"`
	CreatedAt         time.Time      `gorm:"type:datetime(6);not null;autoCreateTime"`
	UpdatedAt         time.Time      `gorm:"type:datetime(6);not null;autoUpdateTime"`
}

// TableName 返回物理表名 keywords。
func (Keyword) TableName() string { return "keywords" }

// KeywordMonthlyMetric 关键词月度趋势表（保留 DATE 月份与 BP 单位）。
type KeywordMonthlyMetric struct {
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
	CreatedAt       time.Time      `gorm:"type:datetime(6);not null;autoCreateTime"`
	UpdatedAt       time.Time      `gorm:"type:datetime(6);not null;autoUpdateTime"`
}

// TableName 返回物理表名 keyword_monthly_metrics。
func (KeywordMonthlyMetric) TableName() string { return "keyword_monthly_metrics" }

// EvaluationModels 返回选品评估、竞品、评论、评论 AI 分析与词库域目标物理表模型。
func EvaluationModels() []any {
	return []any{
		&ProductEvaluation{},
		&ProductEvaluationLog{},
		&Research{}, &ResearchItem{}, &ResearchRelation{}, &ResearchGroup{}, &ResearchGroupMember{},
		&ProductEvaluationReview{},
		&ProductEvaluationReviewAnalysis{},
		&ProductEvaluationReviewAnalysisAdoption{},
		&ProductEvaluationKeyword{},
		&Keyword{},
		&KeywordMonthlyMetric{},
	}
}

// ScreeningReviewSnapshot 将初筛原因与备注分别保存在审计流水中。
func ScreeningReviewSnapshot(reason, note string) datatypes.JSON {
	raw, _ := json.Marshal(map[string]string{"reason": reason, "note": note})
	return raw
}
