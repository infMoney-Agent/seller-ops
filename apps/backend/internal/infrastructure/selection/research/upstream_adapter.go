package infrastructure

import (
	"context"
	"fmt"
	"math/big"
	"strings"

	"gorm.io/gorm"
	"seller-ops/backend/internal/application/selection/research"
	"seller-ops/backend/internal/model"
	"seller-ops/backend/internal/storage/gormrepo"
)

// gormUpstreamAdapter 以只读方式批量读取上游初筛商品人工结论与最新有效利润测算。
type gormUpstreamAdapter struct {
	db *gorm.DB
}

// GetByASINs 获取按asins。
func (a *gormUpstreamAdapter) GetByASINs(ctx context.Context, wsID uint64, asins []string) (map[string]application.UpstreamSummary, error) {
	out := make(map[string]application.UpstreamSummary, len(asins))
	if len(asins) == 0 {
		return out, nil
	}

	var itemIDs []uint64
	asinByItemID := map[uint64]string{}
	type upstreamRow struct {
		ID               uint64
		ASIN             string
		ImageURL         string
		ManualStatus     string
		ProfitCalcStatus string
		LatestCalcID     *uint64
		ProfitMargin     *float64
		EstimatedProfit  *float64
		CategoryPath     string
		CategoryZh       string
		MainCategory     string
	}
	var missingCatIDs []uint64
	missingCatZhByID := map[uint64]string{}
	for _, chunk := range chunkStrings(asins, batchChunkSize) {
		var items []upstreamRow
		if err := a.db.WithContext(ctx).
			Scopes(gormrepo.ScreeningJoinedFrom(wsID)).
			Select("products.id, products.asin, products.image_url, products.category_zh, product_evaluations.manual_status, product_evaluations.profit_calc_status, product_evaluations.latest_calc_id, product_evaluations.profit_margin, product_evaluations.estimated_profit, products.category_path").
			Where("products.asin IN ?", chunk).
			Scan(&items).Error; err != nil {
			return nil, err
		}
		for _, it := range items {
			summary := application.UpstreamSummary{
				Matched:      true,
				CategoryPath: splitUpstreamCategoryPath(it.CategoryPath, "", it.CategoryZh),
			}
			if strings.TrimSpace(it.CategoryPath) == "" {
				missingCatIDs = append(missingCatIDs, it.ID)
				missingCatZhByID[it.ID] = it.CategoryZh
			}
			if it.ImageURL != "" {
				imageURL := it.ImageURL
				summary.ImageURL = &imageURL
			}
			if it.ManualStatus != "" {
				ms := it.ManualStatus
				summary.ManualStatus = &ms
			}
			if it.ProfitCalcStatus == "calculated" {
				if it.ProfitMargin != nil {
					if bp, ok := decimalFloatToBP(*it.ProfitMargin); ok {
						summary.ProfitMarginBP = &bp
					}
				}
				if it.EstimatedProfit != nil {
					if minor, ok := decimalFloatToMinor(*it.EstimatedProfit); ok {
						summary.UnitProfitMinor = &minor
					}
				}
			}
			out[it.ASIN] = summary
			itemIDs = append(itemIDs, it.ID)
			asinByItemID[it.ID] = it.ASIN
		}
	}

	// 仅对结构化 category_path 为空的极少数历史行按 ID 批量兜底补查 source_data，避免主查询触发大 JSON 溢出页 IO。
	if len(missingCatIDs) > 0 {
		type fallbackCatRow struct {
			ID           uint64
			CategoryPath string
			MainCategory string
		}
		for _, chunk := range chunkUint64s(missingCatIDs, batchChunkSize) {
			var fbRows []fallbackCatRow
			if err := a.db.WithContext(ctx).
				Table("products").
				Select("id, COALESCE(NULLIF(JSON_UNQUOTE(JSON_EXTRACT(source_data,'$.category_path')),'null'),'') AS category_path, COALESCE(NULLIF(JSON_UNQUOTE(JSON_EXTRACT(source_data,'$.main_category')),'null'),'') AS main_category").
				Where("workspace_id = ? AND marketplace = ? AND in_screening = ? AND deleted_at IS NULL AND id IN ?", wsID, "US", true, chunk).
				Scan(&fbRows).Error; err != nil {
				return nil, err
			}
			for _, fb := range fbRows {
				asin := asinByItemID[fb.ID]
				if asin == "" {
					continue
				}
				if summary, ok := out[asin]; ok {
					summary.CategoryPath = splitUpstreamCategoryPath(fb.CategoryPath, fb.MainCategory, missingCatZhByID[fb.ID])
					out[asin] = summary
				}
			}
		}
	}

	// 批量补齐最新有效初筛利润测算时间 calculated_at
	for _, chunk := range chunkUint64s(itemIDs, batchChunkSize) {
		var calcs []model.ProfitCalculation
		if err := a.db.WithContext(ctx).
			Select("profit_calculations.item_id, profit_calculations.updated_at AS created_at, profit_calculations.profit_margin, profit_calculations.estimated_profit").
			Joins("JOIN product_evaluations AS pe ON pe.latest_calc_id=profit_calculations.id AND pe.id=profit_calculations.evaluation_id AND pe.workspace_id=profit_calculations.workspace_id AND pe.marketplace=profit_calculations.marketplace AND pe.product_id=profit_calculations.item_id AND pe.deleted_at IS NULL").
			Where("pe.workspace_id=? AND pe.product_id IN ? AND profit_calculations.calc_kind=? AND pe.profit_calc_status='calculated'", wsID, chunk, model.CalcKindScreening).
			Find(&calcs).Error; err != nil {
			return nil, err
		}
		seen := map[uint64]bool{}
		for _, c := range calcs {
			if seen[c.ItemID] {
				continue
			}
			seen[c.ItemID] = true
			asin := asinByItemID[c.ItemID]
			summary := out[asin]
			ts := c.CreatedAt.UTC()
			summary.CalculatedAt = &ts
			if summary.ProfitMarginBP == nil {
				if bp, ok := decimalFloatToBP(c.ProfitMargin); ok {
					summary.ProfitMarginBP = &bp
				}
			}
			if summary.UnitProfitMinor == nil {
				if minor, ok := decimalFloatToMinor(c.EstimatedProfit); ok {
					summary.UnitProfitMinor = &minor
				}
			}
			out[asin] = summary
		}
	}

	return out, nil
}

// splitUpstreamCategoryPath 按与初筛分组复核一致的规则拆分商品类目路径。
func splitUpstreamCategoryPath(categoryPath, mainCategory, categoryZh string) []string {
	raw := strings.TrimSpace(categoryPath)
	if raw == "" {
		parts := []string{}
		for _, part := range []string{mainCategory, categoryZh} {
			if p := strings.TrimSpace(part); p != "" {
				parts = append(parts, p)
			}
		}
		raw = strings.Join(parts, ":")
	}
	if raw == "" {
		return nil
	}
	raw = strings.NewReplacer(">", ":", "›", ":").Replace(raw)
	segments := strings.Split(raw, ":")
	out := make([]string, 0, len(segments))
	for _, seg := range segments {
		if s := strings.TrimSpace(seg); s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// decimalFloatToBP 在基础设施层处理小数浮点数转换为基点。
func decimalFloatToBP(v float64) (int32, bool) {
	r, ok := new(big.Rat).SetString(fmt.Sprintf("%.4f", v))
	if !ok {
		return 0, false
	}
	scaled := new(big.Rat).Mul(r, big.NewRat(10000, 1))
	half := big.NewRat(1, 2)
	if scaled.Sign() >= 0 {
		scaled.Add(scaled, half)
	} else {
		scaled.Sub(scaled, half)
	}
	q := new(big.Int).Quo(scaled.Num(), scaled.Denom())
	if !q.IsInt64() {
		return 0, false
	}
	return int32(q.Int64()), true
}

// decimalFloatToMinor 在基础设施层处理小数浮点数转换为最小货币单位。
func decimalFloatToMinor(v float64) (int64, bool) {
	r, ok := new(big.Rat).SetString(fmt.Sprintf("%.2f", v))
	if !ok {
		return 0, false
	}
	scaled := new(big.Rat).Mul(r, big.NewRat(100, 1))
	half := big.NewRat(1, 2)
	if scaled.Sign() >= 0 {
		scaled.Add(scaled, half)
	} else {
		scaled.Sub(scaled, half)
	}
	q := new(big.Int).Quo(scaled.Num(), scaled.Denom())
	if !q.IsInt64() {
		return 0, false
	}
	return q.Int64(), true
}
