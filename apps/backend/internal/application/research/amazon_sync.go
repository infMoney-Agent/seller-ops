package application

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"seller-ops/backend/internal/domain/amazon"
	"seller-ops/backend/internal/domain/research"
)

// ResearchAmazonFieldChange 表示调研商品资料采集补齐或确认更新的字段变更。
type ResearchAmazonFieldChange struct {
	Field      string
	Label      string
	OldDisplay string
	NewDisplay string
	RawText    string
}

// FetchResearchProductResult 表示调研商品按 ASIN 获取亚马逊资料的结果。
type FetchResearchProductResult struct {
	Product           ProductFact
	FilledFields      []ResearchAmazonFieldChange
	UnchangedFields   []string
	PendingDiffs      []amazon.ConfirmFieldDiff
	UnavailableFields []string
	ConfirmToken      string
	Warnings          []string
	Source            string
	ObservedAt        time.Time
}

// ConfirmResearchProductResult 表示调研商品差异确认写入结果。
type ConfirmResearchProductResult struct {
	Product          ProductFact
	AppliedFields    []ResearchAmazonFieldChange
	SkippedFields    []string
	StaleDiffs       []amazon.ConfirmFieldDiff
	NextConfirmToken string
	Conflict         bool
}

// OverwrittenManualReviewDTO 描述被完全一致采集评论覆盖的原人工记录摘要。
type OverwrittenManualReviewDTO struct {
	ReviewID            uint64
	PreviousInsightType string
	PreviousTag         string
	SampleQuote         string
}

// FetchResearchReviewsResult 表示按页获取亚马逊评论并执行统一表匹配后的结果。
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
	Reviews []ReviewInsightDTO
	Stats   ReviewSampleStatsDTO
}

// verifyResearchASINAccess 校验调研记录存在且目标 ASIN 属于该调研目标商品或已关联竞品。
func (s *Service) verifyResearchASINAccess(ctx context.Context, wsID uint64, marketplace string, researchID uint64, asin string) error {
	return s.uow.WithinReadOnly(ctx, func(st ReadStores) error {
		rec, err := st.Research.GetByID(ctx, wsID, marketplace, researchID)
		if err != nil {
			return err
		}
		if rec == nil {
			return domain.NotFound("未找到对应的商品调研记录")
		}
		if rec.TargetASIN == asin {
			return nil
		}
		comps, err := st.Research.ListCompetitors(ctx, wsID, marketplace, researchID)
		if err != nil {
			return err
		}
		for _, c := range comps {
			if c.CompetitorASIN == asin {
				return nil
			}
		}
		return domain.InvalidArgument("该 ASIN 不属于当前调研的目标商品或已关联竞品")
	})
}

// mapResearchAmazonError 将采集防腐层错误映射为调研领域错误。
func mapResearchAmazonError(err error) error {
	switch amazon.CodeOf(err) {
	case amazon.ErrCodeUnsupportedMarketplace, amazon.ErrCodeIdentityMismatch:
		return domain.InvalidArgument(err.Error())
	case amazon.ErrCodePayloadTooLarge:
		return domain.ResourceExhausted("AMAZON_PAYLOAD_TOO_LARGE", err.Error())
	case amazon.ErrCodeNotFound:
		return domain.NotFound(err.Error())
	case amazon.ErrCodeRateLimited:
		return domain.AlreadyExists("AMAZON_RATE_LIMITED", err.Error())
	default:
		return domain.Internal(err.Error(), err)
	}
}

// FetchProductFromAmazon 获取目标或竞品 ASIN 的亚马逊资料，空值直接补齐并返回待确认差异。
func (s *Service) FetchProductFromAmazon(ctx context.Context, actor Actor, marketplace string, researchID uint64, rawASIN string) (*FetchResearchProductResult, error) {
	return s.FetchProductFromAmazonWithSnapshot(ctx, actor, marketplace, researchID, rawASIN, nil)
}

// FetchProductFromAmazonWithSnapshot 支持优先解析扩展提交的页面 HTML 快照，未提供时回退服务端采集。
func (s *Service) FetchProductFromAmazonWithSnapshot(ctx context.Context, actor Actor, marketplace string, researchID uint64, rawASIN string, snapshot *amazon.HTMLSnapshot) (*FetchResearchProductResult, error) {
	if err := requireWriteAccess(actor); err != nil {
		return nil, err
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
	if err := s.verifyResearchASINAccess(ctx, actor.WorkspaceID, mkt, researchID, asin); err != nil {
		return nil, err
	}

	// 浏览器/网络采集或扩展快照解析在事务外执行
	query := amazon.ProductQuery{
		WorkspaceID: actor.WorkspaceID,
		Marketplace: mkt,
		ASIN:        asin,
	}
	var obs amazon.ProductObservation
	if snapshot != nil && strings.TrimSpace(snapshot.HTML) != "" {
		parser, ok := s.amazonSource.(amazon.SnapshotParserPort)
		if !ok {
			return nil, domain.InvalidArgument("当前采集服务不支持扩展快照解析")
		}
		obs, err = parser.ParseProductSnapshot(ctx, query, *snapshot)
	} else {
		obs, err = s.amazonSource.FetchProduct(ctx, query)
	}
	if err != nil {
		return nil, mapResearchAmazonError(err)
	}

	now := s.clock.Now().UTC()
	var (
		finalFact   ProductFact
		filled      []ResearchAmazonFieldChange
		unchanged   []string
		pending     []amazon.ConfirmFieldDiff
		unavailable []string
	)

	err = s.uow.Within(ctx, func(st Stores) error {
		locked, err := st.Facts.LockProductsByASINs(ctx, actor.WorkspaceID, mkt, []string{asin})
		if err != nil {
			return err
		}
		// 读取页面实际展示的合并基线（包含 screening_items 兜底值），避免把页面已有中文标题/快照误判为空值直接覆盖
		displayedMap, _ := st.Facts.GetProductsByASINs(ctx, actor.WorkspaceID, mkt, []string{asin})
		displayFact := displayedMap[asin]

		fact, exists := locked[asin]
		if !exists {
			fact = ProductFact{
				WorkspaceID:     actor.WorkspaceID,
				Marketplace:     mkt,
				ASIN:            asin,
				Currency:        "USD",
				Source:          obs.Source,
				Revision:        1,
				FieldProvenance: FieldProvenanceMap{},
			}
		}
		if fact.FieldProvenance == nil {
			fact.FieldProvenance = FieldProvenanceMap{}
		}
		changed := false

		// 比较时优先取英文标题（title_en），严禁拿中文标题（title_zh）与亚马逊英文标题直接对比覆盖
		effTitleEn := fact.TitleEn
		if effTitleEn == nil || strings.TrimSpace(*effTitleEn) == "" {
			effTitleEn = displayFact.TitleEn
		}
		effPrice := fact.PriceMinor
		if effPrice == nil || *effPrice <= 0 {
			effPrice = displayFact.PriceMinor
		}
		effFulfillment := fact.Fulfillment
		if effFulfillment == nil || strings.TrimSpace(*effFulfillment) == "" {
			effFulfillment = displayFact.Fulfillment
		}
		effLaunchDate := fact.LaunchDate
		if effLaunchDate == nil {
			effLaunchDate = displayFact.LaunchDate
		}
		effRating := fact.RatingHundredths
		if effRating == nil || *effRating <= 0 {
			effRating = displayFact.RatingHundredths
		}
		effReviewCount := fact.ReviewCount
		if effReviewCount == nil {
			effReviewCount = displayFact.ReviewCount
		}

		evalField := func(field, label string, curEmpty bool, curVal, curDisp string, hasNew bool, newVal, newDisp, rawText, missReason string, apply func()) {
			if !hasNew {
				if missReason != "" {
					unavailable = append(unavailable, fmt.Sprintf("%s（%s）", label, missReason))
				}
				return
			}
			if curEmpty {
				apply()
				obsAt := obs.ObservedAt.UTC()
				fact.FieldProvenance[field] = FieldProvenanceEntry{
					Source:     obs.Source,
					SourceAsOf: &obsAt,
					ImportedAt: now,
				}
				changed = true
				filled = append(filled, ResearchAmazonFieldChange{
					Field:      field,
					Label:      label,
					OldDisplay: "空",
					NewDisplay: newDisp,
					RawText:    rawText,
				})
				return
			}
			if curVal == newVal {
				unchanged = append(unchanged, field)
				return
			}
			pending = append(pending, amazon.ConfirmFieldDiff{
				Field:           field,
				Label:           label,
				CurrentValue:    curVal,
				CurrentDisplay:  curDisp,
				IncomingValue:   newVal,
				IncomingDisplay: newDisp,
				IncomingRaw:     rawText,
			})
		}

		// 1. 英文标题（仅对比并写入 title_en，保留中文标题 title_zh 不被覆盖）
		{
			cur := ""
			if effTitleEn != nil {
				cur = strings.TrimSpace(*effTitleEn)
			}
			hasNew := obs.Title != nil && strings.TrimSpace(*obs.Title) != ""
			newVal := ""
			if hasNew {
				newVal = strings.TrimSpace(*obs.Title)
			}
			evalField("title_en", "英文标题", cur == "", cur, cur, hasNew, newVal, newVal, "", "页面未提供标题", func() {
				v := newVal
				fact.TitleEn = &v
			})
		}

		// 2. 售价（单位：分）
		{
			curEmpty := effPrice == nil || *effPrice <= 0
			curVal, curDisp := "", ""
			if !curEmpty {
				curVal = strconv.FormatInt(*effPrice, 10)
				curDisp = amazon.FormatPriceUSD(float64(*effPrice) / 100.0)
			}
			hasNew := obs.Price != nil && *obs.Price > 0
			newVal, newDisp := "", ""
			var newMinor int64
			if hasNew {
				newMinor = int64(math.Round(*obs.Price * 100))
				newVal = strconv.FormatInt(newMinor, 10)
				newDisp = amazon.FormatPriceUSD(float64(newMinor) / 100.0)
			}
			evalField("price_minor", "当前售价", curEmpty, curVal, curDisp, hasNew, newVal, newDisp, "", "页面未提供有效售价", func() {
				v := newMinor
				fact.PriceMinor = &v
				t := obs.ObservedAt.UTC()
				fact.PriceAsOf = &t
			})
		}

		// 3. 履约方式
		{
			cur := ""
			if effFulfillment != nil {
				cur = strings.TrimSpace(*effFulfillment)
			}
			hasNew := obs.Fulfillment != nil && strings.TrimSpace(*obs.Fulfillment) != ""
			newVal := ""
			if hasNew {
				newVal = strings.TrimSpace(*obs.Fulfillment)
			}
			evalField("fulfillment", "履约方式", cur == "", cur, cur, hasNew, newVal, newVal, "", "页面未提供履约方式", func() {
				v := newVal
				fact.Fulfillment = &v
			})
		}

		// 4. 上架日期
		{
			cur := ""
			if effLaunchDate != nil {
				cur = effLaunchDate.UTC().Format("2006-01-02")
			}
			hasNew := obs.LaunchDate != nil && strings.TrimSpace(*obs.LaunchDate) != ""
			newVal := ""
			if hasNew {
				newVal = strings.TrimSpace(*obs.LaunchDate)
			}
			evalField("launch_date", "上架日期", cur == "", cur, cur, hasNew, newVal, newVal, obs.LaunchDateRaw, "页面未提供上架日期", func() {
				if t, err := time.Parse("2006-01-02", newVal); err == nil {
					fact.LaunchDate = &t
				}
			})
		}

		// 5. 评分（百分位整数）
		{
			curEmpty := effRating == nil || *effRating <= 0
			curVal, curDisp := "", ""
			if !curEmpty {
				curVal = strconv.Itoa(int(*effRating))
				curDisp = fmt.Sprintf("%.2f", float64(*effRating)/100.0)
			}
			hasNew := obs.Rating != nil && *obs.Rating > 0 && *obs.Rating <= 5
			newVal, newDisp := "", ""
			var newH int16
			if hasNew {
				newH = int16(math.Round(*obs.Rating * 100))
				newVal = strconv.Itoa(int(newH))
				newDisp = fmt.Sprintf("%.2f", float64(newH)/100.0)
			}
			evalField("rating_hundredths", "评分", curEmpty, curVal, curDisp, hasNew, newVal, newDisp, "", "页面未提供评分", func() {
				v := newH
				fact.RatingHundredths = &v
			})
		}

		// 6. 评论数（保留真实 0 评论）
		{
			curEmpty := effReviewCount == nil
			curVal := ""
			if !curEmpty {
				curVal = strconv.FormatInt(*effReviewCount, 10)
			}
			hasNew := obs.ReviewCount != nil && *obs.ReviewCount >= 0
			newVal := ""
			if hasNew {
				newVal = strconv.Itoa(*obs.ReviewCount)
			}
			evalField("review_count", "评论数", curEmpty, curVal, curVal, hasNew, newVal, newVal, "", "页面未提供评论数", func() {
				v := int64(*obs.ReviewCount)
				fact.ReviewCount = &v
			})
		}

		if changed || !exists {
			if exists {
				fact.Revision++
			}
			fact.Source = obs.Source
			t := obs.ObservedAt.UTC()
			fact.SourceAsOf = &t
			if err := st.Facts.SaveProductFact(ctx, actor.WorkspaceID, mkt, fact, !exists); err != nil {
				return err
			}
		}
		finalFact = fact
		return nil
	})
	if err != nil {
		return nil, err
	}

	var token string
	if len(pending) > 0 {
		signed, err := amazon.SignConfirmToken(s.confirmSecret, amazon.ConfirmTokenPayload{
			TargetType:     amazon.ConfirmTargetResearchProduct,
			WorkspaceID:    actor.WorkspaceID,
			Marketplace:    mkt,
			TargetID:       researchID,
			ASIN:           asin,
			Source:         obs.Source,
			ObservedAtUnix: obs.ObservedAt.UTC().Unix(),
			ExpiresAtUnix:  now.Add(amazon.DefaultConfirmTokenTTL).Unix(),
			FieldDiffs:     pending,
		})
		if err != nil {
			return nil, domain.Internal("生成确认凭证失败", err)
		}
		token = signed
	}

	return &FetchResearchProductResult{
		Product:           finalFact,
		FilledFields:      filled,
		UnchangedFields:   unchanged,
		PendingDiffs:      pending,
		UnavailableFields: unavailable,
		ConfirmToken:      token,
		Warnings:          obs.Warnings,
		Source:            obs.Source,
		ObservedAt:        obs.ObservedAt.UTC(),
	}, nil
}

// ConfirmAmazonProductDiffs 校验签名确认凭证并按用户选中字段核对旧值后更新调研商品资料。
func (s *Service) ConfirmAmazonProductDiffs(ctx context.Context, actor Actor, marketplace string, researchID uint64, rawASIN, confirmToken string, selectedFields []string) (*ConfirmResearchProductResult, error) {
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
	payload, err := amazon.VerifyConfirmToken(s.confirmSecret, confirmToken, now, amazon.ConfirmTargetResearchProduct, actor.WorkspaceID, researchID)
	if err != nil {
		return nil, domain.InvalidArgument(err.Error())
	}
	if payload.Marketplace != mkt || payload.ASIN != asin {
		return nil, domain.InvalidArgument("确认凭证与当前商品 ASIN 不匹配")
	}

	diffByField := make(map[string]amazon.ConfirmFieldDiff, len(payload.FieldDiffs))
	for _, d := range payload.FieldDiffs {
		diffByField[d.Field] = d
	}
	seen := map[string]bool{}
	ordered := make([]string, 0, len(selectedFields))
	for _, f := range selectedFields {
		f = strings.TrimSpace(f)
		if f == "" || seen[f] {
			continue
		}
		if _, ok := diffByField[f]; !ok {
			return nil, domain.InvalidArgument(fmt.Sprintf("字段 %s 不在本次待确认差异白名单中", f))
		}
		seen[f] = true
		ordered = append(ordered, f)
	}
	if len(ordered) == 0 {
		return nil, domain.InvalidArgument("请至少选择一个需要更新的字段")
	}

	var (
		finalFact ProductFact
		applied   []ResearchAmazonFieldChange
		skipped   []string
		stale     []amazon.ConfirmFieldDiff
	)

	err = s.uow.Within(ctx, func(st Stores) error {
		locked, err := st.Facts.LockProductsByASINs(ctx, actor.WorkspaceID, mkt, []string{asin})
		if err != nil {
			return err
		}
		displayedMap, _ := st.Facts.GetProductsByASINs(ctx, actor.WorkspaceID, mkt, []string{asin})
		displayFact := displayedMap[asin]

		fact, exists := locked[asin]
		if !exists {
			fact = ProductFact{
				WorkspaceID:     actor.WorkspaceID,
				Marketplace:     mkt,
				ASIN:            asin,
				Currency:        "USD",
				Source:          payload.Source,
				Revision:        1,
				FieldProvenance: FieldProvenanceMap{},
			}
		}

		effectiveFact := mergeDisplayFallback(fact, displayFact)

		toApply := make([]amazon.ConfirmFieldDiff, 0, len(ordered))
		for _, field := range ordered {
			diff := diffByField[field]
			curVal, curDisp := currentResearchFactField(effectiveFact, field)
			if curVal == diff.IncomingValue {
				skipped = append(skipped, field)
				continue
			}
			if curVal != diff.CurrentValue {
				stale = append(stale, amazon.ConfirmFieldDiff{
					Field:           diff.Field,
					Label:           diff.Label,
					CurrentValue:    curVal,
					CurrentDisplay:  curDisp,
					IncomingValue:   diff.IncomingValue,
					IncomingDisplay: diff.IncomingDisplay,
					IncomingRaw:     diff.IncomingRaw,
				})
				continue
			}
			toApply = append(toApply, diff)
		}
		if len(stale) > 0 || len(toApply) == 0 {
			finalFact = effectiveFact
			return nil
		}

		if fact.FieldProvenance == nil {
			fact.FieldProvenance = FieldProvenanceMap{}
		}
		obsTime := time.Unix(payload.ObservedAtUnix, 0).UTC()
		for _, diff := range toApply {
			applyResearchFactField(&fact, diff, obsTime)
			fact.FieldProvenance[diff.Field] = FieldProvenanceEntry{
				Source:     payload.Source,
				SourceAsOf: &obsTime,
				ImportedAt: now,
			}
			applied = append(applied, ResearchAmazonFieldChange{
				Field:      diff.Field,
				Label:      diff.Label,
				OldDisplay: diff.CurrentDisplay,
				NewDisplay: diff.IncomingDisplay,
				RawText:    diff.IncomingRaw,
			})
		}
		if exists {
			fact.Revision++
		}
		fact.Source = payload.Source
		fact.SourceAsOf = &obsTime
		if err := st.Facts.SaveProductFact(ctx, actor.WorkspaceID, mkt, fact, !exists); err != nil {
			return err
		}
		finalFact = mergeDisplayFallback(fact, displayFact)
		return nil
	})
	if err != nil {
		return nil, err
	}

	var nextToken string
	if len(stale) > 0 {
		signed, err := amazon.SignConfirmToken(s.confirmSecret, amazon.ConfirmTokenPayload{
			TargetType:     amazon.ConfirmTargetResearchProduct,
			WorkspaceID:    actor.WorkspaceID,
			Marketplace:    mkt,
			TargetID:       researchID,
			ASIN:           asin,
			Source:         payload.Source,
			ObservedAtUnix: payload.ObservedAtUnix,
			ExpiresAtUnix:  now.Add(amazon.DefaultConfirmTokenTTL).Unix(),
			FieldDiffs:     stale,
		})
		if err != nil {
			return nil, domain.Internal("生成新确认凭证失败", err)
		}
		nextToken = signed
	}

	return &ConfirmResearchProductResult{
		Product:          finalFact,
		AppliedFields:    applied,
		SkippedFields:    skipped,
		StaleDiffs:       stale,
		NextConfirmToken: nextToken,
		Conflict:         len(stale) > 0,
	}, nil
}

// FetchReviewsFromAmazon 按页获取亚马逊评论，与同一商品统一评论表比较并执行新增、一致覆盖人工/采集或返回待确认差异。
func (s *Service) FetchReviewsFromAmazon(ctx context.Context, actor Actor, marketplace string, researchID uint64, rawASIN string, page int32) (*FetchResearchReviewsResult, error) {
	return s.FetchReviewsFromAmazonWithSnapshot(ctx, actor, marketplace, researchID, rawASIN, page, nil)
}

// FetchReviewsFromAmazonWithSnapshot 支持优先解析扩展提交的评论页 HTML 快照，未提供时回退服务端采集。
func (s *Service) FetchReviewsFromAmazonWithSnapshot(ctx context.Context, actor Actor, marketplace string, researchID uint64, rawASIN string, page int32, snapshot *amazon.HTMLSnapshot) (*FetchResearchReviewsResult, error) {
	if err := requireWriteAccess(actor); err != nil {
		return nil, err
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

	// 网络采集或扩展快照解析在数据库事务之外执行
	query := amazon.ReviewQuery{
		WorkspaceID: actor.WorkspaceID,
		Marketplace: mkt,
		ASIN:        asin,
		Page:        int(page),
	}
	var pageObs amazon.ReviewPageObservation
	if snapshot != nil && strings.TrimSpace(snapshot.HTML) != "" {
		parser, ok := s.amazonSource.(amazon.SnapshotParserPort)
		if !ok {
			return nil, domain.InvalidArgument("当前采集服务不支持扩展快照解析")
		}
		pageObs, err = parser.ParseReviewPageSnapshot(ctx, query, *snapshot)
	} else {
		pageObs, err = s.amazonSource.FetchReviewPage(ctx, query)
	}
	if err != nil {
		return nil, mapResearchAmazonError(err)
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
		existing, err := st.Research.ListReviewInsightsByASINForUpdate(ctx, actor.WorkspaceID, mkt, researchID, asin)
		if err != nil {
			return err
		}
		maxSort := int32(0)
		for _, row := range existing {
			if row.SortOrder > maxSort {
				maxSort = row.SortOrder
			}
		}

		for _, rev := range pageObs.Reviews {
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
					ActionAdvice:     "",
					ReviewTitle:      strings.TrimSpace(rev.Title),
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
				if err := st.Research.SaveReviewInsight(ctx, actor.WorkspaceID, mkt, researchID, &dto); err != nil {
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
				updated := ReviewInsightDTO{
					ID:               cur.ID,
					SortOrder:        cur.SortOrder,
					CompetitorASIN:   asin,
					InsightType:      domain.InsightTypeReview,
					Tag:              "",
					MentionCount:     0,
					MentionRatioPct:  0,
					SampleQuote:      inBody,
					ActionAdvice:     "",
					ReviewTitle:      strings.TrimSpace(rev.Title),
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
				if err := st.Research.OverwriteReviewInsightFromScrape(ctx, actor.WorkspaceID, mkt, researchID, &updated); err != nil {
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
			TargetType:     amazon.ConfirmTargetResearchReview,
			WorkspaceID:    actor.WorkspaceID,
			Marketplace:    mkt,
			TargetID:       researchID,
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
		Warnings:                 pageObs.Warnings,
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

	var (
		applied []uint64
		skipped []uint64
		stale   []amazon.ConfirmReviewDiff
	)

	err = s.uow.Within(ctx, func(st Stores) error {
		rows, err := st.Research.ListReviewInsightsByASINForUpdate(ctx, actor.WorkspaceID, mkt, researchID, asin)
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
				ActionAdvice:     "",
				ReviewTitle:      diff.IncomingTitle,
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
			if err := st.Research.OverwriteReviewInsightFromScrape(ctx, actor.WorkspaceID, mkt, researchID, &updated); err != nil {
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
			TargetType:     amazon.ConfirmTargetResearchReview,
			WorkspaceID:    actor.WorkspaceID,
			Marketplace:    mkt,
			TargetID:       researchID,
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
		rows, err := st.Research.ListReviewInsights(ctx, actor.WorkspaceID, mkt, researchID)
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
			haystack := strings.ToLower(r.ReviewTitle + " " + r.SampleQuote + " " + r.Tag + " " + r.ActionAdvice + " " + r.AuthorName)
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
func findMatchingReviewRow(existing []ReviewInsightDTO, externalID, normalizedBody string) int {
	extID := strings.TrimSpace(externalID)
	if extID != "" {
		for i, row := range existing {
			if strings.TrimSpace(row.ExternalReviewID) == extID {
				return i
			}
		}
	}
	// 不同的原始评论 ID 表示独立评论，正文相同也不能合并。
	// 正文回退仅用于至少一方缺少外部 ID 的历史或人工记录。
	if strings.TrimSpace(normalizedBody) == "" {
		return -1
	}
	fallbackIdx := -1
	for i, row := range existing {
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

// mergeDisplayFallback 将 research_products 空字段与页面兜底展示值合并，保持差异比较与页面展示口径一致。
func mergeDisplayFallback(fact, display ProductFact) ProductFact {
	out := fact
	if out.Title == nil || strings.TrimSpace(*out.Title) == "" {
		out.Title = display.Title
	}
	if out.TitleZh == nil || strings.TrimSpace(*out.TitleZh) == "" {
		out.TitleZh = display.TitleZh
	}
	if out.TitleEn == nil || strings.TrimSpace(*out.TitleEn) == "" {
		out.TitleEn = display.TitleEn
	}
	if out.PriceMinor == nil || *out.PriceMinor <= 0 {
		out.PriceMinor = display.PriceMinor
	}
	if out.Fulfillment == nil || strings.TrimSpace(*out.Fulfillment) == "" {
		out.Fulfillment = display.Fulfillment
	}
	if out.LaunchDate == nil {
		out.LaunchDate = display.LaunchDate
	}
	if out.RatingHundredths == nil || *out.RatingHundredths <= 0 {
		out.RatingHundredths = display.RatingHundredths
	}
	if out.ReviewCount == nil {
		out.ReviewCount = display.ReviewCount
	}
	return out
}

// currentResearchFactField 读取调研商品指定字段的当前规范化值与展示文本。
func currentResearchFactField(f ProductFact, field string) (string, string) {
	switch field {
	case "title_en":
		if f.TitleEn == nil {
			return "", "空"
		}
		v := strings.TrimSpace(*f.TitleEn)
		return v, v
	case "title":
		if f.Title == nil {
			return "", "空"
		}
		v := strings.TrimSpace(*f.Title)
		return v, v
	case "price_minor":
		if f.PriceMinor == nil || *f.PriceMinor <= 0 {
			return "", "空"
		}
		return strconv.FormatInt(*f.PriceMinor, 10), amazon.FormatPriceUSD(float64(*f.PriceMinor) / 100.0)
	case "fulfillment":
		if f.Fulfillment == nil {
			return "", "空"
		}
		v := strings.TrimSpace(*f.Fulfillment)
		return v, v
	case "launch_date":
		if f.LaunchDate == nil {
			return "", "空"
		}
		v := f.LaunchDate.UTC().Format("2006-01-02")
		return v, v
	case "rating_hundredths":
		if f.RatingHundredths == nil || *f.RatingHundredths <= 0 {
			return "", "空"
		}
		return strconv.Itoa(int(*f.RatingHundredths)), fmt.Sprintf("%.2f", float64(*f.RatingHundredths)/100.0)
	case "review_count":
		if f.ReviewCount == nil {
			return "", "空"
		}
		v := strconv.FormatInt(*f.ReviewCount, 10)
		return v, v
	default:
		return "", ""
	}
}

// applyResearchFactField 将用户确认的差异字段写入调研商品事实对象。
func applyResearchFactField(f *ProductFact, diff amazon.ConfirmFieldDiff, obsTime time.Time) {
	switch diff.Field {
	case "title_en":
		v := diff.IncomingValue
		f.TitleEn = &v
	case "title":
		v := diff.IncomingValue
		f.Title = &v
	case "price_minor":
		if v, err := strconv.ParseInt(diff.IncomingValue, 10, 64); err == nil && v > 0 {
			f.PriceMinor = &v
			f.PriceAsOf = &obsTime
		}
	case "fulfillment":
		v := diff.IncomingValue
		f.Fulfillment = &v
	case "launch_date":
		if t, err := time.Parse("2006-01-02", diff.IncomingValue); err == nil {
			f.LaunchDate = &t
		}
	case "rating_hundredths":
		if v, err := strconv.Atoi(diff.IncomingValue); err == nil && v > 0 {
			h := int16(v)
			f.RatingHundredths = &h
		}
	case "review_count":
		if v, err := strconv.ParseInt(diff.IncomingValue, 10, 64); err == nil && v >= 0 {
			f.ReviewCount = &v
		}
	}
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
