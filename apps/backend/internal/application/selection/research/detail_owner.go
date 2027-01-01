package application

import (
	"context"
	"reflect"
	"time"

	"seller-ops/backend/internal/domain/selection/research"
)

type detailOwnerLookup func(ResearchRepo, context.Context, uint64, string, []uint64, uint64) (uint64, error)

// replayDetailOwner 幂等重试时根据当前组成员关系回读原始记录。
func replayDetailOwner(ctx context.Context, repo ResearchRepo, wsID uint64, marketplace string, rootID, id uint64, lookup detailOwnerLookup) (uint64, error) {
	root, err := repo.GetByID(ctx, wsID, marketplace, rootID)
	if err != nil || root == nil {
		return 0, err
	}
	if root.Group == nil {
		return root.ID, nil
	}
	return lookup(repo, ctx, wsID, marketplace, groupMemberIDs(root), id)
}

// 入口调研负责请求版本与幂等。编辑已存在的组内明细时，锁定原归属调研，拆分后明细仍跟随原商品。
func (s *Service) runDetailMutation(ctx context.Context, actor Actor, meta MutationMetaInput, command string, id *uint64, lookup detailOwnerLookup, request any,
	apply func(Stores, *domain.ResearchAggregate, time.Time) (any, any, error),
) (*MutationResultDTO, error) {
	return s.runRootMutation(ctx, actor, meta, command, request, func(st Stores, root *domain.ResearchAggregate, now time.Time) (any, any, error) {
		ownerID := meta.OwnerResearchID
		if root.Group == nil {
			if ownerID != 0 && ownerID != root.ID {
				return nil, nil, domain.InvalidArgument("明细归属不在本次调研")
			}
			return apply(st, root, now)
		}
		if id != nil && *id > 0 {
			actual, err := lookup(st.Research, ctx, actor.WorkspaceID, root.Marketplace, groupMemberIDs(root), *id)
			if err != nil {
				return nil, nil, err
			}
			ownerID = actual
		} else {
			if ownerID == 0 {
				ownerID = root.Group.Members[0].ID
			}
			allowed := ownerID == root.ID
			for _, m := range root.Group.Members {
				allowed = allowed || m.ID == ownerID
			}
			if !allowed {
				return nil, nil, domain.InvalidArgument("明细归属不在本次组合")
			}
		}
		if ownerID == 0 {
			return nil, nil, domain.NotFound("当前调研组中不存在该记录")
		}
		if ownerID == root.ID {
			return apply(st, root, now)
		}
		owner, err := st.Research.GetByIDForUpdate(ctx, actor.WorkspaceID, root.Marketplace, ownerID)
		if err != nil {
			return nil, nil, err
		}
		if owner == nil || !reflect.DeepEqual(owner.Group, root.Group) {
			return nil, nil, domain.Aborted(domain.ReasonVersionConflict, "调研分组已变更，请刷新", nil)
		}
		before, after, err := apply(st, owner, now)
		if err != nil {
			return nil, nil, err
		}
		owner.Version++
		owner.UpdatedAt, owner.UpdatedBy = now, actor.ActorID
		if err = st.Research.UpdateRecordVersioned(ctx, owner, owner.Version-1); err != nil {
			return nil, nil, err
		}
		// 成员自己的操作可能使用相同的客户端操作号，联动日志单独使用保留命名空间。
		hash := hashCanonicalRequest([]any{root.ID, command, meta.OperationID, request})
		peerOp := domain.SystemOperationPrefix + hash[:domain.MaxOperationIDLen-len(domain.SystemOperationPrefix)]
		err = st.Audit.CreateLog(ctx, &AuditLogEntry{
			WorkspaceID: actor.WorkspaceID, Marketplace: root.Marketplace, ResearchID: owner.ID,
			OperationID: peerOp, CommandType: command,
			RequestHash: hash,
			ActorID:     actor.ActorID, ActorDisplayName: actor.DisplayName,
			BeforeJSON: marshalJSON(before), AfterJSON: marshalJSON(after),
			ResultJSON: marshalJSON(MutationResultDTO{Version: owner.Version, UpdatedAt: now}), ResultVersion: owner.Version, CreatedAt: now,
		})
		return before, after, err
	})
}
