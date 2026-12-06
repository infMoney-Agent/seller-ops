package infrastructure

import (
	"gorm.io/datatypes"
	"seller-ops/backend/internal/model"
	"seller-ops/backend/internal/storage/gormrepo"
	"testing"
)

func TestResearchBadgeUsesAuthoritativeEvaluationState(t *testing.T) {
	item := model.ScreeningItem{HasResearch: true, ResearchStatus: "in_progress", ManualStatus: "approved", SourceData: datatypes.JSON([]byte(`{"has_research":false,"research_status":"rejected"}`))}
	out := gormItemToObject(gormrepo.ScreeningItemWithDetails{Item: item})
	if out["has_research"] != true || out["research_status"] != "in_progress" || out["review_status"] != "kept" {
		t.Fatalf("research badge changed manual review or used imported state: %+v", out)
	}
	item.HasResearch = false
	item.ResearchStatus = ""
	item.SourceData = datatypes.JSON([]byte(`{"has_research":true,"research_status":"in_progress"}`))
	out = gormItemToObject(gormrepo.ScreeningItemWithDetails{Item: item})
	if out["has_research"] != false || out["research_status"] != "" {
		t.Fatal("source data forged research membership")
	}
}
