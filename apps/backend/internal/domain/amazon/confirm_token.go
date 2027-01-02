package amazon

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const DefaultConfirmTokenTTL = 10 * time.Minute

// ConfirmTargetType 标识无任务表确认令牌对应的业务目标类型。
type ConfirmTargetType string

const (
	ConfirmTargetScreeningItem   ConfirmTargetType = "screening_item"
	ConfirmTargetResearchProduct ConfirmTargetType = "research_product"
	ConfirmTargetResearchReview  ConfirmTargetType = "research_review"
)

// ConfirmFieldDiff 表示一条带旧值与候选新值的待确认字段差异。
type ConfirmFieldDiff struct {
	Field           string `json:"field"`
	Label           string `json:"label"`
	CurrentValue    string `json:"current_value"`
	CurrentDisplay  string `json:"current_display"`
	IncomingValue   string `json:"incoming_value"`
	IncomingDisplay string `json:"incoming_display"`
	IncomingRaw     string `json:"incoming_raw,omitempty"`
}

// ConfirmReviewDiff 表示一条带旧值与候选新值的待确认评论差异。
type ConfirmReviewDiff struct {
	ReviewID             uint64 `json:"review_id"`
	ExternalReviewID     string `json:"external_review_id,omitempty"`
	CurrentTitle         string `json:"current_title"`
	CurrentBody          string `json:"current_body"`
	CurrentRating        *int   `json:"current_rating,omitempty"`
	CurrentInsightType   string `json:"current_insight_type"`
	IncomingTitle        string `json:"incoming_title"`
	IncomingBody         string `json:"incoming_body"`
	IncomingRating       *int   `json:"incoming_rating,omitempty"`
	IncomingAuthor       string `json:"incoming_author,omitempty"`
	IncomingReviewDate   string `json:"incoming_review_date,omitempty"`
	IncomingVerified     *bool  `json:"incoming_verified,omitempty"`
	IncomingHelpfulVotes *int   `json:"incoming_helpful_votes,omitempty"`
	IncomingReviewURL    string `json:"incoming_review_url,omitempty"`
	IncomingSource       string `json:"incoming_source"`
	ObservedAtUnix       int64  `json:"observed_at_unix"`
}

// ConfirmTokenPayload 封装服务端签名的无状态确认载荷。
type ConfirmTokenPayload struct {
	ResearchVersion uint64              `json:"rv,omitempty"`
	Version         int                 `json:"v"`
	TargetType      ConfirmTargetType   `json:"t"`
	WorkspaceID     uint64              `json:"ws"`
	Marketplace     string              `json:"mkt"`
	TargetID        uint64              `json:"tid"`
	ASIN            string              `json:"asin"`
	Source          string              `json:"src"`
	ObservedAtUnix  int64               `json:"obs"`
	ExpiresAtUnix   int64               `json:"exp"`
	FieldDiffs      []ConfirmFieldDiff  `json:"fdiffs,omitempty"`
	ReviewDiffs     []ConfirmReviewDiff `json:"rdiffs,omitempty"`
}

// SignConfirmToken 使用服务端密钥对确认载荷生成 HMAC-SHA256 签名令牌。
func SignConfirmToken(secret string, payload ConfirmTokenPayload) (string, error) {
	if len(secret) < 16 {
		return "", errors.New("确认令牌签名密钥未配置")
	}
	payload.Version = 1
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	body := base64.RawURLEncoding.EncodeToString(raw)
	mac := computeConfirmHMAC(secret, body)
	return body + "." + mac, nil
}

// VerifyConfirmToken 校验确认令牌签名、有效期以及租户与目标归属。
func VerifyConfirmToken(secret, token string, now time.Time, expectedType ConfirmTargetType, wsID uint64, targetID uint64) (ConfirmTokenPayload, error) {
	var zero ConfirmTokenPayload
	if len(secret) < 16 {
		return zero, errors.New("确认令牌签名密钥未配置")
	}
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return zero, errors.New("确认凭证无效，请重新获取")
	}
	expectedMac := computeConfirmHMAC(secret, parts[0])
	if !hmac.Equal([]byte(parts[1]), []byte(expectedMac)) {
		return zero, errors.New("确认凭证校验失败，请重新获取")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return zero, errors.New("确认凭证解析失败，请重新获取")
	}
	var payload ConfirmTokenPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return zero, errors.New("确认凭证格式无效，请重新获取")
	}
	if payload.Version != 1 || payload.TargetType != expectedType || payload.WorkspaceID != wsID || payload.TargetID != targetID {
		return zero, errors.New("确认凭证与当前操作目标不匹配")
	}
	if now.Unix() > payload.ExpiresAtUnix {
		return zero, errors.New("确认凭证已过期（超过 10 分钟），请重新获取")
	}
	return payload, nil
}

// computeConfirmHMAC 计算确认令牌的 HMAC-SHA256 签名。
func computeConfirmHMAC(secret, body string) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte("amazon-confirm-v1:"))
	h.Write([]byte(body))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}
