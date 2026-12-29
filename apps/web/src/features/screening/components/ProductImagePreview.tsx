'use client';
import Image from 'next/image';
import { useEffect, useId, useRef, useState, type PointerEvent as ReactPointerEvent } from 'react';
import { Icons } from '@/components/icons';
import { cn } from '@/lib/utils';
import { Button } from './shared';

const AMAZON_IMAGE_HOSTS = new Set([
  'm.media-amazon.com',
  'images-na.ssl-images-amazon.com',
  'images-eu.ssl-images-amazon.com',
  'images-fe.ssl-images-amazon.com'
]);

const AMAZON_SIZE_MODIFIER_RE = /\._(?:AC_)?(?:SL|SX|SY|US|UX|UY)(\d+)_(?=\.[a-zA-Z0-9]+$)/;

function normalizeImageUrl(url?: string | null): string | null {
  if (!url) return null;
  const trimmed = url.trim();
  return trimmed.startsWith('https://') || trimmed.startsWith('http://') ? trimmed : null;
}

function toThumbnailImageUrl(url: string, displaySize: number): string {
  try {
    const parsed = new URL(url);
    if (!AMAZON_IMAGE_HOSTS.has(parsed.hostname.toLowerCase())) return url;
    const match = AMAZON_SIZE_MODIFIER_RE.exec(parsed.pathname);
    if (!match) return url;
    const targetPx = Math.min(300, Math.max(160, Math.ceil(displaySize * 2)));
    const currentPx = Number(match[1]);
    if (!Number.isFinite(currentPx) || currentPx <= targetPx) return url;
    parsed.pathname = parsed.pathname.replace(AMAZON_SIZE_MODIFIER_RE, `._AC_US${targetPx}_`);
    return parsed.toString();
  } catch {
    return url;
  }
}

function isPointerOutside(event: ReactPointerEvent<HTMLDialogElement>, dialog: HTMLDialogElement) {
  const rect = dialog.getBoundingClientRect();
  return (
    event.clientX < rect.left ||
    event.clientX > rect.right ||
    event.clientY < rect.top ||
    event.clientY > rect.bottom
  );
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
  const [useOriginalThumb, setUseOriginalThumb] = useState(false);
  const dialogRef = useRef<HTMLDialogElement>(null);
  const pressedOutsideRef = useRef(false);
  const titleId = useId();
  const descId = useId();
  const safeUrl = normalizeImageUrl(imageUrl);
  const thumbUrl = safeUrl && !useOriginalThumb ? toThumbnailImageUrl(safeUrl, size) : safeUrl;
  const caption = (title && title.trim()) || asin;

  useEffect(() => {
    setFailed(false);
    setUseOriginalThumb(false);
  }, [safeUrl]);

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!open || !dialog) return;
    if (!dialog.open) {
      dialog.showModal();
    }
    return () => {
      if (dialog.open) {
        dialog.close();
      }
    };
  }, [open]);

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

  const dialogTitle = '商品主图 · ' + asin;

  return (
    <>
      {/* ui-guard-ignore: thumbnail zoom preview trigger */}
      <button
        type='button'
        aria-label={`查看大图 ${asin}`}
        title='点击查看大图'
        onClick={(event) => {
          event.stopPropagation();
          setOpen(true);
        }}
        className={cn(
          'group/img relative block shrink-0 cursor-zoom-in rounded-lg focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary',
          triggerClassName
        )}
      >
        <Image
          unoptimized
          width={size}
          height={size}
          src={thumbUrl || safeUrl}
          alt=''
          loading='lazy'
          decoding='async'
          referrerPolicy='no-referrer'
          onError={() => {
            if (!useOriginalThumb && thumbUrl && thumbUrl !== safeUrl) {
              setUseOriginalThumb(true);
              return;
            }
            setFailed(true);
          }}
          className={cn(
            'block shrink-0 rounded-lg border bg-white object-contain p-0.5 transition-transform group-hover/img:scale-105 group-hover/img:border-primary/50',
            className || 'size-14'
          )}
        />
      </button>

      {open ? (
        <dialog
          ref={dialogRef}
          aria-labelledby={titleId}
          aria-describedby={descId}
          {...({ closedby: 'any' } as Record<string, string>)}
          onCancel={(event) => {
            event.stopPropagation();
            event.preventDefault();
            setOpen(false);
          }}
          onClose={(event) => {
            event.stopPropagation();
            if (dialogRef.current) dialogRef.current.returnValue = '';
            setOpen(false);
          }}
          onPointerDown={(event) => {
            if (
              typeof HTMLDialogElement !== 'undefined' &&
              'closedBy' in HTMLDialogElement.prototype
            ) {
              return;
            }
            const dialog = dialogRef.current;
            pressedOutsideRef.current = Boolean(dialog && isPointerOutside(event, dialog));
          }}
          onPointerUp={(event) => {
            if (
              typeof HTMLDialogElement !== 'undefined' &&
              'closedBy' in HTMLDialogElement.prototype
            ) {
              return;
            }
            const dialog = dialogRef.current;
            if (pressedOutsideRef.current && dialog && isPointerOutside(event, dialog)) {
              setOpen(false);
            }
            pressedOutsideRef.current = false;
          }}
          className={cn(
            'm-auto h-[min(80dvh,48rem)] w-[calc(100%-2rem)] max-w-2xl flex-col overflow-hidden rounded-xl border bg-background p-0 text-foreground shadow-2xl',
            'overscroll-contain backdrop:overflow-hidden backdrop:overscroll-contain backdrop:bg-black/50',
            'open:flex'
          )}
        >
          <header className='flex shrink-0 items-start justify-between gap-4 border-b px-5 py-4'>
            <div className='min-w-0 space-y-1'>
              <h2 id={titleId} className='text-base leading-none font-medium'>
                {dialogTitle}
              </h2>
              <p id={descId} className='line-clamp-2 break-words text-sm text-muted-foreground'>
                {caption}
              </p>
            </div>
            <Button
              type='button'
              size='sm'
              variant='ghost'
              className='shrink-0'
              aria-label={'关闭' + dialogTitle}
              onClick={() => setOpen(false)}
            >
              关闭
            </Button>
          </header>
          <div
            data-data-dialog-body
            className='min-h-0 flex-1 overflow-auto overscroll-contain p-5 [scrollbar-gutter:stable]'
          >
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
          </div>
        </dialog>
      ) : null}
    </>
  );
}
