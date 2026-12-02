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

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("%s (%s)", e.Code, e.Reason)
}

func (e *Error) Unwrap() error { return e.Cause }

func InvalidArgument(msg string, violations ...FieldViolation) *Error {
	return &Error{Code: CodeInvalidArgument, Reason: string(CodeInvalidArgument), Message: msg, Violations: violations}
}

func NotFound(msg string) *Error {
	return &Error{Code: CodeNotFound, Reason: string(CodeNotFound), Message: msg}
}

func PermissionDenied(msg string) *Error {
	return &Error{Code: CodePermissionDenied, Reason: string(CodePermissionDenied), Message: msg}
}

func Unauthenticated(msg string) *Error {
	return &Error{Code: CodeUnauthenticated, Reason: string(CodeUnauthenticated), Message: msg}
}

func FailedPrecondition(reason, msg string) *Error {
	return &Error{Code: CodeFailedPrecondition, Reason: reason, Message: msg}
}

func Aborted(reason, msg string, currentVersion *uint64) *Error {
	return &Error{Code: CodeAborted, Reason: reason, Message: msg, CurrentVersion: currentVersion}
}

func AlreadyExists(reason, msg string) *Error {
	return &Error{Code: CodeAlreadyExists, Reason: reason, Message: msg}
}

func ResourceExhausted(reason, msg string) *Error {
	return &Error{Code: CodeResourceExhausted, Reason: reason, Message: msg}
}

func Unavailable(msg string, cause error) *Error {
	return &Error{Code: CodeUnavailable, Reason: string(CodeUnavailable), Message: msg, Cause: cause}
}

func Internal(msg string, cause error) *Error {
	return &Error{Code: CodeInternal, Reason: string(CodeInternal), Message: msg, Cause: cause}
}
