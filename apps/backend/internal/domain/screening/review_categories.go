package domain

type ReviewCategoryNode struct {
	ID       string                `json:"id"`
	Label    string                `json:"label"`
	Name     string                `json:"name"`
	Path     []string              `json:"path"`
	Products int64                 `json:"products"`
	Pending  int64                 `json:"pending"`
	Children []*ReviewCategoryNode `json:"children"`
}

// PendingReviewCategories keeps ancestor totals intact while removing completed branches from the review queue.
// PendingReviewCategories 执行领域计算与规则：待处理复核/评论类目树。
func PendingReviewCategories(nodes []*ReviewCategoryNode) []*ReviewCategoryNode {
	pending := make([]*ReviewCategoryNode, 0, len(nodes))
	for _, node := range nodes {
		if node.Pending == 0 {
			continue
		}
		node.Children = PendingReviewCategories(node.Children)
		pending = append(pending, node)
	}
	return pending
}
