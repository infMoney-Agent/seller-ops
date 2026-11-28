package screening

import (
	"context"
	"math/big"
	"sort"
)

func newRat(s string) (*big.Rat, bool) { return new(big.Rat).SetString(s) }

func (s *service) editImport(ctx context.Context, a identity, id string, b Object, commit bool) (any, error) {
	return s.gormEditImport(ctx, a, id, b, commit)
}

func sortedHeaders(headers map[string]bool) []string {
	result := make([]string, 0, len(headers))
	for header := range headers {
		result = append(result, header)
	}
	sort.Strings(result)
	return result
}
