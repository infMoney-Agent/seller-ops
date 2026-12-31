package application

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	domainllm "seller-ops/backend/internal/domain/llm"
	"seller-ops/backend/internal/domain/selection/research"
)

type stubReviewAnalysisLLM struct {
	mu       sync.Mutex
	provider string
	model    string
	calls    int
	fn       func(ctx context.Context, req domainllm.CompletionRequest) (domainllm.CompletionResult, error)
}

func (s *stubReviewAnalysisLLM) CompleteJSON(ctx context.Context, req domainllm.CompletionRequest) (domainllm.CompletionResult, error) {
	s.mu.Lock()
	s.calls++
	fn := s.fn
	s.mu.Unlock()
	return fn(ctx, req)
}

func (s *stubReviewAnalysisLLM) ProviderName() string { return s.provider }
func (s *stubReviewAnalysisLLM) ModelName() string    { return s.model }

type fakeReviewAnalysisRepo struct {
	ResearchRepo
	mu          sync.Mutex
	rec         *domain.ResearchAggregate
	competitors []domain.CompetitorRel
	reviews     []ReviewInsightDTO
	analyses    map[uint64]*ReviewAnalysisRecordDTO
	adoptions   []ReviewAnalysisAdoptionDTO
	auditLogs   map[string]*AuditLogEntry
	nextRevID   uint64
	nextAnaID   uint64
	nextAdpID   uint64
}

func newFakeReviewAnalysisRepo(targetASIN string, competitors []string) *fakeReviewAnalysisRepo {
	comps := make([]domain.CompetitorRel, len(competitors))
	for i, a := range competitors {
		comps[i] = domain.CompetitorRel{CompetitorASIN: a, Role: domain.RoleDirect, IsSelected: true, SortOrder: int32(i + 1)}
	}
	return &fakeReviewAnalysisRepo{
		rec: &domain.ResearchAggregate{
			ID:          10,
			WorkspaceID: 1,
			Marketplace: "US",
			TargetASIN:  targetASIN,
			Status:      domain.StatusInProgress,
			Version:     1,
		},
		competitors: comps,
		analyses:    map[uint64]*ReviewAnalysisRecordDTO{},
		auditLogs:   map[string]*AuditLogEntry{},
		nextRevID:   1000,
		nextAnaID:   1,
		nextAdpID:   1,
	}
}

func (r *fakeReviewAnalysisRepo) GetByID(_ context.Context, wsID uint64, marketplace string, id uint64) (*domain.ResearchAggregate, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.rec != nil && r.rec.WorkspaceID == wsID && r.rec.Marketplace == marketplace && r.rec.ID == id {
		cp := *r.rec
		return &cp, nil
	}
	return nil, nil
}

func (r *fakeReviewAnalysisRepo) GetByIDForUpdate(ctx context.Context, wsID uint64, marketplace string, id uint64) (*domain.ResearchAggregate, error) {
	rec, err := r.GetByID(ctx, wsID, marketplace, id)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, domain.NotFound("未找到对应的商品调研记录")
	}
	return rec, nil
}

func (r *fakeReviewAnalysisRepo) UpdateRecordVersioned(_ context.Context, rec *domain.ResearchAggregate, expectedVersion uint64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.rec.Version != expectedVersion {
		v := r.rec.Version
		return domain.Aborted(domain.ReasonVersionConflict, "conflict", &v)
	}
	cp := *rec
	r.rec = &cp
	return nil
}

func (r *fakeReviewAnalysisRepo) ListCompetitors(_ context.Context, _ uint64, _ string, _ uint64) ([]domain.CompetitorRel, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]domain.CompetitorRel, len(r.competitors))
	copy(out, r.competitors)
	return out, nil
}

func (r *fakeReviewAnalysisRepo) ListReviewInsights(_ context.Context, _ uint64, _ string, _ uint64) ([]ReviewInsightDTO, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]ReviewInsightDTO, len(r.reviews))
	copy(out, r.reviews)
	return out, nil
}

func (r *fakeReviewAnalysisRepo) GetReviewInsight(_ context.Context, _ uint64, _ string, _ uint64, insightID uint64) (*ReviewInsightDTO, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, item := range r.reviews {
		if item.ID == insightID {
			cp := item
			return &cp, nil
		}
	}
	return nil, nil
}

func (r *fakeReviewAnalysisRepo) SaveReviewInsight(_ context.Context, _ uint64, _ string, _ uint64, insight *ReviewInsightDTO) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if insight.ID == 0 {
		r.nextRevID++
		insight.ID = r.nextRevID
		if insight.Source == "" {
			insight.Source = domain.ReviewSourceManual
		}
		r.reviews = append(r.reviews, *insight)
		return nil
	}
	for i := range r.reviews {
		if r.reviews[i].ID == insight.ID {
			src := r.reviews[i].Source
			r.reviews[i] = *insight
			r.reviews[i].Source = src
			return nil
		}
	}
	return nil
}

func (r *fakeReviewAnalysisRepo) DeleteReviewInsight(_ context.Context, _ uint64, _ string, _ uint64, insightID uint64) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.reviews {
		if r.reviews[i].ID == insightID {
			r.reviews = append(r.reviews[:i], r.reviews[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}

func (r *fakeReviewAnalysisRepo) GetReviewAnalysisByRequestID(_ context.Context, _ uint64, _ string, _ uint64, requestID string) (*ReviewAnalysisRecordDTO, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, a := range r.analyses {
		if a.RequestID == requestID {
			cp := *a
			return &cp, nil
		}
	}
	return nil, nil
}

func (r *fakeReviewAnalysisRepo) GetReviewAnalysisByID(_ context.Context, _ uint64, _ string, _ uint64, analysisID uint64) (*ReviewAnalysisRecordDTO, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if a, ok := r.analyses[analysisID]; ok {
		cp := *a
		return &cp, nil
	}
	return nil, nil
}

func (r *fakeReviewAnalysisRepo) GetLatestSucceededReviewAnalysis(_ context.Context, _ uint64, _ string, _ uint64, asin string) (*ReviewAnalysisRecordDTO, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var best *ReviewAnalysisRecordDTO
	for _, a := range r.analyses {
		if a.ASIN != asin || a.Status != ReviewAnalysisStatusSucceeded {
			continue
		}
		if best == nil || a.CreatedAt.After(best.CreatedAt) || (a.CreatedAt.Equal(best.CreatedAt) && a.ID > best.ID) {
			cp := *a
			best = &cp
		}
	}
	return best, nil
}

func (r *fakeReviewAnalysisRepo) AcquireReviewAnalysisSlot(_ context.Context, _ uint64, _ string, _ uint64, rec *ReviewAnalysisRecordDTO, staleBefore time.Time) (*ReviewAnalysisRecordDTO, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, a := range r.analyses {
		if a.RequestID == rec.RequestID {
			cp := *a
			return &cp, false, nil
		}
		if rec.ActiveDedupeKey != nil && a.ActiveDedupeKey != nil && *a.ActiveDedupeKey == *rec.ActiveDedupeKey {
			if a.Status == ReviewAnalysisStatusRunning && a.CreatedAt.Before(staleBefore) {
				a.Status = ReviewAnalysisStatusUnknown
				a.ActiveDedupeKey = nil
				continue
			}
			cp := *a
			return &cp, false, nil
		}
	}
	id := r.nextAnaID
	r.nextAnaID++
	rec.ID = id
	cp := *rec
	r.analyses[id] = &cp
	return nil, true, nil
}

func (r *fakeReviewAnalysisRepo) CompleteReviewAnalysis(_ context.Context, _ uint64, _ string, _ uint64, analysisID uint64, update ReviewAnalysisCompletionUpdate) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	a, ok := r.analyses[analysisID]
	if !ok {
		return nil
	}
	a.Status = update.Status
	a.ActiveDedupeKey = nil
	if len(update.ResultJSON) > 0 {
		a.ResultJSON = append([]byte(nil), update.ResultJSON...)
	}
	a.ErrorMessage = update.ErrorMessage
	a.Provider = update.Provider
	a.Model = update.Model
	a.PromptTokens = update.PromptTokens
	a.CompletionTokens = update.CompletionTokens
	a.UpdatedAt = update.UpdatedAt
	return nil
}

func (r *fakeReviewAnalysisRepo) ListReviewAnalysisAdoptions(_ context.Context, _ uint64, _ string, _ uint64, analysisID uint64) ([]ReviewAnalysisAdoptionDTO, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]ReviewAnalysisAdoptionDTO, 0)
	for _, a := range r.adoptions {
		if a.AnalysisID == analysisID {
			out = append(out, a)
		}
	}
	return out, nil
}

func (r *fakeReviewAnalysisRepo) CreateReviewAnalysisAdoption(_ context.Context, _ uint64, _ string, _ uint64, adoption *ReviewAnalysisAdoptionDTO) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, existing := range r.adoptions {
		if existing.AnalysisID == adoption.AnalysisID && existing.CandidateID == adoption.CandidateID {
			return true, nil
		}
	}
	adoption.ID = r.nextAdpID
	r.nextAdpID++
	r.adoptions = append(r.adoptions, *adoption)
	return false, nil
}

type fakeReviewAnalysisAudit struct {
	repo *fakeReviewAnalysisRepo
}

func (a *fakeReviewAnalysisAudit) GetByOperationID(_ context.Context, _ uint64, _ string, _ uint64, opID string) (*AuditLogEntry, error) {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	if e, ok := a.repo.auditLogs[opID]; ok {
		cp := *e
		return &cp, nil
	}
	return nil, nil
}

func (a *fakeReviewAnalysisAudit) CreateLog(_ context.Context, entry *AuditLogEntry) error {
	a.repo.mu.Lock()
	defer a.repo.mu.Unlock()
	cp := *entry
	a.repo.auditLogs[entry.OperationID] = &cp
	return nil
}

func (a *fakeReviewAnalysisAudit) ListLogs(_ context.Context, _ uint64, _ string, _ uint64, _ uint64, _ int) ([]AuditLogEntry, error) {
	return nil, nil
}

type fakeReviewAnalysisUoW struct {
	repo  *fakeReviewAnalysisRepo
	audit *fakeReviewAnalysisAudit
}

func (u *fakeReviewAnalysisUoW) Within(_ context.Context, fn func(Stores) error) error {
	return fn(Stores{Research: u.repo, Audit: u.audit})
}

func (u *fakeReviewAnalysisUoW) WithinReadOnly(_ context.Context, fn func(ReadStores) error) error {
	return fn(ReadStores{Research: u.repo, Audit: u.audit})
}

func int32Ptr(v int32) *int32 { return &v }

func TestPrepareReviewSamples_FilteringPrioritySamplingAndBudget(t *testing.T) {
	reviews := []ReviewInsightDTO{
		// Empty ASIN must be excluded
		{ID: 1, CompetitorASIN: "", InsightType: domain.InsightTypeReview, Rating: int32Ptr(1), SampleQuote: "Leaks water badly"},
		// Other ASIN must be excluded
		{ID: 2, CompetitorASIN: "B0OTHER001", InsightType: domain.InsightTypeReview, Rating: int32Ptr(1), SampleQuote: "Broken handle immediately"},
		// Non-review insight must be excluded
		{ID: 3, CompetitorASIN: "B0TARGET01", InsightType: domain.InsightTypePainPoint, Tag: "漏水", SampleQuote: "Leaks water"},
		// Trivial meaningless text must be filtered out of eligible
		{ID: 4, CompetitorASIN: "B0TARGET01", InsightType: domain.InsightTypeReview, Rating: int32Ptr(5), SampleQuote: "good"},
		// Prefer zh translation over en
		{ID: 5, CompetitorASIN: "B0TARGET01", InsightType: domain.InsightTypeReview, Rating: int32Ptr(2), HelpfulVotes: int32Ptr(10), ReviewDate: "2025-05-01", SampleQuote: "Original English", SampleQuoteZh: "中文译文优先显示，容易漏水"},
		// Unrated review
		{ID: 6, CompetitorASIN: "B0TARGET01", InsightType: domain.InsightTypeReview, Rating: nil, SampleQuote: "No rating attached but useful detail"},
	}

	// Default filter includes unrated; total=3 (IDs 4,5,6), eligible=2 (IDs 5,6)
	allRes := prepareReviewSamples(reviews, "B0TARGET01", ReviewAnalysisFilterDTO{}, defaultReviewPromptChars)
	if allRes.TotalCount != 3 || allRes.EligibleCount != 2 || len(allRes.Analyzed) != 2 {
		t.Fatalf("unexpected default counts: total=%d eligible=%d analyzed=%d", allRes.TotalCount, allRes.EligibleCount, len(allRes.Analyzed))
	}
	if allRes.Analyzed[0].ID != 5 || allRes.Analyzed[0].Lang != "zh" {
		t.Fatalf("expected ID 5 zh first, got %+v", allRes.Analyzed[0])
	}

	// Rating filter excludes unrated (ID 6)
	ranged := prepareReviewSamples(reviews, "B0TARGET01", ReviewAnalysisFilterDTO{MinRating: int32Ptr(1), MaxRating: int32Ptr(3)}, defaultReviewPromptChars)
	if ranged.TotalCount != 1 || ranged.EligibleCount != 1 || ranged.Analyzed[0].ID != 5 {
		t.Fatalf("expected only ID 5 in 1-3 star range, got %+v", ranged)
	}

	// >100 negative priority sampling: 60 low-star + 50 high-star + 10 unrated = 120 eligible
	var many []ReviewInsightDTO
	var id uint64 = 100
	for i := 0; i < 60; i++ {
		id++
		many = append(many, ReviewInsightDTO{ID: id, CompetitorASIN: "B0TARGET01", InsightType: domain.InsightTypeReview, Rating: int32Ptr(2), HelpfulVotes: int32Ptr(int32(i)), ReviewDate: "2025-01-01", SampleQuote: fmt.Sprintf("Negative review issue detail #%d", i)})
	}
	for i := 0; i < 50; i++ {
		id++
		many = append(many, ReviewInsightDTO{ID: id, CompetitorASIN: "B0TARGET01", InsightType: domain.InsightTypeReview, Rating: int32Ptr(5), HelpfulVotes: int32Ptr(int32(i + 100)), ReviewDate: "2025-02-01", SampleQuote: fmt.Sprintf("Positive review love detail #%d", i)})
	}
	for i := 0; i < 10; i++ {
		id++
		many = append(many, ReviewInsightDTO{ID: id, CompetitorASIN: "B0TARGET01", InsightType: domain.InsightTypeReview, Rating: nil, SampleQuote: fmt.Sprintf("Unrated review detail #%d", i)})
	}
	sampled := prepareReviewSamples(many, "B0TARGET01", ReviewAnalysisFilterDTO{}, defaultReviewPromptChars)
	if sampled.EligibleCount != 120 || len(sampled.Analyzed) != 100 || !sampled.NegativePrioritySampled {
		t.Fatalf("expected 120 eligible -> 100 negative priority sampled, got eligible=%d analyzed=%d flag=%v", sampled.EligibleCount, len(sampled.Analyzed), sampled.NegativePrioritySampled)
	}
	lowCount, highCount, unratedCount := 0, 0, 0
	for _, item := range sampled.Analyzed {
		if item.Rating == nil {
			unratedCount++
		} else if *item.Rating <= 3 {
			lowCount++
		} else {
			highCount++
		}
	}
	if lowCount != 60 || highCount != 40 || unratedCount != 0 {
		t.Fatalf("expected 60 low + 40 high + 0 unrated, got low=%d high=%d unrated=%d", lowCount, highCount, unratedCount)
	}

	// Budget trimming
	trimmed := prepareReviewSamples(many, "B0TARGET01", ReviewAnalysisFilterDTO{}, 300)
	if !trimmed.BudgetTrimmed || len(trimmed.Analyzed) >= 10 || len(trimmed.Analyzed) == 0 {
		t.Fatalf("expected budget trimmed sample, got analyzed=%d trimmed=%v note=%s", len(trimmed.Analyzed), trimmed.BudgetTrimmed, trimmed.SamplingNote)
	}
}

func TestAnalyzeRecoverAdoptAndCapacity(t *testing.T) {
	repo := newFakeReviewAnalysisRepo("B0TARGET01", []string{"B0COMP0001"})
	repo.reviews = []ReviewInsightDTO{
		{ID: 101, CompetitorASIN: "B0TARGET01", InsightType: domain.InsightTypeReview, Rating: int32Ptr(1), SampleQuoteZh: "杯盖密封圈很容易漏水，放包里全湿了"},
		{ID: 102, CompetitorASIN: "B0TARGET01", InsightType: domain.InsightTypeReview, Rating: int32Ptr(2), SampleQuote: "Lid leaks every time I tilt the bottle"},
		{ID: 103, CompetitorASIN: "B0TARGET01", InsightType: domain.InsightTypeReview, Rating: int32Ptr(5), SampleQuoteZh: "保温效果超棒，冰块放了一整天都没化"},
		{ID: 104, CompetitorASIN: "B0COMP0001", InsightType: domain.InsightTypeReview, Rating: int32Ptr(1), SampleQuoteZh: "竞品 B0COMP0001 的评论绝不能混入"},
		{ID: 105, CompetitorASIN: "", InsightType: domain.InsightTypeReview, Rating: int32Ptr(1), SampleQuoteZh: "空 ASIN 评论绝不能混入"},
	}

	uow := &fakeReviewAnalysisUoW{repo: repo, audit: &fakeReviewAnalysisAudit{repo: repo}}
	svc := NewService(uow, RealClock{})
	pt, ct := int32(512), int32(256)
	llmStub := &stubReviewAnalysisLLM{
		provider: "openai",
		model:    "gpt-4o-mini",
		fn: func(_ context.Context, req domainllm.CompletionRequest) (domainllm.CompletionResult, error) {
			if strings.Contains(req.Prompt, "B0COMP0001") || strings.Contains(req.Prompt, "空 ASIN") {
				t.Fatalf("prompt leaked other/empty ASIN review: %s", req.Prompt)
			}
			return domainllm.CompletionResult{
				Provider:         "openai",
				Model:            "gpt-4o-mini",
				PromptTokens:     &pt,
				CompletionTokens: &ct,
				Data: map[string]any{
					"summary": map[string]any{
						"overview":                   "整体保温表现好，但杯盖密封性是主要差评来源。",
						"user_profile_and_scenarios": "通勤与户外人群。",
						"differentiation_advice":     "升级双层硅胶密封圈。",
					},
					"pain_points": []any{
						// Includes fabricated ID 9999 and duplicate 101 -> server must filter 9999 and dedupe to [101, 102]
						map[string]any{
							"tag":                      "杯盖漏水",
							"evidence_review_ids":      []any{float64(101), float64(102), float64(101), float64(9999), float64(104)},
							"representative_review_id": float64(101),
							"action_advice":            "更换更厚硅胶圈并增加防漏测试",
						},
						// Only fabricated evidence -> must be dropped
						map[string]any{
							"tag":                      "伪造痛点",
							"evidence_review_ids":      []any{float64(8888)},
							"representative_review_id": float64(8888),
							"action_advice":            "应被剔除",
						},
					},
					"delight_points": []any{
						map[string]any{
							"tag":                      "长效保温",
							"evidence_review_ids":      []any{float64(103)},
							"representative_review_id": float64(103),
							"action_advice":            "在主图和五点突出 24 小时保冷测试",
						},
					},
				},
			}, nil
		},
	}
	svc.SetLLMClient(llmStub)

	actor := Actor{WorkspaceID: 1, UserID: 7, ActorID: "u7", DisplayName: "Tester", Role: "owner"}

	// 1. Unknown ASIN rejected
	if _, err := svc.AnalyzeResearchReviews(context.Background(), actor, AnalyzeResearchReviewsInput{
		Marketplace: "US", ResearchID: 10, ASIN: "B0UNKNOWN1", RequestID: "req-bad",
	}); err == nil {
		t.Fatalf("expected non-member ASIN to be rejected")
	}

	// 2. Analyze target ASIN
	out, err := svc.AnalyzeResearchReviews(context.Background(), actor, AnalyzeResearchReviewsInput{
		Marketplace: "US", ResearchID: 10, ASIN: "B0TARGET01", RequestID: "req-1",
	})
	if err != nil {
		t.Fatalf("analyze failed: %v", err)
	}
	if out.Report.AnalyzedReviewCount != 3 || len(out.Report.PainPoints) != 1 || len(out.Report.DelightPoints) != 1 {
		t.Fatalf("unexpected report: %+v", out.Report)
	}
	pp := out.Report.PainPoints[0]
	if pp.MentionCount != 2 || pp.MentionRatioPct != 66.67 || pp.SampleQuote != "杯盖密封圈很容易漏水，放包里全湿了" || pp.SampleQuoteLang != "zh" {
		t.Fatalf("unexpected pain point normalization: %+v", pp)
	}

	// 3. Same request_id retry returns cached report without calling LLM again
	outRetry, err := svc.AnalyzeResearchReviews(context.Background(), actor, AnalyzeResearchReviewsInput{
		Marketplace: "US", ResearchID: 10, ASIN: "B0TARGET01", RequestID: "req-1",
	})
	if err != nil || !outRetry.Deduplicated || llmStub.calls != 1 {
		t.Fatalf("expected request_id dedup with 1 llm call, got err=%v dedup=%v calls=%d", err, outRetry.Deduplicated, llmStub.calls)
	}

	// 4. Add 500 raw reviews to prove curated insights are NOT blocked by raw review count
	for i := 0; i < 500; i++ {
		repo.reviews = append(repo.reviews, ReviewInsightDTO{
			ID: uint64(5000 + i), CompetitorASIN: "B0TARGET01", InsightType: domain.InsightTypeReview, SampleQuote: fmt.Sprintf("Extra review %d", i),
		})
	}

	// 5. Adopt with edited quote -> must mark [已编辑] and write source = "llm"
	editedQuote := "密封圈松动导致漏水"
	applyOut, err := svc.ApplyReviewAnalysisInsights(context.Background(), actor, ApplyReviewAnalysisInsightsInput{
		Meta:       MutationMetaInput{Marketplace: "US", ResearchID: 10, ExpectedVersion: 1, OperationID: "op-adopt-1"},
		AnalysisID: out.Report.ID,
		Candidates: []ApplyReviewAnalysisCandidateInput{
			{CandidateID: pp.CandidateID, SampleQuote: &editedQuote},
		},
	})
	if err != nil {
		t.Fatalf("apply insights failed even with 500 raw reviews: %v", err)
	}
	if len(applyOut.InsightIDs) != 1 || applyOut.Result.Version != 2 {
		t.Fatalf("unexpected apply result: %+v", applyOut)
	}
	adoptedInsight := applyOut.Insights[0]
	if adoptedInsight.Source != domain.ReviewSourceLLM || adoptedInsight.CompetitorASIN != "B0TARGET01" || !strings.HasPrefix(adoptedInsight.SampleQuote, reviewEditedQuotePrefix) {
		t.Fatalf("unexpected adopted insight: %+v", adoptedInsight)
	}

	// 6. Delete the adopted insight manually, then try adopting same candidate with NEW operation_id -> prevented!
	_, err = svc.DeleteReviewInsight(context.Background(), actor, DeleteReviewInsightInput{
		Meta:      MutationMetaInput{Marketplace: "US", ResearchID: 10, ExpectedVersion: 2, OperationID: "op-del-1"},
		InsightID: adoptedInsight.ID,
	})
	if err != nil {
		t.Fatalf("delete adopted insight failed: %v", err)
	}
	reAdoptOut, err := svc.ApplyReviewAnalysisInsights(context.Background(), actor, ApplyReviewAnalysisInsightsInput{
		Meta:       MutationMetaInput{Marketplace: "US", ResearchID: 10, ExpectedVersion: 3, OperationID: "op-adopt-2"},
		AnalysisID: out.Report.ID,
		Candidates: []ApplyReviewAnalysisCandidateInput{{CandidateID: pp.CandidateID}},
	})
	if err != nil {
		t.Fatalf("re-adopt call failed: %v", err)
	}
	if len(reAdoptOut.InsightIDs) != 0 || len(reAdoptOut.AlreadyAdoptedCandidates) != 1 || reAdoptOut.AlreadyAdoptedCandidates[0] != pp.CandidateID {
		t.Fatalf("expected duplicate adoption blocked even after manual delete, got %+v", reAdoptOut)
	}

	// 7. Delete original review 101 and recover latest report -> snapshot remains and deleted flag is true
	repo.DeleteReviewInsight(context.Background(), 1, "US", 10, 101)
	latest, err := svc.GetLatestReviewAnalysis(context.Background(), actor, GetLatestReviewAnalysisInput{
		Marketplace: "US", ResearchID: 10, ASIN: "B0TARGET01",
	})
	if err != nil || latest == nil {
		t.Fatalf("get latest failed: %v", err)
	}
	if !latest.PainPoints[0].RepresentativeReviewDeleted || latest.PainPoints[0].SampleQuote == "" || !latest.PainPoints[0].Adopted || !latest.PainPoints[0].AdoptedInsightDeleted {
		t.Fatalf("expected deleted review snapshot and retained adoption record, got %+v", latest.PainPoints[0])
	}

	// 8. Timeout results in status="unknown" without auto-retry
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	defer slog.SetDefault(prev)
	llmStub.fn = func(_ context.Context, req domainllm.CompletionRequest) (domainllm.CompletionResult, error) {
		if req.Timeout != 240*time.Second {
			t.Errorf("unexpected model budget %v", req.Timeout)
		}
		return domainllm.CompletionResult{}, &domainllm.Error{Kind: domainllm.ErrKindTimeout, Stage: "read_body", StatusCode: 200, Message: "private-marker", Cause: context.DeadlineExceeded}
	}
	timeoutOut, err := svc.AnalyzeResearchReviews(context.Background(), actor, AnalyzeResearchReviewsInput{
		Marketplace: "US", ResearchID: 10, ASIN: "B0TARGET01", RequestID: "req-timeout",
	})
	slog.SetDefault(prev)
	for _, field := range []string{"review_analysis.model_error", "read_body", "http_status", "model_ms", "total_ms", "save_ms", "unknown"} {
		if !strings.Contains(logs.String(), field) {
			t.Errorf("missing log field %s", field)
		}
	}
	if strings.Contains(logs.String(), "private-marker") {
		t.Error("raw upstream message logged")
	}
	if err != nil || timeoutOut.Report.Status != ReviewAnalysisStatusUnknown {
		t.Fatalf("expected unknown status on timeout, got err=%v status=%s", err, timeoutOut.Report.Status)
	}
}

func (r *fakeReviewAnalysisRepo) ListReviewIndex(ctx context.Context, ws uint64, m string, id uint64) ([]ReviewIndexRow, error) {
	rows, err := r.ListReviewInsights(ctx, ws, m, id)
	var out []ReviewIndexRow
	for _, v := range rows {
		out = append(out, ReviewIndexRow{ID: v.ID, SortOrder: v.SortOrder, InsightType: v.InsightType})
	}
	return out, err
}
