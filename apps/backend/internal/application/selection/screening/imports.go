package application

import (
	"context"
	"path/filepath"
	"strings"

	"seller-ops/backend/internal/domain/selection/screening"
)

// ListImports 查询列表：导入批次。
func (s *Service) ListImports(ctx context.Context, a domain.Identity, page, pageSize int) (*domain.ImportList, error) {
	page, pageSize = domain.NormalizeImportPage(page, pageSize)
	return s.repo.ListImports(ctx, a, page, pageSize)
}

// GetImport 获取导入。
func (s *Service) GetImport(ctx context.Context, a domain.Identity, id string) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.GetImport(ctx, a, id)
}

// ImportRows 导入明细行。
func (s *Service) ImportRows(ctx context.Context, a domain.Identity, id string, page, pageSize int) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	page, pageSize = domain.NormalizeImportPage(page, pageSize)
	return s.repo.ImportRows(ctx, a, id, page, pageSize)
}

// EditImport 编辑导入。
func (s *Service) EditImport(ctx context.Context, a domain.Identity, id string, body domain.Object, commit bool) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.EditImport(ctx, a, id, body, commit)
}

// ImportRemovalPreview 导入撤回清理预览。
func (s *Service) ImportRemovalPreview(ctx context.Context, a domain.Identity, id string) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.ImportRemovalPreview(ctx, a, id)
}

// RemoveImportHistory 移除导入历史记录。
func (s *Service) RemoveImportHistory(ctx context.Context, a domain.Identity, id string) (any, error) {
	if err := s.repo.ValidResourceID(id); err != nil {
		return nil, err
	}
	return s.repo.RemoveImportHistory(ctx, a, id)
}

// UploadImport 上传导入。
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

// DownloadImport 下载导入。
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
