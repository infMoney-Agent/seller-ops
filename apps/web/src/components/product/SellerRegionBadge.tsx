'use client';

import { cn } from '@/lib/utils';
import { countryCode } from '@/features/screening/product-display';

export interface SellerRegionBadgeProps {
  sellerRegion?: string | null;
  sellerName?: string | null;
  className?: string;
}

const REGION_ZH_DISPLAY =
  typeof Intl !== 'undefined' && typeof Intl.DisplayNames === 'function'
    ? new Intl.DisplayNames(['zh-CN'], { type: 'region' })
    : null;

function resolveRegionLabel(code: string, raw: string): string {
  if (!REGION_ZH_DISPLAY) return raw;
  try {
    return REGION_ZH_DISPLAY.of(code) || raw;
  } catch {
    return raw;
  }
}

export default function SellerRegionBadge({
  sellerRegion,
  sellerName,
  className
}: SellerRegionBadgeProps) {
  const raw = sellerRegion?.trim();
  if (!raw) return null;

  const code = countryCode(raw);
  const displayCode = code ?? raw;
  const fullName = code ? resolveRegionLabel(code, raw) : raw;
  const cleanSeller = sellerName?.trim();
  const tooltip = [
    `卖家所属地：${code && fullName !== code ? `${fullName}（${code}）` : fullName}`,
    cleanSeller ? `卖家：${cleanSeller}` : ''
  ]
    .filter(Boolean)
    .join(' · ');

  return (
    <span
      title={tooltip}
      aria-label={tooltip}
      className={cn(
        'inline-flex shrink-0 items-center gap-1 rounded border border-border/70 bg-muted/50 px-1.5 py-0.5 text-[11px] leading-none font-medium text-muted-foreground',
        className
      )}
    >
      {code ? (
        // eslint-disable-next-line @next/next/no-img-element
        <img
          src={`/images/flags/${code}.svg`}
          width={16}
          height={11}
          alt=''
          aria-hidden='true'
          loading='lazy'
          decoding='async'
          className='inline-block h-[11px] w-4 shrink-0 rounded-[1px] object-contain'
        />
      ) : null}
      <span className='tracking-tight'>{displayCode}</span>
    </span>
  );
}
