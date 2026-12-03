package domain

type errorKind string

const (
	errUnauthenticated errorKind = "UNAUTHENTICATED"
	errForbidden       errorKind = "PERMISSION_DENIED"
	errNotFound        errorKind = "NOT_FOUND"
	errConflict        errorKind = "CONFLICT"
	errPayloadTooLarge errorKind = "PAYLOAD_TOO_LARGE"
	errValidation      errorKind = "INVALID_ARGUMENT"
	errInternal        errorKind = "INTERNAL"
)

type domainError struct {
	kind    errorKind
	message string
}

// Error 返回领域错误消息文本。
func (e domainError) Error() string { return e.message }

// unauthenticated 构造未认证（401）领域错误。
func unauthenticated(message string) error { return domainError{errUnauthenticated, message} }

// forbidden 构造无权限（403）领域错误。
func forbidden(message string) error { return domainError{errForbidden, message} }

// notFound 构造资源不存在（404）领域错误。
func notFound(message string) error { return domainError{errNotFound, message} }

// conflict 构造并发或状态冲突（409）领域错误。
func conflict(message string) error { return domainError{errConflict, message} }

// payloadTooLarge 构造请求体过大（413）领域错误。
func payloadTooLarge(message string) error { return domainError{errPayloadTooLarge, message} }

// invalid 构造参数校验失败（422）领域错误。
func invalid(message string) error { return domainError{errValidation, message} }

// internalFailure 构造内部服务错误（500）。
func internalFailure(message string) error { return domainError{errInternal, message} }

// httpStatusForKind 执行领域计算与规则：HTTP状态用于类型。
func httpStatusForKind(kind errorKind) int {
	switch kind {
	case errUnauthenticated:
		return 401
	case errForbidden:
		return 403
	case errNotFound:
		return 404
	case errConflict:
		return 409
	case errPayloadTooLarge:
		return 413
	case errValidation:
		return 422
	default:
		return 500
	}
}
