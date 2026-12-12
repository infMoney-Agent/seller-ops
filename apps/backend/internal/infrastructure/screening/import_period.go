package infrastructure

import (
	"regexp"
	"time"

	"seller-ops/backend/internal/screening/data"
)

var defaultPolicyData = data.DefaultPolicy

// period 在基础设施层处理统计周期。
func period(b Object, required bool) (Object, error) {
	spec, err := resolveImportPeriod(b, required)
	if err != nil {
		return nil, err
	}
	return spec.ToMap(), nil
}

// resolveImportPeriod 解析导入统计周期。
func resolveImportPeriod(b Object, required bool) (*ImportPeriodSpec, error) {
	kind := str(b["period_type"])
	if kind == "" {
		kind = "calendar_month"
	}
	observed := str(b["observed_on"])
	var date time.Time
	var e error
	if observed != "" {
		date, e = time.Parse("2006-01-02", observed)
		if e != nil {
			return nil, invalid("观察日期无效")
		}
	} else if required {
		return nil, invalid("确认导入前必须填写观察日期")
	}
	start, end := str(b["period_start"]), str(b["period_end"])
	sourcePeriod := str(b["source_period"])
	switch kind {
	case "calendar_month":
		month := sourcePeriod
		if !sourceMonthPattern.MatchString(month) {
			if sourcePeriod != "" || required {
				return nil, invalid("无法识别来源期，请填写YYYY-MM")
			}
			return pendingImportPeriodSpec(b, kind, observed)
		}
		d, _ := time.Parse("2006-01", month)
		start = d.Format("2006-01-02")
		end = d.AddDate(0, 1, -1).Format("2006-01-02")
	case "rolling_30d":
		if date.IsZero() {
			if required {
				return nil, invalid("滚动30天必须提供观察日期")
			}
			return &ImportPeriodSpec{PeriodType: kind, MinimalPending: true}, nil
		}
		end = date.Format("2006-01-02")
		start = date.AddDate(0, 0, -29).Format("2006-01-02")
	case "custom":
		if start == "" || end == "" {
			return nil, invalid("自定义周期须提供起止日期")
		}
	default:
		return nil, invalid("不支持的统计周期")
	}
	a, e := time.Parse("2006-01-02", start)
	if e != nil {
		return nil, invalid("开始日期无效")
	}
	z, e := time.Parse("2006-01-02", end)
	if e != nil || a.After(z) {
		return nil, invalid("统计日期无效")
	}
	source := str(b["source_type"])
	if source == "" {
		source = "sellersprite"
	}
	if !regexp.MustCompile(`^[A-Za-z0-9_-]{1,50}$`).MatchString(source) {
		return nil, invalid("来源标识无效")
	}
	scope := str(b["default_sales_scope"])
	if scope == "" {
		scope = "unknown"
	}
	if scope != "child" && scope != "parent" && scope != "unknown" {
		return nil, invalid("销量口径无效")
	}
	var obsPtr *string
	if observed != "" {
		obsPtr = stringPtr(observed)
	}
	return &ImportPeriodSpec{
		PeriodType:        kind,
		PeriodStart:       stringPtr(start),
		PeriodEnd:         stringPtr(end),
		StatMonth:         z.Format("2006-01") + "-01",
		ObservedOn:        obsPtr,
		SourceType:        source,
		SourcePeriod:      sourcePeriod,
		DefaultSalesScope: scope,
	}, nil
}

// nullableString 将空字符串转换为 nil，否则返回原字符串。
func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}
