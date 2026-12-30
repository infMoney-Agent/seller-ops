package operations

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	app "seller-ops/backend/internal/application/operations"
	domain "seller-ops/backend/internal/domain/operations"
)

// RedisMonitorStore 基于 Redis 实现电商商品监控与快照持久化端口。
type RedisMonitorStore struct {
	client *redis.Client
}

// NewRedisMonitorStore 创建 Redis 监控仓储。
func NewRedisMonitorStore(client *redis.Client) *RedisMonitorStore {
	return &RedisMonitorStore{client: client}
}

// Ping 检查 Redis 连通性。
func (r *RedisMonitorStore) Ping(ctx context.Context) error {
	return r.client.Ping(ctx).Err()
}

// BindLegacyWorkspace 仅在发现本人旧配置时绑定首次访问的公司，避免转入另一家公司后继续读取。
func (r *RedisMonitorStore) BindLegacyWorkspace(ctx context.Context, personal, workspace string) (bool, error) {
	key := personal + ":legacy-workspace"
	ok, err := r.client.SetNX(ctx, key, workspace, 0).Result()
	if err != nil || ok {
		return ok, err
	}
	value, err := r.client.Get(ctx, key).Result()
	return value == workspace, err
}

// ListMonitors 扫描并读取指定前缀下的全部商品监控配置。
func (r *RedisMonitorStore) ListMonitors(ctx context.Context, prefix string) ([]domain.Obj, error) {
	keys := make([]string, 0)
	iter := r.client.Scan(ctx, 0, prefix+":monitor:*", 100).Iterator()
	for iter.Next(ctx) {
		keys = append(keys, iter.Val())
	}
	if err := iter.Err(); err != nil {
		return nil, err
	}
	out := make([]domain.Obj, 0, len(keys))
	const batchSize = 200
	for start := 0; start < len(keys); start += batchSize {
		end := start + batchSize
		if end > len(keys) {
			end = len(keys)
		}
		vals, err := r.client.MGet(ctx, keys[start:end]...).Result()
		if err != nil {
			return nil, err
		}
		for _, raw := range vals {
			if raw == nil {
				continue
			}
			var rawBytes []byte
			switch val := raw.(type) {
			case string:
				rawBytes = []byte(val)
			case []byte:
				rawBytes = val
			default:
				continue
			}
			var v domain.Obj
			if err = json.Unmarshal(rawBytes, &v); err != nil {
				return nil, err
			}
			out = append(out, v)
		}
	}
	return out, nil
}

// SaveMonitor 保存商品监控配置。
func (r *RedisMonitorStore) SaveMonitor(ctx context.Context, prefix, asin string, value domain.Obj) error {
	return r.client.Set(ctx, prefix+":monitor:"+asin, domain.JSONBytes(value), 0).Err()
}

// DeleteMonitor 删除商品监控配置及其关联历史快照，避免重新监控时被旧快照污染。
func (r *RedisMonitorStore) DeleteMonitor(ctx context.Context, prefix, asin string) (bool, error) {
	// 原子删除配置和历史，避免第二次删除失败后留下旧快照。
	n, err := r.client.Eval(ctx, `if redis.call("DEL", KEYS[1]) == 0 then return 0 end
        redis.call("DEL", KEYS[2])
        return 1`, []string{prefix + ":monitor:" + asin, prefix + ":snapshots:" + asin}).Int()
	return n > 0, err
}

// GetMonitor 读取单个商品监控配置。
func (r *RedisMonitorStore) GetMonitor(ctx context.Context, prefix, asin string) (domain.Obj, bool, error) {
	raw, err := r.client.Get(ctx, prefix+":monitor:"+asin).Bytes()
	if err == redis.Nil {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var v domain.Obj
	if err = json.Unmarshal(raw, &v); err != nil {
		return nil, false, err
	}
	return v, true, nil
}

// ListSnapshots 按最新优先顺序查询商品历史快照。
func (r *RedisMonitorStore) ListSnapshots(ctx context.Context, prefix, asin string, limit int) ([]domain.Obj, error) {
	rows, err := r.client.LRange(ctx, prefix+":snapshots:"+asin, 0, int64(limit-1)).Result()
	if err != nil {
		return nil, err
	}
	out := make([]domain.Obj, 0, len(rows))
	for _, raw := range rows {
		var v domain.Obj
		if err = json.Unmarshal([]byte(raw), &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// LatestSnapshot 获取最近一条商品快照。
func (r *RedisMonitorStore) LatestSnapshot(ctx context.Context, prefix, asin string) (domain.Obj, bool, error) {
	last, err := r.client.LIndex(ctx, prefix+":snapshots:"+asin, 0).Bytes()
	if err == redis.Nil {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var v domain.Obj
	if err = json.Unmarshal(last, &v); err != nil {
		return nil, false, err
	}
	return v, true, nil
}

// PushSnapshot 将最新快照写入列表头部并按上限裁剪。
func (r *RedisMonitorStore) PushSnapshot(ctx context.Context, prefix, asin string, snapshot domain.Obj, maxKeep int64) error {
	_, err := r.client.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
		pipe.LPush(ctx, prefix+":snapshots:"+asin, domain.JSONBytes(snapshot))
		pipe.LTrim(ctx, prefix+":snapshots:"+asin, 0, maxKeep-1)
		return nil
	})
	return err
}

// AcquireSnapshotLock 获取单商品采集分布式锁。
func (r *RedisMonitorStore) AcquireSnapshotLock(ctx context.Context, lockKey, token string, ttl time.Duration) (bool, error) {
	return r.client.SetNX(ctx, lockKey, token, ttl).Result()
}

// ReleaseSnapshotLock 校验令牌后原子释放采集分布式锁。
func (r *RedisMonitorStore) ReleaseSnapshotLock(ctx context.Context, lockKey, token string) error {
	return r.client.Eval(
		ctx,
		"if redis.call('get',KEYS[1])==ARGV[1] then return redis.call('del',KEYS[1]) end return 0",
		[]string{lockKey},
		token,
	).Err()
}

// ScanMonitorTargets 扫描所有待巡检的工作区监控目标。
func (r *RedisMonitorStore) ScanMonitorTargets(ctx context.Context) ([]app.MonitorTarget, error) {
	targets := []app.MonitorTarget{}
	iter := r.client.Scan(ctx, 0, "seller:ws:*:monitor:*", 100).Iterator()
	for iter.Next(ctx) {
		parts := strings.Split(iter.Val(), ":")
		if len(parts) != 5 || parts[0] != "seller" || parts[1] != "ws" || parts[3] != "monitor" {
			continue
		}
		workspaceID, err := strconv.ParseInt(parts[2], 10, 64)
		if err != nil {
			continue
		}
		if !domain.IsValidASIN(parts[4]) {
			continue
		}
		targets = append(targets, app.MonitorTarget{
			UserID: workspaceID,
			Prefix: strings.Join(parts[:3], ":"),
			ASIN:   parts[4],
		})
	}
	if err := iter.Err(); err != nil {
		return targets, err
	}
	return targets, nil
}
