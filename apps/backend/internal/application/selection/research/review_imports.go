package application

import (
	"context"
	"fmt"
	"strings"
	"time"

	"seller-ops/backend/internal/domain/amazon"
	"seller-ops/backend/internal/domain/selection/research"
	domaintranslate "seller-ops/backend/internal/domain/translate"
)

// 本文件承接卖家精灵原始评论快照，与亚马逊单品基础信息同步分离。
// OverwrittenManualReviewDTO 描述被完全一致采集评论覆盖的原人工记录摘要。
type OverwrittenManualReviewDTO struct {
	ReviewID            uint64
	PreviousInsightType string
	PreviousTag         string
	SampleQuote         string
}

// FetchResearchReviewsResult 表示扩展原始评论导入与统一表匹配后的结果。
type FetchResearchReviewsResult struct {
	Page                     int32
	HasNextPage              bool
	NextPage                 int32
	IsDetailSample           bool
	InsertedCount            int32
	OverwrittenManualCount   int32
	UpdatedScrapedCount      int32
	OverwrittenManualReviews []OverwrittenManualReviewDTO
	PendingDiffs             []amazon.ConfirmReviewDiff
	ConfirmToken             string
	Warnings                 []string
	Source                   string
	ObservedAt               time.Time
}

// ConfirmResearchReviewsResult 表示用户确认评论差异覆盖后的结果。
type ConfirmResearchReviewsResult struct {
	AppliedReviewIDs []uint64
	SkippedReviewIDs []uint64
	StaleDiffs       []amazon.ConfirmReviewDiff
	NextConfirmToken string
	Conflict         bool
}

// ReviewSampleStatsDTO 描述当前已入库评论样本的星级与 VP 统计（未知星级不计入分母）。
type ReviewSampleStatsDTO struct {
	TotalCount         int32
	RatedCount         int32
	RatingDistribution map[int32]int32
	VerifiedKnownCount int32
	VerifiedTrueCount  int32
}

// ListResearchReviewsResult 表示统一评论表的筛选查询结果。
type ListResearchReviewsResult struct {
	Reviews    []ReviewInsightDTO
	Stats      ReviewSampleStatsDTO
	Buckets    []ReviewBucket
	Page       int32
	PendingIDs []uint64
}

// FetchReviewsFromAmazon 保留旧调用签名并返回停用错误；接收卖家精灵评论必须提交快照。
func (s *Service) FetchReviewsFromAmazon(ctx context.Context, actor Actor, marketplace string, researchID uint64, rawASIN string, page int32) (*FetchResearchReviewsResult, error) {
	return s.FetchReviewsFromAmazonWithSnapshot(ctx, actor, marketplace, researchID, rawASIN, page, nil)
}

// FetchReviewsFromAmazonWithSnapshot 仅接收卖家精灵扩展原始评论快照。旧 RPC 名称保留兼容；亚马逊采集已停用。
func (s *Service) FetchReviewsFromAmazonWithSnapshot(ctx context.Context, actor Actor, marketplace string, researchID uint64, rawASIN string, page int32, snapshot *amazon.HTMLSnapshot) (*FetchResearchReviewsResult, error) {
	if err := requireWriteAccess(actor); err != nil {
		return nil, err
	}
	// Amazon review collection is disabled. Never fall back to server scraping.
	if snapshot == nil || strings.TrimSpace(snapshot.HTML) == "" || snapshot.ClientSource != amazon.SourceNameSellerSpriteExtension {
		return nil, domain.InvalidArgument("亚马逊评论采集已停用，仅支持卖家精灵扩展提交的原始评论")
	}
	if s.amazonSource == nil {
		return nil, domain.InvalidArgument("亚马逊采集服务尚未配置")
	}
	mkt, err := amazon.NormalizeMarketplace(marketplace)
	if err != nil {
		return nil, mapResearchAmazonError(err)
	}
	asin, err := amazon.NormalizeASIN(rawASIN)
	if err != nil {
		return nil, mapResearchAmazonError(err)
	}
	if page <= 0 {
		page = 1
	}
	if page > 5 {
		return nil, domain.InvalidArgument("首期最多支持获取前 5 页评论")
	}
	if err := s.verifyResearchASINAccess(ctx, actor.WorkspaceID, mkt, researchID, asin); err != nil {
		return nil, err
	}

	var revision uint64
	if err := s.uow.WithinReadOnly(ctx, func(rs ReadStores) error {
		rec, err := rs.Research.GetByID(ctx, actor.WorkspaceID, mkt, researchID)
		if err != nil {
			return err
		}
		if rec == nil || rec.Archived || rec.ID != researchID {
			return scopeConflict()
		}
		revision = rec.Version
		return nil
	}); err != nil {
		return nil, err
	}
	// 扩展快照解析在数据库事务之外执行
	query := amazon.ReviewQuery{
		WorkspaceID: actor.WorkspaceID,
		Marketplace: mkt,
		ASIN:        asin,
		Page:        int(page),
	}
	parser, ok := s.amazonSource.(amazon.SnapshotParserPort)
	if !ok {
		return nil, domain.InvalidArgument("当前采集服务不支持扩展快照解析")
	}
	pageObs, err := parser.ParseReviewPageSnapshot(ctx, query, *snapshot)
	if err != nil {
		return nil, mapResearchAmazonError(err)
	}

	// 在数据库事务之外批量翻译英文评论标题与正文（失败时静默降级并保留原文，不阻断导入）
	translatedTitles := make([]string, len(pageObs.Reviews))
	translatedBodies := make([]string, len(pageObs.Reviews))
	var translateWarnings []string
	if s.translator != nil && len(pageObs.Reviews) > 0 {
		batchInputs := make([]string, 0, len(pageObs.Reviews)*2)
		type slotRef struct {
			idx     int
			isTitle bool
		}
		slots := make([]slotRef, 0, len(pageObs.Reviews)*2)
		for i, rev := range pageObs.Reviews {
			if t := strings.TrimSpace(rev.Title); domaintranslate.NeedsZhTranslation(t) {
				batchInputs = append(batchInputs, t)
				slots = append(slots, slotRef{idx: i, isTitle: true})
			}
			if b := amazon.NormalizeReviewBodyExact(rev.Body); domaintranslate.NeedsZhTranslation(b) {
				batchInputs = append(batchInputs, b)
				slots = append(slots, slotRef{idx: i, isTitle: false})
			}
		}
		if len(batchInputs) > 0 {
			// 自动翻译设置 25 秒预算，避免大批量导入评论时因翻译慢导致导入接口超时
			tCtx, tCancel := context.WithTimeout(ctx, 25*time.Second)
			results, tErr := s.translator.TranslateBatchToZh(tCtx, batchInputs)
			tCancel()
			translatedAny := false
			for k, slot := range slots {
				if k < len(results) && strings.TrimSpace(results[k].Text) != "" {
					translatedAny = true
					if slot.isTitle {
						translatedTitles[slot.idx] = strings.TrimSpace(results[k].Text)
					} else {
						translatedBodies[slot.idx] = strings.TrimSpace(results[k].Text)
					}
				}
			}
			if tErr != nil || (len(batchInputs) > 0 && !translatedAny) || tCtx.Err() != nil {
				translateWarnings = append(translateWarnings, "部分或全部评论自动翻译未完成，已保留英文原文，可稍后点击「一键翻译」分批补翻")
			}
		}
	}

	now := s.clock.Now().UTC()
	var (
		insertedCount          int32
		overwrittenManualCount int32
		updatedScrapedCount    int32
		overwrittenManuals     []OverwrittenManualReviewDTO
		pendingDiffs           []amazon.ConfirmReviewDiff
	)

	err = s.uow.Within(ctx, func(st Stores) error {
		owner, err := reviewDestination(ctx, st.Research, actor.WorkspaceID, mkt, researchID, revision, asin)
		if err != nil {
			return err
		}
		existing, err := st.Research.ListReviewInsightsByASINForUpdate(ctx, actor.WorkspaceID, mkt, owner, asin)
		if err != nil {
			return err
		}
		maxSort := int32(0)
		for _, row := range existing {
			if row.SortOrder > maxSort {
				maxSort = row.SortOrder
			}
		}

		for revIdx, rev := range pageObs.Reviews {
			inBody := amazon.NormalizeReviewBodyExact(rev.Body)
			if strings.TrimSpace(inBody) == "" {
				continue
			}

			matchedIdx := findMatchingReviewRow(existing, rev.ExternalID, inBody)
			if matchedIdx < 0 {
				// 没有对应记录 -> 直接新增普通评论
				maxSort++
				obsAt := rev.ObservedAt.UTC()
				if obsAt.IsZero() {
					obsAt = pageObs.ObservedAt.UTC()
				}
				dto := ReviewInsightDTO{
					SortOrder:        maxSort,
					CompetitorASIN:   asin,
					InsightType:      domain.InsightTypeReview,
					Tag:              "",
					MentionCount:     0,
					MentionRatioPct:  0,
					SampleQuote:      inBody,
					SampleQuoteZh:    translatedBodies[revIdx],
					ActionAdvice:     "",
					ReviewTitle:      strings.TrimSpace(rev.Title),
					ReviewTitleZh:    translatedTitles[revIdx],
					Rating:           intPtrToInt32Ptr(rev.Rating),
					AuthorName:       strings.TrimSpace(rev.Author),
					ReviewDate:       strings.TrimSpace(rev.ReviewDate),
					VerifiedPurchase: rev.VerifiedPurchase,
					HelpfulVotes:     intPtrToInt32Ptr(rev.HelpfulVotes),
					ExternalReviewID: strings.TrimSpace(rev.ExternalID),
					ReviewURL:        strings.TrimSpace(rev.ReviewURL),
					Source:           pageObs.Source,
					ObservedAt:       &obsAt,
					CreatedAt:        now,
					UpdatedAt:        now,
				}
				if err := st.Research.SaveReviewInsight(ctx, actor.WorkspaceID, mkt, owner, &dto); err != nil {
					return err
				}
				existing = append(existing, dto)
				insertedCount++
				continue
			}

			cur := existing[matchedIdx]
			if isReviewExactConsistent(cur, rev) {
				// 完全一致：允许整体覆盖人工记录（清空人工分类/标签/建议并恢复为普通评论），或更新采集记录
				wasManual := cur.Source == "" || cur.Source == domain.ReviewSourceManual || cur.InsightType != domain.InsightTypeReview
				prevType := cur.InsightType
				prevTag := cur.Tag
				obsAt := rev.ObservedAt.UTC()
				if obsAt.IsZero() {
					obsAt = pageObs.ObservedAt.UTC()
				}
				nextQuoteZh := cur.SampleQuoteZh
				if strings.TrimSpace(nextQuoteZh) == "" {
					nextQuoteZh = translatedBodies[revIdx]
				}
				nextTitleZh := cur.ReviewTitleZh
				if strings.TrimSpace(nextTitleZh) == "" {
					nextTitleZh = translatedTitles[revIdx]
				}
				updated := ReviewInsightDTO{
					ID:               cur.ID,
					SortOrder:        cur.SortOrder,
					CompetitorASIN:   asin,
					InsightType:      domain.InsightTypeReview,
					Tag:              "",
					MentionCount:     0,
					MentionRatioPct:  0,
					SampleQuote:      inBody,
					SampleQuoteZh:    nextQuoteZh,
					ActionAdvice:     "",
					ReviewTitle:      strings.TrimSpace(rev.Title),
					ReviewTitleZh:    nextTitleZh,
					Rating:           intPtrToInt32Ptr(rev.Rating),
					AuthorName:       strings.TrimSpace(rev.Author),
					ReviewDate:       strings.TrimSpace(rev.ReviewDate),
					VerifiedPurchase: rev.VerifiedPurchase,
					HelpfulVotes:     intPtrToInt32Ptr(rev.HelpfulVotes),
					ExternalReviewID: strings.TrimSpace(rev.ExternalID),
					ReviewURL:        strings.TrimSpace(rev.ReviewURL),
					Source:           pageObs.Source,
					ObservedAt:       &obsAt,
					UpdatedAt:        now,
				}
				if err := st.Research.OverwriteReviewInsightFromScrape(ctx, actor.WorkspaceID, mkt, owner, &updated); err != nil {
					return err
				}
				existing[matchedIdx] = updated
				if wasManual {
					overwrittenManualCount++
					overwrittenManuals = append(overwrittenManuals, OverwrittenManualReviewDTO{
						ReviewID:            cur.ID,
						PreviousInsightType: prevType,
						PreviousTag:         prevTag,
						SampleQuote:         inBody,
					})
				} else {
					updatedScrapedCount++
				}
				continue
			}

			// 能确认是同一条评论，但正文、标题或星级存在差异 -> 返回前端确认后再覆盖
			obsUnix := pageObs.ObservedAt.UTC().Unix()
			if !rev.ObservedAt.IsZero() {
				obsUnix = rev.ObservedAt.UTC().Unix()
			}
			pendingDiffs = append(pendingDiffs, amazon.ConfirmReviewDiff{
				ReviewID:             cur.ID,
				ExternalReviewID:     strings.TrimSpace(rev.ExternalID),
				CurrentTitle:         cur.ReviewTitle,
				CurrentBody:          amazon.NormalizeReviewBodyExact(cur.SampleQuote),
				CurrentRating:        int32PtrToIntPtr(cur.Rating),
				CurrentInsightType:   cur.InsightType,
				IncomingTitle:        strings.TrimSpace(rev.Title),
				IncomingBody:         inBody,
				IncomingRating:       rev.Rating,
				IncomingAuthor:       strings.TrimSpace(rev.Author),
				IncomingReviewDate:   strings.TrimSpace(rev.ReviewDate),
				IncomingVerified:     rev.VerifiedPurchase,
				IncomingHelpfulVotes: rev.HelpfulVotes,
				IncomingReviewURL:    strings.TrimSpace(rev.ReviewURL),
				IncomingSource:       pageObs.Source,
				ObservedAtUnix:       obsUnix,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	var token string
	if len(pendingDiffs) > 0 {
		signed, err := amazon.SignConfirmToken(s.confirmSecret, amazon.ConfirmTokenPayload{
			TargetType:  amazon.ConfirmTargetResearchReview,
			WorkspaceID: actor.WorkspaceID,
			Marketplace: mkt,
			TargetID:    researchID, ResearchVersion: revision,
			ASIN:           asin,
			Source:         pageObs.Source,
			ObservedAtUnix: pageObs.ObservedAt.UTC().Unix(),
			ExpiresAtUnix:  now.Add(amazon.DefaultConfirmTokenTTL).Unix(),
			ReviewDiffs:    pendingDiffs,
		})
		if err != nil {
			return nil, domain.Internal("生成评论确认凭证失败", err)
		}
		token = signed
	}

	warnings := append([]string(nil), pageObs.Warnings...)
	warnings = append(warnings, translateWarnings...)

	return &FetchResearchReviewsResult{
		Page:                     int32(pageObs.Page),
		HasNextPage:              pageObs.HasNextPage,
		NextPage:                 int32(pageObs.NextPage),
		IsDetailSample:           pageObs.IsDetailSample,
		InsertedCount:            insertedCount,
		OverwrittenManualCount:   overwrittenManualCount,
		UpdatedScrapedCount:      updatedScrapedCount,
		OverwrittenManualReviews: overwrittenManuals,
		PendingDiffs:             pendingDiffs,
		ConfirmToken:             token,
		Warnings:                 warnings,
		Source:                   pageObs.Source,
		ObservedAt:               pageObs.ObservedAt.UTC(),
	}, nil
}

// ConfirmAmazonReviewDiffs 校验签名确认凭证并在短事务内核对旧值后覆盖用户选中的差异评论。
func (s *Service) ConfirmAmazonReviewDiffs(ctx context.Context, actor Actor, marketplace string, researchID uint64, rawASIN, confirmToken string, selectedIDs []uint64) (*ConfirmResearchReviewsResult, error) {
	if err := requireWriteAccess(actor); err != nil {
		return nil, err
	}
	mkt, err := amazon.NormalizeMarketplace(marketplace)
	if err != nil {
		return nil, mapResearchAmazonError(err)
	}
	asin, err := amazon.NormalizeASIN(rawASIN)
	if err != nil {
		return nil, mapResearchAmazonError(err)
	}
	now := s.clock.Now().UTC()
	payload, err := amazon.VerifyConfirmToken(s.confirmSecret, confirmToken, now, amazon.ConfirmTargetResearchReview, actor.WorkspaceID, researchID)
	if err != nil {
		return nil, domain.InvalidArgument(err.Error())
	}
	if payload.Marketplace != mkt || payload.ASIN != asin {
		return nil, domain.InvalidArgument("确认凭证与当前商品 ASIN 不匹配")
	}

	diffByID := make(map[uint64]amazon.ConfirmReviewDiff, len(payload.ReviewDiffs))
	for _, d := range payload.ReviewDiffs {
		diffByID[d.ReviewID] = d
	}
	seen := map[uint64]bool{}
	ordered := make([]uint64, 0, len(selectedIDs))
	for _, id := range selectedIDs {
		if id == 0 || seen[id] {
			continue
		}
		if _, ok := diffByID[id]; !ok {
			return nil, domain.InvalidArgument(fmt.Sprintf("评论 ID %d 不在本次待确认白名单中", id))
		}
		seen[id] = true
		ordered = append(ordered, id)
	}
	if len(ordered) == 0 {
		return nil, domain.InvalidArgument("请至少选择一条需要覆盖的评论")
	}

	// 在数据库事务外预先翻译将要覆盖的新评论标题与正文（失败时静默降级）
	confirmTitleZh := make(map[uint64]string, len(ordered))
	confirmBodyZh := make(map[uint64]string, len(ordered))
	if s.translator != nil {
		type slotRef struct {
			reviewID uint64
			isTitle  bool
		}
		batchInputs := make([]string, 0, len(ordered)*2)
		slots := make([]slotRef, 0, len(ordered)*2)
		for _, id := range ordered {
			diff := diffByID[id]
			if t := strings.TrimSpace(diff.IncomingTitle); domaintranslate.NeedsZhTranslation(t) {
				batchInputs = append(batchInputs, t)
				slots = append(slots, slotRef{reviewID: id, isTitle: true})
			}
			if b := strings.TrimSpace(diff.IncomingBody); domaintranslate.NeedsZhTranslation(b) {
				batchInputs = append(batchInputs, b)
				slots = append(slots, slotRef{reviewID: id, isTitle: false})
			}
		}
		if len(batchInputs) > 0 {
			tCtx, tCancel := context.WithTimeout(ctx, 25*time.Second)
			results, _ := s.translator.TranslateBatchToZh(tCtx, batchInputs)
			tCancel()
			for k, slot := range slots {
				if k < len(results) && strings.TrimSpace(results[k].Text) != "" {
					if slot.isTitle {
						confirmTitleZh[slot.reviewID] = strings.TrimSpace(results[k].Text)
					} else {
						confirmBodyZh[slot.reviewID] = strings.TrimSpace(results[k].Text)
					}
				}
			}
		}
	}

	var (
		applied []uint64
		skipped []uint64
		stale   []amazon.ConfirmReviewDiff
	)

	err = s.uow.Within(ctx, func(st Stores) error {
		owner, err := reviewDestination(ctx, st.Research, actor.WorkspaceID, mkt, researchID, payload.ResearchVersion, asin)
		if err != nil {
			return err
		}
		rows, err := st.Research.ListReviewInsightsByASINForUpdate(ctx, actor.WorkspaceID, mkt, owner, asin)
		if err != nil {
			return err
		}
		byID := make(map[uint64]ReviewInsightDTO, len(rows))
		for _, r := range rows {
			byID[r.ID] = r
		}

		toApply := make([]amazon.ConfirmReviewDiff, 0, len(ordered))
		for _, id := range ordered {
			diff := diffByID[id]
			cur, ok := byID[id]
			if !ok {
				continue
			}
			curBody := amazon.NormalizeReviewBodyExact(cur.SampleQuote)
			if curBody == diff.IncomingBody && strings.TrimSpace(cur.ReviewTitle) == diff.IncomingTitle && sameOptionalRating(cur.Rating, diff.IncomingRating) {
				skipped = append(skipped, id)
				continue
			}
			if curBody != diff.CurrentBody || strings.TrimSpace(cur.ReviewTitle) != diff.CurrentTitle || !sameOptionalRating(cur.Rating, diff.CurrentRating) {
				stale = append(stale, amazon.ConfirmReviewDiff{
					ReviewID:             cur.ID,
					ExternalReviewID:     diff.ExternalReviewID,
					CurrentTitle:         cur.ReviewTitle,
					CurrentBody:          curBody,
					CurrentRating:        int32PtrToIntPtr(cur.Rating),
					CurrentInsightType:   cur.InsightType,
					IncomingTitle:        diff.IncomingTitle,
					IncomingBody:         diff.IncomingBody,
					IncomingRating:       diff.IncomingRating,
					IncomingAuthor:       diff.IncomingAuthor,
					IncomingReviewDate:   diff.IncomingReviewDate,
					IncomingVerified:     diff.IncomingVerified,
					IncomingHelpfulVotes: diff.IncomingHelpfulVotes,
					IncomingReviewURL:    diff.IncomingReviewURL,
					IncomingSource:       diff.IncomingSource,
					ObservedAtUnix:       diff.ObservedAtUnix,
				})
				continue
			}
			toApply = append(toApply, diff)
		}

		if len(stale) > 0 || len(toApply) == 0 {
			return nil
		}

		for _, diff := range toApply {
			obsAt := time.Unix(diff.ObservedAtUnix, 0).UTC()
			updated := ReviewInsightDTO{
				ID:               diff.ReviewID,
				CompetitorASIN:   asin,
				InsightType:      domain.InsightTypeReview,
				Tag:              "",
				MentionCount:     0,
				MentionRatioPct:  0,
				SampleQuote:      diff.IncomingBody,
				SampleQuoteZh:    confirmBodyZh[diff.ReviewID],
				ActionAdvice:     "",
				ReviewTitle:      diff.IncomingTitle,
				ReviewTitleZh:    confirmTitleZh[diff.ReviewID],
				Rating:           intPtrToInt32Ptr(diff.IncomingRating),
				AuthorName:       diff.IncomingAuthor,
				ReviewDate:       diff.IncomingReviewDate,
				VerifiedPurchase: diff.IncomingVerified,
				HelpfulVotes:     intPtrToInt32Ptr(diff.IncomingHelpfulVotes),
				ExternalReviewID: diff.ExternalReviewID,
				ReviewURL:        diff.IncomingReviewURL,
				Source:           diff.IncomingSource,
				ObservedAt:       &obsAt,
				UpdatedAt:        now,
			}
			if err := st.Research.OverwriteReviewInsightFromScrape(ctx, actor.WorkspaceID, mkt, owner, &updated); err != nil {
				return err
			}
			applied = append(applied, diff.ReviewID)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	var nextToken string
	if len(stale) > 0 {
		signed, err := amazon.SignConfirmToken(s.confirmSecret, amazon.ConfirmTokenPayload{
			TargetType:  amazon.ConfirmTargetResearchReview,
			WorkspaceID: actor.WorkspaceID,
			Marketplace: mkt,
			TargetID:    researchID, ResearchVersion: payload.ResearchVersion,
			ASIN:           asin,
			Source:         payload.Source,
			ObservedAtUnix: payload.ObservedAtUnix,
			ExpiresAtUnix:  now.Add(amazon.DefaultConfirmTokenTTL).Unix(),
			ReviewDiffs:    stale,
		})
		if err != nil {
			return nil, domain.Internal("生成新评论确认凭证失败", err)
		}
		nextToken = signed
	}

	return &ConfirmResearchReviewsResult{
		AppliedReviewIDs: applied,
		SkippedReviewIDs: skipped,
		StaleDiffs:       stale,
		NextConfirmToken: nextToken,
		Conflict:         len(stale) > 0,
	}, nil
}

// ListReviews 按 ASIN、分类、星级与关键词筛选统一评论表，并计算当前样本的星级分布与 VP 统计。
func (s *Service) ListReviews(ctx context.Context, actor Actor, marketplace string, researchID uint64, asinFilter, typeFilter string, ratingFilter int32, keyword string) (*ListResearchReviewsResult, error) {
	if err := requireReadAccess(actor); err != nil {
		return nil, err
	}
	mktSpec, err := domain.NormalizeMarketplace(marketplace)
	if err != nil {
		return nil, err
	}
	mkt := mktSpec.Code
	asinFilter = strings.ToUpper(strings.TrimSpace(asinFilter))
	typeFilter = strings.ToLower(strings.TrimSpace(typeFilter))
	kwLower := strings.ToLower(strings.TrimSpace(keyword))

	var all []ReviewInsightDTO
	err = s.uow.WithinReadOnly(ctx, func(st ReadStores) error {
		rec, err := st.Research.GetByID(ctx, actor.WorkspaceID, mkt, researchID)
		if err != nil {
			return err
		}
		if rec == nil {
			return domain.NotFound("未找到对应的商品调研记录")
		}
		rows, _, err := roundReviews(ctx, st.Research, actor.WorkspaceID, mkt, rec, nil)
		if err != nil {
			return err
		}
		all = rows
		return nil
	})
	if err != nil {
		return nil, err
	}

	filtered := make([]ReviewInsightDTO, 0, len(all))
	stats := ReviewSampleStatsDTO{
		RatingDistribution: map[int32]int32{1: 0, 2: 0, 3: 0, 4: 0, 5: 0},
	}

	for _, r := range all {
		if asinFilter != "" && strings.ToUpper(strings.TrimSpace(r.CompetitorASIN)) != asinFilter {
			continue
		}
		if typeFilter != "" && r.InsightType != typeFilter {
			continue
		}
		if ratingFilter >= 1 && ratingFilter <= 5 {
			if r.Rating == nil || *r.Rating != ratingFilter {
				continue
			}
		}
		if kwLower != "" {
			haystack := strings.ToLower(r.ReviewTitle + " " + r.ReviewTitleZh + " " + r.SampleQuote + " " + r.SampleQuoteZh + " " + r.Tag + " " + r.ActionAdvice + " " + r.AuthorName)
			if !strings.Contains(haystack, kwLower) {
				continue
			}
		}
		filtered = append(filtered, r)
		stats.TotalCount++
		// 仅将已识别的 1-5 星计入分布分母
		if r.Rating != nil && *r.Rating >= 1 && *r.Rating <= 5 {
			stats.RatedCount++
			stats.RatingDistribution[*r.Rating]++
		}
		if r.VerifiedPurchase != nil {
			stats.VerifiedKnownCount++
			if *r.VerifiedPurchase {
				stats.VerifiedTrueCount++
			}
		}
	}

	return &ListResearchReviewsResult{
		Reviews: filtered,
		Stats:   stats,
	}, nil
}

// findMatchingReviewRow 在同商品统一评论集合中按外部 ID 优先、正文逐字一致其次查找匹配行。
// 仅匹配普通评论（InsightTypeReview），绝不命中或覆盖人工/AI 沉淀的痛点与爽点洞察。
func findMatchingReviewRow(existing []ReviewInsightDTO, externalID, normalizedBody string) int {
	extID := strings.TrimSpace(externalID)
	if extID != "" {
		for i, row := range existing {
			if row.InsightType != domain.InsightTypeReview {
				continue
			}
			if strings.TrimSpace(row.ExternalReviewID) == extID {
				return i
			}
		}
	}
	// 不同的原始评论 ID 表示独立评论，正文相同也不能合并。
	// 正文回退仅用于至少一方缺少外部 ID 的历史或人工普通评论记录。
	if strings.TrimSpace(normalizedBody) == "" {
		return -1
	}
	fallbackIdx := -1
	for i, row := range existing {
		if row.InsightType != domain.InsightTypeReview {
			continue
		}
		if extID != "" && strings.TrimSpace(row.ExternalReviewID) != "" {
			continue
		}
		curBody := amazon.NormalizeReviewBodyExact(row.SampleQuote)
		if strings.TrimSpace(curBody) == "" || curBody != normalizedBody {
			continue
		}
		if strings.TrimSpace(row.ExternalReviewID) != "" {
			return i
		}
		if fallbackIdx < 0 {
			fallbackIdx = i
		}
	}
	return fallbackIdx
}

// isReviewExactConsistent 判定既有评论与新采集评论是否完全一致（正文逐字一致，且双方均填写的标题与星级一致）。
func isReviewExactConsistent(cur ReviewInsightDTO, rev amazon.ReviewObservation) bool {
	curBody := amazon.NormalizeReviewBodyExact(cur.SampleQuote)
	inBody := amazon.NormalizeReviewBodyExact(rev.Body)
	if strings.TrimSpace(curBody) == "" || curBody != inBody {
		return false
	}
	curTitle := strings.TrimSpace(cur.ReviewTitle)
	inTitle := strings.TrimSpace(rev.Title)
	if curTitle != "" && inTitle != "" && curTitle != inTitle {
		return false
	}
	if cur.Rating != nil && rev.Rating != nil && int(*cur.Rating) != *rev.Rating {
		return false
	}
	return true
}

// intPtrToInt32Ptr 将 *int 指针安全转换为 *int32。
func intPtrToInt32Ptr(p *int) *int32 {
	if p == nil {
		return nil
	}
	v := int32(*p)
	return &v
}

// int32PtrToIntPtr 将 *int32 指针安全转换为 *int。
func int32PtrToIntPtr(p *int32) *int {
	if p == nil {
		return nil
	}
	v := int(*p)
	return &v
}

// sameOptionalRating 判断两个可选星级指针是否一致。
func sameOptionalRating(a *int32, b *int) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return int(*a) == *b
}
