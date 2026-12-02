package application

import (
	"context"

	"seller-ops/backend/internal/domain/screening"
)

func (s *Service) ReviewWorkspace(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error) {
	return s.repo.ReviewWorkspace(ctx, a, params)
}

func (s *Service) ReviewCategories(ctx context.Context, a domain.Identity, params domain.QueryParams) (any, error) {
	return s.repo.ReviewCategories(ctx, a, params)
}

func (s *Service) ListReviewBatches(ctx context.Context, a domain.Identity, query domain.QueryParams) (any, error) {
	return s.repo.ListReviewBatches(ctx, a, query)
}

func (s *Service) GetReviewBatch(ctx context.Context, a domain.Identity, id string) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.GetReviewBatch(ctx, a, id)
}

func (s *Service) ReviewProduct(ctx context.Context, a domain.Identity, id string, cmd domain.ReviewProductCommand) (domain.Object, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	if err := cmd.Validate(); err != nil {
		return nil, err
	}
	return s.repo.ReviewProduct(ctx, a, id, cmd)
}

func (s *Service) UpdateProductCategory(ctx context.Context, a domain.Identity, id string, cmd domain.UpdateCategoryCommand) (domain.Object, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	if err := cmd.Validate(); err != nil {
		return nil, err
	}
	return s.repo.UpdateProductCategory(ctx, a, id, cmd)
}

func (s *Service) UpdateProductParameters(ctx context.Context, a domain.Identity, id string, cmd domain.UpdateParametersCommand) (domain.Object, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.UpdateProductParameters(ctx, a, id, cmd)
}

func (s *Service) PreviewBatch(ctx context.Context, a domain.Identity, cmd domain.PreviewBatchCommand) (any, error) {
	if _, err := cmd.ValidateInitial(); err != nil {
		return nil, err
	}
	return s.repo.PreviewBatch(ctx, a, cmd)
}

func (s *Service) ApplyBatch(ctx context.Context, a domain.Identity, id string, force bool) (*domain.BatchApplyResult, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.ApplyBatch(ctx, a, id, force)
}
