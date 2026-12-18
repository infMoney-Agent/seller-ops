package infrastructure

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"seller-ops/backend/internal/domain/amazon"
	"seller-ops/backend/internal/domain/selection/screening"
	"seller-ops/backend/internal/model"
	"seller-ops/backend/internal/storage/gormrepo"
)

// GetProductASIN 查询初筛商品所属工作区 ID、商品主键与 ASIN。
func (s *GORMRepository) GetProductASIN(ctx context.Context, a domain.Identity, id string) (uint64, uint64, string, error) {
	wsID, err := s.resolveWorkspaceID(ctx, a)
	if err != nil {
		return 0, 0, "", translateErr(err)
	}
	itemID, err := parseUintID(id)
	if err != nil {
		return 0, 0, "", translateErr(err)
	}
	var item model.Product
	if err := s.gormStore.DB().WithContext(ctx).
		Select("id", "workspace_id", "asin").
		Scopes(gormrepo.ScreeningProductScope(wsID)).
		Where("id = ? AND deleted_at IS NULL", itemID).
		First(&item).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return 0, 0, "", domain.NotFound("商品不存在")
		}
		return 0, 0, "", translateErr(err)
	}
	return wsID, item.ID, strings.TrimSpace(item.ASIN), nil
}

// ApplyAmazonProductAutoFill 在短事务内比较采集结果与当前初筛商品，空值直接补齐并返回待确认差异。
func (s *GORMRepository) ApplyAmazonProductAutoFill(
	ctx context.Context,
	a domain.Identity,
	id string,
	obs amazon.ProductObservation,
	confirmSecret string,
) (*domain.FetchAmazonProductResult, error) {
	wsID, err := s.resolveWorkspaceID(ctx, a)
	if err != nil {
		return nil, translateErr(err)
	}
	itemID, err := parseUintID(id)
	if err != nil {
		return nil, translateErr(err)
	}

	var (
		filled      []domain.AmazonFieldChange
		unchanged   []string
		pending     []amazon.ConfirmFieldDiff
		unavailable []string
	)

	err = s.gormStore.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var item model.ScreeningItem
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Scopes(gormrepo.ScreeningJoined(wsID)).
			Where("products.id = ?", itemID).
			First(&item).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return domain.NotFound("商品不存在")
			}
			return err
		}

		updates := map[string]any{}
		source := decodeObject(item.SourceData)
		if source == nil {
			source = Object{}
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
				filled = append(filled, domain.AmazonFieldChange{
					Field:      field,
					Label:      label,
					OldDisplay: "空",
					NewDisplay: newDisp,
					RawText:    rawText,
				})
				return
			}
			if screeningFieldEqual(field, curVal, newVal) {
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

		// 1. 英文标题
		{
			cur := strings.TrimSpace(item.TitleEn)
			hasNew := obs.Title != nil && strings.TrimSpace(*obs.Title) != ""
			newVal := ""
			if hasNew {
				newVal = strings.TrimSpace(*obs.Title)
			}
			evalField("title_en", "英文标题", cur == "", cur, cur, hasNew, newVal, newVal, "", "页面未提供标题", func() {
				updates["title_en"] = newVal
				source["title"] = newVal
			})
		}

		// 1b. 中文标题自动补齐（仅在现有 title_zh 为空时写入，不覆盖已有中文标题）
		if strings.TrimSpace(item.TitleZh) == "" && obs.TitleZh != nil && strings.TrimSpace(*obs.TitleZh) != "" {
			zhVal := strings.TrimSpace(*obs.TitleZh)
			updates["title_zh"] = zhVal
			filled = append(filled, domain.AmazonFieldChange{
				Field:      "title_zh",
				Label:      "中文标题（自动翻译）",
				OldDisplay: "空",
				NewDisplay: zhVal,
			})
		}

		// 2. 品牌
		{
			cur := strings.TrimSpace(item.Brand)
			hasNew := obs.Brand != nil && strings.TrimSpace(*obs.Brand) != ""
			newVal := ""
			if hasNew {
				newVal = strings.TrimSpace(*obs.Brand)
			}
			evalField("brand", "品牌", cur == "", cur, cur, hasNew, newVal, newVal, "", "页面未提供品牌", func() {
				updates["brand"] = newVal
				source["brand"] = newVal
			})
		}

		// 3. 主图
		{
			cur := strings.TrimSpace(item.ImageURL)
			hasNew := obs.ImageURL != nil && strings.TrimSpace(*obs.ImageURL) != ""
			newVal := ""
			if hasNew {
				newVal = strings.TrimSpace(*obs.ImageURL)
			}
			evalField("image_url", "主图", cur == "", cur, cur, hasNew, newVal, newVal, "", "页面未提供主图", func() {
				updates["image_url"] = newVal
				source["image_url"] = newVal
			})
		}

		// 4. 售价（绝不写入 0）
		{
			curEmpty := item.LatestPrice <= 0
			curVal := fmt.Sprintf("%.2f", item.LatestPrice)
			curDisp := amazon.FormatPriceUSD(item.LatestPrice)
			hasNew := obs.Price != nil && *obs.Price > 0
			newVal, newDisp := "", ""
			if hasNew {
				newVal = fmt.Sprintf("%.2f", amazon.Round2(*obs.Price))
				newDisp = amazon.FormatPriceUSD(*obs.Price)
			}
			evalField("latest_price", "售价", curEmpty, curVal, curDisp, hasNew, newVal, newDisp, "", "页面未提供有效售价", func() {
				p := amazon.Round2(*obs.Price)
				updates["latest_price"] = p
				source["price_usd"] = newVal
				source["latest_price"] = p
			})
		}

		// 5. 评分
		{
			curEmpty := item.Rating <= 0
			curVal := fmt.Sprintf("%.2f", item.Rating)
			hasNew := obs.Rating != nil && *obs.Rating > 0 && *obs.Rating <= 5
			newVal := ""
			if hasNew {
				newVal = fmt.Sprintf("%.2f", amazon.Round2(*obs.Rating))
			}
			evalField("rating", "评分", curEmpty, curVal, curVal, hasNew, newVal, newVal, "", "页面未提供评分", func() {
				r := amazon.Round2(*obs.Rating)
				updates["rating"] = r
				source["rating"] = newVal
			})
		}

		// 6. 评论数（保留真实 0 评论语义：仅当评分和评论数均为 0 时视为空）
		{
			curEmpty := item.ReviewCount == 0 && item.Rating <= 0
			curVal := strconv.Itoa(item.ReviewCount)
			hasNew := obs.ReviewCount != nil && *obs.ReviewCount >= 0
			newVal := ""
			if hasNew {
				newVal = strconv.Itoa(*obs.ReviewCount)
			}
			evalField("review_count", "评论数", curEmpty, curVal, curVal, hasNew, newVal, newVal, "", "页面未提供评论数", func() {
				updates["review_count"] = *obs.ReviewCount
				source["review_count"] = *obs.ReviewCount
			})
		}

		// 7. 商品尺寸
		{
			cur := strings.TrimSpace(item.ItemDimensions)
			hasNew := obs.ItemDimensions != nil && strings.TrimSpace(*obs.ItemDimensions) != ""
			newVal := ""
			if hasNew {
				newVal = strings.TrimSpace(*obs.ItemDimensions)
			}
			evalField("item_dimensions", "商品尺寸", cur == "", cur, cur, hasNew, newVal, newVal, obs.ItemDimensionsRaw, "页面未提供商品尺寸", func() {
				updates["item_dimensions"] = newVal
				syncScreeningDimSource(source, "product", newVal, obs.ItemDimensionsRaw)
			})
		}

		// 8. 包装尺寸
		{
			cur := strings.TrimSpace(item.PackageDimensions)
			hasNew := obs.PackageDimensions != nil && strings.TrimSpace(*obs.PackageDimensions) != ""
			newVal := ""
			if hasNew {
				newVal = strings.TrimSpace(*obs.PackageDimensions)
			}
			evalField("package_dimensions", "包装尺寸", cur == "", cur, cur, hasNew, newVal, newVal, obs.PackageDimensionsRaw, "页面未提供包装尺寸", func() {
				updates["package_dimensions"] = newVal
				syncScreeningDimSource(source, "package", newVal, obs.PackageDimensionsRaw)
			})
		}

		// 9. 商品净重（绝不与包装毛重混用）
		{
			curEmpty := item.NetWeightGrams <= 0
			curVal := fmt.Sprintf("%.2f", item.NetWeightGrams)
			curDisp := fmt.Sprintf("%.2f g", item.NetWeightGrams)
			hasNew := obs.NetWeightGrams != nil && *obs.NetWeightGrams > 0
			newVal, newDisp := "", ""
			if hasNew {
				newVal = fmt.Sprintf("%.2f", amazon.Round2(*obs.NetWeightGrams))
				newDisp = fmt.Sprintf("%.2f g", amazon.Round2(*obs.NetWeightGrams))
			}
			evalField("net_weight_grams", "商品净重", curEmpty, curVal, curDisp, hasNew, newVal, newDisp, obs.NetWeightRaw, "页面未明确标注商品净重", func() {
				w := amazon.Round2(*obs.NetWeightGrams)
				updates["net_weight_grams"] = w
				source["weight_g"] = w
			})
		}

		// 10. 包装毛重
		{
			curEmpty := item.GrossWeightGrams <= 0
			curVal := fmt.Sprintf("%.2f", item.GrossWeightGrams)
			curDisp := fmt.Sprintf("%.2f g", item.GrossWeightGrams)
			hasNew := obs.GrossWeightGrams != nil && *obs.GrossWeightGrams > 0
			newVal, newDisp := "", ""
			if hasNew {
				newVal = fmt.Sprintf("%.2f", amazon.Round2(*obs.GrossWeightGrams))
				newDisp = fmt.Sprintf("%.2f g", amazon.Round2(*obs.GrossWeightGrams))
			}
			evalField("gross_weight_grams", "包装毛重", curEmpty, curVal, curDisp, hasNew, newVal, newDisp, obs.GrossWeightRaw, "页面未明确标注包装毛重", func() {
				w := amazon.Round2(*obs.GrossWeightGrams)
				updates["gross_weight_grams"] = w
				source["package_weight_g"] = w
			})
		}

		// 11. 上架日期
		{
			cur := strings.TrimSpace(item.ListingPeriod)
			hasNew := obs.LaunchDate != nil && strings.TrimSpace(*obs.LaunchDate) != ""
			newVal := ""
			if hasNew {
				newVal = strings.TrimSpace(*obs.LaunchDate)
			}
			evalField("listing_date", "上架日期", cur == "", cur, cur, hasNew, newVal, newVal, obs.LaunchDateRaw, "页面未提供上架日期", func() {
				updates["listing_period"] = newVal
				source["listing_date"] = newVal
			})
		}

		if len(updates) > 0 {
			source["amazon_last_source"] = obs.Source
			source["amazon_observed_at"] = obs.ObservedAt.UTC().Format(time.RFC3339)
			updates["source_data"] = datatypes.JSON(encoded(source))
			if err := tx.Model(&model.Product{}).
				Scopes(gormrepo.ScreeningProductScope(wsID)).
				Where("id = ? AND deleted_at IS NULL", itemID).
				Updates(updates).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, translateErr(err)
	}

	var token string
	if len(pending) > 0 {
		signed, err := amazon.SignConfirmToken(confirmSecret, amazon.ConfirmTokenPayload{
			TargetType:     amazon.ConfirmTargetScreeningItem,
			WorkspaceID:    wsID,
			Marketplace:    "US",
			TargetID:       itemID,
			ASIN:           obs.ASIN,
			Source:         obs.Source,
			ObservedAtUnix: obs.ObservedAt.UTC().Unix(),
			ExpiresAtUnix:  time.Now().UTC().Add(amazon.DefaultConfirmTokenTTL).Unix(),
			FieldDiffs:     pending,
		})
		if err != nil {
			return nil, domain.InternalFailure(err.Error())
		}
		token = signed
	}

	prodAny, err := s.GetProduct(ctx, a, id)
	if err != nil {
		return nil, err
	}
	prodObj, _ := prodAny.(Object)

	return &domain.FetchAmazonProductResult{
		Product:           prodObj,
		FilledFields:      filled,
		UnchangedFields:   unchanged,
		PendingDiffs:      pending,
		UnavailableFields: unavailable,
		ConfirmToken:      token,
		Warnings:          obs.Warnings,
		Source:            obs.Source,
		ObservedAt:        obs.ObservedAt.UTC().Format(time.RFC3339),
	}, nil
}

// ConfirmAmazonProductDiffs 校验签名确认令牌并在短事务内核对旧值后写入用户选中的初筛字段。
func (s *GORMRepository) ConfirmAmazonProductDiffs(
	ctx context.Context,
	a domain.Identity,
	id, confirmToken string,
	selectedFields []string,
	confirmSecret string,
) (*domain.ConfirmAmazonProductResult, error) {
	wsID, err := s.resolveWorkspaceID(ctx, a)
	if err != nil {
		return nil, translateErr(err)
	}
	itemID, err := parseUintID(id)
	if err != nil {
		return nil, translateErr(err)
	}

	payload, err := amazon.VerifyConfirmToken(confirmSecret, confirmToken, time.Now().UTC(), amazon.ConfirmTargetScreeningItem, wsID, itemID)
	if err != nil {
		return nil, domain.Invalid(err.Error())
	}

	diffByField := make(map[string]amazon.ConfirmFieldDiff, len(payload.FieldDiffs))
	for _, d := range payload.FieldDiffs {
		diffByField[d.Field] = d
	}

	selectedSet := make(map[string]bool)
	orderedSelected := make([]string, 0, len(selectedFields))
	for _, f := range selectedFields {
		f = strings.TrimSpace(f)
		if f == "" || selectedSet[f] {
			continue
		}
		if _, ok := diffByField[f]; !ok {
			return nil, domain.Invalid(fmt.Sprintf("字段 %s 不在本次待确认差异白名单中", f))
		}
		selectedSet[f] = true
		orderedSelected = append(orderedSelected, f)
	}
	if len(orderedSelected) == 0 {
		return nil, domain.Invalid("请至少选择一个有效字段")
	}

	var (
		applied []domain.AmazonFieldChange
		skipped []string
		stale   []amazon.ConfirmFieldDiff
	)

	err = s.gormStore.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var item model.ScreeningItem
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Scopes(gormrepo.ScreeningJoined(wsID)).
			Where("products.id = ?", itemID).
			First(&item).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return domain.NotFound("商品不存在")
			}
			return err
		}

		// 第一阶段：核对每个选中字段的当前值，防止并发覆盖
		toApply := make([]amazon.ConfirmFieldDiff, 0, len(orderedSelected))
		for _, field := range orderedSelected {
			diff := diffByField[field]
			curVal, curDisp := currentScreeningFieldValue(item, field)
			if screeningFieldEqual(field, curVal, diff.IncomingValue) {
				skipped = append(skipped, field)
				continue
			}
			if !screeningFieldEqual(field, curVal, diff.CurrentValue) {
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

		// 若有任意选中字段发生并发变更，本次不写入，返回最新差异重新确认
		if len(stale) > 0 {
			return nil
		}

		if len(toApply) == 0 {
			return nil
		}

		updates := map[string]any{}
		source := decodeObject(item.SourceData)
		if source == nil {
			source = Object{}
		}
		for _, diff := range toApply {
			applyScreeningFieldUpdate(updates, source, diff)
			applied = append(applied, domain.AmazonFieldChange{
				Field:      diff.Field,
				Label:      diff.Label,
				OldDisplay: diff.CurrentDisplay,
				NewDisplay: diff.IncomingDisplay,
				RawText:    diff.IncomingRaw,
			})
		}
		source["amazon_last_source"] = payload.Source
		source["amazon_observed_at"] = time.Unix(payload.ObservedAtUnix, 0).UTC().Format(time.RFC3339)
		updates["source_data"] = datatypes.JSON(encoded(source))

		return tx.Model(&model.Product{}).
			Scopes(gormrepo.ScreeningProductScope(wsID)).
			Where("id = ? AND deleted_at IS NULL", itemID).
			Updates(updates).Error
	})
	if err != nil {
		return nil, translateErr(err)
	}

	var nextToken string
	if len(stale) > 0 {
		signed, err := amazon.SignConfirmToken(confirmSecret, amazon.ConfirmTokenPayload{
			TargetType:     amazon.ConfirmTargetScreeningItem,
			WorkspaceID:    wsID,
			Marketplace:    payload.Marketplace,
			TargetID:       itemID,
			ASIN:           payload.ASIN,
			Source:         payload.Source,
			ObservedAtUnix: payload.ObservedAtUnix,
			ExpiresAtUnix:  time.Now().UTC().Add(amazon.DefaultConfirmTokenTTL).Unix(),
			FieldDiffs:     stale,
		})
		if err != nil {
			return nil, domain.InternalFailure(err.Error())
		}
		nextToken = signed
	}

	prodAny, err := s.GetProduct(ctx, a, id)
	if err != nil {
		return nil, err
	}
	prodObj, _ := prodAny.(Object)

	return &domain.ConfirmAmazonProductResult{
		Product:          prodObj,
		AppliedFields:    applied,
		SkippedFields:    skipped,
		StaleDiffs:       stale,
		NextConfirmToken: nextToken,
		Conflict:         len(stale) > 0,
	}, nil
}

// currentScreeningFieldValue 读取初筛商品指定字段的当前规范化值与展示文本。
func currentScreeningFieldValue(item model.ScreeningItem, field string) (string, string) {
	switch field {
	case "title_en":
		v := strings.TrimSpace(item.TitleEn)
		return v, v
	case "brand":
		v := strings.TrimSpace(item.Brand)
		return v, v
	case "image_url":
		v := strings.TrimSpace(item.ImageURL)
		return v, v
	case "latest_price":
		return fmt.Sprintf("%.2f", item.LatestPrice), amazon.FormatPriceUSD(item.LatestPrice)
	case "rating":
		v := fmt.Sprintf("%.2f", item.Rating)
		return v, v
	case "review_count":
		v := strconv.Itoa(item.ReviewCount)
		return v, v
	case "item_dimensions":
		v := strings.TrimSpace(item.ItemDimensions)
		return v, v
	case "package_dimensions":
		v := strings.TrimSpace(item.PackageDimensions)
		return v, v
	case "net_weight_grams":
		return fmt.Sprintf("%.2f", item.NetWeightGrams), fmt.Sprintf("%.2f g", item.NetWeightGrams)
	case "gross_weight_grams":
		return fmt.Sprintf("%.2f", item.GrossWeightGrams), fmt.Sprintf("%.2f g", item.GrossWeightGrams)
	case "listing_date":
		v := strings.TrimSpace(item.ListingPeriod)
		return v, v
	default:
		return "", ""
	}
}

// screeningFieldEqual 按字段业务语义判断两个值是否相等。
func screeningFieldEqual(field, a, b string) bool {
	switch field {
	case "latest_price", "rating", "net_weight_grams", "gross_weight_grams":
		fa, err1 := strconv.ParseFloat(strings.TrimSpace(a), 64)
		fb, err2 := strconv.ParseFloat(strings.TrimSpace(b), 64)
		if err1 != nil || err2 != nil {
			return strings.TrimSpace(a) == strings.TrimSpace(b)
		}
		return amazon.EqualFloat2(fa, fb)
	case "item_dimensions", "package_dimensions":
		return amazon.NormalizeDimensionForCompare(a) == amazon.NormalizeDimensionForCompare(b)
	default:
		return strings.TrimSpace(a) == strings.TrimSpace(b)
	}
}

// applyScreeningFieldUpdate 将确认通过的字段同时写入数据库更新映射和 SourceData 投影。
func applyScreeningFieldUpdate(updates map[string]any, source Object, diff amazon.ConfirmFieldDiff) {
	switch diff.Field {
	case "title_en":
		updates["title_en"] = diff.IncomingValue
		source["title"] = diff.IncomingValue
	case "brand":
		updates["brand"] = diff.IncomingValue
		source["brand"] = diff.IncomingValue
	case "image_url":
		updates["image_url"] = diff.IncomingValue
		source["image_url"] = diff.IncomingValue
	case "latest_price":
		if p, err := strconv.ParseFloat(diff.IncomingValue, 64); err == nil && p > 0 {
			p = amazon.Round2(p)
			updates["latest_price"] = p
			source["price_usd"] = fmt.Sprintf("%.2f", p)
			source["latest_price"] = p
		}
	case "rating":
		if r, err := strconv.ParseFloat(diff.IncomingValue, 64); err == nil && r > 0 {
			r = amazon.Round2(r)
			updates["rating"] = r
			source["rating"] = fmt.Sprintf("%.2f", r)
		}
	case "review_count":
		if c, err := strconv.Atoi(diff.IncomingValue); err == nil && c >= 0 {
			updates["review_count"] = c
			source["review_count"] = c
		}
	case "item_dimensions":
		updates["item_dimensions"] = diff.IncomingValue
		syncScreeningDimSource(source, "product", diff.IncomingValue, diff.IncomingRaw)
	case "package_dimensions":
		updates["package_dimensions"] = diff.IncomingValue
		syncScreeningDimSource(source, "package", diff.IncomingValue, diff.IncomingRaw)
	case "net_weight_grams":
		if w, err := strconv.ParseFloat(diff.IncomingValue, 64); err == nil && w > 0 {
			w = amazon.Round2(w)
			updates["net_weight_grams"] = w
			source["weight_g"] = w
		}
	case "gross_weight_grams":
		if w, err := strconv.ParseFloat(diff.IncomingValue, 64); err == nil && w > 0 {
			w = amazon.Round2(w)
			updates["gross_weight_grams"] = w
			source["package_weight_g"] = w
		}
	case "listing_date":
		updates["listing_period"] = diff.IncomingValue
		source["listing_date"] = diff.IncomingValue
	}
}

// syncScreeningDimSource 同步写入尺寸规范值、原文及三边厘米数值到 SourceData，保留其他无关字段。
func syncScreeningDimSource(source Object, prefix, normalized, rawText string) {
	source[prefix+"_dimensions"] = normalized
	if rawText != "" {
		source[prefix+"_dimensions_original"] = rawText
	}
	parts := strings.Split(strings.TrimSuffix(strings.TrimSpace(normalized), " cm"), " x ")
	if len(parts) == 3 {
		if l, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64); err == nil && l > 0 {
			source[prefix+"_length_cm"] = amazon.Round2(l)
		}
		if w, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64); err == nil && w > 0 {
			source[prefix+"_width_cm"] = amazon.Round2(w)
		}
		if h, err := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64); err == nil && h > 0 {
			source[prefix+"_height_cm"] = amazon.Round2(h)
		}
	}
}
