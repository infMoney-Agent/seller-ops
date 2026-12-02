package domain

import (
	"math"
	"strings"
)

const (
	MaxReviewInsightsPerResearch = 100

	InsightTypePainPoint    = "pain_point"
	InsightTypeDelightPoint = "delight_point"
)

type ReviewInsightInput struct {
	CompetitorASIN  string  `json:"competitor_asin"`
	InsightType     string  `json:"insight_type"`
	Tag             string  `json:"tag"`
	MentionCount    int32   `json:"mention_count"`
	MentionRatioPct float64 `json:"mention_ratio_pct"`
	SampleQuote     string  `json:"sample_quote"`
	ActionAdvice    string  `json:"action_advice"`
}

// ValidateAndNormalizeReviewInsightInput 校验并归一化评论洞察输入。
func ValidateAndNormalizeReviewInsightInput(in ReviewInsightInput) (ReviewInsightInput, error) {
	in.InsightType = strings.TrimSpace(strings.ToLower(in.InsightType))
	if in.InsightType != InsightTypePainPoint && in.InsightType != InsightTypeDelightPoint {
		return in, InvalidArgument("无效的评论洞察类型", FieldViolation{
			Field:       "insight_type",
			Description: "仅允许 pain_point 或 delight_point",
		})
	}
	in.Tag = strings.TrimSpace(in.Tag)
	if in.Tag == "" {
		return in, InvalidArgument("标签关键词不能为空", FieldViolation{
			Field:       "tag",
			Description: "必填",
		})
	}
	if len([]rune(in.Tag)) > 120 {
		return in, InvalidArgument("标签关键词不能超过 120 字", FieldViolation{
			Field:       "tag",
			Description: "最多 120 字",
		})
	}
	in.CompetitorASIN = strings.TrimSpace(in.CompetitorASIN)
	if in.CompetitorASIN != "" {
		norm, err := NormalizeASIN(in.CompetitorASIN)
		if err != nil {
			return in, InvalidArgument("关联竞品 ASIN 格式无效", FieldViolation{
				Field:       "competitor_asin",
				Description: "须为 10 位字母数字 ASIN 或留空",
			})
		}
		in.CompetitorASIN = norm
	}
	if in.MentionCount < 0 {
		return in, InvalidArgument("提及条数不能为负数", FieldViolation{
			Field:       "mention_count",
			Description: "须为非负整数",
		})
	}
	if math.IsNaN(in.MentionRatioPct) || math.IsInf(in.MentionRatioPct, 0) || in.MentionRatioPct < 0 || in.MentionRatioPct > 100 {
		return in, InvalidArgument("提及占比须在 0~100% 之间", FieldViolation{
			Field:       "mention_ratio_pct",
			Description: "须在 0..100",
		})
	}
	in.MentionRatioPct = roundTo(in.MentionRatioPct, 2)
	in.SampleQuote = strings.TrimSpace(in.SampleQuote)
	if len([]rune(in.SampleQuote)) > 2000 {
		return in, InvalidArgument("原声摘录不能超过 2000 字", FieldViolation{
			Field:       "sample_quote",
			Description: "最多 2000 字",
		})
	}
	in.ActionAdvice = strings.TrimSpace(in.ActionAdvice)
	if len([]rune(in.ActionAdvice)) > 500 {
		return in, InvalidArgument("改进/卖点建议不能超过 500 字", FieldViolation{
			Field:       "action_advice",
			Description: "最多 500 字",
		})
	}
	return in, nil
}
