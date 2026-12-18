package research_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	application "seller-ops/backend/internal/application/selection/research"
	"seller-ops/backend/internal/db"
	domain "seller-ops/backend/internal/domain/selection/research"
	infrastructure "seller-ops/backend/internal/infrastructure/selection/research"
	"seller-ops/backend/internal/model"
	"seller-ops/backend/internal/storage/gormrepo"
)

func openPublicIDTestEnv(t *testing.T) (context.Context, *gormrepo.Store, *infrastructure.GORMUnitOfWork, *application.Service, application.Actor) {
	t.Helper()
	ctx := context.Background()
	cfg, err := db.LoadConfigWithOptions(db.EnvTest, "")
	if err != nil {
		t.Fatalf("load mysql test config: %v", err)
	}
	gdb, err := db.OpenMySQL(ctx, cfg)
	if err != nil {
		t.Fatalf("open mysql: %v", err)
	}
	t.Cleanup(func() { _ = db.CloseMySQL(gdb) })
	if _, err := db.Migrate(ctx, gdb, db.MigrateOptions{AppEnv: db.EnvTest, Mode: db.MigrateModeApply}); err != nil {
		t.Fatalf("migrate 17 target tables: %v", err)
	}
	store := gormrepo.NewStore(gdb)
	ws := &model.Workspace{
		Code:      fmt.Sprintf("ws-pubid-%d", time.Now().UnixNano()),
		Name:      "PublicID Test WS",
		CreatedBy: "test",
	}
	if err := store.Workspaces().UpsertWorkspace(ctx, ws); err != nil {
		t.Fatalf("upsert ws: %v", err)
	}
	t.Cleanup(func() {
		for _, m := range []any{
			&model.ProductEvaluationLog{},
			&model.ProductEvaluationReview{},
			&model.ProductEvaluationKeyword{},
			&model.ProductEvaluationCompetitor{},
			&model.ProfitCalculation{},
			&model.ProductMonthlyMetric{},
			&model.ProductEvaluation{},
			&model.Product{},
			&model.ImportRecord{},
			&model.ImportTask{},
		} {
			_ = gdb.Unscoped().Where("workspace_id = ?", ws.ID).Delete(m).Error
		}
		_ = gdb.Unscoped().Where("id = ?", ws.ID).Delete(&model.Workspace{}).Error
	})
	uow := infrastructure.NewGORMUnitOfWork(gdb)
	svc := application.NewService(uow, application.RealClock{})
	actor := application.Actor{WorkspaceID: ws.ID, UserID: 1, ActorID: "user-1", DisplayName: "PubID", Role: "owner"}
	return ctx, store, uow, svc, actor
}

// TestR4PublicIDDeleteHighestAndEmptyNoReuse 验证硬删除最高成本方案 ID 及删空全部方案后，
// 新建成本方案绝不复用已删除的公开 ID 或重回 1。
func TestR4PublicIDDeleteHighestAndEmptyNoReuse(t *testing.T) {
	ctx, _, _, svc, actor := openPublicIDTestEnv(t)
	res, err := svc.EnsureResearch(ctx, actor, "US", "B0PUBDEL01")
	if err != nil {
		t.Fatalf("ensure research: %v", err)
	}
	ver := res.Version
	opSeq := 0
	makePlan := func(name string) application.CostPlanDTO {
		t.Helper()
		opSeq++
		out, err := svc.SaveCostPlan(ctx, actor, application.SaveCostPlanInput{
			Meta:  application.MutationMetaInput{Marketplace: "US", ResearchID: res.ID, OperationID: fmt.Sprintf("op-del-save-%d", opSeq), ExpectedVersion: ver},
			Input: domain.CostPlanInput{Name: name, IsActive: false, SellPriceUSD: 25.0, PurchaseCostCNY: 20, ExchangeRate: 7.2},
		})
		if err != nil {
			t.Fatalf("save plan %s: %v", name, err)
		}
		ver = out.Result.Version
		return out.Plan
	}
	delPlan := func(planID uint64) {
		t.Helper()
		opSeq++
		mut, err := svc.DeleteCostPlan(ctx, actor, application.DeleteCostPlanInput{
			Meta:   application.MutationMetaInput{Marketplace: "US", ResearchID: res.ID, OperationID: fmt.Sprintf("op-del-rm-%d", opSeq), ExpectedVersion: ver},
			PlanID: planID,
		})
		if err != nil {
			t.Fatalf("delete plan %d: %v", planID, err)
		}
		ver = mut.Version
	}

	p1 := makePlan("P1")
	p2 := makePlan("P2")
	p3 := makePlan("P3")
	if !(p1.ID < p2.ID && p2.ID < p3.ID) {
		t.Fatalf("expected strictly increasing plan IDs, got %d, %d, %d", p1.ID, p2.ID, p3.ID)
	}

	// 1. 删除最高 planID (p3)，再新建不得复用 p3.ID
	delPlan(p3.ID)
	p4 := makePlan("P4")
	if p4.ID <= p3.ID {
		t.Fatalf("reused deleted highest planID: deleted=%d new=%d", p3.ID, p4.ID)
	}

	// 2. 删除全部方案（使该调研下成本方案为空），再新建不得重回 1 或复用任何历史 ID
	delPlan(p1.ID)
	delPlan(p2.ID)
	delPlan(p4.ID)
	p5 := makePlan("P5")
	if p5.ID <= p4.ID {
		t.Fatalf("reused ID after emptying cost plans: prevMax=%d new=%d", p4.ID, p5.ID)
	}
}

// TestR4PublicIDRollbackAndRetry 验证事务回滚时高水位原子回滚、不泄漏半成品，重试提交后正常分配。
func TestR4PublicIDRollbackAndRetry(t *testing.T) {
	ctx, _, uow, svc, actor := openPublicIDTestEnv(t)
	res, err := svc.EnsureResearch(ctx, actor, "US", "B0PUBRBK01")
	if err != nil {
		t.Fatalf("ensure research: %v", err)
	}
	sentinel := errors.New("forced rollback")
	var rolledBackID uint64
	err = uow.Within(ctx, func(st application.Stores) error {
		now := time.Now().UTC()
		dto := &application.CostPlanDTO{
			SortOrder: 1,
			Input:     domain.CostPlanInput{Name: "RB", IsActive: false, SellPriceUSD: 20},
			CreatedAt: now, UpdatedAt: now,
		}
		if err := st.Research.SaveCostPlan(ctx, actor.WorkspaceID, "US", res.ID, dto); err != nil {
			return err
		}
		rolledBackID = dto.ID
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel rollback error, got %v", err)
	}
	// 回滚后表中不得残留半成品
	var plans []application.CostPlanDTO
	if err := uow.WithinReadOnly(ctx, func(st application.ReadStores) error {
		var e error
		plans, e = st.Research.ListCostPlans(ctx, actor.WorkspaceID, "US", res.ID)
		return e
	}); err != nil || len(plans) != 0 {
		t.Fatalf("leaked cost plan after rollback: err=%v plans=%+v", err, plans)
	}
	// 重试提交应干净拿到同一水位并持久化
	out, err := svc.SaveCostPlan(ctx, actor, application.SaveCostPlanInput{
		Meta:  application.MutationMetaInput{Marketplace: "US", ResearchID: res.ID, OperationID: "op-rbk-retry-1", ExpectedVersion: res.Version},
		Input: domain.CostPlanInput{Name: "RetryOK", IsActive: true, SellPriceUSD: 20, PurchaseCostCNY: 15, ExchangeRate: 7.2},
	})
	if err != nil {
		t.Fatalf("retry after rollback failed: %v", err)
	}
	if out.Plan.ID != rolledBackID {
		t.Fatalf("expected clean retry ID %d after rollback, got %d", rolledBackID, out.Plan.ID)
	}
}

// TestR4PublicIDConcurrencyEmptyAndNonEmpty 验证空表与非空表下 16 并发协程分配公开 ID 的唯一性与零冲突。
func TestR4PublicIDConcurrencyEmptyAndNonEmpty(t *testing.T) {
	ctx, store, uow, svc, actor := openPublicIDTestEnv(t)
	gdb := store.DB()

	runWave := func(label string, wave int) uint64 {
		t.Helper()
		const workers = 16
		var wg sync.WaitGroup
		ids := make([]uint64, workers)
		errs := make([]error, workers)
		for i := 0; i < workers; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				asin := fmt.Sprintf("B0C%d%06d", wave, idx+1)
				created, err := svc.EnsureResearch(ctx, actor, "US", asin)
				if err != nil {
					errs[idx] = err
					return
				}
				ids[idx] = created.ID
			}(i)
		}
		wg.Wait()
		seen := map[uint64]bool{}
		var maxID uint64
		for i := 0; i < workers; i++ {
			if errs[i] != nil {
				t.Fatalf("[%s] worker %d failed: %v", label, i, errs[i])
			}
			if ids[i] == 0 || seen[ids[i]] {
				t.Fatalf("[%s] duplicate or zero research_public_id: %d (all=%v)", label, ids[i], ids)
			}
			seen[ids[i]] = true
			if ids[i] > maxID {
				maxID = ids[i]
			}
		}
		return maxID
	}

	// Wave 1: 清理序列行模拟冷启动/空序列高并发
	_ = gdb.Unscoped().Where("workspace_id = 0 AND kind = ?", infrastructure.PublicIDSeqKindPrefix+"research_public_id").Delete(&model.ScreeningConfig{}).Error
	max1 := runWave("cold-start", 1)

	// Wave 2: 非空表高并发，必须全部严格大于 max1
	max2 := runWave("non-empty", 2)
	if max2 <= max1 {
		t.Fatalf("wave 2 maxID %d not greater than wave 1 maxID %d", max2, max1)
	}

	// 同时并发验证 research_batch_public_id 16 并发唯一性
	const batchWorkers = 16
	var wg sync.WaitGroup
	batchIDs := make([]uint64, batchWorkers)
	batchErrs := make([]error, batchWorkers)
	now := time.Now().UTC()
	for i := 0; i < batchWorkers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			batchErrs[idx] = uow.Within(ctx, func(st application.Stores) error {
				b := &application.ImportBatchRecord{
					WorkspaceID: actor.WorkspaceID, Marketplace: "US", Kind: "product_fact",
					FileName: fmt.Sprintf("c-%d.csv", idx), FileSHA256: strings.Repeat("c", 64),
					MappingVersion: 1, NormalizationVersion: 1, Status: "previewed",
					PreviewTokenHash: strings.Repeat("d", 64), ExpiresAt: now.Add(time.Hour),
					CreatedBy: "user-1", MappingJSON: json.RawMessage(`{}`), SummaryJSON: json.RawMessage(`{}`),
					CreatedAt: now, UpdatedAt: now,
				}
				if err := st.Imports.CreateBatchWithRows(ctx, b, nil); err != nil {
					return err
				}
				batchIDs[idx] = b.ID
				return nil
			})
		}(i)
	}
	wg.Wait()
	seenB := map[uint64]bool{}
	for i := 0; i < batchWorkers; i++ {
		if batchErrs[i] != nil {
			t.Fatalf("batch worker %d failed: %v", i, batchErrs[i])
		}
		if batchIDs[i] == 0 || seenB[batchIDs[i]] {
			t.Fatalf("duplicate batch public_id: %d", batchIDs[i])
		}
		seenB[batchIDs[i]] = true
	}
}

// TestR4PublicIDUint64Overflow 验证高水位达到 math.MaxUint64 时显式返回溢出错误，严禁回绕到 0。
func TestR4PublicIDUint64Overflow(t *testing.T) {
	ctx, store, _, svc, actor := openPublicIDTestEnv(t)
	gdb := store.DB()
	res, err := svc.EnsureResearch(ctx, actor, "US", "B0PUBOVF01")
	if err != nil {
		t.Fatalf("ensure research: %v", err)
	}

	seqKind := infrastructure.PublicIDSeqKindPrefix + "cost_plan_public_id"
	var prevCfg string
	var prevRow model.ScreeningConfig
	hadPrev := gdb.Where("workspace_id = 0 AND kind = ? AND version = 1", seqKind).First(&prevRow).Error == nil
	if hadPrev {
		prevCfg = string(prevRow.Config)
	}
	t.Cleanup(func() {
		if hadPrev {
			_ = gdb.Exec("UPDATE screening_configs SET config = ? WHERE workspace_id = 0 AND kind = ? AND version = 1", prevCfg, seqKind).Error
		} else {
			_ = gdb.Unscoped().Where("workspace_id = 0 AND kind = ? AND version = 1", seqKind).Delete(&model.ScreeningConfig{}).Error
		}
	})

	maxJSON := fmt.Sprintf(`{"high_water":%d}`, uint64(math.MaxUint64))
	if err := gdb.Exec(
		"INSERT INTO screening_configs (created_at, updated_at, workspace_id, kind, version, name, config, config_hash, active, created_by) VALUES (NOW(3), NOW(3), 0, ?, 1, 'cost_plan_public_id', ?, '', 0, 'system') ON DUPLICATE KEY UPDATE config = VALUES(config)",
		seqKind, maxJSON,
	).Error; err != nil {
		t.Fatalf("seed max uint64 high_water: %v", err)
	}

	_, err = svc.SaveCostPlan(ctx, actor, application.SaveCostPlanInput{
		Meta:  application.MutationMetaInput{Marketplace: "US", ResearchID: res.ID, OperationID: "op-ovf-1", ExpectedVersion: res.Version},
		Input: domain.CostPlanInput{Name: "Overflow", IsActive: false, SellPriceUSD: 25, PurchaseCostCNY: 20, ExchangeRate: 7.2},
	})
	if err == nil || !strings.Contains(err.Error(), "uint64") {
		t.Fatalf("expected uint64 overflow error, got: %v", err)
	}
}
