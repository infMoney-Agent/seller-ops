package amazonscraper

import (
	"context"
	"strings"
	"testing"

	"seller-ops/backend/internal/domain/amazon"
)

func TestSnapshotURLMatchesDeclaredProvider(t *testing.T) {
	for _, tc := range []struct {
		name, pageURL, source string
		valid                 bool
	}{
		{"saved raw comments", "https://www.sellersprite.com/v3/review-analysis?asin=B0TEST1234", amazon.SourceNameSellerSpriteExtension, true},
		{"Amazon reviews", "https://www.amazon.com/product-reviews/B0TEST1234", amazon.SourceNameExtension, true},
		{"Amazon cannot claim SellerSprite", "https://www.amazon.com/product-reviews/B0TEST1234", amazon.SourceNameSellerSpriteExtension, false},
		{"SellerSprite cannot claim Amazon", "https://www.sellersprite.com/v3/review-analysis", amazon.SourceNameExtension, false},
		{"unknown source", "https://www.sellersprite.com/v3/review-analysis", "unknown", false},
		{"suffix spoof", "https://www.sellersprite.com.evil.example/reviews", amazon.SourceNameSellerSpriteExtension, false},
		{"prefix spoof", "https://fakesellersprite.com/reviews", amazon.SourceNameSellerSpriteExtension, false},
		{"plaintext", "http://www.sellersprite.com/reviews", amazon.SourceNameSellerSpriteExtension, false},
		{"missing URL", "", amazon.SourceNameSellerSpriteExtension, false},
		{"userinfo", "https://user@www.sellersprite.com/reviews", amazon.SourceNameSellerSpriteExtension, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateSnapshotURL(tc.pageURL, "https://www.amazon.com", tc.source)
			if tc.valid && err != nil {
				t.Fatal(err)
			}
			if !tc.valid && amazon.CodeOf(err) != amazon.ErrCodeIdentityMismatch {
				t.Fatalf("expected identity mismatch, got %v", err)
			}
		})
	}
}

func TestParseProductSnapshot_SuccessAndNoBrowserInvocation(t *testing.T) {
	calledLoader := false
	scraper := NewBrowserScraperWithLoader(Config{}, func(_ context.Context, _ string) (string, error) {
		calledLoader = true
		return "", nil
	})

	html := `<!doctype html><html><head><link rel="canonical" href="https://www.amazon.com/dp/B0TEST1234" /></head><body>
		<input id="ASIN" value="B0TEST1234" />
		<span id="productTitle">Extension Captured Widget</span>
		<a id="bylineInfo">Brand: AcmeLab</a>
		<span class="a-price"><span class="a-offscreen">$29.99</span></span>
		<span class="a-icon-alt">4.7 out of 5 stars</span>
		<span id="acrCustomerReviewText">1,234 ratings</span>
	</body></html>`

	obs, err := scraper.ParseProductSnapshot(context.Background(), amazon.ProductQuery{
		WorkspaceID: 1,
		Marketplace: "US",
		ASIN:        "B0TEST1234",
	}, amazon.HTMLSnapshot{
		HTML:         html,
		PageURL:      "https://www.amazon.com/dp/B0TEST1234",
		ClientSource: amazon.SourceNameExtension,
	})
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if calledLoader {
		t.Fatalf("expected snapshot parsing not to invoke browser loader")
	}
	if obs.Source != amazon.SourceNameExtension {
		t.Fatalf("expected source %q, got %q", amazon.SourceNameExtension, obs.Source)
	}
	if obs.Title == nil || *obs.Title != "Extension Captured Widget" {
		t.Fatalf("unexpected title: %v", obs.Title)
	}
	if obs.Price == nil || *obs.Price != 29.99 {
		t.Fatalf("unexpected price: %v", obs.Price)
	}
}

func TestParseProductSnapshot_RejectsOversizedAndInvalidDomain(t *testing.T) {
	scraper := NewBrowserScraperWithLoader(Config{}, nil)

	oversized := strings.Repeat("a", amazon.MaxExtensionHTMLBytes+1)
	_, err := scraper.ParseProductSnapshot(context.Background(), amazon.ProductQuery{
		Marketplace: "US",
		ASIN:        "B0TEST1234",
	}, amazon.HTMLSnapshot{HTML: oversized})
	if amazon.CodeOf(err) != amazon.ErrCodePayloadTooLarge {
		t.Fatalf("expected ErrCodePayloadTooLarge, got %v", err)
	}

	_, err = scraper.ParseProductSnapshot(context.Background(), amazon.ProductQuery{
		Marketplace: "US",
		ASIN:        "B0TEST1234",
	}, amazon.HTMLSnapshot{
		HTML:    "<html><body><span id=\"productTitle\">Fake</span></body></html>",
		PageURL: "https://evil.example.com/dp/B0TEST1234",
	})
	if amazon.CodeOf(err) != amazon.ErrCodeIdentityMismatch {
		t.Fatalf("expected ErrCodeIdentityMismatch for mismatched domain, got %v", err)
	}
}

func TestParseReviewPageSnapshot_SuccessAndLoginDetection(t *testing.T) {
	scraper := NewBrowserScraperWithLoader(Config{}, nil)

	reviewHTML := `<!doctype html><html><body>
		<div data-hook="review" id="R1EXT001">
			<span class="a-profile-name">Alice</span>
			<span data-hook="review-star-rating"><span class="a-icon-alt">5.0 out of 5 stars</span></span>
			<a data-hook="review-title" href="/gp/customer-reviews/R1EXT001">5.0 out of 5 stars Great quality</a>
			<span data-hook="review-date">Reviewed in the United States on January 10, 2026</span>
			<span data-hook="avp-badge">Verified Purchase</span>
			<span data-hook="review-body">Works reliably every day.</span>
			<span data-hook="helpful-vote-statement">3 people found this helpful</span>
		</div>
		<li class="a-last"><a href="?pageNumber=2">Next</a></li>
	</body></html>`

	obs, err := scraper.ParseReviewPageSnapshot(context.Background(), amazon.ReviewQuery{
		WorkspaceID: 1,
		Marketplace: "US",
		ASIN:        "B0TEST1234",
		Page:        1,
	}, amazon.HTMLSnapshot{
		HTML:         reviewHTML,
		PageURL:      "https://www.sellersprite.com/v3/review-analysis?asin=B0TEST1234",
		ClientSource: amazon.SourceNameSellerSpriteExtension,
	})
	if err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}
	if obs.Source != amazon.SourceNameSellerSpriteExtension {
		t.Fatalf("expected source %q, got %q", amazon.SourceNameSellerSpriteExtension, obs.Source)
	}
	if !obs.HasNextPage || obs.NextPage != 2 {
		t.Fatalf("expected HasNextPage=true NextPage=2, got %v %d", obs.HasNextPage, obs.NextPage)
	}
	if len(obs.Reviews) != 1 || obs.Reviews[0].Source != amazon.SourceNameSellerSpriteExtension {
		t.Fatalf("unexpected reviews: %+v", obs.Reviews)
	}

	loginHTML := `<html><body><form name="signIn"><input id="ap_email" /></form></body></html>`
	_, err = scraper.ParseReviewPageSnapshot(context.Background(), amazon.ReviewQuery{
		Marketplace: "US",
		ASIN:        "B0TEST1234",
		Page:        1,
	}, amazon.HTMLSnapshot{HTML: loginHTML, ClientSource: amazon.SourceNameSellerSpriteExtension, PageURL: "https://www.sellersprite.com/v3/review-analysis?asin=B0TEST1234"})
	if amazon.CodeOf(err) != amazon.ErrCodeLoginRequired {
		t.Fatalf("expected ErrCodeLoginRequired, got %v", err)
	}

	ssObs, err := scraper.ParseReviewPageSnapshot(context.Background(), amazon.ReviewQuery{
		WorkspaceID: 1,
		Marketplace: "US",
		ASIN:        "B0TEST1234",
		Page:        1,
	}, amazon.HTMLSnapshot{
		HTML:         reviewHTML,
		PageURL:      "https://www.sellersprite.com/v3/review-analysis?market=US&asin=B0TEST1234",
		ClientSource: amazon.SourceNameSellerSpriteExtension,
	})
	if err != nil {
		t.Fatalf("expected nil error for sellersprite review snapshot, got %v", err)
	}
	if ssObs.Source != amazon.SourceNameSellerSpriteExtension {
		t.Fatalf("expected source %q, got %q", amazon.SourceNameSellerSpriteExtension, ssObs.Source)
	}
	if len(ssObs.Reviews) != 1 || ssObs.Reviews[0].Source != amazon.SourceNameSellerSpriteExtension {
		t.Fatalf("unexpected sellersprite reviews: %+v", ssObs.Reviews)
	}
}

func TestAmazonReviewSnapshotDisabled(t *testing.T) {
	scraper := NewBrowserScraperWithLoader(Config{}, nil)
	for _, source := range []string{"", amazon.SourceNameExtension, "unknown"} {
		_, err := scraper.ParseReviewPageSnapshot(context.Background(), amazon.ReviewQuery{Marketplace: "US", ASIN: "B0TEST1234", Page: 1}, amazon.HTMLSnapshot{HTML: sampleReviewPageHTML, PageURL: "https://www.amazon.com/product-reviews/B0TEST1234", ClientSource: source})
		if amazon.CodeOf(err) != amazon.ErrCodeIdentityMismatch {
			t.Fatalf("source %q must be disabled: %v", source, err)
		}
	}
}
