package translate

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	defaultEdgeAuthURL      = "https://edge.microsoft.com/translate/auth"
	defaultEdgeTranslateURL = "https://api-edge.cognitive.microsofttranslator.com/translate?from=&to=zh-Hans&api-version=3.0&includeSentenceLength=false"
	edgeMaxBatchItems       = 20
	edgeMaxBatchRunes       = 7500
)

// EdgeProvider 使用微软 Edge 免费翻译接口（免 API Key，支持原生批量翻译，大陆通常可直连）。
type EdgeProvider struct {
	client       *http.Client
	authURL      string
	translateURL string

	tokenMu     sync.Mutex
	token       string
	tokenExpiry time.Time
}

// NewEdgeProvider 创建微软 Edge 免费翻译通道。
func NewEdgeProvider(client *http.Client, authURL, translateURL string) *EdgeProvider {
	if client == nil {
		client = buildHTTPClient(0, "")
	}
	if strings.TrimSpace(authURL) == "" {
		authURL = defaultEdgeAuthURL
	}
	if strings.TrimSpace(translateURL) == "" {
		translateURL = defaultEdgeTranslateURL
	}
	return &EdgeProvider{
		client:       client,
		authURL:      authURL,
		translateURL: translateURL,
	}
}

// Name 返回微软 Edge 翻译通道标识。
func (e *EdgeProvider) Name() string { return "edge" }

// getToken 获取并缓存微软 Edge 免费翻译服务的 JWT 访问令牌。
func (e *EdgeProvider) getToken(ctx context.Context, forceRefresh bool) (string, error) {
	e.tokenMu.Lock()
	defer e.tokenMu.Unlock()

	if !forceRefresh && e.token != "" && time.Now().Add(30*time.Second).Before(e.tokenExpiry) {
		return e.token, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.authURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36 Edg/126.0.0.0")

	resp, err := e.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("edge auth HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(body))
	if token == "" {
		return "", fmt.Errorf("empty edge auth token")
	}

	expiry := parseJWTExpiry(token)
	if expiry.IsZero() {
		expiry = time.Now().Add(8 * time.Minute)
	}
	e.token = token
	e.tokenExpiry = expiry
	return token, nil
}

// parseJWTExpiry 从 JWT 负载中解析令牌过期时间。
func parseJWTExpiry(token string) time.Time {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return time.Time{}
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return time.Time{}
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.Exp <= 0 {
		return time.Time{}
	}
	return time.Unix(claims.Exp, 0)
}

type edgeTextReq struct {
	Text string `json:"Text"`
}

type edgeTextResp struct {
	Translations []struct {
		Text string `json:"text"`
		To   string `json:"to"`
	} `json:"translations"`
}

// TranslateBatchToZh 自动分片并批量调用微软 Edge 翻译接口。
func (e *EdgeProvider) TranslateBatchToZh(ctx context.Context, texts []string) ([]string, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	out := make([]string, len(texts))

	start := 0
	for start < len(texts) {
		end := start
		runeSum := 0
		for end < len(texts) && (end-start) < edgeMaxBatchItems {
			rLen := len([]rune(texts[end]))
			if end > start && runeSum+rLen > edgeMaxBatchRunes {
				break
			}
			runeSum += rLen
			end++
		}
		chunk := texts[start:end]
		translated, err := e.translateChunk(ctx, chunk)
		if err != nil {
			if start == 0 {
				return nil, err
			}
			// 已有部分分片成功，返回已翻译内容
			return out, nil
		}
		for i, v := range translated {
			out[start+i] = v
		}
		start = end
	}
	return out, nil
}

// translateChunk 将单个批次的文本发送到微软 Edge 翻译接口。
func (e *EdgeProvider) translateChunk(ctx context.Context, texts []string) ([]string, error) {
	payload := make([]edgeTextReq, len(texts))
	for i, t := range texts {
		trimmed := strings.TrimSpace(t)
		if len([]rune(trimmed)) > 4500 {
			trimmed = string([]rune(trimmed)[:4500])
		}
		payload[i] = edgeTextReq{Text: trimmed}
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	for attempt := 0; attempt < 2; attempt++ {
		token, err := e.getToken(ctx, attempt > 0)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.translateURL, bytes.NewReader(bodyBytes))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36 Edg/126.0.0.0")

		resp, err := e.client.Do(req)
		if err != nil {
			return nil, err
		}
		respBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
		resp.Body.Close()

		if (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) && attempt == 0 {
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("edge translate HTTP %d", resp.StatusCode)
		}
		if readErr != nil {
			return nil, readErr
		}
		var parsed []edgeTextResp
		if err := json.Unmarshal(respBody, &parsed); err != nil {
			return nil, fmt.Errorf("parse edge response: %w", err)
		}
		out := make([]string, len(texts))
		for i := range texts {
			if i < len(parsed) && len(parsed[i].Translations) > 0 {
				out[i] = strings.TrimSpace(parsed[i].Translations[0].Text)
			}
		}
		return out, nil
	}
	return nil, fmt.Errorf("edge translate unauthorized after refresh")
}
