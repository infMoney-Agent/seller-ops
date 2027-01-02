package infrastructure

import (
	"context"
	"encoding/json"
	"errors"

	"gorm.io/datatypes"
	"gorm.io/gorm"
	"seller-ops/backend/internal/application/selection/research"
	"seller-ops/backend/internal/domain/selection/research"
	"seller-ops/backend/internal/model"
)

// costPlanRowToDTO 将统一 profit_calculations 中的调研成本方案行转换为应用层 DTO。
func costPlanRowToDTO(row model.ProfitCalculation) (application.CostPlanDTO, error) {
	var in domain.CostPlanInput
	if len(row.InputJSON) > 0 {
		if err := json.Unmarshal(row.InputJSON, &in); err != nil {
			return application.CostPlanDTO{}, domain.Internal("成本方案输入反序列化失败", err)
		}
	}
	in.IsActive = row.IsActive
	var comp domain.CostPlanComputed
	if len(row.ComputedJSON) > 0 {
		if err := json.Unmarshal(row.ComputedJSON, &comp); err != nil {
			return application.CostPlanDTO{}, domain.Internal("成本方案结果反序列化失败", err)
		}
	}
	pubID := uint64(0)
	if row.CostPlanPublicID != nil {
		pubID = *row.CostPlanPublicID
	}
	var ext struct {
		Benchmark json.RawMessage `json:"benchmark"`
	}
	if len(row.InputJSON) > 0 {
		if err := json.Unmarshal(row.InputJSON, &ext); err != nil {
			return application.CostPlanDTO{}, err
		}
	}
	return application.CostPlanDTO{TargetGroupID: row.TargetGroupID, SnapshotASIN: row.ASIN, BenchmarkSnapshot: string(ext.Benchmark),
		ID:        pubID,
		SortOrder: row.SortOrder,
		Input:     in,
		Computed:  comp,
		CreatedAt: row.CreatedAt,
		UpdatedAt: row.UpdatedAt,
	}, nil
}

// CountCostPlans 轻量统计当前调研下的成本方案数量，不读取与反序列化方案 JSON。
func (r *gormResearchRepo) CountCostPlans(ctx context.Context, wsID uint64, marketplace string, researchID uint64) (int32, error) {
	eval, found, err := lookupRoundOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return 0, translateErr(err)
	}
	if !found {
		return 0, nil
	}
	var count int64
	if err := r.db.WithContext(ctx).
		Model(&model.ProfitCalculation{}).
		Where("workspace_id = ? AND marketplace = ? AND calc_kind = ? AND research_id = ? AND cost_plan_public_id IS NOT NULL", wsID, marketplace, model.CalcKindResearchCostPlan, eval.ID).
		Count(&count).Error; err != nil {
		return 0, translateErr(err)
	}
	return int32(count), nil
}

// ListCostPlans 查询列表：成本方案列表。
func (r *gormResearchRepo) ListCostPlans(ctx context.Context, wsID uint64, marketplace string, researchID uint64) ([]application.CostPlanDTO, error) {
	eval, found, err := lookupRoundOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return nil, translateErr(err)
	}
	if !found {
		return []application.CostPlanDTO{}, nil
	}
	var rows []model.ProfitCalculation
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND calc_kind = ? AND research_id = ? AND cost_plan_public_id IS NOT NULL", wsID, marketplace, model.CalcKindResearchCostPlan, eval.ID).
		Order("is_active DESC, sort_order ASC, cost_plan_public_id ASC").
		Find(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	out := make([]application.CostPlanDTO, 0, len(rows))
	for _, row := range rows {
		dto, err := costPlanRowToDTO(row)
		if err != nil {
			return nil, err
		}
		dto.OwnerResearchID = researchID
		out = append(out, dto)
	}
	return out, nil
}

// ListActiveCostPlanSummaries 查询列表：当前启用成本方案summaries。
func (r *gormResearchRepo) ListActiveCostPlanSummaries(ctx context.Context, wsID uint64, marketplace string, researchIDs []uint64) (map[uint64]application.CostPlanSummaryDTO, error) {
	out := make(map[uint64]application.CostPlanSummaryDTO, len(researchIDs))
	evalIDs, evalToPublic, err := resolveRoundMap(ctx, r.db, wsID, marketplace, researchIDs)
	if err != nil {
		return nil, translateErr(err)
	}
	for _, chunk := range chunkUint64s(evalIDs, batchChunkSize) {
		var rows []model.ProfitCalculation
		if err := r.db.WithContext(ctx).
			Select("cost_plan_public_id", "research_id", "plan_name", "is_active", "sell_price_usd", "net_profit_usd", "net_margin_pct", "roi_pct", "fba_size_tier", "updated_at").
			Where("workspace_id = ? AND marketplace = ? AND calc_kind = ? AND research_id IN ? AND cost_plan_public_id IS NOT NULL", wsID, marketplace, model.CalcKindResearchCostPlan, chunk).
			Order("is_active DESC, sort_order ASC, cost_plan_public_id ASC").
			Find(&rows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, row := range rows {
			pubResearchID := evalToPublic[*row.ResearchID]
			if pubResearchID == 0 || row.CostPlanPublicID == nil {
				continue
			}
			if _, exists := out[pubResearchID]; exists {
				continue
			}
			out[pubResearchID] = application.CostPlanSummaryDTO{
				ID:           *row.CostPlanPublicID,
				Name:         row.PlanName,
				SellPriceUSD: row.SellPriceUSD,
				NetProfitUSD: row.NetProfitUSD,
				NetMarginPct: row.NetMarginPct,
				ROIPct:       row.RoiPct,
				FBASizeTier:  row.FbaSizeTier,
				UpdatedAt:    row.UpdatedAt,
			}
		}
	}
	return out, nil
}

// GetCostPlan 获取成本方案。
func (r *gormResearchRepo) GetCostPlan(ctx context.Context, wsID uint64, marketplace string, researchID uint64, planID uint64) (*application.CostPlanDTO, error) {
	eval, found, err := lookupRoundOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return nil, translateErr(err)
	}
	if !found {
		return nil, nil
	}
	var row model.ProfitCalculation
	err = r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND calc_kind = ? AND research_id = ? AND cost_plan_public_id = ?", wsID, marketplace, model.CalcKindResearchCostPlan, eval.ID, planID).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, translateErr(err)
	}
	dto, err := costPlanRowToDTO(row)
	if err != nil {
		return nil, err
	}
	dto.OwnerResearchID = researchID
	return &dto, nil
}

// SaveCostPlan 保存成本方案。
func (r *gormResearchRepo) SaveCostPlan(ctx context.Context, wsID uint64, marketplace string, researchID uint64, plan *application.CostPlanDTO) error {
	eval, err := resolveRound(ctx, r.db, wsID, marketplace, researchID, false)
	if err != nil {
		return translateErr(err)
	}
	inBytes, err := json.Marshal(struct {
		domain.CostPlanInput
		Benchmark json.RawMessage `json:"benchmark,omitempty"`
	}{plan.Input, json.RawMessage(plan.BenchmarkSnapshot)})
	if err != nil {
		return domain.Internal("成本方案输入序列化失败", err)
	}
	compBytes, err := json.Marshal(plan.Computed)
	if err != nil {
		return domain.Internal("成本方案结果序列化失败", err)
	}

	if plan.ID == 0 {
		// 创建时固定商品快照，已有方案编辑不改动商品或归属。
		productID, asin := eval.ProductID, eval.ASIN
		if plan.SnapshotASIN != "" && plan.SnapshotASIN != asin {
			var product model.Product
			if err := r.db.WithContext(ctx).Select("id,asin").Where("workspace_id=? AND marketplace=? AND asin=?", wsID, marketplace, plan.SnapshotASIN).Take(&product).Error; err != nil {
				return translateErr(err)
			}
			productID, asin = product.ID, product.ASIN
		}
		pubID, err := withPublicIDRetry(ctx, r.db, "profit_calculations", "cost_plan_public_id", "uk_profit_cost_plan_public_id", func(candidate uint64) error {
			p := candidate
			row := model.ProfitCalculation{TargetGroupID: plan.TargetGroupID,
				CalcKind:         model.CalcKindResearchCostPlan,
				CostPlanPublicID: &p,
				WorkspaceID:      wsID,
				Marketplace:      marketplace,
				ItemID:           productID,
				ResearchID:       &eval.ID,
				ASIN:             asin,
				SortOrder:        plan.SortOrder,
				PlanName:         plan.Input.Name,
				IsActive:         plan.Input.IsActive,
				SellPriceUSD:     plan.Input.SellPriceUSD,
				NetProfitUSD:     plan.Computed.NetProfitUSD,
				NetMarginPct:     plan.Computed.NetMarginPct,
				RoiPct:           plan.Computed.ROIPct,
				FbaSizeTier:      plan.Computed.FBASizeTier,
				InputJSON:        datatypes.JSON(inBytes),
				ComputedJSON:     datatypes.JSON(compBytes),
				CreatedAt:        plan.CreatedAt,
				UpdatedAt:        plan.UpdatedAt,
			}
			return r.db.WithContext(ctx).Create(&row).Error
		})
		if err != nil {
			return translateErr(err)
		}
		plan.ID = pubID
		return nil
	}

	res := r.db.WithContext(ctx).Model(&model.ProfitCalculation{}).
		Where("workspace_id = ? AND marketplace = ? AND calc_kind = ? AND research_id = ? AND cost_plan_public_id = ?", wsID, marketplace, model.CalcKindResearchCostPlan, eval.ID, plan.ID).
		Updates(map[string]any{
			"target_group_id": plan.TargetGroupID, "sort_order": plan.SortOrder,
			"plan_name":      plan.Input.Name,
			"is_active":      plan.Input.IsActive,
			"sell_price_usd": plan.Input.SellPriceUSD,
			"net_profit_usd": plan.Computed.NetProfitUSD,
			"net_margin_pct": plan.Computed.NetMarginPct,
			"roi_pct":        plan.Computed.ROIPct,
			"fba_size_tier":  plan.Computed.FBASizeTier,
			"input_json":     datatypes.JSON(inBytes),
			"computed_json":  datatypes.JSON(compBytes),
			"updated_at":     plan.UpdatedAt,
		})
	if res.Error != nil {
		return translateErr(res.Error)
	}
	return nil
}

// ClearActiveCostPlans 清理当前启用成本方案列表（按 calc_kind 隔离，不影响初筛利润测算）。
func (r *gormResearchRepo) ClearActiveCostPlans(ctx context.Context, wsID uint64, marketplace string, researchID uint64, exceptID uint64) error {
	eval, found, err := lookupRoundOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return translateErr(err)
	}
	if !found {
		return nil
	}
	q := r.db.WithContext(ctx).Model(&model.ProfitCalculation{}).
		Where("workspace_id = ? AND marketplace = ? AND calc_kind = ? AND research_id = ? AND is_active = ?", wsID, marketplace, model.CalcKindResearchCostPlan, eval.ID, true)
	if exceptID > 0 {
		q = q.Where("cost_plan_public_id <> ?", exceptID)
	}
	return translateErr(q.Update("is_active", false).Error)
}

// DeleteCostPlan 删除成本方案（物理硬删除以与历史语义一致）。
func (r *gormResearchRepo) DeleteCostPlan(ctx context.Context, wsID uint64, marketplace string, researchID uint64, planID uint64) (bool, error) {
	eval, found, err := lookupRoundOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return false, translateErr(err)
	}
	if !found {
		return false, nil
	}
	res := r.db.WithContext(ctx).Unscoped().
		Where("workspace_id = ? AND marketplace = ? AND calc_kind = ? AND research_id = ? AND cost_plan_public_id = ?", wsID, marketplace, model.CalcKindResearchCostPlan, eval.ID, planID).
		Delete(&model.ProfitCalculation{})
	if res.Error != nil {
		return false, translateErr(res.Error)
	}
	return res.RowsAffected > 0, nil
}
