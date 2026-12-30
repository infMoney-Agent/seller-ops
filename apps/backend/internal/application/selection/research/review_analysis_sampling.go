package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	"seller-ops/backend/internal/domain/selection/research"
)

// ensureASINAnalyzable 校验指定 ASIN 属于当前调研（或已合并调研组）的目标商品或已关联竞品。
func ensureASINAnalyzable(ctx context.Context, repo ResearchRepo, wsID uint64, marketplace string, rec *domain.ResearchAggregate, asin string) error {
	if rec == nil {
		return domain.NotFound("未找到对应的商品调研记录")
	}
	if strings.EqualFold(strings.TrimSpace(rec.TargetASIN), asin) {
		return nil
	}
	comps, err := listGroupCompetitors(ctx, repo, wsID, marketplace, rec)
	if err != nil {
		return err
	}
	for _, c := range comps {
		if strings.EqualFold(strings.TrimSpace(c.CompetitorASIN), asin) {
			return nil
		}
	}
	return domain.InvalidArgument("所选商品不属于当前调研的可分析商品", domain.FieldViolation{
		Field:       "asin",
		Description: "仅允许分析当前调研目标商品或已关联竞品",
	})
}

// normalizeReviewAnalysisFilter 校验并归一化星级闭区间筛选参数。
func normalizeReviewAnalysisFilter(minRating, maxRating *int32) (ReviewAnalysisFilterDTO, error) {
	var out ReviewAnalysisFilterDTO
	if minRating != nil {
		v := *minRating
		if v < 1 || v > 5 {
			return out, domain.InvalidArgument("最低星级须在 1~5 之间", domain.FieldViolation{Field: "min_rating", Description: "须在 1..5"})
		}
		out.MinRating = &v
	}
	if maxRating != nil {
		v := *maxRating
		if v < 1 || v > 5 {
			return out, domain.InvalidArgument("最高星级须在 1~5 之间", domain.FieldViolation{Field: "max_rating", Description: "须在 1..5"})
		}
		out.MaxRating = &v
	}
	if out.MinRating != nil && out.MaxRating != nil && *out.MinRating > *out.MaxRating {
		return out, domain.InvalidArgument("最低星级不能大于最高星级", domain.FieldViolation{Field: "min_rating", Description: "须小于等于最高星级"})
	}
	return out, nil
}

type preparedReviewSet struct {
	TotalCount              int32
	EligibleCount           int32
	Analyzed                []preparedReviewSample
	AnalyzedByID            map[uint64]preparedReviewSample
	RatingDistribution      []ReviewAnalysisRatingBucketDTO
	NegativePrioritySampled bool
	BudgetTrimmed           bool
	SamplingNote            string
}

// prepareReviewSamples 对指定商品的原始评论执行星级筛选、清洗、100 条差评优先抽样与输入预算裁剪。
func prepareReviewSamples(all []ReviewInsightDTO, asin string, filter ReviewAnalysisFilterDTO, maxPromptChars int) preparedReviewSet {
	hasRatingFilter := filter.MinRating != nil || filter.MaxRating != nil
	ratingCounts := map[int32]int32{}
	var totalMatched int32
	eligible := make([]preparedReviewSample, 0)

	for _, r := range all {
		if r.InsightType != domain.InsightTypeReview {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(r.CompetitorASIN), asin) {
			continue
		}
		if hasRatingFilter {
			if r.Rating == nil {
				continue
			}
			rv := *r.Rating
			if filter.MinRating != nil && rv < *filter.MinRating {
				continue
			}
			if filter.MaxRating != nil && rv > *filter.MaxRating {
				continue
			}
		}
		totalMatched++
		if r.Rating != nil && *r.Rating >= 1 && *r.Rating <= 5 {
			ratingCounts[*r.Rating]++
		} else {
			ratingCounts[0]++
		}

		text, lang, ok := cleanReviewBody(r)
		if !ok {
			continue
		}
		var helpful int32
		if r.HelpfulVotes != nil {
			helpful = *r.HelpfulVotes
		}
		var ratingCopy *int32
		if r.Rating != nil {
			v := *r.Rating
			ratingCopy = &v
		}
		eligible = append(eligible, preparedReviewSample{
			ID:           r.ID,
			Text:         text,
			Lang:         lang,
			Rating:       ratingCopy,
			HelpfulVotes: helpful,
			ReviewDate:   strings.TrimSpace(r.ReviewDate),
			ParsedDate:   parseReviewDateForSort(r.ReviewDate),
		})
	}

	dist := make([]ReviewAnalysisRatingBucketDTO, 0, len(ratingCounts))
	for star := int32(5); star >= 1; star-- {
		if cnt := ratingCounts[star]; cnt > 0 {
			dist = append(dist, ReviewAnalysisRatingBucketDTO{Rating: star, Count: cnt})
		}
	}
	if cnt := ratingCounts[0]; cnt > 0 {
		dist = append(dist, ReviewAnalysisRatingBucketDTO{Rating: 0, Count: cnt})
	}

	sortSamples := func(list []preparedReviewSample) {
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].HelpfulVotes != list[j].HelpfulVotes {
				return list[i].HelpfulVotes > list[j].HelpfulVotes
			}
			di, dj := list[i].ParsedDate, list[j].ParsedDate
			if di != nil && dj != nil && !di.Equal(*dj) {
				return di.After(*dj)
			}
			if (di != nil) != (dj != nil) {
				return di != nil
			}
			return list[i].ID < list[j].ID
		})
	}

	eligibleCount := int32(len(eligible))
	selected := make([]preparedReviewSample, 0, minInt(len(eligible), reviewMaxSamples))
	negSampled := false

	if len(eligible) <= reviewMaxSamples {
		sortSamples(eligible)
		selected = append(selected, eligible...)
	} else {
		negSampled = true
		var lowStars, highStars, unrated []preparedReviewSample
		for _, item := range eligible {
			if item.Rating == nil {
				unrated = append(unrated, item)
			} else if *item.Rating >= 1 && *item.Rating <= 3 {
				lowStars = append(lowStars, item)
			} else {
				highStars = append(highStars, item)
			}
		}
		sortSamples(lowStars)
		sortSamples(highStars)
		sortSamples(unrated)

		appendUpTo := func(src []preparedReviewSample) {
			for _, item := range src {
				if len(selected) >= reviewMaxSamples {
					return
				}
				selected = append(selected, item)
			}
		}
		appendUpTo(lowStars)
		appendUpTo(highStars)
		appendUpTo(unrated)
	}

	// 按模型输入预算裁剪，始终至少保留 1 条有效样本
	budgetTrimmed := false
	analyzed := make([]preparedReviewSample, 0, len(selected))
	usedChars := 0
	for _, item := range selected {
		est := len([]rune(item.Text)) + 48
		if len(analyzed) > 0 && usedChars+est > maxPromptChars {
			budgetTrimmed = true
			break
		}
		usedChars += est
		analyzed = append(analyzed, item)
	}

	byID := make(map[uint64]preparedReviewSample, len(analyzed))
	for _, item := range analyzed {
		byID[item.ID] = item
	}

	var notes []string
	if negSampled {
		notes = append(notes, fmt.Sprintf("有效评论共 %d 条，已按 1-3 星差评优先、4-5 星次之、无星级补足的策略抽取前 100 条", eligibleCount))
	}
	if budgetTrimmed {
		notes = append(notes, fmt.Sprintf("受模型输入预算限制，实际送审 %d 条评论", len(analyzed)))
	}

	return preparedReviewSet{
		TotalCount:              totalMatched,
		EligibleCount:           eligibleCount,
		Analyzed:                analyzed,
		AnalyzedByID:            byID,
		RatingDistribution:      dist,
		NegativePrioritySampled: negSampled,
		BudgetTrimmed:           budgetTrimmed,
		SamplingNote:            strings.Join(notes, "；"),
	}
}

var meaninglessReviewBodies = map[string]struct{}{
	"ok": {}, "okay": {}, "good": {}, "nice": {}, "great": {}, "fine": {},
	"none": {}, "n/a": {}, "na": {}, "nil": {}, "null": {}, "test": {},
	"好": {}, "不错": {}, "可以": {}, "满意": {}, "无": {}, "暂无": {}, "一般": {},
}

// cleanReviewBody 优先提取中文译文、其次英文原文，过滤空白与无信息正文并按 Unicode 截断至 500 字。
func cleanReviewBody(r ReviewInsightDTO) (string, string, bool) {
	candidates := []struct {
		text string
		lang string
	}{
		{strings.TrimSpace(r.SampleQuoteZh), "zh"},
		{strings.TrimSpace(r.SampleQuote), "en"},
	}
	for _, cand := range candidates {
		if cand.text == "" {
			continue
		}
		norm := normalizeWhitespace(cand.text)
		if !isMeaningfulReviewText(norm) {
			continue
		}
		return truncateRunes(norm, reviewMaxBodyRunes), cand.lang, true
	}
	return "", "", false
}

// isMeaningfulReviewText 判断评论正文是否包含足够的有效语义信息。
func isMeaningfulReviewText(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return false
	}
	if _, trivial := meaninglessReviewBodies[lower]; trivial {
		return false
	}
	alnumOrHan := 0
	for _, r := range lower {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Han, r) {
			alnumOrHan++
		}
	}
	return alnumOrHan >= 2
}

// normalizeWhitespace 折叠连续空白字符为单个空格。
func normalizeWhitespace(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

// truncateRunes 按 Unicode 字符数截断字符串。
func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes])
}

// parseReviewDateForSort 尝试解析常见亚马逊评论日期格式用于倒序排序。
func parseReviewDateForSort(raw string) *time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	// 处理 "Reviewed in the United States on January 2, 2025" 等前缀
	if idx := strings.LastIndex(strings.ToLower(s), " on "); idx >= 0 {
		s = strings.TrimSpace(s[idx+4:])
	}
	layouts := []string{
		time.RFC3339,
		"2006-01-02",
		"2006/01/02",
		"2006-1-2",
		"2006/1/2",
		"January 2, 2006",
		"Jan 2, 2006",
		"2 January 2006",
		"2 Jan 2006",
		"2006年1月2日",
		"2006年01月02日",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			utc := t.UTC()
			return &utc
		}
	}
	return nil
}

// computeSampleFingerprint 计算送审样本集合的确定性 SHA-256 指纹。
func computeSampleFingerprint(asin string, filterJSON []byte, samples []preparedReviewSample) string {
	type fpItem struct {
		ID   uint64 `json:"id"`
		Lang string `json:"lang"`
		Text string `json:"text"`
	}
	items := make([]fpItem, len(samples))
	for i, s := range samples {
		items[i] = fpItem{ID: s.ID, Lang: s.Lang, Text: s.Text}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	raw, _ := json.Marshal(map[string]any{
		"asin":   asin,
		"filter": json.RawMessage(filterJSON),
		"items":  items,
	})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// computeActiveDedupeKey 计算同条件并发分析合并用的唯一占用键。
func computeActiveDedupeKey(wsID uint64, marketplace string, researchID uint64, asin string, filterJSON []byte, sampleFP, provider, model string) string {
	raw, _ := json.Marshal(map[string]any{
		"ws_id":       wsID,
		"marketplace": marketplace,
		"research_id": researchID,
		"asin":        asin,
		"filter":      json.RawMessage(filterJSON),
		"sample_fp":   sampleFP,
		"provider":    provider,
		"model":       model,
	})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
