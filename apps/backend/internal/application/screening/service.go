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

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

func (s *Service) Ping(ctx context.Context) error { return s.repo.Ping(ctx) }

func (s *Service) ResolveWorkspaceID(ctx context.Context, a domain.Identity) (uint64, error) {
	return s.repo.ResolveWorkspaceID(ctx, a)
}

func (s *Service) ValidResourceID(id string) error {
	return s.repo.ValidResourceID(id)
}
