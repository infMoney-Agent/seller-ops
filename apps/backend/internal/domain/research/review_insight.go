package domain

import (
	"math"
	"strings"
)

const (
	MaxRawReviewsPerResearch      = 500
	MaxCuratedInsightsPerResearch = 100
	MaxReviewInsightsPerResearch  = MaxRawReviewsPerResearch

	InsightTypeReview       = "review"
	InsightTypePainPoint    = "pain_point"
	InsightTypeDelightPoint = "delight_point"

	ReviewSourceManual = "manual"
	ReviewSourceLLM    = "llm"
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
	if in.InsightType != InsightTypeReview && in.InsightType != InsightTypePainPoint && in.InsightType != InsightTypeDelightPoint {
		return in, InvalidArgument("无效的评论分类类型", FieldViolation{
			Field:       "insight_type",
			Description: "仅允许 review、pain_point 或 delight_point",
		})
	}
	in.Tag = strings.TrimSpace(in.Tag)
	if in.InsightType != InsightTypeReview && in.Tag == "" {
		return in, InvalidArgument("标签关键词不能为空", FieldViolation{
			Field:       "tag",
			Description: "痛点/爽点必填",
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
	if in.InsightType == InsightTypeReview && in.SampleQuote == "" {
		return in, InvalidArgument("普通评论正文不能为空", FieldViolation{
			Field:       "sample_quote",
			Description: "必填",
		})
	}
	if len([]rune(in.SampleQuote)) > 10000 {
		return in, InvalidArgument("评论正文不能超过 10000 字", FieldViolation{
			Field:       "sample_quote",
			Description: "最多 10000 字",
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
