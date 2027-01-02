package application

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"slices"
	"sort"
	"strings"

	"seller-ops/backend/internal/domain/selection/research"
)

// ListResearch 查询列表：商品调研。
func (s *Service) ListResearch(ctx context.Context, actor Actor, in ListResearchInput) (*ListResearchOutput, error) {
	if err := requireReadAccess(actor); err != nil {
		return nil, err
	}
	spec, err := domain.NormalizeMarketplace(in.Marketplace)
	if err != nil {
		return nil, err
	}
	windowMonths, err := domain.ValidateWindowMonths(in.WindowMonths)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now().UTC()
	endMonth, endMonthStr, incomplete, err := domain.ResolveEndMonth(in.EndMonth, now, spec.Location)
	if err != nil {
		return nil, err
	}
	curMonth, _ := domain.CurrentMarketplaceMonth(now, spec.Location)

	page := in.Page
	if page < 1 {
		page = 1
	}
	pageSize := in.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	minMarginBP := int32(2500)
	if in.MinProfitMarginBP != nil {
		minMarginBP = *in.MinProfitMarginBP
	}

	statusSet := map[domain.Status]bool{}
	for _, st := range in.Statuses {
		if err := domain.ValidateStatus(st); err != nil {
			return nil, err
		}
		statusSet[st] = true
	}

	var out *ListResearchOutput
	err = s.uow.WithinReadOnly(ctx, func(rs ReadStores) error {
		records, err := rs.Research.ListAll(ctx, actor.WorkspaceID, spec.Code)
		if err != nil {
			return err
		}
		if len(statusSet) > 0 && len(records) > 0 {
			matched := records[:0]
			for _, r := range records {
				if statusSet[r.Status] {
					matched = append(matched, r)
				}
			}
			records = matched
		}
		if len(records) == 0 {
			out = &ListResearchOutput{
				Items:        []ListResearchItemDTO{},
				Total:        0,
				Kpis:         KpisDTO{},
				EndMonth:     endMonthStr,
				Page:         page,
				PageSize:     pageSize,
				CalculatedAt: now,
			}
			return nil
		}

		researchIDs := make([]uint64, len(records))
		targetASINs := make([]string, len(records))
		for i, r := range records {
			researchIDs[i] = r.ID
			targetASINs[i] = r.TargetASIN
			if r.Group != nil {
				for _, m := range r.Group.Members {
					targetASINs = append(targetASINs, m.ASIN)
				}
			}
		}

		// 仅加载筛选、KPI 与排序所需的全量数据；竞品商品信息、关键词、成本方案及评论汇总
		// 延后到分页切片后仅针对当前页查询，避免随调研总数增长产生 O(N) 重查询。
		compsByRec, err := rs.Research.ListCompetitorsByResearchIDs(ctx, actor.WorkspaceID, spec.Code, researchIDs)
		if err != nil {
			return err
		}
		grouped := map[uint64][]domain.CompetitorRel{}
		for _, r := range records {
			if r.Group != nil {
				grouped[r.ID] = groupCompetitors(r.ID, r.TargetASIN, r.Group, compsByRec)
			}
		}
		for id, rels := range grouped {
			compsByRec[id] = rels
		}
		productsByASIN, err := rs.Facts.GetProductsLiteByASINs(ctx, actor.WorkspaceID, spec.Code, targetASINs)
		if err != nil {
			return err
		}
		sinceMonth := endMonth.AddDate(0, -23, 0)
		if incomplete {
			sinceMonth = sinceMonth.AddDate(0, -1, 0)
		}
		monthlyByASIN, err := rs.Facts.ListProductMonthlyByASINs(ctx, actor.WorkspaceID, spec.Code, targetASINs, sinceMonth, endMonth)
		if err != nil {
			return err
		}
		upstreamByASIN, err := rs.Upstream.GetByASINs(ctx, actor.WorkspaceID, targetASINs)
		if err != nil {
			return domain.Unavailable("上游初筛/利润服务暂不可用", err)
		}

		kwQuery := strings.ToLower(strings.TrimSpace(in.Keyword))
		asinQuerySet := extractSearchASINs(in.Keyword)
		filtered := make([]ListResearchItemDTO, 0, len(records))

		for _, rec := range records {
			// 合并分组在列表中仅展示主商品 1 行，与单个调研记录一致；其余成员已并入主商品竞品池。
			if rec.Group != nil && rec.Group.CompositeID == 0 && len(rec.Group.Members) > 0 && rec.Group.Members[0].ID != rec.ID {
				continue
			}
			prod := productsByASIN[rec.TargetASIN]
			if prod.ASIN == "" {
				prod = ProductFact{ASIN: rec.TargetASIN, Currency: spec.Currency}
			}
			if kwQuery != "" {
				if !matchesResearchKeyword(rec, prod, productsByASIN, kwQuery, asinQuerySet) {
					continue
				}
			}
			up := upstreamByASIN[rec.TargetASIN]
			if in.ManualStatus != nil && *in.ManualStatus != "" {
				if up.ManualStatus == nil || *up.ManualStatus != *in.ManualStatus {
					continue
				}
			}
			if in.HighMarginOnly {
				if up.ProfitMarginBP == nil || *up.ProfitMarginBP < minMarginBP {
					continue
				}
			}

			obs := monthlyByASIN[rec.TargetASIN]
			stats := domain.ComputeWindowStats(obs, endMonth, windowMonths, incomplete)
			if len(in.TrendLevels) > 0 && !slices.Contains(in.TrendLevels, stats.TrendLevel) {
				continue
			}
			if in.UptrendOnly && stats.Trend != domain.TrendUptrend {
				continue
			}

			comps := compsByRec[rec.ID]
			filtered = append(filtered, ListResearchItemDTO{
				Record:          rec,
				Product:         prod,
				Upstream:        up,
				Stats:           stats,
				CompetitorCount: int32(len(comps)),
			})
		}

		// 在完整过滤集合上计算 4 项 KPI
		kpis := KpisDTO{ResearchCount: int64(len(filtered))}
		salesSum := new(big.Int)
		for _, item := range filtered {
			if item.Record.Status == domain.StatusApproved {
				kpis.ApprovedCount++
			}
			if item.Stats.AvgMonthlySales != nil {
				salesSum.Add(salesSum, big.NewInt(*item.Stats.AvgMonthlySales))
				kpis.ValidProductCount++
				kpis.AvgMonthlySalesLowerBound = kpis.AvgMonthlySalesLowerBound || item.Stats.AvgMonthlySalesLowerBound
			}
			kpis.CompetitorLinkCount += int64(item.CompetitorCount)
		}
		if kpis.ValidProductCount > 0 {
			avgRat := new(big.Rat).SetFrac(salesSum, big.NewInt(kpis.ValidProductCount))
			// round half away from zero
			half := big.NewRat(1, 2)
			if !kpis.AvgMonthlySalesLowerBound {
				avgRat.Add(avgRat, half)
			}
			q := new(big.Int).Quo(avgRat.Num(), avgRat.Denom())
			if q.IsInt64() {
				v := q.Int64()
				kpis.AvgMonthlySales = &v
			}
		}

		// 排序（白名单 + 缺失排最后 + id 稳定兜底）
		sortResearchItems(filtered, in.SortBy, in.Descending)

		total := int64(len(filtered))
		start := int((page - 1) * pageSize)
		if start > len(filtered) {
			start = len(filtered)
		}
		end := start + int(pageSize)
		if end > len(filtered) {
			end = len(filtered)
		}

		pageItems := filtered[start:end]
		if len(pageItems) > 0 {
			pageResearchIDs := make([]uint64, len(pageItems))
			pageTargets := make(map[uint64]string, len(pageItems))
			missingCompASINs := make([]string, 0)
			missingCompSeen := make(map[string]bool)
			for i, item := range pageItems {
				pageResearchIDs[i] = item.Record.ID
				pageTargets[item.Record.ID] = item.Record.TargetASIN
				for _, c := range compsByRec[item.Record.ID] {
					if c.IsSelected {
						if _, ok := productsByASIN[c.CompetitorASIN]; !ok && !missingCompSeen[c.CompetitorASIN] {
							missingCompSeen[c.CompetitorASIN] = true
							missingCompASINs = append(missingCompASINs, c.CompetitorASIN)
						}
					}
				}
			}

			if len(missingCompASINs) > 0 {
				compProducts, err := rs.Facts.GetProductsLiteByASINs(ctx, actor.WorkspaceID, spec.Code, missingCompASINs)
				if err != nil {
					return err
				}
				for asin, pf := range compProducts {
					productsByASIN[asin] = pf
				}
			}

			keywordIDs := append([]uint64(nil), pageResearchIDs...)
			included := map[uint64]bool{}
			for _, id := range pageResearchIDs {
				included[id] = true
			}
			for _, i := range pageItems {
				if i.Record.Group != nil {
					for _, m := range i.Record.Group.Members {
						if !included[m.ID] {
							keywordIDs = append(keywordIDs, m.ID)
							included[m.ID] = true
						}
					}
				}
			}
			kwLinksByRec, err := rs.Research.ListKeywordLinksByResearchIDs(ctx, actor.WorkspaceID, spec.Code, keywordIDs)
			if err != nil {
				return err
			}
			firstKWIDs := make([]uint64, 0, len(pageItems)*2)
			kwSeen := map[uint64]bool{}
			for _, links := range kwLinksByRec {
				for _, link := range links {
					if !link.IsVisible {
						continue
					}
					if !kwSeen[link.KeywordID] {
						kwSeen[link.KeywordID] = true
						firstKWIDs = append(firstKWIDs, link.KeywordID)
					}
				}
			}
			var kwByID map[uint64]KeywordFact
			var latestKWMonthly map[uint64]KeywordMonthlyFact
			if len(firstKWIDs) > 0 {
				kwByID, err = rs.Keywords.GetByIDs(ctx, actor.WorkspaceID, spec.Code, firstKWIDs)
				if err != nil {
					return err
				}
				latestKWMonthly, err = rs.Keywords.GetLatestKeywordMonthlyByIDs(ctx, actor.WorkspaceID, spec.Code, firstKWIDs, endMonth)
				if err != nil {
					return err
				}
			}

			activePlansByRec, err := rs.Research.ListActiveCostPlanSummaries(ctx, actor.WorkspaceID, spec.Code, keywordIDs)
			if err != nil {
				return err
			}
			reviewSummariesByRec, err := rs.Research.ListReviewSummaries(ctx, actor.WorkspaceID, spec.Code, pageTargets)
			if err != nil {
				return err
			}

			for i := range pageItems {
				rec := pageItems[i].Record
				prod := pageItems[i].Product
				obs := monthlyByASIN[rec.TargetASIN]
				pageItems[i].Sparkline = domain.BuildMonthlySeries(obs, endMonth, int(windowMonths), curMonth)

				comps := compsByRec[rec.ID]
				compSnaps := make([]domain.ProductPriceSnapshot, 0, len(comps))
				for _, c := range comps {
					cp := productsByASIN[c.CompetitorASIN]
					compSnaps = append(compSnaps, domain.ProductPriceSnapshot{
						ASIN:       c.CompetitorASIN,
						Currency:   cp.Currency,
						PriceMinor: cp.PriceMinor,
						PriceAsOf:  cp.PriceAsOf,
						Selected:   c.IsSelected,
					})
				}
				pageItems[i].Comparison = domain.ComputeComparison(domain.ProductPriceSnapshot{
					Selected:   rec.TargetSelected,
					ASIN:       prod.ASIN,
					Currency:   prod.Currency,
					PriceMinor: prod.PriceMinor,
					PriceAsOf:  prod.PriceAsOf,
				}, compSnaps, now)

				keywords := make([]KeywordSummaryDTO, 0, 5)
				links := kwLinksByRec[rec.ID]
				if rec.Group != nil {
					links = groupKeywords(rec.Group, kwLinksByRec)
				}
				for _, link := range links {
					if !link.IsVisible || len(keywords) >= 5 {
						continue
					}
					if kw, ok := kwByID[link.KeywordID]; ok {
						dto := KeywordSummaryDTO{ID: kw.ID, Text: kw.Keyword, TextZh: kw.KeywordZh}
						if km, ok := latestKWMonthly[kw.ID]; ok && km.SearchVolume != nil {
							dto.LatestSearchVolume = km.SearchVolume
							ms := km.StatMonth.Format("2006-01")
							dto.LatestMonth = &ms
						}
						keywords = append(keywords, dto)
					}
				}
				pageItems[i].Keywords = keywords
				if len(keywords) > 0 {
					pageItems[i].FirstKeyword = &keywords[0]
				}

				primaryID := rec.ID
				if rec.Group != nil && rec.Group.CompositeID != 0 {
					primaryID = rec.Group.Members[0].ID
				}
				if ap, ok := activePlansByRec[primaryID]; ok {
					cp := ap
					pageItems[i].ActiveCostPlan = &cp
				}
				if summary, ok := reviewSummariesByRec[rec.ID]; ok {
					sCopy := summary
					pageItems[i].ReviewSummary = &sCopy
				} else {
					pageItems[i].ReviewSummary = &ReviewSummaryDTO{}
				}
			}
		}

		out = &ListResearchOutput{
			Items:        pageItems,
			Total:        total,
			Kpis:         kpis,
			EndMonth:     endMonthStr,
			Page:         page,
			PageSize:     pageSize,
			CalculatedAt: now,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// sortResearchItems 排序商品调研条目列表。
func sortResearchItems(items []ListResearchItemDTO, sortBy string, desc bool) {
	cmpInt64Ptr := func(a, b *int64) (int, bool) {
		if a == nil && b == nil {
			return 0, true
		}
		if a == nil {
			return 1, false // nil always last
		}
		if b == nil {
			return -1, false
		}
		if *a == *b {
			return 0, true
		}
		if *a < *b {
			if desc {
				return 1, false
			}
			return -1, false
		}
		if desc {
			return -1, false
		}
		return 1, false
	}

	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		switch sortBy {
		case "avg_monthly_sales":
			if c, eq := cmpInt64Ptr(a.Stats.AvgMonthlySales, b.Stats.AvgMonthlySales); !eq {
				return c < 0
			}
		case "price_minor":
			if c, eq := cmpInt64Ptr(a.Product.PriceMinor, b.Product.PriceMinor); !eq {
				return c < 0
			}
		case "profit_margin_bp":
			var am, bm *int64
			if a.Upstream.ProfitMarginBP != nil {
				v := int64(*a.Upstream.ProfitMarginBP)
				am = &v
			}
			if b.Upstream.ProfitMarginBP != nil {
				v := int64(*b.Upstream.ProfitMarginBP)
				bm = &v
			}
			if c, eq := cmpInt64Ptr(am, bm); !eq {
				return c < 0
			}
		case "yoy_bp":
			var ay, by *int64
			if a.Stats.YoYBP != nil {
				v := int64(*a.Stats.YoYBP)
				ay = &v
			}
			if b.Stats.YoYBP != nil {
				v := int64(*b.Stats.YoYBP)
				by = &v
			}
			if c, eq := cmpInt64Ptr(ay, by); !eq {
				return c < 0
			}
		case "competitor_count":
			if a.CompetitorCount != b.CompetitorCount {
				if desc {
					return a.CompetitorCount > b.CompetitorCount
				}
				return a.CompetitorCount < b.CompetitorCount
			}
		default: // updated_at DESC, id DESC
			if !a.Record.UpdatedAt.Equal(b.Record.UpdatedAt) {
				if sortBy == "updated_at" && !desc {
					return a.Record.UpdatedAt.Before(b.Record.UpdatedAt)
				}
				return a.Record.UpdatedAt.After(b.Record.UpdatedAt)
			}
		}
		return a.Record.ID > b.Record.ID
	})
}

// GetResearch 获取商品调研。
func (s *Service) GetResearch(ctx context.Context, actor Actor, in GetResearchInput) (*ResearchDetailDTO, error) {
	if err := requireReadAccess(actor); err != nil {
		return nil, err
	}
	spec, err := domain.NormalizeMarketplace(in.Marketplace)
	if err != nil {
		return nil, err
	}
	if in.ResearchID == 0 {
		return nil, domain.InvalidArgument("research_id 无效")
	}
	windowMonths, err := domain.ValidateWindowMonths(in.WindowMonths)
	if err != nil {
		return nil, err
	}
	now := s.clock.Now().UTC()
	endMonth, endMonthStr, incomplete, err := domain.ResolveEndMonth(in.EndMonth, now, spec.Location)
	if err != nil {
		return nil, err
	}
	curMonth, _ := domain.CurrentMarketplaceMonth(now, spec.Location)

	fullDetail := len(in.Sections) == 0
	wantOverview := fullDetail
	wantCompetitors := fullDetail
	wantCompPoints := fullDetail
	wantKeywords := fullDetail
	wantReviews := fullDetail
	wantCostPlans := fullDetail
	wantLogs := fullDetail
	for _, sec := range in.Sections {
		switch sec {
		case DetailSectionOverview:
			wantOverview = true
		case DetailSectionCompetitors:
			wantCompetitors = true
		case DetailSectionCompetitorPoints:
			wantCompetitors = true
			wantCompPoints = true
		case DetailSectionKeywords:
			wantKeywords = true
		case DetailSectionReviews:
			wantReviews = true
		case DetailSectionCostPlans:
			wantCostPlans = true
		case DetailSectionLogs:
			wantLogs = true
		}
	}

	var detail *ResearchDetailDTO
	err = s.uow.WithinReadOnly(ctx, func(rs ReadStores) error {
		rec, err := rs.Research.GetByID(ctx, actor.WorkspaceID, spec.Code, in.ResearchID)
		if err != nil {
			return err
		}
		var comps []domain.CompetitorRel
		if wantOverview || wantCompetitors || wantKeywords {
			if rec.Group == nil || rec.Group.CompositeID == rec.ID {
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
		}

		allASINs := make([]string, 0, len(comps)+1)
		allASINs = append(allASINs, rec.TargetASIN)
		if rec.Group != nil {
			for _, m := range rec.Group.Members {
				if m.ASIN != rec.TargetASIN {
					allASINs = append(allASINs, m.ASIN)
				}
			}
		}
		for _, c := range comps {
			allASINs = append(allASINs, c.CompetitorASIN)
		}
		seenSubjects := map[string]bool{}
		subjects := allASINs[:0]
		for _, v := range allASINs {
			if !seenSubjects[v] {
				subjects = append(subjects, v)
				seenSubjects[v] = true
			}
		}
		allASINs = subjects

		var kwLinks []domain.KeywordLinkRel
		var sourceASINsByKW map[uint64][]string
		var subjectKeywords []SubjectKeywordsDTO
		var kwTotalCount int32
		if wantKeywords {
			kwLinksByASIN, err := rs.Research.ListKeywordLinksByASINs(ctx, actor.WorkspaceID, spec.Code, allASINs)
			if err != nil {
				return err
			}
			// 合并去重全池各主体的关键词（主款优先，其余按竞品排序与各自 rank_order），并保留各主体词集合。
			kwLinks = make([]domain.KeywordLinkRel, 0)
			seenKW := make(map[uint64]struct{})
			sourceASINsByKW = make(map[uint64][]string)
			subjectKeywords = make([]SubjectKeywordsDTO, 0, len(allASINs))
			for _, asin := range allASINs {
				links := kwLinksByASIN[asin]
				if len(links) == 0 {
					continue
				}
				ids := make([]uint64, 0, len(links))
				for _, l := range links {
					ids = append(ids, l.KeywordID)
					sourceASINsByKW[l.KeywordID] = append(sourceASINsByKW[l.KeywordID], asin)
					if _, ok := seenKW[l.KeywordID]; !ok {
						seenKW[l.KeywordID] = struct{}{}
						kwLinks = append(kwLinks, l)
					}
				}
				subjectKeywords = append(subjectKeywords, SubjectKeywordsDTO{
					ASIN:       asin,
					KeywordIDs: ids,
				})
			}
			kwTotalCount = int32(len(kwLinks))
		} else if wantOverview {
			kwTotalCount, err = rs.Research.CountDistinctKeywordsByASINs(ctx, actor.WorkspaceID, spec.Code, allASINs)
			if err != nil {
				return err
			}
		}

		var products map[string]ProductFact
		if wantCompetitors {
			products, err = rs.Facts.GetProductsByASINs(ctx, actor.WorkspaceID, spec.Code, allASINs)
			if err != nil {
				return err
			}
		} else if wantOverview {
			// 概览首屏仅需竞品价格与包装数量（纯结构化列），仅对主款 1 条补查完整事实（含 seller_region / field_provenance）。
			products, err = rs.Facts.GetProductsLiteByASINs(ctx, actor.WorkspaceID, spec.Code, allASINs)
			if err != nil {
				return err
			}
			targetFull, err := rs.Facts.GetProductsByASINs(ctx, actor.WorkspaceID, spec.Code, []string{rec.TargetASIN})
			if err != nil {
				return err
			}
			if tp, ok := targetFull[rec.TargetASIN]; ok {
				products[rec.TargetASIN] = tp
			}
		}

		since60 := endMonth.AddDate(0, -(domain.MaxSeriesMonths - 1), 0)
		var monthlyByASIN map[string][]domain.MonthlyObservation
		if wantOverview || wantCompetitors {
			monthlyASINs := []string{rec.TargetASIN}
			if wantCompetitors {
				monthlyASINs = allASINs
			}
			monthlyByASIN, err = rs.Facts.ListProductMonthlyByASINs(ctx, actor.WorkspaceID, spec.Code, monthlyASINs, since60, endMonth)
			if err != nil {
				return err
			}
		}

		var kwDetails []KeywordLinkDetailDTO
		if wantKeywords {
			kwIDs := make([]uint64, len(kwLinks))
			for i, l := range kwLinks {
				kwIDs[i] = l.KeywordID
			}
			kwByID, err := rs.Keywords.GetByIDs(ctx, actor.WorkspaceID, spec.Code, kwIDs)
			if err != nil {
				return err
			}
			kwSeriesMonths := domain.MaxSeriesMonths
			if in.KeywordSeriesMonths != nil && *in.KeywordSeriesMonths > 0 && int(*in.KeywordSeriesMonths) < domain.MaxSeriesMonths {
				kwSeriesMonths = int(*in.KeywordSeriesMonths)
			}
			sinceKW := endMonth.AddDate(0, -(kwSeriesMonths - 1), 0)
			kwMonthlyByID, err := rs.Keywords.ListKeywordMonthlyByIDs(ctx, actor.WorkspaceID, spec.Code, kwIDs, sinceKW, endMonth)
			if err != nil {
				return err
			}

			kwDetails = make([]KeywordLinkDetailDTO, 0, len(kwLinks))
			for idx, l := range kwLinks {
				kw := kwByID[l.KeywordID]
				pts := kwMonthlyByID[l.KeywordID]
				summary := KeywordSummaryDTO{ID: kw.ID, Text: kw.Keyword, TextZh: kw.KeywordZh}
				for i := len(pts) - 1; i >= 0; i-- {
					if pts[i].SearchVolume != nil {
						summary.LatestSearchVolume = pts[i].SearchVolume
						ms := pts[i].StatMonth.Format("2006-01")
						summary.LatestMonth = &ms
						break
					}
				}
				var asOfStr *string
				if l.TrafficAsOf != nil {
					v := l.TrafficAsOf.Format("2006-01-02")
					asOfStr = &v
				}
				kwDetails = append(kwDetails, KeywordLinkDetailDTO{
					Keyword:        summary,
					RankOrder:      int32(idx + 1),
					TrafficShareBP: l.TrafficShareBP,
					TrafficAsOf:    asOfStr,
					Visible:        l.IsVisible,
					Points:         pts,
					SourceASINs:    sourceASINsByKW[l.KeywordID],
				})
			}
		} else {
			subjectKeywords = nil
		}

		var upstreamMap map[string]UpstreamSummary
		if wantOverview || wantCompetitors {
			upstreamMap, err = rs.Upstream.GetByASINs(ctx, actor.WorkspaceID, allASINs)
			if err != nil {
				return domain.Unavailable("上游初筛/利润服务暂不可用", err)
			}
		}

		var logs []AuditLogEntry
		if wantLogs {
			logs, err = rs.Audit.ListLogs(ctx, actor.WorkspaceID, spec.Code, rec.ID, 0, 20)
			if err != nil {
				return err
			}
		}

		targetProd := ProductFact{ASIN: rec.TargetASIN, Currency: spec.Currency}
		if products != nil {
			if tp, ok := products[rec.TargetASIN]; ok && tp.ASIN != "" {
				targetProd = tp
			}
		}
		var targetValueMetrics *domain.CompetitorValueMetrics
		var stats12m domain.WindowStats
		var stats24m domain.WindowStats
		var points60 []domain.MonthlyPointView
		if wantOverview {
			targetValueMetrics = assembleCompetitorValueMetrics(targetProd, rec.TargetValuePriceOverrideMinor)
			targetObs := monthlyByASIN[rec.TargetASIN]
			stats12m = domain.ComputeWindowStats(targetObs, endMonth, 12, incomplete)
			stats24m = domain.ComputeWindowStats(targetObs, endMonth, 24, incomplete)
			points60 = domain.BuildMonthlySeries(targetObs, endMonth, domain.MaxSeriesMonths, curMonth)
		}

		var compDetails []CompetitorDetailDTO
		var comparison domain.PriceComparison
		var valueAnalysisFilledCount int32
		if wantOverview && targetValueMetrics != nil && targetValueMetrics.PackQty != nil && *targetValueMetrics.PackQty > 0 {
			valueAnalysisFilledCount++
		}
		if wantOverview || wantCompetitors {
			compSnaps := make([]domain.ProductPriceSnapshot, 0, len(comps))
			var compStates map[string]CompetitorEvalState
			if wantCompetitors {
				compASINs := make([]string, 0, len(comps))
				for _, c := range comps {
					compASINs = append(compASINs, c.CompetitorASIN)
				}
				compStates, err = rs.Research.ListEvaluationStatesByASINs(ctx, actor.WorkspaceID, spec.Code, compASINs)
				if err != nil {
					return err
				}
				compDetails = make([]CompetitorDetailDTO, 0, len(comps))
			}
			for _, c := range comps {
				cp := products[c.CompetitorASIN]
				if cp.ASIN == "" {
					cp = ProductFact{ASIN: c.CompetitorASIN, Currency: spec.Currency}
				}
				vm := assembleCompetitorValueMetrics(cp, c.PriceOverrideMinor)
				if vm != nil && vm.PackQty != nil && *vm.PackQty > 0 {
					valueAnalysisFilledCount++
				}
				if wantCompetitors {
					cStats := domain.ComputeWindowStats(monthlyByASIN[c.CompetitorASIN], endMonth, windowMonths, incomplete)
					var cPoints []domain.MonthlyPointView
					if wantCompPoints {
						cPoints = domain.BuildMonthlySeries(monthlyByASIN[c.CompetitorASIN], endMonth, domain.MaxSeriesMonths, curMonth)
					}
					cState := compStates[c.CompetitorASIN]
					compDetails = append(compDetails, CompetitorDetailDTO{Upstream: upstreamMap[c.CompetitorASIN],
						Product:        cp,
						Role:           c.Role,
						Selected:       c.IsSelected,
						SortOrder:      c.SortOrder,
						Stats:          cStats,
						Points:         cPoints,
						HasResearch:    cState.HasResearch,
						ResearchStatus: cState.ResearchStatus,
						InScreening:    cState.InScreening,
						ManualStatus:   cState.ManualStatus,
						ValueMetrics:   vm,
					})
				}
				compSnaps = append(compSnaps, domain.ProductPriceSnapshot{
					ASIN:       cp.ASIN,
					Currency:   cp.Currency,
					PriceMinor: cp.PriceMinor,
					PriceAsOf:  cp.PriceAsOf,
					Selected:   c.IsSelected,
				})
			}
			if wantOverview || wantCompetitors {
				comparison = domain.ComputeComparison(domain.ProductPriceSnapshot{
					Selected:   rec.TargetSelected,
					ASIN:       targetProd.ASIN,
					Currency:   targetProd.Currency,
					PriceMinor: targetProd.PriceMinor,
					PriceAsOf:  targetProd.PriceAsOf,
				}, compSnaps, now)
			}
		}

		warnings := []string{}
		if wantOverview {
			if stats12m.ValidSalesMonths == 0 {
				warnings = append(warnings, "missing_sales_history")
			}
			if kwTotalCount == 0 {
				warnings = append(warnings, "missing_keywords")
			}
			if len(comps) == 0 || comparison.EffectivePriceCount == 0 {
				warnings = append(warnings, "missing_competitor_data")
			}
		}

		memberIDs := groupMemberIDs(rec)
		var costPlans []CostPlanDTO
		var costPlanCount int32
		if wantCostPlans {
			seenPlan := make(map[uint64]bool)
			for _, mid := range memberIDs {
				loadedPlans, err := rs.Research.ListCostPlans(ctx, actor.WorkspaceID, spec.Code, mid)
				if err != nil {
					return err
				}
				for _, pl := range loadedPlans {
					if seenPlan[pl.ID] {
						continue
					}
					seenPlan[pl.ID] = true
					costPlans = append(costPlans, pl)
				}
			}
			costPlanCount = int32(len(costPlans))
		} else if wantOverview {
			for _, mid := range memberIDs {
				c, err := rs.Research.CountCostPlans(ctx, actor.WorkspaceID, spec.Code, mid)
				if err != nil {
					return err
				}
				costPlanCount += c
			}
		}

		var reviewInsights []ReviewInsightDTO
		var reviewInsightCount int32
		if wantReviews {
			seenRev := make(map[uint64]bool)
			for _, mid := range memberIDs {
				loadedRevs, err := rs.Research.ListReviewInsights(ctx, actor.WorkspaceID, spec.Code, mid)
				if err != nil {
					return err
				}
				for _, rv := range loadedRevs {
					if seenRev[rv.ID] {
						continue
					}
					seenRev[rv.ID] = true
					reviewInsights = append(reviewInsights, rv)
				}
			}
			if rec.Group != nil {
				reviewInsights = uniqueReviews(reviewInsights)
			}
			reviewInsightCount = int32(len(reviewInsights))
		} else if wantOverview && rec.Group != nil {
			page, e := rs.Research.QueryReviews(ctx, actor.WorkspaceID, spec.Code, memberIDs, ReviewQuery{SummaryOnly: true})
			if e != nil {
				return e
			}
			reviewInsightCount = page.Stats.TotalCount
		} else if wantOverview {
			for _, mid := range memberIDs {
				c, err := rs.Research.CountReviewInsights(ctx, actor.WorkspaceID, spec.Code, mid)
				if err != nil {
					return err
				}
				reviewInsightCount += c
			}
		}

		counts := &DetailCountsDTO{
			KeywordCount:             kwTotalCount,
			CompetitorCount:          int32(len(comps)),
			ValueAnalysisFilledCount: valueAnalysisFilledCount,
			ReviewInsightCount:       reviewInsightCount,
			CostPlanCount:            costPlanCount,
			LogCount:                 int32(len(logs)),
		}

		var groups []LabelGroup
		var history []uint64
		if repo, ok := rs.Research.(labelStore); ok {
			groups, history, err = repo.LabelGroups(ctx, actor.WorkspaceID, spec.Code, rec.ID)
			if err != nil {
				return err
			}
		}
		detail = &ResearchDetailDTO{LabelGroups: groups, HistoricalGroupIDs: history,
			Record:             *rec,
			Product:            targetProd,
			TargetValueMetrics: targetValueMetrics,
			TargetSelected:     rec.TargetSelected,
			Upstream:           upstreamMap[rec.TargetASIN],
			Stats12m:           stats12m,
			Stats24m:           stats24m,
			EndMonth:           endMonthStr,
			Points:             points60,
			Keywords:           kwDetails,
			Competitors:        compDetails,
			Comparison:         comparison,
			RecentLogs:         logs,
			Warnings:           warnings,
			CostPlans:          costPlans,
			ReviewInsights:     reviewInsights,
			SubjectKeywords:    subjectKeywords,
			Counts:             counts,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return detail, nil
}

type kwCursorPayload struct {
	WS   uint64 `json:"w"`
	Mkt  string `json:"m"`
	Q    string `json:"q"`
	Norm string `json:"n"`
	ID   uint64 `json:"i"`
}

// SearchKeywords 搜索关键词列表。
func (s *Service) SearchKeywords(ctx context.Context, actor Actor, in SearchKeywordsInput) (*SearchKeywordsOutput, error) {
	if err := requireReadAccess(actor); err != nil {
		return nil, err
	}
	spec, err := domain.NormalizeMarketplace(in.Marketplace)
	if err != nil {
		return nil, err
	}
	normQ := ""
	if strings.TrimSpace(in.Query) != "" {
		_, normQ, err = domain.NormalizeKeyword(in.Query)
		if err != nil {
			return nil, err
		}
	}
	limit := int(in.PageSize)
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	var afterNorm string
	var afterID uint64
	if in.Cursor != nil && *in.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(*in.Cursor)
		if err != nil {
			return nil, domain.InvalidArgument("游标无效")
		}
		var cp kwCursorPayload
		if err := json.Unmarshal(raw, &cp); err != nil || cp.WS != actor.WorkspaceID || cp.Mkt != spec.Code || cp.Q != normQ {
			return nil, domain.InvalidArgument("游标与当前查询不匹配")
		}
		afterNorm = cp.Norm
		afterID = cp.ID
	}

	now := s.clock.Now().UTC()
	endMonth, _ := domain.DefaultEndMonth(now, spec.Location)
	var out *SearchKeywordsOutput
	err = s.uow.WithinReadOnly(ctx, func(rs ReadStores) error {
		rows, err := rs.Keywords.Search(ctx, actor.WorkspaceID, spec.Code, normQ, afterNorm, afterID, limit+1)
		if err != nil {
			return err
		}
		var nextCursor *string
		if len(rows) > limit {
			rows = rows[:limit]
			last := rows[len(rows)-1]
			b, _ := json.Marshal(kwCursorPayload{WS: actor.WorkspaceID, Mkt: spec.Code, Q: normQ, Norm: last.KeywordNormalized, ID: last.ID})
			enc := base64.RawURLEncoding.EncodeToString(b)
			nextCursor = &enc
		}
		ids := make([]uint64, len(rows))
		for i, r := range rows {
			ids[i] = r.ID
		}
		latest, err := rs.Keywords.GetLatestKeywordMonthlyByIDs(ctx, actor.WorkspaceID, spec.Code, ids, endMonth)
		if err != nil {
			return err
		}
		items := make([]KeywordSummaryDTO, 0, len(rows))
		for _, r := range rows {
			dto := KeywordSummaryDTO{ID: r.ID, Text: r.Keyword, TextZh: r.KeywordZh}
			if km, ok := latest[r.ID]; ok && km.SearchVolume != nil {
				dto.LatestSearchVolume = km.SearchVolume
				ms := km.StatMonth.Format("2006-01")
				dto.LatestMonth = &ms
			}
			items = append(items, dto)
		}
		out = &SearchKeywordsOutput{Items: items, NextCursor: nextCursor}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

type logCursorPayload struct {
	WS  uint64 `json:"w"`
	Mkt string `json:"m"`
	Rec uint64 `json:"r"`
	ID  uint64 `json:"i"`
}

// ListLogs 查询列表：审计日志。
func (s *Service) ListLogs(ctx context.Context, actor Actor, in ListLogsInput) (*ListLogsOutput, error) {
	if err := requireReadAccess(actor); err != nil {
		return nil, err
	}
	spec, err := domain.NormalizeMarketplace(in.Marketplace)
	if err != nil {
		return nil, err
	}
	if in.ResearchID == 0 {
		return nil, domain.InvalidArgument("research_id 无效")
	}
	limit := int(in.PageSize)
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	var beforeID uint64
	if in.Cursor != nil && *in.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(*in.Cursor)
		if err != nil {
			return nil, domain.InvalidArgument("游标无效")
		}
		var cp logCursorPayload
		if err := json.Unmarshal(raw, &cp); err != nil || cp.WS != actor.WorkspaceID || cp.Mkt != spec.Code || cp.Rec != in.ResearchID {
			return nil, domain.InvalidArgument("游标与当前记录不匹配")
		}
		beforeID = cp.ID
	}

	var out *ListLogsOutput
	err = s.uow.WithinReadOnly(ctx, func(rs ReadStores) error {
		if _, err := rs.Research.GetByID(ctx, actor.WorkspaceID, spec.Code, in.ResearchID); err != nil {
			return err
		}
		rows, err := rs.Audit.ListLogs(ctx, actor.WorkspaceID, spec.Code, in.ResearchID, beforeID, limit+1)
		if err != nil {
			return err
		}
		var nextCursor *string
		if len(rows) > limit {
			rows = rows[:limit]
			last := rows[len(rows)-1]
			b, _ := json.Marshal(logCursorPayload{WS: actor.WorkspaceID, Mkt: spec.Code, Rec: in.ResearchID, ID: last.ID})
			enc := base64.RawURLEncoding.EncodeToString(b)
			nextCursor = &enc
		}
		out = &ListLogsOutput{Items: rows, NextCursor: nextCursor}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// extractSearchASINs 从搜索关键词中提取全部合法的 10 位 ASIN 候选集合（大写）。
// 按非 ASCII 字母数字边界切分，要求 10 位 token 至少包含 1 位数字，避免将
// "Waterproof"、"Compatible" 等纯字母英文标题词误判为 ASIN；同时兼容无分隔符
// 拼接的多条 B0 开头 ASIN（如多行粘贴被剥离换行后的情形）。
func extractSearchASINs(raw string) map[string]struct{} {
	var asins map[string]struct{}
	add := func(asin string) {
		if asins == nil {
			asins = make(map[string]struct{})
		}
		asins[strings.ToUpper(asin)] = struct{}{}
	}
	n := len(raw)
	for i := 0; i < n; {
		if !isASCIIAlnum(raw[i]) {
			i++
			continue
		}
		j := i + 1
		for j < n && isASCIIAlnum(raw[j]) {
			j++
		}
		segLen := j - i
		if segLen == 10 {
			for k := i; k < j; k++ {
				if raw[k] >= '0' && raw[k] <= '9' {
					add(raw[i:j])
					break
				}
			}
		} else if segLen >= 20 && segLen%10 == 0 {
			allB0 := true
			for p := i; p < j; p += 10 {
				if (raw[p] != 'B' && raw[p] != 'b') || raw[p+1] != '0' {
					allB0 = false
					break
				}
			}
			if allB0 {
				for p := i; p < j; p += 10 {
					add(raw[p : p+10])
				}
			}
		}
		i = j
	}
	return asins
}

// isASCIIAlnum 判断字节是否为 ASCII 字母或数字。
func isASCIIAlnum(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

// matchesResearchKeyword 判断调研记录是否匹配搜索关键词。
func matchesResearchKeyword(
	rec domain.ResearchAggregate,
	prod ProductFact,
	productsByASIN map[string]ProductFact,
	kwQuery string,
	asinQuerySet map[string]struct{},
) bool {
	if len(asinQuerySet) > 0 {
		if _, ok := asinQuerySet[strings.ToUpper(rec.TargetASIN)]; ok {
			return true
		}
		if rec.Group != nil {
			for _, m := range rec.Group.Members {
				if _, ok := asinQuerySet[strings.ToUpper(m.ASIN)]; ok {
					return true
				}
			}
		}
	}
	if strings.EqualFold(rec.TargetASIN, kwQuery) ||
		(prod.Title != nil && strings.Contains(strings.ToLower(*prod.Title), kwQuery)) {
		return true
	}
	if rec.Group != nil {
		if strings.Contains(strings.ToLower(rec.Group.Name), kwQuery) {
			return true
		}
		for _, m := range rec.Group.Members {
			if strings.EqualFold(m.ASIN, kwQuery) {
				return true
			}
			if mp, ok := productsByASIN[m.ASIN]; ok && mp.Title != nil && strings.Contains(strings.ToLower(*mp.Title), kwQuery) {
				return true
			}
		}
	}
	return false
}
