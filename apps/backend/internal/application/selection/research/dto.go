package application

import (
	"time"

	"seller-ops/backend/internal/domain/marketdata"
	"seller-ops/backend/internal/domain/selection/research"
)

// 商品、月度销量与关键词事实类型由跨场景共享域 marketdata 统一定义。
type (
	FieldProvenanceEntry   = marketdata.FieldProvenanceEntry
	FieldProvenanceMap     = marketdata.FieldProvenanceMap
	ProductFact            = marketdata.ProductFact
	ProductValueFactsPatch = marketdata.ProductValueFactsPatch
	ProductMonthlyKey      = marketdata.ProductMonthlyKey
	ProductMonthlyFact     = marketdata.ProductMonthlyFact
	KeywordFact            = marketdata.KeywordFact
	KeywordMonthlyKey      = marketdata.KeywordMonthlyKey
	KeywordMonthlyFact     = marketdata.KeywordMonthlyFact
)

type UpstreamSummary struct {
	ImageURL        *string
	Matched         bool
	ManualStatus    *string
	ProfitMarginBP  *int32
	UnitProfitMinor *int64
	CalculatedAt    *time.Time
	CategoryPath    []string
}

type AuditLogEntry struct {
	ID               uint64
	WorkspaceID      uint64
	Marketplace      string
	ResearchID       uint64
	OperationID      string
	CommandType      string
	RequestHash      string
	ActorID          string
	ActorDisplayName string
	BeforeJSON       []byte
	AfterJSON        []byte
	ResultJSON       []byte
	ResultVersion    uint64
	CreatedAt        time.Time
}

type MutationResultDTO struct {
	EffectiveResearchID uint64 `json:"effective_research_id,omitempty"`
	EffectiveVersion    uint64 `json:"effective_version,omitempty"`
	PreviousASIN        string `json:"previous_asin,omitempty"`
	SavedID             uint64 `json:"saved_id,omitempty"`

	Version   uint64    `json:"version"`
	UpdatedAt time.Time `json:"updated_at"`
}

type MutationMetaInput struct {
	OwnerResearchID uint64
	Marketplace     string
	ResearchID      uint64
	ExpectedVersion uint64
	OperationID     string
}

type SetCompetitorInput struct {
	Meta         MutationMetaInput
	ASIN         string
	Role         domain.Role
	Selected     *bool
	SortOrder    *int32
	WindowMonths int32
	EndMonth     *string
}

type SetCompetitorResultDTO struct {
	MutationResultDTO
	Competitor     *CompetitorDetailDTO
	Comparison     *domain.PriceComparison
	HasKeywords    bool
	TargetSelected *bool
}

type CompetitorInputItem struct {
	ASIN     string
	Role     domain.Role
	Selected bool
}

type BatchSetCompetitorsInput struct {
	Meta  MutationMetaInput
	Items []CompetitorInputItem
}

type BatchSetCompetitorsResultDTO struct {
	Result       MutationResultDTO
	AddedCount   int32
	UpdatedCount int32
	SkippedASINs []string
}

type CompetitorValueMetricsPatchItem struct {
	ASIN                     string
	Spec                     *string
	Material                 *string
	PackQty                  *int32
	ClearPackQty             bool
	PriceOverrideMinor       *int64
	ClearPriceOverride       bool
	TotalSales               *int64
	ClearTotalSales          bool
	FBAFeeMinor              *int64
	ClearFBAFee              bool
	VariationCount           *int32
	ClearVariationCount      bool
	AllTrafficKeywords       *int32
	ClearAllTrafficKeywords  bool
	OrganicKeywords          *int32
	ClearOrganicKeywords     bool
	AdKeywords               *int32
	ClearAdKeywords          bool
	RecommendedKeywords      *int32
	ClearRecommendedKeywords bool
	Source                   *string
}

type BatchUpdateCompetitorValueMetricsInput struct {
	Meta  MutationMetaInput
	Items []CompetitorValueMetricsPatchItem
}

type BatchUpdateCompetitorValueMetricsResultDTO struct {
	Result       MutationResultDTO
	UpdatedCount int32
	SkippedASINs []string
}

type RemoveCompetitorInput struct {
	Meta              MutationMetaInput
	ASIN              string
	DelistFromLibrary bool
}

type CleanupCompetitorsInput struct {
	Meta          MutationMetaInput
	ASINs         []string
	Action        string // "remove" | "exclude_avg"
	ScreeningSync string // "none" | "exclude" | "delete"
}

type CleanupCompetitorsResultDTO struct {
	Result                 MutationResultDTO
	AffectedCount          int32
	ScreeningAffectedCount int32
	ProtectedKeptCount     int32
	ProtectedResearchCount int32
}

type SwitchPrimarySubjectInput struct {
	Meta       MutationMetaInput
	TargetASIN string
}

type SwitchPrimarySubjectResultDTO struct {
	Result             MutationResultDTO
	TargetASIN         string
	PreviousTargetASIN string
}

type AttachKeywordInput struct {
	Meta           MutationMetaInput
	KeywordID      uint64
	KeywordText    string
	TrafficShareBP *int32
	TrafficAsOf    *string
	SubjectASIN    string
}

type RemoveKeywordInput struct {
	Meta        MutationMetaInput
	KeywordID   uint64
	SubjectASIN string
}

type SetKeywordVisibilityInput struct {
	Meta      MutationMetaInput
	KeywordID uint64
	Visible   *bool
}

type ReorderKeywordsInput struct {
	SubjectASIN string
	Meta        MutationMetaInput
	KeywordIDs  []uint64
}

type SaveConclusionInput struct {
	Meta                  MutationMetaInput
	Status                domain.Status
	NoteTrend             string
	NoteDiff              string
	NoteSummary           string
	RejectCompetitorASINs []string
}

type ListResearchInput struct {
	Marketplace       string
	WindowMonths      int32
	EndMonth          *string
	Keyword           string
	Statuses          []domain.Status
	ManualStatus      *string
	HighMarginOnly    bool
	MinProfitMarginBP *int32
	UptrendOnly       bool
	TrendLevels       []string
	SortBy            string
	Descending        bool
	Page              int32
	PageSize          int32
}

type KeywordSummaryDTO struct {
	ID                 uint64
	Text               string
	TextZh             *string
	LatestSearchVolume *int64
	LatestMonth        *string
}

type ReviewSummaryDTO struct {
	ReviewCount          int32
	TargetReviewCount    int32
	ReviewedASINCount    int32
	PainPointCount       int32
	DelightPointCount    int32
	LatestAnalysisStatus string
	AnalyzedASINCount    int32
	AnalyzedReviewCount  int32
	AnalysisOverview     string
	TopPainPoints        []string
	TopDelightPoints     []string
	LatestAnalysisAt     *time.Time
}

type ListResearchItemDTO struct {
	Keywords        []KeywordSummaryDTO
	Record          domain.ResearchAggregate
	Product         ProductFact
	Upstream        UpstreamSummary
	Stats           domain.WindowStats
	Sparkline       []domain.MonthlyPointView
	FirstKeyword    *KeywordSummaryDTO
	CompetitorCount int32
	Comparison      domain.PriceComparison
	ActiveCostPlan  *CostPlanSummaryDTO
	ReviewSummary   *ReviewSummaryDTO
}

type KpisDTO struct {
	AvgMonthlySalesLowerBound bool
	ResearchCount             int64
	ApprovedCount             int64
	AvgMonthlySales           *int64
	ValidProductCount         int64
	CompetitorLinkCount       int64
}

type ListResearchOutput struct {
	Items        []ListResearchItemDTO
	Total        int64
	Kpis         KpisDTO
	EndMonth     string
	Page         int32
	PageSize     int32
	CalculatedAt time.Time
}

const (
	DetailSectionOverview         = "overview"
	DetailSectionCompetitors      = "competitors"
	DetailSectionCompetitorPoints = "competitor_points"
	DetailSectionKeywords         = "keywords"
	DetailSectionReviews          = "reviews"
	DetailSectionCostPlans        = "cost_plans"
	DetailSectionLogs             = "logs"
)

type DetailCountsDTO struct {
	KeywordCount             int32
	CompetitorCount          int32
	ValueAnalysisFilledCount int32
	ReviewInsightCount       int32
	CostPlanCount            int32
	LogCount                 int32
}

type GetResearchInput struct {
	Marketplace         string
	ResearchID          uint64
	WindowMonths        int32
	EndMonth            *string
	Sections            []string
	KeywordSeriesMonths *int32
}

type KeywordLinkDetailDTO struct {
	Keyword        KeywordSummaryDTO
	RankOrder      int32
	TrafficShareBP *int32
	TrafficAsOf    *string
	Visible        bool
	Points         []KeywordMonthlyFact
	SourceASINs    []string
}

type SubjectKeywordsDTO struct {
	ASIN       string
	KeywordIDs []uint64
}

type CompetitorEvalState struct {
	HasResearch    bool
	ResearchStatus domain.Status
	InScreening    bool
	ManualStatus   *string
}

type CompetitorDetailDTO struct {
	Upstream       UpstreamSummary
	Product        ProductFact
	Role           domain.Role
	Selected       bool
	SortOrder      int32
	Stats          domain.WindowStats
	Points         []domain.MonthlyPointView
	HasResearch    bool
	ResearchStatus domain.Status
	InScreening    bool
	ManualStatus   *string
	ValueMetrics   *domain.CompetitorValueMetrics
}

type ResearchDetailDTO struct {
	LabelGroups        []LabelGroup
	HistoricalGroupIDs []uint64
	Record             domain.ResearchAggregate
	Product            ProductFact
	TargetValueMetrics *domain.CompetitorValueMetrics
	TargetSelected     bool
	Upstream           UpstreamSummary
	Stats12m           domain.WindowStats
	Stats24m           domain.WindowStats
	EndMonth           string
	Points             []domain.MonthlyPointView
	Keywords           []KeywordLinkDetailDTO
	Competitors        []CompetitorDetailDTO
	Comparison         domain.PriceComparison
	RecentLogs         []AuditLogEntry
	Warnings           []string
	CostPlans          []CostPlanDTO
	ReviewInsights     []ReviewInsightDTO
	SubjectKeywords    []SubjectKeywordsDTO
	Counts             *DetailCountsDTO
}

type ReviewInsightDTO struct {
	ID               uint64
	SortOrder        int32
	CompetitorASIN   string
	InsightType      string
	Tag              string
	MentionCount     int32
	MentionRatioPct  float64
	SampleQuote      string
	SampleQuoteZh    string
	ActionAdvice     string
	ReviewTitle      string
	ReviewTitleZh    string
	Rating           *int32
	AuthorName       string
	ReviewDate       string
	VerifiedPurchase *bool
	HelpfulVotes     *int32
	ExternalReviewID string
	ReviewURL        string
	Source           string
	ObservedAt       *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

type SaveReviewInsightInput struct {
	Meta      MutationMetaInput
	InsightID *uint64
	Input     domain.ReviewInsightInput
}

type SaveReviewInsightOutput struct {
	Result  MutationResultDTO
	Insight ReviewInsightDTO
}

type DeleteReviewInsightInput struct {
	Meta      MutationMetaInput
	InsightID uint64
}

type CostPlanDTO struct {
	OwnerResearchID   uint64
	TargetGroupID     *uint64
	BenchmarkSnapshot string
	SnapshotASIN      string
	ID                uint64
	SortOrder         int32
	Input             domain.CostPlanInput
	Computed          domain.CostPlanComputed
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

type CostPlanSummaryDTO struct {
	ID           uint64
	Name         string
	SellPriceUSD float64
	NetProfitUSD float64
	NetMarginPct float64
	ROIPct       float64
	FBASizeTier  string
	UpdatedAt    time.Time
}

type SaveCostPlanInput struct {
	AnalysisASIN    string
	TargetGroupID   uint64
	UpdateBenchmark bool
	Meta            MutationMetaInput
	PlanID          *uint64
	Input           domain.CostPlanInput
}

type SaveCostPlanOutput struct {
	Result MutationResultDTO
	Plan   CostPlanDTO
}

type DeleteCostPlanInput struct {
	Meta   MutationMetaInput
	PlanID uint64
}

type SetActiveCostPlanInput struct {
	Meta   MutationMetaInput
	PlanID uint64
}

type SearchKeywordsInput struct {
	Marketplace string
	Query       string
	PageSize    int32
	Cursor      *string
}

type SearchKeywordsOutput struct {
	Items      []KeywordSummaryDTO
	NextCursor *string
}

type ListLogsInput struct {
	Marketplace string
	ResearchID  uint64
	Cursor      *string
	PageSize    int32
}

type ListLogsOutput struct {
	Items      []AuditLogEntry
	NextCursor *string
}

// Import DTOs

type ImportBatchRecord struct {
	ID                   uint64
	WorkspaceID          uint64
	Marketplace          string
	Kind                 string
	FileName             string
	FileSHA256           string
	MappingVersion       int32
	MappingJSON          []byte
	NormalizationVersion int32
	Status               string
	PreviewTokenHash     string
	ExpiresAt            time.Time
	RowCount             int32
	ErrorCount           int32
	ConflictCount        int32
	CreatedBy            string
	ConfirmedBy          *string
	CommittedAt          *time.Time
	SummaryJSON          []byte
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

type ImportRowRecord struct {
	ID             uint64
	WorkspaceID    uint64
	Marketplace    string
	BatchID        uint64
	RowNumber      int32
	EntityKey      string
	NormalizedJSON []byte
	BaseRevision   *uint64
	Action         string
	IssuesJSON     []byte
	Resolution     *string
}

type ImportPreviewResult struct {
	BatchID      uint64
	PreviewToken string
	Status       string
}

type ImportPreviewDTO struct {
	BatchID       uint64
	Status        string
	RowCount      int32
	ErrorCount    int32
	ConflictCount int32
	Rows          []ImportRowRecord
	ExpiresAt     time.Time
	SummaryJSON   string
}

type ConflictResolutionInput struct {
	RowNumber int32
	Choice    string // keep_existing / use_incoming
}

type CommitImportOutput struct {
	BatchID     uint64
	Status      string
	Inserted    int32
	Updated     int32
	Unchanged   int32
	CommittedAt time.Time
}
