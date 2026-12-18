import { waitForTabComplete } from '../amazon/client.js';

export async function captureKeywordTraffic(asin: string, keywords: string[]): Promise<Array<{keyword:string;trafficShareBp:number}>> {
  if ((await chrome.storage.local.get('allowTrafficTab')).allowTrafficTab !== true) return [];
  const tab = await chrome.tabs.create({ url:`https://www.sellersprite.com/v3/keyword-reverse?marketId=1&q=${encodeURIComponent(asin)}`,active:false });
  if (tab.id == null) throw new Error('无法打开浏览占比数据页。');
  try {
    await waitForTabComplete(tab.id, 20_000);
    const result = await chrome.scripting.executeScript({ target:{tabId:tab.id},args:[keywords],func:async (wanted:string[]) => {
      const until = Date.now()+20_000;
      do {
        const tables = Array.from(document.querySelectorAll<HTMLElement>('.el-table'));
        for (const table of tables) {
          const headers=Array.from(table.querySelectorAll('.el-table__header-wrapper th'),c=>(c.textContent||'').replace(/\s/g,''));
          const keywordIndex=headers.findIndex(h=>h.startsWith('关键词'));
          const shareIndex=headers.findIndex(h=>h.includes('流量占比'));
          if(keywordIndex<0||shareIndex<0)continue;
          const output:Array<{keyword:string;trafficShareBp:number}>=[];
          for(const row of Array.from(table.querySelectorAll<HTMLTableRowElement>('.el-table__body-wrapper tbody > tr'))){
            const cells=Array.from(row.cells);
            const keyword=cells[keywordIndex]?.querySelector('[title]')?.getAttribute('title')?.trim();
            if(!keyword||!wanted.some(k=>k.toLowerCase()===keyword.toLowerCase()))continue;
            const share=cells[shareIndex]?.querySelector('.text-black > div')?.textContent?.trim() || '';
            const m=share.match(/^(\d+(?:\.\d+)?)%$/);
            if(m){const bp=Math.round(Number(m[1])*100);if(bp>=0&&bp<=10000)output.push({keyword,trafficShareBp:bp});}
          }
          if(output.length===wanted.length)return output;
          if(output.length && !document.querySelector('.el-loading-mask:not([style*="display: none"])'))return output;
        }
        await new Promise(resolve=>setTimeout(resolve,300));
      }while(Date.now()<until);
      return [];
    }});
    return result[0]?.result || [];
  } finally { await chrome.tabs.remove(tab.id).catch(()=>undefined); }
}
