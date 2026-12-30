package ecom

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/redis/go-redis/v9"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"net/http"
	"net/http/httptest"
	"os"
	infra "seller-ops/backend/internal/infrastructure/operations"
	ecomv1 "seller-ops/contracts/sellerops/ecom/v1"
	"seller-ops/rpccompat"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type fixtureAdapter struct {
	calls atomic.Int64
	price float64
}

func (f *fixtureAdapter) Product(ctx context.Context, asin string) (Product, error) {
	f.calls.Add(1)
	rank := 100
	return Product{ASIN: asin, Title: "测试商品", Price: f.price, BSR: &rank, Category: "home", ReviewCount: 12, Rating: 4.5, Bullets: []string{"feature"}}, nil
}
func (f *fixtureAdapter) Campaigns(ctx context.Context) ([]Obj, error) {
	return []Obj{{"campaign_id": "1", "spend": 10, "sales": 40, "metrics_available": true}}, nil
}

type fixtureModel struct{ calls atomic.Int64 }

func (f *fixtureModel) Complete(ctx context.Context, p, system string, temp float64, tokens int) (Obj, error) {
	f.calls.Add(1)
	switch {
	case strings.Contains(system, "copywriter"):
		return Obj{"title": "测试标题", "description": "产品描述", "bullet_points": []any{"a", "b", "c", "d", "e"}, "search_terms": []any{"keyword"}, "seo_score": 8}, nil
	default:
		return Obj{"executive_summary": "优化建议", "keyword_recommendations": []any{}}, nil
	}
}
func signed(s *Service, method, path string, user int64, body any) *http.Request {
	return signedWithWorkspace(s, method, path, user, user, body)
}
func signedWithWorkspace(s *Service, method, path string, user, workspace int64, body any) *http.Request {
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		reader = bytes.NewReader(jsonBytes(body))
	}
	r := httptest.NewRequest(method, "http://ecom"+path, reader)
	stamp := fmt.Sprint(time.Now().Unix())
	r.Header.Set("x-seller-user", fmt.Sprint(user))
	r.Header.Set("x-seller-workspace", fmt.Sprint(workspace))
	r.Header.Set("x-ecom-time", stamp)
	mac := hmac.New(sha256.New, []byte(s.secret))
	mac.Write([]byte(strings.Join([]string{stamp, method, path, fmt.Sprint(user), fmt.Sprint(workspace)}, "\n")))
	r.Header.Set("x-ecom-signature", hex.EncodeToString(mac.Sum(nil)))
	return r
}
func performRPC(t *testing.T, s *Service, procedure string, user int64, input any, outMsg proto.Message) Obj {
	t.Helper()
	return performWorkspaceRPC(t, s, procedure, user, user, input, outMsg)
}
func performWorkspaceRPC(t *testing.T, s *Service, procedure string, user, workspace int64, input any, outMsg proto.Message) Obj {
	t.Helper()
	r := signedWithWorkspace(s, "POST", RPCPrefix+procedure, user, workspace, input)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Connect-Protocol-Version", "1")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("RPC %s HTTP %d %s", procedure, w.Code, w.Body.String())
	}
	if err := protojson.Unmarshal(w.Body.Bytes(), outMsg); err != nil {
		t.Fatal(err)
	}
	data := outMsg.ProtoReflect().Get(outMsg.ProtoReflect().Descriptor().Fields().ByName("data")).Message().Interface()
	projected, err := rpccompat.Legacy(data)
	if err != nil {
		t.Fatal(err)
	}
	var out Obj
	if err = json.Unmarshal(jsonBytes(projected), &out); err != nil {
		t.Fatal(err)
	}
	return out
}
func TestEcomModuleContracts(t *testing.T) {
	adapter := &fixtureAdapter{price: 19.99}
	model := &fixtureModel{}
	s := &Service{adapter: adapter, model: model, secret: strings.Repeat("s", 32)}
	out := performRPC(t, s, "GenerateListing", 1, Obj{"body": Obj{"keyword": "tool", "asin": "B000000001", "language": "de"}}, &ecomv1.GenerateListingResponse{})
	if out["language"] != "de" || len(out["bullet_points"].([]any)) != 5 {
		t.Fatal(out)
	}
	out = performRPC(t, s, "OptimizeListing", 1, Obj{"body": Obj{"keyword": "tool", "asin": "B000000001", "language": "de"}}, &ecomv1.OptimizeListingResponse{})
	if out["language"] != "de" || len(out["bullet_points"].([]any)) != 5 {
		t.Fatal(out)
	}
	out = performRPC(t, s, "OptimizeAds", 1, Obj{"query": Obj{"target_acos": []string{"20"}}}, &ecomv1.OptimizeAdsResponse{})
	if number(out["overall_acos"]) != 25 || number(out["overall_roas"]) != 4 {
		t.Fatal(out)
	}
	r := signed(s, "POST", RPCPrefix+"ListListingLanguages", 1, Obj{})
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("x-seller-user", "2")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("forged user accepted")
	}
	// 篡改工作区头必须拒绝
	rWs := signedWithWorkspace(s, "POST", RPCPrefix+"ListListingLanguages", 1, 10, Obj{})
	rWs.Header.Set("Content-Type", "application/json")
	rWs.Header.Set("x-seller-workspace", "20")
	wWs := httptest.NewRecorder()
	s.Handler().ServeHTTP(wWs, rWs)
	if wWs.Code != 401 {
		t.Fatalf("forged workspace accepted: %d", wWs.Code)
	}
	// 禁用服务端采集时 Worker 应静默等待 ctx 结束而不访问 Redis 或空转报错
	disabledSvc := &Service{adapter: infra.NewAmazon(), secret: strings.Repeat("s", 32)}
	workerCtx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- disabledSvc.Worker(workerCtx) }()
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("disabled scraper worker returned error: %v", err)
	}
}
func TestLLMProviders(t *testing.T) {
	for _, provider := range []string{"openai", "anthropic", "gemini", "ollama"} {
		t.Run(provider, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var b Obj
				if e := json.NewDecoder(r.Body).Decode(&b); e != nil {
					t.Fatal(e)
				}
				if r.Method != "POST" {
					t.Error("method")
				}
				switch provider {
				case "openai":
					if r.URL.Path != "/chat/completions" || r.Header.Get("Authorization") != "Bearer test" {
						t.Error("openai contract")
					}
					json.NewEncoder(w).Encode(Obj{"choices": []Obj{{"message": Obj{"content": "```json\n{\"valid\":true}\n```"}}}})
				case "anthropic":
					if r.URL.Path != "/messages" || r.Header.Get("x-api-key") != "test" || b["system"] != "system" {
						t.Error("anthropic contract")
					}
					json.NewEncoder(w).Encode(Obj{"content": []Obj{{"text": "{\"valid\":true}"}}})
				case "gemini":
					if r.URL.Path != "/models/test:generateContent" || r.Header.Get("x-goog-api-key") != "test" {
						t.Error("gemini contract")
					}
					json.NewEncoder(w).Encode(Obj{"candidates": []Obj{{"content": Obj{"parts": []Obj{{"text": "{\"valid\":true}"}}}}}})
				case "ollama":
					if r.URL.Path != "/api/chat" || b["stream"] != false {
						t.Error("ollama contract")
					}
					json.NewEncoder(w).Encode(Obj{"message": Obj{"content": "{\"valid\":true}"}})
				}
			}))
			defer server.Close()
			model := &LLM{Provider: provider, Key: "test", Model: "test", Base: server.URL, Client: server.Client()}
			out, e := model.Complete(context.Background(), "prompt", "system", 0.3, 1000)
			if e != nil || out["valid"] != true {
				t.Fatal(out, e)
			}
		})
	}
}
func TestScraperFixtures(t *testing.T) {
	html := `<html><span id="productTitle">Example product</span><span class="a-price"><span class="a-offscreen">$19.99</span></span><div id="detailBulletsWrapper_feature_div">#1,234 in Home (see more)</div><span id="acrCustomerReviewText">1,200 ratings</span><span class="a-icon-alt">4.5 out of 5 stars</span></html>`
	p, e := parseProduct(html, "B000000001", "US")
	if e != nil || p.Price != 19.99 || p.ReviewCount != 1200 || p.BSR == nil || *p.BSR != 1234 {
		t.Fatal(p, e)
	}
}
func TestMonitorRedisCompatibility(t *testing.T) {
	raw := os.Getenv("ECOM_TEST_REDIS_URL")
	if raw == "" {
		t.Skip("set ECOM_TEST_REDIS_URL to isolated test Redis DB 15")
	}
	options, e := redis.ParseURL(raw)
	if e != nil || options.DB != 15 {
		t.Fatal("isolated test Redis database 15 required")
	}
	client := redis.NewClient(options)
	defer client.Close()
	s := &Service{redis: client, adapter: &fixtureAdapter{price: 80}, secret: strings.Repeat("s", 32)}
	ctx := context.Background()
	user := time.Now().UnixNano()
	prefix := fmt.Sprintf("seller:%d", user)
	asin := "B000000001"
	keys := []string{prefix + ":monitor:" + asin, prefix + ":snapshots:" + asin}
	shared := fmt.Sprintf("seller:ws:%d", user)
	keys = append(keys, prefix+":legacy-workspace", shared+":monitor:"+asin, shared+":snapshots:"+asin)
	defer client.Del(ctx, keys...)
	// Seed exactly the previous Python key format and serialized shape.
	if e = client.Set(ctx, keys[0], `{"asin":"B000000001","platform":"amazon","label":"旧监控","check_interval_minutes":60,"alert_rules":{"price_drop_pct":10}}`, 0).Err(); e != nil {
		t.Fatal(e)
	}
	client.LPush(ctx, keys[1], jsonBytes(Obj{"price": 100, "bsr_rank": 200, "review_count": 10, "timestamp": time.Now().Add(-2 * time.Hour).UTC().Format(time.RFC3339Nano)}))
	out := performRPC(t, s, "ListMonitors", user, Obj{}, &ecomv1.ListMonitorsResponse{})
	if len(out["monitors"].([]any)) != 1 {
		t.Fatal("old monitor missing", out)
	}
	list := func(uid, ws int64) []any {
		return performWorkspaceRPC(t, s, "ListMonitors", uid, ws, Obj{}, &ecomv1.ListMonitorsResponse{})["monitors"].([]any)
	}
	if len(list(user+1, user)) != 0 || len(list(user, user+1)) != 0 {
		t.Fatal("legacy monitor leaked")
	}
	for _, pair := range [][2]int64{{user + 1, user}, {user, user + 1}} {
		snapshots := performWorkspaceRPC(t, s, "ListSnapshots", pair[0], pair[1], Obj{"asin": asin}, &ecomv1.ListSnapshotsResponse{})
		if len(snapshots["snapshots"].([]any)) != 0 {
			t.Fatal("legacy snapshots leaked")
		}
	}
	out = performRPC(t, s, "ListMonitors", user+1, Obj{}, &ecomv1.ListMonitorsResponse{})
	if len(out["monitors"].([]any)) != 0 {
		t.Fatal("account isolation failed")
	}
	snapshot, e := s.snapshot(ctx, prefix, asin, true)
	if e != nil || snapshot["alert_triggered"] != true || !strings.Contains(text(snapshot["alert_reason"]), "20.0%") {
		t.Fatal(snapshot, e)
	}
	if snap, e := s.snapshot(ctx, prefix, asin, true); e != nil || snap != nil {
		t.Fatal("interval was ignored", snap, e)
	}
	out = performRPC(t, s, "ListSnapshots", user, Obj{"asin": asin}, &ecomv1.ListSnapshotsResponse{})
	if len(out["snapshots"].([]any)) != 2 {
		t.Fatal(out)
	}
	if err := client.Set(ctx, keys[3], jsonBytes(Obj{"asin": asin, "label": "shared", "platform": "amazon"}), 0).Err(); err != nil {
		t.Fatal(err)
	}
	for _, uid := range []int64{user, user + 1} {
		monitors := list(uid, user)
		if len(monitors) != 1 || monitors[0].(map[string]any)["label"] != "shared" {
			t.Fatal("workspace precedence", monitors)
		}
		rows := performWorkspaceRPC(t, s, "ListSnapshots", uid, user, Obj{"asin": asin}, &ecomv1.ListSnapshotsResponse{})
		if len(rows["snapshots"].([]any)) != 0 {
			t.Fatal("private history mixed with shared data")
		}
	}
	performRPC(t, s, "RemoveMonitor", user, Obj{"asin": asin}, &ecomv1.RemoveMonitorResponse{})
	if len(list(user, user)) != 1 || len(list(user+1, user)) != 0 {
		t.Fatal("shared delete affected personal monitor")
	}
	performRPC(t, s, "RemoveMonitor", user, Obj{"asin": asin}, &ecomv1.RemoveMonitorResponse{})
	if n, err := client.Exists(ctx, keys[0], keys[1]).Result(); err != nil || n != 0 {
		t.Fatal("legacy delete", n, err)
	}
}
