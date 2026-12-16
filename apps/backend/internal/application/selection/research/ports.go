package application

import (
	"context"
	"time"

	"seller-ops/backend/internal/domain/selection/research"
)

type Actor struct {
	WorkspaceID uint64
	UserID      int64
	ActorID     string
	DisplayName string
	Role        string
}

type Clock interface {
	Now() time.Time
}

type RealClock struct{}

// Now 返回当前 UTC 时间。
func (RealClock) Now() time.Time { return time.Now().UTC() }

type UnitOfWork interface {
	Within(ctx context.Context, fn func(Stores) error) error
	WithinReadOnly(ctx context.Context, fn func(ReadStores) error) error
}

type Stores struct {
	Research ResearchRepo
	Facts    FactRepo
	Keywords KeywordRepo
	Imports  ImportRepo
	Audit    AuditRepo
}

type ReadStores struct {
	Research ResearchRepo
	Facts    FactRepo
	Keywords KeywordRepo
	Imports  ImportRepo
	Audit    AuditRepo
	Upstream UpstreamPort
}

type ResearchRepo interface {
	CountForUpdate(ctx context.Context, wsID uint64, marketplace string) (int64, error)
	GetByASIN(ctx context.Context, wsID uint64, marketplace, asin string) (*domain.ResearchAggregate, error)
	GetByIDForUpdate(ctx context.Context, wsID uint64, marketplace string, id uint64) (*domain.ResearchAggregate, error)
	GetByID(ctx context.Context, wsID uint64, marketplace string, id uint64) (*domain.ResearchAggregate, error)
	ListAll(ctx context.Context, wsID uint64, marketplace string) ([]domain.ResearchAggregate, error)
	CreateRecord(ctx context.Context, rec *domain.ResearchAggregate) error
	UpdateRecordVersioned(ctx context.Context, rec *domain.ResearchAggregate, expectedVersion uint64) error
	SwitchTargetASIN(ctx context.Context, wsID uint64, marketplace, currency string, researchID uint64, newTargetASIN string, oldPrimaryRole domain.Role, oldPrimarySortOrder int32, now time.Time) error

	ListCompetitors(ctx context.Context, wsID uint64, marketplace string, researchID uint64) ([]domain.CompetitorRel, error)
	ListCompetitorsByResearchIDs(ctx context.Context, wsID uint64, marketplace string, researchIDs []uint64) (map[uint64][]domain.CompetitorRel, error)
	ListEvaluationStatesByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string) (map[string]CompetitorEvalState, error)
	RejectCompetitorsFromConclusion(ctx context.Context, wsID uint64, marketplace string, asins []string, noteSummary string, actorID string, now time.Time) ([]string, error)
	UpsertCompetitor(ctx context.Context, wsID uint64, marketplace string, researchID uint64, rel domain.CompetitorRel) error
	DeleteCompetitor(ctx context.Context, wsID uint64, marketplace string, researchID uint64, asin string) (bool, error)

	ListKeywordLinks(ctx context.Context, wsID uint64, marketplace string, researchID uint64) ([]domain.KeywordLinkRel, error)
	ListKeywordLinksByResearchIDs(ctx context.Context, wsID uint64, marketplace string, researchIDs []uint64) (map[uint64][]domain.KeywordLinkRel, error)
	ListKeywordLinksByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string) (map[string][]domain.KeywordLinkRel, error)
	CreateKeywordLink(ctx context.Context, wsID uint64, marketplace string, researchID uint64, rel domain.KeywordLinkRel) error
	CreateKeywordLinkForASIN(ctx context.Context, wsID uint64, marketplace, currency, asin string, rel domain.KeywordLinkRel, now time.Time) error
	DeleteKeywordLink(ctx context.Context, wsID uint64, marketplace string, researchID uint64, keywordID uint64) (bool, error)
	DeleteKeywordLinkForASIN(ctx context.Context, wsID uint64, marketplace, asin string, keywordID uint64) (bool, error)
	UpdateKeywordVisibility(ctx context.Context, wsID uint64, marketplace string, researchID uint64, keywordID uint64, visible bool) (bool, error)
	UpdateKeywordRanks(ctx context.Context, wsID uint64, marketplace string, researchID uint64, links []domain.KeywordLinkRel) error
	UpdateKeywordRanksForASIN(ctx context.Context, wsID uint64, marketplace, asin string, links []domain.KeywordLinkRel) error

	ListCostPlans(ctx context.Context, wsID uint64, marketplace string, researchID uint64) ([]CostPlanDTO, error)
	ListActiveCostPlanSummaries(ctx context.Context, wsID uint64, marketplace string, researchIDs []uint64) (map[uint64]CostPlanSummaryDTO, error)
	GetCostPlan(ctx context.Context, wsID uint64, marketplace string, researchID uint64, planID uint64) (*CostPlanDTO, error)
	SaveCostPlan(ctx context.Context, wsID uint64, marketplace string, researchID uint64, plan *CostPlanDTO) error
	ClearActiveCostPlans(ctx context.Context, wsID uint64, marketplace string, researchID uint64, exceptID uint64) error
	DeleteCostPlan(ctx context.Context, wsID uint64, marketplace string, researchID uint64, planID uint64) (bool, error)

	ListReviewInsights(ctx context.Context, wsID uint64, marketplace string, researchID uint64) ([]ReviewInsightDTO, error)
	ListReviewInsightsByASINForUpdate(ctx context.Context, wsID uint64, marketplace string, researchID uint64, asin string) ([]ReviewInsightDTO, error)
	GetReviewInsight(ctx context.Context, wsID uint64, marketplace string, researchID uint64, insightID uint64) (*ReviewInsightDTO, error)
	SaveReviewInsight(ctx context.Context, wsID uint64, marketplace string, researchID uint64, insight *ReviewInsightDTO) error
	OverwriteReviewInsightFromScrape(ctx context.Context, wsID uint64, marketplace string, researchID uint64, insight *ReviewInsightDTO) error
	UpdateReviewTranslations(ctx context.Context, wsID uint64, marketplace string, researchID uint64, insightID uint64, reviewTitleZh, sampleQuoteZh string, updatedAt time.Time) error
	DeleteReviewInsight(ctx context.Context, wsID uint64, marketplace string, researchID uint64, insightID uint64) (bool, error)

	GetReviewAnalysisByRequestID(ctx context.Context, wsID uint64, marketplace string, researchID uint64, requestID string) (*ReviewAnalysisRecordDTO, error)
	GetReviewAnalysisByID(ctx context.Context, wsID uint64, marketplace string, researchID uint64, analysisID uint64) (*ReviewAnalysisRecordDTO, error)
	GetLatestSucceededReviewAnalysis(ctx context.Context, wsID uint64, marketplace string, researchID uint64, asin string) (*ReviewAnalysisRecordDTO, error)
	ListReviewSummaries(ctx context.Context, wsID uint64, marketplace string, targetASINByResearchID map[uint64]string) (map[uint64]ReviewSummaryDTO, error)
	AcquireReviewAnalysisSlot(ctx context.Context, wsID uint64, marketplace string, researchID uint64, rec *ReviewAnalysisRecordDTO, staleBefore time.Time) (*ReviewAnalysisRecordDTO, bool, error)
	CompleteReviewAnalysis(ctx context.Context, wsID uint64, marketplace string, researchID uint64, analysisID uint64, update ReviewAnalysisCompletionUpdate) error
	ListReviewAnalysisAdoptions(ctx context.Context, wsID uint64, marketplace string, researchID uint64, analysisID uint64) ([]ReviewAnalysisAdoptionDTO, error)
	CreateReviewAnalysisAdoption(ctx context.Context, wsID uint64, marketplace string, researchID uint64, adoption *ReviewAnalysisAdoptionDTO) (bool, error)
}

type FactRepo interface {
	RemoveProductFromLibrary(ctx context.Context, wsID uint64, marketplace, asin string, now time.Time) error
	EnsureProductPlaceholder(ctx context.Context, wsID uint64, marketplace, currency, asin string, now time.Time) error
	GetProductsByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string) (map[string]ProductFact, error)
	ListSiblingASINs(ctx context.Context, wsID uint64, marketplace, targetASIN string) ([]string, error)
	LockProductsByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string) (map[string]ProductFact, error)
	SaveProductFact(ctx context.Context, wsID uint64, marketplace string, fact ProductFact, isNew bool) error

	ListProductMonthlyByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string, sinceMonth time.Time, endMonth time.Time) (map[string][]domain.MonthlyObservation, error)
	LockProductMonthly(ctx context.Context, wsID uint64, marketplace string, keys []ProductMonthlyKey) (map[ProductMonthlyKey]ProductMonthlyFact, error)
	SaveProductMonthlyFact(ctx context.Context, wsID uint64, marketplace string, fact ProductMonthlyFact, isNew bool) error
}

type KeywordRepo interface {
	GetByID(ctx context.Context, wsID uint64, marketplace string, id uint64) (*KeywordFact, error)
	GetByIDs(ctx context.Context, wsID uint64, marketplace string, ids []uint64) (map[uint64]KeywordFact, error)
	GetByNormalizedList(ctx context.Context, wsID uint64, marketplace string, normalized []string) (map[string]KeywordFact, error)
	LockByNormalizedList(ctx context.Context, wsID uint64, marketplace string, normalized []string) (map[string]KeywordFact, error)
	EnsureKeyword(ctx context.Context, wsID uint64, marketplace string, display, normalized, source string, sourceAsOf *time.Time, batchID *uint64, now time.Time) (*KeywordFact, error)
	Search(ctx context.Context, wsID uint64, marketplace, normalizedQuery string, afterNorm string, afterID uint64, limit int) ([]KeywordFact, error)

	ListKeywordMonthlyByIDs(ctx context.Context, wsID uint64, marketplace string, keywordIDs []uint64, sinceMonth, endMonth time.Time) (map[uint64][]KeywordMonthlyFact, error)
	GetLatestKeywordMonthlyByIDs(ctx context.Context, wsID uint64, marketplace string, keywordIDs []uint64, endMonth time.Time) (map[uint64]KeywordMonthlyFact, error)
	LockKeywordMonthly(ctx context.Context, wsID uint64, marketplace string, keys []KeywordMonthlyKey) (map[KeywordMonthlyKey]KeywordMonthlyFact, error)
	SaveKeywordMonthlyFact(ctx context.Context, wsID uint64, marketplace string, fact KeywordMonthlyFact, isNew bool) error
}

type AuditRepo interface {
	GetByOperationID(ctx context.Context, wsID uint64, marketplace string, researchID uint64, opID string) (*AuditLogEntry, error)
	CreateLog(ctx context.Context, entry *AuditLogEntry) error
	ListLogs(ctx context.Context, wsID uint64, marketplace string, researchID uint64, beforeID uint64, limit int) ([]AuditLogEntry, error)
}

type ImportRepo interface {
	CreateBatchWithRows(ctx context.Context, batch *ImportBatchRecord, rows []ImportRowRecord) error
	GetBatch(ctx context.Context, wsID uint64, marketplace string, batchID uint64) (*ImportBatchRecord, error)
	GetBatchForUpdate(ctx context.Context, wsID uint64, marketplace string, batchID uint64) (*ImportBatchRecord, error)
	ListRows(ctx context.Context, wsID uint64, marketplace string, batchID uint64, page, pageSize int) ([]ImportRowRecord, error)
	ListAllRows(ctx context.Context, wsID uint64, marketplace string, batchID uint64) ([]ImportRowRecord, error)
	UpdateRowsAndBatchCounts(ctx context.Context, batch *ImportBatchRecord, updatedRows []ImportRowRecord) error
	MarkBatchCommitted(ctx context.Context, wsID uint64, marketplace string, batchID uint64, confirmedBy string, committedAt time.Time, summaryJSON []byte) error
}

type UpstreamPort interface {
	GetByASINs(ctx context.Context, wsID uint64, asins []string) (map[string]UpstreamSummary, error)
}
