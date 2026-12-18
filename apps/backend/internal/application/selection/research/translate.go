package application

import (
	"context"
	"strings"
	"time"

	"seller-ops/backend/internal/domain/amazon"
	"seller-ops/backend/internal/domain/selection/research"
	domaintranslate "seller-ops/backend/internal/domain/translate"
)

const (
	translatePersistReserve = 5 * time.Second
	translatePersistTimeout = 5 * time.Second
)

// TranslateResearchContentInput 定义手动补翻调研商品英文标题与评论的请求参数。
type TranslateResearchContentInput struct {
	Marketplace    string
	ResearchID     uint64
	IncludeTitles  bool
	IncludeReviews bool
	ReviewIDs      []uint64
}

// TranslateResearchContentResult 定义手动补翻的执行统计结果。
type TranslateResearchContentResult struct {
	TranslatedTitlesCount  int32
	TranslatedReviewsCount int32
	SkippedCount           int32
	FailedCount            int32
	ProviderUsed           string
	Warnings               []string
}

// TranslateResearchContent 批量补翻当前调研下尚未翻译的英文商品标题与评论（仅补齐空译文，不覆盖已有中文）。
func (s *Service) TranslateResearchContent(ctx context.Context, actor Actor, in TranslateResearchContentInput) (*TranslateResearchContentResult, error) {
	if err := requireWriteAccess(actor); err != nil {
		return nil, err
	}
	if s.translator == nil {
		return nil, domain.InvalidArgument("翻译服务尚未启用或未配置可用通道")
	}
	mkt, err := amazon.NormalizeMarketplace(in.Marketplace)
	if err != nil {
		return nil, mapResearchAmazonError(err)
	}

	var (
		asins   []string
		facts   map[string]ProductFact
		reviews []ReviewInsightDTO
	)
	err = s.uow.WithinReadOnly(ctx, func(st ReadStores) error {
		rec, err := st.Research.GetByID(ctx, actor.WorkspaceID, mkt, in.ResearchID)
		if err != nil {
			return err
		}
		if rec == nil {
			return domain.NotFound("未找到对应的商品调研记录")
		}
		if in.IncludeTitles {
			seen := map[string]struct{}{}
			addASIN := func(a string) {
				a = strings.TrimSpace(a)
				if a == "" {
					return
				}
				if _, ok := seen[a]; ok {
					return
				}
				seen[a] = struct{}{}
				asins = append(asins, a)
			}
			addASIN(rec.TargetASIN)
			comps, err := st.Research.ListCompetitors(ctx, actor.WorkspaceID, mkt, in.ResearchID)
			if err != nil {
				return err
			}
			for _, c := range comps {
				addASIN(c.CompetitorASIN)
			}
			if len(asins) > 0 {
				facts, err = st.Facts.GetProductsByASINs(ctx, actor.WorkspaceID, mkt, asins)
				if err != nil {
					return err
				}
			}
		}
		if in.IncludeReviews {
			reviews, err = st.Research.ListReviewInsights(ctx, actor.WorkspaceID, mkt, in.ResearchID)
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	reviewIDFilter := make(map[uint64]struct{}, len(in.ReviewIDs))
	for _, id := range in.ReviewIDs {
		if id > 0 {
			reviewIDFilter[id] = struct{}{}
		}
	}

	type translateSlot struct {
		kind     string // "product_title", "review_title", "review_quote"
		asin     string
		reviewID uint64
	}
	batchTexts := make([]string, 0)
	slots := make([]translateSlot, 0)
	var skipped int32

	if in.IncludeTitles {
		for _, asin := range asins {
			fact, ok := facts[asin]
			if !ok {
				skipped++
				continue
			}
			if fact.TitleZh != nil && strings.TrimSpace(*fact.TitleZh) != "" {
				skipped++
				continue
			}
			srcTitle := ""
			if fact.TitleEn != nil && strings.TrimSpace(*fact.TitleEn) != "" {
				srcTitle = strings.TrimSpace(*fact.TitleEn)
			} else if fact.Title != nil && strings.TrimSpace(*fact.Title) != "" {
				srcTitle = strings.TrimSpace(*fact.Title)
			}
			if !domaintranslate.NeedsZhTranslation(srcTitle) {
				skipped++
				continue
			}
			batchTexts = append(batchTexts, srcTitle)
			slots = append(slots, translateSlot{kind: "product_title", asin: asin})
		}
	}

	if in.IncludeReviews {
		for _, rev := range reviews {
			if len(reviewIDFilter) > 0 {
				if _, ok := reviewIDFilter[rev.ID]; !ok {
					continue
				}
			}
			needTitle := strings.TrimSpace(rev.ReviewTitleZh) == "" && domaintranslate.NeedsZhTranslation(rev.ReviewTitle)
			needQuote := strings.TrimSpace(rev.SampleQuoteZh) == "" && domaintranslate.NeedsZhTranslation(rev.SampleQuote)
			if !needTitle && !needQuote {
				skipped++
				continue
			}
			if needTitle {
				batchTexts = append(batchTexts, strings.TrimSpace(rev.ReviewTitle))
				slots = append(slots, translateSlot{kind: "review_title", reviewID: rev.ID})
			}
			if needQuote {
				batchTexts = append(batchTexts, strings.TrimSpace(rev.SampleQuote))
				slots = append(slots, translateSlot{kind: "review_quote", reviewID: rev.ID})
			}
		}
	}

	out := &TranslateResearchContentResult{
		SkippedCount: skipped,
	}
	if len(batchTexts) == 0 {
		return out, nil
	}

	// 网络翻译在事务外执行；若上游带有截止时间，预留 5 秒给数据库落库
	translateCtx := ctx
	var translateCancel context.CancelFunc
	if deadline, ok := ctx.Deadline(); ok {
		if remaining := time.Until(deadline); remaining > translatePersistReserve*2 {
			translateCtx, translateCancel = context.WithDeadline(ctx, deadline.Add(-translatePersistReserve))
		}
	}
	results, tErr := s.translator.TranslateBatchToZh(translateCtx, batchTexts)
	if translateCancel != nil {
		translateCancel()
	}
	if tErr != nil {
		out.Warnings = append(out.Warnings, tErr.Error())
	}

	titleUpdates := make(map[string]string)
	type reviewZhPair struct {
		titleZh string
		quoteZh string
	}
	reviewUpdates := make(map[uint64]*reviewZhPair)
	failedReviewIDs := make(map[uint64]struct{})

	for i, slot := range slots {
		var zh, provider string
		if i < len(results) {
			zh = strings.TrimSpace(results[i].Text)
			provider = strings.TrimSpace(results[i].Provider)
		}
		if provider != "" && out.ProviderUsed == "" {
			out.ProviderUsed = provider
		}
		if zh == "" {
			if slot.kind == "product_title" {
				out.FailedCount++
			} else {
				failedReviewIDs[slot.reviewID] = struct{}{}
			}
			continue
		}
		switch slot.kind {
		case "product_title":
			titleUpdates[slot.asin] = zh
		case "review_title":
			p := reviewUpdates[slot.reviewID]
			if p == nil {
				p = &reviewZhPair{}
				reviewUpdates[slot.reviewID] = p
			}
			p.titleZh = zh
		case "review_quote":
			p := reviewUpdates[slot.reviewID]
			if p == nil {
				p = &reviewZhPair{}
				reviewUpdates[slot.reviewID] = p
			}
			p.quoteZh = zh
		}
	}
	for revID := range failedReviewIDs {
		if _, ok := reviewUpdates[revID]; !ok {
			out.FailedCount++
		}
	}

	if len(titleUpdates) == 0 && len(reviewUpdates) == 0 {
		return out, nil
	}

	now := s.clock.Now().UTC()
	// 若翻译阶段已触发上游超时/取消，仍使用独立短超时上下文将已翻出的部分结果落库，避免前功尽弃
	writeCtx := ctx
	var writeCancel context.CancelFunc
	if ctx.Err() != nil {
		writeCtx, writeCancel = context.WithTimeout(context.WithoutCancel(ctx), translatePersistTimeout)
	}
	if writeCancel != nil {
		defer writeCancel()
	}
	err = s.uow.Within(writeCtx, func(st Stores) error {
		if len(titleUpdates) > 0 {
			asinsToLock := make([]string, 0, len(titleUpdates))
			for a := range titleUpdates {
				asinsToLock = append(asinsToLock, a)
			}
			locked, err := st.Facts.LockProductsByASINs(writeCtx, actor.WorkspaceID, mkt, asinsToLock)
			if err != nil {
				return err
			}
			for asin, zh := range titleUpdates {
				fact, exists := locked[asin]
				if !exists {
					fact = ProductFact{
						WorkspaceID:     actor.WorkspaceID,
						Marketplace:     mkt,
						ASIN:            asin,
						Currency:        "USD",
						Source:          "translate",
						Revision:        1,
						FieldProvenance: FieldProvenanceMap{},
					}
				}
				if fact.TitleZh != nil && strings.TrimSpace(*fact.TitleZh) != "" {
					out.SkippedCount++
					continue
				}
				v := zh
				fact.TitleZh = &v
				if fact.FieldProvenance == nil {
					fact.FieldProvenance = FieldProvenanceMap{}
				}
				fact.FieldProvenance["title_zh"] = FieldProvenanceEntry{
					Source:     "translate",
					ImportedAt: now,
				}
				if exists {
					fact.Revision++
				}
				fact.UpdatedAt = now
				if err := st.Facts.SaveProductFact(writeCtx, actor.WorkspaceID, mkt, fact, !exists); err != nil {
					return err
				}
				out.TranslatedTitlesCount++
			}
		}

		for revID, pair := range reviewUpdates {
			if err := st.Research.UpdateReviewTranslations(writeCtx, actor.WorkspaceID, mkt, in.ResearchID, revID, pair.titleZh, pair.quoteZh, now); err != nil {
				return err
			}
			out.TranslatedReviewsCount++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	return out, nil
}
