package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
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
	rpcHeaderTraceID = "x-trace-id"
	rpcHeaderCaller  = "x-rpc-caller"
)

type authTraceIDKey struct{}

var authRPCLogger = slog.New(slog.NewJSONHandler(os.Stderr, nil))

func ensureAuthTraceID(header http.Header) string {
	if header != nil {
		if raw := strings.TrimSpace(header.Get(rpcHeaderTraceID)); raw != "" && len(raw) <= 128 {
			return raw
		}
	}
	var buf [16]byte
	_, _ = rand.Read(buf[:])
	return hex.EncodeToString(buf[:])
}

func extractAuthCaller(header http.Header, peerAddr string) string {
	if header != nil {
		if caller := strings.TrimSpace(header.Get(rpcHeaderCaller)); caller != "" {
			return caller
		}
	}
	if host, _, err := net.SplitHostPort(strings.TrimSpace(peerAddr)); err == nil && host != "" {
		return host
	}
	if trimmed := strings.TrimSpace(peerAddr); trimmed != "" {
		return trimmed
	}
	return "unknown"
}

func authRPCDurationMS(d time.Duration) float64 {
	return math.Round(float64(d)/float64(time.Millisecond)*100) / 100
}

func authRPCTraceInterceptor() connect.UnaryInterceptorFunc {
	return authRPCTraceInterceptorWithLogger(authRPCLogger)
}

func authRPCTraceInterceptorWithLogger(logger *slog.Logger) connect.UnaryInterceptorFunc {
	if logger == nil {
		logger = authRPCLogger
	}
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			start := time.Now()
			traceID := ensureAuthTraceID(req.Header())
			ctx = context.WithValue(ctx, authTraceIDKey{}, traceID)
			caller := extractAuthCaller(req.Header(), req.Peer().Addr)
			procedure := req.Spec().Procedure

			resp, err := next(ctx, req)
			if err == nil && resp != nil {
				resp.Header().Set(rpcHeaderTraceID, traceID)
			} else if err != nil {
				if ce := (*connect.Error)(nil); errors.As(err, &ce) && ce != nil {
					ce.Meta().Set(rpcHeaderTraceID, traceID)
				}
			}

			attrs := []any{
				"event", "rpc.server",
				"service", "auth",
				"trace_id", traceID,
				"procedure", procedure,
				"caller", caller,
				"duration_ms", authRPCDurationMS(time.Since(start)),
			}
			if identity, ok := ctx.Value(authRPCKey{}).(authRPCIdentity); ok && identity.Principal.UserID > 0 {
				attrs = append(attrs, "user_id", fmt.Sprint(identity.Principal.UserID))
				if identity.Principal.TenantID > 0 {
					attrs = append(attrs, "workspace_id", fmt.Sprint(identity.Principal.TenantID))
				}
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

func logAuthRPCFailure(w http.ResponseWriter, r *http.Request, start time.Time, err error) {
	traceID := ensureAuthTraceID(r.Header)
	w.Header().Set(rpcHeaderTraceID, traceID)
	authRPCLogger.Error(
		"rpc_request",
		"event", "rpc.server",
		"service", "auth",
		"trace_id", traceID,
		"procedure", r.URL.Path,
		"caller", extractAuthCaller(r.Header, r.RemoteAddr),
		"duration_ms", authRPCDurationMS(time.Since(start)),
		"code", connect.CodeOf(err).String(),
		"error", err.Error(),
	)
}
