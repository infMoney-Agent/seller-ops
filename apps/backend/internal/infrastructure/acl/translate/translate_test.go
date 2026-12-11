package translate

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestGoogleProviderTranslate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		if r.URL.Query().Get("tl") != "zh-CN" {
			t.Fatalf("unexpected tl=%q", r.URL.Query().Get("tl"))
		}
		q := r.FormValue("q")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]any{
			[]any{
				[]any{"第一句。", q, nil, nil, 1},
				[]any{"第二句。", "", nil, nil, 1},
			},
			nil,
			"en",
		})
	}))
	defer srv.Close()

	p := NewGoogleProvider(srv.Client(), srv.URL)
	got, err := p.TranslateBatchToZh(context.Background(), []string{"First sentence. Second sentence."})
	if err != nil {
		t.Fatalf("TranslateBatchToZh failed: %v", err)
	}
	if len(got) != 1 || got[0] != "第一句。第二句。" {
		t.Fatalf("unexpected result: %#v", got)
	}
}

func TestEdgeProviderAuthAndBatch(t *testing.T) {
	var authCalls atomic.Int32
	authSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authCalls.Add(1)
		_, _ = w.Write([]byte("fake.jwt.token"))
	}))
	defer authSrv.Close()

	transSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fake.jwt.token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req []edgeTextReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode req: %v", err)
		}
		resp := make([]edgeTextResp, len(req))
		for i, item := range req {
			resp[i].Translations = []struct {
				Text string `json:"text"`
				To   string `json:"to"`
			}{{Text: "译:" + item.Text, To: "zh-Hans"}}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer transSrv.Close()

	p := NewEdgeProvider(authSrv.Client(), authSrv.URL, transSrv.URL)
	got, err := p.TranslateBatchToZh(context.Background(), []string{"Hello", "World"})
	if err != nil {
		t.Fatalf("TranslateBatchToZh failed: %v", err)
	}
	if len(got) != 2 || got[0] != "译:Hello" || got[1] != "译:World" {
		t.Fatalf("unexpected result: %#v", got)
	}
	// 第二次调用应命中缓存的 token
	_, err = p.TranslateBatchToZh(context.Background(), []string{"Again"})
	if err != nil {
		t.Fatalf("second TranslateBatchToZh failed: %v", err)
	}
	if authCalls.Load() != 1 {
		t.Fatalf("expected 1 auth call due to token cache, got %d", authCalls.Load())
	}
}

func TestChainTranslatorFallbackAndCache(t *testing.T) {
	failingGoogle := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer failingGoogle.Close()

	var edgeCalls atomic.Int32
	authSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("edge-token"))
	}))
	defer authSrv.Close()
	edgeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		edgeCalls.Add(1)
		var req []edgeTextReq
		_ = json.NewDecoder(r.Body).Decode(&req)
		resp := make([]edgeTextResp, len(req))
		for i, item := range req {
			resp[i].Translations = []struct {
				Text string `json:"text"`
				To   string `json:"to"`
			}{{Text: "中文:" + item.Text, To: "zh-Hans"}}
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer edgeSrv.Close()

	chain := NewChainTranslator(
		NewGoogleProvider(failingGoogle.Client(), failingGoogle.URL),
		NewEdgeProvider(edgeSrv.Client(), authSrv.URL, edgeSrv.URL),
	)

	inputs := []string{"Stainless Steel Bottle", "不锈钢保温杯", "Stainless Steel Bottle"}
	res, err := chain.TranslateBatchToZh(context.Background(), inputs)
	if err != nil {
		t.Fatalf("ChainTranslator failed: %v", err)
	}
	if res[0].Text != "中文:Stainless Steel Bottle" || res[0].Provider != "edge" {
		t.Fatalf("unexpected res[0]: %#v", res[0])
	}
	if res[1].Text != "" {
		t.Fatalf("chinese input should be skipped, got %#v", res[1])
	}
	if res[2].Text != "中文:Stainless Steel Bottle" {
		t.Fatalf("duplicate input should share translation, got %#v", res[2])
	}
	if edgeCalls.Load() != 1 {
		t.Fatalf("expected 1 edge call, got %d", edgeCalls.Load())
	}

	// 再次翻译相同文本应直接命中缓存，不再请求上游
	res2, err := chain.TranslateToZh(context.Background(), "Stainless Steel Bottle")
	if err != nil {
		t.Fatalf("cached TranslateToZh failed: %v", err)
	}
	if res2.Text != "中文:Stainless Steel Bottle" || edgeCalls.Load() != 1 {
		t.Fatalf("expected cache hit with 1 edge call, got %#v calls=%d", res2, edgeCalls.Load())
	}
}
