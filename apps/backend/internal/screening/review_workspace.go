package screening

import (
	"context"
	"net/url"
	"strconv"
)

func workspacePage(raw string) (int, error) {
	if raw == "" {
		return 1, nil
	}
	n, e := strconv.Atoi(raw)
	if e != nil || n < 1 || n > 100000 {
		return 0, invalid("分页参数无效")
	}
	return n, nil
}

func (s *service) reviewWorkspaceUsecase(ctx context.Context, a identity, params url.Values) (any, error) {
	return s.gormReviewWorkspaceUsecase(ctx, a, params)
}
