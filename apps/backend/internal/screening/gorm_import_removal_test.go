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
		cleanupWorkspaceV2(g, ws)
	})
	task := model.ImportTask{WorkspaceID: ws, ImportKind: model.ImportKindScreening, TaskNo: "removal-" + strconv.FormatUint(ws, 10), FileName: "orphan.csv", Status: "completed", OperatorID: "test"}
	if err := g.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatUint(task.ID, 10)
	items := []model.ScreeningItem{{WorkspaceID: ws, ASIN: "ORPHAN0001", LastImportTaskID: &task.ID, ManualStatus: "approved", ManualNote: "retain decision", ProfitCalcStatus: "calculated", SourceData: encoded(Object{"source_monthly_history": []Object{{"import_id": id, "stat_month": "2026-10-01"}}})}}
	seedScreeningItems(t, g, items)
	item := items[0]
	var eval model.ProductEvaluation
	if err := g.Where("workspace_id = ? AND product_id = ?", ws, item.ID).First(&eval).Error; err != nil {
		t.Fatal(err)
	}
	for _, m := range []any{
		&model.ImportRecord{WorkspaceID: ws, RecordKind: model.RecordKindScreening, TaskID: task.ID, RowNo: 1, ASIN: item.ASIN, RawPayload: encoded(Object{"ASIN": item.ASIN}), Status: "success"},
		&model.ProductMonthlyMetric{WorkspaceID: ws, Marketplace: "US", ItemID: item.ID, ASIN: item.ASIN, StatMonth: "2026-10", SourceTaskID: &task.ID},
		&model.ProductEvaluationLog{LogScope: model.LogScopeScreeningReview, WorkspaceID: ws, Marketplace: "US", EvaluationID: eval.ID, ProductID: item.ID, ASIN: item.ASIN, ActionType: "single", PrevStatus: "pending", NextStatus: "approved", OperatorID: "test"},
		&model.ProfitCalculation{CalcKind: model.CalcKindScreening, WorkspaceID: ws, Marketplace: "US", ItemID: item.ID, EvaluationID: eval.ID, ASIN: item.ASIN, SellingPrice: 20, CalculatedBy: "test"},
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
	var archivedProd model.Product
	if err := g.Unscoped().First(&archivedProd, item.ID).Error; err != nil {
		t.Fatal(err)
	}
	var archivedEval model.ProductEvaluation
	if err := g.Unscoped().First(&archivedEval, eval.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !archivedProd.DeletedAt.Valid || !archivedEval.DeletedAt.Valid || archivedEval.ManualStatus != "approved" || archivedEval.ManualNote != "retain decision" || archivedEval.ProfitCalcStatus != "calculated" {
		t.Fatalf("audit snapshot lost: prod=%+v eval=%+v", archivedProd, archivedEval)
	}
	var logCount, calcCount int64
	if err := g.Model(&model.ProductEvaluationLog{}).Scopes(gormrepo.WithWorkspace(ws)).Where(clause.Eq{Column: clause.Column{Name: "product_id"}, Value: item.ID}).Count(&logCount).Error; err != nil || logCount != 1 {
		t.Fatalf("review log rows changed: count=%d error=%v", logCount, err)
	}
	if err := g.Model(&model.ProfitCalculation{}).Scopes(gormrepo.WithWorkspace(ws)).Where(clause.Eq{Column: clause.Column{Name: "item_id"}, Value: item.ID}).Count(&calcCount).Error; err != nil || calcCount != 1 {
		t.Fatalf("profit calc rows changed: count=%d error=%v", calcCount, err)
	}
}
