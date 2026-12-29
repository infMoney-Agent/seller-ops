package marketdata

import (
	"context"
	"time"

	domain "seller-ops/backend/internal/domain/marketdata"
)

// FactRepo 定义跨场景共享的商品基础事实与月度销量事实仓储端口。
// 供选品研究、产品运营与竞品监控等业务上下文共同消费。
type FactRepo interface {
	RemoveProductFromLibrary(ctx context.Context, wsID uint64, marketplace, asin string, now time.Time) error
	ExcludeProductInLibrary(ctx context.Context, wsID uint64, marketplace, asin, reason, actorID string, now time.Time) error
	EnsureProductPlaceholder(ctx context.Context, wsID uint64, marketplace, currency, asin string, now time.Time) error
	PatchProductValueFacts(ctx context.Context, wsID uint64, marketplace, currency string, patches []domain.ProductValueFactsPatch, now time.Time) error
	GetProductsByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string) (map[string]domain.ProductFact, error)
	GetProductsLiteByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string) (map[string]domain.ProductFact, error)
	ListSiblingASINs(ctx context.Context, wsID uint64, marketplace, targetASIN string) ([]string, error)
	LockProductsByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string) (map[string]domain.ProductFact, error)
	SaveProductFact(ctx context.Context, wsID uint64, marketplace string, fact domain.ProductFact, isNew bool) error

	ListProductMonthlyByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string, sinceMonth time.Time, endMonth time.Time) (map[string][]domain.MonthlyObservation, error)
	LockProductMonthly(ctx context.Context, wsID uint64, marketplace string, keys []domain.ProductMonthlyKey) (map[domain.ProductMonthlyKey]domain.ProductMonthlyFact, error)
	SaveProductMonthlyFact(ctx context.Context, wsID uint64, marketplace string, fact domain.ProductMonthlyFact, isNew bool) error
}

// KeywordRepo 定义跨场景共享的关键词与月度搜索量事实仓储端口。
type KeywordRepo interface {
	GetByID(ctx context.Context, wsID uint64, marketplace string, id uint64) (*domain.KeywordFact, error)
	GetByIDs(ctx context.Context, wsID uint64, marketplace string, ids []uint64) (map[uint64]domain.KeywordFact, error)
	GetByNormalizedList(ctx context.Context, wsID uint64, marketplace string, normalized []string) (map[string]domain.KeywordFact, error)
	LockByNormalizedList(ctx context.Context, wsID uint64, marketplace string, normalized []string) (map[string]domain.KeywordFact, error)
	EnsureKeyword(ctx context.Context, wsID uint64, marketplace string, display, normalized, source string, sourceAsOf *time.Time, batchID *uint64, now time.Time) (*domain.KeywordFact, error)
	UpdateKeywordTranslations(ctx context.Context, wsID uint64, marketplace string, updates map[uint64]string, now time.Time) (int32, error)
	Search(ctx context.Context, wsID uint64, marketplace, normalizedQuery string, afterNorm string, afterID uint64, limit int) ([]domain.KeywordFact, error)

	ListKeywordMonthlyByIDs(ctx context.Context, wsID uint64, marketplace string, keywordIDs []uint64, sinceMonth, endMonth time.Time) (map[uint64][]domain.KeywordMonthlyFact, error)
	GetLatestKeywordMonthlyByIDs(ctx context.Context, wsID uint64, marketplace string, keywordIDs []uint64, endMonth time.Time) (map[uint64]domain.KeywordMonthlyFact, error)
	LockKeywordMonthly(ctx context.Context, wsID uint64, marketplace string, keys []domain.KeywordMonthlyKey) (map[domain.KeywordMonthlyKey]domain.KeywordMonthlyFact, error)
	SaveKeywordMonthlyFact(ctx context.Context, wsID uint64, marketplace string, fact domain.KeywordMonthlyFact, isNew bool) error
}
