package domain

import (
	"math/big"
	"net/url"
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

func (e domainError) Kind() ErrorKind { return e.kind }
func (e domainError) Msg() string     { return e.message }

func Unauthenticated(message string) error { return unauthenticated(message) }
func Forbidden(message string) error       { return forbidden(message) }
func NotFound(message string) error        { return notFound(message) }
func Conflict(message string) error        { return conflict(message) }
func PayloadTooLarge(message string) error { return payloadTooLarge(message) }
func Invalid(message string) error         { return invalid(message) }
func InternalFailure(message string) error { return internalFailure(message) }
func HTTPStatusForKind(kind ErrorKind) int { return httpStatusForKind(kind) }

// Exported Serialization & Filtering API
func PublicJSON(value any) any                { return publicJSON(value) }
func ValidateFilters(values url.Values) error { return validateFilters(values) }

// Exported Command Parsing & Validation API
func (c ReviewProductCommand) Validate() error      { return c.validate() }
func (c UpdateCategoryCommand) Validate() error     { return c.validate() }
func (c PreviewBatchCommand) ValidateInitial() ([]string, error) {
	return c.validateInitial()
}
func (d ReviewDecision) Valid() bool { return d.valid() }
func (s BatchScope) Valid() bool     { return s.valid() }
func (a BatchAction) Valid() bool    { return a.valid() }

func ParseReviewCommand(b Object) ReviewProductCommand     { return parseReviewCommand(b) }
func ParseCategoryCommand(b Object) UpdateCategoryCommand  { return parseCategoryCommand(b) }
func ParseParametersCommand(b Object) UpdateParametersCommand {
	return parseParametersCommand(b)
}
func ParseCalculateProfitCommand(b Object) CalculateProfitCommand {
	return parseCalculateProfitCommand(b)
}
func ParseSaveProfitCommand(b Object) SaveProfitScenarioCommand {
	return parseSaveProfitCommand(b)
}
func ParseCreateConfigCommand(kind ConfigKind, b Object) CreateConfigCommand {
	return parseCreateConfigCommand(kind, b)
}
func ParseTestPolicyCommand(b Object) TestPolicyCommand    { return parseTestPolicyCommand(b) }
func ParsePreviewBatchCommand(b Object) PreviewBatchCommand { return parsePreviewBatchCommand(b) }
func ParseSelectionCommand(b Object) ProductSelectionCommand {
	return parseSelectionCommand(b)
}
func ParseEnqueueScreenCommand(b Object) EnqueueScreenCommand { return parseEnqueueScreenCommand(b) }
func ParseQueueProfitCommand(b Object) QueueProfitBatchCommand {
	return parseQueueProfitCommand(b)
}
func DecodeJobPayload[T any](job Object) (T, error) { return decodeJobPayload[T](job) }
func SameOptionalString(a, b *string) bool          { return sameOptionalString(a, b) }
func OptionalRevision(b Object, key string) *int64  { return optionalRevision(b, key) }

// Exported Screening Rules & Grouping API
func ValidatePolicy(cfg Object) error              { return validatePolicy(cfg) }
func Classify(product Object, cfg Object) Object   { return classify(product, cfg) }
func GroupDirection(p, config Object) (string, string) { return groupDirection(p, config) }
func GroupKey(p, result Object) string             { return groupKey(p, result) }

// Exported Trademark & Category Translation API
func TrademarkFacets(rows []Object) []Object        { return trademarkFacets(rows) }
func CategoryLabel(raw string) string               { return categoryLabel(raw) }
func CategoryDisplayPath(path []string) []string    { return categoryDisplayPath(path) }

// Exported Profit Calculation & Table API
func Calculate(inputs Object) (Object, error)               { return calculate(inputs) }
func CalculateProductProfit(in, product Object) (Object, error) {
	return calculateProductProfit(in, product)
}
func CalculateProductProfitStructured(in, product Object) (*ProfitOutput, error) {
	return calculateProductProfitStructured(in, product)
}
func StringPtr(s string) *string                            { return stringPtr(s) }
func ValidateProfitExtras(in Object) error                  { return validateProfitExtras(in) }
func PopulateProfitRows(items []Object)                     { populateProfitRows(items) }
func ProfitRowInputs(item Object) Object                    { return profitRowInputs(item) }
func ProfitRowSortValue(item Object, key string) *big.Rat   { return profitRowSortValue(item, key) }
func ReferralCategoryOptions() []ReferralCategoryOption     { return referralOptions() }
func ParseProfitInputs(raw Object) *ProfitInputs            { return parseProfitInputs(raw) }
func ProfitFields() []string                                { return profitFields }
func FormulaVersion() string                                { return formulaVersion }
