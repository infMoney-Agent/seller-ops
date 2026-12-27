package amazonacl

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"

	"seller-ops/backend/internal/domain/amazon"
)

var (
	numRE      = regexp.MustCompile(`[0-9][0-9,.]*`)
	bsrRE      = regexp.MustCompile(`#([0-9,]+)\s+in\s+([^\(\n]+)`)
	canonicalRE = regexp.MustCompile(`/dp/([A-Z0-9]{10})`)
)

// cleanText 折叠节点内多余空白并去除不可见控制字符。
func cleanText(s *goquery.Selection) string {
	raw := strings.ReplaceAll(s.First().Text(), "\u200e", "")
	raw = strings.ReplaceAll(raw, "\u200f", "")
	return strings.Join(strings.Fields(raw), " ")
}

// extractMainImageURL 从商品主图节点依次尝试 data-old-hires、src 与 data-a-dynamic-image。
func extractMainImageURL(d *goquery.Document) string {
	img := d.Find("#landingImage, #imgBlkFront, #ebooksImgBlkFront").First()
	if img.Length() == 0 {
		return ""
	}
	for _, attr := range []string{"data-old-hires", "src"} {
		if raw, ok := img.Attr(attr); ok {
			val := strings.TrimSpace(raw)
			if strings.HasPrefix(val, "https://") {
				return val
			}
		}
	}
	if dyn, ok := img.Attr("data-a-dynamic-image"); ok && strings.TrimSpace(dyn) != "" {
		var candidates map[string][]int
		if err := json.Unmarshal([]byte(dyn), &candidates); err == nil {
			bestURL := ""
			bestArea := -1
			for rawURL, dims := range candidates {
				u := strings.TrimSpace(rawURL)
				if !strings.HasPrefix(u, "https://") {
					continue
				}
				area := 0
				if len(dims) >= 2 && dims[0] > 0 && dims[1] > 0 {
					area = dims[0] * dims[1]
				}
				if area > bestArea || (area == bestArea && (bestURL == "" || u < bestURL)) {
					bestArea = area
					bestURL = u
				}
			}
			if bestURL != "" {
				return bestURL
			}
		}
	}
	return ""
}

// extractPositiveFloat 从文本中解析正数浮点值。
func extractPositiveFloat(raw string) (float64, bool) {
	m := numRE.FindString(strings.ReplaceAll(raw, ",", ""))
	if m == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(m, 64)
	if err != nil || v <= 0 {
		return 0, false
	}
	return v, true
}

// extractNonNegativeInt 从文本中解析非负整数（允许真实 0 值）。
func extractNonNegativeInt(raw string) (int, bool) {
	m := numRE.FindString(strings.ReplaceAll(raw, ",", ""))
	if m == "" {
		return 0, false
	}
	v, err := strconv.Atoi(strings.Split(m, ".")[0])
	if err != nil || v < 0 {
		return 0, false
	}
	return v, true
}

// ParseProductHTML 将亚马逊商品详情页 HTML 解析为标准 ProductObservation。
func ParseProductHTML(raw, asin, marketplace, baseURL string, observedAt time.Time) (amazon.ProductObservation, error) {
	lower := strings.ToLower(raw)
	if strings.Contains(lower, "validatecaptcha") || strings.Contains(lower, "robot check") {
		return amazon.ProductObservation{}, amazon.NewSourceError(amazon.ErrCodeCaptchaRequired, "亚马逊要求人机验证，暂时无法采集", nil)
	}
	d, err := goquery.NewDocumentFromReader(strings.NewReader(raw))
	if err != nil {
		return amazon.ProductObservation{}, amazon.NewSourceError(amazon.ErrCodePartialParse, "商品页面解析失败", err)
	}
	if d.Find("#ap_email, form[name='signIn']").Length() > 0 && cleanText(d.Find("#productTitle")) == "" {
		return amazon.ProductObservation{}, amazon.NewSourceError(amazon.ErrCodeLoginRequired, "亚马逊商品页要求登录，暂时无法采集", nil)
	}

	// 身份校验：若页面明确给出 ASIN 输入或 canonical 链接，则核对是否与目标 ASIN 一致
	if pageASIN, exists := d.Find("input#ASIN").First().Attr("value"); exists && strings.TrimSpace(pageASIN) != "" {
		if !strings.EqualFold(strings.TrimSpace(pageASIN), asin) {
			return amazon.ProductObservation{}, amazon.NewSourceError(amazon.ErrCodeIdentityMismatch, fmt.Sprintf("页面返回商品 ASIN（%s）与请求（%s）不一致", strings.TrimSpace(pageASIN), asin), nil)
		}
	} else if href, exists := d.Find("link[rel='canonical']").First().Attr("href"); exists {
		if m := canonicalRE.FindStringSubmatch(strings.ToUpper(href)); len(m) >= 2 && m[1] != asin {
			return amazon.ProductObservation{}, amazon.NewSourceError(amazon.ErrCodeIdentityMismatch, fmt.Sprintf("页面 canonical ASIN（%s）与请求（%s）不一致", m[1], asin), nil)
		}
	}

	title := cleanText(d.Find("#productTitle"))
	if title == "" {
		return amazon.ProductObservation{}, amazon.NewSourceError(amazon.ErrCodePartialParse, "未读取到商品标题，页面可能受限或不存在", nil)
	}

	obs := amazon.ProductObservation{
		ASIN:        asin,
		Marketplace: marketplace,
		Source:      amazon.SourceNameExtension,
		ObservedAt:  observedAt.UTC(),
		Currency:    "USD",
		Title:       &title,
	}

	brand := cleanText(d.Find("#bylineInfo"))
	brand = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(strings.TrimPrefix(brand, "Brand: "), "Visit the ", ""), " Store", ""))
	if brand != "" {
		obs.Brand = &brand
	}

	// 售价：只有解析出有效正数才赋值，绝不把缺失写成 0
	priceSel := cleanText(d.Find("#corePriceDisplay_desktop_feature_div .a-price .a-offscreen, #corePrice_feature_div .a-price .a-offscreen, .a-price .a-offscreen"))
	if price, ok := extractPositiveFloat(priceSel); ok {
		p := amazon.Round2(price)
		obs.Price = &p
	} else {
		obs.Warnings = append(obs.Warnings, "页面未提供有效售价")
	}

	// 评分
	ratingText := cleanText(d.Find("#acrPopover .a-icon-alt, span[data-hook='rating-out-of-text'], .a-icon-alt"))
	if rating, ok := extractPositiveFloat(ratingText); ok && rating <= 5.0 {
		r := amazon.Round2(rating)
		obs.Rating = &r
	}

	// 评论数：区分真实 0 评论与页面未提供
	reviewText := cleanText(d.Find("#acrCustomerReviewText, span[data-hook='total-review-count']"))
	if reviewText != "" {
		if cnt, ok := extractNonNegativeInt(reviewText); ok {
			obs.ReviewCount = &cnt
		}
	}

	// 主图与副图（优先高清 data-old-hires，其次 src，最后解析 data-a-dynamic-image）
	if mainSrc := extractMainImageURL(d); mainSrc != "" {
		obs.ImageURL = &mainSrc
		obs.Images = append(obs.Images, mainSrc)
	}
	d.Find("#altImages img").Each(func(_ int, s *goquery.Selection) {
		src, _ := s.Attr("src")
		if len(obs.Images) < 6 && strings.HasPrefix(src, "https://") && !strings.Contains(src, "sprite") {
			normalized := strings.ReplaceAll(src, "._SS40_", "._SL500_")
			if obs.ImageURL != nil && *obs.ImageURL == normalized {
				return
			}
			obs.Images = append(obs.Images, normalized)
			if obs.ImageURL == nil {
				obs.ImageURL = &normalized
			}
		}
	})

	// 五点描述与详情描述
	d.Find("#feature-bullets .a-list-item").Each(func(_ int, s *goquery.Selection) {
		if v := cleanText(s); v != "" {
			obs.Bullets = append(obs.Bullets, v)
		}
	})
	if desc := cleanText(d.Find("#productDescription")); desc != "" {
		obs.Description = &desc
	}

	// BSR 与类目
	if m := bsrRE.FindStringSubmatch(cleanText(d.Find("#SalesRank, #detailBulletsWrapper_feature_div, #productDetails_detailBullets_sections1"))); len(m) > 2 {
		if n, err := strconv.Atoi(strings.ReplaceAll(m[1], ",", "")); err == nil && n > 0 {
			obs.BSR = &n
		}
		cat := strings.TrimSpace(m[2])
		if cat != "" {
			obs.Category = &cat
		}
	}

	// 履约方式识别（FBA / FBM / AMZ）
	shipsFrom := strings.ToLower(cleanText(d.Find("#tabular-buybox, #merchantInfoFeature_feature_div, #fulfillerInfoFeature_feature_div")))
	switch {
	case strings.Contains(shipsFrom, "ships from amazon") && strings.Contains(shipsFrom, "sold by amazon"):
		f := "AMZ"
		obs.Fulfillment = &f
	case strings.Contains(shipsFrom, "fulfilled by amazon") || strings.Contains(shipsFrom, "ships from amazon"):
		f := "FBA"
		obs.Fulfillment = &f
	case strings.Contains(shipsFrom, "ships from") || strings.Contains(shipsFrom, "sold by"):
		f := "FBM"
		obs.Fulfillment = &f
	}

	// 卖家名称与所属地：优先读取扩展顺带抓取 /sp?seller= 后注入的 meta 标记，其次识别 BuyBox 卖家名与 Amazon 自营
	if metaSeller, ok := d.Find(`meta[name="sellerops-seller-name"]`).First().Attr("content"); ok {
		if name := strings.TrimSpace(metaSeller); name != "" {
			obs.SellerName = &name
		}
	}
	if obs.SellerName == nil {
		if sellerLink := cleanText(d.Find("#sellerProfileTriggerId, #merchantInfoFeature_feature_div a[href*='seller='], #tabular-buybox a[href*='seller=']")); sellerLink != "" {
			obs.SellerName = &sellerLink
		} else if strings.Contains(shipsFrom, "sold by amazon.com") || strings.Contains(shipsFrom, "sold by amazon") {
			amz := "Amazon.com"
			obs.SellerName = &amz
		}
	}
	if metaRegion, ok := d.Find(`meta[name="sellerops-seller-region"]`).First().Attr("content"); ok {
		if norm, valid := amazon.NormalizeSellerRegion(metaRegion); valid {
			obs.SellerRegion = &norm
		}
	}
	if obs.SellerRegion == nil {
		isAmazonSold := strings.Contains(shipsFrom, "sold by amazon.com") ||
			(obs.Fulfillment != nil && *obs.Fulfillment == "AMZ") ||
			(obs.SellerName != nil && strings.EqualFold(strings.TrimSpace(*obs.SellerName), "amazon.com"))
		if isAmazonSold {
			if norm, valid := amazon.NormalizeSellerRegion(marketplace); valid {
				obs.SellerRegion = &norm
			}
		}
	}

	// 解析技术参数表与详情条目（严格区分商品尺寸/包装尺寸、净重/毛重）
	specs := extractDetailKeyValues(d)
	for k, v := range specs {
		kl := strings.ToLower(k)
		switch {
		case strings.Contains(kl, "package dimensions"):
			if norm, rawVal, ok := amazon.NormalizeDimensionString(v); ok {
				obs.PackageDimensions = &norm
				obs.PackageDimensionsRaw = rawVal
			}
			// 某些详情页把包装尺寸和毛重写在同一行，例如 "10 x 5 x 2 inches; 1.2 Pounds"
			if obs.GrossWeightGrams == nil {
				if g, ok := amazon.ParseWeightToGrams(v); ok {
					obs.GrossWeightGrams = &g
					obs.GrossWeightRaw = v
				}
			}
		case strings.Contains(kl, "product dimensions") || strings.Contains(kl, "item dimensions"):
			if norm, rawVal, ok := amazon.NormalizeDimensionString(v); ok {
				obs.ItemDimensions = &norm
				obs.ItemDimensionsRaw = rawVal
			}
			if obs.NetWeightGrams == nil {
				if g, ok := amazon.ParseWeightToGrams(v); ok {
					obs.NetWeightGrams = &g
					obs.NetWeightRaw = v
				}
			}
		case strings.Contains(kl, "package weight") || strings.Contains(kl, "shipping weight"):
			if g, ok := amazon.ParseWeightToGrams(v); ok {
				obs.GrossWeightGrams = &g
				obs.GrossWeightRaw = v
			}
		case strings.Contains(kl, "item weight"):
			if g, ok := amazon.ParseWeightToGrams(v); ok {
				obs.NetWeightGrams = &g
				obs.NetWeightRaw = v
			}
		case strings.Contains(kl, "date first available") ||
			strings.Contains(kl, "first available") ||
			strings.Contains(kl, "上架日期") ||
			strings.Contains(kl, "首次上架"):
			if obs.LaunchDate == nil {
				if dt, ok := amazon.NormalizeLaunchDate(v); ok {
					obs.LaunchDate = &dt
					obs.LaunchDateRaw = v
				}
			}
		}
	}

	// Amazon detail-page review samples are disabled; only product facts are collected.

	return obs, nil
}

// extractDetailKeyValues 从亚马逊商品详情页的表格与条目列表中提取键值对。
func extractDetailKeyValues(d *goquery.Document) map[string]string {
	out := make(map[string]string)
	d.Find("#productDetails_techSpec_section_1 tr, #productDetails_techSpec_section_2 tr, #productDetails_detailBullets_sections1 tr, #productDetails_db_sections tr, #productDetails_feature_div tr, #prodDetails tr, table.prodDetTable tr, table.a-keyvalue tr").Each(func(_ int, tr *goquery.Selection) {
		k := cleanText(tr.Find("th"))
		v := cleanText(tr.Find("td"))
		if k == "" {
			tds := tr.Find("td")
			if tds.Length() >= 2 {
				k = cleanText(tds.Eq(0))
				v = cleanText(tds.Eq(1))
			}
		}
		if k != "" && v != "" {
			if _, exists := out[k]; !exists {
				out[k] = v
			}
		}
	})
	d.Find("#detailBullets_feature_div li, #detailBulletsWrapper_feature_div li").Each(func(_ int, li *goquery.Selection) {
		text := cleanText(li)
		idx := -1
		sepLen := 1
		if asciiIdx := strings.Index(text, ":"); asciiIdx > 0 {
			idx = asciiIdx
		}
		if fullIdx := strings.Index(text, "："); fullIdx > 0 && (idx < 0 || fullIdx < idx) {
			idx = fullIdx
			sepLen = len("：")
		}
		if idx > 0 {
			k := strings.TrimSpace(text[:idx])
			v := strings.TrimSpace(text[idx+sepLen:])
			if k != "" && v != "" {
				if _, exists := out[k]; !exists {
					out[k] = v
				}
			}
		}
	})
	return out
}

// ParseReviewPageHTML 将亚马逊评论列表页 HTML 解析为标准 ReviewPageObservation。
func ParseReviewPageHTML(raw, asin, marketplace, baseURL string, page int, observedAt time.Time) (amazon.ReviewPageObservation, error) {
	lower := strings.ToLower(raw)
	if strings.Contains(lower, "validatecaptcha") || strings.Contains(lower, "robot check") {
		return amazon.ReviewPageObservation{}, amazon.NewSourceError(amazon.ErrCodeCaptchaRequired, "亚马逊要求人机验证，暂时无法采集评论", nil)
	}
	d, err := goquery.NewDocumentFromReader(strings.NewReader(raw))
	if err != nil {
		return amazon.ReviewPageObservation{}, amazon.NewSourceError(amazon.ErrCodePartialParse, "评论页面解析失败", err)
	}
	if d.Find("#ap_email, form[name='signIn']").Length() > 0 {
		return amazon.ReviewPageObservation{}, amazon.NewSourceError(amazon.ErrCodeLoginRequired, "亚马逊评论页要求登录，暂时无法采集", nil)
	}

	reviews := parseReviewsFromDoc(d, baseURL, observedAt)
	hasNext := d.Find("li.a-last:not(.a-disabled) a").Length() > 0 && page < MaxReviewPages
	nextPage := 0
	if hasNext {
		nextPage = page + 1
	}
	return amazon.ReviewPageObservation{
		ASIN:           asin,
		Marketplace:    marketplace,
		Page:           page,
		HasNextPage:    hasNext,
		NextPage:       nextPage,
		IsDetailSample: false,
		Source:         amazon.SourceNameExtension,
		ObservedAt:     observedAt.UTC(),
		Reviews:        reviews,
	}, nil
}

// parseReviewsFromDoc 从已解析的 HTML 文档中提取全部标准评论节点。
func parseReviewsFromDoc(d *goquery.Document, baseURL string, observedAt time.Time) []amazon.ReviewObservation {
	out := make([]amazon.ReviewObservation, 0)
	d.Find("[data-hook='review']").Each(func(_ int, s *goquery.Selection) {
		id, _ := s.Attr("id")
		id = strings.TrimSpace(id)

		// 保留正文内部换行结构，不做破坏性折叠
		bodySel := s.Find("[data-hook='review-body']").First()
		body := strings.TrimSpace(amazon.NormalizeReviewBodyExact(bodySel.Text()))
		if body == "" {
			return
		}

		title := cleanText(s.Find("[data-hook='review-title']"))
		// 详情页 review-title 常自带 "5.0 out of 5 stars " 前缀，清理掉
		if idx := strings.Index(strings.ToLower(title), "out of 5 stars"); idx >= 0 {
			title = strings.TrimSpace(title[idx+len("out of 5 stars"):])
		}

		var ratingPtr *int
		ratingText := cleanText(s.Find("[data-hook='review-star-rating'] .a-icon-alt, [data-hook='cmps-review-star-rating'] .a-icon-alt"))
		if rFloat, ok := extractPositiveFloat(ratingText); ok && rFloat >= 1 && rFloat <= 5 {
			rInt := int(rFloat + 0.5)
			ratingPtr = &rInt
		}

		var verifiedPtr *bool
		if s.Find("[data-hook='avp-badge']").Length() > 0 {
			t := true
			verifiedPtr = &t
		}

		var helpfulPtr *int
		helpfulText := cleanText(s.Find("[data-hook='helpful-vote-statement']"))
		if helpfulText != "" {
			if strings.HasPrefix(strings.ToLower(helpfulText), "one ") {
				one := 1
				helpfulPtr = &one
			} else if cnt, ok := extractNonNegativeInt(helpfulText); ok {
				helpfulPtr = &cnt
			}
		}

		reviewURL := ""
		if href, ok := s.Find("a[data-hook='review-title']").First().Attr("href"); ok && strings.TrimSpace(href) != "" {
			if strings.HasPrefix(href, "http") {
				reviewURL = strings.TrimSpace(href)
			} else if baseURL != "" {
				reviewURL = strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(strings.TrimSpace(href), "/")
			}
		} else if id != "" && baseURL != "" {
			reviewURL = strings.TrimRight(baseURL, "/") + "/gp/customer-reviews/" + id
		}

		out = append(out, amazon.ReviewObservation{
			ExternalID:       id,
			Rating:           ratingPtr,
			Title:            title,
			Body:             body,
			Author:           cleanText(s.Find(".a-profile-name")),
			ReviewDate:       cleanText(s.Find("[data-hook='review-date']")),
			VerifiedPurchase: verifiedPtr,
			HelpfulVotes:     helpfulPtr,
			ReviewURL:        reviewURL,
			Source:           amazon.SourceNameExtension,
			ObservedAt:       observedAt.UTC(),
		})
	})
	return out
}
