package infrastructure

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/datatypes"
	"gorm.io/gorm"

	"seller-ops/backend/internal/application/selection/research"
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
	eval, found, err := lookupRoundOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return nil, translateErr(err)
	}
	if !found {
		return nil, nil
	}
	var row model.ProductEvaluationReviewAnalysis
	err = r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND research_id = ? AND request_id = ?", wsID, marketplace, eval.ID, requestID).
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
	eval, found, err := lookupRoundOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return nil, translateErr(err)
	}
	if !found {
		return nil, nil
	}
	var row model.ProductEvaluationReviewAnalysis
	err = r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND research_id = ? AND id = ?", wsID, marketplace, eval.ID, analysisID).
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
	eval, found, err := lookupRoundOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return nil, translateErr(err)
	}
	if !found {
		return nil, nil
	}
	var row model.ProductEvaluationReviewAnalysis
	err = r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND research_id = ? AND asin = ? AND status = ?",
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
	eval, err := resolveRound(ctx, r.db, wsID, marketplace, researchID, false)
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
		ResearchID:          eval.ID,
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
	eval, err := resolveRound(ctx, r.db, wsID, marketplace, researchID, false)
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
		Where("workspace_id = ? AND marketplace = ? AND research_id = ? AND id = ?", wsID, marketplace, eval.ID, analysisID).
		Updates(updates)
	if res.Error != nil {
		return translateErr(res.Error)
	}
	return nil
}

// ListReviewAnalysisAdoptions 查询指定分析报告下所有候选项的已采纳关联记录。
func (r *gormResearchRepo) ListReviewAnalysisAdoptions(ctx context.Context, wsID uint64, marketplace string, researchID uint64, analysisID uint64) ([]application.ReviewAnalysisAdoptionDTO, error) {
	eval, found, err := lookupRoundOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return nil, translateErr(err)
	}
	if !found {
		return []application.ReviewAnalysisAdoptionDTO{}, nil
	}
	var rows []model.ProductEvaluationReviewAnalysisAdoption
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND research_id = ? AND analysis_id = ?", wsID, marketplace, eval.ID, analysisID).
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
	eval, err := resolveRound(ctx, r.db, wsID, marketplace, researchID, false)
	if err != nil {
		return false, translateErr(err)
	}
	row := model.ProductEvaluationReviewAnalysisAdoption{
		WorkspaceID: wsID,
		Marketplace: marketplace,
		ResearchID:  eval.ID,
		AnalysisID:  adoption.AnalysisID,
		CandidateID: adoption.CandidateID,
		InsightID:   adoption.InsightID,
		AdoptedBy:   adoption.AdoptedBy,
		AdoptedAt:   adoption.AdoptedAt,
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

const maxSummaryHighlightTags = 3

// ListReviewSummaries 批量汇总当前页调研条目的评论采集状态、人工洞察与最新 AI 分析摘要。
func (r *gormResearchRepo) ListReviewSummaries(
	ctx context.Context,
	wsID uint64,
	marketplace string,
	targetASINByResearchID map[uint64]string,
) (map[uint64]application.ReviewSummaryDTO, error) {
	out := make(map[uint64]application.ReviewSummaryDTO, len(targetASINByResearchID))
	if len(targetASINByResearchID) == 0 {
		return out, nil
	}

	researchIDs := make([]uint64, 0, len(targetASINByResearchID))
	for rid := range targetASINByResearchID {
		researchIDs = append(researchIDs, rid)
	}
	evalIDs, evalToPublic, err := resolveRoundMap(ctx, r.db, wsID, marketplace, researchIDs)
	if err != nil {
		return nil, translateErr(err)
	}
	if len(evalIDs) == 0 {
		return out, nil
	}

	// 列表仅有有效根调研，按当前有效关系归集成员，拆分后不串读。
	var links []model.ResearchRelation
	if err := r.db.WithContext(ctx).Where("workspace_id=? AND marketplace=? AND parent_research_id IN ? AND ended_at IS NULL", wsID, marketplace, evalIDs).Find(&links).Error; err != nil {
		return nil, translateErr(err)
	}
	for _, link := range links {
		if evalToPublic[link.ChildResearchID] == 0 {
			evalIDs = append(evalIDs, link.ChildResearchID)
			evalToPublic[link.ChildResearchID] = evalToPublic[link.ParentResearchID]
		}
	}
	type reviewCountRow struct {
		ResearchID     uint64 `gorm:"column:research_id"`
		CompetitorASIN string `gorm:"column:competitor_asin"`
		Cnt            int32  `gorm:"column:cnt"`
	}
	type insightTagRow struct {
		ResearchID  uint64 `gorm:"column:research_id"`
		InsightType string `gorm:"column:insight_type"`
		Tag         string `gorm:"column:tag"`
	}
	type analysisMetaRow struct {
		ID                  uint64    `gorm:"column:id"`
		ResearchID          uint64    `gorm:"column:research_id"`
		ASIN                string    `gorm:"column:asin"`
		Status              string    `gorm:"column:status"`
		AnalyzedReviewCount int32     `gorm:"column:analyzed_review_count"`
		CreatedAt           time.Time `gorm:"column:created_at"`
	}
	type analysisSummaryRow struct {
		ID              uint64         `gorm:"column:id"`
		Overview        string         `gorm:"column:overview"`
		PainCount       int32          `gorm:"column:pain_count"`
		DelightCount    int32          `gorm:"column:delight_count"`
		PainTagsJSON    datatypes.JSON `gorm:"column:pain_tags_json"`
		DelightTagsJSON datatypes.JSON `gorm:"column:delight_tags_json"`
	}
	type analysisSummaryPayload struct {
		Overview     string
		PainCount    int32
		DelightCount int32
		PainTags     []string
		DelightTags  []string
	}

	type accState struct {
		summary             application.ReviewSummaryDTO
		reviewedASINs       map[string]bool
		analyzedASINs       map[string]bool
		manualPainCount     int32
		manualDelightCount  int32
		manualPainTags      []string
		manualPainSeen      map[string]bool
		manualDelightTags   []string
		manualDelightSeen   map[string]bool
		latestAny           *analysisMetaRow
		latestAnyIsTarget   bool
		bestSucceeded       *analysisMetaRow
		bestSucceededTarget bool
	}
	states := make(map[uint64]*accState, len(researchIDs))
	getState := func(pubID uint64) *accState {
		st := states[pubID]
		if st == nil {
			st = &accState{
				reviewedASINs:     map[string]bool{},
				analyzedASINs:     map[string]bool{},
				manualPainSeen:    map[string]bool{},
				manualDelightSeen: map[string]bool{},
			}
			states[pubID] = st
		}
		return st
	}

	for _, chunk := range chunkUint64s(evalIDs, batchChunkSize) {
		var countRows []reviewCountRow
		if err := r.db.WithContext(ctx).
			Model(&model.ProductEvaluationReview{}).
			Select("research_id, competitor_asin, COUNT(*) AS cnt").
			Where("workspace_id = ? AND marketplace = ? AND research_id IN ? AND insight_type = ?", wsID, marketplace, chunk, "review").
			Group("research_id, competitor_asin").
			Scan(&countRows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, row := range countRows {
			pubID := evalToPublic[row.ResearchID]
			if pubID == 0 || row.Cnt <= 0 {
				continue
			}
			st := getState(pubID)
			st.summary.ReviewCount += row.Cnt
			asinKey := strings.ToUpper(strings.TrimSpace(row.CompetitorASIN))
			if asinKey == "" {
				asinKey = "_GENERAL"
			}
			st.reviewedASINs[asinKey] = true
			if target := strings.TrimSpace(targetASINByResearchID[pubID]); target != "" && strings.EqualFold(strings.TrimSpace(row.CompetitorASIN), target) {
				st.summary.TargetReviewCount += row.Cnt
			}
		}

		var insightRows []insightTagRow
		if err := r.db.WithContext(ctx).
			Model(&model.ProductEvaluationReview{}).
			Select("research_id, insight_type, tag").
			Where("workspace_id = ? AND marketplace = ? AND research_id IN ? AND insight_type IN ?", wsID, marketplace, chunk, []string{"pain_point", "delight_point"}).
			Order("mention_ratio_pct DESC, mention_count DESC, sort_order ASC, id DESC").
			Scan(&insightRows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, row := range insightRows {
			pubID := evalToPublic[row.ResearchID]
			if pubID == 0 {
				continue
			}
			st := getState(pubID)
			tag := strings.TrimSpace(row.Tag)
			tagKey := strings.ToLower(tag)
			switch row.InsightType {
			case "pain_point":
				st.manualPainCount++
				if tag != "" && !st.manualPainSeen[tagKey] && len(st.manualPainTags) < maxSummaryHighlightTags {
					st.manualPainSeen[tagKey] = true
					st.manualPainTags = append(st.manualPainTags, tag)
				}
			case "delight_point":
				st.manualDelightCount++
				if tag != "" && !st.manualDelightSeen[tagKey] && len(st.manualDelightTags) < maxSummaryHighlightTags {
					st.manualDelightSeen[tagKey] = true
					st.manualDelightTags = append(st.manualDelightTags, tag)
				}
			}
		}

		var metaRows []analysisMetaRow
		if err := r.db.WithContext(ctx).
			Model(&model.ProductEvaluationReviewAnalysis{}).
			Select("id, research_id, asin, status, analyzed_review_count, created_at").
			Where("workspace_id = ? AND marketplace = ? AND research_id IN ?", wsID, marketplace, chunk).
			Order("created_at DESC, id DESC").
			Scan(&metaRows).Error; err != nil {
			return nil, translateErr(err)
		}
		for i := range metaRows {
			row := metaRows[i]
			pubID := evalToPublic[row.ResearchID]
			if pubID == 0 {
				continue
			}
			st := getState(pubID)
			target := strings.TrimSpace(targetASINByResearchID[pubID])
			isTarget := target != "" && strings.EqualFold(strings.TrimSpace(row.ASIN), target)

			if st.latestAny == nil || (isTarget && !st.latestAnyIsTarget) {
				rowCopy := row
				st.latestAny = &rowCopy
				st.latestAnyIsTarget = isTarget
			}
			if row.Status == application.ReviewAnalysisStatusSucceeded {
				if asinKey := strings.ToUpper(strings.TrimSpace(row.ASIN)); asinKey != "" {
					st.analyzedASINs[asinKey] = true
				}
				if st.bestSucceeded == nil || (isTarget && !st.bestSucceededTarget) {
					rowCopy := row
					st.bestSucceeded = &rowCopy
					st.bestSucceededTarget = isTarget
				}
			}
		}
	}

	bestAnalysisIDs := make([]uint64, 0, len(states))
	for _, st := range states {
		if st.bestSucceeded != nil {
			bestAnalysisIDs = append(bestAnalysisIDs, st.bestSucceeded.ID)
		}
	}
	collectTags := func(rawTags []string) []string {
		seen := map[string]bool{}
		tags := make([]string, 0, maxSummaryHighlightTags)
		for _, raw := range rawTags {
			tag := strings.TrimSpace(raw)
			if tag == "" {
				continue
			}
			key := strings.ToLower(tag)
			if seen[key] {
				continue
			}
			seen[key] = true
			tags = append(tags, tag)
			if len(tags) >= maxSummaryHighlightTags {
				break
			}
		}
		return tags
	}
	parseTagArray := func(raw datatypes.JSON) []string {
		if len(raw) == 0 {
			return nil
		}
		var tags []string
		if err := json.Unmarshal(raw, &tags); err != nil {
			return nil
		}
		return collectTags(tags)
	}

	payloadByID := make(map[uint64]analysisSummaryPayload, len(bestAnalysisIDs))
	for _, chunk := range chunkUint64s(bestAnalysisIDs, batchChunkSize) {
		var rows []analysisSummaryRow
		if err := r.db.WithContext(ctx).
			Model(&model.ProductEvaluationReviewAnalysis{}).
			Select(`id,
				COALESCE(NULLIF(JSON_UNQUOTE(JSON_EXTRACT(result_json, '$.summary.overview')), 'null'), '') AS overview,
				CASE WHEN JSON_TYPE(JSON_EXTRACT(result_json, '$.pain_points')) = 'ARRAY' THEN JSON_LENGTH(result_json, '$.pain_points') ELSE 0 END AS pain_count,
				CASE WHEN JSON_TYPE(JSON_EXTRACT(result_json, '$.delight_points')) = 'ARRAY' THEN JSON_LENGTH(result_json, '$.delight_points') ELSE 0 END AS delight_count,
				JSON_EXTRACT(result_json, '$.pain_points[*].tag') AS pain_tags_json,
				JSON_EXTRACT(result_json, '$.delight_points[*].tag') AS delight_tags_json`).
			Where("workspace_id = ? AND marketplace = ? AND id IN ?", wsID, marketplace, chunk).
			Scan(&rows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, row := range rows {
			payloadByID[row.ID] = analysisSummaryPayload{
				Overview:     strings.TrimSpace(row.Overview),
				PainCount:    row.PainCount,
				DelightCount: row.DelightCount,
				PainTags:     parseTagArray(row.PainTagsJSON),
				DelightTags:  parseTagArray(row.DelightTagsJSON),
			}
		}
	}

	for pubID, st := range states {
		st.summary.ReviewedASINCount = int32(len(st.reviewedASINs))
		st.summary.AnalyzedASINCount = int32(len(st.analyzedASINs))

		if st.latestAny != nil && st.latestAny.Status == application.ReviewAnalysisStatusRunning {
			st.summary.LatestAnalysisStatus = application.ReviewAnalysisStatusRunning
		} else if st.bestSucceeded != nil {
			st.summary.LatestAnalysisStatus = application.ReviewAnalysisStatusSucceeded
		} else if st.latestAny != nil {
			st.summary.LatestAnalysisStatus = st.latestAny.Status
		}

		var aiPayload *analysisSummaryPayload
		if st.bestSucceeded != nil {
			st.summary.AnalyzedReviewCount = st.bestSucceeded.AnalyzedReviewCount
			ts := st.bestSucceeded.CreatedAt
			st.summary.LatestAnalysisAt = &ts
			if p, ok := payloadByID[st.bestSucceeded.ID]; ok {
				pCopy := p
				aiPayload = &pCopy
				st.summary.AnalysisOverview = p.Overview
			}
		}

		if st.manualPainCount > 0 {
			st.summary.PainPointCount = st.manualPainCount
			st.summary.TopPainPoints = st.manualPainTags
		} else if aiPayload != nil && aiPayload.PainCount > 0 {
			st.summary.PainPointCount = aiPayload.PainCount
			st.summary.TopPainPoints = aiPayload.PainTags
		}

		if st.manualDelightCount > 0 {
			st.summary.DelightPointCount = st.manualDelightCount
			st.summary.TopDelightPoints = st.manualDelightTags
		} else if aiPayload != nil && aiPayload.DelightCount > 0 {
			st.summary.DelightPointCount = aiPayload.DelightCount
			st.summary.TopDelightPoints = aiPayload.DelightTags
		}

		out[pubID] = st.summary
	}

	return out, nil
}
