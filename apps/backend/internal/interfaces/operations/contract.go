package operations

import (
	"strings"

	domain "seller-ops/backend/internal/domain/operations"
)

// APIContract 返回电商模块的 OpenAPI 3.1.0 契约描述。
func APIContract() domain.Obj {
	paths := domain.Obj{}
	routes := []struct {
		path    string
		methods []string
	}{
		{"listing/languages", []string{"get"}},
		{"listing/generate", []string{"post"}},
		{"listing/optimize", []string{"post"}},
		{"monitor/list", []string{"get"}},
		{"monitor/add", []string{"post"}},
		{"monitor/remove/{asin}", []string{"delete"}},
		{"monitor/snapshots/{asin}", []string{"get"}},
		{"monitor/snapshot/{asin}", []string{"post"}},
		{"ads/optimize", []string{"post"}},
	}
	for _, entry := range routes {
		operations := domain.Obj{}
		for _, method := range entry.methods {
			operation := domain.Obj{"summary": entry.path, "responses": domain.Obj{
				"200": domain.Obj{"description": "成功"},
				"401": domain.Obj{"description": "签名身份无效"},
				"422": domain.Obj{"description": "请求字段无效"},
				"503": domain.Obj{"description": "外部服务尚未配置"},
			}, "security": []domain.Obj{{"internalHMAC": []any{}}}}
			if strings.Contains(entry.path, "{asin}") {
				operation["parameters"] = []domain.Obj{{"name": "asin", "in": "path", "required": true, "schema": domain.Obj{"type": "string", "pattern": "^[A-Za-z0-9]{10}$"}}}
			}
			operations[method] = operation
		}
		paths["/api/v1/"+entry.path] = operations
	}
	return domain.Obj{
		"openapi": "3.1.0",
		"info": domain.Obj{
			"title":       "Seller Ops Go E-commerce API",
			"version":     "2.0.0",
			"description": "浏览器通过 /api/ecom 代理；内部请求由 HMAC 绑定用户ID、时间、方法和含查询参数的路径。",
		},
		"paths": paths,
		"components": domain.Obj{
			"securitySchemes": domain.Obj{
				"internalHMAC": domain.Obj{
					"type":        "apiKey",
					"in":          "header",
					"name":        "x-ecom-signature",
					"description": "需要一并提交 x-ecom-time 与 x-seller-user；由已验证会话的 Next.js 代理生成。",
				},
			},
		},
	}
}
