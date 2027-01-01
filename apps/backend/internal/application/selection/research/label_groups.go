package application

import (
	"context"
	"regexp"
	"seller-ops/backend/internal/domain/selection/research"
	"strings"
	"time"
)

type LabelGroup struct {
	ID          uint64
	Name, Color string
	SortOrder   int32
	ASINs       []string `gorm:"-"`
}
type labelStore interface {
	LabelGroups(context.Context, uint64, string, uint64) ([]LabelGroup, []uint64, error)
	SaveLabelGroup(context.Context, uint64, string, uint64, LabelGroup, bool, string, time.Time) (uint64, error)
	Benchmark(context.Context, uint64, string, uint64, uint64, uint64, time.Time) (*uint64, string, error)
}

var labelColor = regexp.MustCompile("^#[0-9a-fA-F]{6}$")

// SaveResearchGroup 在调研根事务中保存自定义分组及其成员。
func (s *Service) SaveResearchGroup(ctx context.Context, actor Actor, meta MutationMetaInput, g LabelGroup, archive bool) (*MutationResultDTO, error) {
	g.Name = strings.TrimSpace(g.Name)
	if !archive && (g.Name == "" || len([]rune(g.Name)) > 80 || !labelColor.MatchString(g.Color)) {
		return nil, domain.InvalidArgument("请输入 1 至 80 字的名称和有效颜色")
	}
	return s.runRootMutation(ctx, actor, meta, "SaveResearchGroup", []any{g, archive}, func(st Stores, root *domain.ResearchAggregate, now time.Time) (any, any, error) {
		repo, ok := st.Research.(labelStore)
		if !ok {
			return nil, nil, domain.InvalidArgument("当前存储不支持分组")
		}
		id, err := repo.SaveLabelGroup(ctx, actor.WorkspaceID, root.Marketplace, root.ID, g, archive, actor.ActorID, now)
		return nil, map[string]any{"group_id": id, "name": g.Name, "archived": archive, "asins": g.ASINs}, err
	})
}
