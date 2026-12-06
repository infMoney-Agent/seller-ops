package amazonscraper

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/chromedp"

	"seller-ops/backend/internal/domain/amazon"
)

const (
	SourceNameBrowser = "amazon_browser"
	MaxReviewPages    = 5
)

// Config 定义无头浏览器采集器的运行配置。
type Config struct {
	ChromeBin      string
	BrowserURL     string
	ProxyURL       string
	MaxConcurrency int
	Timeout        time.Duration
	Cooldown       time.Duration
}

// ConfigFromEnv 从环境变量读取采集器配置，凭据与代理地址不会写入日志。
func ConfigFromEnv() Config {
	return Config{
		ChromeBin:      strings.TrimSpace(os.Getenv("CHROME_BIN")),
		BrowserURL:     strings.TrimSpace(os.Getenv("SCRAPER_BROWSER_URL")),
		ProxyURL:       strings.TrimSpace(os.Getenv("SCRAPER_PROXY_URL")),
		MaxConcurrency: 2,
		Timeout:        40 * time.Second,
		Cooldown:       15 * time.Second,
	}
}

// BrowserScraper 基于无头浏览器实现 amazon.SourcePort 防腐层适配器。
type BrowserScraper struct {
	cfg      Config
	load     func(ctx context.Context, targetURL string) (string, error)
	sem      chan struct{}
	mu       sync.Mutex
	inFlight map[string]struct{}
	lastHit  map[string]time.Time
	now      func() time.Time
}

// NewBrowserScraper 创建默认浏览器采集适配器实例。
func NewBrowserScraper(cfg Config) *BrowserScraper {
	if cfg.MaxConcurrency <= 0 {
		cfg.MaxConcurrency = 2
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 40 * time.Second
	}
	s := &BrowserScraper{
		cfg:      cfg,
		sem:      make(chan struct{}, cfg.MaxConcurrency),
		inFlight: make(map[string]struct{}),
		lastHit:  make(map[string]time.Time),
		now:      func() time.Time { return time.Now().UTC() },
	}
	s.load = s.loadWithChromedp
	return s
}

// NewBrowserScraperWithLoader 创建使用自定义页面加载器的采集适配器，便于离线契约测试。
func NewBrowserScraperWithLoader(cfg Config, loader func(ctx context.Context, targetURL string) (string, error)) *BrowserScraper {
	s := NewBrowserScraper(cfg)
	if loader != nil {
		s.load = loader
	}
	return s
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

// acquireSlot 获取进程内并发槽位并校验同 ASIN 互斥与冷却限制。
func (s *BrowserScraper) acquireSlot(ctx context.Context, key string) (func(), error) {
	s.mu.Lock()
	if _, busy := s.inFlight[key]; busy {
		s.mu.Unlock()
		return nil, amazon.NewSourceError(amazon.ErrCodeRateLimited, "该商品正在采集中，请稍后再试", nil)
	}
	if s.cfg.Cooldown > 0 {
		if prev, ok := s.lastHit[key]; ok && s.now().Sub(prev) < s.cfg.Cooldown {
			s.mu.Unlock()
			return nil, amazon.NewSourceError(amazon.ErrCodeRateLimited, "操作过于频繁，请稍候再试", nil)
		}
	}
	s.inFlight[key] = struct{}{}
	s.mu.Unlock()

	select {
	case s.sem <- struct{}{}:
	case <-ctx.Done():
		s.mu.Lock()
		delete(s.inFlight, key)
		s.mu.Unlock()
		return nil, amazon.NewSourceError(amazon.ErrCodeTimeout, "等待采集槽位超时", ctx.Err())
	}

	return func() {
		<-s.sem
		s.mu.Lock()
		delete(s.inFlight, key)
		s.lastHit[key] = s.now()
		s.mu.Unlock()
	}, nil
}

// fetchHTMLWithRetry 执行单页抓取并对可重试网络错误做有限次退避重试。
func (s *BrowserScraper) fetchHTMLWithRetry(ctx context.Context, targetURL string) (string, error) {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			timer := time.NewTimer(time.Duration(attempt) * 800 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return "", amazon.NewSourceError(amazon.ErrCodeTimeout, "采集已取消或超时", ctx.Err())
			case <-timer.C:
			}
		}
		raw, err := s.load(ctx, targetURL)
		if err == nil {
			return raw, nil
		}
		lastErr = err
		if !amazon.IsRetryable(err) {
			return "", err
		}
	}
	return "", lastErr
}

// FetchProduct 按站点与 ASIN 获取标准化商品详情观察结果。
func (s *BrowserScraper) FetchProduct(ctx context.Context, query amazon.ProductQuery) (amazon.ProductObservation, error) {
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
	key := fmt.Sprintf("prod:%d:%s:%s", query.WorkspaceID, market, asin)
	release, err := s.acquireSlot(ctx, key)
	if err != nil {
		return amazon.ProductObservation{}, err
	}
	defer release()

	started := time.Now()
	raw, err := s.fetchHTMLWithRetry(ctx, base+"/dp/"+asin)
	if err != nil {
		log.Printf("[amazonscraper] FetchProduct failed marketplace=%s asin=%s code=%s duration_ms=%d err=%v", market, asin, amazon.CodeOf(err), time.Since(started).Milliseconds(), err)
		return amazon.ProductObservation{}, err
	}
	obs, err := ParseProductHTML(raw, asin, market, base, s.now())
	if err != nil {
		log.Printf("[amazonscraper] FetchProduct parse failed marketplace=%s asin=%s code=%s duration_ms=%d err=%v", market, asin, amazon.CodeOf(err), time.Since(started).Milliseconds(), err)
		return amazon.ProductObservation{}, err
	}
	log.Printf("[amazonscraper] FetchProduct ok marketplace=%s asin=%s duration_ms=%d warnings=%d", market, asin, time.Since(started).Milliseconds(), len(obs.Warnings))
	return obs, nil
}

// FetchReviewPage 按站点、ASIN 与页码获取一页标准化评论，评论列表页受限时自动降级为详情页展示样本。
func (s *BrowserScraper) FetchReviewPage(ctx context.Context, query amazon.ReviewQuery) (amazon.ReviewPageObservation, error) {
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
		return amazon.ReviewPageObservation{}, amazon.NewSourceError(amazon.ErrCodePartialParse, "首期单次最多支持获取 5 页评论", nil)
	}
	base, err := marketplaceBaseURL(market)
	if err != nil {
		return amazon.ReviewPageObservation{}, err
	}
	key := fmt.Sprintf("rev:%d:%s:%s:%d", query.WorkspaceID, market, asin, page)
	release, err := s.acquireSlot(ctx, key)
	if err != nil {
		return amazon.ReviewPageObservation{}, err
	}
	defer release()

	started := time.Now()
	reviewURL := fmt.Sprintf("%s/product-reviews/%s?pageNumber=%d&sortBy=recent", base, asin, page)
	raw, err := s.fetchHTMLWithRetry(ctx, reviewURL)
	if err != nil {
		log.Printf("[amazonscraper] FetchReviewPage failed marketplace=%s asin=%s page=%d code=%s duration_ms=%d err=%v", market, asin, page, amazon.CodeOf(err), time.Since(started).Milliseconds(), err)
		return amazon.ReviewPageObservation{}, err
	}
	obs, parseErr := ParseReviewPageHTML(raw, asin, market, base, page, s.now())
	if parseErr != nil && amazon.CodeOf(parseErr) == amazon.ErrCodeLoginRequired && page == 1 {
		log.Printf("[amazonscraper] FetchReviewPage login wall, falling back to detail sample marketplace=%s asin=%s", market, asin)
		// 评论列表页受限时，尝试公开详情页展示评论作为兜底样本
		dpRaw, dpErr := s.fetchHTMLWithRetry(ctx, base+"/dp/"+asin)
		if dpErr == nil {
			prodObs, prodErr := ParseProductHTML(dpRaw, asin, market, base, s.now())
			if prodErr == nil && len(prodObs.DetailPageReviews) > 0 {
				log.Printf("[amazonscraper] FetchReviewPage detail fallback ok marketplace=%s asin=%s count=%d duration_ms=%d", market, asin, len(prodObs.DetailPageReviews), time.Since(started).Milliseconds())
				return amazon.ReviewPageObservation{
					ASIN:           asin,
					Marketplace:    market,
					Page:           1,
					HasNextPage:    false,
					NextPage:       0,
					IsDetailSample: true,
					Source:         SourceNameBrowser,
					ObservedAt:     s.now(),
					Reviews:        prodObs.DetailPageReviews,
					Warnings:       []string{"评论列表页需要登录，已自动降级为详情页展示样本（非完整最新评论）"},
				}, nil
			}
		}
		log.Printf("[amazonscraper] FetchReviewPage login fallback failed marketplace=%s asin=%s err=%v", market, asin, parseErr)
		return amazon.ReviewPageObservation{}, parseErr
	}
	if parseErr != nil {
		log.Printf("[amazonscraper] FetchReviewPage parse failed marketplace=%s asin=%s page=%d code=%s duration_ms=%d err=%v", market, asin, page, amazon.CodeOf(parseErr), time.Since(started).Milliseconds(), parseErr)
		return amazon.ReviewPageObservation{}, parseErr
	}
	log.Printf("[amazonscraper] FetchReviewPage ok marketplace=%s asin=%s page=%d count=%d has_next=%v duration_ms=%d", market, asin, page, len(obs.Reviews), obs.HasNextPage, time.Since(started).Milliseconds())
	return obs, nil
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

// ParseProductSnapshot 解析客户端（如浏览器扩展）提交的商品详情页 HTML 快照。
func (s *BrowserScraper) ParseProductSnapshot(_ context.Context, query amazon.ProductQuery, snapshot amazon.HTMLSnapshot) (amazon.ProductObservation, error) {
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

// ParseReviewPageSnapshot 解析客户端（如浏览器扩展）提交的评论列表页 HTML 快照。
func (s *BrowserScraper) ParseReviewPageSnapshot(_ context.Context, query amazon.ReviewQuery, snapshot amazon.HTMLSnapshot) (amazon.ReviewPageObservation, error) {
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

// loadWithChromedp 使用隔离的 chromedp 浏览器上下文抓取目标页面 HTML。
func (s *BrowserScraper) loadWithChromedp(ctx context.Context, targetURL string) (string, error) {
	options := append([]chromedp.ExecAllocatorOption{}, chromedp.DefaultExecAllocatorOptions[:]...)
	options = append(options,
		chromedp.Flag("no-sandbox", true),
		chromedp.Flag("disable-dev-shm-usage", true),
		chromedp.Flag("lang", "en-US"),
	)
	if s.cfg.ProxyURL != "" {
		options = append(options, chromedp.ProxyServer(s.cfg.ProxyURL))
	}
	if s.cfg.ChromeBin != "" {
		options = append(options, chromedp.ExecPath(s.cfg.ChromeBin))
	}
	mode := "local_chrome"
	if s.cfg.BrowserURL != "" {
		mode = "remote_cdp"
	} else if s.cfg.ChromeBin != "" {
		if _, statErr := os.Stat(s.cfg.ChromeBin); statErr != nil {
			log.Printf("[amazonscraper] configured CHROME_BIN is not accessible: err=%v", statErr)
			return "", amazon.NewSourceError(amazon.ErrCodeProviderUnavailable, "未找到配置的采集浏览器可执行文件，请检查 CHROME_BIN 或 SCRAPER_BROWSER_URL", statErr)
		}
	}

	var alloc context.Context
	var cancel context.CancelFunc
	if s.cfg.BrowserURL != "" {
		if strings.HasPrefix(s.cfg.BrowserURL, "ws://") || strings.HasPrefix(s.cfg.BrowserURL, "wss://") {
			alloc, cancel = chromedp.NewRemoteAllocator(ctx, s.cfg.BrowserURL, chromedp.NoModifyURL)
		} else {
			alloc, cancel = chromedp.NewRemoteAllocator(ctx, s.cfg.BrowserURL)
		}
	} else {
		alloc, cancel = chromedp.NewExecAllocator(ctx, options...)
	}
	defer cancel()

	tab, closeTab := chromedp.NewContext(alloc)
	defer closeTab()
	tab, timeout := context.WithTimeout(tab, s.cfg.Timeout)
	defer timeout()

	var html string
	err := chromedp.Run(tab,
		chromedp.Navigate(targetURL),
		chromedp.WaitReady("body", chromedp.ByQuery),
		chromedp.OuterHTML("html", &html, chromedp.ByQuery),
	)
	if err != nil {
		log.Printf("[amazonscraper] chromedp run failed mode=%s has_proxy=%v err=%v", mode, s.cfg.ProxyURL != "", err)
		if ctx.Err() != nil || tab.Err() != nil {
			return "", amazon.NewSourceError(amazon.ErrCodeTimeout, "亚马逊页面加载超时", err)
		}
		return "", amazon.NewSourceError(amazon.ErrCodeProviderUnavailable, "无法连接采集浏览器服务", err)
	}
	if len(html) > 20*1024*1024 {
		return "", amazon.NewSourceError(amazon.ErrCodePartialParse, "采集页面体积过大", nil)
	}
	lower := strings.ToLower(html)
	if strings.Contains(lower, "validatecaptcha") || strings.Contains(lower, "robot check") {
		return "", amazon.NewSourceError(amazon.ErrCodeCaptchaRequired, "亚马逊要求人机验证，暂时无法采集", nil)
	}
	if strings.Contains(lower, "sorry! we couldn't find that page") || strings.Contains(lower, "page not found") {
		return "", amazon.NewSourceError(amazon.ErrCodeNotFound, "未找到对应的亚马逊商品页面", nil)
	}
	return html, nil
}
