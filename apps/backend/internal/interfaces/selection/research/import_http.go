package interfaces

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"github.com/google/uuid"
	"seller-ops/backend/internal/application/selection/research"
	"seller-ops/backend/internal/domain/selection/research"
)

type ImportHTTPHandler struct {
	svc          *application.Service
	resolveActor ActorResolver
}

// NewImportHTTPHandler 创建导入预览 HTTP 处理器。
func NewImportHTTPHandler(svc *application.Service, resolveActor ActorResolver) *ImportHTTPHandler {
	return &ImportHTTPHandler{svc: svc, resolveActor: resolveActor}
}

// ServePreview 处理调研导入文件的 Multipart 上传与预览请求。
func (h *ImportHTTPHandler) ServePreview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")

	// 1. 先鉴权，再读取文件
	actor, err := h.resolveActor(r.Context())
	if err != nil {
		writeHTTPError(w, err)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	r.Body = http.MaxBytesReader(w, r.Body, application.MaxImportFileBytes+64*1024)
	if err := r.ParseMultipartForm(2 * 1024 * 1024); err != nil {
		writeHTTPError(w, domain.ResourceExhausted("FILE_TOO_LARGE", "上传文件无效或超过 10 MiB 上限"))
		return
	}
	defer r.MultipartForm.RemoveAll()

	f, header, err := r.FormFile("file")
	if err != nil {
		writeHTTPError(w, domain.InvalidArgument("请选择要上传的文件", domain.FieldViolation{Field: "file", Description: "必填"}))
		return
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, application.MaxImportFileBytes+1))
	if err != nil {
		writeHTTPError(w, domain.Internal("读取上传文件失败", err))
		return
	}
	if len(data) > application.MaxImportFileBytes {
		writeHTTPError(w, domain.ResourceExhausted("FILE_TOO_LARGE", "上传文件超过 10 MiB 上限"))
		return
	}

	fileName := filepath.Base(header.Filename)
	marketplace := r.FormValue("marketplace")
	kind := r.FormValue("kind")
	mappingJSON := r.FormValue("mapping_json")

	table, err := h.svc.ParseImportTable(fileName, data, mappingJSON)
	if err != nil {
		writeHTTPError(w, err)
		return
	}

	sum := sha256.Sum256(data)
	res, err := h.svc.PreviewImport(ctx, actor, application.PreviewImportInput{
		Marketplace: marketplace,
		Kind:        kind,
		FileName:    fileName,
		FileSHA256:  hex.EncodeToString(sum[:]),
		Table:       table,
	})
	if err != nil {
		writeHTTPError(w, err)
		return
	}

	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"batch_id":      strconv.FormatUint(res.BatchID, 10),
		"preview_token": res.PreviewToken,
		"status":        res.Status,
	})
}

// writeHTTPError 将领域错误写入标准 HTTP JSON 错误响应。
func writeHTTPError(w http.ResponseWriter, err error) {
	traceID := uuid.NewString()
	status := http.StatusInternalServerError
	code := "internal"
	reason := "INTERNAL"
	msg := "调研服务处理失败"
	var violations []domain.FieldViolation

	var de *domain.Error
	if errors.As(err, &de) {
		reason = de.Reason
		msg = de.Message
		violations = de.Violations
		switch de.Code {
		case domain.CodeUnauthenticated:
			status, code = http.StatusUnauthorized, "unauthenticated"
		case domain.CodePermissionDenied:
			status, code = http.StatusForbidden, "permission_denied"
		case domain.CodeNotFound:
			status, code = http.StatusNotFound, "not_found"
		case domain.CodeInvalidArgument:
			status, code = http.StatusBadRequest, "invalid_argument"
		case domain.CodeFailedPrecondition:
			status, code = http.StatusPreconditionFailed, "failed_precondition"
		case domain.CodeAborted:
			status, code = http.StatusConflict, "aborted"
		case domain.CodeAlreadyExists:
			status, code = http.StatusConflict, "already_exists"
		case domain.CodeResourceExhausted:
			status, code = http.StatusRequestEntityTooLarge, "resource_exhausted"
		case domain.CodeUnavailable:
			status, code = http.StatusServiceUnavailable, "unavailable"
		}
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"code":             code,
		"reason":           reason,
		"message":          msg,
		"field_violations": violations,
		"trace_id":         traceID,
	})
}
