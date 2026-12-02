package domain

import (
	"math/big"
)

// Exported Domain Error API
type ErrorKind = errorKind
type Error = domainError

const (
	ErrUnauthenticated ErrorKind = errUnauthenticated
	ErrForbidden       ErrorKind = errForbidden
	ErrNotFound        ErrorKind = errNotFound
	ErrConflict        ErrorKind = errConflict
	ErrPayloadTooLarge ErrorKind = errPayloadTooLarge
	ErrValidation      ErrorKind = errValidation
	ErrInternal        ErrorKind = errInternal
)

// Kind 返回错误类型标识。
func (e domainError) Kind() ErrorKind { return e.kind }

// Msg 返回对外展示的错误文案。
func (e domainError) Msg() string { return e.message }

// Unauthenticated 构造未认证（401）领域错误。
func Unauthenticated(message string) error { return unauthenticated(message) }

// Forbidden 构造无权限（403）领域错误。
func Forbidden(message string) error { return forbidden(message) }

// NotFound 构造资源不存在（404）领域错误。
func NotFound(message string) error { return notFound(message) }

// Conflict 构造并发或状态冲突（409）领域错误。
func Conflict(message string) error { return conflict(message) }

// PayloadTooLarge 构造请求体过大（413）领域错误。
func PayloadTooLarge(message string) error { return payloadTooLarge(message) }

// Invalid 构造参数校验失败（422）领域错误。
func Invalid(message string) error { return invalid(message) }

// InternalFailure 构造内部服务错误（500）。
func InternalFailure(message string) error { return internalFailure(message) }

// HTTPStatusForKind 执行领域计算与规则：HTTP状态用于类型。
func HTTPStatusForKind(kind ErrorKind) int { return httpStatusForKind(kind) }

// Exported Serialization & Filtering API
// PublicJSON 递归清洗并规范化对外输出的 JSON 数据结构。
func PublicJSON(value any) any { return publicJSON(value) }

// ValidateFilters 校验筛选条件。
func ValidateFilters(values QueryParams) error { return validateFilters(values) }

// Exported Command Parsing & Validation API
// Validate 校验命令参数合法性。
func (c ReviewProductCommand) Validate() error { return c.validate() }

// Validate 校验命令参数合法性。
func (c UpdateCategoryCommand) Validate() error { return c.validate() }

// ValidateInitial 校验initial。
func (c PreviewBatchCommand) ValidateInitial() ([]string, error) {
	return c.validateInitial()
}

// Valid 校验有效性：相关数据。
func (d ReviewDecision) Valid() bool { return d.valid() }

// Valid 校验有效性：相关数据。
func (s BatchScope) Valid() bool { return s.valid() }

// Valid 校验有效性：相关数据。
func (a BatchAction) Valid() bool { return a.valid() }

// ParseReviewCommand 解析复核/评论领域命令。
func ParseReviewCommand(b Object) ReviewProductCommand { return parseReviewCommand(b) }

// ParseCategoryCommand 解析类目领域命令。
func ParseCategoryCommand(b Object) UpdateCategoryCommand { return parseCategoryCommand(b) }

// ParseParametersCommand 解析参数领域命令。
func ParseParametersCommand(b Object) UpdateParametersCommand {
	return parseParametersCommand(b)
}

// ParseCalculateProfitCommand 解析测算利润领域命令。
func ParseCalculateProfitCommand(b Object) CalculateProfitCommand {
	return parseCalculateProfitCommand(b)
}

// ParseSaveProfitCommand 解析保存利润领域命令。
func ParseSaveProfitCommand(b Object) SaveProfitScenarioCommand {
	return parseSaveProfitCommand(b)
}

// ParseCreateConfigCommand 解析创建配置领域命令。
func ParseCreateConfigCommand(kind ConfigKind, b Object) CreateConfigCommand {
	return parseCreateConfigCommand(kind, b)
}

// ParseTestPolicyCommand 解析试跑验证初筛策略领域命令。
func ParseTestPolicyCommand(b Object) TestPolicyCommand { return parseTestPolicyCommand(b) }

// ParsePreviewBatchCommand 解析预览批次领域命令。
func ParsePreviewBatchCommand(b Object) PreviewBatchCommand { return parsePreviewBatchCommand(b) }

// ParseSelectionCommand 解析商品选择集领域命令。
func ParseSelectionCommand(b Object) ProductSelectionCommand {
	return parseSelectionCommand(b)
}

// ParseEnqueueScreenCommand 解析入队初筛领域命令。
func ParseEnqueueScreenCommand(b Object) EnqueueScreenCommand { return parseEnqueueScreenCommand(b) }

// ParseQueueProfitCommand 解析入队利润领域命令。
func ParseQueueProfitCommand(b Object) QueueProfitBatchCommand {
	return parseQueueProfitCommand(b)
}

// DecodeJobPayload 解码后台任务载荷数据。
func DecodeJobPayload[T any](job Object) (T, error) { return decodeJobPayload[T](job) }

// SameOptionalString 比较是否一致：提取可选字符串。
func SameOptionalString(a, b *string) bool { return sameOptionalString(a, b) }

// OptionalRevision 提取可选修订版本。
func OptionalRevision(b Object, key string) *int64 { return optionalRevision(b, key) }

// Exported Screening Rules & Grouping API
// ValidatePolicy 校验初筛策略。
func ValidatePolicy(cfg Object) error { return validatePolicy(cfg) }

// Classify 按初筛策略对单个商品执行机筛分类。
func Classify(product Object, cfg Object) Object { return classify(product, cfg) }

// GroupDirection 分组聚合方向。
func GroupDirection(p, config Object) (string, string) { return groupDirection(p, config) }

// GroupKey 分组聚合键。
func GroupKey(p, result Object) string { return groupKey(p, result) }

// Exported Trademark & Category Translation API
// TrademarkFacets 执行领域计算与规则：商标分类分面统计。
func TrademarkFacets(rows []Object) []Object { return trademarkFacets(rows) }

// CategoryLabel 执行领域计算与规则：类目展示标签。
func CategoryLabel(raw string) string { return categoryLabel(raw) }

// CategoryDisplayPath 执行领域计算与规则：类目展示路径。
func CategoryDisplayPath(path []string) []string { return categoryDisplayPath(path) }

// Exported Profit Calculation & Table API
// Calculate 执行单品基础利润测算。
func Calculate(inputs Object) (Object, error) { return calculate(inputs) }

// CalculateProductProfit 测算商品利润。
func CalculateProductProfit(in, product Object) (Object, error) {
	return calculateProductProfit(in, product)
}

// CalculateProductProfitStructured 测算商品利润结构化。
func CalculateProductProfitStructured(in, product Object) (*ProfitOutput, error) {
	return calculateProductProfitStructured(in, product)
}

// StringPtr 返回字符串指针。
func StringPtr(s string) *string { return stringPtr(s) }

// ValidateProfitExtras 校验利润扩展参数。
func ValidateProfitExtras(in Object) error { return validateProfitExtras(in) }

// PopulateProfitRows 填充利润明细行。
func PopulateProfitRows(items []Object) { populateProfitRows(items) }

// ProfitRowInputs 执行领域计算与规则：利润明细行输入参数。
func ProfitRowInputs(item Object) Object { return profitRowInputs(item) }

// ProfitRowSortValue 执行领域计算与规则：利润明细行排序值。
func ProfitRowSortValue(item Object, key string) *big.Rat { return profitRowSortValue(item, key) }

// ReferralCategoryOptions 执行领域计算与规则：平台佣金类目选项列表。
func ReferralCategoryOptions() []ReferralCategoryOption { return referralOptions() }

// ParseProfitInputs 解析利润输入参数。
func ParseProfitInputs(raw Object) *ProfitInputs { return parseProfitInputs(raw) }

// ProfitFields 执行领域计算与规则：利润字段。
func ProfitFields() []string { return profitFields }

// FormulaVersion 执行领域计算与规则：formula版本号。
func FormulaVersion() string { return formulaVersion }
