package infrastructure

import (
	"context"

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

type gormResearchRepo struct {
	rejectionSource *uint64
	db              *gorm.DB
}

// ListEvaluationStatesByASINs 加载商品库投影和派生调研/联动状态。
func (r *gormResearchRepo) ListEvaluationStatesByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string) (map[string]application.CompetitorEvalState, error) {
	out := make(map[string]application.CompetitorEvalState, len(asins))
	if len(asins) == 0 {
		return out, nil
	}
	var rows []struct {
		ASIN           string
		HasResearch    bool
		ResearchStatus string
		InScreening    bool
		ManualStatus   string
	}
	if err := r.db.WithContext(ctx).
		Table("product_evaluations AS pe").
		Select("pe.asin, CASE WHEN rm.product_id IS NOT NULL THEN 1 ELSE 0 END AS has_research, CASE WHEN rm.product_id IS NOT NULL THEN rm.research_status WHEN pe.linked_rejected_at IS NOT NULL THEN 'rejected' ELSE 'pending' END AS research_status, pe.in_screening, pe.manual_status").
		Joins(`LEFT JOIN (
			SELECT
				ri.product_id,
				SUBSTRING_INDEX(
					GROUP_CONCAT(
						COALESCE(rc.status, rs.status)
						ORDER BY (CASE COALESCE(rc.status, rs.status)
							WHEN 'approved' THEN 3
							WHEN 'in_progress' THEN 2
							WHEN 'pending' THEN 2
							WHEN 'rejected' THEN 1
							ELSE 0 END) DESC,
							COALESCE(rc.updated_at, rs.updated_at) DESC
						SEPARATOR ','
					), ',', 1
				) AS research_status
			FROM research_items AS ri
			JOIN researches AS rs ON rs.id = ri.research_id
				AND rs.workspace_id = ? AND rs.marketplace = ? AND rs.archived_at IS NULL
			LEFT JOIN research_relations AS rr ON rr.active_child_id = rs.id
				AND rr.workspace_id = rs.workspace_id AND rr.marketplace = rs.marketplace
			LEFT JOIN researches AS rc ON rc.id = rr.parent_research_id
				AND rc.workspace_id = rs.workspace_id AND rc.marketplace = rs.marketplace AND rc.archived_at IS NULL
			WHERE ri.removed_at IS NULL
			GROUP BY ri.product_id
		) AS rm ON rm.product_id = pe.product_id`, wsID, marketplace).
		Where("pe.workspace_id = ? AND pe.marketplace = ? AND pe.asin IN ? AND pe.deleted_at IS NULL", wsID, marketplace, asins).
		Scan(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	for _, row := range rows {
		var ms *string
		if s := strings.TrimSpace(row.ManualStatus); s != "" {
			ms = &s
		}
		out[row.ASIN] = application.CompetitorEvalState{
			HasResearch:    row.HasResearch,
			ResearchStatus: domain.Status(row.ResearchStatus),
			InScreening:    row.InScreening,
			ManualStatus:   ms,
		}
	}
	return out, nil
}

// RejectCompetitorsFromConclusion 在主品调研放弃时顺手将勾选的同质竞品轴 3 调研结论置为 rejected，
// 仅更新尚无独立调研主档（has_research = false）的竞品，绝不触碰轴 2 初筛结论与调研工作台主档。
// SetRejectionSource 记录本事务的放弃来源。
func (r *gormResearchRepo) SetRejectionSource(ctx context.Context, ws uint64, mp string, id uint64) error {
	h, err := resolveRound(ctx, r.db, ws, mp, id, false)
	if err != nil {
		return err
	}
	r.rejectionSource = &h.ID
	return nil
}

// RejectCompetitorsFromConclusion 标记随主品放弃的无独立调研商品。
func (r *gormResearchRepo) RejectCompetitorsFromConclusion(ctx context.Context, wsID uint64, marketplace string, asins []string, noteSummary string, actorID string, now time.Time) ([]string, error) {
	if len(asins) == 0 {
		return nil, nil
	}
	var rows []struct {
		ID   uint64
		ASIN string
	}
	if err := r.db.WithContext(ctx).
		Table("product_evaluations AS pe").
		Select("pe.id, pe.asin").
		Where("pe.workspace_id = ? AND pe.marketplace = ? AND pe.asin IN ? AND pe.deleted_at IS NULL AND NOT EXISTS (SELECT 1 FROM researches AS rs WHERE rs.workspace_id = pe.workspace_id AND rs.marketplace = pe.marketplace AND rs.kind = 'single' AND rs.archived_at IS NULL AND rs.target_product_id = pe.product_id)", wsID, marketplace, asins).
		Scan(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	ids := make([]uint64, 0, len(rows))
	updatedASINs := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
		updatedASINs = append(updatedASINs, row.ASIN)
	}
	if err := r.db.WithContext(ctx).
		Model(&model.ProductEvaluation{}).
		Where("id IN ? AND workspace_id = ?", ids, wsID).
		UpdateColumns(map[string]any{
			"research_status":           string(domain.StatusRejected),
			"linked_rejected_at":        now,
			"linked_rejected_by":        actorID,
			"linked_rejection_note":     noteSummary,
			"linked_source_research_id": r.rejectionSource,
			"note_summary":              noteSummary,
			"research_updated_by":       actorID,
			"last_concluded_at":         &now,
			"research_updated_at":       &now,
		}).Error; err != nil {
		return nil, translateErr(err)
	}
	return updatedASINs, nil
}

// ListKeywordLinks 按主款评估读取关键词。
func (r *gormResearchRepo) ListKeywordLinks(ctx context.Context, wsID uint64, marketplace string, researchID uint64) ([]domain.KeywordLinkRel, error) {
	eval, found, err := lookupEvaluationOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return nil, translateErr(err)
	}
	if !found {
		return []domain.KeywordLinkRel{}, nil
	}
	var rows []model.ProductEvaluationKeyword
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ?", wsID, marketplace, eval.ID).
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

// ListKeywordLinksByResearchIDs 查询列表：关键词关联列表按永久公开调研 IDs。
func (r *gormResearchRepo) ListKeywordLinksByResearchIDs(ctx context.Context, wsID uint64, marketplace string, researchIDs []uint64) (map[uint64][]domain.KeywordLinkRel, error) {
	out := make(map[uint64][]domain.KeywordLinkRel, len(researchIDs))
	evalIDs, evalToPublic, err := resolveEvaluationMapByPublicIDs(ctx, r.db, wsID, marketplace, researchIDs)
	if err != nil {
		return nil, translateErr(err)
	}
	for _, chunk := range chunkUint64s(evalIDs, batchChunkSize) {
		var rows []model.ProductEvaluationKeyword
		if err := r.db.WithContext(ctx).
			Where("workspace_id = ? AND marketplace = ? AND evaluation_id IN ?", wsID, marketplace, chunk).
			Order("rank_order ASC, id ASC").
			Find(&rows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, l := range rows {
			pubID := evalToPublic[l.EvaluationID]
			if pubID == 0 {
				continue
			}
			out[pubID] = append(out[pubID], domain.KeywordLinkRel{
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

// CreateKeywordLink 创建关键词关联。
func (r *gormResearchRepo) CreateKeywordLink(ctx context.Context, wsID uint64, marketplace string, researchID uint64, rel domain.KeywordLinkRel) error {
	eval, err := resolveEvaluationByPublicID(ctx, r.db, wsID, marketplace, researchID, false)
	if err != nil {
		return translateErr(err)
	}
	row := model.ProductEvaluationKeyword{
		WorkspaceID:    wsID,
		Marketplace:    marketplace,
		EvaluationID:   eval.ID,
		KeywordID:      rel.KeywordID,
		RankOrder:      rel.RankOrder,
		TrafficShareBP: rel.TrafficShareBP,
		TrafficAsOf:    rel.TrafficAsOf,
		IsVisible:      rel.IsVisible,
	}
	return translateErr(r.db.WithContext(ctx).Create(&row).Error)
}

// DeleteKeywordLink 删除关键词关联。
func (r *gormResearchRepo) DeleteKeywordLink(ctx context.Context, wsID uint64, marketplace string, researchID uint64, keywordID uint64) (bool, error) {
	eval, found, err := lookupEvaluationOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return false, translateErr(err)
	}
	if !found {
		return false, nil
	}
	res := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND keyword_id = ?", wsID, marketplace, eval.ID, keywordID).
		Delete(&model.ProductEvaluationKeyword{})
	if res.Error != nil {
		return false, translateErr(res.Error)
	}
	return res.RowsAffected > 0, nil
}

// UpdateKeywordVisibility 更新关键词显隐状态。
func (r *gormResearchRepo) UpdateKeywordVisibility(ctx context.Context, wsID uint64, marketplace string, researchID uint64, keywordID uint64, visible bool) (bool, error) {
	eval, found, err := lookupEvaluationOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return false, translateErr(err)
	}
	if !found {
		return false, nil
	}
	res := r.db.WithContext(ctx).
		Model(&model.ProductEvaluationKeyword{}).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND keyword_id = ?", wsID, marketplace, eval.ID, keywordID).
		Updates(map[string]any{"is_visible": visible})
	if res.Error != nil {
		return false, translateErr(res.Error)
	}
	return res.RowsAffected > 0, nil
}

// UpdateKeywordRanks 更新关键词排序。
func (r *gormResearchRepo) UpdateKeywordRanks(ctx context.Context, wsID uint64, marketplace string, researchID uint64, links []domain.KeywordLinkRel) error {
	eval, err := resolveEvaluationByPublicID(ctx, r.db, wsID, marketplace, researchID, false)
	if err != nil {
		return translateErr(err)
	}
	for _, l := range links {
		if err := r.db.WithContext(ctx).
			Model(&model.ProductEvaluationKeyword{}).
			Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND keyword_id = ?", wsID, marketplace, eval.ID, l.KeywordID).
			Updates(map[string]any{"rank_order": l.RankOrder}).Error; err != nil {
			return translateErr(err)
		}
	}
	return nil
}

// ListKeywordLinksByASINs 按主体 ASIN 批量读取 product_evaluation_keywords 关联（复用现有表）。
func (r *gormResearchRepo) ListKeywordLinksByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string) (map[string][]domain.KeywordLinkRel, error) {
	out := make(map[string][]domain.KeywordLinkRel, len(asins))
	if len(asins) == 0 {
		return out, nil
	}
	evalIDToASIN := make(map[uint64]string, len(asins))
	evalIDs := make([]uint64, 0, len(asins))
	for _, chunk := range chunkStrings(asins, batchChunkSize) {
		var evals []struct {
			ID   uint64
			ASIN string
		}
		if err := r.db.WithContext(ctx).
			Model(&model.ProductEvaluation{}).
			Select("id, asin").
			Where("workspace_id = ? AND marketplace = ? AND asin IN ?", wsID, marketplace, chunk).
			Find(&evals).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, e := range evals {
			evalIDToASIN[e.ID] = e.ASIN
			evalIDs = append(evalIDs, e.ID)
		}
	}
	if len(evalIDs) == 0 {
		return out, nil
	}
	for _, chunk := range chunkUint64s(evalIDs, batchChunkSize) {
		var rows []model.ProductEvaluationKeyword
		if err := r.db.WithContext(ctx).
			Where("workspace_id = ? AND marketplace = ? AND evaluation_id IN ?", wsID, marketplace, chunk).
			Order("rank_order ASC, id ASC").
			Find(&rows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, l := range rows {
			asin := evalIDToASIN[l.EvaluationID]
			if asin == "" {
				continue
			}
			out[asin] = append(out[asin], domain.KeywordLinkRel{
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

// CountDistinctKeywordsByASINs 轻量统计主体 ASIN 集合关联的去重关键词总数，避免概览页拉取全部关联行。
func (r *gormResearchRepo) CountDistinctKeywordsByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string) (int32, error) {
	if len(asins) == 0 {
		return 0, nil
	}
	evalIDs := make([]uint64, 0, len(asins))
	for _, chunk := range chunkStrings(asins, batchChunkSize) {
		var ids []uint64
		if err := r.db.WithContext(ctx).
			Model(&model.ProductEvaluation{}).
			Where("workspace_id = ? AND marketplace = ? AND asin IN ?", wsID, marketplace, chunk).
			Pluck("id", &ids).Error; err != nil {
			return 0, translateErr(err)
		}
		evalIDs = append(evalIDs, ids...)
	}
	if len(evalIDs) == 0 {
		return 0, nil
	}
	if len(evalIDs) <= batchChunkSize {
		var count int64
		if err := r.db.WithContext(ctx).
			Model(&model.ProductEvaluationKeyword{}).
			Where("workspace_id = ? AND marketplace = ? AND evaluation_id IN ?", wsID, marketplace, evalIDs).
			Distinct("keyword_id").
			Count(&count).Error; err != nil {
			return 0, translateErr(err)
		}
		return int32(count), nil
	}
	seen := make(map[uint64]struct{})
	for _, chunk := range chunkUint64s(evalIDs, batchChunkSize) {
		var kwIDs []uint64
		if err := r.db.WithContext(ctx).
			Model(&model.ProductEvaluationKeyword{}).
			Where("workspace_id = ? AND marketplace = ? AND evaluation_id IN ?", wsID, marketplace, chunk).
			Distinct("keyword_id").
			Pluck("keyword_id", &kwIDs).Error; err != nil {
			return 0, translateErr(err)
		}
		for _, id := range kwIDs {
			seen[id] = struct{}{}
		}
	}
	return int32(len(seen)), nil
}

// ensureEvaluationIDForASIN 确保指定 ASIN 存在 product_evaluations 锚点行（不开启 in_screening / has_research）。
func (r *gormResearchRepo) ensureEvaluationIDForASIN(ctx context.Context, wsID uint64, marketplace, currency, asin string, now time.Time) (uint64, error) {
	var prod model.Product
	prodErr := r.db.WithContext(ctx).Unscoped().
		Where("workspace_id = ? AND marketplace = ? AND asin = ?", wsID, marketplace, asin).
		First(&prod).Error
	if errors.Is(prodErr, gorm.ErrRecordNotFound) {
		if currency == "" {
			currency = "USD"
		}
		placeholder := model.Product{
			WorkspaceID: wsID,
			Marketplace: marketplace,
			ASIN:        asin,
			InScreening: false,
			Currency:    currency,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "workspace_id"}, {Name: "marketplace"}, {Name: "asin"}},
			DoNothing: true,
		}).Create(&placeholder).Error; err != nil {
			return 0, translateErr(err)
		}
		if err := r.db.WithContext(ctx).Unscoped().
			Where("workspace_id = ? AND marketplace = ? AND asin = ?", wsID, marketplace, asin).
			First(&prod).Error; err != nil {
			return 0, translateErr(err)
		}
	} else if prodErr != nil {
		return 0, translateErr(prodErr)
	} else if prod.DeletedAt.Valid {
		if err := r.db.WithContext(ctx).Unscoped().
			Model(&model.Product{}).
			Where("id = ?", prod.ID).
			UpdateColumn("deleted_at", nil).Error; err != nil {
			return 0, translateErr(err)
		}
	}

	var eval model.ProductEvaluation
	evalErr := r.db.WithContext(ctx).Unscoped().
		Where("workspace_id = ? AND marketplace = ? AND product_id = ?", wsID, marketplace, prod.ID).
		First(&eval).Error
	if errors.Is(evalErr, gorm.ErrRecordNotFound) {
		placeholderEval := model.ProductEvaluation{
			WorkspaceID:      wsID,
			Marketplace:      marketplace,
			ProductID:        prod.ID,
			ASIN:             asin,
			InScreening:      false,
			HasResearch:      false,
			ResearchPublicID: nil,
			MachineResult:    "pending",
			ManualStatus:     "pending",
			ProfitCalcStatus: "pending",
			ResearchStatus:   "pending",
			CreatedAt:        now,
			UpdatedAt:        now,
		}
		if err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "workspace_id"}, {Name: "marketplace"}, {Name: "product_id"}},
			DoNothing: true,
		}).Create(&placeholderEval).Error; err != nil {
			return 0, translateErr(err)
		}
		if err := r.db.WithContext(ctx).Unscoped().
			Where("workspace_id = ? AND marketplace = ? AND product_id = ?", wsID, marketplace, prod.ID).
			First(&eval).Error; err != nil {
			return 0, translateErr(err)
		}
	} else if evalErr != nil {
		return 0, translateErr(evalErr)
	} else if eval.DeletedAt.Valid {
		if err := r.db.WithContext(ctx).Unscoped().
			Model(&model.ProductEvaluation{}).
			Where("id = ?", eval.ID).
			UpdateColumn("deleted_at", nil).Error; err != nil {
			return 0, translateErr(err)
		}
	}
	return eval.ID, nil
}

// CreateKeywordLinkForASIN 为指定主体 ASIN 创建关键词关联。
func (r *gormResearchRepo) CreateKeywordLinkForASIN(ctx context.Context, wsID uint64, marketplace, currency, asin string, rel domain.KeywordLinkRel, now time.Time) error {
	evalID, err := r.ensureEvaluationIDForASIN(ctx, wsID, marketplace, currency, asin, now)
	if err != nil {
		return err
	}
	row := model.ProductEvaluationKeyword{
		WorkspaceID:    wsID,
		Marketplace:    marketplace,
		EvaluationID:   evalID,
		KeywordID:      rel.KeywordID,
		RankOrder:      rel.RankOrder,
		TrafficShareBP: rel.TrafficShareBP,
		TrafficAsOf:    rel.TrafficAsOf,
		IsVisible:      rel.IsVisible,
	}
	return translateErr(r.db.WithContext(ctx).Create(&row).Error)
}

// DeleteKeywordLinkForASIN 移除指定主体 ASIN 的关键词关联。
func (r *gormResearchRepo) DeleteKeywordLinkForASIN(ctx context.Context, wsID uint64, marketplace, asin string, keywordID uint64) (bool, error) {
	var eval model.ProductEvaluation
	err := r.db.WithContext(ctx).
		Select("id").
		Where("workspace_id = ? AND marketplace = ? AND asin = ?", wsID, marketplace, asin).
		First(&eval).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, translateErr(err)
	}
	res := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND keyword_id = ?", wsID, marketplace, eval.ID, keywordID).
		Delete(&model.ProductEvaluationKeyword{})
	if res.Error != nil {
		return false, translateErr(res.Error)
	}
	return res.RowsAffected > 0, nil
}

// UpdateKeywordRanksForASIN 更新指定主体 ASIN 的关键词排序。
func (r *gormResearchRepo) UpdateKeywordRanksForASIN(ctx context.Context, wsID uint64, marketplace, asin string, links []domain.KeywordLinkRel) error {
	var eval model.ProductEvaluation
	err := r.db.WithContext(ctx).
		Select("id").
		Where("workspace_id = ? AND marketplace = ? AND asin = ?", wsID, marketplace, asin).
		First(&eval).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return translateErr(err)
	}
	for _, l := range links {
		if err := r.db.WithContext(ctx).
			Model(&model.ProductEvaluationKeyword{}).
			Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND keyword_id = ?", wsID, marketplace, eval.ID, l.KeywordID).
			Updates(map[string]any{"rank_order": l.RankOrder}).Error; err != nil {
			return translateErr(err)
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Audit Repo (product_evaluation_logs, log_scope = 'research_command')
// ---------------------------------------------------------------------------

type gormAuditRepo struct {
	db *gorm.DB
}

// toAuditLogEntry 将统一日志表中的调研命令日志行转换为应用层 DTO。
func toAuditLogEntry(row model.ProductEvaluationLog, publicResearchID uint64) application.AuditLogEntry {
	pubLogID := uint64(0)
	if row.ResearchLogPublicID != nil {
		pubLogID = *row.ResearchLogPublicID
	}
	opID := ""
	if row.OperationID != nil {
		opID = *row.OperationID
	}
	return application.AuditLogEntry{
		ID:               pubLogID,
		WorkspaceID:      row.WorkspaceID,
		Marketplace:      row.Marketplace,
		ResearchID:       publicResearchID,
		OperationID:      opID,
		CommandType:      row.CommandType,
		RequestHash:      row.RequestHash,
		ActorID:          row.OperatorID,
		ActorDisplayName: row.ActorDisplayName,
		BeforeJSON:       row.BeforeJSON,
		AfterJSON:        row.AfterJSON,
		ResultJSON:       row.ResultJSON,
		ResultVersion:    row.ResultVersion,
		CreatedAt:        row.CreatedAt,
	}
}

// GetByOperationID 按命令幂等键查询调研审计日志。
func (r *gormAuditRepo) GetByOperationID(ctx context.Context, wsID uint64, marketplace string, researchID uint64, opID string) (*application.AuditLogEntry, error) {
	eval, found, err := lookupRoundOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return nil, translateErr(err)
	}
	if !found {
		return nil, nil
	}
	var row model.ProductEvaluationLog
	err = r.db.WithContext(ctx).
		Where("log_scope = ? AND workspace_id = ? AND marketplace = ? AND research_id = ? AND operation_id = ?",
			model.LogScopeResearchCommand, wsID, marketplace, eval.ID, opID).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, translateErr(err)
	}
	entry := toAuditLogEntry(row, researchID)
	return &entry, nil
}

// CreateLog 创建调研审计日志（分配永久公开日志 ID）。
func (r *gormAuditRepo) CreateLog(ctx context.Context, entry *application.AuditLogEntry) error {
	eval, err := resolveRound(ctx, r.db, entry.WorkspaceID, entry.Marketplace, entry.ResearchID, false)
	if err != nil {
		return translateErr(err)
	}
	opID := entry.OperationID
	pubID, err := withPublicIDRetry(ctx, r.db, "product_evaluation_logs", "research_log_public_id", "uk_eval_log_research_public_id", func(candidate uint64) error {
		p := candidate
		row := model.ProductEvaluationLog{
			ResearchLogPublicID: &p,
			LogScope:            model.LogScopeResearchCommand,
			WorkspaceID:         entry.WorkspaceID,
			Marketplace:         entry.Marketplace,
			ResearchID:          &eval.ID,
			ProductID:           eval.ProductID,
			ASIN:                eval.ASIN,
			OperatorID:          entry.ActorID,
			OperationID:         &opID,
			CommandType:         entry.CommandType,
			RequestHash:         entry.RequestHash,
			ActorDisplayName:    entry.ActorDisplayName,
			BeforeJSON:          datatypes.JSON(entry.BeforeJSON),
			AfterJSON:           datatypes.JSON(entry.AfterJSON),
			ResultJSON:          datatypes.JSON(entry.ResultJSON),
			ResultVersion:       entry.ResultVersion,
			CreatedAt:           entry.CreatedAt,
			UpdatedAt:           entry.CreatedAt,
		}
		return r.db.WithContext(ctx).Create(&row).Error
	})
	if err != nil {
		return translateErr(err)
	}
	entry.ID = pubID
	return nil
}

// ListLogs 查询调研审计日志列表（严格使用 research_log_public_id 游标与排序）。
func (r *gormAuditRepo) ListLogs(ctx context.Context, wsID uint64, marketplace string, researchID uint64, beforeID uint64, limit int) ([]application.AuditLogEntry, error) {
	eval, found, err := lookupRoundOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return nil, translateErr(err)
	}
	if !found {
		return []application.AuditLogEntry{}, nil
	}
	q := r.db.WithContext(ctx).
		Where("log_scope = ? AND workspace_id = ? AND marketplace = ? AND research_id = ? AND research_log_public_id IS NOT NULL",
			model.LogScopeResearchCommand, wsID, marketplace, eval.ID)
	if beforeID > 0 {
		q = q.Where("research_log_public_id < ?", beforeID)
	}
	var rows []model.ProductEvaluationLog
	if err := q.Order("research_log_public_id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	out := make([]application.AuditLogEntry, len(rows))
	for i, row := range rows {
		out[i] = toAuditLogEntry(row, researchID)
	}
	return out, nil
}
