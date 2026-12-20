package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	domainllm "seller-ops/backend/internal/domain/llm"
)

func TestHTTPClient_ProvidersJSONModeAndUsage(t *testing.T) {
	t.Run("openai json mode and usage", func(t *testing.T) {
		var gotBody map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"model":"gpt-4o-mini","choices":[{"finish_reason":"stop","message":{"content":"{\"ok\":true}"}}],"usage":{"prompt_tokens":120,"completion_tokens":45}}`))
		}))
		defer srv.Close()

		c := NewClient(Config{Provider: "openai", APIKey: "sk-test", Model: "gpt-4o", BaseURL: srv.URL, HTTPClient: srv.Client()})
		res, err := c.CompleteJSON(context.Background(), domainllm.CompletionRequest{System: "sys", Prompt: "usr", Temperature: 0.2, MaxTokens: 500})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.Provider != "openai" || res.Model != "gpt-4o-mini" {
			t.Fatalf("unexpected metadata: %+v", res)
		}
		if res.PromptTokens == nil || *res.PromptTokens != 120 || res.CompletionTokens == nil || *res.CompletionTokens != 45 {
			t.Fatalf("unexpected token usage: %+v", res)
		}
		rf, _ := gotBody["response_format"].(map[string]any)
		if rf["type"] != "json_object" {
			t.Fatalf("expected openai response_format json_object, got %+v", gotBody["response_format"])
		}
	})

	t.Run("openai json mode disabled for custom base", func(t *testing.T) {
		var gotBody map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"prefix {\"ok\":1} suffix"}}]}`))
		}))
		defer srv.Close()

		disabled := false
		c := NewClient(Config{Provider: "openai", APIKey: "sk-test", Model: "custom", BaseURL: srv.URL, JSONMode: &disabled, HTTPClient: srv.Client()})
		res, err := c.CompleteJSON(context.Background(), domainllm.CompletionRequest{System: "sys", Prompt: "usr", MaxTokens: 100})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, exists := gotBody["response_format"]; exists {
			t.Fatalf("expected response_format omitted when JSONMode=false")
		}
		if res.Data["ok"] != float64(1) {
			t.Fatalf("expected fallback JSON extraction, got %+v", res.Data)
		}
	})

	t.Run("gemini responseMimeType and usage", func(t *testing.T) {
		var gotBody map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&gotBody)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"modelVersion":"gemini-2.5-flash","candidates":[{"finishReason":"STOP","content":{"parts":[{"text":"{\"summary\":\"ok\"}"}]}}],"usageMetadata":{"promptTokenCount":88,"candidatesTokenCount":33}}`))
		}))
		defer srv.Close()

		c := NewClient(Config{Provider: "gemini", APIKey: "gk-test", Model: "gemini-2.5-flash", BaseURL: srv.URL, HTTPClient: srv.Client()})
		res, err := c.CompleteJSON(context.Background(), domainllm.CompletionRequest{System: "sys", Prompt: "usr", MaxTokens: 300})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		genCfg, _ := gotBody["generationConfig"].(map[string]any)
		if genCfg["responseMimeType"] != "application/json" {
			t.Fatalf("expected gemini responseMimeType application/json, got %+v", genCfg)
		}
		if res.PromptTokens == nil || *res.PromptTokens != 88 || res.CompletionTokens == nil || *res.CompletionTokens != 33 {
			t.Fatalf("unexpected gemini usage: %+v", res)
		}
	})
}

func TestHTTPClient_ErrorClassification(t *testing.T) {
	t.Run("refusal", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"","refusal":"safety policy"}}]}`))
		}))
		defer srv.Close()
		c := NewClient(Config{Provider: "openai", APIKey: "k", BaseURL: srv.URL, HTTPClient: srv.Client()})
		_, err := c.CompleteJSON(context.Background(), domainllm.CompletionRequest{Prompt: "hi", MaxTokens: 100})
		if !domainllm.IsKind(err, domainllm.ErrKindRefusal) {
			t.Fatalf("expected refusal error, got %v", err)
		}
	})

	t.Run("truncated", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"length","message":{"content":"{\"summary\":\"cut"}}]}`))
		}))
		defer srv.Close()
		c := NewClient(Config{Provider: "openai", APIKey: "k", BaseURL: srv.URL, HTTPClient: srv.Client()})
		_, err := c.CompleteJSON(context.Background(), domainllm.CompletionRequest{Prompt: "hi", MaxTokens: 100})
		if !domainllm.IsKind(err, domainllm.ErrKindTruncated) {
			t.Fatalf("expected truncated error, got %v", err)
		}
	})

	t.Run("parse failure", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"not json at all"}}]}`))
		}))
		defer srv.Close()
		c := NewClient(Config{Provider: "openai", APIKey: "k", BaseURL: srv.URL, HTTPClient: srv.Client()})
		_, err := c.CompleteJSON(context.Background(), domainllm.CompletionRequest{Prompt: "hi", MaxTokens: 100})
		if !domainllm.IsKind(err, domainllm.ErrKindParse) {
			t.Fatalf("expected parse error, got %v", err)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(150 * time.Millisecond)
			_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"{}"}}]}`))
		}))
		defer srv.Close()
		c := NewClient(Config{Provider: "openai", APIKey: "k", BaseURL: srv.URL, Timeout: 30 * time.Millisecond, HTTPClient: srv.Client()})
		_, err := c.CompleteJSON(context.Background(), domainllm.CompletionRequest{Prompt: "hi", MaxTokens: 100})
		if !domainllm.IsKind(err, domainllm.ErrKindTimeout) {
			t.Fatalf("expected timeout error, got %v", err)
		}
	})
}

func TestNewReviewAnalysisFromEnv_Overrides(t *testing.T) {
	t.Setenv("LLM_PROVIDER", "openai")
	t.Setenv("OPENAI_API_KEY", "sk-1")
	t.Setenv("OPENAI_MODEL", "gpt-4o")
	t.Setenv("REVIEW_LLM_MODEL", "gpt-4.1-mini")
	for _, v := range []string{"", "600"} {
		t.Setenv("REVIEW_LLM_TIMEOUT_SECONDS", v)
		if got := NewReviewAnalysisFromEnv().Timeout(); got != 240*time.Second {
			t.Fatalf("review timeout %v", got)
		}
	}
	t.Setenv("REVIEW_LLM_TIMEOUT_SECONDS", "65")

	c := NewReviewAnalysisFromEnv()
	if c.ProviderName() != "openai" || c.ModelName() != "gpt-4.1-mini" || c.Timeout() != 65*time.Second {
		t.Fatalf("unexpected review client config: provider=%s model=%s timeout=%v", c.ProviderName(), c.ModelName(), c.Timeout())
	}
}
