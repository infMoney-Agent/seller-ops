package infrastructure

import (
	"context"
	"encoding/json"
	"fmt"

	"seller-ops/backend/internal/domain/selection/screening"
)

type ImportListRecord = domain.ImportListRecord
type ImportList = domain.ImportList

// optionalImportString 提取可选导入字符串。
func optionalImportString(v any) *string {
	if v == nil {
		return nil
	}
	value := str(v)
	return &value
}

// importObject 导入对象。
func importObject(v any) Object {
	if value, ok := v.(map[string]any); ok {
		return value
	}
	return Object{}
}

// importRecord 导入主记录。
func importRecord(row Object) ImportListRecord {
	extra := Object{}
	for key, value := range row {
		extra[key] = value
	}
	for _, key := range []string{"id", "file_name", "state", "marketplace", "source_period", "source_type", "period_type", "default_sales_scope", "observed_on", "period_start", "period_end", "counts", "mapping"} {
		delete(extra, key)
	}
	return ImportListRecord{ID: str(row["id"]), FileName: str(row["file_name"]), State: str(row["state"]), Marketplace: str(row["marketplace"]), SourcePeriod: str(row["source_period"]), SourceType: str(row["source_type"]), PeriodType: str(row["period_type"]), DefaultSalesScope: str(row["default_sales_scope"]), ObservedOn: optionalImportString(row["observed_on"]), PeriodStart: optionalImportString(row["period_start"]), PeriodEnd: optionalImportString(row["period_end"]), Counts: importObject(row["counts"]), Mapping: importObject(row["mapping"]), LegacyFields: extra, CreatedAt: str(row["created_at"]), CommittedAt: str(row["committed_at"])}
}

// normalizeImportPage 归一化导入分页。
func normalizeImportPage(p, n int) (int, int) {
	if p < 1 {
		p = 1
	}
	if n < 1 {
		n = 50
	}
	if n > 100 {
		n = 100
	}
	return p, n
}

// listImports 查询列表：导入批次。
func (s *service) listImports(ctx context.Context, a identity, p, n int) (*ImportList, error) {
	return s.gormListImports(ctx, a, p, n)
}

// importStructMap 导入结构体映射。
func importStructMap(value Object) (map[string]any, error) {
	var out map[string]any
	if err := json.Unmarshal(encoded(value), &out); err != nil {
		return nil, fmt.Errorf("invalid import extension: %w", err)
	}
	return out, nil
}

// getImport 获取导入。
func (s *service) getImport(ctx context.Context, a identity, id string) (Object, error) {
	return s.gormGetImport(ctx, a, id)
}

// importRows 导入明细行。
func (s *service) importRows(ctx context.Context, a identity, id string, p, n int) (any, error) {
	return s.gormImportRows(ctx, a, id, p, n)
}

// getPublicJob 获取对外后台任务。
func (s *service) getPublicJob(ctx context.Context, a identity, id string) (Object, error) {
	return s.gormGetPublicJob(ctx, a, id)
}
