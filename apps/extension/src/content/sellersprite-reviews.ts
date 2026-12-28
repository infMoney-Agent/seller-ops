import {fetchSellerSpriteReviews} from '../adapters/sellersprite/reviews.js';
import type {PendingPushItem} from '../protocol/messages.js';

// A normal user-facing entry also allows testing the exact collector in the
// authenticated SellerSprite origin, without DevTools or exporting credentials.
export function mountRawReviewImport() {
  if (location.origin !== 'https://www.sellersprite.com' || !/^\/v3\/review-analysis(?:\/|$)/.test(location.pathname) || document.getElementById('sellerops-raw-reviews')) return;
  const launcher=document.createElement('button');launcher.id='sellerops-raw-reviews';launcher.type='button';launcher.textContent='Seller Ops 原始评论';
  launcher.style.cssText='position:fixed;bottom:20px;right:20px;z-index:2147483646;background:#2563eb;color:white;padding:12px 18px;border:1px solid white;border-radius:8px;cursor:pointer;font:14px system-ui';
  launcher.onclick=async()=>{
    launcher.disabled=true;
    const host=document.createElement('div');const root=host.attachShadow({mode:'open'});
    const dialog=document.createElement('dialog');dialog.style.cssText='max-width:850px;width:90vw;max-height:85vh;overflow:auto;border:1px solid #aaa;border-radius:12px;padding:24px;color:#172033;background:white';
    const h=document.createElement('h2');h.id='ss-raw-title';h.textContent='卖家精灵原始评论 · 0.1.16';dialog.setAttribute('aria-labelledby',h.id);
    const description=document.createElement('p');description.textContent='只读取已保存的原文，不创建或调用 AI 分析任务。';
    const label=document.createElement('label');label.textContent='商品 ASIN ';const input=document.createElement('input');input.id='ss-raw-asin';label.htmlFor=input.id;
    const asin=(new URL(location.href).searchParams.get('sellerops_raw_reviews_asin')||new URL(location.href).searchParams.get('asin')||document.querySelector('.table-asin .is-asin')?.textContent||document.title).match(/\b[A-Z0-9]{10}\b/i)?.[0]?.toUpperCase()||'';input.value=asin;input.maxLength=10;
    const status=document.createElement('p');status.setAttribute('role','status');status.textContent='点击读取后会自动分页、按原始评论 ID 去重。';
    const progress=document.createElement('progress');progress.max=1;progress.value=0;progress.setAttribute('aria-label','原始评论读取进度');
    const read=document.createElement('button');read.type='button';read.textContent='自动读取原始评论';
    const push=document.createElement('button');push.type='button';push.textContent='送入 Seller Ops 导入预览';push.disabled=true;
    const download=document.createElement('button');download.type='button';download.textContent='下载原始评论 JSON';download.disabled=true;
    const close=document.createElement('button');close.type='button';close.textContent='关闭';close.autofocus=true;close.onclick=()=>dialog.close();
    const details=document.createElement('details');const summary=document.createElement('summary');summary.textContent='分页诊断（不含登录信息）';const log=document.createElement('pre');log.style.whiteSpace='pre-wrap';details.append(summary,log);
    const preview=document.createElement('textarea');preview.readOnly=true;preview.setAttribute('aria-label','原始评论 JSON');preview.style.cssText='box-sizing:border-box;width:100%;height:30vh;font:12px monospace';
    dialog.append(h,description,label,input,read,progress,status,details,preview,download,push,close);root.append(dialog);document.documentElement.append(host);
    let captured:Awaited<ReturnType<typeof fetchSellerSpriteReviews>>|null=null;
    let exported='';let busy=false;
    dialog.addEventListener('cancel',event=>{if(busy)event.preventDefault();});
    dialog.addEventListener('close',()=>{host.remove();launcher.disabled=false;},{once:true});
    read.onclick=async()=>{
      if(busy)return;busy=true;captured=null;exported='';preview.value='';push.disabled=true;download.disabled=true;read.disabled=true;input.disabled=true;close.disabled=true;progress.removeAttribute('value');
      status.textContent='正在从原始评论接口读取并自动分页…';log.textContent='';
      try{
        captured=await fetchSellerSpriteReviews(input.value.trim().toUpperCase(),'US',1);
        log.textContent=captured.diagnostics?.join('\n')||'';
        // Snapshot data is inert and only includes allowlisted review fields.
        const htmlBatches=captured.pageHtmlBatches?.length?captured.pageHtmlBatches:[captured.pageHtml];
        const reviews=htmlBatches.flatMap(html=>{
          const doc=new DOMParser().parseFromString(html,'text/html');
          return Array.from(doc.querySelectorAll('[data-hook="review"]')).map(row=>{
            const text=(s:string)=>row.querySelector(s)?.textContent||'';
            return {id:row.id,title:text('[data-hook="review-title"]'),body:text('[data-hook="review-body"]'),rating:text('.a-icon-alt'),date:text('[data-hook="review-date"]'),author:text('.a-profile-name'),variant:text('[data-hook="format-strip"]'),variantAsin:row.querySelector('[data-hook="format-strip"]')?.getAttribute('href')?.match(/\/([A-Z0-9]{10})$/)?.[1]||'',verified:!!row.querySelector('[data-hook="avp-badge"]'),helpful:text('[data-hook="helpful-vote-statement"]')};
          });
        });
        exported=JSON.stringify({source:'sellersprite_saved_raw_reviews',asin:captured.asin,marketplace:'US',capturedAt:captured.capturedAt,total:captured.totalCount,pages:captured.collectedPages,uniqueReviews:reviews.length,reviews},null,2);
        const batchNote=htmlBatches.length>1?`（已分 ${htmlBatches.length} 批导入）`:'';
        preview.value=exported;status.textContent=`原始评论读取完成：接口记录 ${captured.totalCount} 条，自动读取 ${captured.collectedPages} 页，去重后 ${captured.reviewCount} 条${batchNote}。未调用 AI 分析。`;
        push.disabled=false;download.disabled=false;
      }catch(error){status.textContent=error instanceof Error?error.message:'原始评论读取失败';}
      finally{busy=false;read.disabled=false;input.disabled=false;close.disabled=false;progress.value=1;}
    };
    download.onclick=()=>{if(!captured||!exported)return;const url=URL.createObjectURL(new Blob([exported],{type:'application/json'}));const a=document.createElement('a');a.href=url;a.download=captured.asin+'-sellersprite-raw-reviews.json';a.click();setTimeout(()=>URL.revokeObjectURL(url),1000);};
    push.onclick=async()=>{
      if(!captured)return;push.disabled=true;
      const htmlBatches=captured.pageHtmlBatches?.length?captured.pageHtmlBatches:[captured.pageHtml];
      const item:PendingPushItem={id:'ss_reviews_'+crypto.randomUUID(),type:'sellersprite_reviews',marketplace:'US',asin:captured.asin,createdAt:captured.capturedAt,page:1,...(htmlBatches.length>1?{pageHtmlBatches:htmlBatches}:{pageHtml:htmlBatches[0]}),pageUrl:captured.pageUrl,reviewCount:captured.reviewCount,warnings:captured.warnings};
      try{const res=await chrome.runtime.sendMessage({type:'SELLEROPS_POPUP_PUSH',payload:item});if(!res?.ok)throw Error('打开导入预览失败。');status.textContent='已打开 Seller Ops 导入预览，请核对原始评论。';}catch(e){status.textContent=e instanceof Error?e.message:'打开失败';push.disabled=false;}
    };
    dialog.showModal();
    if(new URL(location.href).searchParams.get('sellerops_raw_reviews_auto')==='1')read.click();
  };
  document.documentElement.append(launcher);
  chrome.runtime.onMessage.addListener((message,_sender,respond)=>{
    if(message?.type!=='SELLEROPS_OPEN_RAW_REVIEWS')return false;
    launcher.click();respond({ok:true});return false;
  });
  if(new URL(location.href).searchParams.get('sellerops_raw_reviews_auto')==='1')launcher.click();
}

mountRawReviewImport();
