package ecom

import (
	"context"
	"fmt"
	"net/http"
	"os"

	"github.com/redis/go-redis/v9"

	app "seller-ops/backend/internal/application/operations"
	domain "seller-ops/backend/internal/domain/operations"
	infra "seller-ops/backend/internal/infrastructure/operations"
	iface "seller-ops/backend/internal/interfaces/operations"
)

const RPCPrefix = iface.RPCPrefix

type Obj = domain.Obj
type Product = domain.Product
type Adapter = app.Adapter
type Model = app.Model
type LLM = infra.LLM

func parseProduct(raw, asin, market string) (Product, error) {
	return infra.ParseProduct(raw, asin, market)
}

func parseModelJSON(raw string) (Obj, error) {
	return infra.ParseModelJSON(raw)
}

func text(v any) string      { return domain.Text(v) }
func number(v any) float64   { return domain.Number(v) }
func jsonBytes(v any) []byte { return domain.JSONBytes(v) }

func env(key, def string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return def
}

// Service 是组合根门面，按需把 Redis、外部适配器与应用层装配给接口层。
type Service struct {
	redis   *redis.Client
	adapter Adapter
	model   Model
	secret  string
}

func (s *Service) appService() *app.Service {
	var store app.MonitorStore
	if s.redis != nil {
		store = infra.NewRedisMonitorStore(s.redis)
	}
	return app.NewService(store, s.adapter, s.model)
}

func (s *Service) Handler() http.Handler {
	return iface.NewHandler(s.appService(), s.secret).HTTPHandler()
}

func (s *Service) Worker(ctx context.Context) error {
	return s.appService().Worker(ctx)
}

func (s *Service) snapshot(ctx context.Context, prefix, asin string, scheduled bool) (Obj, error) {
	return s.appService().CaptureSnapshot(ctx, prefix, asin, scheduled)
}

// Runtime has no listener: the business host owns the sole HTTP port.
type Runtime struct{ service *Service }

func NewRuntime(ctx context.Context) (*Runtime, error) {
	secret := os.Getenv("ECOM_INTERNAL_SECRET")
	if len(secret) < 32 {
		return nil, fmt.Errorf("ECOM_INTERNAL_SECRET must contain at least 32 bytes")
	}
	options, err := redis.ParseURL(env("REDIS_URL", "redis://127.0.0.1:6379/0"))
	if err != nil {
		return nil, fmt.Errorf("invalid REDIS_URL")
	}
	client := redis.NewClient(options)
	if err = client.Ping(ctx).Err(); err != nil {
		client.Close()
		return nil, fmt.Errorf("ecommerce Redis unavailable: %w", err)
	}
	return &Runtime{
		service: &Service{
			redis:   client,
			adapter: infra.NewAmazon(),
			model:   infra.NewLLM(),
			secret:  secret,
		},
	}, nil
}

func (r *Runtime) Handler() http.Handler            { return r.service.Handler() }
func (r *Runtime) Worker(ctx context.Context) error { return r.service.Worker(ctx) }
func (r *Runtime) Health(ctx context.Context) error { return r.service.redis.Ping(ctx).Err() }
func (r *Runtime) Close() error                     { return r.service.redis.Close() }
