'use client';
import Image from 'next/image';
import { useEffect, useState } from 'react';
import { Icons } from '@/components/icons';
import { Dialog, DialogTrigger } from '@/components/ui/dialog';
import { cn } from '@/lib/utils';
import DataDialogContent from './DataDialogContent';

function normalizeImageUrl(url?: string | null): string | null {
  if (!url) return null;
  const trimmed = url.trim();
  return trimmed.startsWith('https://') || trimmed.startsWith('http://') ? trimmed : null;
}

export default function ProductImagePreview({
  asin,
  imageUrl,
  title,
  size = 72,
  className,
  triggerClassName,
  placeholderClassName,
  placeholderLabel,
  fallbackIconClassName
}: {
  asin: string;
  imageUrl?: string | null;
  title?: string | null;
  size?: number;
  className?: string;
  triggerClassName?: string;
  placeholderClassName?: string;
  placeholderLabel?: string;
  fallbackIconClassName?: string;
}) {
  const [open, setOpen] = useState(false);
  const [failed, setFailed] = useState(false);
  const safeUrl = normalizeImageUrl(imageUrl);
  const caption = (title && title.trim()) || asin;

  useEffect(() => {
    setFailed(false);
  }, [safeUrl]);

  if (!safeUrl || failed) {
    return (
      <div
        aria-label={failed ? '图片加载失败' : '暂无商品图片'}
        className={cn(
          'bg-muted/60 text-muted-foreground flex shrink-0 flex-col items-center justify-center gap-1 rounded-lg border',
          placeholderClassName || className || 'size-14'
        )}
      >
        <Icons.product
          aria-hidden='true'
          className={cn('size-5 opacity-60', fallbackIconClassName)}
        />
        {placeholderLabel ? (
          <span className='text-[10px] leading-tight'>
            {failed ? '图片加载失败' : placeholderLabel}
          </span>
        ) : null}
      </div>
    );
  }

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger
        type='button'
        aria-label={`查看大图 ${asin}`}
        title='点击查看大图'
        className={cn(
          'group/img relative block shrink-0 cursor-zoom-in rounded-lg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary',
          triggerClassName
        )}
      >
        <Image
          unoptimized
          width={size}
          height={size}
          src={safeUrl}
          alt=''
          loading='lazy'
          referrerPolicy='no-referrer'
          onError={() => setFailed(true)}
          className={cn(
            'block shrink-0 rounded-lg border bg-white object-contain p-0.5 transition-transform group-hover/img:scale-105 group-hover/img:border-primary/50',
            className || 'size-14'
          )}
        />
      </DialogTrigger>
      <DataDialogContent title={'商品主图 · ' + asin} description={caption}>
        <div className='flex min-h-full items-center justify-center'>
          <Image
            unoptimized
            width={800}
            height={800}
            src={safeUrl}
            alt={caption}
            className='max-h-[65vh] w-auto max-w-full rounded-lg border bg-white object-contain'
            referrerPolicy='no-referrer'
          />
        </div>
      </DataDialogContent>
    </Dialog>
  );
}
