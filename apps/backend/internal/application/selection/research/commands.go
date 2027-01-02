package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"seller-ops/backend/internal/domain/amazon"
	domainllm "seller-ops/backend/internal/domain/llm"
	"seller-ops/backend/internal/domain/selection/research"
	domaintranslate "seller-ops/backend/internal/domain/translate"
)

const MaxImportFileBytes = 10 * 1024 * 1024 // 10 MiB

type ImportTableParser func(fileName string, data []byte, mappingJSON string) (ParsedTable, error)

type Service struct {
	uow                  UnitOfWork
	clock                Clock
	tableParser          ImportTableParser
	amazonSource         amazon.SourcePort
	confirmSecret        string
	translator           domaintranslate.Translator
	llmClient            domainllm.Client
	reviewPromptMaxChars int
}

// NewService 创建应用服务实例。
func NewService(uow UnitOfWork, clock Clock) *Service {
	if clock == nil {
		clock = RealClock{}
	}
	return &Service{uow: uow, clock: clock}
}

// SetTableParser 注入外部表格解析器实现。
func (s *Service) SetTableParser(parser ImportTableParser) {
	s.tableParser = parser
}

// SetAmazonSource 注入亚马逊商品与评论采集防腐层端口及确认令牌签名密钥。
func (s *Service) SetAmazonSource(source amazon.SourcePort, confirmSecret string) {
	s.amazonSource = source
	s.confirmSecret = confirmSecret
}

// SetTranslator 注入英文标题与评论的中文翻译端口。
func (s *Service) SetTranslator(t domaintranslate.Translator) {
	s.translator = t
}

// SetLLMClient 注入评论 AI 分析使用的大模型 JSON 补全客户端。
func (s *Service) SetLLMClient(c domainllm.Client) {
	s.llmClient = c
}

// ParseImportTable 调用已注入的解析器解析上传表格文件。
func (s *Service) ParseImportTable(fileName string, data []byte, mappingJSON string) (ParsedTable, error) {
	if s.tableParser == nil {
		return ParsedTable{}, domain.Internal("导入解析器未配置", nil)
	}
	return s.tableParser(fileName, data, mappingJSON)
}

// requireWriteAccess 校验操作人具备当前工作区写入权限。
func requireWriteAccess(actor Actor) error {
	if actor.WorkspaceID == 0 || actor.UserID <= 0 {
		return domain.Unauthenticated("无有效登录会话")
	}
	if actor.Role != "owner" && actor.Role != "member" {
		return domain.PermissionDenied("当前空间无写入权限")
	}
	return nil
}

// requireReadAccess 校验操作人具备当前工作区读取权限。
func requireReadAccess(actor Actor) error {
	if actor.WorkspaceID == 0 || actor.UserID <= 0 {
		return domain.Unauthenticated("无有效登录会话")
	}
	return nil
}

// hashCanonicalRequest 计算规范化请求体的 SHA-256 哈希用于幂等校验。
func hashCanonicalRequest(payload any) string {
	raw, _ := json.Marshal(payload)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// marshalJSON 将数据序列化为 JSON 字节。
func marshalJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		return []byte("{}")
	}
	return b
}

// EnsureResearch 幂等创建或返回已有调研记录，串行检查 2,000 条容量上限。
func (s *Service) EnsureResearch(ctx context.Context, actor Actor, marketplace, asin string) (*domain.ResearchAggregate, error) {
	return s.EnsureResearchWithOptions(ctx, actor, marketplace, asin, "", false)
}

// EnsureResearchWithOptions 支持按市场模式新建调研（createNew=true 时即使该代表商品已在其他市场中，也创建新市场并设置市场名称）。
func (s *Service) EnsureResearchWithOptions(ctx context.Context, actor Actor, marketplace, asin, name string, createNew bool) (*domain.ResearchAggregate, error) {
	if err := requireWriteAccess(actor); err != nil {
		return nil, err
	}
	spec, err := domain.NormalizeMarketplace(marketplace)
	if err != nil {
		return nil, err
	}
	normASIN, err := domain.NormalizeASIN(asin)
	if err != nil {
		return nil, err
	}
	trimmedName := strings.TrimSpace(name)
	if len([]rune(trimmedName)) > 128 {
		return nil, domain.InvalidArgument("市场名称不能超过 128 字", domain.FieldViolation{Field: "name", Description: "最多 128 个字符"})
	}

	var result *domain.ResearchAggregate
	err = s.uow.Within(ctx, func(st Stores) error {
		now := s.clock.Now().UTC()
		// 锁定当前空间站点已有记录以串行执行 2,000 条容量检查
		count, err := st.Research.CountForUpdate(ctx, actor.WorkspaceID, spec.Code)
		if err != nil {
			return err
		}
		if !createNew {
			existing, err := st.Research.GetByASIN(ctx, actor.WorkspaceID, spec.Code, normASIN)
			if err != nil {
				return err
			}
			if existing != nil {
				result = existing
				return nil
			}
		}
		if count >= domain.MaxResearchPerScope {
			return domain.ResourceExhausted(domain.ReasonCapacityExceeded, "当前空间该站点调研池已达 2,000 条上限")
		}
		if err := st.Facts.EnsureProductPlaceholder(ctx, actor.WorkspaceID, spec.Code, spec.Currency, normASIN, now); err != nil {
			return err
		}
		rec := &domain.ResearchAggregate{
			WorkspaceID:    actor.WorkspaceID,
			Marketplace:    spec.Code,
			Name:           trimmedName,
			TargetASIN:     normASIN,
			TargetSelected: true,
			Status:         domain.StatusPending,
			Version:        1,
			UpdatedBy:      actor.ActorID,
			UpdatedAt:      now,
		}
		if err := st.Research.CreateRecord(ctx, rec); err != nil {
			return err
		}
		// 默认自动关联同父体下的其他子体（角色为 sibling，默认不纳入外部竞品均价）
		if siblings, serr := st.Facts.ListSiblingASINs(ctx, actor.WorkspaceID, spec.Code, normASIN); serr == nil {
			for idx, sibASIN := range siblings {
				if idx >= domain.MaxCompetitorsPerResearch {
					break
				}
				if err := st.Facts.EnsureProductPlaceholder(ctx, actor.WorkspaceID, spec.Code, spec.Currency, sibASIN, now); err != nil {
					return err
				}
				if err := st.Research.UpsertCompetitor(ctx, actor.WorkspaceID, spec.Code, rec.ID, domain.CompetitorRel{
					CompetitorASIN: sibASIN,
					Role:           domain.RoleSibling,
					IsSelected:     false,
					SortOrder:      int32(idx + 1),
				}); err != nil {
					return err
				}
			}
		}
		resDTO := MutationResultDTO{Version: rec.Version, UpdatedAt: rec.UpdatedAt}
		logEntry := &AuditLogEntry{
			WorkspaceID:      actor.WorkspaceID,
			Marketplace:      spec.Code,
			ResearchID:       rec.ID,
			OperationID:      domain.SystemCreateOperationID,
			CommandType:      "EnsureResearch",
			RequestHash:      hashCanonicalRequest(map[string]any{"marketplace": spec.Code, "asin": normASIN}),
			ActorID:          actor.ActorID,
			ActorDisplayName: actor.DisplayName,
			BeforeJSON:       []byte("{}"),
			AfterJSON:        marshalJSON(map[string]any{"target_asin": normASIN, "status": rec.Status}),
			ResultJSON:       marshalJSON(resDTO),
			ResultVersion:    rec.Version,
			CreatedAt:        now,
		}
		if err := st.Audit.CreateLog(ctx, logEntry); err != nil {
			return err
		}
		result = rec
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// runRootMutation 严格执行方案 5.2 的 9 步锁根、幂等、乐观锁、局部保存和审计提交协议。
func (s *Service) runRootMutation(
	ctx context.Context,
	actor Actor,
	meta MutationMetaInput,
	commandType string,
	canonicalReq any,
	fn func(st Stores, rec *domain.ResearchAggregate, now time.Time) (before any, after any, err error),
) (*MutationResultDTO, error) {
	if err := requireWriteAccess(actor); err != nil {
		return nil, err
	}
	spec, err := domain.NormalizeMarketplace(meta.Marketplace)
	if err != nil {
		return nil, err
	}
	if meta.ResearchID == 0 {
		return nil, domain.InvalidArgument("research_id 无效", domain.FieldViolation{Field: "key.research_id", Description: "必须为正整数"})
	}
	opID, err := domain.ValidateOperationID(meta.OperationID)
	if err != nil {
		return nil, err
	}
	reqHash := hashCanonicalRequest(map[string]any{
		"command":          commandType,
		"marketplace":      spec.Code,
		"research_id":      meta.ResearchID,
		"expected_version": meta.ExpectedVersion, "owner": meta.OwnerResearchID,
		"payload": canonicalReq,
	})

	var out MutationResultDTO
	err = s.uow.Within(ctx, func(st Stores) error {
		now := s.clock.Now().UTC()
		rec, err := st.Research.GetByIDForUpdate(ctx, actor.WorkspaceID, spec.Code, meta.ResearchID)
		if err != nil {
			return err
		}
		// 检查同 operation_id 幂等凭据
		prevLog, err := st.Audit.GetByOperationID(ctx, actor.WorkspaceID, spec.Code, meta.ResearchID, opID)
		if err != nil {
			return err
		}
		if prevLog != nil {
			if prevLog.RequestHash != reqHash {
				return domain.AlreadyExists(domain.ReasonIdempotencyKeyReused, "operation_id 已被不同请求内容使用")
			}
			if err := json.Unmarshal(prevLog.ResultJSON, &out); err != nil {
				out = MutationResultDTO{Version: prevLog.ResultVersion, UpdatedAt: prevLog.CreatedAt}
			}
			return nil
		}
		if rec.Archived || rec.Group != nil && rec.Group.CompositeID != 0 && rec.Group.CompositeID != rec.ID {
			return domain.Aborted(domain.ReasonVersionConflict, "调研已合并或归档，请刷新", nil)
		}
		// 乐观锁版本校验
		if rec.Version != meta.ExpectedVersion {
			v := rec.Version
			return domain.Aborted(domain.ReasonVersionConflict, "数据已被他人更新，请刷新后重试", &v)
		}

		if rec.Group != nil && commandType == "SwitchPrimarySubject" {
			return domain.InvalidArgument("请先拆分调研再切换主款")
		}
		beforeObj, afterObj, err := fn(st, rec, now)
		if err != nil {
			return err
		}

		expectedVer := rec.Version
		rec.Version++
		rec.UpdatedBy = actor.ActorID
		rec.UpdatedAt = now
		next, transition := afterObj.(roundTransition)
		if transition {
			afterObj = next.Payload
		}
		if !next.Archived {
			if err := st.Research.UpdateRecordVersioned(ctx, rec, expectedVer); err != nil {
				return err
			}

		}
		out = MutationResultDTO{Version: rec.Version, UpdatedAt: now, EffectiveResearchID: next.ID, EffectiveVersion: next.Version}
		if m, ok := afterObj.(map[string]any); ok {
			out.SavedID, _ = m["group_id"].(uint64)
			out.PreviousASIN, _ = m["previous_target_asin"].(string)
			if out.SavedID == 0 {
				out.SavedID, _ = m["plan_id"].(uint64)
			}
			if out.SavedID == 0 {
				out.SavedID, _ = m["insight_id"].(uint64)
			}
		}
		logEntry := &AuditLogEntry{
			WorkspaceID:      actor.WorkspaceID,
			Marketplace:      spec.Code,
			ResearchID:       rec.ID,
			OperationID:      opID,
			CommandType:      commandType,
			RequestHash:      reqHash,
			ActorID:          actor.ActorID,
			ActorDisplayName: actor.DisplayName,
			BeforeJSON:       marshalJSON(beforeObj),
			AfterJSON:        marshalJSON(afterObj),
			ResultJSON:       marshalJSON(out),
			ResultVersion:    rec.Version,
			CreatedAt:        now,
		}
		if err := st.Audit.CreateLog(ctx, logEntry); err != nil {
			return err
		}
		if commandType == "WithdrawResearch" {
			return st.Research.WithdrawResearch(ctx, rec)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// SetCompetitor 设置竞品，并轻量返回该竞品详情、重算后的均价对比以及是否存在已关联关键词，
// 使前端可直接局部合并详情缓存，避免每次添加/修改竞品触发全量 GetResearch 重查。
func (s *Service) SetCompetitor(ctx context.Context, actor Actor, in SetCompetitorInput) (*SetCompetitorResultDTO, error) {
	spec, err := domain.NormalizeMarketplace(in.Meta.Marketplace)
	if err != nil {
		return nil, err
	}
	normASIN, err := domain.NormalizeASIN(in.ASIN)
	if err != nil {
		return nil, err
	}
	windowMonths, err := domain.ValidateWindowMonths(in.WindowMonths)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now().UTC()
	endMonth, _, incomplete, err := domain.ResolveEndMonth(in.EndMonth, now, spec.Location)
	if err != nil {
		return nil, err
	}
	curMonth, _ := domain.CurrentMarketplaceMonth(now, spec.Location)

	var isTargetASIN bool
	mutRes, err := s.runRootMutation(ctx, actor, in.Meta, "SetCompetitor", map[string]any{
		"asin": normASIN, "role": in.Role, "selected": in.Selected, "sort_order": in.SortOrder,
	}, func(st Stores, rec *domain.ResearchAggregate, now time.Time) (any, any, error) {
		if normASIN == rec.TargetASIN {
			if in.Selected == nil {
				return nil, nil, domain.InvalidArgument("必须显式指定 selected 布尔值", domain.FieldViolation{Field: "selected", Description: "必填"})
			}
			isTargetASIN = true
			before := map[string]any{"asin": rec.TargetASIN, "target_selected": rec.TargetSelected}
			rec.TargetSelected = *in.Selected
			after := map[string]any{"asin": rec.TargetASIN, "target_selected": rec.TargetSelected}
			return before, after, nil
		}
		existing, err := st.Research.ListCompetitors(ctx, actor.WorkspaceID, spec.Code, rec.ID)
		if err != nil {
			return nil, nil, err
		}
		rel, existed, err := rec.ValidateSetCompetitor(existing, normASIN, in.Role, in.Selected, in.SortOrder)
		if err != nil {
			return nil, nil, err
		}
		if err := st.Facts.EnsureProductPlaceholder(ctx, actor.WorkspaceID, spec.Code, spec.Currency, normASIN, now); err != nil {
			return nil, nil, err
		}
		if rec.Group != nil && !existed {
			if err := appendToMember(ctx, st, actor, rec, in.Meta.OwnerResearchID, rel, now); err != nil {
				return nil, nil, err
			}
		}
		if err := st.Research.UpsertCompetitor(ctx, actor.WorkspaceID, spec.Code, rec.ID, rel); err != nil {
			return nil, nil, err
		}
		var before any = map[string]any{"existed": false, "asin": normASIN}
		if existed {
			for _, e := range existing {
				if e.CompetitorASIN == normASIN {
					before = e
					break
				}
			}
		}
		return before, rel, nil
	})
	if err != nil {
		return nil, err
	}

	out := &SetCompetitorResultDTO{MutationResultDTO: *mutRes}
	// 轻量只读补齐：若更新的是调研主款，仅回传最新 target_selected；否则查当前竞品与参与均价计算的商品价格。
	_ = s.uow.WithinReadOnly(ctx, func(rs ReadStores) error {
		rec, err := rs.Research.GetByID(ctx, actor.WorkspaceID, spec.Code, in.Meta.ResearchID)
		if err != nil {
			return err
		}
		if isTargetASIN || normASIN == rec.TargetASIN {
			sel := rec.TargetSelected
			out.TargetSelected = &sel
			return nil
		}
		var comps []domain.CompetitorRel
		if rec.Group == nil {
			comps, err = rs.Research.ListCompetitors(ctx, actor.WorkspaceID, spec.Code, rec.ID)
		} else {
			ids := make([]uint64, 0, len(rec.Group.Members))
			for _, m := range rec.Group.Members {
				ids = append(ids, m.ID)
			}
			byID, e := rs.Research.ListCompetitorsByResearchIDs(ctx, actor.WorkspaceID, spec.Code, ids)
			if e != nil {
				return e
			}
			comps = groupCompetitors(rec.ID, rec.TargetASIN, rec.Group, byID)
		}
		if err != nil {
			return err
		}

		var targetRel *domain.CompetitorRel
		priceASINs := make([]string, 0, len(comps)+2)
		seenASIN := map[string]struct{}{rec.TargetASIN: {}}
		priceASINs = append(priceASINs, rec.TargetASIN)
		for i := range comps {
			c := comps[i]
			if c.CompetitorASIN == normASIN {
				cCopy := c
				targetRel = &cCopy
			}
			if c.IsSelected || c.CompetitorASIN == normASIN {
				if _, ok := seenASIN[c.CompetitorASIN]; !ok {
					seenASIN[c.CompetitorASIN] = struct{}{}
					priceASINs = append(priceASINs, c.CompetitorASIN)
				}
			}
		}
		if targetRel == nil {
			return nil
		}

		products, err := rs.Facts.GetProductsByASINs(ctx, actor.WorkspaceID, spec.Code, priceASINs)
		if err != nil {
			return err
		}
		since60 := endMonth.AddDate(0, -(domain.MaxSeriesMonths - 1), 0)
		monthlyByASIN, err := rs.Facts.ListProductMonthlyByASINs(ctx, actor.WorkspaceID, spec.Code, []string{normASIN}, since60, endMonth)
		if err != nil {
			return err
		}
		compStates, err := rs.Research.ListEvaluationStatesByASINs(ctx, actor.WorkspaceID, spec.Code, []string{normASIN})
		if err != nil {
			return err
		}
		kwLinksByASIN, err := rs.Research.ListKeywordLinksByASINs(ctx, actor.WorkspaceID, spec.Code, []string{normASIN})
		if err != nil {
			return err
		}

		cp := products[normASIN]
		if cp.ASIN == "" {
			cp = ProductFact{ASIN: normASIN, Currency: spec.Currency}
		}
		cStats := domain.ComputeWindowStats(monthlyByASIN[normASIN], endMonth, windowMonths, incomplete)
		cPoints := domain.BuildMonthlySeries(monthlyByASIN[normASIN], endMonth, domain.MaxSeriesMonths, curMonth)
		cState := compStates[normASIN]
		upstream, err := rs.Upstream.GetByASINs(ctx, actor.WorkspaceID, []string{normASIN})
		if err != nil {
			return err
		}
		compDetail := CompetitorDetailDTO{Upstream: upstream[normASIN],
			Product:        cp,
			Role:           targetRel.Role,
			Selected:       targetRel.IsSelected,
			SortOrder:      targetRel.SortOrder,
			Stats:          cStats,
			Points:         cPoints,
			HasResearch:    cState.HasResearch,
			ResearchStatus: cState.ResearchStatus,
			InScreening:    cState.InScreening,
			ManualStatus:   cState.ManualStatus,
			ValueMetrics:   assembleCompetitorValueMetrics(cp, targetRel.PriceOverrideMinor),
		}

		targetProd := products[rec.TargetASIN]
		if targetProd.ASIN == "" {
			targetProd = ProductFact{ASIN: rec.TargetASIN, Currency: spec.Currency}
		}
		compSnaps := make([]domain.ProductPriceSnapshot, 0, len(comps))
		for _, c := range comps {
			p := products[c.CompetitorASIN]
			if p.ASIN == "" {
				p = ProductFact{ASIN: c.CompetitorASIN, Currency: spec.Currency}
			}
			compSnaps = append(compSnaps, domain.ProductPriceSnapshot{
				ASIN:       p.ASIN,
				Currency:   p.Currency,
				PriceMinor: p.PriceMinor,
				PriceAsOf:  p.PriceAsOf,
				Selected:   c.IsSelected,
			})
		}
		comparison := domain.ComputeComparison(domain.ProductPriceSnapshot{
			Selected:   rec.TargetSelected,
			ASIN:       targetProd.ASIN,
			Currency:   targetProd.Currency,
			PriceMinor: targetProd.PriceMinor,
			PriceAsOf:  targetProd.PriceAsOf,
		}, compSnaps, now)

		out.Competitor = &compDetail
		out.Comparison = &comparison
		out.HasKeywords = len(kwLinksByASIN[normASIN]) > 0
		return nil
	})
	return out, nil
}

// BatchSetCompetitors 在单次事务与乐观锁保护下批量关联或更新竞品。
func (s *Service) BatchSetCompetitors(ctx context.Context, actor Actor, in BatchSetCompetitorsInput) (*BatchSetCompetitorsResultDTO, error) {
	spec, err := domain.NormalizeMarketplace(in.Meta.Marketplace)
	if err != nil {
		return nil, err
	}
	if len(in.Items) == 0 {
		return nil, domain.InvalidArgument("请至少选择一个竞品", domain.FieldViolation{Field: "items", Description: "不能为空"})
	}
	if len(in.Items) > domain.MaxCompetitorsPerResearch {
		return nil, domain.InvalidArgument(
			fmt.Sprintf("单次最多批量添加 %d 个竞品", domain.MaxCompetitorsPerResearch),
			domain.FieldViolation{Field: "items", Description: "超出单次批量上限"},
		)
	}
	normalized := make([]CompetitorInputItem, 0, len(in.Items))
	seen := make(map[string]struct{}, len(in.Items))
	for i, item := range in.Items {
		normASIN, err := domain.NormalizeASIN(item.ASIN)
		if err != nil {
			return nil, err
		}
		if err := domain.ValidateRole(item.Role); err != nil {
			return nil, domain.InvalidArgument(
				fmt.Sprintf("第 %d 项竞品角色无效", i+1),
				domain.FieldViolation{Field: "items", Description: "角色无效"},
			)
		}
		if _, dup := seen[normASIN]; dup {
			continue
		}
		seen[normASIN] = struct{}{}
		normalized = append(normalized, CompetitorInputItem{
			ASIN:     normASIN,
			Role:     item.Role,
			Selected: item.Selected,
		})
	}

	var addedCount, updatedCount int32
	skipped := make([]string, 0)

	res, err := s.runRootMutation(ctx, actor, in.Meta, "BatchSetCompetitors", map[string]any{
		"items": normalized,
	}, func(st Stores, rec *domain.ResearchAggregate, now time.Time) (any, any, error) {
		existing, err := st.Research.ListCompetitors(ctx, actor.WorkspaceID, spec.Code, rec.ID)
		if err != nil {
			return nil, nil, err
		}
		existingMap := make(map[string]domain.CompetitorRel, len(existing))
		var maxOrder int32
		for _, c := range existing {
			existingMap[c.CompetitorASIN] = c
			if c.SortOrder > maxOrder {
				maxOrder = c.SortOrder
			}
		}

		var newCount int
		for _, item := range normalized {
			if item.ASIN == rec.TargetASIN {
				continue
			}
			if _, ok := existingMap[item.ASIN]; !ok {
				newCount++
			}
		}
		if rec.Group == nil && len(existing)+newCount > domain.MaxCompetitorsPerResearch {
			remaining := domain.MaxCompetitorsPerResearch - len(existing)
			if remaining < 0 {
				remaining = 0
			}
			return nil, nil, domain.InvalidArgument(
				fmt.Sprintf("当前已有 %d 个竞品，最多还可新增 %d 个（单条调研上限 %d 个）", len(existing), remaining, domain.MaxCompetitorsPerResearch),
				domain.FieldViolation{Field: "items", Description: "超出 50 个竞品上限"},
			)
		}

		beforeList := make([]any, 0, len(normalized))
		afterList := make([]domain.CompetitorRel, 0, len(normalized))
		addedCount = 0
		updatedCount = 0
		skipped = skipped[:0]

		for _, item := range normalized {
			if item.ASIN == rec.TargetASIN {
				skipped = append(skipped, item.ASIN)
				continue
			}
			var rel domain.CompetitorRel
			if prev, ok := existingMap[item.ASIN]; ok {
				beforeList = append(beforeList, prev)
				rel = prev
				rel.Role = item.Role
				rel.IsSelected = item.Selected
				updatedCount++
			} else {
				beforeList = append(beforeList, map[string]any{"existed": false, "asin": item.ASIN})
				maxOrder++
				order := maxOrder
				if order > domain.MaxCompetitorsPerResearch {
					order = domain.MaxCompetitorsPerResearch
				}
				rel = domain.CompetitorRel{
					CompetitorASIN: item.ASIN,
					Role:           item.Role,
					IsSelected:     item.Selected,
					SortOrder:      order,
				}
				addedCount++
			}
			if err := st.Facts.EnsureProductPlaceholder(ctx, actor.WorkspaceID, spec.Code, spec.Currency, item.ASIN, now); err != nil {
				return nil, nil, err
			}
			_, alreadyPresent := existingMap[item.ASIN]
			if rec.Group != nil && !alreadyPresent {
				if err := appendToMember(ctx, st, actor, rec, in.Meta.OwnerResearchID, rel, now); err != nil {
					return nil, nil, err
				}
			}
			if err := st.Research.UpsertCompetitor(ctx, actor.WorkspaceID, spec.Code, rec.ID, rel); err != nil {
				return nil, nil, err
			}
			afterList = append(afterList, rel)
		}

		return map[string]any{"items": beforeList}, map[string]any{
			"items":         afterList,
			"added_count":   addedCount,
			"updated_count": updatedCount,
			"skipped_asins": skipped,
		}, nil
	})
	if err != nil {
		return nil, err
	}
	return &BatchSetCompetitorsResultDTO{
		Result:       *res,
		AddedCount:   addedCount,
		UpdatedCount: updatedCount,
		SkippedASINs: skipped,
	}, nil
}

// RemoveCompetitor 移除竞品。
func (s *Service) RemoveCompetitor(ctx context.Context, actor Actor, in RemoveCompetitorInput) (*MutationResultDTO, error) {
	spec, err := domain.NormalizeMarketplace(in.Meta.Marketplace)
	if err != nil {
		return nil, err
	}
	normASIN, err := domain.NormalizeASIN(in.ASIN)
	if err != nil {
		return nil, err
	}
	canonicalReq := map[string]any{"asin": normASIN}
	if in.DelistFromLibrary {
		canonicalReq["delist_from_library"] = true
	}
	return s.runRootMutation(ctx, actor, in.Meta, "RemoveCompetitor", canonicalReq,
		func(st Stores, rec *domain.ResearchAggregate, now time.Time) (any, any, error) {
			if normASIN == rec.TargetASIN {
				return nil, nil, domain.InvalidArgument("不能通过竞品移出操作移除调研主商品")
			}
			targetIDs := []uint64{rec.ID}
			if rec.Group != nil {
				targetIDs = make([]uint64, 0, len(rec.Group.Members)+1)
				if rec.Group.CompositeID == rec.ID {
					targetIDs = append(targetIDs, rec.ID)
				}
				for _, m := range rec.Group.Members {
					if m.ASIN == normASIN {
						return nil, nil, domain.InvalidArgument("合并组成员不能直接移除，请先拆分调研")
					}
					targetIDs = append(targetIDs, m.ID)
				}
			}
			deleted := false
			for _, rid := range targetIDs {
				ok, err := st.Research.DeleteCompetitor(ctx, actor.WorkspaceID, spec.Code, rid, normASIN)
				if err != nil {
					return nil, nil, err
				}
				if ok {
					deleted = true
				}
			}
			if in.DelistFromLibrary {
				if !deleted {
					return nil, nil, domain.InvalidArgument("竞品不存在，不能从商品库下架")
				}
				if err := st.Facts.RemoveProductFromLibrary(ctx, actor.WorkspaceID, spec.Code, normASIN, now); err != nil {
					return nil, nil, err
				}
			}
			return map[string]any{"asin": normASIN, "existed": deleted}, map[string]any{"removed": deleted, "delisted_from_library": in.DelistFromLibrary}, nil
		})
}

// assembleCompetitorValueMetrics 将跨调研共享的商品客观属性（ProductFact）与调研上下文覆盖售价组合为视图 DTO。
func assembleCompetitorValueMetrics(p ProductFact, priceOverrideMinor *int64) *domain.CompetitorValueMetrics {
	m := &domain.CompetitorValueMetrics{
		PackQty:             p.PackQty,
		PriceOverrideMinor:  priceOverrideMinor,
		TotalSales:          p.TotalSales,
		FBAFeeMinor:         p.FBAFeeMinor,
		VariationCount:      p.VariationCount,
		AllTrafficKeywords:  p.AllTrafficKeywords,
		OrganicKeywords:     p.OrganicKeywords,
		AdKeywords:          p.AdKeywords,
		RecommendedKeywords: p.RecommendedKeywords,
	}
	if p.SizeSpec != nil {
		m.Spec = *p.SizeSpec
	}
	if p.Material != nil {
		m.Material = *p.Material
	}
	if p.FieldProvenance != nil {
		if m.Spec != "" {
			if e, ok := p.FieldProvenance["size_spec"]; ok {
				m.SpecSource = strings.TrimSpace(e.Source)
			}
		}
		if m.Material != "" {
			if e, ok := p.FieldProvenance["material"]; ok {
				m.MaterialSource = strings.TrimSpace(e.Source)
			}
		}
		if m.PackQty != nil && *m.PackQty > 0 {
			if e, ok := p.FieldProvenance["pack_qty"]; ok {
				m.PackQtySource = strings.TrimSpace(e.Source)
			}
		}
	}
	if m.IsEmpty() {
		return nil
	}
	return m
}

// normalizeValueMetricsSource 规范化性价比指标的数据来源标识，未知值统一回退为 manual。
func normalizeValueMetricsSource(raw *string) string {
	if raw == nil {
		return "manual"
	}
	switch strings.ToLower(strings.TrimSpace(*raw)) {
	case "auto_extract", "csv_import", "manual":
		return strings.ToLower(strings.TrimSpace(*raw))
	default:
		return "manual"
	}
}

// BatchUpdateCompetitorValueMetrics 批量更新竞品性价比分析扩展字段（支持单行行内编辑、标题智能提取与 CSV 批量回填）。
// 客观商品属性写入 marketdata.products 跨调研共享，仅 price_override_minor 保留在竞品关系表。
func (s *Service) BatchUpdateCompetitorValueMetrics(ctx context.Context, actor Actor, in BatchUpdateCompetitorValueMetricsInput) (*BatchUpdateCompetitorValueMetricsResultDTO, error) {
	spec, err := domain.NormalizeMarketplace(in.Meta.Marketplace)
	if err != nil {
		return nil, err
	}
	if len(in.Items) == 0 || len(in.Items) > 100 {
		return nil, domain.InvalidArgument("每次需提交 1 至 100 条竞品性价比数据", domain.FieldViolation{Field: "items", Description: "长度须在 1..100"})
	}

	normalized := make([]CompetitorValueMetricsPatchItem, 0, len(in.Items))
	for i, it := range in.Items {
		a, nerr := domain.NormalizeASIN(it.ASIN)
		if nerr != nil {
			return nil, nerr
		}
		cp := it
		cp.ASIN = a
		if cp.Spec != nil {
			v := strings.TrimSpace(*cp.Spec)
			if len([]rune(v)) > 120 {
				return nil, domain.InvalidArgument("规格长度不能超过 120 字符", domain.FieldViolation{Field: fmt.Sprintf("items[%d].spec", i), Description: "最多 120 字符"})
			}
			cp.Spec = &v
		}
		if cp.Material != nil {
			v := strings.TrimSpace(*cp.Material)
			if len([]rune(v)) > 120 {
				return nil, domain.InvalidArgument("材质长度不能超过 120 字符", domain.FieldViolation{Field: fmt.Sprintf("items[%d].material", i), Description: "最多 120 字符"})
			}
			cp.Material = &v
		}
		if cp.PackQty != nil && *cp.PackQty <= 0 {
			return nil, domain.InvalidArgument("销售数量必须为正整数", domain.FieldViolation{Field: fmt.Sprintf("items[%d].pack_qty", i), Description: "必须 > 0"})
		}
		if cp.PriceOverrideMinor != nil && *cp.PriceOverrideMinor < 0 {
			return nil, domain.InvalidArgument("覆盖售价不能为负数", domain.FieldViolation{Field: fmt.Sprintf("items[%d].price_override_minor", i), Description: "必须 >= 0"})
		}
		if cp.TotalSales != nil && *cp.TotalSales < 0 {
			return nil, domain.InvalidArgument("总销量不能为负数", domain.FieldViolation{Field: fmt.Sprintf("items[%d].total_sales", i), Description: "必须 >= 0"})
		}
		if cp.FBAFeeMinor != nil && *cp.FBAFeeMinor < 0 {
			return nil, domain.InvalidArgument("FBA 费用不能为负数", domain.FieldViolation{Field: fmt.Sprintf("items[%d].fba_fee_minor", i), Description: "必须 >= 0"})
		}
		if cp.VariationCount != nil && *cp.VariationCount < 0 {
			return nil, domain.InvalidArgument("变体数不能为负数", domain.FieldViolation{Field: fmt.Sprintf("items[%d].variation_count", i), Description: "必须 >= 0"})
		}
		if cp.AllTrafficKeywords != nil && *cp.AllTrafficKeywords < 0 {
			return nil, domain.InvalidArgument("全部流量词不能为负数", domain.FieldViolation{Field: fmt.Sprintf("items[%d].all_traffic_keywords", i), Description: "必须 >= 0"})
		}
		if cp.OrganicKeywords != nil && *cp.OrganicKeywords < 0 {
			return nil, domain.InvalidArgument("自然搜索词不能为负数", domain.FieldViolation{Field: fmt.Sprintf("items[%d].organic_keywords", i), Description: "必须 >= 0"})
		}
		if cp.AdKeywords != nil && *cp.AdKeywords < 0 {
			return nil, domain.InvalidArgument("广告流量词不能为负数", domain.FieldViolation{Field: fmt.Sprintf("items[%d].ad_keywords", i), Description: "必须 >= 0"})
		}
		if cp.RecommendedKeywords != nil && *cp.RecommendedKeywords < 0 {
			return nil, domain.InvalidArgument("搜索推荐词不能为负数", domain.FieldViolation{Field: fmt.Sprintf("items[%d].recommended_keywords", i), Description: "必须 >= 0"})
		}
		normalized = append(normalized, cp)
	}

	var updatedCount int32
	skipped := make([]string, 0)
	res, err := s.runRootMutation(ctx, actor, in.Meta, "BatchUpdateCompetitorValueMetrics", map[string]any{
		"items": normalized,
	}, func(st Stores, rec *domain.ResearchAggregate, now time.Time) (any, any, error) {
		targetIDs := []uint64{rec.ID}
		if rec.Group != nil && len(rec.Group.Members) > 0 {
			targetIDs = make([]uint64, 0, len(rec.Group.Members)+1)
			if rec.Group.CompositeID == rec.ID {
				targetIDs = append(targetIDs, rec.ID)
			}
			for _, m := range rec.Group.Members {
				targetIDs = append(targetIDs, m.ID)
			}
		}

		patchByASIN := make(map[string]CompetitorValueMetricsPatchItem, len(normalized))
		orderASINs := make([]string, 0, len(normalized))
		for _, it := range normalized {
			if _, ok := patchByASIN[it.ASIN]; !ok {
				orderASINs = append(orderASINs, it.ASIN)
			}
			patchByASIN[it.ASIN] = it
		}

		updatedSet := make(map[string]bool)
		productPatchMap := make(map[string]ProductValueFactsPatch)
		if patch, ok := patchByASIN[rec.TargetASIN]; ok {
			if patch.ClearPriceOverride {
				rec.TargetValuePriceOverrideMinor = nil
			} else if patch.PriceOverrideMinor != nil {
				v := *patch.PriceOverrideMinor
				rec.TargetValuePriceOverrideMinor = &v
			}
			productPatchMap[rec.TargetASIN] = ProductValueFactsPatch{
				ASIN:                     rec.TargetASIN,
				Spec:                     patch.Spec,
				Material:                 patch.Material,
				PackQty:                  patch.PackQty,
				ClearPackQty:             patch.ClearPackQty,
				TotalSales:               patch.TotalSales,
				ClearTotalSales:          patch.ClearTotalSales,
				FBAFeeMinor:              patch.FBAFeeMinor,
				ClearFBAFee:              patch.ClearFBAFee,
				VariationCount:           patch.VariationCount,
				ClearVariationCount:      patch.ClearVariationCount,
				AllTrafficKeywords:       patch.AllTrafficKeywords,
				ClearAllTrafficKeywords:  patch.ClearAllTrafficKeywords,
				OrganicKeywords:          patch.OrganicKeywords,
				ClearOrganicKeywords:     patch.ClearOrganicKeywords,
				AdKeywords:               patch.AdKeywords,
				ClearAdKeywords:          patch.ClearAdKeywords,
				RecommendedKeywords:      patch.RecommendedKeywords,
				ClearRecommendedKeywords: patch.ClearRecommendedKeywords,
				Source:                   normalizeValueMetricsSource(patch.Source),
			}
			updatedSet[rec.TargetASIN] = true
		}
		for _, rid := range targetIDs {
			existing, lerr := st.Research.ListCompetitors(ctx, actor.WorkspaceID, spec.Code, rid)
			if lerr != nil {
				return nil, nil, lerr
			}
			for _, rel := range existing {
				patch, ok := patchByASIN[rel.CompetitorASIN]
				if !ok {
					continue
				}
				if patch.ClearPriceOverride {
					rel.PriceOverrideMinor = nil
					if uerr := st.Research.UpsertCompetitor(ctx, actor.WorkspaceID, spec.Code, rid, rel); uerr != nil {
						return nil, nil, uerr
					}
				} else if patch.PriceOverrideMinor != nil {
					v := *patch.PriceOverrideMinor
					rel.PriceOverrideMinor = &v
					if uerr := st.Research.UpsertCompetitor(ctx, actor.WorkspaceID, spec.Code, rid, rel); uerr != nil {
						return nil, nil, uerr
					}
				}
				productPatchMap[rel.CompetitorASIN] = ProductValueFactsPatch{
					ASIN:                     rel.CompetitorASIN,
					Spec:                     patch.Spec,
					Material:                 patch.Material,
					PackQty:                  patch.PackQty,
					ClearPackQty:             patch.ClearPackQty,
					TotalSales:               patch.TotalSales,
					ClearTotalSales:          patch.ClearTotalSales,
					FBAFeeMinor:              patch.FBAFeeMinor,
					ClearFBAFee:              patch.ClearFBAFee,
					VariationCount:           patch.VariationCount,
					ClearVariationCount:      patch.ClearVariationCount,
					AllTrafficKeywords:       patch.AllTrafficKeywords,
					ClearAllTrafficKeywords:  patch.ClearAllTrafficKeywords,
					OrganicKeywords:          patch.OrganicKeywords,
					ClearOrganicKeywords:     patch.ClearOrganicKeywords,
					AdKeywords:               patch.AdKeywords,
					ClearAdKeywords:          patch.ClearAdKeywords,
					RecommendedKeywords:      patch.RecommendedKeywords,
					ClearRecommendedKeywords: patch.ClearRecommendedKeywords,
					Source:                   normalizeValueMetricsSource(patch.Source),
				}
				updatedSet[rel.CompetitorASIN] = true
			}
		}

		// 若为已合并调研组，其他组成员自身 ASIN 也会并入竞品池，需支持编辑其价值指标与覆盖售价
		if rec.Group != nil {
			for idx, m := range rec.Group.Members {
				if m.ASIN == "" || m.ASIN == rec.TargetASIN || updatedSet[m.ASIN] {
					continue
				}
				patch, ok := patchByASIN[m.ASIN]
				if !ok {
					continue
				}
				if patch.ClearPriceOverride || patch.PriceOverrideMinor != nil {
					rel := domain.CompetitorRel{
						CompetitorASIN: m.ASIN,
						Role:           domain.RoleDirect,
						IsSelected:     true,
						SortOrder:      int32(idx + 1),
					}
					if patch.PriceOverrideMinor != nil && !patch.ClearPriceOverride {
						v := *patch.PriceOverrideMinor
						rel.PriceOverrideMinor = &v
					}
					if uerr := st.Research.UpsertCompetitor(ctx, actor.WorkspaceID, spec.Code, rec.ID, rel); uerr != nil {
						return nil, nil, uerr
					}
				}
				productPatchMap[m.ASIN] = ProductValueFactsPatch{
					ASIN:                     m.ASIN,
					Spec:                     patch.Spec,
					Material:                 patch.Material,
					PackQty:                  patch.PackQty,
					ClearPackQty:             patch.ClearPackQty,
					TotalSales:               patch.TotalSales,
					ClearTotalSales:          patch.ClearTotalSales,
					FBAFeeMinor:              patch.FBAFeeMinor,
					ClearFBAFee:              patch.ClearFBAFee,
					VariationCount:           patch.VariationCount,
					ClearVariationCount:      patch.ClearVariationCount,
					AllTrafficKeywords:       patch.AllTrafficKeywords,
					ClearAllTrafficKeywords:  patch.ClearAllTrafficKeywords,
					OrganicKeywords:          patch.OrganicKeywords,
					ClearOrganicKeywords:     patch.ClearOrganicKeywords,
					AdKeywords:               patch.AdKeywords,
					ClearAdKeywords:          patch.ClearAdKeywords,
					RecommendedKeywords:      patch.RecommendedKeywords,
					ClearRecommendedKeywords: patch.ClearRecommendedKeywords,
					Source:                   normalizeValueMetricsSource(patch.Source),
				}
				updatedSet[m.ASIN] = true
			}
		}

		if len(productPatchMap) > 0 {
			patches := make([]ProductValueFactsPatch, 0, len(productPatchMap))
			for _, asin := range orderASINs {
				if p, ok := productPatchMap[asin]; ok {
					patches = append(patches, p)
				}
			}
			if perr := st.Facts.PatchProductValueFacts(ctx, actor.WorkspaceID, spec.Code, spec.Currency, patches, now); perr != nil {
				return nil, nil, perr
			}
		}

		for _, asin := range orderASINs {
			if updatedSet[asin] {
				updatedCount++
			} else {
				skipped = append(skipped, asin)
			}
		}
		return map[string]any{"requested": len(orderASINs)}, map[string]any{"updated_count": updatedCount, "skipped_asins": skipped}, nil
	})
	if err != nil {
		return nil, err
	}
	return &BatchUpdateCompetitorValueMetricsResultDTO{
		Result:       *res,
		UpdatedCount: updatedCount,
		SkippedASINs: skipped,
	}, nil
}

// CleanupCompetitors 批量清理低体量竞品（支持移出竞品池/仅取消纳入均价，以及可选同步排除或删除初筛商品库）。
func (s *Service) CleanupCompetitors(ctx context.Context, actor Actor, in CleanupCompetitorsInput) (*CleanupCompetitorsResultDTO, error) {
	spec, err := domain.NormalizeMarketplace(in.Meta.Marketplace)
	if err != nil {
		return nil, err
	}
	action := strings.TrimSpace(strings.ToLower(in.Action))
	if action == "" {
		action = "remove"
	}
	if action != "remove" && action != "exclude_avg" {
		return nil, domain.InvalidArgument("无效的清理方式", domain.FieldViolation{Field: "action", Description: "仅支持 remove 或 exclude_avg"})
	}
	syncMode := strings.TrimSpace(strings.ToLower(in.ScreeningSync))
	if syncMode == "" {
		syncMode = "none"
	}
	if syncMode != "none" && syncMode != "exclude" && syncMode != "delete" {
		return nil, domain.InvalidArgument("无效的商品库联动方式", domain.FieldViolation{Field: "screening_sync", Description: "仅支持 none、exclude 或 delete"})
	}
	if len(in.ASINs) == 0 || len(in.ASINs) > 100 {
		return nil, domain.InvalidArgument("请选择 1 至 100 个要清理的竞品 ASIN")
	}
	normASINs := make([]string, 0, len(in.ASINs))
	seen := make(map[string]bool, len(in.ASINs))
	for _, raw := range in.ASINs {
		a, nerr := domain.NormalizeASIN(raw)
		if nerr != nil {
			return nil, nerr
		}
		if !seen[a] {
			seen[a] = true
			normASINs = append(normASINs, a)
		}
	}

	var out CleanupCompetitorsResultDTO
	res, err := s.runRootMutation(ctx, actor, in.Meta, "CleanupCompetitors", map[string]any{
		"asins":          normASINs,
		"action":         action,
		"screening_sync": syncMode,
	}, func(st Stores, rec *domain.ResearchAggregate, now time.Time) (any, any, error) {
		protectedGroup := map[string]bool{rec.TargetASIN: true}
		targetIDs := []uint64{rec.ID}
		if rec.Group != nil && len(rec.Group.Members) > 0 {
			targetIDs = make([]uint64, 0, len(rec.Group.Members)+1)
			if rec.Group.CompositeID == rec.ID {
				targetIDs = append(targetIDs, rec.ID)
			}
			for _, m := range rec.Group.Members {
				protectedGroup[m.ASIN] = true
				targetIDs = append(targetIDs, m.ID)
			}
		}

		candidates := make([]string, 0, len(normASINs))
		for _, a := range normASINs {
			if !protectedGroup[a] {
				candidates = append(candidates, a)
			}
		}
		if len(candidates) == 0 {
			return map[string]any{"asins": normASINs}, map[string]any{"affected_count": 0}, nil
		}

		affectedASINs := make([]string, 0, len(candidates))
		if action == "exclude_avg" {
			candSet := make(map[string]bool, len(candidates))
			for _, a := range candidates {
				candSet[a] = true
			}
			updatedSet := map[string]bool{}
			for _, rid := range targetIDs {
				existing, lerr := st.Research.ListCompetitors(ctx, actor.WorkspaceID, spec.Code, rid)
				if lerr != nil {
					return nil, nil, lerr
				}
				for _, rel := range existing {
					if !candSet[rel.CompetitorASIN] || !rel.IsSelected {
						continue
					}
					rel.IsSelected = false
					if uerr := st.Research.UpsertCompetitor(ctx, actor.WorkspaceID, spec.Code, rid, rel); uerr != nil {
						return nil, nil, uerr
					}
					if !updatedSet[rel.CompetitorASIN] {
						updatedSet[rel.CompetitorASIN] = true
						affectedASINs = append(affectedASINs, rel.CompetitorASIN)
					}
				}
			}
		} else {
			for _, a := range candidates {
				removed := false
				for _, rid := range targetIDs {
					ok, derr := st.Research.DeleteCompetitor(ctx, actor.WorkspaceID, spec.Code, rid, a)
					if derr != nil {
						return nil, nil, derr
					}
					if ok {
						removed = true
					}
				}
				if removed {
					affectedASINs = append(affectedASINs, a)
				}
			}

			if (syncMode == "exclude" || syncMode == "delete") && len(affectedASINs) > 0 && st.Facts != nil {
				evalStates, serr := st.Research.ListEvaluationStatesByASINs(ctx, actor.WorkspaceID, spec.Code, affectedASINs)
				if serr != nil {
					return nil, nil, serr
				}
				for _, a := range affectedASINs {
					stEval, ok := evalStates[a]
					if !ok || !stEval.InScreening {
						continue
					}
					if stEval.ManualStatus != nil && *stEval.ManualStatus == "kept" {
						out.ProtectedKeptCount++
						continue
					}
					if stEval.HasResearch {
						out.ProtectedResearchCount++
						continue
					}
					if syncMode == "delete" {
						if rerr := st.Facts.RemoveProductFromLibrary(ctx, actor.WorkspaceID, spec.Code, a, now); rerr != nil {
							return nil, nil, rerr
						}
					} else {
						if eerr := st.Facts.ExcludeProductInLibrary(ctx, actor.WorkspaceID, spec.Code, a, "低体量竞品清理", actor.ActorID, now); eerr != nil {
							return nil, nil, eerr
						}
					}
					out.ScreeningAffectedCount++
				}
			}
		}

		out.AffectedCount = int32(len(affectedASINs))
		return map[string]any{"asins": candidates, "action": action, "screening_sync": syncMode},
			map[string]any{
				"affected_asins":           affectedASINs,
				"affected_count":           out.AffectedCount,
				"screening_affected_count": out.ScreeningAffectedCount,
				"protected_kept_count":     out.ProtectedKeptCount,
				"protected_research_count": out.ProtectedResearchCount,
			}, nil
	})
	if err != nil {
		return nil, err
	}
	out.Result = *res
	return &out, nil
}

// SwitchPrimarySubject 持久化切换调研主款 ASIN（将竞品池内指定 ASIN 升为主款，原主款退回竞品池）。
func (s *Service) SwitchPrimarySubject(ctx context.Context, actor Actor, in SwitchPrimarySubjectInput) (*SwitchPrimarySubjectResultDTO, error) {
	spec, err := domain.NormalizeMarketplace(in.Meta.Marketplace)
	if err != nil {
		return nil, err
	}
	normASIN, err := domain.NormalizeASIN(in.TargetASIN)
	if err != nil {
		return nil, err
	}

	var prevTargetASIN string
	res, err := s.runRootMutation(ctx, actor, in.Meta, "SwitchPrimarySubject", map[string]any{
		"target_asin": normASIN,
	}, func(st Stores, rec *domain.ResearchAggregate, now time.Time) (any, any, error) {
		if normASIN == rec.TargetASIN {
			return nil, nil, domain.InvalidArgument("目标 ASIN 已是当前代表商品", domain.FieldViolation{Field: "target_asin", Description: "不能与当前代表商品相同"})
		}
		existing, err := st.Research.ListCompetitors(ctx, actor.WorkspaceID, spec.Code, rec.ID)
		if err != nil {
			return nil, nil, err
		}
		var matched *domain.CompetitorRel
		for i := range existing {
			if existing[i].CompetitorASIN == normASIN {
				matched = &existing[i]
				break
			}
		}
		if matched == nil {
			return nil, nil, domain.InvalidArgument("目标 ASIN 不在当前市场样本池中", domain.FieldViolation{Field: "target_asin", Description: "须为已添加的市场样本 ASIN"})
		}

		prevTargetASIN = rec.TargetASIN
		var newSiblings []string
		newSiblingSet := map[string]bool{}
		if st.Facts != nil {
			if siblings, serr := st.Facts.ListSiblingASINs(ctx, actor.WorkspaceID, spec.Code, normASIN); serr == nil {
				newSiblings = siblings
				for _, sibASIN := range siblings {
					newSiblingSet[sibASIN] = true
				}
			}
		}

		sameParentSwitch := matched.Role == domain.RoleSibling || newSiblingSet[prevTargetASIN]
		oldPrimaryRole := domain.RoleDirect
		if sameParentSwitch {
			oldPrimaryRole = domain.RoleSibling
		}
		oldPrimarySortOrder := matched.SortOrder
		if oldPrimarySortOrder < 1 {
			oldPrimarySortOrder = 1
		}

		if err := st.Research.SwitchTargetASIN(
			ctx,
			actor.WorkspaceID,
			spec.Code,
			spec.Currency,
			rec.ID,
			normASIN,
			oldPrimaryRole,
			oldPrimarySortOrder,
			now,
		); err != nil {
			return nil, nil, err
		}

		// 联动同步竞品池中的同父体子体关系：
		// 1. 跨父体切换时，将原主款的同父体子体降级为直接竞品（保留其 IsSelected，不误入外部均价）；
		// 2. 将池内与新主款同父体的竞品标记为同父体子体（默认不计入外部均价）；
		// 3. 在上限内自动补入新主款已入库的其他同父体子体。
		poolASINs := map[string]bool{prevTargetASIN: true}
		maxSort := oldPrimarySortOrder
		for _, comp := range existing {
			if comp.CompetitorASIN == normASIN {
				continue
			}
			poolASINs[comp.CompetitorASIN] = true
			if comp.SortOrder > maxSort {
				maxSort = comp.SortOrder
			}
			if newSiblingSet[comp.CompetitorASIN] {
				if comp.Role != domain.RoleSibling || comp.IsSelected {
					if err := st.Research.UpsertCompetitor(ctx, actor.WorkspaceID, spec.Code, rec.ID, domain.CompetitorRel{
						CompetitorASIN: comp.CompetitorASIN,
						Role:           domain.RoleSibling,
						IsSelected:     false,
						SortOrder:      comp.SortOrder,
					}); err != nil {
						return nil, nil, err
					}
				}
			} else if !sameParentSwitch && comp.Role == domain.RoleSibling {
				if err := st.Research.UpsertCompetitor(ctx, actor.WorkspaceID, spec.Code, rec.ID, domain.CompetitorRel{
					CompetitorASIN: comp.CompetitorASIN,
					Role:           domain.RoleDirect,
					IsSelected:     comp.IsSelected,
					SortOrder:      comp.SortOrder,
				}); err != nil {
					return nil, nil, err
				}
			}
		}

		if st.Facts != nil {
			for _, sibASIN := range newSiblings {
				if sibASIN == normASIN || poolASINs[sibASIN] {
					continue
				}
				if len(poolASINs) >= domain.MaxCompetitorsPerResearch {
					break
				}
				if err := st.Facts.EnsureProductPlaceholder(ctx, actor.WorkspaceID, spec.Code, spec.Currency, sibASIN, now); err != nil {
					return nil, nil, err
				}
				maxSort++
				if err := st.Research.UpsertCompetitor(ctx, actor.WorkspaceID, spec.Code, rec.ID, domain.CompetitorRel{
					CompetitorASIN: sibASIN,
					Role:           domain.RoleSibling,
					IsSelected:     false,
					SortOrder:      maxSort,
				}); err != nil {
					return nil, nil, err
				}
				poolASINs[sibASIN] = true
			}
		}

		// 版本更新会重新写入主款字段，必须使用新主款自己的纳入状态和覆盖价。
		rec.TargetSelected = matched.IsSelected
		rec.TargetValuePriceOverrideMinor = matched.PriceOverrideMinor
		rec.TargetASIN = normASIN
		return map[string]any{
				"target_asin": prevTargetASIN,
			}, map[string]any{
				"target_asin":          normASIN,
				"previous_target_asin": prevTargetASIN,
				"previous_target_role": oldPrimaryRole,
			}, nil
	})
	if err != nil {
		return nil, err
	}
	return &SwitchPrimarySubjectResultDTO{
		Result:             *res,
		TargetASIN:         normASIN,
		PreviousTargetASIN: res.PreviousASIN,
	}, nil
}

// AttachKeyword 关联关键词。
func (s *Service) AttachKeyword(ctx context.Context, actor Actor, in AttachKeywordInput) (*MutationResultDTO, error) {
	spec, err := domain.NormalizeMarketplace(in.Meta.Marketplace)
	if err != nil {
		return nil, err
	}
	var trafficDate *time.Time
	if in.TrafficAsOf != nil && *in.TrafficAsOf != "" {
		t, err := time.Parse("2006-01-02", *in.TrafficAsOf)
		if err != nil {
			return nil, domain.InvalidArgument("traffic_as_of 须为 YYYY-MM-DD", domain.FieldViolation{Field: "traffic_as_of", Description: "日期格式无效"})
		}
		d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
		trafficDate = &d
	}
	var normDisplay, normKey string
	if in.KeywordID == 0 {
		if strings.TrimSpace(in.KeywordText) == "" {
			return nil, domain.InvalidArgument("请提供关键词或 keyword_id", domain.FieldViolation{Field: "keyword_text", Description: "不能为空"})
		}
		var nerr error
		normDisplay, normKey, nerr = domain.NormalizeKeyword(in.KeywordText)
		if nerr != nil {
			return nil, nerr
		}
	}
	subjectASIN := strings.ToUpper(strings.TrimSpace(in.SubjectASIN))
	if subjectASIN != "" {
		var aerr error
		subjectASIN, aerr = domain.NormalizeASIN(subjectASIN)
		if aerr != nil {
			return nil, aerr
		}
	}
	return s.runRootMutation(ctx, actor, in.Meta, "AttachKeyword", map[string]any{
		"keyword_id": in.KeywordID, "keyword_text": normDisplay, "traffic_share_bp": in.TrafficShareBP, "traffic_as_of": in.TrafficAsOf, "subject_asin": subjectASIN,
	}, func(st Stores, rec *domain.ResearchAggregate, now time.Time) (any, any, error) {
		var kw *KeywordFact
		if in.KeywordID > 0 {
			var gerr error
			kw, gerr = st.Keywords.GetByID(ctx, actor.WorkspaceID, spec.Code, in.KeywordID)
			if gerr != nil {
				return nil, nil, gerr
			}
			if kw == nil {
				return nil, nil, domain.NotFound("关键词不存在于当前空间与站点")
			}
		} else {
			var eerr error
			kw, eerr = st.Keywords.EnsureKeyword(ctx, actor.WorkspaceID, spec.Code, normDisplay, normKey, "manual_link", nil, nil, now)
			if eerr != nil {
				return nil, nil, eerr
			}
		}
		targetIsCompetitor := subjectASIN != "" && subjectASIN != rec.TargetASIN
		if targetIsCompetitor {
			comps, err := listGroupCompetitors(ctx, st.Research, actor.WorkspaceID, spec.Code, rec)
			if err != nil {
				return nil, nil, err
			}
			inPool := false
			for _, c := range comps {
				if c.CompetitorASIN == subjectASIN {
					inPool = true
					break
				}
			}
			if !inPool {
				return nil, nil, domain.InvalidArgument("目标主体 ASIN 不在当前调研竞品池中", domain.FieldViolation{Field: "subject_asin", Description: "须为主款或已添加的竞品 ASIN"})
			}
			linksByASIN, err := st.Research.ListKeywordLinksByASINs(ctx, actor.WorkspaceID, spec.Code, []string{subjectASIN})
			if err != nil {
				return nil, nil, err
			}
			existing := linksByASIN[subjectASIN]
			link, noop, err := rec.ValidateAttachKeyword(existing, kw.ID, in.TrafficShareBP, trafficDate)
			if err != nil {
				return nil, nil, err
			}
			if noop {
				return link, map[string]any{"noop": true, "keyword_id": kw.ID, "subject_asin": subjectASIN}, nil
			}
			if err := st.Research.CreateKeywordLinkForASIN(ctx, actor.WorkspaceID, spec.Code, spec.Currency, subjectASIN, link, now); err != nil {
				return nil, nil, err
			}
			return map[string]any{"attached": false, "subject_asin": subjectASIN}, link, nil
		}
		existing, err := st.Research.ListKeywordLinks(ctx, actor.WorkspaceID, spec.Code, rec.ID)
		if err != nil {
			return nil, nil, err
		}
		link, noop, err := rec.ValidateAttachKeyword(existing, kw.ID, in.TrafficShareBP, trafficDate)
		if err != nil {
			return nil, nil, err
		}
		if noop {
			return link, map[string]any{"noop": true, "keyword_id": kw.ID}, nil
		}
		if err := st.Research.CreateKeywordLink(ctx, actor.WorkspaceID, spec.Code, rec.ID, link); err != nil {
			return nil, nil, err
		}
		return map[string]any{"attached": false}, link, nil
	})
}

// RemoveKeyword 移除关键词。
func (s *Service) RemoveKeyword(ctx context.Context, actor Actor, in RemoveKeywordInput) (*MutationResultDTO, error) {
	spec, err := domain.NormalizeMarketplace(in.Meta.Marketplace)
	if err != nil {
		return nil, err
	}
	if in.KeywordID == 0 {
		return nil, domain.InvalidArgument("keyword_id 无效")
	}
	subjectASIN := strings.ToUpper(strings.TrimSpace(in.SubjectASIN))
	if subjectASIN != "" {
		var aerr error
		subjectASIN, aerr = domain.NormalizeASIN(subjectASIN)
		if aerr != nil {
			return nil, aerr
		}
	}
	return s.runRootMutation(ctx, actor, in.Meta, "RemoveKeyword", map[string]any{"keyword_id": in.KeywordID, "subject_asin": subjectASIN},
		func(st Stores, rec *domain.ResearchAggregate, now time.Time) (any, any, error) {
			if subjectASIN != "" && subjectASIN != rec.TargetASIN {
				comps, err := listGroupCompetitors(ctx, st.Research, actor.WorkspaceID, spec.Code, rec)
				if err != nil {
					return nil, nil, err
				}
				inPool := false
				for _, c := range comps {
					if c.CompetitorASIN == subjectASIN {
						inPool = true
						break
					}
				}
				if !inPool {
					return nil, nil, domain.InvalidArgument("目标主体 ASIN 不在当前调研竞品池中", domain.FieldViolation{Field: "subject_asin", Description: "须为主款或已添加的竞品 ASIN"})
				}
				deleted, err := st.Research.DeleteKeywordLinkForASIN(ctx, actor.WorkspaceID, spec.Code, subjectASIN, in.KeywordID)
				if err != nil {
					return nil, nil, err
				}
				if deleted {
					linksByASIN, err := st.Research.ListKeywordLinksByASINs(ctx, actor.WorkspaceID, spec.Code, []string{subjectASIN})
					if err != nil {
						return nil, nil, err
					}
					remaining := linksByASIN[subjectASIN]
					for i := range remaining {
						remaining[i].RankOrder = int32(i + 1)
					}
					if err := st.Research.UpdateKeywordRanksForASIN(ctx, actor.WorkspaceID, spec.Code, subjectASIN, remaining); err != nil {
						return nil, nil, err
					}
				}
				return map[string]any{"keyword_id": in.KeywordID, "subject_asin": subjectASIN, "existed": deleted}, map[string]any{"removed": deleted, "subject_asin": subjectASIN}, nil
			}
			deleted, err := st.Research.DeleteKeywordLink(ctx, actor.WorkspaceID, spec.Code, rec.ID, in.KeywordID)
			if err != nil {
				return nil, nil, err
			}
			if deleted {
				remaining, err := st.Research.ListKeywordLinks(ctx, actor.WorkspaceID, spec.Code, rec.ID)
				if err != nil {
					return nil, nil, err
				}
				for i := range remaining {
					remaining[i].RankOrder = int32(i + 1)
				}
				if err := st.Research.UpdateKeywordRanks(ctx, actor.WorkspaceID, spec.Code, rec.ID, remaining); err != nil {
					return nil, nil, err
				}
			}
			return map[string]any{"keyword_id": in.KeywordID, "existed": deleted}, map[string]any{"removed": deleted}, nil
		})
}

// SetKeywordVisibility 设置关键词显隐状态。
func (s *Service) SetKeywordVisibility(ctx context.Context, actor Actor, in SetKeywordVisibilityInput) (*MutationResultDTO, error) {
	spec, err := domain.NormalizeMarketplace(in.Meta.Marketplace)
	if err != nil {
		return nil, err
	}
	if in.KeywordID == 0 {
		return nil, domain.InvalidArgument("keyword_id 无效")
	}
	if in.Visible == nil {
		return nil, domain.InvalidArgument("必须显式提供 visible 布尔值", domain.FieldViolation{Field: "visible", Description: "必填"})
	}
	return s.runRootMutation(ctx, actor, in.Meta, "SetKeywordVisibility", map[string]any{
		"keyword_id": in.KeywordID, "visible": *in.Visible,
	}, func(st Stores, rec *domain.ResearchAggregate, now time.Time) (any, any, error) {
		found, err := st.Research.UpdateKeywordVisibility(ctx, actor.WorkspaceID, spec.Code, rec.ID, in.KeywordID, *in.Visible)
		if err != nil {
			return nil, nil, err
		}
		if !found {
			return nil, nil, domain.NotFound("关键词关联不存在")
		}
		return map[string]any{"keyword_id": in.KeywordID}, map[string]any{"keyword_id": in.KeywordID, "visible": *in.Visible}, nil
	})
}

// ReorderKeywords 重新排序关键词列表。
func (s *Service) ReorderKeywords(ctx context.Context, actor Actor, in ReorderKeywordsInput) (*MutationResultDTO, error) {
	spec, err := domain.NormalizeMarketplace(in.Meta.Marketplace)
	if err != nil {
		return nil, err
	}
	request := map[string]any{"keyword_ids": in.KeywordIDs}
	if in.SubjectASIN != "" {
		request["subject_asin"] = in.SubjectASIN
	}
	return s.runRootMutation(ctx, actor, in.Meta, "ReorderKeywords", request, func(st Stores, rec *domain.ResearchAggregate, now time.Time) (any, any, error) {
		if in.SubjectASIN != "" && in.SubjectASIN != rec.TargetASIN {
			asin, e := checkAnalysisProduct(ctx, st.Research, actor.WorkspaceID, spec.Code, rec.ID, in.SubjectASIN)
			if e != nil {
				return nil, nil, e
			}
			links, e := st.Research.ListKeywordLinksByASINs(ctx, actor.WorkspaceID, spec.Code, []string{asin})
			if e != nil {
				return nil, nil, e
			}
			existing := links[asin]
			reordered, e := rec.ValidateReorderKeywords(existing, in.KeywordIDs)
			if e != nil {
				return nil, nil, e
			}
			if e = st.Research.UpdateKeywordRanksForASIN(ctx, actor.WorkspaceID, spec.Code, asin, reordered); e != nil {
				return nil, nil, e
			}
			return existing, map[string]any{"subject_asin": asin, "keywords": reordered}, nil
		}
		existing, e := st.Research.ListKeywordLinks(ctx, actor.WorkspaceID, spec.Code, rec.ID)
		if e != nil {
			return nil, nil, e
		}
		reordered, e := rec.ValidateReorderKeywords(existing, in.KeywordIDs)
		if e != nil {
			return nil, nil, e
		}
		if e = st.Research.UpdateKeywordRanks(ctx, actor.WorkspaceID, spec.Code, rec.ID, reordered); e != nil {
			return nil, nil, e
		}
		return existing, reordered, nil
	})
}

// checkAnalysisProduct 在已锁定的入口市场内校验本次操作指定的商品，组合与明细归属分开处理。
func checkAnalysisProduct(ctx context.Context, repo ResearchRepo, ws uint64, mp string, id uint64, raw string) (string, error) {
	asin, err := domain.NormalizeASIN(raw)
	if err != nil {
		return "", err
	}
	entry, err := repo.GetByIDForUpdate(ctx, ws, mp, id)
	if err != nil {
		return "", err
	}
	if entry == nil || entry.Archived || entry.ID != id {
		return "", scopeConflict()
	}
	if entry.TargetASIN == asin {
		return asin, nil
	}
	items, err := repo.ListCompetitors(ctx, ws, mp, id)
	if err != nil {
		return "", err
	}
	for _, item := range items {
		if item.CompetitorASIN == asin {
			return asin, nil
		}
	}
	return "", domain.InvalidArgument("当前分析商品不在此市场样本池中，请刷新后重试")
}

// SaveConclusion 保存调研结论。
func (s *Service) SaveConclusion(ctx context.Context, actor Actor, in SaveConclusionInput) (*MutationResultDTO, error) {
	return s.runRootMutation(ctx, actor, in.Meta, "SaveConclusion", map[string]any{
		"status": in.Status, "note_trend": in.NoteTrend, "note_diff": in.NoteDiff, "note_summary": in.NoteSummary,
		"reject_competitor_asins": in.RejectCompetitorASINs,
	}, func(st Stores, rec *domain.ResearchAggregate, now time.Time) (any, any, error) {
		before := map[string]any{
			"status": rec.Status, "note_trend": rec.NoteTrend, "note_diff": rec.NoteDiff, "note_summary": rec.NoteSummary,
		}
		if err := rec.ApplyConclusion(in.Status, in.NoteTrend, in.NoteDiff, in.NoteSummary, actor.ActorID, now); err != nil {
			return nil, nil, err
		}
		if rec.Group != nil && rec.Group.CompositeID == 0 {
			if err := syncMembers(ctx, st, actor, rec, now, false, in.Meta.OperationID); err != nil {
				return nil, nil, err
			}
		}
		var rejectedCompetitors []string
		if in.Status == domain.StatusRejected && len(in.RejectCompetitorASINs) > 0 {
			comps, err := listGroupCompetitors(ctx, st.Research, actor.WorkspaceID, rec.Marketplace, rec)
			if err != nil {
				return nil, nil, err
			}
			allowed := make(map[string]struct{}, len(comps))
			for _, c := range comps {
				allowed[strings.ToUpper(strings.TrimSpace(c.CompetitorASIN))] = struct{}{}
			}
			targets := make([]string, 0, len(in.RejectCompetitorASINs))
			seen := make(map[string]struct{}, len(in.RejectCompetitorASINs))
			for _, raw := range in.RejectCompetitorASINs {
				asin := strings.ToUpper(strings.TrimSpace(raw))
				if asin == "" || asin == strings.ToUpper(rec.TargetASIN) {
					continue
				}
				if _, ok := allowed[asin]; !ok {
					continue
				}
				if _, dup := seen[asin]; dup {
					continue
				}
				seen[asin] = struct{}{}
				targets = append(targets, asin)
			}
			if len(targets) > 0 {
				compNote := fmt.Sprintf("随主品 %s 调研放弃", rec.TargetASIN)
				if summary := strings.TrimSpace(rec.NoteSummary); summary != "" {
					compNote = fmt.Sprintf("随主品 %s 调研放弃：%s", rec.TargetASIN, summary)
				}
				if repo, ok := st.Research.(interface {
					SetRejectionSource(context.Context, uint64, string, uint64) error
				}); ok {
					if err := repo.SetRejectionSource(ctx, actor.WorkspaceID, rec.Marketplace, rec.ID); err != nil {
						return nil, nil, err
					}
				}
				rejectedCompetitors, err = st.Research.RejectCompetitorsFromConclusion(
					ctx, actor.WorkspaceID, rec.Marketplace, targets, compNote, actor.ActorID, now,
				)
				if err != nil {
					return nil, nil, err
				}
			}
		}
		after := map[string]any{
			"status": rec.Status, "note_trend": rec.NoteTrend, "note_diff": rec.NoteDiff, "note_summary": rec.NoteSummary,
		}
		if len(rejectedCompetitors) > 0 {
			after["rejected_competitor_asins"] = rejectedCompetitors
		}
		return before, after, nil
	})
}

// appendToMember 将新增竞品同步到指定单款，通用入口优先使用首个有余量的成员。
func appendToMember(ctx context.Context, st Stores, actor Actor, rec *domain.ResearchAggregate, owner uint64, rel domain.CompetitorRel, now time.Time) error {
	for _, member := range rec.Group.Members {
		if owner != 0 && owner != member.ID && owner != rec.ID {
			continue
		}
		src, e := st.Research.GetByIDForUpdate(ctx, actor.WorkspaceID, rec.Marketplace, member.ID)
		if e != nil {
			return e
		}
		if src == nil || src.Archived || src.Group == nil || src.Group.CompositeID != rec.ID {
			return scopeConflict()
		}
		list, e := st.Research.ListCompetitors(ctx, actor.WorkspaceID, rec.Marketplace, member.ID)
		if e != nil {
			return e
		}
		if len(list) >= domain.MaxCompetitorsPerResearch {
			continue
		}
		next, existed, e := src.ValidateSetCompetitor(list, rel.CompetitorASIN, rel.Role, &rel.IsSelected, nil)
		if e != nil {
			return e
		}
		if existed {
			return scopeConflict()
		}
		if e = st.Research.UpsertCompetitor(ctx, actor.WorkspaceID, rec.Marketplace, member.ID, next); e != nil {
			return e
		}
		src.Version++
		src.UpdatedBy = actor.ActorID
		src.UpdatedAt = now
		return st.Research.UpdateRecordVersioned(ctx, src, src.Version-1)
	}
	return domain.InvalidArgument("指定成员不在组合内或单款竞品已满 50 个")
}
