package application

import (
	"context"
	"testing"
	"time"

	"seller-ops/backend/internal/domain/amazon"
	"seller-ops/backend/internal/domain/selection/research"
	domaintranslate "seller-ops/backend/internal/domain/translate"
)

type fakeTranslator struct {
	provider string
	calls    int
}

func (f *fakeTranslator) TranslateToZh(_ context.Context, text string) (domaintranslate.Result, error) {
	f.calls++
	if !domaintranslate.NeedsZhTranslation(text) {
		return domaintranslate.Result{}, nil
	}
	return domaintranslate.Result{Text: "译文:" + text, Provider: f.provider}, nil
}

func (f *fakeTranslator) TranslateBatchToZh(_ context.Context, texts []string) ([]domaintranslate.Result, error) {
	f.calls++
	out := make([]domaintranslate.Result, len(texts))
	for i, t := range texts {
		if domaintranslate.NeedsZhTranslation(t) {
			out[i] = domaintranslate.Result{Text: "译文:" + t, Provider: f.provider}
		}
	}
	return out, nil
}

func TestFetchProductAutoTranslatesTitleWhenZhEmpty(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	researchRepo := &memResearchRepo{
		rec: &domain.ResearchAggregate{ID: 10, WorkspaceID: 1, Marketplace: "US", TargetASIN: "B0AUTO0001"},
	}
	facts := &memFactRepo{products: map[string]ProductFact{}}
	uow := &memUnitOfWork{research: researchRepo, facts: facts}
	svc := NewService(uow, RealClock{})

	title := "Insulated Stainless Steel Bottle"
	svc.SetAmazonSource(&stubAmazonSource{
		prodObs: amazon.ProductObservation{
			ASIN:        "B0AUTO0001",
			Marketplace: "US",
			Source:      amazon.SourceNameExtension,
			ObservedAt:  now,
			Title:       &title,
		},
	}, "test-secret-key-at-least-32-chars-long")
	svc.SetTranslator(&fakeTranslator{provider: "google"})

	actor := Actor{WorkspaceID: 1, UserID: 7, Role: "owner"}
	res, err := svc.FetchProductFromAmazon(context.Background(), actor, "US", 10, "B0AUTO0001")
	if err != nil {
		t.Fatalf("FetchProductFromAmazon failed: %v", err)
	}
	if res.Product.TitleEn == nil || *res.Product.TitleEn != title {
		t.Fatalf("expected TitleEn=%q, got %v", title, res.Product.TitleEn)
	}
	if res.Product.TitleZh == nil || *res.Product.TitleZh != "译文:"+title {
		t.Fatalf("expected auto-translated TitleZh, got %v", res.Product.TitleZh)
	}
}

func TestTranslateResearchContentBackfillsTitlesAndReviews(t *testing.T) {
	enTarget := "Heavy Duty Camping Chair"
	existingZh := "已有中文标题"
	enComp := "Folding Beach Chair"

	researchRepo := &memResearchRepo{
		rec: &domain.ResearchAggregate{ID: 10, WorkspaceID: 1, Marketplace: "US", TargetASIN: "B0TARGET01"},
		comps: []domain.CompetitorRel{
			{CompetitorASIN: "B0COMP0001"},
		},
		reviews: []ReviewInsightDTO{
			{
				ID:             1,
				CompetitorASIN: "B0TARGET01",
				InsightType:    domain.InsightTypeReview,
				ReviewTitle:    "Very sturdy!",
				SampleQuote:    "Used it for 3 camping trips and it still feels brand new.",
			},
			{
				ID:             2,
				CompetitorASIN: "B0COMP0001",
				InsightType:    domain.InsightTypeReview,
				ReviewTitle:    "Already translated",
				ReviewTitleZh:  "已经翻译过",
				SampleQuote:    "Works fine.",
				SampleQuoteZh:  "还不错。",
			},
		},
	}
	facts := &memFactRepo{
		products: map[string]ProductFact{
			"B0TARGET01": {ASIN: "B0TARGET01", TitleEn: &enTarget, Revision: 1},
			"B0COMP0001": {ASIN: "B0COMP0001", TitleEn: &enComp, TitleZh: &existingZh, Revision: 1},
		},
	}
	uow := &memUnitOfWork{research: researchRepo, facts: facts}
	svc := NewService(uow, RealClock{})
	svc.SetTranslator(&fakeTranslator{provider: "edge"})

	actor := Actor{WorkspaceID: 1, UserID: 7, Role: "owner"}
	res, err := svc.TranslateResearchContent(context.Background(), actor, TranslateResearchContentInput{
		Marketplace:    "US",
		ResearchID:     10,
		IncludeTitles:  true,
		IncludeReviews: true,
	})
	if err != nil {
		t.Fatalf("TranslateResearchContent failed: %v", err)
	}
	if res.TranslatedTitlesCount != 1 || res.TranslatedReviewsCount != 1 || res.SkippedCount != 2 {
		t.Fatalf("unexpected counts: %+v", res)
	}
	if res.ProviderUsed != "edge" {
		t.Fatalf("expected provider=edge, got %q", res.ProviderUsed)
	}
	if got := *facts.products["B0TARGET01"].TitleZh; got != "译文:"+enTarget {
		t.Fatalf("expected target title_zh translated, got %q", got)
	}
	if got := *facts.products["B0COMP0001"].TitleZh; got != existingZh {
		t.Fatalf("existing title_zh must not be overwritten, got %q", got)
	}
	if researchRepo.reviews[0].ReviewTitleZh != "译文:Very sturdy!" {
		t.Fatalf("unexpected review title_zh: %q", researchRepo.reviews[0].ReviewTitleZh)
	}
	if researchRepo.reviews[0].SampleQuoteZh != "译文:Used it for 3 camping trips and it still feels brand new." {
		t.Fatalf("unexpected review quote_zh: %q", researchRepo.reviews[0].SampleQuoteZh)
	}
}

type partialCancelTranslator struct {
	cancel context.CancelFunc
}

func (p *partialCancelTranslator) TranslateToZh(_ context.Context, text string) (domaintranslate.Result, error) {
	return domaintranslate.Result{Text: "译文:" + text, Provider: "bing"}, nil
}

func (p *partialCancelTranslator) TranslateBatchToZh(_ context.Context, texts []string) ([]domaintranslate.Result, error) {
	out := make([]domaintranslate.Result, len(texts))
	if len(texts) > 0 {
		out[0] = domaintranslate.Result{Text: "译文:" + texts[0], Provider: "bing"}
	}
	if p.cancel != nil {
		p.cancel()
	}
	return out, context.DeadlineExceeded
}

func TestTranslateResearchContentPersistsPartialResultsOnCancel(t *testing.T) {
	researchRepo := &memResearchRepo{
		rec: &domain.ResearchAggregate{ID: 11, WorkspaceID: 1, Marketplace: "US", TargetASIN: "B0PART0001"},
		reviews: []ReviewInsightDTO{
			{
				ID:             101,
				CompetitorASIN: "B0PART0001",
				InsightType:    domain.InsightTypeReview,
				ReviewTitle:    "First review title",
			},
			{
				ID:             102,
				CompetitorASIN: "B0PART0001",
				InsightType:    domain.InsightTypeReview,
				ReviewTitle:    "Second review title",
			},
		},
	}
	uow := &memUnitOfWork{research: researchRepo, facts: &memFactRepo{products: map[string]ProductFact{}}}
	svc := NewService(uow, RealClock{})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.SetTranslator(&partialCancelTranslator{cancel: cancel})

	actor := Actor{WorkspaceID: 1, UserID: 7, Role: "owner"}
	res, err := svc.TranslateResearchContent(ctx, actor, TranslateResearchContentInput{
		Marketplace:    "US",
		ResearchID:     11,
		IncludeTitles:  false,
		IncludeReviews: true,
	})
	if err != nil {
		t.Fatalf("expected partial results persisted without fatal error, got %v", err)
	}
	if res.TranslatedReviewsCount != 1 || res.FailedCount != 1 {
		t.Fatalf("expected 1 translated and 1 failed, got %+v", res)
	}
	if researchRepo.reviews[0].ReviewTitleZh != "译文:First review title" {
		t.Fatalf("expected first review persisted, got %q", researchRepo.reviews[0].ReviewTitleZh)
	}
	if researchRepo.reviews[1].ReviewTitleZh != "" {
		t.Fatalf("expected second review untranslated, got %q", researchRepo.reviews[1].ReviewTitleZh)
	}
}

type memTranslateKeywordRepo struct {
	KeywordRepo
	byID map[uint64]KeywordFact
}

func (r *memTranslateKeywordRepo) GetByIDs(_ context.Context, _ uint64, _ string, ids []uint64) (map[uint64]KeywordFact, error) {
	out := make(map[uint64]KeywordFact, len(ids))
	for _, id := range ids {
		if kw, ok := r.byID[id]; ok {
			out[id] = kw
		}
	}
	return out, nil
}

func (r *memTranslateKeywordRepo) UpdateKeywordTranslations(_ context.Context, _ uint64, _ string, updates map[uint64]string, now time.Time) (int32, error) {
	var updated int32
	for id, zh := range updates {
		kw, ok := r.byID[id]
		if !ok {
			continue
		}
		if kw.KeywordZh != nil && *kw.KeywordZh != "" {
			continue
		}
		v := zh
		kw.KeywordZh = &v
		kw.UpdatedAt = now
		r.byID[id] = kw
		updated++
	}
	return updated, nil
}

func TestTranslateResearchContentBackfillsKeywords(t *testing.T) {
	existingZh := "头皮按摩刷"
	researchRepo := &memResearchRepo{
		rec: &domain.ResearchAggregate{ID: 12, WorkspaceID: 1, Marketplace: "US", TargetASIN: "B0TARGET12"},
		comps: []domain.CompetitorRel{
			{CompetitorASIN: "B0COMP0012"},
		},
		kwLinksByASIN: map[string][]domain.KeywordLinkRel{
			"B0TARGET12": {
				{KeywordID: 101, RankOrder: 1, IsVisible: true},
				{KeywordID: 102, RankOrder: 2, IsVisible: true},
			},
			"B0COMP0012": {
				{KeywordID: 102, RankOrder: 1, IsVisible: true},
				{KeywordID: 103, RankOrder: 2, IsVisible: true},
			},
		},
	}
	kwRepo := &memTranslateKeywordRepo{
		byID: map[uint64]KeywordFact{
			101: {ID: 101, Keyword: "hair accessories", KeywordNormalized: "hair accessories"},
			102: {ID: 102, Keyword: "scalp massager", KeywordNormalized: "scalp massager", KeywordZh: &existingZh},
			103: {ID: 103, Keyword: "shower caddy", KeywordNormalized: "shower caddy"},
		},
	}
	uow := &memUnitOfWork{
		research: researchRepo,
		facts:    &memFactRepo{products: map[string]ProductFact{}},
		keywords: kwRepo,
	}
	svc := NewService(uow, RealClock{})
	svc.SetTranslator(&fakeTranslator{provider: "edge"})

	actor := Actor{WorkspaceID: 1, UserID: 7, Role: "owner"}
	res, err := svc.TranslateResearchContent(context.Background(), actor, TranslateResearchContentInput{
		Marketplace:     "US",
		ResearchID:      12,
		IncludeTitles:   false,
		IncludeReviews:  false,
		IncludeKeywords: true,
	})
	if err != nil {
		t.Fatalf("TranslateResearchContent keywords failed: %v", err)
	}
	if res.TranslatedKeywordsCount != 2 || res.SkippedCount != 1 || res.FailedCount != 0 {
		t.Fatalf("unexpected keyword translate counts: %+v", res)
	}
	if got := *kwRepo.byID[101].KeywordZh; got != "译文:hair accessories" {
		t.Fatalf("unexpected kw 101 zh: %q", got)
	}
	if got := *kwRepo.byID[102].KeywordZh; got != existingZh {
		t.Fatalf("existing kw 102 zh must not be overwritten, got %q", got)
	}
	if got := *kwRepo.byID[103].KeywordZh; got != "译文:shower caddy" {
		t.Fatalf("unexpected kw 103 zh: %q", got)
	}
}
