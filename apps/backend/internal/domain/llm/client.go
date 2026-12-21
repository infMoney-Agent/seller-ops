package llm

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrorKind 标识大模型调用失败的具体分类，便于上层区分超时、拒答、截断、解析失败与配置缺失。
type ErrorKind string

const (
	ErrKindConfig    ErrorKind = "config"
	ErrKindTimeout   ErrorKind = "timeout"
	ErrKindRefusal   ErrorKind = "refusal"
	ErrKindTruncated ErrorKind = "truncated"
	ErrKindParse     ErrorKind = "parse"
	ErrKindUpstream  ErrorKind = "upstream"
)

// Error 封装结构化的大模型调用错误。
type Error struct {
	Stage      string
	Kind       ErrorKind
	Message    string
	StatusCode int
	Cause      error
}

// Error 返回错误文本描述。
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Cause != nil {
		return fmt.Sprintf("llm %s error: %v", e.Kind, e.Cause)
	}
	return fmt.Sprintf("llm %s error", e.Kind)
}

// Unwrap 返回底层原始错误。
func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// IsKind 判断错误链中是否包含指定分类的大模型错误。
func IsKind(err error, kind ErrorKind) bool {
	var le *Error
	if errors.As(err, &le) {
		return le.Kind == kind
	}
	return false
}

// NewError 构造指定分类的大模型错误。
func NewError(kind ErrorKind, msg string, cause error) *Error {
	return &Error{
		Kind:    kind,
		Message: msg,
		Cause:   cause,
	}
}

// CompletionRequest 定义结构化 JSON 补全请求参数。
type CompletionRequest struct {
	System      string
	Prompt      string
	Temperature float64
	MaxTokens   int
	Model       string
	Timeout     time.Duration
}

// CompletionResult 定义结构化 JSON 补全结果与元数据。
type CompletionResult struct {
	Data             map[string]any
	RawText          string
	Provider         string
	Model            string
	PromptTokens     *int32
	CompletionTokens *int32
}

// Client 定义共享大模型 JSON 补全客户端端口。
type Client interface {
	CompleteJSON(ctx context.Context, req CompletionRequest) (CompletionResult, error)
	ProviderName() string
	ModelName() string
}
