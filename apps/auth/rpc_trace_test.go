package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"

	"connectrpc.com/connect"
)

func TestAuthRPCTraceInterceptor(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	interceptor := authRPCTraceInterceptorWithLogger(logger)

	wrapped := interceptor(func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("forbidden"))
	})

	req := connect.NewRequest(&struct{}{})
	req.Header().Set(rpcHeaderTraceID, "auth-trace-001")
	req.Header().Set(rpcHeaderCaller, "web-bff")

	_, err := wrapped(context.Background(), req)
	if err == nil {
		t.Fatal("expected error")
	}

	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("invalid json log: %v (%s)", err, buf.String())
	}
	if entry["service"] != "auth" || entry["trace_id"] != "auth-trace-001" || entry["caller"] != "web-bff" || entry["code"] != "permission_denied" {
		t.Fatalf("unexpected log entry: %#v", entry)
	}
	if _, ok := entry["duration_ms"].(float64); !ok {
		t.Fatalf("missing duration_ms: %#v", entry)
	}
}
