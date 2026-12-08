package ecom

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/PuerkitoBio/goquery"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var domains = map[string]string{"ATVPDKIKX0DER": "amazon.com", "A1F83G8C2ARO7P": "amazon.co.uk", "A1PA6795UKMFR9": "amazon.de", "A13V1IB3VIYZZH": "amazon.fr", "A1RKKUPIHCS9HS": "amazon.es", "APJ6JRA9NG5V4": "amazon.it", "A1VC38T7YXB528": "amazon.co.jp"}

type Amazon struct {
	marketplace, base string
	client            *http.Client
	load              func(context.Context, string) (string, error)
	tokenMu           sync.Mutex
	adsToken          string
	adsExpiry         time.Time
}

func newAmazon() *Amazon {
	market := env("AMAZON_MARKETPLACE_ID", "ATVPDKIKX0DER")
	domain := domains[market]
	if domain == "" {
		domain = "amazon.com"
	}
	a := &Amazon{marketplace: market, base: "https://www." + domain, client: &http.Client{Timeout: 30 * time.Second}}
	a.load = disabledServerScraper
	return a
}
func disabledServerScraper(context.Context, string) (string, error) {
	return "", httpError{503, "服务端已禁用无头浏览器采集，请使用浏览器扩展采集数据"}
}
func doc(raw string) (*goquery.Document, error) {
	return goquery.NewDocumentFromReader(strings.NewReader(raw))
}
func clean(s *goquery.Selection) string { return strings.Join(strings.Fields(s.First().Text()), " ") }

var numberRE = regexp.MustCompile(`[0-9][0-9,.]*`)
var bsrRE = regexp.MustCompile(`#([0-9,]+)\s+in\s+([^\(]+)`)

func extractNumber(raw string) float64 {
	return number(numberRE.FindString(strings.ReplaceAll(raw, ",", "")))
}
func parseProduct(raw, asin, market string) (Product, error) {
	d, e := doc(raw)
	if e != nil {
		return Product{}, e
	}
	title := clean(d.Find("#productTitle"))
	if title == "" {
		return Product{}, httpError{502, "未读取到商品标题，页面可能要求登录或验证"}
	}
	p := Product{ASIN: asin, Title: title, Brand: clean(d.Find("#bylineInfo")), Price: extractNumber(clean(d.Find(".a-price .a-offscreen"))), Currency: "USD", ReviewCount: int(extractNumber(clean(d.Find("#acrCustomerReviewText")))), Rating: extractNumber(clean(d.Find(".a-icon-alt"))), Images: []string{}, Bullets: []string{}, Marketplace: market, Description: clean(d.Find("#productDescription"))}
	p.Brand = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(strings.TrimPrefix(p.Brand, "Brand: "), "Visit the ", ""), " Store", ""))
	if m := bsrRE.FindStringSubmatch(clean(d.Find("#SalesRank, #detailBulletsWrapper_feature_div"))); len(m) > 2 {
		n, _ := strconv.Atoi(strings.ReplaceAll(m[1], ",", ""))
		p.BSR = &n
		p.Category = strings.TrimSpace(m[2])
	}
	d.Find("#feature-bullets .a-list-item").Each(func(_ int, s *goquery.Selection) {
		if v := clean(s); v != "" {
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
func (a *Amazon) Product(ctx context.Context, asin string) (Product, error) {
	raw, e := a.load(ctx, a.base+"/dp/"+asin)
	if e != nil {
		return Product{}, e
	}
	return parseProduct(raw, asin, a.marketplace)
}
func (a *Amazon) adsAccessToken(ctx context.Context) (string, error) {
	a.tokenMu.Lock()
	defer a.tokenMu.Unlock()
	if time.Now().Add(time.Minute).Before(a.adsExpiry) {
		return a.adsToken, nil
	}
	id, secret, refresh := osEnv("AMAZON_ADS_CLIENT_ID"), osEnv("AMAZON_ADS_CLIENT_SECRET"), osEnv("AMAZON_ADS_REFRESH_TOKEN")
	if id == "" || secret == "" || refresh == "" {
		return "", httpError{503, "尚未配置广告API凭据"}
	}
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}, "client_id": {id}, "client_secret": {secret}}
	req, e := http.NewRequestWithContext(ctx, "POST", env("AMAZON_TOKEN_URL", "https://api.amazon.com/auth/o2/token"), strings.NewReader(form.Encode()))
	if e != nil {
		return "", e
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r, e := a.client.Do(req)
	if e != nil {
		return "", e
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return "", fmt.Errorf("Amazon token HTTP %d", r.StatusCode)
	}
	var token struct {
		Access  string `json:"access_token"`
		Expires int    `json:"expires_in"`
	}
	if e = json.NewDecoder(io.LimitReader(r.Body, 1024*1024)).Decode(&token); e != nil {
		return "", e
	}
	if token.Access == "" || token.Expires < 1 {
		return "", fmt.Errorf("invalid Amazon token response")
	}
	a.adsToken = token.Access
	a.adsExpiry = time.Now().Add(time.Duration(token.Expires) * time.Second)
	return token.Access, nil
}
