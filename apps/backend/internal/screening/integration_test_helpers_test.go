package screening

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	researchapp "seller-ops/backend/internal/application/selection/research"
	"seller-ops/backend/internal/application/selection/screening"
	"seller-ops/backend/internal/domain/selection/screening"
	sellerspriteacl "seller-ops/backend/internal/infrastructure/acl/sellersprite"
	researchinfra "seller-ops/backend/internal/infrastructure/selection/research"
	"seller-ops/backend/internal/infrastructure/selection/screening"
	"seller-ops/backend/internal/interfaces/selection/screening"
	"seller-ops/backend/internal/screening/data"
	"seller-ops/backend/internal/storage/gormrepo"
)

// Test-only bridge aliases wiring existing end-to-end integration tests
// directly through the DDD layers (infrastructure -> application -> interfaces).
type (
	Object                    = domain.Object
	identity                  = domain.Identity
	Config                    = domain.Config
	reviewCategoryNode        = domain.ReviewCategoryNode
	ReviewProductCommand      = domain.ReviewProductCommand
	UpdateCategoryCommand     = domain.UpdateCategoryCommand
	UpdateParametersCommand   = domain.UpdateParametersCommand
	ParameterPatch            = domain.ParameterPatch
	CalculateProfitCommand    = domain.CalculateProfitCommand
	SaveProfitScenarioCommand = domain.SaveProfitScenarioCommand
	CreateConfigCommand       = domain.CreateConfigCommand
	TestPolicyCommand         = domain.TestPolicyCommand
	PreviewBatchCommand       = domain.PreviewBatchCommand
	EnqueueScreenCommand      = domain.EnqueueScreenCommand
	QueueProfitBatchCommand   = domain.QueueProfitBatchCommand
	ProductSelectionCommand   = domain.ProductSelectionCommand
	JobSubmission             = domain.JobSubmission
)

const (
	ConfigScreening      = domain.ConfigScreening
	ConfigProfitTemplate = domain.ConfigProfitTemplate
)

var defaultPolicyData = data.DefaultPolicy

func profitTableFixture() Object {
	in := Object{"name": "table test", "fee_source": "fixture", "note": "", "monthly_units": 100, "supplier_url": "https://example.com/supply", "freight_rate_cny_per_kg": "9", "volumetric_divisor_cm3_per_kg": "5000"}
	for _, key := range domain.ProfitFields() {
		in[key] = "0"
	}
	in["sale_price_usd"] = "100"
	in["purchase_cny"] = "70"
	in["fx_cny_per_usd"] = "7"
	in["commission_rate"] = "0.15"
	in["ad_rate"] = "0.10"
	in["fba_fee_usd"] = "4"
	in["storage_usd"] = "0.10"
	return in
}

func str(v any) string                       { return domain.Str(v) }
func integer(v any) int64                    { return domain.Integer(v) }
func encoded(v any) []byte                   { return domain.Encoded(v) }
func decodeObject(raw []byte) Object         { return domain.DecodeObject(raw) }
func publicJSON(v any) any                   { return domain.PublicJSON(v) }
func parseUintID(raw string) (uint64, error) { return strconv.ParseUint(raw, 10, 64) }
func parseFloatAny(raw any) float64          { v, _ := strconv.ParseFloat(str(raw), 64); return v }
func normalizeQueryMonth(raw string) string  { return infrastructure.NormalizeQueryMonth(raw) }
func validateFilters(v url.Values) error     { return domain.ValidateFilters(domain.QueryParams(v)) }
func trademarkFacets(rows []Object) []Object { return domain.TrademarkFacets(rows) }
func pendingReviewCategories(nodes []*reviewCategoryNode) []*reviewCategoryNode {
	return domain.PendingReviewCategories(nodes)
}
func parseReviewCommand(b Object) ReviewProductCommand { return domain.ParseReviewCommand(b) }
func parseCategoryCommand(b Object) UpdateCategoryCommand {
	return domain.ParseCategoryCommand(b)
}
func parseParametersCommand(b Object) UpdateParametersCommand {
	return domain.ParseParametersCommand(b)
}
func parseCalculateProfitCommand(b Object) CalculateProfitCommand {
	return domain.ParseCalculateProfitCommand(b)
}
func parseSaveProfitCommand(b Object) SaveProfitScenarioCommand {
	return domain.ParseSaveProfitCommand(b)
}
func parseCreateConfigCommand(k domain.ConfigKind, b Object) CreateConfigCommand {
	return domain.ParseCreateConfigCommand(k, b)
}
func parsePreviewBatchCommand(b Object) PreviewBatchCommand {
	return domain.ParsePreviewBatchCommand(b)
}
func parseEnqueueScreenCommand(b Object) EnqueueScreenCommand {
	return domain.ParseEnqueueScreenCommand(b)
}
func parseQueueProfitCommand(b Object) QueueProfitBatchCommand {
	return domain.ParseQueueProfitCommand(b)
}
func parseSelectionCommand(b Object) ProductSelectionCommand {
	return domain.ParseSelectionCommand(b)
}
func validateMutationBody(b Object, numIDs ...bool) error {
	return domain.ValidateMutationBody(b, numIDs...)
}

type service struct {
	gormStore *gormrepo.Store
	cfg       Config
}

func (s *service) wired() (*infrastructure.GORMRepository, *application.Service, *interfaces.Handler) {
	repo := infrastructure.NewGORMRepository(s.gormStore, s.cfg)
	app := application.NewService(repo)
	var researchSvc *researchapp.Service
	if s.gormStore != nil && s.gormStore.DB() != nil {
		uow := researchinfra.NewGORMUnitOfWork(s.gormStore.DB())
		researchSvc = researchapp.NewService(uow, researchapp.RealClock{})
		researchSvc.SetTableParser(sellerspriteacl.ParseImportTable)
	}
	h := interfaces.NewHandler(app, s.cfg, researchSvc)
	return repo, app, h
}

type identityKey struct{}

func (s *service) upload(w http.ResponseWriter, r *http.Request) (any, error) {
	return s.gormUpload(w, r)
}

func (s *service) gormUpload(w http.ResponseWriter, r *http.Request) (any, error) {
	a, _ := r.Context().Value(identityKey{}).(identity)
	_, _, h := s.wired()
	return h.HandleUpload(w, r, a)
}

func (s *service) route(w http.ResponseWriter, r *http.Request) (any, error) {
	a, _ := r.Context().Value(identityKey{}).(identity)
	_, _, h := s.wired()
	return h.Route(w, r, a)
}
func (s *service) getProductObservationSourceUsecase(ctx context.Context, a identity, id, rowID string) (any, error) {
	return s.gormGetProductObservationSourceUsecase(ctx, a, id, rowID)
}
func (s *service) trademarkOptionsUsecase(ctx context.Context, a identity, params url.Values) (any, error) {
	return s.gormTrademarkOptionsUsecase(ctx, a, params)
}

func (s *service) handler() http.Handler {
	_, _, h := s.wired()
	return h.HTTPHandler()
}
func (s *service) gormWorker(ctx context.Context) error {
	_, app, _ := s.wired()
	return app.RunWorker(ctx)
}
func (s *service) gormProcessNextJob(ctx context.Context) (bool, error) {
	repo, _, _ := s.wired()
	return repo.ProcessNextJob(ctx)
}
func (s *service) resolveWorkspaceID(ctx context.Context, a identity) (uint64, error) {
	_, app, _ := s.wired()
	return app.ResolveWorkspaceID(ctx, a)
}
func (s *service) gormProductsUsecase(ctx context.Context, a identity, params url.Values) (any, error) {
	_, app, _ := s.wired()
	return app.ListProducts(ctx, a, domain.QueryParams(params))
}
func (s *service) gormSummaryUsecase(ctx context.Context, a identity, params url.Values) (any, error) {
	_, app, _ := s.wired()
	return app.Summary(ctx, a, domain.QueryParams(params))
}
func (s *service) gormGetProductUsecase(ctx context.Context, a identity, id string) (any, error) {
	_, app, _ := s.wired()
	return app.GetProduct(ctx, a, id)
}
func (s *service) gormGetProductFamilyUsecase(ctx context.Context, a identity, id string, q url.Values) (any, error) {
	_, app, _ := s.wired()
	return app.GetProductFamily(ctx, a, id, domain.QueryParams(q))
}
func (s *service) gormGetProductMonthlyUsecase(ctx context.Context, a identity, id string, q url.Values) (any, error) {
	_, app, _ := s.wired()
	return app.GetProductMonthly(ctx, a, id, domain.QueryParams(q))
}
func (s *service) gormTrademarkOptionsUsecase(ctx context.Context, a identity, params url.Values) (any, error) {
	_, app, _ := s.wired()
	return app.TrademarkOptions(ctx, a, domain.QueryParams(params))
}
func (s *service) gormReviewWorkspaceUsecase(ctx context.Context, a identity, params url.Values) (any, error) {
	_, app, _ := s.wired()
	return app.ReviewWorkspace(ctx, a, domain.QueryParams(params))
}
func (s *service) gormReviewCategoriesUsecase(ctx context.Context, a identity, params url.Values) (any, error) {
	_, app, _ := s.wired()
	return app.ReviewCategories(ctx, a, domain.QueryParams(params))
}
func (s *service) gormReviewProduct(ctx context.Context, a identity, id string, cmd ReviewProductCommand) (Object, error) {
	_, app, _ := s.wired()
	return app.ReviewProduct(ctx, a, id, cmd)
}
func (s *service) gormUpdateProductCategory(ctx context.Context, a identity, id string, cmd UpdateCategoryCommand) (Object, error) {
	_, app, _ := s.wired()
	return app.UpdateProductCategory(ctx, a, id, cmd)
}
func (s *service) gormUpdateProductParameters(ctx context.Context, a identity, id string, cmd UpdateParametersCommand) (Object, error) {
	_, app, _ := s.wired()
	return app.UpdateProductParameters(ctx, a, id, cmd)
}
func (s *service) gormPreviewBatch(ctx context.Context, a identity, cmd PreviewBatchCommand) (any, error) {
	_, app, _ := s.wired()
	return app.PreviewBatch(ctx, a, cmd)
}
func (s *service) gormApplyBatch(ctx context.Context, a identity, id string, force bool) (*domain.BatchApplyResult, error) {
	_, app, _ := s.wired()
	return app.ApplyBatch(ctx, a, id, force)
}
func (s *service) gormProfitProductsUsecase(ctx context.Context, a identity, params url.Values) (any, error) {
	_, app, _ := s.wired()
	return app.ProfitProducts(ctx, a, domain.QueryParams(params))
}
func (s *service) gormCalculateProfit(ctx context.Context, a identity, cmd CalculateProfitCommand) (*domain.ProfitCalculationResult, error) {
	_, app, _ := s.wired()
	return app.CalculateProfit(ctx, a, cmd)
}
func (s *service) gormSaveProfit(ctx context.Context, a identity, id string, cmd SaveProfitScenarioCommand) (*domain.SavedProfitScenario, error) {
	_, app, _ := s.wired()
	return app.SaveProfit(ctx, a, id, cmd)
}
func (s *service) gormQueueProfit(ctx context.Context, a identity, cmd QueueProfitBatchCommand) (*domain.JobSubmission, error) {
	_, app, _ := s.wired()
	return app.QueueProfit(ctx, a, cmd)
}
func (s *service) gormEnqueueScreen(ctx context.Context, a identity, cmd EnqueueScreenCommand, _ string) (*domain.JobSubmission, error) {
	_, app, _ := s.wired()
	return app.CreateScreenRun(ctx, a, cmd)
}
func (s *service) gormEditImport(ctx context.Context, a identity, id string, body Object, commit bool) (*JobSubmission, error) {
	_, app, _ := s.wired()
	v, err := app.EditImport(ctx, a, id, body, commit)
	if err != nil {
		return nil, err
	}
	sub, _ := v.(*JobSubmission)
	return sub, nil
}
func (s *service) gormImportRemovalPreview(ctx context.Context, a identity, id string) (any, error) {
	_, app, _ := s.wired()
	return app.ImportRemovalPreview(ctx, a, id)
}
func (s *service) gormRemoveImportHistory(ctx context.Context, a identity, id string) (any, error) {
	_, app, _ := s.wired()
	return app.RemoveImportHistory(ctx, a, id)
}
func (s *service) gormGetImport(ctx context.Context, a identity, id string) (Object, error) {
	_, app, _ := s.wired()
	v, err := app.GetImport(ctx, a, id)
	if err != nil {
		return nil, err
	}
	obj, _ := v.(Object)
	return obj, nil
}
func (s *service) gormListImports(ctx context.Context, a identity, page, pageSize int) (*domain.ImportList, error) {
	_, app, _ := s.wired()
	return app.ListImports(ctx, a, page, pageSize)
}
func (s *service) gormListProductProfitScenariosUsecase(ctx context.Context, a identity, id string, q url.Values) (any, error) {
	_, app, _ := s.wired()
	return app.ListProductProfitScenarios(ctx, a, id, domain.QueryParams(q))
}
func (s *service) gormListProductObservationsUsecase(ctx context.Context, a identity, id string, q url.Values) (any, error) {
	_, app, _ := s.wired()
	return app.ListProductObservations(ctx, a, id, domain.QueryParams(q))
}
func (s *service) gormGetProductObservationSourceUsecase(ctx context.Context, a identity, id, rowID string) (any, error) {
	_, app, _ := s.wired()
	return app.GetProductObservationSource(ctx, a, id, rowID)
}
func (s *service) gormListProductHistoryUsecase(ctx context.Context, a identity, id string, q url.Values) (any, error) {
	_, app, _ := s.wired()
	return app.ListProductHistory(ctx, a, id, domain.QueryParams(q))
}
func (s *service) gormListProductReferencesUsecase(ctx context.Context, a identity, id string) (any, error) {
	_, app, _ := s.wired()
	return app.ListProductReferences(ctx, a, id)
}
func (s *service) gormListParentMonthlyUsecase(ctx context.Context, a identity, q url.Values) (any, error) {
	_, app, _ := s.wired()
	return app.ListParentMonthly(ctx, a, domain.QueryParams(q))
}
func (s *service) gormListMonthsUsecase(ctx context.Context, a identity) (any, error) {
	_, app, _ := s.wired()
	return app.ListMonths(ctx, a)
}
func (s *service) gormCreateConfig(ctx context.Context, a identity, cmd CreateConfigCommand) (*domain.ConfigRecord, error) {
	_, app, _ := s.wired()
	return app.CreateConfig(ctx, a, cmd)
}
func (s *service) gormActivatePolicy(ctx context.Context, a identity, id string) (any, error) {
	_, app, _ := s.wired()
	return app.ActivatePolicy(ctx, a, id)
}
func (s *service) gormTestPolicy(ctx context.Context, a identity, id string, cmd TestPolicyCommand) (*domain.PolicyTestResult, error) {
	_, app, _ := s.wired()
	return app.TestPolicy(ctx, a, id, cmd)
}
func (s *service) gormListConfigsPersisted(ctx context.Context, a identity, kind string) (any, error) {
	_, app, _ := s.wired()
	return app.ListConfigs(ctx, a, kind)
}
func (s *service) gormQueueExport(ctx context.Context, a identity, cmd ProductSelectionCommand) (*domain.JobSubmission, error) {
	_, app, _ := s.wired()
	return app.QueueExport(ctx, a, cmd)
}
func (s *service) gormRetryJob(ctx context.Context, a identity, id string) (any, error) {
	_, app, _ := s.wired()
	return app.RetryJob(ctx, a, id)
}
func (s *service) gormGetPublicJob(ctx context.Context, a identity, id string) (any, error) {
	_, app, _ := s.wired()
	return app.GetPublicJob(ctx, a, id)
}
func (s *service) gormListReviewBatchesPersisted(ctx context.Context, a identity, q url.Values) (any, error) {
	_, app, _ := s.wired()
	return app.ListReviewBatches(ctx, a, domain.QueryParams(q))
}
func (s *service) gormGetReviewBatchUsecase(ctx context.Context, a identity, id string) (any, error) {
	_, app, _ := s.wired()
	return app.GetReviewBatch(ctx, a, id)
}
