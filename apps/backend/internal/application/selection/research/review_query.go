package application

import (
	"context"
	"strings"

	"seller-ops/backend/internal/domain/selection/research"
)

type ReviewBucket struct {
	Asin, InsightType                          string
	Rating, Count, VerifiedKnown, VerifiedTrue int32
}

type ReviewQuery struct {
	Asin, InsightType, Keyword    string
	Rating, Page, PageSize        int32
	SummaryOnly, TranslationQueue bool
	AnchorID                      uint64
	IDs                           []uint64
}

// QueryReviews 按工作区和调研组查询评论摘要、引文分页或当前商品的待翻译编号。
func (s *Service) QueryReviews(ctx context.Context, actor Actor, marketplace string, id uint64, q ReviewQuery) (*ListResearchReviewsResult, error) {
	if err := requireReadAccess(actor); err != nil {
		return nil, err
	}
	spec, err := domain.NormalizeMarketplace(marketplace)
	if err != nil {
		return nil, err
	}
	q.Asin = strings.ToUpper(strings.TrimSpace(q.Asin))
	q.Keyword = strings.TrimSpace(q.Keyword)
	q.InsightType = strings.ToLower(strings.TrimSpace(q.InsightType))
	if q.PageSize < 0 || q.PageSize > 100 || q.Page < 0 || q.Rating < 0 || q.Rating > 5 || (q.SummaryOnly && q.TranslationQueue) {
		return nil, domain.InvalidArgument("评论查询参数无效")
	}
	if q.PageSize == 0 {
		q.PageSize = 50
	}
	var result *ListResearchReviewsResult
	err = s.uow.WithinReadOnly(ctx, func(st ReadStores) error {
		rec, e := st.Research.GetByID(ctx, actor.WorkspaceID, spec.Code, id)
		if e != nil {
			return e
		}
		if rec == nil {
			return domain.NotFound("未找到对应的商品调研记录")
		}
		ids := groupMemberIDs(rec)
		// 翻译写入限定在当前调研，队列与写入范围保持一致。
		if q.TranslationQueue {
			ids = []uint64{id}
		}
		result, e = st.Research.QueryReviews(ctx, actor.WorkspaceID, spec.Code, ids, q)
		return e
	})
	return result, err
}

type ReviewIndexRow struct {
	ID          uint64
	SortOrder   int32
	InsightType string
}
