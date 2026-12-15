package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	domainllm "seller-ops/backend/internal/domain/llm"
	"strings"
	"testing"
)

type quotaTransport func(*http.Request) (*http.Response, error)

func (f quotaTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBailianQuota(t *testing.T) {
	t.Setenv("BAILIAN_ALLOW_PAID", "false")
	t.Setenv("BAILIAN_FREE_MODELS", "")
	var calls []string
	status := 403
	body := `{"error":{"code":"Arrearage"}}`
	cfg := Config{APIKey: t.Name(), BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1", Model: "plus", HTTPClient: &http.Client{Transport: quotaTransport(func(r *http.Request) (*http.Response, error) {
		var p struct{ Model string }
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Fatal(err)
		}
		calls = append(calls, p.Model)
		if p.Model == "flash" {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"choices":[{"message":{"content":"{}"}}],"usage":{"prompt_tokens":12}}`))}, nil
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	t.Cleanup(func() { exhausted.Clear() })
	check := func(want string, success bool) {
		t.Helper()
		calls = nil
		res, err := NewClient(cfg).CompleteJSON(context.Background(), domainllm.CompletionRequest{})
		if strings.Join(calls, ",") != want || (err == nil) != success || success && (res.Model != "flash" || res.PromptTokens == nil || *res.PromptTokens != 12) {
			t.Fatalf("calls=%v res=%+v err=%v", calls, res, err)
		}
	}
	check("", false)
	t.Setenv("BAILIAN_FREE_MODELS", "max,plus,max, flash")
	check("plus", false)
	body = `{"error":{"code":"AllocationQuota.FreeTierOnly"}}`
	status = 429
	check("plus", false)
	status = 403
	check("plus,max,flash", true)
	check("flash", true)
	t.Setenv("BAILIAN_FREE_MODELS", "plus,max")
	check("", false)
	cfg.Model = "flash"
	check("", false)
	t.Setenv("BAILIAN_ALLOW_PAID", "true")
	check("flash", true)
	cfg.APIKey = "other"
	cfg.Model = "plus"
	body = `{"code":"AllocationQuota.FreeTierOnly"}`
	check("plus,max", false)
}
