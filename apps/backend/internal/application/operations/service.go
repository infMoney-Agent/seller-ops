package operations

import (
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	domain "seller-ops/backend/internal/domain/operations"
)

//go:embed prompts.json
var promptData []byte

// Service 编排电商文案、广告与商品监控的应用用例。
type Service struct {
	store   MonitorStore
	adapter Adapter
	model   Model
}

// NewService 创建电商应用层服务。
func NewService(store MonitorStore, adapter Adapter, model Model) *Service {
	return &Service{
		store:   store,
		adapter: adapter,
		model:   model,
	}
}

var (
	promptsOnce  sync.Once
	promptsCache map[string]map[string]string
)

// renderPrompt 渲染指定模块的提示词模板。
func renderPrompt(module, key string, values map[string]string) string {
	promptsOnce.Do(func() {
		if err := json.Unmarshal(promptData, &promptsCache); err != nil {
			panic(err)
		}
	})
	out := promptsCache[module][key]
	for k, v := range values {
		out = strings.ReplaceAll(out, "{"+k+"}", v)
	}
	return strings.ReplaceAll(strings.ReplaceAll(out, "{{", "{"), "}}", "}")
}

// monitorPrefix 生成工作区维度的监控存储键前缀，确保同公司成员共享且跨公司严格隔离。
func monitorPrefix(workspace int64) string {
	return "seller:ws:" + strconv.FormatInt(workspace, 10)
}

// Health 检查底层监控存储健康状态。
func (s *Service) Health(ctx context.Context) error {
	if s.store == nil {
		return domain.NewError(503, "监控存储未配置")
	}
	return s.store.Ping(ctx)
}

// ListListingLanguages 返回受支持的文案语言清单。
func (s *Service) ListListingLanguages() (domain.Obj, error) {
	return domain.Obj{"languages": domain.Languages}, nil
}

// GenerateListing 根据关键词与商品信息生成新 Listing。
func (s *Service) GenerateListing(ctx context.Context, body domain.Obj) (domain.Obj, error) {
	if err := domain.ValidatePlatform(domain.Text(body["platform"])); err != nil {
		return nil, err
	}
	return s.listing(ctx, false, body)
}

// OptimizeListing 根据现有 ASIN 商品信息优化 Listing。
func (s *Service) OptimizeListing(ctx context.Context, body domain.Obj) (domain.Obj, error) {
	if err := domain.ValidatePlatform(domain.Text(body["platform"])); err != nil {
		return nil, err
	}
	return s.listing(ctx, true, body)
}

// listing 执行文案生成或优化核心编排。
func (s *Service) listing(ctx context.Context, optimize bool, b domain.Obj) (domain.Obj, error) {
	language := domain.Text(b["language"])
	if language == "" {
		language = "en"
	}
	name, ok := domain.Languages[language]
	if !ok {
		return nil, domain.NewError(422, "不支持的输出语言")
	}
	market := domain.Text(b["marketplace"])
	if market == "" {
		market = "amazon.com"
	}
	asin := ""
	var p string
	if optimize {
		var err error
		asin, err = domain.ValidateASIN(domain.Text(b["asin"]))
		if err != nil {
			return nil, err
		}
		product, err := s.adapter.Product(ctx, asin)
		if err != nil {
			return nil, err
		}
		p = renderPrompt("listing", "LISTING_TEMPLATE", map[string]string{
			"product_json":  string(domain.JSONBytes(product)),
			"marketplace":   market,
			"language_name": name,
		}) + "\nOptimize the existing listing above; preserve factual claims. Do not invent competitor data."
	} else {
		details, ok := b["product_details"].(map[string]any)
		if !ok {
			details = domain.Obj{}
		}
		keyword := strings.TrimSpace(domain.Text(b["keyword"]))
		if keyword == "" {
			return nil, domain.NewError(422, "关键词不能为空")
		}
		if details["primary_keyword"] == nil {
			details["primary_keyword"] = keyword
		}
		asin = domain.Text(details["asin"])
		p = renderPrompt("listing", "LISTING_TEMPLATE", map[string]string{
			"product_json":  string(domain.JSONBytes(details)),
			"marketplace":   market,
			"language_name": name,
		})
	}
	raw, err := s.model.Complete(ctx, p, renderPrompt("listing", "SYSTEM_PROMPT", nil), 0.6, 2000)
	if err != nil {
		return nil, err
	}
	title, description := domain.Text(raw["title"]), domain.Text(raw["description"])
	bullets := domain.StringsList(raw["bullet_points"])
	if len(bullets) != 5 || title == "" {
		return nil, fmt.Errorf("model returned incomplete listing")
	}
	terms := domain.StringsList(raw["search_terms"])
	count := utf8.RuneCountInString(strings.Join(terms, " "))
	if count > 250 {
		count = 250
	}
	return domain.Obj{
		"asin_reference": asin,
		"marketplace":    market,
		"language":       language,
		"title":          title,
		"description":    description,
		"bullet_points":  bullets,
		"search_terms":   terms,
		"subject_matter": domain.StringsList(raw["subject_matter"]),
		"a_plus_draft":   domain.Text(raw["a_plus_draft"]),
		"seo_score":      domain.Number(raw["seo_score"]),
		"character_counts": domain.Obj{
			"title":        utf8.RuneCountInString(title),
			"description":  utf8.RuneCountInString(description),
			"search_terms": count,
		},
	}, nil
}

// OptimizeAdsRequest 校验平台与目标 ACoS 后执行广告优化分析。
func (s *Service) OptimizeAdsRequest(ctx context.Context, platform, targetACoSRaw string) (domain.Obj, error) {
	if err := domain.ValidatePlatform(platform); err != nil {
		return nil, err
	}
	target, err := domain.ValidateTargetACoS(targetACoSRaw)
	if err != nil {
		return nil, err
	}
	return s.optimizeAds(ctx, target)
}

// optimizeAds 拉取广告活动并调用模型生成优化建议。
func (s *Service) optimizeAds(ctx context.Context, target float64) (domain.Obj, error) {
	campaigns, err := s.adapter.Campaigns(ctx)
	if err != nil {
		return nil, err
	}
	out := domain.Obj{
		"profile_id":                       os.Getenv("AMAZON_ADS_PROFILE_ID"),
		"campaign_count":                   len(campaigns),
		"total_spend":                      0,
		"total_sales":                      0,
		"overall_acos":                     0,
		"overall_roas":                     0,
		"keyword_recommendations":          []any{},
		"budget_recommendations":           []any{},
		"negative_keyword_suggestions":     []any{},
		"executive_summary":                "未找到广告活动。",
		"estimated_monthly_savings":        0,
		"estimated_monthly_sales_increase": 0,
	}
	if len(campaigns) == 0 {
		return out, nil
	}
	metrics := true
	for _, c := range campaigns {
		if c["metrics_available"] == false {
			metrics = false
		}
	}
	if !metrics {
		out["metrics_available"] = false
		out["executive_summary"] = "已读取广告活动配置，但尚无花费、销售和关键词绩效数据，暂不生成出价或收益预测。"
		return out, nil
	}
	spend, sales := 0.0, 0.0
	for _, c := range campaigns {
		spend += domain.Number(c["spend"])
		sales += domain.Number(c["sales"])
	}
	out["total_spend"] = spend
	out["total_sales"] = sales
	if sales > 0 {
		out["overall_acos"] = spend / sales * 100
	}
	if spend > 0 {
		out["overall_roas"] = sales / spend
	}
	p := renderPrompt("ads", "OPTIMIZATION_TEMPLATE", map[string]string{
		"campaigns_json": string(domain.JSONBytes(campaigns)),
		"target_acos":    fmt.Sprint(target),
	})
	raw, err := s.model.Complete(ctx, p, renderPrompt("ads", "SYSTEM_PROMPT", nil), 0.3, 3000)
	if err != nil {
		return nil, err
	}
	for _, key := range []string{
		"keyword_recommendations",
		"budget_recommendations",
		"negative_keyword_suggestions",
		"executive_summary",
		"estimated_monthly_savings",
		"estimated_monthly_sales_increase",
	} {
		if v, ok := raw[key]; ok {
			out[key] = v
		}
	}
	return out, nil
}

// personalPrefix 只使用已鉴权用户 ID 构造历史监控键。
func (scope MonitorScope) personalPrefix() string {
	return "seller:" + strconv.FormatInt(scope.UserID, 10)
}

// 同款优先使用工作区配置。旧配置和快照只供原账号访问，避免将私人数据发布到整个工作区。
func (s *Service) monitorKey(ctx context.Context, scope MonitorScope, asin string) (string, error) {
	shared, personal := monitorPrefix(scope.WorkspaceID), scope.personalPrefix()
	if _, found, err := s.store.GetMonitor(ctx, shared, asin); err != nil || found {
		return shared, err
	}
	if _, found, err := s.store.GetMonitor(ctx, personal, asin); err != nil || !found {
		return shared, err
	}
	ok, err := s.store.BindLegacyWorkspace(ctx, personal, shared)
	if !ok || err != nil {
		return shared, err
	}
	return personal, nil
}

// ListMonitors 汇总本工作区与当前用户的历史监控。
func (s *Service) ListMonitors(ctx context.Context, scope MonitorScope) (domain.Obj, error) {
	shared, personal := monitorPrefix(scope.WorkspaceID), scope.personalPrefix()
	rows, err := s.store.ListMonitors(ctx, shared)
	if err != nil {
		return nil, err
	}
	old, err := s.store.ListMonitors(ctx, personal)
	if err != nil {
		return nil, err
	}
	if len(old) > 0 {
		ok, err := s.store.BindLegacyWorkspace(ctx, personal, shared)
		if err != nil {
			return nil, err
		}
		if ok {
			seen := make(map[string]bool, len(rows))
			for _, m := range rows {
				seen[domain.Text(m["asin"])] = true
			}
			for _, m := range old {
				asin := domain.Text(m["asin"])
				if !seen[asin] {
					rows = append(rows, m)
					seen[asin] = true
				}
			}
		}
	}
	domain.SortMonitors(rows)
	return domain.Obj{"monitors": rows}, nil
}

// AddMonitor 添加或更新商品监控规则。
func (s *Service) AddMonitor(ctx context.Context, scope MonitorScope, body domain.Obj) (domain.Obj, error) {
	asin, value, err := domain.ValidateMonitorConfig(body)
	if err != nil {
		return nil, err
	}
	prefix, err := s.monitorKey(ctx, scope, asin)
	if err != nil {
		return nil, err
	}
	if err := s.store.SaveMonitor(ctx, prefix, asin, value); err != nil {
		return nil, err
	}
	return domain.Obj{"status": "added", "asin": asin}, nil
}

// RemoveMonitor 删除指定商品监控。
func (s *Service) RemoveMonitor(ctx context.Context, scope MonitorScope, rawASIN string) (domain.Obj, error) {
	asin, err := domain.ValidateASIN(rawASIN)
	if err != nil {
		return nil, err
	}
	prefix, err := s.monitorKey(ctx, scope, asin)
	if err != nil {
		return nil, err
	}
	removed, err := s.store.DeleteMonitor(ctx, prefix, asin)
	status := "not_found"
	if removed {
		status = "removed"
	}
	return domain.Obj{"status": status, "asin": asin}, err
}

// ListSnapshots 查询指定商品的历史监控快照。
func (s *Service) ListSnapshots(ctx context.Context, scope MonitorScope, rawASIN, limitRaw string) (domain.Obj, error) {
	asin, err := domain.ValidateASIN(rawASIN)
	if err != nil {
		return nil, err
	}
	limit, err := domain.ValidateSnapshotLimit(limitRaw)
	if err != nil {
		return nil, err
	}
	prefix, err := s.monitorKey(ctx, scope, asin)
	if err != nil {
		return nil, err
	}
	rows, err := s.store.ListSnapshots(ctx, prefix, asin, limit)
	if err != nil {
		return nil, err
	}
	return domain.Obj{"asin": asin, "snapshots": rows}, nil
}

// CreateSnapshot 手动触发单次商品快照采集。
func (s *Service) CreateSnapshot(ctx context.Context, scope MonitorScope, rawASIN string) (domain.Obj, error) {
	asin, err := domain.ValidateASIN(rawASIN)
	if err != nil {
		return nil, err
	}
	prefix, err := s.monitorKey(ctx, scope, asin)
	if err != nil {
		return nil, err
	}
	return s.CaptureSnapshot(ctx, prefix, asin, false)
}

// CaptureSnapshot 执行带分布式锁的单次快照采集。
func (s *Service) CaptureSnapshot(ctx context.Context, prefix, asin string, scheduled bool) (domain.Obj, error) {
	var rawToken [16]byte
	if _, err := rand.Read(rawToken[:]); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(rawToken[:])
	lockKey := prefix + ":snapshot-lock:" + asin
	locked, err := s.store.AcquireSnapshotLock(ctx, lockKey, token, 2*time.Minute)
	if err != nil {
		return nil, err
	}
	if !locked {
		if scheduled {
			return nil, nil
		}
		return nil, domain.NewError(409, "该商品正在采集，请稍后重试")
	}
	defer func() {
		release, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = s.store.ReleaseSnapshotLock(release, lockKey, token)
	}()

	monitored := domain.Obj{
		"asin":                   asin,
		"platform":               "amazon",
		"label":                  "manual",
		"check_interval_minutes": 60,
		"alert_rules":            domain.Obj{},
	}
	loaded, found, err := s.store.GetMonitor(ctx, prefix, asin)
	if err != nil {
		return nil, err
	}
	if scheduled && !found {
		return nil, nil
	}
	if found {
		monitored = loaded
	}

	var previous domain.Obj
	last, hasPrev, err := s.store.LatestSnapshot(ctx, prefix, asin)
	if err != nil {
		return nil, err
	}
	if hasPrev {
		previous = last
		if scheduled {
			stamp, parseErr := time.Parse(time.RFC3339Nano, domain.Text(previous["timestamp"]))
			if parseErr == nil && time.Since(stamp) < time.Duration(domain.Number(monitored["check_interval_minutes"]))*time.Minute {
				return nil, nil
			}
		}
	}

	product, err := s.adapter.Product(ctx, asin)
	if err != nil {
		return nil, err
	}
	snapshot := domain.Obj{
		"asin":         product.ASIN,
		"title":        product.Title,
		"price":        product.Price,
		"bsr_rank":     product.BSR,
		"bsr_category": product.Category,
		"review_count": product.ReviewCount,
		"rating":       product.Rating,
		"timestamp":    time.Now().UTC().Format(time.RFC3339Nano),
		"is_in_stock":  true,
	}
	rules, _ := monitored["alert_rules"].(map[string]any)
	triggered, reason := domain.EvaluateAlerts(snapshot, previous, rules)
	snapshot["alert_triggered"] = triggered
	snapshot["alert_reason"] = reason

	if err := s.store.PushSnapshot(ctx, prefix, asin, snapshot, 1000); err != nil {
		return nil, err
	}
	return snapshot, nil
}

// serverScraperChecker 用于探测底层商品适配器是否启用了服务端抓取能力。
type serverScraperChecker interface {
	ServerScrapingEnabled() bool
}

// Worker 定期扫描监控项并采集快照；若服务端抓取已禁用，则静默待机直至进程退出，避免每分钟空转报错。
func (s *Service) Worker(ctx context.Context) error {
	if checker, ok := s.adapter.(serverScraperChecker); ok && !checker.ServerScrapingEnabled() {
		log.Printf("monitor worker paused: server-side scraping is disabled")
		<-ctx.Done()
		return nil
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		targets, err := s.store.ScanMonitorTargets(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("monitor scan failed: %T", err)
		}
		const maxConcurrency = 5
		sem := make(chan struct{}, maxConcurrency)
		var wg sync.WaitGroup
		for _, target := range targets {
			if ctx.Err() != nil {
				break
			}
			t := target
			sem <- struct{}{}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				jobCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
				_, snapErr := s.CaptureSnapshot(jobCtx, t.Prefix, t.ASIN, true)
				cancel()
				if snapErr != nil {
					log.Printf("monitor snapshot failed user=%d asin=%s type=%T", t.UserID, t.ASIN, snapErr)
				}
			}()
		}
		wg.Wait()
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
