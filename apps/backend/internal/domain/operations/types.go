package operations

import (
	"encoding/json"
	"fmt"
	"strconv"
)

// Obj 表示电商模块通用的动态 JSON 载荷对象。
type Obj = map[string]any

// Product 表示标准化后的商品领域对象。
type Product struct {
	ASIN        string   `json:"asin"`
	Title       string   `json:"title"`
	Brand       string   `json:"brand"`
	Price       float64  `json:"price"`
	Currency    string   `json:"currency"`
	BSR         *int     `json:"bsr_rank"`
	Category    string   `json:"bsr_category"`
	ReviewCount int      `json:"review_count"`
	Rating      float64  `json:"rating"`
	Images      []string `json:"images"`
	Bullets     []string `json:"bullet_points"`
	Description string   `json:"description"`
	Marketplace string   `json:"marketplace"`
}

// Error 表示携带业务状态码与用户可读文案的领域错误。
type Error struct {
	Status  int
	Message string
}

// Error 返回领域错误消息。
func (e Error) Error() string { return e.Message }

// NewError 构造领域错误。
func NewError(status int, message string) Error {
	return Error{Status: status, Message: message}
}

// Languages 定义受支持的文案输出语言。
var Languages = map[string]string{
	"en": "English (US)",
	"de": "German",
	"fr": "French",
	"es": "Spanish",
	"it": "Italian",
	"jp": "Japanese",
}

// Text 将任意值安全转为字符串。
func Text(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// Number 将任意值尽量解析为浮点数。
func Number(v any) float64 {
	n, _ := strconv.ParseFloat(Text(v), 64)
	return n
}

// StringsList 从 []any 或 []string 中提取字符串切片。
func StringsList(value any) []string {
	out := []string{}
	switch rows := value.(type) {
	case []any:
		for _, v := range rows {
			if s, ok := v.(string); ok {
				out = append(out, s)
			}
		}
	case []string:
		return rows
	}
	return out
}

// JSONBytes 序列化为 JSON 字节。
func JSONBytes(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}
