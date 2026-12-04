package application

import (
	"testing"
	"time"
)

func TestBundleMonthlyKeepsParentChildAndBoundsSeparate(t *testing.T) {
	child := int64(1234)
	fact := ProductMonthlyFact{ChildSales: &child, FieldProvenance: FieldProvenanceMap{}}
	patch := parsedRowPayload{Source: "sellersprite", Fields: map[string]any{
		"monthly_sales": int64(26647), "monthly_revenue": int64(25394590),
		"child_sales_lower_bound": int64(10000), "child_revenue_lower_bound": int64(9530000),
	}}
	applyProductMonthlyPatch(&fact, patch, 1, time.Now())
	if fact.MonthlySales == nil || *fact.MonthlySales != 26647 {
		t.Fatal("parent sales not preserved")
	}
	if fact.ChildSales == nil || *fact.ChildSales != 1234 {
		t.Fatal("parent/bound overwritten exact child sales")
	}
	if fact.ChildSalesLowerBound == nil || *fact.ChildSalesLowerBound != 10000 {
		t.Fatal("missing child lower bound")
	}
	if fact.ChildRevenueMinor != nil {
		t.Fatal("lower bound promoted to exact child revenue")
	}
	if fact.ChildRevenueLowerBoundMinor == nil || *fact.ChildRevenueLowerBoundMinor != 9530000 {
		t.Fatal("missing revenue bound")
	}
	action, _ := classifyProductMonthlyDiff(fact, patch.Fields, "sellersprite", nil)
	if action != "noop" {
		t.Fatalf("same bundle should be idempotent, got %s", action)
	}
}
