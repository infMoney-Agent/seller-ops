package operations

import (
	"context"
	"time"

	domain "seller-ops/backend/internal/domain/operations"
)

// Adapter 定义电商外部商品与广告数据获取端口。
type Adapter interface {
	Product(ctx context.Context, asin string) (domain.Product, error)
	Campaigns(ctx context.Context) ([]domain.Obj, error)
}

// Model 定义大语言模型结构化补全端口。
type Model interface {
	Complete(ctx context.Context, prompt, system string, temp float64, maxTokens int) (domain.Obj, error)
}

// MonitorTarget 表示定时监控任务扫描出的用户-商品目标。
type MonitorTarget struct {
	UserID int64
	Prefix string
	ASIN   string
}

// MonitorStore 定义商品监控与快照持久化端口。
type MonitorStore interface {
	ListMonitors(ctx context.Context, prefix string) ([]domain.Obj, error)
	SaveMonitor(ctx context.Context, prefix, asin string, value domain.Obj) error
	DeleteMonitor(ctx context.Context, prefix, asin string) (bool, error)
	GetMonitor(ctx context.Context, prefix, asin string) (domain.Obj, bool, error)
	ListSnapshots(ctx context.Context, prefix, asin string, limit int) ([]domain.Obj, error)
	LatestSnapshot(ctx context.Context, prefix, asin string) (domain.Obj, bool, error)
	PushSnapshot(ctx context.Context, prefix, asin string, snapshot domain.Obj, maxKeep int64) error
	AcquireSnapshotLock(ctx context.Context, lockKey, token string, ttl time.Duration) (bool, error)
	ReleaseSnapshotLock(ctx context.Context, lockKey, token string) error
	ScanMonitorTargets(ctx context.Context) ([]MonitorTarget, error)
	Ping(ctx context.Context) error
}
