package marketdata

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	appmarketdata "seller-ops/backend/internal/application/marketdata"
	md "seller-ops/backend/internal/domain/marketdata"
	"seller-ops/backend/internal/domain/selection/research"
	"seller-ops/backend/internal/model"
)

// NewProductFactRepo 创建跨场景共享的商品基础事实与月度销量仓储。
func NewProductFactRepo(db *gorm.DB) appmarketdata.FactRepo {
	return &gormFactRepo{db: db}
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

// ExcludeProductInLibrary 将初筛商品库内未「保留」的商品标记为「排除」，避免再次进入挑选器。
func (r *gormFactRepo) ExcludeProductInLibrary(ctx context.Context, wsID uint64, marketplace, asin, reason, actorID string, now time.Time) error {
	trimmedReason := strings.TrimSpace(reason)
	if err := r.db.WithContext(ctx).Model(&model.ProductEvaluation{}).
		Where("workspace_id = ? AND marketplace = ? AND asin = ? AND in_screening = ? AND COALESCE(manual_status, '') <> ?", wsID, marketplace, asin, true, "kept").
		Updates(map[string]any{
			"manual_status": "rejected",
			"manual_reason": trimmedReason,
			"reviewed_by":   actorID,
			"reviewed_at":   now,
			"updated_at":    now,
		}).Error; err != nil {
		return translateErr(err)
	}
	return nil
}

// positiveFloatPtr 仅在数值大于 0 时返回指针（0 视为缺失，绝不交换净重与毛重）。
func positiveFloatPtr(v float64) *float64 {
	if v <= 0 {
		return nil
	}
	cp := v
	return &cp
}

type sourceDataSellerMeta struct {
	SellerRegion string `json:"seller_region"`
	SellerName   string `json:"seller_name"`
}

// extractSellerMeta 从 products.source_data 轻量提取卖家所属地与卖家名（零额外查询，未含 seller_ 字段时短路跳过）。
func extractSellerMeta(raw []byte) (region, name *string) {
	if len(raw) == 0 || !bytes.Contains(raw, []byte("seller_")) {
		return nil, nil
	}
	var meta sourceDataSellerMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, nil
	}
	if r := strings.TrimSpace(meta.SellerRegion); r != "" {
		region = &r
	}
	if n := strings.TrimSpace(meta.SellerName); n != "" {
		name = &n
	}
	return region, name
}

// mergeSellerMetaIntoSourceData 将非空的卖家所属地/卖家名无损合并进 products.source_data JSON 对象，保留所有其他初筛字段。
func mergeSellerMetaIntoSourceData(existing []byte, region, name *string) (datatypes.JSON, bool) {
	newRegion := ""
	if region != nil {
		newRegion = strings.TrimSpace(*region)
	}
	newName := ""
	if name != nil {
		newName = strings.TrimSpace(*name)
	}
	if newRegion == "" && newName == "" {
		return nil, false
	}

	obj := map[string]any{}
	if len(existing) > 0 {
		_ = json.Unmarshal(existing, &obj)
	}
	if obj == nil {
		obj = map[string]any{}
	}

	changed := false
	if newRegion != "" {
		if cur, _ := obj["seller_region"].(string); strings.TrimSpace(cur) != newRegion {
			obj["seller_region"] = newRegion
			changed = true
		}
	}
	if newName != "" {
		if cur, _ := obj["seller_name"].(string); strings.TrimSpace(cur) != newName {
			obj["seller_name"] = newName
			changed = true
		}
	}
	if !changed {
		return nil, false
	}
	b, err := json.Marshal(obj)
	if err != nil {
		return nil, false
	}
	return datatypes.JSON(b), true
}

// toProductFact 将统一 products 表中的调研事实列转换为应用层 ProductFact。
func toProductFact(m model.Product) md.ProductFact {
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
	sellerRegionPtr, sellerNamePtr := extractSellerMeta(m.SourceData)
	var packQtyPtr *int32
	if m.PackQty != nil && *m.PackQty > 0 {
		v := int32(*m.PackQty)
		packQtyPtr = &v
	}
	var totalSalesPtr *int64
	if m.LatestSales > 0 {
		v := int64(m.LatestSales)
		totalSalesPtr = &v
	}
	var variationCountPtr *int32
	if m.ChildCount > 0 {
		v := int32(m.ChildCount)
		variationCountPtr = &v
	}
	return md.ProductFact{
		ID:                  m.ID,
		WorkspaceID:         m.WorkspaceID,
		Marketplace:         m.Marketplace,
		ASIN:                m.ASIN,
		ParentASIN:          m.ResearchParentASIN,
		Title:               m.ResearchTitle,
		TitleZh:             titleZhPtr,
		TitleEn:             titleEnPtr,
		ImageURL:            imageURLPtr,
		SellerRegion:        sellerRegionPtr,
		SellerName:          sellerNamePtr,
		Currency:            currency,
		PriceMinor:          m.PriceMinor,
		PriceAsOf:           m.PriceAsOf,
		Fulfillment:         m.Fulfillment,
		LaunchDate:          m.LaunchDate,
		RatingHundredths:    m.RatingHundredths,
		ReviewCount:         m.ResearchReviewCount,
		NetWeightGrams:      positiveFloatPtr(m.NetWeightGrams),
		GrossWeightGrams:    positiveFloatPtr(m.GrossWeightGrams),
		SizeSpec:            trimOptionalString(m.SizeSpec),
		Material:            trimOptionalString(m.Material),
		PackQty:             packQtyPtr,
		TotalSales:          totalSalesPtr,
		FBAFeeMinor:         m.FBAFeeMinor,
		VariationCount:      variationCountPtr,
		AllTrafficKeywords:  m.AllTrafficKeywords,
		OrganicKeywords:     m.OrganicKeywords,
		AdKeywords:          m.AdKeywords,
		RecommendedKeywords: m.RecommendedKeywords,
		Source:              src,
		SourceAsOf:          m.FactSourceAsOf,
		ImportBatchID:       m.FactImportBatchID,
		Revision:            rev,
		FieldProvenance:     decodeProvenance(m.FieldProvenance),
		UpdatedAt:           updatedAt,
	}
}

type productFactSelectRow struct {
	model.Product
	SellerRegionRaw *string `gorm:"column:seller_region_raw"`
	SellerNameRaw   *string `gorm:"column:seller_name_raw"`
}

const productFactLiteSelectCols = `id, updated_at, workspace_id, marketplace, asin, in_screening, has_research_fact,
	parent_asin, child_count, title_zh, title_en, image_url, listing_period, latest_price, currency, latest_sales,
	rating, review_count, net_weight_grams, gross_weight_grams, size_spec, material, pack_qty, fba_fee_minor,
	all_traffic_keywords, organic_keywords, ad_keywords, recommended_keywords,
	research_parent_asin, research_title, research_currency, price_minor, price_as_of, fulfillment, launch_date,
	rating_hundredths, research_review_count, fact_source, fact_source_as_of, fact_import_batch_id, fact_revision,
	research_updated_at`

const productFactSelectCols = productFactLiteSelectCols + `,
	field_provenance,
	NULLIF(JSON_UNQUOTE(JSON_EXTRACT(source_data, '$.seller_region')), 'null') AS seller_region_raw,
	NULLIF(JSON_UNQUOTE(JSON_EXTRACT(source_data, '$.seller_name')), 'null') AS seller_name_raw`

// trimOptionalString 去除可选字符串的首尾空白。
func trimOptionalString(v *string) *string {
	if v == nil {
		return nil
	}
	s := strings.TrimSpace(*v)
	if s == "" {
		return nil
	}
	return &s
}

const valueFactsBatchUpdateChunkSize = 50

var valueFactsUpdateColumnOrder = []string{
	"size_spec",
	"material",
	"pack_qty",
	"latest_sales",
	"fba_fee_minor",
	"child_count",
	"all_traffic_keywords",
	"organic_keywords",
	"ad_keywords",
	"recommended_keywords",
	"field_provenance",
}

type preparedValueFactsPatch struct {
	asin       string
	cols       map[string]any
	provChange []md.ProductValueFactsPatch
}

// buildBatchValueFactsUpdateSQL 为多个 ASIN 构造单条参数化 CASE UPDATE 语句，避免循环逐行 UPDATE 产生 N 次 RTT。
func buildBatchValueFactsUpdateSQL(wsID uint64, marketplace string, items []preparedValueFactsPatch, now time.Time) (string, []any) {
	var sb strings.Builder
	args := make([]any, 0, len(items)*4+4)

	sb.WriteString("UPDATE `")
	sb.WriteString((model.Product{}).TableName())
	sb.WriteString("` SET `research_updated_at` = ?")
	args = append(args, now)

	for _, col := range valueFactsUpdateColumnOrder {
		hasCol := false
		for _, it := range items {
			if _, ok := it.cols[col]; ok {
				hasCol = true
				break
			}
		}
		if !hasCol {
			continue
		}
		sb.WriteString(", `")
		sb.WriteString(col)
		sb.WriteString("` = CASE `asin`")
		for _, it := range items {
			val, ok := it.cols[col]
			if !ok {
				continue
			}
			if val == nil {
				sb.WriteString(" WHEN ? THEN NULL")
				args = append(args, it.asin)
			} else {
				sb.WriteString(" WHEN ? THEN ?")
				args = append(args, it.asin, val)
			}
		}
		sb.WriteString(" ELSE `")
		sb.WriteString(col)
		sb.WriteString("` END")
	}

	sb.WriteString(" WHERE `workspace_id` = ? AND `marketplace` = ? AND `asin` IN (")
	args = append(args, wsID, marketplace)
	for i, it := range items {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteByte('?')
		args = append(args, it.asin)
	}
	sb.WriteString(") AND `deleted_at` IS NULL")
	return sb.String(), args
}

// PatchProductValueFacts 批量更新商品客观性价比属性（复用于 products 共享事实表，不污染 products.updated_at）。
func (r *gormFactRepo) PatchProductValueFacts(ctx context.Context, wsID uint64, marketplace, currency string, patches []md.ProductValueFactsPatch, now time.Time) error {
	// 1. 预构造每个 ASIN 的变更列，同 ASIN 多次出现按顺序合并。
	prepared := make([]preparedValueFactsPatch, 0, len(patches))
	idxByASIN := make(map[string]int, len(patches))
	for _, p := range patches {
		if p.ASIN == "" {
			continue
		}
		cols := map[string]any{}
		if p.Spec != nil {
			s := strings.TrimSpace(*p.Spec)
			if s == "" {
				cols["size_spec"] = nil
			} else {
				cols["size_spec"] = s
			}
		}
		if p.Material != nil {
			s := strings.TrimSpace(*p.Material)
			if s == "" {
				cols["material"] = nil
			} else {
				cols["material"] = s
			}
		}
		if p.ClearPackQty {
			cols["pack_qty"] = nil
		} else if p.PackQty != nil {
			cols["pack_qty"] = int(*p.PackQty)
		}
		if p.ClearTotalSales {
			cols["latest_sales"] = 0
		} else if p.TotalSales != nil && *p.TotalSales >= 0 {
			cols["latest_sales"] = int(*p.TotalSales)
		}
		if p.ClearFBAFee {
			cols["fba_fee_minor"] = nil
		} else if p.FBAFeeMinor != nil {
			cols["fba_fee_minor"] = *p.FBAFeeMinor
		}
		if p.ClearVariationCount {
			cols["child_count"] = 0
		} else if p.VariationCount != nil && *p.VariationCount >= 0 {
			cols["child_count"] = int(*p.VariationCount)
		}
		if p.ClearAllTrafficKeywords {
			cols["all_traffic_keywords"] = nil
		} else if p.AllTrafficKeywords != nil {
			cols["all_traffic_keywords"] = *p.AllTrafficKeywords
		}
		if p.ClearOrganicKeywords {
			cols["organic_keywords"] = nil
		} else if p.OrganicKeywords != nil {
			cols["organic_keywords"] = *p.OrganicKeywords
		}
		if p.ClearAdKeywords {
			cols["ad_keywords"] = nil
		} else if p.AdKeywords != nil {
			cols["ad_keywords"] = *p.AdKeywords
		}
		if p.ClearRecommendedKeywords {
			cols["recommended_keywords"] = nil
		} else if p.RecommendedKeywords != nil {
			cols["recommended_keywords"] = *p.RecommendedKeywords
		}
		if len(cols) == 0 {
			continue
		}
		needsProv := p.Spec != nil || p.Material != nil || p.ClearPackQty || p.PackQty != nil
		if idx, ok := idxByASIN[p.ASIN]; ok {
			for k, v := range cols {
				prepared[idx].cols[k] = v
			}
			if needsProv {
				prepared[idx].provChange = append(prepared[idx].provChange, p)
			}
		} else {
			idxByASIN[p.ASIN] = len(prepared)
			item := preparedValueFactsPatch{asin: p.ASIN, cols: cols}
			if needsProv {
				item.provChange = []md.ProductValueFactsPatch{p}
			}
			prepared = append(prepared, item)
		}
	}
	if len(prepared) == 0 {
		return nil
	}

	// 2. 在事务中锁定商品，防止不同调研同时更新同一商品时丢失字段来源。批量查询已存在行的 has_research_fact 与 field_provenance，避免循环内 N*(Ensure+Select)。
	asins := make([]string, len(prepared))
	for i, it := range prepared {
		asins[i] = it.asin
	}
	type existingProductState struct {
		ASIN            string         `gorm:"column:asin"`
		HasResearchFact bool           `gorm:"column:has_research_fact"`
		FieldProvenance datatypes.JSON `gorm:"column:field_provenance"`
	}
	existingMap := make(map[string]existingProductState, len(asins))
	for _, chunk := range chunkStrings(asins, batchChunkSize) {
		var rows []existingProductState
		if err := r.db.WithContext(ctx).Unscoped().
			Model(&model.Product{}).
			Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("asin, has_research_fact, field_provenance").
			Where("workspace_id = ? AND marketplace = ? AND asin IN ?", wsID, marketplace, chunk).
			Find(&rows).Error; err != nil {
			return translateErr(err)
		}
		for _, row := range rows {
			existingMap[row.ASIN] = row
		}
	}

	// 3. 仅对缺失或尚未启用调研事实的行执行批量占位/激活（绝大多数已在竞品池中的商品此处为 0 SQL）。
	srcPlaceholder := "manual_link"
	curr := currency
	missingRows := make([]model.Product, 0)
	needActivateASINs := make([]string, 0)
	for _, asin := range asins {
		st, exists := existingMap[asin]
		if !exists {
			missingRows = append(missingRows, model.Product{
				WorkspaceID:       wsID,
				Marketplace:       marketplace,
				ASIN:              asin,
				InScreening:       false,
				HasResearchFact:   true,
				Currency:          currency,
				ResearchCurrency:  &curr,
				FactSource:        &srcPlaceholder,
				FactRevision:      1,
				FieldProvenance:   datatypes.JSON([]byte("{}")),
				ResearchCreatedAt: &now,
				ResearchUpdatedAt: &now,
				CreatedAt:         now,
				UpdatedAt:         now,
			})
		} else if !st.HasResearchFact {
			needActivateASINs = append(needActivateASINs, asin)
		}
	}
	if len(missingRows) > 0 {
		if err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "workspace_id"}, {Name: "marketplace"}, {Name: "asin"}},
			DoNothing: true,
		}).Create(&missingRows).Error; err != nil {
			return translateErr(err)
		}
	}
	if len(needActivateASINs) > 0 {
		for _, chunk := range chunkStrings(needActivateASINs, batchChunkSize) {
			if err := r.db.WithContext(ctx).Unscoped().
				Model(&model.Product{}).
				Where("workspace_id = ? AND marketplace = ? AND asin IN ? AND has_research_fact = ?", wsID, marketplace, chunk, false).
				UpdateColumns(map[string]any{
					"deleted_at":          nil,
					"has_research_fact":   true,
					"research_currency":   curr,
					"fact_source":         srcPlaceholder,
					"fact_revision":       uint64(1),
					"field_provenance":    datatypes.JSON([]byte("{}")),
					"research_created_at": now,
					"research_updated_at": now,
				}).Error; err != nil {
				return translateErr(err)
			}
		}
		for _, asin := range needActivateASINs {
			st := existingMap[asin]
			st.HasResearchFact = true
			st.FieldProvenance = datatypes.JSON([]byte("{}"))
			existingMap[asin] = st
		}
	}

	// 4. 在内存中合并 field_provenance。
	for i := range prepared {
		if len(prepared[i].provChange) == 0 {
			continue
		}
		var rawProv datatypes.JSON
		if st, ok := existingMap[prepared[i].asin]; ok {
			rawProv = st.FieldProvenance
		}
		prov := decodeProvenance(rawProv)
		for _, p := range prepared[i].provChange {
			src := strings.TrimSpace(p.Source)
			if src == "" {
				src = "manual"
			}
			entry := md.FieldProvenanceEntry{
				Source:     src,
				ImportedAt: now,
			}
			if p.Spec != nil {
				if strings.TrimSpace(*p.Spec) == "" {
					delete(prov, "size_spec")
				} else {
					prov["size_spec"] = entry
				}
			}
			if p.Material != nil {
				if strings.TrimSpace(*p.Material) == "" {
					delete(prov, "material")
				} else {
					prov["material"] = entry
				}
			}
			if p.ClearPackQty {
				delete(prov, "pack_qty")
			} else if p.PackQty != nil {
				prov["pack_qty"] = entry
			}
		}
		prepared[i].cols["field_provenance"] = encodeProvenance(prov)
	}

	// 5. 执行更新：单条直接 UpdateColumns；多条按块合并为单条 CASE UPDATE。
	if len(prepared) == 1 {
		prepared[0].cols["research_updated_at"] = now
		if err := r.db.WithContext(ctx).
			Model(&model.Product{}).
			Where("workspace_id = ? AND marketplace = ? AND asin = ? AND deleted_at IS NULL", wsID, marketplace, prepared[0].asin).
			UpdateColumns(prepared[0].cols).Error; err != nil {
			return translateErr(err)
		}
		return nil
	}

	for start := 0; start < len(prepared); start += valueFactsBatchUpdateChunkSize {
		end := start + valueFactsBatchUpdateChunkSize
		if end > len(prepared) {
			end = len(prepared)
		}
		sqlStr, args := buildBatchValueFactsUpdateSQL(wsID, marketplace, prepared[start:end], now)
		if err := r.db.WithContext(ctx).Exec(sqlStr, args...).Error; err != nil {
			return translateErr(err)
		}
	}
	return nil
}

// mapProductFactRow 统一映射完整和轻量投影，优先使用调研事实，缺项按美国站初筛数据补齐。
func mapProductFactRow(wsID uint64, marketplace string, m model.Product, sellerRegionRaw, sellerNameRaw *string) (md.ProductFact, bool) {
	hasScreeningFallback := marketplace == "US" && m.InScreening
	if !m.HasResearchFact && !hasScreeningFallback {
		return md.ProductFact{}, false
	}
	sellerRegion := trimOptionalString(sellerRegionRaw)
	sellerName := trimOptionalString(sellerNameRaw)
	var pf md.ProductFact
	if m.HasResearchFact {
		pf = toProductFact(m)
		if pf.SellerRegion == nil {
			pf.SellerRegion = sellerRegion
		}
		if pf.SellerName == nil {
			pf.SellerName = sellerName
		}
	} else {
		var packQtyPtr *int32
		if m.PackQty != nil && *m.PackQty > 0 {
			v := int32(*m.PackQty)
			packQtyPtr = &v
		}
		var totalSalesPtr *int64
		if m.LatestSales > 0 {
			v := int64(m.LatestSales)
			totalSalesPtr = &v
		}
		var variationCountPtr *int32
		if m.ChildCount > 0 {
			v := int32(m.ChildCount)
			variationCountPtr = &v
		}
		pf = md.ProductFact{
			WorkspaceID:         wsID,
			Marketplace:         marketplace,
			ASIN:                m.ASIN,
			Currency:            "USD",
			Source:              "screening",
			SellerRegion:        sellerRegion,
			SellerName:          sellerName,
			NetWeightGrams:      positiveFloatPtr(m.NetWeightGrams),
			GrossWeightGrams:    positiveFloatPtr(m.GrossWeightGrams),
			SizeSpec:            trimOptionalString(m.SizeSpec),
			Material:            trimOptionalString(m.Material),
			PackQty:             packQtyPtr,
			TotalSales:          totalSalesPtr,
			FBAFeeMinor:         m.FBAFeeMinor,
			VariationCount:      variationCountPtr,
			AllTrafficKeywords:  m.AllTrafficKeywords,
			OrganicKeywords:     m.OrganicKeywords,
			AdKeywords:          m.AdKeywords,
			RecommendedKeywords: m.RecommendedKeywords,
			UpdatedAt:           m.UpdatedAt,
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
		if pf.SellerRegion == nil && pf.SellerName == nil {
			pf.SellerRegion, pf.SellerName = sellerRegion, sellerName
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
	return pf, true
}

// GetProductsLiteByASINs 获取商品轻量结构化事实数据（纯结构化列，零 JSON_EXTRACT / source_data 溢出页 IO）。
// 适用于列表全量筛选、竞品均价汇总、概览计数等不展示 seller_region / seller_name / field_provenance 的路径。
func (r *gormFactRepo) GetProductsLiteByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string) (map[string]md.ProductFact, error) {
	out := make(map[string]md.ProductFact, len(asins))
	for _, chunk := range chunkStrings(asins, batchChunkSize) {
		var rows []model.Product
		if err := r.db.WithContext(ctx).
			Model(&model.Product{}).
			Select(productFactLiteSelectCols).
			Where("workspace_id = ? AND marketplace = ? AND asin IN ? AND deleted_at IS NULL", wsID, marketplace, chunk).
			Find(&rows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, m := range rows {
			if pf, ok := mapProductFactRow(wsID, marketplace, m, nil, nil); ok {
				out[m.ASIN] = pf
			}
		}
	}
	return out, nil
}

// GetProductsByASINs 获取商品事实数据（保留调研列优先、仅 US 初筛列只读补缺语义，不互相覆盖）。
// 显式排除 source_data / profit_source_data 大 JSON 列，仅提取 seller_region / seller_name 两个标量字段。
func (r *gormFactRepo) GetProductsByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string) (map[string]md.ProductFact, error) {
	out := make(map[string]md.ProductFact, len(asins))
	for _, chunk := range chunkStrings(asins, batchChunkSize) {
		var rows []productFactSelectRow
		if err := r.db.WithContext(ctx).
			Model(&model.Product{}).
			Select(productFactSelectCols).
			Where("workspace_id = ? AND marketplace = ? AND asin IN ? AND deleted_at IS NULL", wsID, marketplace, chunk).
			Find(&rows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, row := range rows {
			if pf, ok := mapProductFactRow(wsID, marketplace, row.Product, row.SellerRegionRaw, row.SellerNameRaw); ok {
				out[row.Product.ASIN] = pf
			}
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
func (r *gormFactRepo) LockProductsByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string) (map[string]md.ProductFact, error) {
	out := make(map[string]md.ProductFact, len(asins))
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
func (r *gormFactRepo) SaveProductFact(ctx context.Context, wsID uint64, marketplace string, fact md.ProductFact, isNew bool) error {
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
			if merged, ok := mergeSellerMetaIntoSourceData(nil, fact.SellerRegion, fact.SellerName); ok {
				row.SourceData = merged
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
		if merged, ok := mergeSellerMetaIntoSourceData(existing.SourceData, fact.SellerRegion, fact.SellerName); ok {
			cols["source_data"] = merged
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
	if (fact.SellerRegion != nil && strings.TrimSpace(*fact.SellerRegion) != "") ||
		(fact.SellerName != nil && strings.TrimSpace(*fact.SellerName) != "") {
		var curRow struct {
			SourceData datatypes.JSON
		}
		if err := r.db.WithContext(ctx).
			Model(&model.Product{}).
			Select("source_data").
			Where("workspace_id = ? AND marketplace = ? AND asin = ? AND has_research_fact = ? AND fact_revision = ?", wsID, marketplace, fact.ASIN, true, fact.Revision-1).
			Take(&curRow).Error; err == nil {
			if merged, ok := mergeSellerMetaIntoSourceData(curRow.SourceData, fact.SellerRegion, fact.SellerName); ok {
				updateCols["source_data"] = merged
			}
		}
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
func (r *gormFactRepo) ListProductMonthlyByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string, sinceMonth, endMonth time.Time) (map[string][]md.MonthlyObservation, error) {
	out := make(map[string][]md.MonthlyObservation, len(asins))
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
			out[m.ASIN] = append(out[m.ASIN], md.MonthlyObservation{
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
func (r *gormFactRepo) LockProductMonthly(ctx context.Context, wsID uint64, marketplace string, keys []md.ProductMonthlyKey) (map[md.ProductMonthlyKey]md.ProductMonthlyFact, error) {
	out := make(map[md.ProductMonthlyKey]md.ProductMonthlyFact, len(keys))
	asinSet := map[string]bool{}
	for _, k := range keys {
		asinSet[k.ASIN] = true
	}
	asins := make([]string, 0, len(asinSet))
	for a := range asinSet {
		asins = append(asins, a)
	}
	keySet := make(map[md.ProductMonthlyKey]bool, len(keys))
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
			k := md.ProductMonthlyKey{ASIN: m.ASIN, StatMonth: m.StatMonth}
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
			out[k] = md.ProductMonthlyFact{
				ID:                       m.ID,
				WorkspaceID:              m.WorkspaceID,
				Marketplace:              m.Marketplace,
				ASIN:                     m.ASIN,
				StatMonth:                monthTime,
				Currency:                 m.Currency,
				MonthlySales:             listingMonthlyToSalesPtr(m),
				ChildSales:               childMonthlyToSalesPtr(m),
				ChildSalesIsLowerBound:   m.ChildSales != nil && m.ChildSalesIsLowerBound,
				ChildRevenueMinor:        m.ChildRevenueMinor,
				ChildRevenueIsLowerBound: m.ChildRevenueMinor != nil && m.ChildRevenueIsLowerBound,
				MonthlyRevenueMinor:      m.MonthlyRevenueMinor,
				AvgPriceMinor:            screeningMonthlyToPricePtr(m),
				BSRRank:                  screeningMonthlyToBSRPtr(m),
				BSRCategory:              m.BSRCategory,
				Source:                   src,
				SourceAsOf:               m.SourceAsOf,
				ImportBatchID:            m.ImportBatchID,
				Revision:                 rev,
				FieldProvenance:          decodeProvenance(m.FieldProvenance),
				UpdatedAt:                m.UpdatedAt,
			}
		}
	}
	return out, nil
}

// SaveProductMonthlyFact 保存商品月度时序事实数据。
func (r *gormFactRepo) SaveProductMonthlyFact(ctx context.Context, wsID uint64, marketplace string, fact md.ProductMonthlyFact, isNew bool) error {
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
			WorkspaceID:              wsID,
			ItemID:                   itemID,
			Marketplace:              marketplace,
			ASIN:                     fact.ASIN,
			ParentASIN:               parentASIN,
			StatMonth:                statMonth,
			SellingPrice:             sellingPrice,
			Currency:                 fact.Currency,
			MonthlySales:             monthlySales,
			ChildSales:               childSales,
			ChildSalesIsLowerBound:   childSales != nil && fact.ChildSalesIsLowerBound,
			ChildRevenueMinor:        fact.ChildRevenueMinor,
			ChildRevenueIsLowerBound: fact.ChildRevenueMinor != nil && fact.ChildRevenueIsLowerBound,
			MonthlyRevenueMinor:      fact.MonthlyRevenueMinor,
			BSRRank:                  bsrRank,
			BSRCategory:              fact.BSRCategory,
			Source:                   fact.Source,
			SourceAsOf:               fact.SourceAsOf,
			ImportBatchID:            fact.ImportBatchID,
			Revision:                 1,
			FieldProvenance:          encodeProvenance(fact.FieldProvenance),
		}
		return translateErr(r.db.WithContext(ctx).Create(&row).Error)
	}

	res := r.db.WithContext(ctx).
		Model(&model.ProductMonthlyMetric{}).
		Where("workspace_id = ? AND marketplace = ? AND asin = ? AND stat_month = ? AND revision = ? AND deleted_at IS NULL", wsID, marketplace, fact.ASIN, statMonth, fact.Revision-1).
		Updates(map[string]any{
			"selling_price":                sellingPrice,
			"currency":                     fact.Currency,
			"monthly_sales":                monthlySales,
			"child_sales":                  childSales,
			"child_sales_is_lower_bound":   childSales != nil && fact.ChildSalesIsLowerBound,
			"child_revenue_minor":          fact.ChildRevenueMinor,
			"child_revenue_is_lower_bound": fact.ChildRevenueMinor != nil && fact.ChildRevenueIsLowerBound,
			"monthly_revenue_minor":        fact.MonthlyRevenueMinor,
			"bsr_rank":                     bsrRank,
			"bsr_category":                 fact.BSRCategory,
			"source":                       fact.Source,
			"source_as_of":                 fact.SourceAsOf,
			"import_batch_id":              fact.ImportBatchID,
			"revision":                     fact.Revision,
			"field_provenance":             encodeProvenance(fact.FieldProvenance),
			"updated_at":                   fact.UpdatedAt,
		})
	if res.Error != nil {
		return translateErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.Aborted(domain.ReasonPreviewStale, "商品月度数据已被并发修改，请重新预览", nil)
	}
	return nil
}
