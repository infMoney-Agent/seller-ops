package domain

import "testing"

func TestValidateAndNormalizeReviewInsightInput(t *testing.T) {
	out, err := ValidateAndNormalizeReviewInsightInput(ReviewInsightInput{
		CompetitorASIN:  " b009fuf6dm ",
		InsightType:     "PAIN_POINT",
		Tag:             "  边缘脱线 / 洗后掉毛 ",
		MentionCount:    84,
		MentionRatioPct: 19.456,
		SampleQuote:     "  Edges frayed after 3 washes. ",
		ActionAdvice:    "  采用超声波热切无边工艺 ",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.CompetitorASIN != "B009FUF6DM" {
		t.Fatalf("CompetitorASIN = %q, want B009FUF6DM", out.CompetitorASIN)
	}
	if out.InsightType != InsightTypePainPoint {
		t.Fatalf("InsightType = %q, want %q", out.InsightType, InsightTypePainPoint)
	}
	if out.MentionRatioPct != 19.46 {
		t.Fatalf("MentionRatioPct = %.2f, want 19.46", out.MentionRatioPct)
	}

	if _, err := ValidateAndNormalizeReviewInsightInput(ReviewInsightInput{
		InsightType: "invalid",
		Tag:         "test",
	}); err == nil {
		t.Fatalf("expected error for invalid insight_type")
	}
	if _, err := ValidateAndNormalizeReviewInsightInput(ReviewInsightInput{
		InsightType:     InsightTypeDelightPoint,
		Tag:             "不留水痕",
		MentionRatioPct: 120,
	}); err == nil {
		t.Fatalf("expected error for ratio > 100")
	}
}
