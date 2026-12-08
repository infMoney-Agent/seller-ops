package ecom

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"
)

//go:embed prompts.json
var promptData []byte
var languages = map[string]string{"en": "English (US)", "de": "German", "fr": "French", "es": "Spanish", "it": "Italian", "jp": "Japanese"}

func prompt(module, key string, values map[string]string) string {
	var prompts map[string]map[string]string
	if e := json.Unmarshal(promptData, &prompts); e != nil {
		panic(e)
	}
	out := prompts[module][key]
	for k, v := range values {
		out = strings.ReplaceAll(out, "{"+k+"}", v)
	}
	return strings.ReplaceAll(strings.ReplaceAll(out, "{{", "{"), "}}", "}")
}
func validatePlatform(platform string) error {
	if platform != "" && platform != "amazon" {
		return httpError{422, "不支持的平台"}
	}
	return nil
}
func (s *Service) listListingLanguages() (Obj, error) {
	return Obj{"languages": languages}, nil
}
func (s *Service) generateListing(ctx context.Context, b Obj) (Obj, error) {
	if e := validatePlatform(text(b["platform"])); e != nil {
		return nil, e
	}
	return s.listing(ctx, false, b)
}
func (s *Service) optimizeListing(ctx context.Context, b Obj) (Obj, error) {
	if e := validatePlatform(text(b["platform"])); e != nil {
		return nil, e
	}
	return s.listing(ctx, true, b)
}
func (s *Service) optimizeAdsRequest(ctx context.Context, query url.Values) (Obj, error) {
	if e := validatePlatform(query.Get("platform")); e != nil {
		return nil, e
	}
	target := 25.0
	if raw := query.Get("target_acos"); raw != "" {
		var e error
		target, e = strconv.ParseFloat(raw, 64)
		if e != nil || math.IsNaN(target) || math.IsInf(target, 0) || target <= 0 || target > 100 {
			return nil, httpError{422, "目标ACoS须大于0且不超过100"}
		}
	}
	return s.optimizeAds(ctx, target)
}
func stringsList(value any) []string {
	out := []string{}
	switch rows := value.(type) {
	case []any:
		for _, v := range rows {
			if s, ok := v.(string); ok {
				out = append(out, s)
			}
		}
	case []string:
		return rows
	}
	return out
}
func (s *Service) listing(ctx context.Context, optimize bool, b Obj) (Obj, error) {
	language := text(b["language"])
	if language == "" {
		language = "en"
	}
	name, ok := languages[language]
	if !ok {
		return nil, httpError{422, "不支持的输出语言"}
	}
	market := text(b["marketplace"])
	if market == "" {
		market = "amazon.com"
	}
	asin := ""
	var p string
	if optimize {
		var e error
		asin, e = validateASIN(text(b["asin"]))
		if e != nil {
			return nil, e
		}
		product, e := s.adapter.Product(ctx, asin)
		if e != nil {
			return nil, e
		}
		p = prompt("listing", "LISTING_TEMPLATE", map[string]string{"product_json": string(jsonBytes(product)), "marketplace": market, "language_name": name}) + "\nOptimize the existing listing above; preserve factual claims. Do not invent competitor data."
	} else {
		details, ok := b["product_details"].(map[string]any)
		if !ok {
			details = Obj{}
		}
		keyword := strings.TrimSpace(text(b["keyword"]))
		if keyword == "" {
			return nil, httpError{422, "关键词不能为空"}
		}
		if details["primary_keyword"] == nil {
			details["primary_keyword"] = keyword
		}
		asin = text(details["asin"])
		p = prompt("listing", "LISTING_TEMPLATE", map[string]string{"product_json": string(jsonBytes(details)), "marketplace": market, "language_name": name})
	}
	raw, e := s.model.Complete(ctx, p, prompt("listing", "SYSTEM_PROMPT", nil), 0.6, 2000)
	if e != nil {
		return nil, e
	}
	title, description := text(raw["title"]), text(raw["description"])
	bullets := stringsList(raw["bullet_points"])
	if len(bullets) != 5 || title == "" {
		return nil, fmt.Errorf("model returned incomplete listing")
	}
	terms := stringsList(raw["search_terms"])
	count := utf8.RuneCountInString(strings.Join(terms, " "))
	if count > 250 {
		count = 250
	}
	return Obj{"asin_reference": asin, "marketplace": market, "language": language, "title": title, "description": description, "bullet_points": bullets, "search_terms": terms, "subject_matter": stringsList(raw["subject_matter"]), "a_plus_draft": text(raw["a_plus_draft"]), "seo_score": number(raw["seo_score"]), "character_counts": Obj{"title": utf8.RuneCountInString(title), "description": utf8.RuneCountInString(description), "search_terms": count}}, nil
}
func (s *Service) optimizeAds(ctx context.Context, target float64) (Obj, error) {
	campaigns, e := s.adapter.Campaigns(ctx)
	if e != nil {
		return nil, e
	}
	out := Obj{"profile_id": osEnv("AMAZON_ADS_PROFILE_ID"), "campaign_count": len(campaigns), "total_spend": 0, "total_sales": 0, "overall_acos": 0, "overall_roas": 0, "keyword_recommendations": []any{}, "budget_recommendations": []any{}, "negative_keyword_suggestions": []any{}, "executive_summary": "未找到广告活动。", "estimated_monthly_savings": 0, "estimated_monthly_sales_increase": 0}
	if len(campaigns) == 0 {
		return out, nil
	}
	metrics := true
	for _, c := range campaigns {
		if c["metrics_available"] == false {
			metrics = false
		}
	}
	if !metrics {
		out["metrics_available"] = false
		out["executive_summary"] = "已读取广告活动配置，但尚无花费、销售和关键词绩效数据，暂不生成出价或收益预测。"
		return out, nil
	}
	spend, sales := 0.0, 0.0
	for _, c := range campaigns {
		spend += number(c["spend"])
		sales += number(c["sales"])
	}
	out["total_spend"] = spend
	out["total_sales"] = sales
	if sales > 0 {
		out["overall_acos"] = spend / sales * 100
	}
	if spend > 0 {
		out["overall_roas"] = sales / spend
	}
	p := prompt("ads", "OPTIMIZATION_TEMPLATE", map[string]string{"campaigns_json": string(jsonBytes(campaigns)), "target_acos": fmt.Sprint(target)})
	raw, e := s.model.Complete(ctx, p, prompt("ads", "SYSTEM_PROMPT", nil), 0.3, 3000)
	if e != nil {
		return nil, e
	}
	for _, key := range []string{"keyword_recommendations", "budget_recommendations", "negative_keyword_suggestions", "executive_summary", "estimated_monthly_savings", "estimated_monthly_sales_increase"} {
		if v, ok := raw[key]; ok {
			out[key] = v
		}
	}
	return out, nil
}
