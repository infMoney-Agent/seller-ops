package amazon

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrorCode 标识亚马逊外部采集提供方的统一错误分类。
type ErrorCode string

const (
	ErrCodeCaptchaRequired        ErrorCode = "AMAZON_CAPTCHA_REQUIRED"
	ErrCodeLoginRequired          ErrorCode = "AMAZON_LOGIN_REQUIRED"
	ErrCodeRateLimited            ErrorCode = "AMAZON_RATE_LIMITED"
	ErrCodeTimeout                ErrorCode = "AMAZON_TIMEOUT"
	ErrCodeNotFound               ErrorCode = "AMAZON_NOT_FOUND"
	ErrCodeIdentityMismatch       ErrorCode = "AMAZON_IDENTITY_MISMATCH"
	ErrCodePartialParse           ErrorCode = "AMAZON_PARTIAL_PARSE"
	ErrCodeUnsupportedMarketplace ErrorCode = "AMAZON_UNSUPPORTED_MARKETPLACE"
	ErrCodeProviderUnavailable    ErrorCode = "AMAZON_PROVIDER_UNAVAILABLE"
	ErrCodePayloadTooLarge        ErrorCode = "AMAZON_PAYLOAD_TOO_LARGE"
)

const (
	SourceNameExtension             = "amazon_extension"
	SourceNameSellerSpriteExtension = "sellersprite_extension"
	MaxExtensionHTMLBytes           = 2 * 1024 * 1024 // 2 MiB
)

// HTMLSnapshot 描述客户端（如浏览器扩展）在本地采集并提交的亚马逊页面 HTML 快照。
type HTMLSnapshot struct {
	HTML         string
	PageURL      string
	ClientSource string
}

// SourceError 表示采集防腐层返回的标准化错误。
type SourceError struct {
	Code    ErrorCode
	Message string
	Err     error
}

// Error 返回错误文本描述。
func (e *SourceError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return string(e.Code)
}

// Unwrap 暴露底层包装错误以支持 errors.Is/As。
func (e *SourceError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// NewSourceError 构造带统一分类码的采集错误。
func NewSourceError(code ErrorCode, message string, err error) *SourceError {
	return &SourceError{Code: code, Message: message, Err: err}
}

// CodeOf 提取错误的统一采集分类码。
func CodeOf(err error) ErrorCode {
	var se *SourceError
	if errors.As(err, &se) {
		return se.Code
	}
	return ""
}

// IsRetryable 判断该采集错误是否允许有限次退避重试。
func IsRetryable(err error) bool {
	code := CodeOf(err)
	switch code {
	case ErrCodeCaptchaRequired, ErrCodeLoginRequired, ErrCodeIdentityMismatch, ErrCodeNotFound, ErrCodeUnsupportedMarketplace:
		return false
	case ErrCodeTimeout, ErrCodeProviderUnavailable, ErrCodeRateLimited:
		return true
	default:
		return false
	}
}

// ProductQuery 描述按站点与 ASIN 获取商品资料的查询参数。
type ProductQuery struct {
	WorkspaceID uint64
	Marketplace string
	ASIN        string
}

// ReviewQuery 描述按站点、ASIN 与页码获取一页评论的查询参数。
type ReviewQuery struct {
	WorkspaceID uint64
	Marketplace string
	ASIN        string
	Page        int
}

// ProductObservation 表示采集防腐层输出的标准商品观察结果。
type ProductObservation struct {
	ASIN                 string
	Marketplace          string
	Source               string
	ObservedAt           time.Time
	Title                *string
	TitleZh              *string
	Brand                *string
	ImageURL             *string
	Images               []string
	Category             *string
	Fulfillment          *string
	LaunchDate           *string
	LaunchDateRaw        string
	Price                *float64
	Currency             string
	Rating               *float64
	ReviewCount          *int
	BSR                  *int
	Bullets              []string
	Description          *string
	ItemDimensions       *string
	ItemDimensionsRaw    string
	PackageDimensions    *string
	PackageDimensionsRaw string
	NetWeightGrams       *float64
	NetWeightRaw         string
	GrossWeightGrams     *float64
	GrossWeightRaw       string
	DetailPageReviews    []ReviewObservation
	Warnings             []string
}

// ReviewObservation 表示采集防腐层输出的标准单条评论观察结果。
type ReviewObservation struct {
	ExternalID       string
	Rating           *int
	Title            string
	Body             string
	Author           string
	ReviewDate       string
	VerifiedPurchase *bool
	HelpfulVotes     *int
	ReviewURL        string
	Source           string
	ObservedAt       time.Time
}

// ReviewPageObservation 表示采集防腐层输出的单页评论观察结果。
type ReviewPageObservation struct {
	ASIN           string
	Marketplace    string
	Page           int
	HasNextPage    bool
	NextPage       int
	IsDetailSample bool
	Source         string
	ObservedAt     time.Time
	Reviews        []ReviewObservation
	Warnings       []string
}

// ProductSourcePort 定义商品资料获取的防腐层端口。
type ProductSourcePort interface {
	FetchProduct(ctx context.Context, query ProductQuery) (ProductObservation, error)
}

// ReviewSourcePort 定义商品评论分页获取的防腐层端口。
type ReviewSourcePort interface {
	FetchReviewPage(ctx context.Context, query ReviewQuery) (ReviewPageObservation, error)
}

// SourcePort 组合商品与评论采集端口。
type SourcePort interface {
	ProductSourcePort
	ReviewSourcePort
}

// SnapshotParserPort 定义客户端直传 HTML 快照的防腐层解析端口。
type SnapshotParserPort interface {
	ParseProductSnapshot(ctx context.Context, query ProductQuery, snapshot HTMLSnapshot) (ProductObservation, error)
	ParseReviewPageSnapshot(ctx context.Context, query ReviewQuery, snapshot HTMLSnapshot) (ReviewPageObservation, error)
}

// FormatPriceUSD 将美元浮点售价格式化为两位小数展示文本。
func FormatPriceUSD(price float64) string {
	return fmt.Sprintf("$%.2f", price)
}
