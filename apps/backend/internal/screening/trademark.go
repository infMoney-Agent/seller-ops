package screening

import (
	"context"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

var trademarkCodePattern = regexp.MustCompile("^(0[1-9]|[12][0-9]|3[0-4])$")
var trademarkLabelPattern = regexp.MustCompile("第([0-9]{2})类")

func trademarkFacets(rows []Object) []Object {
	counts := map[string]int64{}
	for _, row := range rows {
		label := str(row["label"])
		keys := map[string]bool{}
		for _, m := range trademarkLabelPattern.FindAllStringSubmatch(label, -1) {
			if trademarkCodePattern.MatchString(m[1]) {
				keys[m[1]] = true
			}
		}
		if label == "" || strings.Contains(label, "待核实") {
			keys["pending"] = true
		}
		for key := range keys {
			counts[key] += integer(row["count"])
		}
	}
	keys := make([]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	items := make([]Object, 0, len(keys))
	for _, key := range keys {
		label := "第" + key + "类"
		if key == "pending" {
			label = "待核实"
		}
		items = append(items, Object{"value": key, "label": label, "count": counts[key]})
	}
	return items
}

func (s *service) trademarkOptionsUsecase(ctx context.Context, a identity, params url.Values) (any, error) {
	return s.gormTrademarkOptionsUsecase(ctx, a, params)
}
