package migrationv2

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strings"
	"time"

	"seller-ops/backend/internal/model"
)

const (
	// LegacySourceImportTasks 标识来源为旧初筛 import_tasks。
	LegacySourceImportTasks = "import_tasks"
	// LegacySourceResearchImportBatches 标识来源为旧调研 research_import_batches。
	LegacySourceResearchImportBatches = "research_import_batches"
	// LegacySourceImportRecords 标识来源为旧初筛 import_records。
	LegacySourceImportRecords = "import_records"
	// LegacySourceResearchImportRows 标识来源为旧调研 research_import_rows。
	LegacySourceResearchImportRows = "research_import_rows"
	// LegacySourceScreeningReviewLogs 标识来源为旧初筛 screening_review_logs。
	LegacySourceScreeningReviewLogs = "screening_review_logs"
	// LegacySourceResearchLogs 标识来源为旧调研 research_logs。
	LegacySourceResearchLogs = "research_logs"
	// LegacySourceProfitCalculations 标识来源为旧初筛 profit_calculations。
	LegacySourceProfitCalculations = "profit_calculations"
	// LegacySourceResearchCostPlans 标识来源为旧调研 research_cost_plans。
	LegacySourceResearchCostPlans = "research_cost_plans"

	// LogScopeScreeningReview 标识初筛复核日志分型。
	LogScopeScreeningReview = "screening_review"
	// LogScopeResearchCommand 标识调研命令幂等日志分型。
	LogScopeResearchCommand = "research_command"

	// CalcKindScreening 标识初筛利润测算分型。
	CalcKindScreening = "screening"
	// CalcKindResearchCostPlan 标识调研多方案成本测算分型。
	CalcKindResearchCostPlan = "research_cost_plan"

	// ImportKindScreening 标识初筛导入任务分型。
	ImportKindScreening = "screening"
	// RecordKindScreening 标识初筛导入行分型。
	RecordKindScreening = "screening"
	// RecordKindResearch 标识调研导入冲突行分型。
	RecordKindResearch = "research"
)

// DeterministicOffset 根据主旧表最大主键计算次旧表确定性 ID 偏移，避免自增主键碰撞并保证重复迁移稳定一致。
func DeterministicOffset(maxPrimaryID uint64) uint64 {
	const (
		minOffset  uint64 = 1_000_000
		bucketSize uint64 = 100_000
	)
	if maxPrimaryID > math.MaxUint64-bucketSize {
		return math.MaxUint64
	}
	candidate := ((maxPrimaryID / bucketSize) + 1) * bucketSize
	if candidate < minOffset {
		return minOffset
	}
	return candidate
}

// SafeOffsetAdd 安全执行 offset + id 加法并校验无 uint64 溢出且严格大于主表最大 ID。
func SafeOffsetAdd(offset, legacyID, maxPrimaryID uint64) (uint64, error) {
	if offset <= maxPrimaryID {
		return 0, fmt.Errorf("offset %d must exceed maxPrimaryID %d", offset, maxPrimaryID)
	}
	if legacyID > math.MaxUint64-offset {
		return 0, fmt.Errorf("uint64 overflow: offset=%d legacyID=%d", offset, legacyID)
	}
	return offset + legacyID, nil
}

func strPtr(v string) *string { return &v }
func u64Ptr(v uint64) *uint64 { return &v }
func timePtr(v time.Time) *time.Time {
	t := v
	return &t
}

// BuildProductAndEvaluation 将旧 screening_items 无损拆分为 products 与 product_evaluations（保留原 ID 与全部字段）。
func BuildProductAndEvaluation(item model.ScreeningItem) (ProductV2, ProductEvaluationV2) {
	prod := ProductV2{
		ID:                item.ID,
		CreatedAt:         item.CreatedAt,
		UpdatedAt:         item.UpdatedAt,
		DeletedAt:         item.DeletedAt,
		WorkspaceID:       item.WorkspaceID,
		Marketplace:       "US",
		ASIN:              item.ASIN,
		InScreening:       true,
		HasResearchFact:   false,
		ParentASIN:        item.ParentASIN,
		IsParent:          item.IsParent,
		ChildCount:        item.ChildCount,
		TitleZh:           item.TitleZh,
		TitleEn:           item.TitleEn,
		Brand:             item.Brand,
		BrandCategory:     item.BrandCategory,
		CategoryPath:      item.CategoryPath,
		CategoryZh:        item.CategoryZh,
		ImageURL:          item.ImageURL,
		ListingPeriod:     item.ListingPeriod,
		LatestPrice:       item.LatestPrice,
		Currency:          item.Currency,
		LatestSales:       item.LatestSales,
		ChildSales:        item.ChildSales,
		Rating:            item.Rating,
		ReviewCount:       item.ReviewCount,
		ItemDimensions:    item.ItemDimensions,
		PackageDimensions: item.PackageDimensions,
		NetWeightGrams:    item.NetWeightGrams,
		GrossWeightGrams:  item.GrossWeightGrams,
		LastImportTaskID:  item.LastImportTaskID,
		SourceData:        item.SourceData,
		SourceFamilyRank:  item.SourceFamilyRank,
		ProfitSourceData:  item.ProfitSourceData,
	}

	eval := ProductEvaluationV2{
		ID:                 item.ID,
		CreatedAt:          item.CreatedAt,
		UpdatedAt:          item.UpdatedAt,
		DeletedAt:          item.DeletedAt,
		WorkspaceID:        item.WorkspaceID,
		Marketplace:        "US",
		ProductID:          item.ID,
		ASIN:               item.ASIN,
		InScreening:        true,
		HasResearch:        false,
		MachineResult:      item.MachineResult,
		MachineRuleVersion: item.MachineRuleVersion,
		MachineReasons:     item.MachineReasons,
		ManualStatus:       item.ManualStatus,
		ManualNote:         item.ManualNote,
		ReviewedBy:         item.ReviewedBy,
		ReviewedAt:         item.ReviewedAt,
		ProfitCalcStatus:   item.ProfitCalcStatus,
		LatestCalcID:       item.LatestCalcID,
		ProfitMargin:       item.ProfitMargin,
		EstimatedProfit:    item.EstimatedProfit,
		ResearchStatus:     "pending",
		NoteTrend:          "",
		NoteDiff:           "",
		NoteSummary:        "",
		ResearchVersion:    1,
	}
	return prod, eval
}

// MergeResearchProduct 将旧 research_products 独立合入 ProductV2，绝不覆盖初筛列，并显式记录 HasResearchFact=true。
func MergeResearchProduct(existing *ProductV2, rp model.ResearchProduct, remappedBatchID *uint64) ProductV2 {
	var dst ProductV2
	if existing != nil {
		dst = *existing
	} else {
		dst = ProductV2{
			WorkspaceID: rp.WorkspaceID,
			Marketplace: rp.Marketplace,
			ASIN:        rp.ASIN,
			InScreening: false,
			Currency:    "USD",
			CreatedAt:   rp.CreatedAt,
			UpdatedAt:   rp.UpdatedAt,
		}
	}

	dst.HasResearchFact = true
	dst.LegacyResearchProductID = u64Ptr(rp.ID)
	dst.ResearchParentASIN = rp.ParentASIN
	dst.ResearchTitle = rp.Title
	dst.ResearchCurrency = strPtr(rp.Currency)
	dst.PriceMinor = rp.PriceMinor
	dst.PriceAsOf = rp.PriceAsOf
	dst.Fulfillment = rp.Fulfillment
	dst.LaunchDate = rp.LaunchDate
	dst.RatingHundredths = rp.RatingHundredths
	dst.ResearchReviewCount = rp.ReviewCount
	dst.FactSource = strPtr(rp.Source)
	dst.FactSourceAsOf = rp.SourceAsOf
	dst.FactImportBatchID = remappedBatchID
	dst.FactRevision = rp.Revision
	dst.FieldProvenance = rp.FieldProvenance
	dst.ResearchCreatedAt = timePtr(rp.CreatedAt)
	dst.ResearchUpdatedAt = timePtr(rp.UpdatedAt)
	return dst
}

// MergeResearchRecord 将旧 research_records 独立合入 ProductEvaluationV2，保留三轴独立权威状态与永久 ResearchPublicID。
func MergeResearchRecord(existing *ProductEvaluationV2, rr model.ResearchRecord, productID uint64) ProductEvaluationV2 {
	var dst ProductEvaluationV2
	if existing != nil {
		dst = *existing
	} else {
		dst = ProductEvaluationV2{
			WorkspaceID:      rr.WorkspaceID,
			Marketplace:      rr.Marketplace,
			ProductID:        productID,
			ASIN:             rr.TargetASIN,
			InScreening:      false,
			MachineResult:    "pending",
			ManualStatus:     "pending",
			ProfitCalcStatus: "pending",
			CreatedAt:        rr.CreatedAt,
			UpdatedAt:        rr.UpdatedAt,
		}
	}

	dst.HasResearch = true
	dst.ResearchPublicID = u64Ptr(rr.ID)
	dst.ResearchStatus = rr.Status
	dst.NoteTrend = rr.NoteTrend
	dst.NoteDiff = rr.NoteDiff
	dst.NoteSummary = rr.NoteSummary
	dst.ResearchVersion = rr.Version
	dst.ResearchUpdatedBy = rr.UpdatedBy
	dst.LastConcludedAt = rr.LastConcludedAt
	dst.ResearchCreatedAt = timePtr(rr.CreatedAt)
	dst.ResearchUpdatedAt = timePtr(rr.UpdatedAt)
	return dst
}

// TransformImportTask 转换初筛 import_tasks（保持 1:1 原 ID）。
func TransformImportTask(src model.ImportTask) ImportTaskV2 {
	return ImportTaskV2{
		ID:           src.ID,
		CreatedAt:    src.CreatedAt,
		UpdatedAt:    src.UpdatedAt,
		DeletedAt:    src.DeletedAt,
		LegacySource: strPtr(LegacySourceImportTasks),
		LegacyID:     u64Ptr(src.ID),
		WorkspaceID:  src.WorkspaceID,
		Marketplace:  "US",
		ImportKind:   ImportKindScreening,
		TaskNo:       src.TaskNo,
		FileName:     src.FileName,
		SourceType:   src.SourceType,
		Status:       src.Status,
		TotalRows:    src.TotalRows,
		SuccessRows:  src.SuccessRows,
		FailedRows:   src.FailedRows,
		SkippedRows:  src.SkippedRows,
		ErrorMessage: src.ErrorMessage,
		OperatorID:   src.OperatorID,
		FinishedAt:   src.FinishedAt,
	}
}

// TransformResearchImportBatch 转换调研 research_import_batches（使用确定性偏移 ID 与永久 ResearchBatchPublicID）。
func TransformResearchImportBatch(src model.ResearchImportBatch, offset uint64) ImportTaskV2 {
	newID := offset + src.ID
	exp := src.ExpiresAt
	return ImportTaskV2{
		ID:                    newID,
		CreatedAt:             src.CreatedAt,
		UpdatedAt:             src.UpdatedAt,
		LegacySource:          strPtr(LegacySourceResearchImportBatches),
		LegacyID:              u64Ptr(src.ID),
		ResearchBatchPublicID: u64Ptr(src.ID),
		WorkspaceID:           src.WorkspaceID,
		Marketplace:           src.Marketplace,
		ImportKind:            src.Kind,
		TaskNo:                fmt.Sprintf("RES-IMP-%d", src.ID),
		FileName:              src.FileName,
		SourceType:            "research",
		Status:                src.Status,
		TotalRows:             int(src.RowCount),
		FailedRows:            int(src.ErrorCount),
		OperatorID:            src.CreatedBy,
		FileSHA256:            src.FileSHA256,
		MappingVersion:        src.MappingVersion,
		MappingJSON:           src.MappingJSON,
		NormalizationVersion:  src.NormalizationVersion,
		PreviewTokenHash:      src.PreviewTokenHash,
		ExpiresAt:             &exp,
		ConflictCount:         src.ConflictCount,
		ConfirmedBy:           src.ConfirmedBy,
		CommittedAt:           src.CommittedAt,
		SummaryJSON:           src.SummaryJSON,
	}
}

// TransformImportRecord 转换初筛 import_records（保持 1:1 原 ID）。
func TransformImportRecord(src model.ImportRecord) ImportRecordV2 {
	return ImportRecordV2{
		ID:           src.ID,
		CreatedAt:    src.CreatedAt,
		UpdatedAt:    src.UpdatedAt,
		DeletedAt:    src.DeletedAt,
		LegacySource: strPtr(LegacySourceImportRecords),
		LegacyID:     u64Ptr(src.ID),
		RecordKind:   RecordKindScreening,
		WorkspaceID:  src.WorkspaceID,
		Marketplace:  "US",
		TaskID:       src.TaskID,
		RowNo:        src.RowNo,
		ASIN:         src.ASIN,
		RawPayload:   src.RawPayload,
		Status:       src.Status,
		ErrorMessage: src.ErrorMessage,
	}
}

// TransformResearchImportRow 转换调研 research_import_rows（使用确定性偏移 ID，并重映射 TaskID）。
func TransformResearchImportRow(src model.ResearchImportRow, rowOffset uint64, remappedTaskID uint64, taskCreatedAt time.Time) ImportRecordV2 {
	return ImportRecordV2{
		ID:             rowOffset + src.ID,
		CreatedAt:      taskCreatedAt,
		UpdatedAt:      taskCreatedAt,
		LegacySource:   strPtr(LegacySourceResearchImportRows),
		LegacyID:       u64Ptr(src.ID),
		RecordKind:     RecordKindResearch,
		WorkspaceID:    src.WorkspaceID,
		Marketplace:    src.Marketplace,
		TaskID:         remappedTaskID,
		RowNo:          int(src.RowNumber),
		EntityKey:      src.EntityKey,
		NormalizedJSON: src.NormalizedJSON,
		BaseRevision:   src.BaseRevision,
		Action:         src.Action,
		IssuesJSON:     src.IssuesJSON,
		Resolution:     src.Resolution,
		Status:         src.Action,
	}
}

// TransformReviewLog 转换初筛 screening_review_logs（保持 1:1 原 ID，OperationID 置 NULL）。
func TransformReviewLog(src model.ScreeningReviewLog, evaluationID uint64) ProductEvaluationLogV2 {
	return ProductEvaluationLogV2{
		ID:           src.ID,
		CreatedAt:    src.CreatedAt,
		UpdatedAt:    src.UpdatedAt,
		DeletedAt:    src.DeletedAt,
		LegacySource: strPtr(LegacySourceScreeningReviewLogs),
		LegacyID:     u64Ptr(src.ID),
		LogScope:     LogScopeScreeningReview,
		WorkspaceID:  src.WorkspaceID,
		Marketplace:  "US",
		EvaluationID: evaluationID,
		ProductID:    src.ItemID,
		ASIN:         src.ASIN,
		BatchID:      src.BatchID,
		ActionType:   src.ActionType,
		PrevStatus:   src.PrevStatus,
		NextStatus:   src.NextStatus,
		Note:         src.Note,
		OperatorID:   src.OperatorID,
		OperationID:  nil,
	}
}

// TransformResearchLog 转换调研 research_logs（使用确定性偏移 ID 与永久 ResearchLogPublicID，逐字节保留 JSON 与幂等键）。
func TransformResearchLog(src model.ResearchLog, logOffset uint64, evaluationID uint64, productID uint64, asin string) ProductEvaluationLogV2 {
	return ProductEvaluationLogV2{
		ID:                  logOffset + src.ID,
		CreatedAt:           src.CreatedAt,
		UpdatedAt:           src.CreatedAt,
		LegacySource:        strPtr(LegacySourceResearchLogs),
		LegacyID:            u64Ptr(src.ID),
		ResearchLogPublicID: u64Ptr(src.ID),
		LogScope:            LogScopeResearchCommand,
		WorkspaceID:         src.WorkspaceID,
		Marketplace:         src.Marketplace,
		EvaluationID:        evaluationID,
		ProductID:           productID,
		ASIN:                asin,
		OperatorID:          src.ActorID,
		OperationID:         strPtr(src.OperationID),
		CommandType:         src.CommandType,
		RequestHash:         src.RequestHash,
		ActorDisplayName:    src.ActorDisplayName,
		BeforeJSON:          src.BeforeJSON,
		AfterJSON:           src.AfterJSON,
		ResultJSON:          src.ResultJSON,
		ResultVersion:       src.ResultVersion,
	}
}

// TransformProfitCalculation 转换初筛 profit_calculations（保持 1:1 原 ID 与比例单位）。
func TransformProfitCalculation(src model.ProfitCalculation, evaluationID uint64) ProfitCalculationV2 {
	return ProfitCalculationV2{
		ID:              src.ID,
		CreatedAt:       src.CreatedAt,
		UpdatedAt:       src.UpdatedAt,
		DeletedAt:       src.DeletedAt,
		LegacySource:    strPtr(LegacySourceProfitCalculations),
		LegacyID:        u64Ptr(src.ID),
		CalcKind:        CalcKindScreening,
		WorkspaceID:     src.WorkspaceID,
		Marketplace:     "US",
		ItemID:          src.ItemID,
		EvaluationID:    evaluationID,
		ASIN:            src.ASIN,
		Version:         src.Version,
		IsActive:        src.IsActive,
		RefStatMonth:    src.RefStatMonth,
		SellingPrice:    src.SellingPrice,
		PurchaseCost:    src.PurchaseCost,
		FirstLegFreight: src.FirstLegFreight,
		ReferralFee:     src.ReferralFee,
		FulfillmentFee:  src.FulfillmentFee,
		AdsAndOtherCost: src.AdsAndOtherCost,
		ProfitMargin:    src.ProfitMargin,
		EstimatedProfit: src.EstimatedProfit,
		Currency:        src.Currency,
		CalculatedBy:    src.CalculatedBy,
		SourceData:      src.SourceData,
	}
}

// TransformResearchCostPlan 转换调研 research_cost_plans（使用确定性偏移 ID 与永久 CostPlanPublicID）。
func TransformResearchCostPlan(src model.ResearchCostPlan, offset uint64, evaluationID uint64, productID uint64, asin string) ProfitCalculationV2 {
	return ProfitCalculationV2{
		ID:               offset + src.ID,
		CreatedAt:        src.CreatedAt,
		UpdatedAt:        src.UpdatedAt,
		LegacySource:     strPtr(LegacySourceResearchCostPlans),
		LegacyID:         u64Ptr(src.ID),
		CostPlanPublicID: u64Ptr(src.ID),
		CalcKind:         CalcKindResearchCostPlan,
		WorkspaceID:      src.WorkspaceID,
		Marketplace:      src.Marketplace,
		ItemID:           productID,
		EvaluationID:     evaluationID,
		ASIN:             asin,
		IsActive:         src.IsActive,
		SortOrder:        src.SortOrder,
		PlanName:         src.Name,
		SellPriceUSD:     src.SellPriceUSD,
		NetProfitUSD:     src.NetProfitUSD,
		NetMarginPct:     src.NetMarginPct,
		RoiPct:           src.RoiPct,
		FbaSizeTier:      src.FbaSizeTier,
		InputJSON:        src.InputJSON,
		ComputedJSON:     src.ComputedJSON,
	}
}

// CanonicalJSONDigest 对 JSON 字节做规范化序列化并计算 SHA256 摘要，严格拒绝尾随垃圾内容，同时保留 null/0/false/"" 差异。
func CanonicalJSONDigest(raw []byte) (string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return "EMPTY", nil
	}
	var parsed any
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&parsed); err != nil {
		return "", fmt.Errorf("invalid json: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return "", fmt.Errorf("trailing json content after first value")
	}
	normalized, err := json.Marshal(parsed)
	if err != nil {
		return "", fmt.Errorf("marshal canonical json: %w", err)
	}
	sum := sha256.Sum256(normalized)
	return hex.EncodeToString(sum[:]), nil
}
