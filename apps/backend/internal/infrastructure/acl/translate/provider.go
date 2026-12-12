package translate

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	domaintranslate "seller-ops/backend/internal/domain/translate"
)

// Provider 表示单个底层翻译通道实现。
type Provider interface {
	Name() string
	TranslateBatchToZh(ctx context.Context, texts []string) ([]string, error)
}

// Config 定义翻译服务的可配置项（均支持环境变量覆盖）。
type Config struct {
	Enabled   bool
	Providers []string
	Timeout   time.Duration
	HTTPProxy string
	ProxyAll  bool
}

// LoadConfigFromEnv 从环境变量加载翻译服务配置。
// 默认启用，默认通道顺序为 bing -> youdao -> google -> mymemory（免 Key，大陆直连优先并自动回退）。
func LoadConfigFromEnv() Config {
	enabled := true
	if raw := strings.TrimSpace(os.Getenv("TRANSLATE_ENABLED")); raw != "" {
		enabled = !strings.EqualFold(raw, "false") && raw != "0"
	}

	timeout := 8 * time.Second
	if raw := strings.TrimSpace(os.Getenv("TRANSLATE_TIMEOUT_SECONDS")); raw != "" {
		if sec, err := strconv.Atoi(raw); err == nil && sec >= 2 && sec <= 60 {
			timeout = time.Duration(sec) * time.Second
		}
	}

	var providers []string
	if raw := strings.TrimSpace(os.Getenv("TRANSLATE_PROVIDERS")); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if name := strings.ToLower(strings.TrimSpace(part)); name != "" {
				providers = append(providers, name)
			}
		}
	} else {
		providers = []string{"bing", "youdao", "google", "mymemory"}
	}

	proxyAll := strings.EqualFold(strings.TrimSpace(os.Getenv("TRANSLATE_PROXY_ALL")), "true")

	return Config{
		Enabled:   enabled,
		Providers: providers,
		Timeout:   timeout,
		HTTPProxy: strings.TrimSpace(os.Getenv("TRANSLATE_HTTP_PROXY")),
		ProxyAll:  proxyAll,
	}
}

// buildHTTPClient 按超时时间与可选代理地址构造独立的 HTTP 客户端。
func buildHTTPClient(timeout time.Duration, proxyRaw string) *http.Client {
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if proxyRaw != "" {
		if u, err := url.Parse(proxyRaw); err == nil && u.Scheme != "" && u.Host != "" {
			transport.Proxy = http.ProxyURL(u)
		}
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
	}
}

// NewFromEnv 按环境变量构建带内存缓存的多通道回退翻译器；若显式禁用则返回 nil。
func NewFromEnv() domaintranslate.Translator {
	cfg := LoadConfigFromEnv()
	if !cfg.Enabled {
		return nil
	}
	return NewFromConfig(cfg)
}

// NewFromConfig 按配置构建带缓存的多通道翻译器。
func NewFromConfig(cfg Config) *ChainTranslator {
	if !cfg.Enabled {
		return nil
	}
	var list []Provider
	for _, name := range cfg.Providers {
		switch name {
		case "google":
			list = append(list, NewGoogleProvider(buildHTTPClient(cfg.Timeout, cfg.HTTPProxy), ""))
		case "bing", "edge", "microsoft":
			proxy := ""
			if cfg.ProxyAll {
				proxy = cfg.HTTPProxy
			}
			list = append(list, NewBingProvider(buildHTTPClient(cfg.Timeout, proxy), "", ""))
		case "youdao":
			proxy := ""
			if cfg.ProxyAll {
				proxy = cfg.HTTPProxy
			}
			list = append(list, NewYoudaoProvider(buildHTTPClient(cfg.Timeout, proxy), ""))
		case "mymemory":
			proxy := ""
			if cfg.ProxyAll {
				proxy = cfg.HTTPProxy
			}
			list = append(list, NewMyMemoryProvider(buildHTTPClient(cfg.Timeout, proxy), ""))
		}
	}
	if len(list) == 0 {
		return nil
	}
	return NewChainTranslator(list...)
}

type cacheEntry struct {
	result    domaintranslate.Result
	expiresAt time.Time
}

const (
	defaultCacheTTL         = 24 * time.Hour
	defaultCacheSize        = 2048
	defaultProviderCooldown = 5 * time.Minute
)

// ChainTranslator 按优先级依次尝试各翻译通道，内置内存缓存与故障冷却机制，避免反复等待不可达通道超时。
type ChainTranslator struct {
	providers []Provider

	mu              sync.RWMutex
	cache           map[string]cacheEntry
	cacheTTL        time.Duration
	maxCache        int
	cooldownUntil   map[string]time.Time
	providerCoolDur time.Duration
}

// NewChainTranslator 创建带缓存与故障冷却的多通道回退翻译器。
func NewChainTranslator(providers ...Provider) *ChainTranslator {
	valid := make([]Provider, 0, len(providers))
	for _, p := range providers {
		if p != nil {
			valid = append(valid, p)
		}
	}
	return &ChainTranslator{
		providers:       valid,
		cache:           make(map[string]cacheEntry, 256),
		cacheTTL:        defaultCacheTTL,
		maxCache:        defaultCacheSize,
		cooldownUntil:   make(map[string]time.Time, len(valid)),
		providerCoolDur: defaultProviderCooldown,
	}
}

// isProviderCoolingDown 判断指定通道是否处于故障冷却期。
func (c *ChainTranslator) isProviderCoolingDown(name string) bool {
	c.mu.RLock()
	until, ok := c.cooldownUntil[name]
	c.mu.RUnlock()
	return ok && time.Now().Before(until)
}

// markProviderFailed 将失败的通道置入短暂冷却期，避免每次请求重复等待超时。
func (c *ChainTranslator) markProviderFailed(name string) {
	if c.providerCoolDur <= 0 {
		return
	}
	c.mu.Lock()
	c.cooldownUntil[name] = time.Now().Add(c.providerCoolDur)
	c.mu.Unlock()
}

// clearProviderCooldown 在通道恢复成功时清除其冷却状态。
func (c *ChainTranslator) clearProviderCooldown(name string) {
	c.mu.Lock()
	delete(c.cooldownUntil, name)
	c.mu.Unlock()
}

// getCached 读取未过期的内存翻译缓存。
func (c *ChainTranslator) getCached(key string) (domaintranslate.Result, bool) {
	c.mu.RLock()
	entry, ok := c.cache[key]
	c.mu.RUnlock()
	if !ok || time.Now().After(entry.expiresAt) {
		return domaintranslate.Result{}, false
	}
	return entry.result, true
}

// putCached 写入内存翻译缓存并在超过上限时清理过期项。
func (c *ChainTranslator) putCached(key string, res domaintranslate.Result) {
	if strings.TrimSpace(res.Text) == "" {
		return
	}
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.cache) >= c.maxCache {
		// 简单清理过期项，若仍满则重置一半容量
		for k, v := range c.cache {
			if now.After(v.expiresAt) {
				delete(c.cache, k)
			}
		}
		if len(c.cache) >= c.maxCache {
			c.cache = make(map[string]cacheEntry, 256)
		}
	}
	c.cache[key] = cacheEntry{
		result:    res,
		expiresAt: now.Add(c.cacheTTL),
	}
}

// TranslateToZh 将单条文本翻译为简体中文。
func (c *ChainTranslator) TranslateToZh(ctx context.Context, text string) (domaintranslate.Result, error) {
	res, err := c.TranslateBatchToZh(ctx, []string{text})
	if err != nil {
		return domaintranslate.Result{}, err
	}
	if len(res) == 0 {
		return domaintranslate.Result{}, nil
	}
	return res[0], nil
}

// TranslateBatchToZh 批量将文本翻译为简体中文。
// 对无需翻译的文本返回空 Result；对命中缓存的文本直接复用；其余按通道优先级批量翻译并自动回退。
func (c *ChainTranslator) TranslateBatchToZh(ctx context.Context, texts []string) ([]domaintranslate.Result, error) {
	out := make([]domaintranslate.Result, len(texts))
	if len(texts) == 0 {
		return out, nil
	}
	if len(c.providers) == 0 {
		return out, errors.New("未配置任何可用翻译通道")
	}

	// 去重并跳过无需翻译或已命中缓存的文本
	uniqueTexts := make([]string, 0, len(texts))
	indexMap := make(map[string][]int, len(texts))
	for i, raw := range texts {
		trimmed := strings.TrimSpace(raw)
		if !domaintranslate.NeedsZhTranslation(trimmed) {
			continue
		}
		if cached, ok := c.getCached(trimmed); ok {
			out[i] = cached
			continue
		}
		if _, exists := indexMap[trimmed]; !exists {
			uniqueTexts = append(uniqueTexts, trimmed)
		}
		indexMap[trimmed] = append(indexMap[trimmed], i)
	}
	if len(uniqueTexts) == 0 {
		return out, nil
	}

	// 优先尝试非冷却通道；若所有通道均在冷却期，则全量尝试一次以允许自动恢复
	activeProviders := make([]Provider, 0, len(c.providers))
	for _, p := range c.providers {
		if !c.isProviderCoolingDown(p.Name()) {
			activeProviders = append(activeProviders, p)
		}
	}
	if len(activeProviders) == 0 {
		activeProviders = c.providers
	}

	pending := uniqueTexts
	var errs []string
	for _, p := range activeProviders {
		if len(pending) == 0 {
			break
		}
		if err := ctx.Err(); err != nil {
			errs = append(errs, err.Error())
			break
		}
		translated, err := p.TranslateBatchToZh(ctx, pending)
		if err != nil {
			c.markProviderFailed(p.Name())
			errs = append(errs, fmt.Sprintf("%s: %v", p.Name(), err))
			continue
		}
		c.clearProviderCooldown(p.Name())
		nextPending := make([]string, 0)
		for idx, src := range pending {
			var zh string
			if idx < len(translated) {
				zh = strings.TrimSpace(translated[idx])
			}
			if zh == "" {
				nextPending = append(nextPending, src)
				continue
			}
			res := domaintranslate.Result{
				Text:     zh,
				Provider: p.Name(),
			}
			c.putCached(src, res)
			for _, origPos := range indexMap[src] {
				out[origPos] = res
			}
		}
		pending = nextPending
	}

	if len(pending) == len(uniqueTexts) && len(errs) > 0 {
		return out, fmt.Errorf("翻译失败（%s）", strings.Join(errs, "; "))
	}
	return out, nil
}
