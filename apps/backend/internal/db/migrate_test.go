package db

import (
	"context"
	"os"
	"strings"
	"testing"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

// futureColumns 模拟代码先于数据库新增列，不对共享测试库执行 DDL。
type futureColumns struct{ schema.NamingStrategy }

func (n futureColumns) ColumnName(table, field string) string {
	if table == "keywords" && field == "KeywordZh" {
		return "keyword_zh_future"
	}
	return n.NamingStrategy.ColumnName(table, field)
}

// TestVerifySchemaMissingColumn 验证只读检查拒绝模型新增但数据库尚未提供的列。
func TestVerifySchemaMissingColumn(t *testing.T) {
	if os.Getenv("APP_ENV") != EnvTest {
		t.Skip("requires test MySQL")
	}
	cfg, err := LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(cfg.MySQLDatabase, "_test") {
		t.Fatal("requires isolated test database")
	}
	ctx := context.Background()
	db, err := OpenMySQL(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer CloseMySQL(db)
	if _, err = VerifySchema(ctx, db); err != nil {
		t.Fatalf("test schema must be initialized: %v", err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	future, err := gorm.Open(mysql.New(mysql.Config{Conn: pool}), &gorm.Config{NamingStrategy: futureColumns{}})
	if err != nil {
		t.Fatal(err)
	}
	report, err := Migrate(ctx, future, MigrateOptions{AppEnv: EnvProd})
	if err == nil || !strings.Contains(err.Error(), "column keywords.keyword_zh_future") || report == nil || report.Applied {
		t.Fatalf("unexpected dry-run: %+v, %v", report, err)
	}
	for _, check := range report.Tables {
		if check.Table == "keywords" && len(check.MissingColumns) == 1 && check.MissingColumns[0] == "keyword_zh_future" {
			return
		}
	}
	t.Fatal("missing column absent from report")
}
