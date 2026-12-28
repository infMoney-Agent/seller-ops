package infrastructure

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"seller-ops/backend/internal/application/selection/research"
	"seller-ops/backend/internal/model"
)

// reviewInsightRowToDTO 将统一评论表记录转换为应用层 DTO。
func reviewInsightRowToDTO(row model.ProductEvaluationReview) application.ReviewInsightDTO {
	var ratingPtr *int32
	if row.Rating != nil {
		v := int32(*row.Rating)
		ratingPtr = &v
	}
	src := row.Source
	if src == "" {
		src = "manual"
	}
	return application.ReviewInsightDTO{
		ID:               row.ID,
		SortOrder:        row.SortOrder,
		CompetitorASIN:   row.CompetitorASIN,
		InsightType:      row.InsightType,
		Tag:              row.Tag,
		MentionCount:     row.MentionCount,
		MentionRatioPct:  row.MentionRatioPct,
		SampleQuote:      row.SampleQuote,
		SampleQuoteZh:    row.SampleQuoteZh,
		ActionAdvice:     row.ActionAdvice,
		ReviewTitle:      row.ReviewTitle,
		ReviewTitleZh:    row.ReviewTitleZh,
		Rating:           ratingPtr,
		AuthorName:       row.AuthorName,
		ReviewDate:       row.ReviewDate,
		VerifiedPurchase: row.VerifiedPurchase,
		HelpfulVotes:     row.HelpfulVotes,
		ExternalReviewID: row.ExternalReviewID,
		ReviewURL:        row.ReviewURL,
		Source:           src,
		ObservedAt:       row.ObservedAt,
		CreatedAt:        row.CreatedAt,
		UpdatedAt:        row.UpdatedAt,
	}
}

// CountReviewInsights 按详情列表的相同范围计数，不拉取长评论或分析结果。
func (r *gormResearchRepo) CountReviewInsights(ctx context.Context, wsID uint64, marketplace string, researchID uint64) (int32, error) {
	eval, found, err := lookupEvaluationOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return 0, translateErr(err)
	}
	if !found {
		return 0, nil
	}
	var count int64
	if err := r.db.WithContext(ctx).Model(&model.ProductEvaluationReview{}).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ?", wsID, marketplace, eval.ID).
		Count(&count).Error; err != nil {
		return 0, translateErr(err)
	}
	return int32(count), nil
}

// ListReviewInsights 查询当前调研下的全部统一评论与人工洞察记录。
func (r *gormResearchRepo) ListReviewInsights(ctx context.Context, wsID uint64, marketplace string, researchID uint64) ([]application.ReviewInsightDTO, error) {
	eval, found, err := lookupEvaluationOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return nil, translateErr(err)
	}
	if !found {
		return []application.ReviewInsightDTO{}, nil
	}
	var rows []model.ProductEvaluationReview
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ?", wsID, marketplace, eval.ID).
		Order("mention_ratio_pct DESC, sort_order ASC, id DESC").
		Find(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	out := make([]application.ReviewInsightDTO, len(rows))
	for i, row := range rows {
		out[i] = reviewInsightRowToDTO(row)
	}
	return out, nil
}

// ListReviewInsightsByASINForUpdate 在事务内锁定并读取指定商品 ASIN 的全部统一评论记录。
func (r *gormResearchRepo) ListReviewInsightsByASINForUpdate(ctx context.Context, wsID uint64, marketplace string, researchID uint64, asin string) ([]application.ReviewInsightDTO, error) {
	eval, found, err := lookupEvaluationOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return nil, translateErr(err)
	}
	if !found {
		return []application.ReviewInsightDTO{}, nil
	}
	var rows []model.ProductEvaluationReview
	if err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND competitor_asin = ?", wsID, marketplace, eval.ID, asin).
		Order("id ASC").
		Find(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	out := make([]application.ReviewInsightDTO, len(rows))
	for i, row := range rows {
		out[i] = reviewInsightRowToDTO(row)
	}
	return out, nil
}

// GetReviewInsight 查询单条统一评论或人工洞察记录。
func (r *gormResearchRepo) GetReviewInsight(ctx context.Context, wsID uint64, marketplace string, researchID uint64, insightID uint64) (*application.ReviewInsightDTO, error) {
	eval, found, err := lookupEvaluationOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return nil, translateErr(err)
	}
	if !found {
		return nil, nil
	}
	var row model.ProductEvaluationReview
	err = r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND id = ?", wsID, marketplace, eval.ID, insightID).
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

// SaveReviewInsight 保存或更新人工编辑的评论洞察记录（保留已有外部采集元信息）。
func (r *gormResearchRepo) SaveReviewInsight(ctx context.Context, wsID uint64, marketplace string, researchID uint64, insight *application.ReviewInsightDTO) error {
	eval, err := resolveEvaluationByPublicID(ctx, r.db, wsID, marketplace, researchID, false)
	if err != nil {
		return translateErr(err)
	}
	var ratingPtr *int16
	if insight.Rating != nil {
		v := int16(*insight.Rating)
		ratingPtr = &v
	}
	src := insight.Source
	if src == "" {
		src = "manual"
	}
	if insight.ID == 0 {
		row := model.ProductEvaluationReview{
			WorkspaceID:      wsID,
			Marketplace:      marketplace,
			EvaluationID:     eval.ID,
			CompetitorASIN:   insight.CompetitorASIN,
			InsightType:      insight.InsightType,
			Tag:              insight.Tag,
			MentionCount:     insight.MentionCount,
			MentionRatioPct:  insight.MentionRatioPct,
			SampleQuote:      insight.SampleQuote,
			SampleQuoteZh:    insight.SampleQuoteZh,
			ActionAdvice:     insight.ActionAdvice,
			SortOrder:        insight.SortOrder,
			ReviewTitle:      insight.ReviewTitle,
			ReviewTitleZh:    insight.ReviewTitleZh,
			Rating:           ratingPtr,
			AuthorName:       insight.AuthorName,
			ReviewDate:       insight.ReviewDate,
			VerifiedPurchase: insight.VerifiedPurchase,
			HelpfulVotes:     insight.HelpfulVotes,
			ExternalReviewID: insight.ExternalReviewID,
			ReviewURL:        insight.ReviewURL,
			Source:           src,
			ObservedAt:       insight.ObservedAt,
			CreatedAt:        insight.CreatedAt,
			UpdatedAt:        insight.UpdatedAt,
		}
		if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
			return translateErr(err)
		}
		insight.ID = row.ID
		return nil
	}

	res := r.db.WithContext(ctx).Model(&model.ProductEvaluationReview{}).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND id = ?", wsID, marketplace, eval.ID, insight.ID).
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

// OverwriteReviewInsightFromScrape 使用亚马逊采集结果整体覆盖既有统一评论行，保留原主键与业务归属。
func (r *gormResearchRepo) OverwriteReviewInsightFromScrape(ctx context.Context, wsID uint64, marketplace string, researchID uint64, insight *application.ReviewInsightDTO) error {
	eval, err := resolveEvaluationByPublicID(ctx, r.db, wsID, marketplace, researchID, false)
	if err != nil {
		return translateErr(err)
	}
	var ratingPtr *int16
	if insight.Rating != nil {
		v := int16(*insight.Rating)
		ratingPtr = &v
	}
	res := r.db.WithContext(ctx).Model(&model.ProductEvaluationReview{}).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND id = ?", wsID, marketplace, eval.ID, insight.ID).
		Updates(map[string]any{
			"insight_type":       insight.InsightType,
			"tag":                insight.Tag,
			"mention_count":      insight.MentionCount,
			"mention_ratio_pct":  insight.MentionRatioPct,
			"sample_quote":       insight.SampleQuote,
			"sample_quote_zh":    insight.SampleQuoteZh,
			"action_advice":      insight.ActionAdvice,
			"review_title":       insight.ReviewTitle,
			"review_title_zh":    insight.ReviewTitleZh,
			"rating":             ratingPtr,
			"author_name":        insight.AuthorName,
			"review_date":        insight.ReviewDate,
			"verified_purchase":  insight.VerifiedPurchase,
			"helpful_votes":      insight.HelpfulVotes,
			"external_review_id": insight.ExternalReviewID,
			"review_url":         insight.ReviewURL,
			"source":             insight.Source,
			"observed_at":        insight.ObservedAt,
			"updated_at":         insight.UpdatedAt,
		})
	if res.Error != nil {
		return translateErr(res.Error)
	}
	return nil
}

// UpdateReviewTranslations 仅更新评论标题与正文的中文译文，不影响人工分类、标签与行动建议。
func (r *gormResearchRepo) UpdateReviewTranslations(ctx context.Context, wsID uint64, marketplace string, researchID uint64, insightID uint64, reviewTitleZh, sampleQuoteZh string, updatedAt time.Time) error {
	eval, err := resolveEvaluationByPublicID(ctx, r.db, wsID, marketplace, researchID, false)
	if err != nil {
		return translateErr(err)
	}
	updates := map[string]any{
		"updated_at": updatedAt,
	}
	if reviewTitleZh != "" {
		updates["review_title_zh"] = reviewTitleZh
	}
	if sampleQuoteZh != "" {
		updates["sample_quote_zh"] = sampleQuoteZh
	}
	if len(updates) == 1 {
		return nil
	}
	res := r.db.WithContext(ctx).Model(&model.ProductEvaluationReview{}).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND id = ?", wsID, marketplace, eval.ID, insightID).
		Updates(updates)
	if res.Error != nil {
		return translateErr(res.Error)
	}
	return nil
}

// DeleteReviewInsight 删除指定统一评论或人工洞察记录。
func (r *gormResearchRepo) DeleteReviewInsight(ctx context.Context, wsID uint64, marketplace string, researchID uint64, insightID uint64) (bool, error) {
	eval, found, err := lookupEvaluationOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return false, translateErr(err)
	}
	if !found {
		return false, nil
	}
	res := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND id = ?", wsID, marketplace, eval.ID, insightID).
		Delete(&model.ProductEvaluationReview{})
	if res.Error != nil {
		return false, translateErr(res.Error)
	}
	return res.RowsAffected > 0, nil
}
