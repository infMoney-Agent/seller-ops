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
	"seller-ops/backend/internal/application/research"
	"seller-ops/backend/internal/domain/research"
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

// EnsureProductPlaceholder 幂等确保商品占位商品资料。
func (r *gormFactRepo) EnsureProductPlaceholder(ctx context.Context, wsID uint64, marketplace, currency, asin string, now time.Time) error {
	row := model.ResearchProduct{
		WorkspaceID:     wsID,
		Marketplace:     marketplace,
		ASIN:            asin,
		Currency:        currency,
		Source:          "manual_link",
		Revision:        1,
		FieldProvenance: datatypes.JSON([]byte("{}")),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "workspace_id"}, {Name: "marketplace"}, {Name: "asin"}},
		DoNothing: true,
	}).Create(&row).Error
	return translateErr(err)
}

// toProductFact 转换为商品事实数据。
func toProductFact(m model.ResearchProduct) application.ProductFact {
	return application.ProductFact{
		ID:               m.ID,
		WorkspaceID:      m.WorkspaceID,
		Marketplace:      m.Marketplace,
		ASIN:             m.ASIN,
		ParentASIN:       m.ParentASIN,
		Title:            m.Title,
		Currency:         m.Currency,
		PriceMinor:       m.PriceMinor,
		PriceAsOf:        m.PriceAsOf,
		Fulfillment:      m.Fulfillment,
		LaunchDate:       m.LaunchDate,
		RatingHundredths: m.RatingHundredths,
		ReviewCount:      m.ReviewCount,
		Source:           m.Source,
		SourceAsOf:       m.SourceAsOf,
		ImportBatchID:    m.ImportBatchID,
		Revision:         m.Revision,
		FieldProvenance:  decodeProvenance(m.FieldProvenance),
		UpdatedAt:        m.UpdatedAt,
	}
}

// GetProductsByASINs 获取商品列表按asins。
func (r *gormFactRepo) GetProductsByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string) (map[string]application.ProductFact, error) {
	out := make(map[string]application.ProductFact, len(asins))
	for _, chunk := range chunkStrings(asins, batchChunkSize) {
		var rows []model.ResearchProduct
		if err := r.db.WithContext(ctx).
			Where("workspace_id = ? AND marketplace = ? AND asin IN ?", wsID, marketplace, chunk).
			Find(&rows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, m := range rows {
			out[m.ASIN] = toProductFact(m)
		}
	}
	// 只读复用上游商品库基础信息（仅补齐 research_products 中未填写的字段，绝不覆盖已导入的调研数据）
	if marketplace == "US" && len(asins) > 0 {
		for _, chunk := range chunkStrings(asins, batchChunkSize) {
			var items []model.ScreeningItem
			if err := r.db.WithContext(ctx).
				Select("asin", "parent_asin", "title_zh", "title_en", "listing_period", "latest_price", "currency", "rating", "review_count", "updated_at").
				Where("workspace_id = ? AND asin IN ? AND deleted_at IS NULL", wsID, chunk).
				Find(&items).Error; err != nil {
				return nil, translateErr(err)
			}
			for _, it := range items {
				pf, exists := out[it.ASIN]
				if !exists {
					pf = application.ProductFact{
						WorkspaceID: wsID,
						Marketplace: marketplace,
						ASIN:        it.ASIN,
						Currency:    "USD",
						Source:      "screening",
						UpdatedAt:   it.UpdatedAt,
					}
				}
				if pf.Title == nil || strings.TrimSpace(*pf.Title) == "" {
					title := strings.TrimSpace(it.TitleZh)
					if title == "" {
						title = strings.TrimSpace(it.TitleEn)
					}
					if title != "" {
						pf.Title = &title
					}
				}
				if (pf.ParentASIN == nil || strings.TrimSpace(*pf.ParentASIN) == "") && strings.TrimSpace(it.ParentASIN) != "" {
					pa := strings.TrimSpace(it.ParentASIN)
					pf.ParentASIN = &pa
				}
				if pf.PriceMinor == nil && it.LatestPrice > 0 {
					if minor, ok := decimalFloatToMinor(it.LatestPrice); ok && minor > 0 {
						pf.PriceMinor = &minor
						if pf.PriceAsOf == nil {
							ts := it.UpdatedAt.UTC()
							pf.PriceAsOf = &ts
						}
					}
				}
				if pf.RatingHundredths == nil && it.Rating > 0 {
					if minor, ok := decimalFloatToMinor(it.Rating); ok && minor > 0 {
						rh := int16(minor)
						pf.RatingHundredths = &rh
					}
				}
				if pf.ReviewCount == nil && it.ReviewCount > 0 {
					rc := int64(it.ReviewCount)
					pf.ReviewCount = &rc
				}
				if pf.LaunchDate == nil && strings.TrimSpace(it.ListingPeriod) != "" {
					if parsed, ok := parseFlexibleLaunchDate(it.ListingPeriod); ok {
						pf.LaunchDate = &parsed
					}
				}
				out[it.ASIN] = pf
			}
		}
	}
	return out, nil
}

// ListSiblingASINs 查找与 targetASIN 属于同一父 ASIN 的其他子体 ASIN（合并 screening_items 与 research_products）。
func (r *gormFactRepo) ListSiblingASINs(ctx context.Context, wsID uint64, marketplace, targetASIN string) ([]string, error) {
	var parentASIN string
	var rp model.ResearchProduct
	if err := r.db.WithContext(ctx).
		Select("parent_asin").
		Where("workspace_id = ? AND marketplace = ? AND asin = ?", wsID, marketplace, targetASIN).
		First(&rp).Error; err == nil && rp.ParentASIN != nil && strings.TrimSpace(*rp.ParentASIN) != "" {
		parentASIN = strings.TrimSpace(*rp.ParentASIN)
	}
	if parentASIN == "" && marketplace == "US" {
		var si model.ScreeningItem
		if err := r.db.WithContext(ctx).
			Select("parent_asin").
			Where("workspace_id = ? AND asin = ? AND deleted_at IS NULL", wsID, targetASIN).
			First(&si).Error; err == nil && strings.TrimSpace(si.ParentASIN) != "" {
			parentASIN = strings.TrimSpace(si.ParentASIN)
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

	if marketplace == "US" {
		var items []model.ScreeningItem
		if err := r.db.WithContext(ctx).
			Select("asin").
			Where("workspace_id = ? AND parent_asin = ? AND asin <> ? AND deleted_at IS NULL", wsID, parentASIN, targetASIN).
			Order("asin ASC").
			Limit(domain.MaxCompetitorsPerResearch).
			Find(&items).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, it := range items {
			add(it.ASIN)
		}
	}

	var rps []model.ResearchProduct
	if err := r.db.WithContext(ctx).
		Select("asin").
		Where("workspace_id = ? AND marketplace = ? AND parent_asin = ? AND asin <> ?", wsID, marketplace, parentASIN, targetASIN).
		Order("asin ASC").
		Limit(domain.MaxCompetitorsPerResearch).
		Find(&rps).Error; err != nil {
		return nil, translateErr(err)
	}
	for _, p := range rps {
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

// LockProductsByASINs 加锁查询商品列表按asins。
func (r *gormFactRepo) LockProductsByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string) (map[string]application.ProductFact, error) {
	out := make(map[string]application.ProductFact, len(asins))
	for _, chunk := range chunkStrings(asins, batchChunkSize) {
		var rows []model.ResearchProduct
		if err := r.db.WithContext(ctx).
			Where("workspace_id = ? AND marketplace = ? AND asin IN ?", wsID, marketplace, chunk).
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

// SaveProductFact 保存商品事实数据。
func (r *gormFactRepo) SaveProductFact(ctx context.Context, wsID uint64, marketplace string, fact application.ProductFact, isNew bool) error {
	if isNew {
		row := model.ResearchProduct{
			WorkspaceID:      wsID,
			Marketplace:      marketplace,
			ASIN:             fact.ASIN,
			ParentASIN:       fact.ParentASIN,
			Title:            fact.Title,
			Currency:         fact.Currency,
			PriceMinor:       fact.PriceMinor,
			PriceAsOf:        fact.PriceAsOf,
			Fulfillment:      fact.Fulfillment,
			LaunchDate:       fact.LaunchDate,
			RatingHundredths: fact.RatingHundredths,
			ReviewCount:      fact.ReviewCount,
			Source:           fact.Source,
			SourceAsOf:       fact.SourceAsOf,
			ImportBatchID:    fact.ImportBatchID,
			Revision:         1,
			FieldProvenance:  encodeProvenance(fact.FieldProvenance),
			CreatedAt:        fact.UpdatedAt,
			UpdatedAt:        fact.UpdatedAt,
		}
		return translateErr(r.db.WithContext(ctx).Create(&row).Error)
	}
	res := r.db.WithContext(ctx).
		Model(&model.ResearchProduct{}).
		Where("workspace_id = ? AND marketplace = ? AND asin = ? AND revision = ?", wsID, marketplace, fact.ASIN, fact.Revision-1).
		Updates(map[string]any{
			"parent_asin":       fact.ParentASIN,
			"title":             fact.Title,
			"currency":          fact.Currency,
			"price_minor":       fact.PriceMinor,
			"price_as_of":       fact.PriceAsOf,
			"fulfillment":       fact.Fulfillment,
			"launch_date":       fact.LaunchDate,
			"rating_hundredths": fact.RatingHundredths,
			"review_count":      fact.ReviewCount,
			"source":            fact.Source,
			"source_as_of":      fact.SourceAsOf,
			"import_batch_id":   fact.ImportBatchID,
			"revision":          fact.Revision,
			"field_provenance":  encodeProvenance(fact.FieldProvenance),
			"updated_at":        fact.UpdatedAt,
		})
	if res.Error != nil {
		return translateErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.Aborted(domain.ReasonPreviewStale, "商品资料已被并发修改，请重新预览", nil)
	}
	return nil
}

// screeningMonthlyToSalesPtr 在基础设施层处理初筛月度时序转换为销量ptr。
func screeningMonthlyToSalesPtr(m model.ScreeningItemMonthlyMetric) *int64 {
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
func screeningMonthlyToPricePtr(m model.ScreeningItemMonthlyMetric) *int64 {
	if m.SellingPrice <= 0 {
		return nil
	}
	if minor, ok := decimalFloatToMinor(m.SellingPrice); ok && minor > 0 {
		return &minor
	}
	return nil
}

// screeningMonthlyToBSRPtr 在基础设施层处理初筛月度时序转换为BSRptr。
func screeningMonthlyToBSRPtr(m model.ScreeningItemMonthlyMetric) *int64 {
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
		var rows []model.ScreeningItemMonthlyMetric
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
				MonthlySales:        screeningMonthlyToSalesPtr(m),
				MonthlyRevenueMinor: m.MonthlyRevenueMinor,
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
		var rows []model.ScreeningItemMonthlyMetric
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
				ID:                  m.ID,
				WorkspaceID:         m.WorkspaceID,
				Marketplace:         m.Marketplace,
				ASIN:                m.ASIN,
				StatMonth:           monthTime,
				Currency:            m.Currency,
				MonthlySales:        screeningMonthlyToSalesPtr(m),
				MonthlyRevenueMinor: m.MonthlyRevenueMinor,
				AvgPriceMinor:       screeningMonthlyToPricePtr(m),
				BSRRank:             screeningMonthlyToBSRPtr(m),
				BSRCategory:         m.BSRCategory,
				Source:              src,
				SourceAsOf:          m.SourceAsOf,
				ImportBatchID:       m.ImportBatchID,
				Revision:            rev,
				FieldProvenance:     decodeProvenance(m.FieldProvenance),
				UpdatedAt:           m.UpdatedAt,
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
		childSales = &v
	}
	var bsrRank *int
	if fact.BSRRank != nil && *fact.BSRRank > 0 {
		v := int(*fact.BSRRank)
		bsrRank = &v
	}

	if isNew {
		// 清理同键软删除残留，避免 uk_ws_asin_month 唯一索引冲突
		if err := r.db.WithContext(ctx).Unscoped().
			Where("workspace_id = ? AND asin = ? AND stat_month = ? AND deleted_at IS NOT NULL", wsID, fact.ASIN, statMonth).
			Delete(&model.ScreeningItemMonthlyMetric{}).Error; err != nil {
			return translateErr(err)
		}
		var itemID uint64
		var parentASIN string
		var item model.ScreeningItem
		if err := r.db.WithContext(ctx).
			Select("id", "parent_asin").
			Where("workspace_id = ? AND asin = ? AND deleted_at IS NULL", wsID, fact.ASIN).
			First(&item).Error; err == nil {
			itemID = item.ID
			parentASIN = item.ParentASIN
		}
		row := model.ScreeningItemMonthlyMetric{
			BaseModel: model.BaseModel{
				CreatedAt: fact.UpdatedAt,
				UpdatedAt: fact.UpdatedAt,
			},
			WorkspaceID:         wsID,
			ItemID:              itemID,
			Marketplace:         marketplace,
			ASIN:                fact.ASIN,
			ParentASIN:          parentASIN,
			StatMonth:           statMonth,
			SellingPrice:        sellingPrice,
			Currency:            fact.Currency,
			MonthlySales:        monthlySales,
			ChildSales:          childSales,
			MonthlyRevenueMinor: fact.MonthlyRevenueMinor,
			BSRRank:             bsrRank,
			BSRCategory:         fact.BSRCategory,
			Source:              fact.Source,
			SourceAsOf:          fact.SourceAsOf,
			ImportBatchID:       fact.ImportBatchID,
			Revision:            1,
			FieldProvenance:     encodeProvenance(fact.FieldProvenance),
		}
		return translateErr(r.db.WithContext(ctx).Create(&row).Error)
	}

	res := r.db.WithContext(ctx).
		Model(&model.ScreeningItemMonthlyMetric{}).
		Where("workspace_id = ? AND marketplace = ? AND asin = ? AND stat_month = ? AND revision = ? AND deleted_at IS NULL", wsID, marketplace, fact.ASIN, statMonth, fact.Revision-1).
		Updates(map[string]any{
			"selling_price":         sellingPrice,
			"currency":              fact.Currency,
			"monthly_sales":         monthlySales,
			"child_sales":           childSales,
			"monthly_revenue_minor": fact.MonthlyRevenueMinor,
			"bsr_rank":              bsrRank,
			"bsr_category":          fact.BSRCategory,
			"source":                fact.Source,
			"source_as_of":          fact.SourceAsOf,
			"import_batch_id":       fact.ImportBatchID,
			"revision":              fact.Revision,
			"field_provenance":      encodeProvenance(fact.FieldProvenance),
			"updated_at":            fact.UpdatedAt,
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
// Keyword Repo
// ---------------------------------------------------------------------------

type gormKeywordRepo struct {
	db *gorm.DB
}

// toKeywordFact 转换为关键词事实数据。
func toKeywordFact(m model.ResearchKeyword) application.KeywordFact {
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
	var row model.ResearchKeyword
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
		var rows []model.ResearchKeyword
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
		var rows []model.ResearchKeyword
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
		var rows []model.ResearchKeyword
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
	row := model.ResearchKeyword{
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
	var saved model.ResearchKeyword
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
	var rows []model.ResearchKeyword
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
func toKeywordMonthlyFact(m model.ResearchKeywordMonthlyMetric) application.KeywordMonthlyFact {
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
		var rows []model.ResearchKeywordMonthlyMetric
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
		var rows []model.ResearchKeywordMonthlyMetric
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
		var rows []model.ResearchKeywordMonthlyMetric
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
		row := model.ResearchKeywordMonthlyMetric{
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
		Model(&model.ResearchKeywordMonthlyMetric{}).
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
