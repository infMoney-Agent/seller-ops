package application

import (
	"context"

	"seller-ops/backend/internal/domain/selection/screening"
)

// GetPublicJob 获取对外后台任务。
func (s *Service) GetPublicJob(ctx context.Context, a domain.Identity, id string) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.GetPublicJob(ctx, a, id)
}

// RetryJob 重试后台任务。
func (s *Service) RetryJob(ctx context.Context, a domain.Identity, id string) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.RetryJob(ctx, a, id)
}

// QueueExport 入队导出。
func (s *Service) QueueExport(ctx context.Context, a domain.Identity, cmd domain.ProductSelectionCommand) (*domain.JobSubmission, error) {
	if err := domain.ValidateFilters(cmd.Filters); err != nil {
		return nil, err
	}
	return s.repo.QueueExport(ctx, a, cmd)
}

// DownloadExport 下载导出。
func (s *Service) DownloadExport(ctx context.Context, a domain.Identity, id string) (*domain.FileDownload, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.DownloadExport(ctx, a, id)
}

// RunWorker 运行后台任务消费循环。
func (s *Service) RunWorker(ctx context.Context) error {
	return s.repo.RunWorker(ctx)
}
