package interfaces

import (
	"context"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"
	"seller-ops/backend/internal/application/selection/research"
	researchv1 "seller-ops/contracts/sellerops/research/v1"
)

// toProtoReviewAnalysisReport 将评论 AI 分析报告应用层视图转换为 Proto 协议结构。
func toProtoReviewAnalysisReport(r application.ReviewAnalysisReportDTO) *researchv1.ReviewAnalysisReport {
	buckets := make([]*researchv1.ReviewAnalysisRatingBucket, len(r.Summary.RatingDistribution))
	for i, b := range r.Summary.RatingDistribution {
		buckets[i] = &researchv1.ReviewAnalysisRatingBucket{
			Rating: b.Rating,
			Count:  b.Count,
		}
	}

	toProtoCandidates := func(list []application.ReviewAnalysisCandidateDTO) []*researchv1.ReviewAnalysisCandidate {
		out := make([]*researchv1.ReviewAnalysisCandidate, len(list))
		for i, c := range list {
			evs := make([]*researchv1.ReviewAnalysisEvidence, len(c.Evidences))
			for j, ev := range c.Evidences {
				evs[j] = &researchv1.ReviewAnalysisEvidence{
					ReviewId:   ev.ReviewID,
					Quote:      ev.Quote,
					QuoteLang:  ev.QuoteLang,
					Rating:     ev.Rating,
					ReviewDate: ev.ReviewDate,
					Deleted:    ev.Deleted,
				}
			}
			pc := &researchv1.ReviewAnalysisCandidate{
				CandidateId:                 c.CandidateID,
				InsightType:                 c.InsightType,
				Tag:                         c.Tag,
				MentionCount:                c.MentionCount,
				MentionRatioPct:             c.MentionRatioPct,
				SampleQuote:                 c.SampleQuote,
				SampleQuoteLang:             c.SampleQuoteLang,
				RepresentativeReviewId:      c.RepresentativeReviewID,
				RepresentativeReviewDeleted: c.RepresentativeReviewDeleted,
				EvidenceReviewIds:           c.EvidenceReviewIDs,
				Evidences:                   evs,
				ActionAdvice:                c.ActionAdvice,
				Adopted:                     c.Adopted,
				AdoptedInsightId:            c.AdoptedInsightID,
				AdoptedInsightDeleted:       c.AdoptedInsightDeleted,
			}
			if c.AdoptedAt != nil {
				pc.AdoptedAt = timestamppb.New(c.AdoptedAt.UTC())
			}
			out[i] = pc
		}
		return out
	}

	return &researchv1.ReviewAnalysisReport{
		Id:        r.ID,
		Asin:      r.ASIN,
		RequestId: r.RequestID,
		Status:    r.Status,
		Filter: &researchv1.ReviewAnalysisFilter{
			MinRating: r.Filter.MinRating,
			MaxRating: r.Filter.MaxRating,
		},
		TotalReviewCount:    r.TotalReviewCount,
		EligibleReviewCount: r.EligibleReviewCount,
		AnalyzedReviewCount: r.AnalyzedReviewCount,
		SamplingNote:        r.SamplingNote,
		Summary: &researchv1.ReviewAnalysisSummary{
			Overview:                r.Summary.Overview,
			UserProfileAndScenarios: r.Summary.UserProfileAndScenario,
			DifferentiationAdvice:   r.Summary.DifferentiationAdvice,
			RatingDistribution:      buckets,
		},
		PainPoints:       toProtoCandidates(r.PainPoints),
		DelightPoints:    toProtoCandidates(r.DelightPoints),
		Provider:         r.Provider,
		Model:            r.Model,
		PromptTokens:     r.PromptTokens,
		CompletionTokens: r.CompletionTokens,
		ErrorMessage:     r.ErrorMessage,
		CreatedAt:        timestamppb.New(r.CreatedAt.UTC()),
	}
}

// AnalyzeResearchReviews 触发单商品评论 AI 分析并返回报告或进行中状态。
func (h *ConnectHandler) AnalyzeResearchReviews(ctx context.Context, req *connect.Request[researchv1.AnalyzeResearchReviewsRequest]) (*connect.Response[researchv1.AnalyzeResearchReviewsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	key := req.Msg.GetKey()
	out, err := h.svc.AnalyzeResearchReviews(ctx, actor, application.AnalyzeResearchReviewsInput{
		Marketplace: key.GetMarketplace(),
		ResearchID:  key.GetResearchId(),
		ASIN:        req.Msg.GetAsin(),
		MinRating:   req.Msg.MinRating,
		MaxRating:   req.Msg.MaxRating,
		RequestID:   req.Msg.GetRequestId(),
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.AnalyzeResearchReviewsResponse{
		Report:       toProtoReviewAnalysisReport(out.Report),
		InProgress:   out.InProgress,
		Deduplicated: out.Deduplicated,
	}), nil
}

// GetLatestReviewAnalysis 获取当前调研中指定商品最近一条成功的 AI 评论分析报告。
func (h *ConnectHandler) GetLatestReviewAnalysis(ctx context.Context, req *connect.Request[researchv1.GetLatestReviewAnalysisRequest]) (*connect.Response[researchv1.GetLatestReviewAnalysisResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	key := req.Msg.GetKey()
	report, err := h.svc.GetLatestReviewAnalysis(ctx, actor, application.GetLatestReviewAnalysisInput{
		Marketplace: key.GetMarketplace(),
		ResearchID:  key.GetResearchId(),
		ASIN:        req.Msg.GetAsin(),
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	resp := &researchv1.GetLatestReviewAnalysisResponse{}
	if report != nil {
		resp.Report = toProtoReviewAnalysisReport(*report)
	}
	return connect.NewResponse(resp), nil
}

// ApplyReviewAnalysisInsights 批量采纳评论 AI 分析候选项为调研洞察。
func (h *ConnectHandler) ApplyReviewAnalysisInsights(ctx context.Context, req *connect.Request[researchv1.ApplyReviewAnalysisInsightsRequest]) (*connect.Response[researchv1.ApplyReviewAnalysisInsightsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	candidates := make([]application.ApplyReviewAnalysisCandidateInput, len(req.Msg.GetCandidates()))
	for i, c := range req.Msg.GetCandidates() {
		candidates[i] = application.ApplyReviewAnalysisCandidateInput{
			CandidateID:  c.GetCandidateId(),
			Tag:          c.Tag,
			SampleQuote:  c.SampleQuote,
			ActionAdvice: c.ActionAdvice,
		}
	}
	out, err := h.svc.ApplyReviewAnalysisInsights(ctx, actor, application.ApplyReviewAnalysisInsightsInput{
		Meta:       extractMeta(req.Msg.Meta),
		AnalysisID: req.Msg.GetAnalysisId(),
		Candidates: candidates,
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	insights := make([]*researchv1.ReviewInsight, len(out.Insights))
	for i, item := range out.Insights {
		insights[i] = toProtoReviewInsight(item)
	}
	return connect.NewResponse(&researchv1.ApplyReviewAnalysisInsightsResponse{
		Result:                   toProtoMutationResult(&out.Result),
		InsightIds:               out.InsightIDs,
		AlreadyAdoptedCandidateIds: out.AlreadyAdoptedCandidates,
		Insights:                 insights,
	}), nil
}

// toProtoReviewSummary 将评论分析摘要转换为协议响应。
func toProtoReviewSummary(s *application.ReviewSummaryDTO) *researchv1.ReviewSummary {
	if s == nil {
		return nil
	}
	out := &researchv1.ReviewSummary{
		ReviewCount:          s.ReviewCount,
		TargetReviewCount:    s.TargetReviewCount,
		ReviewedAsinCount:    s.ReviewedASINCount,
		PainPointCount:       s.PainPointCount,
		DelightPointCount:    s.DelightPointCount,
		LatestAnalysisStatus: s.LatestAnalysisStatus,
		AnalyzedAsinCount:    s.AnalyzedASINCount,
		AnalyzedReviewCount:  s.AnalyzedReviewCount,
		AnalysisOverview:     s.AnalysisOverview,
		TopPainPoints:        s.TopPainPoints,
		TopDelightPoints:     s.TopDelightPoints,
	}
	if s.LatestAnalysisAt != nil {
		out.LatestAnalysisAt = timestamppb.New(*s.LatestAnalysisAt)
	}
	return out
}
