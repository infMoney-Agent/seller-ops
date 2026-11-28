package screening

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"

	"connectrpc.com/connect"
	mysqldriver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm/clause"
	"seller-ops/backend/internal/db"
	"seller-ops/backend/internal/model"
	"seller-ops/backend/internal/storage/gormrepo"
	authv1 "seller-ops/contracts/sellerops/auth/v1"
	"seller-ops/contracts/sellerops/auth/v1/authv1connect"
	"seller-ops/rpccompat"
)

// Only linked into the test binary; no production authentication bypass exists.
func TestBrowserFixture(t *testing.T) {
	if os.Getenv("SCREENING_BROWSER_FIXTURE") != "1" {
		t.Skip("browser fixture disabled")
	}
	cfg, err := db.LoadConfigWithOptions(db.EnvTest, os.Getenv("ENV_FILE"))
	if err != nil {
		t.Fatal(err)
	}
	if err = validateBrowserTestDatabase(cfg); err != nil {
		t.Fatal(err)
	}
	secret := os.Getenv("SCREENING_INTERNAL_SECRET")
	if len(secret) < 32 {
		t.Fatal("test signature secret must contain at least 32 bytes")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	gdb, err := db.OpenMySQL(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.CloseMySQL(gdb) })
	if _, err = db.Migrate(ctx, gdb, db.MigrateOptions{AppEnv: db.EnvTest, Mode: db.MigrateModeApply}); err != nil {
		t.Fatal(err)
	}
	store := gormrepo.NewStore(gdb)
	tenant := 1800000001 + time.Now().UnixNano()%1000000000
	ws := &model.Workspace{Code: fmt.Sprintf("ws-tenant-%d", tenant), Name: "隔离测试工作区", CreatedBy: "browser-fixture"}
	if err = store.Workspaces().UpsertWorkspace(ctx, ws); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		for _, m := range []any{&model.ScreeningReviewLog{}, &model.ProfitCalculation{}, &model.ScreeningItemMonthlyMetric{}, &model.ImportRecord{}, &model.ScreeningJob{}, &model.ScreeningItem{}, &model.ImportTask{}, &model.ExportTask{}, &model.ScreeningConfig{}, &model.WorkspaceMember{}} {
			if e := gdb.WithContext(cleanupCtx).Unscoped().Scopes(gormrepo.WithWorkspace(ws.ID)).Delete(m).Error; e != nil {
				t.Errorf("clean browser workspace: %v", e)
			}
		}
		if e := gdb.WithContext(cleanupCtx).Unscoped().Where(clause.Eq{Column: clause.Column{Name: "id"}, Value: ws.ID}).Delete(&model.Workspace{}).Error; e != nil {
			t.Errorf("clean browser workspace: %v", e)
		}
	})
	s := &service{gormStore: store, cfg: Config{Secret: secret, Storage: t.TempDir()}}
	mux := http.NewServeMux()
	session := Object{"id": 1, "name": "Go 初筛测试", "email": "go-screening@example.test", "workspaceId": tenant, "role": "owner", "workspaces": []Object{{"id": tenant, "name": ws.Name, "role": "owner"}}}
	path, authHandler := authv1connect.NewAuthServiceHandler(browserAuthRPC{session: session})
	mux.Handle(path, authHandler)
	mux.Handle("/", s.handler())
	listener, err := net.Listen("tcp", "127.0.0.1:19580")
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	workerDone := make(chan error, 1)
	go func() { workerDone <- s.gormWorker(ctx) }()
	serverDone := make(chan error, 1)
	go func() { serverDone <- server.Serve(listener) }()
	t.Logf("MySQL browser fixture ready on %s", listener.Addr())
	select {
	case err = <-serverDone:
		cancel()
	case <-ctx.Done():
		shutdownCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if e := server.Shutdown(shutdownCtx); e != nil {
			_ = server.Close()
			t.Errorf("stop browser fixture: %v", e)
		}
		err = <-serverDone
	}
	if e := <-workerDone; e != nil {
		t.Errorf("stop browser worker: %v", e)
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		t.Fatal(err)
	}
}

func validateBrowserTestDatabase(cfg db.Config) error {
	dsn, err := mysqldriver.ParseDSN(cfg.MySQLDSN)
	if err != nil {
		return fmt.Errorf("invalid browser test MySQL DSN")
	}
	if cfg.AppEnv != db.EnvTest || !strings.HasSuffix(dsn.DBName, "_test") || cfg.MySQLDatabase != dsn.DBName {
		return fmt.Errorf("browser fixture requires matching MYSQL_TEST_DATABASE and MYSQL_TEST_DSN with a database ending in _test")
	}
	return nil
}

func TestBrowserFixtureDatabaseIsolation(t *testing.T) {
	for _, tc := range []struct {
		name, env, database, dsn string
		valid                    bool
	}{
		{"test", db.EnvTest, "browser_test", "user:pass@tcp(127.0.0.1:3306)/browser_test", true},
		{"dev environment", db.EnvDev, "browser_test", "user:pass@tcp(127.0.0.1:3306)/browser_test", false},
		{"business database", db.EnvTest, "seller_ops_gorm_dev", "user:pass@tcp(127.0.0.1:3306)/seller_ops_gorm_dev", false},
		{"disguised business DSN", db.EnvTest, "browser_test", "user:pass@tcp(127.0.0.1:3306)/seller_ops_gorm_dev", false},
		{"invalid DSN", db.EnvTest, "browser_test", "invalid", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateBrowserTestDatabase(db.Config{AppEnv: tc.env, MySQLDatabase: tc.database, MySQLDSN: tc.dsn})
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, error=%v", tc.valid, err)
			}
		})
	}
}

type browserAuthRPC struct {
	authv1connect.UnimplementedAuthServiceHandler
	session Object
}

func (f browserAuthRPC) GetSession(ctx context.Context, req *connect.Request[authv1.GetSessionRequest]) (*connect.Response[authv1.GetSessionResponse], error) {
	out := &authv1.GetSessionResponse{}
	if err := rpccompat.FromLegacy(out, Object{"data": f.session, "statusCode": 200}); err != nil {
		return nil, err
	}
	return connect.NewResponse(out), nil
}
