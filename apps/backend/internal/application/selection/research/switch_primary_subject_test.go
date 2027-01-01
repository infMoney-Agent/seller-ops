package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"seller-ops/backend/internal/domain/selection/research"
)

type fakeSwitchRepo struct {
	ResearchRepo
	rec               *domain.ResearchAggregate
	byASIN            map[string]*domain.ResearchAggregate
	comps             []domain.CompetitorRel
	switchCalls       int
	lastNewTargetASIN string
	lastOldRole       domain.Role
	lastOldSortOrder  int32
}

func (r *fakeSwitchRepo) GetByIDForUpdate(_ context.Context, wsID uint64, marketplace string, id uint64) (*domain.ResearchAggregate, error) {
	if r.rec != nil && r.rec.WorkspaceID == wsID && r.rec.Marketplace == marketplace && r.rec.ID == id {
		cp := *r.rec
		return &cp, nil
	}
	return nil, domain.NotFound("调研记录不存在")
}

func (r *fakeSwitchRepo) GetByASIN(_ context.Context, _ uint64, _ string, asin string) (*domain.ResearchAggregate, error) {
	if r.byASIN == nil {
		return nil, nil
	}
	if rec, ok := r.byASIN[asin]; ok && rec != nil {
		cp := *rec
		return &cp, nil
	}
	return nil, nil
}

func (r *fakeSwitchRepo) ListCompetitors(_ context.Context, _ uint64, _ string, _ uint64) ([]domain.CompetitorRel, error) {
	out := make([]domain.CompetitorRel, len(r.comps))
	copy(out, r.comps)
	return out, nil
}

func (r *fakeSwitchRepo) SwitchTargetASIN(_ context.Context, _ uint64, _, _ string, _ uint64, newTargetASIN string, oldPrimaryRole domain.Role, oldPrimarySortOrder int32, _ time.Time) error {
	r.switchCalls++
	r.lastNewTargetASIN = newTargetASIN
	r.lastOldRole = oldPrimaryRole
	r.lastOldSortOrder = oldPrimarySortOrder
	oldASIN := r.rec.TargetASIN
	r.rec.TargetASIN = newTargetASIN
	nextComps := make([]domain.CompetitorRel, 0, len(r.comps))
	for _, c := range r.comps {
		if c.CompetitorASIN == newTargetASIN {
			continue
		}
		nextComps = append(nextComps, c)
	}
	nextComps = append(nextComps, domain.CompetitorRel{
		CompetitorASIN: oldASIN,
		Role:           oldPrimaryRole,
		IsSelected:     oldPrimaryRole != domain.RoleSibling,
		SortOrder:      oldPrimarySortOrder,
	})
	r.comps = nextComps
	return nil
}

func (r *fakeSwitchRepo) UpsertCompetitor(_ context.Context, _ uint64, _ string, _ uint64, rel domain.CompetitorRel) error {
	for i := range r.comps {
		if r.comps[i].CompetitorASIN == rel.CompetitorASIN {
			r.comps[i] = rel
			return nil
		}
	}
	r.comps = append(r.comps, rel)
	return nil
}

func (r *fakeSwitchRepo) UpdateRecordVersioned(_ context.Context, rec *domain.ResearchAggregate, expectedVersion uint64) error {
	if r.rec.Version != expectedVersion {
		v := r.rec.Version
		return domain.Aborted(domain.ReasonVersionConflict, "conflict", &v)
	}
	cp := *rec
	r.rec = &cp
	return nil
}

type fakeSwitchAuditRepo struct {
	AuditRepo
	logs []*AuditLogEntry
}

func (a *fakeSwitchAuditRepo) GetByOperationID(_ context.Context, _ uint64, _ string, _ uint64, opID string) (*AuditLogEntry, error) {
	for _, l := range a.logs {
		if l.OperationID == opID {
			cp := *l
			return &cp, nil
		}
	}
	return nil, nil
}

func (a *fakeSwitchAuditRepo) CreateLog(_ context.Context, entry *AuditLogEntry) error {
	cp := *entry
	cp.ID = uint64(len(a.logs) + 1)
	a.logs = append(a.logs, &cp)
	entry.ID = cp.ID
	return nil
}

type fakeSwitchFactRepo struct {
	FactRepo
	siblingsByASIN map[string][]string
	ensuredASINs   []string
}

func (f *fakeSwitchFactRepo) ListSiblingASINs(_ context.Context, _ uint64, _, targetASIN string) ([]string, error) {
	if f == nil || f.siblingsByASIN == nil {
		return nil, nil
	}
	return f.siblingsByASIN[targetASIN], nil
}

func (f *fakeSwitchFactRepo) EnsureProductPlaceholder(_ context.Context, _ uint64, _, _, asin string, _ time.Time) error {
	f.ensuredASINs = append(f.ensuredASINs, asin)
	return nil
}

type fakeSwitchUoW struct {
	repo  *fakeSwitchRepo
	audit *fakeSwitchAuditRepo
	facts FactRepo
}

func (u *fakeSwitchUoW) Within(_ context.Context, fn func(Stores) error) error {
	return fn(Stores{Research: u.repo, Audit: u.audit, Facts: u.facts})
}

func (u *fakeSwitchUoW) WithinReadOnly(_ context.Context, fn func(ReadStores) error) error {
	return fn(ReadStores{Research: u.repo, Audit: u.audit, Facts: u.facts})
}

type switchFixedClock struct{ t time.Time }

func (c switchFixedClock) Now() time.Time { return c.t }

func TestSwitchPrimarySubject_DirectAndSibling(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	override := int64(1899)
	repo := &fakeSwitchRepo{
		rec: &domain.ResearchAggregate{
			ID:          101,
			WorkspaceID: 7,
			Marketplace: "US",
			TargetASIN:  "B0PRIMARY1",
			Status:      domain.StatusInProgress,
			Version:     3,
		},
		comps: []domain.CompetitorRel{
			{CompetitorASIN: "B0DIRECT01", Role: domain.RoleDirect, IsSelected: true, PriceOverrideMinor: &override, SortOrder: 2},
			{CompetitorASIN: "B0SIBLING1", Role: domain.RoleSibling, IsSelected: true, SortOrder: 3},
		},
	}
	audit := &fakeSwitchAuditRepo{}
	svc := NewService(&fakeSwitchUoW{repo: repo, audit: audit}, switchFixedClock{t: now})
	actor := Actor{WorkspaceID: 7, UserID: 42, ActorID: "u42", DisplayName: "Tester", Role: "owner"}

	// 1. 切换至直接竞品（跨父体）：原主款退回 direct，原同父体子体 B0SIBLING1 也应降级为 direct
	res, err := svc.SwitchPrimarySubject(context.Background(), actor, SwitchPrimarySubjectInput{
		Meta: MutationMetaInput{
			Marketplace:     "US",
			ResearchID:      101,
			ExpectedVersion: 3,
			OperationID:     "op-switch-1",
		},
		TargetASIN: "b0direct01",
	})
	if err != nil {
		t.Fatalf("SwitchPrimarySubject failed: %v", err)
	}
	if res.TargetASIN != "B0DIRECT01" || res.PreviousTargetASIN != "B0PRIMARY1" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if !repo.rec.TargetSelected || repo.rec.TargetValuePriceOverrideMinor == nil || *repo.rec.TargetValuePriceOverrideMinor != override {
		t.Fatal("new primary lost its selection or price override during version update")
	}
	if res.Result.Version != 4 {
		t.Fatalf("expected version 4, got %d", res.Result.Version)
	}
	if repo.lastOldRole != domain.RoleDirect || repo.lastOldSortOrder != 2 {
		t.Fatalf("expected old role direct & sort 2, got %s & %d", repo.lastOldRole, repo.lastOldSortOrder)
	}
	if len(audit.logs) != 1 || audit.logs[0].CommandType != "SwitchPrimarySubject" {
		t.Fatalf("expected audit log for SwitchPrimarySubject, got %+v", audit.logs)
	}
	for _, c := range repo.comps {
		if c.CompetitorASIN == "B0SIBLING1" && c.Role != domain.RoleDirect {
			t.Fatalf("expected old sibling B0SIBLING1 to be demoted to direct on cross-parent switch, got %s", c.Role)
		}
	}

	// 2. 相同 operation_id 幂等重放不重复执行 SwitchTargetASIN
	replay, err := svc.SwitchPrimarySubject(context.Background(), actor, SwitchPrimarySubjectInput{
		Meta: MutationMetaInput{
			Marketplace:     "US",
			ResearchID:      101,
			ExpectedVersion: 3,
			OperationID:     "op-switch-1",
		},
		TargetASIN: "B0DIRECT01",
	})
	if err != nil {
		t.Fatalf("idempotent replay failed: %v", err)
	}
	if replay.Result.Version != 4 || repo.switchCalls != 1 {
		t.Fatalf("expected cached version 4 and 1 switchCall, got v=%d calls=%d", replay.Result.Version, repo.switchCalls)
	}

	// 3. 切换至同父体子体，原主款应保持 sibling 角色且 IsSelected 为 false
	repo.comps = append(repo.comps, domain.CompetitorRel{
		CompetitorASIN: "B0NEWSIB01",
		Role:           domain.RoleSibling,
		IsSelected:     false,
		SortOrder:      4,
	})
	res2, err := svc.SwitchPrimarySubject(context.Background(), actor, SwitchPrimarySubjectInput{
		Meta: MutationMetaInput{
			Marketplace:     "US",
			ResearchID:      101,
			ExpectedVersion: 4,
			OperationID:     "op-switch-2",
		},
		TargetASIN: "B0NEWSIB01",
	})
	if err != nil {
		t.Fatalf("sibling switch failed: %v", err)
	}
	if res2.TargetASIN != "B0NEWSIB01" || res2.PreviousTargetASIN != "B0DIRECT01" {
		t.Fatalf("unexpected sibling switch result: %+v", res2)
	}
	if repo.lastOldRole != domain.RoleSibling {
		t.Fatalf("expected old role sibling, got %s", repo.lastOldRole)
	}
	for _, c := range repo.comps {
		if c.CompetitorASIN == "B0DIRECT01" && (c.Role != domain.RoleSibling || c.IsSelected) {
			t.Fatalf("expected previous primary B0DIRECT01 to become unselected sibling, got %+v", c)
		}
	}
}

func TestSwitchPrimarySubject_SyncsSiblingsAcrossParents(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	repo := &fakeSwitchRepo{
		rec: &domain.ResearchAggregate{
			ID:          201,
			WorkspaceID: 7,
			Marketplace: "US",
			TargetASIN:  "B0OLDPRIM1",
			Status:      domain.StatusInProgress,
			Version:     2,
		},
		comps: []domain.CompetitorRel{
			{CompetitorASIN: "B0OLDSIB01", Role: domain.RoleSibling, IsSelected: false, SortOrder: 1},
			{CompetitorASIN: "B0NEWPRIM1", Role: domain.RoleDirect, IsSelected: true, SortOrder: 2},
			{CompetitorASIN: "B0NEWSIB01", Role: domain.RoleDirect, IsSelected: true, SortOrder: 3},
		},
	}
	facts := &fakeSwitchFactRepo{
		siblingsByASIN: map[string][]string{
			"B0NEWPRIM1": {"B0NEWSIB01", "B0NEWSIB02"},
		},
	}
	svc := NewService(&fakeSwitchUoW{repo: repo, audit: &fakeSwitchAuditRepo{}, facts: facts}, switchFixedClock{t: now})
	actor := Actor{WorkspaceID: 7, UserID: 42, ActorID: "u42", DisplayName: "Tester", Role: "owner"}

	_, err := svc.SwitchPrimarySubject(context.Background(), actor, SwitchPrimarySubjectInput{
		Meta: MutationMetaInput{
			Marketplace:     "US",
			ResearchID:      201,
			ExpectedVersion: 2,
			OperationID:     "op-sync-siblings",
		},
		TargetASIN: "B0NEWPRIM1",
	})
	if err != nil {
		t.Fatalf("SwitchPrimarySubject failed: %v", err)
	}

	byASIN := map[string]domain.CompetitorRel{}
	for _, c := range repo.comps {
		byASIN[c.CompetitorASIN] = c
	}
	if oldPrim, ok := byASIN["B0OLDPRIM1"]; !ok || oldPrim.Role != domain.RoleDirect || !oldPrim.IsSelected {
		t.Fatalf("expected old primary B0OLDPRIM1 as selected direct, got %+v", oldPrim)
	}
	if oldSib, ok := byASIN["B0OLDSIB01"]; !ok || oldSib.Role != domain.RoleDirect || oldSib.IsSelected {
		t.Fatalf("expected old sibling B0OLDSIB01 demoted to direct (keeping IsSelected=false), got %+v", oldSib)
	}
	if newSib1, ok := byASIN["B0NEWSIB01"]; !ok || newSib1.Role != domain.RoleSibling || newSib1.IsSelected {
		t.Fatalf("expected existing sibling B0NEWSIB01 promoted to unselected sibling, got %+v", newSib1)
	}
	if newSib2, ok := byASIN["B0NEWSIB02"]; !ok || newSib2.Role != domain.RoleSibling || newSib2.IsSelected {
		t.Fatalf("expected unattached sibling B0NEWSIB02 auto-added as unselected sibling, got %+v", newSib2)
	}
	if len(facts.ensuredASINs) != 1 || facts.ensuredASINs[0] != "B0NEWSIB02" {
		t.Fatalf("expected EnsureProductPlaceholder for B0NEWSIB02, got %+v", facts.ensuredASINs)
	}
}

func TestSwitchPrimarySubject_ValidationAndConflict(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	repo := &fakeSwitchRepo{
		rec: &domain.ResearchAggregate{
			ID:          101,
			WorkspaceID: 7,
			Marketplace: "US",
			TargetASIN:  "B0PRIMARY1",
			Status:      domain.StatusPending,
			Version:     1,
		},
		byASIN: map[string]*domain.ResearchAggregate{
			"B0EXIST999": {ID: 202, WorkspaceID: 7, Marketplace: "US", TargetASIN: "B0EXIST999"},
		},
		comps: []domain.CompetitorRel{
			{CompetitorASIN: "B0EXIST999", Role: domain.RoleDirect, IsSelected: true, SortOrder: 1},
		},
	}
	svc := NewService(&fakeSwitchUoW{repo: repo, audit: &fakeSwitchAuditRepo{}}, switchFixedClock{t: now})
	actor := Actor{WorkspaceID: 7, UserID: 42, ActorID: "u42", Role: "member"}

	// Same ASIN
	_, err := svc.SwitchPrimarySubject(context.Background(), actor, SwitchPrimarySubjectInput{
		Meta:       MutationMetaInput{Marketplace: "US", ResearchID: 101, ExpectedVersion: 1, OperationID: "op-same"},
		TargetASIN: "B0PRIMARY1",
	})
	var domErr *domain.Error
	if !errors.As(err, &domErr) || domErr.Code != domain.CodeInvalidArgument {
		t.Fatalf("expected InvalidArgument for same ASIN, got %v", err)
	}

	// Not in pool
	_, err = svc.SwitchPrimarySubject(context.Background(), actor, SwitchPrimarySubjectInput{
		Meta:       MutationMetaInput{Marketplace: "US", ResearchID: 101, ExpectedVersion: 1, OperationID: "op-missing"},
		TargetASIN: "B0NOTINPL1",
	})
	if !errors.As(err, &domErr) || domErr.Code != domain.CodeInvalidArgument {
		t.Fatalf("expected InvalidArgument for ASIN not in pool, got %v", err)
	}

	// Market model (A1): representative product may be shared across multiple markets
	res, err := svc.SwitchPrimarySubject(context.Background(), actor, SwitchPrimarySubjectInput{
		Meta:       MutationMetaInput{Marketplace: "US", ResearchID: 101, ExpectedVersion: 1, OperationID: "op-shared-rep"},
		TargetASIN: "B0EXIST999",
	})
	if err != nil || res == nil || res.TargetASIN != "B0EXIST999" {
		t.Fatalf("expected shared representative product switch to succeed, got res=%+v err=%v", res, err)
	}
}
