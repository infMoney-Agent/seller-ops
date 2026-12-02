package application

import (
	"context"

	"seller-ops/backend/internal/domain/screening"
)

func (s *Service) GetPublicJob(ctx context.Context, a domain.Identity, id string) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.GetPublicJob(ctx, a, id)
}

func (s *Service) RetryJob(ctx context.Context, a domain.Identity, id string) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.RetryJob(ctx, a, id)
}

func (s *Service) QueueExport(ctx context.Context, a domain.Identity, cmd domain.ProductSelectionCommand) (*domain.JobSubmission, error) {
	if err := domain.ValidateFilters(cmd.Filters); err != nil {
		return nil, err
	}
	return s.repo.QueueExport(ctx, a, cmd)
}

func (s *Service) DownloadExport(ctx context.Context, a domain.Identity, id string) (*domain.FileDownload, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.DownloadExport(ctx, a, id)
}

func (s *Service) RunWorker(ctx context.Context) error {
	return s.repo.RunWorker(ctx)
}
