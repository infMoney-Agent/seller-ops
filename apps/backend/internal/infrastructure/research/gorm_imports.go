package infrastructure

import (
	"context"
	"time"

	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"seller-ops/backend/internal/application/research"
	"seller-ops/backend/internal/model"
)

type gormImportRepo struct {
	db *gorm.DB
}

// toImportBatchRecord 转换为导入批次主记录。
func toImportBatchRecord(m model.ResearchImportBatch) application.ImportBatchRecord {
	return application.ImportBatchRecord{
		ID:                   m.ID,
		WorkspaceID:          m.WorkspaceID,
		Marketplace:          m.Marketplace,
		Kind:                 m.Kind,
		FileName:             m.FileName,
		FileSHA256:           m.FileSHA256,
		MappingVersion:       m.MappingVersion,
		MappingJSON:          m.MappingJSON,
		NormalizationVersion: m.NormalizationVersion,
		Status:               m.Status,
		PreviewTokenHash:     m.PreviewTokenHash,
		ExpiresAt:            m.ExpiresAt,
		RowCount:             m.RowCount,
		ErrorCount:           m.ErrorCount,
		ConflictCount:        m.ConflictCount,
		CreatedBy:            m.CreatedBy,
		ConfirmedBy:          m.ConfirmedBy,
		CommittedAt:          m.CommittedAt,
		SummaryJSON:          m.SummaryJSON,
		CreatedAt:            m.CreatedAt,
		UpdatedAt:            m.UpdatedAt,
	}
}

// toImportRowRecord 转换为导入明细行主记录。
func toImportRowRecord(m model.ResearchImportRow) application.ImportRowRecord {
	return application.ImportRowRecord{
		ID:             m.ID,
		WorkspaceID:    m.WorkspaceID,
		Marketplace:    m.Marketplace,
		BatchID:        m.BatchID,
		RowNumber:      m.RowNumber,
		EntityKey:      m.EntityKey,
		NormalizedJSON: m.NormalizedJSON,
		BaseRevision:   m.BaseRevision,
		Action:         m.Action,
		IssuesJSON:     m.IssuesJSON,
		Resolution:     m.Resolution,
	}
}

// CreateBatchWithRows 创建批次附带明细行。
func (r *gormImportRepo) CreateBatchWithRows(ctx context.Context, batch *application.ImportBatchRecord, rows []application.ImportRowRecord) error {
	mBatch := model.ResearchImportBatch{
		WorkspaceID:          batch.WorkspaceID,
		Marketplace:          batch.Marketplace,
		Kind:                 batch.Kind,
		FileName:             batch.FileName,
		FileSHA256:           batch.FileSHA256,
		MappingVersion:       batch.MappingVersion,
		MappingJSON:          datatypes.JSON(batch.MappingJSON),
		NormalizationVersion: batch.NormalizationVersion,
		Status:               batch.Status,
		PreviewTokenHash:     batch.PreviewTokenHash,
		ExpiresAt:            batch.ExpiresAt,
		RowCount:             batch.RowCount,
		ErrorCount:           batch.ErrorCount,
		ConflictCount:        batch.ConflictCount,
		CreatedBy:            batch.CreatedBy,
		SummaryJSON:          datatypes.JSON(batch.SummaryJSON),
		CreatedAt:            batch.CreatedAt,
		UpdatedAt:            batch.UpdatedAt,
	}
	if err := r.db.WithContext(ctx).Create(&mBatch).Error; err != nil {
		return translateErr(err)
	}
	batch.ID = mBatch.ID
	if len(rows) == 0 {
		return nil
	}
	mRows := make([]model.ResearchImportRow, len(rows))
	for i, row := range rows {
		mRows[i] = model.ResearchImportRow{
			WorkspaceID:    batch.WorkspaceID,
			Marketplace:    batch.Marketplace,
			BatchID:        batch.ID,
			RowNumber:      row.RowNumber,
			EntityKey:      row.EntityKey,
			NormalizedJSON: datatypes.JSON(row.NormalizedJSON),
			BaseRevision:   row.BaseRevision,
			Action:         row.Action,
			IssuesJSON:     datatypes.JSON(row.IssuesJSON),
			Resolution:     row.Resolution,
		}
	}
	if err := r.db.WithContext(ctx).CreateInBatches(mRows, batchChunkSize).Error; err != nil {
		return translateErr(err)
	}
	return nil
}

// GetBatch 获取批次。
func (r *gormImportRepo) GetBatch(ctx context.Context, wsID uint64, marketplace string, batchID uint64) (*application.ImportBatchRecord, error) {
	var m model.ResearchImportBatch
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND id = ?", wsID, marketplace, batchID).
		First(&m).Error; err != nil {
		return nil, translateErr(err)
	}
	rec := toImportBatchRecord(m)
	return &rec, nil
}

// GetBatchForUpdate 获取批次用于更新。
func (r *gormImportRepo) GetBatchForUpdate(ctx context.Context, wsID uint64, marketplace string, batchID uint64) (*application.ImportBatchRecord, error) {
	var m model.ResearchImportBatch
	if err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("workspace_id = ? AND marketplace = ? AND id = ?", wsID, marketplace, batchID).
		First(&m).Error; err != nil {
		return nil, translateErr(err)
	}
	rec := toImportBatchRecord(m)
	return &rec, nil
}

// ListRows 查询列表：明细行。
func (r *gormImportRepo) ListRows(ctx context.Context, wsID uint64, marketplace string, batchID uint64, page, pageSize int) ([]application.ImportRowRecord, error) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 50
	}
	if pageSize > 100 {
		pageSize = 100
	}
	var rows []model.ResearchImportRow
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND batch_id = ?", wsID, marketplace, batchID).
		Clauses(clause.OrderBy{Columns: []clause.OrderByColumn{{Column: clause.Column{Name: "row_number"}}}}).
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	out := make([]application.ImportRowRecord, len(rows))
	for i, m := range rows {
		out[i] = toImportRowRecord(m)
	}
	return out, nil
}

// ListAllRows 查询列表：全部明细行。
func (r *gormImportRepo) ListAllRows(ctx context.Context, wsID uint64, marketplace string, batchID uint64) ([]application.ImportRowRecord, error) {
	var rows []model.ResearchImportRow
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND batch_id = ?", wsID, marketplace, batchID).
		Clauses(clause.OrderBy{Columns: []clause.OrderByColumn{{Column: clause.Column{Name: "row_number"}}}}).
		Find(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	out := make([]application.ImportRowRecord, len(rows))
	for i, m := range rows {
		out[i] = toImportRowRecord(m)
	}
	return out, nil
}

// UpdateRowsAndBatchCounts 更新明细行与批次counts。
func (r *gormImportRepo) UpdateRowsAndBatchCounts(ctx context.Context, batch *application.ImportBatchRecord, updatedRows []application.ImportRowRecord) error {
	for _, row := range updatedRows {
		if err := r.db.WithContext(ctx).
			Model(&model.ResearchImportRow{}).
			Where("workspace_id = ? AND marketplace = ? AND batch_id = ? AND `row_number` = ?", batch.WorkspaceID, batch.Marketplace, batch.ID, row.RowNumber).
			Updates(map[string]any{
				"action":      row.Action,
				"issues_json": datatypes.JSON(row.IssuesJSON),
				"resolution":  row.Resolution,
			}).Error; err != nil {
			return translateErr(err)
		}
	}
	return translateErr(r.db.WithContext(ctx).
		Model(&model.ResearchImportBatch{}).
		Where("workspace_id = ? AND marketplace = ? AND id = ?", batch.WorkspaceID, batch.Marketplace, batch.ID).
		Updates(map[string]any{
			"conflict_count": batch.ConflictCount,
			"summary_json":   datatypes.JSON(batch.SummaryJSON),
			"updated_at":     batch.UpdatedAt,
		}).Error)
}

// MarkBatchCommitted 标记批次已提交。
func (r *gormImportRepo) MarkBatchCommitted(ctx context.Context, wsID uint64, marketplace string, batchID uint64, confirmedBy string, committedAt time.Time, summaryJSON []byte) error {
	return translateErr(r.db.WithContext(ctx).
		Model(&model.ResearchImportBatch{}).
		Where("workspace_id = ? AND marketplace = ? AND id = ?", wsID, marketplace, batchID).
		Updates(map[string]any{
			"status":       "committed",
			"confirmed_by": confirmedBy,
			"committed_at": committedAt,
			"summary_json": datatypes.JSON(summaryJSON),
			"updated_at":   committedAt,
		}).Error)
}
