package llm

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"os"
	domainllm "seller-ops/backend/internal/domain/llm"
	"strings"
	"sync"
)

var errFreeQuota = errors.New("AllocationQuota.FreeTierOnly")

// Shared across short-lived clients. Restart after renewing quotas.
var exhausted sync.Map

type quotaKey struct {
	account [32]byte
	model   string
}

// isBailian 识别百炼北京兼容接口。
func isBailian(base string) bool {
	u, err := url.Parse(base)
	return err == nil && strings.EqualFold(strings.TrimSuffix(u.Hostname(), "."), "dashscope.aliyuncs.com")
}

// freeQuotaError 只匹配免费额度用完即停的错误码。
func freeQuotaError(raw []byte) bool {
	var body struct {
		Code  string
		Error struct{ Code string }
	}
	return json.Unmarshal(raw, &body) == nil && (body.Code == errFreeQuota.Error() || body.Error.Code == errFreeQuota.Error())
}

// completeBailian 在同一超时预算内按名单切换模型。
func (c *HTTPClient) completeBailian(ctx context.Context, req domainllm.CompletionRequest, primary string) (domainllm.CompletionResult, error) {
	var zero domainllm.CompletionResult
	models := strings.Split(os.Getenv("BAILIAN_FREE_MODELS"), ",")
	paid := strings.TrimSpace(os.Getenv("BAILIAN_ALLOW_PAID")) == "true"
	allowed := map[string]bool{}
	for _, name := range models {
		if m := strings.TrimSpace(name); m != "" {
			allowed[m] = true
		}
	}
	if len(allowed) == 0 && !paid {
		return zero, domainllm.NewError(domainllm.ErrKindConfig, "百炼调用已暂停，请先开启免费额度用完即停并配置 BAILIAN_FREE_MODELS", nil)
	}
	account := sha256.Sum256([]byte(c.apiKey))
	candidates := append([]string{primary}, models...)
	if paid && !allowed[primary] {
		candidates = append(candidates, primary)
		allowed[primary] = true
		candidates = candidates[1:]
	}
	for _, name := range candidates {
		m := strings.TrimSpace(name)
		if !allowed[m] {
			continue
		}
		delete(allowed, m)
		key := quotaKey{account, m}
		if _, skip := exhausted.Load(key); skip {
			continue
		}
		res, err := c.completeOnce(ctx, req, m)
		if errors.Is(err, errFreeQuota) {
			exhausted.Store(key, true)
			slog.Warn("百炼免费额度耗尽", "model", m)
			continue
		}
		if err == nil {
			slog.Info("百炼调用完成", "requested", m, "model", res.Model, "prompt_tokens", res.PromptTokens, "completion_tokens", res.CompletionTokens)
		}
		return res, err
	}
	return zero, domainllm.NewError(domainllm.ErrKindConfig, "百炼候选模型免费额度已耗尽，已停止调用，请检查额度并更新配置后重启服务", nil)
}
