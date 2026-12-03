package amazonscraper

import (
	"context"
	"strings"
	"testing"
	"time"

	"seller-ops/backend/internal/domain/amazon"
)

const sampleProductHTML = `<!doctype html>
<html>
<head><link rel="canonical" href="https://www.amazon.com/dp/B0TEST1234"></head>
<body>
  <input id="ASIN" value="B0TEST1234" />
  <span id="productTitle">Wireless Noise Cancelling Headphones</span>
  <a id="bylineInfo">Visit the AcmeAudio Store</a>
  <div id="corePriceDisplay_desktop_feature_div"><span class="a-price"><span class="a-offscreen">$49.99</span></span></div>
  <span id="acrPopover"><span class="a-icon-alt">4.6 out of 5 stars</span></span>
  <span id="acrCustomerReviewText">1,234 ratings</span>
  <img id="landingImage" src="https://m.media-amazon.com/images/I/test._SL500_.jpg" />
  <div id="tabular-buybox">Ships from Amazon Sold by AcmeAudio</div>
  <table id="productDetails_techSpec_section_1">
    <tr><th>Product Dimensions</th><td>8 x 6 x 3 inches</td></tr>
    <tr><th>Item Weight</th><td>10 ounces</td></tr>
    <tr><th>Package Dimensions</th><td>10 x 8 x 4 inches; 1.5 Pounds</td></tr>
    <tr><th>Date First Available</th><td>August 11, 2026</td></tr>
  </table>
  <div id="cm-cr-dp-review-list">
    <div data-hook="review" id="R1SAMPLE001">
      <i data-hook="review-star-rating"><span class="a-icon-alt">5.0 out of 5 stars</span></i>
      <a data-hook="review-title" href="/gp/customer-reviews/R1SAMPLE001">Great sound quality</a>
      <span class="a-profile-name">Alice</span>
      <span data-hook="review-date">Reviewed in the United States on September 1, 2026</span>
      <span data-hook="avp-badge">Verified Purchase</span>
      <span data-hook="helpful-vote-statement">One person found this helpful</span>
      <span data-hook="review-body">Battery lasts all week.</span>
    </div>
  </div>
</body>
</html>`

const sampleReviewPageHTML = `<!doctype html>
<html>
<body>
  <div data-hook="review" id="R1PAGE001">
    <i data-hook="review-star-rating"><span class="a-icon-alt">2.0 out of 5 stars</span></i>
    <a data-hook="review-title" href="/gp/customer-reviews/R1PAGE001">Ear pads too tight</a>
    <span class="a-profile-name">Bob</span>
    <span data-hook="review-date">Reviewed in the United States on October 5, 2026</span>
    <span data-hook="avp-badge">Verified Purchase</span>
    <span data-hook="helpful-vote-statement">12 people found this helpful</span>
    <span data-hook="review-body">Clamps too hard after 1 hour.</span>
  </div>
  <ul class="a-pagination"><li class="a-last"><a href="?pageNumber=2">Next page</a></li></ul>
</body>
</html>`

// RunSourcePortContractTests 对任意 amazon.SourcePort 实现执行统一契约测试。
func RunSourcePortContractTests(t *testing.T, port amazon.SourcePort) {
	t.Helper()
	ctx := context.Background()

	t.Run("unsupported marketplace rejected", func(t *testing.T) {
		_, err := port.FetchProduct(ctx, amazon.ProductQuery{WorkspaceID: 1, Marketplace: "DE", ASIN: "B0TEST1234"})
		if amazon.CodeOf(err) != amazon.ErrCodeUnsupportedMarketplace {
			t.Fatalf("expected ErrCodeUnsupportedMarketplace, got %v", err)
		}
	})

	t.Run("fetch product normalizes units and preserves net vs gross weight", func(t *testing.T) {
		obs, err := port.FetchProduct(ctx, amazon.ProductQuery{WorkspaceID: 1, Marketplace: "US", ASIN: "B0TEST1234"})
		if err != nil {
			t.Fatalf("FetchProduct failed: %v", err)
		}
		if obs.Title == nil || *obs.Title != "Wireless Noise Cancelling Headphones" {
			t.Fatalf("unexpected title: %v", obs.Title)
		}
		if obs.Brand == nil || *obs.Brand != "AcmeAudio" {
			t.Fatalf("unexpected brand: %v", obs.Brand)
		}
		if obs.Price == nil || !amazon.EqualFloat2(*obs.Price, 49.99) {
			t.Fatalf("unexpected price: %v", obs.Price)
		}
		if obs.PackageDimensions == nil || *obs.PackageDimensions != "25.40 x 20.32 x 10.16 cm" {
			t.Fatalf("unexpected package dimensions: %v", obs.PackageDimensions)
		}
		if obs.NetWeightGrams == nil || !amazon.EqualFloat2(*obs.NetWeightGrams, 283.50) {
			t.Fatalf("unexpected net weight: %v", obs.NetWeightGrams)
		}
		if obs.GrossWeightGrams == nil || !amazon.EqualFloat2(*obs.GrossWeightGrams, 680.39) {
			t.Fatalf("unexpected gross weight: %v", obs.GrossWeightGrams)
		}
		if obs.LaunchDate == nil || *obs.LaunchDate != "2026-08-11" {
			t.Fatalf("unexpected launch date: %v", obs.LaunchDate)
		}
		if obs.Fulfillment == nil || *obs.Fulfillment != "FBA" {
			t.Fatalf("unexpected fulfillment: %v", obs.Fulfillment)
		}
	})

	t.Run("fetch review page returns pagination and review fields", func(t *testing.T) {
		page, err := port.FetchReviewPage(ctx, amazon.ReviewQuery{WorkspaceID: 1, Marketplace: "US", ASIN: "B0TEST1234", Page: 1})
		if err != nil {
			t.Fatalf("FetchReviewPage failed: %v", err)
		}
		if len(page.Reviews) != 1 || page.Reviews[0].ExternalID != "R1PAGE001" {
			t.Fatalf("unexpected reviews: %+v", page.Reviews)
		}
		if page.Reviews[0].Rating == nil || *page.Reviews[0].Rating != 2 {
			t.Fatalf("unexpected rating: %+v", page.Reviews[0].Rating)
		}
		if !page.HasNextPage || page.NextPage != 2 {
			t.Fatalf("expected next page 2, got hasNext=%v next=%d", page.HasNextPage, page.NextPage)
		}
	})
}

func TestBrowserScraperContract(t *testing.T) {
	scraper := NewBrowserScraperWithLoader(Config{MaxConcurrency: 2, Timeout: 5 * time.Second, Cooldown: 0}, func(_ context.Context, targetURL string) (string, error) {
		if strings.Contains(targetURL, "/product-reviews/") {
			return sampleReviewPageHTML, nil
		}
		return sampleProductHTML, nil
	})
	RunSourcePortContractTests(t, scraper)
}

type fakeSourcePort struct{}

func (f fakeSourcePort) FetchProduct(_ context.Context, q amazon.ProductQuery) (amazon.ProductObservation, error) {
	if _, err := amazon.NormalizeMarketplace(q.Marketplace); err != nil {
		return amazon.ProductObservation{}, err
	}
	title := "Wireless Noise Cancelling Headphones"
	brand := "AcmeAudio"
	price := 49.99
	pkgDim := "25.40 x 20.32 x 10.16 cm"
	netG := 283.50
	grossG := 680.39
	launch := "2026-08-11"
	fba := "FBA"
	return amazon.ProductObservation{
		ASIN: q.ASIN, Marketplace: "US", Source: "fake_api", ObservedAt: time.Now().UTC(),
		Title: &title, Brand: &brand, Price: &price, Currency: "USD",
		PackageDimensions: &pkgDim, NetWeightGrams: &netG, GrossWeightGrams: &grossG,
		LaunchDate: &launch, Fulfillment: &fba,
	}, nil
}

func (f fakeSourcePort) FetchReviewPage(_ context.Context, q amazon.ReviewQuery) (amazon.ReviewPageObservation, error) {
	if _, err := amazon.NormalizeMarketplace(q.Marketplace); err != nil {
		return amazon.ReviewPageObservation{}, err
	}
	r := 2
	v := true
	return amazon.ReviewPageObservation{
		ASIN: q.ASIN, Marketplace: "US", Page: 1, HasNextPage: true, NextPage: 2, Source: "fake_api",
		ObservedAt: time.Now().UTC(),
		Reviews: []amazon.ReviewObservation{{
			ExternalID: "R1PAGE001", Rating: &r, Title: "Ear pads too tight",
			Body: "Clamps too hard after 1 hour.", VerifiedPurchase: &v, Source: "fake_api",
		}},
	}, nil
}

func TestFakeSourcePortContract(t *testing.T) {
	RunSourcePortContractTests(t, fakeSourcePort{})
}

func TestReviewPageLoginFallbackToDetailSample(t *testing.T) {
	scraper := NewBrowserScraperWithLoader(Config{MaxConcurrency: 2, Timeout: 5 * time.Second, Cooldown: 0}, func(_ context.Context, targetURL string) (string, error) {
		if strings.Contains(targetURL, "/product-reviews/") {
			return `<html><body><form name="signIn"><input id="ap_email" /></form></body></html>`, nil
		}
		return sampleProductHTML, nil
	})
	page, err := scraper.FetchReviewPage(context.Background(), amazon.ReviewQuery{WorkspaceID: 1, Marketplace: "US", ASIN: "B0TEST1234", Page: 1})
	if err != nil {
		t.Fatalf("expected fallback to succeed, got err: %v", err)
	}
	if !page.IsDetailSample || len(page.Reviews) != 1 || page.Reviews[0].ExternalID != "R1SAMPLE001" {
		t.Fatalf("unexpected fallback page: %+v", page)
	}
}

func TestCaptchaAndIdentityMismatchErrors(t *testing.T) {
	captchaScraper := NewBrowserScraperWithLoader(Config{Cooldown: 0}, func(_ context.Context, _ string) (string, error) {
		return `<html><body><form action="/errors/validateCaptcha"></form></body></html>`, nil
	})
	_, err := captchaScraper.FetchProduct(context.Background(), amazon.ProductQuery{WorkspaceID: 1, Marketplace: "US", ASIN: "B0TEST1234"})
	if amazon.CodeOf(err) != amazon.ErrCodeCaptchaRequired {
		t.Fatalf("expected captcha error, got %v", err)
	}

	mismatchScraper := NewBrowserScraperWithLoader(Config{Cooldown: 0}, func(_ context.Context, _ string) (string, error) {
		return strings.ReplaceAll(sampleProductHTML, "B0TEST1234", "B0OTHER999"), nil
	})
	_, err = mismatchScraper.FetchProduct(context.Background(), amazon.ProductQuery{WorkspaceID: 1, Marketplace: "US", ASIN: "B0TEST1234"})
	if amazon.CodeOf(err) != amazon.ErrCodeIdentityMismatch {
		t.Fatalf("expected identity mismatch error, got %v", err)
	}
}
