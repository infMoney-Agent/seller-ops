package ecom

import (
	"context"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func checkBrowserGuidance(t *testing.T, ctx context.Context, base string) {
	t.Helper()
	step := 0
	run := func(actions ...chromedp.Action) {
		step++
		t.Helper()
		if err := chromedp.Run(ctx, actions...); err != nil {
			var body string
			chromedp.Run(ctx, chromedp.Evaluate("JSON.stringify([...document.querySelectorAll(\"form input[name]\")].map(x=>[x.name,x.value]))+document.body.innerText", &body))
			t.Fatalf("Guidance step %d: %v; page: %s", step, err, body)
		}
	}
	fill := func(name, value string) {
		t.Helper()
		selector := "form[aria-label='利润测算方案'] input[name='" + name + "']"
		run(chromedp.Focus(selector, chromedp.ByQuery), chromedp.KeyEvent("a", chromedp.KeyModifiers(input.ModifierCtrl)), chromedp.KeyEvent(kb.Backspace), chromedp.SendKeys(selector, value, chromedp.ByQuery))
	}
	run(
		chromedp.KeyEvent(kb.Escape),
		chromedp.KeyEvent(kb.Escape),
		chromedp.Poll("document.querySelectorAll('[data-slot=dialog-content][data-open]').length===0", nil),
		chromedp.Evaluate("(()=>{const popup=document.querySelector('[data-slot=popover-content]');if(popup)[...popup.querySelectorAll('button')].find(b=>b.textContent.trim()==='关闭').click();const area=document.querySelector('[data-screening-table]');if(area.tabIndex!==0||area.getAttribute('role')!=='region'||!area.getAttribute('aria-label')||!area.querySelector('caption'))throw Error('Named keyboard table region missing');const row=[...document.querySelectorAll('tbody tr')].find(r=>r.textContent.includes('BROWSER001'));[...row.querySelectorAll('button')].find(b=>b.textContent.trim()==='测算').click()})()", nil),
		chromedp.WaitVisible("[data-profit-table-panel]", chromedp.ByQuery),
		chromedp.Poll("[...document.querySelectorAll('tr[data-profit-row]')].some(r=>r.textContent.includes('BROWSER001')&&[...r.querySelectorAll('button')].some(b=>b.textContent.trim()==='参数 / 历史'&&!b.disabled))", nil),
		chromedp.Evaluate("(()=>{const row=[...document.querySelectorAll('tr[data-profit-row]')].find(r=>r.textContent.includes('BROWSER001'));[...row.querySelectorAll('button')].find(b=>b.textContent.trim()==='参数 / 历史').click()})()", nil),
		chromedp.WaitVisible("form[aria-label='利润测算方案']", chromedp.ByQuery),
	)
	// 浏览器夹具直连 Web BFF；gzip 由公网网关负责，压缩协商与响应头保留在网关测试中验证。
	run(chromedp.Poll("(async()=>{const r=await fetch('/api/ecom/screening/products?show_merged=false&page=1');if(!r.ok||!r.headers.get('server-timing')?.includes('auth;dur='))throw Error('Product list or server timing missing');const data=await r.json();return data.items.length>0})()", nil))
	fill("sale_price_usd", "19.99")
	fill("fx_cny_per_usd", "0")
	run(chromedp.Evaluate("window.__profitRequests=performance.getEntriesByType('resource').filter(x=>x.name.includes('/profit/calculate')).length;document.querySelector('button[value=compare]').click()", nil),
		chromedp.Poll("document.activeElement?.name==='fx_cny_per_usd' && document.activeElement.getAttribute('aria-invalid')==='true'", nil),
		chromedp.Evaluate("if(performance.getEntriesByType('resource').filter(x=>x.name.includes('/profit/calculate')).length!==window.__profitRequests)throw Error('Invalid FX reached API')", nil))
	for name, value := range map[string]string{"fx_cny_per_usd": "7.20", "discount_usd": "0", "purchase_cny": "18", "packaging_cny": "2", "freight_cny": "8", "other_landed_cny": "0", "commission_rate": "0.15", "fba_fee_usd": "4", "storage_usd": "0.10", "ad_rate": "0.10", "return_rate": "0.03", "loss_per_return_usd": "12", "other_usd": "0", "monthly_units": "100"} {
		fill(name, value)
	}
	run(chromedp.Evaluate("[...document.querySelectorAll('button')].find(b=>b.textContent.trim()==='复制为新方案').click()", nil), chromedp.Poll("document.querySelector('form input[name=name]').value==='方案2'", nil))
	fill("commission_rate", "1.5")
	run(chromedp.Evaluate("[...document.querySelectorAll('form button')].find(b=>b.textContent.trim()==='基准').click()", nil),
		chromedp.Poll("document.querySelector('form input[name=name]').value==='基准'", nil),
		chromedp.Evaluate("document.querySelector('button[value=compare]').click()", nil),
		chromedp.Poll("document.querySelector('form input[name=name]').value==='方案2' && document.activeElement?.name==='commission_rate' && document.activeElement.value==='1.5' && document.activeElement.getAttribute('aria-invalid')==='true'", nil))
	fill("commission_rate", "0.15")
	run(chromedp.Click("button[value=compare]", chromedp.ByQuery),
		chromedp.Poll("[...document.querySelectorAll('form tbody tr')].filter(row=>row.textContent.includes('6.64')).length===2 && !document.querySelector('form fieldset').disabled", nil),
		chromedp.Evaluate("[...document.querySelectorAll('button')].find(b=>b.textContent.trim()==='商品库').click()", nil),
		chromedp.Evaluate("[...document.querySelectorAll('button')].find(b=>b.textContent.trim()==='导入商品').click()", nil),
		chromedp.Poll("!!document.querySelector('dialog[open]')", nil),
		chromedp.Evaluate("document.querySelector('[aria-label=\"导入记录，可横向滚动\"]').closest('details').open=true", nil),
		chromedp.Poll("[...document.querySelectorAll('button')].some(b=>b.textContent.trim()==='查看')", nil),
		chromedp.Evaluate("[...document.querySelectorAll('button')].find(b=>b.textContent.trim()==='查看').click()", nil),
		chromedp.Poll("document.body.innerText.includes('导入完成，可前往商品库查看')", nil),
		chromedp.Sleep(3*time.Second),
		chromedp.Evaluate("window.__importReads=performance.getEntriesByType('resource').filter(x=>new URL(x.name).pathname.includes('/screening/imports')).length", nil),
		chromedp.Sleep(4500*time.Millisecond),
		chromedp.Evaluate("if(performance.getEntriesByType('resource').filter(x=>new URL(x.name).pathname.includes('/screening/imports')).length!==window.__importReads)throw Error('Completed imports still polling')", nil),
	)
	// These mocks are installed only in the isolated browser fixture, never application code.
	script := `(()=>{
 const original=window.fetch.bind(window);
 window.fetch=async(input,init)=>{
  const url=new URL(typeof input==='string'?input:input.url,location.href);
  if(url.pathname==='/api/ecom/screening/products' && url.searchParams.get('q')==='slow-list')await new Promise(resolve=>setTimeout(resolve,650));
  if(url.pathname==='/api/ecom/screening/products' && url.searchParams.get('q')==='prefetch'){
    const page=Number(url.searchParams.get('page')||1);window.__pageReads=window.__pageReads||[];window.__pageReads.push(page);
    const response=await original('/api/ecom/screening/products?show_merged=false&page=1');const data=await response.json();data.total=100;data.page=page;data.items=data.items.map(item=>({...item,title:'prefetch-page-'+page,title_zh:'prefetch-page-'+page}));return Response.json(data);
  }
  return original(input,init);
 };
})()`
	run(chromedp.ActionFunc(func(ctx context.Context) error {
		_, err := page.AddScriptToEvaluateOnNewDocument(script).Do(ctx)
		return err
	}),
	)
	for _, module := range []struct{ path, title string }{
		{"monitor", "竞品监控"},
		{"listing", "商品页面生成"},
		{"ads", "广告优化"},
	} {
		run(chromedp.Navigate(base+"/dashboard/ecom/"+module.path),
			chromedp.WaitVisible(`section a[href="/dashboard/ecom/research"]`, chromedp.ByQuery),
			chromedp.Poll(`[...document.querySelectorAll('section')].some(s =>
				s.innerText.includes('「`+module.title+`」') && s.innerText.includes('功能建设中') &&
				s.querySelector('a[href="/dashboard/ecom/research"]')?.innerText.includes('前往选品研究') &&
				s.querySelector('a[href="/dashboard/users"]')?.innerText.includes('团队管理'))`, nil),
		)
	}
	run(
		chromedp.EmulateViewport(390, 844),
		chromedp.Navigate(base+"/dashboard/ecom/research"),
		chromedp.WaitVisible("[data-screening-table]", chromedp.ByQuery),
		chromedp.Focus("[data-screening-table]", chromedp.ByQuery), chromedp.KeyEvent(kb.ArrowRight),
		chromedp.Poll("document.querySelector('[data-screening-table]').scrollLeft>0", nil),
	)

	run(chromedp.Focus("input[placeholder='搜索 ASIN 或商品标题']", chromedp.ByQuery), chromedp.ActionFunc(func(ctx context.Context) error { return input.InsertText("slow-list").Do(ctx) }),
		chromedp.Poll("!!document.querySelector('[data-screening-table][aria-busy=true]') && document.querySelector('[data-screening-table] tbody').inert && document.querySelector('[data-screening-table]').textContent.includes('BROWSER001')", nil),
		chromedp.Poll("document.body.innerText.includes('没有符合筛选条件的商品') && !document.querySelector('[data-screening-table]').closest('fieldset').disabled", nil),
		chromedp.Focus("input[placeholder='搜索 ASIN 或商品标题']", chromedp.ByQuery), chromedp.KeyEvent("a", chromedp.KeyModifiers(input.ModifierCtrl)), chromedp.KeyEvent(kb.Backspace),
		chromedp.ActionFunc(func(ctx context.Context) error { return input.InsertText("prefetch").Do(ctx) }),
		chromedp.Poll("window.__pageReads?.includes(2) && document.body.innerText.includes('prefetch-page-1')", nil),
		chromedp.Sleep(150*time.Millisecond),
		chromedp.Evaluate("[...document.querySelectorAll('button')].find(b=>b.textContent.trim()==='下一页').click()", nil),
		chromedp.Poll("document.body.innerText.includes('prefetch-page-2') && window.__pageReads.filter(page=>page===2).length===1", nil))
	var shot []byte
	run(chromedp.FullScreenshot(&shot, 80))
	dir := env("SCREENING_QA_DIR", os.TempDir()+"/screening-go-qa")
	if err := os.WriteFile(filepath.Join(dir, "guidance-mobile.png"), shot, 0640); err != nil {
		t.Fatal(err)
	}
	t.Log("Guidance browser checks passed: profit validation/focus, completed polling, monitor keyboard/order, labels, clipboard denial/success, keyboard table scroll")
}
