package screening

import (
	"context"
	"net/url"
)

func (s *service) productsUsecase(ctx context.Context, a identity, params url.Values, groupKey string) (any, error) {
	return s.gormProductsUsecase(ctx, a, params)
}

func (s *service) summaryUsecase(ctx context.Context, a identity, params url.Values) (any, error) {
	return s.gormSummaryUsecase(ctx, a, params)
}
