package application

import (
	"context"
	"testing"
	"time"

	"seller-ops/backend/internal/domain/selection/research"
)

type cleanupFactRepo struct {
	FactRepo
	removed  []string
	excluded []string
}

func (f *cleanupFactRepo) RemoveProductFromLibrary(_ context.Context, _ uint64, _ string, asin string, _ time.Time) error {
	f.removed = append(f.removed, asin)
	return nil
}

func (f *cleanupFactRepo) ExcludeProductInLibrary(_ context.Context, _ uint64, _ string, asin, _ string, _ string, _ time.Time) error {
	f.excluded = append(f.excluded, asin)
	return nil
}

type cleanupFixture struct {
	UnitOfWork
	ResearchRepo
	facts      *cleanupFactRepo
	rows       map[uint64]domain.ResearchAggregate
	comps      map[uint64][]domain.CompetitorRel
	evalStates map[string]CompetitorEvalState
	audit      fakeSwitchAuditRepo
}

func (f *cleanupFixture) Within(_ context.Context, fn func(Stores) error) error {
	return fn(Stores{Research: f, Facts: f.facts, Audit: &f.audit})
}

func (f *cleanupFixture) GetByIDForUpdate(_ context.Context, ws uint64, mp string, id uint64) (*domain.ResearchAggregate, error) {
	r, ok := f.rows[id]
	if !ok || r.WorkspaceID != ws || r.Marketplace != mp {
		return nil, domain.InvalidArgument("不存在")
	}
	return &r, nil
}

func (f *cleanupFixture) UpdateRecordVersioned(_ context.Context, r *domain.ResearchAggregate, v uint64) error {
	if f.rows[r.ID].Version != v {
		return domain.InvalidArgument("版本冲突")
	}
	f.rows[r.ID] = *r
	return nil
}

func (f *cleanupFixture) ListCompetitors(_ context.Context, _ uint64, _ string, researchID uint64) ([]domain.CompetitorRel, error) {
	return append([]domain.CompetitorRel(nil), f.comps[researchID]...), nil
}

func (f *cleanupFixture) UpsertCompetitor(_ context.Context, _ uint64, _ string, researchID uint64, rel domain.CompetitorRel) error {
	list := f.comps[researchID]
	for i := range list {
		if list[i].CompetitorASIN == rel.CompetitorASIN {
			list[i] = rel
			f.comps[researchID] = list
			return nil
		}
	}
	f.comps[researchID] = append(list, rel)
	return nil
}

func (f *cleanupFixture) DeleteCompetitor(_ context.Context, _ uint64, _ string, researchID uint64, asin string) (bool, error) {
	list := f.comps[researchID]
	out := make([]domain.CompetitorRel, 0, len(list))
	deleted := false
	for _, c := range list {
		if c.CompetitorASIN == asin {
			deleted = true
			continue
		}
		out = append(out, c)
	}
	f.comps[researchID] = out
	return deleted, nil
}

func (f *cleanupFixture) ListEvaluationStatesByASINs(_ context.Context, _ uint64, _ string, asins []string) (map[string]CompetitorEvalState, error) {
	out := map[string]CompetitorEvalState{}
	for _, a := range asins {
		if st, ok := f.evalStates[a]; ok {
			out[a] = st
		}
	}
	return out, nil
}

func TestCleanupCompetitorsProtectsGroupKeptAndResearch(t *testing.T) {
	kept := "kept"
	pending := "pending"
	facts := &cleanupFactRepo{}
	f := &cleanupFixture{
		facts: facts,
		rows: map[uint64]domain.ResearchAggregate{
			1: {
				ID: 1, WorkspaceID: 7, Marketplace: "US", TargetASIN: "B0MAIN0001", Version: 1,
				Group: &domain.ResearchGroup{
					Name:    "组A",
					Members: []domain.GroupMember{{ID: 1, ASIN: "B0MAIN0001"}, {ID: 2, ASIN: "B0PEER0002"}},
				},
			},
		},
		comps: map[uint64][]domain.CompetitorRel{
			1: {
				{CompetitorASIN: "B0LOW00001", Role: domain.RoleDirect, IsSelected: true},
				{CompetitorASIN: "B0KEPT0002", Role: domain.RoleDirect, IsSelected: true},
			},
			2: {
				{CompetitorASIN: "B0RES00003", Role: domain.RoleDirect, IsSelected: true},
			},
		},
		evalStates: map[string]CompetitorEvalState{
			"B0LOW00001": {InScreening: true, ManualStatus: &pending, HasResearch: false},
			"B0KEPT0002": {InScreening: true, ManualStatus: &kept, HasResearch: false},
			"B0RES00003": {InScreening: true, ManualStatus: &pending, HasResearch: true},
		},
	}

	svc := NewService(f, switchFixedClock{t: time.Now()})
	actor := Actor{WorkspaceID: 7, UserID: 1, ActorID: "u1", Role: "owner"}

	res, err := svc.CleanupCompetitors(context.Background(), actor, CleanupCompetitorsInput{
		Meta:          MutationMetaInput{ResearchID: 1, Marketplace: "US", ExpectedVersion: 1, OperationID: "op-clean-1"},
		ASINs:         []string{"B0PEER0002", "B0LOW00001", "B0KEPT0002", "B0RES00003"},
		Action:        "remove",
		ScreeningSync: "delete",
	})
	if err != nil {
		t.Fatalf("CleanupCompetitors error: %v", err)
	}
	if res.AffectedCount != 3 {
		t.Fatalf("expected 3 competitors removed (skipping merge member B0PEER0002), got %+v", res)
	}
	if res.ScreeningAffectedCount != 1 || len(facts.removed) != 1 || facts.removed[0] != "B0LOW00001" {
		t.Fatalf("expected only B0LOW00001 deleted from library, got %+v / %v", res, facts.removed)
	}
	if res.ProtectedKeptCount != 1 || res.ProtectedResearchCount != 1 {
		t.Fatalf("expected 1 kept and 1 research protected, got %+v", res)
	}
	if len(f.comps[1]) != 0 || len(f.comps[2]) != 0 {
		t.Fatalf("expected peer-linked competitor B0RES00003 also removed, got %+v", f.comps)
	}
}
