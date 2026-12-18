package infrastructure

import (
	"regexp"
	"time"
)

var filenameMonthPattern = regexp.MustCompile(`(?:^|[^0-9])((?:19|20)[0-9]{2})[._-](0[1-9]|1[0-2])`)
var sourceMonthPattern = regexp.MustCompile(`^(?:19|20)[0-9]{2}-(0[1-9]|1[0-2])$`)
var importDayLocation = time.FixedZone("Asia/Shanghai", 8*60*60)

// sourcePeriodFromFilename 在基础设施层处理来源数据统计周期从filename。
func sourcePeriodFromFilename(name string) string {
	months := map[string]bool{}
	for _, match := range filenameMonthPattern.FindAllStringSubmatchIndex(name, -1) {
		end := match[1]
		if end < len(name) && name[end] >= '0' && name[end] <= '9' {
			continue
		}
		months[name[match[2]:match[3]]+"-"+name[match[4]:match[5]]] = true
	}
	if len(months) != 1 {
		return ""
	}
	for month := range months {
		return month
	}
	return ""
}

// Explicit form values win. The source month and observation date have separate
// meanings: an old source month must never be replaced by today's month.
// applyImportDefaults 应用导入默认配置。
func applyImportDefaults(values Object, name string, now time.Time) {
	if str(values["observed_on"]) == "" {
		values["observed_on"] = now.In(importDayLocation).Format("2006-01-02")
	}
	if str(values["source_period"]) == "" && (str(values["period_type"]) == "" || values["period_type"] == "calendar_month") {
		values["source_period"] = sourcePeriodFromFilename(name)
	}
}

// pendingImportPeriodSpec 在基础设施层处理待处理导入统计周期spec。
func pendingImportPeriodSpec(b Object, kind, observed string) (*ImportPeriodSpec, error) {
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
	if scope != "unknown" && scope != "child" && scope != "parent" {
		return nil, invalid("销量口径无效")
	}
	var obsPtr *string
	if observed != "" {
		obsPtr = stringPtr(observed)
	}
	return &ImportPeriodSpec{
		PeriodType:        kind,
		ObservedOn:        obsPtr,
		SourcePeriod:      "",
		SourceType:        source,
		DefaultSalesScope: scope,
	}, nil
}
