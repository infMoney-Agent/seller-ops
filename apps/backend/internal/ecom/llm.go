package ecom

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	domainllm "seller-ops/backend/internal/domain/llm"
	llmacl "seller-ops/backend/internal/infrastructure/acl/llm"
)

type LLM struct {
	Provider, Key, Model, Base string
	Client                     *http.Client
}

func newLLM() *LLM {
	provider := env("LLM_PROVIDER", "openai")
	prefix := strings.ToUpper(provider)
	bases := map[string]string{"openai": "https://api.openai.com/v1", "anthropic": "https://api.anthropic.com/v1", "gemini": "https://generativelanguage.googleapis.com/v1beta", "ollama": "http://localhost:11434"}
	models := map[string]string{"openai": "gpt-4o", "anthropic": "claude-3-5-sonnet-20241022", "gemini": "gemini-1.5-pro", "ollama": "llama3.1"}
	return &LLM{provider, osEnv(prefix + "_API_KEY"), env(prefix+"_MODEL", models[provider]), env(prefix+"_BASE_URL", bases[provider]), &http.Client{Timeout: 110 * time.Second}}
}

// Kept separate to make provider configuration explicit and testable.
func osEnv(key string) string { return env(key, "") }

func parseModelJSON(raw string) (Obj, error) {
	out, err := llmacl.ParseJSONObject(raw)
	if err != nil {
		return nil, err
	}
	return Obj(out), nil
}

func (l *LLM) Complete(ctx context.Context, prompt, system string, temp float64, maxTokens int) (Obj, error) {
	shared := llmacl.NewClient(llmacl.Config{
		Provider:   l.Provider,
		APIKey:     l.Key,
		Model:      l.Model,
		BaseURL:    l.Base,
		HTTPClient: l.Client,
	})
	res, err := shared.CompleteJSON(ctx, domainllm.CompletionRequest{
		System:      system,
		Prompt:      prompt,
		Temperature: temp,
		MaxTokens:   maxTokens,
	})
	if err != nil {
		var le *domainllm.Error
		if errors.As(err, &le) && le.Kind == domainllm.ErrKindConfig {
			return nil, httpError{503, le.Message}
		}
		return nil, err
	}
	return Obj(res.Data), nil
}
