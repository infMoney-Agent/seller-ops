package interfaces

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"
	"seller-ops/backend/internal/application/selection/research"
	"seller-ops/backend/internal/domain/selection/research"
	"seller-ops/backend/internal/rpctrace"
	commonv1 "seller-ops/contracts/sellerops/common/v1"
	researchv1 "seller-ops/contracts/sellerops/research/v1"
	"seller-ops/contracts/sellerops/research/v1/researchv1connect"
)

const ResearchRPCPrefix = "/sellerops.research.v1.ResearchService/"

type ActorResolver func(ctx context.Context) (application.Actor, error)

type ConnectHandler struct {
	svc          *application.Service
	resolveActor ActorResolver
}

// NewConnectHandler 创建 Connect RPC 服务处理器。
func NewConnectHandler(svc *application.Service, resolveActor ActorResolver) *ConnectHandler {
	return &ConnectHandler{svc: svc, resolveActor: resolveActor}
}

// Register 向 HTTP 路由复用器注册服务处理器。
func (h *ConnectHandler) Register(mux *http.ServeMux, authMiddleware func(http.Handler) http.Handler) {
	path, handler := researchv1connect.NewResearchServiceHandler(
		h,
		connect.WithReadMaxBytes(2*1024*1024),
		connect.WithInterceptors(rpctrace.Interceptor("research")),
	)
	mux.Handle(path, authMiddleware(handler))
}

// toConnectError 将领域错误转换为 Connect RPC 错误响应。
func toConnectError(err error) *connect.Error {
	if err == nil {
		return nil
	}
	var de *domain.Error
	if errors.As(err, &de) {
		code := connect.CodeInternal
		switch de.Code {
		case domain.CodeUnauthenticated:
			code = connect.CodeUnauthenticated
		case domain.CodePermissionDenied:
			code = connect.CodePermissionDenied
		case domain.CodeNotFound:
			code = connect.CodeNotFound
		case domain.CodeInvalidArgument:
			code = connect.CodeInvalidArgument
		case domain.CodeFailedPrecondition:
			code = connect.CodeFailedPrecondition
		case domain.CodeAborted:
			code = connect.CodeAborted
		case domain.CodeAlreadyExists:
			code = connect.CodeAlreadyExists
		case domain.CodeResourceExhausted:
			code = connect.CodeResourceExhausted
		case domain.CodeUnavailable:
			code = connect.CodeUnavailable
		}
		ce := connect.NewError(code, errors.New(de.Message))
		if de.CurrentVersion != nil {
			ce.Meta().Set("x-research-current-version", strconv.FormatUint(*de.CurrentVersion, 10))
		}
		if len(de.Violations) > 0 {
			if b, e := json.Marshal(de.Violations); e == nil {
				ce.Meta().Set("x-research-field-violations", string(b))
			}
		}
		if detail, e := connect.NewErrorDetail(&commonv1.ErrorDetail{
			Reason: de.Reason,
		}); e == nil {
			ce.AddDetail(detail)
		}
		return ce
	}
	return connect.NewError(connect.CodeInternal, errors.New("调研服务处理失败"))
}

// toProtoStatus 将领域状态转换为 Proto 协议结构。
func toProtoStatus(s domain.Status) researchv1.Status {
	switch s {
	case domain.StatusPending:
		return researchv1.Status_STATUS_PENDING
	case domain.StatusInProgress:
		return researchv1.Status_STATUS_IN_PROGRESS
	case domain.StatusApproved:
		return researchv1.Status_STATUS_APPROVED
	case domain.StatusRejected:
		return researchv1.Status_STATUS_REJECTED
	default:
		return researchv1.Status_STATUS_UNSPECIFIED
	}
}

// fromProtoStatus 将 Proto 协议状态转换为领域结构。
func fromProtoStatus(s researchv1.Status) domain.Status {
	switch s {
	case researchv1.Status_STATUS_PENDING:
		return domain.StatusPending
	case researchv1.Status_STATUS_IN_PROGRESS:
		return domain.StatusInProgress
	case researchv1.Status_STATUS_APPROVED:
		return domain.StatusApproved
	case researchv1.Status_STATUS_REJECTED:
		return domain.StatusRejected
	default:
		return ""
	}
}

// toProtoTrend 将领域趋势转换为 Proto 协议结构。
func toProtoTrend(t domain.Trend) researchv1.Trend {
	switch t {
	case domain.TrendUptrend:
		return researchv1.Trend_TREND_UPTREND
	case domain.TrendStable:
		return researchv1.Trend_TREND_STABLE
	case domain.TrendDowntrend:
		return researchv1.Trend_TREND_DOWNTREND
	default:
		return researchv1.Trend_TREND_UNKNOWN
	}
}

// toProtoRole 将领域角色转换为 Proto 协议结构。
func toProtoRole(r domain.Role) researchv1.Role {
	switch r {
	case domain.RoleBenchmark:
		return researchv1.Role_ROLE_BENCHMARK
	case domain.RoleDirect:
		return researchv1.Role_ROLE_DIRECT
	case domain.RoleBudget:
		return researchv1.Role_ROLE_BUDGET
	case domain.RoleOther:
		return researchv1.Role_ROLE_OTHER
	case domain.RoleSibling:
		return researchv1.Role_ROLE_SIBLING
	default:
		return researchv1.Role_ROLE_UNSPECIFIED
	}
}

// fromProtoRole 将 Proto 协议角色转换为领域结构。
func fromProtoRole(r researchv1.Role) domain.Role {
	switch r {
	case researchv1.Role_ROLE_BENCHMARK:
		return domain.RoleBenchmark
	case researchv1.Role_ROLE_DIRECT:
		return domain.RoleDirect
	case researchv1.Role_ROLE_BUDGET:
		return domain.RoleBudget
	case researchv1.Role_ROLE_OTHER:
		return domain.RoleOther
	case researchv1.Role_ROLE_SIBLING:
		return domain.RoleSibling
	default:
		return ""
	}
}

// optTimestamp 处理接口请求：opt时间戳。
func optTimestamp(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}
	return timestamppb.New(t.UTC())
}

// toProtoRecord 将领域主记录转换为 Proto 协议结构。
func toProtoRecord(r domain.ResearchAggregate) *researchv1.Record {
	var name string
	var members []*researchv1.ResearchMember
	if r.Group != nil {
		name = r.Group.Name
		for _, m := range r.Group.Members {
			members = append(members, &researchv1.ResearchMember{Id: m.ID, Asin: m.ASIN})
		}
	}
	return &researchv1.Record{Archived: r.Archived,
		Name: r.Name, GroupName: name, GroupMembers: members,
		Id:              r.ID,
		Marketplace:     r.Marketplace,
		TargetAsin:      r.TargetASIN,
		Status:          toProtoStatus(r.Status),
		NoteTrend:       r.NoteTrend,
		NoteDiff:        r.NoteDiff,
		NoteSummary:     r.NoteSummary,
		Version:         r.Version,
		UpdatedAt:       timestamppb.New(r.UpdatedAt.UTC()),
		LastConcludedAt: optTimestamp(r.LastConcludedAt),
	}
}

// toProtoProduct 将领域商品转换为 Proto 协议结构。
func toProtoProduct(p application.ProductFact) *researchv1.Product {
	var launchStr *string
	if p.LaunchDate != nil {
		s := p.LaunchDate.Format("2006-01-02")
		launchStr = &s
	}
	var rating32 *int32
	if p.RatingHundredths != nil {
		v := int32(*p.RatingHundredths)
		rating32 = &v
	}
	return &researchv1.Product{
		Asin:             p.ASIN,
		ParentAsin:       p.ParentASIN,
		Title:            p.Title,
		TitleZh:          p.TitleZh,
		TitleEn:          p.TitleEn,
		ImageUrl:         p.ImageURL,
		SellerRegion:     p.SellerRegion,
		SellerName:       p.SellerName,
		Currency:         p.Currency,
		PriceMinor:       p.PriceMinor,
		PriceAsOf:        optTimestamp(p.PriceAsOf),
		Fulfillment:      p.Fulfillment,
		LaunchDate:       launchStr,
		RatingHundredths: rating32,
		ReviewCount:      p.ReviewCount,
		NetWeightGrams:   p.NetWeightGrams,
		GrossWeightGrams: p.GrossWeightGrams,
	}
}

// toProtoMonthlyPoint 将领域月度时序时序数据点转换为 Proto 协议结构。
func toProtoMonthlyPoint(pt domain.MonthlyPointView) *researchv1.MonthlyPoint {
	return &researchv1.MonthlyPoint{
		Month:             pt.Month,
		Sales:             pt.Sales,
		SalesLowerBound:   pt.SalesLowerBound,
		RevenueLowerBound: pt.RevenueLowerBound,
		RevenueMinor:      pt.RevenueMinor,
		AvgPriceMinor:     pt.AvgPriceMinor,
		BsrRank:           pt.BSRRank,
		BsrCategory:       pt.BSRCategory,
		AvgPriceDerived:   pt.AvgPriceDerived,
		Incomplete:        pt.Incomplete,
		ImportedAt:        optTimestamp(pt.ImportedAt),
		SourceAsOf:        optTimestamp(pt.SourceAsOf),
		Source:            pt.Source,
	}
}

// toProtoStats 将领域统计指标转换为 Proto 协议结构。
func toProtoStats(s domain.WindowStats) *researchv1.Stats {
	return &researchv1.Stats{
		AvgMonthlySales:           s.AvgMonthlySales,
		AvgMonthlySalesLowerBound: s.AvgMonthlySalesLowerBound,
		ValidSalesMonths:          s.ValidSalesMonths,
		YoyBp:                     s.YoYBP,
		TrendLevel:                s.TrendLevel,
		LastSalesMonth:            s.LastSalesMonth,
		MissingTailMonths:         s.MissingTailMonths,
		RecentAvgSales:            s.RecentAvgSales,
		RecentAvgLowerBound:       s.RecentAvgLowerBound,
		RecentState:               s.RecentState,
		PeakMonth:                 s.PeakMonth,
		RepeatedSwings:            s.RepeatedSwings,
		ChangeBp:                  s.ChangeBP,
		ChangeBound:               s.ChangeBound,
		QuarterYoyBp:              s.QuarterYoYBP,
		Streak:                    s.Streak,
		PeakValleyRatioBp:         s.PeakValleyRatioBP,
		Trend:                     toProtoTrend(s.Trend),
		Warnings:                  s.Warnings,
	}
}

// toProtoUpstream 将领域上游初筛转换为 Proto 协议结构。
func toProtoUpstream(u application.UpstreamSummary) *researchv1.Upstream {
	return &researchv1.Upstream{
		Matched:         u.Matched,
		ImageUrl:        u.ImageURL,
		ManualStatus:    u.ManualStatus,
		ProfitMarginBp:  u.ProfitMarginBP,
		UnitProfitMinor: u.UnitProfitMinor,
		CalculatedAt:    optTimestamp(u.CalculatedAt),
		CategoryPath:    u.CategoryPath,
	}
}

// toProtoComparison 将领域价格对比转换为 Proto 协议结构。
func toProtoComparison(c domain.PriceComparison) *researchv1.Comparison {
	return &researchv1.Comparison{
		CompetitorAvgPriceMinor: c.CompetitorAvgPriceMinor,
		EffectivePriceCount:     c.EffectivePriceCount,
		PriceGapBp:              c.PriceGapBP,
		Warnings:                c.Warnings,
	}
}

// toProtoKeyword 将领域关键词转换为 Proto 协议结构。
func toProtoKeyword(k application.KeywordSummaryDTO) *researchv1.Keyword {
	return &researchv1.Keyword{
		Id:                 k.ID,
		Text:               k.Text,
		TextZh:             k.TextZh,
		LatestSearchVolume: k.LatestSearchVolume,
		LatestMonth:        k.LatestMonth,
	}
}

// toProtoAuditLog 将领域审计审计日志转换为 Proto 协议结构。
func toProtoAuditLog(l application.AuditLogEntry) *researchv1.AuditLog {
	return &researchv1.AuditLog{
		Id:               l.ID,
		CommandType:      l.CommandType,
		ActorDisplayName: l.ActorDisplayName,
		BeforeJson:       string(l.BeforeJSON),
		AfterJson:        string(l.AfterJSON),
		ResultVersion:    l.ResultVersion,
		CreatedAt:        timestamppb.New(l.CreatedAt.UTC()),
	}
}

// toProtoMutationResult 将领域变更操作结果转换为 Proto 协议结构。
func toProtoMutationResult(m *application.MutationResultDTO) *researchv1.MutationResult {
	return &researchv1.MutationResult{EffectiveResearchId: m.EffectiveResearchID, EffectiveVersion: m.EffectiveVersion, SavedId: m.SavedID,
		Version:   m.Version,
		UpdatedAt: timestamppb.New(m.UpdatedAt.UTC()),
	}
}

// toProtoImportPreview 将领域导入预览转换为 Proto 协议结构。
func toProtoImportPreview(p *application.ImportPreviewDTO) *researchv1.ImportPreview {
	rows := make([]*researchv1.ImportRow, len(p.Rows))
	for i, r := range p.Rows {
		var issues []string
		_ = json.Unmarshal(r.IssuesJSON, &issues)
		rows[i] = &researchv1.ImportRow{
			RowNumber:      r.RowNumber,
			EntityKey:      r.EntityKey,
			Action:         r.Action,
			NormalizedJson: string(r.NormalizedJSON),
			Issues:         issues,
			Resolution:     r.Resolution,
		}
	}
	return &researchv1.ImportPreview{
		BatchId:       p.BatchID,
		Status:        p.Status,
		RowCount:      p.RowCount,
		ErrorCount:    p.ErrorCount,
		ConflictCount: p.ConflictCount,
		Rows:          rows,
		ExpiresAt:     timestamppb.New(p.ExpiresAt.UTC()),
		SummaryJson:   p.SummaryJSON,
	}
}

// extractMeta 从 Proto 请求中提取乐观锁与幂等元数据。
func extractMeta(m *researchv1.MutationMeta) application.MutationMetaInput {
	if m == nil {
		return application.MutationMetaInput{}
	}
	var mkt string
	var recID uint64
	if m.Key != nil {
		mkt = m.Key.Marketplace
		recID = m.Key.ResearchId
	}
	return application.MutationMetaInput{
		Marketplace:     mkt,
		ResearchID:      recID,
		ExpectedVersion: m.ExpectedVersion, OwnerResearchID: m.OwnerResearchId,
		OperationID: m.OperationId,
	}
}

// ---------------------------------------------------------------------------
// 15 RPC Implementations
// ---------------------------------------------------------------------------

// EnsureResearch 幂等确保商品调研。
func (h *ConnectHandler) EnsureResearch(ctx context.Context, req *connect.Request[researchv1.EnsureResearchRequest]) (*connect.Response[researchv1.EnsureResearchResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	rec, err := h.svc.EnsureResearchWithOptions(ctx, actor, req.Msg.Marketplace, req.Msg.Asin, req.Msg.GetName(), req.Msg.GetCreateNew())
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.EnsureResearchResponse{Record: toProtoRecord(*rec)}), nil
}

// ListResearch 查询列表：商品调研。
func (h *ConnectHandler) ListResearch(ctx context.Context, req *connect.Request[researchv1.ListResearchRequest]) (*connect.Response[researchv1.ListResearchResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	var winMonths int32
	var endMonth *string
	if req.Msg.Window != nil {
		winMonths = req.Msg.Window.Months
		endMonth = req.Msg.Window.EndMonth
	}
	statuses := make([]domain.Status, len(req.Msg.Statuses))
	for i, st := range req.Msg.Statuses {
		statuses[i] = fromProtoStatus(st)
	}
	res, err := h.svc.ListResearch(ctx, actor, application.ListResearchInput{
		Marketplace:       req.Msg.Marketplace,
		WindowMonths:      winMonths,
		EndMonth:          endMonth,
		Keyword:           req.Msg.Keyword,
		Statuses:          statuses,
		ManualStatus:      req.Msg.ManualStatus,
		HighMarginOnly:    req.Msg.HighMarginOnly,
		MinProfitMarginBP: req.Msg.MinProfitMarginBp,
		UptrendOnly:       req.Msg.UptrendOnly,
		TrendLevels:       req.Msg.TrendLevels,
		SortBy:            req.Msg.SortBy,
		Descending:        req.Msg.Descending,
		Page:              req.Msg.Page,
		PageSize:          req.Msg.PageSize,
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	items := make([]*researchv1.ListItem, len(res.Items))
	for i, it := range res.Items {
		spark := make([]*researchv1.MonthlyPoint, len(it.Sparkline))
		for j, pt := range it.Sparkline {
			spark[j] = toProtoMonthlyPoint(pt)
		}
		var firstKW *researchv1.Keyword
		if it.FirstKeyword != nil {
			firstKW = toProtoKeyword(*it.FirstKeyword)
		}
		keywords := make([]*researchv1.Keyword, 0, len(it.Keywords))
		for _, keyword := range it.Keywords {
			keywords = append(keywords, toProtoKeyword(keyword))
		}
		items[i] = &researchv1.ListItem{
			Record:          toProtoRecord(it.Record),
			Product:         toProtoProduct(it.Product),
			Upstream:        toProtoUpstream(it.Upstream),
			Stats:           toProtoStats(it.Stats),
			Sparkline:       spark,
			FirstKeyword:    firstKW,
			Keywords:        keywords,
			CompetitorCount: it.CompetitorCount,
			Comparison:      toProtoComparison(it.Comparison),
			ActiveCostPlan:  toProtoCostPlanSummary(it.ActiveCostPlan),
			ReviewSummary:   toProtoReviewSummary(it.ReviewSummary),
		}
	}
	return connect.NewResponse(&researchv1.ListResearchResponse{
		Items: items,
		Total: res.Total,
		Kpis: &researchv1.Kpis{
			ResearchCount:             res.Kpis.ResearchCount,
			ApprovedCount:             res.Kpis.ApprovedCount,
			AvgMonthlySales:           res.Kpis.AvgMonthlySales,
			AvgMonthlySalesLowerBound: res.Kpis.AvgMonthlySalesLowerBound,
			ValidProductCount:         res.Kpis.ValidProductCount,
			CompetitorLinkCount:       res.Kpis.CompetitorLinkCount,
		},
		EndMonth:     res.EndMonth,
		Page:         res.Page,
		PageSize:     res.PageSize,
		CalculatedAt: timestamppb.New(res.CalculatedAt.UTC()),
	}), nil
}

// GetResearch 获取商品调研。
func (h *ConnectHandler) GetResearch(ctx context.Context, req *connect.Request[researchv1.GetResearchRequest]) (*connect.Response[researchv1.GetResearchResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	var mkt string
	var recID uint64
	if req.Msg.Key != nil {
		mkt = req.Msg.Key.Marketplace
		recID = req.Msg.Key.ResearchId
	}
	var winMonths int32
	var endMonth *string
	if req.Msg.Window != nil {
		winMonths = req.Msg.Window.Months
		endMonth = req.Msg.Window.EndMonth
	}
	sections := make([]string, 0, len(req.Msg.Sections))
	for _, s := range req.Msg.Sections {
		switch s {
		case researchv1.DetailSection_DETAIL_SECTION_OVERVIEW:
			sections = append(sections, application.DetailSectionOverview)
		case researchv1.DetailSection_DETAIL_SECTION_COMPETITORS:
			sections = append(sections, application.DetailSectionCompetitors)
		case researchv1.DetailSection_DETAIL_SECTION_COMPETITOR_POINTS:
			sections = append(sections, application.DetailSectionCompetitorPoints)
		case researchv1.DetailSection_DETAIL_SECTION_KEYWORDS:
			sections = append(sections, application.DetailSectionKeywords)
		case researchv1.DetailSection_DETAIL_SECTION_REVIEWS:
			sections = append(sections, application.DetailSectionReviews)
		case researchv1.DetailSection_DETAIL_SECTION_COST_PLANS:
			sections = append(sections, application.DetailSectionCostPlans)
		case researchv1.DetailSection_DETAIL_SECTION_LOGS:
			sections = append(sections, application.DetailSectionLogs)
		}
	}
	d, err := h.svc.GetResearch(ctx, actor, application.GetResearchInput{
		Marketplace:         mkt,
		ResearchID:          recID,
		WindowMonths:        winMonths,
		EndMonth:            endMonth,
		Sections:            sections,
		KeywordSeriesMonths: req.Msg.KeywordSeriesMonths,
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	pts := make([]*researchv1.MonthlyPoint, len(d.Points))
	for i, pt := range d.Points {
		pts[i] = toProtoMonthlyPoint(pt)
	}
	kws := make([]*researchv1.KeywordLink, len(d.Keywords))
	for i, kl := range d.Keywords {
		kpts := make([]*researchv1.KeywordPoint, len(kl.Points))
		for j, kp := range kl.Points {
			imp := kp.UpdatedAt
			kpts[j] = &researchv1.KeywordPoint{
				Month:          kp.StatMonth.Format("2006-01"),
				SearchVolume:   kp.SearchVolume,
				PurchaseVolume: kp.PurchaseVolume,
				PurchaseRateBp: kp.PurchaseRateBP,
				AbaRank:        kp.ABARank,
				ImportedAt:     optTimestamp(&imp),
				SourceAsOf:     optTimestamp(kp.SourceAsOf),
				Source:         kp.Source,
			}
		}
		kws[i] = &researchv1.KeywordLink{
			Keyword:        toProtoKeyword(kl.Keyword),
			RankOrder:      kl.RankOrder,
			TrafficShareBp: kl.TrafficShareBP,
			TrafficAsOf:    kl.TrafficAsOf,
			Visible:        kl.Visible,
			Points:         kpts,
			SourceAsins:    kl.SourceASINs,
		}
	}
	comps := make([]*researchv1.Competitor, len(d.Competitors))
	for i, c := range d.Competitors {
		comps[i] = toProtoCompetitor(c)
	}
	logs := make([]*researchv1.AuditLog, len(d.RecentLogs))
	for i, l := range d.RecentLogs {
		logs[i] = toProtoAuditLog(l)
	}
	costPlans := make([]*researchv1.CostPlan, len(d.CostPlans))
	for i, cp := range d.CostPlans {
		costPlans[i] = toProtoCostPlan(cp)
	}
	reviewInsights := make([]*researchv1.ReviewInsight, len(d.ReviewInsights))
	for i, ri := range d.ReviewInsights {
		reviewInsights[i] = toProtoReviewInsight(ri)
	}
	subjectKeywords := make([]*researchv1.SubjectKeywords, len(d.SubjectKeywords))
	for i, sk := range d.SubjectKeywords {
		subjectKeywords[i] = &researchv1.SubjectKeywords{
			Asin:       sk.ASIN,
			KeywordIds: sk.KeywordIDs,
		}
	}
	var protoCounts *researchv1.DetailCounts
	if d.Counts != nil {
		protoCounts = &researchv1.DetailCounts{
			KeywordCount:             d.Counts.KeywordCount,
			CompetitorCount:          d.Counts.CompetitorCount,
			ValueAnalysisFilledCount: d.Counts.ValueAnalysisFilledCount,
			ReviewInsightCount:       d.Counts.ReviewInsightCount,
			CostPlanCount:            d.Counts.CostPlanCount,
			LogCount:                 d.Counts.LogCount,
		}
	}
	return connect.NewResponse(&researchv1.GetResearchResponse{
		Detail: &researchv1.Detail{LabelGroups: protoGroups(d.LabelGroups), HistoricalGroupIds: d.HistoricalGroupIDs,
			Record:             toProtoRecord(d.Record),
			Product:            toProtoProduct(d.Product),
			Upstream:           toProtoUpstream(d.Upstream),
			Stats_12M:          toProtoStats(d.Stats12m),
			Stats_24M:          toProtoStats(d.Stats24m),
			EndMonth:           d.EndMonth,
			Points:             pts,
			Keywords:           kws,
			Competitors:        comps,
			Comparison:         toProtoComparison(d.Comparison),
			RecentLogs:         logs,
			Warnings:           d.Warnings,
			CostPlans:          costPlans,
			ReviewInsights:     reviewInsights,
			SubjectKeywords:    subjectKeywords,
			TargetValueMetrics: toProtoCompetitorValueMetrics(d.TargetValueMetrics),
			Counts:             protoCounts,
			TargetSelected:     d.TargetSelected,
		},
	}), nil
}

// SearchKeywords 搜索关键词列表。
func (h *ConnectHandler) SearchKeywords(ctx context.Context, req *connect.Request[researchv1.SearchKeywordsRequest]) (*connect.Response[researchv1.SearchKeywordsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	res, err := h.svc.SearchKeywords(ctx, actor, application.SearchKeywordsInput{
		Marketplace: req.Msg.Marketplace,
		Query:       req.Msg.Query,
		PageSize:    req.Msg.PageSize,
		Cursor:      req.Msg.Cursor,
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	items := make([]*researchv1.Keyword, len(res.Items))
	for i, k := range res.Items {
		items[i] = toProtoKeyword(k)
	}
	return connect.NewResponse(&researchv1.SearchKeywordsResponse{
		Items:      items,
		NextCursor: res.NextCursor,
	}), nil
}

// toProtoCompetitor 将竞品数据转换为协议消息。
func toProtoCompetitor(c application.CompetitorDetailDTO) *researchv1.Competitor {
	cPts := make([]*researchv1.MonthlyPoint, len(c.Points))
	for j, pt := range c.Points {
		cPts[j] = toProtoMonthlyPoint(pt)
	}
	return &researchv1.Competitor{Upstream: toProtoUpstream(c.Upstream),
		Product:        toProtoProduct(c.Product),
		Role:           toProtoRole(c.Role),
		Selected:       c.Selected,
		SortOrder:      c.SortOrder,
		Stats:          toProtoStats(c.Stats),
		Points:         cPts,
		HasResearch:    c.HasResearch,
		ResearchStatus: toProtoStatus(c.ResearchStatus),
		InScreening:    c.InScreening,
		ManualStatus:   c.ManualStatus,
		ValueMetrics:   toProtoCompetitorValueMetrics(c.ValueMetrics),
	}
}

// SetCompetitor 设置竞品。
func (h *ConnectHandler) SetCompetitor(ctx context.Context, req *connect.Request[researchv1.SetCompetitorRequest]) (*connect.Response[researchv1.SetCompetitorResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	in := application.SetCompetitorInput{
		Meta:      extractMeta(req.Msg.Meta),
		ASIN:      req.Msg.Asin,
		Role:      fromProtoRole(req.Msg.Role),
		Selected:  req.Msg.Selected,
		SortOrder: req.Msg.SortOrder,
	}
	if req.Msg.Window != nil {
		in.WindowMonths = req.Msg.Window.Months
		in.EndMonth = req.Msg.Window.EndMonth
	}
	res, err := h.svc.SetCompetitor(ctx, actor, in)
	if err != nil {
		return nil, toConnectError(err)
	}
	resp := &researchv1.SetCompetitorResponse{
		Result:         toProtoMutationResult(&res.MutationResultDTO),
		HasKeywords:    res.HasKeywords,
		TargetSelected: res.TargetSelected,
	}
	if res.Competitor != nil {
		resp.Competitor = toProtoCompetitor(*res.Competitor)
	}
	if res.Comparison != nil {
		resp.Comparison = toProtoComparison(*res.Comparison)
	}
	return connect.NewResponse(resp), nil
}

// BatchSetCompetitors 批量设置竞品。
func (h *ConnectHandler) BatchSetCompetitors(ctx context.Context, req *connect.Request[researchv1.BatchSetCompetitorsRequest]) (*connect.Response[researchv1.BatchSetCompetitorsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	items := make([]application.CompetitorInputItem, 0, len(req.Msg.Items))
	for _, it := range req.Msg.Items {
		items = append(items, application.CompetitorInputItem{
			ASIN:     it.Asin,
			Role:     fromProtoRole(it.Role),
			Selected: it.Selected,
		})
	}
	res, err := h.svc.BatchSetCompetitors(ctx, actor, application.BatchSetCompetitorsInput{
		Meta:  extractMeta(req.Msg.Meta),
		Items: items,
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.BatchSetCompetitorsResponse{
		Result:       toProtoMutationResult(&res.Result),
		AddedCount:   res.AddedCount,
		UpdatedCount: res.UpdatedCount,
		SkippedAsins: res.SkippedASINs,
	}), nil
}

// toProtoCompetitorValueMetrics 将竞品性价比指标转换为协议消息。
func toProtoCompetitorValueMetrics(m *domain.CompetitorValueMetrics) *researchv1.CompetitorValueMetrics {
	if m == nil || m.IsEmpty() {
		return nil
	}
	out := &researchv1.CompetitorValueMetrics{
		PackQty:             m.PackQty,
		PriceOverrideMinor:  m.PriceOverrideMinor,
		TotalSales:          m.TotalSales,
		FbaFeeMinor:         m.FBAFeeMinor,
		VariationCount:      m.VariationCount,
		AllTrafficKeywords:  m.AllTrafficKeywords,
		OrganicKeywords:     m.OrganicKeywords,
		AdKeywords:          m.AdKeywords,
		RecommendedKeywords: m.RecommendedKeywords,
	}
	if m.Spec != "" {
		v := m.Spec
		out.Spec = &v
	}
	if m.Material != "" {
		v := m.Material
		out.Material = &v
	}
	if m.SpecSource != "" {
		v := m.SpecSource
		out.SpecSource = &v
	}
	if m.MaterialSource != "" {
		v := m.MaterialSource
		out.MaterialSource = &v
	}
	if m.PackQtySource != "" {
		v := m.PackQtySource
		out.PackQtySource = &v
	}
	return out
}

// BatchUpdateCompetitorValueMetrics 批量更新竞品性价比分析扩展字段。
func (h *ConnectHandler) BatchUpdateCompetitorValueMetrics(ctx context.Context, req *connect.Request[researchv1.BatchUpdateCompetitorValueMetricsRequest]) (*connect.Response[researchv1.BatchUpdateCompetitorValueMetricsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	items := make([]application.CompetitorValueMetricsPatchItem, 0, len(req.Msg.Items))
	for _, it := range req.Msg.Items {
		items = append(items, application.CompetitorValueMetricsPatchItem{
			ASIN:                     it.Asin,
			Spec:                     it.Spec,
			Material:                 it.Material,
			PackQty:                  it.PackQty,
			ClearPackQty:             it.ClearPackQty,
			PriceOverrideMinor:       it.PriceOverrideMinor,
			ClearPriceOverride:       it.ClearPriceOverride,
			TotalSales:               it.TotalSales,
			ClearTotalSales:          it.ClearTotalSales,
			FBAFeeMinor:              it.FbaFeeMinor,
			ClearFBAFee:              it.ClearFbaFee,
			VariationCount:           it.VariationCount,
			ClearVariationCount:      it.ClearVariationCount,
			AllTrafficKeywords:       it.AllTrafficKeywords,
			ClearAllTrafficKeywords:  it.ClearAllTrafficKeywords,
			OrganicKeywords:          it.OrganicKeywords,
			ClearOrganicKeywords:     it.ClearOrganicKeywords,
			AdKeywords:               it.AdKeywords,
			ClearAdKeywords:          it.ClearAdKeywords,
			RecommendedKeywords:      it.RecommendedKeywords,
			ClearRecommendedKeywords: it.ClearRecommendedKeywords,
			Source:                   it.Source,
		})
	}
	res, err := h.svc.BatchUpdateCompetitorValueMetrics(ctx, actor, application.BatchUpdateCompetitorValueMetricsInput{
		Meta:  extractMeta(req.Msg.Meta),
		Items: items,
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.BatchUpdateCompetitorValueMetricsResponse{
		Result:       toProtoMutationResult(&res.Result),
		UpdatedCount: res.UpdatedCount,
		SkippedAsins: res.SkippedASINs,
	}), nil
}

// RemoveCompetitor 移除竞品。
func (h *ConnectHandler) RemoveCompetitor(ctx context.Context, req *connect.Request[researchv1.RemoveCompetitorRequest]) (*connect.Response[researchv1.RemoveCompetitorResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	res, err := h.svc.RemoveCompetitor(ctx, actor, application.RemoveCompetitorInput{
		Meta:              extractMeta(req.Msg.Meta),
		ASIN:              req.Msg.Asin,
		DelistFromLibrary: req.Msg.DelistFromLibrary,
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.RemoveCompetitorResponse{Result: toProtoMutationResult(res)}), nil
}

// SwitchPrimarySubject 持久化切换调研主款 ASIN。
func (h *ConnectHandler) SwitchPrimarySubject(ctx context.Context, req *connect.Request[researchv1.SwitchPrimarySubjectRequest]) (*connect.Response[researchv1.SwitchPrimarySubjectResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	res, err := h.svc.SwitchPrimarySubject(ctx, actor, application.SwitchPrimarySubjectInput{
		Meta:       extractMeta(req.Msg.Meta),
		TargetASIN: req.Msg.TargetAsin,
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.SwitchPrimarySubjectResponse{
		Result:             toProtoMutationResult(&res.Result),
		TargetAsin:         res.TargetASIN,
		PreviousTargetAsin: res.PreviousTargetASIN,
	}), nil
}

// AttachKeyword 关联关键词。
func (h *ConnectHandler) AttachKeyword(ctx context.Context, req *connect.Request[researchv1.AttachKeywordRequest]) (*connect.Response[researchv1.AttachKeywordResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	res, err := h.svc.AttachKeyword(ctx, actor, application.AttachKeywordInput{
		Meta:           extractMeta(req.Msg.Meta),
		KeywordID:      req.Msg.KeywordId,
		KeywordText:    req.Msg.GetKeywordText(),
		TrafficShareBP: req.Msg.TrafficShareBp,
		TrafficAsOf:    req.Msg.TrafficAsOf,
		SubjectASIN:    req.Msg.GetSubjectAsin(),
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.AttachKeywordResponse{Result: toProtoMutationResult(res)}), nil
}

// RemoveKeyword 移除关键词。
func (h *ConnectHandler) RemoveKeyword(ctx context.Context, req *connect.Request[researchv1.RemoveKeywordRequest]) (*connect.Response[researchv1.RemoveKeywordResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	res, err := h.svc.RemoveKeyword(ctx, actor, application.RemoveKeywordInput{
		Meta:        extractMeta(req.Msg.Meta),
		KeywordID:   req.Msg.KeywordId,
		SubjectASIN: req.Msg.GetSubjectAsin(),
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.RemoveKeywordResponse{Result: toProtoMutationResult(res)}), nil
}

// SetKeywordVisibility 设置关键词显隐状态。
func (h *ConnectHandler) SetKeywordVisibility(ctx context.Context, req *connect.Request[researchv1.SetKeywordVisibilityRequest]) (*connect.Response[researchv1.SetKeywordVisibilityResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	res, err := h.svc.SetKeywordVisibility(ctx, actor, application.SetKeywordVisibilityInput{
		Meta:      extractMeta(req.Msg.Meta),
		KeywordID: req.Msg.KeywordId,
		Visible:   req.Msg.Visible,
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.SetKeywordVisibilityResponse{Result: toProtoMutationResult(res)}), nil
}

// ReorderKeywords 重新排序关键词列表。
func (h *ConnectHandler) ReorderKeywords(ctx context.Context, req *connect.Request[researchv1.ReorderKeywordsRequest]) (*connect.Response[researchv1.ReorderKeywordsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	res, err := h.svc.ReorderKeywords(ctx, actor, application.ReorderKeywordsInput{SubjectASIN: req.Msg.SubjectAsin,
		Meta:       extractMeta(req.Msg.Meta),
		KeywordIDs: req.Msg.KeywordIds,
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.ReorderKeywordsResponse{Result: toProtoMutationResult(res)}), nil
}

// SaveConclusion 保存调研结论。
func (h *ConnectHandler) SaveConclusion(ctx context.Context, req *connect.Request[researchv1.SaveConclusionRequest]) (*connect.Response[researchv1.SaveConclusionResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	res, err := h.svc.SaveConclusion(ctx, actor, application.SaveConclusionInput{
		Meta:                  extractMeta(req.Msg.Meta),
		Status:                fromProtoStatus(req.Msg.Status),
		NoteTrend:             req.Msg.NoteTrend,
		NoteDiff:              req.Msg.NoteDiff,
		NoteSummary:           req.Msg.NoteSummary,
		RejectCompetitorASINs: req.Msg.RejectCompetitorAsins,
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.SaveConclusionResponse{Result: toProtoMutationResult(res)}), nil
}

// ListLogs 查询列表：审计日志。
func (h *ConnectHandler) ListLogs(ctx context.Context, req *connect.Request[researchv1.ListLogsRequest]) (*connect.Response[researchv1.ListLogsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	var mkt string
	var recID uint64
	if req.Msg.Key != nil {
		mkt = req.Msg.Key.Marketplace
		recID = req.Msg.Key.ResearchId
	}
	res, err := h.svc.ListLogs(ctx, actor, application.ListLogsInput{
		Marketplace: mkt,
		ResearchID:  recID,
		Cursor:      req.Msg.Cursor,
		PageSize:    req.Msg.PageSize,
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	items := make([]*researchv1.AuditLog, len(res.Items))
	for i, l := range res.Items {
		items[i] = toProtoAuditLog(l)
	}
	return connect.NewResponse(&researchv1.ListLogsResponse{Items: items, NextCursor: res.NextCursor}), nil
}

// GetImportPreview 获取导入预览。
func (h *ConnectHandler) GetImportPreview(ctx context.Context, req *connect.Request[researchv1.GetImportPreviewRequest]) (*connect.Response[researchv1.GetImportPreviewResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	res, err := h.svc.GetImportPreview(ctx, actor, req.Msg.Marketplace, req.Msg.BatchId, req.Msg.Page, req.Msg.PageSize)
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.GetImportPreviewResponse{Preview: toProtoImportPreview(res)}), nil
}

// ResolveImportConflicts 解析导入冲突列表。
func (h *ConnectHandler) ResolveImportConflicts(ctx context.Context, req *connect.Request[researchv1.ResolveImportConflictsRequest]) (*connect.Response[researchv1.ResolveImportConflictsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	resolutions := make([]application.ConflictResolutionInput, len(req.Msg.Resolutions))
	for i, r := range req.Msg.Resolutions {
		choice := ""
		switch r.Choice {
		case researchv1.ConflictChoice_CONFLICT_CHOICE_KEEP_EXISTING:
			choice = "keep_existing"
		case researchv1.ConflictChoice_CONFLICT_CHOICE_USE_INCOMING:
			choice = "use_incoming"
		case researchv1.ConflictChoice_CONFLICT_CHOICE_SKIP_EMPTY_ROW:
			choice = "skip_empty_row"
		}
		resolutions[i] = application.ConflictResolutionInput{RowNumber: r.RowNumber, Choice: choice}
	}
	res, err := h.svc.ResolveImportConflicts(ctx, actor, req.Msg.Marketplace, req.Msg.BatchId, req.Msg.PreviewToken, resolutions)
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.ResolveImportConflictsResponse{Preview: toProtoImportPreview(res)}), nil
}

// CommitImport 提交导入。
func (h *ConnectHandler) CommitImport(ctx context.Context, req *connect.Request[researchv1.CommitImportRequest]) (*connect.Response[researchv1.CommitImportResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	commitCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := h.svc.CommitImport(commitCtx, actor, req.Msg.Marketplace, req.Msg.BatchId, req.Msg.PreviewToken)
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.CommitImportResponse{
		BatchId:     res.BatchID,
		Status:      res.Status,
		Inserted:    res.Inserted,
		Updated:     res.Updated,
		Unchanged:   res.Unchanged,
		CommittedAt: timestamppb.New(res.CommittedAt.UTC()),
	}), nil
}

// unused guard
var _ = fmt.Sprint

// ManageResearch 校验会话并传递商品版本及人工确认状态。
func (h *ConnectHandler) ManageResearch(ctx context.Context, req *connect.Request[researchv1.ManageResearchRequest]) (*connect.Response[researchv1.ManageResearchResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	in := application.ManageInput{Meta: extractMeta(req.Msg.Meta), Action: req.Msg.Action, Name: req.Msg.Name, Status: fromProtoStatus(req.Msg.Status)}
	for _, m := range req.Msg.Members {
		in.Members = append(in.Members, application.MemberVersion{ID: m.GetId(), Version: m.GetVersion()})
	}
	result, err := h.svc.ManageResearch(ctx, actor, in)
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.ManageResearchResponse{Result: toProtoMutationResult(result)}), nil
}

// CleanupCompetitors 批量清理低销量竞品并可选同步排除或删除商品库。
func (h *ConnectHandler) CleanupCompetitors(ctx context.Context, req *connect.Request[researchv1.CleanupCompetitorsRequest]) (*connect.Response[researchv1.CleanupCompetitorsResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	res, err := h.svc.CleanupCompetitors(ctx, actor, application.CleanupCompetitorsInput{
		Meta:          extractMeta(req.Msg.Meta),
		ASINs:         req.Msg.Asins,
		Action:        req.Msg.Action,
		ScreeningSync: req.Msg.ScreeningSync,
	})
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.CleanupCompetitorsResponse{
		Result:                 toProtoMutationResult(&res.Result),
		AffectedCount:          res.AffectedCount,
		ScreeningAffectedCount: res.ScreeningAffectedCount,
		ProtectedKeptCount:     res.ProtectedKeptCount,
		ProtectedResearchCount: res.ProtectedResearchCount,
	}), nil
}

// protoGroups 将独立分组映射为浏览器契约。
func protoGroups(groups []application.LabelGroup) []*researchv1.ResearchLabelGroup {
	out := make([]*researchv1.ResearchLabelGroup, 0, len(groups))
	for _, g := range groups {
		out = append(out, &researchv1.ResearchLabelGroup{Id: g.ID, Name: g.Name, Color: g.Color, SortOrder: g.SortOrder, Asins: g.ASINs})
	}
	return out
}

// SaveResearchGroup 校验身份后保存或归档分组。
func (h *ConnectHandler) SaveResearchGroup(ctx context.Context, req *connect.Request[researchv1.SaveResearchGroupRequest]) (*connect.Response[researchv1.SaveResearchGroupResponse], error) {
	actor, err := h.resolveActor(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	g := req.Msg.GetGroup()
	out, err := h.svc.SaveResearchGroup(ctx, actor, extractMeta(req.Msg.Meta), application.LabelGroup{ID: g.GetId(), Name: g.GetName(), Color: g.GetColor(), SortOrder: g.GetSortOrder(), ASINs: g.GetAsins()}, req.Msg.Archive)
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&researchv1.SaveResearchGroupResponse{Result: toProtoMutationResult(out)}), nil
}
