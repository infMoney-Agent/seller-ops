package db

import (
	"context"
	"os"
	"strings"
	"testing"

	driver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"seller-ops/backend/internal/model"
)

func TestWidenReviewAuthorNameMySQL(t *testing.T) {
	dsn, name := os.Getenv("MYSQL_TEST_DSN"), os.Getenv("MYSQL_TEST_DATABASE")
	if dsn == "" || name == "" {
		t.Skip("requires isolated MYSQL_TEST_DSN and MYSQL_TEST_DATABASE")
	}
	cfg, err := driver.ParseDSN(dsn)
	if err != nil || cfg.DBName != name || !strings.HasSuffix(name, "_test") {
		t.Fatal("refusing non-isolated test database")
	}
	gdb, err := gorm.Open(mysql.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if gdb.Migrator().HasTable(&model.ProductEvaluationReview{}) {
		t.Fatal("test requires fresh database")
	}
	if err := gdb.Migrator().CreateTable(&model.ProductEvaluationReview{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { gdb.Migrator().DropTable(&model.ProductEvaluationReview{}) })
	if err := gdb.Exec("ALTER TABLE product_evaluation_reviews MODIFY COLUMN author_name VARCHAR(128) NOT NULL DEFAULT ''").Error; err != nil {
		t.Fatal(err)
	}
	row := model.ProductEvaluationReview{WorkspaceID: 1, Marketplace: "US", EvaluationID: 1, CompetitorASIN: "B0TEST1234", InsightType: "review", AuthorName: strings.Repeat("长作者🙂", 200), SampleQuote: "Original review body", Source: "sellersprite_extension"}
	if err := gdb.Create(&row).Error; err == nil {
		t.Fatal("expected old 128-character column to reject long author")
	}
	if err := WidenReviewAuthorName(context.Background(), gdb); err != nil {
		t.Fatal(err)
	}
	row.ID = 0
	if err := gdb.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	var saved model.ProductEvaluationReview
	if err := gdb.First(&saved, row.ID).Error; err != nil {
		t.Fatal(err)
	}
	if saved.AuthorName != row.AuthorName || saved.SampleQuote != row.SampleQuote || saved.Source != row.Source {
		t.Fatal("raw fields were modified or truncated")
	}
	if err := WidenReviewAuthorName(context.Background(), gdb); err != nil {
		t.Fatalf("migration is not idempotent: %v", err)
	}
}
