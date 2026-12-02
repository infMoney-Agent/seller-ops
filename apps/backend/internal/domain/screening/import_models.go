package domain

const MaxUploadBytes = 30 * 1024 * 1024

// UploadImportInput is the transport-independent upload payload passed from
// interfaces into application/infrastructure.
type UploadImportInput struct {
	FileName   string
	Raw        []byte
	FormFields Object
}

// FileDownload is a transport-independent file download descriptor returned by
// application/infrastructure and streamed to HTTP clients by interfaces.
type FileDownload struct {
	FileName    string
	ContentType string
	FilePath    string
	Data        []byte
}

// ImportListRecord is transport-independent; legacy fields preserve the existing
// REST projection while callers migrate to typed metadata.
type ImportListRecord struct {
	ID, FileName, State, Marketplace, SourcePeriod, SourceType, PeriodType, DefaultSalesScope string
	ObservedOn, PeriodStart, PeriodEnd                                                        *string
	Counts, Mapping, LegacyFields                                                             Object
	CreatedAt, CommittedAt                                                                    string
}

type ImportList struct {
	Items          []ImportListRecord
	Page, PageSize int
	Total          int64
}

// importObject 导入对象。
func importObject(v any) Object {
	if value, ok := v.(map[string]any); ok {
		return value
	}
	return Object{}
}

// Legacy 转换为兼容旧版接口的通用对象结构。
func (r ImportListRecord) Legacy() Object {
	out := Object{}
	for key, value := range r.LegacyFields {
		out[key] = value
	}
	for key, value := range (Object{"id": r.ID, "file_name": r.FileName, "state": r.State, "marketplace": r.Marketplace, "source_period": r.SourcePeriod, "source_type": r.SourceType, "period_type": r.PeriodType, "default_sales_scope": r.DefaultSalesScope, "counts": r.Counts, "mapping": r.Mapping}) {
		out[key] = value
	}
	for key, value := range map[string]*string{"observed_on": r.ObservedOn, "period_start": r.PeriodStart, "period_end": r.PeriodEnd} {
		if value == nil {
			out[key] = nil
		} else {
			out[key] = *value
		}
	}
	return out
}

// Legacy 转换为兼容旧版接口的通用对象结构。
func (r *ImportList) Legacy() Object {
	items := []Object{}
	for _, item := range r.Items {
		items = append(items, item.Legacy())
	}
	return Object{"items": items, "page": r.Page, "page_size": r.PageSize, "total": r.Total}
}

// ImportRecord 导入主记录。
func ImportRecord(row Object) ImportListRecord {
	extra := Object{}
	for key, value := range row {
		extra[key] = value
	}
	for _, key := range []string{"id", "file_name", "state", "marketplace", "source_period", "source_type", "period_type", "default_sales_scope", "observed_on", "period_start", "period_end", "counts", "mapping"} {
		delete(extra, key)
	}
	return ImportListRecord{
		ID:                str(row["id"]),
		FileName:          str(row["file_name"]),
		State:             str(row["state"]),
		Marketplace:       str(row["marketplace"]),
		SourcePeriod:      str(row["source_period"]),
		SourceType:        str(row["source_type"]),
		PeriodType:        str(row["period_type"]),
		DefaultSalesScope: str(row["default_sales_scope"]),
		ObservedOn:        optionalImportString(row["observed_on"]),
		PeriodStart:       optionalImportString(row["period_start"]),
		PeriodEnd:         optionalImportString(row["period_end"]),
		Counts:            importObject(row["counts"]),
		Mapping:           importObject(row["mapping"]),
		LegacyFields:      extra,
		CreatedAt:         str(row["created_at"]),
		CommittedAt:       str(row["committed_at"]),
	}
}
