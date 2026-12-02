package infrastructure

import (
	"math/big"
	"net/url"
	"sort"
	"strconv"

	"seller-ops/backend/internal/domain/screening"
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
func uuid() string                         { return domain.UUID() }
func str(v any) string                     { return domain.Str(v) }
func integer(v any) int64                  { return domain.Integer(v) }
func encoded(v any) []byte                 { return domain.Encoded(v) }
func shaDigest(raw []byte) string          { return domain.SHA256Hex(raw) }
func decodeObject(raw []byte) Object       { return domain.DecodeObject(raw) }
func publicJSON(v any) any         { return domain.PublicJSON(v) }
func stringValue(s *string) string { return domain.StringValue(s) }
func sameOptionalString(a, b *string) bool {
	return domain.SameOptionalString(a, b)
}
func optionalRevision(b Object, k string) *int64 {
	return domain.OptionalRevision(b, k)
}
func queryPage(params url.Values) (int, int) { return domain.QueryPage(domain.QueryParams(params)) }
func cloneQuery(params url.Values) url.Values {
	return url.Values(domain.CloneQuery(domain.QueryParams(params)))
}

func unauthenticated(m string) error { return domain.Unauthenticated(m) }
func forbidden(m string) error       { return domain.Forbidden(m) }
func notFound(m string) error        { return domain.NotFound(m) }
func conflict(m string) error        { return domain.Conflict(m) }
func payloadTooLarge(m string) error { return domain.PayloadTooLarge(m) }
func invalid(m string) error         { return domain.Invalid(m) }
func internalFailure(m string) error { return domain.InternalFailure(m) }

func validateFilters(v url.Values) error          { return domain.ValidateFilters(domain.QueryParams(v)) }
func validatePolicy(cfg Object) error             { return domain.ValidatePolicy(cfg) }
func classify(p, cfg Object) Object               { return domain.Classify(p, cfg) }
func groupDirection(p, cfg Object) (string, string) { return domain.GroupDirection(p, cfg) }
func groupKey(p, result Object) string            { return domain.GroupKey(p, result) }
func trademarkFacets(rows []Object) []Object      { return domain.TrademarkFacets(rows) }
func categoryLabel(raw string) string             { return domain.CategoryLabel(raw) }
func categoryDisplayPath(path []string) []string { return domain.CategoryDisplayPath(path) }
func pendingReviewCategories(nodes []*reviewCategoryNode) []*reviewCategoryNode {
	return domain.PendingReviewCategories(nodes)
}
func calculate(in Object) (Object, error)         { return domain.Calculate(in) }
func calculateProductProfit(in, p Object) (Object, error) {
	return domain.CalculateProductProfit(in, p)
}
func calculateProductProfitStructured(in, p Object) (*domain.ProfitOutput, error) {
	return domain.CalculateProductProfitStructured(in, p)
}
func stringPtr(s string) *string                        { return domain.StringPtr(s) }
func validateProfitExtras(in Object) error              { return domain.ValidateProfitExtras(in) }
func populateProfitRows(items []Object)                 { domain.PopulateProfitRows(items) }
func profitRowInputs(item Object) Object                { return domain.ProfitRowInputs(item) }
func profitRowSortValue(item Object, k string) *big.Rat { return domain.ProfitRowSortValue(item, k) }
func referralOptions() []ReferralCategoryOption         { return domain.ReferralCategoryOptions() }
func decodeJobPayload[T any](job Object) (T, error)     { return domain.DecodeJobPayload[T](job) }

func newRat(raw string) (*big.Rat, bool) {
	return new(big.Rat).SetString(raw)
}

func sortedHeaders(headers map[string]bool) []string {
	result := make([]string, 0, len(headers))
	for header := range headers {
		result = append(result, header)
	}
	sort.Strings(result)
	return result
}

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
