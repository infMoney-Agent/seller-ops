package research_test

import (
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"
	application "seller-ops/backend/internal/application/selection/research"
	"seller-ops/backend/internal/model"
)

func TestRemoveCompetitorDelistsLibraryAtomically(t *testing.T) {
	ctx, store, _, svc, actor := openPublicIDTestEnv(t)
	_, otherStore, _, otherSvc, otherActor := openPublicIDTestEnv(t)
	const target = "B0DELIST01"
	const competitor = "B0DELIST02"
	rec, err := svc.EnsureResearch(ctx, actor, "US", target)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.EnsureResearch(ctx, actor, "US", competitor); err != nil {
		t.Fatal(err)
	}
	if _, err := otherSvc.EnsureResearch(ctx, otherActor, "US", competitor); err != nil {
		t.Fatal(err)
	}
	for _, seed := range []struct {
		db *gorm.DB
		ws uint64
	}{{store.DB(), actor.WorkspaceID}, {otherStore.DB(), otherActor.WorkspaceID}} {
		for _, row := range []any{&model.Product{}, &model.ProductEvaluation{}} {
			if err := seed.db.Model(row).Where("workspace_id = ? AND asin = ?", seed.ws, competitor).Update("in_screening", true).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	version := rec.Version
	seq := 0
	meta := func() application.MutationMetaInput {
		seq++
		return application.MutationMetaInput{Marketplace: "US", ResearchID: rec.ID, ExpectedVersion: version, OperationID: time.Now().Format("20060102150405.000000000")}
	}
	add := func() {
		t.Helper()
		out, err := svc.SetCompetitor(ctx, actor, application.SetCompetitorInput{Meta: meta(), ASIN: competitor, Role: "direct", Selected: boolPtr(true)})
		if err != nil {
			t.Fatal(err)
		}
		version = out.Version
	}
	assertLibrary := func(ws uint64, want bool) {
		t.Helper()
		var product model.Product
		if err := store.DB().Where("workspace_id = ? AND marketplace = ? AND asin = ?", ws, "US", competitor).First(&product).Error; err != nil {
			t.Fatal(err)
		}
		var eval model.ProductEvaluation
		if err := store.DB().Where("workspace_id = ? AND marketplace = ? AND asin = ?", ws, "US", competitor).First(&eval).Error; err != nil {
			t.Fatal(err)
		}
		if product.InScreening != want || eval.InScreening != want {
			t.Fatalf("library membership mismatch: product=%v evaluation=%v want=%v", product.InScreening, eval.InScreening, want)
		}
		if !product.HasResearchFact || !eval.HasResearch {
			t.Fatal("delisting erased research history")
		}
	}
	add()
	out, err := svc.RemoveCompetitor(ctx, actor, application.RemoveCompetitorInput{Meta: meta(), ASIN: competitor})
	if err != nil {
		t.Fatal(err)
	}
	version = out.Version
	assertLibrary(actor.WorkspaceID, true) // Ordinary unlink must retain library membership.
	add()
	const callback = "test:fail-library-evaluation"
	if err := store.DB().Callback().Update().Before("gorm:update").Register(callback, func(tx *gorm.DB) {
		if changes, ok := tx.Statement.Dest.(map[string]any); ok && tx.Statement.Table == "product_evaluations" {
			if _, found := changes["in_screening"]; found {
				tx.AddError(errors.New("injected library update failure"))
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	failedMeta := meta()
	_, err = svc.RemoveCompetitor(ctx, actor, application.RemoveCompetitorInput{Meta: failedMeta, ASIN: competitor, DelistFromLibrary: true})
	store.DB().Callback().Update().Remove(callback)
	if err == nil {
		t.Fatal("expected failed library update")
	}
	assertLibrary(actor.WorkspaceID, true)
	detail, err := svc.GetResearch(ctx, actor, application.GetResearchInput{Marketplace: "US", ResearchID: rec.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Competitors) != 1 {
		t.Fatal("failed delisting did not roll back competitor removal")
	}
	out, err = svc.RemoveCompetitor(ctx, actor, application.RemoveCompetitorInput{Meta: failedMeta, ASIN: competitor, DelistFromLibrary: true})
	if err != nil {
		t.Fatal(err)
	}
	version = out.Version
	assertLibrary(actor.WorkspaceID, false)
	assertLibrary(otherActor.WorkspaceID, true)
	// A replay remains idempotent after removal.
	if replay, err := svc.RemoveCompetitor(ctx, actor, application.RemoveCompetitorInput{Meta: failedMeta, ASIN: competitor, DelistFromLibrary: true}); err != nil || replay.Version != out.Version {
		t.Fatalf("replay failed: %v", err)
	}
	if _, err := svc.RemoveCompetitor(ctx, actor, application.RemoveCompetitorInput{Meta: meta(), ASIN: target, DelistFromLibrary: true}); err == nil {
		t.Fatal("target product must not be delisted as a competitor")
	}
}
