package application

import (
	"context"

	"seller-ops/backend/internal/domain/screening"
)

func (s *Service) ListConfigs(ctx context.Context, a domain.Identity, kind string) (any, error) {
	return s.repo.ListConfigs(ctx, a, kind)
}

func (s *Service) CreateConfig(ctx context.Context, a domain.Identity, cmd domain.CreateConfigCommand) (*domain.ConfigRecord, error) {
	if cmd.Kind == domain.ConfigScreening {
		if err := domain.ValidatePolicy(cmd.Config); err != nil {
			return nil, err
		}
	}
	return s.repo.CreateConfig(ctx, a, cmd)
}

func (s *Service) ActivatePolicy(ctx context.Context, a domain.Identity, id string) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.ActivatePolicy(ctx, a, id)
}

func (s *Service) TestPolicy(ctx context.Context, a domain.Identity, id string, cmd domain.TestPolicyCommand) (*domain.PolicyTestResult, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.TestPolicy(ctx, a, id, cmd)
}

func (s *Service) CreateScreenRun(ctx context.Context, a domain.Identity, cmd domain.EnqueueScreenCommand) (*domain.JobSubmission, error) {
	if err := domain.ValidateFilters(cmd.Selection.Filters); err != nil {
		return nil, err
	}
	return s.repo.CreateScreenRun(ctx, a, cmd)
}
