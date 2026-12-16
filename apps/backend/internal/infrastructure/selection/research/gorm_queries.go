package infrastructure

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"seller-ops/backend/internal/application/selection/research"
	"seller-ops/backend/internal/domain/selection/research"
	"seller-ops/backend/internal/model"
)

// decodeProvenance 解码溯源。
func decodeProvenance(raw datatypes.JSON) application.FieldProvenanceMap {
	out := application.FieldProvenanceMap{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

// encodeProvenance 编码溯源。
func encodeProvenance(m application.FieldProvenanceMap) datatypes.JSON {
	if m == nil {
		return datatypes.JSON([]byte("{}"))
	}
	b, err := json.Marshal(m)
	if err != nil {
		return datatypes.JSON([]byte("{}"))
	}
	return datatypes.JSON(b)
}

// ---------------------------------------------------------------------------
// Fact Repo (Products & Product Monthly Metrics)
// ---------------------------------------------------------------------------

type gormFactRepo struct {
	db *gorm.DB
}

// EnsureProductPlaceholder 幂等确保商品占位调研事实（已存在初筛行时仅补齐调研列，不触碰初筛列与 products.updated_at）。
func (r *gormFactRepo) EnsureProductPlaceholder(ctx context.Context, wsID uint64, marketplace, currency, asin string, now time.Time) error {
	src := "manual_link"
	curr := currency
	row := model.Product{
		WorkspaceID:       wsID,
		Marketplace:       marketplace,
		ASIN:              asin,
		InScreening:       false,
		HasResearchFact:   true,
		Currency:          currency,
		ResearchCurrency:  &curr,
		FactSource:        &src,
		FactRevision:      1,
		FieldProvenance:   datatypes.JSON([]byte("{}")),
		ResearchCreatedAt: &now,
		ResearchUpdatedAt: &now,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "workspace_id"}, {Name: "marketplace"}, {Name: "asin"}},
		DoNothing: true,
	}).Create(&row).Error; err != nil {
		return translateErr(err)
	}
	// 若行已存在（如初筛行或软删行）且尚未启用调研事实，则通过 UpdateColumns 初始化调研列，不污染 products.updated_at
	err := r.db.WithContext(ctx).Unscoped().
		Model(&model.Product{}).
		Where("workspace_id = ? AND marketplace = ? AND asin = ? AND has_research_fact = ?", wsID, marketplace, asin, false).
		UpdateColumns(map[string]any{
			"deleted_at":          nil,
			"has_research_fact":   true,
			"research_currency":   curr,
			"fact_source":         src,
			"fact_revision":       uint64(1),
			"field_provenance":    datatypes.JSON([]byte("{}")),
			"research_created_at": now,
			"research_updated_at": now,
		}).Error
	return translateErr(err)
}

// RemoveProductFromLibrary 仅取消商品库收录，保留商品资料、评估及调研历史。
// 调用方使用与竞品移除相同的 UnitOfWork 事务，两个集合标记同步更新。
func (r *gormFactRepo) RemoveProductFromLibrary(ctx context.Context, wsID uint64, marketplace, asin string, now time.Time) error {
	for _, row := range []any{&model.Product{}, &model.ProductEvaluation{}} {
		if err := r.db.WithContext(ctx).Model(row).
			Where("workspace_id = ? AND marketplace = ? AND asin = ?", wsID, marketplace, asin).
			Updates(map[string]any{"in_screening": false, "updated_at": now}).Error; err != nil {
			return translateErr(err)
		}
	}
	return nil
}

// toProductFact 将统一 products 表中的调研事实列转换为应用层 ProductFact。
func toProductFact(m model.Product) application.ProductFact {
	currency := m.Currency
	if m.ResearchCurrency != nil && *m.ResearchCurrency != "" {
		currency = *m.ResearchCurrency
	}
	src := ""
	if m.FactSource != nil {
		src = *m.FactSource
	}
	updatedAt := m.UpdatedAt
	if m.ResearchUpdatedAt != nil {
		updatedAt = *m.ResearchUpdatedAt
	}
	rev := m.FactRevision
	if rev == 0 {
		rev = 1
	}
	var titleZhPtr, titleEnPtr, imageURLPtr *string
	if tz := strings.TrimSpace(m.TitleZh); tz != "" {
		titleZhPtr = &tz
	}
	if te := strings.TrimSpace(m.TitleEn); te != "" {
		titleEnPtr = &te
	}
	if img := strings.TrimSpace(m.ImageURL); img != "" {
		imageURLPtr = &img
	}
	return application.ProductFact{
		ID:               m.ID,
		WorkspaceID:      m.WorkspaceID,
		Marketplace:      m.Marketplace,
		ASIN:             m.ASIN,
		ParentASIN:       m.ResearchParentASIN,
		Title:            m.ResearchTitle,
		TitleZh:          titleZhPtr,
		TitleEn:          titleEnPtr,
		ImageURL:         imageURLPtr,
		Currency:         currency,
		PriceMinor:       m.PriceMinor,
		PriceAsOf:        m.PriceAsOf,
		Fulfillment:      m.Fulfillment,
		LaunchDate:       m.LaunchDate,
		RatingHundredths: m.RatingHundredths,
		ReviewCount:      m.ResearchReviewCount,
		Source:           src,
		SourceAsOf:       m.FactSourceAsOf,
		ImportBatchID:    m.FactImportBatchID,
		Revision:         rev,
		FieldProvenance:  decodeProvenance(m.FieldProvenance),
		UpdatedAt:        updatedAt,
	}
}

// GetProductsByASINs 获取商品事实数据（保留调研列优先、仅 US 初筛列只读补缺语义，不互相覆盖）。
func (r *gormFactRepo) GetProductsByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string) (map[string]application.ProductFact, error) {
	out := make(map[string]application.ProductFact, len(asins))
	for _, chunk := range chunkStrings(asins, batchChunkSize) {
		var rows []model.Product
		if err := r.db.WithContext(ctx).
			Where("workspace_id = ? AND marketplace = ? AND asin IN ? AND deleted_at IS NULL", wsID, marketplace, chunk).
			Find(&rows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, m := range rows {
			hasScreeningFallback := marketplace == "US" && m.InScreening
			if !m.HasResearchFact && !hasScreeningFallback {
				continue
			}
			var pf application.ProductFact
			if m.HasResearchFact {
				pf = toProductFact(m)
			} else {
				pf = application.ProductFact{
					WorkspaceID: wsID,
					Marketplace: marketplace,
					ASIN:        m.ASIN,
					Currency:    "USD",
					Source:      "screening",
					UpdatedAt:   m.UpdatedAt,
				}
			}
			// 只读复用 US 初筛基础信息（仅补齐调研事实中未填写的字段，绝不覆盖已导入的调研数据）
			if hasScreeningFallback {
				if pf.TitleZh == nil || strings.TrimSpace(*pf.TitleZh) == "" {
					if tz := strings.TrimSpace(m.TitleZh); tz != "" {
						pf.TitleZh = &tz
					}
				}
				if pf.TitleEn == nil || strings.TrimSpace(*pf.TitleEn) == "" {
					if te := strings.TrimSpace(m.TitleEn); te != "" {
						pf.TitleEn = &te
					}
				}
				if pf.Title == nil || strings.TrimSpace(*pf.Title) == "" {
					title := strings.TrimSpace(m.TitleZh)
					if title == "" {
						title = strings.TrimSpace(m.TitleEn)
					}
					if title != "" {
						pf.Title = &title
					}
				}
				if (pf.ImageURL == nil || strings.TrimSpace(*pf.ImageURL) == "") && strings.TrimSpace(m.ImageURL) != "" {
					img := strings.TrimSpace(m.ImageURL)
					pf.ImageURL = &img
				}
				if (pf.ParentASIN == nil || strings.TrimSpace(*pf.ParentASIN) == "") && strings.TrimSpace(m.ParentASIN) != "" {
					pa := strings.TrimSpace(m.ParentASIN)
					pf.ParentASIN = &pa
				}
				if pf.PriceMinor == nil && m.LatestPrice > 0 {
					if minor, ok := decimalFloatToMinor(m.LatestPrice); ok && minor > 0 {
						pf.PriceMinor = &minor
						if pf.PriceAsOf == nil {
							ts := m.UpdatedAt.UTC()
							pf.PriceAsOf = &ts
						}
					}
				}
				if pf.RatingHundredths == nil && m.Rating > 0 {
					if minor, ok := decimalFloatToMinor(m.Rating); ok && minor > 0 {
						rh := int16(minor)
						pf.RatingHundredths = &rh
					}
				}
				if pf.ReviewCount == nil && m.ReviewCount > 0 {
					rc := int64(m.ReviewCount)
					pf.ReviewCount = &rc
				}
				if pf.LaunchDate == nil && strings.TrimSpace(m.ListingPeriod) != "" {
					if parsed, ok := parseFlexibleLaunchDate(m.ListingPeriod); ok {
						pf.LaunchDate = &parsed
					}
				}
			}
			out[m.ASIN] = pf
		}
	}
	return out, nil
}

// ListSiblingASINs 查找与 targetASIN 属于同一父 ASIN 的其他子体 ASIN（合并 US 初筛父体与调研父体）。
func (r *gormFactRepo) ListSiblingASINs(ctx context.Context, wsID uint64, marketplace, targetASIN string) ([]string, error) {
	var parentASIN string
	var target model.Product
	if err := r.db.WithContext(ctx).
		Select("has_research_fact", "research_parent_asin", "in_screening", "parent_asin").
		Where("workspace_id = ? AND marketplace = ? AND asin = ? AND deleted_at IS NULL", wsID, marketplace, targetASIN).
		First(&target).Error; err == nil {
		if target.HasResearchFact && target.ResearchParentASIN != nil && strings.TrimSpace(*target.ResearchParentASIN) != "" {
			parentASIN = strings.TrimSpace(*target.ResearchParentASIN)
		} else if marketplace == "US" && target.InScreening && strings.TrimSpace(target.ParentASIN) != "" {
			parentASIN = strings.TrimSpace(target.ParentASIN)
		}
	}
	if parentASIN == "" {
		return nil, nil
	}

	seen := map[string]bool{targetASIN: true}
	var out []string
	add := func(asin string) {
		a := strings.ToUpper(strings.TrimSpace(asin))
		if a == "" || seen[a] {
			return
		}
		if _, err := domain.NormalizeASIN(a); err != nil {
			return
		}
		seen[a] = true
		out = append(out, a)
	}

	var rows []model.Product
	q := r.db.WithContext(ctx).
		Select("asin").
		Where("workspace_id = ? AND marketplace = ? AND asin <> ? AND deleted_at IS NULL", wsID, marketplace, targetASIN)
	if marketplace == "US" {
		q = q.Where("((has_research_fact = ? AND research_parent_asin = ?) OR (in_screening = ? AND parent_asin = ?))", true, parentASIN, true, parentASIN)
	} else {
		q = q.Where("has_research_fact = ? AND research_parent_asin = ?", true, parentASIN)
	}
	if err := q.Order("asin ASC").Limit(domain.MaxCompetitorsPerResearch).Find(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	for _, p := range rows {
		add(p.ASIN)
	}
	if len(out) > domain.MaxCompetitorsPerResearch {
		out = out[:domain.MaxCompetitorsPerResearch]
	}
	return out, nil
}

// parseFlexibleLaunchDate 解析flexiblelaunch日期。
func parseFlexibleLaunchDate(raw string) (time.Time, bool) {
	v := strings.TrimSpace(raw)
	if v == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{"2006-01-02", "2006/01/02", "2006-01", "2006/01"} {
		if t, err := time.Parse(layout, v); err == nil {
			return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), true
		}
	}
	if len(v) >= 10 {
		if t, err := time.Parse("2006-01-02", v[:10]); err == nil {
			return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), true
		}
	}
	return time.Time{}, false
}

// LockProductsByASINs 加锁查询已有调研事实的商品行（has_research_fact = true）。
func (r *gormFactRepo) LockProductsByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string) (map[string]application.ProductFact, error) {
	out := make(map[string]application.ProductFact, len(asins))
	for _, chunk := range chunkStrings(asins, batchChunkSize) {
		var rows []model.Product
		if err := r.db.WithContext(ctx).
			Where("workspace_id = ? AND marketplace = ? AND asin IN ? AND has_research_fact = ? AND deleted_at IS NULL", wsID, marketplace, chunk, true).
			Order("asin ASC").
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Find(&rows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, m := range rows {
			out[m.ASIN] = toProductFact(m)
		}
	}
	return out, nil
}

// SaveProductFact 保存商品调研事实数据（严禁污染初筛客观列与 products.updated_at）。
func (r *gormFactRepo) SaveProductFact(ctx context.Context, wsID uint64, marketplace string, fact application.ProductFact, isNew bool) error {
	curr := fact.Currency
	src := fact.Source
	ts := fact.UpdatedAt
	if isNew {
		var existing model.Product
		findErr := r.db.WithContext(ctx).Unscoped().
			Where("workspace_id = ? AND marketplace = ? AND asin = ?", wsID, marketplace, fact.ASIN).
			First(&existing).Error
		if errors.Is(findErr, gorm.ErrRecordNotFound) {
			titleZh := ""
			if fact.TitleZh != nil {
				titleZh = strings.TrimSpace(*fact.TitleZh)
			}
			titleEn := ""
			if fact.TitleEn != nil {
				titleEn = strings.TrimSpace(*fact.TitleEn)
			}
			imageURL := ""
			if fact.ImageURL != nil {
				imageURL = strings.TrimSpace(*fact.ImageURL)
			}
			row := model.Product{
				WorkspaceID:         wsID,
				Marketplace:         marketplace,
				ASIN:                fact.ASIN,
				InScreening:         false,
				HasResearchFact:     true,
				TitleZh:             titleZh,
				TitleEn:             titleEn,
				ImageURL:            imageURL,
				Currency:            fact.Currency,
				ResearchParentASIN:  fact.ParentASIN,
				ResearchTitle:       fact.Title,
				ResearchCurrency:    &curr,
				PriceMinor:          fact.PriceMinor,
				PriceAsOf:           fact.PriceAsOf,
				Fulfillment:         fact.Fulfillment,
				LaunchDate:          fact.LaunchDate,
				RatingHundredths:    fact.RatingHundredths,
				ResearchReviewCount: fact.ReviewCount,
				FactSource:          &src,
				FactSourceAsOf:      fact.SourceAsOf,
				FactImportBatchID:   fact.ImportBatchID,
				FactRevision:        1,
				FieldProvenance:     encodeProvenance(fact.FieldProvenance),
				ResearchCreatedAt:   &ts,
				ResearchUpdatedAt:   &ts,
				CreatedAt:           ts,
				UpdatedAt:           ts,
			}
			return translateErr(r.db.WithContext(ctx).Create(&row).Error)
		}
		if findErr != nil {
			return translateErr(findErr)
		}
		if existing.HasResearchFact && !existing.DeletedAt.Valid {
			return domain.Aborted(domain.ReasonPreviewStale, "商品资料已被并发修改，请重新预览", nil)
		}
		// 复用已有初筛行或软删行：仅通过 UpdateColumns 写入调研事实列，不触碰初筛中文标题与 products.updated_at
		cols := map[string]any{
			"deleted_at":            nil,
			"has_research_fact":     true,
			"research_parent_asin":  fact.ParentASIN,
			"research_title":        fact.Title,
			"research_currency":     curr,
			"price_minor":           fact.PriceMinor,
			"price_as_of":           fact.PriceAsOf,
			"fulfillment":           fact.Fulfillment,
			"launch_date":           fact.LaunchDate,
			"rating_hundredths":     fact.RatingHundredths,
			"research_review_count": fact.ReviewCount,
			"fact_source":           src,
			"fact_source_as_of":     fact.SourceAsOf,
			"fact_import_batch_id":  fact.ImportBatchID,
			"fact_revision":         uint64(1),
			"field_provenance":      encodeProvenance(fact.FieldProvenance),
			"research_created_at":   ts,
			"research_updated_at":   ts,
		}
		if fact.TitleEn != nil && strings.TrimSpace(*fact.TitleEn) != "" {
			cols["title_en"] = strings.TrimSpace(*fact.TitleEn)
		}
		if strings.TrimSpace(existing.TitleZh) == "" && fact.TitleZh != nil && strings.TrimSpace(*fact.TitleZh) != "" {
			cols["title_zh"] = strings.TrimSpace(*fact.TitleZh)
		}
		if strings.TrimSpace(existing.ImageURL) == "" && fact.ImageURL != nil && strings.TrimSpace(*fact.ImageURL) != "" {
			cols["image_url"] = strings.TrimSpace(*fact.ImageURL)
		}
		return translateErr(r.db.WithContext(ctx).Unscoped().
			Model(&model.Product{}).
			Where("id = ?", existing.ID).
			UpdateColumns(cols).Error)
	}

	updateCols := map[string]any{
		"research_parent_asin":  fact.ParentASIN,
		"research_title":        fact.Title,
		"research_currency":     curr,
		"price_minor":           fact.PriceMinor,
		"price_as_of":           fact.PriceAsOf,
		"fulfillment":           fact.Fulfillment,
		"launch_date":           fact.LaunchDate,
		"rating_hundredths":     fact.RatingHundredths,
		"research_review_count": fact.ReviewCount,
		"fact_source":           src,
		"fact_source_as_of":     fact.SourceAsOf,
		"fact_import_batch_id":  fact.ImportBatchID,
		"fact_revision":         fact.Revision,
		"field_provenance":      encodeProvenance(fact.FieldProvenance),
		"research_updated_at":   ts,
	}
	if fact.TitleEn != nil && strings.TrimSpace(*fact.TitleEn) != "" {
		updateCols["title_en"] = strings.TrimSpace(*fact.TitleEn)
	}
	if fact.TitleZh != nil && strings.TrimSpace(*fact.TitleZh) != "" {
		updateCols["title_zh"] = gorm.Expr("CASE WHEN TRIM(title_zh) = '' THEN ? ELSE title_zh END", strings.TrimSpace(*fact.TitleZh))
	}
	if fact.ImageURL != nil && strings.TrimSpace(*fact.ImageURL) != "" {
		updateCols["image_url"] = gorm.Expr("CASE WHEN TRIM(image_url) = '' THEN ? ELSE image_url END", strings.TrimSpace(*fact.ImageURL))
	}
	res := r.db.WithContext(ctx).
		Model(&model.Product{}).
		Where("workspace_id = ? AND marketplace = ? AND asin = ? AND has_research_fact = ? AND fact_revision = ?", wsID, marketplace, fact.ASIN, true, fact.Revision-1).
		UpdateColumns(updateCols)
	if res.Error != nil {
		return translateErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.Aborted(domain.ReasonPreviewStale, "商品资料已被并发修改，请重新预览", nil)
	}
	return nil
}

// Listing and child observations must stay separate when importing. A parent
// observation must never overwrite a separately observed child quantity.
// listingMonthlyToSalesPtr 读取父体月度销量，避免混用子体观测。
func listingMonthlyToSalesPtr(m model.ProductMonthlyMetric) *int64 {
	v := int64(m.MonthlySales)
	return &v
}

// childMonthlyToSalesPtr 读取独立保存的子体精确销量，缺失值保持为空。
func childMonthlyToSalesPtr(m model.ProductMonthlyMetric) *int64 {
	if m.ChildSales == nil {
		return nil
	}
	v := int64(*m.ChildSales)
	return &v
}

// screeningMonthlyToSalesPtr 在基础设施层处理初筛月度时序转换为销量ptr。
func screeningMonthlyToSalesPtr(m model.ProductMonthlyMetric) *int64 {
	if m.ChildSales != nil {
		v := int64(*m.ChildSales)
		return &v
	}
	if m.Source == "" || m.Source == "screening" {
		v := int64(m.MonthlySales)
		return &v
	}
	return nil
}

// screeningMonthlyToPricePtr 在基础设施层处理初筛月度时序转换为价格ptr。
func screeningMonthlyToPricePtr(m model.ProductMonthlyMetric) *int64 {
	if m.SellingPrice <= 0 {
		return nil
	}
	if minor, ok := decimalFloatToMinor(m.SellingPrice); ok && minor > 0 {
		return &minor
	}
	return nil
}

// screeningMonthlyToBSRPtr 在基础设施层处理初筛月度时序转换为BSRptr。
func screeningMonthlyToBSRPtr(m model.ProductMonthlyMetric) *int64 {
	if m.BSRRank == nil || *m.BSRRank <= 0 {
		return nil
	}
	v := int64(*m.BSRRank)
	return &v
}

// ListProductMonthlyByASINs 查询列表：商品月度时序按asins。
func (r *gormFactRepo) ListProductMonthlyByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string, sinceMonth, endMonth time.Time) (map[string][]domain.MonthlyObservation, error) {
	out := make(map[string][]domain.MonthlyObservation, len(asins))
	if len(asins) == 0 {
		return out, nil
	}
	sinceStr := sinceMonth.Format("2006-01")
	endStr := endMonth.Format("2006-01")
	for _, chunk := range chunkStrings(asins, batchChunkSize) {
		var rows []model.ProductMonthlyMetric
		if err := r.db.WithContext(ctx).
			Where("workspace_id = ? AND marketplace = ? AND asin IN ? AND stat_month >= ? AND stat_month <= ? AND deleted_at IS NULL", wsID, marketplace, chunk, sinceStr, endStr).
			Order("stat_month ASC").
			Find(&rows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, m := range rows {
			monthTime, _, err := domain.ParseStatMonth(m.StatMonth)
			if err != nil {
				continue
			}
			imp := m.UpdatedAt
			src := m.Source
			if src == "" {
				src = "screening"
			}
			out[m.ASIN] = append(out[m.ASIN], domain.MonthlyObservation{
				StatMonth:           monthTime,
				MonthlySales:        childMonthlyToSalesPtr(m),
				SalesLowerBound:     m.ChildSales != nil && m.ChildSalesIsLowerBound,
				RevenueLowerBound:   m.ChildRevenueMinor != nil && m.ChildRevenueIsLowerBound,
				MonthlyRevenueMinor: m.ChildRevenueMinor,
				AvgPriceMinor:       screeningMonthlyToPricePtr(m),
				BSRRank:             screeningMonthlyToBSRPtr(m),
				BSRCategory:         m.BSRCategory,
				Source:              src,
				SourceAsOf:          m.SourceAsOf,
				ImportedAt:          &imp,
			})
		}
	}
	return out, nil
}

// LockProductMonthly 加锁查询商品月度时序。
func (r *gormFactRepo) LockProductMonthly(ctx context.Context, wsID uint64, marketplace string, keys []application.ProductMonthlyKey) (map[application.ProductMonthlyKey]application.ProductMonthlyFact, error) {
	out := make(map[application.ProductMonthlyKey]application.ProductMonthlyFact, len(keys))
	asinSet := map[string]bool{}
	for _, k := range keys {
		asinSet[k.ASIN] = true
	}
	asins := make([]string, 0, len(asinSet))
	for a := range asinSet {
		asins = append(asins, a)
	}
	keySet := make(map[application.ProductMonthlyKey]bool, len(keys))
	for _, k := range keys {
		keySet[k] = true
	}
	for _, chunk := range chunkStrings(asins, batchChunkSize) {
		var rows []model.ProductMonthlyMetric
		if err := r.db.WithContext(ctx).
			Where("workspace_id = ? AND marketplace = ? AND asin IN ? AND deleted_at IS NULL", wsID, marketplace, chunk).
			Order("asin ASC, stat_month ASC").
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Find(&rows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, m := range rows {
			k := application.ProductMonthlyKey{ASIN: m.ASIN, StatMonth: m.StatMonth}
			if !keySet[k] {
				continue
			}
			monthTime, _, err := domain.ParseStatMonth(m.StatMonth)
			if err != nil {
				continue
			}
			rev := m.Revision
			if rev == 0 {
				rev = 1
			}
			src := m.Source
			if src == "" {
				src = "screening"
			}
			out[k] = application.ProductMonthlyFact{
				ID:                          m.ID,
				WorkspaceID:                 m.WorkspaceID,
				Marketplace:                 m.Marketplace,
				ASIN:                        m.ASIN,
				StatMonth:                   monthTime,
				Currency:                    m.Currency,
				MonthlySales:             listingMonthlyToSalesPtr(m),
				ChildSales:               childMonthlyToSalesPtr(m),
				ChildSalesIsLowerBound:   m.ChildSales != nil && m.ChildSalesIsLowerBound,
				ChildRevenueMinor:        m.ChildRevenueMinor,
				ChildRevenueIsLowerBound: m.ChildRevenueMinor != nil && m.ChildRevenueIsLowerBound,
				MonthlyRevenueMinor:      m.MonthlyRevenueMinor,
				AvgPriceMinor:               screeningMonthlyToPricePtr(m),
				BSRRank:                     screeningMonthlyToBSRPtr(m),
				BSRCategory:                 m.BSRCategory,
				Source:                      src,
				SourceAsOf:                  m.SourceAsOf,
				ImportBatchID:               m.ImportBatchID,
				Revision:                    rev,
				FieldProvenance:             decodeProvenance(m.FieldProvenance),
				UpdatedAt:                   m.UpdatedAt,
			}
		}
	}
	return out, nil
}

// SaveProductMonthlyFact 保存商品月度时序事实数据。
func (r *gormFactRepo) SaveProductMonthlyFact(ctx context.Context, wsID uint64, marketplace string, fact application.ProductMonthlyFact, isNew bool) error {
	statMonth := fact.StatMonth.Format("2006-01")
	var sellingPrice float64
	if fact.AvgPriceMinor != nil && *fact.AvgPriceMinor > 0 {
		sellingPrice = float64(*fact.AvgPriceMinor) / 100.0
	}
	var monthlySales int
	var childSales *int
	if fact.MonthlySales != nil {
		v := int(*fact.MonthlySales)
		monthlySales = v
	}
	if fact.ChildSales != nil {
		v := int(*fact.ChildSales)
		childSales = &v
	}
	var bsrRank *int
	if fact.BSRRank != nil && *fact.BSRRank > 0 {
		v := int(*fact.BSRRank)
		bsrRank = &v
	}

	if isNew {
		// 清理同键软删除残留，避免 uk_pm_ws_mkt_asin_month 唯一索引冲突
		if err := r.db.WithContext(ctx).Unscoped().
			Where("workspace_id = ? AND marketplace = ? AND asin = ? AND stat_month = ? AND deleted_at IS NOT NULL", wsID, marketplace, fact.ASIN, statMonth).
			Delete(&model.ProductMonthlyMetric{}).Error; err != nil {
			return translateErr(err)
		}
		var itemID uint64
		var parentASIN string
		var prod model.Product
		if err := r.db.WithContext(ctx).
			Select("id", "parent_asin", "research_parent_asin").
			Where("workspace_id = ? AND marketplace = ? AND asin = ? AND deleted_at IS NULL", wsID, marketplace, fact.ASIN).
			First(&prod).Error; err == nil {
			itemID = prod.ID
			parentASIN = prod.ParentASIN
			if parentASIN == "" && prod.ResearchParentASIN != nil {
				parentASIN = *prod.ResearchParentASIN
			}
		}
		row := model.ProductMonthlyMetric{
			BaseModel: model.BaseModel{
				CreatedAt: fact.UpdatedAt,
				UpdatedAt: fact.UpdatedAt,
			},
			WorkspaceID:                 wsID,
			ItemID:                      itemID,
			Marketplace:                 marketplace,
			ASIN:                        fact.ASIN,
			ParentASIN:                  parentASIN,
			StatMonth:                   statMonth,
			SellingPrice:                sellingPrice,
			Currency:                    fact.Currency,
			MonthlySales:             monthlySales,
			ChildSales:               childSales,
			ChildSalesIsLowerBound:   childSales != nil && fact.ChildSalesIsLowerBound,
			ChildRevenueMinor:        fact.ChildRevenueMinor,
			ChildRevenueIsLowerBound: fact.ChildRevenueMinor != nil && fact.ChildRevenueIsLowerBound,
			MonthlyRevenueMinor:      fact.MonthlyRevenueMinor,
			BSRRank:                     bsrRank,
			BSRCategory:                 fact.BSRCategory,
			Source:                      fact.Source,
			SourceAsOf:                  fact.SourceAsOf,
			ImportBatchID:               fact.ImportBatchID,
			Revision:                    1,
			FieldProvenance:             encodeProvenance(fact.FieldProvenance),
		}
		return translateErr(r.db.WithContext(ctx).Create(&row).Error)
	}

	res := r.db.WithContext(ctx).
		Model(&model.ProductMonthlyMetric{}).
		Where("workspace_id = ? AND marketplace = ? AND asin = ? AND stat_month = ? AND revision = ? AND deleted_at IS NULL", wsID, marketplace, fact.ASIN, statMonth, fact.Revision-1).
		Updates(map[string]any{
			"selling_price":                   sellingPrice,
			"currency":                        fact.Currency,
			"monthly_sales":               monthlySales,
			"child_sales":                 childSales,
			"child_sales_is_lower_bound":  childSales != nil && fact.ChildSalesIsLowerBound,
			"child_revenue_minor":         fact.ChildRevenueMinor,
			"child_revenue_is_lower_bound": fact.ChildRevenueMinor != nil && fact.ChildRevenueIsLowerBound,
			"monthly_revenue_minor":       fact.MonthlyRevenueMinor,
			"bsr_rank":                        bsrRank,
			"bsr_category":                    fact.BSRCategory,
			"source":                          fact.Source,
			"source_as_of":                    fact.SourceAsOf,
			"import_batch_id":                 fact.ImportBatchID,
			"revision":                        fact.Revision,
			"field_provenance":                encodeProvenance(fact.FieldProvenance),
			"updated_at":                      fact.UpdatedAt,
		})
	if res.Error != nil {
		return translateErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.Aborted(domain.ReasonPreviewStale, "商品月度数据已被并发修改，请重新预览", nil)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Keyword Repo (keywords & keyword_monthly_metrics)
// ---------------------------------------------------------------------------

type gormKeywordRepo struct {
	db *gorm.DB
}

// toKeywordFact 转换为关键词事实数据。
func toKeywordFact(m model.Keyword) application.KeywordFact {
	return application.KeywordFact{
		ID:                m.ID,
		WorkspaceID:       m.WorkspaceID,
		Marketplace:       m.Marketplace,
		Keyword:           m.Keyword,
		KeywordNormalized: m.KeywordNormalized,
		Source:            m.Source,
		SourceAsOf:        m.SourceAsOf,
		ImportBatchID:     m.ImportBatchID,
		Revision:          m.Revision,
		FieldProvenance:   decodeProvenance(m.FieldProvenance),
		UpdatedAt:         m.UpdatedAt,
	}
}

// GetByID 获取按ID。
func (r *gormKeywordRepo) GetByID(ctx context.Context, wsID uint64, marketplace string, id uint64) (*application.KeywordFact, error) {
	var row model.Keyword
	err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND id = ?", wsID, marketplace, id).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, translateErr(err)
	}
	f := toKeywordFact(row)
	return &f, nil
}

// GetByIDs 获取按ids。
func (r *gormKeywordRepo) GetByIDs(ctx context.Context, wsID uint64, marketplace string, ids []uint64) (map[uint64]application.KeywordFact, error) {
	out := make(map[uint64]application.KeywordFact, len(ids))
	for _, chunk := range chunkUint64s(ids, batchChunkSize) {
		var rows []model.Keyword
		if err := r.db.WithContext(ctx).
			Where("workspace_id = ? AND marketplace = ? AND id IN ?", wsID, marketplace, chunk).
			Find(&rows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, m := range rows {
			out[m.ID] = toKeywordFact(m)
		}
	}
	return out, nil
}

// GetByNormalizedList 获取按归一化列表。
func (r *gormKeywordRepo) GetByNormalizedList(ctx context.Context, wsID uint64, marketplace string, normalized []string) (map[string]application.KeywordFact, error) {
	out := make(map[string]application.KeywordFact, len(normalized))
	for _, chunk := range chunkStrings(normalized, batchChunkSize) {
		var rows []model.Keyword
		if err := r.db.WithContext(ctx).
			Where("workspace_id = ? AND marketplace = ? AND keyword_normalized IN ?", wsID, marketplace, chunk).
			Find(&rows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, m := range rows {
			out[m.KeywordNormalized] = toKeywordFact(m)
		}
	}
	return out, nil
}

// LockByNormalizedList 加锁查询按归一化列表。
func (r *gormKeywordRepo) LockByNormalizedList(ctx context.Context, wsID uint64, marketplace string, normalized []string) (map[string]application.KeywordFact, error) {
	out := make(map[string]application.KeywordFact, len(normalized))
	for _, chunk := range chunkStrings(normalized, batchChunkSize) {
		var rows []model.Keyword
		if err := r.db.WithContext(ctx).
			Where("workspace_id = ? AND marketplace = ? AND keyword_normalized IN ?", wsID, marketplace, chunk).
			Order("keyword_normalized ASC").
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Find(&rows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, m := range rows {
			out[m.KeywordNormalized] = toKeywordFact(m)
		}
	}
	return out, nil
}

// EnsureKeyword 幂等确保关键词。
func (r *gormKeywordRepo) EnsureKeyword(ctx context.Context, wsID uint64, marketplace string, display, normalized, source string, sourceAsOf *time.Time, batchID *uint64, now time.Time) (*application.KeywordFact, error) {
	row := model.Keyword{
		WorkspaceID:       wsID,
		Marketplace:       marketplace,
		Keyword:           display,
		KeywordNormalized: normalized,
		Source:            source,
		SourceAsOf:        sourceAsOf,
		ImportBatchID:     batchID,
		Revision:          1,
		FieldProvenance:   datatypes.JSON([]byte("{}")),
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "workspace_id"}, {Name: "marketplace"}, {Name: "keyword_normalized"}},
		DoNothing: true,
	}).Create(&row).Error; err != nil {
		return nil, translateErr(err)
	}
	// 规范要求：创建后按同范围重新读取已持久化 ID，不假定冲突分支中的自增 ID 有效
	var saved model.Keyword
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND keyword_normalized = ?", wsID, marketplace, normalized).
		First(&saved).Error; err != nil {
		return nil, translateErr(err)
	}
	f := toKeywordFact(saved)
	return &f, nil
}

// escapeLikeLiteral 在基础设施层处理escapelikeliteral。
func escapeLikeLiteral(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

// Search 搜索相关数据。
func (r *gormKeywordRepo) Search(ctx context.Context, wsID uint64, marketplace, normalizedQuery string, afterNorm string, afterID uint64, limit int) ([]application.KeywordFact, error) {
	q := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ?", wsID, marketplace)
	if normalizedQuery != "" {
		q = q.Where("keyword_normalized LIKE ? ESCAPE '\\\\'", "%"+escapeLikeLiteral(normalizedQuery)+"%")
	}
	if afterNorm != "" || afterID > 0 {
		q = q.Where("(keyword_normalized > ? OR (keyword_normalized = ? AND id > ?))", afterNorm, afterNorm, afterID)
	}
	var rows []model.Keyword
	if err := q.Order("keyword_normalized ASC, id ASC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	out := make([]application.KeywordFact, len(rows))
	for i, m := range rows {
		out[i] = toKeywordFact(m)
	}
	return out, nil
}

// toKeywordMonthlyFact 转换为关键词月度时序事实数据。
func toKeywordMonthlyFact(m model.KeywordMonthlyMetric) application.KeywordMonthlyFact {
	return application.KeywordMonthlyFact{
		ID:              m.ID,
		WorkspaceID:     m.WorkspaceID,
		Marketplace:     m.Marketplace,
		KeywordID:       m.KeywordID,
		StatMonth:       m.StatMonth,
		SearchVolume:    m.SearchVolume,
		PurchaseVolume:  m.PurchaseVolume,
		PurchaseRateBP:  m.PurchaseRateBP,
		ABARank:         m.ABARank,
		Source:          m.Source,
		SourceAsOf:      m.SourceAsOf,
		ImportBatchID:   m.ImportBatchID,
		Revision:        m.Revision,
		FieldProvenance: decodeProvenance(m.FieldProvenance),
		UpdatedAt:       m.UpdatedAt,
	}
}

// ListKeywordMonthlyByIDs 查询列表：关键词月度时序按ids。
func (r *gormKeywordRepo) ListKeywordMonthlyByIDs(ctx context.Context, wsID uint64, marketplace string, keywordIDs []uint64, sinceMonth, endMonth time.Time) (map[uint64][]application.KeywordMonthlyFact, error) {
	out := make(map[uint64][]application.KeywordMonthlyFact, len(keywordIDs))
	for _, chunk := range chunkUint64s(keywordIDs, batchChunkSize) {
		var rows []model.KeywordMonthlyMetric
		if err := r.db.WithContext(ctx).
			Where("workspace_id = ? AND marketplace = ? AND keyword_id IN ? AND stat_month >= ? AND stat_month <= ?", wsID, marketplace, chunk, sinceMonth, endMonth).
			Order("stat_month ASC").
			Find(&rows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, m := range rows {
			out[m.KeywordID] = append(out[m.KeywordID], toKeywordMonthlyFact(m))
		}
	}
	return out, nil
}

// GetLatestKeywordMonthlyByIDs 获取最新关键词月度时序按ids。
func (r *gormKeywordRepo) GetLatestKeywordMonthlyByIDs(ctx context.Context, wsID uint64, marketplace string, keywordIDs []uint64, endMonth time.Time) (map[uint64]application.KeywordMonthlyFact, error) {
	out := make(map[uint64]application.KeywordMonthlyFact, len(keywordIDs))
	for _, chunk := range chunkUint64s(keywordIDs, batchChunkSize) {
		var rows []model.KeywordMonthlyMetric
		if err := r.db.WithContext(ctx).
			Where("workspace_id = ? AND marketplace = ? AND keyword_id IN ? AND stat_month <= ? AND search_volume IS NOT NULL", wsID, marketplace, chunk, endMonth).
			Order("stat_month DESC").
			Find(&rows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, m := range rows {
			if _, exists := out[m.KeywordID]; !exists {
				out[m.KeywordID] = toKeywordMonthlyFact(m)
			}
		}
	}
	return out, nil
}

// LockKeywordMonthly 加锁查询关键词月度时序。
func (r *gormKeywordRepo) LockKeywordMonthly(ctx context.Context, wsID uint64, marketplace string, keys []application.KeywordMonthlyKey) (map[application.KeywordMonthlyKey]application.KeywordMonthlyFact, error) {
	out := make(map[application.KeywordMonthlyKey]application.KeywordMonthlyFact, len(keys))
	idSet := map[uint64]bool{}
	keySet := make(map[application.KeywordMonthlyKey]bool, len(keys))
	for _, k := range keys {
		idSet[k.KeywordID] = true
		keySet[k] = true
	}
	ids := make([]uint64, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}
	for _, chunk := range chunkUint64s(ids, batchChunkSize) {
		var rows []model.KeywordMonthlyMetric
		if err := r.db.WithContext(ctx).
			Where("workspace_id = ? AND marketplace = ? AND keyword_id IN ?", wsID, marketplace, chunk).
			Order("keyword_id ASC, stat_month ASC").
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Find(&rows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, m := range rows {
			k := application.KeywordMonthlyKey{KeywordID: m.KeywordID, StatMonth: m.StatMonth.Format("2006-01")}
			if !keySet[k] {
				continue
			}
			out[k] = toKeywordMonthlyFact(m)
		}
	}
	return out, nil
}

// SaveKeywordMonthlyFact 保存关键词月度时序事实数据。
func (r *gormKeywordRepo) SaveKeywordMonthlyFact(ctx context.Context, wsID uint64, marketplace string, fact application.KeywordMonthlyFact, isNew bool) error {
	if isNew {
		row := model.KeywordMonthlyMetric{
			WorkspaceID:     wsID,
			Marketplace:     marketplace,
			KeywordID:       fact.KeywordID,
			StatMonth:       fact.StatMonth,
			SearchVolume:    fact.SearchVolume,
			PurchaseVolume:  fact.PurchaseVolume,
			PurchaseRateBP:  fact.PurchaseRateBP,
			ABARank:         fact.ABARank,
			Source:          fact.Source,
			SourceAsOf:      fact.SourceAsOf,
			ImportBatchID:   fact.ImportBatchID,
			Revision:        1,
			FieldProvenance: encodeProvenance(fact.FieldProvenance),
			CreatedAt:       fact.UpdatedAt,
			UpdatedAt:       fact.UpdatedAt,
		}
		return translateErr(r.db.WithContext(ctx).Create(&row).Error)
	}
	res := r.db.WithContext(ctx).
		Model(&model.KeywordMonthlyMetric{}).
		Where("workspace_id = ? AND marketplace = ? AND keyword_id = ? AND stat_month = ? AND revision = ?", wsID, marketplace, fact.KeywordID, fact.StatMonth, fact.Revision-1).
		Updates(map[string]any{
			"search_volume":    fact.SearchVolume,
			"purchase_volume":  fact.PurchaseVolume,
			"purchase_rate_bp": fact.PurchaseRateBP,
			"aba_rank":         fact.ABARank,
			"source":           fact.Source,
			"source_as_of":     fact.SourceAsOf,
			"import_batch_id":  fact.ImportBatchID,
			"revision":         fact.Revision,
			"field_provenance": encodeProvenance(fact.FieldProvenance),
			"updated_at":       fact.UpdatedAt,
		})
	if res.Error != nil {
		return translateErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.Aborted(domain.ReasonPreviewStale, "关键词月度数据已被并发修改，请重新预览", nil)
	}
	return nil
}
