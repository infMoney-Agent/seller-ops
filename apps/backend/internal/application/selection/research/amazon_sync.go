package application

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"seller-ops/backend/internal/domain/amazon"
	"seller-ops/backend/internal/domain/selection/research"
	domaintranslate "seller-ops/backend/internal/domain/translate"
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

	// 若拿到英文标题且已配置翻译器，在事务外先尝试翻译中文标题（失败时静默降级并附带提示，不阻断采集）
	var (
		translatedTitleZh string
		extraWarnings     []string
	)
	if s.translator != nil && obs.Title != nil && domaintranslate.NeedsZhTranslation(*obs.Title) {
		if res, tErr := s.translator.TranslateToZh(ctx, strings.TrimSpace(*obs.Title)); tErr == nil && strings.TrimSpace(res.Text) != "" {
			translatedTitleZh = strings.TrimSpace(res.Text)
		} else if tErr != nil {
			extraWarnings = append(extraWarnings, "英文标题自动翻译未成功，可稍后点击「一键翻译」补翻")
		}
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
		effSellerRegion := fact.SellerRegion
		if effSellerRegion == nil || strings.TrimSpace(*effSellerRegion) == "" {
			effSellerRegion = displayFact.SellerRegion
		}
		effSellerName := fact.SellerName
		if effSellerName == nil || strings.TrimSpace(*effSellerName) == "" {
			effSellerName = displayFact.SellerName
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

		// 1b. 中文标题自动补齐（仅在现有 title_zh 为空且自动翻译成功时写入，绝不覆盖已有中文标题）
		if translatedTitleZh != "" {
			effTitleZh := fact.TitleZh
			if effTitleZh == nil || strings.TrimSpace(*effTitleZh) == "" {
				effTitleZh = displayFact.TitleZh
			}
			if effTitleZh == nil || strings.TrimSpace(*effTitleZh) == "" {
				v := translatedTitleZh
				fact.TitleZh = &v
				obsAt := obs.ObservedAt.UTC()
				fact.FieldProvenance["title_zh"] = FieldProvenanceEntry{
					Source:     "translate",
					SourceAsOf: &obsAt,
					ImportedAt: now,
				}
				changed = true
				filled = append(filled, ResearchAmazonFieldChange{
					Field:      "title_zh",
					Label:      "中文标题（自动翻译）",
					OldDisplay: "空",
					NewDisplay: v,
				})
			}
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
		if obs.ImageURL != nil && strings.TrimSpace(*obs.ImageURL) != "" &&
			(fact.ImageURL == nil || strings.TrimSpace(*fact.ImageURL) == "") {
			img := strings.TrimSpace(*obs.ImageURL)
			fact.ImageURL = &img
			changed = true
		}

		// 7. 卖家所属地（优先空值直填；已有值且不同时进入待确认差异）
		{
			cur := ""
			if effSellerRegion != nil {
				cur = strings.TrimSpace(*effSellerRegion)
			}
			hasNew := false
			newVal := ""
			if obs.SellerRegion != nil {
				if norm, ok := amazon.NormalizeSellerRegion(*obs.SellerRegion); ok {
					hasNew = true
					newVal = norm
				}
			}
			evalField("seller_region", "卖家所属地", cur == "", cur, cur, hasNew, newVal, newVal, "", "", func() {
				v := newVal
				fact.SellerRegion = &v
			})
		}
		// 卖家名空值静默补齐（不弹差异确认）
		if obs.SellerName != nil && strings.TrimSpace(*obs.SellerName) != "" &&
			(effSellerName == nil || strings.TrimSpace(*effSellerName) == "") {
			sn := strings.TrimSpace(*obs.SellerName)
			fact.SellerName = &sn
			changed = true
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

	warnings := append([]string(nil), obs.Warnings...)
	warnings = append(warnings, extraWarnings...)

	return &FetchResearchProductResult{
		Product:           finalFact,
		FilledFields:      filled,
		UnchangedFields:   unchanged,
		PendingDiffs:      pending,
		UnavailableFields: unavailable,
		ConfirmToken:      token,
		Warnings:          warnings,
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
	if out.SellerRegion == nil || strings.TrimSpace(*out.SellerRegion) == "" {
		out.SellerRegion = display.SellerRegion
	}
	if out.SellerName == nil || strings.TrimSpace(*out.SellerName) == "" {
		out.SellerName = display.SellerName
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
	case "seller_region":
		if f.SellerRegion == nil || strings.TrimSpace(*f.SellerRegion) == "" {
			return "", "空"
		}
		v := strings.TrimSpace(*f.SellerRegion)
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
	case "seller_region":
		if norm, ok := amazon.NormalizeSellerRegion(diff.IncomingValue); ok {
			f.SellerRegion = &norm
		}
	}
}
