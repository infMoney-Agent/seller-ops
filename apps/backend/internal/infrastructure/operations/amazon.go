package operations

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/PuerkitoBio/goquery"

	domain "seller-ops/backend/internal/domain/operations"
)

var domains = map[string]string{
	"ATVPDKIKX0DER":  "amazon.com",
	"A1F83G8C2ARO7P": "amazon.co.uk",
	"A1PA6795UKMFR9": "amazon.de",
	"A13V1IB3VIYZZH": "amazon.fr",
	"A1RKKUPIHCS9HS": "amazon.es",
	"APJ6JRA9NG5V4":  "amazon.it",
	"A1VC38T7YXB528": "amazon.co.jp",
}

// Amazon 适配器实现商品抓取解析与 Amazon Ads v3 只读查询。
type Amazon struct {
	marketplace, base string
	client            *http.Client
	load              func(context.Context, string) (string, error)
	tokenMu           sync.Mutex
	adsToken          string
	adsExpiry         time.Time
}

// envOr 读取环境变量并在缺失时返回默认值。
func envOr(key, def string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return def
}

// NewAmazon 创建默认配置的 Amazon 适配器。
func NewAmazon() *Amazon {
	market := envOr("AMAZON_MARKETPLACE_ID", "ATVPDKIKX0DER")
	d := domains[market]
	if d == "" {
		d = "amazon.com"
	}
	return &Amazon{
		marketplace: market,
		base:        "https://www." + d,
		client:      &http.Client{Timeout: 30 * time.Second},
		load:        disabledServerScraper,
	}
}

// ServerScrapingEnabled 指示当前适配器是否启用了服务端抓取能力。
func (a *Amazon) ServerScrapingEnabled() bool {
	return false
}

// disabledServerScraper 返回服务端禁用无头浏览器采集的错误。
func disabledServerScraper(context.Context, string) (string, error) {
	return "", domain.NewError(503, "服务端已禁用无头浏览器采集，请使用浏览器扩展采集数据")
}

// cleanSelection 清理 HTML 节点文本中的多余空白。
func cleanSelection(s *goquery.Selection) string {
	return strings.Join(strings.Fields(s.First().Text()), " ")
}

var numberRE = regexp.MustCompile(`[0-9][0-9,.]*`)
var bsrRE = regexp.MustCompile(`#([0-9,]+)\s+in\s+([^\(]+)`)

// extractNumber 从文本中提取首个数值。
func extractNumber(raw string) float64 {
	return domain.Number(numberRE.FindString(strings.ReplaceAll(raw, ",", "")))
}

// ParseProduct 从亚马逊商品详情 HTML 提取标准化商品领域对象。
func ParseProduct(raw, asin, market string) (domain.Product, error) {
	d, err := goquery.NewDocumentFromReader(strings.NewReader(raw))
	if err != nil {
		return domain.Product{}, err
	}
	title := cleanSelection(d.Find("#productTitle"))
	if title == "" {
		return domain.Product{}, domain.NewError(502, "未读取到商品标题，页面可能要求登录或验证")
	}
	p := domain.Product{
		ASIN:        asin,
		Title:       title,
		Brand:       cleanSelection(d.Find("#bylineInfo")),
		Price:       extractNumber(cleanSelection(d.Find(".a-price .a-offscreen"))),
		Currency:    "USD",
		ReviewCount: int(extractNumber(cleanSelection(d.Find("#acrCustomerReviewText")))),
		Rating:      extractNumber(cleanSelection(d.Find(".a-icon-alt"))),
		Images:      []string{},
		Bullets:     []string{},
		Marketplace: market,
		Description: cleanSelection(d.Find("#productDescription")),
	}
	p.Brand = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(strings.TrimPrefix(p.Brand, "Brand: "), "Visit the ", ""), " Store", ""))
	if m := bsrRE.FindStringSubmatch(cleanSelection(d.Find("#SalesRank, #detailBulletsWrapper_feature_div"))); len(m) > 2 {
		n, _ := strconv.Atoi(strings.ReplaceAll(m[1], ",", ""))
		p.BSR = &n
		p.Category = strings.TrimSpace(m[2])
	}
	d.Find("#feature-bullets .a-list-item").Each(func(_ int, s *goquery.Selection) {
		if v := cleanSelection(s); v != "" {
			p.Bullets = append(p.Bullets, v)
		}
	})
	d.Find("#altImages img").Each(func(_ int, s *goquery.Selection) {
		src, _ := s.Attr("src")
		if len(p.Images) < 6 && strings.HasPrefix(src, "https://") && !strings.Contains(src, "sprite") {
			p.Images = append(p.Images, strings.ReplaceAll(src, "._SS40_", "._SL500_"))
		}
	})
	return p, nil
}

// Product 加载并解析指定 ASIN 的亚马逊商品信息。
func (a *Amazon) Product(ctx context.Context, asin string) (domain.Product, error) {
	raw, err := a.load(ctx, a.base+"/dp/"+asin)
	if err != nil {
		return domain.Product{}, err
	}
	return ParseProduct(raw, asin, a.marketplace)
}

// adsAccessToken 刷新并缓存 Amazon Ads OAuth 访问令牌。
func (a *Amazon) adsAccessToken(ctx context.Context) (string, error) {
	a.tokenMu.Lock()
	defer a.tokenMu.Unlock()
	if time.Now().Add(time.Minute).Before(a.adsExpiry) {
		return a.adsToken, nil
	}
	id, secret, refresh := os.Getenv("AMAZON_ADS_CLIENT_ID"), os.Getenv("AMAZON_ADS_CLIENT_SECRET"), os.Getenv("AMAZON_ADS_REFRESH_TOKEN")
	if id == "" || secret == "" || refresh == "" {
		return "", domain.NewError(503, "尚未配置广告API凭据")
	}
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {id}, "client_secret": {secret}}
	req, err := http.NewRequestWithContext(ctx, "POST", envOr("AMAZON_TOKEN_URL", "https://api.amazon.com/auth/o2/token"), strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r, err := a.client.Do(req)
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return "", fmt.Errorf("Amazon token HTTP %d", r.StatusCode)
	}
	var token struct {
		Access  string `json:"access_token"`
		Expires int    `json:"expires_in"`
	}
	if err = json.NewDecoder(io.LimitReader(r.Body, 1024*1024)).Decode(&token); err != nil {
		return "", err
	}
	if token.Access == "" || token.Expires < 1 {
		return "", fmt.Errorf("invalid Amazon token response")
	}
	a.adsToken = token.Access
	a.adsExpiry = time.Now().Add(time.Duration(token.Expires) * time.Second)
	return token.Access, nil
}

// Campaigns 调用 Amazon Ads v3 只读接口分页拉取广告活动。
func (a *Amazon) Campaigns(ctx context.Context) ([]domain.Obj, error) {
	token, err := a.adsAccessToken(ctx)
	if err != nil {
		return nil, err
	}
	if os.Getenv("AMAZON_ADS_PROFILE_ID") == "" {
		return nil, domain.NewError(503, "尚未配置广告Profile")
	}
	out := []domain.Obj{}
	next := ""
	seen := map[string]bool{}
	for page := 0; page < 100; page++ {
		payload := domain.Obj{"maxResults": 100}
		if next != "" {
			payload["nextToken"] = next
		}
		req, err := http.NewRequestWithContext(ctx, "POST", envOr("AMAZON_ADS_API_URL", "https://advertising-api.amazon.com")+"/sp/campaigns/list", bytes.NewReader(domain.JSONBytes(payload)))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Amazon-Advertising-API-ClientId", os.Getenv("AMAZON_ADS_CLIENT_ID"))
		req.Header.Set("Amazon-Advertising-API-Scope", os.Getenv("AMAZON_ADS_PROFILE_ID"))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/vnd.spCampaign.v3+json")
		req.Header.Set("Accept", "application/vnd.spCampaign.v3+json")
		r, err := a.client.Do(req)
		if err != nil {
			return nil, err
		}
		var data struct {
			Campaigns []domain.Obj `json:"campaigns"`
			Next      string       `json:"nextToken"`
		}
		if r.StatusCode >= 300 {
			r.Body.Close()
			return nil, fmt.Errorf("Amazon ads HTTP %d", r.StatusCode)
		}
		err = json.NewDecoder(io.LimitReader(r.Body, 8*1024*1024)).Decode(&data)
		r.Body.Close()
		if err != nil {
			return nil, err
		}
		for _, c := range data.Campaigns {
			budget := 0.0
			if b, ok := c["budget"].(map[string]any); ok {
				budget = domain.Number(b["budget"])
			}
			out = append(out, domain.Obj{
				"campaign_id":       domain.Text(c["campaignId"]),
				"name":              c["name"],
				"state":             c["state"],
				"budget":            budget,
				"metrics_available": false,
			})
		}
		if data.Next == "" {
			return out, nil
		}
		if seen[data.Next] {
			return nil, fmt.Errorf("repeated Amazon ads pagination token")
		}
		seen[data.Next] = true
		next = data.Next
	}
	return nil, fmt.Errorf("Amazon ads pagination limit exceeded")
}
