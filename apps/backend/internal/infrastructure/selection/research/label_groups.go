package infrastructure

import (
	"context"
	"encoding/json"
	"gorm.io/gorm/clause"
	"seller-ops/backend/internal/application/selection/research"
	"seller-ops/backend/internal/domain/selection/research"
	"seller-ops/backend/internal/model"
	"time"
)

// LabelGroups 批量读取当前分组与可回看的历史组合编号。
func (r *gormResearchRepo) LabelGroups(ctx context.Context, ws uint64, mp string, id uint64) ([]application.LabelGroup, []uint64, error) {
	db := r.db.WithContext(ctx)
	h, err := resolveRound(ctx, db, ws, mp, id, false)
	if err != nil {
		return nil, nil, err
	}
	var groups []application.LabelGroup
	err = db.Model(&model.ResearchGroup{}).Where("research_id=? AND archived_at IS NULL", h.ID).Order("sort_order,id").Scan(&groups).Error
	if err != nil {
		return nil, nil, err
	}
	if len(groups) > 0 {
		var links []struct {
			GroupID uint64
			ASIN    string
		}
		err = db.Table("research_group_members m").Select("m.group_id,p.asin").Joins("JOIN research_items i ON i.id=m.research_item_id AND i.research_id=m.research_id AND i.removed_at IS NULL JOIN products p ON p.id=i.product_id").Where("m.research_id=? AND p.workspace_id=? AND p.marketplace=?", h.ID, ws, mp).Order("i.sort_order,i.id").Scan(&links).Error
		if err != nil {
			return nil, nil, err
		}
		byGroup := map[uint64][]string{}
		for _, v := range links {
			byGroup[v.GroupID] = append(byGroup[v.GroupID], v.ASIN)
		}
		for j := range groups {
			groups[j].ASINs = byGroup[groups[j].ID]
		}
	}
	var history []uint64
	err = db.Table("research_relations l").Joins("JOIN researches c ON c.id=l.parent_research_id AND c.workspace_id=l.workspace_id AND c.marketplace=l.marketplace").Where("l.workspace_id=? AND l.marketplace=? AND l.child_research_id=? AND l.ended_at IS NOT NULL AND c.archived_at IS NOT NULL", ws, mp, h.ID).Order("l.ended_at DESC").Pluck("c.public_id", &history).Error
	return groups, history, err
}

// SaveLabelGroup 仅允许关联同一轮次中的有效参与行，移出后保留旧标签。
func (r *gormResearchRepo) SaveLabelGroup(ctx context.Context, ws uint64, mp string, id uint64, g application.LabelGroup, archive bool, actor string, now time.Time) (uint64, error) {
	db := r.db.WithContext(ctx)
	h, err := resolveRound(ctx, db, ws, mp, id, true)
	if err != nil {
		return 0, err
	}
	row := model.ResearchGroup{ID: g.ID, ResearchID: h.ID, Name: g.Name, Color: g.Color, SortOrder: g.SortOrder, CreatedBy: actor}
	if g.ID != 0 {
		q := db.Where("research_id=? AND id=? AND archived_at IS NULL", h.ID, g.ID)
		if err = q.Take(&row).Error; err != nil {
			return 0, translateErr(err)
		}
		if archive {
			return row.ID, db.Model(&row).Update("archived_at", now).Error
		}
		if err = db.Model(&row).Updates(map[string]any{"name": g.Name, "color": g.Color, "sort_order": g.SortOrder}).Error; err != nil {
			return 0, translateErr(err)
		}
	} else {
		if archive {
			return 0, domain.InvalidArgument("无效分组")
		}
		if err = db.Create(&row).Error; err != nil {
			return 0, translateErr(err)
		}
	}
	var items []struct {
		ID   uint64
		ASIN string
	}
	err = db.Table("research_items i").Select("i.id,p.asin").Joins("JOIN products p ON p.id=i.product_id").Where("i.research_id=? AND i.removed_at IS NULL AND p.workspace_id=? AND p.marketplace=?", h.ID, ws, mp).Scan(&items).Error
	if err != nil {
		return 0, err
	}
	chosen := map[string]bool{}
	for _, asin := range g.ASINs {
		chosen[asin] = true
	}
	var remove []uint64
	var add []model.ResearchGroupMember
	for _, v := range items {
		if chosen[v.ASIN] {
			add = append(add, model.ResearchGroupMember{ResearchID: h.ID, GroupID: row.ID, ResearchItemID: v.ID})
			delete(chosen, v.ASIN)
		} else {
			remove = append(remove, v.ID)
		}
	}
	if len(chosen) > 0 {
		return 0, domain.InvalidArgument("分组包含本调研之外的商品")
	}
	if len(remove) > 0 {
		if err = db.Where("research_id=? AND group_id=? AND research_item_id IN ?", h.ID, row.ID, remove).Delete(&model.ResearchGroupMember{}).Error; err != nil {
			return 0, err
		}
	}
	if len(add) > 0 {
		err = db.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&add, 200).Error
	}
	return row.ID, err
}

// Benchmark 保存当时的参与项及价格快照，跨调研不建立直接分组引用。
func (r *gormResearchRepo) Benchmark(ctx context.Context, ws uint64, mp string, entry, owner, group uint64, now time.Time) (*uint64, string, error) {
	h, err := resolveRound(ctx, r.db, ws, mp, entry, false)
	if err != nil {
		return nil, "", err
	}
	var g model.ResearchGroup
	if err = r.db.WithContext(ctx).Where("id=? AND research_id=? AND archived_at IS NULL", group, h.ID).Take(&g).Error; err != nil {
		return nil, "", domain.InvalidArgument("对标组不属于当前调研或已归档")
	}
	var rows []struct {
		ASIN        string
		PriceMinor  *int64
		Currency    string
		PriceSource string
		Selected    bool
	}
	err = r.db.WithContext(ctx).Table("research_group_members m").Select("p.asin, COALESCE(i.price_override_minor,p.price_minor) AS price_minor,p.research_currency AS currency, IF(i.price_override_minor IS NULL,'product','override') AS price_source,i.is_selected AS selected").Joins("JOIN research_items i ON i.id=m.research_item_id AND i.research_id=m.research_id AND i.removed_at IS NULL JOIN products p ON p.id=i.product_id").Where("m.research_id=? AND m.group_id=? AND p.workspace_id=? AND p.marketplace=?", h.ID, group, ws, mp).Order("i.id").Scan(&rows).Error
	if err != nil {
		return nil, "", err
	}
	if len(rows) == 0 {
		return nil, "", domain.InvalidArgument("对标组为空")
	}
	mode := "snapshot"
	var key *uint64
	if entry == owner {
		mode = "group"
		key = &group
	}
	raw, err := json.Marshal(map[string]any{"mode": mode, "version": 1, "research": entry, "group": group, "name": g.Name, "at": now, "samples": rows})
	return key, string(raw), err
}
