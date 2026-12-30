package gormrepo

import (
	"context"
	"encoding/json"
	"strings"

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

// SaveActiveCalculation 在单一事务中锁初筛商品行、停用旧初筛测算版本、写入新有效测算记录，并同步更新 product_evaluations 利润快照（绝不触碰调研成本多方案）。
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
		if err := tx.Scopes(ScreeningEvalScope(workspaceID)).
			Where("product_id = ?", calc.ItemID).
			First(&eval).Error; err != nil {
			return err
		}

		var latest model.ProfitCalculation
		nextVersion := 1
		err := tx.Model(&model.ProfitCalculation{}).
			Scopes(WithWorkspace(workspaceID)).
			Where("calc_kind = ? AND item_id = ?", model.CalcKindScreening, calc.ItemID).
			Clauses(clause.OrderBy{Columns: []clause.OrderByColumn{
				{Column: clause.Column{Name: "version"}, Desc: true},
			}}).
			First(&latest).Error
		if err == nil {
			nextVersion = latest.Version + 1
		} else if err != gorm.ErrRecordNotFound {
			return err
		}

		if err := tx.Model(&model.ProfitCalculation{}).
			Scopes(WithWorkspace(workspaceID)).
			Where("calc_kind = ? AND item_id = ? AND is_active = ?", model.CalcKindScreening, calc.ItemID, true).
			Updates(map[string]any{"is_active": false}).Error; err != nil {
			return err
		}

		calc.WorkspaceID = workspaceID
		calc.CalcKind = model.CalcKindScreening
		calc.Marketplace = "US"
		calc.EvaluationID = eval.ID
		if calc.Version <= 0 {
			calc.Version = nextVersion
		}
		calc.IsActive = true
		if calc.Currency == "" {
			calc.Currency = "USD"
		}
		if err := tx.Create(calc).Error; err != nil {
			return err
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
	err := r.db.WithContext(ctx).
		Scopes(WithWorkspace(workspaceID)).
		Where("calc_kind = ? AND is_active = ?", model.CalcKindScreening, true).
		Where(clause.IN{Column: clause.Column{Name: "item_id"}, Values: uint64SliceToAny(itemIDs)}).
		Clauses(clause.OrderBy{Columns: []clause.OrderByColumn{
			{Column: clause.Column{Name: "version"}, Desc: true},
			{Column: clause.Column{Name: "id"}, Desc: true},
		}}).
		Find(&rows).Error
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
