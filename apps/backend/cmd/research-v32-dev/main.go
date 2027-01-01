// Command research-v32-dev expands and backfills only the named development instance
// or its local, socket-isolated rehearsal copy. No legacy table is dropped.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	driver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"seller-ops/backend/internal/db"
	domain "seller-ops/backend/internal/domain/selection/research"
	"seller-ops/backend/internal/model"
)

func main() {
	dsn := os.Getenv("V32_DSN")
	cfg, err := driver.ParseDSN(dsn)
	if err != nil {
		log.Fatal("invalid development DSN")
	}
	dry := cfg.DBName == "seller_dryrun_test" && cfg.Net == "unix"
	dev := cfg.DBName == "seller_ops_dev" && cfg.Net == "tcp" && (cfg.Addr == "127.0.0.1:3306" || cfg.Addr == "localhost:3306")
	if (!dev && !dry) || os.Getenv("V32_CONFIRM") != cfg.DBName {
		log.Fatal("development database allowlist failed")
	}
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	ctx := context.Background()
	g, err := db.OpenMySQL(ctx, db.Config{MySQLDSN: cfg.FormatDSN(), MaxOpenConns: 2, MaxIdleConns: 1})
	must(err)
	defer db.CloseMySQL(g)
	must(g.Connection(func(c *gorm.DB) error {
		c = c.Session(&gorm.Session{NewDB: true})
		var name string
		must(c.Raw("SELECT DATABASE()").Scan(&name).Error)
		if name != cfg.DBName {
			return fmt.Errorf("database mismatch")
		}
		var lock int
		must(c.Raw("SELECT GET_LOCK('seller_v32_dev', 1)").Scan(&lock).Error)
		if lock != 1 {
			return fmt.Errorf("another migration is running")
		}
		defer c.Exec("SELECT RELEASE_LOCK('seller_v32_dev')")
		if c.Migrator().HasTable("researches") {
			var count int64
			must(c.Model(&model.Research{}).Count(&count).Error)
			if count > 0 {
				fmt.Println("Existing rounds: validation only")
				return validate(c)
			}
		}
		// Reject ambiguous legacy histories rather than guessing at ownership.
		for _, q := range []string{
			"SELECT COUNT(*) FROM product_evaluations WHERE has_research=1 AND (research_public_id IS NULL OR deleted_at IS NOT NULL)",
			"SELECT COUNT(*) FROM product_evaluation_logs WHERE log_scope='research_command' AND (operation_id IS NULL OR command_type='WithdrawResearch')",
			"SELECT COUNT(*) FROM product_evaluation_competitors c LEFT JOIN products p ON p.workspace_id=c.workspace_id AND p.marketplace=c.marketplace AND p.asin=c.competitor_asin WHERE p.id IS NULL OR p.deleted_at IS NOT NULL",
			"SELECT COUNT(*) FROM profit_calculations f LEFT JOIN product_evaluations e ON e.id=f.evaluation_id WHERE f.calc_kind='screening' AND f.is_active AND f.deleted_at IS NULL AND (e.id IS NULL OR NOT (e.latest_calc_id <=> f.id))",
		} {
			if err := zero(c, q); err != nil {
				return err
			}
		}
		if err := expand(c); err != nil {
			return err
		}
		if err := c.Transaction(func(tx *gorm.DB) error { return backfill(tx.Session(&gorm.Session{NewDB: true})) }); err != nil {
			return err
		}
		_, err := db.VerifySchema(ctx, c)
		return err
	}))
}
func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
func zero(tx *gorm.DB, q string) error {
	var n int64
	if err := tx.Raw(q).Scan(&n).Error; err != nil {
		return err
	}
	if n != 0 {
		return fmt.Errorf("unresolved rows %d: %s", n, q)
	}
	return nil
}

var detailTables = []string{"product_evaluation_reviews", "product_evaluation_review_analyses", "product_evaluation_review_analysis_adoptions"}

func expand(c *gorm.DB) error {
	m := c.Migrator()
	for _, v := range model.RoundModels() {
		if !m.HasTable(v) {
			if err := m.CreateTable(v); err != nil {
				return err
			}
		}
	}
	for _, col := range []string{"LinkedRejectedAt", "LinkedRejectionNote", "LinkedRejectedBy", "LinkedSourceResearchID"} {
		if !m.HasColumn(&model.ProductEvaluation{}, col) {
			if err := m.AddColumn(&model.ProductEvaluation{}, col); err != nil {
				return err
			}
		}
	}
	for _, table := range append(detailTables, "product_evaluation_logs", "profit_calculations") {
		if !m.HasColumn(table, "research_id") {
			if err := c.Exec("ALTER TABLE " + table + " ADD COLUMN research_id BIGINT UNSIGNED NULL").Error; err != nil {
				return err
			}
		}
		if err := c.Exec("ALTER TABLE " + table + " MODIFY evaluation_id BIGINT UNSIGNED NULL DEFAULT NULL").Error; err != nil {
			return err
		}
	}
	for _, col := range []string{"TargetGroupID", "ScreeningSlot"} {
		if !m.HasColumn(&model.ProfitCalculation{}, col) {
			if err := m.AddColumn(&model.ProfitCalculation{}, col); err != nil {
				return err
			}
		}
	}
	for _, entry := range []struct {
		table   any
		indexes string
	}{
		{&model.ProductEvaluation{}, "idx_linked_source"},
		{&model.ProductEvaluationLog{}, "uk_log_research_op idx_log_research"},
		{&model.ProfitCalculation{}, "idx_plan_group idx_plan_research uk_screening_slot"},
		{&model.ProductEvaluationReview{}, "idx_review_type idx_review_external"},
		{&model.ProductEvaluationReviewAnalysis{}, "uk_analysis_request idx_analysis_latest"},
		{&model.ProductEvaluationReviewAnalysisAdoption{}, "idx_adoption_analysis"},
	} {
		for _, key := range strings.Fields(entry.indexes) {
			if !m.HasIndex(entry.table, key) {
				if err := m.CreateIndex(entry.table, key); err != nil {
					return err
				}
			}
		}
	}
	if !m.HasConstraint(&model.ProfitCalculation{}, "chk_screening_slot") {
		if err := m.CreateConstraint(&model.ProfitCalculation{}, "chk_screening_slot"); err != nil {
			return err
		}
	}
	return nil
}
func backfill(tx *gorm.DB) error {
	sql := []string{
		"INSERT INTO researches(workspace_id,marketplace,public_id,name,kind,target_product_id,status,note_trend,note_diff,note_summary,version,created_by,updated_by,concluded_at,created_at,updated_at) SELECT workspace_id,marketplace,research_public_id,'','single',product_id,research_status,note_trend,note_diff,note_summary,research_version,'',research_updated_by,last_concluded_at,COALESCE(research_created_at,created_at),COALESCE(research_updated_at,updated_at) FROM product_evaluations WHERE has_research AND deleted_at IS NULL ORDER BY research_public_id",
		"UPDATE product_evaluations SET linked_rejected_at=COALESCE(last_concluded_at,research_updated_at,updated_at),linked_rejected_by=research_updated_by,linked_rejection_note=note_summary WHERE NOT has_research AND research_status='rejected'",
		"INSERT INTO research_items(research_id,product_id,role,is_selected,price_override_minor,sort_order,created_at,updated_at) SELECT h.id,h.target_product_id,'direct',e.target_selected,e.target_value_price_override_minor,0,h.created_at,h.updated_at FROM researches h JOIN product_evaluations e ON e.research_public_id=h.public_id AND e.workspace_id=h.workspace_id AND e.marketplace=h.marketplace",
		"INSERT INTO research_items(research_id,product_id,role,is_selected,price_override_minor,sort_order,created_at,updated_at) SELECT h.id,p.id,c.role,c.is_selected,c.value_price_override_minor,c.sort_order,c.created_at,c.updated_at FROM product_evaluation_competitors c JOIN product_evaluations e ON c.evaluation_id=e.id AND c.workspace_id=e.workspace_id AND c.marketplace=e.marketplace JOIN researches h ON h.public_id=e.research_public_id JOIN products p ON p.workspace_id=c.workspace_id AND p.marketplace=c.marketplace AND p.asin=c.competitor_asin",
	}
	for _, q := range sql {
		if err := tx.Exec(q).Error; err != nil {
			return err
		}
	}
	if err := zero(tx, "SELECT ABS((SELECT COUNT(*) FROM research_items)-(SELECT COUNT(*) FROM researches)-(SELECT COUNT(*) FROM product_evaluation_competitors))"); err != nil {
		return err
	}
	for _, table := range append(detailTables, "product_evaluation_logs", "profit_calculations") {
		where := "1=1"
		if table == "product_evaluation_logs" {
			where = "v.log_scope='research_command'"
		}
		if table == "profit_calculations" {
			where = "v.calc_kind='research_cost_plan'"
		}
		q := "UPDATE " + table + " v JOIN product_evaluations e ON v.evaluation_id=e.id AND e.workspace_id=v.workspace_id AND e.marketplace=v.marketplace JOIN researches h ON h.public_id=e.research_public_id SET v.research_id=h.id WHERE " + where
		if err := tx.Exec(q).Error; err != nil {
			return err
		}
		if err := zero(tx, "SELECT COUNT(*) FROM "+table+" v WHERE "+where+" AND v.research_id IS NULL"); err != nil {
			return err
		}
	}
	// 只恢复有连续换款日志佐证的保存时商品，保留原金额与更新时间。
	if err := repairSnapshot(tx); err != nil {
		return err
	}
	if err := rebuildGroups(tx); err != nil {
		return err
	}
	return validate(tx)
}
func rebuildGroups(tx *gorm.DB) error {
	var logs []model.ProductEvaluationLog
	if err := tx.Where("log_scope='research_command' AND command_type IN ('MergeResearch','SplitResearch')").Order("id").Find(&logs).Error; err != nil {
		return err
	}
	var high uint64
	if err := tx.Raw("SELECT GREATEST(COALESCE(MAX(public_id),0),COALESCE((SELECT CAST(JSON_UNQUOTE(JSON_EXTRACT(config,'$.high_water')) AS UNSIGNED) FROM screening_configs WHERE workspace_id=0 AND kind='sys_seq_research_public_id' AND version=1),0)) FROM researches").Scan(&high).Error; err != nil {
		return err
	}
	for j, l := range logs {
		if l.CommandType != "MergeResearch" {
			continue
		}
		var g domain.ResearchGroup
		if err := json.Unmarshal(l.AfterJSON, &g); err != nil || len(g.Members) < 2 || l.ResearchID == nil {
			return fmt.Errorf("invalid merge event %d", l.ID)
		}
		var root model.Research
		if err := tx.Where("workspace_id=? AND marketplace=? AND public_id=?", l.WorkspaceID, l.Marketplace, g.Members[0].ID).Take(&root).Error; err != nil {
			return err
		}
		if root.ID != *l.ResearchID {
			continue
		}
		var end *time.Time
		for _, later := range logs[j+1:] {
			if later.CommandType == "SplitResearch" && later.ResearchID != nil && *later.ResearchID == root.ID {
				end = &later.CreatedAt
				break
			}
		}
		high++
		c := root
		c.ID = 0
		c.Kind = "merged"
		c.Name = g.Name
		c.PublicID = high
		c.CreatedAt = l.CreatedAt
		c.ArchivedAt = end
		c.CreatedBy = l.OperatorID
		c.ActiveTargetProductID = nil
		if end != nil {
			// The legacy merge event did not store the combined verdict. Do not invent it.
			c.NoteTrend = ""
			c.NoteDiff = ""
			c.NoteSummary = ""
			c.Status = "pending"
			c.ConcludedAt = nil
			c.UpdatedAt = *end
		}
		if err := tx.Create(&c).Error; err != nil {
			return err
		}
		var children []uint64
		for n, snap := range g.Members {
			var child model.Research
			if err := tx.Where("workspace_id=? AND marketplace=? AND public_id=?", l.WorkspaceID, l.Marketplace, snap.ID).Take(&child).Error; err != nil {
				return err
			}
			var event model.ProductEvaluationLog
			if err := tx.Where("research_id=? AND operation_id=? AND command_type='MergeResearch' AND created_at=?", child.ID, l.OperationID, l.CreatedAt).Take(&event).Error; err != nil {
				return err
			}
			if event.ResultVersion < 2 {
				return fmt.Errorf("invalid member version")
			}
			raw, err := json.Marshal(snap)
			if err != nil {
				return err
			}
			if err = tx.Create(&model.ResearchRelation{WorkspaceID: c.WorkspaceID, Marketplace: c.Marketplace, ParentResearchID: c.ID, ChildResearchID: child.ID, SortOrder: int32(n), BeforeJSON: raw, CreatedAt: l.CreatedAt, EndedAt: end, CreatedBy: l.OperatorID, SourceVersion: event.ResultVersion - 1}).Error; err != nil {
				return err
			}
			children = append(children, child.ID)
			if end == nil {
				var matches int64
				if err = tx.Model(&model.Product{}).Where("id=? AND asin=? AND workspace_id=? AND marketplace=?", child.TargetProductID, snap.ASIN, c.WorkspaceID, c.Marketplace).Count(&matches).Error; err != nil {
					return err
				}
				if matches != 1 {
					return fmt.Errorf("member identity mismatch")
				}
				if err = tx.Model(&child).UpdateColumns(map[string]any{"status": snap.Status, "note_trend": snap.Trend, "note_diff": snap.Diff, "note_summary": snap.Summary, "concluded_at": snap.Concluded}).Error; err != nil {
					return err
				}
			}
		}
		// Preserve root settings for shared ASINs. Closed historical groups have no reliable old pool snapshot.
		for n, id := range children {
			var items []model.ResearchItem
			query := tx.Where("research_id=? AND removed_at IS NULL", id)
			if end != nil {
				query = query.Where("product_id=?", root.TargetProductID)
			}
			if err := query.Order("sort_order,id").Find(&items).Error; err != nil {
				return err
			}
			for _, item := range items {
				if n > 0 && item.SortOrder == 0 {
					item.IsSelected = true
					item.SortOrder = int32(n)
					item.Role = "direct"
				}
				item.ID = 0
				item.ResearchID = c.ID
				if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&item).Error; err != nil {
					return err
				}
			}
		}
	}
	return tx.Exec("UPDATE screening_configs SET config=JSON_SET(config,'$.high_water',CAST(? AS UNSIGNED)) WHERE workspace_id=0 AND kind='sys_seq_research_public_id' AND version=1", high).Error
}
func validate(tx *gorm.DB) error {
	for _, q := range []string{
		"SELECT COUNT(*) FROM researches h LEFT JOIN research_items i ON i.research_id=h.id AND i.product_id=h.target_product_id AND i.removed_at IS NULL WHERE i.id IS NULL",
		"SELECT COUNT(*) FROM product_evaluations e LEFT JOIN profit_calculations p ON p.id=e.latest_calc_id AND p.calc_kind='screening' AND p.evaluation_id=e.id AND p.item_id=e.product_id AND p.workspace_id=e.workspace_id AND p.marketplace=e.marketplace AND p.deleted_at IS NULL WHERE e.latest_calc_id IS NOT NULL AND p.id IS NULL",
		"SELECT COUNT(*) FROM product_evaluation_review_analysis_adoptions d LEFT JOIN product_evaluation_review_analyses a ON a.id=d.analysis_id WHERE a.research_id IS NULL OR d.research_id<>a.research_id",
		"SELECT COUNT(*) FROM profit_calculations WHERE calc_kind='research_cost_plan' AND research_id IS NULL",
	} {
		if err := zero(tx, q); err != nil {
			return err
		}
	}
	fmt.Println("Ownership and pointer checks passed")
	return nil
}

// repairSnapshot 校验从方案保存至今的完整换款链，证据不足则终止回填。
func repairSnapshot(tx *gorm.DB) error {
	var list []struct {
		ID, ResearchID uint64
		ASIN, Original string
		UpdatedAt      time.Time
	}
	if e := tx.Raw("SELECT f.id,f.research_id,f.asin,p.asin original,f.updated_at FROM profit_calculations f JOIN products p ON p.id=f.item_id AND p.workspace_id=f.workspace_id AND p.marketplace=f.marketplace WHERE f.calc_kind='research_cost_plan' AND f.asin<>p.asin").Scan(&list).Error; e != nil {
		return e
	}
	for _, f := range list {
		var logs []struct{ Prev, NextASIN string }
		if e := tx.Raw("SELECT after_json->>'$.previous_target_asin' prev,after_json->>'$.target_asin' next_asin FROM product_evaluation_logs WHERE research_id=? AND command_type='SwitchPrimarySubject' AND created_at>? ORDER BY created_at,id", f.ResearchID, f.UpdatedAt).Scan(&logs).Error; e != nil {
			return e
		}
		cur := f.Original
		for _, l := range logs {
			if cur != l.Prev || l.NextASIN == "" {
				return fmt.Errorf("incomplete switch history for plan %d", f.ID)
			}
			cur = l.NextASIN
		}
		if cur != f.ASIN {
			return fmt.Errorf("unverified snapshot for plan %d", f.ID)
		}
		if e := tx.Exec("UPDATE profit_calculations SET asin=?,updated_at=updated_at WHERE id=? AND asin=? AND research_id=? AND calc_kind='research_cost_plan'", f.Original, f.ID, f.ASIN, f.ResearchID).Error; e != nil {
			return e
		}
	}
	fmt.Println("Verified old plan snapshots:", len(list))
	return nil
}
