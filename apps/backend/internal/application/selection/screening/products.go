package application

import (
	"context"

	"seller-ops/backend/internal/domain/selection/screening"
)

// Summary 汇总统计相关数据。
func (s *Service) Summary(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error) {
	return s.repo.Summary(ctx, a, params)
}

// ListProducts 查询列表：商品列表。
func (s *Service) ListProducts(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error) {
	return s.repo.ListProducts(ctx, a, params)
}

// GetProduct 获取商品。
func (s *Service) GetProduct(ctx context.Context, a domain.Identity, id string) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.GetProduct(ctx, a, id)
}

// GetProductFamily 获取商品父子体家族。
func (s *Service) GetProductFamily(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.GetProductFamily(ctx, a, id, query)
}

// GetProductMonthly 获取商品月度时序。
func (s *Service) GetProductMonthly(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.GetProductMonthly(ctx, a, id, query)
}

// ListProductObservations 查询列表：商品观测记录。
func (s *Service) ListProductObservations(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.ListProductObservations(ctx, a, id, query)
}

// GetProductObservationSource 获取商品观测记录来源数据。
func (s *Service) GetProductObservationSource(ctx context.Context, a domain.Identity, id, rowID string) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	if err := s.repo.ValidResourceID(rowID); err != nil {
		return nil, err
	}
	return s.repo.GetProductObservationSource(ctx, a, id, rowID)
}

// ListProductHistory 查询列表：商品历史记录。
func (s *Service) ListProductHistory(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.ListProductHistory(ctx, a, id, query)
}

// ListProductReferences 查询列表：商品参考期数据。
func (s *Service) ListProductReferences(ctx context.Context, a domain.Identity, id string) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.ListProductReferences(ctx, a, id)
}

// ListProductProfitScenarios 查询列表：商品利润测算方案。
func (s *Service) ListProductProfitScenarios(ctx context.Context, a domain.Identity, id string, query domain.QueryParams) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.ListProductProfitScenarios(ctx, a, id, query)
}

// ListParentMonthly 查询列表：父体月度时序。
func (s *Service) ListParentMonthly(ctx context.Context, a domain.Identity, query domain.QueryParams) (any, error) {
	return s.repo.ListParentMonthly(ctx, a, query)
}

// ListMonths 查询列表：月份列表。
func (s *Service) ListMonths(ctx context.Context, a domain.Identity) (any, error) {
	return s.repo.ListMonths(ctx, a)
}

// TrademarkOptions 执行应用用例：商标分类选项列表。
func (s *Service) TrademarkOptions(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error) {
	if err := domain.ValidateFilters(params); err != nil {
		return nil, err
	}
	return s.repo.TrademarkOptions(ctx, a, params)
}
