package application

import (
	"context"
	"seller-ops/backend/internal/domain/selection/research"
	"testing"
	"time"
)

type groupFixture struct {
	UnitOfWork
	ResearchRepo
	rows  map[uint64]domain.ResearchAggregate
	audit fakeSwitchAuditRepo
}

func (f *groupFixture) Within(_ context.Context, fn func(Stores) error) error {
	return fn(Stores{Research: f, Audit: &f.audit})
}
func (f *groupFixture) GetByIDForUpdate(_ context.Context, ws uint64, mp string, id uint64) (*domain.ResearchAggregate, error) {
	r, ok := f.rows[id]
	if !ok || r.WorkspaceID != ws || r.Marketplace != mp {
		return nil, domain.InvalidArgument("不存在")
	}
	return &r, nil
}
func (f *groupFixture) UpdateRecordVersioned(_ context.Context, r *domain.ResearchAggregate, v uint64) error {
	if f.rows[r.ID].Version != v {
		return domain.InvalidArgument("版本冲突")
	}
	f.rows[r.ID] = *r
	return nil
}
func (f *groupFixture) WithdrawResearch(_ context.Context, r *domain.ResearchAggregate) error {
	delete(f.rows, r.ID)
	return nil
}

func TestManageResearchLifecycle(t *testing.T) {
	f := &groupFixture{rows: map[uint64]domain.ResearchAggregate{
		1: {ID: 1, WorkspaceID: 7, Marketplace: "US", TargetASIN: "B000000001", Version: 1, Status: domain.StatusRejected, NoteSummary: "旧原因"},
		2: {ID: 2, WorkspaceID: 7, Marketplace: "US", TargetASIN: "B000000002", Version: 3, Status: domain.StatusPending},
	}}
	svc := NewService(f, switchFixedClock{t: time.Now()})
	ctx := context.Background()
	actor := Actor{WorkspaceID: 7, UserID: 42, ActorID: "u42", Role: "owner"}
	meta := func(id uint64, op string) MutationMetaInput {
		return MutationMetaInput{ResearchID: id, Marketplace: "US", OperationID: op, ExpectedVersion: f.rows[id].Version}
	}
	in := ManageInput{Action: "merge", Meta: meta(1, "op-merge-001"), Members: []MemberVersion{{2, 2}}, Status: domain.StatusInProgress, Name: "面部刷"}
	if _, err := svc.ManageResearch(ctx, actor, in); err == nil {
		t.Fatal("accepted stale member")
	}
	in.Members[0].Version = 3
	reader := actor
	reader.Role = "viewer"
	if _, err := svc.ManageResearch(ctx, reader, in); err == nil {
		t.Fatal("viewer write")
	}
	if _, err := svc.ManageResearch(ctx, actor, in); err != nil {
		t.Fatal(err)
	}
	if f.rows[2].Group == nil || f.rows[2].NoteSummary != "" || f.rows[1].Status != domain.StatusInProgress {
		t.Fatal("merge")
	}
	if _, err := svc.ManageResearch(ctx, actor, ManageInput{Action: "withdraw", Meta: meta(2, "op-withdraw-01")}); err == nil {
		t.Fatal("removed group member")
	}
	if _, err := svc.SaveConclusion(ctx, actor, SaveConclusionInput{Meta: meta(2, "op-save-001"), Status: domain.StatusApproved, NoteSummary: "统一"}); err != nil {
		t.Fatal(err)
	}
	if f.rows[1].NoteSummary != "统一" || f.rows[1].Status != domain.StatusApproved {
		t.Fatal("sync")
	}
	if _, err := svc.ManageResearch(ctx, actor, ManageInput{Action: "split", Meta: meta(2, "op-split-001")}); err != nil {
		t.Fatal(err)
	}
	if f.rows[1].Group != nil || f.rows[1].NoteSummary != "旧原因" || f.rows[2].Status != domain.StatusPending {
		t.Fatal("restore")
	}
	if _, err := svc.ManageResearch(ctx, actor, ManageInput{Action: "withdraw", Meta: meta(1, "op-withdraw-02")}); err != nil {
		t.Fatal(err)
	}
	if len(f.rows) != 1 || f.rows[2].Status != domain.StatusPending {
		t.Fatal("withdraw")
	}
}
func TestGroupUnion(t *testing.T) {
	g := &domain.ResearchGroup{Members: []domain.GroupMember{{ID: 1, ASIN: "A"}, {ID: 2, ASIN: "B"}}}
	c := groupCompetitors(1, "A", g, map[uint64][]domain.CompetitorRel{1: {{CompetitorASIN: "B", Role: domain.RoleDirect, IsSelected: false}, {CompetitorASIN: "C"}}, 2: {{CompetitorASIN: "C"}, {CompetitorASIN: "D"}}})
	k := groupKeywords(g, map[uint64][]domain.KeywordLinkRel{1: {{KeywordID: 1, IsVisible: true}}, 2: {{KeywordID: 1, IsVisible: true}, {KeywordID: 2}}})
	if len(c) != 3 || c[0].CompetitorASIN != "B" || c[0].IsSelected != false || c[1].CompetitorASIN != "C" || c[2].CompetitorASIN != "D" || len(k) != 1 {
		t.Fatal(c, k)
	}
}
