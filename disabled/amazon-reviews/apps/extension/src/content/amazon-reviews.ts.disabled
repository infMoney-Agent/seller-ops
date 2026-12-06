import {collectAmazonReviews, buildReviewSnapshot, REVIEW_STARS} from '../adapters/amazon/review-collector.js';
import { readAmazonReviewPage } from '../adapters/amazon/reviews.js';
import { sanitizeAmazonHtml } from '../adapters/amazon/html-sanitizer.js';
import type { PendingPushItem } from '../protocol/messages.js';

function showReviewPreview() {
  document.getElementById('sellerops-amazon-reviews-preview')?.shadowRoot?.querySelector('dialog')?.close();
  document.getElementById('sellerops-amazon-reviews-preview')?.remove();
  let captured = readAmazonReviewPage();
  const controller = new AbortController();
  const host = document.createElement('div');
  host.id = 'sellerops-amazon-reviews-preview';
  const root = host.attachShadow({mode:'open'});
  const style = document.createElement('style');
  style.textContent = `:host{font:14px/1.5 system-ui;color:#172033}dialog{color:#172033;background:#fff;border:1px solid #cbd5e1;border-radius:12px;padding:24px;width:min(1000px,94vw);max-height:88dvh;box-sizing:border-box}dialog:modal{overscroll-behavior:contain}dialog::backdrop{background:#0007;overflow:hidden;overscroll-behavior:contain}h2{margin:0 0 8px}p{margin:8px 0}.scroll{overflow:auto;max-height:48dvh;border:1px solid #ddd}table{border-collapse:collapse;width:100%}th,td{padding:8px;border-bottom:1px solid #ddd;text-align:left;vertical-align:top}th{position:sticky;top:0;background:#f1f5f9}.body{white-space:pre-wrap;max-width:540px}.meta{font-size:12px;color:#64748b}button{font:inherit;padding:8px 14px;border:1px solid #cbd5e1;border-radius:6px;background:white;cursor:pointer}button:disabled{opacity:.5;cursor:default}.primary{background:#2563eb;color:white}.actions{display:flex;justify-content:flex-end;gap:10px;margin-top:16px}button:focus-visible,input:focus-visible{outline:3px solid #93b4ff;outline-offset:2px}.warning{background:#fff7ed;color:#9a3412;padding:8px}`;
  const text = <K extends keyof HTMLElementTagNameMap>(tag: K, value: string) => { const el=document.createElement(tag);el.textContent=value;return el; };
  const dialog=document.createElement('dialog');
  const heading=text('h2',`导入亚马逊评论 · ${captured.asin || '未识别商品'}`);heading.id='sellerops-amazon-reviews-title';dialog.setAttribute('aria-labelledby',heading.id);dialog.append(heading);dialog.append(text('p','采集器 0.1.13 · 按实际星级校验，受限结果标记为部分样本。'));
  const status=text('p','');status.setAttribute('role','status');
  dialog.append(text('p',`美国站 · 当前第 ${captured.page} 页 · 已读取 ${captured.reviews.length} 条评论。请选择要送入 Seller Ops 的评论，下一步核对后再确认导入。`));
  for(const warning of captured.warnings){const p=text('p',warning);p.className='warning';dialog.append(p);}
  const controls=document.createElement('fieldset');
  const legend=text('legend','评论采集范围');controls.append(legend);
  const mode=document.createElement('select');mode.setAttribute('aria-label','采集方式');
  for(const [value,label] of [['auto','自动：超过100条按星级采集'],['all','全部星级连续分页（最多10页）'],['stars','按选定星级采集（每星最多10页）']]){const option=text('option',label);option.value=value;mode.append(option);}
  const starChoices=REVIEW_STARS.map((star,index)=>{const label=document.createElement('label');const check=document.createElement('input');check.type='checkbox';check.checked=true;check.value=star;check.setAttribute('aria-label',String(index+1)+'星');label.append(check,document.createTextNode(String(index+1)+'星 '));return {check,label};});
  const starRow=document.createElement('div');starRow.hidden=true;starRow.append(...starChoices.map(c=>c.label));mode.onchange=()=>{starRow.hidden=mode.value!=='stars';};
  const collect=text('button','开始自动采集');collect.type='button';
  const stop=text('button','停止采集');stop.type='button';stop.disabled=true;
  const progress=document.createElement('progress');progress.max=1;progress.value=0;progress.setAttribute('aria-label','评论采集进度');progress.style.width='100%';
  const diagnostics=document.createElement('details');const summary=text('summary','采集诊断（不含登录信息）');const log=text('pre','尚未请求评论接口。');log.style.whiteSpace='pre-wrap';diagnostics.append(summary,log);
  const notices=text('p','可自动分页，按评论 ID 去重；最多采集500条样本。当前页预览也可直接导入。');
  controls.append(mode,starRow,collect,stop,progress);dialog.append(controls,notices,diagnostics);
  let busy=false;
  const choices:Array<{check:HTMLInputElement;id:string}>=[];
  const scroll=document.createElement('div');scroll.className='scroll';
  const table=document.createElement('table');
  const header=table.createTHead().insertRow();
  for(const label of ['选择','星级 / 日期 / 作者','标题与正文']){const th=text('th',label);th.scope='col';header.append(th);}
  const tbody=table.createTBody();
  const renderRows=()=>{tbody.replaceChildren();choices.length=0;for(const review of captured.reviews){
    const row=tbody.insertRow();const check=document.createElement('input');check.type='checkbox';check.checked=true;check.setAttribute('aria-label',`选择评论 ${review.id}`);row.insertCell().append(check);choices.push({check,id:review.id});
    row.insertCell().textContent=[review.rating,review.date,review.author,review.variant].filter(Boolean).join('\n');
    const content=row.insertCell();content.append(text('strong',review.title));const body=text('p',review.body);body.className='body';content.append(body);
  }
  };renderRows();
  scroll.append(table);dialog.append(scroll,status);
  const actions=document.createElement('div');actions.className='actions';
  const cancel=text('button','取消');cancel.type='button';cancel.autofocus=true;cancel.onclick=()=>{controller.abort();dialog.close();};
  const push=text('button','继续到 Seller Ops 导入预览');push.type='button';push.className='primary';
  const update=()=>{const n=choices.filter(c=>c.check.checked).length;status.textContent=`已选择 ${n} 条，尚未导入。`;push.disabled=busy||!n||!captured.asin||captured.isCaptcha||captured.isLoginPage;};
  tbody.onchange=update;update();
  if(!captured.reviews.length)status.textContent=captured.isLoginPage?'请先登录亚马逊后重新读取。':captured.isCaptcha?'亚马逊要求完成页面验证，请完成后重新读取。':'当前页没有可读取的评论，请等待评论加载后重试。';
  let run:AbortController|null=null;
  stop.onclick=()=>run?.abort();
  collect.onclick=async()=>{
    if(busy)return;
    const selected=starChoices.filter(c=>c.check.checked).map(c=>c.check.value as typeof REVIEW_STARS[number]);
    if(mode.value==='stars'&&!selected.length){status.textContent='请至少选择一个星级。';return;}
    busy=true;status.setAttribute('aria-live','off');collect.disabled=true;stop.disabled=false;mode.disabled=true;starChoices.forEach(c=>c.check.disabled=true);push.disabled=true;progress.removeAttribute('value');log.textContent='正在请求评论接口…';
    run=new AbortController();const cancelRun=()=>run?.abort();controller.signal.addEventListener('abort',cancelRun,{once:true});
    try{
      const result=await collectAmazonReviews(captured.asin,{stars:mode.value==='stars'?selected:mode.value==='all'?['all_stars']:undefined,signal:run.signal,onProgress:p=>{status.textContent=p.message+' 已取得 '+p.count+' 条；请求 '+p.requests+' 次。';}});
      if(!host.isConnected)return;
      log.textContent=result.diagnostics.join('\n')||'未完成接口请求。';
      if(result.reviews.length || mode.value==='stars'){
        const rows=[...result.reviews];let snapshot=buildReviewSnapshot(rows);
        while(new TextEncoder().encode(snapshot).byteLength>1_750_000&&rows.length){rows.pop();snapshot=buildReviewSnapshot(rows);}
        if(rows.length!==result.reviews.length)result.warnings.push('评论文本达到导入容量上限，已保留完整评论，超出部分未加入。');
        captured={...captured,page:1,reviews:rows,pageHtml:snapshot,warnings:[
          '自动采集合并 '+result.pages+' 个接口页，'+rows.length+' 条去重评论；页面显示的第1页是导入批次标记。',
          '评论可能跨颜色、尺寸等变体；采集范围不代表全部商品评论。',...result.warnings].slice(0,10)};
        renderRows();
      }
      notices.textContent=(result.reviews.length?captured.warnings:result.warnings).join(' ');
      status.setAttribute('aria-live','polite');
      status.textContent=(result.cancelled?'已停止采集':result.complete?'本次采集结束':'仅取得部分样本，未验证采全')+'：符合范围的去重评论 '+result.reviews.length+' 条，完成 '+result.pages+' 个接口页。'+(!result.reviews.length?(mode.value==='stars'?' 未提供符合所选星级的评论，已清空预览，避免误导入。':' 已保留原来的当前页评论，可单独导入。'):' 请核对后继续导入预览。');
    }catch(error){status.textContent=error instanceof Error?error.message:'采集失败';}
    finally{controller.signal.removeEventListener('abort',cancelRun);status.setAttribute('aria-live','polite');busy=false;collect.disabled=false;stop.disabled=true;mode.disabled=false;starChoices.forEach(c=>c.check.disabled=false);progress.value=1;const message=status.textContent;update();status.textContent=message;}
  };
  push.onclick=async()=>{
    push.disabled=true;
    try{
      if(readAmazonReviewPage().asin!==captured.asin)throw new Error('页面商品已变化，请重新读取评论。');
      const selected=new Set(choices.filter(c=>c.check.checked).map(c=>c.id));
      const doc=new DOMParser().parseFromString(captured.pageHtml,'text/html');
      doc.querySelectorAll('[data-hook="review"]').forEach(el=>{if(!selected.has(el.id))el.remove();});
      const item:PendingPushItem={id:`amz_reviews_${crypto.randomUUID()}`,type:'amazon_reviews',createdAt:new Date().toISOString(),marketplace:'US',asin:captured.asin,page:captured.page,pageHtml:sanitizeAmazonHtml(doc.body.innerHTML),pageUrl:captured.pageUrl,reviewCount:selected.size,warnings:captured.warnings};
      const response=await chrome.runtime.sendMessage({type:'SELLEROPS_AMAZON_REVIEWS_PUSH',payload:item});
      if(!response?.ok)throw new Error(response?.error?.message||'未能打开 Seller Ops 导入预览。');
      status.textContent='已送入 Seller Ops 导入预览，请在工作台核对并确认导入。';push.textContent='已打开导入预览';
    }catch(err){status.textContent=err instanceof Error?err.message:'推送失败';push.disabled=false;}
  };
  actions.append(cancel,push);dialog.append(actions);root.append(style,dialog);document.documentElement.append(host);dialog.addEventListener('close',()=>{controller.abort();host.remove();},{once:true});dialog.showModal();
}
showReviewPreview();
