package application

import (
	"context"
	"errors"
	"testing"

	"seller-ops/backend/internal/domain/selection/screening"
)

type stubRepo struct {
	Repository // embed interface for uncalled methods

	validIDErr       error
	getImportErr     error
	listImportsPage  int
	listImportsSize  int
	importRowsPage   int
	importRowsSize   int
	downloadImportFn func(ctx context.Context, a domain.Identity, id, kind string) (*domain.FileDownload, error)
	downloadExportFn func(ctx context.Context, a domain.Identity, id string) (*domain.FileDownload, error)
	uploadFn         func(ctx context.Context, a domain.Identity, in domain.UploadImportInput) (any, error)
}

func (s *stubRepo) ValidResourceID(string) error { return s.validIDErr }
func (s *stubRepo) GetImport(context.Context, domain.Identity, string) (any, error) {
	if s.getImportErr != nil {
		return nil, s.getImportErr
	}
	return domain.Object{"id": "1"}, nil
}
func (s *stubRepo) ListImports(_ context.Context, _ domain.Identity, page, pageSize int) (*domain.ImportList, error) {
	s.listImportsPage = page
	s.listImportsSize = pageSize
	return &domain.ImportList{Page: page, PageSize: pageSize}, nil
}
func (s *stubRepo) ImportRows(_ context.Context, _ domain.Identity, _ string, page, pageSize int) (any, error) {
	s.importRowsPage = page
	s.importRowsSize = pageSize
	return domain.Object{"page": page, "page_size": pageSize}, nil
}
func (s *stubRepo) UploadImport(ctx context.Context, a domain.Identity, in domain.UploadImportInput) (any, error) {
	return s.uploadFn(ctx, a, in)
}
func (s *stubRepo) DownloadImport(ctx context.Context, a domain.Identity, id, kind string) (*domain.FileDownload, error) {
	return s.downloadImportFn(ctx, a, id, kind)
}
func (s *stubRepo) DownloadExport(ctx context.Context, a domain.Identity, id string) (*domain.FileDownload, error) {
	return s.downloadExportFn(ctx, a, id)
}

func TestService_NormalizesImportPagination(t *testing.T) {
	repo := &stubRepo{}
	svc := NewService(repo)
	id := domain.Identity{User: 1, Tenant: 1, Role: "owner"}

	if _, err := svc.ListImports(context.Background(), id, -5, 999); err != nil {
		t.Fatalf("ListImports error: %v", err)
	}
	if repo.listImportsPage != 1 || repo.listImportsSize != 100 {
		t.Fatalf("ListImports normalized to (%d, %d), want (1, 100)", repo.listImportsPage, repo.listImportsSize)
	}

	if _, err := svc.ImportRows(context.Background(), id, "10", 0, 0); err != nil {
		t.Fatalf("ImportRows error: %v", err)
	}
	if repo.importRowsPage != 1 || repo.importRowsSize != 50 {
		t.Fatalf("ImportRows normalized to (%d, %d), want (1, 50)", repo.importRowsPage, repo.importRowsSize)
	}
}

func TestService_DownloadGuards(t *testing.T) {
	id := domain.Identity{User: 1, Tenant: 1, Role: "owner"}

	// Invalid ID blocks DownloadImport & DownloadExport before hitting repo download
	invalidErr := domain.Invalid("无效ID")
	called := false
	repo := &stubRepo{
		validIDErr: invalidErr,
		downloadImportFn: func(context.Context, domain.Identity, string, string) (*domain.FileDownload, error) {
			called = true
			return nil, nil
		},
		downloadExportFn: func(context.Context, domain.Identity, string) (*domain.FileDownload, error) {
			called = true
			return nil, nil
		},
	}
	svc := NewService(repo)
	if _, err := svc.DownloadImport(context.Background(), id, "bad", "source"); !errors.Is(err, invalidErr) {
		t.Fatalf("DownloadImport err = %v, want %v", err, invalidErr)
	}
	if _, err := svc.DownloadExport(context.Background(), id, "bad"); !errors.Is(err, invalidErr) {
		t.Fatalf("DownloadExport err = %v, want %v", err, invalidErr)
	}
	if called {
		t.Fatalf("expected repo download not to be called when ID is invalid")
	}

	// Missing import blocks DownloadImport
	notFoundErr := domain.NotFound("导入批次不存在")
	repo2 := &stubRepo{
		getImportErr: notFoundErr,
		downloadImportFn: func(context.Context, domain.Identity, string, string) (*domain.FileDownload, error) {
			called = true
			return nil, nil
		},
	}
	svc2 := NewService(repo2)
	if _, err := svc2.DownloadImport(context.Background(), id, "99", "errors"); !errors.Is(err, notFoundErr) {
		t.Fatalf("DownloadImport err = %v, want %v", err, notFoundErr)
	}
	if called {
		t.Fatalf("expected repo download not to be called when import does not exist")
	}
}

func TestService_TransportAgnosticUploadAndDownload(t *testing.T) {
	id := domain.Identity{User: 1, Tenant: 1, Role: "owner"}
	wantDL := &domain.FileDownload{FileName: "import-errors.csv", ContentType: "text/csv; charset=utf-8", Data: []byte("ok")}
	repo := &stubRepo{
		uploadFn: func(_ context.Context, _ domain.Identity, in domain.UploadImportInput) (any, error) {
			if in.FileName != "sample.csv" || len(in.Raw) != 4 {
				t.Fatalf("unexpected upload input: %+v", in)
			}
			return domain.Object{"job_id": "42", "state": "queued"}, nil
		},
		downloadImportFn: func(context.Context, domain.Identity, string, string) (*domain.FileDownload, error) {
			return wantDL, nil
		},
	}
	svc := NewService(repo)
	res, err := svc.UploadImport(context.Background(), id, domain.UploadImportInput{
		FileName: "sample.csv",
		Raw:      []byte("a,b\n"),
	})
	if err != nil {
		t.Fatalf("UploadImport error: %v", err)
	}
	if obj, ok := res.(domain.Object); !ok || obj["job_id"] != "42" {
		t.Fatalf("unexpected upload response: %#v", res)
	}
	dl, err := svc.DownloadImport(context.Background(), id, "1", "errors")
	if err != nil || dl != wantDL {
		t.Fatalf("DownloadImport = (%v, %v), want (%v, nil)", dl, err, wantDL)
	}
}

func TestService_DomainGuardsBeforeRepo(t *testing.T) {
	id := domain.Identity{User: 1, Tenant: 1, Role: "owner"}
	repo := &stubRepo{}
	svc := NewService(repo)

	// Invalid trademark filter blocked in application layer
	if _, err := svc.TrademarkOptions(context.Background(), id, domain.QueryParams{"trademark": {"99"}}); err == nil {
		t.Fatalf("expected invalid trademark filter error")
	}

	// Invalid upload extension blocked in application layer
	if _, err := svc.UploadImport(context.Background(), id, domain.UploadImportInput{
		FileName: "malware.exe",
		Raw:      []byte("abc"),
	}); err == nil {
		t.Fatalf("expected unsupported extension error")
	}

	// Oversized upload blocked in application layer
	if _, err := svc.UploadImport(context.Background(), id, domain.UploadImportInput{
		FileName: "huge.csv",
		Raw:      make([]byte, domain.MaxUploadBytes+1),
	}); err == nil {
		t.Fatalf("expected payload too large error")
	}

	// Invalid download kind blocked in application layer
	if _, err := svc.DownloadImport(context.Background(), id, "1", "unknown_kind"); err == nil {
		t.Fatalf("expected not found error for unknown download kind")
	}

	// Invalid review decision blocked in application layer
	if _, err := svc.ReviewProduct(context.Background(), id, "1", domain.ReviewProductCommand{
		Status: "bogus_decision",
	}); err == nil {
		t.Fatalf("expected invalid review decision error")
	}

	// Invalid screening policy blocked in application layer
	if _, err := svc.CreateConfig(context.Background(), id, domain.CreateConfigCommand{
		Kind:   domain.ConfigScreening,
		Config: domain.Object{"minimum_occurrences": 999},
	}); err == nil {
		t.Fatalf("expected invalid policy config error")
	}
}
