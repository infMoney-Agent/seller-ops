package infrastructure

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
	"seller-ops/backend/internal/application/selection/research"
	"seller-ops/backend/internal/domain/selection/research"
	inframarketdata "seller-ops/backend/internal/infrastructure/marketdata"
)

const batchChunkSize = 500

type GORMUnitOfWork struct {
	db *gorm.DB
}

// NewGORMUnitOfWork 创建基于 GORM MySQL 的工作单元实例。
func NewGORMUnitOfWork(db *gorm.DB) *GORMUnitOfWork {
	return &GORMUnitOfWork{db: db}
}

// isMySQLDeadlock 判断错误是否为 MySQL 死锁或锁等待超时。
func isMySQLDeadlock(err error) bool {
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		return me.Number == 1213 || me.Number == 1205
	}
	return strings.Contains(strings.ToLower(err.Error()), "deadlock")
}

// isMySQLDuplicate 判断错误是否为 MySQL 唯一索引冲突。
func isMySQLDuplicate(err error) bool {
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		return me.Number == 1062
	}
	return false
}

// Within 在可读写数据库事务中执行回调并支持死锁重试（含退避避免冷启动惊群）。
func (u *GORMUnitOfWork) Within(ctx context.Context, fn func(application.Stores) error) error {
	for attempt := 0; attempt < 16; attempt++ {
		err := u.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			return fn(application.Stores{
				Research: &gormResearchRepo{db: tx},
				Facts:    inframarketdata.NewProductFactRepo(tx),
				Keywords: inframarketdata.NewKeywordRepo(tx),
				Imports:  &gormImportRepo{db: tx},
				Audit:    &gormAuditRepo{db: tx},
			})
		})
		if err == nil {
			return nil
		}
		if isMySQLDeadlock(err) {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration((attempt+1)*5) * time.Millisecond):
			}
			continue
		}
		return err
	}
	return domain.Aborted("DEADLOCK_RETRY_EXHAUSTED", "并发冲突重试次数耗尽，请稍后重试", nil)
}

// WithinReadOnly 在只读数据库事务中执行查询回调。
func (u *GORMUnitOfWork) WithinReadOnly(ctx context.Context, fn func(application.ReadStores) error) error {
	return u.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(application.ReadStores{
			Research: &gormResearchRepo{db: tx},
			Facts:    inframarketdata.NewProductFactRepo(tx),
			Keywords: inframarketdata.NewKeywordRepo(tx),
			Imports:  &gormImportRepo{db: tx},
			Audit:    &gormAuditRepo{db: tx},
			Upstream: &gormUpstreamAdapter{db: tx},
		})
	}, &sql.TxOptions{ReadOnly: true})
}

// translateErr 将底层数据库错误翻译为领域语义错误。
func translateErr(err error) error {
	if err == nil {
		return nil
	}
	var de *domain.Error
	if errors.As(err, &de) {
		return de
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.NotFound("记录不存在")
	}
	if isMySQLDuplicate(err) {
		return domain.Aborted(domain.ReasonPreviewStale, "并发写入冲突，请重试", nil)
	}
	return domain.Internal("数据库操作失败", err)
}

// chunkStrings 将字符串切片按固定批次大小分块。
func chunkStrings(in []string, size int) [][]string {
	if len(in) == 0 {
		return nil
	}
	out := make([][]string, 0, (len(in)+size-1)/size)
	for i := 0; i < len(in); i += size {
		end := i + size
		if end > len(in) {
			end = len(in)
		}
		out = append(out, in[i:end])
	}
	return out
}

// chunkUint64s 将 uint64 切片按固定批次大小分块。
func chunkUint64s(in []uint64, size int) [][]uint64 {
	if len(in) == 0 {
		return nil
	}
	out := make([][]uint64, 0, (len(in)+size-1)/size)
	for i := 0; i < len(in); i += size {
		end := i + size
		if end > len(in) {
			end = len(in)
		}
		out = append(out, in[i:end])
	}
	return out
}
