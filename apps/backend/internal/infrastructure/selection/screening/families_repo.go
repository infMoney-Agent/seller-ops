package infrastructure

import (
	"context"
	"seller-ops/backend/internal/model"
	"seller-ops/backend/internal/storage/gormrepo"
	"strconv"
)

// gormAttachFamilies 通过 GORM 关联父子体家族。
func (s *service) gormAttachFamilies(ctx context.Context, ws uint64, items []Object, includeDetails bool) error {
	parents := []string{}
	seen := map[string]bool{}
	for _, it := range items {
		p := str(it["parent_asin"])
		if p != "" && !seen[p] {
			seen[p] = true
			parents = append(parents, p)
		}
	}
	byParent := map[string][]model.ScreeningItem{}
	if len(parents) > 0 {
		var members []model.ScreeningItem
		query := s.gormStore.DB().WithContext(ctx).Scopes(gormrepo.ScreeningJoinedFrom(ws))
		if includeDetails {
			query = query.Select(gormrepo.ScreeningSlimSelectColumns)
		} else {
			query = query.Select("products.id, products.parent_asin")
		}
		if err := query.Where("products.parent_asin IN ?", parents).Order("products.latest_sales DESC").Order("products.id").Find(&members).Error; err != nil {
			return err
		}
		for _, m := range members {
			byParent[m.ParentASIN] = append(byParent[m.ParentASIN], m)
		}
	}
	for _, it := range items {
		members := byParent[str(it["parent_asin"])]
		ids := []string{}
		family := []Object{}
		for _, m := range members {
			ids = append(ids, strconv.FormatUint(m.ID, 10))
			if includeDetails && len(family) < 50 {
				family = append(family, slimListProductObject(gormItemToObject(gormrepo.ScreeningItemWithDetails{Item: m})))
			}
		}
		if len(ids) == 0 {
			ids = []string{str(it["id"])}
		}
		it["family_count"] = len(ids)
		it["family_member_ids"] = ids
		if includeDetails {
			it["family_items"] = family
		}
	}
	return nil
}
