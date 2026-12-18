package application

import (
	"testing"
	"time"
)

func TestBundleMonthlyConsolidatesLowerBoundsIntoUnifiedChildFields(t *testing.T) {
	fact := ProductMonthlyFact{}
	patch := parsedRowPayload{Source: "sellersprite", Fields: map[string]any{
		"monthly_sales": int64(26647), "monthly_revenue": int64(25394590),
		"child_sales_lower_bound": int64(10000), "child_revenue_lower_bound": int64(9530000),
	}}
	applyProductMonthlyPatch(&fact, patch, 1, time.Now())
	if fact.MonthlySales == nil || *fact.MonthlySales != 26647 {
		t.Fatal("parent sales not preserved")
	}
	if fact.ChildSales == nil || *fact.ChildSales != 10000 || !fact.ChildSalesIsLowerBound {
		t.Fatal("child lower bound not consolidated into unified child_sales")
	}
	if fact.ChildRevenueMinor == nil || *fact.ChildRevenueMinor != 9530000 || !fact.ChildRevenueIsLowerBound {
		t.Fatal("child revenue lower bound not consolidated into unified child_revenue_minor")
	}
	if fact.FieldProvenance["child_sales"].Source != "sellersprite" {
		t.Fatal("missing unified provenance for child_sales")
	}
	action, _ := classifyProductMonthlyDiff(fact, patch.Fields, "sellersprite", nil)
	if action != "noop" {
		t.Fatalf("same bundle should be idempotent, got %s", action)
	}
}

func TestExplicitExactOverridesLowerBoundFlag(t *testing.T) {
	bound, revBound := int64(900), int64(619200)
	fact := ProductMonthlyFact{
		ChildSales:               &bound,
		ChildSalesIsLowerBound:   true,
		ChildRevenueMinor:        &revBound,
		ChildRevenueIsLowerBound: true,
		FieldProvenance:          FieldProvenanceMap{"child_sales": {Source: "manual_csv"}, "child_revenue": {Source: "manual_csv"}},
	}
	patch := parsedRowPayload{Source: "manual_csv", Fields: map[string]any{
		"child_sales": int64(850), "child_revenue": int64(584800),
	}}
	applyProductMonthlyPatch(&fact, patch, 32, time.Now())
	if fact.ChildSales == nil || *fact.ChildSales != 850 || fact.ChildSalesIsLowerBound {
		t.Fatal("explicit exact child_sales should clear lower-bound flag")
	}
	if fact.ChildRevenueMinor == nil || *fact.ChildRevenueMinor != 584800 || fact.ChildRevenueIsLowerBound {
		t.Fatal("explicit exact child_revenue should clear lower-bound flag")
	}
}

func TestClearingChildSalesResetsLowerBoundFlag(t *testing.T) {
	bound := int64(900)
	fact := ProductMonthlyFact{ChildSales: &bound, ChildSalesIsLowerBound: true}
	applyProductMonthlyPatch(&fact, parsedRowPayload{Source: "manual_csv", Fields: map[string]any{"child_sales": nil}}, 33, time.Now())
	if fact.ChildSales != nil || fact.ChildSalesIsLowerBound {
		t.Fatal("clearing child_sales must reset lower-bound flag")
	}
}
