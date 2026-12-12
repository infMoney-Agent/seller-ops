package translate

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultBingPageURL      = "https://cn.bing.com/translator"
	defaultBingTranslateURL = "https://cn.bing.com/ttranslatev3"
	bingUserAgent           = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"
	bingMaxBatchItems       = 15
	bingMaxBatchRunes       = 1500
	bingSessionTTL          = 10 * time.Minute
)

var (
	bingIGPattern     = regexp.MustCompile(`IG:"([A-Za-z0-9]+)"`)
	bingIIDPattern    = regexp.MustCompile(`data-iid="([^"]+)"`)
	bingParamsPattern = regexp.MustCompile(`params_AbusePreventionHelper\s*=\s*\[(\d+),"([^"]+)"`)
)

// BingProvider 使用微软必应翻译（cn.bing.com/ttranslatev3，免 API Key，大陆可直连，支持批量换行合并翻译）。
type BingProvider struct {
	client       *http.Client
	pageURL      string
	translateURL string

	mu          sync.Mutex
	ig          string
	iid         string
	key         string
	token       string
	sessionExp  time.Time
	requestSeq  atomic.Int64
}

// NewBingProvider 创建微软必应大陆直连免费翻译通道。
func NewBingProvider(client *http.Client, pageURL, translateURL string) *BingProvider {
	c := cloneClientWithJar(client)
	if strings.TrimSpace(pageURL) == "" {
		pageURL = defaultBingPageURL
	}
	if strings.TrimSpace(translateURL) == "" {
		translateURL = defaultBingTranslateURL
	}
	return &BingProvider{
		client:       c,
		pageURL:      pageURL,
		translateURL: translateURL,
	}
}

// cloneClientWithJar 克隆 HTTP 客户端并挂载独立的 CookieJar 以维持必应翻译会话。
func cloneClientWithJar(base *http.Client) *http.Client {
	if base == nil {
		base = buildHTTPClient(0, "")
	}
	jar, _ := cookiejar.New(nil)
	cp := *base
	cp.Jar = jar
	return &cp
}

// Name 返回微软必应翻译通道标识。
func (b *BingProvider) Name() string { return "bing" }

// ensureSession 获取或刷新必应翻译页面的 IG、IID、key 与 token 会话凭证。
func (b *BingProvider) ensureSession(ctx context.Context, forceRefresh bool) (ig, iid, key, token string, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if !forceRefresh && b.ig != "" && b.token != "" && time.Now().Before(b.sessionExp) {
		return b.ig, b.iid, b.key, b.token, nil
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.pageURL, nil)
	if err != nil {
		return "", "", "", "", err
	}
	req.Header.Set("User-Agent", bingUserAgent)
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")

	resp, err := b.client.Do(req)
	if err != nil {
		return "", "", "", "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", "", "", fmt.Errorf("bing page HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return "", "", "", "", err
	}
	html := string(body)

	igMatch := bingIGPattern.FindStringSubmatch(html)
	paramsMatch := bingParamsPattern.FindStringSubmatch(html)
	if len(igMatch) < 2 || len(paramsMatch) < 3 {
		return "", "", "", "", fmt.Errorf("bing session token not found")
	}
	iidVal := "translator.5028"
	if iidMatch := bingIIDPattern.FindStringSubmatch(html); len(iidMatch) >= 2 && strings.TrimSpace(iidMatch[1]) != "" {
		iidVal = strings.TrimSpace(iidMatch[1])
	}

	b.ig = igMatch[1]
	b.iid = iidVal
	b.key = paramsMatch[1]
	b.token = paramsMatch[2]
	b.sessionExp = time.Now().Add(bingSessionTTL)
	b.requestSeq.Store(0)
	return b.ig, b.iid, b.key, b.token, nil
}

type bingTranslateResp struct {
	Translations []struct {
		Text string `json:"text"`
		To   string `json:"to"`
	} `json:"translations"`
}

// TranslateBatchToZh 按字符与条数上限分批合并换行后调用必应翻译接口，若行数错位则自动退回单条翻译。
func (b *BingProvider) TranslateBatchToZh(ctx context.Context, texts []string) ([]string, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	out := make([]string, len(texts))

	// 先构建批次切片（每批最多 12 条且总字符数 <= 900）
	type batchRange struct {
		start int
		end   int
	}
	var batches []batchRange
	for start := 0; start < len(texts); {
		end := start
		runeSum := 0
		for end < len(texts) && (end-start) < bingMaxBatchItems {
			cleaned := collapseSingleLine(texts[end])
			rLen := len([]rune(cleaned))
			if end > start && runeSum+rLen+1 > bingMaxBatchRunes {
				break
			}
			runeSum += rLen + 1
			end++
		}
		batches = append(batches, batchRange{start: start, end: end})
		start = end
	}

	// 先探活第一批，若网络或鉴权失败立即快速失败，触发上层回退
	firstRes, err := b.translateBatch(ctx, texts[batches[0].start:batches[0].end])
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
			res, bErr := b.translateBatch(ctx, texts[r.start:r.end])
			if bErr != nil {
				return
			}
			copy(out[r.start:r.end], res)
		}(br)
	}
	wg.Wait()
	return out, nil
}

// translateBatch 将一个批次合并为多行文本翻译；若返回行数与输入不匹配，则回退为逐条翻译。
func (b *BingProvider) translateBatch(ctx context.Context, chunk []string) ([]string, error) {
	if len(chunk) == 1 {
		zh, err := b.translateRaw(ctx, trimRunes(strings.TrimSpace(chunk[0]), 950))
		if err != nil {
			return nil, err
		}
		return []string{zh}, nil
	}
	cleaned := make([]string, len(chunk))
	for i, s := range chunk {
		cleaned[i] = trimRunes(collapseSingleLine(s), 900)
	}
	joined := strings.Join(cleaned, "\n")
	translated, err := b.translateRaw(ctx, joined)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(translated, "\n")
	if len(lines) == len(chunk) {
		out := make([]string, len(chunk))
		for i, line := range lines {
			out[i] = strings.TrimSpace(line)
		}
		return out, nil
	}

	// 行数不一致时并发受控逐条兜底，确保不错位且不因单条拖慢整批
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
			zh, tErr := b.translateRaw(ctx, src)
			if tErr != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = tErr
				}
				mu.Unlock()
				return
			}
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

// translateRaw 向必应 ttranslatev3 接口发送单次翻译请求，遇到令牌失效时自动刷新会话并重试一次。
func (b *BingProvider) translateRaw(ctx context.Context, text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", nil
	}
	for attempt := 0; attempt < 2; attempt++ {
		ig, iid, key, token, err := b.ensureSession(ctx, attempt > 0)
		if err != nil {
			return "", err
		}
		seq := b.requestSeq.Add(1)
		u, err := url.Parse(b.translateURL)
		if err != nil {
			return "", err
		}
		q := u.Query()
		q.Set("isVertical", "1")
		q.Set("IG", ig)
		q.Set("IID", fmt.Sprintf("%s.%d", iid, seq))
		u.RawQuery = q.Encode()

		form := url.Values{}
		form.Set("fromLang", "auto-detect")
		form.Set("to", "zh-Hans")
		form.Set("text", text)
		form.Set("token", token)
		form.Set("key", key)

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), strings.NewReader(form.Encode()))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
		req.Header.Set("User-Agent", bingUserAgent)
		req.Header.Set("Referer", b.pageURL)

		resp, err := b.client.Do(req)
		if err != nil {
			return "", err
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
		resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			if attempt == 0 && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
				continue
			}
			return "", fmt.Errorf("bing translate HTTP %d", resp.StatusCode)
		}
		if readErr != nil {
			return "", readErr
		}
		var parsed []bingTranslateResp
		if err := json.Unmarshal(body, &parsed); err != nil {
			// 令牌过期时必应会返回 JSON 对象 {"statusCode": 205, ...}
			if attempt == 0 {
				continue
			}
			return "", fmt.Errorf("parse bing response: %w", err)
		}
		if len(parsed) == 0 || len(parsed[0].Translations) == 0 {
			if attempt == 0 {
				continue
			}
			return "", fmt.Errorf("empty bing translation")
		}
		return strings.TrimSpace(parsed[0].Translations[0].Text), nil
	}
	return "", fmt.Errorf("bing translate failed after session refresh")
}

// collapseSingleLine 将文本内的换行压缩为空格，便于多条合并批量翻译后按行拆分。
func collapseSingleLine(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return strings.TrimSpace(s)
}

// trimRunes 按字符数安全截断长文本，避免截断多字节 UTF-8 字符。
func trimRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
