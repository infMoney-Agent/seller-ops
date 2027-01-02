import { expect, test } from './_test-compat.mjs';
import { productImages } from '../src/features/screening/product-images';
import {
  buildProductSummaries,
  reviewCounts,
  computeStarStats
} from '../src/features/research/review-comparison';

test('Amazon thumbnails retain original image and avoid unrelated URLs', () => {
  const base = 'https://m.media-amazon.com/images/I/71aBc+Z';
  for (const src of [base + '.jpg', base + '._AC_SL1500_.jpg', base + '._AC_SX679_SY879_.jpg']) {
    expect(productImages(src, 72)).toEqual({
      thumbnail: base + '._AC_SL144_.jpg',
      original: base + '.jpg'
    });
  }
  expect(productImages(base + '._AC_US80_.jpg', 72).thumbnail).toBe(base + '._AC_US80_.jpg');
  for (const url of [
    base + '.jpg?signature=x',
    'https://other.example/images/I/AA.jpg',
    'https://m.media-amazon.com/logo.png'
  ]) {
    expect(productImages(url, 48)).toEqual({ original: url, thumbnail: url });
  }
});
test('review counts and star stats use the entire pool, independently of the page', () => {
  const buckets = [
    {
      asin: 'A',
      rating: 5,
      count: 10000,
      insightType: 'review',
      verifiedKnown: 5000,
      verifiedTrue: 3000
    },
    {
      asin: 'A',
      rating: 0,
      count: 1,
      insightType: 'pain_point',
      verifiedKnown: 0,
      verifiedTrue: 0
    },
    { asin: 'B', rating: 1, count: 12, insightType: 'review', verifiedKnown: 0, verifiedTrue: 0 }
  ];
  expect(reviewCounts(buckets).all).toBe(10013);
  expect(reviewCounts(buckets, 'A').pain).toBe(1);
  expect(computeStarStats(buckets).rated).toBe(10012);
  const [a] = buildProductSummaries(
    [{ asin: 'A', label: 'A' }],
    [{ competitorAsin: 'A', insightType: 'pain_point' }],
    buckets
  );
  expect(a.rawCount).toBe(10000);
  expect(a.totalItems).toBe(10001);
  expect(a.stars.fiveStarPct).toBe(100);
  expect(a.stars.vpTrue).toBe(3000);
});
