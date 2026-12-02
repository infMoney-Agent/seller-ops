package application

import (
	"context"
	"net/http"
	"net/url"

	"seller-ops/backend/internal/screening/domain"
)

// Service orchestrates screening application use cases against domain rules and repository ports.
type Service struct {
	repo Repository
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) Ping(ctx context.Context) error { return s.repo.Ping(ctx) }
func (s *Service) RunWorker(ctx context.Context) error {
	return s.repo.RunWorker(ctx)
}
func (s *Service) ResolveWorkspaceID(ctx context.Context, a domain.Identity) (uint64, error) {
	return s.repo.ResolveWorkspaceID(ctx, a)
}
func (s *Service) ValidResourceID(id string) error { return s.repo.ValidResourceID(id) }

// Product Queries
func (s *Service) Summary(ctx context.Context, a domain.Identity, params url.Values) (any, error) {
	return s.repo.Summary(ctx, a, params)
}
func (s *Service) ListProducts(ctx context.Context, a domain.Identity, params url.Values) (any, error) {
	return s.repo.ListProducts(ctx, a, params)
}
func (s *Service) GetProduct(ctx context.Context, a domain.Identity, id string) (any, error) {
	return s.repo.GetProduct(ctx, a, id)
}
func (s *Service) GetProductFamily(ctx context.Context, a domain.Identity, id string, query url.Values) (any, error) {
	return s.repo.GetProductFamily(ctx, a, id, query)
}
func (s *Service) GetProductMonthly(ctx context.Context, a domain.Identity, id string, query url.Values) (any, error) {
	return s.repo.GetProductMonthly(ctx, a, id, query)
}
func (s *Service) ListProductObservations(ctx context.Context, a domain.Identity, id string, query url.Values) (any, error) {
	return s.repo.ListProductObservations(ctx, a, id, query)
}
func (s *Service) GetProductObservationSource(ctx context.Context, a domain.Identity, id, rowID string) (any, error) {
	return s.repo.GetProductObservationSource(ctx, a, id, rowID)
}
func (s *Service) ListProductHistory(ctx context.Context, a domain.Identity, id string, query url.Values) (any, error) {
	return s.repo.ListProductHistory(ctx, a, id, query)
}
func (s *Service) ListProductReferences(ctx context.Context, a domain.Identity, id string) (any, error) {
	return s.repo.ListProductReferences(ctx, a, id)
}
func (s *Service) ListProductProfitScenarios(ctx context.Context, a domain.Identity, id string, query url.Values) (any, error) {
	return s.repo.ListProductProfitScenarios(ctx, a, id, query)
}
func (s *Service) ListParentMonthly(ctx context.Context, a domain.Identity, query url.Values) (any, error) {
	return s.repo.ListParentMonthly(ctx, a, query)
}
func (s *Service) ListMonths(ctx context.Context, a domain.Identity) (any, error) {
	return s.repo.ListMonths(ctx, a)
}
func (s *Service) TrademarkOptions(ctx context.Context, a domain.Identity, params url.Values) (any, error) {
	return s.repo.TrademarkOptions(ctx, a, params)
}

// Review & Mutations
func (s *Service) ReviewWorkspace(ctx context.Context, a domain.Identity, params url.Values) (any, error) {
	return s.repo.ReviewWorkspace(ctx, a, params)
}
func (s *Service) ReviewCategories(ctx context.Context, a domain.Identity, params url.Values) (any, error) {
	return s.repo.ReviewCategories(ctx, a, params)
}
func (s *Service) ListReviewBatches(ctx context.Context, a domain.Identity, query url.Values) (any, error) {
	return s.repo.ListReviewBatches(ctx, a, query)
}
func (s *Service) GetReviewBatch(ctx context.Context, a domain.Identity, id string) (any, error) {
	return s.repo.GetReviewBatch(ctx, a, id)
}
func (s *Service) ReviewProduct(ctx context.Context, a domain.Identity, id string, cmd domain.ReviewProductCommand) (domain.Object, error) {
	return s.repo.ReviewProduct(ctx, a, id, cmd)
}
func (s *Service) UpdateProductCategory(ctx context.Context, a domain.Identity, id string, cmd domain.UpdateCategoryCommand) (domain.Object, error) {
	return s.repo.UpdateProductCategory(ctx, a, id, cmd)
}
func (s *Service) UpdateProductParameters(ctx context.Context, a domain.Identity, id string, cmd domain.UpdateParametersCommand) (domain.Object, error) {
	return s.repo.UpdateProductParameters(ctx, a, id, cmd)
}
func (s *Service) PreviewBatch(ctx context.Context, a domain.Identity, cmd domain.PreviewBatchCommand) (any, error) {
	return s.repo.PreviewBatch(ctx, a, cmd)
}
func (s *Service) ApplyBatch(ctx context.Context, a domain.Identity, id string, force bool) (*domain.BatchApplyResult, error) {
	return s.repo.ApplyBatch(ctx, a, id, force)
}

// Profit
func (s *Service) ProfitProducts(ctx context.Context, a domain.Identity, params url.Values) (any, error) {
	return s.repo.ProfitProducts(ctx, a, params)
}
func (s *Service) CalculateProfit(ctx context.Context, a domain.Identity, cmd domain.CalculateProfitCommand) (*domain.ProfitCalculationResult, error) {
	return s.repo.CalculateProfit(ctx, a, cmd)
}
func (s *Service) SaveProfit(ctx context.Context, a domain.Identity, id string, cmd domain.SaveProfitScenarioCommand) (*domain.SavedProfitScenario, error) {
	return s.repo.SaveProfit(ctx, a, id, cmd)
}
func (s *Service) QueueProfit(ctx context.Context, a domain.Identity, cmd domain.QueueProfitBatchCommand) (*domain.JobSubmission, error) {
	return s.repo.QueueProfit(ctx, a, cmd)
}

// Policies & Screening Runs
func (s *Service) ListConfigs(ctx context.Context, a domain.Identity, kind string) (any, error) {
	return s.repo.ListConfigs(ctx, a, kind)
}
func (s *Service) CreateConfig(ctx context.Context, a domain.Identity, cmd domain.CreateConfigCommand) (*domain.ConfigRecord, error) {
	return s.repo.CreateConfig(ctx, a, cmd)
}
func (s *Service) ActivatePolicy(ctx context.Context, a domain.Identity, id string) (any, error) {
	return s.repo.ActivatePolicy(ctx, a, id)
}
func (s *Service) TestPolicy(ctx context.Context, a domain.Identity, id string, cmd domain.TestPolicyCommand) (*domain.PolicyTestResult, error) {
	return s.repo.TestPolicy(ctx, a, id, cmd)
}
func (s *Service) CreateScreenRun(ctx context.Context, a domain.Identity, cmd domain.EnqueueScreenCommand) (*domain.JobSubmission, error) {
	return s.repo.CreateScreenRun(ctx, a, cmd)
}

// Imports
func (s *Service) ListImports(ctx context.Context, a domain.Identity, page, pageSize int) (*domain.ImportList, error) {
	page, pageSize = domain.NormalizeImportPage(page, pageSize)
	return s.repo.ListImports(ctx, a, page, pageSize)
}
func (s *Service) GetImport(ctx context.Context, a domain.Identity, id string) (any, error) {
	return s.repo.GetImport(ctx, a, id)
}
func (s *Service) ImportRows(ctx context.Context, a domain.Identity, id string, page, pageSize int) (any, error) {
	page, pageSize = domain.NormalizeImportPage(page, pageSize)
	return s.repo.ImportRows(ctx, a, id, page, pageSize)
}
func (s *Service) EditImport(ctx context.Context, a domain.Identity, id string, body domain.Object, commit bool) (any, error) {
	return s.repo.EditImport(ctx, a, id, body, commit)
}
func (s *Service) ImportRemovalPreview(ctx context.Context, a domain.Identity, id string) (any, error) {
	return s.repo.ImportRemovalPreview(ctx, a, id)
}
func (s *Service) RemoveImportHistory(ctx context.Context, a domain.Identity, id string) (any, error) {
	return s.repo.RemoveImportHistory(ctx, a, id)
}
func (s *Service) UploadImport(w http.ResponseWriter, r *http.Request, a domain.Identity) (any, error) {
	return s.repo.UploadImport(w, r, a)
}
func (s *Service) DownloadImport(w http.ResponseWriter, r *http.Request, a domain.Identity, id, kind string) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	if _, err := s.repo.GetImport(r.Context(), a, id); err != nil {
		return nil, err
	}
	return s.repo.DownloadImport(w, r, a, id, kind)
}

// Jobs & Exports
func (s *Service) GetPublicJob(ctx context.Context, a domain.Identity, id string) (any, error) {
	return s.repo.GetPublicJob(ctx, a, id)
}
func (s *Service) RetryJob(ctx context.Context, a domain.Identity, id string) (any, error) {
	return s.repo.RetryJob(ctx, a, id)
}
func (s *Service) QueueExport(ctx context.Context, a domain.Identity, cmd domain.ProductSelectionCommand) (*domain.JobSubmission, error) {
	return s.repo.QueueExport(ctx, a, cmd)
}
func (s *Service) DownloadExport(w http.ResponseWriter, r *http.Request, a domain.Identity, id string) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.DownloadExport(w, r, a, id)
}
