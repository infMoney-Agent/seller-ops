package application

import (
	"slices"
	"strings"
	"testing"

	"seller-ops/backend/internal/domain/selection/research"
)

func TestExtractSearchASINs(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want []string
	}{
		{
			name: "numbered Chinese list with dunhao",
			raw:  "4、B0XXKCK326 5、B0DK212N75 6、B0B96BHXBM",
			want: []string{"B0B96BHXBM", "B0DK212N75", "B0XXKCK326"},
		},
		{
			name: "mixed delimiters and lowercase",
			raw:  "b0dk212n75, B0B96BHXBM；B0TEST0001\nB0TEST0002/B0TEST0003",
			want: []string{"B0B96BHXBM", "B0DK212N75", "B0TEST0001", "B0TEST0002", "B0TEST0003"},
		},
		{
			name: "single ASIN with numbering prefix",
			raw:  "1. B0DK212N75",
			want: []string{"B0DK212N75"},
		},
		{
			name: "concatenated B0 ASINs without separators",
			raw:  "B0DK212N75B0B96BHXBM",
			want: []string{"B0B96BHXBM", "B0DK212N75"},
		},
		{
			name: "ten-letter English title words are not treated as ASINs",
			raw:  "Waterproof Compatible Adjustable",
			want: nil,
		},
		{
			name: "short partial keyword",
			raw:  "B0DK",
			want: nil,
		},
		{
			name: "amazon dp URLs",
			raw:  "https://www.amazon.com/dp/B0DK212N75 https://www.amazon.com/dp/B0B96BHXBM",
			want: []string{"B0B96BHXBM", "B0DK212N75"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotMap := extractSearchASINs(tc.raw)
			var got []string
			for k := range gotMap {
				got = append(got, k)
			}
			slices.Sort(got)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("extractSearchASINs(%q) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestMatchesResearchKeywordMultiASIN(t *testing.T) {
	strPtr := func(s string) *string { return &s }
	products := map[string]ProductFact{
		"B0DK212N75": {ASIN: "B0DK212N75", Title: strPtr("Waterproof Travel Pouch")},
		"B0B96BHXBM": {ASIN: "B0B96BHXBM", Title: strPtr("Silicone Brush Set")},
		"B0GROUP001": {ASIN: "B0GROUP001", Title: strPtr("Primary Group Item")},
		"B0GROUP002": {ASIN: "B0GROUP002", Title: strPtr("Secondary Group Item")},
		"B0OTHER999": {ASIN: "B0OTHER999", Title: strPtr("Unrelated Mug")},
	}

	recStandalone := domain.ResearchAggregate{ID: 1, TargetASIN: "B0DK212N75"}
	recOther := domain.ResearchAggregate{ID: 2, TargetASIN: "B0OTHER999"}
	recGrouped := domain.ResearchAggregate{
		ID:         3,
		TargetASIN: "B0GROUP001",
		Group: &domain.ResearchGroup{
			Name: "Brush Family",
			Members: []domain.GroupMember{
				{ID: 3, ASIN: "B0GROUP001"},
				{ID: 4, ASIN: "B0GROUP002"},
			},
		},
	}

	raw := "5、B0DK212N75 6、B0GROUP002"
	kwQuery := strings.ToLower(strings.TrimSpace(raw))
	asinSet := extractSearchASINs(raw)

	if !matchesResearchKeyword(recStandalone, products[recStandalone.TargetASIN], products, kwQuery, asinSet) {
		t.Fatalf("expected standalone target ASIN B0DK212N75 to match")
	}
	if !matchesResearchKeyword(recGrouped, products[recGrouped.TargetASIN], products, kwQuery, asinSet) {
		t.Fatalf("expected merged group to match secondary member ASIN B0GROUP002")
	}
	if matchesResearchKeyword(recOther, products[recOther.TargetASIN], products, kwQuery, asinSet) {
		t.Fatalf("did not expect unrelated ASIN B0OTHER999 to match")
	}

	// Title search with 10-letter English word must still work normally.
	titleRaw := "Waterproof"
	titleQuery := strings.ToLower(titleRaw)
	titleSet := extractSearchASINs(titleRaw)
	if !matchesResearchKeyword(recStandalone, products[recStandalone.TargetASIN], products, titleQuery, titleSet) {
		t.Fatalf("expected 10-letter title word Waterproof to match product title")
	}
	if matchesResearchKeyword(recOther, products[recOther.TargetASIN], products, titleQuery, titleSet) {
		t.Fatalf("did not expect Waterproof to match Unrelated Mug")
	}
}
