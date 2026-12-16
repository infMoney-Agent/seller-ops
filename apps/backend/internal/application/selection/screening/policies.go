package application

import (
	"context"

	"seller-ops/backend/internal/domain/selection/screening"
)

// ListConfigs 查询列表：配置列表。
func (s *Service) ListConfigs(ctx context.Context, a domain.Identity, kind string) (any, error) {
	return s.repo.ListConfigs(ctx, a, kind)
}

// CreateConfig 创建配置。
func (s *Service) CreateConfig(ctx context.Context, a domain.Identity, cmd domain.CreateConfigCommand) (*domain.ConfigRecord, error) {
	if cmd.Kind == domain.ConfigScreening {
		if err := domain.ValidatePolicy(cmd.Config); err != nil {
			return nil, err
		}
	}
	return s.repo.CreateConfig(ctx, a, cmd)
}

// ActivatePolicy 启用初筛策略。
func (s *Service) ActivatePolicy(ctx context.Context, a domain.Identity, id string) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.ActivatePolicy(ctx, a, id)
}

// TestPolicy 试跑验证初筛策略。
func (s *Service) TestPolicy(ctx context.Context, a domain.Identity, id string, cmd domain.TestPolicyCommand) (*domain.PolicyTestResult, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.TestPolicy(ctx, a, id, cmd)
}

// CreateScreenRun 创建初筛运行。
func (s *Service) CreateScreenRun(ctx context.Context, a domain.Identity, cmd domain.EnqueueScreenCommand) (*domain.JobSubmission, error) {
	if err := domain.ValidateFilters(cmd.Selection.Filters); err != nil {
		return nil, err
	}
	return s.repo.CreateScreenRun(ctx, a, cmd)
}
