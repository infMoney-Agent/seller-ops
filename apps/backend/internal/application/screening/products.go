package application

import (
	"context"

	"seller-ops/backend/internal/domain/screening"
)

func (s *Service) Summary(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error) {
	return s.repo.Summary(ctx, a, params)
}

func (s *Service) ListProducts(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error) {
	return s.repo.ListProducts(ctx, a, params)
}

func (s *Service) GetProduct(ctx context.Context, a domain.Identity, id string) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.GetProduct(ctx, a, id)
}

func (s *Service) GetProductFamily(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.GetProductFamily(ctx, a, id, query)
}

func (s *Service) GetProductMonthly(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.GetProductMonthly(ctx, a, id, query)
}

func (s *Service) ListProductObservations(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.ListProductObservations(ctx, a, id, query)
}

func (s *Service) GetProductObservationSource(ctx context.Context, a domain.Identity, id, rowID string) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	if err := s.repo.ValidResourceID(rowID); err != nil {
		return nil, err
	}
	return s.repo.GetProductObservationSource(ctx, a, id, rowID)
}

func (s *Service) ListProductHistory(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.ListProductHistory(ctx, a, id, query)
}

func (s *Service) ListProductReferences(ctx context.Context, a domain.Identity, id string) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.ListProductReferences(ctx, a, id)
}

func (s *Service) ListProductProfitScenarios(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.ListProductProfitScenarios(ctx, a, id, query)
}

func (s *Service) ListParentMonthly(ctx context.Context, a domain.Identity, query domain.QueryParams) (any, error) {
	return s.repo.ListParentMonthly(ctx, a, query)
}

func (s *Service) ListMonths(ctx context.Context, a domain.Identity) (any, error) {
	return s.repo.ListMonths(ctx, a)
}

func (s *Service) TrademarkOptions(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error) {
	if err := domain.ValidateFilters(params); err != nil {
		return nil, err
	}
	return s.repo.TrademarkOptions(ctx, a, params)
}
