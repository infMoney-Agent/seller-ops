import type { Product } from '../types';
import { cn } from '@/lib/utils';

export default function BilingualProductTitle({
  product,
  compact = false,
  singleLineSecondary = false,
  extraLines = false,
  className
}: {
  product: Pick<Product, 'title' | 'title_zh'>;
  compact?: boolean;
  singleLineSecondary?: boolean;
  extraLines?: boolean;
  className?: string;
}) {
  const original = product.title.trim();
  const translated = product.title_zh?.trim() || '';
  const chinese = /[\u3400-\u9fff]/u.test(translated) ? translated : '';
  const separateOriginal = original && original !== chinese;
  return (
    <div
      className={cn('min-w-0 space-y-0.5 text-left', className)}
      data-product-title
      data-bilingual={Boolean(chinese && separateOriginal)}
    >
      {chinese && (
        <p
          lang='zh-CN'
          className={cn(
            extraLines ? 'line-clamp-4' : 'line-clamp-2',
            'break-words leading-5',
            compact ? 'text-xs font-medium' : 'text-sm font-medium'
          )}
          title={chinese}
        >
          {chinese}
        </p>
      )}
      {separateOriginal && (
        <p
          lang={/[\u3400-\u9fff]/u.test(original) ? undefined : 'en'}
          className={cn(
            extraLines
              ? 'line-clamp-3'
              : singleLineSecondary && chinese
                ? 'line-clamp-1'
                : 'line-clamp-2',
            'break-words leading-4',
            chinese
              ? 'text-[11px] text-muted-foreground'
              : compact
                ? 'text-xs leading-5'
                : 'text-sm leading-5'
          )}
          title={original}
        >
          {original}
        </p>
      )}
    </div>
  );
}
