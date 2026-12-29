import assert from 'node:assert/strict';
import test from 'node:test';
import { parseMonthlyApiResponses } from '../src/adapters/sellersprite/monthly-api.js';
import { checkSellerSpriteLoginStatus, fetchSellerSpriteProductMonthly } from '../src/adapters/sellersprite/client.js';
import { moneyForCsv, priceForCsv } from '../src/adapters/sellersprite/money.js';
import { buildProductMonthlyCsv } from '../src/adapters/sellersprite/csv-builder.js';

const asin = 'B0BYVK91KG';
test('currency serialization rounds the reported failing month and decimal ties to cents', () => {
  assert.equal(moneyForCsv(74708.766), '74708.77');
  assert.equal(moneyForCsv(1.005), '1.01');
  assert.equal(moneyForCsv('9.999'), '10.00');
  assert.equal(moneyForCsv(1e-7), '0.00');
  assert.equal(moneyForCsv(null), '');
  assert.equal(moneyForCsv(0), '0.00');
  assert.equal(priceForCsv(0), '');
  assert.equal(priceForCsv('0.00'), '');
  assert.equal(priceForCsv(1e-7), '');
  assert.equal(priceForCsv(19.99), '19.99');
  assert.equal(priceForCsv(1.005), '1.01');
  const rows = parseMonthlyApiResponses(asin, parentFixture, child);
  const csv = buildProductMonthlyCsv(rows).csvText.trim().split('\n');
  const headers = csv[0].split(',');
  for (const line of csv.slice(1)) {
    const cells = line.split(',');
    for (const name of ['monthly_revenue', 'avg_price', 'child_revenue']) {
      const value = cells[headers.indexOf(name)];
      assert.ok(value === '' || /^\d+\.\d{2}$/.test(value), `${name}: ${value}`);
    }
  }
  const november = csv.find(line => line.startsWith(`${asin},2026-11,`));
  assert.ok(november?.includes(',74708.77,'));
});
const parent = { data: { asin, marketId: 1, chartData: {
  '2024-10': { asin, totalUnits: 2060, totalAmount: 55352.2, averagePrice: 26.87, price: 28.99, amzUnit: 600 },
  '2024-09': { asin, totalUnits: 0, totalAmount: null, averagePrice: null }
} } };
const child = { code: 'OK', success: true, data: { asin, trend: [
  { date: '2024-10', unit: 700, amount: 18809, price: 26.87 },
  { date: '2024-09', unit: null, amount: null },
  { date: '2024-11', unit: 1000, amount: 28990 }
] } };

test('monthly APIs keep parent metrics separate, merge months and preserve null/zero', () => {
  const rows = parseMonthlyApiResponses(asin, parent, child);
  assert.equal(rows.length, 3);
  assert.equal(rows[0].monthlySales, 0);
  assert.equal(rows[0].monthlyRevenue, null);
  assert.equal(rows[0].childSales, null);
  assert.equal(rows[0].childSalesIsLowerBound, false);
  assert.equal(rows[1].monthlySales, 2060);
  assert.equal(rows[1].avgPrice, 26.87);
  assert.equal(rows[1].childSales, 700);
  assert.equal(rows[1].childSalesIsLowerBound, true);
  assert.equal(rows[2].monthlySales, undefined);
  assert.equal(rows[2].childSales, 1000);
  assert.equal(rows[2].childSalesIsLowerBound, true);
  assert.throws(() => parseMonthlyApiResponses(asin, parent, { data: { ...child.data, asin: 'B000000000' } }), /ASIN/);
  assert.throws(() => parseMonthlyApiResponses(asin, parent, { ...child, success: false }), /未成功/);
  assert.throws(() => parseMonthlyApiResponses(asin, parent, { data: { asin, trend: [child.data.trend[0], child.data.trend[0]] } }), /重复/);
});

test('product sync includes exact-ASIN traffic counts and opens no tab, including on failure', async () => {
  const originalFetch = globalThis.fetch;
  const calls: Array<{ url: string; init?: RequestInit }> = [];
  try {
    globalThis.fetch = async (input, init) => {
      calls.push({ url: String(input), init });
      if (String(input).includes('/relation/ta/source')) return Response.json({
        code: 'OK', success: true, data: { pager: { total: 2, items: [
          { asin: 'B08FSVQ24P', marketId: 1, keywords: 379 },
          { asin, marketId: 1, keywords: 572, liked: true, badgeLabels: ['SEARCH','AD','OFFICIAL'],
            badgeDetails: { SEARCH: ['NATURAL_SEARCHING'], AD: ['ADS'], OFFICIAL: ['AMAZON_CHOICE'] },
            counter: { ADS: 35, AMAZON_CHOICE: 18, NATURAL_SEARCHING: 552 } }
        ] } }
      });
      return new Response(JSON.stringify(calls.length % 2 === 1 ? parent : child), { status: 200 });
    };
    const result = await fetchSellerSpriteProductMonthly(asin, 'US');
    assert.equal(result.strategy, 'fetch');
    assert.deepEqual(result.productData, {parent:parent.data, child:{...child.data, trafficSource:{
      asin, marketId:1, keywords:572, organicKeywords:552, adKeywords:35, recommendedKeywords:18,
      counter:{ ADS:35, AMAZON_CHOICE:18, NATURAL_SEARCHING:552 }
    }}});
    assert.equal(calls.length, 3);
    assert.equal(calls[2].url, 'https://www.sellersprite.com/v3/api/relation/ta/source?keywordOrAsin=' + asin + '&market=COM&pageNo=1&pageSize=20&order=1&desc=true&month=');
    assert.equal(calls[2].init?.credentials, 'include');
    assert.equal(calls[2].init?.method, 'GET');
    assert.equal(calls[0].init?.body, `asin=${asin}&marketId=1`);
    assert.equal(calls[0].init?.credentials, 'include');
    assert.match(calls[1].url, /amz-unit-trend\/1\/B0BYVK91KG$/);
    assert.match(result.csvText, /child_sales,child_sales_is_lower_bound,child_revenue,child_revenue_is_lower_bound/);
    assert.match(result.csvText, /2060,55352.20,26.87,,,700,true,18809.00,true/);
    globalThis.fetch = async () => new Response('{}', { status: 500 });
    await assert.rejects(() => fetchSellerSpriteProductMonthly(asin, 'US'), /月度接口读取失败/);
    globalThis.fetch = async () => new Response('', { status: 401 });
    await assert.rejects(() => fetchSellerSpriteProductMonthly(asin, 'US'), /登录/);
    globalThis.fetch = async () =>
      new Response(JSON.stringify({ code: 'ERR_USER_NOT_LOGIN', success: false }), { status: 200 });
    await assert.rejects(
      () => fetchSellerSpriteProductMonthly(asin, 'US'),
      (err: unknown) =>
        Boolean(
          err &&
            typeof err === 'object' &&
            'payload' in err &&
            (err as { payload?: { code?: string } }).payload?.code === 'LOGIN_REQUIRED'
        )
    );
    globalThis.fetch = async (input) => {
      const url = String(input);
      if (url.includes('/v3/api/trends/amz-unit-trend/1/B000000000')) {
        return new Response('', { status: 401 });
      }
      return new Response('{}', { status: 200 });
    };
    await assert.rejects(
      () => fetchSellerSpriteProductMonthly(asin, 'US'),
      (err: unknown) =>
        Boolean(
          err &&
            typeof err === 'object' &&
            'payload' in err &&
            (err as { payload?: { code?: string } }).payload?.code === 'LOGIN_REQUIRED'
        )
    );
  } finally { globalThis.fetch = originalFetch; }
});

import parentFixture from './monthly-parent-fixture.json';
test('complete supplied parent response parses without nested trend contamination', () => { const rows = parseMonthlyApiResponses(asin, parentFixture, child); assert.equal(rows.length, Object.keys(parentFixture.data.chartData).length); const oct = rows.find(r => r.statMonth === '2024-10')!; assert.equal(oct.monthlySales, 2060); assert.equal(oct.monthlyRevenue, 55352.2); });

test('monthly API and CSV builder treat zero averagePrice as missing while preserving zero sales/revenue', () => {
  const zeroParent = {
    data: {
      asin,
      marketId: 1,
      chartData: {
        '2024-08': { asin, totalUnits: null, totalAmount: null, averagePrice: 0 },
        '2024-09': { asin, totalUnits: 0, totalAmount: 0, averagePrice: 0 },
        '2024-10': { asin, totalUnits: 20, totalAmount: 399.8, averagePrice: 19.99 }
      }
    }
  };
  const zeroChild = {
    code: 'OK',
    success: true,
    data: {
      asin,
      trend: [{ date: '2024-09', unit: 0, amount: 0 }]
    }
  };
  const rows = parseMonthlyApiResponses(asin, zeroParent, zeroChild);
  const aug = rows.find((r) => r.statMonth === '2024-08')!;
  const sep = rows.find((r) => r.statMonth === '2024-09')!;
  const oct = rows.find((r) => r.statMonth === '2024-10')!;
  assert.equal(aug.avgPrice, null);
  assert.equal(sep.monthlySales, 0);
  assert.equal(sep.monthlyRevenue, 0);
  assert.equal(sep.avgPrice, null);
  assert.equal(sep.childSales, 0);
  assert.equal(sep.childSalesIsLowerBound, true);
  assert.equal(sep.childRevenue, 0);
  assert.equal(sep.childRevenueIsLowerBound, true);
  assert.equal(oct.avgPrice, 19.99);

  const built = buildProductMonthlyCsv(rows);
  assert.equal(built.rowCount, 2);
  assert.equal(built.csvText.includes('2024-08'), false);
  assert.ok(built.csvText.includes(`${asin},2024-09,USD,0,0.00,,,,0,true,0.00,true,`));
  assert.ok(built.csvText.includes(`${asin},2024-10,USD,20,399.80,19.99,,,,,,,`));
});

test('moneyForCsv handles scientific notation and preserves invalid inputs verbatim for backend rejection', () => {
  assert.equal(moneyForCsv('1.23e4'), '12300.00');
  assert.equal(moneyForCsv('-5.00'), '-5.00');
  assert.equal(moneyForCsv('not-a-number'), 'not-a-number');
  assert.equal(moneyForCsv('1e200'), '1e200');
});

test('monthly APIs reject invalid months, non-US market, negative/fractional metrics, and preserve parent-only months', () => {
  const parentWithExtraMonth = {
    data: {
      asin,
      marketId: 1,
      chartData: {
        '2024-08': { asin, totalUnits: 500, totalAmount: 12500.5, averagePrice: 25.01 },
        ...parent.data.chartData
      }
    }
  };
  const rows = parseMonthlyApiResponses(asin, parentWithExtraMonth, child);
  assert.deepEqual(rows.map((r) => r.statMonth), ['2024-08', '2024-09', '2024-10', '2024-11']);
  assert.equal(rows[0].monthlySales, 500);
  assert.equal(rows[0].childSales, undefined);
  assert.equal(rows[0].childRevenue, undefined);

  assert.throws(
    () => parseMonthlyApiResponses(asin, { data: { ...parent.data, marketId: 2 } }, child),
    /美国站/
  );
  assert.throws(
    () => parseMonthlyApiResponses(asin, { data: { asin, marketId: 1, chartData: { '2024-13': { asin, totalUnits: 10 } } } }, child),
    /父体月份无效/
  );
  assert.throws(
    () => parseMonthlyApiResponses(asin, { data: { asin, marketId: 1, chartData: { '2024-10': { asin: 'B0OTHER123', totalUnits: 10 } } } }, child),
    /父体月份 ASIN 不一致/
  );
  assert.throws(
    () => parseMonthlyApiResponses(asin, { data: { asin, marketId: 1, chartData: { '2024-10': { asin, totalUnits: -1 } } } }, child),
    /非负数/
  );
  assert.throws(
    () => parseMonthlyApiResponses(asin, { data: { asin, marketId: 1, chartData: { '2024-10': { asin, totalUnits: 12.5 } } } }, child),
    /非负数/
  );
  assert.throws(
    () => parseMonthlyApiResponses(asin, parent, { data: { asin, trend: [{ date: '2024/10', unit: 100, amount: 1000 }] } }),
    /子体月份无效/
  );
});

test('probe distinguishes explicit auth failures from ambiguous responses', async () => {
  const original = globalThis.fetch;
  try {
    for (const [status, body, expected] of [
      [200, '{"data":{"asin":"B000000000","trend":[],"title":"请先登录"}}', 'authenticated'],
      [200, '{}', 'unknown'], [200, '<html>', 'unknown'], [403, '', 'unknown'],
      [429, '', 'unknown'], [503, '', 'unknown'], [401, '', 'unauthenticated'],
      [200, '{"code": "ERR_GLOBAL_SESSION_EXPIRED"}', 'unauthenticated'],
      [200, '{"success": false}', 'unknown'],
      [200, '{"code":"OK","data":{"asin":"B000000000","trend":[]}}', 'authenticated']
    ] as const) {
      globalThis.fetch = async () => new Response(body, { status });
      const result = await checkSellerSpriteLoginStatus();
      assert.equal(result.state, expected);
      assert.equal(result.loggedIn, expected === 'authenticated');
    }
    globalThis.fetch = async () => { throw new Error('timeout'); };
    assert.equal((await checkSellerSpriteLoginStatus()).state, 'unknown');
    globalThis.fetch = async () => Object.defineProperty(new Response(''), 'url', { value: 'https://www.sellersprite.com/w/user/login' });
    assert.equal((await checkSellerSpriteLoginStatus()).state, 'unauthenticated');
  } finally { globalThis.fetch = original; }
});

test('monthly errors stop early and only uncertain payloads trigger one extra probe', async () => {
  const original = globalThis.fetch;
  try {
    for (const [status, body, code, count] of [
      [401, {}, 'LOGIN_REQUIRED', 1], [403, {}, 'PERMISSION_REQUIRED', 1],
      [429, {}, 'RATE_LIMITED', 1], [502, {}, 'NETWORK_ERROR', 1],
      [200, { code: 'CAPTCHA_REQUIRED' }, 'CAPTCHA_REQUIRED', 1],
      [200, {}, 'MONTHLY_RESPONSE_INVALID', 2],
      [200, { data: { ...parent.data, asin: 'B000000001' } }, 'MONTHLY_ITEM_INVALID', 1]
    ] as const) {
      let calls = 0;
      globalThis.fetch = async () => {
        calls++;
        return new Response(JSON.stringify(body), { status });
      };
      await assert.rejects(fetchSellerSpriteProductMonthly(asin, 'US'), (err: unknown) => (err as { payload?: { code?: string } }).payload?.code === code);
      assert.equal(calls, count);
    }
  } finally { globalThis.fetch = original; }
});

test('network retry reuses valid parent once and releases it on success', async t => {
  let parentCalls = 0;
  let childCalls = 0;
  t.mock.method(globalThis, 'fetch', async (url: string) => {
    if (url.includes('chart-monthly')) {
      parentCalls++;
      return Response.json(parent);
    }
    if (url.includes('/relation/ta/source')) throw new TypeError('offline');
    if (++childCalls === 1) throw new TypeError('offline');
    return Response.json(child);
  });
  await assert.rejects(fetchSellerSpriteProductMonthly(asin, 'US'), /网络/);
  const recovered = await fetchSellerSpriteProductMonthly(asin, 'US');
  assert.equal(recovered.productData?.child.trafficUnavailable, true);
  assert.equal(recovered.productData?.child.trafficSource, undefined);
  assert.equal(parentCalls, 1);
  assert.equal(childCalls, 2);
  await fetchSellerSpriteProductMonthly(asin, 'US');
  assert.equal(parentCalls, 2);
});

test('only two verified empty series are no data', () => {
  const emptyParent = { data: { asin, marketId: 1, chartData: {} } };
  const emptyChild = { data: { asin, trend: [] } };
  assert.deepEqual(parseMonthlyApiResponses(asin, emptyParent, emptyChild), []);
  assert.throws(() => parseMonthlyApiResponses(asin, parent, emptyChild), /子体月度数据为空/);
  assert.throws(() => parseMonthlyApiResponses(asin, emptyParent, child), /父体月度数据为空/);
  assert.throws(() => parseMonthlyApiResponses(asin, emptyParent, {}), /响应结构无效/);
});
test('traffic follows pagination only for the requested US variant and keeps real zeroes', async t => {
  const item = { asin, marketId: 1, keywords: 20, badgeLabels: ['AD'],
    badgeDetails: { AD: ['ADS', 'VIDEO', 'ADS'] }, counter: { ADS: 7, VIDEO: 2 } };
  const pages: string[] = [];
  t.mock.method(globalThis, 'fetch', async (url: string) => {
    if (url.includes('chart-monthly')) return Response.json(parent);
    if (url.includes('amz-unit-trend')) return Response.json(child);
    const page = new URL(url).searchParams.get('pageNo')!;
    pages.push(page);
    const items = page === '1' ? [{...item, marketId:3}, {...item, asin:'B08FSVQ24P'}] : [item];
    return Response.json({code:'OK', data:{pager:{total:21, items}}});
  });
  const result = await fetchSellerSpriteProductMonthly(asin,'US');
  assert.deepEqual(pages, ['1','2']);
  assert.deepEqual(result.productData?.child.trafficSource, {
    asin, marketId:1, keywords:20, counter:item.counter, organicKeywords:0, adKeywords:9, recommendedKeywords:0
  });
});

test('missing, ambiguous or invalid traffic never replaces product or monthly data', async t => {
  const item = {asin, marketId:1, keywords:4, counter:{ADS:2}};
  let items: unknown[] = [];
  t.mock.method(globalThis,'fetch',async (url:string) => {
    if (url.includes('chart-monthly')) return Response.json(parent);
    if (url.includes('amz-unit-trend')) return Response.json(child);
    return Response.json({code:'OK',data:{pager:{items}}});
  });
  for (items of [[], [item,item], [{...item,asin:'B08FSVQ24P'}], [{...item,marketId:2}],
    [{...item,keywords:-1}], [{...item,keywords:null}], [{...item,counter:{ADS:9}}]]) {
    const result = await fetchSellerSpriteProductMonthly(asin,'US');
    assert.equal(result.productData?.child.trafficSource, undefined);
    assert.equal(result.productData?.child.trafficUnavailable,true);
    assert.deepEqual(result.productData?.parent,parent.data);
    assert.ok(result.rowCount > 0);
  }
});
