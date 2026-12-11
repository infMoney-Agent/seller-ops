package translate

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const defaultBaiduEndpoint = "https://fanyi-api.baidu.com/api/trans/vip/translate"

// BaiduProvider 使用百度翻译开放平台官方 API（需配置 BAIDU_TRANSLATE_APP_ID 与 BAIDU_TRANSLATE_SECRET）。
type BaiduProvider struct {
	client   *http.Client
	appID    string
	secret   string
	endpoint string
}

// NewBaiduProvider 创建百度翻译通道。
func NewBaiduProvider(client *http.Client, appID, secret, endpoint string) *BaiduProvider {
	if client == nil {
		client = buildHTTPClient(0, "")
	}
	if strings.TrimSpace(endpoint) == "" {
		endpoint = defaultBaiduEndpoint
	}
	return &BaiduProvider{
		client:   client,
		appID:    strings.TrimSpace(appID),
		secret:   strings.TrimSpace(secret),
		endpoint: endpoint,
	}
}

// Name 返回百度翻译通道标识。
func (b *BaiduProvider) Name() string { return "baidu" }

type baiduResponse struct {
	ErrorCode   string `json:"error_code"`
	ErrorMsg    string `json:"error_msg"`
	TransResult []struct {
		Src string `json:"src"`
		Dst string `json:"dst"`
	} `json:"trans_result"`
}

// TranslateBatchToZh 逐条调用百度翻译 API（百度 API 单条按换行分段，逐条可避免源文本内换行错位）。
func (b *BaiduProvider) TranslateBatchToZh(ctx context.Context, texts []string) ([]string, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	out := make([]string, len(texts))
	var firstErr error
	anyOK := false
	for i, src := range texts {
		if ctx.Err() != nil {
			break
		}
		zh, err := b.translateOne(ctx, src)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			if i == 0 {
				return nil, err
			}
			continue
		}
		out[i] = zh
		if zh != "" {
			anyOK = true
		}
	}
	if !anyOK && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

// translateOne 调用百度翻译 API 翻译单条文本。
func (b *BaiduProvider) translateOne(ctx context.Context, text string) (string, error) {
	q := strings.TrimSpace(text)
	if q == "" {
		return "", nil
	}
	if len([]rune(q)) > 2000 {
		q = string([]rune(q)[:2000])
	}
	salt := strconv.FormatInt(time.Now().UnixNano(), 10)
	sum := md5.Sum([]byte(b.appID + q + salt + b.secret))
	sign := hex.EncodeToString(sum[:])

	form := url.Values{}
	form.Set("q", q)
	form.Set("from", "auto")
	form.Set("to", "zh")
	form.Set("appid", b.appID)
	form.Set("salt", salt)
	form.Set("sign", sign)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := b.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("baidu HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return "", err
	}
	var parsed baiduResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("parse baidu response: %w", err)
	}
	if parsed.ErrorCode != "" && parsed.ErrorCode != "52000" {
		return "", fmt.Errorf("baidu error %s: %s", parsed.ErrorCode, parsed.ErrorMsg)
	}
	parts := make([]string, 0, len(parsed.TransResult))
	for _, seg := range parsed.TransResult {
		parts = append(parts, seg.Dst)
	}
	return strings.TrimSpace(strings.Join(parts, "\n")), nil
}
