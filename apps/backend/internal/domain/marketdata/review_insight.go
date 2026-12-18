package marketdata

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

// ReviewInsightInput 表示跨场景复用的原始评论或 AI/人工提炼的痛点/爽点洞察输入。
type ReviewInsightInput struct {
	CompetitorASIN  string  `json:"competitor_asin"`
	InsightType     string  `json:"insight_type"`
	Tag             string  `json:"tag"`
	MentionCount    int32   `json:"mention_count"`
	MentionRatioPct float64 `json:"mention_ratio_pct"`
	SampleQuote     string  `json:"sample_quote"`
	ActionAdvice    string  `json:"action_advice"`
}
