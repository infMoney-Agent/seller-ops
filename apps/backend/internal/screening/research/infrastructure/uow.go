package infrastructure

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
	"seller-ops/backend/internal/screening/research/application"
	"seller-ops/backend/internal/screening/research/domain"
)

const batchChunkSize = 500

type GORMUnitOfWork struct {
	db *gorm.DB
}

func NewGORMUnitOfWork(db *gorm.DB) *GORMUnitOfWork {
	return &GORMUnitOfWork{db: db}
}

func isMySQLDeadlock(err error) bool {
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		return me.Number == 1213 || me.Number == 1205
	}
	return strings.Contains(strings.ToLower(err.Error()), "deadlock")
}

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

func (u *GORMUnitOfWork) Within(ctx context.Context, fn func(application.Stores) error) error {
	for attempt := 0; attempt < 3; attempt++ {
		err := u.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			return fn(application.Stores{
				Research: &gormResearchRepo{db: tx},
				Facts:    &gormFactRepo{db: tx},
				Keywords: &gormKeywordRepo{db: tx},
				Imports:  &gormImportRepo{db: tx},
				Audit:    &gormAuditRepo{db: tx},
			})
		})
		if err == nil {
			return nil
		}
		if isMySQLDeadlock(err) {
			continue
		}
		return err
	}
	return domain.Aborted("DEADLOCK_RETRY_EXHAUSTED", "并发冲突重试次数耗尽，请稍后重试", nil)
}

func (u *GORMUnitOfWork) WithinReadOnly(ctx context.Context, fn func(application.ReadStores) error) error {
	return u.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(application.ReadStores{
			Research: &gormResearchRepo{db: tx},
			Facts:    &gormFactRepo{db: tx},
			Keywords: &gormKeywordRepo{db: tx},
			Imports:  &gormImportRepo{db: tx},
			Audit:    &gormAuditRepo{db: tx},
			Upstream: &gormUpstreamAdapter{db: tx},
		})
	}, &sql.TxOptions{ReadOnly: true})
}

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
