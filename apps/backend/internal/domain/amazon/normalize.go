package amazon

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	asinPattern      = regexp.MustCompile(`^[A-Z0-9]{10}$`)
	dimTriplePattern = regexp.MustCompile(`(?i)([0-9]+(?:\.[0-9]+)?)\s*(?:x|×|\*)\s*([0-9]+(?:\.[0-9]+)?)\s*(?:x|×|\*)\s*([0-9]+(?:\.[0-9]+)?)\s*(inches|inch|in|cm|centimeters|mm|millimeters)?`)
	weightPattern    = regexp.MustCompile(`(?i)([0-9]+(?:\.[0-9]+)?)\s*(pounds|pound|lbs|lb|ounces|ounce|oz|kilograms|kilogram|kg|grams|gram|g)\b`)
)

// NormalizeMarketplace 规范化站点代码，首期仅允许 US。
func NormalizeMarketplace(raw string) (string, error) {
	m := strings.ToUpper(strings.TrimSpace(raw))
	if m == "" {
		m = "US"
	}
	if m != "US" {
		return "", NewSourceError(ErrCodeUnsupportedMarketplace, fmt.Sprintf("首期仅支持 US 站点，暂不支持 %s", m), nil)
	}
	return m, nil
}

// NormalizeASIN 规范化并校验 10 位亚马逊 ASIN。
func NormalizeASIN(raw string) (string, error) {
	asin := strings.ToUpper(strings.TrimSpace(raw))
	if !asinPattern.MatchString(asin) {
		return "", NewSourceError(ErrCodeIdentityMismatch, "ASIN 格式无效，须为 10 位字母数字", nil)
	}
	return asin, nil
}

// NormalizeDimensionString 将尺寸文本统一换算为厘米标准格式（L x W x H cm），保留原始文本用于核对。
func NormalizeDimensionString(raw string) (string, string, bool) {
	trimmed := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	if trimmed == "" {
		return "", "", false
	}
	m := dimTriplePattern.FindStringSubmatch(trimmed)
	if len(m) < 5 {
		return "", trimmed, false
	}
	a, err1 := strconv.ParseFloat(m[1], 64)
	b, err2 := strconv.ParseFloat(m[2], 64)
	c, err3 := strconv.ParseFloat(m[3], 64)
	if err1 != nil || err2 != nil || err3 != nil || a <= 0 || b <= 0 || c <= 0 {
		return "", trimmed, false
	}
	unit := strings.ToLower(strings.TrimSpace(m[4]))
	factor := 1.0
	switch unit {
	case "inches", "inch", "in":
		factor = 2.54
	case "mm", "millimeters":
		factor = 0.1
	case "cm", "centimeters", "":
		// 未明确标注单位时，若原文本包含 inch/in 字样按英寸，否则按 cm
		if unit == "" && (strings.Contains(strings.ToLower(trimmed), "inch") || strings.Contains(trimmed, `"`)) {
			factor = 2.54
		}
	}
	ca := Round2(a * factor)
	cb := Round2(b * factor)
	cc := Round2(c * factor)
	return fmt.Sprintf("%.2f x %.2f x %.2f cm", ca, cb, cc), trimmed, true
}

// ParseWeightToGrams 将带单位重量文本换算为克（g）。
func ParseWeightToGrams(raw string) (float64, bool) {
	trimmed := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	if trimmed == "" {
		return 0, false
	}
	m := weightPattern.FindStringSubmatch(trimmed)
	if len(m) < 3 {
		return 0, false
	}
	val, err := strconv.ParseFloat(m[1], 64)
	if err != nil || val <= 0 || math.IsNaN(val) || math.IsInf(val, 0) {
		return 0, false
	}
	unit := strings.ToLower(m[2])
	var grams float64
	switch unit {
	case "pounds", "pound", "lbs", "lb":
		grams = val * 453.59237
	case "ounces", "ounce", "oz":
		grams = val * 28.349523125
	case "kilograms", "kilogram", "kg":
		grams = val * 1000.0
	case "grams", "gram", "g":
		grams = val
	default:
		return 0, false
	}
	return Round2(grams), true
}

var (
	zhDateRE     = regexp.MustCompile(`^(\d{4})\s*年\s*(\d{1,2})\s*月\s*(\d{1,2})\s*日?$`)
	monthDotRepl = strings.NewReplacer(
		"Sept.", "Sep",
		"sept.", "Sep",
		"Jan.", "Jan",
		"Feb.", "Feb",
		"Mar.", "Mar",
		"Apr.", "Apr",
		"Jun.", "Jun",
		"Jul.", "Jul",
		"Aug.", "Aug",
		"Sep.", "Sep",
		"Oct.", "Oct",
		"Nov.", "Nov",
		"Dec.", "Dec",
	)
)

// NormalizeLaunchDate 将亚马逊上架日期文本规范化为 YYYY-MM-DD。
func NormalizeLaunchDate(raw string) (string, bool) {
	cleaned := strings.NewReplacer(
		"\u200e", "",
		"\u200f", "",
		"\u00a0", " ",
	).Replace(raw)
	trimmed := strings.Join(strings.Fields(strings.TrimSpace(cleaned)), " ")
	if trimmed == "" {
		return "", false
	}
	if m := zhDateRE.FindStringSubmatch(trimmed); len(m) == 4 {
		y, err1 := strconv.Atoi(m[1])
		mo, err2 := strconv.Atoi(m[2])
		d, err3 := strconv.Atoi(m[3])
		if err1 == nil && err2 == nil && err3 == nil {
			t := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC)
			if t.Year() == y && int(t.Month()) == mo && t.Day() == d {
				return t.Format("2006-01-02"), true
			}
		}
	}
	trimmed = monthDotRepl.Replace(trimmed)
	layouts := []string{
		"2006-01-02",
		"2006-1-2",
		"January 2, 2006",
		"Jan 2, 2006",
		"2 January 2006",
		"2 Jan 2006",
		"2006/01/02",
		"2006/1/2",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, trimmed); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	return "", false
}

// NormalizeReviewBodyExact 仅统一换行编码（CRLF/CR -> LF）用于评论正文逐字一致判定，不做模糊匹配。
func NormalizeReviewBodyExact(body string) string {
	s := strings.ReplaceAll(body, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return s
}

// NormalizeDimensionForCompare 将尺寸文本规范化以便等值比较，无法解析时回退为清洗空白后的小写文本。
func NormalizeDimensionForCompare(raw string) string {
	if norm, _, ok := NormalizeDimensionString(raw); ok {
		return norm
	}
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(raw)), " "))
}

// Round2 将浮点数四舍五入保留两位小数。
func Round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// EqualFloat2 判断两个浮点数在两位小数精度下是否相等。
func EqualFloat2(a, b float64) bool {
	return math.Abs(Round2(a)-Round2(b)) < 0.005
}

var sellerRegionAliases = map[string]string{
	"cn":                    "CN",
	"chn":                   "CN",
	"china":                 "CN",
	"china mainland":        "CN",
	"mainland china":        "CN",
	"people's republic of china": "CN",
	"中国":                    "CN",
	"中国大陆":                  "CN",
	"中国内地":                  "CN",
	"hk":                    "HK",
	"hkg":                   "HK",
	"hong kong":             "HK",
	"hongkong":              "HK",
	"hong kong sar":         "HK",
	"中国香港":                  "HK",
	"香港":                    "HK",
	"tw":                    "TW",
	"twn":                   "TW",
	"taiwan":                "TW",
	"中国台湾":                  "TW",
	"台湾":                    "TW",
	"mo":                    "MO",
	"macao":                 "MO",
	"macau":                 "MO",
	"中国澳门":                  "MO",
	"澳门":                    "MO",
	"us":                    "US",
	"usa":                   "US",
	"u.s.":                  "US",
	"u.s.a.":                "US",
	"united states":         "US",
	"united states of america": "US",
	"美国":                    "US",
	"gb":                    "GB",
	"uk":                    "GB",
	"gbr":                   "GB",
	"united kingdom":        "GB",
	"great britain":         "GB",
	"england":               "GB",
	"英国":                    "GB",
	"de":                    "DE",
	"deu":                   "DE",
	"germany":               "DE",
	"deutschland":           "DE",
	"德国":                    "DE",
	"jp":                    "JP",
	"jpn":                   "JP",
	"japan":                 "JP",
	"日本":                    "JP",
	"ca":                    "CA",
	"can":                   "CA",
	"canada":                "CA",
	"加拿大":                   "CA",
	"au":                    "AU",
	"aus":                   "AU",
	"australia":             "AU",
	"澳大利亚":                  "AU",
	"fr":                    "FR",
	"fra":                   "FR",
	"france":                "FR",
	"法国":                    "FR",
	"it":                    "IT",
	"ita":                   "IT",
	"italy":                 "IT",
	"意大利":                   "IT",
	"es":                    "ES",
	"esp":                   "ES",
	"spain":                 "ES",
	"西班牙":                   "ES",
	"kr":                    "KR",
	"kor":                   "KR",
	"south korea":           "KR",
	"korea":                 "KR",
	"republic of korea":     "KR",
	"韩国":                    "KR",
	"sg":                    "SG",
	"sgp":                   "SG",
	"singapore":             "SG",
	"新加坡":                   "SG",
	"vn":                    "VN",
	"vnm":                   "VN",
	"vietnam":               "VN",
	"viet nam":              "VN",
	"越南":                    "VN",
	"in":                    "IN",
	"ind":                   "IN",
	"india":                 "IN",
	"印度":                    "IN",
	"mx":                    "MX",
	"mex":                   "MX",
	"mexico":                "MX",
	"墨西哥":                   "MX",
	"nl":                    "NL",
	"netherlands":           "NL",
	"荷兰":                    "NL",
	"pl":                    "PL",
	"poland":                "PL",
	"波兰":                    "PL",
	"il":                    "IL",
	"israel":                "IL",
	"以色列":                   "IL",
	"ae":                    "AE",
	"uae":                   "AE",
	"united arab emirates":  "AE",
	"阿联酋":                   "AE",
	"tr":                    "TR",
	"turkey":                "TR",
	"türkiye":               "TR",
	"土耳其":                   "TR",
	"my":                    "MY",
	"malaysia":              "MY",
	"马来西亚":                  "MY",
	"th":                    "TH",
	"thailand":              "TH",
	"泰国":                    "TH",
	"ph":                    "PH",
	"philippines":           "PH",
	"菲律宾":                   "PH",
	"id":                    "ID",
	"indonesia":             "ID",
	"印度尼西亚":                 "ID",
	"印尼":                    "ID",
	"nz":                    "NZ",
	"new zealand":           "NZ",
	"新西兰":                   "NZ",
	"se":                    "SE",
	"sweden":                "SE",
	"瑞典":                    "SE",
	"ch":                    "CH",
	"switzerland":           "CH",
	"瑞士":                    "CH",
	"ie":                    "IE",
	"ireland":               "IE",
	"爱尔兰":                   "IE",
	"be":                    "BE",
	"belgium":               "BE",
	"比利时":                   "BE",
	"at":                    "AT",
	"austria":               "AT",
	"奥地利":                   "AT",
}

// NormalizeSellerRegion 将卖家所属地文本（ISO 两字母码、常见英文或中文国家/地区名）规范化为标准两字母代码。
func NormalizeSellerRegion(raw string) (string, bool) {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return "", false
	}
	lower := strings.ToLower(strings.Join(strings.Fields(cleaned), " "))
	if code, ok := sellerRegionAliases[lower]; ok {
		return code, true
	}
	// 兜底：两位纯 ASCII 字母直接视为 ISO 3166-1 alpha-2 代码
	if len(cleaned) == 2 &&
		((cleaned[0] >= 'A' && cleaned[0] <= 'Z') || (cleaned[0] >= 'a' && cleaned[0] <= 'z')) &&
		((cleaned[1] >= 'A' && cleaned[1] <= 'Z') || (cleaned[1] >= 'a' && cleaned[1] <= 'z')) {
		return strings.ToUpper(cleaned), true
	}
	return "", false
}
