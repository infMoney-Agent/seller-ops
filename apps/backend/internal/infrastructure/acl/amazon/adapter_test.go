package amazonacl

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

func TestSnapshotAdapterRejectsServerSideScrape(t *testing.T) {
	adapter := NewSnapshotAdapter()
	ctx := context.Background()

	if _, err := adapter.FetchProduct(ctx, amazon.ProductQuery{WorkspaceID: 1, Marketplace: "US", ASIN: "B0TEST1234"}); amazon.CodeOf(err) != amazon.ErrCodeProviderUnavailable {
		t.Fatalf("expected ErrCodeProviderUnavailable for FetchProduct, got %v", err)
	}
	if _, err := adapter.FetchReviewPage(ctx, amazon.ReviewQuery{WorkspaceID: 1, Marketplace: "US", ASIN: "B0TEST1234", Page: 1}); amazon.CodeOf(err) != amazon.ErrCodeProviderUnavailable {
		t.Fatalf("expected ErrCodeProviderUnavailable for FetchReviewPage, got %v", err)
	}
}

func TestSnapshotAdapterParseProductAndReviews(t *testing.T) {
	adapter := NewSnapshotAdapter()
	adapter.now = func() time.Time { return time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC) }
	ctx := context.Background()

	t.Run("unsupported marketplace rejected", func(t *testing.T) {
		_, err := adapter.ParseProductSnapshot(ctx, amazon.ProductQuery{WorkspaceID: 1, Marketplace: "DE", ASIN: "B0TEST1234"}, amazon.HTMLSnapshot{
			HTML:    sampleProductHTML,
			PageURL: "https://www.amazon.de/dp/B0TEST1234",
		})
		if amazon.CodeOf(err) != amazon.ErrCodeUnsupportedMarketplace {
			t.Fatalf("expected ErrCodeUnsupportedMarketplace, got %v", err)
		}
	})

	t.Run("normalizes product snapshot fields", func(t *testing.T) {
		obs, err := adapter.ParseProductSnapshot(ctx, amazon.ProductQuery{WorkspaceID: 1, Marketplace: "US", ASIN: "B0TEST1234"}, amazon.HTMLSnapshot{
			HTML:         sampleProductHTML,
			PageURL:      "https://www.amazon.com/dp/B0TEST1234",
			ClientSource: amazon.SourceNameExtension,
		})
		if err != nil {
			t.Fatalf("ParseProductSnapshot failed: %v", err)
		}
		if obs.Source != amazon.SourceNameExtension {
			t.Fatalf("expected source %s, got %s", amazon.SourceNameExtension, obs.Source)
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
		if len(obs.DetailPageReviews) != 0 {
			t.Fatalf("expected detail-page reviews to be disabled, got %d", len(obs.DetailPageReviews))
		}
	})

	t.Run("rejects disabled amazon extension review snapshot", func(t *testing.T) {
		_, err := adapter.ParseReviewPageSnapshot(ctx, amazon.ReviewQuery{WorkspaceID: 1, Marketplace: "US", ASIN: "B0TEST1234", Page: 1}, amazon.HTMLSnapshot{
			HTML:         sampleReviewPageHTML,
			PageURL:      "https://www.amazon.com/product-reviews/B0TEST1234?pageNumber=1",
			ClientSource: amazon.SourceNameExtension,
		})
		if amazon.CodeOf(err) != amazon.ErrCodeIdentityMismatch {
			t.Fatalf("expected ErrCodeIdentityMismatch for disabled amazon review snapshot, got %v", err)
		}
	})

	t.Run("rejects mismatched domain and oversized payload", func(t *testing.T) {
		_, err := adapter.ParseProductSnapshot(ctx, amazon.ProductQuery{WorkspaceID: 1, Marketplace: "US", ASIN: "B0TEST1234"}, amazon.HTMLSnapshot{
			HTML:    sampleProductHTML,
			PageURL: "https://evil.example.com/dp/B0TEST1234",
		})
		if amazon.CodeOf(err) != amazon.ErrCodeIdentityMismatch {
			t.Fatalf("expected ErrCodeIdentityMismatch, got %v", err)
		}

		oversized := strings.Repeat("a", amazon.MaxExtensionHTMLBytes+1)
		_, err = adapter.ParseProductSnapshot(ctx, amazon.ProductQuery{WorkspaceID: 1, Marketplace: "US", ASIN: "B0TEST1234"}, amazon.HTMLSnapshot{
			HTML:    oversized,
			PageURL: "https://www.amazon.com/dp/B0TEST1234",
		})
		if amazon.CodeOf(err) != amazon.ErrCodePayloadTooLarge {
			t.Fatalf("expected ErrCodePayloadTooLarge, got %v", err)
		}
	})

	t.Run("accepts sellersprite extension review snapshot only from https sellersprite.com", func(t *testing.T) {
		page, err := adapter.ParseReviewPageSnapshot(ctx, amazon.ReviewQuery{WorkspaceID: 1, Marketplace: "US", ASIN: "B0TEST1234", Page: 1}, amazon.HTMLSnapshot{
			HTML:         sampleReviewPageHTML,
			PageURL:      "https://www.sellersprite.com/v3/competitor-lookup",
			ClientSource: amazon.SourceNameSellerSpriteExtension,
		})
		if err != nil {
			t.Fatalf("ParseReviewPageSnapshot sellersprite failed: %v", err)
		}
		if page.Source != amazon.SourceNameSellerSpriteExtension {
			t.Fatalf("expected source %s, got %s", amazon.SourceNameSellerSpriteExtension, page.Source)
		}

		_, err = adapter.ParseReviewPageSnapshot(ctx, amazon.ReviewQuery{WorkspaceID: 1, Marketplace: "US", ASIN: "B0TEST1234", Page: 1}, amazon.HTMLSnapshot{
			HTML:         sampleReviewPageHTML,
			PageURL:      "http://www.sellersprite.com/v3/competitor-lookup",
			ClientSource: amazon.SourceNameSellerSpriteExtension,
		})
		if amazon.CodeOf(err) != amazon.ErrCodeIdentityMismatch {
			t.Fatalf("expected ErrCodeIdentityMismatch for http sellersprite url, got %v", err)
		}
	})

	t.Run("extracts main image from data-old-hires and data-a-dynamic-image fallbacks", func(t *testing.T) {
		htmlWithOldHires := `<html><head><link rel="canonical" href="https://www.amazon.com/dp/B0TEST1234" /></head><body>
			<span id="productTitle">Test Product</span>
			<img id="landingImage" src="data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7" data-old-hires="https://m.media-amazon.com/images/I/hires.jpg" />
		</body></html>`
		obs, err := adapter.ParseProductSnapshot(ctx, amazon.ProductQuery{WorkspaceID: 1, Marketplace: "US", ASIN: "B0TEST1234"}, amazon.HTMLSnapshot{
			HTML:    htmlWithOldHires,
			PageURL: "https://www.amazon.com/dp/B0TEST1234",
		})
		if err != nil {
			t.Fatalf("ParseProductSnapshot old-hires failed: %v", err)
		}
		if obs.ImageURL == nil || *obs.ImageURL != "https://m.media-amazon.com/images/I/hires.jpg" {
			t.Fatalf("expected hires image url, got %v", obs.ImageURL)
		}

		htmlWithDynamic := `<html><head><link rel="canonical" href="https://www.amazon.com/dp/B0TEST1234" /></head><body>
			<span id="productTitle">Test Product</span>
			<img id="landingImage" src="data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7" data-a-dynamic-image='{"https://m.media-amazon.com/images/I/small.jpg":[300,300],"https://m.media-amazon.com/images/I/large.jpg":[1000,1000]}' />
		</body></html>`
		obs2, err := adapter.ParseProductSnapshot(ctx, amazon.ProductQuery{WorkspaceID: 1, Marketplace: "US", ASIN: "B0TEST1234"}, amazon.HTMLSnapshot{
			HTML:    htmlWithDynamic,
			PageURL: "https://www.amazon.com/dp/B0TEST1234",
		})
		if err != nil {
			t.Fatalf("ParseProductSnapshot dynamic image failed: %v", err)
		}
		if obs2.ImageURL == nil || *obs2.ImageURL != "https://m.media-amazon.com/images/I/large.jpg" {
			t.Fatalf("expected largest dynamic image url, got %v", obs2.ImageURL)
		}
	})

	t.Run("extracts launch date from extended containers and localized formats", func(t *testing.T) {
		cases := []struct {
			name string
			body string
			want string
		}{
			{
				name: "db_sections abbreviated month with period",
				body: `<div id="productDetails_db_sections"><table><tr><th>Date First Available</th><td>Sept. 5, 2026</td></tr></table></div>`,
				want: "2026-09-05",
			},
			{
				name: "prodDetails two-td row",
				body: `<div id="prodDetails"><table><tr><td>Date First Available</td><td>Oct. 18, 2026</td></tr></table></div>`,
				want: "2026-10-18",
			},
			{
				name: "detailBullets Chinese label and full-width colon",
				body: `<div id="detailBullets_feature_div"><ul><li><span>上架日期 &rlm; ： &lrm; 2026年11月8日</span></li></ul></div>`,
				want: "2026-11-08",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				doc := `<html><head><link rel="canonical" href="https://www.amazon.com/dp/B0TEST1234" /></head><body><span id="productTitle">Test Product</span>` + tc.body + `</body></html>`
				obs, err := adapter.ParseProductSnapshot(ctx, amazon.ProductQuery{WorkspaceID: 1, Marketplace: "US", ASIN: "B0TEST1234"}, amazon.HTMLSnapshot{
					HTML:    doc,
					PageURL: "https://www.amazon.com/dp/B0TEST1234",
				})
				if err != nil {
					t.Fatalf("ParseProductSnapshot failed: %v", err)
				}
				if obs.LaunchDate == nil || *obs.LaunchDate != tc.want {
					t.Fatalf("expected launch date %s, got %v", tc.want, obs.LaunchDate)
				}
			})
		}
	})

	t.Run("extracts seller region and name from injected meta or Amazon retail buybox", func(t *testing.T) {
		docWithMeta := `<html><head>
			<meta name="sellerops-seller-region" content="hk">
			<meta name="sellerops-seller-name" content="HK Pet Supplies Ltd">
			<link rel="canonical" href="https://www.amazon.com/dp/B0TEST1234" />
		</head><body><span id="productTitle">Dog Toy Ball</span></body></html>`
		obs, err := adapter.ParseProductSnapshot(ctx, amazon.ProductQuery{WorkspaceID: 1, Marketplace: "US", ASIN: "B0TEST1234"}, amazon.HTMLSnapshot{
			HTML:    docWithMeta,
			PageURL: "https://www.amazon.com/dp/B0TEST1234",
		})
		if err != nil {
			t.Fatalf("ParseProductSnapshot with meta failed: %v", err)
		}
		if obs.SellerRegion == nil || *obs.SellerRegion != "HK" {
			t.Fatalf("expected SellerRegion HK, got %v", obs.SellerRegion)
		}
		if obs.SellerName == nil || *obs.SellerName != "HK Pet Supplies Ltd" {
			t.Fatalf("expected SellerName HK Pet Supplies Ltd, got %v", obs.SellerName)
		}

		docAmazonDirect := `<html><head><link rel="canonical" href="https://www.amazon.com/dp/B0TEST1234" /></head><body>
			<span id="productTitle">Dog Toy Ball</span>
			<div id="tabular-buybox">Ships from Amazon.com Sold by Amazon.com</div>
		</body></html>`
		obs2, err := adapter.ParseProductSnapshot(ctx, amazon.ProductQuery{WorkspaceID: 1, Marketplace: "US", ASIN: "B0TEST1234"}, amazon.HTMLSnapshot{
			HTML:    docAmazonDirect,
			PageURL: "https://www.amazon.com/dp/B0TEST1234",
		})
		if err != nil {
			t.Fatalf("ParseProductSnapshot amazon direct failed: %v", err)
		}
		if obs2.SellerRegion == nil || *obs2.SellerRegion != "US" {
			t.Fatalf("expected Amazon retail SellerRegion US, got %v", obs2.SellerRegion)
		}
	})
}
