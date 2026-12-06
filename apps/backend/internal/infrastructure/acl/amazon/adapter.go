package amazonacl

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"seller-ops/backend/internal/domain/amazon"
)

const (
	MaxReviewPages = 5
)

// SnapshotAdapter 实现亚马逊/卖家精灵扩展提交快照的防腐层适配器。
// 服务端不运行无头浏览器，所有采集均由浏览器扩展在客户端完成后提交至本防腐层解析与校验。
type SnapshotAdapter struct {
	now func() time.Time
}

// NewSnapshotAdapter 创建默认的扩展快照防腐层适配器。
func NewSnapshotAdapter() *SnapshotAdapter {
	return &SnapshotAdapter{
		now: func() time.Time { return time.Now().UTC() },
	}
}

// FetchProduct 服务端已禁用无头浏览器主动采集，要求客户端通过浏览器扩展提交快照。
func (s *SnapshotAdapter) FetchProduct(_ context.Context, _ amazon.ProductQuery) (amazon.ProductObservation, error) {
	return amazon.ProductObservation{}, amazon.NewSourceError(
		amazon.ErrCodeProviderUnavailable,
		"服务端已禁用无头浏览器采集，请使用浏览器扩展采集亚马逊商品数据",
		nil,
	)
}

// FetchReviewPage 服务端已禁用无头浏览器主动采集，要求客户端通过浏览器扩展提交快照。
func (s *SnapshotAdapter) FetchReviewPage(_ context.Context, _ amazon.ReviewQuery) (amazon.ReviewPageObservation, error) {
	return amazon.ReviewPageObservation{}, amazon.NewSourceError(
		amazon.ErrCodeProviderUnavailable,
		"服务端已禁用无头浏览器采集，请使用浏览器扩展采集评论数据",
		nil,
	)
}

// marketplaceBaseURL 根据规范化站点代码返回对应亚马逊基础域名。
func marketplaceBaseURL(marketplace string) (string, error) {
	m, err := amazon.NormalizeMarketplace(marketplace)
	if err != nil {
		return "", err
	}
	switch m {
	case "US":
		return "https://www.amazon.com", nil
	default:
		return "", amazon.NewSourceError(amazon.ErrCodeUnsupportedMarketplace, "首期仅支持 US 站点", nil)
	}
}

// resolveSnapshotSource 规范化扩展快照的来源标识。
func resolveSnapshotSource(raw string) string {
	switch strings.TrimSpace(strings.ToLower(raw)) {
	case amazon.SourceNameSellerSpriteExtension:
		return amazon.SourceNameSellerSpriteExtension
	case "", amazon.SourceNameExtension:
		return amazon.SourceNameExtension
	default:
		return amazon.SourceNameExtension
	}
}

// validateSnapshotURL 校验扩展上报的页面 URL 属于允许的站点域名（亚马逊或卖家精灵）。
func validateSnapshotURL(rawURL, expectedBase, clientSource string) error {
	trimmed := strings.TrimSpace(rawURL)
	if resolveSnapshotSource(clientSource) == amazon.SourceNameSellerSpriteExtension {
		u, err := url.Parse(trimmed)
		if err == nil && u.Scheme == "https" && u.User == nil && (u.Port() == "" || u.Port() == "443") {
			host := strings.ToLower(u.Hostname())
			if host == "sellersprite.com" || strings.HasSuffix(host, ".sellersprite.com") {
				return nil
			}
		}
		return amazon.NewSourceError(amazon.ErrCodeIdentityMismatch, "卖家精灵原始评论快照必须来自 HTTPS sellersprite.com 域名", err)
	}
	if trimmed == "" {
		return nil
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return amazon.NewSourceError(amazon.ErrCodeIdentityMismatch, "扩展上报的页面地址格式无效", err)
	}
	host := strings.ToLower(u.Hostname())
	exp, err := url.Parse(expectedBase)
	if err != nil {
		return nil
	}
	expHost := strings.ToLower(exp.Hostname())
	baseDomain := strings.TrimPrefix(expHost, "www.")
	if host != expHost && host != baseDomain && !strings.HasSuffix(host, "."+baseDomain) {
		return amazon.NewSourceError(amazon.ErrCodeIdentityMismatch, fmt.Sprintf("扩展上报页面域名（%s）与目标站点（%s）不匹配", host, expHost), nil)
	}
	return nil
}

// ParseProductSnapshot 解析客户端（浏览器扩展）提交的商品详情页 HTML 快照。
func (s *SnapshotAdapter) ParseProductSnapshot(_ context.Context, query amazon.ProductQuery, snapshot amazon.HTMLSnapshot) (amazon.ProductObservation, error) {
	market, err := amazon.NormalizeMarketplace(query.Marketplace)
	if err != nil {
		return amazon.ProductObservation{}, err
	}
	asin, err := amazon.NormalizeASIN(query.ASIN)
	if err != nil {
		return amazon.ProductObservation{}, err
	}
	base, err := marketplaceBaseURL(market)
	if err != nil {
		return amazon.ProductObservation{}, err
	}
	if len(snapshot.HTML) == 0 {
		return amazon.ProductObservation{}, amazon.NewSourceError(amazon.ErrCodePartialParse, "扩展未提供有效页面内容", nil)
	}
	if len(snapshot.HTML) > amazon.MaxExtensionHTMLBytes {
		return amazon.ProductObservation{}, amazon.NewSourceError(amazon.ErrCodePayloadTooLarge, "扩展提交的页面快照超过 2 MiB 上限", nil)
	}
	if err := validateSnapshotURL(snapshot.PageURL, base, amazon.SourceNameExtension); err != nil {
		return amazon.ProductObservation{}, err
	}
	obs, err := ParseProductHTML(snapshot.HTML, asin, market, base, s.now())
	if err != nil {
		return amazon.ProductObservation{}, err
	}
	src := resolveSnapshotSource(snapshot.ClientSource)
	obs.Source = src
	for i := range obs.DetailPageReviews {
		obs.DetailPageReviews[i].Source = src
	}
	return obs, nil
}

// ParseReviewPageSnapshot 解析客户端（浏览器扩展）提交的评论列表页 HTML 快照。
func (s *SnapshotAdapter) ParseReviewPageSnapshot(_ context.Context, query amazon.ReviewQuery, snapshot amazon.HTMLSnapshot) (amazon.ReviewPageObservation, error) {
	if snapshot.ClientSource != amazon.SourceNameSellerSpriteExtension {
		return amazon.ReviewPageObservation{}, amazon.NewSourceError(amazon.ErrCodeIdentityMismatch, "仅接收卖家精灵扩展原始评论快照，亚马逊评论采集已停用", nil)
	}
	market, err := amazon.NormalizeMarketplace(query.Marketplace)
	if err != nil {
		return amazon.ReviewPageObservation{}, err
	}
	asin, err := amazon.NormalizeASIN(query.ASIN)
	if err != nil {
		return amazon.ReviewPageObservation{}, err
	}
	page := query.Page
	if page <= 0 {
		page = 1
	}
	if page > MaxReviewPages {
		return amazon.ReviewPageObservation{}, amazon.NewSourceError(amazon.ErrCodePartialParse, fmt.Sprintf("首期仅支持获取前 %d 页评论", MaxReviewPages), nil)
	}
	base, err := marketplaceBaseURL(market)
	if err != nil {
		return amazon.ReviewPageObservation{}, err
	}
	if len(snapshot.HTML) == 0 {
		return amazon.ReviewPageObservation{}, amazon.NewSourceError(amazon.ErrCodePartialParse, "扩展未提供有效评论页面内容", nil)
	}
	if len(snapshot.HTML) > amazon.MaxExtensionHTMLBytes {
		return amazon.ReviewPageObservation{}, amazon.NewSourceError(amazon.ErrCodePayloadTooLarge, "扩展提交的评论页面快照超过 2 MiB 上限", nil)
	}
	if err := validateSnapshotURL(snapshot.PageURL, base, snapshot.ClientSource); err != nil {
		return amazon.ReviewPageObservation{}, err
	}
	obs, err := ParseReviewPageHTML(snapshot.HTML, asin, market, base, page, s.now())
	if err != nil {
		return amazon.ReviewPageObservation{}, err
	}
	src := resolveSnapshotSource(snapshot.ClientSource)
	obs.Source = src
	for i := range obs.Reviews {
		obs.Reviews[i].Source = src
	}
	return obs, nil
}
