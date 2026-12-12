package translate

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestBingProviderSessionAndBatch(t *testing.T) {
	var pageCalls atomic.Int32
	pageSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pageCalls.Add(1)
		_, _ = w.Write([]byte(`<html><script>IG:"TESTIG1234",params_AbusePreventionHelper = [1797044055478,"TEST_TOKEN_ABC"];</script><div data-iid="translator.5023"></div></html>`))
	}))
	defer pageSrv.Close()

	transSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("IG") != "TESTIG1234" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		if r.FormValue("token") != "TEST_TOKEN_ABC" || r.FormValue("key") != "1797044055478" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		lines := strings.Split(r.FormValue("text"), "\n")
		out := make([]string, len(lines))
		for i, line := range lines {
			out[i] = "译:" + line
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]bingTranslateResp{
			{
				Translations: []struct {
					Text string `json:"text"`
					To   string `json:"to"`
				}{{Text: strings.Join(out, "\n"), To: "zh-Hans"}},
			},
		})
	}))
	defer transSrv.Close()

	p := NewBingProvider(pageSrv.Client(), pageSrv.URL, transSrv.URL)
	got, err := p.TranslateBatchToZh(context.Background(), []string{"Hello", "World"})
	if err != nil {
		t.Fatalf("TranslateBatchToZh failed: %v", err)
	}
	if len(got) != 2 || got[0] != "译:Hello" || got[1] != "译:World" {
		t.Fatalf("unexpected result: %#v", got)
	}
	// 第二次调用应复用已缓存的会话凭证
	_, err = p.TranslateBatchToZh(context.Background(), []string{"Again"})
	if err != nil {
		t.Fatalf("second TranslateBatchToZh failed: %v", err)
	}
	if pageCalls.Load() != 1 {
		t.Fatalf("expected 1 page session fetch, got %d", pageCalls.Load())
	}
}

func TestYoudaoProviderBatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm: %v", err)
		}
		lines := strings.Split(r.FormValue("inputtext"), "\n")
		var sb strings.Builder
		sb.WriteString(`<ul id="translateResult">`)
		for _, line := range lines {
			sb.WriteString(`<li>有道:` + line + `</li>`)
		}
		sb.WriteString(`</ul>`)
		_, _ = w.Write([]byte(sb.String()))
	}))
	defer srv.Close()

	p := NewYoudaoProvider(srv.Client(), srv.URL)
	got, err := p.TranslateBatchToZh(context.Background(), []string{"Chair", "Table"})
	if err != nil {
		t.Fatalf("YoudaoProvider failed: %v", err)
	}
	if len(got) != 2 || got[0] != "有道:Chair" || got[1] != "有道:Table" {
		t.Fatalf("unexpected result: %#v", got)
	}
}

func TestMyMemoryProviderTranslate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"responseStatus": 200,
			"quotaFinished":  false,
			"responseData":   map[string]any{"translatedText": "MM:" + q},
		})
	}))
	defer srv.Close()

	p := NewMyMemoryProvider(srv.Client(), srv.URL)
	got, err := p.TranslateBatchToZh(context.Background(), []string{"Bottle"})
	if err != nil {
		t.Fatalf("MyMemoryProvider failed: %v", err)
	}
	if len(got) != 1 || got[0] != "MM:Bottle" {
		t.Fatalf("unexpected result: %#v", got)
	}
}

func TestChainTranslatorFallbackCooldownAndCache(t *testing.T) {
	var googleCalls atomic.Int32
	failingGoogle := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		googleCalls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer failingGoogle.Close()

	var youdaoCalls atomic.Int32
	youdaoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		youdaoCalls.Add(1)
		_ = r.ParseForm()
		lines := strings.Split(r.FormValue("inputtext"), "\n")
		var sb strings.Builder
		sb.WriteString(`<ul id="translateResult">`)
		for _, line := range lines {
			sb.WriteString(`<li>中文:` + line + `</li>`)
		}
		sb.WriteString(`</ul>`)
		_, _ = w.Write([]byte(sb.String()))
	}))
	defer youdaoSrv.Close()

	chain := NewChainTranslator(
		NewGoogleProvider(failingGoogle.Client(), failingGoogle.URL),
		NewYoudaoProvider(youdaoSrv.Client(), youdaoSrv.URL),
	)

	inputs := []string{"Stainless Steel Bottle", "不锈钢保温杯", "Stainless Steel Bottle"}
	res, err := chain.TranslateBatchToZh(context.Background(), inputs)
	if err != nil {
		t.Fatalf("ChainTranslator failed: %v", err)
	}
	if res[0].Text != "中文:Stainless Steel Bottle" || res[0].Provider != "youdao" {
		t.Fatalf("unexpected res[0]: %#v", res[0])
	}
	if res[1].Text != "" {
		t.Fatalf("chinese input should be skipped, got %#v", res[1])
	}
	if res[2].Text != "中文:Stainless Steel Bottle" {
		t.Fatalf("duplicate input should share translation, got %#v", res[2])
	}
	if googleCalls.Load() != 1 || youdaoCalls.Load() != 1 {
		t.Fatalf("expected 1 google call and 1 youdao call, got google=%d youdao=%d", googleCalls.Load(), youdaoCalls.Load())
	}

	// 再次翻译相同文本应直接命中缓存
	res2, err := chain.TranslateToZh(context.Background(), "Stainless Steel Bottle")
	if err != nil {
		t.Fatalf("cached TranslateToZh failed: %v", err)
	}
	if res2.Text != "中文:Stainless Steel Bottle" || youdaoCalls.Load() != 1 {
		t.Fatalf("expected cache hit, got %#v calls=%d", res2, youdaoCalls.Load())
	}

	// 翻译新文本时，刚失败的 google 处于冷却期，应直接跳过并走 youdao
	res3, err := chain.TranslateToZh(context.Background(), "Camping Chair")
	if err != nil {
		t.Fatalf("TranslateToZh during cooldown failed: %v", err)
	}
	if res3.Text != "中文:Camping Chair" || googleCalls.Load() != 1 || youdaoCalls.Load() != 2 {
		t.Fatalf("expected google skipped during cooldown, got res=%#v google=%d youdao=%d", res3, googleCalls.Load(), youdaoCalls.Load())
	}
}

func TestBingProviderLineMismatchConcurrentFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`<html>IG:"IG123" data-iid="translator.5028" params_AbusePreventionHelper = [12345,"tok"]</html>`))
			return
		}
		_ = r.ParseForm()
		text := r.FormValue("text")
		// 模拟批量合并请求返回错位行数，触发单条并发兜底
		if strings.Contains(text, "\n") {
			_, _ = w.Write([]byte(`[{"translations":[{"text":"merged into one line","to":"zh-Hans"}]}]`))
			return
		}
		_, _ = w.Write([]byte(`[{"translations":[{"text":"译:` + text + `","to":"zh-Hans"}]}]`))
	}))
	defer srv.Close()

	p := NewBingProvider(srv.Client(), srv.URL, srv.URL)
	got, err := p.TranslateBatchToZh(context.Background(), []string{"Alpha", "Beta", "Gamma", "Delta"})
	if err != nil {
		t.Fatalf("TranslateBatchToZh failed: %v", err)
	}
	want := []string{"译:Alpha", "译:Beta", "译:Gamma", "译:Delta"}
	for i, w := range want {
		if got[i] != w {
			t.Fatalf("index %d: expected %q, got %q", i, w, got[i])
		}
	}
}
