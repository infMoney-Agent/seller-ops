package infrastructure

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"gorm.io/gorm"
	"seller-ops/backend/internal/application/screening"
	"seller-ops/backend/internal/domain/screening"
	"seller-ops/backend/internal/storage/gormrepo"
)

// GORMRepository implements application.Repository backed by GORM MySQL and local file storage.
type GORMRepository struct {
	gormStore *gormrepo.Store
	cfg       domain.Config
}

type service = GORMRepository

var _ application.Repository = (*GORMRepository)(nil)

func NewGORMRepository(store *gormrepo.Store, cfg domain.Config) *GORMRepository {
	return &GORMRepository{gormStore: store, cfg: cfg}
}

func (s *GORMRepository) Store() *gormrepo.Store { return s.gormStore }
func (s *GORMRepository) Config() domain.Config  { return s.cfg }

// translateErr maps low-level GORM sentinel errors to domain errors at the
// infrastructure boundary so interfaces/application never depend on GORM.
func translateErr(err error) error {
	if err == nil {
		return nil
	}
	var de domain.Error
	if errors.As(err, &de) {
		return err
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return notFound("资源不存在")
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return conflict("记录已存在")
	}
	return err
}

func (s *GORMRepository) resolveStoredPath(key string) (string, error) {
	root, e := filepath.Abs(s.cfg.Storage)
	if e != nil {
		return "", e
	}
	target := filepath.Join(root, filepath.FromSlash(key))
	relative, e := filepath.Rel(root, target)
	if e != nil || strings.HasPrefix(relative, "..") || filepath.IsAbs(relative) {
		return "", notFound("文件不存在")
	}
	if _, e := os.Stat(target); e != nil {
		return "", notFound("文件不存在")
	}
	return target, nil
}

// Application Port implementations

func (s *GORMRepository) Ping(ctx context.Context) error { return s.ping(ctx) }
func (s *GORMRepository) ResolveWorkspaceID(ctx context.Context, a domain.Identity) (uint64, error) {
	return s.resolveWorkspaceID(ctx, a)
}
func (s *GORMRepository) ValidResourceID(id string) error { return s.validResourceID(id) }

func (s *GORMRepository) Summary(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error) {
	v, err := s.gormSummaryUsecase(ctx, a, url.Values(params))
	return v, translateErr(err)
}
func (s *GORMRepository) ListProducts(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error) {
	v, err := s.gormProductsUsecase(ctx, a, url.Values(params))
	return v, translateErr(err)
}
func (s *GORMRepository) GetProduct(ctx context.Context, a domain.Identity, id string) (any, error) {
	v, err := s.gormGetProductUsecase(ctx, a, id)
	return v, translateErr(err)
}
func (s *GORMRepository) GetProductFamily(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error) {
	v, err := s.gormGetProductFamilyUsecase(ctx, a, id, url.Values(query))
	return v, translateErr(err)
}
func (s *GORMRepository) GetProductMonthly(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error) {
	v, err := s.gormGetProductMonthlyUsecase(ctx, a, id, url.Values(query))
	return v, translateErr(err)
}
func (s *GORMRepository) ListProductObservations(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error) {
	v, err := s.gormListProductObservationsUsecase(ctx, a, id, url.Values(query))
	return v, translateErr(err)
}
func (s *GORMRepository) GetProductObservationSource(ctx context.Context, a domain.Identity, id, rowID string) (any, error) {
	v, err := s.gormGetProductObservationSourceUsecase(ctx, a, id, rowID)
	return v, translateErr(err)
}
func (s *GORMRepository) ListProductHistory(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error) {
	v, err := s.gormListProductHistoryUsecase(ctx, a, id, url.Values(query))
	return v, translateErr(err)
}
func (s *GORMRepository) ListProductReferences(ctx context.Context, a domain.Identity, id string) (any, error) {
	v, err := s.gormListProductReferencesUsecase(ctx, a, id)
	return v, translateErr(err)
}
func (s *GORMRepository) ListProductProfitScenarios(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error) {
	v, err := s.gormListProductProfitScenariosUsecase(ctx, a, id, url.Values(query))
	return v, translateErr(err)
}
func (s *GORMRepository) ListParentMonthly(ctx context.Context, a domain.Identity, query domain.QueryParams) (any, error) {
	v, err := s.gormListParentMonthlyUsecase(ctx, a, url.Values(query))
	return v, translateErr(err)
}
func (s *GORMRepository) ListMonths(ctx context.Context, a domain.Identity) (any, error) {
	v, err := s.gormListMonthsUsecase(ctx, a)
	return v, translateErr(err)
}
func (s *GORMRepository) TrademarkOptions(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error) {
	v, err := s.gormTrademarkOptionsUsecase(ctx, a, url.Values(params))
	return v, translateErr(err)
}

func (s *GORMRepository) ReviewWorkspace(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error) {
	v, err := s.gormReviewWorkspaceUsecase(ctx, a, url.Values(params))
	return v, translateErr(err)
}
func (s *GORMRepository) ReviewCategories(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error) {
	v, err := s.gormReviewCategoriesUsecase(ctx, a, url.Values(params))
	return v, translateErr(err)
}
func (s *GORMRepository) ListReviewBatches(ctx context.Context, a domain.Identity, query domain.QueryParams) (any, error) {
	v, err := s.gormListReviewBatchesPersisted(ctx, a, url.Values(query))
	return v, translateErr(err)
}
func (s *GORMRepository) GetReviewBatch(ctx context.Context, a domain.Identity, id string) (any, error) {
	v, err := s.gormGetReviewBatchUsecase(ctx, a, id)
	return v, translateErr(err)
}
func (s *GORMRepository) ReviewProduct(ctx context.Context, a domain.Identity, id string, cmd domain.ReviewProductCommand) (domain.Object, error) {
	v, err := s.gormReviewProduct(ctx, a, id, cmd)
	return v, translateErr(err)
}
func (s *GORMRepository) UpdateProductCategory(ctx context.Context, a domain.Identity, id string, cmd domain.UpdateCategoryCommand) (domain.Object, error) {
	v, err := s.gormUpdateProductCategory(ctx, a, id, cmd)
	return v, translateErr(err)
}
func (s *GORMRepository) UpdateProductParameters(ctx context.Context, a domain.Identity, id string, cmd domain.UpdateParametersCommand) (domain.Object, error) {
	v, err := s.gormUpdateProductParameters(ctx, a, id, cmd)
	return v, translateErr(err)
}
func (s *GORMRepository) PreviewBatch(ctx context.Context, a domain.Identity, cmd domain.PreviewBatchCommand) (any, error) {
	v, err := s.gormPreviewBatch(ctx, a, cmd)
	return v, translateErr(err)
}
func (s *GORMRepository) ApplyBatch(ctx context.Context, a domain.Identity, id string, force bool) (*domain.BatchApplyResult, error) {
	v, err := s.gormApplyBatch(ctx, a, id, force)
	return v, translateErr(err)
}

func (s *GORMRepository) ProfitProducts(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error) {
	v, err := s.gormProfitProductsUsecase(ctx, a, url.Values(params))
	return v, translateErr(err)
}
func (s *GORMRepository) CalculateProfit(ctx context.Context, a domain.Identity, cmd domain.CalculateProfitCommand) (*domain.ProfitCalculationResult, error) {
	v, err := s.gormCalculateProfit(ctx, a, cmd)
	return v, translateErr(err)
}
func (s *GORMRepository) SaveProfit(ctx context.Context, a domain.Identity, id string, cmd domain.SaveProfitScenarioCommand) (*domain.SavedProfitScenario, error) {
	v, err := s.gormSaveProfit(ctx, a, id, cmd)
	return v, translateErr(err)
}
func (s *GORMRepository) QueueProfit(ctx context.Context, a domain.Identity, cmd domain.QueueProfitBatchCommand) (*domain.JobSubmission, error) {
	v, err := s.gormQueueProfit(ctx, a, cmd)
	return v, translateErr(err)
}

func (s *GORMRepository) ListConfigs(ctx context.Context, a domain.Identity, kind string) (any, error) {
	v, err := s.gormListConfigsPersisted(ctx, a, kind)
	return v, translateErr(err)
}
func (s *GORMRepository) CreateConfig(ctx context.Context, a domain.Identity, cmd domain.CreateConfigCommand) (*domain.ConfigRecord, error) {
	v, err := s.gormCreateConfig(ctx, a, cmd)
	return v, translateErr(err)
}
func (s *GORMRepository) ActivatePolicy(ctx context.Context, a domain.Identity, id string) (any, error) {
	v, err := s.gormActivatePolicy(ctx, a, id)
	return v, translateErr(err)
}
func (s *GORMRepository) TestPolicy(ctx context.Context, a domain.Identity, id string, cmd domain.TestPolicyCommand) (*domain.PolicyTestResult, error) {
	v, err := s.gormTestPolicy(ctx, a, id, cmd)
	return v, translateErr(err)
}
func (s *GORMRepository) CreateScreenRun(ctx context.Context, a domain.Identity, cmd domain.EnqueueScreenCommand) (*domain.JobSubmission, error) {
	v, err := s.gormEnqueueScreen(ctx, a, cmd, "")
	return v, translateErr(err)
}

func (s *GORMRepository) ListImports(ctx context.Context, a domain.Identity, page, pageSize int) (*domain.ImportList, error) {
	v, err := s.gormListImports(ctx, a, page, pageSize)
	return v, translateErr(err)
}
func (s *GORMRepository) GetImport(ctx context.Context, a domain.Identity, id string) (any, error) {
	v, err := s.gormGetImport(ctx, a, id)
	return v, translateErr(err)
}
func (s *GORMRepository) ImportRows(ctx context.Context, a domain.Identity, id string, page, pageSize int) (any, error) {
	v, err := s.gormImportRows(ctx, a, id, page, pageSize)
	return v, translateErr(err)
}
func (s *GORMRepository) EditImport(ctx context.Context, a domain.Identity, id string, body domain.Object, commit bool) (any, error) {
	v, err := s.gormEditImport(ctx, a, id, body, commit)
	return v, translateErr(err)
}
func (s *GORMRepository) ImportRemovalPreview(ctx context.Context, a domain.Identity, id string) (any, error) {
	v, err := s.gormImportRemovalPreview(ctx, a, id)
	return v, translateErr(err)
}
func (s *GORMRepository) RemoveImportHistory(ctx context.Context, a domain.Identity, id string) (any, error) {
	v, err := s.gormRemoveImportHistory(ctx, a, id)
	return v, translateErr(err)
}
func (s *GORMRepository) UploadImport(ctx context.Context, a domain.Identity, in domain.UploadImportInput) (any, error) {
	v, err := s.gormUpload(ctx, a, in)
	return v, translateErr(err)
}
func (s *GORMRepository) DownloadImport(ctx context.Context, a domain.Identity, id, kind string) (*domain.FileDownload, error) {
	v, err := s.gormImportDownload(ctx, a, id, kind)
	return v, translateErr(err)
}

func (s *GORMRepository) GetPublicJob(ctx context.Context, a domain.Identity, id string) (any, error) {
	v, err := s.gormGetPublicJob(ctx, a, id)
	return v, translateErr(err)
}
func (s *GORMRepository) RetryJob(ctx context.Context, a domain.Identity, id string) (any, error) {
	v, err := s.gormRetryJob(ctx, a, id)
	return v, translateErr(err)
}
func (s *GORMRepository) QueueExport(ctx context.Context, a domain.Identity, cmd domain.ProductSelectionCommand) (*domain.JobSubmission, error) {
	v, err := s.gormQueueExport(ctx, a, cmd)
	return v, translateErr(err)
}
func (s *GORMRepository) DownloadExport(ctx context.Context, a domain.Identity, id string) (*domain.FileDownload, error) {
	v, err := s.gormExportDownload(ctx, a, id)
	return v, translateErr(err)
}
func (s *GORMRepository) RunWorker(ctx context.Context) error {
	return s.gormWorker(ctx)
}

// Exported test helpers for root integration tests
func (s *GORMRepository) ProcessNextJob(ctx context.Context) (bool, error) {
	return s.gormProcessNextJob(ctx)
}
