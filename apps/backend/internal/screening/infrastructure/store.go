package infrastructure

import (
	"context"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"seller-ops/backend/internal/screening/application"
	"seller-ops/backend/internal/screening/domain"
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

func (s *GORMRepository) serveStored(w http.ResponseWriter, r *http.Request, key, name string) error {
	root, e := filepath.Abs(s.cfg.Storage)
	if e != nil {
		return e
	}
	target := filepath.Join(root, filepath.FromSlash(key))
	relative, e := filepath.Rel(root, target)
	if e != nil || strings.HasPrefix(relative, "..") || filepath.IsAbs(relative) {
		return notFound("文件不存在")
	}
	file, e := os.Open(target)
	if e != nil {
		return notFound("文件不存在")
	}
	defer file.Close()
	info, e := file.Stat()
	if e != nil {
		return e
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(name)}))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, name, info.ModTime(), file)
	return nil
}

type requestActorKey struct{}

func actor(r *http.Request) identity {
	if a, ok := r.Context().Value(requestActorKey{}).(identity); ok {
		return a
	}
	return identity{}
}

func withActor(r *http.Request, a identity) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), requestActorKey{}, a))
}

// Application Port implementations

func (s *GORMRepository) Ping(ctx context.Context) error { return s.ping(ctx) }
func (s *GORMRepository) ResolveWorkspaceID(ctx context.Context, a domain.Identity) (uint64, error) {
	return s.resolveWorkspaceID(ctx, a)
}
func (s *GORMRepository) ValidResourceID(id string) error { return s.validResourceID(id) }

func (s *GORMRepository) Summary(ctx context.Context, a domain.Identity, params url.Values) (any, error) {
	return s.gormSummaryUsecase(ctx, a, params)
}
func (s *GORMRepository) ListProducts(ctx context.Context, a domain.Identity, params url.Values) (any, error) {
	return s.gormProductsUsecase(ctx, a, params)
}
func (s *GORMRepository) GetProduct(ctx context.Context, a domain.Identity, id string) (any, error) {
	return s.gormGetProductUsecase(ctx, a, id)
}
func (s *GORMRepository) GetProductFamily(ctx context.Context, a domain.Identity, id string, query url.Values) (any, error) {
	return s.gormGetProductFamilyUsecase(ctx, a, id, query)
}
func (s *GORMRepository) GetProductMonthly(ctx context.Context, a domain.Identity, id string, query url.Values) (any, error) {
	return s.gormGetProductMonthlyUsecase(ctx, a, id, query)
}
func (s *GORMRepository) ListProductObservations(ctx context.Context, a domain.Identity, id string, query url.Values) (any, error) {
	return s.gormListProductObservationsUsecase(ctx, a, id, query)
}
func (s *GORMRepository) GetProductObservationSource(ctx context.Context, a domain.Identity, id, rowID string) (any, error) {
	return s.gormGetProductObservationSourceUsecase(ctx, a, id, rowID)
}
func (s *GORMRepository) ListProductHistory(ctx context.Context, a domain.Identity, id string, query url.Values) (any, error) {
	return s.gormListProductHistoryUsecase(ctx, a, id, query)
}
func (s *GORMRepository) ListProductReferences(ctx context.Context, a domain.Identity, id string) (any, error) {
	return s.gormListProductReferencesUsecase(ctx, a, id)
}
func (s *GORMRepository) ListProductProfitScenarios(ctx context.Context, a domain.Identity, id string, query url.Values) (any, error) {
	return s.gormListProductProfitScenariosUsecase(ctx, a, id, query)
}
func (s *GORMRepository) ListParentMonthly(ctx context.Context, a domain.Identity, query url.Values) (any, error) {
	return s.gormListParentMonthlyUsecase(ctx, a, query)
}
func (s *GORMRepository) ListMonths(ctx context.Context, a domain.Identity) (any, error) {
	return s.gormListMonthsUsecase(ctx, a)
}
func (s *GORMRepository) TrademarkOptions(ctx context.Context, a domain.Identity, params url.Values) (any, error) {
	return s.gormTrademarkOptionsUsecase(ctx, a, params)
}

func (s *GORMRepository) ReviewWorkspace(ctx context.Context, a domain.Identity, params url.Values) (any, error) {
	return s.gormReviewWorkspaceUsecase(ctx, a, params)
}
func (s *GORMRepository) ReviewCategories(ctx context.Context, a domain.Identity, params url.Values) (any, error) {
	return s.gormReviewCategoriesUsecase(ctx, a, params)
}
func (s *GORMRepository) ListReviewBatches(ctx context.Context, a domain.Identity, query url.Values) (any, error) {
	return s.gormListReviewBatchesPersisted(ctx, a, query)
}
func (s *GORMRepository) GetReviewBatch(ctx context.Context, a domain.Identity, id string) (any, error) {
	return s.gormGetReviewBatchUsecase(ctx, a, id)
}
func (s *GORMRepository) ReviewProduct(ctx context.Context, a domain.Identity, id string, cmd domain.ReviewProductCommand) (domain.Object, error) {
	return s.gormReviewProduct(ctx, a, id, cmd)
}
func (s *GORMRepository) UpdateProductCategory(ctx context.Context, a domain.Identity, id string, cmd domain.UpdateCategoryCommand) (domain.Object, error) {
	return s.gormUpdateProductCategory(ctx, a, id, cmd)
}
func (s *GORMRepository) UpdateProductParameters(ctx context.Context, a domain.Identity, id string, cmd domain.UpdateParametersCommand) (domain.Object, error) {
	return s.gormUpdateProductParameters(ctx, a, id, cmd)
}
func (s *GORMRepository) PreviewBatch(ctx context.Context, a domain.Identity, cmd domain.PreviewBatchCommand) (any, error) {
	return s.gormPreviewBatch(ctx, a, cmd)
}
func (s *GORMRepository) ApplyBatch(ctx context.Context, a domain.Identity, id string, force bool) (*domain.BatchApplyResult, error) {
	return s.gormApplyBatch(ctx, a, id, force)
}

func (s *GORMRepository) ProfitProducts(ctx context.Context, a domain.Identity, params url.Values) (any, error) {
	return s.gormProfitProductsUsecase(ctx, a, params)
}
func (s *GORMRepository) CalculateProfit(ctx context.Context, a domain.Identity, cmd domain.CalculateProfitCommand) (*domain.ProfitCalculationResult, error) {
	return s.gormCalculateProfit(ctx, a, cmd)
}
func (s *GORMRepository) SaveProfit(ctx context.Context, a domain.Identity, id string, cmd domain.SaveProfitScenarioCommand) (*domain.SavedProfitScenario, error) {
	return s.gormSaveProfit(ctx, a, id, cmd)
}
func (s *GORMRepository) QueueProfit(ctx context.Context, a domain.Identity, cmd domain.QueueProfitBatchCommand) (*domain.JobSubmission, error) {
	return s.gormQueueProfit(ctx, a, cmd)
}

func (s *GORMRepository) ListConfigs(ctx context.Context, a domain.Identity, kind string) (any, error) {
	return s.gormListConfigsPersisted(ctx, a, kind)
}
func (s *GORMRepository) CreateConfig(ctx context.Context, a domain.Identity, cmd domain.CreateConfigCommand) (*domain.ConfigRecord, error) {
	return s.gormCreateConfig(ctx, a, cmd)
}
func (s *GORMRepository) ActivatePolicy(ctx context.Context, a domain.Identity, id string) (any, error) {
	return s.gormActivatePolicy(ctx, a, id)
}
func (s *GORMRepository) TestPolicy(ctx context.Context, a domain.Identity, id string, cmd domain.TestPolicyCommand) (*domain.PolicyTestResult, error) {
	return s.gormTestPolicy(ctx, a, id, cmd)
}
func (s *GORMRepository) CreateScreenRun(ctx context.Context, a domain.Identity, cmd domain.EnqueueScreenCommand) (*domain.JobSubmission, error) {
	return s.gormEnqueueScreen(ctx, a, cmd, "")
}

func (s *GORMRepository) ListImports(ctx context.Context, a domain.Identity, page, pageSize int) (*domain.ImportList, error) {
	return s.gormListImports(ctx, a, page, pageSize)
}
func (s *GORMRepository) GetImport(ctx context.Context, a domain.Identity, id string) (any, error) {
	return s.gormGetImport(ctx, a, id)
}
func (s *GORMRepository) ImportRows(ctx context.Context, a domain.Identity, id string, page, pageSize int) (any, error) {
	return s.gormImportRows(ctx, a, id, page, pageSize)
}
func (s *GORMRepository) EditImport(ctx context.Context, a domain.Identity, id string, body domain.Object, commit bool) (any, error) {
	return s.gormEditImport(ctx, a, id, body, commit)
}
func (s *GORMRepository) ImportRemovalPreview(ctx context.Context, a domain.Identity, id string) (any, error) {
	return s.gormImportRemovalPreview(ctx, a, id)
}
func (s *GORMRepository) RemoveImportHistory(ctx context.Context, a domain.Identity, id string) (any, error) {
	return s.gormRemoveImportHistory(ctx, a, id)
}
func (s *GORMRepository) UploadImport(w http.ResponseWriter, r *http.Request, a domain.Identity) (any, error) {
	return s.gormUpload(w, withActor(r, a))
}
func (s *GORMRepository) DownloadImport(w http.ResponseWriter, r *http.Request, a domain.Identity, id, kind string) (any, error) {
	return s.gormImportDownload(w, withActor(r, a), id, kind)
}

func (s *GORMRepository) GetPublicJob(ctx context.Context, a domain.Identity, id string) (any, error) {
	return s.gormGetPublicJob(ctx, a, id)
}
func (s *GORMRepository) RetryJob(ctx context.Context, a domain.Identity, id string) (any, error) {
	return s.gormRetryJob(ctx, a, id)
}
func (s *GORMRepository) QueueExport(ctx context.Context, a domain.Identity, cmd domain.ProductSelectionCommand) (*domain.JobSubmission, error) {
	return s.gormQueueExport(ctx, a, cmd)
}
func (s *GORMRepository) DownloadExport(w http.ResponseWriter, r *http.Request, a domain.Identity, id string) (any, error) {
	return s.gormExportDownload(w, withActor(r, a), id)
}
func (s *GORMRepository) RunWorker(ctx context.Context) error {
	return s.gormWorker(ctx)
}

// Exported test helpers for root integration tests
func (s *GORMRepository) ProcessNextJob(ctx context.Context) (bool, error) {
	return s.gormProcessNextJob(ctx)
}
