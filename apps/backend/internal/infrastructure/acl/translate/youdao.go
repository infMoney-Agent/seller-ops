package translate

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
)

const (
	defaultYoudaoEndpoint = "https://m.youdao.com/translate"
	youdaoMaxBatchItems   = 12
	youdaoMaxBatchRunes   = 1200
)

var (
	youdaoResultBlockPattern = regexp.MustCompile(`(?s)<ul\s+id="translateResult">\s*(.*?)\s*</ul>`)
	youdaoListItemPattern    = regexp.MustCompile(`(?s)<li>(.*?)</li>`)
)

// YoudaoProvider 使用有道移动网页免费翻译接口（免 API Key，大陆可直连）。
type YoudaoProvider struct {
	client   *http.Client
	endpoint string
}

// NewYoudaoProvider 创建有道免费翻译通道。
func NewYoudaoProvider(client *http.Client, endpoint string) *YoudaoProvider {
	if client == nil {
		client = buildHTTPClient(0, "")
	}
	if strings.TrimSpace(endpoint) == "" {
		endpoint = defaultYoudaoEndpoint
	}
	return &YoudaoProvider{
		client:   client,
		endpoint: endpoint,
	}
}

// Name 返回有道翻译通道标识。
func (y *YoudaoProvider) Name() string { return "youdao" }

// TranslateBatchToZh 分批调用有道免费翻译接口，支持并发受控执行。
func (y *YoudaoProvider) TranslateBatchToZh(ctx context.Context, texts []string) ([]string, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	out := make([]string, len(texts))

	type batchRange struct {
		start int
		end   int
	}
	var batches []batchRange
	for start := 0; start < len(texts); {
		end := start
		runeSum := 0
		for end < len(texts) && (end-start) < youdaoMaxBatchItems {
			rLen := len([]rune(collapseSingleLine(texts[end])))
			if end > start && runeSum+rLen+1 > youdaoMaxBatchRunes {
				break
			}
			runeSum += rLen + 1
			end++
		}
		batches = append(batches, batchRange{start: start, end: end})
		start = end
	}

	firstRes, err := y.translateBatch(ctx, texts[batches[0].start:batches[0].end])
	if err != nil {
		return nil, err
	}
	copy(out[batches[0].start:batches[0].end], firstRes)

	if len(batches) == 1 {
		return out, nil
	}

	const maxConcurrency = 5
	sem := make(chan struct{}, maxConcurrency)
	var wg sync.WaitGroup
	for _, br := range batches[1:] {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(r batchRange) {
			defer wg.Done()
			defer func() { <-sem }()
			res, bErr := y.translateBatch(ctx, texts[r.start:r.end])
			if bErr != nil {
				return
			}
			copy(out[r.start:r.end], res)
		}(br)
	}
	wg.Wait()
	return out, nil
}

// translateBatch 将一个批次合并为多行文本发送到有道接口，若返回条数不匹配则逐条回退。
func (y *YoudaoProvider) translateBatch(ctx context.Context, chunk []string) ([]string, error) {
	if len(chunk) == 1 {
		lines, err := y.translateRaw(ctx, trimRunes(collapseSingleLine(chunk[0]), 900))
		if err != nil {
			return nil, err
		}
		return []string{strings.TrimSpace(strings.Join(lines, " "))}, nil
	}
	cleaned := make([]string, len(chunk))
	for i, s := range chunk {
		cleaned[i] = trimRunes(collapseSingleLine(s), 800)
	}
	lines, err := y.translateRaw(ctx, strings.Join(cleaned, "\n"))
	if err != nil {
		return nil, err
	}
	if len(lines) == len(chunk) {
		return lines, nil
	}

	out := make([]string, len(chunk))
	const fallbackConcurrency = 3
	sem := make(chan struct{}, fallbackConcurrency)
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
		anyOK    bool
	)
	for i, item := range cleaned {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, src string) {
			defer wg.Done()
			defer func() { <-sem }()
			single, tErr := y.translateRaw(ctx, src)
			if tErr != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = tErr
				}
				mu.Unlock()
				return
			}
			zh := strings.TrimSpace(strings.Join(single, " "))
			out[idx] = zh
			if zh != "" {
				mu.Lock()
				anyOK = true
				mu.Unlock()
			}
		}(i, item)
	}
	wg.Wait()
	if !anyOK && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

// translateRaw 向有道移动网页发送 POST 翻译请求并解析译文列表。
func (y *YoudaoProvider) translateRaw(ctx context.Context, text string) ([]string, error) {
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	form := url.Values{}
	form.Set("inputtext", text)
	form.Set("type", "AUTO")

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, y.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	req.Header.Set("User-Agent", bingUserAgent)

	resp, err := y.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("youdao HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return nil, err
	}
	return parseYoudaoHTML(string(body))
}

// parseYoudaoHTML 从有道移动网页 HTML 中提取 translateResult 列表项并反转义 HTML 实体。
func parseYoudaoHTML(doc string) ([]string, error) {
	block := youdaoResultBlockPattern.FindStringSubmatch(doc)
	if len(block) < 2 {
		return nil, fmt.Errorf("youdao translateResult not found")
	}
	matches := youdaoListItemPattern.FindAllStringSubmatch(block[1], -1)
	if len(matches) == 0 {
		return nil, fmt.Errorf("empty youdao translation")
	}
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		out = append(out, strings.TrimSpace(html.UnescapeString(m[1])))
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("empty youdao translation")
	}
	return out, nil
}
