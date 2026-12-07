'use client';
import { useEffect, useRef, useState } from 'react';
import { Icons } from '@/components/icons';
import { Button } from './shared';

let lastCopyFeedback = '';

function legacyCopy(text: string): boolean {
  if (typeof document === 'undefined') return false;
  const previousFocus = document.activeElement;
  const field = Object.assign(document.createElement('textarea'), { value: text });
  field.setAttribute('readonly', '');
  field.style.cssText = 'position:fixed;inset-block-start:0;opacity:0;pointer-events:none';
  document.body.append(field);
  field.select();
  try {
    return document.execCommand('copy');
  } catch {
    return false;
  } finally {
    field.remove();
    if (previousFocus instanceof HTMLElement) previousFocus.focus({ preventScroll: true });
  }
}

const AMAZON_DOMAINS: Record<string, string> = {
  US: 'amazon.com',
  UK: 'amazon.co.uk',
  DE: 'amazon.de',
  FR: 'amazon.fr',
  ES: 'amazon.es',
  IT: 'amazon.it',
  JP: 'amazon.co.jp',
  CA: 'amazon.ca'
};

export function amazonProductUrl(asin: string, marketplace?: string | null): string {
  const domain = (marketplace && AMAZON_DOMAINS[marketplace.toUpperCase()]) || 'amazon.com';
  return `https://www.${domain}/dp/${encodeURIComponent(asin)}`;
}

export function ParentAsinBadge({
  parentAsin,
  className
}: {
  parentAsin?: string | null;
  className?: string;
}) {
  const [status, setStatus] = useState<'idle' | 'copied' | 'error'>('idle');
  const [announcement, setAnnouncement] = useState('');
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const value = parentAsin?.trim() || '';

  useEffect(() => {
    return () => {
      if (timerRef.current) clearTimeout(timerRef.current);
    };
  }, []);

  if (!value) {
    return (
      <span className={`font-mono text-[11px] text-muted-foreground ${className || ''}`}>
        父体 —
      </span>
    );
  }

  function report(ok: boolean) {
    if (timerRef.current) clearTimeout(timerRef.current);
    let text = ok ? '父体 ASIN 已复制' : '复制失败，请手动选择';
    if (text === lastCopyFeedback) text += '\u00A0';
    lastCopyFeedback = text;
    setStatus(ok ? 'copied' : 'error');
    setAnnouncement('');
    requestAnimationFrame(() => setAnnouncement(text));
    timerRef.current = setTimeout(() => {
      setStatus('idle');
      setAnnouncement('');
    }, 1800);
  }

  return (
    <span
      className={`inline-flex max-w-full items-center gap-0.5 font-mono text-[11px] text-muted-foreground ${className || ''}`}
      title={`父体 ${value}`}
    >
      <span className='truncate'>父体 {value}</span>
      <Button
        type='button'
        size='sm'
        variant='ghost'
        data-copied={status === 'copied' ? '' : undefined}
        data-failed={status === 'error' ? '' : undefined}
        className='min-h-6 min-w-6 h-6 w-6 shrink-0 p-0'
        aria-label={`复制父体 ASIN ${value}`}
        title={status === 'copied' ? '已复制父体 ASIN' : '复制父体 ASIN'}
        onClick={async () => {
          try {
            if (navigator.clipboard?.writeText) {
              await navigator.clipboard.writeText(value);
              report(true);
              return;
            }
          } catch {
            // Fall through to synchronous execCommand fallback for non-HTTPS HTTP origins.
          }
          report(legacyCopy(value));
        }}
      >
        {status === 'copied' ? (
          <Icons.check aria-hidden='true' className='size-3 text-emerald-600' />
        ) : (
          <Icons.ecomCopy aria-hidden='true' className='text-muted-foreground size-3' />
        )}
      </Button>
      <span
        role='status'
        className={
          status === 'error'
            ? 'text-destructive text-xs opacity-100 transition-opacity'
            : 'sr-only opacity-100'
        }
      >
        {announcement}
      </span>
    </span>
  );
}

export default function AsinTools({
  asin,
  marketplace
}: {
  asin: string;
  marketplace?: string | null;
}) {
  const [status, setStatus] = useState<'idle' | 'copied' | 'error'>('idle');
  const [announcement, setAnnouncement] = useState('');
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    return () => {
      if (timerRef.current) clearTimeout(timerRef.current);
    };
  }, []);

  function report(ok: boolean) {
    if (timerRef.current) clearTimeout(timerRef.current);
    let text = ok ? 'ASIN 已复制' : '复制失败，请手动选择 ASIN';
    if (text === lastCopyFeedback) text += '\u00A0';
    lastCopyFeedback = text;
    setStatus(ok ? 'copied' : 'error');
    setAnnouncement('');
    requestAnimationFrame(() => setAnnouncement(text));
    timerRef.current = setTimeout(() => {
      setStatus('idle');
      setAnnouncement('');
    }, 1800);
  }

  return (
    <span className='relative inline-flex items-center gap-0.5'>
      <Button
        type='button'
        size='sm'
        variant='ghost'
        data-copied={status === 'copied' ? '' : undefined}
        data-failed={status === 'error' ? '' : undefined}
        className='min-h-6 min-w-6 h-6 w-6 p-0'
        aria-label={`复制 ASIN ${asin}`}
        title={status === 'copied' ? '已复制 ASIN' : '复制 ASIN'}
        onClick={async () => {
          try {
            if (navigator.clipboard?.writeText) {
              await navigator.clipboard.writeText(asin);
              report(true);
              return;
            }
          } catch {
            // Fall through to synchronous execCommand fallback for non-HTTPS HTTP origins.
          }
          report(legacyCopy(asin));
        }}
      >
        {status === 'copied' ? (
          <Icons.check aria-hidden='true' className='size-3.5 text-emerald-600' />
        ) : (
          <Icons.ecomCopy aria-hidden='true' className='text-muted-foreground size-3.5' />
        )}
      </Button>
      <span
        role='status'
        className={
          status === 'error'
            ? 'text-destructive text-xs opacity-100 transition-opacity'
            : 'sr-only opacity-100'
        }
      >
        {announcement}
      </span>
      <a
        href={amazonProductUrl(asin, marketplace)}
        target='_blank'
        rel='noopener noreferrer'
        aria-label={`在 Amazon 查看 ${asin}`}
        title='在 Amazon 查看'
        className='text-muted-foreground hover:bg-muted hover:text-foreground inline-flex min-h-6 min-w-6 size-6 items-center justify-center rounded-md transition-colors'
      >
        <Icons.externalLink aria-hidden='true' className='size-3.5' />
      </a>
    </span>
  );
}
