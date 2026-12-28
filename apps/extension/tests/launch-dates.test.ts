import assert from 'node:assert/strict';
import test from 'node:test';
import { availableDate, fetchLaunchDates } from '../src/adapters/sellersprite/launch-dates.js';

test('calendar day is stable for date literals and SellerSprite timestamps', () => {
  for (const v of ['2022-08-10', '2022/8/10', '2022-08-10 00:00:00', '2022-08-09T16:00:00Z',
    Date.UTC(2022, 7, 9, 16), String(Date.UTC(2022, 7, 9, 16) / 1000)]) {
    assert.equal(availableDate(v), '2022-08-10');
  }
  for (const v of ['2022-02-29', 0, 4, null, '2022-08', '2099-12-01', '', 'invalid']) {
    assert.equal(availableDate(v), undefined);
  }
});

test('one exact lookup per batch, no sibling/date guessing, stop on match', async t => {
  const asins = Array.from({length: 23}, (_, i) => 'B' + String(i).padStart(9, '0'));
  const calls = t.mock.method(globalThis, 'fetch', async (url: string, options: RequestInit) => {
    assert.equal(url, 'https://www.sellersprite.com/v3/api/competing-lookup');
    assert.equal(options.method, 'POST');
    assert.equal(options.credentials, 'include');
    assert.deepEqual(JSON.parse(String(options.body)).asins, asins);
    const items = asins.map(asin => ({asin, availableDate: '2022-08-10'}));
    return Response.json({ code: 'OK', data: { total: 130, items } });
  });
  const out = await fetchLaunchDates([...asins, asins[0].toLowerCase()], 'US');
  assert.equal(Object.keys(out.dates).length, 23);
  assert.equal(calls.mock.callCount(), 1);
  await assert.rejects(fetchLaunchDates(['bad'], 'US'));
  await assert.rejects(fetchLaunchDates(asins, 'DE'));
  assert.equal(calls.mock.callCount(), 1);
});

test('variants, contradictory days, age and cross-market data never backfill', async t => {
  t.mock.method(globalThis, 'fetch', async () => Response.json({code: 'OK', data: { items: [
    { asin: 'B09Q8F1XYZ', availableYear: 4, availableMonth: 4, availableDays: 1600 },
    { asin: 'B0B96BHXBM', availableDate: '2022-08-10', parentAsin: 'B09Q8F1XYZ' },
    { asin: 'B083SCJ8G8', availableDate: '2022-08-10', marketId: 3 },
    { asin: 'B000000001', availableDate: '2022-08-10' },
    { asin: 'B000000001', availableDate: '2022-08-11' }
  ] }}));
  assert.deepEqual((await fetchLaunchDates(['B09Q8F1XYZ','B083SCJ8G8','B000000001'], 'US')).dates, {});
});

test('quota and login responses are not retried or turned into dates', async t => {
  const calls = t.mock.method(globalThis, 'fetch', async () => new Response('', {status: 429}));
  await assert.rejects(fetchLaunchDates(['B09Q8F1XYZ'], 'US'), (e: any) => e.payload.code === 'RATE_LIMITED');
  assert.equal(calls.mock.callCount(), 1);
  calls.mock.mockImplementation(async () => new Response('', {status: 401}));
  await assert.rejects(fetchLaunchDates(['B09Q8F1XYZ'], 'US'), (e: any) => e.payload.code === 'LOGIN_REQUIRED');
});

test('one lookup supplies the exact child profile without inventing zero prices', async t => {
  const asin='B09Q8F1XYZ';
  const calls=t.mock.method(globalThis,'fetch',async()=>Response.json({code:'OK',data:{items:[
    {asin,marketId:1,title:'Test, item',parent:'B083SCJ8G8',price:'11.99',rating:4.7,reviews:3960,availableDate:'2022-08-10',sellerType:'FBA',sellerDto:{nation:'cn',phone:'private'},brand:'Demo',fba:3.7,variations:4,cookie:'private'},
    {asin:'B0B96BHXBM',price:0,rating:0,availableYear:4,availableMonth:4}
  ]}}));
  const result=await fetchLaunchDates([asin,'B0B96BHXBM'],'US');
  assert.equal(calls.mock.callCount(),1);
  const {listing,...profile}=result.profiles[asin];
  assert.deepEqual(profile,{title:'Test, item',parent_asin:'B083SCJ8G8',price:11.99,rating:4.7,review_count:3960,sellersprite_available_date:'2022-08-10',fulfillment:'FBA',seller_region:'CN'});
  assert.equal(listing?.brand,'Demo');
  assert.equal(listing?.fba,3.7);
  assert.equal(listing?.variations,4);
  assert.deepEqual(listing?.sellerDto,{nation:'cn'});
  assert.equal(listing?.cookie,undefined);
  assert.equal(result.profiles.B0B96BHXBM.price,undefined);
  assert.equal(result.profiles.B0B96BHXBM.sellersprite_available_date,undefined);
});
