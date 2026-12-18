import './sellersprite-reviews.js';
import { captureBundle, buildBundleFiles, type BundleMonthlyRow } from '../adapters/sellersprite/bundle.js';
import type { PendingPushItem } from '../protocol/messages.js';
import { loadSettings } from '../storage/settings.js';

const HOST_ID = 'sellerops-chart-preview-host';
const BUTTON_ID = 'sellerops-chart-push';
const SCRIPT_ID = 'sellerops-chart-script';

function visible(el: HTMLElement): boolean {
  return el.isConnected && el.getClientRects().length > 0 && getComputedStyle(el).visibility !== 'hidden';
}

function currentPane(): HTMLElement | null {
  return Array.from(document.querySelectorAll<HTMLElement>('#pane-sell, #pane-amzunit, #pane-keyword')).find(visible) || null;
}

function text<K extends keyof HTMLElementTagNameMap>(tag: K, value: string): HTMLElementTagNameMap[K] {
  const el = document.createElement(tag);
  el.textContent = value;
  return el;
}

async function preview(pane: HTMLElement) {
  document.getElementById(HOST_ID)?.remove();
  const host = document.createElement('div');
  host.id = HOST_ID;
  const shadow = host.attachShadow({ mode: 'open' });
  const style = document.createElement('style');
  style.textContent = `
    :host{font:14px/1.5 system-ui,sans-serif;color:#172033}
    dialog{color:#172033;background:#fff;border:1px solid #dce2eb;border-radius:12px;padding:22px;width:min(960px,90vw);max-height:85dvh;box-sizing:border-box;box-shadow:0 20px 70px #0004}
    dialog:modal{overscroll-behavior:contain}dialog::backdrop{background:#0007;overflow:hidden;overscroll-behavior:contain}
    h2{font-size:20px;margin:0 0 8px}p{margin:8px 0}button{font:inherit;cursor:pointer;border:1px solid #cbd5e1;border-radius:6px;padding:8px 14px;background:white;color:#172033}
    button:focus-visible,input:focus-visible{outline:3px solid #93b4ff;outline-offset:2px}button:disabled{opacity:.5;cursor:default}.primary{background:#2563eb;color:white;border-color:#2563eb}
    .actions{display:flex;gap:10px;justify-content:flex-end;margin-top:16px}.scroll{max-height:45dvh;overflow:auto;border:1px solid #dce2eb;margin-top:14px}
    table{border-collapse:collapse;width:100%;font:13px/1.5 system-ui,sans-serif}caption{text-align:left;padding:8px;color:#475569}th,td{border-bottom:1px solid #e5e7eb;padding:8px 12px;text-align:right;white-space:nowrap}th{position:sticky;top:0;background:#f1f5f9}th:first-child,td:first-child{text-align:left}
    .notice{background:#fff7ed;color:#9a3412;padding:10px;border-radius:6px;font-size:13px}.status{min-height:22px;color:#b45309}label{display:inline-flex;align-items:center;gap:6px}input{width:16px;height:16px}
  `;
  const dialog = document.createElement('dialog');
  const title = text('h2', '推送月度数据到 Seller Ops');
  title.id = 'sellerops-chart-title';
  dialog.setAttribute('aria-labelledby', title.id);
  dialog.append(title);
  const status = text('p', '正在读取完整月度数据…');
  status.className = 'status';
  status.setAttribute('role', 'status');
  const actions = document.createElement('div');
  actions.className = 'actions';
  const cancel = text('button', '取消');
  cancel.type = 'button';
  cancel.autofocus = true;
  cancel.onclick = () => dialog.close();
  actions.append(cancel);
  dialog.append(status, actions);
  shadow.append(style, dialog);
  document.documentElement.append(host);
  dialog.addEventListener('close', () => host.remove(), { once: true });
  dialog.showModal();

  try {
    const captured = await captureBundle(pane);
    const settings = await loadSettings();
    const details = text('p', `${captured.asin} · 美国站 / USD · 父体、子体与核心关键词联合预览`);
    dialog.insertBefore(details, status);
    dialog.insertBefore(text('p', captured.title), status);
    dialog.insertBefore(text('p', `已读取 ${captured.rows.length} 个月：${captured.rows[0].statMonth} ～ ${captured.rows.at(-1)!.statMonth}（包含横向滚动区外的月份）`), status);
    const notice = text('p', `目标：${settings.primaryAppOrigin}。本页仅核对并选择数据；下一步在 Seller Ops 预览新增、更新和冲突，由你确认提交后才导入。当月及未来月份默认不选，空白保留为空白。`);
    notice.className = 'notice';
    dialog.insertBefore(notice, status);
    const scroll = document.createElement('div');
    scroll.className = 'scroll';
    scroll.tabIndex = 0;
    scroll.setAttribute('role', 'region');
    scroll.setAttribute('aria-label', '全部月度数据');
    const table = document.createElement('table');
    const caption = text('caption', '请选择要送入导入预览的月份');
    table.append(caption);
    const head = table.createTHead().insertRow();
    const all = document.createElement('input');
    all.type = 'checkbox';
    all.setAttribute('aria-label', '选择全部有数据的月份');
    const firstHead = document.createElement('th');
    firstHead.scope = 'col';
    firstHead.append(all);
    head.append(firstHead);
    for (const label of ['月份', '父体销量', '父体销售额（USD）', '平均单价（USD）', '子体销量', '子体销售额（USD）', '提示']) {
      const th = text('th', label);
      th.scope = 'col';
      head.append(th);
    }
    const body = table.createTBody();
    const now = new Date();
    const currentMonth = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}`;
    const selections: Array<{ check: HTMLInputElement; row: BundleMonthlyRow }> = [];
    for (const row of captured.rows) {
      const tr = body.insertRow();
      const check = document.createElement('input');
      check.type = 'checkbox';
      check.setAttribute('aria-label', `选择 ${row.statMonth}`);
      check.disabled = [row.monthlySales, row.monthlyRevenue, row.avgPrice, row.child?.monthlySales, row.child?.monthlyRevenue].every((v) => v == null);
      check.checked = !check.disabled && row.statMonth < currentMonth;
      tr.insertCell().append(check);
      const warnings = [...row.warnings];
      if (row.statMonth >= currentMonth) warnings.push('当月/未来月份，数据尚未完整');
      if (check.disabled) warnings.push('三项指标均缺失');
      if (row.child?.salesLowerBound || row.child?.revenueLowerBound) warnings.push('子体 + 为下限值，将标记为下限保存');
      for (const val of [row.statMonth, row.monthlySales, row.monthlyRevenue, row.avgPrice, row.child?.monthlySales == null ? null : String(row.child.monthlySales)+(row.child.salesLowerBound ? '+' : ''), row.child?.monthlyRevenue == null ? null : String(row.child.monthlyRevenue)+(row.child.revenueLowerBound ? '+' : ''), warnings.join('；')]) {
        tr.insertCell().textContent = val == null ? '—' : String(val);
      }
      selections.push({ check, row });
    }
    const includeChild = document.createElement('input');
    includeChild.type='checkbox'; includeChild.checked=!captured.childError;
    includeChild.disabled=Boolean(captured.childError);
    const childLabel=text('label',' 包含子体销量与销售额（区间下限独立保存）');childLabel.prepend(includeChild);
    dialog.insertBefore(childLabel,status);
    const includeKeywords=document.createElement('input');includeKeywords.type='checkbox';includeKeywords.checked=captured.keywords.length>0;
    includeKeywords.disabled=!captured.keywordRows.length;
    const keywordLabel=text('label',` 包含 ${captured.keywords.length} 个核心词及 ${captured.keywordRows.length} 条月搜索量历史`);keywordLabel.prepend(includeKeywords);
    dialog.insertBefore(keywordLabel,status);
    if(captured.childError)dialog.insertBefore(text('p',`子体读取失败：${captured.childError}。请取消后重试；本次不会静默写入子体。`),status);
    if(captured.keywordError)dialog.insertBefore(text('p',captured.keywordError),status);
    if(captured.keywords.length){
      const summary=text('p','核心词（月度 ABA 未提供时保留库中原值，周排名暂不导入）：');
      const list=document.createElement('ul');
      for(const keyword of captured.keywords){
        const monthly=captured.keywordRows.filter(r=>r.keyword===keyword.keyword).at(-1);
        list.append(text('li',`${keyword.rankOrder}. ${keyword.keyword} · ${monthly?.statMonth||'—'} 搜索量 ${monthly?.searchVolume??'—'} · 浏览占比 ${keyword.trafficShareBp==null?'未读到（不填零）':(keyword.trafficShareBp/100).toFixed(2)+'%'}`));
      }
      summary.append(list);dialog.insertBefore(summary,status);
    }
    scroll.append(table);
    dialog.insertBefore(scroll, status);
    const next = text('button', '继续到 Seller Ops 导入预览');
    next.type = 'button';
    next.className = 'primary';
    actions.append(next);
    const update = () => {
      const count = selections.filter((s) => s.check.checked).length;
      status.textContent = `已选择 ${count} / ${captured.rows.length} 个月，尚未导入。`;
      next.disabled = count === 0;
      all.checked = selections.every((s) => s.check.checked || s.check.disabled);
      all.indeterminate = count > 0 && !all.checked;
    };
    all.onchange = () => { selections.forEach((s) => { s.check.checked = !s.check.disabled && all.checked; }); update(); };
    selections.forEach((s) => { s.check.onchange = update; });
    update();
    next.onclick = async () => {
      next.disabled = true;
      try {
        const currentAsin=pane.querySelector('.product-info a[href*="amazon.com/dp/"]')?.getAttribute('href')?.match(/\/dp\/([A-Z0-9]{10})/i)?.[1];
        if(!pane.isConnected||currentAsin!==captured.asin)throw new Error('图表商品已变化，请取消后重新预览。');
        const selected=new Set(selections.filter(s=>s.check.checked).map(s=>s.row.statMonth));
        const files=buildBundleFiles(captured,selected,includeChild.checked,includeKeywords.checked);
        const item:PendingPushItem={id:`ss_chart_${crypto.randomUUID()}`,type:'sellersprite_bundle',createdAt:new Date().toISOString(),marketplace:'US',asin:captured.asin,files,coreKeywords:includeKeywords.checked?captured.keywords:[],pageUrl:location.href};
        const response=await chrome.runtime.sendMessage({type:'SELLEROPS_CHART_BUNDLE_PUSH',payload:item});
        if (!response?.ok) throw new Error(response?.error?.message || '未能连接扩展后台，请刷新后重试。');
        status.textContent = '已打开 Seller Ops 导入预览，请核对并点击「确认提交导入」。';
        next.textContent = '已送入导入预览';
      } catch (err) {
        status.textContent = err instanceof Error ? err.message : '推送失败，请重试。';
        next.disabled = false;
      }
    };
  } catch (err) {
    status.textContent = err instanceof Error ? err.message : '无法读取月度表，请重新打开销量趋势。';
  }
}

function mount() {
  const pane = currentPane();
  if (!pane || pane.querySelector('[data-sellerops-chart-push]')) return;
  const exportLink = pane.querySelector<HTMLAnchorElement>('a[href*="export-history-monthly"]');
  const toolbar=pane.querySelector('.info-cont');
  if (!exportLink && !toolbar) return;
  const button = text('button', '推送到 Seller Ops');
  button.type = 'button';
  button.id = `${BUTTON_ID}-${pane.id}`;
  button.dataset.selleropsChartPush='true';
  button.className = 'el-button el-button--primary el-button--mini';
  button.style.marginLeft = '8px';
  button.onclick = () => { void preview(pane); };
  if(exportLink)exportLink.insertAdjacentElement('afterend',button);else toolbar!.append(button);
}

// Automatic chart capture is owned by the background-injected chart-tab driver.
// This content script only mounts the manual preview button.

// Both the manifest and Popup can start this bundle. Register only once per page.
if (!document.getElementById(SCRIPT_ID)) {
  const marker = document.createElement('meta');
  marker.id = SCRIPT_ID;
  document.documentElement.append(marker);
  let scheduled = false;
  const observer = new MutationObserver(() => {
    if (scheduled) return;
    scheduled = true;
    requestAnimationFrame(() => {
      scheduled = false;
      mount();
    });
  });
  observer.observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ['style', 'aria-hidden'] });
  chrome.runtime.onMessage.addListener((message, _sender, respond) => {
    if (message?.type !== 'SELLEROPS_OPEN_CHART_PREVIEW') return false;
    const pane = currentPane();
    if (!pane) { respond({ ok: false, error: { message: '请先打开商品的「查看图表」，并选择「销量趋势」。' } }); return false; }
    void preview(pane);
    respond({ ok: true });
    return false;
  });
  mount();
}
