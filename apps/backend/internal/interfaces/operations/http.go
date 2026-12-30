package operations

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	app "seller-ops/backend/internal/application/operations"
	domain "seller-ops/backend/internal/domain/operations"
	"seller-ops/contracts/sellerops/ecom/v1/ecomv1connect"
)

// Handler 提供电商模块的 Connect RPC 与健康/契约 HTTP 适配器。
type Handler struct {
	ecomv1connect.UnimplementedEcomServiceHandler
	app    *app.Service
	secret string
}

// NewHandler 创建电商接口适配层处理器。
func NewHandler(svc *app.Service, secret string) *Handler {
	return &Handler{app: svc, secret: secret}
}

// writeJSON 输出 JSON 响应并将领域错误映射为 HTTP 状态码。
func writeJSON(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		var de domain.Error
		status := 502
		message := "外部服务处理失败，请检查配置或稍后重试"
		if errors.As(err, &de) {
			status = de.Status
			message = de.Message
		}
		log.Printf("ecom operation failed: %T", err)
		w.WriteHeader(status)
		v = domain.Obj{"detail": message}
	}
	_ = json.NewEncoder(w).Encode(v)
}

// rpcIdentity 保存经内部 HMAC 校验后的用户与工作区标识。
type rpcIdentity struct {
	UserID      int64
	WorkspaceID int64
}

// authenticate 校验内部请求头中的 HMAC 签名、工作区与时间窗。
func (h *Handler) authenticate(r *http.Request) (rpcIdentity, error) {
	user, err := strconv.ParseInt(r.Header.Get("x-seller-user"), 10, 64)
	if err != nil || user <= 0 {
		return rpcIdentity{}, domain.NewError(401, "请先登录")
	}
	workspace, err := strconv.ParseInt(r.Header.Get("x-seller-workspace"), 10, 64)
	if err != nil || workspace <= 0 {
		return rpcIdentity{}, domain.NewError(403, "请先加入公司工作区")
	}
	stamp := r.Header.Get("x-ecom-time")
	ts, err := strconv.ParseInt(stamp, 10, 64)
	now := time.Now().Unix()
	if err != nil || ts < now-60 || ts > now+60 {
		return rpcIdentity{}, domain.NewError(401, "身份签名过期")
	}
	mac := hmac.New(sha256.New, []byte(h.secret))
	mac.Write([]byte(strings.Join([]string{stamp, r.Method, r.URL.RequestURI(), strconv.FormatInt(user, 10), strconv.FormatInt(workspace, 10)}, "\n")))
	signature, err := hex.DecodeString(r.Header.Get("x-ecom-signature"))
	if len(h.secret) < 32 || err != nil || !hmac.Equal(mac.Sum(nil), signature) {
		return rpcIdentity{}, domain.NewError(401, "身份签名无效")
	}
	return rpcIdentity{UserID: user, WorkspaceID: workspace}, nil
}

// HTTPHandler 返回挂载 Connect RPC、/openapi.json 与 /health 的路由器。
func (h *Handler) HTTPHandler() http.Handler {
	mux := http.NewServeMux()
	h.registerRPC(mux)
	mux.HandleFunc("GET /openapi.json", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, APIContract(), nil)
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := h.app.Health(ctx); err != nil {
			w.WriteHeader(503)
			return
		}
		writeJSON(w, domain.Obj{"status": "ok", "version": "2.0.0", "runtime": "go"}, nil)
	})
	return mux
}
