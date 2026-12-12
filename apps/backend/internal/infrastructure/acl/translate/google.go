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

const defaultGoogleEndpoint = "https://translate.googleapis.com/translate_a/single"

// GoogleProvider 使用免费 Google Translate GTX 接口（免 API Key）。
type GoogleProvider struct {
	client   *http.Client
	endpoint string
}

// NewGoogleProvider 创建 Google 免费翻译通道。
func NewGoogleProvider(client *http.Client, endpoint string) *GoogleProvider {
	if client == nil {
		client = buildHTTPClient(0, "")
	}
	if strings.TrimSpace(endpoint) == "" {
		endpoint = defaultGoogleEndpoint
	}
	return &GoogleProvider{
		client:   client,
		endpoint: endpoint,
	}
}

// Name 返回 Google 翻译通道标识。
func (g *GoogleProvider) Name() string { return "google" }

// TranslateBatchToZh 并发度受限地调用 Google GTX 接口翻译批量文本。
func (g *GoogleProvider) TranslateBatchToZh(ctx context.Context, texts []string) ([]string, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	results := make([]string, len(texts))
	if len(texts) == 1 {
		zh, err := g.translateOne(ctx, texts[0])
		if err != nil {
			return nil, err
		}
		results[0] = zh
		return results, nil
	}

	// 先探活第一条，若网络不可达（例如大陆服务器直连超时）立即快速失败回退，避免并发全部等待超时
	first, err := g.translateOne(ctx, texts[0])
	if err != nil {
		return nil, err
	}
	results[0] = first

	const maxConcurrency = 5
	sem := make(chan struct{}, maxConcurrency)
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
	)
	for i := 1; i < len(texts); i++ {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, src string) {
			defer wg.Done()
			defer func() { <-sem }()
			zh, tErr := g.translateOne(ctx, src)
			if tErr != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = tErr
				}
				mu.Unlock()
				return
			}
			results[idx] = zh
		}(i, texts[i])
	}
	wg.Wait()

	// 若至少有一条成功，返回已翻译部分，未成功的项留空由 ChainTranslator 回退处理
	anyOK := false
	for _, r := range results {
		if strings.TrimSpace(r) != "" {
			anyOK = true
			break
		}
	}
	if !anyOK && firstErr != nil {
		return nil, firstErr
	}
	return results, nil
}

// translateOne 调用 Google GTX 接口翻译单条文本。
func (g *GoogleProvider) translateOne(ctx context.Context, text string) (string, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "", nil
	}
	if len(trimmed) > 4500 {
		trimmed = trimmed[:4500]
	}

	u, err := url.Parse(g.endpoint)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("client", "gtx")
	q.Set("sl", "auto")
	q.Set("tl", "zh-CN")
	q.Set("dt", "t")
	u.RawQuery = q.Encode()

	form := url.Values{}
	form.Set("q", trimmed)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36")

	resp, err := g.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return "", err
	}
	return parseGoogleGTXResponse(body)
}

// parseGoogleGTXResponse 解析 Google GTX 返回的多句分段 JSON 译文。
func parseGoogleGTXResponse(body []byte) (string, error) {
	var raw []any
	if err := json.Unmarshal(body, &raw); err != nil {
		return "", fmt.Errorf("parse google response: %w", err)
	}
	if len(raw) == 0 {
		return "", fmt.Errorf("empty google response")
	}
	sentences, ok := raw[0].([]any)
	if !ok {
		return "", fmt.Errorf("unexpected google response shape")
	}
	var sb strings.Builder
	for _, item := range sentences {
		pair, ok := item.([]any)
		if !ok || len(pair) == 0 {
			continue
		}
		if seg, ok := pair[0].(string); ok {
			sb.WriteString(seg)
		}
	}
	out := strings.TrimSpace(sb.String())
	if out == "" {
		return "", fmt.Errorf("empty translated text")
	}
	return out, nil
}
