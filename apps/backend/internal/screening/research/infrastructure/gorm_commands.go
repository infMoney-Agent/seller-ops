package infrastructure

import (
	"context"
	"errors"

	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"seller-ops/backend/internal/model"
	"seller-ops/backend/internal/screening/research/application"
	"seller-ops/backend/internal/screening/research/domain"
)

type gormResearchRepo struct {
	db *gorm.DB
}

func toDomainAggregate(m model.ResearchRecord) domain.ResearchAggregate {
	return domain.ResearchAggregate{
		ID:              m.ID,
		WorkspaceID:     m.WorkspaceID,
		Marketplace:     m.Marketplace,
		TargetASIN:      m.TargetASIN,
		Status:          domain.Status(m.Status),
		NoteTrend:       m.NoteTrend,
		NoteDiff:        m.NoteDiff,
		NoteSummary:     m.NoteSummary,
		Version:         m.Version,
		UpdatedBy:       m.UpdatedBy,
		LastConcludedAt: m.LastConcludedAt,
		UpdatedAt:       m.UpdatedAt,
	}
}

func (r *gormResearchRepo) CountForUpdate(ctx context.Context, wsID uint64, marketplace string) (int64, error) {
	// 锁定当前空间站点的已有调研行以串行执行 2,000 条容量校验
	var ids []uint64
	if err := r.db.WithContext(ctx).
		Model(&model.ResearchRecord{}).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("workspace_id = ? AND marketplace = ?", wsID, marketplace).
		Pluck("id", &ids).Error; err != nil {
		return 0, translateErr(err)
	}
	return int64(len(ids)), nil
}

func (r *gormResearchRepo) GetByASIN(ctx context.Context, wsID uint64, marketplace, asin string) (*domain.ResearchAggregate, error) {
	var row model.ResearchRecord
	err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND target_asin = ?", wsID, marketplace, asin).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, translateErr(err)
	}
	agg := toDomainAggregate(row)
	return &agg, nil
}

func (r *gormResearchRepo) GetByIDForUpdate(ctx context.Context, wsID uint64, marketplace string, id uint64) (*domain.ResearchAggregate, error) {
	var row model.ResearchRecord
	err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("workspace_id = ? AND marketplace = ? AND id = ?", wsID, marketplace, id).
		First(&row).Error
	if err != nil {
		return nil, translateErr(err)
	}
	agg := toDomainAggregate(row)
	return &agg, nil
}

func (r *gormResearchRepo) GetByID(ctx context.Context, wsID uint64, marketplace string, id uint64) (*domain.ResearchAggregate, error) {
	var row model.ResearchRecord
	err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND id = ?", wsID, marketplace, id).
		First(&row).Error
	if err != nil {
		return nil, translateErr(err)
	}
	agg := toDomainAggregate(row)
	return &agg, nil
}

func (r *gormResearchRepo) ListAll(ctx context.Context, wsID uint64, marketplace string) ([]domain.ResearchAggregate, error) {
	var rows []model.ResearchRecord
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ?", wsID, marketplace).
		Order("updated_at DESC, id DESC").
		Limit(domain.MaxResearchPerScope + 1).
		Find(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	out := make([]domain.ResearchAggregate, len(rows))
	for i, m := range rows {
		out[i] = toDomainAggregate(m)
	}
	return out, nil
}

func (r *gormResearchRepo) CreateRecord(ctx context.Context, rec *domain.ResearchAggregate) error {
	row := model.ResearchRecord{
		WorkspaceID:     rec.WorkspaceID,
		Marketplace:     rec.Marketplace,
		TargetASIN:      rec.TargetASIN,
		Status:          string(rec.Status),
		NoteTrend:       rec.NoteTrend,
		NoteDiff:        rec.NoteDiff,
		NoteSummary:     rec.NoteSummary,
		Version:         rec.Version,
		UpdatedBy:       rec.UpdatedBy,
		LastConcludedAt: rec.LastConcludedAt,
		CreatedAt:       rec.UpdatedAt,
		UpdatedAt:       rec.UpdatedAt,
	}
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		return translateErr(err)
	}
	rec.ID = row.ID
	return nil
}

func (r *gormResearchRepo) UpdateRecordVersioned(ctx context.Context, rec *domain.ResearchAggregate, expectedVersion uint64) error {
	res := r.db.WithContext(ctx).
		Model(&model.ResearchRecord{}).
		Where("id = ? AND workspace_id = ? AND marketplace = ? AND version = ?", rec.ID, rec.WorkspaceID, rec.Marketplace, expectedVersion).
		Updates(map[string]any{
			"status":            string(rec.Status),
			"note_trend":        rec.NoteTrend,
			"note_diff":         rec.NoteDiff,
			"note_summary":      rec.NoteSummary,
			"version":           rec.Version,
			"updated_by":        rec.UpdatedBy,
			"last_concluded_at": rec.LastConcludedAt,
			"updated_at":        rec.UpdatedAt,
		})
	if res.Error != nil {
		return translateErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.Aborted(domain.ReasonVersionConflict, "数据版本冲突，请刷新后重试", nil)
	}
	return nil
}

func (r *gormResearchRepo) ListCompetitors(ctx context.Context, wsID uint64, marketplace string, researchID uint64) ([]domain.CompetitorRel, error) {
	var rows []model.ResearchCompetitor
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND research_id = ?", wsID, marketplace, researchID).
		Order("sort_order ASC, id ASC").
		Find(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	out := make([]domain.CompetitorRel, len(rows))
	for i, c := range rows {
		out[i] = domain.CompetitorRel{
			ID:             c.ID,
			CompetitorASIN: c.CompetitorASIN,
			Role:           domain.Role(c.Role),
			IsSelected:     c.IsSelected,
			SortOrder:      c.SortOrder,
		}
	}
	return out, nil
}

func (r *gormResearchRepo) ListCompetitorsByResearchIDs(ctx context.Context, wsID uint64, marketplace string, researchIDs []uint64) (map[uint64][]domain.CompetitorRel, error) {
	out := make(map[uint64][]domain.CompetitorRel, len(researchIDs))
	for _, chunk := range chunkUint64s(researchIDs, batchChunkSize) {
		var rows []model.ResearchCompetitor
		if err := r.db.WithContext(ctx).
			Where("workspace_id = ? AND marketplace = ? AND research_id IN ?", wsID, marketplace, chunk).
			Order("sort_order ASC, id ASC").
			Find(&rows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, c := range rows {
			out[c.ResearchID] = append(out[c.ResearchID], domain.CompetitorRel{
				ID:             c.ID,
				CompetitorASIN: c.CompetitorASIN,
				Role:           domain.Role(c.Role),
				IsSelected:     c.IsSelected,
				SortOrder:      c.SortOrder,
			})
		}
	}
	return out, nil
}

func (r *gormResearchRepo) UpsertCompetitor(ctx context.Context, wsID uint64, marketplace string, researchID uint64, rel domain.CompetitorRel) error {
	row := model.ResearchCompetitor{
		WorkspaceID:    wsID,
		Marketplace:    marketplace,
		ResearchID:     researchID,
		CompetitorASIN: rel.CompetitorASIN,
		Role:           string(rel.Role),
		IsSelected:     rel.IsSelected,
		SortOrder:      rel.SortOrder,
	}
	err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "workspace_id"}, {Name: "marketplace"}, {Name: "research_id"}, {Name: "competitor_asin"},
		},
		DoUpdates: clause.Assignments(map[string]any{
			"role":        string(rel.Role),
			"is_selected": rel.IsSelected,
			"sort_order":  rel.SortOrder,
		}),
	}).Create(&row).Error
	return translateErr(err)
}

func (r *gormResearchRepo) DeleteCompetitor(ctx context.Context, wsID uint64, marketplace string, researchID uint64, asin string) (bool, error) {
	res := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND research_id = ? AND competitor_asin = ?", wsID, marketplace, researchID, asin).
		Delete(&model.ResearchCompetitor{})
	if res.Error != nil {
		return false, translateErr(res.Error)
	}
	return res.RowsAffected > 0, nil
}

func (r *gormResearchRepo) ListKeywordLinks(ctx context.Context, wsID uint64, marketplace string, researchID uint64) ([]domain.KeywordLinkRel, error) {
	var rows []model.ResearchKeywordLink
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND research_id = ?", wsID, marketplace, researchID).
		Order("rank_order ASC, id ASC").
		Find(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	out := make([]domain.KeywordLinkRel, len(rows))
	for i, l := range rows {
		out[i] = domain.KeywordLinkRel{
			ID:             l.ID,
			KeywordID:      l.KeywordID,
			RankOrder:      l.RankOrder,
			TrafficShareBP: l.TrafficShareBP,
			TrafficAsOf:    l.TrafficAsOf,
			IsVisible:      l.IsVisible,
		}
	}
	return out, nil
}

func (r *gormResearchRepo) ListKeywordLinksByResearchIDs(ctx context.Context, wsID uint64, marketplace string, researchIDs []uint64) (map[uint64][]domain.KeywordLinkRel, error) {
	out := make(map[uint64][]domain.KeywordLinkRel, len(researchIDs))
	for _, chunk := range chunkUint64s(researchIDs, batchChunkSize) {
		var rows []model.ResearchKeywordLink
		if err := r.db.WithContext(ctx).
			Where("workspace_id = ? AND marketplace = ? AND research_id IN ?", wsID, marketplace, chunk).
			Order("rank_order ASC, id ASC").
			Find(&rows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, l := range rows {
			out[l.ResearchID] = append(out[l.ResearchID], domain.KeywordLinkRel{
				ID:             l.ID,
				KeywordID:      l.KeywordID,
				RankOrder:      l.RankOrder,
				TrafficShareBP: l.TrafficShareBP,
				TrafficAsOf:    l.TrafficAsOf,
				IsVisible:      l.IsVisible,
			})
		}
	}
	return out, nil
}

func (r *gormResearchRepo) CreateKeywordLink(ctx context.Context, wsID uint64, marketplace string, researchID uint64, rel domain.KeywordLinkRel) error {
	row := model.ResearchKeywordLink{
		WorkspaceID:    wsID,
		Marketplace:    marketplace,
		ResearchID:     researchID,
		KeywordID:      rel.KeywordID,
		RankOrder:      rel.RankOrder,
		TrafficShareBP: rel.TrafficShareBP,
		TrafficAsOf:    rel.TrafficAsOf,
		IsVisible:      rel.IsVisible,
	}
	return translateErr(r.db.WithContext(ctx).Create(&row).Error)
}

func (r *gormResearchRepo) DeleteKeywordLink(ctx context.Context, wsID uint64, marketplace string, researchID uint64, keywordID uint64) (bool, error) {
	res := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND research_id = ? AND keyword_id = ?", wsID, marketplace, researchID, keywordID).
		Delete(&model.ResearchKeywordLink{})
	if res.Error != nil {
		return false, translateErr(res.Error)
	}
	return res.RowsAffected > 0, nil
}

func (r *gormResearchRepo) UpdateKeywordVisibility(ctx context.Context, wsID uint64, marketplace string, researchID uint64, keywordID uint64, visible bool) (bool, error) {
	res := r.db.WithContext(ctx).
		Model(&model.ResearchKeywordLink{}).
		Where("workspace_id = ? AND marketplace = ? AND research_id = ? AND keyword_id = ?", wsID, marketplace, researchID, keywordID).
		Updates(map[string]any{"is_visible": visible})
	if res.Error != nil {
		return false, translateErr(res.Error)
	}
	return res.RowsAffected > 0, nil
}

func (r *gormResearchRepo) UpdateKeywordRanks(ctx context.Context, wsID uint64, marketplace string, researchID uint64, links []domain.KeywordLinkRel) error {
	for _, l := range links {
		if err := r.db.WithContext(ctx).
			Model(&model.ResearchKeywordLink{}).
			Where("workspace_id = ? AND marketplace = ? AND research_id = ? AND keyword_id = ?", wsID, marketplace, researchID, l.KeywordID).
			Updates(map[string]any{"rank_order": l.RankOrder}).Error; err != nil {
			return translateErr(err)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Audit Repo
// ---------------------------------------------------------------------------

type gormAuditRepo struct {
	db *gorm.DB
}

func (r *gormAuditRepo) GetByOperationID(ctx context.Context, wsID uint64, marketplace string, researchID uint64, opID string) (*application.AuditLogEntry, error) {
	var row model.ResearchLog
	err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND research_id = ? AND operation_id = ?", wsID, marketplace, researchID, opID).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, translateErr(err)
	}
	return &application.AuditLogEntry{
		ID:               row.ID,
		WorkspaceID:      row.WorkspaceID,
		Marketplace:      row.Marketplace,
		ResearchID:       row.ResearchID,
		OperationID:      row.OperationID,
		CommandType:      row.CommandType,
		RequestHash:      row.RequestHash,
		ActorID:          row.ActorID,
		ActorDisplayName: row.ActorDisplayName,
		BeforeJSON:       row.BeforeJSON,
		AfterJSON:        row.AfterJSON,
		ResultJSON:       row.ResultJSON,
		ResultVersion:    row.ResultVersion,
		CreatedAt:        row.CreatedAt,
	}, nil
}

func (r *gormAuditRepo) CreateLog(ctx context.Context, entry *application.AuditLogEntry) error {
	row := model.ResearchLog{
		WorkspaceID:      entry.WorkspaceID,
		Marketplace:      entry.Marketplace,
		ResearchID:       entry.ResearchID,
		OperationID:      entry.OperationID,
		CommandType:      entry.CommandType,
		RequestHash:      entry.RequestHash,
		ActorID:          entry.ActorID,
		ActorDisplayName: entry.ActorDisplayName,
		BeforeJSON:       datatypes.JSON(entry.BeforeJSON),
		AfterJSON:        datatypes.JSON(entry.AfterJSON),
		ResultJSON:       datatypes.JSON(entry.ResultJSON),
		ResultVersion:    entry.ResultVersion,
		CreatedAt:        entry.CreatedAt,
	}
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		return translateErr(err)
	}
	entry.ID = row.ID
	return nil
}

func (r *gormAuditRepo) ListLogs(ctx context.Context, wsID uint64, marketplace string, researchID uint64, beforeID uint64, limit int) ([]application.AuditLogEntry, error) {
	q := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND research_id = ?", wsID, marketplace, researchID)
	if beforeID > 0 {
		q = q.Where("id < ?", beforeID)
	}
	var rows []model.ResearchLog
	if err := q.Order("id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	out := make([]application.AuditLogEntry, len(rows))
	for i, row := range rows {
		out[i] = application.AuditLogEntry{
			ID:               row.ID,
			WorkspaceID:      row.WorkspaceID,
			Marketplace:      row.Marketplace,
			ResearchID:       row.ResearchID,
			OperationID:      row.OperationID,
			CommandType:      row.CommandType,
			RequestHash:      row.RequestHash,
			ActorID:          row.ActorID,
			ActorDisplayName: row.ActorDisplayName,
			BeforeJSON:       row.BeforeJSON,
			AfterJSON:        row.AfterJSON,
			ResultJSON:       row.ResultJSON,
			ResultVersion:    row.ResultVersion,
			CreatedAt:        row.CreatedAt,
		}
	}
	return out, nil
}
