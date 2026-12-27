package marketdata

import (
	"context"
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

// NewKeywordRepo 创建跨场景共享的关键词与月度搜索量仓储。
func NewKeywordRepo(db *gorm.DB) appmarketdata.KeywordRepo {
	return &gormKeywordRepo{db: db}
}

// ---------------------------------------------------------------------------
// Keyword Repo (keywords & keyword_monthly_metrics)
// ---------------------------------------------------------------------------

type gormKeywordRepo struct {
	db *gorm.DB
}

// toKeywordFact 转换为关键词事实数据。
func toKeywordFact(m model.Keyword) md.KeywordFact {
	return md.KeywordFact{
		ID:                m.ID,
		WorkspaceID:       m.WorkspaceID,
		Marketplace:       m.Marketplace,
		Keyword:           m.Keyword,
		KeywordNormalized: m.KeywordNormalized,
		KeywordZh:         m.KeywordZh,
		Source:            m.Source,
		SourceAsOf:        m.SourceAsOf,
		ImportBatchID:     m.ImportBatchID,
		Revision:          m.Revision,
		FieldProvenance:   decodeProvenance(m.FieldProvenance),
		UpdatedAt:         m.UpdatedAt,
	}
}

// GetByID 获取按ID。
func (r *gormKeywordRepo) GetByID(ctx context.Context, wsID uint64, marketplace string, id uint64) (*md.KeywordFact, error) {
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
func (r *gormKeywordRepo) GetByIDs(ctx context.Context, wsID uint64, marketplace string, ids []uint64) (map[uint64]md.KeywordFact, error) {
	out := make(map[uint64]md.KeywordFact, len(ids))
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
func (r *gormKeywordRepo) GetByNormalizedList(ctx context.Context, wsID uint64, marketplace string, normalized []string) (map[string]md.KeywordFact, error) {
	out := make(map[string]md.KeywordFact, len(normalized))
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
func (r *gormKeywordRepo) LockByNormalizedList(ctx context.Context, wsID uint64, marketplace string, normalized []string) (map[string]md.KeywordFact, error) {
	out := make(map[string]md.KeywordFact, len(normalized))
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
func (r *gormKeywordRepo) EnsureKeyword(ctx context.Context, wsID uint64, marketplace string, display, normalized, source string, sourceAsOf *time.Time, batchID *uint64, now time.Time) (*md.KeywordFact, error) {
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

// UpdateKeywordTranslations 批量补齐关键词中文译文（仅填充空译文，不覆盖已有中文）。
func (r *gormKeywordRepo) UpdateKeywordTranslations(ctx context.Context, wsID uint64, marketplace string, updates map[uint64]string, now time.Time) (int32, error) {
	type kwUpdate struct {
		id uint64
		zh string
	}
	clean := make([]kwUpdate, 0, len(updates))
	for id, zh := range updates {
		zh = strings.TrimSpace(zh)
		if id == 0 || zh == "" {
			continue
		}
		clean = append(clean, kwUpdate{id: id, zh: zh})
	}
	if len(clean) == 0 {
		return 0, nil
	}
	var updated int32
	const chunkSize = 500
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for start := 0; start < len(clean); start += chunkSize {
			end := start + chunkSize
			if end > len(clean) {
				end = len(clean)
			}
			chunk := clean[start:end]
			var caseExpr strings.Builder
			args := make([]any, 0, len(chunk)*2)
			ids := make([]uint64, 0, len(chunk))
			caseExpr.WriteString("CASE id")
			for _, u := range chunk {
				caseExpr.WriteString(" WHEN ? THEN ?")
				args = append(args, u.id, u.zh)
				ids = append(ids, u.id)
			}
			caseExpr.WriteString(" END")
			res := tx.Model(&model.Keyword{}).
				Where("workspace_id = ? AND marketplace = ? AND id IN ? AND (keyword_zh IS NULL OR keyword_zh = '')", wsID, marketplace, ids).
				Updates(map[string]any{
					"keyword_zh": gorm.Expr(caseExpr.String(), args...),
					"revision":   gorm.Expr("revision + 1"),
					"updated_at": now,
				})
			if res.Error != nil {
				return translateErr(res.Error)
			}
			updated += int32(res.RowsAffected)
		}
		return nil
	})
	return updated, err
}

// Search 搜索相关数据。
func (r *gormKeywordRepo) Search(ctx context.Context, wsID uint64, marketplace, normalizedQuery string, afterNorm string, afterID uint64, limit int) ([]md.KeywordFact, error) {
	q := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ?", wsID, marketplace)
	if normalizedQuery != "" {
		like := "%" + escapeLikeLiteral(normalizedQuery) + "%"
		q = q.Where("(keyword_normalized LIKE ? ESCAPE '\\\\' OR keyword_zh LIKE ? ESCAPE '\\\\')", like, like)
	}
	if afterNorm != "" || afterID > 0 {
		q = q.Where("(keyword_normalized > ? OR (keyword_normalized = ? AND id > ?))", afterNorm, afterNorm, afterID)
	}
	var rows []model.Keyword
	if err := q.Order("keyword_normalized ASC, id ASC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	out := make([]md.KeywordFact, len(rows))
	for i, m := range rows {
		out[i] = toKeywordFact(m)
	}
	return out, nil
}

// toKeywordMonthlyFact 转换为关键词月度时序事实数据。
func toKeywordMonthlyFact(m model.KeywordMonthlyMetric) md.KeywordMonthlyFact {
	return md.KeywordMonthlyFact{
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
func (r *gormKeywordRepo) ListKeywordMonthlyByIDs(ctx context.Context, wsID uint64, marketplace string, keywordIDs []uint64, sinceMonth, endMonth time.Time) (map[uint64][]md.KeywordMonthlyFact, error) {
	out := make(map[uint64][]md.KeywordMonthlyFact, len(keywordIDs))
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
func (r *gormKeywordRepo) GetLatestKeywordMonthlyByIDs(ctx context.Context, wsID uint64, marketplace string, keywordIDs []uint64, endMonth time.Time) (map[uint64]md.KeywordMonthlyFact, error) {
	out := make(map[uint64]md.KeywordMonthlyFact, len(keywordIDs))
	table := (model.KeywordMonthlyMetric{}).TableName()
	for _, chunk := range chunkUint64s(keywordIDs, batchChunkSize) {
		var rows []model.KeywordMonthlyMetric
		sub := r.db.WithContext(ctx).
			Table(table).
			Select("*, ROW_NUMBER() OVER (PARTITION BY keyword_id ORDER BY stat_month DESC, id DESC) AS rn").
			Where("workspace_id = ? AND marketplace = ? AND keyword_id IN ? AND stat_month <= ? AND search_volume IS NOT NULL", wsID, marketplace, chunk, endMonth)
		if err := r.db.WithContext(ctx).
			Table("(?) AS ranked", sub).
			Where("rn = 1").
			Find(&rows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, m := range rows {
			out[m.KeywordID] = toKeywordMonthlyFact(m)
		}
	}
	return out, nil
}

// LockKeywordMonthly 加锁查询关键词月度时序。
func (r *gormKeywordRepo) LockKeywordMonthly(ctx context.Context, wsID uint64, marketplace string, keys []md.KeywordMonthlyKey) (map[md.KeywordMonthlyKey]md.KeywordMonthlyFact, error) {
	out := make(map[md.KeywordMonthlyKey]md.KeywordMonthlyFact, len(keys))
	idSet := map[uint64]bool{}
	keySet := make(map[md.KeywordMonthlyKey]bool, len(keys))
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
			k := md.KeywordMonthlyKey{KeywordID: m.KeywordID, StatMonth: m.StatMonth.Format("2006-01")}
			if !keySet[k] {
				continue
			}
			out[k] = toKeywordMonthlyFact(m)
		}
	}
	return out, nil
}

// SaveKeywordMonthlyFact 保存关键词月度时序事实数据。
func (r *gormKeywordRepo) SaveKeywordMonthlyFact(ctx context.Context, wsID uint64, marketplace string, fact md.KeywordMonthlyFact, isNew bool) error {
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
