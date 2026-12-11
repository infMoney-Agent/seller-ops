package translate

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	defaultTencentEndpoint = "https://tmt.tencentcloudapi.com"
	tencentService         = "tmt"
	tencentVersion         = "2018-03-21"
	tencentHost            = "tmt.tencentcloudapi.com"
)

// TencentProvider 使用腾讯云机器翻译 TMT 官方 API（需配置 TENCENT_TRANSLATE_SECRET_ID 与 TENCENT_TRANSLATE_SECRET_KEY）。
type TencentProvider struct {
	client    *http.Client
	secretID  string
	secretKey string
	region    string
	endpoint  string
}

// NewTencentProvider 创建腾讯云机器翻译通道。
func NewTencentProvider(client *http.Client, secretID, secretKey, region, endpoint string) *TencentProvider {
	if client == nil {
		client = buildHTTPClient(0, "")
	}
	if strings.TrimSpace(region) == "" {
		region = "ap-guangzhou"
	}
	if strings.TrimSpace(endpoint) == "" {
		endpoint = defaultTencentEndpoint
	}
	return &TencentProvider{
		client:    client,
		secretID:  strings.TrimSpace(secretID),
		secretKey: strings.TrimSpace(secretKey),
		region:    strings.TrimSpace(region),
		endpoint:  endpoint,
	}
}

// Name 返回腾讯云机器翻译通道标识。
func (t *TencentProvider) Name() string { return "tencent" }

type tencentBatchRequest struct {
	Source         string   `json:"Source"`
	Target         string   `json:"Target"`
	ProjectId      int      `json:"ProjectId"`
	SourceTextList []string `json:"SourceTextList"`
}

type tencentBatchResponse struct {
	Response struct {
		TargetTextList []string `json:"TargetTextList"`
		Error          *struct {
			Code    string `json:"Code"`
			Message string `json:"Message"`
		} `json:"Error"`
	} `json:"Response"`
}

// TranslateBatchToZh 调用腾讯云 TextTranslateBatch 接口批量翻译。
func (t *TencentProvider) TranslateBatchToZh(ctx context.Context, texts []string) ([]string, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	out := make([]string, len(texts))
	const maxItems = 10
	for start := 0; start < len(texts); start += maxItems {
		end := start + maxItems
		if end > len(texts) {
			end = len(texts)
		}
		chunk := make([]string, end-start)
		for i, s := range texts[start:end] {
			trimmed := strings.TrimSpace(s)
			if len([]rune(trimmed)) > 1800 {
				trimmed = string([]rune(trimmed)[:1800])
			}
			chunk[i] = trimmed
		}
		translated, err := t.translateChunk(ctx, chunk)
		if err != nil {
			if start == 0 {
				return nil, err
			}
			return out, nil
		}
		for i, v := range translated {
			out[start+i] = v
		}
	}
	return out, nil
}

// translateChunk 使用 TC3-HMAC-SHA256 签名调用腾讯云批量翻译接口。
func (t *TencentProvider) translateChunk(ctx context.Context, texts []string) ([]string, error) {
	payload, err := json.Marshal(tencentBatchRequest{
		Source:         "auto",
		Target:         "zh",
		ProjectId:      0,
		SourceTextList: texts,
	})
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	timestamp := strconv.FormatInt(now.Unix(), 10)
	date := now.Format("2006-01-02")

	contentType := "application/json; charset=utf-8"
	canonicalHeaders := fmt.Sprintf("content-type:%s\nhost:%s\n", contentType, tencentHost)
	signedHeaders := "content-type;host"
	hashedPayload := sha256Hex(payload)
	canonicalRequest := fmt.Sprintf("POST\n/\n\n%s\n%s\n%s", canonicalHeaders, signedHeaders, hashedPayload)

	credentialScope := fmt.Sprintf("%s/%s/tc3_request", date, tencentService)
	stringToSign := fmt.Sprintf("TC3-HMAC-SHA256\n%s\n%s\n%s", timestamp, credentialScope, sha256Hex([]byte(canonicalRequest)))

	secretDate := hmacSHA256([]byte("TC3"+t.secretKey), []byte(date))
	secretService := hmacSHA256(secretDate, []byte(tencentService))
	secretSigning := hmacSHA256(secretService, []byte("tc3_request"))
	signature := hex.EncodeToString(hmacSHA256(secretSigning, []byte(stringToSign)))

	authorization := fmt.Sprintf(
		"TC3-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		t.secretID, credentialScope, signedHeaders, signature,
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Host", tencentHost)
	req.Header.Set("Authorization", authorization)
	req.Header.Set("X-TC-Action", "TextTranslateBatch")
	req.Header.Set("X-TC-Version", tencentVersion)
	req.Header.Set("X-TC-Timestamp", timestamp)
	req.Header.Set("X-TC-Region", t.region)

	resp, err := t.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tencent HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		return nil, err
	}
	var parsed tencentBatchResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("parse tencent response: %w", err)
	}
	if parsed.Response.Error != nil {
		return nil, fmt.Errorf("tencent error %s: %s", parsed.Response.Error.Code, parsed.Response.Error.Message)
	}
	out := make([]string, len(texts))
	for i := range texts {
		if i < len(parsed.Response.TargetTextList) {
			out[i] = strings.TrimSpace(parsed.Response.TargetTextList[i])
		}
	}
	return out, nil
}

// sha256Hex 计算字节切片的 SHA256 十六进制摘要。
func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// hmacSHA256 计算 HMAC-SHA256 消息认证码。
func hmacSHA256(key, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}
