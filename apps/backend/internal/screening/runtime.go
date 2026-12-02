package screening

import (
	"context"
	"fmt"
	"net/http"
	"os"

	"seller-ops/backend/internal/db"
	"seller-ops/backend/internal/application/screening"
	"seller-ops/backend/internal/domain/screening"
	"seller-ops/backend/internal/infrastructure/screening"
	"seller-ops/backend/internal/interfaces/screening"
	researchapp "seller-ops/backend/internal/application/research"
	researchinfra "seller-ops/backend/internal/infrastructure/research"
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

func newWiredRuntime(store *gormrepo.Store, cfg domain.Config) *Runtime {
	repo := infrastructure.NewGORMRepository(store, cfg)
	app := application.NewService(repo)
	var researchSvc *researchapp.Service
	if store != nil && store.DB() != nil {
		uow := researchinfra.NewGORMUnitOfWork(store.DB())
		researchSvc = researchapp.NewService(uow, researchapp.RealClock{})
		researchSvc.SetTableParser(researchinfra.ParseImportTable)
	}
	handler := interfaces.NewHandler(app, cfg, researchSvc)
	return &Runtime{repo: repo, app: app, handler: handler}
}

// NewRuntime initializes the unified GORM MySQL screening runtime.
func NewRuntime(ctx context.Context) (*Runtime, error) {
	return NewGORMRuntime(ctx)
}

func (r *Runtime) Handler() http.Handler            { return r.handler.HTTPHandler() }
func (r *Runtime) Worker(ctx context.Context) error { return r.app.RunWorker(ctx) }
func (r *Runtime) Health(ctx context.Context) error { return r.app.Ping(ctx) }
func (r *Runtime) Close() error {
	if r.repo != nil && r.repo.Store() != nil {
		return db.CloseMySQL(r.repo.Store().DB())
	}
	return nil
}

// MigrateDatabase executes controlled GORM MySQL schema migration / verification.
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
