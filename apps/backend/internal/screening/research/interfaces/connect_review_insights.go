package interfaces

import (
	"context"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"
	"seller-ops/backend/internal/screening/research/application"
	"seller-ops/backend/internal/screening/research/domain"
	researchv1 "seller-ops/contracts/sellerops/research/v1"
)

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

func toProtoReviewInsight(r application.ReviewInsightDTO) *researchv1.ReviewInsight {
	return &researchv1.ReviewInsight{
		Id:              r.ID,
		SortOrder:       r.SortOrder,
		CompetitorAsin:  r.CompetitorASIN,
		InsightType:     r.InsightType,
		Tag:             r.Tag,
		MentionCount:    r.MentionCount,
		MentionRatioPct: r.MentionRatioPct,
		SampleQuote:     r.SampleQuote,
		ActionAdvice:    r.ActionAdvice,
		CreatedAt:       timestamppb.New(r.CreatedAt.UTC()),
		UpdatedAt:       timestamppb.New(r.UpdatedAt.UTC()),
	}
}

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
