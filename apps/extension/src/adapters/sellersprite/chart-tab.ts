import type { ChartCell } from './chart-monthly.js';

// Self-contained: Chrome serializes this function into the tab's isolated world.
export async function captureMonthlyChartInPage(targetAsin: string, timeoutMs = 30_000): Promise<{
  isLoginPage: boolean;
  headers: string[];
  metrics: ChartCell[][];
  fallbackHeaders: string[];
  fallbackRows: string[][];
  tabDiag: string[];
}> {
  const tabDiag = [`loaded url=${location.href} title=${document.title}`];
  const visible = (el: Element) => el.isConnected && el.getClientRects().length > 0 &&
    getComputedStyle(el).visibility !== 'hidden' && getComputedStyle(el).display !== 'none';
  const click = (el: Element, source: string) => {
    // The vendor binds openCharts to the inner icon span, not the enclosing anchor.
    const control = el as HTMLElement;
    tabDiag.push(`click(${source}): ${control.outerHTML.replace(/\s+/g, ' ').slice(0, 180)}`);
    // dispatchEvent followed by click() invokes Vue's handler twice and can close
    // the drawer immediately. Use exactly one event for each action.
    if (typeof control.click === 'function') control.click();
    else control.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, view: window }));
  };
  const result = (isLoginPage = false, headers: string[] = [], metrics: ChartCell[][] = []) =>
    ({ isLoginPage, headers, metrics, fallbackHeaders: [], fallbackRows: [], tabDiag });
  let chartClicked = false;
  let salesTabClicked = false;
  let sawMatchingPane = false;
  const startedAt = Date.now();
  while (Date.now() - startedAt < timeoutMs) {
    if (location.pathname.includes('/user/login') || document.querySelector('input[type="password"]') ||
        (document.body?.innerText || '').slice(0, 2000).includes('扫码登录')) {
      tabDiag.push('detected login page');
      return result(true);
    }

    const matchingPanes = Array.from(document.querySelectorAll<HTMLElement>('#pane-sell, #pane-amzunit'))
      .filter((pane) => visible(pane) && Array.from(pane.querySelectorAll('.product-info a[href*="/dp/"]'))
        .some((link) => link.getAttribute('href')?.match(/\/dp\/([A-Z0-9]{10})(?:[/?#]|$)/i)?.[1]?.toUpperCase() === targetAsin));
    const pane = matchingPanes.find((p) => p.id === 'pane-sell');
    if (matchingPanes.length) sawMatchingPane = true;
    if (pane) {
      const table = pane.querySelector('.el-table');
      const header = table?.querySelector('.el-table__header-wrapper thead tr');
      const bodyRows = table?.querySelectorAll<HTMLTableRowElement>('.el-table__body-wrapper tbody > tr');
      const headers = Array.from(header?.querySelectorAll('th') || [], (th) => th.textContent || '');
      const metrics = Array.from(bodyRows || [], (row) => Array.from(row.cells, (cell) => ({
        text: cell.textContent || '',
        warning: Boolean(cell.querySelector('[class*="warning"], [class*="warn"], [class*="exclamation"]'))
      })));
      const monthCount = headers.filter((h) => /^\d{4}-(0[1-9]|1[0-2])$/.test(h.trim())).length;
      const complete = ['月销量', '月销售额', '平均单价'].every((label) =>
        metrics.some((row) => row[0]?.text.replace(/\s/g, '') === label && row.length === monthCount + 1));
      if (monthCount && complete) {
        const country = pane.querySelector('.product-info use');
        if ((country?.getAttribute('xlink:href') || country?.getAttribute('href')) !== '#icon-us') {
          tabDiag.push('chart marketplace mismatch: expected US');
          return result();
        }
        tabDiag.push(`pane table ready asin=${targetAsin} months=${monthCount}`);
        return result(false, headers, metrics);
      }
      // Opening succeeded. Wait for the request/render; never toggle the opener again.
    } else if (matchingPanes.length && !salesTabClicked) {
      const salesTab = document.querySelector('#tab-sell');
      if (salesTab && visible(salesTab)) {
        salesTabClicked = true;
        click(salesTab, 'salesTab');
      }
    } else if (!chartClicked && !sawMatchingPane) {
      // Scope fixed columns to the same table; other tables and expanded category
      // rows must never supply a positional fallback action.
      const rows = Array.from(document.querySelectorAll<HTMLTableRowElement>('.el-table__body-wrapper tbody > tr'));
      for (const row of rows) {
        if (!(row.textContent || '').toUpperCase().includes(targetAsin)) continue;
        const table = row.closest('.el-table');
        const siblings = Array.from(table?.querySelectorAll('.el-table__body-wrapper tbody > tr') || []);
        const index = siblings.indexOf(row);
        const fixedRow = table?.querySelectorAll('.el-table__fixed-right tbody > tr')[index];
        const candidates = [fixedRow, row].filter(Boolean) as Element[];
        let target: Element | undefined;
        for (const candidate of candidates) {
          target = Array.from(candidate.querySelectorAll('.icon-historical-trend')).find(visible);
          if (!target) target = Array.from(candidate.querySelectorAll('a, button, [role="button"]')).find((control) => {
            if (!visible(control)) return false;
            const described = (control.getAttribute('aria-describedby') || '').split(/\s+/)
              .map((id) => document.getElementById(id)?.textContent || '').join(' ');
            const label = [control.getAttribute('title'), control.getAttribute('aria-label'), control.textContent, described].join(' ');
            return /查看图表|销量趋势|趋势图|view chart|sales trend/i.test(label);
          });
          if (target) break;
        }
        if (target) {
          chartClicked = true;
          click(target, 'chart');
          break;
        }
      }
    }
    await new Promise((resolve) => setTimeout(resolve, 250));
  }
  tabDiag.push(`timeout ${timeoutMs}ms: chartClicked=${chartClicked} matchingPane=${sawMatchingPane}`);
  return result();
}
