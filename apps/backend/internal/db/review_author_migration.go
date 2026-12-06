package db

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"
)

// WidenReviewAuthorName only widens the raw author field. It never truncates data
// or runs the general schema migrator against unrelated business tables.
func WidenReviewAuthorName(ctx context.Context, gdb *gorm.DB) error {
	var column struct {
		DataType   string
		IsNullable string
	}
	if err := gdb.WithContext(ctx).Raw(`SELECT DATA_TYPE, IS_NULLABLE FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'product_evaluation_reviews' AND COLUMN_NAME = 'author_name'`).Scan(&column).Error; err != nil {
		return err
	}
	switch strings.ToLower(column.DataType) {
	case "text", "mediumtext", "longtext":
		return nil
	case "varchar":
		if column.IsNullable != "NO" {
			return fmt.Errorf("unexpected nullable review author column")
		}
		return gdb.WithContext(ctx).Exec("ALTER TABLE product_evaluation_reviews MODIFY COLUMN author_name TEXT NOT NULL").Error
	default:
		return fmt.Errorf("unsupported review author column type %q", column.DataType)
	}
}
