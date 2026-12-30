package infrastructure

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	db *gorm.DB
}

// toDomainAggregate 将统一 product_evaluations 中的调研主档转换为领域聚合。
func toDomainAggregate(m model.ProductEvaluation) domain.ResearchAggregate {
	pubID := uint64(0)
	if m.ResearchPublicID != nil {
		pubID = *m.ResearchPublicID
	}
	updatedAt := m.UpdatedAt
	if m.ResearchUpdatedAt != nil {
		updatedAt = *m.ResearchUpdatedAt
	}
	return domain.ResearchAggregate{
		ID:                            pubID,
		WorkspaceID:                   m.WorkspaceID,
		Marketplace:                   m.Marketplace,
		TargetASIN:                    m.ASIN,
		TargetSelected:                m.TargetSelected,
		TargetValuePriceOverrideMinor: m.TargetValuePriceOverrideMinor,
		Status:                        domain.Status(m.ResearchStatus),
		NoteTrend:                     m.NoteTrend,
		NoteDiff:                      m.NoteDiff,
		NoteSummary:                   m.NoteSummary,
		Version:                       m.ResearchVersion,
		UpdatedBy:                     m.ResearchUpdatedBy,
		LastConcludedAt:               m.LastConcludedAt,
		UpdatedAt:                     updatedAt,
	}
}

// CountForUpdate 统计用于更新。
func (r *gormResearchRepo) CountForUpdate(ctx context.Context, wsID uint64, marketplace string) (int64, error) {
	// 锁定当前空间站点的已有调研行以串行执行 2,000 条容量校验
	var ids []uint64
	if err := r.db.WithContext(ctx).
		Model(&model.ProductEvaluation{}).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("workspace_id = ? AND marketplace = ? AND has_research = ?", wsID, marketplace, true).
		Pluck("id", &ids).Error; err != nil {
		return 0, translateErr(err)
	}
	return int64(len(ids)), nil
}

// GetByASIN 获取按ASIN。
func (r *gormResearchRepo) GetByASIN(ctx context.Context, wsID uint64, marketplace, asin string) (*domain.ResearchAggregate, error) {
	var row model.ProductEvaluation
	err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND asin = ? AND has_research = ?", wsID, marketplace, asin, true).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, translateErr(err)
	}
	agg := toDomainAggregate(row)
	if err := r.loadGroups(ctx, wsID, marketplace, map[uint64]*domain.ResearchAggregate{row.ID: &agg}); err != nil {
		return nil, err
	}
	return &agg, nil
}

// GetByIDForUpdate 获取按永久公开调研 ID 用于更新（不做物理主键回退）。
func (r *gormResearchRepo) GetByIDForUpdate(ctx context.Context, wsID uint64, marketplace string, id uint64) (*domain.ResearchAggregate, error) {
	row, err := resolveEvaluationByPublicID(ctx, r.db, wsID, marketplace, id, true)
	if err != nil {
		return nil, translateErr(err)
	}
	agg := toDomainAggregate(*row)
	if err := r.loadGroups(ctx, wsID, marketplace, map[uint64]*domain.ResearchAggregate{row.ID: &agg}); err != nil {
		return nil, err
	}
	return &agg, nil
}

// GetByID 获取按永久公开调研 ID（不做物理主键回退）。
func (r *gormResearchRepo) GetByID(ctx context.Context, wsID uint64, marketplace string, id uint64) (*domain.ResearchAggregate, error) {
	row, err := resolveEvaluationByPublicID(ctx, r.db, wsID, marketplace, id, false)
	if err != nil {
		return nil, translateErr(err)
	}
	agg := toDomainAggregate(*row)
	if err := r.loadGroups(ctx, wsID, marketplace, map[uint64]*domain.ResearchAggregate{row.ID: &agg}); err != nil {
		return nil, err
	}
	return &agg, nil
}

// ListAll 查询列表：全部调研主档（仅 has_research = true，按 research_updated_at DESC, research_public_id DESC 排序）。
func (r *gormResearchRepo) ListAll(ctx context.Context, wsID uint64, marketplace string) ([]domain.ResearchAggregate, error) {
	var rows []model.ProductEvaluation
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND has_research = ? AND research_public_id IS NOT NULL", wsID, marketplace, true).
		Order("research_updated_at DESC, research_public_id DESC").
		Limit(domain.MaxResearchPerScope + 1).
		Find(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	out := make([]domain.ResearchAggregate, len(rows))
	byEval := map[uint64]*domain.ResearchAggregate{}
	for i, m := range rows {
		out[i] = toDomainAggregate(m)
		byEval[m.ID] = &out[i]
	}
	return out, r.loadGroups(ctx, wsID, marketplace, byEval)
}

// CreateRecord 创建调研主档（同事务确保 products 行存在，复用已有初筛评估行时不触碰初筛列与 products.updated_at）。
func (r *gormResearchRepo) CreateRecord(ctx context.Context, rec *domain.ResearchAggregate) error {
	// 1. 同事务确保 products 锚点行存在
	var prod model.Product
	prodErr := r.db.WithContext(ctx).Unscoped().
		Where("workspace_id = ? AND marketplace = ? AND asin = ?", rec.WorkspaceID, rec.Marketplace, rec.TargetASIN).
		First(&prod).Error
	if errors.Is(prodErr, gorm.ErrRecordNotFound) {
		placeholder := model.Product{
			WorkspaceID: rec.WorkspaceID,
			Marketplace: rec.Marketplace,
			ASIN:        rec.TargetASIN,
			InScreening: false,
			Currency:    "USD",
			CreatedAt:   rec.UpdatedAt,
			UpdatedAt:   rec.UpdatedAt,
		}
		if err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "workspace_id"}, {Name: "marketplace"}, {Name: "asin"}},
			DoNothing: true,
		}).Create(&placeholder).Error; err != nil {
			return translateErr(err)
		}
		if err := r.db.WithContext(ctx).Unscoped().
			Where("workspace_id = ? AND marketplace = ? AND asin = ?", rec.WorkspaceID, rec.Marketplace, rec.TargetASIN).
			First(&prod).Error; err != nil {
			return translateErr(err)
		}
	} else if prodErr != nil {
		return translateErr(prodErr)
	} else if prod.DeletedAt.Valid {
		if err := r.db.WithContext(ctx).Unscoped().
			Model(&model.Product{}).
			Where("id = ?", prod.ID).
			UpdateColumn("deleted_at", nil).Error; err != nil {
			return translateErr(err)
		}
	}

	// 2. 检查是否已存在同商品的评估行（如来自初筛）
	var existingEval model.ProductEvaluation
	evalErr := r.db.WithContext(ctx).Unscoped().
		Where("workspace_id = ? AND marketplace = ? AND product_id = ?", rec.WorkspaceID, rec.Marketplace, prod.ID).
		First(&existingEval).Error
	if evalErr != nil && !errors.Is(evalErr, gorm.ErrRecordNotFound) {
		return translateErr(evalErr)
	}

	if evalErr == nil {
		if existingEval.HasResearch && !existingEval.DeletedAt.Valid {
			return translateErr(gorm.ErrDuplicatedKey)
		}
		// 释放历史已撤回调研残留的幂等键，避免再次加入调研时撞 uk_eval_log_ws_mkt_eval_op（保留审计日志内容）
		if err := r.db.WithContext(ctx).
			Model(&model.ProductEvaluationLog{}).
			Where("log_scope = ? AND workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND operation_id IS NOT NULL",
				model.LogScopeResearchCommand, rec.WorkspaceID, rec.Marketplace, existingEval.ID).
			UpdateColumn("operation_id", nil).Error; err != nil {
			return translateErr(err)
		}
		// 复用已有初筛评估行：仅通过 UpdateColumns 写入调研列，不覆盖初筛状态及 updated_at
		noteSummary := rec.NoteSummary
		if strings.TrimSpace(noteSummary) == "" && strings.TrimSpace(existingEval.NoteSummary) != "" {
			noteSummary = existingEval.NoteSummary
			rec.NoteSummary = noteSummary
		}
		pubID, err := withPublicIDRetry(ctx, r.db, "product_evaluations", "research_public_id", "uk_eval_research_public_id", func(candidate uint64) error {
			p := candidate
			return r.db.WithContext(ctx).Unscoped().
				Model(&model.ProductEvaluation{}).
				Where("id = ?", existingEval.ID).
				UpdateColumns(map[string]any{
					"deleted_at":                        nil,
					"has_research":                      true,
					"research_public_id":                p,
					"research_status":                   string(rec.Status),
					"note_trend":                        rec.NoteTrend,
					"note_diff":                         rec.NoteDiff,
					"note_summary":                      noteSummary,
					"target_selected":                   rec.TargetSelected,
					"target_value_price_override_minor": rec.TargetValuePriceOverrideMinor,
					"research_version":                  rec.Version,
					"research_updated_by":               rec.UpdatedBy,
					"last_concluded_at":                 rec.LastConcludedAt,
					"research_created_at":               rec.UpdatedAt,
					"research_updated_at":               rec.UpdatedAt,
				}).Error
		})
		if err != nil {
			return translateErr(err)
		}
		rec.ID = pubID
		return nil
	}

	// 3. 新建纯调研评估行
	ts := rec.UpdatedAt
	pubID, err := withPublicIDRetry(ctx, r.db, "product_evaluations", "research_public_id", "uk_eval_research_public_id", func(candidate uint64) error {
		p := candidate
		row := model.ProductEvaluation{
			WorkspaceID:       rec.WorkspaceID,
			Marketplace:       rec.Marketplace,
			ProductID:         prod.ID,
			ASIN:              rec.TargetASIN,
			InScreening:       false,
			HasResearch:       true,
			ResearchPublicID:  &p,
			MachineResult:     "pending",
			ManualStatus:      "pending",
			ProfitCalcStatus:  "pending",
			ResearchStatus:                string(rec.Status),
			NoteTrend:                     rec.NoteTrend,
			NoteDiff:                      rec.NoteDiff,
			NoteSummary:                   rec.NoteSummary,
			TargetSelected:                rec.TargetSelected,
			TargetValuePriceOverrideMinor: rec.TargetValuePriceOverrideMinor,
			ResearchVersion:               rec.Version,
			ResearchUpdatedBy: rec.UpdatedBy,
			LastConcludedAt:   rec.LastConcludedAt,
			ResearchCreatedAt: &ts,
			ResearchUpdatedAt: &ts,
			CreatedAt:         ts,
			UpdatedAt:         ts,
		}
		return r.db.WithContext(ctx).Create(&row).Error
	})
	if err != nil {
		return translateErr(err)
	}
	rec.ID = pubID
	return nil
}

// UpdateRecordVersioned 按乐观锁版本号更新调研主档（仅更新调研列，不污染初筛 updated_at）。
func (r *gormResearchRepo) UpdateRecordVersioned(ctx context.Context, rec *domain.ResearchAggregate, expectedVersion uint64) error {
	res := r.db.WithContext(ctx).
		Model(&model.ProductEvaluation{}).
		Where("workspace_id = ? AND marketplace = ? AND has_research = ? AND research_public_id = ? AND research_version = ?",
			rec.WorkspaceID, rec.Marketplace, true, rec.ID, expectedVersion).
		UpdateColumns(map[string]any{
			"research_status":                   string(rec.Status),
			"note_trend":                        rec.NoteTrend,
			"note_diff":                         rec.NoteDiff,
			"note_summary":                      rec.NoteSummary,
			"target_selected":                   rec.TargetSelected,
			"target_value_price_override_minor": rec.TargetValuePriceOverrideMinor,
			"research_version":                  rec.Version,
			"research_updated_by":               rec.UpdatedBy,
			"last_concluded_at":                 rec.LastConcludedAt,
			"research_updated_at":               rec.UpdatedAt,
		})
	if res.Error != nil {
		return translateErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return domain.Aborted(domain.ReasonVersionConflict, "数据版本冲突，请刷新后重试", nil)
	}
	return nil
}

// SwitchTargetASIN 在同一事务内将调研主档从旧主款迁移至新主款 ASIN，保留双方初筛列与按 ASIN 绑定的关键词，并迁移竞品、评论、成本方案与调研日志。
func (r *gormResearchRepo) SwitchTargetASIN(
	ctx context.Context,
	wsID uint64,
	marketplace, currency string,
	researchID uint64,
	newTargetASIN string,
	oldPrimaryRole domain.Role,
	oldPrimarySortOrder int32,
	now time.Time,
) error {
	oldEval, err := resolveEvaluationByPublicID(ctx, r.db, wsID, marketplace, researchID, true)
	if err != nil {
		return translateErr(err)
	}
	if oldEval.ASIN == newTargetASIN {
		return domain.InvalidArgument("目标 ASIN 已是当前调研主款", domain.FieldViolation{Field: "target_asin", Description: "不能与当前主款相同"})
	}
	if oldEval.ResearchPublicID == nil {
		return domain.Internal("调研公开 ID 缺失", nil)
	}
	pubID := *oldEval.ResearchPublicID

	newEvalID, err := r.ensureEvaluationIDForASIN(ctx, wsID, marketplace, currency, newTargetASIN, now)
	if err != nil {
		return err
	}
	var newEval model.ProductEvaluation
	if err := r.db.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ?", newEvalID).
		First(&newEval).Error; err != nil {
		return translateErr(err)
	}
	if newEval.HasResearch && newEval.ID != oldEval.ID {
		otherID := uint64(0)
		if newEval.ResearchPublicID != nil {
			otherID = *newEval.ResearchPublicID
		}
		return domain.AlreadyExists(
			"TARGET_ASIN_ALREADY_HAS_RESEARCH",
			fmt.Sprintf("商品 %s 已存在独立深度调研记录（#%d），无法切换为主款", newTargetASIN, otherID),
		)
	}

	// 读取新主款在旧竞品池中的纳入状态与覆盖售价（若有），切换主款后平滑延续
	nextTargetSelected := true
	var nextTargetPriceOverride *int64
	var existingNewComp model.ProductEvaluationCompetitor
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND competitor_asin = ?", wsID, marketplace, oldEval.ID, newTargetASIN).
		First(&existingNewComp).Error; err == nil {
		nextTargetSelected = existingNewComp.IsSelected
		nextTargetPriceOverride = existingNewComp.ValuePriceOverrideMinor
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return translateErr(err)
	}

	// 1. 先释放旧主款行的 research_public_id 唯一约束并清空调研列（绝不触碰初筛列与 updated_at）
	if err := r.db.WithContext(ctx).
		Model(&model.ProductEvaluation{}).
		Where("id = ?", oldEval.ID).
		UpdateColumns(map[string]any{
			"has_research":                      false,
			"research_public_id":                nil,
			"research_status":                   string(domain.StatusPending),
			"note_trend":                        "",
			"note_diff":                         "",
			"note_summary":                      "",
			"target_selected":                   true,
			"target_value_price_override_minor": nil,
			"research_version":                  uint64(1),
			"research_updated_by":               "",
			"last_concluded_at":                 nil,
			"research_created_at":               nil,
			"research_updated_at":               nil,
		}).Error; err != nil {
		return translateErr(err)
	}

	// 2. 将调研主档列完整迁入新主款行（保留旧版本号，由上层 runRootMutation 统一递增）
	if err := r.db.WithContext(ctx).Unscoped().
		Model(&model.ProductEvaluation{}).
		Where("id = ?", newEval.ID).
		UpdateColumns(map[string]any{
			"deleted_at":                        nil,
			"has_research":                      true,
			"research_public_id":                pubID,
			"research_status":                   oldEval.ResearchStatus,
			"note_trend":                        oldEval.NoteTrend,
			"note_diff":                         oldEval.NoteDiff,
			"note_summary":                      oldEval.NoteSummary,
			"target_selected":                   nextTargetSelected,
			"target_value_price_override_minor": nextTargetPriceOverride,
			"research_version":                  oldEval.ResearchVersion,
			"research_updated_by":               oldEval.ResearchUpdatedBy,
			"last_concluded_at":                 oldEval.LastConcludedAt,
			"research_created_at":               oldEval.ResearchCreatedAt,
			"research_updated_at":               oldEval.ResearchUpdatedAt,
		}).Error; err != nil {
		return translateErr(err)
	}

	// 3. 迁移竞品池：清理目标行可能残留的已撤回旧竞品、移除新主款自身、将剩余竞品改挂到新主款、把旧主款放入竞品池
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ?", wsID, marketplace, newEval.ID).
		Delete(&model.ProductEvaluationCompetitor{}).Error; err != nil {
		return translateErr(err)
	}
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND competitor_asin = ?", wsID, marketplace, oldEval.ID, newTargetASIN).
		Delete(&model.ProductEvaluationCompetitor{}).Error; err != nil {
		return translateErr(err)
	}
	if err := r.db.WithContext(ctx).
		Model(&model.ProductEvaluationCompetitor{}).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ?", wsID, marketplace, oldEval.ID).
		UpdateColumn("evaluation_id", newEval.ID).Error; err != nil {
		return translateErr(err)
	}
	oldCompRow := model.ProductEvaluationCompetitor{
		WorkspaceID:             wsID,
		Marketplace:             marketplace,
		EvaluationID:            newEval.ID,
		CompetitorASIN:          oldEval.ASIN,
		Role:                    string(oldPrimaryRole),
		IsSelected:              oldEval.TargetSelected && oldPrimaryRole != domain.RoleSibling,
		SortOrder:               oldPrimarySortOrder,
		ValuePriceOverrideMinor: oldEval.TargetValuePriceOverrideMinor,
	}
	if err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "workspace_id"}, {Name: "marketplace"}, {Name: "evaluation_id"}, {Name: "competitor_asin"},
		},
		DoUpdates: clause.AssignmentColumns([]string{"role", "is_selected", "sort_order", "value_price_override_minor", "updated_at"}),
	}).Create(&oldCompRow).Error; err != nil {
		return translateErr(err)
	}

	// 4. 迁移评论与人工洞察、评论 AI 分析与采纳记录
	if err := r.db.WithContext(ctx).
		Model(&model.ProductEvaluationReview{}).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ?", wsID, marketplace, oldEval.ID).
		UpdateColumn("evaluation_id", newEval.ID).Error; err != nil {
		return translateErr(err)
	}
	if err := r.db.WithContext(ctx).
		Model(&model.ProductEvaluationReviewAnalysis{}).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ?", wsID, marketplace, oldEval.ID).
		UpdateColumn("evaluation_id", newEval.ID).Error; err != nil {
		return translateErr(err)
	}
	if err := r.db.WithContext(ctx).
		Model(&model.ProductEvaluationReviewAnalysisAdoption{}).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ?", wsID, marketplace, oldEval.ID).
		UpdateColumn("evaluation_id", newEval.ID).Error; err != nil {
		return translateErr(err)
	}

	// 5. 仅迁移调研成本方案（calc_kind = research_cost_plan），绝不触碰初筛利润测算
	if err := r.db.WithContext(ctx).
		Model(&model.ProfitCalculation{}).
		Where("workspace_id = ? AND marketplace = ? AND calc_kind = ? AND evaluation_id = ?", wsID, marketplace, model.CalcKindResearchCostPlan, oldEval.ID).
		UpdateColumns(map[string]any{
			"evaluation_id": newEval.ID,
			"asin":          newEval.ASIN,
		}).Error; err != nil {
		return translateErr(err)
	}

	// 6. 仅迁移调研命令审计日志（log_scope = research_command），绝不触碰初筛复核日志
	// 先释放目标行可能残留的已撤回旧日志幂等键，避免迁移时撞 uk_eval_log_ws_mkt_eval_op
	if err := r.db.WithContext(ctx).
		Model(&model.ProductEvaluationLog{}).
		Where("log_scope = ? AND workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND operation_id IS NOT NULL",
			model.LogScopeResearchCommand, wsID, marketplace, newEval.ID).
		UpdateColumn("operation_id", nil).Error; err != nil {
		return translateErr(err)
	}
	if err := r.db.WithContext(ctx).
		Model(&model.ProductEvaluationLog{}).
		Where("log_scope = ? AND workspace_id = ? AND marketplace = ? AND evaluation_id = ?", model.LogScopeResearchCommand, wsID, marketplace, oldEval.ID).
		UpdateColumn("evaluation_id", newEval.ID).Error; err != nil {
		return translateErr(err)
	}

	// 注意：product_evaluation_keywords 按主体 ASIN 各自挂在其 product_evaluations.id 下，无需迁移。
	return nil
}

// ListEvaluationStatesByASINs 批量查询指定 ASIN 在 product_evaluations 上的独立调研主档标记与轴 3 调研结论状态。
func (r *gormResearchRepo) ListEvaluationStatesByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string) (map[string]application.CompetitorEvalState, error) {
	out := make(map[string]application.CompetitorEvalState, len(asins))
	if len(asins) == 0 {
		return out, nil
	}
	var rows []model.ProductEvaluation
	if err := r.db.WithContext(ctx).
		Select("asin, has_research, research_status, in_screening, manual_status").
		Where("workspace_id = ? AND marketplace = ? AND asin IN ?", wsID, marketplace, asins).
		Find(&rows).Error; err != nil {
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
func (r *gormResearchRepo) RejectCompetitorsFromConclusion(ctx context.Context, wsID uint64, marketplace string, asins []string, noteSummary string, actorID string, now time.Time) ([]string, error) {
	if len(asins) == 0 {
		return nil, nil
	}
	var rows []model.ProductEvaluation
	if err := r.db.WithContext(ctx).
		Select("id, asin, has_research").
		Where("workspace_id = ? AND marketplace = ? AND asin IN ? AND has_research = ?", wsID, marketplace, asins, false).
		Find(&rows).Error; err != nil {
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
		Where("id IN ? AND workspace_id = ? AND has_research = ?", ids, wsID, false).
		UpdateColumns(map[string]any{
			"research_status":     string(domain.StatusRejected),
			"note_summary":        noteSummary,
			"research_updated_by": actorID,
			"last_concluded_at":   &now,
			"research_updated_at": &now,
		}).Error; err != nil {
		return nil, translateErr(err)
	}
	return updatedASINs, nil
}

// ListCompetitors 查询列表：竞品列表。
func (r *gormResearchRepo) ListCompetitors(ctx context.Context, wsID uint64, marketplace string, researchID uint64) ([]domain.CompetitorRel, error) {
	eval, found, err := lookupEvaluationOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return nil, translateErr(err)
	}
	if !found {
		return []domain.CompetitorRel{}, nil
	}
	var rows []model.ProductEvaluationCompetitor
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ?", wsID, marketplace, eval.ID).
		Order("sort_order ASC, id ASC").
		Find(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	out := make([]domain.CompetitorRel, len(rows))
	for i, c := range rows {
		out[i] = domain.CompetitorRel{
			ID:                 c.ID,
			CompetitorASIN:     c.CompetitorASIN,
			Role:               domain.Role(c.Role),
			IsSelected:         c.IsSelected,
			SortOrder:          c.SortOrder,
			PriceOverrideMinor: c.ValuePriceOverrideMinor,
		}
	}
	return out, nil
}

// ListCompetitorsByResearchIDs 查询列表：竞品列表按永久公开调研 IDs。
func (r *gormResearchRepo) ListCompetitorsByResearchIDs(ctx context.Context, wsID uint64, marketplace string, researchIDs []uint64) (map[uint64][]domain.CompetitorRel, error) {
	out := make(map[uint64][]domain.CompetitorRel, len(researchIDs))
	evalIDs, evalToPublic, err := resolveEvaluationMapByPublicIDs(ctx, r.db, wsID, marketplace, researchIDs)
	if err != nil {
		return nil, translateErr(err)
	}
	for _, chunk := range chunkUint64s(evalIDs, batchChunkSize) {
		var rows []model.ProductEvaluationCompetitor
		if err := r.db.WithContext(ctx).
			Where("workspace_id = ? AND marketplace = ? AND evaluation_id IN ?", wsID, marketplace, chunk).
			Order("sort_order ASC, id ASC").
			Find(&rows).Error; err != nil {
			return nil, translateErr(err)
		}
		for _, c := range rows {
			pubID := evalToPublic[c.EvaluationID]
			if pubID == 0 {
				continue
			}
			out[pubID] = append(out[pubID], domain.CompetitorRel{
				ID:                 c.ID,
				CompetitorASIN:     c.CompetitorASIN,
				Role:               domain.Role(c.Role),
				IsSelected:         c.IsSelected,
				SortOrder:          c.SortOrder,
				PriceOverrideMinor: c.ValuePriceOverrideMinor,
			})
		}
	}
	return out, nil
}

// UpsertCompetitor 幂等写入竞品。
func (r *gormResearchRepo) UpsertCompetitor(ctx context.Context, wsID uint64, marketplace string, researchID uint64, rel domain.CompetitorRel) error {
	eval, err := resolveEvaluationByPublicID(ctx, r.db, wsID, marketplace, researchID, false)
	if err != nil {
		return translateErr(err)
	}
	row := model.ProductEvaluationCompetitor{
		WorkspaceID:             wsID,
		Marketplace:             marketplace,
		EvaluationID:            eval.ID,
		CompetitorASIN:          rel.CompetitorASIN,
		Role:                    string(rel.Role),
		IsSelected:              rel.IsSelected,
		SortOrder:               rel.SortOrder,
		ValuePriceOverrideMinor: rel.PriceOverrideMinor,
	}
	updates := map[string]any{
		"role":                       string(rel.Role),
		"is_selected":                rel.IsSelected,
		"sort_order":                 rel.SortOrder,
		"value_price_override_minor": rel.PriceOverrideMinor,
	}
	err = r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "workspace_id"}, {Name: "marketplace"}, {Name: "evaluation_id"}, {Name: "competitor_asin"},
		},
		DoUpdates: clause.Assignments(updates),
	}).Create(&row).Error
	return translateErr(err)
}

// DeleteCompetitor 删除竞品。
func (r *gormResearchRepo) DeleteCompetitor(ctx context.Context, wsID uint64, marketplace string, researchID uint64, asin string) (bool, error) {
	eval, found, err := lookupEvaluationOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return false, translateErr(err)
	}
	if !found {
		return false, nil
	}
	res := r.db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND competitor_asin = ?", wsID, marketplace, eval.ID, asin).
		Delete(&model.ProductEvaluationCompetitor{})
	if res.Error != nil {
		return false, translateErr(res.Error)
	}
	return res.RowsAffected > 0, nil
}

// ListKeywordLinks 查询列表：关键词关联列表。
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
	eval, found, err := lookupEvaluationOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return nil, translateErr(err)
	}
	if !found {
		return nil, nil
	}
	var row model.ProductEvaluationLog
	err = r.db.WithContext(ctx).
		Where("log_scope = ? AND workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND operation_id = ?",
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
	eval, err := resolveEvaluationByPublicID(ctx, r.db, entry.WorkspaceID, entry.Marketplace, entry.ResearchID, false)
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
			EvaluationID:        eval.ID,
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
	eval, found, err := lookupEvaluationOrNil(ctx, r.db, wsID, marketplace, researchID)
	if err != nil {
		return nil, translateErr(err)
	}
	if !found {
		return []application.AuditLogEntry{}, nil
	}
	q := r.db.WithContext(ctx).
		Where("log_scope = ? AND workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND research_log_public_id IS NOT NULL",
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

// WithdrawResearch 仅释放调研主档，保留商品和上游初筛。
func (r *gormResearchRepo) WithdrawResearch(ctx context.Context, rec *domain.ResearchAggregate) error {
	var eval model.ProductEvaluation
	if err := r.db.WithContext(ctx).
		Select("id").
		Where("workspace_id = ? AND marketplace = ? AND research_public_id = ? AND research_version = ? AND has_research = ?",
			rec.WorkspaceID, rec.Marketplace, rec.ID, rec.Version, true).
		First(&eval).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return domain.Aborted(domain.ReasonVersionConflict, "调研已变更，请刷新", nil)
		}
		return translateErr(err)
	}
	res := r.db.WithContext(ctx).Model(&model.ProductEvaluation{}).
		Where("id = ? AND research_version = ? AND has_research = ?", eval.ID, rec.Version, true).
		UpdateColumns(map[string]any{
			"has_research":                      false,
			"research_public_id":                nil,
			"research_status":                   string(domain.StatusPending),
			"note_trend":                        "",
			"note_diff":                         "",
			"note_summary":                      "",
			"target_selected":                   true,
			"target_value_price_override_minor": nil,
			"last_concluded_at":                 nil,
		})
	if res.Error != nil {
		return translateErr(res.Error)
	}
	if res.RowsAffected != 1 {
		return domain.Aborted(domain.ReasonVersionConflict, "调研已变更，请刷新", nil)
	}
	// 清空调研命令日志的 operation_id 唯一键占位，保留审计记录同时允许该 ASIN 后续重新加入调研或作为切换主款目标。
	if err := r.db.WithContext(ctx).
		Model(&model.ProductEvaluationLog{}).
		Where("log_scope = ? AND workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND operation_id IS NOT NULL",
			model.LogScopeResearchCommand, rec.WorkspaceID, rec.Marketplace, eval.ID).
		UpdateColumn("operation_id", nil).Error; err != nil {
		return translateErr(err)
	}
	return nil
}

// Only explicit merge/split events determine membership. Batch by evaluation so
// an intervening conclusion or keyword edit cannot obscure the last group event.
// loadGroups 批量读取各商品最近一次合并或拆分事件。
func (r *gormResearchRepo) loadGroups(ctx context.Context, ws uint64, mp string, records map[uint64]*domain.ResearchAggregate) error {
	ids := make([]uint64, 0, len(records))
	for id := range records {
		ids = append(ids, id)
	}
	for _, batch := range chunkUint64s(ids, batchChunkSize) {
		latest := r.db.WithContext(ctx).Model(&model.ProductEvaluationLog{}).Select("MAX(id)").Where("workspace_id=? AND marketplace=? AND log_scope=? AND evaluation_id IN ? AND command_type IN ?", ws, mp, model.LogScopeResearchCommand, batch, []string{"MergeResearch", "SplitResearch"}).Group("evaluation_id")
		var events []model.ProductEvaluationLog
		if err := r.db.WithContext(ctx).Select("evaluation_id", "after_json").Where("id IN (?) AND workspace_id=? AND marketplace=? AND command_type=?", latest, ws, mp, "MergeResearch").Find(&events).Error; err != nil {
			return translateErr(err)
		}
		for _, event := range events {
			rec := records[event.EvaluationID]
			var group domain.ResearchGroup
			if err := json.Unmarshal(event.AfterJSON, &group); err != nil {
				return err
			}
			found := false
			for _, m := range group.Members {
				if m.ID == rec.ID && m.ASIN == rec.TargetASIN {
					found = true
					break
				}
			}
			if !found {
				return domain.InvalidArgument("调研分组与当前商品不匹配")
			}
			rec.Group = &group
		}
	}
	return nil
}
