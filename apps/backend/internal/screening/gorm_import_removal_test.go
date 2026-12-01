package screening

import (
	"errors"
	"strconv"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"seller-ops/backend/internal/model"
	"seller-ops/backend/internal/storage/gormrepo"
)

func TestGORMImportRemovalArchivesOrphanAndPreservesAudit(t *testing.T) {
	ctx, s, a, ws := reviewFixture(t)
	g := s.gormStore.DB()
	t.Cleanup(func() {
		for _, m := range []any{&model.ImportRecord{}, &model.ImportTask{}, &model.ScreeningItemMonthlyMetric{}, &model.ScreeningReviewLog{}, &model.ProfitCalculation{}} {
			g.Unscoped().Scopes(gormrepo.WithWorkspace(ws)).Delete(m)
		}
	})
	task := model.ImportTask{WorkspaceID: ws, TaskNo: "removal-" + strconv.FormatUint(ws, 10), FileName: "orphan.csv", Status: "completed", OperatorID: "test"}
	if err := g.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatUint(task.ID, 10)
	item := model.ScreeningItem{WorkspaceID: ws, ASIN: "ORPHAN0001", LastImportTaskID: &task.ID, ManualStatus: "approved", ManualNote: "retain decision", ProfitCalcStatus: "calculated", SourceData: encoded(Object{"source_monthly_history": []Object{{"import_id": id, "stat_month": "2026-10-01"}}})}
	if err := g.Create(&item).Error; err != nil {
		t.Fatal(err)
	}
	for _, m := range []any{
		&model.ImportRecord{WorkspaceID: ws, TaskID: task.ID, RowNo: 1, ASIN: item.ASIN, RawPayload: encoded(Object{"ASIN": item.ASIN}), Status: "success"},
		&model.ScreeningItemMonthlyMetric{WorkspaceID: ws, ItemID: item.ID, ASIN: item.ASIN, StatMonth: "2026-10", SourceTaskID: &task.ID},
		&model.ScreeningReviewLog{WorkspaceID: ws, ItemID: item.ID, ASIN: item.ASIN, ActionType: "single", PrevStatus: "pending", NextStatus: "approved", OperatorID: "test"},
		&model.ProfitCalculation{WorkspaceID: ws, ItemID: item.ID, ASIN: item.ASIN, SellingPrice: 20, CalculatedBy: "test"},
	} {
		if err := g.Create(m).Error; err != nil {
			t.Fatal(err)
		}
	}
	result, err := s.gormRemoveImportHistory(ctx, a, id)
	if err != nil {
		t.Fatal(err)
	}
	if integer(result.(Object)["removed_products"]) != 1 {
		t.Fatalf("orphan was not archived: %#v", result)
	}
	if _, err := s.gormStore.Screening().GetByASIN(ctx, ws, item.ASIN); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("orphan remains visible: %v", err)
	}
	var archived model.ScreeningItem
	if err := g.Unscoped().First(&archived, item.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !archived.DeletedAt.Valid || archived.ManualStatus != "approved" || archived.ManualNote != "retain decision" || archived.ProfitCalcStatus != "calculated" {
		t.Fatalf("audit snapshot lost: %+v", archived)
	}
	for _, m := range []any{&model.ScreeningReviewLog{}, &model.ProfitCalculation{}} {
		var count int64
		if err := g.Model(m).Scopes(gormrepo.WithWorkspace(ws)).Where(clause.Eq{Column: clause.Column{Name: "item_id"}, Value: item.ID}).Count(&count).Error; err != nil || count != 1 {
			t.Fatalf("audit rows changed: count=%d error=%v", count, err)
		}
	}
}
