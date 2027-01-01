package infrastructure

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"seller-ops/backend/internal/domain/selection/research"
	"seller-ops/backend/internal/model"
)

type roundRow struct {
	model.Research
	ASIN               string
	IsSelected         bool
	PriceOverrideMinor *int64
	ParentID           uint64
}

// roundQuery 按空间和站点关联调研、主款参与项与有效组合。
func roundQuery(db *gorm.DB, ws uint64, mp string) *gorm.DB {
	return db.Table("researches AS h").Select("h.*, p.asin, i.is_selected, i.price_override_minor, l.parent_research_id AS parent_id").
		Joins("JOIN products p ON p.id=h.target_product_id AND p.workspace_id=h.workspace_id AND p.marketplace=h.marketplace").
		Joins("JOIN research_items i ON i.research_id=h.id AND i.product_id=p.id AND i.removed_at IS NULL").
		Joins("LEFT JOIN research_relations l ON l.active_child_id=h.id AND l.workspace_id=h.workspace_id AND l.marketplace=h.marketplace").
		Where("h.workspace_id=? AND h.marketplace=?", ws, mp)
}

// aggregate 公开编号作为业务标识，内部编号不对外暴露。
func (row roundRow) aggregate() domain.ResearchAggregate {
	return domain.ResearchAggregate{ID: row.PublicID, WorkspaceID: row.WorkspaceID, Marketplace: row.Marketplace, Name: row.Name, TargetASIN: row.ASIN, TargetSelected: row.IsSelected, TargetValuePriceOverrideMinor: row.PriceOverrideMinor, Status: domain.Status(row.Status), NoteTrend: row.NoteTrend, NoteDiff: row.NoteDiff, NoteSummary: row.NoteSummary, Version: row.Version, UpdatedBy: row.UpdatedBy, UpdatedAt: row.UpdatedAt, LastConcludedAt: row.ConcludedAt, Archived: row.ArchivedAt != nil}
}

// hydrate 批量加载成员快照，避免逐条查日志。
func hydrate(db *gorm.DB, ws uint64, mp string, rows []roundRow) ([]domain.ResearchAggregate, error) {
	out := make([]domain.ResearchAggregate, len(rows))
	parents := map[uint64]*domain.ResearchGroup{}
	var ids []uint64
	for j, v := range rows {
		out[j] = v.aggregate()
		id := v.ParentID
		if v.Kind == "merged" {
			id = v.ID
		}
		if id == 0 {
			continue
		}
		if parents[id] == nil {
			ids = append(ids, id)
			parents[id] = &domain.ResearchGroup{}
		}
		out[j].Group = parents[id]
	}
	if len(ids) == 0 {
		return out, nil
	}
	var links []struct {
		ParentResearchID, PublicID uint64
		Name                       string
		BeforeJSON                 []byte
	}
	err := db.Table("research_relations l").Select("l.parent_research_id, h.public_id,h.name,l.before_json").
		Joins("JOIN researches h ON h.id=l.parent_research_id AND h.workspace_id=l.workspace_id AND h.marketplace=l.marketplace").
		Where("l.workspace_id=? AND l.marketplace=? AND l.parent_research_id IN ?", ws, mp, ids).
		Order("l.parent_research_id,l.sort_order").Scan(&links).Error
	if err != nil {
		return nil, err
	}
	for _, link := range links {
		g := parents[link.ParentResearchID]
		g.Name = link.Name
		g.CompositeID = link.PublicID
		var m domain.GroupMember
		if err := json.Unmarshal(link.BeforeJSON, &m); err != nil {
			return nil, err
		}
		g.Members = append(g.Members, m)
	}
	for _, group := range parents {
		if len(group.Members) < 2 {
			return nil, domain.InvalidArgument("组合成员不完整")
		}
	}
	return out, nil
}

// round 读取时跳转组合，写入时锁定原编号。
func (r *gormResearchRepo) round(ctx context.Context, ws uint64, mp string, id uint64, asin string, lock bool) (*domain.ResearchAggregate, error) {
	db := r.db.WithContext(ctx)
	q := roundQuery(db, ws, mp)
	if asin != "" {
		q = q.Where("h.kind='single' AND h.archived_at IS NULL AND p.asin=?", asin).Order("h.updated_at DESC, h.id DESC")
	} else {
		q = q.Where("h.public_id=?", id)
	}
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var v roundRow
	err := q.Take(&v).Error
	if errors.Is(err, gorm.ErrRecordNotFound) && asin != "" {
		return nil, nil
	}
	if err != nil {
		return nil, translateErr(err)
	}
	if !lock && v.ParentID != 0 {
		var parent roundRow
		if err := roundQuery(db, ws, mp).Where("h.id=? AND h.archived_at IS NULL", v.ParentID).Take(&parent).Error; err != nil {
			return nil, translateErr(err)
		}
		v = parent
	}
	list, err := hydrate(db, ws, mp, []roundRow{v})
	if err != nil {
		return nil, err
	}
	return &list[0], nil
}

// GetByID 按公开编号读取有效视图。
func (r *gormResearchRepo) GetByID(ctx context.Context, ws uint64, mp string, id uint64) (*domain.ResearchAggregate, error) {
	return r.round(ctx, ws, mp, id, "", false)
}

// GetByIDForUpdate 按请求编号锁定真实所有者。
func (r *gormResearchRepo) GetByIDForUpdate(ctx context.Context, ws uint64, mp string, id uint64) (*domain.ResearchAggregate, error) {
	return r.round(ctx, ws, mp, id, "", true)
}

// GetByASIN 从当前有效主款进入调研。
func (r *gormResearchRepo) GetByASIN(ctx context.Context, ws uint64, mp, asin string) (*domain.ResearchAggregate, error) {
	return r.round(ctx, ws, mp, 0, asin, false)
}

// CountForUpdate 按有效单款市场数计算名额。
func (r *gormResearchRepo) CountForUpdate(ctx context.Context, ws uint64, mp string) (int64, error) {
	var ids []uint64
	err := r.db.WithContext(ctx).Model(&model.Research{}).Clauses(clause.Locking{Strength: "UPDATE"}).Where("workspace_id=? AND marketplace=? AND kind='single' AND archived_at IS NULL", ws, mp).Order("id").Pluck("id", &ids).Error
	return int64(len(ids)), err
}

// ListAll 只返回当前可见的单款与组合。
func (r *gormResearchRepo) ListAll(ctx context.Context, ws uint64, mp string) ([]domain.ResearchAggregate, error) {
	db := r.db.WithContext(ctx)
	var rows []roundRow
	if err := roundQuery(db, ws, mp).Where("h.archived_at IS NULL AND l.id IS NULL").Order("h.updated_at DESC,h.public_id DESC").Scan(&rows).Error; err != nil {
		return nil, translateErr(err)
	}
	return hydrate(db, ws, mp, rows)
}

// Mirror only the screening badge for readers that still consume the product projection.
// badge 同步商品库的只读状态投影，保留初筛更新时间。
func (r *gormResearchRepo) badge(ctx context.Context, rec *domain.ResearchAggregate, clear bool) error {
	asins := []string{rec.TargetASIN}
	if rec.Group != nil && rec.Group.CompositeID == rec.ID {
		for _, v := range rec.Group.Members {
			asins = append(asins, v.ASIN)
		}
	}
	updates := map[string]any{"research_updated_at": rec.UpdatedAt, "has_research": !clear, "research_status": string(rec.Status), "note_summary": rec.NoteSummary}
	if clear {
		updates["research_status"] = "pending"
		updates["note_summary"] = ""
		updates["research_public_id"] = nil
	}
	return r.db.WithContext(ctx).Model(&model.ProductEvaluation{}).Where("workspace_id=? AND marketplace=? AND asin IN ?", rec.WorkspaceID, rec.Marketplace, asins).UpdateColumns(updates).Error
}

// CreateRecord 新建单款并消费联动放弃说明。
func (r *gormResearchRepo) CreateRecord(ctx context.Context, rec *domain.ResearchAggregate) error {
	eid, err := r.ensureEvaluationIDForASIN(ctx, rec.WorkspaceID, rec.Marketplace, "", rec.TargetASIN, rec.UpdatedAt)
	if err != nil {
		return err
	}
	db := r.db.WithContext(ctx)
	var e model.ProductEvaluation
	if err = db.Clauses(clause.Locking{Strength: "UPDATE"}).First(&e, eid).Error; err != nil {
		return err
	}
	if e.LinkedRejectionNote != nil && rec.NoteSummary == "" {
		rec.NoteSummary = *e.LinkedRejectionNote
	}
	if err = db.Model(&e).UpdateColumns(clearLinked()).Error; err != nil {
		return err
	}
	if _, err = r.insertRound(ctx, rec, e.ProductID, "single", rec.Name); err != nil {
		return err
	}
	return r.badge(ctx, rec, false)
}

// clearLinked 清除已经转为独立调研的标记。
func clearLinked() map[string]any {
	return map[string]any{"linked_rejected_at": nil, "linked_rejected_by": nil, "linked_source_research_id": nil, "linked_rejection_note": nil}
}

// insertRound 共用原公开编号序列并建立稳定主款参与行。
func (r *gormResearchRepo) insertRound(ctx context.Context, rec *domain.ResearchAggregate, productID uint64, kind, name string) (uint64, error) {
	db := r.db.WithContext(ctx)
	h := model.Research{WorkspaceID: rec.WorkspaceID, Marketplace: rec.Marketplace, Name: name, Kind: kind, TargetProductID: productID, Status: string(rec.Status), NoteTrend: rec.NoteTrend, NoteDiff: rec.NoteDiff, NoteSummary: rec.NoteSummary, Version: rec.Version, CreatedBy: rec.UpdatedBy, UpdatedBy: rec.UpdatedBy, ConcludedAt: rec.LastConcludedAt, CreatedAt: rec.UpdatedAt, UpdatedAt: rec.UpdatedAt}
	pub, err := withPublicIDRetry(ctx, db, "researches", "public_id", "uk_research_public", func(id uint64) error { h.PublicID = id; h.ID = 0; return db.Create(&h).Error })
	if err != nil {
		return 0, translateErr(err)
	}
	rec.ID = pub
	return h.ID, db.Create(&model.ResearchItem{ResearchID: h.ID, ProductID: productID, Role: string(domain.RoleDirect), IsSelected: rec.TargetSelected, PriceOverrideMinor: rec.TargetValuePriceOverrideMinor}).Error
}

// UpdateRecordVersioned 乐观更新状态、主款设置及商品库投影。
func (r *gormResearchRepo) UpdateRecordVersioned(ctx context.Context, rec *domain.ResearchAggregate, expected uint64) error {
	db := r.db.WithContext(ctx)
	x := db.Model(&model.Research{}).Where("workspace_id=? AND marketplace=? AND public_id=? AND version=? AND archived_at IS NULL", rec.WorkspaceID, rec.Marketplace, rec.ID, expected).
		UpdateColumns(map[string]any{"name": rec.Name, "version": rec.Version, "updated_by": rec.UpdatedBy, "updated_at": rec.UpdatedAt, "status": rec.Status, "note_diff": rec.NoteDiff, "note_trend": rec.NoteTrend, "note_summary": rec.NoteSummary, "concluded_at": rec.LastConcludedAt})
	if x.Error != nil {
		return x.Error
	}
	if x.RowsAffected != 1 {
		return domain.Aborted(domain.ReasonVersionConflict, "调研版本已变化", nil)
	}
	h, err := resolveRound(ctx, db, rec.WorkspaceID, rec.Marketplace, rec.ID, false)
	if err != nil {
		return err
	}
	if err = db.Model(&model.ResearchItem{}).Where("research_id=? AND product_id=? AND removed_at IS NULL", h.ID, h.ProductID).Updates(map[string]any{"is_selected": rec.TargetSelected, "price_override_minor": rec.TargetValuePriceOverrideMinor}).Error; err != nil {
		return err
	}
	if rec.Group != nil && rec.Group.CompositeID != rec.ID {
		return nil
	}
	return r.badge(ctx, rec, false)
}

// WithdrawResearch 归档后释放有效单款约束，保留明细。
func (r *gormResearchRepo) WithdrawResearch(ctx context.Context, rec *domain.ResearchAggregate) error {
	if rec.Group != nil {
		return domain.InvalidArgument("请先拆分调研")
	}
	if err := r.db.WithContext(ctx).Model(&model.Research{}).Where("workspace_id=? AND marketplace=? AND public_id=? AND version=? AND archived_at IS NULL", rec.WorkspaceID, rec.Marketplace, rec.ID, rec.Version).UpdateColumn("archived_at", rec.UpdatedAt).Error; err != nil {
		return err
	}
	return r.badge(ctx, rec, true)
}

// SwitchTargetASIN 只交换参与角色和主款指针。
func (r *gormResearchRepo) SwitchTargetASIN(ctx context.Context, ws uint64, mp, currency string, id uint64, asin string, oldRole domain.Role, oldSort int32, now time.Time) error {
	db := r.db.WithContext(ctx)
	h, err := resolveRound(ctx, db, ws, mp, id, true)
	if err != nil {
		return err
	}
	var it model.ResearchItem
	if err = db.Table("research_items i").Select("i.*").Joins("JOIN products p ON p.id=i.product_id").Where("i.research_id=? AND i.removed_at IS NULL AND p.workspace_id=? AND p.marketplace=? AND p.asin=?", h.ID, ws, mp, asin).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&it).Error; err != nil {
		return err
	}
	eid, err := r.ensureEvaluationIDForASIN(ctx, ws, mp, currency, asin, now)
	if err != nil {
		return err
	}
	if err = db.Model(&model.ProductEvaluation{}).Where("id=?", eid).UpdateColumns(clearLinked()).Error; err != nil {
		return err
	}
	if err = db.Model(&model.ResearchItem{}).Where("research_id=? AND product_id=?", h.ID, h.ProductID).Updates(map[string]any{"role": oldRole, "sort_order": oldSort, "is_selected": h.IsSelected && oldRole != domain.RoleSibling}).Error; err != nil {
		return err
	}
	if err = db.Model(&it).Updates(map[string]any{"sort_order": 0, "role": domain.RoleDirect}).Error; err != nil {
		return err
	}
	x := db.Model(&model.Research{}).Where("id=? AND kind='single' AND archived_at IS NULL", h.ID).UpdateColumn("target_product_id", it.ProductID)
	if x.Error != nil {
		return translateErr(x.Error)
	}
	if x.RowsAffected != 1 {
		return domain.InvalidArgument("主款不可切换")
	}
	return r.badge(ctx, &domain.ResearchAggregate{WorkspaceID: ws, Marketplace: mp, TargetASIN: h.ASIN, UpdatedAt: now}, true)
}

// ListCompetitors 返回当前调研的非主款参与项。
func (r *gormResearchRepo) ListCompetitors(ctx context.Context, ws uint64, mp string, id uint64) ([]domain.CompetitorRel, error) {
	all, err := r.ListCompetitorsByResearchIDs(ctx, ws, mp, []uint64{id})
	return all[id], err
}

// ListCompetitorsByResearchIDs 按公开调研号批量查询，忽略已移除行。
func (r *gormResearchRepo) ListCompetitorsByResearchIDs(ctx context.Context, ws uint64, mp string, ids []uint64) (map[uint64][]domain.CompetitorRel, error) {
	out := map[uint64][]domain.CompetitorRel{}
	for _, batch := range chunkUint64s(ids, batchChunkSize) {
		type item struct {
			PublicID, ID       uint64
			CompetitorASIN     string
			Role               domain.Role
			IsSelected         bool
			SortOrder          int32
			PriceOverrideMinor *int64
		}
		var data []item
		err := r.db.WithContext(ctx).Table("research_items i").Select("h.public_id,i.id,p.asin AS competitor_asin,i.role,i.is_selected,i.sort_order,i.price_override_minor").
			Joins("JOIN researches h ON h.id=i.research_id JOIN products p ON p.id=i.product_id AND p.workspace_id=h.workspace_id AND p.marketplace=h.marketplace").
			Where("h.workspace_id=? AND h.marketplace=? AND h.public_id IN ? AND i.product_id<>h.target_product_id AND i.removed_at IS NULL", ws, mp, batch).Order("i.sort_order,i.id").Scan(&data).Error
		if err != nil {
			return nil, err
		}
		for _, c := range data {
			out[c.PublicID] = append(out[c.PublicID], domain.CompetitorRel{ID: c.ID, CompetitorASIN: c.CompetitorASIN, Role: c.Role, IsSelected: c.IsSelected, SortOrder: c.SortOrder, PriceOverrideMinor: c.PriceOverrideMinor})
		}
	}
	return out, nil
}

// UpsertCompetitor 校验商品归属并更新参与项。
func (r *gormResearchRepo) UpsertCompetitor(ctx context.Context, ws uint64, mp string, id uint64, rel domain.CompetitorRel) error {
	h, err := resolveRound(ctx, r.db, ws, mp, id, false)
	if err != nil {
		return err
	}
	var p model.Product
	if err = r.db.WithContext(ctx).Where("workspace_id=? AND marketplace=? AND asin=?", ws, mp, rel.CompetitorASIN).Select("id").Take(&p).Error; err != nil {
		return err
	}
	if p.ID == h.ProductID {
		return domain.InvalidArgument("主款不能作为自己的竞品")
	}
	return r.upsertItem(ctx, h.ID, p.ID, rel)
}

// upsertItem 复用原参与行及分组关系。
func (r *gormResearchRepo) upsertItem(ctx context.Context, id, pid uint64, rel domain.CompetitorRel) error {
	it := model.ResearchItem{ResearchID: id, ProductID: pid, Role: string(rel.Role), IsSelected: rel.IsSelected, PriceOverrideMinor: rel.PriceOverrideMinor, SortOrder: rel.SortOrder}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{DoUpdates: clause.AssignmentColumns([]string{"role", "is_selected", "sort_order", "price_override_minor", "removed_at", "updated_at"})}).Create(&it).Error
}

// DeleteCompetitor 停用竞品但保留历史标签。
func (r *gormResearchRepo) DeleteCompetitor(ctx context.Context, ws uint64, mp string, id uint64, asin string) (bool, error) {
	x := r.db.WithContext(ctx).Exec("UPDATE research_items i JOIN researches h ON h.id=i.research_id JOIN products p ON p.id=i.product_id AND p.workspace_id=h.workspace_id AND p.marketplace=h.marketplace SET i.removed_at=UTC_TIMESTAMP(3),i.updated_at=UTC_TIMESTAMP(3) WHERE h.workspace_id=? AND h.marketplace=? AND h.public_id=? AND h.archived_at IS NULL AND p.asin=? AND i.product_id<>h.target_product_id AND i.removed_at IS NULL", ws, mp, id, asin)
	return x.RowsAffected > 0, x.Error
}

// CreateComposite persists the union once. The original member rows remain independently editable.
// CreateComposite 冻结合并前结论，持久化组合参与集合。
func (r *gormResearchRepo) CreateComposite(ctx context.Context, c *domain.ResearchAggregate, members []*domain.ResearchAggregate, items []domain.CompetitorRel) error {
	db := r.db.WithContext(ctx)
	ws, mp := c.WorkspaceID, c.Marketplace
	first, err := resolveRound(ctx, db, ws, mp, members[0].ID, true)
	if err != nil {
		return err
	}
	id, err := r.insertRound(ctx, c, first.ProductID, "merged", c.Group.Name)
	if err != nil {
		return err
	}
	c.Group.CompositeID = c.ID
	links := make([]model.ResearchRelation, 0, len(members))
	for i, m := range members {
		row, err := resolveRound(ctx, db, ws, mp, m.ID, true)
		if err != nil {
			return err
		}
		if row.ArchivedAt != nil || row.Kind != "single" {
			return domain.InvalidArgument("只能合并有效的单款调研")
		}
		raw, err := json.Marshal(m.Snapshot())
		if err != nil {
			return err
		}
		links = append(links, model.ResearchRelation{WorkspaceID: ws, Marketplace: mp, ParentResearchID: id, ChildResearchID: row.ID, SourceVersion: m.Version, SortOrder: int32(i), BeforeJSON: raw, CreatedBy: c.UpdatedBy, CreatedAt: c.UpdatedAt})
		if i > 0 {
			x := db.Model(&model.Research{}).Where("id=? AND version=? AND archived_at IS NULL", row.ID, m.Version).UpdateColumns(map[string]any{"version": gorm.Expr("version+1"), "updated_at": c.UpdatedAt, "updated_by": c.UpdatedBy})
			if x.Error != nil {
				return x.Error
			}
			if x.RowsAffected != 1 {
				return domain.Aborted(domain.ReasonVersionConflict, "成员版本已变化", nil)
			}
		}
	}
	if err = db.Create(&links).Error; err != nil {
		return translateErr(err)
	}
	var asins []string
	for _, v := range items {
		asins = append(asins, v.CompetitorASIN)
	}
	var ps []model.Product
	if err = db.Select("id", "asin").Where("workspace_id=? AND marketplace=? AND asin IN ?", ws, mp, asins).Find(&ps).Error; err != nil {
		return err
	}
	ids := map[string]uint64{}
	for _, p := range ps {
		ids[p.ASIN] = p.ID
	}
	rows := make([]model.ResearchItem, 0, len(items))
	for i, v := range items {
		pid := ids[v.CompetitorASIN]
		if pid == 0 {
			return domain.InvalidArgument("合并来源商品不存在")
		}
		rows = append(rows, model.ResearchItem{ResearchID: id, ProductID: pid, Role: string(v.Role), IsSelected: v.IsSelected, PriceOverrideMinor: v.PriceOverrideMinor, SortOrder: int32(i + 1)})
	}
	if err = db.CreateInBatches(&rows, 300).Error; err != nil {
		return err
	}
	return r.badge(ctx, c, false)
}

// EndComposite 恢复成员结论并归档组合，不覆盖期间编辑。
func (r *gormResearchRepo) EndComposite(ctx context.Context, c *domain.ResearchAggregate, actor string, now time.Time) (uint64, error) {
	db := r.db.WithContext(ctx)
	row, err := resolveRound(ctx, db, c.WorkspaceID, c.Marketplace, c.ID, true)
	if err != nil {
		return 0, err
	}
	x := db.Model(&model.ResearchRelation{}).Where("parent_research_id=? AND ended_at IS NULL", row.ID).UpdateColumn("ended_at", now)
	if x.Error != nil {
		return 0, x.Error
	}
	if int(x.RowsAffected) != len(c.Group.Members) {
		return 0, domain.Aborted(domain.ReasonVersionConflict, "组合已变化", nil)
	}
	var version uint64
	for i, m := range c.Group.Members {
		rec, err := r.GetByIDForUpdate(ctx, c.WorkspaceID, c.Marketplace, m.ID)
		if err != nil {
			return 0, err
		}
		if rec.Archived || rec.Group != nil || rec.TargetASIN != m.ASIN {
			return 0, domain.InvalidArgument("来源已变更，拆分已取消")
		}
		rec.Restore(m)
		rec.Version++
		rec.UpdatedBy = actor
		rec.UpdatedAt = now
		if err = r.UpdateRecordVersioned(ctx, rec, rec.Version-1); err != nil {
			return 0, err
		}
		if i == 0 {
			version = rec.Version
		}
	}
	return version, db.Model(&model.Research{}).Where("id=? AND archived_at IS NULL", row.ID).UpdateColumns(map[string]any{"archived_at": now, "updated_at": now, "updated_by": actor, "version": gorm.Expr("version+1")}).Error
}
