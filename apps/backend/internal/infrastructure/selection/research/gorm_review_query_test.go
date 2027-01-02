package infrastructure

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	driver "github.com/go-sql-driver/mysql"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"seller-ops/backend/internal/application/selection/research"
)

func TestReviewPoolPages(t *testing.T) {
	dsn := os.Getenv("MYSQL_TEST_DSN")
	if dsn == "" {
		t.Skip("MYSQL_TEST_DSN required")
	}
	cfg, err := driver.ParseDSN(dsn)
	if err != nil || !strings.HasSuffix(cfg.DBName, "_test") || cfg.DBName != os.Getenv("MYSQL_TEST_DATABASE") {
		t.Fatal("isolated test database required")
	}
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	// Temporary tables shadow any existing fixture tables only on this connection.
	err = db.Connection(func(tx *gorm.DB) error {
		for _, stmt := range []string{
			"CREATE TEMPORARY TABLE researches (id INT PRIMARY KEY, public_id INT, workspace_id INT, marketplace VARCHAR(16),has_research BOOL, deleted_at DATETIME)",
			"CREATE TEMPORARY TABLE product_evaluation_reviews (id INT PRIMARY KEY, research_id INT, workspace_id INT, marketplace VARCHAR(16),competitor_asin VARCHAR(16),insight_type VARCHAR(24),rating INT NULL,verified_purchase BOOL NULL,mention_ratio_pct INT,sort_order INT,sample_quote TEXT,sample_quote_zh TEXT,review_title TEXT,review_title_zh TEXT,tag TEXT,action_advice TEXT,author_name TEXT,source VARCHAR(32),external_review_id VARCHAR(128),INDEX (workspace_id,marketplace,research_id,insight_type))",
			"INSERT INTO researches VALUES(70,7,1,'US',1,NULL),(80,8,1,'US',1,NULL),(90,9,2,'US',1,NULL)",
			"INSERT INTO product_evaluation_reviews WITH RECURSIVE digits(v) AS (SELECT 0 UNION ALL SELECT v+1 FROM digits WHERE v<9), seq AS (SELECT 1+a.v+10*b.v+100*c.v+1000*d.v AS n FROM digits a CROSS JOIN digits b CROSS JOIN digits c CROSS JOIN digits d) SELECT n,70,1,'US','ASIN-A','review',1+MOD(n,5),NULL,0,n,IF(n=9000,'100%_Test','ordinary'),'','title','已译','','','','','' FROM seq",
			"INSERT INTO product_evaluation_reviews VALUES (10001,80,1,'US','ASIN-B','pain_point',NULL,1,90,0,'痛点','','','','','','','',''),(10002,90,2,'US','ASIN-C','review',5,1,99,0,'hidden','','','','','','','','')",
		} {
			if e := tx.Exec(stmt).Error; e != nil {
				return e
			}
		}
		repo := gormResearchRepo{db: tx}
		run := func(q application.ReviewQuery) *application.ListResearchReviewsResult {
			start := time.Now()
			q.PageSize = 50
			res, e := repo.QueryReviews(context.Background(), 1, "US", []uint64{7, 8, 9}, q)
			if e != nil {
				t.Fatal(e)
			}
			t.Logf("rows=%d total=%d page=%d time=%v", len(res.Reviews), res.Stats.TotalCount, res.Page, time.Since(start))
			return res
		}
		group := application.ReviewQuery{LabelGroupID: 1, GroupASINs: []string{"ASIN-B"}}
		if scoped := run(group); scoped.Stats.TotalCount != 1 || len(scoped.Reviews) != 1 || scoped.Reviews[0].ID != 10001 {
			t.Fatal("group scope must precede counting and pagination")
		}
		group.TranslationQueue = true
		if len(run(group).PendingIDs) != 0 {
			t.Fatal("translation queue includes out-of-group reviews")
		}
		if scoped := run(application.ReviewQuery{LabelGroupID: 1, SummaryOnly: true}); scoped.Stats.TotalCount != 0 || len(scoped.Reviews) != 0 {
			t.Fatal("empty group fell back to all products")
		}
		idx, e := repo.ListReviewIndex(context.Background(), 1, "US", 7)
		if e != nil || len(idx) != 10000 || idx[0].ID == 0 {
			t.Fatal("review index", e)
		}
		s := run(application.ReviewQuery{SummaryOnly: true})
		if len(s.Reviews) != 1 || s.Stats.TotalCount != 10001 || s.Stats.RatedCount != 10000 || s.Stats.RatingDistribution[3] != 2000 || s.Stats.VerifiedTrueCount != 1 || s.Buckets[0].Asin != "ASIN-A" {
			t.Fatal("summary mismatch", s.Stats, s.Buckets)
		}
		p := run(application.ReviewQuery{Page: 2})
		if len(p.Reviews) != 50 || p.Reviews[0].ID != 51 || p.Stats.TotalCount != 10001 {
			t.Fatal("pagination")
		}
		anchor := run(application.ReviewQuery{AnchorID: 10001})
		if anchor.Page != 201 || len(anchor.Reviews) != 1 || anchor.Reviews[0].ID != 10001 {
			t.Fatal("member ordering / anchor")
		}
		f := run(application.ReviewQuery{Asin: "ASIN-A", Rating: 1, Keyword: "%_test", Page: 9})
		if f.Page != 1 || len(f.Reviews) != 1 || f.Reviews[0].ID != 9000 {
			t.Fatal("literal search")
		}
		if len(run(application.ReviewQuery{IDs: []uint64{5, 10002}}).Reviews) != 1 {
			t.Fatal("tenant filter")
		}
		if len(run(application.ReviewQuery{TranslationQueue: true}).PendingIDs) != 10000 {
			t.Fatal("translation queue")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
