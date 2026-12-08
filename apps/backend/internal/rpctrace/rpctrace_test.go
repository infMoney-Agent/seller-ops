package rpctrace

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"

	"connectrpc.com/connect"
)

func TestInterceptorLogsSuccessAndPropagatesTraceID(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	interceptor := InterceptorWithLogger("screening", logger)

	var seenTraceID string
	wrapped := interceptor(func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		seenTraceID = TraceIDFromContext(ctx)
		return connect.NewResponse(&struct{}{}), nil
	})

	req := connect.NewRequest(&struct{}{})
	req.Header().Set(HeaderTraceID, "trace-abc-123")
	req.Header().Set(HeaderCaller, "web-bff")
	req.Header().Set("x-screening-user", "42")
	req.Header().Set("x-screening-workspace", "7")

	resp, err := wrapped(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if seenTraceID != "trace-abc-123" {
		t.Fatalf("expected trace id in context, got %q", seenTraceID)
	}
	if got := resp.Header().Get(HeaderTraceID); got != "trace-abc-123" {
		t.Fatalf("expected trace id in response header, got %q", got)
	}

	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("invalid json log: %v (%s)", err, buf.String())
	}
	if entry["trace_id"] != "trace-abc-123" || entry["caller"] != "web-bff" || entry["code"] != "ok" || entry["user_id"] != "42" || entry["workspace_id"] != "7" {
		t.Fatalf("unexpected log entry: %#v", entry)
	}
	if _, ok := entry["duration_ms"].(float64); !ok {
		t.Fatalf("missing duration_ms: %#v", entry)
	}
}

func TestInterceptorGeneratesTraceIDAndLogsError(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	interceptor := InterceptorWithLogger("ecom", logger)

	wrapped := interceptor(func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("bad input"))
	})

	req := connect.NewRequest(&struct{}{})
	_, err := wrapped(context.Background(), req)
	if err == nil {
		t.Fatal("expected error")
	}

	var entry map[string]any
	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("invalid json log: %v (%s)", err, buf.String())
	}
	if traceID, _ := entry["trace_id"].(string); len(traceID) != 32 {
		t.Fatalf("expected generated 32-char hex trace_id, got %q", traceID)
	}
	if entry["level"] != "ERROR" || entry["code"] != "invalid_argument" || entry["error"] == "" {
		t.Fatalf("unexpected error log entry: %#v", entry)
	}
}
