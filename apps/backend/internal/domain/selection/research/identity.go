package domain

import (
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	MaxResearchPerScope       = 2000
	MaxKeywordsPerResearch    = 30
	MaxCompetitorsPerResearch = 50
	MaxNoteRunes              = 10000
	MaxKeywordRunes           = 255
	MaxKeywordBytes           = 1020
	MaxOperationIDLen         = 64
	MaxSeriesMonths           = 60
	PriceValidityDays         = 90
	SystemOperationPrefix     = "system:"
	SystemCreateOperationID   = "system:create"
)

var (
	asinRegexp      = regexp.MustCompile(`^[A-Z0-9]{10}$`)
	statMonthRegexp = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}$`)
	decimalRegexp   = regexp.MustCompile(`^-?[0-9]+(?:\.[0-9]+)?$`)
)

// MarketplaceSpec 描述站点白名单及其币种和业务日历时区。
type MarketplaceSpec struct {
	Code     string
	Currency string
	Timezone string
	Location *time.Location
}

var marketplaceWhitelist = map[string]MarketplaceSpec{
	"US": {
		Code:     "US",
		Currency: "USD",
		Timezone: "America/Los_Angeles",
	},
}

// init 初始化包级静态配置与默认规则。
func init() {
	for code, spec := range marketplaceWhitelist {
		loc, err := time.LoadLocation(spec.Timezone)
		if err != nil {
			loc = time.FixedZone("PST", -8*3600)
		}
		spec.Location = loc
		marketplaceWhitelist[code] = spec
	}
}

// NormalizeMarketplace 校验站点白名单（一期仅开放 US）。
func NormalizeMarketplace(raw string) (MarketplaceSpec, error) {
	code := strings.ToUpper(strings.TrimSpace(raw))
	spec, ok := marketplaceWhitelist[code]
	if !ok {
		return MarketplaceSpec{}, InvalidArgument("一期仅支持 US 站点", FieldViolation{Field: "marketplace", Description: "仅支持 US"})
	}
	return spec, nil
}

// NormalizeASIN 统一 trim、大写并校验 10 位字母数字 ASIN。
func NormalizeASIN(raw string) (string, error) {
	v := strings.ToUpper(strings.TrimSpace(raw))
	if !asinRegexp.MatchString(v) {
		return "", InvalidArgument("ASIN 格式无效，须为 10 位字母或数字", FieldViolation{Field: "asin", Description: "须为 10 位大写字母或数字"})
	}
	return v, nil
}

// ParseStatMonth 严格校验 YYYY-MM 并返回当月 1 日 UTC 日期与规范字符串。
func ParseStatMonth(raw string) (time.Time, string, error) {
	v := strings.TrimSpace(raw)
	if !statMonthRegexp.MatchString(v) {
		return time.Time{}, "", InvalidArgument("月份格式无效，须为 YYYY-MM", FieldViolation{Field: "stat_month", Description: "格式须为 YYYY-MM"})
	}
	t, err := time.Parse("2006-01", v)
	if err != nil {
		return time.Time{}, "", InvalidArgument("月份日期无效", FieldViolation{Field: "stat_month", Description: "无效的年月"})
	}
	d := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	return d, d.Format("2006-01"), nil
}

// CurrentMarketplaceMonth 返回指定站点业务日历的当前自然月（当月 1 日 UTC）。
func CurrentMarketplaceMonth(now time.Time, loc *time.Location) (time.Time, string) {
	if loc == nil {
		loc = time.UTC
	}
	local := now.In(loc)
	d := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, time.UTC)
	return d, d.Format("2006-01")
}

// DefaultEndMonth 返回站点业务日历中的上一个完整自然月（当月 1 日 UTC）。
func DefaultEndMonth(now time.Time, loc *time.Location) (time.Time, string) {
	cur, _ := CurrentMarketplaceMonth(now, loc)
	prev := cur.AddDate(0, -1, 0)
	return prev, prev.Format("2006-01")
}

// NormalizeKeyword 按方案 3.1 执行 Unicode NFKC、Unicode 小写、空白折叠与长度校验。
// 不去标点、不词干化、不翻译、不合并单复数。
func NormalizeKeyword(raw string) (display string, normalized string, err error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", InvalidArgument("关键词不能为空", FieldViolation{Field: "keyword", Description: "不能为空"})
	}
	nfkc := norm.NFKC.String(trimmed)
	var b strings.Builder
	b.Grow(len(nfkc))
	inSpace := false
	for _, r := range nfkc {
		if unicode.IsSpace(r) {
			if !inSpace && b.Len() > 0 {
				b.WriteByte(' ')
				inSpace = true
			}
			continue
		}
		inSpace = false
		b.WriteRune(unicode.ToLower(r))
	}
	normalized = strings.TrimSpace(b.String())
	if normalized == "" {
		return "", "", InvalidArgument("关键词不能为空", FieldViolation{Field: "keyword", Description: "不能为空"})
	}
	if utf8.RuneCountInString(normalized) > MaxKeywordRunes || len(normalized) > MaxKeywordBytes {
		return "", "", InvalidArgument("关键词长度超限（最多 255 字符 / 1020 字节）", FieldViolation{Field: "keyword", Description: "长度超限"})
	}
	if utf8.RuneCountInString(trimmed) > MaxKeywordRunes {
		return "", "", InvalidArgument("关键词原文长度超限（最多 255 字符）", FieldViolation{Field: "keyword", Description: "长度超限"})
	}
	return trimmed, normalized, nil
}

// ParseMinorAmount 使用十进制定点解析金额为最小货币单位（如美分），禁止经 float64 解析。
func ParseMinorAmount(raw string, maxDecimals int) (int64, error) {
	v := strings.TrimSpace(raw)
	if !decimalRegexp.MatchString(v) {
		return 0, InvalidArgument("金额格式无效", FieldViolation{Field: "amount", Description: "须为有效十进制数字"})
	}
	if strings.HasPrefix(v, "-") {
		return 0, InvalidArgument("金额不能为负数", FieldViolation{Field: "amount", Description: "不能为负"})
	}
	if maxDecimals >= 0 {
		if dot := strings.IndexByte(v, '.'); dot >= 0 && len(v)-dot-1 > maxDecimals {
			return 0, InvalidArgument("金额小数位超限", FieldViolation{Field: "amount", Description: "小数位过多"})
		}
	}
	r, ok := new(big.Rat).SetString(v)
	if !ok {
		return 0, InvalidArgument("金额解析失败")
	}
	scaled := new(big.Rat).Mul(r, big.NewRat(100, 1))
	return roundRatToInt64(scaled)
}

// ParsePercentBP 将百分号或小数比例严格解析为 basis points（10000 = 100%）。
func ParsePercentBP(raw string, requirePercent bool) (int32, error) {
	v := strings.TrimSpace(raw)
	hasPct := strings.HasSuffix(v, "%")
	if requirePercent && !hasPct {
		return 0, InvalidArgument("比例必须带百分号（例如 12.34%）", FieldViolation{Field: "rate", Description: "缺少百分号"})
	}
	if hasPct {
		v = strings.TrimSpace(strings.TrimSuffix(v, "%"))
	}
	if !decimalRegexp.MatchString(v) || strings.HasPrefix(v, "-") {
		return 0, InvalidArgument("比例格式无效", FieldViolation{Field: "rate", Description: "须为非负数字"})
	}
	r, ok := new(big.Rat).SetString(v)
	if !ok {
		return 0, InvalidArgument("比例解析失败")
	}
	factor := big.NewRat(10000, 1)
	if hasPct {
		factor = big.NewRat(100, 1)
	}
	bp, err := roundRatToInt64(new(big.Rat).Mul(r, factor))
	if err != nil || bp < 0 || bp > 10000 {
		return 0, InvalidArgument("比例超出 0%~100% 范围", FieldViolation{Field: "rate", Description: "须在 0..10000bp 之间"})
	}
	return int32(bp), nil
}

// ParseRatingHundredths 将评分（0..5，最多 2 位小数）解析为百分之一星（0..500）。
func ParseRatingHundredths(raw string) (int16, error) {
	v := strings.TrimSpace(raw)
	if !decimalRegexp.MatchString(v) || strings.HasPrefix(v, "-") {
		return 0, InvalidArgument("评分格式无效", FieldViolation{Field: "rating", Description: "须为 0..5 数字"})
	}
	if dot := strings.IndexByte(v, '.'); dot >= 0 && len(v)-dot-1 > 2 {
		return 0, InvalidArgument("评分最多保留 2 位小数", FieldViolation{Field: "rating", Description: "最多 2 位小数"})
	}
	r, ok := new(big.Rat).SetString(v)
	if !ok {
		return 0, InvalidArgument("评分解析失败")
	}
	val, err := roundRatToInt64(new(big.Rat).Mul(r, big.NewRat(100, 1)))
	if err != nil || val < 0 || val > 500 {
		return 0, InvalidArgument("评分超出 0..5 范围", FieldViolation{Field: "rating", Description: "须在 0..5 之间"})
	}
	return int16(val), nil
}

// ParseNonNegativeInt 解析非负整数数量。
func ParseNonNegativeInt(raw string) (int64, error) {
	v := strings.TrimSpace(raw)
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 0 {
		return 0, InvalidArgument("数量须为非负整数", FieldViolation{Field: "quantity", Description: "须为非负整数"})
	}
	return n, nil
}

// ValidateOperationID 校验客户端幂等操作 ID，禁用内部 system: 前缀。
func ValidateOperationID(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" || len(v) > MaxOperationIDLen {
		return "", InvalidArgument("operation_id 不能为空且不超过 64 字符", FieldViolation{Field: "operation_id", Description: "长度须在 1..64"})
	}
	if strings.HasPrefix(strings.ToLower(v), SystemOperationPrefix) {
		return "", InvalidArgument("operation_id 不能使用保留前缀 system:", FieldViolation{Field: "operation_id", Description: "禁止 system: 前缀"})
	}
	return v, nil
}

// ValidateNote 校验单条调研笔记长度（最多 10,000 字符）。
func ValidateNote(field, raw string) error {
	if utf8.RuneCountInString(raw) > MaxNoteRunes {
		return InvalidArgument("笔记内容超过 10,000 字符上限", FieldViolation{Field: field, Description: "最多 10,000 字符"})
	}
	return nil
}

// roundRatToInt64 使用四舍五入（远离零）将有理数安全转换为 int64，并做溢出检查。
func roundRatToInt64(r *big.Rat) (int64, error) {
	if r == nil {
		return 0, InvalidArgument("数值为空")
	}
	half := big.NewRat(1, 2)
	var adjusted *big.Rat
	if r.Sign() >= 0 {
		adjusted = new(big.Rat).Add(r, half)
	} else {
		adjusted = new(big.Rat).Sub(r, half)
	}
	num := adjusted.Num()
	den := adjusted.Denom()
	q := new(big.Int).Quo(num, den)
	if !q.IsInt64() {
		return 0, InvalidArgument("数值计算溢出")
	}
	return q.Int64(), nil
}

// SafeInt64ToInt32 做范围检查避免溢出截断。
func SafeInt64ToInt32(v int64) (int32, error) {
	if v < math.MinInt32 || v > math.MaxInt32 {
		return 0, InvalidArgument("数值超出 int32 范围")
	}
	return int32(v), nil
}
