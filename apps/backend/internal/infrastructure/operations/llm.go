package operations

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	domain "seller-ops/backend/internal/domain/operations"
	domainllm "seller-ops/backend/internal/domain/llm"
	llmacl "seller-ops/backend/internal/infrastructure/acl/llm"
)

// LLM 适配器基于共享 LLM ACL 实现电商模型补全端口。
type LLM struct {
	Provider, Key, Model, Base string
	Client                     *http.Client
}

// NewLLM 根据环境变量创建默认 LLM 适配器。
func NewLLM() *LLM {
	provider := envOr("LLM_PROVIDER", "openai")
	prefix := strings.ToUpper(provider)
	bases := map[string]string{
		"openai":    "https://api.openai.com/v1",
		"anthropic": "https://api.anthropic.com/v1",
		"gemini":    "https://generativelanguage.googleapis.com/v1beta",
		"ollama":    "http://localhost:11434",
	}
	models := map[string]string{
		"openai":    "gpt-4o",
		"anthropic": "claude-3-5-sonnet-20241022",
		"gemini":    "gemini-1.5-pro",
		"ollama":    "llama3.1",
	}
	return &LLM{
		Provider: provider,
		Key:      os.Getenv(prefix + "_API_KEY"),
		Model:    envOr(prefix+"_MODEL", models[provider]),
		Base:     envOr(prefix+"_BASE_URL", bases[provider]),
		Client:   &http.Client{Timeout: 110 * time.Second},
	}
}

// ParseModelJSON 解析模型返回的 JSON 对象文本。
func ParseModelJSON(raw string) (domain.Obj, error) {
	out, err := llmacl.ParseJSONObject(raw)
	if err != nil {
		return nil, err
	}
	return domain.Obj(out), nil
}

// Complete 调用共享 LLM ACL 返回结构化 JSON 结果。
func (l *LLM) Complete(ctx context.Context, prompt, system string, temp float64, maxTokens int) (domain.Obj, error) {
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
			return nil, domain.NewError(503, le.Message)
		}
		return nil, err
	}
	return domain.Obj(res.Data), nil
}
