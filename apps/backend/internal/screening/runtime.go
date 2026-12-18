package screening

import (
	"context"
	"fmt"
	"net/http"
	"os"

	researchapp "seller-ops/backend/internal/application/selection/research"
	"seller-ops/backend/internal/application/selection/screening"
	"seller-ops/backend/internal/db"
	"seller-ops/backend/internal/domain/selection/screening"
	amazonacl "seller-ops/backend/internal/infrastructure/acl/amazon"
	llmacl "seller-ops/backend/internal/infrastructure/acl/llm"
	sellerspriteacl "seller-ops/backend/internal/infrastructure/acl/sellersprite"
	researchinfra "seller-ops/backend/internal/infrastructure/selection/research"
	"seller-ops/backend/internal/infrastructure/selection/screening"
	translateacl "seller-ops/backend/internal/infrastructure/acl/translate"
	"seller-ops/backend/internal/interfaces/selection/screening"
	"seller-ops/backend/internal/storage/gormrepo"
)

const (
	ImportsRPCPrefix   = interfaces.ImportsRPCPrefix
	ScreeningRPCPrefix = interfaces.ScreeningRPCPrefix
	ResearchRPCPrefix  = interfaces.ResearchRPCPrefix
)

// Runtime is the DDD composition root for the screening bounded context.
// It wires infrastructure (GORM MySQL + spreadsheet ACL + worker) into
// application use cases and transport interfaces (Connect RPC + HTTP streaming).
type Runtime struct {
	repo    *infrastructure.GORMRepository
	app     *application.Service
	handler *interfaces.Handler
}

// NewGORMRuntime initializes the screening DDD runtime against MySQL.
// Startup only verifies schema currency and never runs implicit AutoMigrate.
// NewGORMRuntime 基于 MySQL 初始化初筛与调研运行态。
func NewGORMRuntime(ctx context.Context) (*Runtime, error) {
	secret := os.Getenv("SCREENING_INTERNAL_SECRET")
	if len(secret) < 32 {
		return nil, fmt.Errorf("SCREENING_INTERNAL_SECRET must contain at least 32 bytes")
	}
	storageDir := os.Getenv("SCREENING_STORAGE_DIR")
	if storageDir == "" {
		storageDir = "/screening-data"
	}
	dbCfg, err := db.LoadConfig()
	if err != nil {
		return nil, fmt.Errorf("load mysql config: %w", err)
	}
	gdb, err := db.OpenMySQL(ctx, dbCfg)
	if err != nil {
		return nil, fmt.Errorf("screening mysql unavailable: %w", err)
	}
	if _, err := db.VerifySchema(ctx, gdb); err != nil {
		_ = db.CloseMySQL(gdb)
		return nil, fmt.Errorf("screening mysql schema is not current; run cmd/migrate before startup: %w", err)
	}
	return newWiredRuntime(gormrepo.NewStore(gdb), domain.Config{Secret: secret, Storage: storageDir}), nil
}

// newWiredRuntime 装配基础设施、应用层与接口层运行态。
func newWiredRuntime(store *gormrepo.Store, cfg domain.Config) *Runtime {
	repo := infrastructure.NewGORMRepository(store, cfg)
	amazonAdapter := amazonacl.NewSnapshotAdapter()
	translator := translateacl.NewFromEnv()
	app := application.NewService(repo)
	app.SetAmazonSource(amazonAdapter, cfg.Secret)
	app.SetTranslator(translator)
	var researchSvc *researchapp.Service
	if store != nil && store.DB() != nil {
		uow := researchinfra.NewGORMUnitOfWork(store.DB())
		researchSvc = researchapp.NewService(uow, researchapp.RealClock{})
		researchSvc.SetTableParser(sellerspriteacl.ParseImportTable)
		researchSvc.SetAmazonSource(amazonAdapter, cfg.Secret)
		researchSvc.SetTranslator(translator)
		researchSvc.SetLLMClient(llmacl.NewReviewAnalysisFromEnv())
	}
	handler := interfaces.NewHandler(app, cfg, researchSvc)
	return &Runtime{repo: repo, app: app, handler: handler}
}

// NewRuntime initializes the unified GORM MySQL screening runtime.
// NewRuntime 初始化初筛与调研统一运行态。
func NewRuntime(ctx context.Context) (*Runtime, error) {
	return NewGORMRuntime(ctx)
}

// Handler 返回对外暴露的 HTTP 处理器。
func (r *Runtime) Handler() http.Handler { return r.handler.HTTPHandler() }

// Worker 启动后台异步任务循环。
func (r *Runtime) Worker(ctx context.Context) error { return r.app.RunWorker(ctx) }

// Health 检查运行态健康状态。
func (r *Runtime) Health(ctx context.Context) error { return r.app.Ping(ctx) }

// Close 关闭底层资源连接。
func (r *Runtime) Close() error {
	if r.repo != nil && r.repo.Store() != nil {
		return db.CloseMySQL(r.repo.Store().DB())
	}
	return nil
}

// MigrateDatabase executes controlled GORM MySQL schema migration / verification.
// MigrateDatabase 执行受控 MySQL 表结构同步与索引校验。
func MigrateDatabase(ctx context.Context) error {
	dbCfg, err := db.LoadConfig()
	if err != nil {
		return err
	}
	gdb, err := db.OpenMySQL(ctx, dbCfg)
	if err != nil {
		return err
	}
	defer db.CloseMySQL(gdb)
	_, err = db.Migrate(ctx, gdb, db.MigrateOptions{
		AppEnv: dbCfg.AppEnv,
		Mode:   os.Getenv("MIGRATE_MODE"),
	})
	return err
}
