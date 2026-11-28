package screening

import (
	"context"
	"net/url"
)

type reviewCategoryNode struct {
	ID       string                `json:"id"`
	Label    string                `json:"label"`
	Name     string                `json:"name"`
	Path     []string              `json:"path"`
	Products int64                 `json:"products"`
	Pending  int64                 `json:"pending"`
	Children []*reviewCategoryNode `json:"children"`
}

func (s *service) reviewCategoriesUsecase(ctx context.Context, a identity, params url.Values) (any, error) {
	return s.gormReviewCategoriesUsecase(ctx, a, params)
}

// Keep ancestor totals intact while removing completed branches from the review queue.
func pendingReviewCategories(nodes []*reviewCategoryNode) []*reviewCategoryNode {
	pending := make([]*reviewCategoryNode, 0, len(nodes))
	for _, node := range nodes {
		if node.Pending == 0 {
			continue
		}
		node.Children = pendingReviewCategories(node.Children)
		pending = append(pending, node)
	}
	return pending
}
