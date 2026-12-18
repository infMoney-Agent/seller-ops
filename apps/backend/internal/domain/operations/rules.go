package operations

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var asinRE = regexp.MustCompile(`^[A-Z0-9]{10}$`)

// IsValidASIN 判断字符串是否为标准 10 位大写字母数字 ASIN。
func IsValidASIN(raw string) bool {
	return asinRE.MatchString(raw)
}

// ValidateASIN 校验并标准化 ASIN。
func ValidateASIN(raw string) (string, error) {
	asin := strings.ToUpper(raw)
	if !asinRE.MatchString(asin) {
		return "", NewError(422, "ASIN必须为10位字母数字")
	}
	return asin, nil
}

// ValidatePlatform 校验目标电商平台。
func ValidatePlatform(platform string) error {
	if platform != "" && platform != "amazon" {
		return NewError(422, "不支持的平台")
	}
	return nil
}

// ValidateTargetACoS 解析并校验广告目标 ACoS。
func ValidateTargetACoS(raw string) (float64, error) {
	if raw == "" {
		return 25.0, nil
	}
	target, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(target) || math.IsInf(target, 0) || target <= 0 || target > 100 {
		return 0, NewError(422, "目标ACoS须大于0且不超过100")
	}
	return target, nil
}

// ValidateSnapshotLimit 解析并校验快照查询条数。
func ValidateSnapshotLimit(raw string) (int, error) {
	if raw == "" {
		return 100, nil
	}
	limit, err := strconv.Atoi(raw)
	if err != nil || limit < 1 || limit > 1000 {
		return 0, NewError(422, "数量须在1到1000之间")
	}
	return limit, nil
}

// ValidateMonitorConfig 校验并规范化监控配置。
func ValidateMonitorConfig(body Obj) (string, Obj, error) {
	asin, err := ValidateASIN(Text(body["asin"]))
	if err != nil {
		return "", nil, err
	}
	if err := ValidatePlatform(Text(body["platform"])); err != nil {
		return "", nil, err
	}
	interval := 60
	if body["check_interval_minutes"] != nil {
		interval = int(Number(body["check_interval_minutes"]))
	}
	if interval < 60 || interval > 10080 || len([]rune(Text(body["label"]))) > 200 {
		return "", nil, NewError(422, "监控间隔或标签无效")
	}
	rules := Obj{}
	if body["alert_rules"] != nil {
		var ok bool
		rules, ok = body["alert_rules"].(map[string]any)
		if !ok {
			return "", nil, NewError(422, "提醒规则无效")
		}
		for k, v := range rules {
			switch k {
			case "price_drop_pct", "price_rise_pct", "bsr_change_pct", "review_spike":
			default:
				return "", nil, NewError(422, "不支持的提醒规则")
			}
			if Number(v) < 0 {
				return "", nil, NewError(422, "提醒阈值不能小于零")
			}
		}
	}
	value := Obj{
		"asin":                   asin,
		"platform":               "amazon",
		"label":                  Text(body["label"]),
		"check_interval_minutes": interval,
		"alert_rules":            rules,
	}
	return asin, value, nil
}

// EvaluateAlerts 根据前后快照与规则判断是否触发监控预警。
func EvaluateAlerts(current, previous, rules Obj) (bool, string) {
	if previous == nil {
		return false, ""
	}
	old, price := Number(previous["price"]), Number(current["price"])
	if old > 0 {
		if threshold, ok := rules["price_drop_pct"]; ok {
			change := (old - price) / old * 100
			if change >= Number(threshold) {
				return true, fmt.Sprintf("价格下降 %.1f%% ($%.2f → $%.2f)", change, old, price)
			}
		}
		if threshold, ok := rules["price_rise_pct"]; ok {
			change := (price - old) / old * 100
			if change >= Number(threshold) {
				return true, fmt.Sprintf("价格上涨 %.1f%% ($%.2f → $%.2f)", change, old, price)
			}
		}
	}
	if oldRank, rank := Number(previous["bsr_rank"]), Number(current["bsr_rank"]); oldRank > 0 && rank > 0 {
		if threshold, ok := rules["bsr_change_pct"]; ok {
			change := math.Abs(rank-oldRank) / oldRank * 100
			if change >= Number(threshold) {
				direction := "下降"
				if rank < oldRank {
					direction = "上升"
				}
				return true, fmt.Sprintf("畅销排名%s %.1f%% (#%.0f → #%.0f)", direction, change, oldRank, rank)
			}
		}
	}
	if threshold, ok := rules["review_spike"]; ok {
		added := int(Number(current["review_count"]) - Number(previous["review_count"]))
		if float64(added) >= Number(threshold) {
			return true, fmt.Sprintf("评论数突增，新增 %d 条", added)
		}
	}
	return false, ""
}

// SortMonitors 按 ASIN 字典序稳定排列监控项。
func SortMonitors(rows []Obj) {
	sort.Slice(rows, func(i, j int) bool { return Text(rows[i]["asin"]) < Text(rows[j]["asin"]) })
}
