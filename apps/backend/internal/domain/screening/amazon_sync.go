package domain

import "seller-ops/backend/internal/domain/amazon"

// AmazonFieldChange 表示一次亚马逊采集补齐或确认更新的字段变化记录。
type AmazonFieldChange struct {
	Field      string `json:"field"`
	Label      string `json:"label"`
	OldDisplay string `json:"old_display"`
	NewDisplay string `json:"new_display"`
	RawText    string `json:"raw_text,omitempty"`
}

// FetchAmazonProductResult 表示初筛商品按 ASIN 获取亚马逊资料后的比较与自动补齐结果。
type FetchAmazonProductResult struct {
	Product           Object                    `json:"product"`
	FilledFields      []AmazonFieldChange       `json:"filled_fields"`
	UnchangedFields   []string                  `json:"unchanged_fields"`
	PendingDiffs      []amazon.ConfirmFieldDiff `json:"pending_diffs"`
	UnavailableFields []string                  `json:"unavailable_fields"`
	ConfirmToken      string                    `json:"confirm_token,omitempty"`
	Warnings          []string                  `json:"warnings,omitempty"`
	Source            string                    `json:"source"`
	ObservedAt        string                    `json:"observed_at"`
}

// ConfirmAmazonProductResult 表示用户确认初筛商品差异字段后的写入结果。
type ConfirmAmazonProductResult struct {
	Product          Object                    `json:"product"`
	AppliedFields    []AmazonFieldChange       `json:"applied_fields"`
	SkippedFields    []string                  `json:"skipped_fields"`
	StaleDiffs       []amazon.ConfirmFieldDiff `json:"stale_diffs"`
	NextConfirmToken string                    `json:"next_confirm_token,omitempty"`
	Conflict         bool                      `json:"conflict"`
}
