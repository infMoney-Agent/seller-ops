package interfaces

import (
	"context"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"seller-ops/backend/internal/application/selection/research"
	"seller-ops/backend/internal/domain/amazon"
	researchv1 "seller-ops/contracts/sellerops/research/v1"
)

// toProtoResearchFieldChanges 将调研商品采集变更列表转换为 Proto 切片。
func toProtoResearchFieldChanges(items []application.ResearchAmazonFieldChange) []*researchv1.ResearchAmazonFieldChange {
	out := make([]*researchv1.ResearchAmazonFieldChange, 0, len(items))
	for _, it := range items {
		out = append(out, &researchv1.ResearchAmazonFieldChange{
			Field:      it.Field,
			Label:      it.Label,
			OldDisplay: it.OldDisplay,
			NewDisplay: it.NewDisplay,
			RawText:    it.RawText,
		})
	}
	return out
}

// toProtoResearchFieldDiffs 将调研商品待确认差异列表转换为 Proto 切片。
func toProtoResearchFieldDiffs(items []amazon.ConfirmFieldDiff) []*researchv1.ResearchAmazonFieldDiff {
	out := make([]*researchv1.ResearchAmazonFieldDiff, 0, len(items))
	for _, d := range items {
		out = append(out, &researchv1.ResearchAmazonFieldDiff{
			Field:           d.Field,
			Label:           d.Label,
			CurrentDisplay:  d.CurrentDisplay,
			IncomingDisplay: d.IncomingDisplay,
			IncomingRaw:     d.IncomingRaw,
		})
	}
	return out
}

// toProtoResearchReviewDiffs 将待确认评论差异列表转换为 Proto 切片。
func toProtoResearchReviewDiffs(items []amazon.ConfirmReviewDiff) []*researchv1.ResearchAmazonReviewDiff {
	out := make([]*researchv1.ResearchAmazonReviewDiff, 0, len(items))
	for _, d := range items {
		var curRating, inRating, inHelpful *int32
		if d.CurrentRating != nil {
			v := int32(*d.CurrentRating)
			curRating = &v
		}
		if d.IncomingRating != nil {
			v := int32(*d.IncomingRating)
			inRating = &v
		}
		if d.IncomingHelpfulVotes != nil {
			v := int32(*d.IncomingHelpfulVotes)
			inHelpful = &v
		}
		out = append(out, &researchv1.ResearchAmazonReviewDiff{
			ReviewId:             d.ReviewID,
			ExternalReviewId:     d.ExternalReviewID,
			CurrentTitle:         d.CurrentTitle,
			CurrentBody:          d.CurrentBody,
			CurrentRating:        curRating,
			CurrentInsightType:   d.CurrentInsightType,
			IncomingTitle:        d.IncomingTitle,
			IncomingBody:         d.IncomingBody,
			IncomingRating:       inRating,
			IncomingAuthor:       d.IncomingAuthor,
			IncomingReviewDate:   d.IncomingReviewDate,
			IncomingVerified:     d.IncomingVerified,
			IncomingHelpfulVotes: inHelpful,
			IncomingReviewUrl:    d.IncomingReviewURL,
		})
	}
	return out
}

// FetchProductFromAmazon 获取目标或竞品 ASIN 的亚马逊资料，空值直接补齐并返回待确认差异。
func (h *ConnectHandler) FetchProductFromAmazon(ctx context.Context, req *connect.Request[researchv1.FetchProductFromAmazonRequest]) (*connect.Response[researchv1.FetchProductFromAmazonResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	key := req.Msg.GetKey()
	var snapshot *amazon.HTMLSnapshot
	if html := req.Msg.GetPageHtml(); strings.TrimSpace(html) != "" {
		snapshot = &amazon.HTMLSnapshot{
			HTML:         html,
			PageURL:      req.Msg.GetPageUrl(),
			ClientSource: req.Msg.GetClientSource(),
		}
	}
	res, err := h.svc.FetchProductFromAmazonWithSnapshot(ctx, actor, key.GetMarketplace(), key.GetResearchId(), req.Msg.GetAsin(), snapshot)
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.FetchProductFromAmazonResponse{
		Product:           toProtoProduct(res.Product),
		FilledFields:      toProtoResearchFieldChanges(res.FilledFields),
		UnchangedFields:   res.UnchangedFields,
		PendingDiffs:      toProtoResearchFieldDiffs(res.PendingDiffs),
		UnavailableFields: res.UnavailableFields,
		ConfirmToken:      res.ConfirmToken,
		Warnings:          res.Warnings,
		Source:            res.Source,
		ObservedAt:        timestamppb.New(res.ObservedAt.UTC()),
	}), nil
}

// ConfirmAmazonProductDiffs 校验签名确认凭证并按用户选中字段更新调研商品资料。
func (h *ConnectHandler) ConfirmAmazonProductDiffs(ctx context.Context, req *connect.Request[researchv1.ConfirmAmazonProductDiffsRequest]) (*connect.Response[researchv1.ConfirmAmazonProductDiffsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	key := req.Msg.GetKey()
	res, err := h.svc.ConfirmAmazonProductDiffs(ctx, actor, key.GetMarketplace(), key.GetResearchId(), req.Msg.GetAsin(), req.Msg.GetConfirmToken(), req.Msg.GetSelectedFields())
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.ConfirmAmazonProductDiffsResponse{
		Product:          toProtoProduct(res.Product),
		AppliedFields:    toProtoResearchFieldChanges(res.AppliedFields),
		SkippedFields:    res.SkippedFields,
		StaleDiffs:       toProtoResearchFieldDiffs(res.StaleDiffs),
		NextConfirmToken: res.NextConfirmToken,
		Conflict:         res.Conflict,
	}), nil
}

// FetchReviewsFromAmazon 保留兼容 RPC 名称，仅接收卖家精灵扩展原始评论快照。
func (h *ConnectHandler) FetchReviewsFromAmazon(ctx context.Context, req *connect.Request[researchv1.FetchReviewsFromAmazonRequest]) (*connect.Response[researchv1.FetchReviewsFromAmazonResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	key := req.Msg.GetKey()
	var snapshot *amazon.HTMLSnapshot
	if html := req.Msg.GetPageHtml(); strings.TrimSpace(html) != "" {
		snapshot = &amazon.HTMLSnapshot{
			HTML:         html,
			PageURL:      req.Msg.GetPageUrl(),
			ClientSource: req.Msg.GetClientSource(),
		}
	}
	res, err := h.svc.FetchReviewsFromAmazonWithSnapshot(ctx, actor, key.GetMarketplace(), key.GetResearchId(), req.Msg.GetAsin(), req.Msg.GetPage(), snapshot)
	if err != nil {
		return nil, toConnectError(err)
	}
	overwritten := make([]*researchv1.OverwrittenManualReview, 0, len(res.OverwrittenManualReviews))
	for _, om := range res.OverwrittenManualReviews {
		overwritten = append(overwritten, &researchv1.OverwrittenManualReview{
			ReviewId:            om.ReviewID,
			PreviousInsightType: om.PreviousInsightType,
			PreviousTag:         om.PreviousTag,
			SampleQuote:         om.SampleQuote,
		})
	}
	return connect.NewResponse(&researchv1.FetchReviewsFromAmazonResponse{
		Page:                     res.Page,
		HasNextPage:              res.HasNextPage,
		NextPage:                 res.NextPage,
		IsDetailSample:           res.IsDetailSample,
		InsertedCount:            res.InsertedCount,
		OverwrittenManualCount:   res.OverwrittenManualCount,
		UpdatedScrapedCount:      res.UpdatedScrapedCount,
		OverwrittenManualReviews: overwritten,
		PendingDiffs:             toProtoResearchReviewDiffs(res.PendingDiffs),
		ConfirmToken:             res.ConfirmToken,
		Warnings:                 res.Warnings,
		Source:                   res.Source,
		ObservedAt:               timestamppb.New(res.ObservedAt.UTC()),
	}), nil
}

// ConfirmAmazonReviewDiffs 校验签名确认凭证并覆盖用户选中的差异评论。
func (h *ConnectHandler) ConfirmAmazonReviewDiffs(ctx context.Context, req *connect.Request[researchv1.ConfirmAmazonReviewDiffsRequest]) (*connect.Response[researchv1.ConfirmAmazonReviewDiffsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	key := req.Msg.GetKey()
	res, err := h.svc.ConfirmAmazonReviewDiffs(ctx, actor, key.GetMarketplace(), key.GetResearchId(), req.Msg.GetAsin(), req.Msg.GetConfirmToken(), req.Msg.GetSelectedReviewIds())
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.ConfirmAmazonReviewDiffsResponse{
		AppliedReviewIds: res.AppliedReviewIDs,
		SkippedReviewIds: res.SkippedReviewIDs,
		StaleDiffs:       toProtoResearchReviewDiffs(res.StaleDiffs),
		NextConfirmToken: res.NextConfirmToken,
		Conflict:         res.Conflict,
	}), nil
}

// ListReviews 按筛选条件查询当前调研下的统一评论与人工洞察记录。
func (h *ConnectHandler) ListReviews(ctx context.Context, req *connect.Request[researchv1.ListReviewsRequest]) (*connect.Response[researchv1.ListReviewsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	key := req.Msg.GetKey()
	var res *application.ListResearchReviewsResult
	m := req.Msg
	if m.LabelGroupId != 0 || m.SummaryOnly || m.TranslationQueue || m.PageSize != 0 || m.Page != 0 || m.AnchorId != 0 {
		res, err = h.svc.QueryReviews(ctx, actor, key.GetMarketplace(), key.GetResearchId(), application.ReviewQuery{LabelGroupID: m.LabelGroupId, Asin: m.Asin, InsightType: m.InsightType, Rating: m.Rating, Keyword: m.Keyword, Page: m.Page, PageSize: m.PageSize, SummaryOnly: m.SummaryOnly, AnchorID: m.AnchorId, TranslationQueue: m.TranslationQueue})
	} else {
		res, err = h.svc.ListReviews(ctx, actor, key.GetMarketplace(), key.GetResearchId(), m.Asin, m.InsightType, m.Rating, m.Keyword)
	}
	if err != nil {
		return nil, toConnectError(err)
	}
	reviews := make([]*researchv1.ReviewInsight, 0, len(res.Reviews))
	for _, r := range res.Reviews {
		reviews = append(reviews, toProtoReviewInsight(r))
	}
	buckets := make([]*researchv1.ReviewBucket, 0, len(res.Buckets))
	for _, b := range res.Buckets {
		buckets = append(buckets, &researchv1.ReviewBucket{Asin: b.Asin, InsightType: b.InsightType, Rating: b.Rating, Count: b.Count, VerifiedKnown: b.VerifiedKnown, VerifiedTrue: b.VerifiedTrue})
	}
	return connect.NewResponse(&researchv1.ListReviewsResponse{
		Buckets: buckets, Page: res.Page, PendingIds: res.PendingIDs,
		Reviews: reviews,
		Stats: &researchv1.ReviewSampleStats{
			TotalCount:         res.Stats.TotalCount,
			RatedCount:         res.Stats.RatedCount,
			RatingDistribution: res.Stats.RatingDistribution,
			VerifiedKnownCount: res.Stats.VerifiedKnownCount,
			VerifiedTrueCount:  res.Stats.VerifiedTrueCount,
		},
	}), nil
}
