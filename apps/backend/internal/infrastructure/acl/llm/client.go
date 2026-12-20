package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	domainllm "seller-ops/backend/internal/domain/llm"
)

const (
	defaultHTTPTimeout        = 110 * time.Second
	defaultReviewModelTimeout = 240 * time.Second
	maxReviewModelTimeout     = defaultReviewModelTimeout
	maxResponseBytes          = 4 * 1024 * 1024
)

var (
	defaultBases = map[string]string{
		"openai":    "https://api.openai.com/v1",
		"anthropic": "https://api.anthropic.com/v1",
		"gemini":    "https://generativelanguage.googleapis.com/v1beta",
		"ollama":    "http://localhost:11434",
	}
	defaultModels = map[string]string{
		"openai":    "gpt-4o",
		"anthropic": "claude-3-5-sonnet-20241022",
		"gemini":    "gemini-1.5-pro",
		"ollama":    "llama3.1",
	}
)

// Config 定义大模型 HTTP 客户端的配置项。
type Config struct {
	Provider   string
	APIKey     string
	Model      string
	BaseURL    string
	Timeout    time.Duration
	JSONMode   *bool
	HTTPClient *http.Client
}

// HTTPClient 实现共享大模型 JSON 补全客户端，支持 OpenAI、Anthropic、Gemini 与 Ollama。
type HTTPClient struct {
	provider string
	apiKey   string
	model    string
	baseURL  string
	timeout  time.Duration
	jsonMode bool
	client   *http.Client
}

// NewClient 根据显式配置构造共享大模型客户端实例。
func NewClient(cfg Config) *HTTPClient {
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if provider == "" {
		provider = "openai"
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		model = defaultModels[provider]
	}
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		baseURL = defaultBases[provider]
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultHTTPTimeout
	}
	jsonMode := true
	if cfg.JSONMode != nil {
		jsonMode = *cfg.JSONMode
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: timeout}
	}
	return &HTTPClient{
		provider: provider,
		apiKey:   strings.TrimSpace(cfg.APIKey),
		model:    model,
		baseURL:  baseURL,
		timeout:  timeout,
		jsonMode: jsonMode,
		client:   hc,
	}
}

// NewFromEnv 从环境变量加载通用大模型客户端配置。
func NewFromEnv() *HTTPClient {
	return NewClient(loadEnvConfig(""))
}

// NewReviewAnalysisFromEnv 从环境变量加载评论 AI 分析专用客户端，支持 REVIEW_LLM_MODEL 与 REVIEW_LLM_TIMEOUT_SECONDS 覆盖。
func NewReviewAnalysisFromEnv() *HTTPClient {
	cfg := loadEnvConfig("REVIEW_LLM")
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultReviewModelTimeout
	}
	if cfg.Timeout > maxReviewModelTimeout {
		cfg.Timeout = maxReviewModelTimeout
	}
	return NewClient(cfg)
}

// loadEnvConfig 读取基础 LLM_PROVIDER 及可选专用前缀的环境变量配置。
func loadEnvConfig(overridePrefix string) Config {
	provider := strings.ToLower(strings.TrimSpace(envOrDefault("LLM_PROVIDER", "openai")))
	prefix := strings.ToUpper(provider)
	cfg := Config{
		Provider: provider,
		APIKey:   strings.TrimSpace(os.Getenv(prefix + "_API_KEY")),
		Model:    envOrDefault(prefix+"_MODEL", defaultModels[provider]),
		BaseURL:  envOrDefault(prefix+"_BASE_URL", defaultBases[provider]),
		Timeout:  defaultHTTPTimeout,
	}
	if overridePrefix != "" {
		cfg.Timeout = defaultReviewModelTimeout
		if v := strings.TrimSpace(os.Getenv(overridePrefix + "_MODEL")); v != "" {
			cfg.Model = v
		}
		if rawSec := strings.TrimSpace(os.Getenv(overridePrefix + "_TIMEOUT_SECONDS")); rawSec != "" {
			if sec, err := strconv.Atoi(rawSec); err == nil && sec > 0 {
				cfg.Timeout = time.Duration(sec) * time.Second
			}
		}
	}
	if jm, ok := parseOptionalBoolEnv(overridePrefix+"_JSON_MODE", prefix+"_JSON_MODE", "LLM_JSON_MODE"); ok {
		cfg.JSONMode = &jm
	}
	return cfg
}

// envOrDefault 读取环境变量并在为空时返回默认值。
func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// parseOptionalBoolEnv 按优先级顺序解析布尔型环境变量。
func parseOptionalBoolEnv(keys ...string) (bool, bool) {
	for _, k := range keys {
		k = strings.TrimSpace(k)
		if k == "" || strings.HasPrefix(k, "_") {
			continue
		}
		raw := strings.ToLower(strings.TrimSpace(os.Getenv(k)))
		if raw == "" {
			continue
		}
		switch raw {
		case "1", "true", "yes", "on":
			return true, true
		case "0", "false", "no", "off":
			return false, true
		}
	}
	return false, false
}

// ProviderName 返回当前客户端配置的供应商标识。
func (c *HTTPClient) ProviderName() string {
	if c == nil {
		return ""
	}
	return c.provider
}

// ModelName 返回当前客户端配置的默认模型名称。
func (c *HTTPClient) ModelName() string {
	if c == nil {
		return ""
	}
	return c.model
}

// Timeout 返回当前客户端配置的默认超时时间。
func (c *HTTPClient) Timeout() time.Duration {
	if c == nil {
		return 0
	}
	return c.timeout
}

// CompleteJSON 调用大模型并解析结构化 JSON 对象结果，区分超时、拒答、截断与解析失败。
func (c *HTTPClient) CompleteJSON(ctx context.Context, req domainllm.CompletionRequest) (domainllm.CompletionResult, error) {
	if c == nil {
		return domainllm.CompletionResult{}, domainllm.NewError(domainllm.ErrKindConfig, "尚未配置模型服务客户端", nil)
	}
	if c.provider != "ollama" && c.apiKey == "" {
		return domainllm.CompletionResult{}, domainllm.NewError(domainllm.ErrKindConfig, "尚未配置模型服务凭据", nil)
	}
	modelName := strings.TrimSpace(req.Model)
	if modelName == "" {
		modelName = c.model
	}

	callCtx := ctx
	var cancel context.CancelFunc
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = c.timeout
	}
	if timeout > 0 {
		if deadline, hasDeadline := ctx.Deadline(); !hasDeadline || time.Until(deadline) > timeout {
			callCtx, cancel = context.WithTimeout(ctx, timeout)
			defer cancel()
		}
	}

	if c.provider == "openai" && isBailian(c.baseURL) {
		return c.completeBailian(callCtx, req, modelName)
	}
	return c.completeOnce(callCtx, req, modelName)
}

// completeOnce 执行一次指定模型的请求并解析响应。
func (c *HTTPClient) completeOnce(callCtx context.Context, req domainllm.CompletionRequest, modelName string) (domainllm.CompletionResult, error) {
	endpoint := strings.TrimRight(c.baseURL, "/")
	headers := map[string]string{"Content-Type": "application/json"}
	var payload map[string]any
	messages := []map[string]any{
		{"role": "system", "content": req.System},
		{"role": "user", "content": req.Prompt},
	}

	switch c.provider {
	case "openai":
		endpoint += "/chat/completions"
		headers["Authorization"] = "Bearer " + c.apiKey
		payload = map[string]any{
			"model":       modelName,
			"messages":    messages,
			"temperature": req.Temperature,
			"max_tokens":  req.MaxTokens,
		}
		if c.jsonMode {
			payload["response_format"] = map[string]any{"type": "json_object"}
		}
	case "anthropic":
		endpoint += "/messages"
		headers["x-api-key"] = c.apiKey
		headers["anthropic-version"] = "2023-06-01"
		payload = map[string]any{
			"model":       modelName,
			"system":      req.System,
			"messages":    []map[string]any{{"role": "user", "content": req.Prompt}},
			"temperature": req.Temperature,
			"max_tokens":  req.MaxTokens,
		}
	case "gemini":
		endpoint += "/models/" + url.PathEscape(modelName) + ":generateContent"
		headers["x-goog-api-key"] = c.apiKey
		genCfg := map[string]any{
			"temperature":     req.Temperature,
			"maxOutputTokens": req.MaxTokens,
		}
		if c.jsonMode {
			genCfg["responseMimeType"] = "application/json"
		}
		payload = map[string]any{
			"systemInstruction": map[string]any{"parts": []map[string]any{{"text": req.System}}},
			"contents":          []map[string]any{{"role": "user", "parts": []map[string]any{{"text": req.Prompt}}}},
			"generationConfig":  genCfg,
		}
	case "ollama":
		endpoint += "/api/chat"
		payload = map[string]any{
			"model":    modelName,
			"messages": messages,
			"stream":   false,
			"options": map[string]any{
				"temperature": req.Temperature,
				"num_predict": req.MaxTokens,
			},
		}
		if c.jsonMode {
			payload["format"] = "json"
		}
	default:
		return domainllm.CompletionResult{}, domainllm.NewError(domainllm.ErrKindConfig, "不支持的模型服务配置", nil)
	}

	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return domainllm.CompletionResult{}, domainllm.NewError(domainllm.ErrKindUpstream, "序列化模型请求失败", err)
	}
	httpReq, err := http.NewRequestWithContext(callCtx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return domainllm.CompletionResult{}, domainllm.NewError(domainllm.ErrKindUpstream, "构建模型请求失败", err)
	}
	for k, v := range headers {
		httpReq.Header.Set(k, v)
	}

	resp, err := c.client.Do(httpReq)
	if err != nil {
		if isTimeoutErr(err) || errors.Is(callCtx.Err(), context.DeadlineExceeded) {
			return domainllm.CompletionResult{}, &domainllm.Error{Kind: domainllm.ErrKindTimeout, Message: "模型调用超时", Cause: err, Stage: "request", StatusCode: 0}
		}
		return domainllm.CompletionResult{}, &domainllm.Error{Kind: domainllm.ErrKindUpstream, Message: "模型服务请求失败", Cause: err, Stage: "request", StatusCode: 0}
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		if isTimeoutErr(err) || errors.Is(callCtx.Err(), context.DeadlineExceeded) {
			return domainllm.CompletionResult{}, &domainllm.Error{Kind: domainllm.ErrKindTimeout, Message: "读取模型响应超时", Cause: err, Stage: "read_body", StatusCode: resp.StatusCode}
		}
		return domainllm.CompletionResult{}, &domainllm.Error{Kind: domainllm.ErrKindUpstream, Message: "读取模型响应失败", Cause: err, Stage: "read_body", StatusCode: resp.StatusCode}
	}
	if resp.StatusCode == http.StatusForbidden && c.provider == "openai" && isBailian(c.baseURL) && freeQuotaError(raw) {
		return domainllm.CompletionResult{}, errFreeQuota
	}
	if resp.StatusCode >= 300 {
		return domainllm.CompletionResult{}, &domainllm.Error{
			Kind:    domainllm.ErrKindUpstream,
			Message: fmt.Sprintf("model provider returned HTTP %d", resp.StatusCode),
			Stage:   "http_status", StatusCode: resp.StatusCode,
		}
	}
	if len(raw) > maxResponseBytes {
		return domainllm.CompletionResult{}, domainllm.NewError(domainllm.ErrKindUpstream, "model response too large", nil)
	}

	extracted, err := c.extractProviderResponse(raw, modelName)
	if err != nil {
		return domainllm.CompletionResult{}, err
	}
	if extracted.refusal != "" {
		return domainllm.CompletionResult{}, domainllm.NewError(domainllm.ErrKindRefusal, "模型拒绝回答当前内容: "+extracted.refusal, nil)
	}

	parsed, parseErr := ParseJSONObject(extracted.content)
	if parseErr != nil {
		if extracted.truncated {
			return domainllm.CompletionResult{}, domainllm.NewError(domainllm.ErrKindTruncated, "模型输出被截断，未能返回完整 JSON", parseErr)
		}
		return domainllm.CompletionResult{}, domainllm.NewError(domainllm.ErrKindParse, parseErr.Error(), parseErr)
	}
	if extracted.truncated {
		return domainllm.CompletionResult{}, domainllm.NewError(domainllm.ErrKindTruncated, "模型输出达到长度上限并被截断", nil)
	}

	actualModel := extracted.model
	if actualModel == "" {
		actualModel = modelName
	}
	return domainllm.CompletionResult{
		Data:             parsed,
		RawText:          extracted.content,
		Provider:         c.provider,
		Model:            actualModel,
		PromptTokens:     extracted.promptTokens,
		CompletionTokens: extracted.completionTokens,
	}, nil
}

type providerExtraction struct {
	content          string
	model            string
	refusal          string
	truncated        bool
	promptTokens     *int32
	completionTokens *int32
}

// extractProviderResponse 按供应商协议解析响应文本、用量、拒答与截断状态。
func (c *HTTPClient) extractProviderResponse(raw []byte, fallbackModel string) (providerExtraction, error) {
	var out providerExtraction
	out.model = fallbackModel
	switch c.provider {
	case "openai":
		var v struct {
			Model   string `json:"model"`
			Choices []struct {
				FinishReason string `json:"finish_reason"`
				Message      struct {
					Content string `json:"content"`
					Refusal string `json:"refusal"`
				} `json:"message"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens     *int32 `json:"prompt_tokens"`
				CompletionTokens *int32 `json:"completion_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			return out, domainllm.NewError(domainllm.ErrKindParse, "解析 OpenAI 响应体失败", err)
		}
		if strings.TrimSpace(v.Model) != "" {
			out.model = strings.TrimSpace(v.Model)
		}
		if v.Usage != nil {
			out.promptTokens = v.Usage.PromptTokens
			out.completionTokens = v.Usage.CompletionTokens
		}
		if len(v.Choices) > 0 {
			choice := v.Choices[0]
			out.content = choice.Message.Content
			if strings.TrimSpace(choice.Message.Refusal) != "" {
				out.refusal = strings.TrimSpace(choice.Message.Refusal)
			} else if strings.EqualFold(choice.FinishReason, "content_filter") {
				out.refusal = "content_filter"
			}
			if strings.EqualFold(choice.FinishReason, "length") {
				out.truncated = true
			}
		}
	case "anthropic":
		var v struct {
			Model      string `json:"model"`
			StopReason string `json:"stop_reason"`
			Content    []struct {
				Text string `json:"text"`
			} `json:"content"`
			Usage *struct {
				InputTokens  *int32 `json:"input_tokens"`
				OutputTokens *int32 `json:"output_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			return out, domainllm.NewError(domainllm.ErrKindParse, "解析 Anthropic 响应体失败", err)
		}
		if strings.TrimSpace(v.Model) != "" {
			out.model = strings.TrimSpace(v.Model)
		}
		if v.Usage != nil {
			out.promptTokens = v.Usage.InputTokens
			out.completionTokens = v.Usage.OutputTokens
		}
		for _, part := range v.Content {
			out.content += part.Text
		}
		if strings.EqualFold(v.StopReason, "refusal") {
			out.refusal = "refusal"
		}
		if strings.EqualFold(v.StopReason, "max_tokens") {
			out.truncated = true
		}
	case "gemini":
		var v struct {
			ModelVersion   string `json:"modelVersion"`
			PromptFeedback *struct {
				BlockReason string `json:"blockReason"`
			} `json:"promptFeedback"`
			Candidates []struct {
				FinishReason string `json:"finishReason"`
				Content      struct {
					Parts []struct {
						Text string `json:"text"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
			UsageMetadata *struct {
				PromptTokenCount     *int32 `json:"promptTokenCount"`
				CandidatesTokenCount *int32 `json:"candidatesTokenCount"`
			} `json:"usageMetadata"`
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			return out, domainllm.NewError(domainllm.ErrKindParse, "解析 Gemini 响应体失败", err)
		}
		if strings.TrimSpace(v.ModelVersion) != "" {
			out.model = strings.TrimSpace(v.ModelVersion)
		}
		if v.UsageMetadata != nil {
			out.promptTokens = v.UsageMetadata.PromptTokenCount
			out.completionTokens = v.UsageMetadata.CandidatesTokenCount
		}
		if v.PromptFeedback != nil && strings.TrimSpace(v.PromptFeedback.BlockReason) != "" {
			out.refusal = strings.TrimSpace(v.PromptFeedback.BlockReason)
		}
		if len(v.Candidates) > 0 {
			cand := v.Candidates[0]
			for _, part := range cand.Content.Parts {
				out.content += part.Text
			}
			switch strings.ToUpper(strings.TrimSpace(cand.FinishReason)) {
			case "SAFETY", "RECITATION", "PROHIBITED_CONTENT", "BLOCKLIST", "SPII":
				out.refusal = cand.FinishReason
			case "MAX_TOKENS":
				out.truncated = true
			}
		}
	case "ollama":
		var v struct {
			Model           string `json:"model"`
			DoneReason      string `json:"done_reason"`
			PromptEvalCount *int32 `json:"prompt_eval_count"`
			EvalCount       *int32 `json:"eval_count"`
			Message         struct {
				Content string `json:"content"`
			} `json:"message"`
		}
		if err := json.Unmarshal(raw, &v); err != nil {
			return out, domainllm.NewError(domainllm.ErrKindParse, "解析 Ollama 响应体失败", err)
		}
		if strings.TrimSpace(v.Model) != "" {
			out.model = strings.TrimSpace(v.Model)
		}
		out.content = v.Message.Content
		out.promptTokens = v.PromptEvalCount
		out.completionTokens = v.EvalCount
		if strings.EqualFold(v.DoneReason, "length") {
			out.truncated = true
		}
	}
	return out, nil
}

// ParseJSONObject 从模型返回文本中解析 JSON 对象，保留从首个花括号到末个花括号的提取兜底。
func ParseJSONObject(raw string) (map[string]any, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, fmt.Errorf("model did not return JSON")
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err == nil && out != nil {
		return out, nil
	}
	start := strings.Index(raw, "{")
	end := strings.LastIndex(raw, "}")
	if start < 0 || end < start {
		return nil, fmt.Errorf("model did not return JSON")
	}
	if err := json.Unmarshal([]byte(raw[start:end+1]), &out); err != nil || out == nil {
		return nil, fmt.Errorf("model returned malformed JSON")
	}
	return out, nil
}

// isTimeoutErr 判断底层网络或上下文错误是否属于超时错误。
func isTimeoutErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}
