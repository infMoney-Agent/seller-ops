'use client';
import type { ReactNode } from 'react';
import { cn } from '@/lib/utils';
import AsinTools, { ParentAsinBadge } from '@/features/screening/components/AsinTools';
import ProductImagePreview from '@/features/screening/components/ProductImagePreview';
import AsinHeaderCopyButton from './AsinHeaderCopyButton';
import SellerRegionBadge from './SellerRegionBadge';

export { AsinHeaderCopyButton, AsinTools, ParentAsinBadge, ProductImagePreview, SellerRegionBadge };

export type ProductIdentityVariant = 'standard' | 'compact' | 'header' | 'card';

export interface ProductIdentityProps {
  asin: string;
  marketplace?: string | null;
  imageUrl?: string | null;
  titleZh?: string | null;
  titleEn?: string | null;
  /** 兼容旧单语字段：含中文时补齐中文标题，否则作为英文原标题兜底 */
  title?: string | null;
  parentAsin?: string | null;
  showParentAsin?: boolean;
  /** 无中文翻译时在中文位显示 '-' 占位，默认 true */
  showDashWhenNoZh?: boolean;
  variant?: ProductIdentityVariant;
  /** 曲线/对比色点 */
  dotColor?: string;
  /** 点击 ASIN 时的回调（如打开详情抽屉） */
  onAsinClick?: () => void;
  asinTitle?: string;
  /** 紧跟 ASIN 与操作按钮之后的徽标/状态标签 */
  badges?: ReactNode;
  /** 卖家所属国家/地区（显式传入时才展示，用于竞争格局与选品对比场景） */
  sellerRegion?: string | null;
  /** 卖家名称（仅用于悬停提示补充） */
  sellerName?: string | null;
  /** 紧跟中文标题行的额外操作（如「一键翻译」按钮） */
  titleExtra?: ReactNode;
  /** 主图下方的额外控件（如父体折叠按钮） */
  imageFooter?: ReactNode;
  className?: string;
}

const HAS_CJK_RE = /[\u3400-\u9fff]/u;

const VARIANT_CONFIG: Record<
  ProductIdentityVariant,
  {
    imgSize: number;
    imgClass: string;
    placeholderClass: string;
    radiusClass: string;
    iconClass: string;
    placeholderLabel?: string;
    asinClass: string;
    zhClass: string;
    enClass: string;
    gapClass: string;
  }
> = {
  standard: {
    imgSize: 56,
    imgClass: 'size-14 rounded-lg p-0.5',
    placeholderClass: 'size-14 gap-1 rounded-lg',
    radiusClass: 'rounded-lg',
    iconClass: 'size-5',
    placeholderLabel: '无主图',
    asinClass: 'text-xs font-semibold',
    zhClass: 'text-xs font-medium leading-5 line-clamp-2',
    enClass: 'text-[11px] leading-4 text-muted-foreground line-clamp-1',
    gapClass: 'gap-2.5'
  },
  header: {
    imgSize: 56,
    imgClass: 'size-14 rounded-lg p-0.5',
    placeholderClass: 'size-14 gap-1 rounded-lg',
    radiusClass: 'rounded-lg',
    iconClass: 'size-5',
    placeholderLabel: '无主图',
    asinClass: 'text-sm font-bold',
    zhClass: 'text-xs font-medium leading-5 line-clamp-1',
    enClass: 'text-[11px] leading-4 text-muted-foreground line-clamp-1',
    gapClass: 'gap-3'
  },
  card: {
    imgSize: 48,
    imgClass: 'size-12 rounded-md p-0.5',
    placeholderClass: 'size-12 gap-0.5 rounded-md',
    radiusClass: 'rounded-md',
    iconClass: 'size-4',
    placeholderLabel: '无主图',
    asinClass: 'text-xs font-semibold',
    zhClass: 'text-xs font-medium leading-4 line-clamp-1',
    enClass: 'text-[11px] leading-4 text-muted-foreground line-clamp-1',
    gapClass: 'gap-2.5'
  },
  compact: {
    imgSize: 44,
    imgClass: 'size-11 rounded-md p-0.5',
    placeholderClass: 'size-11 gap-0.5 rounded-md',
    radiusClass: 'rounded-md',
    iconClass: 'size-4',
    asinClass: 'text-xs font-semibold',
    zhClass: 'text-xs font-medium leading-4 line-clamp-1',
    enClass: 'text-[11px] leading-4 text-muted-foreground line-clamp-1',
    gapClass: 'gap-2'
  }
};

export function resolveBilingualTitles(input: {
  titleZh?: string | null;
  titleEn?: string | null;
  title?: string | null;
}): { zh: string; en: string } {
  const rawZh = input.titleZh?.trim() || '';
  const rawEn = input.titleEn?.trim() || '';
  const rawFallback = input.title?.trim() || '';

  let zh = HAS_CJK_RE.test(rawZh) ? rawZh : '';
  if (!zh && rawFallback && HAS_CJK_RE.test(rawFallback)) {
    zh = rawFallback;
  }

  let en = rawEn;
  if (!en && rawFallback && rawFallback !== zh) {
    en = rawFallback;
  }
  if (!en && rawZh && !HAS_CJK_RE.test(rawZh)) {
    en = rawZh;
  }
  if (en && en === zh) {
    en = '';
  }

  return { zh, en };
}

export default function ProductIdentity({
  asin,
  marketplace,
  imageUrl,
  titleZh,
  titleEn,
  title,
  parentAsin,
  showParentAsin = false,
  showDashWhenNoZh = true,
  variant = 'compact',
  dotColor,
  onAsinClick,
  asinTitle,
  badges,
  sellerRegion,
  sellerName,
  titleExtra,
  imageFooter,
  className
}: ProductIdentityProps) {
  const cfg = VARIANT_CONFIG[variant];
  const cleanAsin = asin.trim();
  const { zh, en } = resolveBilingualTitles({ titleZh, titleEn, title });
  const previewTitle = zh || en || cleanAsin;
  const showZhRow = Boolean(zh) || showDashWhenNoZh;
  const showEnRow = Boolean(en);

  return (
    <div className={cn('flex min-w-0 items-start', cfg.gapClass, className)}>
      <div className='flex shrink-0 flex-col items-center gap-1'>
        <ProductImagePreview
          asin={cleanAsin}
          imageUrl={imageUrl}
          title={previewTitle}
          size={cfg.imgSize}
          className={cfg.imgClass}
          triggerClassName={cfg.radiusClass}
          placeholderClassName={cfg.placeholderClass}
          placeholderLabel={cfg.placeholderLabel}
          fallbackIconClassName={cfg.iconClass}
        />
        {imageFooter}
      </div>

      <div className='min-w-0 flex-1 space-y-0.5 text-left'>
        <div className='flex flex-wrap items-center gap-1.5'>
          {dotColor ? (
            <span
              aria-hidden='true'
              className='size-2.5 shrink-0 rounded-full'
              style={{ backgroundColor: dotColor }}
            />
          ) : null}
          {onAsinClick ? (
            <button
              type='button'
              className={cn(
                'break-all font-mono tracking-tight underline-offset-4 hover:underline',
                cfg.asinClass
              )}
              title={asinTitle}
              onClick={onAsinClick}
            >
              {cleanAsin || '—'}
            </button>
          ) : (
            <span className={cn('break-all font-mono tracking-tight', cfg.asinClass)}>
              {cleanAsin || '—'}
            </span>
          )}
          {cleanAsin ? <AsinTools asin={cleanAsin} marketplace={marketplace} /> : null}
          {sellerRegion ? (
            <SellerRegionBadge sellerRegion={sellerRegion} sellerName={sellerName} />
          ) : null}
          {badges}
        </div>

        {showZhRow ? (
          <div className='flex items-center gap-1.5'>
            <p
              lang={zh ? 'zh-CN' : undefined}
              className={cn(
                'min-w-0 flex-1 break-words',
                cfg.zhClass,
                zh ? 'text-foreground' : 'text-muted-foreground font-normal'
              )}
              title={zh || '暂无中文标题'}
            >
              {zh || '-'}
            </p>
            {titleExtra}
          </div>
        ) : null}

        {showEnRow ? (
          <p
            lang={HAS_CJK_RE.test(en) ? undefined : 'en'}
            className={cn('break-words', cfg.enClass)}
            title={en}
          >
            {en}
          </p>
        ) : null}

        {showParentAsin && parentAsin ? <ParentAsinBadge parentAsin={parentAsin} /> : null}
      </div>
    </div>
  );
}
