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
	LabelGroupID                  uint64
	GroupASINs                    []string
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
		if q.LabelGroupID != 0 {
			repo, ok := st.Research.(labelStore)
			if !ok {
				return domain.NotFound("无法读取商品分组")
			}
			groups, _, err := repo.LabelGroups(ctx, actor.WorkspaceID, spec.Code, rec.ID)
			if err != nil {
				return err
			}
			found := false
			for _, group := range groups {
				if group.ID == q.LabelGroupID {
					q.GroupASINs = group.ASINs
					found = true
					break
				}
			}
			if !found {
				return domain.NotFound("商品分组已变更，请刷新后重试")
			}
		}
		ids := groupMemberIDs(rec)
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

// reviewScopeChanged 校验异步请求所对应的轮次、成员关系及版本。
func reviewScopeChanged(rec *domain.ResearchAggregate, id, version uint64) bool {
	return rec == nil || rec.Archived || rec.ID != id || rec.Version != version || (rec.Group != nil && rec.Group.CompositeID != 0 && rec.Group.CompositeID != id)
}

// scopeConflict 提示重新打开当前有效调研。
func scopeConflict() error {
	return domain.Aborted(domain.ReasonVersionConflict, "商品或组合已变化，请刷新后重新操作", nil)
}

// roundReviews 汇总可见来源；有外部编号的同一商品评论取最早一行，保留各条的写入归属。
func roundReviews(ctx context.Context, repo ResearchRepo, ws uint64, mp string, rec *domain.ResearchAggregate, filter []uint64) ([]ReviewInsightDTO, map[uint64]uint64, error) {
	owners := map[uint64]uint64{}
	var rows []ReviewInsightDTO
	for _, id := range groupMemberIDs(rec) {
		var list []ReviewInsightDTO
		var err error
		if len(filter) > 0 {
			page, e := repo.QueryReviews(ctx, ws, mp, []uint64{id}, ReviewQuery{IDs: filter})
			if e != nil {
				return nil, nil, e
			}
			list = page.Reviews
		} else {
			list, err = repo.ListReviewInsights(ctx, ws, mp, id)
		}
		if err != nil {
			return nil, nil, err
		}
		for _, v := range list {
			owners[v.ID] = id
			rows = append(rows, v)
		}
	}
	if rec.Group != nil && len(filter) == 0 {
		rows = uniqueReviews(rows)
	}
	return rows, owners, nil
}

// uniqueReviews 仅按完整外部身份去重，正文相同不等于同一评论。
func uniqueReviews(rows []ReviewInsightDTO) []ReviewInsightDTO {
	type key struct{ asin, source, external string }
	keep := map[key]int{}
	out := make([]ReviewInsightDTO, 0, len(rows))
	for _, v := range rows {
		if v.InsightType == "review" && strings.TrimSpace(v.ExternalReviewID) != "" {
			k := key{v.CompetitorASIN, v.Source, v.ExternalReviewID}
			if i, ok := keep[k]; ok {
				if out[i].ID > v.ID {
					out[i] = v
				}
				continue
			}
			keep[k] = len(out)
		}
		out = append(out, v)
	}
	return out
}

// reviewDestination 按成员主款或唯一来源选择抓取目标；多来源竞品禁止猜测归属。
func reviewDestination(ctx context.Context, repo ResearchRepo, ws uint64, mp string, id, version uint64, asin string) (uint64, error) {
	var rec *domain.ResearchAggregate
	var err error
	rec, err = repo.GetByIDForUpdate(ctx, ws, mp, id)
	if err != nil {
		return 0, err
	}
	if reviewScopeChanged(rec, id, version) {
		return 0, scopeConflict()
	}
	if rec.Group == nil {
		return id, nil
	}
	for _, m := range rec.Group.Members {
		if m.ASIN == asin {
			return m.ID, nil
		}
	}
	var target uint64
	for _, m := range rec.Group.Members {
		items, e := repo.ListCompetitors(ctx, ws, mp, m.ID)
		if e != nil {
			return 0, e
		}
		for _, item := range items {
			if item.CompetitorASIN == asin {
				if target != 0 && target != m.ID {
					return 0, domain.InvalidArgument("该竞品存在多个来源，无法唯一确定评论归属")
				}
				target = m.ID
			}
		}
	}
	if target == 0 {
		return 0, scopeConflict()
	}
	return target, nil
}
