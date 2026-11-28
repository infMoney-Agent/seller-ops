package screening

import (
	"context"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func (s *service) queueExport(ctx context.Context, a identity, cmd ProductSelectionCommand) (*JobSubmission, error) {
	return s.gormQueueExport(ctx, a, cmd)
}

func (s *service) queueProfit(ctx context.Context, a identity, cmd QueueProfitBatchCommand) (*JobSubmission, error) {
	return s.gormQueueProfit(ctx, a, cmd)
}

func (s *service) serveStored(w http.ResponseWriter, r *http.Request, key, name string) error {
	root, e := filepath.Abs(s.cfg.Storage)
	if e != nil {
		return e
	}
	target := filepath.Join(root, filepath.FromSlash(key))
	relative, e := filepath.Rel(root, target)
	if e != nil || strings.HasPrefix(relative, "..") || filepath.IsAbs(relative) {
		return notFound("文件不存在")
	}
	file, e := os.Open(target)
	if e != nil {
		return notFound("文件不存在")
	}
	defer file.Close()
	info, e := file.Stat()
	if e != nil {
		return e
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(name)}))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, name, info.ModTime(), file)
	return nil
}

func (s *service) importDownload(w http.ResponseWriter, r *http.Request, id, kind string) (any, error) {
	return s.gormImportDownload(w, r, id, kind)
}

func (s *service) retryJob(ctx context.Context, a identity, id string) (any, error) {
	return s.gormRetryJob(ctx, a, id)
}
