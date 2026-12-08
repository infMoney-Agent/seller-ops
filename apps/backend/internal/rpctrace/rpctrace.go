package rpctrace

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"math"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
)

const (
	// HeaderTraceID 请求与响应传递的链路追踪标识头。
	HeaderTraceID = "x-trace-id"
	// HeaderCaller 调用方服务标识头。
	HeaderCaller = "x-rpc-caller"
)

type traceIDKey struct{}

var defaultLogger = slog.New(slog.NewJSONHandler(os.Stderr, nil))

// TraceIDFromContext 从上下文读取当前 RPC 链路追踪 ID。
func TraceIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(traceIDKey{}).(string)
	return id
}

// WithTraceID 将链路追踪 ID 写入上下文。
func WithTraceID(ctx context.Context, traceID string) context.Context {
	return context.WithValue(ctx, traceIDKey{}, traceID)
}

// EnsureTraceID 优先复用合法的请求头 trace_id，缺失时生成 32 位十六进制随机 ID。
func EnsureTraceID(header http.Header) string {
	if header != nil {
		if raw := strings.TrimSpace(header.Get(HeaderTraceID)); raw != "" && len(raw) <= 128 {
			return raw
		}
	}
	var buf [16]byte
	_, _ = rand.Read(buf[:])
	return hex.EncodeToString(buf[:])
}

// ExtractCaller 从请求头和远端地址提取调用方描述信息。
func ExtractCaller(header http.Header, peerAddr string) (caller, userID, workspaceID string) {
	if header != nil {
		caller = strings.TrimSpace(header.Get(HeaderCaller))
		userID = firstNonEmpty(header.Get("x-screening-user"), header.Get("x-seller-user"))
		workspaceID = strings.TrimSpace(header.Get("x-screening-workspace"))
	}
	if caller == "" {
		if host, _, err := net.SplitHostPort(strings.TrimSpace(peerAddr)); err == nil && host != "" {
			caller = host
		} else if trimmed := strings.TrimSpace(peerAddr); trimmed != "" {
			caller = trimmed
		} else {
			caller = "unknown"
		}
	}
	return caller, userID, workspaceID
}

// firstNonEmpty 返回首个非空去空白字符串。
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// durationMS 将耗时转换为保留两位小数的毫秒值。
func durationMS(d time.Duration) float64 {
	return math.Round(float64(d)/float64(time.Millisecond)*100) / 100
}

// Interceptor 返回记录所有 Unary Connect RPC 调用方、trace_id、延时与错误信息的拦截器。
func Interceptor(service string) connect.UnaryInterceptorFunc {
	return InterceptorWithLogger(service, defaultLogger)
}

// InterceptorWithLogger 使用指定 slog.Logger 创建 Connect RPC 追踪日志拦截器。
func InterceptorWithLogger(service string, logger *slog.Logger) connect.UnaryInterceptorFunc {
	if logger == nil {
		logger = defaultLogger
	}
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			start := time.Now()
			traceID := EnsureTraceID(req.Header())
			ctx = WithTraceID(ctx, traceID)
			caller, userID, workspaceID := ExtractCaller(req.Header(), req.Peer().Addr)
			procedure := req.Spec().Procedure

			resp, err := next(ctx, req)
			if err == nil && resp != nil {
				resp.Header().Set(HeaderTraceID, traceID)
			} else if err != nil {
				if ce := (*connect.Error)(nil); errors.As(err, &ce) && ce != nil {
					ce.Meta().Set(HeaderTraceID, traceID)
				}
			}

			elapsed := durationMS(time.Since(start))
			attrs := []any{
				"event", "rpc.server",
				"service", service,
				"trace_id", traceID,
				"procedure", procedure,
				"caller", caller,
				"duration_ms", elapsed,
			}
			if userID != "" {
				attrs = append(attrs, "user_id", userID)
			}
			if workspaceID != "" {
				attrs = append(attrs, "workspace_id", workspaceID)
			}
			if err != nil {
				attrs = append(attrs, "code", connect.CodeOf(err).String(), "error", err.Error())
				logger.Error("rpc_request", attrs...)
				return resp, err
			}
			attrs = append(attrs, "code", "ok")
			logger.Info("rpc_request", attrs...)
			return resp, nil
		}
	}
}

// LogAuthFailure 记录在进入 Connect 拦截器前因鉴权失败被拦截的 RPC 请求。
func LogAuthFailure(service string, w http.ResponseWriter, r *http.Request, start time.Time, err error) {
	traceID := EnsureTraceID(r.Header)
	w.Header().Set(HeaderTraceID, traceID)
	caller, userID, workspaceID := ExtractCaller(r.Header, r.RemoteAddr)
	attrs := []any{
		"event", "rpc.server",
		"service", service,
		"trace_id", traceID,
		"procedure", r.URL.Path,
		"caller", caller,
		"duration_ms", durationMS(time.Since(start)),
		"code", connect.CodeOf(err).String(),
		"error", err.Error(),
	}
	if userID != "" {
		attrs = append(attrs, "user_id", userID)
	}
	if workspaceID != "" {
		attrs = append(attrs, "workspace_id", workspaceID)
	}
	defaultLogger.Error("rpc_request", attrs...)
}
