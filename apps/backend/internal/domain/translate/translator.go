package translate

import (
	"context"
	"strings"
	"unicode"
)

// Result 表示单条文本的中文翻译结果及实际命中的翻译通道。
type Result struct {
	Text     string
	Provider string
}

// Translator 定义将外文（主要是英文）翻译为简体中文的纯领域端口。
type Translator interface {
	TranslateToZh(ctx context.Context, text string) (Result, error)
	TranslateBatchToZh(ctx context.Context, texts []string) ([]Result, error)
}

// NeedsZhTranslation 判断文本是否需要翻译为简体中文。
// 规则：
//   - 空文本或不含拉丁字母（纯中文、纯数字、纯符号）无需翻译；
//   - 已包含较多中文且中文字符占比不低于 25%（例如包含型号/单位的中文标题）无需翻译；
//   - 其余包含英文/拉丁字母的文本判定为需要翻译。
func NeedsZhTranslation(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return false
	}
	var hanCount, latinCount int
	for _, r := range trimmed {
		switch {
		case unicode.Is(unicode.Han, r):
			hanCount++
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
			latinCount++
		}
	}
	if latinCount == 0 {
		return false
	}
	if hanCount >= 2 && hanCount >= latinCount {
		return false
	}
	if hanCount >= 4 && float64(hanCount)/float64(hanCount+latinCount) >= 0.25 {
		return false
	}
	return true
}
