// Run after npm run build. Set PLAYWRIGHT_MODULE / CHROME_EXECUTABLE when
// Playwright or Chrome is supplied by the host instead of a local install.
import {createRequire} from 'node:module';
import {readFile} from 'node:fs/promises';
import assert from 'node:assert/strict';
import {readAmazonReviewPage} from '../src/adapters/amazon/reviews.ts';
const require=createRequire(import.meta.url);
const {chromium}=require(process.env.PLAYWRIGHT_MODULE||'playwright');
const browser=await chromium.launch({headless:true,...(process.env.CHROME_EXECUTABLE?{executablePath:process.env.CHROME_EXECUTABLE}:{channel:'chrome'})});
const page=await browser.newPage();
const asin='B0GWSJ4KQ6';
const review=(id,title,body)=>`<li id="${id}" data-hook="review"><div id="customer_review-${id}"><span class="a-profile-name">Buyer</span><a data-hook="review-title" href="/gp/customer-reviews/${id}"><i data-hook="review-star-rating"><span class="a-icon-alt">4.0 out of 5 stars</span></i><span class="a-letter-space"></span><span>${title}</span></a><span data-hook="review-date">Reviewed in the United States on November 2, 2026</span><a data-hook="format-strip">Color: Grey</a><span data-hook="avp-badge">Verified Purchase</span><span data-hook="review-body">${body}</span><span data-hook="helpful-vote-statement">One person found this helpful</span><script type="application/json">{"notContent":true}</script><img onerror="window.compromised=true" src="/missing"></div></li>`;
const fixture=`<!doctype html><meta charset="utf-8"><header>PRIVATE ACCOUNT HEADER</header><form><input name="secret" value="not-for-export"></form><ul id="cm_cr-review_list">${review('RONE','Good towels','First paragraph.<br><br>Second paragraph.')}${review('RTWO','Value &amp; quality','Second review body.')}${review('RTWO','Duplicate','Duplicate body.')}</ul><p>We limit review access when we detect unusual activity on an account. Restore the full reviews experience.</p>`;
const content=await readFile(new URL('../dist/content/amazon-reviews.js',import.meta.url),'utf8');
let pushed;
try{
  await page.route('https://www.amazon.com/product-reviews/**',route=>route.fulfill({contentType:'text/html',body:fixture}));
  await page.goto(`https://www.amazon.com/product-reviews/${asin}?pageNumber=1`);
  const captured=await page.evaluate(readAmazonReviewPage);
  assert.equal(captured.asin,asin);assert.equal(captured.reviews.length,2);
  assert.equal(captured.reviews[0].title,'Good towels');
  assert.match(captured.reviews[0].body,/First paragraph\./);
  assert.equal(captured.hasNextPage,false);assert.match(captured.warnings.join(' '),/访问受限/);
  assert.equal(captured.pageHtml.includes('PRIVATE ACCOUNT HEADER'),false);
  assert.equal(captured.pageHtml.includes('not-for-export'),false);
  assert.equal(captured.pageHtml.includes('<script'),false);
  assert.equal(captured.pageHtml.includes('onerror='),false);
  assert.equal((captured.pageHtml.match(/data-hook="review"/g)||[]).length,2);
  console.log('PASS current Amazon LI markup: fields, review-ID dedup, access warning, account exclusion and sanitization');
  await page.evaluate(()=>{window.pushes=[];window.chrome={runtime:{sendMessage:async m=>{window.pushes.push(m);return {ok:true};}}};});
  await page.addScriptTag({content});
  await page.getByRole('dialog').waitFor();
  assert.equal(await page.getByRole('checkbox').count(),2);
  await page.getByRole('checkbox',{name:'选择评论 RTWO',exact:true}).uncheck();
  await page.getByRole('button',{name:'继续到 Seller Ops 导入预览'}).click();
  pushed=await page.evaluate(()=>window.pushes[0]);
  assert.equal(pushed.type,'SELLEROPS_AMAZON_REVIEWS_PUSH');
  assert.equal(pushed.payload.type,'amazon_reviews');assert.equal(pushed.payload.reviewCount,1);
  assert.ok(pushed.payload.pageHtml.includes('RONE'));assert.ok(!pushed.payload.pageHtml.includes('RTWO'));
  await page.addScriptTag({content});
  assert.equal(await page.getByRole('dialog').count(),1);
  await page.getByRole('button',{name:'取消',exact:true}).click();
  assert.equal(await page.getByRole('dialog').count(),0);
  assert.equal(await page.evaluate(()=>window.pushes.length),1);
  console.log('PASS selection -> review-only push, idempotent preview, cancel without extra push');

  let listener;const store={};const tabs=[];
  globalThis.chrome={runtime:{id:'test-extension',onInstalled:{addListener(){}},onStartup:{addListener(){}},onMessage:{addListener(fn){listener=fn;}},getManifest:()=>({version:'0.1.11'})},storage:{session:{get:async key=>({[key]:store[key]}),set:async value=>Object.assign(store,value)},sync:{get:async()=>({sellerops_extension_settings_v1:{allowedOrigins:['https://sellerops.example.test'],primaryAppOrigin:'https://sellerops.example.test'}})}},tabs:{create:async tab=>{tabs.push(tab);return {id:42};}}};
  await import('../dist/background/service-worker.js');
  const send=(message,sender)=>new Promise(resolve=>listener(message,sender,resolve));
  const sender={id:'test-extension',frameId:0,url:`https://www.amazon.com/product-reviews/${asin}`};
  for(const wrong of [{...sender,url:'https://www.amazon.com.evil.test/product-reviews/'+asin},{...sender,frameId:1},{...sender,url:'https://www.amazon.com/product-reviews/'+asin+'EVIL'}])assert.equal((await send(pushed,wrong)).ok,false);
  assert.equal((await send({...pushed,payload:{...pushed.payload,reviewCount:0}},sender)).ok,false);
  assert.equal((await send(pushed,sender)).ok,true);
  assert.equal(tabs.length,1);assert.ok(tabs[0].url.includes('tab=research&ext_push=amz_reviews_'));
  assert.equal(Object.values(store)[0][0].reviewCount,1);
  console.log('PASS background sender / frame / ASIN-path validation, queue and research preview routing');
}finally{await browser.close();}
