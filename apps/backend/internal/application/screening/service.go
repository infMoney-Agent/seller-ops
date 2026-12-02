package application

import (
	"context"

	"seller-ops/backend/internal/domain/screening"
)

// Service orchestrates screening application use cases against pure domain rules
// and repository ports. Use cases are split by bounded subdomain across
// products.go, review.go, profit.go, policies.go, imports.go, and jobs.go.
type Service struct {
	repo Repository
}

// NewService 创建应用服务实例。
func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

// Ping 检查数据库连接健康状态。
func (s *Service) Ping(ctx context.Context) error { return s.repo.Ping(ctx) }

// ResolveWorkspaceID 解析工作区ID。
func (s *Service) ResolveWorkspaceID(ctx context.Context, a domain.Identity) (uint64, error) {
	return s.repo.ResolveWorkspaceID(ctx, a)
}

// ValidResourceID 校验有效性：资源ID。
func (s *Service) ValidResourceID(id string) error {
	return s.repo.ValidResourceID(id)
}
