import { create } from '@bufbuild/protobuf';
import { test, expect } from './_test-compat.mjs';
import {
  ProductSchema,
  ReviewInputSchema,
  PageProductSchema
} from '../src/gen/sellerops/screening/v1/screening_pb';
import { fromLegacyRPCJSON, legacyRPCJSON } from '../src/lib/rpc-compat';
test('products preserve nullable, absent, empty lists, enum and decimal spelling', () => {
  const original = {
    id: 'product',
    asin: 'B0TEST0001',
    review_status: 'kept',
    review_revision: 7,
    price_usd: '19.990000',
    title_zh: null,
    family_items: [],
    profit_output: { state: 'ready', formula_version: 'v1', margin: '0.123456', roi: null },
    specs: { 尺寸: '60 x 84 inches' },
    future: { zero: 0, empty: null }
  };
  expect(legacyRPCJSON(ProductSchema, fromLegacyRPCJSON(ProductSchema, original))).toEqual(
    original
  );
});
test('commands preserve explicit null, zero revision, and unknown compatibility fields', () => {
  const original = {
    expected_review_revision: 0,
    status: 'excluded',
    note: '',
    reason: '无优势',
    expected_monthly_revision: null
  };
  expect(legacyRPCJSON(ReviewInputSchema, fromLegacyRPCJSON(ReviewInputSchema, original))).toEqual(
    original
  );
});
test('unsafe JSON integers are rejected when returning counts and revisions', () => {
  const msg = create(PageProductSchema, {
    items: [],
    total: 9007199254740993n,
    page: 1,
    pageSize: 50
  });
  expect(() => legacyRPCJSON(PageProductSchema, msg)).toThrow();
});

import {
  SessionProfileSchema,
  ProductListResultSchema,
  InvitationInspectionSchema
} from '../src/gen/sellerops/auth/v1/auth_pb';
import { ListingResultSchema, ReviewResultSchema } from '../src/gen/sellerops/ecom/v1/ecom_pb';
test('auth retains legacy camelCase and product snake_case names', () => {
  for (const [schema, value] of [
    [
      SessionProfileSchema,
      { id: 1, emailVerified: false, workspaceId: 2, role: 'owner', workspaces: [] }
    ],
    [
      ProductListResultSchema,
      { success: true, total_products: 0, offset: 0, limit: 10, products: [] }
    ],
    [
      InvitationInspectionSchema,
      {
        companyName: '公司',
        emailHint: 'a***@example.com',
        organization: 'org',
        expiresAt: '2026-08-01T03:04:05.123456+08:00'
      }
    ]
  ])
    expect(legacyRPCJSON(schema, fromLegacyRPCJSON(schema, value))).toEqual(value);
});
test('ecom integer maps and AI extension objects retain legacy values', () => {
  for (const [schema, value] of [
    [
      ListingResultSchema,
      {
        title: 'Title',
        bullet_points: [],
        character_counts: { title: 5, description: 0 },
        seo_score: 8.5
      }
    ],
    [
      ReviewResultSchema,
      {
        asin: 'B0TEST0001',
        total_reviews: 2,
        rating_distribution: { 5: 2 },
        avg_rating: 5,
        top_pain_points: [{ theme: 'size', quotes: ['example'] }],
        summary: '摘要'
      }
    ]
  ])
    expect(legacyRPCJSON(schema, fromLegacyRPCJSON(schema, value))).toEqual(value);
});

test('legacy revision type checks remain strict instead of accepting string revisions', () => {
  const original = { expected_review_revision: '3', status: 'excluded', reason: '无优势' };
  expect(legacyRPCJSON(ReviewInputSchema, fromLegacyRPCJSON(ReviewInputSchema, original))).toEqual(
    original
  );
});

test('historical numeric strings retain their original JSON types', () => {
  for (const [schema, value] of [
    [PageProductSchema, { items: [], total: '9007199254740993', page: 1, page_size: 50 }],
    [ReviewResultSchema, { avg_rating: '4.50', total_reviews: '12' }]
  ])
    expect(legacyRPCJSON(schema, fromLegacyRPCJSON(schema, value))).toEqual(value);
});
