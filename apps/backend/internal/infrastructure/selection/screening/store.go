package infrastructure

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gorm.io/gorm"
	"seller-ops/backend/internal/application/selection/screening"
	"seller-ops/backend/internal/domain/selection/screening"
	"seller-ops/backend/internal/storage/gormrepo"
)

// GORMRepository implements application.Repository backed by GORM MySQL and local file storage.
type GORMRepository struct {
	gormStore      *gormrepo.Store
	cfg            domain.Config
	workspaceCache sync.Map // map[int64]uint64: tenantID -> workspaces.id
}

type service = GORMRepository

var _ application.Repository = (*GORMRepository)(nil)

// NewGORMRepository 创建基于 GORM MySQL 的仓储实例。
func NewGORMRepository(store *gormrepo.Store, cfg domain.Config) *GORMRepository {
	return &GORMRepository{gormStore: store, cfg: cfg}
}

// Store 返回底层 GORM 仓储实例。
func (s *GORMRepository) Store() *gormrepo.Store { return s.gormStore }

// Config 返回当前模块配置。
func (s *GORMRepository) Config() domain.Config { return s.cfg }

// translateErr maps low-level GORM sentinel errors to domain errors at the
// infrastructure boundary so interfaces/application never depend on GORM.
// translateErr 将底层数据库错误翻译为领域语义错误。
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

// resolveStoredPath 校验并解析本地存储文件的安全绝对路径。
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

// Ping 检查数据库连接健康状态。
func (s *GORMRepository) Ping(ctx context.Context) error { return s.ping(ctx) }

// ResolveWorkspaceID 解析工作区ID。
func (s *GORMRepository) ResolveWorkspaceID(ctx context.Context, a domain.Identity) (uint64, error) {
	return s.resolveWorkspaceID(ctx, a)
}

// ValidResourceID 校验有效性：资源ID。
func (s *GORMRepository) ValidResourceID(id string) error { return s.validResourceID(id) }

// Summary 汇总统计相关数据。
func (s *GORMRepository) Summary(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error) {
	v, err := s.gormSummaryUsecase(ctx, a, url.Values(params))
	return v, translateErr(err)
}

// ListProducts 查询列表：商品列表。
func (s *GORMRepository) ListProducts(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error) {
	v, err := s.gormProductsUsecase(ctx, a, url.Values(params))
	return v, translateErr(err)
}

// GetProduct 获取商品。
func (s *GORMRepository) GetProduct(ctx context.Context, a domain.Identity, id string) (any, error) {
	v, err := s.gormGetProductUsecase(ctx, a, id)
	return v, translateErr(err)
}

// GetProductFamily 获取商品父子体家族。
func (s *GORMRepository) GetProductFamily(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error) {
	v, err := s.gormGetProductFamilyUsecase(ctx, a, id, url.Values(query))
	return v, translateErr(err)
}

// GetProductMonthly 获取商品月度时序。
func (s *GORMRepository) GetProductMonthly(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error) {
	v, err := s.gormGetProductMonthlyUsecase(ctx, a, id, url.Values(query))
	return v, translateErr(err)
}

// ListProductObservations 查询列表：商品观测记录。
func (s *GORMRepository) ListProductObservations(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error) {
	v, err := s.gormListProductObservationsUsecase(ctx, a, id, url.Values(query))
	return v, translateErr(err)
}

// GetProductObservationSource 获取商品观测记录来源数据。
func (s *GORMRepository) GetProductObservationSource(ctx context.Context, a domain.Identity, id, rowID string) (any, error) {
	v, err := s.gormGetProductObservationSourceUsecase(ctx, a, id, rowID)
	return v, translateErr(err)
}

// ListProductHistory 查询列表：商品历史记录。
func (s *GORMRepository) ListProductHistory(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error) {
	v, err := s.gormListProductHistoryUsecase(ctx, a, id, url.Values(query))
	return v, translateErr(err)
}

// ListProductReferences 查询列表：商品参考期数据。
func (s *GORMRepository) ListProductReferences(ctx context.Context, a domain.Identity, id string) (any, error) {
	v, err := s.gormListProductReferencesUsecase(ctx, a, id)
	return v, translateErr(err)
}

// ListProductProfitScenarios 查询列表：商品利润测算方案。
func (s *GORMRepository) ListProductProfitScenarios(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error) {
	v, err := s.gormListProductProfitScenariosUsecase(ctx, a, id, url.Values(query))
	return v, translateErr(err)
}

// ListParentMonthly 查询列表：父体月度时序。
func (s *GORMRepository) ListParentMonthly(ctx context.Context, a domain.Identity, query domain.QueryParams) (any, error) {
	v, err := s.gormListParentMonthlyUsecase(ctx, a, url.Values(query))
	return v, translateErr(err)
}

// ListMonths 查询列表：月份列表。
func (s *GORMRepository) ListMonths(ctx context.Context, a domain.Identity) (any, error) {
	v, err := s.gormListMonthsUsecase(ctx, a)
	return v, translateErr(err)
}

// TrademarkOptions 在基础设施层处理商标分类选项列表。
func (s *GORMRepository) TrademarkOptions(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error) {
	v, err := s.gormTrademarkOptionsUsecase(ctx, a, url.Values(params))
	return v, translateErr(err)
}

// ReviewWorkspace 人工复核工作区。
func (s *GORMRepository) ReviewWorkspace(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error) {
	v, err := s.gormReviewWorkspaceUsecase(ctx, a, url.Values(params))
	return v, translateErr(err)
}

// ReviewCategories 人工复核类目树。
func (s *GORMRepository) ReviewCategories(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error) {
	v, err := s.gormReviewCategoriesUsecase(ctx, a, url.Values(params))
	return v, translateErr(err)
}

// ListReviewBatches 查询列表：复核/评论批次列表。
func (s *GORMRepository) ListReviewBatches(ctx context.Context, a domain.Identity, query domain.QueryParams) (any, error) {
	v, err := s.gormListReviewBatchesPersisted(ctx, a, url.Values(query))
	return v, translateErr(err)
}

// GetReviewBatch 获取复核/评论批次。
func (s *GORMRepository) GetReviewBatch(ctx context.Context, a domain.Identity, id string) (any, error) {
	v, err := s.gormGetReviewBatchUsecase(ctx, a, id)
	return v, translateErr(err)
}

// ReviewProduct 人工复核商品。
func (s *GORMRepository) ReviewProduct(ctx context.Context, a domain.Identity, id string, cmd domain.ReviewProductCommand) (domain.Object, error) {
	v, err := s.gormReviewProduct(ctx, a, id, cmd)
	return v, translateErr(err)
}

// UpdateProductCategory 更新商品类目。
func (s *GORMRepository) UpdateProductCategory(ctx context.Context, a domain.Identity, id string, cmd domain.UpdateCategoryCommand) (domain.Object, error) {
	v, err := s.gormUpdateProductCategory(ctx, a, id, cmd)
	return v, translateErr(err)
}

// UpdateProductParameters 更新商品参数。
func (s *GORMRepository) UpdateProductParameters(ctx context.Context, a domain.Identity, id string, cmd domain.UpdateParametersCommand) (domain.Object, error) {
	v, err := s.gormUpdateProductParameters(ctx, a, id, cmd)
	return v, translateErr(err)
}

// PreviewBatch 预览批次。
func (s *GORMRepository) PreviewBatch(ctx context.Context, a domain.Identity, cmd domain.PreviewBatchCommand) (any, error) {
	v, err := s.gormPreviewBatch(ctx, a, cmd)
	return v, translateErr(err)
}

// ApplyBatch 应用批次。
func (s *GORMRepository) ApplyBatch(ctx context.Context, a domain.Identity, id string, force bool) (*domain.BatchApplyResult, error) {
	v, err := s.gormApplyBatch(ctx, a, id, force)
	return v, translateErr(err)
}

// ProfitProducts 在基础设施层处理利润商品列表。
func (s *GORMRepository) ProfitProducts(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error) {
	v, err := s.gormProfitProductsUsecase(ctx, a, url.Values(params))
	return v, translateErr(err)
}

// CalculateProfit 测算利润。
func (s *GORMRepository) CalculateProfit(ctx context.Context, a domain.Identity, cmd domain.CalculateProfitCommand) (*domain.ProfitCalculationResult, error) {
	v, err := s.gormCalculateProfit(ctx, a, cmd)
	return v, translateErr(err)
}

// SaveProfit 保存利润。
func (s *GORMRepository) SaveProfit(ctx context.Context, a domain.Identity, id string, cmd domain.SaveProfitScenarioCommand) (*domain.SavedProfitScenario, error) {
	v, err := s.gormSaveProfit(ctx, a, id, cmd)
	return v, translateErr(err)
}

// QueueProfit 入队利润。
func (s *GORMRepository) QueueProfit(ctx context.Context, a domain.Identity, cmd domain.QueueProfitBatchCommand) (*domain.JobSubmission, error) {
	v, err := s.gormQueueProfit(ctx, a, cmd)
	return v, translateErr(err)
}

// ListConfigs 查询列表：配置列表。
func (s *GORMRepository) ListConfigs(ctx context.Context, a domain.Identity, kind string) (any, error) {
	v, err := s.gormListConfigsPersisted(ctx, a, kind)
	return v, translateErr(err)
}

// CreateConfig 创建配置。
func (s *GORMRepository) CreateConfig(ctx context.Context, a domain.Identity, cmd domain.CreateConfigCommand) (*domain.ConfigRecord, error) {
	v, err := s.gormCreateConfig(ctx, a, cmd)
	return v, translateErr(err)
}

// ActivatePolicy 启用初筛策略。
func (s *GORMRepository) ActivatePolicy(ctx context.Context, a domain.Identity, id string) (any, error) {
	v, err := s.gormActivatePolicy(ctx, a, id)
	return v, translateErr(err)
}

// TestPolicy 试跑验证初筛策略。
func (s *GORMRepository) TestPolicy(ctx context.Context, a domain.Identity, id string, cmd domain.TestPolicyCommand) (*domain.PolicyTestResult, error) {
	v, err := s.gormTestPolicy(ctx, a, id, cmd)
	return v, translateErr(err)
}

// CreateScreenRun 创建初筛运行。
func (s *GORMRepository) CreateScreenRun(ctx context.Context, a domain.Identity, cmd domain.EnqueueScreenCommand) (*domain.JobSubmission, error) {
	v, err := s.gormEnqueueScreen(ctx, a, cmd, "")
	return v, translateErr(err)
}

// ListImports 查询列表：导入批次。
func (s *GORMRepository) ListImports(ctx context.Context, a domain.Identity, page, pageSize int) (*domain.ImportList, error) {
	v, err := s.gormListImports(ctx, a, page, pageSize)
	return v, translateErr(err)
}

// GetImport 获取导入。
func (s *GORMRepository) GetImport(ctx context.Context, a domain.Identity, id string) (any, error) {
	v, err := s.gormGetImport(ctx, a, id)
	return v, translateErr(err)
}

// ImportRows 导入明细行。
func (s *GORMRepository) ImportRows(ctx context.Context, a domain.Identity, id string, page, pageSize int) (any, error) {
	v, err := s.gormImportRows(ctx, a, id, page, pageSize)
	return v, translateErr(err)
}

// EditImport 编辑导入。
func (s *GORMRepository) EditImport(ctx context.Context, a domain.Identity, id string, body domain.Object, commit bool) (any, error) {
	v, err := s.gormEditImport(ctx, a, id, body, commit)
	return v, translateErr(err)
}

// ImportRemovalPreview 导入撤回清理预览。
func (s *GORMRepository) ImportRemovalPreview(ctx context.Context, a domain.Identity, id string) (any, error) {
	v, err := s.gormImportRemovalPreview(ctx, a, id)
	return v, translateErr(err)
}

// RemoveImportHistory 移除导入历史记录。
func (s *GORMRepository) RemoveImportHistory(ctx context.Context, a domain.Identity, id string) (any, error) {
	v, err := s.gormRemoveImportHistory(ctx, a, id)
	return v, translateErr(err)
}

// UploadImport 上传导入。
func (s *GORMRepository) UploadImport(ctx context.Context, a domain.Identity, in domain.UploadImportInput) (any, error) {
	v, err := s.gormUpload(ctx, a, in)
	return v, translateErr(err)
}

// DownloadImport 下载导入。
func (s *GORMRepository) DownloadImport(ctx context.Context, a domain.Identity, id, kind string) (*domain.FileDownload, error) {
	v, err := s.gormImportDownload(ctx, a, id, kind)
	return v, translateErr(err)
}

// GetPublicJob 获取对外后台任务。
func (s *GORMRepository) GetPublicJob(ctx context.Context, a domain.Identity, id string) (any, error) {
	v, err := s.gormGetPublicJob(ctx, a, id)
	return v, translateErr(err)
}

// RetryJob 重试后台任务。
func (s *GORMRepository) RetryJob(ctx context.Context, a domain.Identity, id string) (any, error) {
	v, err := s.gormRetryJob(ctx, a, id)
	return v, translateErr(err)
}

// QueueExport 入队导出。
func (s *GORMRepository) QueueExport(ctx context.Context, a domain.Identity, cmd domain.ProductSelectionCommand) (*domain.JobSubmission, error) {
	v, err := s.gormQueueExport(ctx, a, cmd)
	return v, translateErr(err)
}

// DownloadExport 下载导出。
func (s *GORMRepository) DownloadExport(ctx context.Context, a domain.Identity, id string) (*domain.FileDownload, error) {
	v, err := s.gormExportDownload(ctx, a, id)
	return v, translateErr(err)
}

// RunWorker 运行后台任务消费循环。
func (s *GORMRepository) RunWorker(ctx context.Context) error {
	return s.gormWorker(ctx)
}

// Exported test helpers for root integration tests
// ProcessNextJob 执行处理下一个后台任务。
func (s *GORMRepository) ProcessNextJob(ctx context.Context) (bool, error) {
	return s.gormProcessNextJob(ctx)
}
