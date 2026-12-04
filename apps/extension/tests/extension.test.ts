import { parseCoreKeywordHistory, buildBundleFiles } from '../src/adapters/sellersprite/bundle.js';
import { parseChartMonthly } from '../src/adapters/sellersprite/chart-monthly.js';
import assert from 'node:assert/strict';
import test from 'node:test';
import {
  detectAmazonBlockReason,
  extractAsinFromAmazonUrl,
  MAX_SAFE_HTML_BYTES,
  sanitizeAmazonHtml
} from '../src/adapters/amazon/html-sanitizer.js';
import {
  buildKeywordMonthlyCsv,
  buildProductMonthlyCsv,
  escapeCsvCell,
  normalizeStatMonth
} from '../src/adapters/sellersprite/csv-builder.js';
import {
  extractKeywordMonthlyRowsFromJson,
  extractProductMonthlyRowsFromJson,
  mapDomTableToKeywordMonthlyRows,
  mapDomTableToProductMonthlyRows
} from '../src/adapters/sellersprite/client.js';
import {
  isOriginAllowed,
  isSafeExternalLoginUrl,
  normalizeASIN,
  normalizeMarketplace
} from '../src/protocol/validators.js';

test('validators normalize ASIN, marketplace, and origin allowlist', () => {
  assert.equal(normalizeASIN('b0test1234'), 'B0TEST1234');
  assert.equal(normalizeASIN('invalid'), null);
  assert.equal(normalizeMarketplace('us'), 'US');
  assert.equal(normalizeMarketplace('ATVPDKIKX0DER'), 'US');
  assert.equal(normalizeMarketplace('JP'), null);

  assert.equal(
    isOriginAllowed('http://localhost:3000/dashboard/research', ['http://localhost:3000']),
    true
  );
  assert.equal(isOriginAllowed('https://evil.example.com', ['http://localhost:3000']), false);
  assert.equal(isSafeExternalLoginUrl('https://www.amazon.com/ap/signin'), true);
  assert.equal(isSafeExternalLoginUrl('https://www.sellersprite.com/w/user/login'), true);
  assert.equal(isSafeExternalLoginUrl('https://evil.example.com/login'), false);
});

test('amazon html sanitizer strips scripts/styles and preserves product & review markers', () => {
  const raw = `<!doctype html><html><head>
    <link rel="canonical" href="https://www.amazon.com/dp/B0TEST1234" />
    <style>.a { color: red; }</style>
    <script>window.secret = 123;</script>
  </head><body>
    <!-- comment -->
    <span id="productTitle">Coffee Grinder Pro</span>
    <svg><path d="M0 0h10v10z"/></svg>
    <img src="data:image/png;base64,AAAAABBBBBCCCCCDDDDD" />
    <div data-hook="review" id="R1"><span data-hook="review-body">Great product!</span></div>
  </body></html>`;

  const cleaned = sanitizeAmazonHtml(raw);
  assert.equal(cleaned.includes('<script'), false);
  assert.equal(cleaned.includes('<style'), false);
  assert.equal(cleaned.includes('<svg'), false);
  assert.equal(cleaned.includes('data:image/png'), false);
  assert.equal(cleaned.includes('Coffee Grinder Pro'), true);
  assert.equal(cleaned.includes('data-hook="review"'), true);
  assert.ok(new TextEncoder().encode(cleaned).byteLength <= MAX_SAFE_HTML_BYTES);
});

test('amazon block detector identifies captcha, login wall, and valid pages', () => {
  assert.equal(
    detectAmazonBlockReason('<html><body>Enter the characters you see below</body></html>'),
    'CAPTCHA_REQUIRED'
  );
  assert.equal(
    detectAmazonBlockReason('<html><body><form name="signIn"><input id="ap_email"/></form></body></html>'),
    'LOGIN_REQUIRED'
  );
  assert.equal(
    detectAmazonBlockReason('<html><body><span id="productTitle">Widget</span></body></html>'),
    null
  );
  assert.equal(
    extractAsinFromAmazonUrl('https://www.amazon.com/Some-Slug/dp/b0abc12345/ref=sr_1_1'),
    'B0ABC12345'
  );
});

test('sellersprite csv builder matches backend template headers and guards formula injection', () => {
  assert.equal(normalizeStatMonth('2026年1月'), '2026-01');
  assert.equal(normalizeStatMonth('202603'), '2026-03');
  assert.equal(escapeCsvCell('=SUM(A1:A2)'), "'=SUM(A1:A2)");

  const pm = buildProductMonthlyCsv([
    {
      asin: 'b0test1234',
      statMonth: '2026-02',
      monthlySales: 420,
      monthlyRevenue: 12595.8,
      avgPrice: 29.99,
      bsrRank: 1200,
      bsrCategory: 'Kitchen & Dining',
      sourceAsOf: '2026-03-01'
    }
  ]);
  assert.equal(pm.rowCount, 1);
  assert.ok(
    pm.csvText.startsWith(
      'asin,stat_month,currency,monthly_sales,monthly_revenue,avg_price,bsr_rank,bsr_category,source_as_of\n'
    )
  );
  assert.ok(pm.csvText.includes('B0TEST1234,2026-02,USD,420,12595.8,29.99,1200,Kitchen & Dining,2026-03-01'));

  const kw = buildKeywordMonthlyCsv([
    {
      keyword: 'coffee grinder',
      statMonth: '2026/2',
      searchVolume: 85000,
      purchaseVolume: 6400,
      purchaseRate: 0.0753,
      abaRank: 450,
      sourceAsOf: '2026-03-01'
    }
  ]);
  assert.equal(kw.rowCount, 1);
  assert.ok(
    kw.csvText.startsWith(
      'keyword,stat_month,search_volume,purchase_volume,purchase_rate,aba_rank,source_as_of\n'
    )
  );
});

test('sellersprite JSON & DOM table mappers extract monthly rows', () => {
  const jsonRows = extractProductMonthlyRowsFromJson('B0TEST1234', {
    data: {
      trends: [
        { month: '2026-01', sales: '1,200', revenue: '$36,000', avgPrice: '$30.00', bsr: '512' }
      ]
    }
  });
  assert.equal(jsonRows.length, 1);
  assert.equal(jsonRows[0].monthlySales, 1200);
  assert.equal(jsonRows[0].monthlyRevenue, 36000);

  const kwJsonRows = extractKeywordMonthlyRowsFromJson('grinder', {
    data: {
      list: [{ date: '2026-02', searchVolume: '50,000', purchaseVolume: '3,000', abaRank: '800' }]
    }
  });
  assert.equal(kwJsonRows.length, 1);
  assert.equal(kwJsonRows[0].searchVolume, 50000);

  const domPm = mapDomTableToProductMonthlyRows(
    'B0TEST1234',
    ['月份', '月销量', '月销售额($)', '均价($)', 'BSR排名'],
    [['2026-02', '980', '29,400', '30', '320']]
  );
  assert.equal(domPm.length, 1);
  assert.equal(domPm[0].bsrRank, 320);

  const domKw = mapDomTableToKeywordMonthlyRows(
    'coffee grinder',
    ['时间', '月搜索量', '月购买量', '购买率', 'ABA排名'],
    [['2026-02', '62,000', '4,100', '6.6%', '510']]
  );
  assert.equal(domKw.length, 1);
  assert.equal(domKw[0].abaRank, 510);
});

test('chart transpose includes all 28 offscreen months and preserves blanks, zero and warnings', () => {
  const months = Array.from({ length: 28 }, (_, i) => {
    const date = new Date(Date.UTC(2024, 8 + i, 1));
    return date.toISOString().slice(0, 7);
  });
  const sales = months.map((_, i) => ({ text: i === 0 ? '1,708' : i === 1 ? '' : String(i), warning: i === 2 }));
  const rows = parseChartMonthly('b07xt288y5', ['月份', ...months, ''], [
    [{ text: '月销量' }, ...sales],
    [{ text: '月销售额' }, ...months.map((_, i) => ({ text: i === 1 ? '-' : '$34,228' }))],
    [{ text: '平均单价' }, ...months.map(() => ({ text: '$20.04' }))]
  ]);
  assert.equal(rows.length, 28);
  assert.equal(rows[0].asin, 'B07XT288Y5');
  assert.equal(rows[0].statMonth, '2024-09');
  assert.equal(rows[27].statMonth, '2026-12');
  assert.equal(rows[0].monthlySales, 1708);
  assert.equal(rows[0].monthlyRevenue, 34228);
  assert.equal(rows[0].avgPrice, 20.04);
  assert.equal(rows[1].monthlySales, null);
  assert.equal(rows[1].monthlyRevenue, null);
  assert.equal(rows[2].warnings.length, 1);
  const csv = buildProductMonthlyCsv(rows);
  assert.equal(csv.rowCount, 28);
  assert.ok(csv.csvText.includes('B07XT288Y5,2024-10,USD,,,20.04'));
});

test('chart parser refuses partial columns, missing metrics, approximate numbers and duplicate months', () => {
  const headers = ['月份', '2026-10', '2026-11'];
  const metrics = [
    [{ text: '月销量' }, { text: '0' }, { text: '100' }],
    [{ text: '月销售额' }, { text: '$0' }, { text: '$999' }],
    [{ text: '平均单价' }, { text: '-' }, { text: '$9.99' }]
  ];
  assert.equal(parseChartMonthly('B07XT288Y5', headers, metrics)[0].monthlySales, 0);
  assert.throws(() => parseChartMonthly('B07XT288Y5', headers, metrics.map(r => r.slice(0, 2))), /列数不一致/);
  assert.throws(() => parseChartMonthly('B07XT288Y5', headers, metrics.slice(0, 2)), /平均单价/);
  assert.throws(() => parseChartMonthly('invalid', headers, metrics), /ASIN/);
  assert.throws(() => parseChartMonthly('B07XT288Y5', ['月份', '2026-10', '2026-10'], metrics), /月份列重复/);
  const approximate = metrics.map(r => r.map(c => ({ ...c })));
  approximate[0][1].text = '2K+';
  assert.throws(() => parseChartMonthly('B07XT288Y5', headers, approximate), /不是精确数值/);
});


test('generated capture timestamps satisfy backend RFC3339 contract', () => {
  const csv = buildProductMonthlyCsv([{ asin: 'B07XT288Y5', statMonth: '2026-10', monthlySales: 100 }]);
  const sourceAsOf = csv.csvText.trim().split('\n')[1].split(',').at(-1)!;
  assert.match(sourceAsOf, /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$/);
  assert.ok(Number.isFinite(Date.parse(sourceAsOf)));
});


test('joint bundle preserves child lower bounds and omits weekly ABA', () => {
 const parent=parseChartMonthly('B07XT288Y5',['月份','2026-10'],[[{text:'月销量'},{text:'26,647'}],[{text:'月销售额'},{text:'$253,945.90'}],[{text:'平均单价'},{text:'$9.53'}]])[0];
 const child=parseChartMonthly('B07XT288Y5',['月份','2026-10'],[[{text:'月销量'},{text:'10,000+'}],[{text:'月销售额'},{text:'$95,300+'}],[{text:'平均单价'},{text:'$9.53'}]],true)[0];
 assert.equal(child.salesLowerBound,true);
 assert.equal(child.revenueLowerBound,true);
 const history=parseCoreKeywordHistory({code:'OK',data:[{keyword:'paper towels',months:['2026-10'],searches:[4473968],weeklyABARank:13}]});
 assert.equal(history.rows[0].abaRank,undefined);
 const files=buildBundleFiles({asin:'B07XT288Y5',title:'Test',parentAsin:'B0DN7RTMHR',rows:[{...parent,child}],keywords:history.keywords,keywordRows:history.rows},new Set(['2026-10']),true,true);
 assert.equal(files.length,3);
 assert.ok(files[1].csvText.includes('B07XT288Y5,2026-10,USD,26647,253945.9,9.53,,,10000,95300,'));
 assert.ok(files[2].csvText.includes('paper towels,2026-10,4473968,,,,'));
 assert.throws(()=>parseCoreKeywordHistory({code:'OK',data:[{keyword:'x',months:['2026-10'],searches:[]}]}),/未完整加载/);
});
