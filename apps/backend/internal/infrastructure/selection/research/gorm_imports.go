package infrastructure

import (
	"context"
	"fmt"
	"time"

	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"seller-ops/backend/internal/application/selection/research"
	"seller-ops/backend/internal/model"
)

type gormImportRepo struct {
	db *gorm.DB
}

// toImportBatchRecord 将统一 import_tasks 中的调研批次转换为应用层记录。
func toImportBatchRecord(m model.ImportTask) application.ImportBatchRecord {
	var exp time.Time
	if m.ExpiresAt != nil {
		exp = *m.ExpiresAt
	}
	pubID := uint64(0)
	if m.ResearchBatchPublicID != nil {
		pubID = *m.ResearchBatchPublicID
	}
	return application.ImportBatchRecord{
		ID:                   pubID,
		WorkspaceID:          m.WorkspaceID,
		Marketplace:          m.Marketplace,
		Kind:                 m.ImportKind,
		FileName:             m.FileName,
		FileSHA256:           m.FileSHA256,
		MappingVersion:       m.MappingVersion,
		MappingJSON:          m.MappingJSON,
		NormalizationVersion: m.NormalizationVersion,
		Status:               m.Status,
		PreviewTokenHash:     m.PreviewTokenHash,
		ExpiresAt:            exp,
		RowCount:             int32(m.TotalRows),
		ErrorCount:           int32(m.FailedRows),
		ConflictCount:        m.ConflictCount,
		CreatedBy:            m.OperatorID,
		ConfirmedBy:          m.ConfirmedBy,
		CommittedAt:          m.CommittedAt,
		SummaryJSON:          m.SummaryJSON,
		CreatedAt:            m.CreatedAt,
		UpdatedAt:            m.UpdatedAt,
	}
}

// toImportRowRecord 将统一 import_records 中的调研行转换为应用层记录。
func toImportRowRecord(m model.ImportRecord, publicBatchID uint64) application.ImportRowRecord {
	return application.ImportRowRecord{
		ID:             m.ID,
		WorkspaceID:    m.WorkspaceID,
		Marketplace:    m.Marketplace,
		BatchID:        publicBatchID,
		RowNumber:      int32(m.RowNo),
		EntityKey:      m.EntityKey,
		NormalizedJSON: m.NormalizedJSON,
		BaseRevision:   m.BaseRevision,
		Action:         m.Action,
		IssuesJSON:     m.IssuesJSON,
		Resolution:     m.Resolution,
	}
}

// resolveResearchTaskByPublicID 严格按永久公开调研批次 ID 解析物理 import_tasks 记录。
func (r *gormImportRepo) resolveResearchTaskByPublicID(ctx context.Context, wsID uint64, marketplace string, batchPublicID uint64, forUpdate bool) (*model.ImportTask, error) {
	q := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND import_kind <> ? AND research_batch_public_id = ?", wsID, marketplace, model.ImportKindScreening, batchPublicID)
	if forUpdate {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var m model.ImportTask
	if err := q.First(&m).Error; err != nil {
		return nil, err
	}
	return &m, nil
}

// CreateBatchWithRows 创建批次附带明细行。
func (r *gormImportRepo) CreateBatchWithRows(ctx context.Context, batch *application.ImportBatchRecord, rows []application.ImportRowRecord) error {
	exp := batch.ExpiresAt
	var physicalTaskID uint64
	pubID, err := withPublicIDRetry(ctx, r.db, "import_tasks", "research_batch_public_id", "uk_imp_task_research_public_id", func(candidate uint64) error {
		p := candidate
		mBatch := model.ImportTask{
			ResearchBatchPublicID: &p,
			WorkspaceID:           batch.WorkspaceID,
			Marketplace:           batch.Marketplace,
			ImportKind:            batch.Kind,
			TaskNo:                fmt.Sprintf("RES-IMP-%d", p),
			FileName:              batch.FileName,
			SourceType:            "research",
			Status:                batch.Status,
			TotalRows:             int(batch.RowCount),
			FailedRows:            int(batch.ErrorCount),
			OperatorID:            batch.CreatedBy,
			FileSHA256:            batch.FileSHA256,
			MappingVersion:        batch.MappingVersion,
			MappingJSON:           datatypes.JSON(batch.MappingJSON),
			NormalizationVersion:  batch.NormalizationVersion,
			PreviewTokenHash:      batch.PreviewTokenHash,
			ExpiresAt:             &exp,
			ConflictCount:         batch.ConflictCount,
			SummaryJSON:           datatypes.JSON(batch.SummaryJSON),
			CreatedAt:             batch.CreatedAt,
			UpdatedAt:             batch.UpdatedAt,
		}
		if err := r.db.WithContext(ctx).Create(&mBatch).Error; err != nil {
			return err
		}
		physicalTaskID = mBatch.ID
		return nil
	})
	if err != nil {
		return translateErr(err)
	}
	batch.ID = pubID
	if len(rows) == 0 {
		return nil
	}
	mRows := make([]model.ImportRecord, len(rows))
	for i, row := range rows {
		mRows[i] = model.ImportRecord{
			RecordKind:     model.RecordKindResearch,
			WorkspaceID:    batch.WorkspaceID,
			Marketplace:    batch.Marketplace,
			TaskID:         physicalTaskID,
			RowNo:          int(row.RowNumber),
			Status:         row.Action,
			EntityKey:      row.EntityKey,
			NormalizedJSON: datatypes.JSON(row.NormalizedJSON),
			BaseRevision:   row.BaseRevision,
			Action:         row.Action,
			IssuesJSON:     datatypes.JSON(row.IssuesJSON),
			Resolution:     row.Resolution,
			CreatedAt:      batch.CreatedAt,
			UpdatedAt:      batch.CreatedAt,
		}
	}
	if err := r.db.WithContext(ctx).CreateInBatches(mRows, batchChunkSize).Error; err != nil {
		return translateErr(err)
	}
	return nil
}

// GetBatch 获取批次。
func (r *gormImportRepo) GetBatch(ctx context.Context, wsID uint64, marketplace string, batchID uint64) (*application.ImportBatchRecord, error) {
	m, err := r.resolveResearchTaskByPublicID(ctx, wsID, marketplace, batchID, false)
	if err != nil {
		return nil, translateErr(err)
	}
	rec := toImportBatchRecord(*m)
	return &rec, nil
}

// GetBatchForUpdate 获取批次用于更新。
func (r *gormImportRepo) GetBatchForUpdate(ctx context.Context, wsID uint64, marketplace string, batchID uint64) (*application.ImportBatchRecord, error) {
	m, err := r.resolveResearchTaskByPublicID(ctx, wsID, marketplace, batchID, true)
	if err != nil {
		return nil, translateErr(err)
	}
	rec := toImportBatchRecord(*m)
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
	task, err := r.resolveResearchTaskByPublicID(ctx, wsID, marketplace, batchID, false)
	if err != nil {
		return nil, translateErr(err)
	}
	var rows []model.ImportRecord
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND record_kind = ? AND task_id = ?", wsID, marketplace, model.RecordKindResearch, task.ID).
		Clauses(clause.OrderBy{Columns: []clause.OrderByColumn{{Column: clause.Column{Name: "row_no"}}}}).
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	out := make([]application.ImportRowRecord, len(rows))
	for i, m := range rows {
		out[i] = toImportRowRecord(m, batchID)
	}
	return out, nil
}

// ListAllRows 查询列表：全部明细行。
func (r *gormImportRepo) ListAllRows(ctx context.Context, wsID uint64, marketplace string, batchID uint64) ([]application.ImportRowRecord, error) {
	task, err := r.resolveResearchTaskByPublicID(ctx, wsID, marketplace, batchID, false)
	if err != nil {
		return nil, translateErr(err)
	}
	var rows []model.ImportRecord
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND record_kind = ? AND task_id = ?", wsID, marketplace, model.RecordKindResearch, task.ID).
		Clauses(clause.OrderBy{Columns: []clause.OrderByColumn{{Column: clause.Column{Name: "row_no"}}}}).
		Find(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	out := make([]application.ImportRowRecord, len(rows))
	for i, m := range rows {
		out[i] = toImportRowRecord(m, batchID)
	}
	return out, nil
}

// UpdateRowsAndBatchCounts 更新明细行与批次counts。
func (r *gormImportRepo) UpdateRowsAndBatchCounts(ctx context.Context, batch *application.ImportBatchRecord, updatedRows []application.ImportRowRecord) error {
	task, err := r.resolveResearchTaskByPublicID(ctx, batch.WorkspaceID, batch.Marketplace, batch.ID, false)
	if err != nil {
		return translateErr(err)
	}
	for _, row := range updatedRows {
		if err := r.db.WithContext(ctx).
			Model(&model.ImportRecord{}).
			Where("workspace_id = ? AND marketplace = ? AND record_kind = ? AND task_id = ? AND row_no = ?", batch.WorkspaceID, batch.Marketplace, model.RecordKindResearch, task.ID, int(row.RowNumber)).
			Updates(map[string]any{
				"action":      row.Action,
				"status":      row.Action,
				"issues_json": datatypes.JSON(row.IssuesJSON),
				"resolution":  row.Resolution,
			}).Error; err != nil {
			return translateErr(err)
		}
	}
	return translateErr(r.db.WithContext(ctx).
		Model(&model.ImportTask{}).
		Where("id = ?", task.ID).
		Updates(map[string]any{
			"failed_rows":    int(batch.ErrorCount),
			"conflict_count": batch.ConflictCount,
			"summary_json":   datatypes.JSON(batch.SummaryJSON),
			"updated_at":     batch.UpdatedAt,
		}).Error)
}

// MarkBatchCommitted 标记批次已提交。
func (r *gormImportRepo) MarkBatchCommitted(ctx context.Context, wsID uint64, marketplace string, batchID uint64, confirmedBy string, committedAt time.Time, summaryJSON []byte) error {
	return translateErr(r.db.WithContext(ctx).
		Model(&model.ImportTask{}).
		Where("workspace_id = ? AND marketplace = ? AND import_kind <> ? AND research_batch_public_id = ?", wsID, marketplace, model.ImportKindScreening, batchID).
		Updates(map[string]any{
			"status":       "committed",
			"confirmed_by": confirmedBy,
			"committed_at": committedAt,
			"summary_json": datatypes.JSON(summaryJSON),
			"updated_at":   committedAt,
		}).Error)
}
