package application

import (
	"context"
	"reflect"
	"seller-ops/backend/internal/domain/selection/research"
	"strings"
	"time"
)

type MemberVersion struct{ ID, Version uint64 }
type ManageInput struct {
	Meta         MutationMetaInput
	Action, Name string
	Members      []MemberVersion
	Status       domain.Status
}

type compositeStore interface {
	CreateComposite(context.Context, *domain.ResearchAggregate, []*domain.ResearchAggregate, []domain.CompetitorRel) error
	EndComposite(context.Context, *domain.ResearchAggregate, string, time.Time) (uint64, error)
}
type roundTransition struct {
	ID, Version uint64
	Payload     any
	Archived    bool
}

// ManageResearch 在同一事务中执行合并、拆分、重命名或单条移除。
func (s *Service) ManageResearch(ctx context.Context, actor Actor, in ManageInput) (*MutationResultDTO, error) {
	command := map[string]string{"merge": "MergeResearch", "split": "SplitResearch", "withdraw": "WithdrawResearch", "rename": "RenameResearch"}[in.Action]
	if command == "" || (in.Action != "merge" && len(in.Members) != 0) {
		return nil, domain.InvalidArgument("无效的调研操作")
	}
	return s.runRootMutation(ctx, actor, in.Meta, command, in, func(st Stores, root *domain.ResearchAggregate, now time.Time) (any, any, error) {
		before := root.Snapshot()
		if in.Action == "rename" {
			name := strings.TrimSpace(in.Name)
			if len([]rune(name)) > 128 {
				return nil, nil, domain.InvalidArgument("市场名称不能超过 128 字")
			}
			prevName := root.Name
			root.Name = name
			if root.Group != nil {
				root.Group.Name = name
			}
			return map[string]string{"name": prevName}, map[string]string{"name": name}, nil
		}
		if in.Action == "split" {
			if root.Group == nil {
				return nil, nil, domain.InvalidArgument("该调研未合并")
			}
			old := root.Group
			if repo, ok := st.Research.(compositeStore); ok {
				v, err := repo.EndComposite(ctx, root, actor.ActorID, now)
				if err != nil {
					return nil, nil, err
				}
				return old, roundTransition{old.Members[0].ID, v, old.Members, true}, nil
			}
			if err := syncMembers(ctx, st, actor, root, now, true, in.Meta.OperationID); err != nil {
				return nil, nil, err
			}
			return old, root.Snapshot(), nil
		}
		if root.Group != nil {
			return nil, nil, domain.InvalidArgument("请先拆分已合并的调研")
		}
		if in.Action == "withdraw" {
			return before, map[string]bool{"has_research": false}, nil
		}
		name := strings.TrimSpace(in.Name)
		if name == "" || len([]rune(name)) > 80 || len(in.Members) < 1 || len(in.Members) > 99 {
			return nil, nil, domain.InvalidArgument("请填写调研名称并选择 2 至 100 款商品")
		}
		if err := domain.ValidateStatus(in.Status); err != nil {
			return nil, nil, err
		}
		g := &domain.ResearchGroup{Name: name, Members: []domain.GroupMember{before}}
		seen := map[uint64]bool{root.ID: true}
		var peers []*domain.ResearchAggregate
		for _, m := range in.Members {
			if m.ID == 0 || seen[m.ID] {
				return nil, nil, domain.InvalidArgument("调研重复或无效")
			}
			seen[m.ID] = true
			peer, err := st.Research.GetByIDForUpdate(ctx, actor.WorkspaceID, root.Marketplace, m.ID)
			if err != nil {
				return nil, nil, err
			}
			if peer == nil || peer.Archived || peer.Version != m.Version || peer.Group != nil {
				return nil, nil, domain.Aborted(domain.ReasonVersionConflict, "选中的调研已变更，请刷新", nil)
			}
			g.Members = append(g.Members, peer.Snapshot())
			peers = append(peers, peer)
		}
		if repo, ok := st.Research.(compositeStore); ok {
			c := *root
			c.Group = g
			c.Version = root.Version + 1
			c.UpdatedAt = now
			c.UpdatedBy = actor.ActorID
			if c.Status != in.Status {
				c.NoteSummary = ""
			}
			if err := c.ApplyConclusion(in.Status, c.NoteTrend, c.NoteDiff, c.NoteSummary, actor.ActorID, now); err != nil {
				return nil, nil, err
			}
			items, err := listGroupCompetitors(ctx, st.Research, actor.WorkspaceID, root.Marketplace, &c)
			if err != nil {
				return nil, nil, err
			}
			if err = repo.CreateComposite(ctx, &c, append([]*domain.ResearchAggregate{root}, peers...), items); err != nil {
				return nil, nil, err
			}
			root.Group = g
			return before, roundTransition{c.ID, c.Version, g, false}, nil
		}
		root.Group = g
		// Do not carry a rejected verdict's note into a new decision.
		if root.Status != in.Status {
			root.NoteSummary = ""
		}
		if err := root.ApplyConclusion(in.Status, root.NoteTrend, root.NoteDiff, root.NoteSummary, actor.ActorID, now); err != nil {
			return nil, nil, err
		}
		for _, peer := range peers {
			if err := writePeer(ctx, st, root, peer, actor, now, nil, in.Meta.OperationID, "MergeResearch"); err != nil {
				return nil, nil, err
			}
		}
		return before, g, nil
	})
}

// writePeer 按版本更新关联商品，并为该商品保存独立审计记录。
func writePeer(ctx context.Context, st Stores, root, peer *domain.ResearchAggregate, actor Actor, now time.Time, restore *domain.GroupMember, op, command string) error {
	before := peer.Snapshot()
	if restore != nil {
		peer.Restore(*restore)
	} else {
		peer.Group = root.Group
		if err := peer.ApplyConclusion(root.Status, root.NoteTrend, root.NoteDiff, root.NoteSummary, actor.ActorID, now); err != nil {
			return err
		}
	}
	peer.UpdatedBy = actor.ActorID
	peer.UpdatedAt = now
	peer.Version++
	if err := st.Research.UpdateRecordVersioned(ctx, peer, peer.Version-1); err != nil {
		return err
	}
	var after any = peer.Snapshot()
	if command == "MergeResearch" {
		after = peer.Group
	}
	return st.Audit.CreateLog(ctx, &AuditLogEntry{
		WorkspaceID: actor.WorkspaceID, Marketplace: root.Marketplace, ResearchID: peer.ID, OperationID: op, CommandType: command, RequestHash: hashCanonicalRequest([]any{root.ID, command, op}), ActorID: actor.ActorID, ActorDisplayName: actor.DisplayName, BeforeJSON: marshalJSON(before), AfterJSON: marshalJSON(after), ResultJSON: marshalJSON(MutationResultDTO{Version: peer.Version, UpdatedAt: now}), ResultVersion: peer.Version, CreatedAt: now})
}

// syncMembers 校验所有成员仍属于同一组，然后统一结论或还原各自快照。
func syncMembers(ctx context.Context, st Stores, actor Actor, root *domain.ResearchAggregate, now time.Time, split bool, op string) error {
	command := "GroupConclusion"
	if split {
		command = "SplitResearch"
	}
	var own *domain.GroupMember
	for i, m := range root.Group.Members {
		if m.ID == root.ID {
			own = &root.Group.Members[i]
			continue
		}
		peer, err := st.Research.GetByIDForUpdate(ctx, actor.WorkspaceID, root.Marketplace, m.ID)
		if err != nil {
			return err
		}
		if peer == nil || !reflect.DeepEqual(peer.Group, root.Group) {
			return domain.Aborted(domain.ReasonVersionConflict, "调研分组已变更，请刷新", nil)
		}
		var restore *domain.GroupMember
		if split {
			restore = &m
		}
		if err := writePeer(ctx, st, root, peer, actor, now, restore, op, command); err != nil {
			return err
		}
	}
	if own == nil {
		return domain.InvalidArgument("无效的调研分组")
	}
	if split {
		root.Restore(*own)
	}
	return nil
}

// Read through to original links, so splitting never deletes imported data.
// groupCompetitors 将组内其他成员直接并入竞品池，并按主商品优先去重汇总各成员原有竞品；
// 若主商品已显式保存过某组成员的竞品设置（如取消纳入均价或调整角色），优先保留该设置。
func groupCompetitors(recID uint64, recASIN string, g *domain.ResearchGroup, byID map[uint64][]domain.CompetitorRel) []domain.CompetitorRel {
	if g.CompositeID != 0 && g.CompositeID == recID {
		return byID[recID]
	}
	primaryOverrides := make(map[string]domain.CompetitorRel, len(byID[recID]))
	for _, c := range byID[recID] {
		primaryOverrides[c.CompetitorASIN] = c
	}
	seen := map[string]bool{recASIN: true}
	var out []domain.CompetitorRel
	for _, m := range g.Members {
		if m.ASIN == "" || seen[m.ASIN] {
			continue
		}
		seen[m.ASIN] = true
		if stored, ok := primaryOverrides[m.ASIN]; ok {
			out = append(out, stored)
			continue
		}
		out = append(out, domain.CompetitorRel{
			CompetitorASIN: m.ASIN,
			Role:           domain.RoleDirect,
			IsSelected:     true,
			SortOrder:      int32(len(out) + 1),
		})
	}
	for _, m := range g.Members {
		for _, c := range byID[m.ID] {
			if !seen[c.CompetitorASIN] {
				seen[c.CompetitorASIN] = true
				out = append(out, c)
			}
		}
	}
	return out
}

// groupMemberIDs 返回调研组内全部成员 ID（主调研优先并去重）。
func groupMemberIDs(rec *domain.ResearchAggregate) []uint64 {
	if rec == nil {
		return nil
	}
	if rec.Archived || rec.Group == nil || len(rec.Group.Members) == 0 {
		return []uint64{rec.ID}
	}
	ids := make([]uint64, 0, len(rec.Group.Members)+1)
	seen := map[uint64]bool{rec.ID: true}
	ids = append(ids, rec.ID)
	for _, m := range rec.Group.Members {
		if m.ID == 0 || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		ids = append(ids, m.ID)
	}
	return ids
}

// listGroupCompetitors 读取单条调研或已合并调研组的完整竞品池（含其他组成员及其竞品）。
func listGroupCompetitors(ctx context.Context, repo ResearchRepo, wsID uint64, marketplace string, rec *domain.ResearchAggregate) ([]domain.CompetitorRel, error) {
	if rec == nil {
		return nil, nil
	}
	if rec.Group == nil || rec.Group.CompositeID == rec.ID {
		return repo.ListCompetitors(ctx, wsID, marketplace, rec.ID)
	}
	ids := groupMemberIDs(rec)
	byID, err := repo.ListCompetitorsByResearchIDs(ctx, wsID, marketplace, ids)
	if err != nil {
		return nil, err
	}
	return groupCompetitors(rec.ID, rec.TargetASIN, rec.Group, byID), nil
}

// groupKeywords 汇总成员可见关键词并保留原始关联。
func groupKeywords(g *domain.ResearchGroup, byID map[uint64][]domain.KeywordLinkRel) []domain.KeywordLinkRel {
	seen := map[uint64]bool{}
	var out []domain.KeywordLinkRel
	for _, m := range g.Members {
		for _, kw := range byID[m.ID] {
			if kw.IsVisible && !seen[kw.KeywordID] {
				seen[kw.KeywordID] = true
				out = append(out, kw)
			}
		}
	}
	return out
}
