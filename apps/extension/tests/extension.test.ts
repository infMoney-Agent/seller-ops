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
  extractSellerHintFromProductHtml,
  injectSellerMetaIntoHtml,
  normalizeSellerRegionCode,
  parseSellerRegionFromProfileHtml
} from '../src/adapters/amazon/seller-region.js';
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
  buildSellerSpriteReviewSnapshotBatches,
  buildSellerSpriteReviewSnapshotHtml,
  collectSellerSpriteRawReviews,
  extractSellerSpriteReviewsFromJson
} from '../src/adapters/sellersprite/reviews.js';

test('raw SellerSprite comments paginate and deduplicate Amazon IDs without AI endpoints', async()=>{
  const calls:Array<{url:string;body:Record<string,unknown>}>=[];
  const row=(id:string)=>({id,asin:'B0CQMF3X1X',content:'Original &amp; body<br>line 2',title:'Original title',star:4,date:1793443200000,verified:true,likes:3,skus:['Size: 3']});
  const pages=[[row('USRONE'),row('USRTWO')],[row('RTWO'),row('USRTHREE')]];
  const request=(async(url:RequestInfo|URL,init?:RequestInit)=>{
    const body=JSON.parse(String(init?.body));calls.push({url:String(url),body});
    assert.equal(String(url),'https://www.sellersprite.com/v3/api/review-analysis/comment');
    assert.equal(init?.credentials,'include');assert.deepEqual(body.starList,[]);
    return new Response(JSON.stringify({code:'OK',data:{total:4,items:pages[body.pageNum-1]}}),{status:200});
  }) as typeof fetch;
  const result=await collectSellerSpriteRawReviews('B0HK4R2P9P','US',{request,pageSize:2,delayMs:0});
  assert.deepEqual(calls.map(c=>c.body.pageNum),[1,2]);assert.equal(result.pages,2);assert.equal(result.total,4);
  assert.deepEqual(result.reviews.map(r=>r.id),['RONE','RTWO','RTHREE']);
  assert.equal(result.reviews[0].body,'Original & body\nline 2');assert.equal(result.reviews[0].helpfulVotes,3);
  const html=buildSellerSpriteReviewSnapshotHtml(result.reviews);
  assert.match(html,/format-strip/);assert.match(html,/B0CQMF3X1X/);assert.match(html,/Size: 3/);
});

test('raw comments stop on repeated/empty pages, changed totals and authentication errors',async()=>{
  for(const scenario of ['repeat','empty','changed','auth','rate','invalid']){
    let count=0;
    const request=(async()=>{
      count++;
      if(scenario==='auth')return new Response(JSON.stringify({code:'ERR_GLOBAL_SESSION_EXPIRED'}));
      if(scenario==='rate')return new Response('',{status:429});
      if(scenario==='invalid')return new Response('<html>unexpected</html>');
      const rows=scenario==='empty'&&count>1?[]:[{id:'USRONE',content:'Original body',star:5}];
      return new Response(JSON.stringify({code:'OK',data:{items:rows,total:scenario==='changed'&&count>1?9:5}}));
    }) as typeof fetch;
    await assert.rejects(()=>collectSellerSpriteRawReviews('B0HK4R2P9P','US',{request,pageSize:1,delayMs:0}));
    assert.equal(count,['auth','rate','invalid'].includes(scenario)?1:2);
  }
});

test('missing saved raw comments return NOT_FOUND without creating AI task',async()=>{
  let calls=0;
  const request=(async(url:RequestInfo|URL)=>{calls++;assert.equal(new URL(String(url)).pathname,'/v3/api/review-analysis/comment');return new Response(JSON.stringify({code:'OK',data:{items:[],total:0}}));}) as typeof fetch;
  await assert.rejects(()=>collectSellerSpriteRawReviews('B0HK4R2P9P','US',{request}),/没有创建或调用 AI/);
  assert.equal(calls,1);
});

test('buildSellerSpriteReviewSnapshotBatches splits oversized collections without truncating or dropping reviews', () => {
  const encoder = new TextEncoder();
  const reviews = Array.from({ length: 12 }, (_, idx) => ({
    id: `RTESTBATCH${String(idx + 1).padStart(2, '0')}`,
    asin: 'B0CQMF3X1X',
    title: `Review title ${idx + 1}`,
    body: `Body-${idx + 1}-` + '中文评论内容'.repeat(80),
    rating: 5,
    author: 'Tester',
    reviewDate: '2026-01-01',
    verified: true,
    helpfulVotes: 2,
    variant: 'Size: M'
  }));

  const maxBatchBytes = 4000;
  const batches = buildSellerSpriteReviewSnapshotBatches(reviews, maxBatchBytes);
  assert.ok(batches.length > 1, 'expected multiple batches');

  const seenIds: string[] = [];
  for (const batch of batches) {
    assert.ok(
      encoder.encode(batch).byteLength <= maxBatchBytes,
      'each batch must stay within maxBatchBytes'
    );
    assert.match(batch, /^<!doctype html><html><body><ul id="cm_cr-review_list">.*<\/ul><\/body><\/html>$/);
    for (const match of batch.matchAll(/<li id="(RTESTBATCH\d+)" data-hook="review">/g)) {
      seenIds.push(match[1]);
    }
  }
  assert.deepEqual(
    seenIds,
    reviews.map((r) => r.id)
  );

  // Single-batch fast path stays identical
  const single = buildSellerSpriteReviewSnapshotBatches(reviews.slice(0, 2), 100_000);
  assert.equal(single.length, 1);
  assert.equal(single[0], buildSellerSpriteReviewSnapshotHtml(reviews.slice(0, 2)));

  // Single review exceeding the batch cap still fails cleanly without truncation
  assert.throws(
    () => buildSellerSpriteReviewSnapshotBatches([reviews[0]], 300),
    /单条原始评论正文超过单次导入容量上限/
  );
});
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
  assert.ok(pm.csvText.includes('B0TEST1234,2026-02,USD,420,12595.80,29.99,1200,Kitchen & Dining,2026-03-01'));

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

test('sellersprite review adapter parses review-voc payloads and builds safe snapshot HTML', () => {
  const fromJson = extractSellerSpriteReviewsFromJson('B0TEST1234', {
    code: 'OK',
    data: {
      hasNext: true,
      items: [
        {
          review_id: 'R1SS001',
          title: 'Great <script>alert(1)</script> towel',
          raw_review: 'Absorbs water quickly & dries fast.',
          rating: 5,
          author: 'Jane',
          parsedDate: '2026-02-18',
          verified: true,
          helpful: 4
        }
      ]
    }
  });
  assert.equal(fromJson.hasNextPage, true);
  assert.equal(fromJson.reviews.length, 1);
  assert.equal(fromJson.reviews[0].id, 'R1SS001');
  assert.equal(fromJson.reviews[0].verified, true);

  const html = buildSellerSpriteReviewSnapshotHtml(fromJson.reviews, true, 2);
  assert.equal(html.includes('<script>alert(1)</script>'), false);
  assert.equal(html.includes('data-hook="review"'), true);
  assert.equal(html.includes('id="R1SS001"'), true);
  assert.equal(html.includes('5.0 out of 5 stars'), true);
  assert.equal(html.includes('?pageNumber=2'), true);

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
 assert.ok(files[1].csvText.includes('B07XT288Y5,2026-10,USD,26647,253945.90,9.53,10000,true,95300.00,true,'));
 assert.ok(files[2].csvText.includes('paper towels,2026-10,4473968,,,,'));
 assert.throws(()=>parseCoreKeywordHistory({code:'OK',data:[{keyword:'x',months:['2026-10'],searches:[]}]}),/未完整加载/);
});

test('chart and bundle treat zero avgPrice as missing with warning while preserving real zero sales and revenue', () => {
  const rows = parseChartMonthly('B07XT288Y5', ['月份', '2026-09', '2026-10', '2026-11'], [
    [{ text: '月销量' }, { text: '0' }, { text: '-' }, { text: '100' }],
    [{ text: '月销售额' }, { text: '$0' }, { text: '' }, { text: '$1,999.00' }],
    [{ text: '平均单价' }, { text: '$0.00' }, { text: '0' }, { text: '$19.99' }]
  ]);
  assert.equal(rows[0].monthlySales, 0);
  assert.equal(rows[0].monthlyRevenue, 0);
  assert.equal(rows[0].avgPrice, null);
  assert.ok(rows[0].warnings.some((w) => w.includes('平均单价为 0')));
  assert.equal(rows[1].monthlySales, null);
  assert.equal(rows[1].monthlyRevenue, null);
  assert.equal(rows[1].avgPrice, null);
  assert.ok(rows[1].warnings.some((w) => w.includes('平均单价为 0')));
  assert.equal(rows[2].avgPrice, 19.99);
  assert.equal(rows[2].warnings.length, 0);

  const files = buildBundleFiles(
    {
      asin: 'B07XT288Y5',
      title: 'Test',
      parentAsin: 'B0DN7RTMHR',
      rows: [
        ...rows,
        // Even if a caller passes raw 0 avgPrice directly into buildBundleFiles, zero price must not serialize as 0.00
        { asin: 'B07XT288Y5', statMonth: '2026-08', currency: 'USD', monthlySales: null, monthlyRevenue: null, avgPrice: 0, warnings: [] }
      ],
      keywords: [],
      keywordRows: []
    },
    new Set(['2026-08', '2026-09', '2026-10', '2026-11']),
    false,
    false
  );
  const monthly = files.find((f) => f.kind === 'product_monthly')!;
  assert.equal(monthly.rowCount, 2);
  assert.ok(monthly.csvText.includes('B07XT288Y5,2026-09,USD,0,0.00,,,,,'));
  assert.ok(monthly.csvText.includes('B07XT288Y5,2026-11,USD,100,1999.00,19.99,,,,'));
  assert.equal(monthly.csvText.includes('2026-10'), false);
  assert.equal(monthly.csvText.includes('2026-08'), false);

  const jsonZero = extractProductMonthlyRowsFromJson('B07XT288Y5', {
    data: {
      trends: [{ month: '2026-09', sales: 0, revenue: 0, avgPrice: 0 }]
    }
  });
  assert.equal(jsonZero[0].monthlySales, 0);
  assert.equal(jsonZero[0].monthlyRevenue, 0);
  assert.equal(jsonZero[0].avgPrice, null);

  const domZero = mapDomTableToProductMonthlyRows(
    'B07XT288Y5',
    ['月份', '月销量', '月销售额($)', '均价($)'],
    [['2026-09', '0', '$0.00', '$0.00']]
  );
  assert.equal(domZero[0].monthlySales, 0);
  assert.equal(domZero[0].monthlyRevenue, 0);
  assert.equal(domZero[0].avgPrice, null);
});

test('chart parser refuses lower-bound plus suffix on parent table and fractional sales', () => {
  const headers = ['月份', '2026-10'];
  const lowerBoundParent = [
    [{ text: '月销量' }, { text: '10,000+' }],
    [{ text: '月销售额' }, { text: '$95,300+' }],
    [{ text: '平均单价' }, { text: '$9.53' }]
  ];
  assert.throws(() => parseChartMonthly('B07XT288Y5', headers, lowerBoundParent, false), /不是精确数值/);
  const fractionalSales = [
    [{ text: '月销量' }, { text: '12.5' }],
    [{ text: '月销售额' }, { text: '$125.00' }],
    [{ text: '平均单价' }, { text: '$10.00' }]
  ];
  assert.throws(() => parseChartMonthly('B07XT288Y5', headers, fractionalSales, false), /数值无效/);
});

test('joint bundle separates exact child metrics, omits child when disabled, and keeps child-only months', () => {
  const parent = parseChartMonthly('B07XT288Y5', ['月份', '2026-10'], [
    [{ text: '月销量' }, { text: '1,200' }],
    [{ text: '月销售额' }, { text: '$24,000.00' }],
    [{ text: '平均单价' }, { text: '$20.00' }]
  ])[0];
  const exactChild = parseChartMonthly('B07XT288Y5', ['月份', '2026-10'], [
    [{ text: '月销量' }, { text: '350' }],
    [{ text: '月销售额' }, { text: '$7,000.00' }],
    [{ text: '平均单价' }, { text: '$20.00' }]
  ], true)[0];
  const childOnly = parseChartMonthly('B07XT288Y5', ['月份', '2026-11'], [
    [{ text: '月销量' }, { text: '400+' }],
    [{ text: '月销售额' }, { text: '$8,000+' }],
    [{ text: '平均单价' }, { text: '$20.00' }]
  ], true)[0];
  const bundle = {
    asin: 'B07XT288Y5',
    title: 'Test',
    parentAsin: 'B0DN7RTMHR',
    rows: [
      { ...parent, child: exactChild },
      { asin: 'B07XT288Y5', statMonth: '2026-11', currency: 'USD', warnings: [], child: childOnly },
      { asin: 'B07XT288Y5', statMonth: '2026-12', currency: 'USD', warnings: [] }
    ],
    keywords: [],
    keywordRows: []
  };

  const withChild = buildBundleFiles(bundle, new Set(['2026-10', '2026-11', '2026-12']), true, false);
  assert.equal(withChild.length, 2);
  assert.equal(withChild[1].rowCount, 2);
  assert.ok(withChild[1].csvText.includes('B07XT288Y5,2026-10,USD,1200,24000.00,20.00,350,false,7000.00,false,'));
  assert.ok(withChild[1].csvText.includes('B07XT288Y5,2026-11,USD,,,20.00,400,true,8000.00,true,'));

  const withoutChild = buildBundleFiles(bundle, new Set(['2026-10', '2026-11']), false, false);
  assert.equal(withoutChild[1].rowCount, 1);
  assert.ok(withoutChild[1].csvText.includes('B07XT288Y5,2026-10,USD,1200,24000.00,20.00,,,,,'));
});

test('CSV builders omit blank/NA empty-metric rows while preserving explicit zero sales/search rows', () => {
  const pm = buildProductMonthlyCsv([
    { asin: 'B0TEST0001', statMonth: '2026-08', monthlySales: null, avgPrice: 0, bsrCategory: '-' },
    { asin: 'B0TEST0001', statMonth: '2026-09', monthlySales: 'N/A', bsrRank: '--' },
    { asin: 'B0TEST0001', statMonth: '2026-10', monthlySales: 0, monthlyRevenue: 0 }
  ]);
  assert.equal(pm.rowCount, 1);
  assert.ok(pm.csvText.includes('B0TEST0001,2026-10,USD,0,0.00,'));
  assert.ok(!pm.csvText.includes('2026-08'));
  assert.ok(!pm.csvText.includes('2026-09'));

  const kw = buildKeywordMonthlyCsv([
    { keyword: 'empty kw', statMonth: '2026-08', searchVolume: null, purchaseVolume: '', abaRank: '-' },
    { keyword: 'zero kw', statMonth: '2026-09', searchVolume: 0 }
  ]);
  assert.equal(kw.rowCount, 1);
  assert.ok(kw.csvText.includes('zero kw,2026-09,0,'));
  assert.ok(!kw.csvText.includes('empty kw'));

  const bundleFiles = buildBundleFiles(
    {
      asin: 'B0TEST0001',
      title: 'Test',
      parentAsin: '',
      rows: [
        { asin: 'B0TEST0001', statMonth: '2026-08', currency: 'USD', monthlySales: null, monthlyRevenue: null, avgPrice: 0, warnings: [] },
        { asin: 'B0TEST0001', statMonth: '2026-09', currency: 'USD', monthlySales: '', monthlyRevenue: '-', avgPrice: null, warnings: [] },
        { asin: 'B0TEST0001', statMonth: '2026-10', currency: 'USD', monthlySales: 0, monthlyRevenue: 0, avgPrice: null, warnings: [] }
      ],
      keywords: [{ keyword: 'empty kw', rankOrder: 1 }],
      keywordRows: [{ keyword: 'empty kw', statMonth: '2026-10', searchVolume: null }]
    },
    new Set(['2026-08', '2026-09', '2026-10']),
    false,
    true
  );
  assert.equal(bundleFiles.length, 2); // empty keyword_monthly file omitted
  assert.equal(bundleFiles[1].rowCount, 1);
  assert.ok(bundleFiles[1].csvText.includes('B0TEST0001,2026-10,USD,0,0.00,'));
});

import './monthly-api.test.js';
import './launch-dates.test.js';

import './production-settings.test.js';
let workerMessageListener: ((...args: any[]) => unknown) | null = null;

test('active worker refuses archived commands and pushes while retaining SellerSprite pending imports', async () => {
  const key = 'sellerops_pending_push_queue_v1';
  const originalChrome = globalThis.chrome;
  const originalFetch = globalThis.fetch;
  let listener: (...args: any[]) => unknown = () => false;
  let persisted: unknown;
  let networkCalls = 0;
  const saved = [{id:'old',type:'amazon_reviews'}, {id:'saved',type:'sellersprite_reviews',asin:'B0TEST1234'}];
  globalThis.chrome = {
    runtime: {
      id:'test', getManifest:()=>({version:'0.1.17'}),
      onInstalled:{addListener(){}}, onStartup:{addListener(){}},
      onMessage:{addListener(fn: typeof listener){listener=fn;workerMessageListener=fn;}}
    },
    storage:{session:{get:async()=>({[key]:saved}),set:async(value:unknown)=>{persisted=value;}}}
  } as unknown as typeof chrome;
  globalThis.fetch = (async()=>{networkCalls++;throw new Error('network must not be called');}) as typeof fetch;
  const request = (message:unknown) => new Promise<any>((resolve,reject)=> {
    const pending=listener(message,{},resolve);if(pending!==true)reject(new Error('worker did not accept test envelope'));
  });
  try {
    await import('../src/background/service-worker.js');
    const ping=await request({type:'SELLEROPS_POPUP_REQUEST',request:{action:'PING'}});
    assert.equal(ping.data.capabilities.amazonProduct,true);
    assert.equal(ping.data.capabilities.amazonReviews,false);
    assert.equal(ping.data.capabilities.sellerSpriteReviews,true);
    for(const action of ['FETCH_AMAZON_REVIEWS','OPEN_AMAZON_REVIEW_PREVIEW']) {
      const response=await request({type:'SELLEROPS_POPUP_REQUEST',request:{action,payload:{asin:'B0TEST1234'}}});
      assert.equal(response.ok,false);assert.equal(response.error.code,'INVALID_ARGUMENT');
    }
    const push=await request({type:'SELLEROPS_POPUP_PUSH',payload:{id:'old',type:'amazon_reviews'}});
    assert.equal(push.ok,false);assert.equal(persisted,undefined);
    const consumed=await request({type:'SELLEROPS_POPUP_REQUEST',request:{action:'CONSUME_PENDING_PUSH'}});
    assert.equal(consumed.data.item.id,'saved');
    assert.deepEqual((persisted as Record<string,unknown[]>)[key],[]);
    assert.equal(networkCalls,0);
  } finally {globalThis.chrome=originalChrome;globalThis.fetch=originalFetch;}
});

test('storage pressure does not discard earlier SellerSprite previews', async () => {
  const originalChrome = globalThis.chrome;
  const key = 'sellerops_pending_push_queue_v1';
  const prior = { id: 'prior', type: 'sellersprite_reviews' };
  let queue = [prior];
  globalThis.chrome = {
    storage: { session: {
      get: async () => ({ [key]: [...queue] }),
      set: async (value: Record<string, typeof queue>) => {
        if (value[key].length > 1) throw new Error('quota');
        queue = value[key];
      }
    } }
  } as unknown as typeof chrome;
  try {
    const { enqueuePendingPush } = await import('../src/background/service-worker.js');
    await assert.rejects(enqueuePendingPush({
      id: 'large', type: 'sellersprite_reviews', marketplace: 'US',
      asin: 'B0TEST1234', createdAt: new Date().toISOString(), pageHtmlBatches: ['a','b']
    }), /暂存失败/);
    assert.deepEqual(queue, [prior]);
  } finally { globalThis.chrome = originalChrome; }
});

test('pending push consume is idempotent per pushId and bundle push rejects untrusted origin or duplicate file kinds', async () => {
  assert.ok(workerMessageListener, 'service worker listener must be registered');
  const key = 'sellerops_pending_push_queue_v1';
  const originalChrome = globalThis.chrome;
  let queue: Array<Record<string, unknown>> = [
    { id: 'push-1', type: 'sellersprite_csv', asin: 'B0TEST1234' },
    { id: 'push-2', type: 'sellersprite_bundle', asin: 'B0TEST5678' }
  ];
  globalThis.chrome = {
    runtime: { id: 'test' },
    storage: {
      session: {
        get: async () => ({ [key]: [...queue] }),
        set: async (value: Record<string, unknown>) => {
          queue = [...(value[key] as Array<Record<string, unknown>>)];
        }
      }
    }
  } as unknown as typeof chrome;

  const send = (message: unknown, sender: Record<string, unknown> = {}) =>
    new Promise<any>((resolve) => {
      workerMessageListener!(message, sender, resolve);
    });

  try {
    const first = await send({
      type: 'SELLEROPS_POPUP_REQUEST',
      request: { action: 'CONSUME_PENDING_PUSH', payload: { pushId: 'push-1' } }
    });
    assert.equal(first.ok, true);
    assert.equal(first.data.item?.id, 'push-1');
    assert.deepEqual(queue.map((i) => i.id), ['push-2']);

    // Re-consuming the same pushId must return null without consuming other queued pushes.
    const duplicate = await send({
      type: 'SELLEROPS_POPUP_REQUEST',
      request: { action: 'CONSUME_PENDING_PUSH', payload: { pushId: 'push-1' } }
    });
    assert.equal(duplicate.ok, true);
    assert.equal(duplicate.data.item, null);
    assert.deepEqual(queue.map((i) => i.id), ['push-2']);

    const validBundlePayload = {
      id: 'ss_chart_11111111-2222-3333-4444-555555555555',
      type: 'sellersprite_bundle',
      marketplace: 'US',
      asin: 'B0TEST1234',
      files: [
        { kind: 'product_profile', fileName: 'B0TEST1234_profile.csv', csvText: 'asin\nB0TEST1234\n', rowCount: 1 },
        { kind: 'product_monthly', fileName: 'B0TEST1234_monthly.csv', csvText: 'asin\nB0TEST1234\n', rowCount: 1 }
      ],
      coreKeywords: []
    };

    const badOrigin = await send(
      { type: 'SELLEROPS_CHART_BUNDLE_PUSH', payload: validBundlePayload },
      { id: 'test', frameId: 0, url: 'https://evil.example.com/chart' }
    );
    assert.equal(badOrigin.ok, false);
    assert.deepEqual(queue.map((i) => i.id), ['push-2']);

    const duplicateKind = await send(
      {
        type: 'SELLEROPS_CHART_BUNDLE_PUSH',
        payload: {
          ...validBundlePayload,
          files: [
            { kind: 'product_monthly', fileName: 'B0TEST1234_monthly.csv', csvText: 'asin\nB0TEST1234\n', rowCount: 1 },
            { kind: 'product_monthly', fileName: 'B0TEST1234_monthly.csv', csvText: 'asin\nB0TEST1234\n', rowCount: 1 }
          ]
        }
      },
      { id: 'test', frameId: 0, url: 'https://www.sellersprite.com/v3/product-research' }
    );
    assert.equal(duplicateKind.ok, false);
    assert.deepEqual(queue.map((i) => i.id), ['push-2']);
  } finally {
    globalThis.chrome = originalChrome;
  }
});

import { fetchSellerSpriteKeywordMonthly } from '../src/adapters/sellersprite/client.js';

test('keyword sync stays in worker, matches only requested history and records safe diagnostics', async () => {
  const savedFetch = globalThis.fetch;
  const savedChrome = Object.getOwnPropertyDescriptor(globalThis, 'chrome');
  let log: string[] = Array(30).fill('old');
  const local = {
    get: async () => ({ trendLog: log }),
    set: async (data: {trendLog: string[]}) => { log = data.trendLog; }
  };
  Object.defineProperty(globalThis, 'chrome', { configurable: true, value: { storage: { local } } });
  const calls: string[] = [];
  const replies: Response[] = [];
  globalThis.fetch = async url => {
    calls.push(String(url));
    return replies.shift()!;
  };
  try {
    replies.push(Response.json({code:'OK', data:['other', 'Mini Nail Files'].map(keyword => ({
      keyword, months:['2026-10'], searches:[100]
    }))}));
    const result = await fetchSellerSpriteKeywordMonthly('mini nail files', 'US', 'B012345678');
    assert.equal(calls.length, 1);
    assert.match(calls[0], /asin=B012345678/);
    assert.match(result.csvText, /Mini Nail Files/);
    assert.doesNotMatch(result.csvText, /other/);
    replies.push(Response.json({data:[]}), Response.json({data:[{month:'2026-10',searches:50}]}));
    const fallback = await fetchSellerSpriteKeywordMonthly('mini nail files', 'US');
    assert.equal(fallback.rowCount, 1);
    assert.ok(calls[2].includes('/v3/api/keyword-miner/history'));
    assert.equal(log.length, 30);
    assert.doesNotMatch(log.join(''), /mini|B012345678|other/i);
    for (const status of [401, 429]) {
      replies.push(new Response('', {status}));
      await assert.rejects(fetchSellerSpriteKeywordMonthly('mini nail files', 'US'),
        (err: any) => err.payload.code === (status === 401 ? 'LOGIN_REQUIRED' : 'RATE_LIMITED'));
    }
    replies.push(Response.json({data:[]}), Response.json({data:[]}));
    await assert.rejects(fetchSellerSpriteKeywordMonthly('mini nail files', 'US'),
      (err: any) => err.payload.code === 'PARSE_FAILED' && !err.payload.actionUrl);
    assert.equal(calls.length, 7);
  } finally {
    globalThis.fetch = savedFetch;
    if (savedChrome) Object.defineProperty(globalThis, 'chrome', savedChrome);
    else Reflect.deleteProperty(globalThis, 'chrome');
  }
});

test('buildBundleFiles includes image_url in product_profile CSV when present', () => {
  const files = buildBundleFiles(
    {
      asin: 'B07XT288Y5',
      title: 'Test Product',
      parentAsin: 'B0DN7RTMHR',
      imageUrl: 'https://m.media-amazon.com/images/I/sample.jpg',
      rows: [
        { asin: 'B07XT288Y5', statMonth: '2026-10', currency: 'USD', monthlySales: 100, warnings: [] }
      ],
      keywords: [],
      keywordRows: []
    },
    new Set(['2026-10']),
    false,
    false
  );
  const profile = files.find((f) => f.kind === 'product_profile');
  assert.ok(profile, 'expected product_profile file');
  assert.ok(profile.csvText.startsWith('asin,title,parent_asin,image_url,currency,source_as_of\n'));
  assert.ok(profile.csvText.includes('B07XT288Y5,Test Product,B0DN7RTMHR,https://m.media-amazon.com/images/I/sample.jpg,USD,'));
});

test('buildBundleFiles includes seller_region and seller_name when captured', () => {
  const files = buildBundleFiles(
    {
      asin: 'B07XT288Y5',
      title: 'Test Product',
      parentAsin: 'B0DN7RTMHR',
      sellerRegion: 'HK',
      sellerName: 'HK Pet Co',
      rows: [
        { asin: 'B07XT288Y5', statMonth: '2026-10', currency: 'USD', monthlySales: 100, warnings: [] }
      ],
      keywords: [],
      keywordRows: []
    },
    new Set(['2026-10']),
    false,
    false
  );
  const profile = files.find((f) => f.kind === 'product_profile');
  assert.ok(profile, 'expected product_profile file');
  assert.ok(profile.csvText.startsWith('asin,title,parent_asin,seller_region,seller_name,currency,source_as_of\n'));
  assert.ok(profile.csvText.includes('B07XT288Y5,Test Product,B0DN7RTMHR,HK,HK Pet Co,USD,'));
});

test('amazon seller-region extracts seller hint, parses /sp profile address, and injects meta tags', () => {
  const dpHtml = `<html><head></head><body>
    <div id="tabular-buybox">
      <a id="sellerProfileTriggerId" href="/gp/help/seller/at-a-glance.html/ref=dp_merchant_link?ie=UTF8&amp;seller=A2TESTSELLER99">Shenzhen Pet Store</a>
    </div>
  </body></html>`;
  const hint = extractSellerHintFromProductHtml(dpHtml);
  assert.equal(hint.sellerId, 'A2TESTSELLER99');
  assert.equal(hint.sellerName, 'Shenzhen Pet Store');
  assert.equal(hint.isAmazonDirect, false);

  const amzHint = extractSellerHintFromProductHtml(
    `<div id="tabular-buybox">Ships from and sold by Amazon.com.</div>`
  );
  assert.equal(amzHint.isAmazonDirect, true);
  assert.equal(amzHint.sellerName, 'Amazon.com');

  const spHtml = `<div id="page-section-detail-seller-info">
    <div class="a-row"><span>Business Name:</span><span>Shenzhen Pet Co., Ltd</span></div>
    <div class="a-row"><span>Business Address:</span></div>
    <div class="a-row a-spacing-none indent-left"><span>Baoan District</span></div>
    <div class="a-row a-spacing-none indent-left"><span>Shenzhen</span></div>
    <div class="a-row a-spacing-none indent-left"><span>518000</span></div>
    <div class="a-row a-spacing-none indent-left"><span>CN</span></div>
  </div>`;
  assert.equal(parseSellerRegionFromProfileHtml(spHtml), 'CN');
  assert.equal(normalizeSellerRegionCode('Hong Kong'), 'HK');

  const injected = injectSellerMetaIntoHtml('<html><head><title>X</title></head><body></body></html>', {
    sellerRegion: 'cn',
    sellerName: 'Shenzhen Pet Store'
  });
  assert.ok(injected.includes('<meta name="sellerops-seller-region" content="CN">'));
  assert.ok(injected.includes('<meta name="sellerops-seller-name" content="Shenzhen Pet Store">'));
});
