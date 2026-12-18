package infrastructure

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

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

// resolveEvaluationByPublicID 严格按永久公开调研 ID 解析物理 ProductEvaluation 记录，不做物理主键回退。
func resolveEvaluationByPublicID(ctx context.Context, db *gorm.DB, wsID uint64, marketplace string, researchPublicID uint64, forUpdate bool) (*model.ProductEvaluation, error) {
	q := db.WithContext(ctx).
		Where("workspace_id = ? AND marketplace = ? AND has_research = ? AND research_public_id = ?", wsID, marketplace, true, researchPublicID)
	if forUpdate {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var row model.ProductEvaluation
	err := q.First(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// resolveEvaluationMapByPublicIDs 批量将永久公开调研 ID 映射为物理 evaluation_id 及反向映射表。
func resolveEvaluationMapByPublicIDs(ctx context.Context, db *gorm.DB, wsID uint64, marketplace string, publicIDs []uint64) (evalIDs []uint64, evalToPublic map[uint64]uint64, err error) {
	evalToPublic = make(map[uint64]uint64, len(publicIDs))
	if len(publicIDs) == 0 {
		return nil, evalToPublic, nil
	}
	for _, chunk := range chunkUint64s(publicIDs, batchChunkSize) {
		var rows []struct {
			ID               uint64
			ResearchPublicID *uint64
		}
		if qErr := db.WithContext(ctx).
			Model(&model.ProductEvaluation{}).
			Select("id", "research_public_id").
			Where("workspace_id = ? AND marketplace = ? AND has_research = ? AND research_public_id IN ?", wsID, marketplace, true, chunk).
			Find(&rows).Error; qErr != nil {
			return nil, nil, qErr
		}
		for _, r := range rows {
			if r.ResearchPublicID != nil {
				evalIDs = append(evalIDs, r.ID)
				evalToPublic[r.ID] = *r.ResearchPublicID
			}
		}
	}
	return evalIDs, evalToPublic, nil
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
