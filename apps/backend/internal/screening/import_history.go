package screening

import "context"

func (s *service) importRemovalPreview(ctx context.Context, a identity, id string) (any, error) {
	return s.gormImportRemovalPreview(ctx, a, id)
}

func (s *service) removeImportHistory(ctx context.Context, a identity, id string) (any, error) {
	return s.gormRemoveImportHistory(ctx, a, id)
}
