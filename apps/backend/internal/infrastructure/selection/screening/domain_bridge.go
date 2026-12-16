package infrastructure

import (
	"math/big"
	"net/url"
	"sort"
	"strconv"

	"seller-ops/backend/internal/domain/selection/screening"
)

// Type aliases bridging infrastructure to pure domain types.
type (
	Object                    = domain.Object
	identity                  = domain.Identity
	Config                    = domain.Config
	ReviewDecision            = domain.ReviewDecision
	BatchScope                = domain.BatchScope
	BatchAction               = domain.BatchAction
	BatchMode                 = domain.BatchMode
	ConfigKind                = domain.ConfigKind
	ReviewProductCommand      = domain.ReviewProductCommand
	UpdateCategoryCommand     = domain.UpdateCategoryCommand
	ParameterPatch            = domain.ParameterPatch
	UpdateParametersCommand   = domain.UpdateParametersCommand
	MonthlyReferenceSpec      = domain.MonthlyReferenceSpec
	CalculateProfitCommand    = domain.CalculateProfitCommand
	CalculatedScenarioItem    = domain.CalculatedScenarioItem
	ProfitCalculationResult   = domain.ProfitCalculationResult
	SaveProfitScenarioCommand = domain.SaveProfitScenarioCommand
	SavedProfitScenario       = domain.SavedProfitScenario
	CreateConfigCommand       = domain.CreateConfigCommand
	ConfigRecord              = domain.ConfigRecord
	TestPolicyCommand         = domain.TestPolicyCommand
	PolicyTestResult          = domain.PolicyTestResult
	PreviewBatchCommand       = domain.PreviewBatchCommand
	BatchAnchorSnapshot       = domain.BatchAnchorSnapshot
	BatchReferenceSnapshot    = domain.BatchReferenceSnapshot
	BatchTargetSnapshot       = domain.BatchTargetSnapshot
	ReviewBatchPayload        = domain.ReviewBatchPayload
	BatchApplyItem            = domain.BatchApplyItem
	BatchApplyResult          = domain.BatchApplyResult
	JobSubmission             = domain.JobSubmission
	ParseJobPayload           = domain.ParseJobPayload
	ImportJobPayload          = domain.ImportJobPayload
	ExportJobPayload          = domain.ExportJobPayload
	ProfitBatchTarget         = domain.ProfitBatchTarget
	ProfitBatchJobPayload     = domain.ProfitBatchJobPayload
	ScreenTargetSnapshot      = domain.ScreenTargetSnapshot
	ScreenJobPayload          = domain.ScreenJobPayload
	ProductSelectionCommand   = domain.ProductSelectionCommand
	EnqueueScreenCommand      = domain.EnqueueScreenCommand
	QueueProfitBatchCommand   = domain.QueueProfitBatchCommand
	ImportPeriodSpec          = domain.ImportPeriodSpec
	ReferralCategoryOption    = domain.ReferralCategoryOption
	reviewCategoryNode        = domain.ReviewCategoryNode
)

const (
	goEngine                   = domain.GoEngine
	ConfigScreening            = domain.ConfigScreening
	ConfigProfitTemplate       = domain.ConfigProfitTemplate
	ReviewKept                 = domain.ReviewKept
	ReviewExcluded             = domain.ReviewExcluded
	ReviewUnsure               = domain.ReviewUnsure
	BatchScopeSelected         = domain.BatchScopeSelected
	BatchScopeFamily           = domain.BatchScopeFamily
	BatchScopeSelectedFamilies = domain.BatchScopeSelectedFamilies
	BatchActionReview          = domain.BatchActionReview
	BatchActionCategorize      = domain.BatchActionCategorize
	BatchModeDirect            = domain.BatchModeDirect
	BatchModeReference         = domain.BatchModeReference
)

var (
	uuidPattern      = domain.UUIDPattern
	asinPattern      = domain.ASINPattern
	decimalPattern   = domain.DecimalPattern
	parameterColumns = domain.ParameterColumns
	profitFields     = domain.ProfitFields()
	formulaVersion   = domain.FormulaVersion()
)

// Domain helper delegations
// uuid 生成随机 UUID 字符串。
func uuid() string { return domain.UUID() }

// str 将任意值安全转换为字符串。
func str(v any) string { return domain.Str(v) }

// integer 将任意值安全转换为 int64 整数。
func integer(v any) int64 { return domain.Integer(v) }

// encoded 将对象序列化为紧凑 JSON 字节。
func encoded(v any) []byte { return domain.Encoded(v) }

// shaDigest 计算字节内容的 SHA-256 十六进制摘要。
func shaDigest(raw []byte) string { return domain.SHA256Hex(raw) }

// decodeObject 将 JSON 字节反序列化为通用对象映射。
func decodeObject(raw []byte) Object { return domain.DecodeObject(raw) }

// publicJSON 递归清洗并规范化对外输出的 JSON 数据结构。
func publicJSON(v any) any { return domain.PublicJSON(v) }

// stringValue 安全解引用字符串指针。
func stringValue(s *string) string { return domain.StringValue(s) }

// sameOptionalString 比较是否一致：提取可选字符串。
func sameOptionalString(a, b *string) bool {
	return domain.SameOptionalString(a, b)
}

// optionalRevision 提取可选修订版本。
func optionalRevision(b Object, k string) *int64 {
	return domain.OptionalRevision(b, k)
}

// queryPage 在基础设施层处理查询参数分页。
func queryPage(params url.Values) (int, int) { return domain.QueryPage(domain.QueryParams(params)) }

// cloneQuery 拷贝查询参数。
func cloneQuery(params url.Values) url.Values {
	return url.Values(domain.CloneQuery(domain.QueryParams(params)))
}

// unauthenticated 构造未认证（401）领域错误。
func unauthenticated(m string) error { return domain.Unauthenticated(m) }

// forbidden 构造无权限（403）领域错误。
func forbidden(m string) error { return domain.Forbidden(m) }

// notFound 构造资源不存在（404）领域错误。
func notFound(m string) error { return domain.NotFound(m) }

// conflict 构造并发或状态冲突（409）领域错误。
func conflict(m string) error { return domain.Conflict(m) }

// payloadTooLarge 构造请求体过大（413）领域错误。
func payloadTooLarge(m string) error { return domain.PayloadTooLarge(m) }

// invalid 构造参数校验失败（422）领域错误。
func invalid(m string) error { return domain.Invalid(m) }

// internalFailure 构造内部服务错误（500）。
func internalFailure(m string) error { return domain.InternalFailure(m) }

// validateFilters 校验筛选条件。
func validateFilters(v url.Values) error { return domain.ValidateFilters(domain.QueryParams(v)) }

// validatePolicy 校验初筛策略。
func validatePolicy(cfg Object) error { return domain.ValidatePolicy(cfg) }

// classify 按初筛策略对单个商品执行机筛分类。
func classify(p, cfg Object) Object { return domain.Classify(p, cfg) }

// groupDirection 分组聚合方向。
func groupDirection(p, cfg Object) (string, string) { return domain.GroupDirection(p, cfg) }

// groupKey 分组聚合键。
func groupKey(p, result Object) string { return domain.GroupKey(p, result) }

// trademarkFacets 在基础设施层处理商标分类分面统计。
func trademarkFacets(rows []Object) []Object { return domain.TrademarkFacets(rows) }

// categoryLabel 在基础设施层处理类目展示标签。
func categoryLabel(raw string) string { return domain.CategoryLabel(raw) }

// categoryDisplayPath 在基础设施层处理类目展示路径。
func categoryDisplayPath(path []string) []string { return domain.CategoryDisplayPath(path) }

// pendingReviewCategories 在基础设施层处理待处理复核/评论类目树。
func pendingReviewCategories(nodes []*reviewCategoryNode) []*reviewCategoryNode {
	return domain.PendingReviewCategories(nodes)
}

// calculate 执行单品基础利润测算。
func calculate(in Object) (Object, error) { return domain.Calculate(in) }

// calculateProductProfit 测算商品利润。
func calculateProductProfit(in, p Object) (Object, error) {
	return domain.CalculateProductProfit(in, p)
}

// calculateProductProfitStructured 测算商品利润结构化。
func calculateProductProfitStructured(in, p Object) (*domain.ProfitOutput, error) {
	return domain.CalculateProductProfitStructured(in, p)
}

// stringPtr 返回字符串指针。
func stringPtr(s string) *string { return domain.StringPtr(s) }

// validateProfitExtras 校验利润扩展参数。
func validateProfitExtras(in Object) error { return domain.ValidateProfitExtras(in) }

// populateProfitRows 填充利润明细行。
func populateProfitRows(items []Object) { domain.PopulateProfitRows(items) }

// profitRowInputs 在基础设施层处理利润明细行输入参数。
func profitRowInputs(item Object) Object { return domain.ProfitRowInputs(item) }

// profitRowSortValue 在基础设施层处理利润明细行排序值。
func profitRowSortValue(item Object, k string) *big.Rat { return domain.ProfitRowSortValue(item, k) }

// referralOptions 在基础设施层处理平台佣金选项列表。
func referralOptions() []ReferralCategoryOption { return domain.ReferralCategoryOptions() }

// decodeJobPayload 解码后台任务载荷数据。
func decodeJobPayload[T any](job Object) (T, error) { return domain.DecodeJobPayload[T](job) }

// newRat 将十进制数字字符串解析为高精度有理数。
func newRat(raw string) (*big.Rat, bool) {
	return new(big.Rat).SetString(raw)
}

// sortedHeaders 返回按字典序排序的表头列表。
func sortedHeaders(headers map[string]bool) []string {
	result := make([]string, 0, len(headers))
	for header := range headers {
		result = append(result, header)
	}
	sort.Strings(result)
	return result
}

// workspacePage 解析并校验工作台分页页码。
func workspacePage(raw string) (int, error) {
	if raw == "" {
		return 1, nil
	}
	n, e := strconv.Atoi(raw)
	if e != nil || n < 1 || n > 100000 {
		return 0, invalid("分页参数无效")
	}
	return n, nil
}
