package application

import (
	"context"
	"strings"
	"testing"
	"time"

	"seller-ops/backend/internal/domain/amazon"
	"seller-ops/backend/internal/domain/selection/research"
)

type memUnitOfWork struct {
	research *memResearchRepo
	facts    *memFactRepo
	keywords KeywordRepo
}

func (m *memUnitOfWork) Within(_ context.Context, fn func(Stores) error) error {
	return fn(Stores{Research: m.research, Facts: m.facts, Keywords: m.keywords})
}

func (m *memUnitOfWork) WithinReadOnly(_ context.Context, fn func(ReadStores) error) error {
	return fn(ReadStores{Research: m.research, Facts: m.facts, Keywords: m.keywords})
}

type memResearchRepo struct {
	ResearchRepo
	rec           *domain.ResearchAggregate
	comps         []domain.CompetitorRel
	reviews       []ReviewInsightDTO
	kwLinksByASIN map[string][]domain.KeywordLinkRel
	nextID        uint64
}

func (r *memResearchRepo) ListKeywordLinksByASINs(_ context.Context, _ uint64, _ string, asins []string) (map[string][]domain.KeywordLinkRel, error) {
	out := make(map[string][]domain.KeywordLinkRel, len(asins))
	for _, a := range asins {
		if links, ok := r.kwLinksByASIN[a]; ok {
			out[a] = links
		}
	}
	return out, nil
}

func (r *memResearchRepo) CountDistinctKeywordsByASINs(_ context.Context, _ uint64, _ string, asins []string) (int32, error) {
	seen := map[uint64]struct{}{}
	for _, a := range asins {
		for _, l := range r.kwLinksByASIN[a] {
			seen[l.KeywordID] = struct{}{}
		}
	}
	return int32(len(seen)), nil
}

func (r *memResearchRepo) CountCostPlans(_ context.Context, _ uint64, _ string, _ uint64) (int32, error) {
	return 0, nil
}

func (r *memResearchRepo) GetByID(_ context.Context, wsID uint64, marketplace string, id uint64) (*domain.ResearchAggregate, error) {
	if r.rec != nil && r.rec.WorkspaceID == wsID && r.rec.Marketplace == marketplace && r.rec.ID == id {
		return r.rec, nil
	}
	return nil, nil
}

func (r *memResearchRepo) ListCompetitors(_ context.Context, _ uint64, _ string, _ uint64) ([]domain.CompetitorRel, error) {
	return r.comps, nil
}

func (r *memResearchRepo) ListReviewInsights(_ context.Context, _ uint64, _ string, _ uint64) ([]ReviewInsightDTO, error) {
	out := make([]ReviewInsightDTO, len(r.reviews))
	copy(out, r.reviews)
	return out, nil
}

func (r *memResearchRepo) ListReviewInsightsByASINForUpdate(_ context.Context, _ uint64, _ string, _ uint64, asin string) ([]ReviewInsightDTO, error) {
	out := []ReviewInsightDTO{}
	for _, row := range r.reviews {
		if row.CompetitorASIN == asin {
			out = append(out, row)
		}
	}
	return out, nil
}

func (r *memResearchRepo) SaveReviewInsight(_ context.Context, _ uint64, _ string, _ uint64, insight *ReviewInsightDTO) error {
	if insight.ID == 0 {
		r.nextID++
		insight.ID = r.nextID
		r.reviews = append(r.reviews, *insight)
		return nil
	}
	for i := range r.reviews {
		if r.reviews[i].ID == insight.ID {
			r.reviews[i] = *insight
			return nil
		}
	}
	return nil
}

func (r *memResearchRepo) OverwriteReviewInsightFromScrape(_ context.Context, _ uint64, _ string, _ uint64, insight *ReviewInsightDTO) error {
	for i := range r.reviews {
		if r.reviews[i].ID == insight.ID {
			r.reviews[i] = *insight
			return nil
		}
	}
	return nil
}

func (r *memResearchRepo) UpdateReviewTranslations(_ context.Context, _ uint64, _ string, _ uint64, insightID uint64, reviewTitleZh, sampleQuoteZh string, updatedAt time.Time) error {
	for i := range r.reviews {
		if r.reviews[i].ID == insightID {
			if reviewTitleZh != "" {
				r.reviews[i].ReviewTitleZh = reviewTitleZh
			}
			if sampleQuoteZh != "" {
				r.reviews[i].SampleQuoteZh = sampleQuoteZh
			}
			r.reviews[i].UpdatedAt = updatedAt
			return nil
		}
	}
	return nil
}

type memFactRepo struct {
	FactRepo
	products map[string]ProductFact
}

func (f *memFactRepo) GetProductsByASINs(_ context.Context, _ uint64, _ string, asins []string) (map[string]ProductFact, error) {
	out := map[string]ProductFact{}
	for _, a := range asins {
		if p, ok := f.products[a]; ok {
			out[a] = p
		}
	}
	return out, nil
}

func (f *memFactRepo) GetProductsLiteByASINs(ctx context.Context, wsID uint64, marketplace string, asins []string) (map[string]ProductFact, error) {
	return f.GetProductsByASINs(ctx, wsID, marketplace, asins)
}

func (f *memFactRepo) LockProductsByASINs(_ context.Context, _ uint64, _ string, asins []string) (map[string]ProductFact, error) {
	out := map[string]ProductFact{}
	for _, a := range asins {
		if p, ok := f.products[a]; ok {
			out[a] = p
		}
	}
	return out, nil
}

func (f *memFactRepo) SaveProductFact(_ context.Context, _ uint64, _ string, fact ProductFact, _ bool) error {
	f.products[fact.ASIN] = fact
	return nil
}

type stubAmazonSource struct {
	prodObs   amazon.ProductObservation
	reviewObs amazon.ReviewPageObservation
}

func (s *stubAmazonSource) FetchProduct(_ context.Context, _ amazon.ProductQuery) (amazon.ProductObservation, error) {
	return s.prodObs, nil
}

func (s *stubAmazonSource) FetchReviewPage(_ context.Context, _ amazon.ReviewQuery) (amazon.ReviewPageObservation, error) {
	panic("server review scraping must not be called")
}

func (s *stubAmazonSource) ParseProductSnapshot(_ context.Context, _ amazon.ProductQuery, _ amazon.HTMLSnapshot) (amazon.ProductObservation, error) {
	return s.prodObs, nil
}

func (s *stubAmazonSource) ParseReviewPageSnapshot(_ context.Context, _ amazon.ReviewQuery, _ amazon.HTMLSnapshot) (amazon.ReviewPageObservation, error) {
	return s.reviewObs, nil
}

func TestResearchProductAutoFillConfirmAndConcurrency(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	existingTitleZh := "洗衣袋网状洗衣袋（中文标题）"
	existingTitle := "Old Product Title"
	existingPrice := int64(1999)
	facts := &memFactRepo{
		products: map[string]ProductFact{
			"B0TEST1234": {
				WorkspaceID: 1,
				Marketplace: "US",
				ASIN:        "B0TEST1234",
				Title:       &existingTitleZh,
				TitleZh:     &existingTitleZh,
				TitleEn:     &existingTitle,
				PriceMinor:  &existingPrice,
				Currency:    "USD",
				Revision:    1,
			},
		},
	}
	resRepo := &memResearchRepo{
		rec: &domain.ResearchAggregate{ID: 10, WorkspaceID: 1, Marketplace: "US", TargetASIN: "B0TEST1234"},
	}
	uow := &memUnitOfWork{research: resRepo, facts: facts}
	svc := NewService(uow, RealClock{})

	newTitle := "New Product Title"
	newPrice := 18.99
	fba := "FBA"
	rating := 4.7
	reviews := 0 // 真实零评论
	src := &stubAmazonSource{
		prodObs: amazon.ProductObservation{
			ASIN:        "B0TEST1234",
			Marketplace: "US",
			Source:      "fake_provider",
			ObservedAt:  now,
			Title:       &newTitle,
			Price:       &newPrice,
			Fulfillment: &fba,
			Rating:      &rating,
			ReviewCount: &reviews,
		},
	}
	svc.SetAmazonSource(src, "test-secret-key-at-least-32-chars-long")
	actor := Actor{WorkspaceID: 1, UserID: 1, Role: "owner"}

	// 1. Fetch: empty fields (fulfillment, rating, review_count=0) auto-filled; title & price_minor returned as pending diffs
	fetchRes, err := svc.FetchProductFromAmazon(context.Background(), actor, "US", 10, "B0TEST1234")
	if err != nil {
		t.Fatalf("FetchProductFromAmazon failed: %v", err)
	}
	if len(fetchRes.FilledFields) != 3 {
		t.Fatalf("expected 3 auto-filled fields, got %d: %+v", len(fetchRes.FilledFields), fetchRes.FilledFields)
	}
	if len(fetchRes.PendingDiffs) != 2 || fetchRes.ConfirmToken == "" {
		t.Fatalf("expected 2 pending diffs with token, got %+v", fetchRes.PendingDiffs)
	}
	if *facts.products["B0TEST1234"].PriceMinor != 1999 {
		t.Fatalf("price should remain unchanged before confirm")
	}

	// 2. Confirm only price_minor (partial selection)
	confRes, err := svc.ConfirmAmazonProductDiffs(context.Background(), actor, "US", 10, "B0TEST1234", fetchRes.ConfirmToken, []string{"price_minor"})
	if err != nil {
		t.Fatalf("ConfirmAmazonProductDiffs failed: %v", err)
	}
	if confRes.Conflict || len(confRes.AppliedFields) != 1 || *facts.products["B0TEST1234"].PriceMinor != 1899 {
		t.Fatalf("expected price_minor updated to 1899, got %+v", confRes)
	}
	if *facts.products["B0TEST1234"].TitleEn != "Old Product Title" || *facts.products["B0TEST1234"].TitleZh != existingTitleZh {
		t.Fatalf("unselected field title_en or title_zh must remain old value")
	}

	// 3. Simulate concurrent edit on title_en before confirming title_en -> must detect conflict and NOT overwrite
	concurrentTitle := "Edited By Colleague"
	p := facts.products["B0TEST1234"]
	p.TitleEn = &concurrentTitle
	facts.products["B0TEST1234"] = p

	staleRes, err := svc.ConfirmAmazonProductDiffs(context.Background(), actor, "US", 10, "B0TEST1234", fetchRes.ConfirmToken, []string{"title_en"})
	if err != nil {
		t.Fatalf("expected stale conflict result, got err: %v", err)
	}
	if !staleRes.Conflict || len(staleRes.StaleDiffs) != 1 || staleRes.NextConfirmToken == "" {
		t.Fatalf("expected conflict with stale diff and next token, got %+v", staleRes)
	}
	if *facts.products["B0TEST1234"].TitleEn != "Edited By Colleague" || *facts.products["B0TEST1234"].TitleZh != existingTitleZh {
		t.Fatalf("concurrent edit must not be overwritten and title_zh must stay intact")
	}
}

func TestUnifiedReviewExactOverwriteDiffConfirmAndDedup(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	r5 := int32(5)
	resRepo := &memResearchRepo{
		rec: &domain.ResearchAggregate{ID: 20, WorkspaceID: 1, Marketplace: "US", TargetASIN: "B0TEST1234"},
		reviews: []ReviewInsightDTO{
			{
				ID:             1,
				CompetitorASIN: "B0TEST1234",
				InsightType:    domain.InsightTypeReview,
				SampleQuote:    "Fan noise is loud\r\nat night.",
				Source:         "manual",
			},
			{
				ID:               2,
				CompetitorASIN:   "B0TEST1234",
				InsightType:      domain.InsightTypeReview,
				ExternalReviewID: "R2DIFF",
				ReviewTitle:      "Old Title",
				Rating:           &r5,
				SampleQuote:      "Old body text",
				Source:           "manual",
			},
			{
				ID:             3,
				CompetitorASIN: "B0OTHER999", // 不同商品，绝不可被跨商品覆盖
				InsightType:    domain.InsightTypePainPoint,
				Tag:            "其他商品",
				SampleQuote:    "Fan noise is loud\nat night.",
				Source:         "manual",
			},
			{
				ID:             4,
				CompetitorASIN: "B0TEST1234", // 同商品人工痛点洞察，绝不可被原始评论采集覆盖
				InsightType:    domain.InsightTypePainPoint,
				Tag:            "噪音大",
				SampleQuote:    "Fan noise is loud\nat night.",
				ActionAdvice:   "换静音扇叶",
				Source:         "manual",
			},
			{
				ID:             5,
				CompetitorASIN: "B0TEST1234", // 同商品 AI 采纳爽点洞察，绝不可被原始评论采集覆盖
				InsightType:    domain.InsightTypeDelightPoint,
				Tag:            "风力足",
				SampleQuote:    "Will test more.",
				ActionAdvice:   "保留强风档位",
				Source:         domain.ReviewSourceLLM,
			},
		},
		nextID: 5,
	}
	uow := &memUnitOfWork{research: resRepo, facts: &memFactRepo{products: map[string]ProductFact{}}}
	svc := NewService(uow, RealClock{})

	r1 := 1
	r4 := 4
	vTrue := true
	src := &stubAmazonSource{
		reviewObs: amazon.ReviewPageObservation{
			ASIN:        "B0TEST1234",
			Marketplace: "US",
			Page:        1,
			Source:      "fake_provider",
			ObservedAt:  now,
			Reviews: []amazon.ReviewObservation{
				// 1. 正文逐字一致（仅换行差异）-> 整体覆盖 ID=1 的人工记录，且不影响 B0OTHER999 的 ID=3
				{ExternalID: "R1EXACT", Rating: &r1, Title: "Too loud", Body: "Fan noise is loud\nat night.", VerifiedPurchase: &vTrue, Source: "fake_provider", ObservedAt: now},
				// 2. 外部 ID 相同但正文变化 -> 返回 PendingDiffs 等待用户确认
				{ExternalID: "R2DIFF", Rating: &r4, Title: "Updated Title", Body: "Updated body text", VerifiedPurchase: &vTrue, Source: "fake_provider", ObservedAt: now},
				// 3. 全新评论且星级未知 -> 直接新增，不进入 1-5 星分布分母
				{ExternalID: "R3NEW", Rating: nil, Title: "Just arrived", Body: "Will test more.", Source: "fake_provider", ObservedAt: now},
			},
		},
	}
	svc.SetAmazonSource(src, "test-secret-key-at-least-32-chars-long")
	actor := Actor{WorkspaceID: 1, UserID: 1, Role: "owner"}

	res, err := svc.FetchReviewsFromAmazonWithSnapshot(context.Background(), actor, "US", 20, "B0TEST1234", 1, &amazon.HTMLSnapshot{HTML: "saved-raw-reviews", ClientSource: amazon.SourceNameSellerSpriteExtension})
	if err != nil {
		t.Fatalf("FetchReviewsFromAmazon failed: %v", err)
	}
	if res.InsertedCount != 1 || res.OverwrittenManualCount != 1 || len(res.PendingDiffs) != 1 {
		t.Fatalf("unexpected counts: ins=%d ovw=%d diffs=%d", res.InsertedCount, res.OverwrittenManualCount, len(res.PendingDiffs))
	}
	if resRepo.reviews[0].InsightType != domain.InsightTypeReview || resRepo.reviews[0].Tag != "" {
		t.Fatalf("expected ID=1 overwritten as plain review with cleared manual fields, got %+v", resRepo.reviews[0])
	}
	if resRepo.reviews[2].InsightType != domain.InsightTypePainPoint || resRepo.reviews[2].Tag != "其他商品" {
		t.Fatalf("cross-ASIN review ID=3 must never be overwritten")
	}
	if resRepo.reviews[3].InsightType != domain.InsightTypePainPoint || resRepo.reviews[3].Tag != "噪音大" || resRepo.reviews[3].ActionAdvice != "换静音扇叶" {
		t.Fatalf("curated manual pain_point ID=4 must never be overwritten by scrape, got %+v", resRepo.reviews[3])
	}
	if resRepo.reviews[4].InsightType != domain.InsightTypeDelightPoint || resRepo.reviews[4].Tag != "风力足" || resRepo.reviews[4].Source != domain.ReviewSourceLLM {
		t.Fatalf("curated LLM delight_point ID=5 must never be overwritten by scrape, got %+v", resRepo.reviews[4])
	}

	// 确认覆盖 ID=2 的差异评论
	confRes, err := svc.ConfirmAmazonReviewDiffs(context.Background(), actor, "US", 20, "B0TEST1234", res.ConfirmToken, []uint64{2})
	if err != nil || confRes.Conflict || len(confRes.AppliedReviewIDs) != 1 {
		t.Fatalf("ConfirmAmazonReviewDiffs failed: %+v err=%v", confRes, err)
	}
	if resRepo.reviews[1].SampleQuote != "Updated body text" || resRepo.reviews[1].InsightType != domain.InsightTypeReview {
		t.Fatalf("expected ID=2 overwritten after confirm, got %+v", resRepo.reviews[1])
	}

	// 重取同一页：不再新增重复行，更新采集记录数应为 3
	res2, err := svc.FetchReviewsFromAmazonWithSnapshot(context.Background(), actor, "US", 20, "B0TEST1234", 1, &amazon.HTMLSnapshot{HTML: "saved-raw-reviews", ClientSource: amazon.SourceNameSellerSpriteExtension})
	if err != nil {
		t.Fatalf("second FetchReviewsFromAmazon failed: %v", err)
	}
	if res2.InsertedCount != 0 || res2.UpdatedScrapedCount != 3 || len(res2.PendingDiffs) != 0 {
		t.Fatalf("expected idempotent re-fetch with 0 inserts & 3 scraped updates, got %+v", res2)
	}

	// ListReviews 统计：未知星级不进入 1-5 星分布分母（3 条原始评论 + 2 条保留下来的痛点/爽点洞察 = 5）
	listed, err := svc.ListReviews(context.Background(), actor, "US", 20, "B0TEST1234", "", 0, "")
	if err != nil {
		t.Fatalf("ListReviews failed: %v", err)
	}
	if listed.Stats.TotalCount != 5 || listed.Stats.RatedCount != 2 {
		t.Fatalf("expected total=5, rated=2 (unknown rating excluded from denominator), got %+v", listed.Stats)
	}
}

func TestDistinctReviewIDsWithIdenticalBodiesRemainSeparate(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	repo := &memResearchRepo{rec: &domain.ResearchAggregate{ID: 20, WorkspaceID: 1, Marketplace: "US", TargetASIN: "B0TEST1234"}}
	svc := NewService(&memUnitOfWork{research: repo, facts: &memFactRepo{products: map[string]ProductFact{}}}, RealClock{})
	src := &stubAmazonSource{reviewObs: amazon.ReviewPageObservation{ASIN: "B0TEST1234", Marketplace: "US", Page: 1, Source: amazon.SourceNameSellerSpriteExtension, ObservedAt: now, Reviews: []amazon.ReviewObservation{
		{ExternalID: "R1DISTINCT", Title: "Great", Body: "Good quality", Author: "Alice", ObservedAt: now},
		{ExternalID: "R2DISTINCT", Title: "Great", Body: "Good quality", Author: "Bob", ObservedAt: now},
		{ExternalID: "R3DISTINCT", Title: "Different title", Body: "Good quality", Author: "Carol", ObservedAt: now},
	}}}
	svc.SetAmazonSource(src, "test-secret-key-at-least-32-chars-long")
	actor := Actor{WorkspaceID: 1, UserID: 1, Role: "owner"}
	result, err := svc.FetchReviewsFromAmazonWithSnapshot(context.Background(), actor, "US", 20, "B0TEST1234", 1, &amazon.HTMLSnapshot{HTML: "saved-raw-reviews", ClientSource: amazon.SourceNameSellerSpriteExtension})
	if err != nil {
		t.Fatal(err)
	}
	if result.InsertedCount != 3 || result.UpdatedScrapedCount != 0 || len(result.PendingDiffs) != 0 || len(repo.reviews) != 3 {
		t.Fatalf("independent IDs were merged: %+v", result)
	}
	result, err = svc.FetchReviewsFromAmazonWithSnapshot(context.Background(), actor, "US", 20, "B0TEST1234", 1, &amazon.HTMLSnapshot{HTML: "saved-raw-reviews", ClientSource: amazon.SourceNameSellerSpriteExtension})
	if err != nil {
		t.Fatal(err)
	}
	if result.InsertedCount != 0 || result.UpdatedScrapedCount != 3 || len(result.PendingDiffs) != 0 || len(repo.reviews) != 3 {
		t.Fatalf("repeat import is not idempotent: %+v", result)
	}
}

func TestReviewImportRejectsServerFallbackAndAmazonSnapshots(t *testing.T) {
	svc := NewService(&memUnitOfWork{}, RealClock{})
	actor := Actor{WorkspaceID: 1, UserID: 1, Role: "owner"}
	for _, snapshot := range []*amazon.HTMLSnapshot{nil, {}, {HTML: "amazon reviews", ClientSource: amazon.SourceNameExtension}, {HTML: "raw reviews", ClientSource: "unknown"}} {
		_, err := svc.FetchReviewsFromAmazonWithSnapshot(context.Background(), actor, "US", 20, "B0TEST1234", 1, snapshot)
		if err == nil || !strings.Contains(err.Error(), "亚马逊评论采集已停用") {
			t.Fatalf("expected disabled error before any provider or database access, got %v", err)
		}
	}
}

func (r *memResearchRepo) ListReviewIndex(ctx context.Context, ws uint64, m string, id uint64) ([]ReviewIndexRow, error) {
	rows, err := r.ListReviewInsights(ctx, ws, m, id)
	var out []ReviewIndexRow
	for _, v := range rows {
		out = append(out, ReviewIndexRow{ID: v.ID, SortOrder: v.SortOrder, InsightType: v.InsightType})
	}
	return out, err
}
func (r *memResearchRepo) GetReviewInsight(_ context.Context, _ uint64, _ string, _ uint64, id uint64) (*ReviewInsightDTO, error) {
	for _, v := range r.reviews {
		if v.ID == id {
			return &v, nil
		}
	}
	return nil, nil
}

// GetByIDForUpdate 内存仓储使用同一份调研对象。
func (r *memResearchRepo) GetByIDForUpdate(ctx context.Context, ws uint64, mp string, id uint64) (*domain.ResearchAggregate, error) {
	return r.GetByID(ctx, ws, mp, id)
}

// QueryReviews 为异步翻译提供按原行编号复核的内存视图。
func (r *memResearchRepo) QueryReviews(ctx context.Context, ws uint64, mp string, ids []uint64, q ReviewQuery) (*ListResearchReviewsResult, error) {
	out := &ListResearchReviewsResult{}
	for _, id := range ids {
		rows, err := r.ListReviewInsights(ctx, ws, mp, id)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			for _, want := range q.IDs {
				if row.ID == want {
					out.Reviews = append(out.Reviews, row)
					break
				}
			}
		}
	}
	return out, nil
}
