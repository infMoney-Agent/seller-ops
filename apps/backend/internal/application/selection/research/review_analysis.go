package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	domainllm "seller-ops/backend/internal/domain/llm"
	"seller-ops/backend/internal/domain/selection/research"
)

const (
	ReviewAnalysisStatusRunning   = "running"
	ReviewAnalysisStatusSucceeded = "succeeded"
	ReviewAnalysisStatusFailed    = "failed"
	ReviewAnalysisStatusUnknown   = "unknown"

	reviewAnalysisTotalBudget    = 270 * time.Second
	reviewAnalysisModelBudget    = 240 * time.Second
	reviewAnalysisPersistReserve = 5 * time.Second
	reviewAnalysisPersistTimeout = 5 * time.Second
	reviewAnalysisStaleWindow    = 300 * time.Second

	reviewMaxSamples         = 100
	reviewMaxBodyRunes       = 500
	defaultReviewPromptChars = 28000
	reviewMaxCandidatesEach  = 10
	reviewMaxEvidencesStored = 20
	reviewMaxSummaryRunes    = 1500
	reviewEditedQuotePrefix  = "[已编辑] "
)

// ReviewAnalysisFilterDTO 定义评论 AI 分析的星级区间筛选条件。
type ReviewAnalysisFilterDTO struct {
	MinRating *int32 `json:"min_rating,omitempty"`
	MaxRating *int32 `json:"max_rating,omitempty"`
}

// ReviewAnalysisRatingBucketDTO 定义筛选范围内的实际星级分布桶。
type ReviewAnalysisRatingBucketDTO struct {
	Rating int32 `json:"rating"`
	Count  int32 `json:"count"`
}

// ReviewAnalysisSummaryDTO 定义评论 AI 分析口碑摘要结构。
type ReviewAnalysisSummaryDTO struct {
	Overview               string                          `json:"overview"`
	UserProfileAndScenario string                          `json:"user_profile_and_scenarios"`
	DifferentiationAdvice  string                          `json:"differentiation_advice"`
	RatingDistribution     []ReviewAnalysisRatingBucketDTO `json:"rating_distribution,omitempty"`
}

// ReviewAnalysisEvidenceDTO 定义候选洞察关联的单条送审评论证据快照。
type ReviewAnalysisEvidenceDTO struct {
	ReviewID   uint64 `json:"review_id"`
	Quote      string `json:"quote"`
	QuoteLang  string `json:"quote_lang"`
	Rating     *int32 `json:"rating,omitempty"`
	ReviewDate string `json:"review_date,omitempty"`
	Deleted    bool   `json:"deleted,omitempty"`
}

// ReviewAnalysisCandidateDTO 定义单条 AI 候选痛点或爽点及采纳状态。
type ReviewAnalysisCandidateDTO struct {
	CandidateID                 string                      `json:"candidate_id"`
	InsightType                 string                      `json:"insight_type"`
	Tag                         string                      `json:"tag"`
	MentionCount                int32                       `json:"mention_count"`
	MentionRatioPct             float64                     `json:"mention_ratio_pct"`
	SampleQuote                 string                      `json:"sample_quote"`
	SampleQuoteLang             string                      `json:"sample_quote_lang"`
	RepresentativeReviewID      uint64                      `json:"representative_review_id"`
	RepresentativeReviewDeleted bool                        `json:"representative_review_deleted,omitempty"`
	EvidenceReviewIDs           []uint64                    `json:"evidence_review_ids"`
	Evidences                   []ReviewAnalysisEvidenceDTO `json:"evidences"`
	ActionAdvice                string                      `json:"action_advice"`
	Adopted                     bool                        `json:"adopted,omitempty"`
	AdoptedInsightID            *uint64                     `json:"adopted_insight_id,omitempty"`
	AdoptedInsightDeleted       bool                        `json:"adopted_insight_deleted,omitempty"`
	AdoptedAt                   *time.Time                  `json:"adopted_at,omitempty"`
}

// ReviewAnalysisResultPayload 定义持久化在 result_json 中的结构化报告内容。
type ReviewAnalysisResultPayload struct {
	SamplingNote  string                       `json:"sampling_note,omitempty"`
	Summary       ReviewAnalysisSummaryDTO     `json:"summary"`
	PainPoints    []ReviewAnalysisCandidateDTO `json:"pain_points"`
	DelightPoints []ReviewAnalysisCandidateDTO `json:"delight_points"`
}

// ReviewAnalysisRecordDTO 定义持久化层的评论 AI 分析报告记录。
type ReviewAnalysisRecordDTO struct {
	ID                  uint64
	WorkspaceID         uint64
	Marketplace         string
	ResearchID          uint64
	ASIN                string
	RequestID           string
	Status              string
	ActiveDedupeKey     *string
	FilterJSON          []byte
	SampleFingerprint   string
	TotalReviewCount    int32
	EligibleReviewCount int32
	AnalyzedReviewCount int32
	ResultJSON          []byte
	ErrorMessage        string
	Provider            string
	Model               string
	PromptTokens        *int32
	CompletionTokens    *int32
	CreatedBy           string
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// ReviewAnalysisCompletionUpdate 定义分析结束时的状态更新字段。
type ReviewAnalysisCompletionUpdate struct {
	Status           string
	ResultJSON       []byte
	ErrorMessage     string
	Provider         string
	Model            string
	PromptTokens     *int32
	CompletionTokens *int32
	UpdatedAt        time.Time
}

// ReviewAnalysisAdoptionDTO 定义分析报告候选项与已采纳洞察的关联记录。
type ReviewAnalysisAdoptionDTO struct {
	ID          uint64
	AnalysisID  uint64
	CandidateID string
	InsightID   uint64
	AdoptedBy   string
	AdoptedAt   time.Time
}

// ReviewAnalysisReportDTO 定义对外返回的完整评论 AI 分析报告视图。
type ReviewAnalysisReportDTO struct {
	ID                  uint64
	ASIN                string
	RequestID           string
	Status              string
	Filter              ReviewAnalysisFilterDTO
	TotalReviewCount    int32
	EligibleReviewCount int32
	AnalyzedReviewCount int32
	SamplingNote        string
	Summary             ReviewAnalysisSummaryDTO
	PainPoints          []ReviewAnalysisCandidateDTO
	DelightPoints       []ReviewAnalysisCandidateDTO
	Provider            string
	Model               string
	PromptTokens        *int32
	CompletionTokens    *int32
	ErrorMessage        string
	CreatedAt           time.Time
}

// AnalyzeResearchReviewsInput 定义发起评论 AI 分析的输入参数。
type AnalyzeResearchReviewsInput struct {
	Marketplace string
	ResearchID  uint64
	ASIN        string
	MinRating   *int32
	MaxRating   *int32
	RequestID   string
}

// AnalyzeResearchReviewsOutput 定义发起评论 AI 分析的返回结果。
type AnalyzeResearchReviewsOutput struct {
	Report       ReviewAnalysisReportDTO
	InProgress   bool
	Deduplicated bool
}

// GetLatestReviewAnalysisInput 定义获取单商品最近一次评论 AI 分析报告的输入参数。
type GetLatestReviewAnalysisInput struct {
	Marketplace string
	ResearchID  uint64
	ASIN        string
}

// ApplyReviewAnalysisCandidateInput 定义采纳单个候选项时允许覆盖的字段。
type ApplyReviewAnalysisCandidateInput struct {
	CandidateID  string
	Tag          *string
	SampleQuote  *string
	ActionAdvice *string
}

// ApplyReviewAnalysisInsightsInput 定义批量采纳 AI 候选洞察的输入参数。
type ApplyReviewAnalysisInsightsInput struct {
	Meta       MutationMetaInput
	AnalysisID uint64
	Candidates []ApplyReviewAnalysisCandidateInput
}

// ApplyReviewAnalysisInsightsOutput 定义批量采纳 AI 候选洞察的返回结果。
type ApplyReviewAnalysisInsightsOutput struct {
	Result                   MutationResultDTO
	InsightIDs               []uint64
	AlreadyAdoptedCandidates []string
	Insights                 []ReviewInsightDTO
}

type preparedReviewSample struct {
	ID           uint64
	Text         string
	Lang         string
	Rating       *int32
	HelpfulVotes int32
	ReviewDate   string
	ParsedDate   *time.Time
}

// SetReviewPromptMaxChars 设置评论送审字符预算（主要供测试覆盖预算裁剪逻辑）。
func (s *Service) SetReviewPromptMaxChars(maxChars int) {
	s.reviewPromptMaxChars = maxChars
}

// AnalyzeResearchReviews 对调研中指定单个商品的已归属原始评论执行 AI 分析并持久化报告。
func (s *Service) AnalyzeResearchReviews(ctx context.Context, actor Actor, in AnalyzeResearchReviewsInput) (*AnalyzeResearchReviewsOutput, error) {
	if err := requireWriteAccess(actor); err != nil {
		return nil, err
	}
	spec, err := domain.NormalizeMarketplace(in.Marketplace)
	if err != nil {
		return nil, err
	}
	if in.ResearchID == 0 {
		return nil, domain.InvalidArgument("research_id 无效", domain.FieldViolation{Field: "key.research_id", Description: "必须为正整数"})
	}
	normASIN, err := domain.NormalizeASIN(in.ASIN)
	if err != nil {
		return nil, domain.InvalidArgument("必须指定单个有效的商品 ASIN", domain.FieldViolation{Field: "asin", Description: "须为 10 位字母数字 ASIN"})
	}
	reqID := strings.TrimSpace(in.RequestID)
	if reqID == "" || len(reqID) > 64 {
		return nil, domain.InvalidArgument("分析请求 ID 无效", domain.FieldViolation{Field: "request_id", Description: "长度须在 1..64 之间"})
	}
	filter, err := normalizeReviewAnalysisFilter(in.MinRating, in.MaxRating)
	if err != nil {
		return nil, err
	}

	// 应用总预算 270 秒
	started := time.Now()
	totalCtx, totalCancel := context.WithTimeout(ctx, reviewAnalysisTotalBudget)
	defer totalCancel()

	// 阶段 1：只读校验调研归属、检查同 request_id 已有记录、读取并筛选指定商品评论
	var (
		revision      uint64
		existingByReq *ReviewAnalysisRecordDTO
		allReviews    []ReviewInsightDTO
	)
	err = s.uow.WithinReadOnly(totalCtx, func(st ReadStores) error {
		rec, err := st.Research.GetByID(totalCtx, actor.WorkspaceID, spec.Code, in.ResearchID)
		if err != nil {
			return err
		}
		if rec == nil {
			return domain.NotFound("未找到对应的商品调研记录")
		}
		if rec.Archived || rec.ID != in.ResearchID {
			return scopeConflict()
		}
		revision = rec.Version
		if err := ensureASINAnalyzable(totalCtx, st.Research, actor.WorkspaceID, spec.Code, rec, normASIN); err != nil {
			return err
		}
		existingByReq, err = st.Research.GetReviewAnalysisByRequestID(totalCtx, actor.WorkspaceID, spec.Code, in.ResearchID, reqID)
		if err != nil {
			return err
		}
		allReviews, _, err = roundReviews(totalCtx, st.Research, actor.WorkspaceID, spec.Code, rec, nil)
		return err
	})
	if err != nil {
		return nil, err
	}

	reviewSet := make(map[uint64]struct{}, len(allReviews))
	for _, r := range allReviews {
		reviewSet[r.ID] = struct{}{}
	}

	// 同一 request_id 重试：直接返回已有报告或进行中状态，不重复发起付费调用
	if existingByReq != nil {
		var adoptions []ReviewAnalysisAdoptionDTO
		if existingByReq.Status == ReviewAnalysisStatusSucceeded {
			_ = s.uow.WithinReadOnly(totalCtx, func(st ReadStores) error {
				adoptions, _ = st.Research.ListReviewAnalysisAdoptions(totalCtx, actor.WorkspaceID, spec.Code, in.ResearchID, existingByReq.ID)
				return nil
			})
		}
		report := buildReviewAnalysisReportView(existingByReq, adoptions, reviewSet)
		return &AnalyzeResearchReviewsOutput{
			Report:       report,
			InProgress:   existingByReq.Status == ReviewAnalysisStatusRunning,
			Deduplicated: true,
		}, nil
	}

	if s.llmClient == nil {
		return nil, domain.Unavailable("尚未配置评论 AI 分析模型客户端", nil)
	}

	// 筛选、清洗、抽样与预算裁剪
	promptMaxChars := s.reviewPromptMaxChars
	if promptMaxChars <= 0 {
		promptMaxChars = defaultReviewPromptChars
	}
	sampled := prepareReviewSamples(allReviews, normASIN, filter, promptMaxChars)
	if sampled.EligibleCount == 0 {
		return nil, domain.InvalidArgument("当前商品在所选星级范围内没有可用于分析的有效原始评论，请放宽条件或先采集并归属评论")
	}

	filterBytes := marshalJSON(filter)
	fingerprint := computeSampleFingerprint(normASIN, filterBytes, sampled.Analyzed)
	providerName := strings.TrimSpace(s.llmClient.ProviderName())
	modelName := strings.TrimSpace(s.llmClient.ModelName())
	dedupeKey := computeActiveDedupeKey(actor.WorkspaceID, spec.Code, in.ResearchID, normASIN, filterBytes, fingerprint, providerName, modelName)

	// 原子占用并发分析槽位（独立短事务，不持有调研根锁）
	now := s.clock.Now().UTC()
	staleBefore := now.Add(-reviewAnalysisStaleWindow)
	pendingRec := &ReviewAnalysisRecordDTO{
		WorkspaceID:         actor.WorkspaceID,
		Marketplace:         spec.Code,
		ResearchID:          in.ResearchID,
		ASIN:                normASIN,
		RequestID:           reqID,
		Status:              ReviewAnalysisStatusRunning,
		ActiveDedupeKey:     &dedupeKey,
		FilterJSON:          filterBytes,
		SampleFingerprint:   fingerprint,
		TotalReviewCount:    sampled.TotalCount,
		EligibleReviewCount: sampled.EligibleCount,
		AnalyzedReviewCount: int32(len(sampled.Analyzed)),
		Provider:            providerName,
		Model:               modelName,
		CreatedBy:           actor.ActorID,
		CreatedAt:           now,
		UpdatedAt:           now,
	}

	var (
		conflictRec *ReviewAnalysisRecordDTO
		acquired    bool
	)
	err = s.uow.Within(totalCtx, func(st Stores) error {
		var aerr error
		conflictRec, acquired, aerr = st.Research.AcquireReviewAnalysisSlot(totalCtx, actor.WorkspaceID, spec.Code, in.ResearchID, pendingRec, staleBefore)
		return aerr
	})
	if err != nil {
		return nil, err
	}
	if !acquired && conflictRec != nil {
		var adoptions []ReviewAnalysisAdoptionDTO
		if conflictRec.Status == ReviewAnalysisStatusSucceeded {
			_ = s.uow.WithinReadOnly(totalCtx, func(st ReadStores) error {
				adoptions, _ = st.Research.ListReviewAnalysisAdoptions(totalCtx, actor.WorkspaceID, spec.Code, in.ResearchID, conflictRec.ID)
				return nil
			})
		}
		report := buildReviewAnalysisReportView(conflictRec, adoptions, reviewSet)
		return &AnalyzeResearchReviewsOutput{
			Report:       report,
			InProgress:   conflictRec.Status == ReviewAnalysisStatusRunning,
			Deduplicated: true,
		}, nil
	}

	// 阶段 2：在无数据库事务与无根锁状态下调用模型（受 240 秒模型预算及总预算剩余时间双重约束）
	modelBudget := reviewAnalysisModelBudget
	if deadline, ok := totalCtx.Deadline(); ok {
		remaining := time.Until(deadline) - reviewAnalysisPersistReserve
		if remaining <= 0 {
			remaining = time.Second
		}
		if remaining < modelBudget {
			modelBudget = remaining
		}
	}
	llmCtx, llmCancel := context.WithTimeout(totalCtx, modelBudget)
	systemPrompt, userPrompt := buildReviewAnalysisPrompts(normASIN, filter, sampled)
	logger := slog.With("analysis_id", pendingRec.ID, "research_id", in.ResearchID, "asin", normASIN, "provider", providerName, "model", modelName, "samples", len(sampled.Analyzed), "eligible", sampled.EligibleCount, "budget_ms", modelBudget.Milliseconds())
	logger.InfoContext(ctx, "review_analysis.start", "prepare_ms", time.Since(started).Milliseconds())
	modelStart := time.Now()
	llmRes, llmErr := s.llmClient.CompleteJSON(llmCtx, domainllm.CompletionRequest{
		System:      systemPrompt,
		Prompt:      userPrompt,
		Temperature: 0.2,
		MaxTokens:   4096,
		Timeout:     modelBudget,
	})
	modelEnd := time.Now()
	llmCancel()
	logger = logger.With("model_ms", modelEnd.Sub(modelStart).Milliseconds(), "prompt_tokens", llmRes.PromptTokens, "completion_tokens", llmRes.CompletionTokens)
	if llmErr != nil {
		var detail *domainllm.Error
		if errors.As(llmErr, &detail) {
			logger = logger.With("error_kind", detail.Kind, "http_status", detail.StatusCode, "error_stage", detail.Stage, "cause_type", fmt.Sprintf("%T", detail.Cause))
		}
		logger.WarnContext(ctx, "review_analysis.model_error", "error_type", fmt.Sprintf("%T", llmErr), "deadline_exceeded", errors.Is(llmCtx.Err(), context.DeadlineExceeded))
	}

	// 阶段 3：落库结果或失败/未知状态（使用独立短超时确保状态持久化）
	finishTime := s.clock.Now().UTC()
	persistCtx, persistCancel := context.WithTimeout(context.WithoutCancel(ctx), reviewAnalysisPersistTimeout)
	defer persistCancel()
	persist := func(status string, fn func(Stores) error) error {
		begin := time.Now()
		saveErr := s.uow.Within(persistCtx, fn)
		done := logger.With("status", status, "postprocess_ms", begin.Sub(modelEnd).Milliseconds(), "save_ms", time.Since(begin).Milliseconds(), "total_ms", time.Since(started).Milliseconds())
		if saveErr != nil {
			done.ErrorContext(ctx, "review_analysis.save_error", "error_type", fmt.Sprintf("%T", saveErr), "deadline_exceeded", errors.Is(saveErr, context.DeadlineExceeded))
		} else {
			done.InfoContext(ctx, "review_analysis.saved")
		}
		return saveErr
	}

	if llmErr != nil {
		if domainllm.IsKind(llmErr, domainllm.ErrKindTimeout) || errors.Is(llmCtx.Err(), context.DeadlineExceeded) {
			errMsg := "模型分析超时，上游执行结果未知；请稍后刷新查看或手动重试（系统不会自动重复扣费调用）"
			_ = persist(ReviewAnalysisStatusUnknown, func(st Stores) error {
				return st.Research.CompleteReviewAnalysis(persistCtx, actor.WorkspaceID, spec.Code, in.ResearchID, pendingRec.ID, ReviewAnalysisCompletionUpdate{
					Status:       ReviewAnalysisStatusUnknown,
					ErrorMessage: errMsg,
					Provider:     providerName,
					Model:        modelName,
					UpdatedAt:    finishTime,
				})
			})
			pendingRec.Status = ReviewAnalysisStatusUnknown
			pendingRec.ErrorMessage = errMsg
			pendingRec.UpdatedAt = finishTime
			return &AnalyzeResearchReviewsOutput{
				Report:       buildReviewAnalysisReportView(pendingRec, nil, reviewSet),
				InProgress:   false,
				Deduplicated: false,
			}, nil
		}

		errMsg, domainErr := classifyReviewLLMError(llmErr)
		_ = persist(ReviewAnalysisStatusFailed, func(st Stores) error {
			return st.Research.CompleteReviewAnalysis(persistCtx, actor.WorkspaceID, spec.Code, in.ResearchID, pendingRec.ID, ReviewAnalysisCompletionUpdate{
				Status:       ReviewAnalysisStatusFailed,
				ErrorMessage: truncateRunes(errMsg, 500),
				Provider:     providerName,
				Model:        modelName,
				UpdatedAt:    finishTime,
			})
		})
		return nil, domainErr
	}

	payload, normErr := validateAndBuildReviewAnalysisPayload(normASIN, sampled, llmRes.Data)
	if normErr != nil {
		logger.WarnContext(ctx, "review_analysis.invalid_result", "error_type", fmt.Sprintf("%T", normErr))
		errMsg := truncateRunes(normErr.Error(), 500)
		_ = persist(ReviewAnalysisStatusFailed, func(st Stores) error {
			return st.Research.CompleteReviewAnalysis(persistCtx, actor.WorkspaceID, spec.Code, in.ResearchID, pendingRec.ID, ReviewAnalysisCompletionUpdate{
				Status:           ReviewAnalysisStatusFailed,
				ErrorMessage:     errMsg,
				Provider:         fallbackString(llmRes.Provider, providerName),
				Model:            fallbackString(llmRes.Model, modelName),
				PromptTokens:     llmRes.PromptTokens,
				CompletionTokens: llmRes.CompletionTokens,
				UpdatedAt:        finishTime,
			})
		})
		return nil, domain.Unavailable("模型返回的分析结果不符合结构要求: "+normErr.Error(), normErr)
	}

	resultBytes := marshalJSON(payload)
	actualProvider := fallbackString(llmRes.Provider, providerName)
	actualModel := fallbackString(llmRes.Model, modelName)
	stale := false
	if err := persist(ReviewAnalysisStatusSucceeded, func(st Stores) error {
		rec, e := st.Research.GetByIDForUpdate(persistCtx, actor.WorkspaceID, spec.Code, in.ResearchID)
		if e != nil {
			return e
		}
		stale = reviewScopeChanged(rec, in.ResearchID, revision)
		if !stale {
			current, _, e := roundReviews(persistCtx, st.Research, actor.WorkspaceID, spec.Code, rec, nil)
			if e != nil {
				return e
			}
			fresh := prepareReviewSamples(current, normASIN, filter, promptMaxChars)
			stale = computeSampleFingerprint(normASIN, filterBytes, fresh.Analyzed) != fingerprint
		}
		if stale {
			return st.Research.CompleteReviewAnalysis(persistCtx, actor.WorkspaceID, spec.Code, in.ResearchID, pendingRec.ID, ReviewAnalysisCompletionUpdate{Status: ReviewAnalysisStatusFailed, ErrorMessage: "分析期间调研或评论已变化，请重新分析", UpdatedAt: finishTime})
		}

		return st.Research.CompleteReviewAnalysis(persistCtx, actor.WorkspaceID, spec.Code, in.ResearchID, pendingRec.ID, ReviewAnalysisCompletionUpdate{
			Status:           ReviewAnalysisStatusSucceeded,
			ResultJSON:       resultBytes,
			Provider:         actualProvider,
			Model:            actualModel,
			PromptTokens:     llmRes.PromptTokens,
			CompletionTokens: llmRes.CompletionTokens,
			UpdatedAt:        finishTime,
		})
	}); err != nil {
		return nil, err
	}

	if stale {
		return nil, scopeConflict()
	}
	pendingRec.Status = ReviewAnalysisStatusSucceeded
	pendingRec.ResultJSON = resultBytes
	pendingRec.Provider = actualProvider
	pendingRec.Model = actualModel
	pendingRec.PromptTokens = llmRes.PromptTokens
	pendingRec.CompletionTokens = llmRes.CompletionTokens
	pendingRec.UpdatedAt = finishTime

	return &AnalyzeResearchReviewsOutput{
		Report:       buildReviewAnalysisReportView(pendingRec, nil, reviewSet),
		InProgress:   false,
		Deduplicated: false,
	}, nil
}

// GetLatestReviewAnalysis 获取当前调研中指定商品最近一条成功的 AI 评论分析报告及采纳状态。
func (s *Service) GetLatestReviewAnalysis(ctx context.Context, actor Actor, in GetLatestReviewAnalysisInput) (*ReviewAnalysisReportDTO, error) {
	if err := requireReadAccess(actor); err != nil {
		return nil, err
	}
	spec, err := domain.NormalizeMarketplace(in.Marketplace)
	if err != nil {
		return nil, err
	}
	if in.ResearchID == 0 {
		return nil, domain.InvalidArgument("research_id 无效", domain.FieldViolation{Field: "key.research_id", Description: "必须为正整数"})
	}
	normASIN, err := domain.NormalizeASIN(in.ASIN)
	if err != nil {
		return nil, domain.InvalidArgument("必须指定单个有效的商品 ASIN", domain.FieldViolation{Field: "asin", Description: "须为 10 位字母数字 ASIN"})
	}

	var (
		latest     *ReviewAnalysisRecordDTO
		adoptions  []ReviewAnalysisAdoptionDTO
		allReviews []ReviewIndexRow
	)
	err = s.uow.WithinReadOnly(ctx, func(st ReadStores) error {
		rec, err := st.Research.GetByID(ctx, actor.WorkspaceID, spec.Code, in.ResearchID)
		if err != nil {
			return err
		}
		if rec == nil {
			return domain.NotFound("未找到对应的商品调研记录")
		}
		if err := ensureASINAnalyzable(ctx, st.Research, actor.WorkspaceID, spec.Code, rec, normASIN); err != nil {
			return err
		}
		latest, err = st.Research.GetLatestSucceededReviewAnalysis(ctx, actor.WorkspaceID, spec.Code, in.ResearchID, normASIN)
		if err != nil || latest == nil {
			return err
		}
		adoptions, err = st.Research.ListReviewAnalysisAdoptions(ctx, actor.WorkspaceID, spec.Code, in.ResearchID, latest.ID)
		if err != nil {
			return err
		}
		allReviews, err = st.Research.ListReviewIndex(ctx, actor.WorkspaceID, spec.Code, in.ResearchID)
		return err
	})
	if err != nil {
		return nil, err
	}
	if latest == nil {
		return nil, nil
	}

	reviewSet := make(map[uint64]struct{}, len(allReviews))
	for _, r := range allReviews {
		reviewSet[r.ID] = struct{}{}
	}
	report := buildReviewAnalysisReportView(latest, adoptions, reviewSet)
	return &report, nil
}

// ApplyReviewAnalysisInsights 在单个调研根事务中批量采纳 AI 候选痛点/爽点到评论洞察列表。
func (s *Service) ApplyReviewAnalysisInsights(ctx context.Context, actor Actor, in ApplyReviewAnalysisInsightsInput) (*ApplyReviewAnalysisInsightsOutput, error) {
	if in.AnalysisID == 0 {
		return nil, domain.InvalidArgument("analysis_id 不能为空", domain.FieldViolation{Field: "analysis_id", Description: "必须为正整数"})
	}
	if len(in.Candidates) == 0 {
		return nil, domain.InvalidArgument("请至少选择一条候选项进行采纳", domain.FieldViolation{Field: "candidates", Description: "不能为空"})
	}

	// 规范化请求候选项列表并去重，供幂等哈希与后续处理
	dedupReq := make([]ApplyReviewAnalysisCandidateInput, 0, len(in.Candidates))
	seenCand := make(map[string]struct{}, len(in.Candidates))
	for _, item := range in.Candidates {
		cid := strings.TrimSpace(item.CandidateID)
		if cid == "" {
			return nil, domain.InvalidArgument("候选项 ID 不能为空", domain.FieldViolation{Field: "candidates.candidate_id", Description: "必填"})
		}
		if _, ok := seenCand[cid]; ok {
			continue
		}
		seenCand[cid] = struct{}{}
		item.CandidateID = cid
		dedupReq = append(dedupReq, item)
	}

	var (
		createdInsightIDs []uint64
		alreadyAdoptedIDs []string
		createdInsights   []ReviewInsightDTO
		executedMutation  bool
	)

	res, err := s.runRootMutation(ctx, actor, in.Meta, "ApplyReviewAnalysisInsights", map[string]any{
		"analysis_id": in.AnalysisID,
		"candidates":  dedupReq,
	}, func(st Stores, rec *domain.ResearchAggregate, now time.Time) (any, any, error) {
		executedMutation = true
		analysis, err := st.Research.GetReviewAnalysisByID(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID, in.AnalysisID)
		if err != nil {
			return nil, nil, err
		}
		if analysis == nil {
			return nil, nil, domain.NotFound("指定的 AI 分析报告不存在")
		}
		if analysis.Status != ReviewAnalysisStatusSucceeded {
			return nil, nil, domain.FailedPrecondition("ANALYSIS_NOT_READY", "仅支持从已完成的分析报告采纳候选项")
		}
		if err := ensureASINAnalyzable(ctx, st.Research, actor.WorkspaceID, rec.Marketplace, rec, analysis.ASIN); err != nil {
			return nil, nil, err
		}

		var payload ReviewAnalysisResultPayload
		if err := json.Unmarshal(analysis.ResultJSON, &payload); err != nil {
			return nil, nil, domain.Internal("解析分析报告内容失败", err)
		}
		candMap := make(map[string]ReviewAnalysisCandidateDTO, len(payload.PainPoints)+len(payload.DelightPoints))
		for _, c := range payload.PainPoints {
			candMap[c.CandidateID] = c
		}
		for _, c := range payload.DelightPoints {
			candMap[c.CandidateID] = c
		}

		existingAdoptions, err := st.Research.ListReviewAnalysisAdoptions(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID, analysis.ID)
		if err != nil {
			return nil, nil, err
		}
		adoptedMap := make(map[string]ReviewAnalysisAdoptionDTO, len(existingAdoptions))
		for _, a := range existingAdoptions {
			adoptedMap[a.CandidateID] = a
		}

		existingRows, err := st.Research.ListReviewIndex(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID)
		if err != nil {
			return nil, nil, err
		}
		var maxOrder int32
		curatedCount := 0
		for _, r := range existingRows {
			if r.SortOrder > maxOrder {
				maxOrder = r.SortOrder
			}
			if r.InsightType != domain.InsightTypeReview {
				curatedCount++
			}
		}

		type pendingAdoption struct {
			candidateID string
			input       domain.ReviewInsightInput
		}
		toCreate := make([]pendingAdoption, 0, len(dedupReq))
		for _, reqItem := range dedupReq {
			cand, ok := candMap[reqItem.CandidateID]
			if !ok {
				return nil, nil, domain.InvalidArgument("候选项不存在于该分析报告中: "+reqItem.CandidateID, domain.FieldViolation{
					Field:       "candidates.candidate_id",
					Description: "无效候选项",
				})
			}
			if _, already := adoptedMap[reqItem.CandidateID]; already {
				alreadyAdoptedIDs = append(alreadyAdoptedIDs, reqItem.CandidateID)
				continue
			}

			tag := cand.Tag
			if reqItem.Tag != nil {
				tag = strings.TrimSpace(*reqItem.Tag)
			}
			quote := cand.SampleQuote
			if reqItem.SampleQuote != nil {
				edited := strings.TrimSpace(*reqItem.SampleQuote)
				if edited != "" && edited != strings.TrimSpace(cand.SampleQuote) {
					if !strings.HasPrefix(edited, reviewEditedQuotePrefix) {
						quote = reviewEditedQuotePrefix + edited
					} else {
						quote = edited
					}
				} else if edited != "" {
					quote = edited
				}
			}
			advice := cand.ActionAdvice
			if reqItem.ActionAdvice != nil {
				advice = strings.TrimSpace(*reqItem.ActionAdvice)
			}

			normIn, verr := domain.ValidateAndNormalizeReviewInsightInput(domain.ReviewInsightInput{
				CompetitorASIN:  analysis.ASIN,
				InsightType:     cand.InsightType,
				Tag:             tag,
				MentionCount:    cand.MentionCount,
				MentionRatioPct: cand.MentionRatioPct,
				SampleQuote:     quote,
				ActionAdvice:    advice,
			})
			if verr != nil {
				return nil, nil, verr
			}
			toCreate = append(toCreate, pendingAdoption{
				candidateID: reqItem.CandidateID,
				input:       normIn,
			})
		}

		if curatedCount+len(toCreate) > domain.MaxCuratedInsightsPerResearch {
			return nil, nil, domain.InvalidArgument("单条调研最多保存 100 条评论洞察", domain.FieldViolation{
				Field:       "candidates",
				Description: fmt.Sprintf("当前已有 %d 条洞察，新增 %d 条将超出 100 条上限", curatedCount, len(toCreate)),
			})
		}

		adoptedRecords := make([]map[string]any, 0, len(toCreate))
		for _, item := range toCreate {
			maxOrder++
			dto := ReviewInsightDTO{
				SortOrder:       maxOrder,
				CompetitorASIN:  item.input.CompetitorASIN,
				InsightType:     item.input.InsightType,
				Tag:             item.input.Tag,
				MentionCount:    item.input.MentionCount,
				MentionRatioPct: item.input.MentionRatioPct,
				SampleQuote:     item.input.SampleQuote,
				ActionAdvice:    item.input.ActionAdvice,
				Source:          domain.ReviewSourceLLM,
				CreatedAt:       now,
				UpdatedAt:       now,
			}
			if err := st.Research.SaveReviewInsight(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID, &dto); err != nil {
				return nil, nil, err
			}
			already, err := st.Research.CreateReviewAnalysisAdoption(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID, &ReviewAnalysisAdoptionDTO{
				AnalysisID:  analysis.ID,
				CandidateID: item.candidateID,
				InsightID:   dto.ID,
				AdoptedBy:   actor.ActorID,
				AdoptedAt:   now,
			})
			if err != nil {
				return nil, nil, err
			}
			if already {
				// 并发保护触发：删除刚刚创建的重复洞察，并记入已采纳列表
				_, _ = st.Research.DeleteReviewInsight(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID, dto.ID)
				alreadyAdoptedIDs = append(alreadyAdoptedIDs, item.candidateID)
				continue
			}
			createdInsightIDs = append(createdInsightIDs, dto.ID)
			createdInsights = append(createdInsights, dto)
			adoptedRecords = append(adoptedRecords, map[string]any{
				"candidate_id": item.candidateID,
				"insight_id":   dto.ID,
				"insight_type": dto.InsightType,
				"tag":          dto.Tag,
			})
		}

		before := map[string]any{
			"analysis_id":     analysis.ID,
			"asin":            analysis.ASIN,
			"curated_count":   curatedCount,
			"already_adopted": alreadyAdoptedIDs,
		}
		after := map[string]any{
			"analysis_id":     analysis.ID,
			"asin":            analysis.ASIN,
			"adopted_count":   len(adoptedRecords),
			"adopted_items":   adoptedRecords,
			"insight_ids":     createdInsightIDs,
			"already_adopted": alreadyAdoptedIDs,
		}
		return before, after, nil
	})
	if err != nil {
		return nil, err
	}

	// 同 operation_id 幂等重放时补齐已采纳的洞察 ID 列表
	if !executedMutation {
		_ = s.uow.WithinReadOnly(ctx, func(rs ReadStores) error {
			spec, serr := domain.NormalizeMarketplace(in.Meta.Marketplace)
			if serr != nil {
				return nil
			}
			adoptions, aerr := rs.Research.ListReviewAnalysisAdoptions(ctx, actor.WorkspaceID, spec.Code, in.Meta.ResearchID, in.AnalysisID)
			if aerr != nil {
				return nil
			}
			adoptedByCand := make(map[string]ReviewAnalysisAdoptionDTO, len(adoptions))
			for _, a := range adoptions {
				adoptedByCand[a.CandidateID] = a
			}
			for _, reqItem := range dedupReq {
				if a, ok := adoptedByCand[reqItem.CandidateID]; ok {
					alreadyAdoptedIDs = append(alreadyAdoptedIDs, reqItem.CandidateID)
					createdInsightIDs = append(createdInsightIDs, a.InsightID)
				}
			}
			return nil
		})
	}

	return &ApplyReviewAnalysisInsightsOutput{
		Result:                   *res,
		InsightIDs:               createdInsightIDs,
		AlreadyAdoptedCandidates: alreadyAdoptedIDs,
		Insights:                 createdInsights,
	}, nil
}
