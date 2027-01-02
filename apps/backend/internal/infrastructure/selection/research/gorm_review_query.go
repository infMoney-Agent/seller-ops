package infrastructure

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"
	"seller-ops/backend/internal/application/selection/research"
	"seller-ops/backend/internal/model"
)

// QueryReviews 按组成员顺序取回结构化洞察或当前页，仅在定位证据时计算行号。
func (r *gormResearchRepo) QueryReviews(ctx context.Context, ws uint64, market string, publicIDs []uint64, q application.ReviewQuery) (*application.ListResearchReviewsResult, error) {
	ids, owners, err := resolveRoundMap(ctx, r.db, ws, market, publicIDs)
	if err != nil {
		return nil, translateErr(err)
	}
	out := &application.ListResearchReviewsResult{Stats: application.ReviewSampleStatsDTO{RatingDistribution: map[int32]int32{1: 0, 2: 0, 3: 0, 4: 0, 5: 0}}}
	if len(ids) == 0 {
		return out, nil
	}
	base := r.db.WithContext(ctx).Model(&model.ProductEvaluationReview{}).Where("workspace_id = ? AND marketplace = ? AND research_id IN ?", ws, market, ids)
	// 先限制成员，再做去重、统计、翻译队列和引文分页。空分组不能回退至全市场。
	if q.LabelGroupID != 0 {
		if len(q.GroupASINs) == 0 {
			return out, nil
		}
		base = base.Where("competitor_asin IN ?", q.GroupASINs)
	}
	if len(ids) > 1 && len(q.IDs) == 0 {
		var dup []uint64
		ranked := base.Session(&gorm.Session{}).Select("id, ROW_NUMBER() OVER (PARTITION BY competitor_asin,BINARY source,BINARY external_review_id ORDER BY id) AS rn").Where("insight_type='review' AND TRIM(external_review_id)<>''")
		if err := r.db.WithContext(ctx).Table("(?) ranked", ranked).Where("rn>1").Pluck("id", &dup).Error; err != nil {
			return nil, translateErr(err)
		}
		if len(dup) > 0 {
			base = base.Where("id NOT IN ?", dup)
		}
	}
	if q.TranslationQueue {
		err = base.Where("((TRIM(COALESCE(review_title_zh,''))='' AND review_title REGEXP '[A-Za-z]') OR (TRIM(COALESCE(sample_quote_zh,''))='' AND sample_quote REGEXP '[A-Za-z]'))").Order("id DESC").Pluck("id", &out.PendingIDs).Error
		if err != nil {
			return nil, translateErr(err)
		}
		return out, nil
	}
	order := "mention_ratio_pct DESC, sort_order ASC, id DESC"
	if len(ids) > 1 {
		// Only numeric database IDs are interpolated into the ordering expression.
		positions := map[uint64]int{}
		for idx, id := range publicIDs {
			positions[id] = idx
		}
		var cases strings.Builder
		for _, id := range ids {
			fmt.Fprintf(&cases, " WHEN %d THEN %d", id, positions[owners[id]])
		}
		order = "CASE research_id" + cases.String() + " END, " + order
	}
	switch {
	case len(q.IDs) > 0:
		base = base.Where("id IN ?", q.IDs)
	case q.SummaryOnly:
		err = base.Session(&gorm.Session{}).Select("competitor_asin AS asin, insight_type, COALESCE(rating,0) AS rating, COUNT(*) AS count, COUNT(verified_purchase) AS verified_known, SUM(CASE WHEN verified_purchase=1 THEN 1 ELSE 0 END) AS verified_true").Group("competitor_asin, insight_type, rating").Order("competitor_asin, insight_type, rating").Scan(&out.Buckets).Error
		if err != nil {
			return nil, translateErr(err)
		}
		for _, b := range out.Buckets {
			out.Stats.TotalCount += b.Count
			out.Stats.VerifiedKnownCount += b.VerifiedKnown
			out.Stats.VerifiedTrueCount += b.VerifiedTrue
			if b.Rating >= 1 && b.Rating <= 5 {
				out.Stats.RatedCount += b.Count
				out.Stats.RatingDistribution[b.Rating] += b.Count
			}
		}
		base = base.Where("insight_type IN ?", []string{"pain_point", "delight_point"})
	default:
		if q.Asin != "" {
			base = base.Where("competitor_asin = ?", q.Asin)
		}
		if q.InsightType != "" {
			base = base.Where("insight_type = ?", q.InsightType)
		}
		if q.Rating > 0 {
			base = base.Where("rating = ?", q.Rating)
		}
		if q.Keyword != "" {
			var conditions []string
			var args []any
			for _, col := range []string{"review_title", "review_title_zh", "sample_quote", "sample_quote_zh", "tag", "action_advice", "author_name", "competitor_asin"} {
				conditions = append(conditions, "LOCATE(LOWER(?), LOWER("+col+")) > 0")
				args = append(args, q.Keyword)
			}
			base = base.Where("("+strings.Join(conditions, " OR ")+")", args...)
		}
		var total int64
		if err = base.Session(&gorm.Session{}).Count(&total).Error; err != nil {
			return nil, translateErr(err)
		}
		out.Stats.TotalCount = int32(total)
		size := max(1, int(q.PageSize))
		page := max(1, min(int(q.Page), (int(total)+size-1)/size))
		if q.AnchorID != 0 {
			var pos int64
			ranked := base.Session(&gorm.Session{}).Select("id, ROW_NUMBER() OVER (ORDER BY " + order + ") AS pos")
			if err = r.db.WithContext(ctx).Table("(?) AS ranked", ranked).Select("pos").Where("id = ?", q.AnchorID).Scan(&pos).Error; err != nil {
				return nil, translateErr(err)
			}
			if pos > 0 {
				page = (int(pos)-1)/size + 1
			}
		}
		out.Page = int32(page)
		var pageIDs []uint64
		if err = base.Session(&gorm.Session{}).Order(order).Limit(size).Offset((page-1)*size).Pluck("id", &pageIDs).Error; err != nil {
			return nil, translateErr(err)
		}
		if len(pageIDs) == 0 {
			return out, nil
		}
		base = base.Where("id IN ?", pageIDs)
	}
	var rows []model.ProductEvaluationReview
	if err = base.Order(order).Find(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	for _, row := range rows {
		out.Reviews = append(out.Reviews, reviewInsightRowToDTO(row))
	}
	return out, nil
}

// ListReviewIndex 仅读取核对证据、排序与类型数量所需的列。
func (r *gormResearchRepo) ListReviewIndex(ctx context.Context, ws uint64, market string, id uint64) ([]application.ReviewIndexRow, error) {
	ids, _, err := resolveRoundMap(ctx, r.db, ws, market, []uint64{id})
	if err != nil {
		return nil, translateErr(err)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	var rows []application.ReviewIndexRow
	err = r.db.WithContext(ctx).Model(&model.ProductEvaluationReview{}).Select("id, sort_order, insight_type").Where("workspace_id = ? AND marketplace = ? AND research_id = ?", ws, market, ids[0]).Scan(&rows).Error
	if err != nil {
		return nil, translateErr(err)
	}
	return rows, nil
}
