package application

import (
	"context"
	"path/filepath"
	"strings"

	"seller-ops/backend/internal/domain/screening"
)

func (s *Service) ListImports(ctx context.Context, a domain.Identity, page, pageSize int) (*domain.ImportList, error) {
	page, pageSize = domain.NormalizeImportPage(page, pageSize)
	return s.repo.ListImports(ctx, a, page, pageSize)
}

func (s *Service) GetImport(ctx context.Context, a domain.Identity, id string) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.GetImport(ctx, a, id)
}

func (s *Service) ImportRows(ctx context.Context, a domain.Identity, id string, page, pageSize int) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	page, pageSize = domain.NormalizeImportPage(page, pageSize)
	return s.repo.ImportRows(ctx, a, id, page, pageSize)
}

func (s *Service) EditImport(ctx context.Context, a domain.Identity, id string, body domain.Object, commit bool) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.EditImport(ctx, a, id, body, commit)
}

func (s *Service) ImportRemovalPreview(ctx context.Context, a domain.Identity, id string) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.ImportRemovalPreview(ctx, a, id)
}

func (s *Service) RemoveImportHistory(ctx context.Context, a domain.Identity, id string) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.RemoveImportHistory(ctx, a, id)
}

func (s *Service) UploadImport(ctx context.Context, a domain.Identity, in domain.UploadImportInput) (any, error) {
	name := filepath.Base(strings.TrimSpace(in.FileName))
	ext := strings.ToLower(filepath.Ext(name))
	if ext != ".zip" && ext != ".xlsx" && ext != ".csv" {
		return nil, domain.Invalid("只支持XLSX、CSV和ZIP")
	}
	if len(in.Raw) > domain.MaxUploadBytes {
		return nil, domain.PayloadTooLarge("文件超过30MB")
	}
	in.FileName = name
	return s.repo.UploadImport(ctx, a, in)
}

func (s *Service) DownloadImport(ctx context.Context, a domain.Identity, id, kind string) (*domain.FileDownload, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	if kind != "source" && kind != "errors" {
		return nil, domain.NotFound("下载不存在")
	}
	if _, err := s.repo.GetImport(ctx, a, id); err != nil {
		return nil, err
	}
	return s.repo.DownloadImport(ctx, a, id, kind)
}
