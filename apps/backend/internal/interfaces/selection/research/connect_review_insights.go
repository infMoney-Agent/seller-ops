package interfaces

import (
	"context"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"
	"seller-ops/backend/internal/application/selection/research"
	"seller-ops/backend/internal/domain/selection/research"
	researchv1 "seller-ops/contracts/sellerops/research/v1"
)

// fromProtoReviewInsightInput 将 Proto 协议复核/评论评论洞察输入参数转换为领域结构。
func fromProtoReviewInsightInput(m *researchv1.ReviewInsightInput) domain.ReviewInsightInput {
	if m == nil {
		return domain.ReviewInsightInput{}
	}
	return domain.ReviewInsightInput{
		CompetitorASIN:  m.GetCompetitorAsin(),
		InsightType:     m.GetInsightType(),
		Tag:             m.GetTag(),
		MentionCount:    m.GetMentionCount(),
		MentionRatioPct: m.GetMentionRatioPct(),
		SampleQuote:     m.GetSampleQuote(),
		ActionAdvice:    m.GetActionAdvice(),
	}
}

// toProtoReviewInsight 将领域统一评论/洞察记录转换为 Proto 协议结构。
func toProtoReviewInsight(r application.ReviewInsightDTO) *researchv1.ReviewInsight {
	out := &researchv1.ReviewInsight{
		Id:               r.ID,
		SortOrder:        r.SortOrder,
		CompetitorAsin:   r.CompetitorASIN,
		InsightType:      r.InsightType,
		Tag:              r.Tag,
		MentionCount:     r.MentionCount,
		MentionRatioPct:  r.MentionRatioPct,
		SampleQuote:      r.SampleQuote,
		SampleQuoteZh:    r.SampleQuoteZh,
		ActionAdvice:     r.ActionAdvice,
		ReviewTitle:      r.ReviewTitle,
		ReviewTitleZh:    r.ReviewTitleZh,
		Rating:           r.Rating,
		AuthorName:       r.AuthorName,
		ReviewDate:       r.ReviewDate,
		VerifiedPurchase: r.VerifiedPurchase,
		HelpfulVotes:     r.HelpfulVotes,
		ExternalReviewId: r.ExternalReviewID,
		ReviewUrl:        r.ReviewURL,
		Source:           r.Source,
		CreatedAt:        timestamppb.New(r.CreatedAt.UTC()),
		UpdatedAt:        timestamppb.New(r.UpdatedAt.UTC()),
	}
	if r.ObservedAt != nil {
		out.ObservedAt = timestamppb.New(r.ObservedAt.UTC())
	}
	return out
}

// SaveReviewInsight 保存复核/评论评论洞察。
func (h *ConnectHandler) SaveReviewInsight(ctx context.Context, req *connect.Request[researchv1.SaveReviewInsightRequest]) (*connect.Response[researchv1.SaveReviewInsightResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	out, err := h.svc.SaveReviewInsight(ctx, actor, application.SaveReviewInsightInput{
		Meta:      extractMeta(req.Msg.Meta),
		InsightID: req.Msg.InsightId,
		Input:     fromProtoReviewInsightInput(req.Msg.Input),
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.SaveReviewInsightResponse{
		Result:  toProtoMutationResult(&out.Result),
		Insight: toProtoReviewInsight(out.Insight),
	}), nil
}

// DeleteReviewInsight 删除复核/评论评论洞察。
func (h *ConnectHandler) DeleteReviewInsight(ctx context.Context, req *connect.Request[researchv1.DeleteReviewInsightRequest]) (*connect.Response[researchv1.DeleteReviewInsightResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	res, err := h.svc.DeleteReviewInsight(ctx, actor, application.DeleteReviewInsightInput{
		Meta:      extractMeta(req.Msg.Meta),
		InsightID: req.Msg.InsightId,
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.DeleteReviewInsightResponse{
		Result: toProtoMutationResult(res),
	}), nil
}

// TranslateResearchContent 批量翻译当前调研下尚未翻译的英文商品标题与评论。
func (h *ConnectHandler) TranslateResearchContent(ctx context.Context, req *connect.Request[researchv1.TranslateResearchContentRequest]) (*connect.Response[researchv1.TranslateResearchContentResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	key := req.Msg.GetKey()
	includeTitles := true
	if req.Msg.IncludeTitles != nil {
		includeTitles = req.Msg.GetIncludeTitles()
	}
	includeReviews := true
	if req.Msg.IncludeReviews != nil {
		includeReviews = req.Msg.GetIncludeReviews()
	}
	includeKeywords := false
	if req.Msg.IncludeKeywords != nil {
		includeKeywords = req.Msg.GetIncludeKeywords()
	}
	res, err := h.svc.TranslateResearchContent(ctx, actor, application.TranslateResearchContentInput{
		Marketplace:     key.GetMarketplace(),
		ResearchID:      key.GetResearchId(),
		IncludeTitles:   includeTitles,
		IncludeReviews:  includeReviews,
		IncludeKeywords: includeKeywords,
		ReviewIDs:       req.Msg.GetReviewIds(),
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.TranslateResearchContentResponse{
		TranslatedTitlesCount:   res.TranslatedTitlesCount,
		TranslatedReviewsCount:  res.TranslatedReviewsCount,
		TranslatedKeywordsCount: res.TranslatedKeywordsCount,
		SkippedCount:            res.SkippedCount,
		FailedCount:             res.FailedCount,
		ProviderUsed:            res.ProviderUsed,
		Warnings:                res.Warnings,
	}), nil
}
