package infrastructure

import (
	"context"

	"gorm.io/gorm"
	"seller-ops/backend/internal/model"
)

// FindCostPlanOwner 查找组内成本方案所属的公开调研 ID。
func (r *gormResearchRepo) FindCostPlanOwner(ctx context.Context, wsID uint64, marketplace string, researchIDs []uint64, id uint64) (uint64, error) {
	q := r.db.WithContext(ctx).Model(&model.ProfitCalculation{}).
		Where("calc_kind = ? AND cost_plan_public_id = ?", model.CalcKindResearchCostPlan, id)
	return r.detailOwner(ctx, q, wsID, marketplace, researchIDs)
}

// FindReviewInsightOwner 查找组内评论洞察所属的公开调研 ID。
func (r *gormResearchRepo) FindReviewInsightOwner(ctx context.Context, wsID uint64, marketplace string, researchIDs []uint64, id uint64) (uint64, error) {
	q := r.db.WithContext(ctx).Model(&model.ProductEvaluationReview{}).Where("id = ?", id)
	return r.detailOwner(ctx, q, wsID, marketplace, researchIDs)
}

// 只从当前工作区、站点和调研组的有效成员中解析归属，不接受客户端指定的归属 ID。
func (r *gormResearchRepo) detailOwner(ctx context.Context, q *gorm.DB, wsID uint64, marketplace string, researchIDs []uint64) (uint64, error) {
	ids, public, err := resolveEvaluationMapByPublicIDs(ctx, r.db, wsID, marketplace, researchIDs)
	if err != nil {
		return 0, translateErr(err)
	}
	if len(ids) == 0 {
		return 0, nil
	}
	var owners []uint64
	if err := q.Where("workspace_id = ? AND marketplace = ? AND evaluation_id IN ?", wsID, marketplace, ids).
		Limit(1).Pluck("evaluation_id", &owners).Error; err != nil {
		return 0, translateErr(err)
	}
	if len(owners) == 0 {
		return 0, nil
	}
	return public[owners[0]], nil
}
