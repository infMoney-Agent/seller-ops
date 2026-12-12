package infrastructure

import (
	"context"
	"errors"
	"time"

	"gorm.io/datatypes"
	"gorm.io/gorm"

	"seller-ops/backend/internal/application/research"
	"seller-ops/backend/internal/model"
)

// reviewAnalysisRowToDTO 将数据库评论 AI 分析记录转换为应用层 DTO。
func reviewAnalysisRowToDTO(row model.ProductEvaluationReviewAnalysis, researchID uint64) application.ReviewAnalysisRecordDTO {
	return application.ReviewAnalysisRecordDTO{
		ID:                  row.ID,
		WorkspaceID:         row.WorkspaceID,
		Marketplace:         row.Marketplace,
		ResearchID:          researchID,
		ASIN:                row.ASIN,
		RequestID:           row.RequestID,
		Status:              row.Status,
		ActiveDedupeKey:     row.ActiveDedupeKey,
		FilterJSON:          []byte(row.FilterJSON),
		SampleFingerprint:   row.SampleFingerprint,
		TotalReviewCount:    row.TotalReviewCount,
		EligibleReviewCount: row.EligibleReviewCount,
		AnalyzedReviewCount: row.AnalyzedReviewCount,
		ResultJSON:          []byte(row.ResultJSON),
		ErrorMessage:        row.ErrorMessage,
		Provider:            row.Provider,
		Model:               row.Model,
		PromptTokens:        row.PromptTokens,
		CompletionTokens:    row.CompletionTokens,
		CreatedBy:           row.CreatedBy,
		CreatedAt:           row.CreatedAt,
		UpdatedAt:           row.UpdatedAt,
	}
}

// GetReviewAnalysisByRequestID 按请求 ID 查询当前调研下的评论 AI 分析记录。
func (r *gormResearchRepo) GetReviewAnalysisByRequestID(ctx context.Context, wsID uint64, marketplace string, researchID uint64, requestID string) (*application.ReviewAnalysisRecordDTO, error) {
	eval, found, err := lookupEvaluationOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return nil, translateErr(err)
	}
	if !found {
		return nil, nil
	}
	var row model.ProductEvaluationReviewAnalysis
	err = r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND request_id = ?", wsID, marketplace, eval.ID, requestID).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, translateErr(err)
	}
	dto := reviewAnalysisRowToDTO(row, researchID)
	return &dto, nil
}

// GetReviewAnalysisByID 按报告主键查询当前调研下的评论 AI 分析记录。
func (r *gormResearchRepo) GetReviewAnalysisByID(ctx context.Context, wsID uint64, marketplace string, researchID uint64, analysisID uint64) (*application.ReviewAnalysisRecordDTO, error) {
	eval, found, err := lookupEvaluationOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return nil, translateErr(err)
	}
	if !found {
		return nil, nil
	}
	var row model.ProductEvaluationReviewAnalysis
	err = r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND id = ?", wsID, marketplace, eval.ID, analysisID).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, translateErr(err)
	}
	dto := reviewAnalysisRowToDTO(row, researchID)
	return &dto, nil
}

// GetLatestSucceededReviewAnalysis 按生成时间与主键倒序查询指定商品最近一条成功的 AI 分析报告。
func (r *gormResearchRepo) GetLatestSucceededReviewAnalysis(ctx context.Context, wsID uint64, marketplace string, researchID uint64, asin string) (*application.ReviewAnalysisRecordDTO, error) {
	eval, found, err := lookupEvaluationOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return nil, translateErr(err)
	}
	if !found {
		return nil, nil
	}
	var row model.ProductEvaluationReviewAnalysis
	err = r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND asin = ? AND status = ?",
			wsID, marketplace, eval.ID, asin, application.ReviewAnalysisStatusSucceeded).
		Order("created_at DESC, id DESC").
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, translateErr(err)
	}
	dto := reviewAnalysisRowToDTO(row, researchID)
	return &dto, nil
}

// AcquireReviewAnalysisSlot 原子占用并发分析槽位；若同请求 ID 或同指纹分析已存在则返回已有记录。
func (r *gormResearchRepo) AcquireReviewAnalysisSlot(ctx context.Context, wsID uint64, marketplace string, researchID uint64, rec *application.ReviewAnalysisRecordDTO, staleBefore time.Time) (*application.ReviewAnalysisRecordDTO, bool, error) {
	eval, err := resolveEvaluationByPublicID(ctx, r.db, wsID, marketplace, researchID, false)
	if err != nil {
		return nil, false, translateErr(err)
	}

	// 清理超期未结束的僵尸运行态槽位，转为 unknown 避免永久阻塞后续手动重试
	if rec.ActiveDedupeKey != nil && *rec.ActiveDedupeKey != "" {
		if err := r.db.WithContext(ctx).Model(&model.ProductEvaluationReviewAnalysis{}).
			Where("active_dedupe_key = ? AND status = ? AND created_at < ?",
				*rec.ActiveDedupeKey, application.ReviewAnalysisStatusRunning, staleBefore).
			Updates(map[string]any{
				"status":            application.ReviewAnalysisStatusUnknown,
				"active_dedupe_key": nil,
				"error_message":     "上次分析任务超时或中断，结果未知，请手动重试",
				"updated_at":        rec.UpdatedAt,
			}).Error; err != nil {
			return nil, false, translateErr(err)
		}
	}

	row := model.ProductEvaluationReviewAnalysis{
		WorkspaceID:         wsID,
		Marketplace:         marketplace,
		EvaluationID:        eval.ID,
		ASIN:                rec.ASIN,
		RequestID:           rec.RequestID,
		Status:              rec.Status,
		ActiveDedupeKey:     rec.ActiveDedupeKey,
		FilterJSON:          datatypes.JSON(rec.FilterJSON),
		SampleFingerprint:   rec.SampleFingerprint,
		TotalReviewCount:    rec.TotalReviewCount,
		EligibleReviewCount: rec.EligibleReviewCount,
		AnalyzedReviewCount: rec.AnalyzedReviewCount,
		ResultJSON:          datatypes.JSON(rec.ResultJSON),
		ErrorMessage:        rec.ErrorMessage,
		Provider:            rec.Provider,
		Model:               rec.Model,
		PromptTokens:        rec.PromptTokens,
		CompletionTokens:    rec.CompletionTokens,
		CreatedBy:           rec.CreatedBy,
		CreatedAt:           rec.CreatedAt,
		UpdatedAt:           rec.UpdatedAt,
	}
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		if isMySQLDuplicate(err) {
			if isDuplicateForConstraint(err, "uk_eval_ra_ws_req") {
				existing, gerr := r.GetReviewAnalysisByRequestID(ctx, wsID, marketplace, researchID, rec.RequestID)
				if gerr != nil {
					return nil, false, gerr
				}
				return existing, false, nil
			}
			if rec.ActiveDedupeKey != nil && *rec.ActiveDedupeKey != "" {
				var activeRow model.ProductEvaluationReviewAnalysis
				gerr := r.db.WithContext(ctx).
					Where("active_dedupe_key = ?", *rec.ActiveDedupeKey).
					First(&activeRow).Error
				if gerr == nil {
					dto := reviewAnalysisRowToDTO(activeRow, researchID)
					return &dto, false, nil
				}
				if !errors.Is(gerr, gorm.ErrRecordNotFound) {
					return nil, false, translateErr(gerr)
				}
			}
		}
		return nil, false, translateErr(err)
	}
	rec.ID = row.ID
	return nil, true, nil
}

// CompleteReviewAnalysis 更新评论 AI 分析记录的最终状态与结果载荷，并释放并发占用键。
func (r *gormResearchRepo) CompleteReviewAnalysis(ctx context.Context, wsID uint64, marketplace string, researchID uint64, analysisID uint64, update application.ReviewAnalysisCompletionUpdate) error {
	eval, err := resolveEvaluationByPublicID(ctx, r.db, wsID, marketplace, researchID, false)
	if err != nil {
		return translateErr(err)
	}
	updates := map[string]any{
		"status":            update.Status,
		"active_dedupe_key": nil,
		"error_message":     update.ErrorMessage,
		"provider":          update.Provider,
		"model":             update.Model,
		"prompt_tokens":     update.PromptTokens,
		"completion_tokens": update.CompletionTokens,
		"updated_at":        update.UpdatedAt,
	}
	if len(update.ResultJSON) > 0 {
		updates["result_json"] = datatypes.JSON(update.ResultJSON)
	}
	res := r.db.WithContext(ctx).Model(&model.ProductEvaluationReviewAnalysis{}).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND id = ?", wsID, marketplace, eval.ID, analysisID).
		Updates(updates)
	if res.Error != nil {
		return translateErr(res.Error)
	}
	return nil
}

// ListReviewAnalysisAdoptions 查询指定分析报告下所有候选项的已采纳关联记录。
func (r *gormResearchRepo) ListReviewAnalysisAdoptions(ctx context.Context, wsID uint64, marketplace string, researchID uint64, analysisID uint64) ([]application.ReviewAnalysisAdoptionDTO, error) {
	eval, found, err := lookupEvaluationOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return nil, translateErr(err)
	}
	if !found {
		return []application.ReviewAnalysisAdoptionDTO{}, nil
	}
	var rows []model.ProductEvaluationReviewAnalysisAdoption
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND analysis_id = ?", wsID, marketplace, eval.ID, analysisID).
		Order("id ASC").
		Find(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	out := make([]application.ReviewAnalysisAdoptionDTO, len(rows))
	for i, row := range rows {
		out[i] = application.ReviewAnalysisAdoptionDTO{
			ID:          row.ID,
			AnalysisID:  row.AnalysisID,
			CandidateID: row.CandidateID,
			InsightID:   row.InsightID,
			AdoptedBy:   row.AdoptedBy,
			AdoptedAt:   row.AdoptedAt,
		}
	}
	return out, nil
}

// CreateReviewAnalysisAdoption 写入候选项采纳关联记录，若唯一约束冲突则返回已采纳标记。
func (r *gormResearchRepo) CreateReviewAnalysisAdoption(ctx context.Context, wsID uint64, marketplace string, researchID uint64, adoption *application.ReviewAnalysisAdoptionDTO) (bool, error) {
	eval, err := resolveEvaluationByPublicID(ctx, r.db, wsID, marketplace, researchID, false)
	if err != nil {
		return false, translateErr(err)
	}
	row := model.ProductEvaluationReviewAnalysisAdoption{
		WorkspaceID:  wsID,
		Marketplace:  marketplace,
		EvaluationID: eval.ID,
		AnalysisID:   adoption.AnalysisID,
		CandidateID:  adoption.CandidateID,
		InsightID:    adoption.InsightID,
		AdoptedBy:    adoption.AdoptedBy,
		AdoptedAt:    adoption.AdoptedAt,
	}
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		if isDuplicateForConstraint(err, "uk_eval_raa_analysis_cand") || isMySQLDuplicate(err) {
			return true, nil
		}
		return false, translateErr(err)
	}
	adoption.ID = row.ID
	return false, nil
}
