package application

import (
	"context"
	"time"

	"seller-ops/backend/internal/domain/selection/research"
)

// SaveReviewInsight 保存复核/评论评论洞察。
func (s *Service) SaveReviewInsight(ctx context.Context, actor Actor, in SaveReviewInsightInput) (*SaveReviewInsightOutput, error) {
	normInput, err := domain.ValidateAndNormalizeReviewInsightInput(in.Input)
	if err != nil {
		return nil, err
	}
	var saved ReviewInsightDTO

	res, err := s.runDetailMutation(ctx, actor, in.Meta, "SaveReviewInsight", in.InsightID, ResearchRepo.FindReviewInsightOwner, map[string]any{
		"insight_id": in.InsightID,
		"input":      normInput,
	}, func(st Stores, rec *domain.ResearchAggregate, now time.Time) (any, any, error) {
		existing, err := st.Research.ListReviewIndex(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID)
		if err != nil {
			return nil, nil, err
		}

		var before any = map[string]any{"insight": nil}
		var target *ReviewInsightDTO
		var maxOrder int32
		rawReviewCount := 0
		curatedInsightCount := 0
		for i := range existing {
			if existing[i].SortOrder > maxOrder {
				maxOrder = existing[i].SortOrder
			}
			if existing[i].InsightType == domain.InsightTypeReview {
				rawReviewCount++
			} else {
				curatedInsightCount++
			}

		}

		if in.InsightID != nil && *in.InsightID > 0 {
			target, err = st.Research.GetReviewInsight(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID, *in.InsightID)
			if err != nil {
				return nil, nil, err
			}
		}
		if in.InsightID != nil && *in.InsightID > 0 && target == nil {
			return nil, nil, domain.NotFound("指定的评论洞察不存在")
		}
		isNewInBucket := target == nil || (target.InsightType == domain.InsightTypeReview) != (normInput.InsightType == domain.InsightTypeReview)
		if isNewInBucket {
			if normInput.InsightType == domain.InsightTypeReview {
				if rawReviewCount >= domain.MaxRawReviewsPerResearch {
					return nil, nil, domain.InvalidArgument("单条调研最多保存 500 条原始评论", domain.FieldViolation{
						Field:       "insight_id",
						Description: "已达 500 条上限",
					})
				}
			} else if curatedInsightCount >= domain.MaxCuratedInsightsPerResearch {
				return nil, nil, domain.InvalidArgument("单条调研最多保存 100 条评论洞察", domain.FieldViolation{
					Field:       "insight_id",
					Description: "已达 100 条上限",
				})
			}
		}

		dto := ReviewInsightDTO{
			SortOrder:       maxOrder + 1,
			CompetitorASIN:  normInput.CompetitorASIN,
			InsightType:     normInput.InsightType,
			Tag:             normInput.Tag,
			MentionCount:    normInput.MentionCount,
			MentionRatioPct: normInput.MentionRatioPct,
			SampleQuote:     normInput.SampleQuote,
			ActionAdvice:    normInput.ActionAdvice,
			Source:          domain.ReviewSourceManual,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		if target != nil {
			before = map[string]any{
				"insight_id":        target.ID,
				"insight_type":      target.InsightType,
				"tag":               target.Tag,
				"mention_ratio_pct": target.MentionRatioPct,
			}
			dto.ID = target.ID
			dto.SortOrder = target.SortOrder
			dto.Source = target.Source
			dto.CreatedAt = target.CreatedAt
		}

		if err := st.Research.SaveReviewInsight(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID, &dto); err != nil {
			return nil, nil, err
		}
		saved = dto
		after := map[string]any{
			"insight_id":        dto.ID,
			"insight_type":      dto.InsightType,
			"tag":               dto.Tag,
			"mention_ratio_pct": dto.MentionRatioPct,
			"mention_count":     dto.MentionCount,
		}
		return before, after, nil
	})
	if err != nil {
		return nil, err
	}
	if saved.ID == 0 && in.InsightID == nil && res.SavedID != 0 {
		in.InsightID = &res.SavedID
	}
	if saved.ID == 0 && in.InsightID != nil && *in.InsightID > 0 {
		_ = s.uow.WithinReadOnly(ctx, func(rs ReadStores) error {
			spec, serr := domain.NormalizeMarketplace(in.Meta.Marketplace)
			if serr != nil {
				return nil
			}
			ownerID, err := replayDetailOwner(ctx, rs.Research, actor.WorkspaceID, spec.Code, in.Meta.ResearchID, *in.InsightID, ResearchRepo.FindReviewInsightOwner)
			if err != nil || ownerID == 0 {
				return err
			}
			if found, ferr := rs.Research.GetReviewInsight(ctx, actor.WorkspaceID, spec.Code, ownerID, *in.InsightID); ferr == nil && found != nil {
				saved = *found
			}
			return nil
		})
	}
	return &SaveReviewInsightOutput{Result: *res, Insight: saved}, nil
}

// DeleteReviewInsight 删除复核/评论评论洞察。
func (s *Service) DeleteReviewInsight(ctx context.Context, actor Actor, in DeleteReviewInsightInput) (*MutationResultDTO, error) {
	if in.InsightID == 0 {
		return nil, domain.InvalidArgument("洞察 ID 不能为空", domain.FieldViolation{Field: "insight_id", Description: "必填"})
	}
	return s.runDetailMutation(ctx, actor, in.Meta, "DeleteReviewInsight", &in.InsightID, ResearchRepo.FindReviewInsightOwner, map[string]any{
		"insight_id": in.InsightID,
	}, func(st Stores, rec *domain.ResearchAggregate, now time.Time) (any, any, error) {
		existing, err := st.Research.GetReviewInsight(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID, in.InsightID)
		if err != nil {
			return nil, nil, err
		}
		if existing == nil {
			return nil, nil, domain.NotFound("评论洞察不存在")
		}
		deleted, err := st.Research.DeleteReviewInsight(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID, in.InsightID)
		if err != nil {
			return nil, nil, err
		}
		if !deleted {
			return nil, nil, domain.NotFound("评论洞察不存在")
		}
		return map[string]any{"insight_id": existing.ID, "tag": existing.Tag}, map[string]any{"deleted": true}, nil
	})
}
