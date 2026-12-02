package infrastructure

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"seller-ops/backend/internal/application/research"
	"seller-ops/backend/internal/model"
)

// reviewInsightRowToDTO 人工复核评论洞察明细行转换为dto。
func reviewInsightRowToDTO(row model.ResearchReviewInsight) application.ReviewInsightDTO {
	return application.ReviewInsightDTO{
		ID:              row.ID,
		SortOrder:       row.SortOrder,
		CompetitorASIN:  row.CompetitorASIN,
		InsightType:     row.InsightType,
		Tag:             row.Tag,
		MentionCount:    row.MentionCount,
		MentionRatioPct: row.MentionRatioPct,
		SampleQuote:     row.SampleQuote,
		ActionAdvice:    row.ActionAdvice,
		CreatedAt:       row.CreatedAt,
		UpdatedAt:       row.UpdatedAt,
	}
}

// ListReviewInsights 查询列表：复核/评论评论洞察。
func (r *gormResearchRepo) ListReviewInsights(ctx context.Context, wsID uint64, marketplace string, researchID uint64) ([]application.ReviewInsightDTO, error) {
	var rows []model.ResearchReviewInsight
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND research_id = ?", wsID, marketplace, researchID).
		Order("mention_ratio_pct DESC, sort_order ASC, id ASC").
		Find(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	out := make([]application.ReviewInsightDTO, len(rows))
	for i, row := range rows {
		out[i] = reviewInsightRowToDTO(row)
	}
	return out, nil
}

// GetReviewInsight 获取复核/评论评论洞察。
func (r *gormResearchRepo) GetReviewInsight(ctx context.Context, wsID uint64, marketplace string, researchID uint64, insightID uint64) (*application.ReviewInsightDTO, error) {
	var row model.ResearchReviewInsight
	err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND research_id = ? AND id = ?", wsID, marketplace, researchID, insightID).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, translateErr(err)
	}
	dto := reviewInsightRowToDTO(row)
	return &dto, nil
}

// SaveReviewInsight 保存复核/评论评论洞察。
func (r *gormResearchRepo) SaveReviewInsight(ctx context.Context, wsID uint64, marketplace string, researchID uint64, insight *application.ReviewInsightDTO) error {
	if insight.ID == 0 {
		row := model.ResearchReviewInsight{
			WorkspaceID:     wsID,
			Marketplace:     marketplace,
			ResearchID:      researchID,
			CompetitorASIN:  insight.CompetitorASIN,
			InsightType:     insight.InsightType,
			Tag:             insight.Tag,
			MentionCount:    insight.MentionCount,
			MentionRatioPct: insight.MentionRatioPct,
			SampleQuote:     insight.SampleQuote,
			ActionAdvice:    insight.ActionAdvice,
			SortOrder:       insight.SortOrder,
			CreatedAt:       insight.CreatedAt,
			UpdatedAt:       insight.UpdatedAt,
		}
		if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
			return translateErr(err)
		}
		insight.ID = row.ID
		return nil
	}

	res := r.db.WithContext(ctx).Model(&model.ResearchReviewInsight{}).
		Where("workspace_id = ? AND marketplace = ? AND research_id = ? AND id = ?", wsID, marketplace, researchID, insight.ID).
		Updates(map[string]any{
			"competitor_asin":   insight.CompetitorASIN,
			"insight_type":      insight.InsightType,
			"tag":               insight.Tag,
			"mention_count":     insight.MentionCount,
			"mention_ratio_pct": insight.MentionRatioPct,
			"sample_quote":      insight.SampleQuote,
			"action_advice":     insight.ActionAdvice,
			"sort_order":        insight.SortOrder,
			"updated_at":        insight.UpdatedAt,
		})
	if res.Error != nil {
		return translateErr(res.Error)
	}
	return nil
}

// DeleteReviewInsight 删除复核/评论评论洞察。
func (r *gormResearchRepo) DeleteReviewInsight(ctx context.Context, wsID uint64, marketplace string, researchID uint64, insightID uint64) (bool, error) {
	res := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND research_id = ? AND id = ?", wsID, marketplace, researchID, insightID).
		Delete(&model.ResearchReviewInsight{})
	if res.Error != nil {
		return false, translateErr(res.Error)
	}
	return res.RowsAffected > 0, nil
}
