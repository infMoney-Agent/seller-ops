package domain

import "fmt"

type ErrorCode string

const (
	CodeUnauthenticated    ErrorCode = "UNAUTHENTICATED"
	CodePermissionDenied   ErrorCode = "PERMISSION_DENIED"
	CodeNotFound           ErrorCode = "NOT_FOUND"
	CodeInvalidArgument    ErrorCode = "INVALID_ARGUMENT"
	CodeFailedPrecondition ErrorCode = "FAILED_PRECONDITION"
	CodeAborted            ErrorCode = "ABORTED"
	CodeAlreadyExists      ErrorCode = "ALREADY_EXISTS"
	CodeResourceExhausted  ErrorCode = "RESOURCE_EXHAUSTED"
	CodeUnavailable        ErrorCode = "UNAVAILABLE"
	CodeInternal           ErrorCode = "INTERNAL"
)

const (
	ReasonVersionConflict      = "VERSION_CONFLICT"
	ReasonPreviewStale         = "PREVIEW_STALE"
	ReasonIdempotencyKeyReused = "IDEMPOTENCY_KEY_REUSED"
	ReasonCapacityExceeded     = "CAPACITY_EXCEEDED"
	ReasonUnresolvedConflicts  = "UNRESOLVED_CONFLICTS"
	ReasonHasErrors            = "IMPORT_HAS_ERRORS"
	ReasonBatchExpired         = "BATCH_EXPIRED"
	ReasonInvalidToken         = "INVALID_PREVIEW_TOKEN"
)

type FieldViolation struct {
	Field       string `json:"field"`
	Description string `json:"description"`
}

type Error struct {
	Code           ErrorCode
	Reason         string
	Message        string
	CurrentVersion *uint64
	Violations     []FieldViolation
	Cause          error
}

// Error 返回领域错误消息文本。
func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("%s (%s)", e.Code, e.Reason)
}

// Unwrap 执行领域计算与规则：unwrap。
func (e *Error) Unwrap() error { return e.Cause }

// InvalidArgument 构造参数校验失败（422）领域错误。
func InvalidArgument(msg string, violations ...FieldViolation) *Error {
	return &Error{Code: CodeInvalidArgument, Reason: string(CodeInvalidArgument), Message: msg, Violations: violations}
}

// NotFound 构造资源不存在（404）领域错误。
func NotFound(msg string) *Error {
	return &Error{Code: CodeNotFound, Reason: string(CodeNotFound), Message: msg}
}

// PermissionDenied 构造无权限（403）领域错误。
func PermissionDenied(msg string) *Error {
	return &Error{Code: CodePermissionDenied, Reason: string(CodePermissionDenied), Message: msg}
}

// Unauthenticated 构造未认证（401）领域错误。
func Unauthenticated(msg string) *Error {
	return &Error{Code: CodeUnauthenticated, Reason: string(CodeUnauthenticated), Message: msg}
}

// FailedPrecondition 构造乐观锁或前置条件失败（412）领域错误。
func FailedPrecondition(reason, msg string) *Error {
	return &Error{Code: CodeFailedPrecondition, Reason: reason, Message: msg}
}

// Aborted 构造并发冲突中止（409）领域错误。
func Aborted(reason, msg string, currentVersion *uint64) *Error {
	return &Error{Code: CodeAborted, Reason: reason, Message: msg, CurrentVersion: currentVersion}
}

// AlreadyExists 构造资源已存在（409）领域错误。
func AlreadyExists(reason, msg string) *Error {
	return &Error{Code: CodeAlreadyExists, Reason: reason, Message: msg}
}

// ResourceExhausted 构造容量或配额超限（413）领域错误。
func ResourceExhausted(reason, msg string) *Error {
	return &Error{Code: CodeResourceExhausted, Reason: reason, Message: msg}
}

// Unavailable 构造依赖服务不可用（503）领域错误。
func Unavailable(msg string, cause error) *Error {
	return &Error{Code: CodeUnavailable, Reason: string(CodeUnavailable), Message: msg, Cause: cause}
}

// Internal 构造内部服务错误（500）。
func Internal(msg string, cause error) *Error {
	return &Error{Code: CodeInternal, Reason: string(CodeInternal), Message: msg, Cause: cause}
}
