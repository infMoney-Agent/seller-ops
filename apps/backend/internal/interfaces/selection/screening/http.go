package interfaces

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	researchapp "seller-ops/backend/internal/application/selection/research"
	"seller-ops/backend/internal/application/selection/screening"
	researchdomain "seller-ops/backend/internal/domain/selection/research"
	"seller-ops/backend/internal/domain/selection/screening"
	researchiface "seller-ops/backend/internal/interfaces/selection/research"
	"seller-ops/backend/internal/screening/data"
)

const ResearchRPCPrefix = researchiface.ResearchRPCPrefix

// Domain bridges for transport handlers
type (
	Object                  = domain.Object
	identity                = domain.Identity
	domainError             = domain.Error
	ConfigKind              = domain.ConfigKind
	JobSubmission           = domain.JobSubmission
	ProductSelectionCommand = domain.ProductSelectionCommand
	EnqueueScreenCommand    = domain.EnqueueScreenCommand
	QueueProfitBatchCommand = domain.QueueProfitBatchCommand
	ImportListRecord        = domain.ImportListRecord
	ImportList              = domain.ImportList
)

const (
	errUnauthenticated   = domain.ErrUnauthenticated
	errForbidden         = domain.ErrForbidden
	errNotFound          = domain.ErrNotFound
	errConflict          = domain.ErrConflict
	errPayloadTooLarge   = domain.ErrPayloadTooLarge
	errValidation        = domain.ErrValidation
	errInternal          = domain.ErrInternal
	ConfigScreening      = domain.ConfigScreening
	ConfigProfitTemplate = domain.ConfigProfitTemplate
)

// uuid 生成随机 UUID 字符串。
func uuid() string { return domain.UUID() }

// str 将任意值安全转换为字符串。
func str(v any) string { return domain.Str(v) }

// integer 将任意值安全转换为 int64 整数。
func integer(v any) int64 { return domain.Integer(v) }

// encoded 将对象序列化为紧凑 JSON 字节。
func encoded(v any) []byte { return domain.Encoded(v) }

// decodeObject 将 JSON 字节反序列化为通用对象映射。
func decodeObject(raw []byte) Object { return domain.DecodeObject(raw) }

// publicJSON 递归清洗并规范化对外输出的 JSON 数据结构。
func publicJSON(v any) any { return domain.PublicJSON(v) }

// unauthenticated 构造未认证（401）领域错误。
func unauthenticated(m string) error { return domain.Unauthenticated(m) }

// forbidden 构造无权限（403）领域错误。
func forbidden(m string) error { return domain.Forbidden(m) }

// notFound 构造资源不存在（404）领域错误。
func notFound(m string) error { return domain.NotFound(m) }

// conflict 构造并发或状态冲突（409）领域错误。
func conflict(m string) error { return domain.Conflict(m) }

// payloadTooLarge 构造请求体过大（413）领域错误。
func payloadTooLarge(m string) error { return domain.PayloadTooLarge(m) }

// invalid 构造参数校验失败（422）领域错误。
func invalid(m string) error { return domain.Invalid(m) }

// internalFailure 构造内部服务错误（500）。
func internalFailure(m string) error { return domain.InternalFailure(m) }

// httpStatusForKind 处理接口请求：HTTP状态用于类型。
func httpStatusForKind(k domain.ErrorKind) int { return domain.HTTPStatusForKind(k) }

// normalizeImportPage 归一化导入分页。
func normalizeImportPage(p, n int) (int, int) { return domain.NormalizeImportPage(p, n) }

// validateMutationBody 校验变更操作请求体。
func validateMutationBody(b Object, numIDs ...bool) error {
	return domain.ValidateMutationBody(b, numIDs...)
}

// buildIdempotencyHash 构建幂等哈希值。
func buildIdempotencyHash(method, path, query string, body Object) string {
	return domain.BuildIdempotencyHash(method, path, query, body)
}

// parseReviewCommand 解析复核/评论领域命令。
func parseReviewCommand(b Object) domain.ReviewProductCommand { return domain.ParseReviewCommand(b) }

// parseCategoryCommand 解析类目领域命令。
func parseCategoryCommand(b Object) domain.UpdateCategoryCommand {
	return domain.ParseCategoryCommand(b)
}

// parseParametersCommand 解析参数领域命令。
func parseParametersCommand(b Object) domain.UpdateParametersCommand {
	return domain.ParseParametersCommand(b)
}

// parseCalculateProfitCommand 解析测算利润领域命令。
func parseCalculateProfitCommand(b Object) domain.CalculateProfitCommand {
	return domain.ParseCalculateProfitCommand(b)
}

// parseSaveProfitCommand 解析保存利润领域命令。
func parseSaveProfitCommand(b Object) domain.SaveProfitScenarioCommand {
	return domain.ParseSaveProfitCommand(b)
}

// parseCreateConfigCommand 解析创建配置领域命令。
func parseCreateConfigCommand(k ConfigKind, b Object) domain.CreateConfigCommand {
	return domain.ParseCreateConfigCommand(k, b)
}

// parseTestPolicyCommand 解析试跑验证初筛策略领域命令。
func parseTestPolicyCommand(b Object) domain.TestPolicyCommand {
	return domain.ParseTestPolicyCommand(b)
}

// parsePreviewBatchCommand 解析预览批次领域命令。
func parsePreviewBatchCommand(b Object) domain.PreviewBatchCommand {
	return domain.ParsePreviewBatchCommand(b)
}

// parseSelectionCommand 解析商品选择集领域命令。
func parseSelectionCommand(b Object) domain.ProductSelectionCommand {
	return domain.ParseSelectionCommand(b)
}

// parseEnqueueScreenCommand 解析入队初筛领域命令。
func parseEnqueueScreenCommand(b Object) domain.EnqueueScreenCommand {
	return domain.ParseEnqueueScreenCommand(b)
}

// parseQueueProfitCommand 解析入队利润领域命令。
func parseQueueProfitCommand(b Object) domain.QueueProfitBatchCommand {
	return domain.ParseQueueProfitCommand(b)
}

type identityKey struct{}

// Handler exposes screening HTTP + Connect RPC endpoints backed by application.Service.
type Handler struct {
	app         *application.Service
	cfg         domain.Config
	researchSvc *researchapp.Service
}

type service = Handler

// NewHandler 创建 HTTP 与 Connect RPC 传输处理器。
func NewHandler(app *application.Service, cfg domain.Config, researchSvc *researchapp.Service) *Handler {
	return &Handler{app: app, cfg: cfg, researchSvc: researchSvc}
}

// actor 从请求上下文中提取当前操作人身份。
func actor(r *http.Request) identity { return r.Context().Value(identityKey{}).(identity) }

// respond 统一编码并输出 JSON 响应或错误状态。
func respond(w http.ResponseWriter, v any, e error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if e != nil {
		status := 500
		message := "初筛服务处理失败"
		var d domainError
		if errors.As(e, &d) {
			status = httpStatusForKind(d.Kind())
			message = d.Msg()
		} else {
			log.Printf("screening request failed: %T", e)
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(Object{"code": http.StatusText(status), "message": message, "request_id": uuid()})
		return
	}
	_ = json.NewEncoder(w).Encode(publicJSON(v))
}

// VerifyIdentity 校验内部服务调用的 HMAC 身份签名。
func VerifyIdentity(r *http.Request, secret string, now time.Time) (identity, error) {
	return verifyIdentity(r, secret, now)
}

// verifyIdentity 校验内部服务调用的 HMAC 身份签名。
func verifyIdentity(r *http.Request, secret string, now time.Time) (identity, error) {
	var a identity
	var e error
	a.User, e = strconv.ParseInt(r.Header.Get("x-seller-user"), 10, 64)
	if e != nil || a.User <= 0 {
		return a, unauthenticated("身份签名无效")
	}
	a.Tenant, e = strconv.ParseInt(r.Header.Get("x-seller-workspace"), 10, 64)
	if e != nil || a.Tenant <= 0 {
		return a, unauthenticated("身份签名无效")
	}
	a.Role = r.Header.Get("x-seller-role")
	if a.Role != "owner" && a.Role != "member" {
		return a, forbidden("工作区角色无效")
	}
	stamp := r.Header.Get("x-screening-time")
	ts, e := strconv.ParseInt(stamp, 10, 64)
	if e != nil || ts < now.Unix()-60 || ts > now.Unix()+60 {
		return a, unauthenticated("身份签名已过期")
	}
	message := strings.Join([]string{stamp, r.Method, r.URL.RequestURI(), r.Header.Get("x-seller-user"), r.Header.Get("x-seller-workspace"), a.Role}, "\n")
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(message))
	signature, e := hex.DecodeString(r.Header.Get("x-screening-signature"))
	if len(secret) < 32 || e != nil || !hmac.Equal(mac.Sum(nil), signature) {
		return a, unauthenticated("身份签名无效")
	}
	return a, nil
}

// HTTPHandler 构建并注册全部 HTTP 与 Connect RPC 路由处理器。
func (s *Handler) HTTPHandler() http.Handler {
	mux := http.NewServeMux()
	s.registerImportsRPC(mux)
	s.registerScreeningRPC(mux)
	if s.researchSvc != nil {
		resolveActor := func(ctx context.Context) (researchapp.Actor, error) {
			a, err := rpcActor(ctx)
			if err != nil {
				return researchapp.Actor{}, researchdomain.Unauthenticated("身份签名无效")
			}
			wsID, err := s.app.ResolveWorkspaceID(ctx, a)
			if err != nil {
				return researchapp.Actor{}, researchdomain.Unavailable("无法解析工作区", err)
			}
			actorID := fmt.Sprintf("user-%d", a.User)
			return researchapp.Actor{
				WorkspaceID: wsID,
				UserID:      a.User,
				ActorID:     actorID,
				DisplayName: actorID,
				Role:        a.Role,
			}, nil
		}
		researchConnect := researchiface.NewConnectHandler(s.researchSvc, resolveActor)
		researchConnect.Register(mux, s.authenticatedRPC)
		researchImportHTTP := researchiface.NewImportHTTPHandler(s.researchSvc, resolveActor)
		mux.Handle("POST /api/v1/research/imports/preview", s.authenticatedRPC(http.HandlerFunc(researchImportHTTP.ServePreview)))
	}
	mux.HandleFunc("GET /openapi.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(data.OpenAPI)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if e := s.app.Ping(ctx); e != nil {
			w.WriteHeader(503)
			return
		}
		respond(w, Object{"status": "ok", "service": "screening-go"}, nil)
	})
	mux.HandleFunc("/api/v1/screening/", func(w http.ResponseWriter, r *http.Request) {
		a, e := verifyIdentity(r, s.cfg.Secret, time.Now())
		if e != nil {
			respond(w, nil, e)
			return
		}
		r = r.WithContext(context.WithValue(r.Context(), identityKey{}, a))
		defer func() {
			if v := recover(); v != nil {
				log.Printf("screening panic: %T", v)
				respond(w, nil, internalFailure("服务处理失败"))
			}
		}()
		v, e := s.route(w, r)
		if v != nil || e != nil {
			if e == nil && r.Method == "POST" {
				if sub, ok := v.(*JobSubmission); ok && sub.JobID != "" && sub.State == "queued" {
					w.Header().Set("Content-Type", "application/json; charset=utf-8")
					w.Header().Set("Cache-Control", "no-store")
					w.WriteHeader(http.StatusAccepted)
				} else if result, ok := v.(map[string]any); ok && result["job_id"] != nil && result["state"] == "queued" {
					w.Header().Set("Content-Type", "application/json; charset=utf-8")
					w.Header().Set("Cache-Control", "no-store")
					w.WriteHeader(http.StatusAccepted)
				}
			}
			respond(w, v, e)
		}
	})
	return mux
}

// Route 分发初筛 HTTP 文件上传与下载路由。
func (s *Handler) Route(w http.ResponseWriter, r *http.Request, a identity) (any, error) {
	return s.route(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, a)))
}

// HandleUpload 解析初筛 Multipart 文件上传并交由应用层入队。
func (s *Handler) HandleUpload(w http.ResponseWriter, r *http.Request, a identity) (any, error) {
	r.Body = http.MaxBytesReader(w, r.Body, domain.MaxUploadBytes+64*1024)
	if e := r.ParseMultipartForm(1024 * 1024); e != nil {
		return nil, payloadTooLarge("文件请求无效或超过30MB")
	}
	defer r.MultipartForm.RemoveAll()
	f, header, e := r.FormFile("file")
	if e != nil {
		return nil, invalid("请选择文件")
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, domain.MaxUploadBytes+1))
	if e != nil {
		return nil, e
	}
	if len(raw) > domain.MaxUploadBytes {
		return nil, payloadTooLarge("文件超过30MB")
	}
	fields := Object{}
	for _, key := range []string{"source_period", "observed_on", "period_type", "period_start", "period_end", "source_type", "default_sales_scope"} {
		fields[key] = r.FormValue(key)
	}
	return s.app.UploadImport(r.Context(), a, domain.UploadImportInput{
		FileName:   header.Filename,
		Raw:        raw,
		FormFields: fields,
	})
}

// serveFileDownload 将领域文件下载描述符流式输出到 HTTP 响应。
func serveFileDownload(w http.ResponseWriter, r *http.Request, dl *domain.FileDownload) error {
	if dl == nil {
		return notFound("文件不存在")
	}
	if dl.FilePath != "" {
		file, e := os.Open(dl.FilePath)
		if e != nil {
			return notFound("文件不存在")
		}
		defer file.Close()
		info, e := file.Stat()
		if e != nil {
			return e
		}
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(dl.FileName)}))
		w.Header().Set("Cache-Control", "no-store")
		http.ServeContent(w, r, dl.FileName, info.ModTime(), file)
		return nil
	}
	if dl.ContentType != "" {
		w.Header().Set("Content-Type", dl.ContentType)
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(dl.FileName)}))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(dl.Data)
	return nil
}

// route 内部处理初筛 HTTP 文件上传与下载请求。
func (s *Handler) route(w http.ResponseWriter, r *http.Request) (any, error) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/screening/"), "/")
	parts := strings.Split(path, "/")
	a := actor(r)
	if r.Method == "POST" && path == "imports" {
		return s.HandleUpload(w, r, a)
	}
	if r.Method == "GET" && len(parts) == 3 && parts[0] == "imports" && (parts[2] == "source" || parts[2] == "errors") {
		dl, err := s.app.DownloadImport(r.Context(), a, parts[1], parts[2])
		if err != nil {
			return nil, err
		}
		return nil, serveFileDownload(w, r, dl)
	}
	if r.Method == "GET" && len(parts) == 3 && parts[0] == "exports" && parts[2] == "download" {
		dl, err := s.app.DownloadExport(r.Context(), a, parts[1])
		if err != nil {
			return nil, err
		}
		return nil, serveFileDownload(w, r, dl)
	}
	return nil, notFound("初筛接口不存在")
}

// Thin delegations from Connect RPC handlers to application.Service
// validResourceID 校验有效性：资源ID。
func (s *Handler) validResourceID(id string) error { return s.app.ValidResourceID(id) }

// validateMutationBody 校验变更操作请求体。
func (s *Handler) validateMutationBody(body Object) error { return validateMutationBody(body, true) }

// summaryUsecase 汇总统计用例。
func (s *Handler) summaryUsecase(ctx context.Context, a identity, params url.Values) (any, error) {
	return s.app.Summary(ctx, a, domain.QueryParams(params))
}

// productsUsecase 处理接口请求：商品列表用例。
func (s *Handler) productsUsecase(ctx context.Context, a identity, params url.Values, _ string) (any, error) {
	return s.app.ListProducts(ctx, a, domain.QueryParams(params))
}

// getProductUsecase 获取商品用例。
func (s *Handler) getProductUsecase(ctx context.Context, a identity, id string) (any, error) {
	return s.app.GetProduct(ctx, a, id)
}

// getProductFamilyUsecase 获取商品父子体家族用例。
func (s *Handler) getProductFamilyUsecase(ctx context.Context, a identity, id string, q url.Values) (any, error) {
	return s.app.GetProductFamily(ctx, a, id, domain.QueryParams(q))
}

// getProductMonthlyUsecase 获取商品月度时序用例。
func (s *Handler) getProductMonthlyUsecase(ctx context.Context, a identity, id string, q url.Values) (any, error) {
	return s.app.GetProductMonthly(ctx, a, id, domain.QueryParams(q))
}

// listProductObservationsUsecase 查询列表：商品观测记录用例。
func (s *Handler) listProductObservationsUsecase(ctx context.Context, a identity, id string, q url.Values) (any, error) {
	return s.app.ListProductObservations(ctx, a, id, domain.QueryParams(q))
}

// getProductObservationSourceUsecase 获取商品观测记录来源数据用例。
func (s *Handler) getProductObservationSourceUsecase(ctx context.Context, a identity, id, rowID string) (any, error) {
	return s.app.GetProductObservationSource(ctx, a, id, rowID)
}

// listProductHistoryUsecase 查询列表：商品历史记录用例。
func (s *Handler) listProductHistoryUsecase(ctx context.Context, a identity, id string, q url.Values) (any, error) {
	return s.app.ListProductHistory(ctx, a, id, domain.QueryParams(q))
}

// listProductReferencesUsecase 查询列表：商品参考期数据用例。
func (s *Handler) listProductReferencesUsecase(ctx context.Context, a identity, id string) (any, error) {
	return s.app.ListProductReferences(ctx, a, id)
}

// listProductProfitScenariosUsecase 查询列表：商品利润测算方案用例。
func (s *Handler) listProductProfitScenariosUsecase(ctx context.Context, a identity, id string, q url.Values) (any, error) {
	return s.app.ListProductProfitScenarios(ctx, a, id, domain.QueryParams(q))
}

// listParentMonthlyUsecase 查询列表：父体月度时序用例。
func (s *Handler) listParentMonthlyUsecase(ctx context.Context, a identity, q url.Values) (any, error) {
	return s.app.ListParentMonthly(ctx, a, domain.QueryParams(q))
}

// listMonthsUsecase 查询列表：月份列表用例。
func (s *Handler) listMonthsUsecase(ctx context.Context, a identity) (any, error) {
	return s.app.ListMonths(ctx, a)
}

// trademarkOptionsUsecase 处理接口请求：商标分类选项列表用例。
func (s *Handler) trademarkOptionsUsecase(ctx context.Context, a identity, p url.Values) (any, error) {
	return s.app.TrademarkOptions(ctx, a, domain.QueryParams(p))
}

// reviewWorkspaceUsecase 人工复核工作区用例。
func (s *Handler) reviewWorkspaceUsecase(ctx context.Context, a identity, p url.Values) (any, error) {
	return s.app.ReviewWorkspace(ctx, a, domain.QueryParams(p))
}

// reviewCategoriesUsecase 人工复核类目树用例。
func (s *Handler) reviewCategoriesUsecase(ctx context.Context, a identity, p url.Values) (any, error) {
	return s.app.ReviewCategories(ctx, a, domain.QueryParams(p))
}

// listReviewBatchesUsecase 查询列表：复核/评论批次列表用例。
func (s *Handler) listReviewBatchesUsecase(ctx context.Context, a identity, q url.Values) (any, error) {
	return s.app.ListReviewBatches(ctx, a, domain.QueryParams(q))
}

// getReviewBatchUsecase 获取复核/评论批次用例。
func (s *Handler) getReviewBatchUsecase(ctx context.Context, a identity, id string) (any, error) {
	return s.app.GetReviewBatch(ctx, a, id)
}

// reviewProduct 人工复核商品。
func (s *Handler) reviewProduct(ctx context.Context, a identity, id string, cmd domain.ReviewProductCommand) (Object, error) {
	return s.app.ReviewProduct(ctx, a, id, cmd)
}

// updateProductCategory 更新商品类目。
func (s *Handler) updateProductCategory(ctx context.Context, a identity, id string, cmd domain.UpdateCategoryCommand) (Object, error) {
	return s.app.UpdateProductCategory(ctx, a, id, cmd)
}

// updateProductParameters 更新商品参数。
func (s *Handler) updateProductParameters(ctx context.Context, a identity, id string, cmd domain.UpdateParametersCommand) (Object, error) {
	return s.app.UpdateProductParameters(ctx, a, id, cmd)
}

// previewBatch 预览批次。
func (s *Handler) previewBatch(ctx context.Context, a identity, cmd domain.PreviewBatchCommand) (any, error) {
	return s.app.PreviewBatch(ctx, a, cmd)
}

// applyBatch 应用批次。
func (s *Handler) applyBatch(ctx context.Context, a identity, id string, force bool) (*domain.BatchApplyResult, error) {
	return s.app.ApplyBatch(ctx, a, id, force)
}

// profitProductsUsecase 处理接口请求：利润商品列表用例。
func (s *Handler) profitProductsUsecase(ctx context.Context, a identity, p url.Values) (any, error) {
	return s.app.ProfitProducts(ctx, a, domain.QueryParams(p))
}

// calculateProfit 测算利润。
func (s *Handler) calculateProfit(ctx context.Context, a identity, cmd domain.CalculateProfitCommand) (*domain.ProfitCalculationResult, error) {
	return s.app.CalculateProfit(ctx, a, cmd)
}

// saveProfit 保存利润。
func (s *Handler) saveProfit(ctx context.Context, a identity, id string, cmd domain.SaveProfitScenarioCommand) (*domain.SavedProfitScenario, error) {
	return s.app.SaveProfit(ctx, a, id, cmd)
}

// queueProfit 入队利润。
func (s *Handler) queueProfit(ctx context.Context, a identity, cmd domain.QueueProfitBatchCommand) (*JobSubmission, error) {
	return s.app.QueueProfit(ctx, a, cmd)
}

// listConfigsUsecase 查询列表：配置列表用例。
func (s *Handler) listConfigsUsecase(ctx context.Context, a identity, kind string) (any, error) {
	return s.app.ListConfigs(ctx, a, kind)
}

// createConfig 创建配置。
func (s *Handler) createConfig(ctx context.Context, a identity, cmd domain.CreateConfigCommand) (*domain.ConfigRecord, error) {
	return s.app.CreateConfig(ctx, a, cmd)
}

// activatePolicy 启用初筛策略。
func (s *Handler) activatePolicy(ctx context.Context, a identity, id string) (any, error) {
	return s.app.ActivatePolicy(ctx, a, id)
}

// testPolicy 试跑验证初筛策略。
func (s *Handler) testPolicy(ctx context.Context, a identity, id string, cmd domain.TestPolicyCommand) (*domain.PolicyTestResult, error) {
	return s.app.TestPolicy(ctx, a, id, cmd)
}

// createScreenRunUsecase 创建初筛运行用例。
func (s *Handler) createScreenRunUsecase(ctx context.Context, a identity, cmd domain.EnqueueScreenCommand) (*JobSubmission, error) {
	return s.app.CreateScreenRun(ctx, a, cmd)
}

// importObject 导入对象。
func importObject(v any) Object {
	if value, ok := v.(map[string]any); ok {
		return value
	}
	return Object{}
}

// optionalImportString 提取可选导入字符串。
func optionalImportString(raw any) *string { return domain.OptionalImportString(raw) }

// importRecord 导入主记录。
func importRecord(row Object) ImportListRecord { return domain.ImportRecord(row) }

// importStructMap 导入结构体映射。
func importStructMap(value Object) (map[string]any, error) {
	var out map[string]any
	if err := json.Unmarshal(encoded(value), &out); err != nil {
		return nil, fmt.Errorf("invalid import extension: %w", err)
	}
	return out, nil
}

// listImports 查询列表：导入批次。
func (s *Handler) listImports(ctx context.Context, a identity, page, pageSize int) (*ImportList, error) {
	return s.app.ListImports(ctx, a, page, pageSize)
}

// getImport 获取导入。
func (s *Handler) getImport(ctx context.Context, a identity, id string) (Object, error) {
	v, err := s.app.GetImport(ctx, a, id)
	if err != nil {
		return nil, err
	}
	obj, _ := v.(Object)
	return obj, nil
}

// importRows 导入明细行。
func (s *Handler) importRows(ctx context.Context, a identity, id string, page, pageSize int) (any, error) {
	return s.app.ImportRows(ctx, a, id, page, pageSize)
}

// editImport 编辑导入。
func (s *Handler) editImport(ctx context.Context, a identity, id string, body Object, commit bool) (any, error) {
	return s.app.EditImport(ctx, a, id, body, commit)
}

// importRemovalPreview 导入撤回清理预览。
func (s *Handler) importRemovalPreview(ctx context.Context, a identity, id string) (any, error) {
	return s.app.ImportRemovalPreview(ctx, a, id)
}

// removeImportHistory 移除导入历史记录。
func (s *Handler) removeImportHistory(ctx context.Context, a identity, id string) (any, error) {
	return s.app.RemoveImportHistory(ctx, a, id)
}

// getPublicJob 获取对外后台任务。
func (s *Handler) getPublicJob(ctx context.Context, a identity, id string) (Object, error) {
	v, err := s.app.GetPublicJob(ctx, a, id)
	if err != nil {
		return nil, err
	}
	obj, _ := v.(Object)
	return obj, nil
}

// retryJob 重试后台任务。
func (s *Handler) retryJob(ctx context.Context, a identity, id string) (any, error) {
	return s.app.RetryJob(ctx, a, id)
}

// queueExport 入队导出。
func (s *Handler) queueExport(ctx context.Context, a identity, cmd ProductSelectionCommand) (*JobSubmission, error) {
	return s.app.QueueExport(ctx, a, cmd)
}
