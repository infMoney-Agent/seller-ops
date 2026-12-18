'use client';
import type { ReactNode } from 'react';
import { cn } from '@/lib/utils';
import type { Product } from '../types';
import { childSales } from '../sales';
import AsinTools, { ParentAsinBadge } from './AsinTools';
import { Badge, formatMoney } from './shared';
import BilingualProductTitle from './BilingualProductTitle';
import ProductImagePreview from './ProductImagePreview';

function size(p: Product, packaging = false) {
  const dimensions = packaging
    ? [p.package_length_cm, p.package_width_cm, p.package_height_cm]
    : [p.product_length_cm, p.product_width_cm, p.product_height_cm];
  return dimensions.every((v) => v != null)
    ? dimensions
        .map((v) => Number(v).toLocaleString('zh-CN', { maximumFractionDigits: 2 }))
        .join(' × ') + ' cm'
    : (packaging
        ? p.package_dimensions || p.package_dimensions_original
        : p.product_dimensions || p.product_dimensions_original) || '—';
}
export default function ReviewProductCard({
  product: p,
  compact = false,
  row = false,
  asinActions,
  imageFooter,
  onOpenReview,
  checked,
  disabled = false,
  onCheck,
  children
}: {
  product: Product;
  compact?: boolean;
  row?: boolean;
  asinActions?: ReactNode;
  imageFooter?: ReactNode;
  onOpenReview?: (product: Product) => void;
  checked?: boolean;
  disabled?: boolean;
  onCheck?: (checked: boolean) => void;
  children?: ReactNode;
}) {
  const asinHeading = onOpenReview ? (
    // ui-guard-ignore: inline ASIN text trigger
    <button
      type='button'
      className='break-all font-mono text-xs font-semibold tracking-tight underline-offset-4 hover:underline'
      title='打开商品复核抽屉'
      onClick={() => onOpenReview(p)}
    >
      {p.asin}
    </button>
  ) : (
    <span className='font-mono text-xs font-semibold'>{p.asin}</span>
  );
  if (row) {
    return (
      <article
        data-review-product={p.asin}
        data-review-row
        className={cn(
          '@container/card grid min-w-0 grid-cols-[1.25rem_3.5rem_minmax(0,1fr)] items-start gap-3 border-b bg-background px-3 py-3 last:border-b-0 hover:bg-muted/20',
          checked && 'bg-primary/5'
        )}
      >
        <input
          type='checkbox'
          className='mt-5 size-4 accent-primary'
          checked={Boolean(checked)}
          disabled={disabled}
          onChange={(event) => onCheck?.(event.target.checked)}
          aria-label={'勾选 ' + p.asin}
        />
        <div className='flex w-14 shrink-0 flex-col items-center gap-1.5'>
          <ProductImagePreview
            asin={p.asin}
            imageUrl={p.image_url}
            title={p.title_zh || p.title}
            size={56}
            className='size-14 rounded-md'
            triggerClassName='rounded-md'
            placeholderClassName='size-14 rounded-md'
          />
          {imageFooter}
        </div>
        <div className='grid min-w-0 items-center gap-3 @2xl/card:grid-cols-[minmax(0,1fr)_minmax(12rem,0.8fr)]'>
          <div className='min-w-0 space-y-1'>
            <div className='flex flex-wrap items-center gap-1.5'>
              <h4>{asinHeading}</h4>
              <AsinTools asin={p.asin} />
              {asinActions}
              <Badge value={p.review_status} />
            </div>
            {onOpenReview ? (
              // ui-guard-ignore: inline product title text trigger
              <button
                type='button'
                aria-label={`打开 ${p.asin} 商品复核抽屉`}
                className='block w-full text-left hover:text-primary focus-visible:outline-2 focus-visible:outline-primary'
                title='打开商品复核抽屉'
                onClick={() => onOpenReview(p)}
              >
                <BilingualProductTitle product={p} />
              </button>
            ) : (
              <BilingualProductTitle product={p} />
            )}
            <div className='flex flex-wrap items-center gap-x-1.5 gap-y-0.5 text-xs text-muted-foreground'>
              <ParentAsinBadge parentAsin={p.parent_asin} />
              {p.stat_month ? <span>· {p.stat_month}</span> : null}
            </div>
            {p.review_reason && (
              <p className='line-clamp-2 break-words text-xs text-muted-foreground'>
                原因：{p.review_reason}
              </p>
            )}
          </div>
          <dl className='grid min-w-0 grid-cols-2 gap-x-3 gap-y-1.5 text-xs @3xl/card:grid-cols-3'>
            {(
              [
                ['价格 USD', formatMoney(p.price_usd)],
                ['子体销量', childSales(p)],
                ['商品尺寸', size(p)],
                ['包装尺寸', size(p, true)],
                [
                  '材质 / 重量',
                  (p.material || '—') +
                    ' / ' +
                    (p.weight_g != null ? Number(p.weight_g).toLocaleString('zh-CN') + ' g' : '—')
                ],
                [
                  '卖家',
                  (p.seller_name || p.seller_id || '—') +
                    (p.seller_region ? ' · ' + p.seller_region : '')
                ]
              ] as const
            ).map(([label, value]) => (
              <div key={label} className='min-w-0'>
                <dt className='text-[11px] text-muted-foreground'>{label}</dt>
                <dd className='break-words leading-5'>{value}</dd>
              </div>
            ))}
          </dl>
        </div>
      </article>
    );
  }
  return (
    <article
      data-review-product={p.asin}
      className={cn(
        '@container/card min-w-0 rounded-xl border bg-background p-4 transition-colors',
        checked && 'border-primary bg-primary/5 ring-1 ring-primary/20'
      )}
    >
      {onCheck && (
        <div className='mb-3 flex items-center justify-between gap-2'>
          <label className='flex min-h-10 cursor-pointer items-center gap-2 text-sm'>
            <input
              type='checkbox'
              className='size-4 accent-primary'
              checked={Boolean(checked)}
              disabled={disabled}
              onChange={(e) => onCheck(e.target.checked)}
              aria-label={'勾选 ' + p.asin}
            />
            {p.review_status !== 'pending' ? '已有人工结论' : '选择商品'}
          </label>
          <Badge value={p.review_status} />
        </div>
      )}
      <div
        className={cn(
          'grid min-w-0 gap-3',
          compact ? 'grid-cols-[4rem_minmax(0,1fr)]' : '@lg/card:grid-cols-[9rem_minmax(0,1fr)]'
        )}
      >
        <ProductImagePreview
          asin={p.asin}
          imageUrl={p.image_url}
          title={p.title_zh || p.title}
          size={compact ? 64 : 160}
          className={cn(compact ? 'size-16' : 'aspect-square w-36 max-w-full')}
          placeholderClassName={cn(compact ? 'size-16' : 'size-36')}
          placeholderLabel={compact ? undefined : '暂无图片'}
        />
        <div className='min-w-0 space-y-2'>
          <div className='flex flex-wrap items-center gap-1.5'>
            <h4>{asinHeading}</h4>
            <AsinTools asin={p.asin} />
            {!onCheck && <Badge value={p.review_status} />}
          </div>
          {onOpenReview ? (
            // ui-guard-ignore: inline product title text trigger
            <button
              type='button'
              aria-label={`打开 ${p.asin} 商品复核抽屉`}
              className='block w-full text-left hover:text-primary focus-visible:outline-2 focus-visible:outline-primary'
              title='打开商品复核抽屉'
              onClick={() => onOpenReview(p)}
            >
              <BilingualProductTitle product={p} compact={compact} />
            </button>
          ) : (
            <BilingualProductTitle product={p} compact={compact} />
          )}
          {compact && <ParentAsinBadge parentAsin={p.parent_asin} />}
          {!compact && (
            <dl className='grid grid-cols-2 gap-x-4 gap-y-2 text-xs @xl/card:grid-cols-3'>
              {(
                [
                  ['价格 USD', formatMoney(p.price_usd)],
                  ['子体销量', childSales(p)],
                  ['材质', p.material || '—'],
                  ['商品尺寸', size(p)],
                  ['包装尺寸', size(p, true)],
                  [
                    '商品重量',
                    p.weight_g != null ? Number(p.weight_g).toLocaleString('zh-CN') + ' g' : '—'
                  ],
                  ['卖家', p.seller_name || p.seller_id || '—'],
                  ['卖家地区', p.seller_region || '—']
                ] as const
              ).map(([label, value]) => (
                <div key={label} className='min-w-0'>
                  <dt className='text-muted-foreground'>{label}</dt>
                  <dd className='mt-0.5 break-words'>{value}</dd>
                </div>
              ))}
              <div className='min-w-0'>
                <dt className='text-muted-foreground'>父体</dt>
                <dd className='mt-0.5'>
                  <ParentAsinBadge parentAsin={p.parent_asin} />
                </dd>
              </div>
            </dl>
          )}
          {p.review_reason && (
            <p className='break-words text-xs leading-relaxed text-muted-foreground'>
              原因：{p.review_reason}
            </p>
          )}
          {p.review_note && !compact && (
            <p className='text-xs text-muted-foreground'>备注：{p.review_note}</p>
          )}
        </div>
      </div>
      {children && (
        <footer className='mt-3 flex flex-wrap items-center gap-2 border-t pt-3'>{children}</footer>
      )}
    </article>
  );
}
