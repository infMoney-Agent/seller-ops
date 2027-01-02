package infrastructure

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"seller-ops/backend/internal/domain/selection/research"
	"seller-ops/backend/internal/model"
)

const maxPublicIDRetries = 16

// PublicIDSeqKindPrefix 为持久化高水位序列在 screening_configs 中的系统 kind 前缀（workspace_id = 0）。
const PublicIDSeqKindPrefix = "sys_seq_"

// isDuplicateForConstraint 判断错误是否为指定唯一索引导致的 MySQL 1062 冲突。
func isDuplicateForConstraint(err error, indexName string) bool {
	if err == nil || !isMySQLDuplicate(err) {
		return false
	}
	return strings.Contains(err.Error(), indexName)
}

// parseHighWater 从序列配置 JSON 中无损解析 uint64 高水位值（避免 float64 精度丢失）。
func parseHighWater(raw []byte) (uint64, error) {
	if len(raw) == 0 {
		return 0, nil
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var obj map[string]any
	if err := dec.Decode(&obj); err != nil {
		return 0, fmt.Errorf("decode sequence config: %w", err)
	}
	v, ok := obj["high_water"]
	if !ok || v == nil {
		return 0, nil
	}
	switch n := v.(type) {
	case json.Number:
		return strconv.ParseUint(n.String(), 10, 64)
	case string:
		return strconv.ParseUint(strings.TrimSpace(n), 10, 64)
	default:
		return 0, fmt.Errorf("invalid high_water value type %T", v)
	}
}

// allocatePublicID 通过持久化高水位序列行（screening_configs, workspace_id=0）在当前事务内分配单调不可复用的公开 ID。
// 即使目标表最高记录被硬删除或整表删空，高水位仍持久保留，绝不复用已分配过的历史公开 ID；
// 事务回滚时高水位原子回滚，不泄漏未提交的半成品；达到 math.MaxUint64 时显式返回溢出错误。
func allocatePublicID(ctx context.Context, db *gorm.DB, tableName, colName string) (uint64, error) {
	seqKind := PublicIDSeqKindPrefix + colName
	if tableName == "researches" && colName == "public_id" {
		seqKind = PublicIDSeqKindPrefix + "research_public_id"
	}
	// 1. 热路径直接行级排他锁读取当前高水位（避免每次执行 INSERT IGNORE 引发 InnoDB 间隙锁死锁）
	var seqRow struct {
		ID     uint64 `gorm:"column:id"`
		Config []byte `gorm:"column:config"`
	}
	if err := db.WithContext(ctx).Raw(
		"SELECT `id`, `config` FROM `screening_configs` WHERE `workspace_id` = 0 AND `kind` = ? AND `version` = 1 FOR UPDATE",
		seqKind,
	).Scan(&seqRow).Error; err != nil {
		return 0, err
	}
	if seqRow.ID == 0 {
		// 仅冷启动首次执行：幂等初始化全局高水位序列行（workspace_id=0 不干扰任何工作区 rules/profit_template 配置）
		if err := db.WithContext(ctx).Exec(
			"INSERT IGNORE INTO `screening_configs` (`created_at`, `updated_at`, `workspace_id`, `kind`, `version`, `name`, `config`, `config_hash`, `active`, `created_by`) VALUES (NOW(3), NOW(3), 0, ?, 1, ?, '{\"high_water\":0}', '', 0, 'system')",
			seqKind, colName,
		).Error; err != nil {
			return 0, err
		}
		if err := db.WithContext(ctx).Raw(
			"SELECT `id`, `config` FROM `screening_configs` WHERE `workspace_id` = 0 AND `kind` = ? AND `version` = 1 FOR UPDATE",
			seqKind,
		).Scan(&seqRow).Error; err != nil {
			return 0, err
		}
		if seqRow.ID == 0 {
			return 0, fmt.Errorf("sequence row missing for %s", seqKind)
		}
	}
	highWater, err := parseHighWater(seqRow.Config)
	if err != nil {
		return 0, err
	}

	// 3. 与物理表当前最大公开 ID 取较大值，确保在未预灌高水位或历史迁移后严格大于所有历史公开 ID
	var tableMax uint64
	if err := db.WithContext(ctx).Raw(
		fmt.Sprintf("SELECT COALESCE(MAX(`%s`), 0) FROM `%s`", colName, tableName),
	).Scan(&tableMax).Error; err != nil {
		return 0, err
	}
	base := highWater
	if tableMax > base {
		base = tableMax
	}

	// 4. uint64 上限溢出保护
	if base == math.MaxUint64 {
		return 0, domain.Aborted("PUBLIC_ID_OVERFLOW", "公开ID序列已达到 uint64 上限，无法继续分配", nil)
	}
	nextID := base + 1

	// 5. 同事务推进并持久化新高水位
	nextCfg := fmt.Sprintf(`{"high_water":%d}`, nextID)
	if err := db.WithContext(ctx).Exec(
		"UPDATE `screening_configs` SET `config` = ?, `updated_at` = NOW(3) WHERE `id` = ?",
		nextCfg, seqRow.ID,
	).Error; err != nil {
		return 0, err
	}
	return nextID, nil
}

// withPublicIDRetry 在当前事务内分配持久化单调公开 ID 并执行写入回调（若唯一索引极端冲突则推进高水位重试）。
func withPublicIDRetry(ctx context.Context, db *gorm.DB, tableName, colName, indexName string, fn func(pubID uint64) error) (uint64, error) {
	for attempt := 0; attempt < maxPublicIDRetries; attempt++ {
		pubID, err := allocatePublicID(ctx, db, tableName, colName)
		if err != nil {
			return 0, err
		}
		err = fn(pubID)
		if err == nil {
			return pubID, nil
		}
		if isDuplicateForConstraint(err, indexName) {
			continue
		}
		return 0, err
	}
	return 0, domain.Aborted("PUBLIC_ID_RETRY_EXHAUSTED", "公开ID并发分配冲突，请稍后重试", nil)
}

type roundIdentity struct {
	ID, ProductID uint64
	ASIN          string
	IsSelected    bool
	Kind          string
	ArchivedAt    *time.Time
}

// resolveRound 映射永久编号到内部主键并校验商品参与关系。
func resolveRound(ctx context.Context, db *gorm.DB, ws uint64, mp string, id uint64, lock bool) (*roundIdentity, error) {
	q := roundQuery(db.WithContext(ctx), ws, mp).Where("h.public_id=?", id)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var row roundRow
	if err := q.Take(&row).Error; err != nil {
		return nil, err
	}
	return &roundIdentity{row.ID, row.TargetProductID, row.ASIN, row.IsSelected, row.Kind, row.ArchivedAt}, nil
}

// lookupRoundOrNil 按租户和站点查询，可返回未找到。
func lookupRoundOrNil(ctx context.Context, db *gorm.DB, ws uint64, mp string, id uint64) (*roundIdentity, bool, error) {
	row, err := resolveRound(ctx, db, ws, mp, id, false)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	return row, err == nil, err
}

// resolveRoundMap 批量建立公开编号与内部主键的双向索引。
func resolveRoundMap(ctx context.Context, db *gorm.DB, ws uint64, mp string, ids []uint64) ([]uint64, map[uint64]uint64, error) {
	out := map[uint64]uint64{}
	var keys []uint64
	for _, batch := range chunkUint64s(ids, batchChunkSize) {
		var rows []model.Research
		if err := db.WithContext(ctx).Select("id", "public_id").Where("workspace_id=? AND marketplace=? AND public_id IN ?", ws, mp, batch).Find(&rows).Error; err != nil {
			return nil, nil, err
		}
		for _, row := range rows {
			keys = append(keys, row.ID)
			out[row.ID] = row.PublicID
		}
	}
	return keys, out, nil
}

// Only keyword links still use evaluation IDs. A round resolves to its target product.
// resolveEvaluationByPublicID 关键词锚定当前商品对应的评估。
func resolveEvaluationByPublicID(ctx context.Context, db *gorm.DB, ws uint64, mp string, id uint64, lock bool) (*model.ProductEvaluation, error) {
	q := db.WithContext(ctx).Model(&model.ProductEvaluation{}).Joins("JOIN researches h ON h.target_product_id=product_evaluations.product_id AND h.workspace_id=product_evaluations.workspace_id AND h.marketplace=product_evaluations.marketplace").Where("h.workspace_id=? AND h.marketplace=? AND h.public_id=?", ws, mp, id)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var e model.ProductEvaluation
	err := q.Take(&e).Error
	return &e, err
}

// resolveEvaluationMapByPublicIDs 批量解析主款的关键词锚点。
func resolveEvaluationMapByPublicIDs(ctx context.Context, db *gorm.DB, ws uint64, mp string, ids []uint64) ([]uint64, map[uint64]uint64, error) {
	var rows []struct{ ID, PublicID uint64 }
	err := db.WithContext(ctx).Table("product_evaluations e").Select("e.id,h.public_id").Joins("JOIN researches h ON h.target_product_id=e.product_id AND h.workspace_id=e.workspace_id AND h.marketplace=e.marketplace").Where("h.workspace_id=? AND h.marketplace=? AND h.public_id IN ? AND e.deleted_at IS NULL", ws, mp, ids).Order("h.kind ASC").Scan(&rows).Error
	out := map[uint64]uint64{}
	var keys []uint64
	for _, row := range rows {
		out[row.ID] = row.PublicID
		keys = append(keys, row.ID)
	}
	return keys, out, err
}

// lookupEvaluationOrNil 严格按公开调研 ID 查询物理 evaluation_id，不存在时返回 (0, false, nil)。
func lookupEvaluationOrNil(ctx context.Context, db *gorm.DB, wsID uint64, marketplace string, researchPublicID uint64) (*model.ProductEvaluation, bool, error) {
	row, err := resolveEvaluationByPublicID(ctx, db, wsID, marketplace, researchPublicID, false)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return row, true, nil
}
