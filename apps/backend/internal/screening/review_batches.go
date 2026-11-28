package screening

import "context"

func (s *service) previewBatch(ctx context.Context, a identity, cmd PreviewBatchCommand) (*ReviewBatchPayload, error) {
	return s.gormPreviewBatch(ctx, a, cmd)
}

func (s *service) applyBatch(ctx context.Context, a identity, id string, undo bool) (any, error) {
	return s.gormApplyBatch(ctx, a, id, undo)
}
