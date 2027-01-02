package application

import (
	"context"
	"time"

	"seller-ops/backend/internal/domain/selection/research"
)

// SaveCostPlan 保存成本方案。
func (s *Service) SaveCostPlan(ctx context.Context, actor Actor, in SaveCostPlanInput) (*SaveCostPlanOutput, error) {
	normInput, err := domain.ValidateAndNormalizeCostPlanInput(in.Input)
	if err != nil {
		return nil, err
	}
	computed := domain.EvaluateCostPlan(normInput)
	var saved CostPlanDTO

	request := map[string]any{
		"plan_id": in.PlanID, "target_group": in.TargetGroupID, "change_benchmark": in.UpdateBenchmark,
		"input": normInput,
	}
	if in.AnalysisASIN != "" {
		request["analysis_asin"] = in.AnalysisASIN
	}
	res, err := s.runDetailMutation(ctx, actor, in.Meta, "SaveCostPlan", in.PlanID, ResearchRepo.FindCostPlanOwner, request, func(st Stores, rec *domain.ResearchAggregate, now time.Time) (any, any, error) {
		existing, err := st.Research.ListCostPlans(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID)
		if err != nil {
			return nil, nil, err
		}

		var before any = map[string]any{"plan": nil}
		var target *CostPlanDTO
		var maxOrder int32
		for i := range existing {
			if existing[i].SortOrder > maxOrder {
				maxOrder = existing[i].SortOrder
			}
			if in.PlanID != nil && *in.PlanID > 0 && existing[i].ID == *in.PlanID {
				cp := existing[i]
				target = &cp
			}
		}

		if in.PlanID != nil && *in.PlanID > 0 && target == nil {
			return nil, nil, domain.NotFound("指定的成本方案不存在")
		}
		if target == nil && len(existing) >= domain.MaxCostPlansPerResearch {
			return nil, nil, domain.InvalidArgument("单条调研最多保存 20 个详细成本方案", domain.FieldViolation{
				Field:       "plan_id",
				Description: "已达 20 个方案上限",
			})
		}

		// 若为首个方案，默认设为主推方案
		if len(existing) == 0 {
			normInput.IsActive = true
		}

		plan := CostPlanDTO{
			SortOrder: maxOrder + 1,
			Input:     normInput,
			Computed:  computed,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if target != nil {
			before = map[string]any{
				"plan_id":        target.ID,
				"name":           target.Input.Name,
				"net_profit_usd": target.Computed.NetProfitUSD,
				"net_margin_pct": target.Computed.NetMarginPct,
			}
			plan.ID = target.ID
			plan.SortOrder = target.SortOrder
			plan.CreatedAt = target.CreatedAt
			plan.TargetGroupID = target.TargetGroupID
			plan.BenchmarkSnapshot = target.BenchmarkSnapshot
			plan.SnapshotASIN = target.SnapshotASIN
		}

		plan.OwnerResearchID = rec.ID
		if target == nil {
			plan.SnapshotASIN = rec.TargetASIN
			if in.AnalysisASIN != "" {
				asin, e := checkAnalysisProduct(ctx, st.Research, actor.WorkspaceID, rec.Marketplace, in.Meta.ResearchID, in.AnalysisASIN)
				if e != nil {
					return nil, nil, e
				}
				plan.SnapshotASIN = asin
			}
		}
		if in.UpdateBenchmark || target == nil {
			plan.TargetGroupID = nil
			plan.BenchmarkSnapshot = `{"mode":"all","version":1}`
			if in.TargetGroupID != 0 {
				repo, ok := st.Research.(labelStore)
				if !ok {
					return nil, nil, domain.InvalidArgument("不支持对标分组")
				}
				key, snapshot, err := repo.Benchmark(ctx, actor.WorkspaceID, rec.Marketplace, in.Meta.ResearchID, rec.ID, in.TargetGroupID, now)
				if err != nil {
					return nil, nil, err
				}
				plan.TargetGroupID = key
				plan.BenchmarkSnapshot = snapshot
			}
		}
		if err := st.Research.SaveCostPlan(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID, &plan); err != nil {
			return nil, nil, err
		}
		if plan.Input.IsActive {
			if err := st.Research.ClearActiveCostPlans(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID, plan.ID); err != nil {
				return nil, nil, err
			}
		}
		saved = plan
		after := map[string]any{
			"plan_id":        plan.ID,
			"name":           plan.Input.Name,
			"is_active":      plan.Input.IsActive,
			"sell_price_usd": plan.Input.SellPriceUSD,
			"net_profit_usd": plan.Computed.NetProfitUSD,
			"net_margin_pct": plan.Computed.NetMarginPct,
			"roi_pct":        plan.Computed.ROIPct,
		}
		return before, after, nil
	})
	if err != nil {
		return nil, err
	}
	// 幂等重放时 saved 可能为空，尝试回读最新方案
	if saved.ID == 0 && in.PlanID == nil && res.SavedID != 0 {
		in.PlanID = &res.SavedID
	}
	if saved.ID == 0 && in.PlanID != nil && *in.PlanID > 0 {
		_ = s.uow.WithinReadOnly(ctx, func(rs ReadStores) error {
			spec, serr := domain.NormalizeMarketplace(in.Meta.Marketplace)
			if serr != nil {
				return nil
			}
			ownerID, err := replayDetailOwner(ctx, rs.Research, actor.WorkspaceID, spec.Code, in.Meta.ResearchID, *in.PlanID, ResearchRepo.FindCostPlanOwner)
			if err != nil || ownerID == 0 {
				return err
			}
			if found, ferr := rs.Research.GetCostPlan(ctx, actor.WorkspaceID, spec.Code, ownerID, *in.PlanID); ferr == nil && found != nil {
				saved = *found
			}
			return nil
		})
	}
	return &SaveCostPlanOutput{Result: *res, Plan: saved}, nil
}

// DeleteCostPlan 删除成本方案。
func (s *Service) DeleteCostPlan(ctx context.Context, actor Actor, in DeleteCostPlanInput) (*MutationResultDTO, error) {
	if in.PlanID == 0 {
		return nil, domain.InvalidArgument("方案 ID 不能为空", domain.FieldViolation{Field: "plan_id", Description: "必填"})
	}
	return s.runDetailMutation(ctx, actor, in.Meta, "DeleteCostPlan", &in.PlanID, ResearchRepo.FindCostPlanOwner, map[string]any{
		"plan_id": in.PlanID,
	}, func(st Stores, rec *domain.ResearchAggregate, now time.Time) (any, any, error) {
		existing, err := st.Research.GetCostPlan(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID, in.PlanID)
		if err != nil {
			return nil, nil, err
		}
		if existing == nil {
			return nil, nil, domain.NotFound("成本方案不存在")
		}
		deleted, err := st.Research.DeleteCostPlan(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID, in.PlanID)
		if err != nil {
			return nil, nil, err
		}
		if !deleted {
			return nil, nil, domain.NotFound("成本方案不存在")
		}
		// 如果删除的是主推方案，自动将剩余第一个方案设为主推
		if existing.Input.IsActive {
			rest, err := st.Research.ListCostPlans(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID)
			if err != nil {
				return nil, nil, err
			}
			if len(rest) > 0 {
				first := rest[0]
				first.Input.IsActive = true
				first.UpdatedAt = now
				if err := st.Research.SaveCostPlan(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID, &first); err != nil {
					return nil, nil, err
				}
			}
		}
		return map[string]any{"plan_id": existing.ID, "name": existing.Input.Name}, map[string]any{"deleted": true}, nil
	})
}

// SetActiveCostPlan 设置当前启用成本方案。
func (s *Service) SetActiveCostPlan(ctx context.Context, actor Actor, in SetActiveCostPlanInput) (*MutationResultDTO, error) {
	if in.PlanID == 0 {
		return nil, domain.InvalidArgument("方案 ID 不能为空", domain.FieldViolation{Field: "plan_id", Description: "必填"})
	}
	return s.runDetailMutation(ctx, actor, in.Meta, "SetActiveCostPlan", &in.PlanID, ResearchRepo.FindCostPlanOwner, map[string]any{
		"plan_id": in.PlanID,
	}, func(st Stores, rec *domain.ResearchAggregate, now time.Time) (any, any, error) {
		existing, err := st.Research.GetCostPlan(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID, in.PlanID)
		if err != nil {
			return nil, nil, err
		}
		if existing == nil {
			return nil, nil, domain.NotFound("成本方案不存在")
		}
		if err := st.Research.ClearActiveCostPlans(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID, existing.ID); err != nil {
			return nil, nil, err
		}
		existing.Input.IsActive = true
		existing.UpdatedAt = now
		if err := st.Research.SaveCostPlan(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID, existing); err != nil {
			return nil, nil, err
		}
		return map[string]any{"plan_id": existing.ID}, map[string]any{"active_plan_id": existing.ID, "name": existing.Input.Name}, nil
	})
}
