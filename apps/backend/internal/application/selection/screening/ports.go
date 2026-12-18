package application

import (
	"context"

	"seller-ops/backend/internal/domain/amazon"
	"seller-ops/backend/internal/domain/selection/screening"
)

// ProductQueryPort defines read operations over screening products, families,
// monthly metrics, observations, history, references, and facets.
type ProductQueryPort interface {
	Summary(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error)
	ListProducts(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error)
	GetProduct(ctx context.Context, a domain.Identity, id string) (any, error)
	GetProductFamily(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error)
	GetProductMonthly(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error)
	ListProductObservations(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error)
	GetProductObservationSource(ctx context.Context, a domain.Identity, id, rowID string) (any, error)
	ListProductHistory(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error)
	ListProductReferences(ctx context.Context, a domain.Identity, id string) (any, error)
	ListProductProfitScenarios(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error)
	ListParentMonthly(ctx context.Context, a domain.Identity, query domain.QueryParams) (any, error)
	ListMonths(ctx context.Context, a domain.Identity) (any, error)
	TrademarkOptions(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error)
}

// ReviewPort defines manual review, batch review, category/parameter updates,
// and review workspace queries.
type ReviewPort interface {
	ReviewWorkspace(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error)
	ReviewCategories(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error)
	ListReviewBatches(ctx context.Context, a domain.Identity, query domain.QueryParams) (any, error)
	GetReviewBatch(ctx context.Context, a domain.Identity, id string) (any, error)
	ReviewProduct(ctx context.Context, a domain.Identity, id string, cmd domain.ReviewProductCommand) (domain.Object, error)
	UpdateProductCategory(ctx context.Context, a domain.Identity, id string, cmd domain.UpdateCategoryCommand) (domain.Object, error)
	UpdateProductParameters(ctx context.Context, a domain.Identity, id string, cmd domain.UpdateParametersCommand) (domain.Object, error)
	PreviewBatch(ctx context.Context, a domain.Identity, cmd domain.PreviewBatchCommand) (any, error)
	ApplyBatch(ctx context.Context, a domain.Identity, id string, force bool) (*domain.BatchApplyResult, error)
}

// ProfitPort defines profit table listing, calculation, scenario persistence,
// and batch profit queuing.
type ProfitPort interface {
	ProfitProducts(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error)
	CalculateProfit(ctx context.Context, a domain.Identity, cmd domain.CalculateProfitCommand) (*domain.ProfitCalculationResult, error)
	SaveProfit(ctx context.Context, a domain.Identity, id string, cmd domain.SaveProfitScenarioCommand) (*domain.SavedProfitScenario, error)
	QueueProfit(ctx context.Context, a domain.Identity, cmd domain.QueueProfitBatchCommand) (*domain.JobSubmission, error)
}

// PolicyPort defines screening policy / profit template management and screening runs.
type PolicyPort interface {
	ListConfigs(ctx context.Context, a domain.Identity, kind string) (any, error)
	CreateConfig(ctx context.Context, a domain.Identity, cmd domain.CreateConfigCommand) (*domain.ConfigRecord, error)
	ActivatePolicy(ctx context.Context, a domain.Identity, id string) (any, error)
	TestPolicy(ctx context.Context, a domain.Identity, id string, cmd domain.TestPolicyCommand) (*domain.PolicyTestResult, error)
	CreateScreenRun(ctx context.Context, a domain.Identity, cmd domain.EnqueueScreenCommand) (*domain.JobSubmission, error)
}

// ImportPort defines spreadsheet import batch lifecycle, history removal,
// and transport-agnostic file upload/download.
type ImportPort interface {
	ListImports(ctx context.Context, a domain.Identity, page, pageSize int) (*domain.ImportList, error)
	GetImport(ctx context.Context, a domain.Identity, id string) (any, error)
	ImportRows(ctx context.Context, a domain.Identity, id string, page, pageSize int) (any, error)
	EditImport(ctx context.Context, a domain.Identity, id string, body domain.Object, commit bool) (any, error)
	ImportRemovalPreview(ctx context.Context, a domain.Identity, id string) (any, error)
	RemoveImportHistory(ctx context.Context, a domain.Identity, id string) (any, error)
	UploadImport(ctx context.Context, a domain.Identity, in domain.UploadImportInput) (any, error)
	DownloadImport(ctx context.Context, a domain.Identity, id, kind string) (*domain.FileDownload, error)
}

// JobPort defines background job status, retries, exports, and worker execution.
type JobPort interface {
	GetPublicJob(ctx context.Context, a domain.Identity, id string) (any, error)
	RetryJob(ctx context.Context, a domain.Identity, id string) (any, error)
	QueueExport(ctx context.Context, a domain.Identity, cmd domain.ProductSelectionCommand) (*domain.JobSubmission, error)
	DownloadExport(ctx context.Context, a domain.Identity, id string) (*domain.FileDownload, error)
	RunWorker(ctx context.Context) error
}

// AmazonSyncPort 定义初筛商品按亚马逊观察结果进行空值补齐与差异确认的持久化端口。
type AmazonSyncPort interface {
	GetProductASIN(ctx context.Context, a domain.Identity, id string) (uint64, uint64, string, error)
	ApplyAmazonProductAutoFill(ctx context.Context, a domain.Identity, id string, obs amazon.ProductObservation, confirmSecret string) (*domain.FetchAmazonProductResult, error)
	ConfirmAmazonProductDiffs(ctx context.Context, a domain.Identity, id, confirmToken string, selectedFields []string, confirmSecret string) (*domain.ConfirmAmazonProductResult, error)
}

// Repository is the composite persistence and runtime port implemented by infrastructure.
type Repository interface {
	ProductQueryPort
	ReviewPort
	ProfitPort
	PolicyPort
	ImportPort
	JobPort
	AmazonSyncPort

	Ping(ctx context.Context) error
	ResolveWorkspaceID(ctx context.Context, a domain.Identity) (uint64, error)
	ValidResourceID(id string) error
}
