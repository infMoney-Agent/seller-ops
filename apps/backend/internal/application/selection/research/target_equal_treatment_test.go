package application

import (
	"context"
	"testing"
	"time"

	"seller-ops/backend/internal/domain/selection/research"
)

type fakeTargetRepo struct {
	fakeSwitchRepo
}

func (r *fakeTargetRepo) GetByID(_ context.Context, wsID uint64, marketplace string, id uint64) (*domain.ResearchAggregate, error) {
	return r.GetByIDForUpdate(context.Background(), wsID, marketplace, id)
}

type fakeTargetFactRepo struct {
	FactRepo
	patches []ProductValueFactsPatch
}

func (f *fakeTargetFactRepo) PatchProductValueFacts(_ context.Context, _ uint64, _, _ string, patches []ProductValueFactsPatch, _ time.Time) error {
	f.patches = append(f.patches, patches...)
	return nil
}

type fakeTargetUoW struct {
	repo  *fakeTargetRepo
	facts *fakeTargetFactRepo
	audit *fakeSwitchAuditRepo
}

func (u *fakeTargetUoW) Within(_ context.Context, fn func(Stores) error) error {
	return fn(Stores{Research: u.repo, Facts: u.facts, Audit: u.audit})
}

func (u *fakeTargetUoW) WithinReadOnly(_ context.Context, fn func(ReadStores) error) error {
	return fn(ReadStores{Research: u.repo, Facts: u.facts, Audit: u.audit})
}

func TestSetCompetitorTargetASINUpdatesTargetSelected(t *testing.T) {
	now := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	repo := &fakeTargetRepo{
		fakeSwitchRepo: fakeSwitchRepo{
			rec: &domain.ResearchAggregate{
				ID:             10,
				WorkspaceID:    1,
				Marketplace:    "US",
				TargetASIN:     "B0PRIMARY1",
				TargetSelected: true,
				Status:         domain.StatusPending,
				Version:        1,
				UpdatedAt:      now,
			},
		},
	}
	facts := &fakeTargetFactRepo{}
	audit := &fakeSwitchAuditRepo{}
	svc := NewService(&fakeTargetUoW{repo: repo, facts: facts, audit: audit}, fixedClock{now: now})
	actor := Actor{WorkspaceID: 1, UserID: 42, ActorID: "u1", DisplayName: "Tester", Role: "owner"}

	f := false
	res, err := svc.SetCompetitor(context.Background(), actor, SetCompetitorInput{
		Meta:     MutationMetaInput{Marketplace: "US", ResearchID: 10, ExpectedVersion: 1, OperationID: "op-target-false"},
		ASIN:     "B0PRIMARY1",
		Role:     domain.RoleDirect,
		Selected: &f,
	})
	if err != nil {
		t.Fatalf("SetCompetitor(target, false) failed: %v", err)
	}
	if res.Version != 2 || res.TargetSelected == nil || *res.TargetSelected != false {
		t.Fatalf("expected version=2 target_selected=false, got %+v", res)
	}
	if repo.rec.TargetSelected != false || len(repo.comps) != 0 {
		t.Fatalf("expected persisted TargetSelected=false and 0 comps, got targetSelected=%v comps=%d", repo.rec.TargetSelected, len(repo.comps))
	}

	tr := true
	res2, err := svc.SetCompetitor(context.Background(), actor, SetCompetitorInput{
		Meta:     MutationMetaInput{Marketplace: "US", ResearchID: 10, ExpectedVersion: 2, OperationID: "op-target-true"},
		ASIN:     "B0PRIMARY1",
		Role:     domain.RoleDirect,
		Selected: &tr,
	})
	if err != nil {
		t.Fatalf("SetCompetitor(target, true) failed: %v", err)
	}
	if res2.Version != 3 || res2.TargetSelected == nil || *res2.TargetSelected != true {
		t.Fatalf("expected version=3 target_selected=true, got %+v", res2)
	}
	if !repo.rec.TargetSelected {
		t.Fatalf("expected persisted TargetSelected=true")
	}
}

func TestBatchUpdateValueMetricsTargetASINEqualTreatment(t *testing.T) {
	now := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	repo := &fakeTargetRepo{
		fakeSwitchRepo: fakeSwitchRepo{
			rec: &domain.ResearchAggregate{
				ID:             11,
				WorkspaceID:    1,
				Marketplace:    "US",
				TargetASIN:     "B0PRIMARY2",
				TargetSelected: true,
				Status:         domain.StatusPending,
				Version:        1,
				UpdatedAt:      now,
			},
		},
	}
	facts := &fakeTargetFactRepo{}
	audit := &fakeSwitchAuditRepo{}
	svc := NewService(&fakeTargetUoW{repo: repo, facts: facts, audit: audit}, fixedClock{now: now})
	actor := Actor{WorkspaceID: 1, UserID: 42, ActorID: "u1", DisplayName: "Tester", Role: "owner"}

	override := int64(2599)
	totalSales := int64(1200)
	fbaFee := int64(450)
	packQty := int32(6)
	spec := "6-pack"
	source := "manual"
	res, err := svc.BatchUpdateCompetitorValueMetrics(context.Background(), actor, BatchUpdateCompetitorValueMetricsInput{
		Meta: MutationMetaInput{Marketplace: "US", ResearchID: 11, ExpectedVersion: 1, OperationID: "op-vm-target-1"},
		Items: []CompetitorValueMetricsPatchItem{
			{
				ASIN:               "B0PRIMARY2",
				Spec:               &spec,
				PackQty:            &packQty,
				PriceOverrideMinor: &override,
				TotalSales:         &totalSales,
				FBAFeeMinor:        &fbaFee,
				Source:             &source,
			},
		},
	})
	if err != nil {
		t.Fatalf("BatchUpdateCompetitorValueMetrics(target) failed: %v", err)
	}
	if res.UpdatedCount != 1 || len(res.SkippedASINs) != 0 {
		t.Fatalf("expected updated=1 skipped=0, got %+v", res)
	}
	if repo.rec.TargetValuePriceOverrideMinor == nil || *repo.rec.TargetValuePriceOverrideMinor != 2599 {
		t.Fatalf("expected TargetValuePriceOverrideMinor=2599, got %v", repo.rec.TargetValuePriceOverrideMinor)
	}
	if len(facts.patches) != 1 || facts.patches[0].TotalSales == nil || *facts.patches[0].TotalSales != 1200 || facts.patches[0].FBAFeeMinor == nil || *facts.patches[0].FBAFeeMinor != 450 {
		t.Fatalf("expected all product value facts patched for target, got %+v", facts.patches)
	}

	// Clear price override and ops/traffic keyword fields
	res2, err := svc.BatchUpdateCompetitorValueMetrics(context.Background(), actor, BatchUpdateCompetitorValueMetricsInput{
		Meta: MutationMetaInput{Marketplace: "US", ResearchID: 11, ExpectedVersion: 2, OperationID: "op-vm-target-2"},
		Items: []CompetitorValueMetricsPatchItem{
			{
				ASIN:                     "B0PRIMARY2",
				ClearPriceOverride:       true,
				ClearTotalSales:          true,
				ClearFBAFee:              true,
				ClearVariationCount:      true,
				ClearAllTrafficKeywords:  true,
				ClearOrganicKeywords:     true,
				ClearAdKeywords:          true,
				ClearRecommendedKeywords: true,
			},
		},
	})
	if err != nil {
		t.Fatalf("BatchUpdateCompetitorValueMetrics(clear) failed: %v", err)
	}
	if res2.UpdatedCount != 1 || repo.rec.TargetValuePriceOverrideMinor != nil {
		t.Fatalf("expected TargetValuePriceOverrideMinor cleared, got %v", repo.rec.TargetValuePriceOverrideMinor)
	}
	lastPatch := facts.patches[len(facts.patches)-1]
	if !lastPatch.ClearTotalSales || !lastPatch.ClearFBAFee || !lastPatch.ClearVariationCount ||
		!lastPatch.ClearAllTrafficKeywords || !lastPatch.ClearOrganicKeywords ||
		!lastPatch.ClearAdKeywords || !lastPatch.ClearRecommendedKeywords {
		t.Fatalf("expected all ops/traffic clear flags forwarded, got %+v", lastPatch)
	}

	// Reject negative traffic keywords
	negKw := int32(-1)
	if _, err := svc.BatchUpdateCompetitorValueMetrics(context.Background(), actor, BatchUpdateCompetitorValueMetricsInput{
		Meta: MutationMetaInput{Marketplace: "US", ResearchID: 11, ExpectedVersion: 3, OperationID: "op-vm-target-neg"},
		Items: []CompetitorValueMetricsPatchItem{
			{
				ASIN:               "B0PRIMARY2",
				AllTrafficKeywords: &negKw,
			},
		},
	}); err == nil {
		t.Fatalf("expected negative all_traffic_keywords to be rejected")
	}
}
