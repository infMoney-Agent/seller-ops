package gormrepo

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"seller-ops/backend/internal/model"
)

// ProfitCalcRepo 定义初筛利润测算明细与主表状态联动的 GORM 仓储接口（显式限定 calc_kind='screening'）。
type ProfitCalcRepo interface {
	SaveActiveCalculation(ctx context.Context, workspaceID uint64, calc *model.ProfitCalculation) error
	GetActiveByItemIDs(ctx context.Context, workspaceID uint64, itemIDs []uint64) (map[uint64]model.ProfitCalculation, error)
	ListByItemID(ctx context.Context, workspaceID uint64, itemID uint64) ([]model.ProfitCalculation, error)
}

type gormProfitCalcRepo struct {
	store *Store
	db    *gorm.DB
}

// SaveActiveCalculation 在单一事务中锁初筛商品行、保留切换前历史、覆盖本轮唯一测算槽位，并同步更新 product_evaluations 利润快照（绝不触碰调研成本多方案）。
func (r *gormProfitCalcRepo) SaveActiveCalculation(ctx context.Context, workspaceID uint64, calc *model.ProfitCalculation) error {
	return r.store.Transaction(ctx, func(txStore *Store) error {
		tx := txStore.db

		var locked model.Product
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Scopes(ScreeningProductScope(workspaceID)).
			Where("id = ?", calc.ItemID).
			First(&locked).Error; err != nil {
			return err
		}

		var eval model.ProductEvaluation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Scopes(ScreeningEvalScope(workspaceID)).
			Where("product_id = ?", calc.ItemID).
			First(&eval).Error; err != nil {
			return err
		}

		// Serialize on the product and evaluation. Never overwrite a legacy version or a research plan.
		var current model.ProfitCalculation
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("screening_slot = ? AND workspace_id = ? AND marketplace = ? AND evaluation_id = ? AND item_id = ? AND calc_kind = ?", eval.ID, workspaceID, locked.Marketplace, eval.ID, locked.ID, model.CalcKindScreening).Take(&current).Error
		if err != nil && err != gorm.ErrRecordNotFound {
			return err
		}
		calc.ID = 0
		calc.UpdatedAt = time.Now().UTC()
		calc.WorkspaceID = workspaceID
		calc.ASIN = locked.ASIN
		calc.Marketplace = locked.Marketplace
		calc.EvaluationID = eval.ID
		calc.ScreeningSlot = &eval.ID
		calc.ResearchID = nil
		calc.TargetGroupID = nil
		calc.CostPlanPublicID = nil
		calc.CalcKind = model.CalcKindScreening
		calc.IsActive = true
		if calc.Currency == "" {
			calc.Currency = "USD"
		}
		if err == gorm.ErrRecordNotFound {
			var last int
			history := tx.Model(&model.ProfitCalculation{}).Where("workspace_id=? AND marketplace=? AND evaluation_id=? AND item_id=? AND calc_kind=?", workspaceID, locked.Marketplace, eval.ID, locked.ID, model.CalcKindScreening)
			if err := history.Session(&gorm.Session{}).Select("COALESCE(MAX(version),0)").Scan(&last).Error; err != nil {
				return err
			}
			if err := history.Where("is_active = ?", true).UpdateColumn("is_active", false).Error; err != nil {
				return err
			}
			calc.Version = last + 1
			if err := tx.Create(calc).Error; err != nil {
				return err
			}
		} else {
			calc.ID = current.ID
			calc.Version = current.Version + 1
			calc.CreatedAt = current.CreatedAt
			result := tx.Model(&current).Where("screening_slot=? AND calc_kind=?", eval.ID, model.CalcKindScreening).Select("version", "is_active", "ref_stat_month", "selling_price", "purchase_cost", "first_leg_freight", "referral_fee", "fulfillment_fee", "ads_and_other_cost", "profit_margin", "estimated_profit", "currency", "calculated_by", "source_data", "updated_at").Updates(calc)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return gorm.ErrRecordNotFound
			}
		}
		calcID := calc.ID
		evalUpdates := map[string]any{
			"latest_calc_id": &calcID,
		}
		if isIncompleteProfitCalc(calc.SourceData) {
			evalUpdates["profit_calc_status"] = "pending"
			evalUpdates["profit_margin"] = nil
			evalUpdates["estimated_profit"] = nil
		} else {
			margin := calc.ProfitMargin
			profit := calc.EstimatedProfit
			evalUpdates["profit_calc_status"] = "calculated"
			evalUpdates["profit_margin"] = &margin
			evalUpdates["estimated_profit"] = &profit
		}
		if err := tx.Model(&model.ProductEvaluation{}).
			Scopes(ScreeningEvalScope(workspaceID)).
			Where("product_id = ?", calc.ItemID).
			Updates(evalUpdates).Error; err != nil {
			return err
		}
		// 同步 touch 初筛商品 updated_at，保持原单表利润写入后更新时间语义
		return tx.Model(&model.Product{}).
			Scopes(ScreeningProductScope(workspaceID)).
			Where("id = ?", calc.ItemID).
			Update("updated_at", calc.UpdatedAt).Error
	})
}

// isIncompleteProfitCalc 检查利润测算快照是否处于未填完（incomplete）状态。
func isIncompleteProfitCalc(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	var payload struct {
		Output struct {
			State string `json:"state"`
		} `json:"output"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(payload.Output.State), "incomplete")
}

// GetActiveByItemIDs 批量拉取当前页初筛商品的有效利润测算记录，避免 N+1 查询。
func (r *gormProfitCalcRepo) GetActiveByItemIDs(ctx context.Context, workspaceID uint64, itemIDs []uint64) (map[uint64]model.ProfitCalculation, error) {
	result := make(map[uint64]model.ProfitCalculation, len(itemIDs))
	if len(itemIDs) == 0 {
		return result, nil
	}
	var rows []model.ProfitCalculation
	err := r.db.WithContext(ctx).Model(&model.ProfitCalculation{}).Select("profit_calculations.*").
		Joins("JOIN product_evaluations AS pe ON pe.latest_calc_id=profit_calculations.id AND pe.id=profit_calculations.evaluation_id AND pe.workspace_id=profit_calculations.workspace_id AND pe.marketplace=profit_calculations.marketplace AND pe.product_id=profit_calculations.item_id AND pe.deleted_at IS NULL").
		Where("pe.workspace_id=? AND pe.product_id IN ? AND profit_calculations.calc_kind=?", workspaceID, itemIDs, model.CalcKindScreening).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if _, exists := result[row.ItemID]; !exists {
			result[row.ItemID] = row
		}
	}
	return result, nil
}

func (r *gormProfitCalcRepo) ListByItemID(ctx context.Context, workspaceID uint64, itemID uint64) ([]model.ProfitCalculation, error) {
	var rows []model.ProfitCalculation
	err := r.db.WithContext(ctx).
		Scopes(WithWorkspace(workspaceID)).
		Where("calc_kind = ? AND item_id = ?", model.CalcKindScreening, itemID).
		Clauses(clause.OrderBy{Columns: []clause.OrderByColumn{
			{Column: clause.Column{Name: "version"}, Desc: true},
			{Column: clause.Column{Name: "id"}, Desc: true},
		}}).
		Find(&rows).Error
	return rows, err
}
