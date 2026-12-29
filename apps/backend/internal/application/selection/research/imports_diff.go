package application

import (
	"fmt"
	"strings"
	"time"
)

// fieldHasConflict 执行应用用例：字段判断是否存在冲突。
func fieldHasConflict(prevProv FieldProvenanceEntry, hasPrevVal bool, newSource string, newAsOf *time.Time) string {
	if !hasPrevVal || prevProv.Source == "" || prevProv.Source == "manual_link" {
		return ""
	}
	if prevProv.Source != newSource {
		return "SOURCE_CONFLICT"
	}
	if newAsOf == nil || prevProv.SourceAsOf == nil {
		return "UNKNOWN_SOURCE_DATE_CONFLICT"
	}
	if newAsOf.Before(*prevProv.SourceAsOf) {
		return "OLDER_SOURCE_CONFLICT"
	}
	return ""
}

// classifyProductDiff 分类判断商品差异。
func classifyProductDiff(cur ProductFact, fields map[string]any, source string, asOf *time.Time) (string, []string) {
	changed := false
	issues := []string{}
	checkField := func(field string, curVal any, curPresent bool) {
		newVal, provided := fields[field]
		if !provided {
			return
		}
		if equalAny(curVal, newVal, curPresent) {
			return
		}
		changed = true
		if reason := fieldHasConflict(cur.FieldProvenance[field], curPresent, source, asOf); reason != "" {
			issues = append(issues, reason+":"+field)
		}
	}
	checkField("title", derefStrPtr(cur.Title), cur.Title != nil)
	checkField("parent_asin", derefStrPtr(cur.ParentASIN), cur.ParentASIN != nil)
	if newImg, provided := fields["image_url"]; provided {
		hasCurImg := cur.ImageURL != nil && strings.TrimSpace(*cur.ImageURL) != ""
		if newImg == nil {
			if hasCurImg {
				changed = true
			}
		} else if !hasCurImg && strings.TrimSpace(fmt.Sprint(newImg)) != "" {
			changed = true
		}
	}
	if newRegion, provided := fields["seller_region"]; provided {
		hasCurRegion := cur.SellerRegion != nil && strings.TrimSpace(*cur.SellerRegion) != ""
		if newRegion == nil {
			if hasCurRegion {
				changed = true
			}
		} else if !hasCurRegion && strings.TrimSpace(fmt.Sprint(newRegion)) != "" {
			changed = true
		}
	}
	if newSellerName, provided := fields["seller_name"]; provided {
		hasCurName := cur.SellerName != nil && strings.TrimSpace(*cur.SellerName) != ""
		if newSellerName == nil {
			if hasCurName {
				changed = true
			}
		} else if !hasCurName && strings.TrimSpace(fmt.Sprint(newSellerName)) != "" {
			changed = true
		}
	}
	checkField("price", derefInt64Ptr(cur.PriceMinor), cur.PriceMinor != nil)
	checkField("fulfillment", derefStrPtr(cur.Fulfillment), cur.Fulfillment != nil)
	checkField("rating", derefInt16Ptr(cur.RatingHundredths), cur.RatingHundredths != nil)
	checkField("review_count", derefInt64Ptr(cur.ReviewCount), cur.ReviewCount != nil)
	for field, old := range trafficFields(cur) {
		if next, provided := fields[field]; provided && !equalAny(derefInt32Ptr(old), next, old != nil) {
			changed = true
			// Value analysis also allows manual edits without field provenance.
			if old != nil {
				issues = append(issues, "VALUE_CONFLICT:"+field)
			}
		}
	}
	if _, ok := fields["price_as_of"]; ok {
		changed = true
	}
	if _, ok := fields["launch_date"]; ok {
		changed = true
	}
	if !changed {
		return "noop", nil
	}
	if len(issues) > 0 {
		return "conflict", issues
	}
	return "update", nil
}

// snapshotProductExistingFields 保存商品现有字段快照供导入差异预览使用。
func snapshotProductExistingFields(cur ProductFact) map[string]any {
	out := map[string]any{}
	if cur.ParentASIN != nil {
		out["parent_asin"] = *cur.ParentASIN
	}
	if cur.Title != nil {
		out["title"] = *cur.Title
	}
	if cur.ImageURL != nil && strings.TrimSpace(*cur.ImageURL) != "" {
		out["image_url"] = strings.TrimSpace(*cur.ImageURL)
	}
	if cur.SellerRegion != nil && strings.TrimSpace(*cur.SellerRegion) != "" {
		out["seller_region"] = strings.TrimSpace(*cur.SellerRegion)
	}
	if cur.SellerName != nil && strings.TrimSpace(*cur.SellerName) != "" {
		out["seller_name"] = strings.TrimSpace(*cur.SellerName)
	}
	if cur.PriceMinor != nil {
		out["price"] = *cur.PriceMinor
	}
	if cur.Fulfillment != nil {
		out["fulfillment"] = *cur.Fulfillment
	}
	if cur.RatingHundredths != nil {
		out["rating"] = *cur.RatingHundredths
	}
	if cur.ReviewCount != nil {
		out["review_count"] = *cur.ReviewCount
	}
	for field, n := range trafficFields(cur) {
		if n != nil {
			out[field] = *n
		}
	}
	return out
}

// snapshotProductMonthlyExistingFields 保存月度指标现有字段快照，保持父体与子体口径独立。
func snapshotProductMonthlyExistingFields(cur ProductMonthlyFact) map[string]any {
	out := map[string]any{}
	if cur.MonthlySales != nil {
		out["monthly_sales"] = *cur.MonthlySales
	}
	if cur.MonthlyRevenueMinor != nil {
		out["monthly_revenue"] = *cur.MonthlyRevenueMinor
	}
	if cur.AvgPriceMinor != nil {
		out["avg_price"] = *cur.AvgPriceMinor
	}
	if cur.ChildSales != nil {
		out["child_sales"] = *cur.ChildSales
		out["child_sales_is_lower_bound"] = cur.ChildSalesIsLowerBound
	}
	if cur.ChildRevenueMinor != nil {
		out["child_revenue"] = *cur.ChildRevenueMinor
		out["child_revenue_is_lower_bound"] = cur.ChildRevenueIsLowerBound
	}
	if cur.BSRRank != nil {
		out["bsr_rank"] = *cur.BSRRank
	}
	if cur.BSRCategory != nil {
		out["bsr_category"] = *cur.BSRCategory
	}
	return out
}

// snapshotKeywordMonthlyExistingFields 保存关键词月度现有字段快照供冲突检查使用。
func snapshotKeywordMonthlyExistingFields(cur KeywordMonthlyFact) map[string]any {
	out := map[string]any{}
	if cur.SearchVolume != nil {
		out["search_volume"] = *cur.SearchVolume
	}
	if cur.PurchaseVolume != nil {
		out["purchase_volume"] = *cur.PurchaseVolume
	}
	if cur.PurchaseRateBP != nil {
		out["purchase_rate"] = *cur.PurchaseRateBP
	}
	if cur.ABARank != nil {
		out["aba_rank"] = *cur.ABARank
	}
	return out
}

// normalizeChildMetricFields 规范化子体销量/销售额与下限标记的配对关系：
// 提供数值时默认补齐 is_lower_bound=false；清空或未提供数值时复位/移除孤立的下限标记。
func normalizeChildMetricFields(fields map[string]any) map[string]any {
	if len(fields) == 0 {
		return fields
	}
	out := make(map[string]any, len(fields)+2)
	for k, v := range fields {
		out[k] = v
	}
	if val, hasSales := out["child_sales"]; hasSales {
		if val == nil {
			out["child_sales_is_lower_bound"] = false
		} else if _, hasFlag := out["child_sales_is_lower_bound"]; !hasFlag {
			out["child_sales_is_lower_bound"] = false
		}
	} else {
		delete(out, "child_sales_is_lower_bound")
	}
	if val, hasRev := out["child_revenue"]; hasRev {
		if val == nil {
			out["child_revenue_is_lower_bound"] = false
		} else if _, hasFlag := out["child_revenue_is_lower_bound"]; !hasFlag {
			out["child_revenue_is_lower_bound"] = false
		}
	} else {
		delete(out, "child_revenue_is_lower_bound")
	}
	return out
}

// classifyProductMonthlyDiff 分类判断商品月度时序差异。
func classifyProductMonthlyDiff(cur ProductMonthlyFact, rawFields map[string]any, source string, asOf *time.Time) (string, []string) {
	fields := normalizeChildMetricFields(rawFields)
	changed := false
	issues := []string{}
	checkField := func(field string, curVal any, curPresent bool) {
		newVal, provided := fields[field]
		if !provided {
			return
		}
		if equalAny(curVal, newVal, curPresent) {
			return
		}
		changed = true
		if field == "bsr_category" && curPresent && newVal != nil && cur.Source != source {
			issues = append(issues, "BSR_CATEGORY_CONFLICT")
			return
		}
		if reason := fieldHasConflict(cur.FieldProvenance[field], curPresent, source, asOf); reason != "" {
			issues = append(issues, reason+":"+field)
		}
	}
	checkField("monthly_sales", derefInt64Ptr(cur.MonthlySales), cur.MonthlySales != nil)
	checkField("child_sales", derefInt64Ptr(cur.ChildSales), cur.ChildSales != nil)
	checkField("child_revenue", derefInt64Ptr(cur.ChildRevenueMinor), cur.ChildRevenueMinor != nil)
	if flag, ok := fields["child_sales_is_lower_bound"].(bool); ok && flag != cur.ChildSalesIsLowerBound {
		changed = true
	}
	if flag, ok := fields["child_revenue_is_lower_bound"].(bool); ok && flag != cur.ChildRevenueIsLowerBound {
		changed = true
	}
	checkField("monthly_revenue", derefInt64Ptr(cur.MonthlyRevenueMinor), cur.MonthlyRevenueMinor != nil)
	checkField("avg_price", derefInt64Ptr(cur.AvgPriceMinor), cur.AvgPriceMinor != nil)
	checkField("bsr_rank", derefInt64Ptr(cur.BSRRank), cur.BSRRank != nil)
	checkField("bsr_category", derefStrPtr(cur.BSRCategory), cur.BSRCategory != nil)
	if !changed {
		return "noop", nil
	}
	if len(issues) > 0 {
		return "conflict", issues
	}
	return "update", nil
}

// classifyKeywordMonthlyDiff 分类判断关键词月度时序差异。
func classifyKeywordMonthlyDiff(cur KeywordMonthlyFact, fields map[string]any, source string, asOf *time.Time) (string, []string) {
	changed := false
	issues := []string{}
	checkField := func(field string, curVal any, curPresent bool) {
		newVal, provided := fields[field]
		if !provided {
			return
		}
		if equalAny(curVal, newVal, curPresent) {
			return
		}
		changed = true
		if reason := fieldHasConflict(cur.FieldProvenance[field], curPresent, source, asOf); reason != "" {
			issues = append(issues, reason+":"+field)
		}
	}
	checkField("search_volume", derefInt64Ptr(cur.SearchVolume), cur.SearchVolume != nil)
	checkField("purchase_volume", derefInt64Ptr(cur.PurchaseVolume), cur.PurchaseVolume != nil)
	checkField("purchase_rate", derefInt32Ptr(cur.PurchaseRateBP), cur.PurchaseRateBP != nil)
	checkField("aba_rank", derefInt64Ptr(cur.ABARank), cur.ABARank != nil)
	if !changed {
		return "noop", nil
	}
	if len(issues) > 0 {
		return "conflict", issues
	}
	return "update", nil
}

// equalAny 执行应用用例：equalany。
func equalAny(curVal, newVal any, curPresent bool) bool {
	if !curPresent && newVal == nil {
		return true
	}
	if !curPresent || newVal == nil {
		return false
	}
	return fmt.Sprint(curVal) == fmt.Sprint(newVal)
}

// derefStrPtr 执行应用用例：derefstrptr。
func derefStrPtr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// derefInt64Ptr 执行应用用例：deref整数64ptr。
func derefInt64Ptr(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

// derefInt32Ptr 执行应用用例：deref整数32ptr。
func derefInt32Ptr(p *int32) int32 {
	if p == nil {
		return 0
	}
	return *p
}

// derefInt16Ptr 执行应用用例：deref整数16ptr。
func derefInt16Ptr(p *int16) int16 {
	if p == nil {
		return 0
	}
	return *p
}
