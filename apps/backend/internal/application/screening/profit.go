package application

import (
	"context"

	"seller-ops/backend/internal/domain/screening"
)

func (s *Service) ProfitProducts(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error) {
	return s.repo.ProfitProducts(ctx, a, params)
}

func (s *Service) CalculateProfit(ctx context.Context, a domain.Identity, cmd domain.CalculateProfitCommand) (*domain.ProfitCalculationResult, error) {
	if cmd.ProductID != "" {
		if err := s.repo.ValidResourceID(cmd.ProductID); err != nil {
			return nil, err
		}
	}
	return s.repo.CalculateProfit(ctx, a, cmd)
}

func (s *Service) SaveProfit(ctx context.Context, a domain.Identity, id string, cmd domain.SaveProfitScenarioCommand) (*domain.SavedProfitScenario, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.SaveProfit(ctx, a, id, cmd)
}

func (s *Service) QueueProfit(ctx context.Context, a domain.Identity, cmd domain.QueueProfitBatchCommand) (*domain.JobSubmission, error) {
	if err := domain.ValidateFilters(cmd.Selection.Filters); err != nil {
		return nil, err
	}
	if err := domain.ValidateFilters(cmd.PeriodFilters); err != nil {
		return nil, err
	}
	return s.repo.QueueProfit(ctx, a, cmd)
}
