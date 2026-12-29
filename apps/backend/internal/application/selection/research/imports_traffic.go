package application

import "encoding/json"

// addTrafficFields 仅从当前美国站子体的卖家精灵快照提取词数，缺失项保留原值。
func addTrafficFields(raw json.RawMessage, asin string, fields map[string]any) bool {
	var snapshot struct {
		Child struct {
			Traffic *struct {
				ASIN                string
				MarketID            int
				Keywords            *int32
				OrganicKeywords     *int32
				AdKeywords          *int32
				RecommendedKeywords *int32
			} `json:"trafficSource"`
		}
	}
	if json.Unmarshal(raw, &snapshot) != nil {
		return false
	}
	t := snapshot.Child.Traffic
	if t == nil {
		return true
	}
	if t.ASIN != asin || t.MarketID != 1 || t.Keywords == nil || (t.OrganicKeywords != nil && *t.OrganicKeywords > *t.Keywords) {
		return false
	}
	for field, n := range trafficFields(ProductFact{
		AllTrafficKeywords: t.Keywords, OrganicKeywords: t.OrganicKeywords,
		AdKeywords: t.AdKeywords, RecommendedKeywords: t.RecommendedKeywords,
	}) {
		if n != nil {
			if *n < 0 {
				return false
			}
			fields[field] = *n
		}
	}
	return true
}

// trafficFields 返回商品的四类流量词数，保留零值和缺失值的区别。
func trafficFields(p ProductFact) map[string]*int32 {
	return map[string]*int32{
		"all_traffic_keywords": p.AllTrafficKeywords,
		"organic_keywords":     p.OrganicKeywords,
		"ad_keywords":          p.AdKeywords,
		"recommended_keywords": p.RecommendedKeywords,
	}
}

// trafficPatch 在商品行锁内复核预览旧值，防止覆盖未递增 fact_revision 的手工编辑。
func trafficPatch(p parsedRowPayload, current ProductFact) (ProductValueFactsPatch, bool, bool) {
	patch := ProductValueFactsPatch{ASIN: p.ASIN, Source: p.Source}
	changed := false
	for field, old := range trafficFields(current) {
		value, provided := p.Fields[field]
		if !provided {
			continue
		}
		before, present := p.Existing[field]
		if present != (old != nil) || (present && int64(*old) != jsonInt(before)) {
			return patch, false, true
		}
		n := int32(jsonInt(value))
		if old != nil && *old == n {
			continue
		}
		changed = true
		switch field {
		case "all_traffic_keywords":
			patch.AllTrafficKeywords = &n
		case "organic_keywords":
			patch.OrganicKeywords = &n
		case "ad_keywords":
			patch.AdKeywords = &n
		case "recommended_keywords":
			patch.RecommendedKeywords = &n
		}
	}
	return patch, changed, false
}
