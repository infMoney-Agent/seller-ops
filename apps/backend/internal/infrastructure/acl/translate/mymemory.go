package translate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

const defaultMyMemoryEndpoint = "https://api.mymemory.translated.net/get"

// MyMemoryProvider 使用 MyMemory 免费翻译 API（免 API Key，作为最后兜底通道）。
type MyMemoryProvider struct {
	client   *http.Client
	endpoint string
}

// NewMyMemoryProvider 创建 MyMemory 免费翻译通道。
func NewMyMemoryProvider(client *http.Client, endpoint string) *MyMemoryProvider {
	if client == nil {
		client = buildHTTPClient(0, "")
	}
	if strings.TrimSpace(endpoint) == "" {
		endpoint = defaultMyMemoryEndpoint
	}
	return &MyMemoryProvider{
		client:   client,
		endpoint: endpoint,
	}
}

// Name 返回 MyMemory 翻译通道标识。
func (m *MyMemoryProvider) Name() string { return "mymemory" }

type myMemoryResponse struct {
	ResponseStatus int `json:"responseStatus"`
	ResponseData   struct {
		TranslatedText string `json:"translatedText"`
	} `json:"responseData"`
	QuotaFinished bool `json:"quotaFinished"`
}

// TranslateBatchToZh 并发度受限地调用 MyMemory 接口逐条翻译文本。
func (m *MyMemoryProvider) TranslateBatchToZh(ctx context.Context, texts []string) ([]string, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	out := make([]string, len(texts))
	first, err := m.translateOne(ctx, texts[0])
	if err != nil {
		return nil, err
	}
	out[0] = first
	if len(texts) == 1 {
		return out, nil
	}

	const maxConcurrency = 2
	sem := make(chan struct{}, maxConcurrency)
	var wg sync.WaitGroup
	for i := 1; i < len(texts); i++ {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, src string) {
			defer wg.Done()
			defer func() { <-sem }()
			if zh, tErr := m.translateOne(ctx, src); tErr == nil {
				out[idx] = zh
			}
		}(i, texts[i])
	}
	wg.Wait()
	return out, nil
}

// translateOne 调用 MyMemory GET 接口翻译单条英文文本（单条上限 500 字符）。
func (m *MyMemoryProvider) translateOne(ctx context.Context, text string) (string, error) {
	trimmed := trimRunes(collapseSingleLine(text), 480)
	if trimmed == "" {
		return "", nil
	}
	u, err := url.Parse(m.endpoint)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("q", trimmed)
	q.Set("langpair", "en|zh-CN")
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", bingUserAgent)

	resp, err := m.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("mymemory HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return "", err
	}
	var parsed myMemoryResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("parse mymemory response: %w", err)
	}
	if parsed.QuotaFinished || parsed.ResponseStatus != 200 {
		return "", fmt.Errorf("mymemory status %d (quota=%v)", parsed.ResponseStatus, parsed.QuotaFinished)
	}
	zh := strings.TrimSpace(parsed.ResponseData.TranslatedText)
	if zh == "" {
		return "", fmt.Errorf("empty mymemory translation")
	}
	return zh, nil
}
