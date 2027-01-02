'use client';

import { useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import { Icons } from '@/components/icons';
import { Button } from '@/components/ui/button';
import { copyTextToClipboard } from '@/lib/clipboard';
import { cn } from '@/lib/utils';

let lastCopyAnnouncement = '';

function normalizeAsins(values?: readonly (string | null | undefined)[]): string[] {
  if (!values || values.length === 0) return [];
  const seen = new Set<string>();
  const result: string[] = [];
  for (const raw of values) {
    const cleaned = raw?.trim();
    if (!cleaned || seen.has(cleaned)) continue;
    seen.add(cleaned);
    result.push(cleaned);
  }
  return result;
}

export interface AsinHeaderCopyButtonProps {
  /** 当前表格全部行的 ASIN 列表 */
  allAsins: readonly (string | null | undefined)[];
  /** 当前表格已选行的 ASIN 列表；未传入时表示该表格无行选择，点击直接复制全部 */
  selectedAsins?: readonly (string | null | undefined)[];
  selectedLabel?: string;
  allLabel?: string;
  className?: string;
}

export default function AsinHeaderCopyButton({
  allAsins,
  selectedAsins,
  selectedLabel = '复制已选 ASIN',
  allLabel = '复制全部 ASIN',
  className
}: AsinHeaderCopyButtonProps) {
  const hasSelection = selectedAsins !== undefined;
  const normalizedAll = useMemo(() => normalizeAsins(allAsins), [allAsins]);
  const normalizedSelected = useMemo(() => normalizeAsins(selectedAsins), [selectedAsins]);

  const rawId = useId();
  const triggerId = `asin-copy-trigger-${rawId}`;
  const menuId = `asin-copy-menu-${rawId}`;

  const triggerRef = useRef<HTMLButtonElement | null>(null);
  const popoverRef = useRef<HTMLDivElement | null>(null);
  const menuRef = useRef<HTMLDivElement | null>(null);
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const pointerPressedRef = useRef(false);
  const enterOnOpenRef = useRef(false);

  const [menuOpen, setMenuOpen] = useState(false);
  const [status, setStatus] = useState<'idle' | 'copied' | 'error'>('idle');
  const [copiedCount, setCopiedCount] = useState(0);
  const [announcement, setAnnouncement] = useState('');
  const [needsFocusGroupFallback, setNeedsFocusGroupFallback] = useState(false);
  const [supportsPopover, setSupportsPopover] = useState(true);

  useEffect(() => {
    if (typeof HTMLElement === 'undefined') return;
    setNeedsFocusGroupFallback(!('focusGroup' in HTMLElement.prototype));
    setSupportsPopover('popover' in HTMLElement.prototype);
  }, []);

  useEffect(() => {
    return () => {
      if (timerRef.current) clearTimeout(timerRef.current);
    };
  }, []);

  const reportCopy = useCallback((ok: boolean, count: number) => {
    if (timerRef.current) clearTimeout(timerRef.current);
    let message = ok ? `已复制 ${count} 个 ASIN` : '复制失败，请手动选择';
    if (message === lastCopyAnnouncement) message += '\u00A0';
    lastCopyAnnouncement = message;
    setCopiedCount(ok ? count : 0);
    setStatus(ok ? 'copied' : 'error');
    setAnnouncement('');
    requestAnimationFrame(() => setAnnouncement(message));
    timerRef.current = setTimeout(() => {
      setStatus('idle');
      setCopiedCount(0);
      setAnnouncement('');
    }, 2000);
  }, []);

  const getEnabledMenuItems = useCallback((): HTMLButtonElement[] => {
    const menuEl = menuRef.current;
    if (!menuEl) return [];
    return Array.from(menuEl.querySelectorAll<HTMLButtonElement>('button')).filter(
      (btn) => !btn.disabled && btn.getAttribute('aria-disabled') !== 'true'
    );
  }, []);

  const positionFallback = useCallback(() => {
    const triggerEl = triggerRef.current;
    const popEl = popoverRef.current;
    if (!triggerEl || !popEl) return;
    const supportsAnchor =
      typeof CSS !== 'undefined' &&
      typeof CSS.supports === 'function' &&
      CSS.supports('position-area: block-end');
    if (supportsAnchor && supportsPopover) {
      popEl.style.left = '';
      popEl.style.top = '';
      return;
    }

    const triggerRect = triggerEl.getBoundingClientRect();
    const popRect = popEl.getBoundingClientRect();
    const margin = 8;
    const gap = 4;
    const vw = window.innerWidth;
    const vh = window.innerHeight;

    let top = triggerRect.bottom + gap;
    if (top + popRect.height > vh - margin && triggerRect.top - gap - popRect.height >= margin) {
      top = triggerRect.top - gap - popRect.height;
    }
    top = Math.max(margin, Math.min(top, vh - popRect.height - margin));

    let left = triggerRect.left;
    if (left + popRect.width > vw - margin) {
      left = Math.max(margin, triggerRect.right - popRect.width);
    }
    left = Math.max(margin, Math.min(left, vw - popRect.width - margin));

    popEl.style.left = `${Math.round(left)}px`;
    popEl.style.top = `${Math.round(top)}px`;
  }, [supportsPopover]);

  const closeMenu = useCallback(
    (restoreFocus: boolean, fromPointer: boolean) => {
      const popEl = popoverRef.current;
      const triggerEl = triggerRef.current;
      if (restoreFocus && triggerEl) {
        try {
          (
            triggerEl.focus as (options?: {
              preventScroll?: boolean;
              focusVisible?: boolean;
            }) => void
          )({
            preventScroll: true,
            focusVisible: !fromPointer
          });
        } catch {
          triggerEl.focus({ preventScroll: true });
        }
      }
      if (supportsPopover && popEl && typeof popEl.hidePopover === 'function') {
        try {
          if (popEl.matches(':popover-open')) {
            popEl.hidePopover();
          }
        } catch {
          // Ignore if already closed.
        }
      } else {
        setMenuOpen(false);
      }
    },
    [supportsPopover]
  );

  const openMenu = useCallback(
    (enterFirst: boolean) => {
      const popEl = popoverRef.current;
      const triggerEl = triggerRef.current;
      enterOnOpenRef.current = enterFirst;
      if (supportsPopover && popEl && typeof popEl.showPopover === 'function') {
        try {
          if (!popEl.matches(':popover-open')) {
            (popEl.showPopover as (opts?: { source?: HTMLElement }) => void)(
              triggerEl ? { source: triggerEl } : undefined
            );
          } else if (enterFirst) {
            const first = getEnabledMenuItems()[0];
            first?.focus({ preventScroll: true });
          }
        } catch {
          popEl.showPopover();
        }
      } else {
        setMenuOpen(true);
        requestAnimationFrame(() => {
          positionFallback();
          if (enterFirst) {
            getEnabledMenuItems()[0]?.focus({ preventScroll: true });
          }
        });
      }
    },
    [getEnabledMenuItems, positionFallback, supportsPopover]
  );

  useEffect(() => {
    if (!hasSelection || !supportsPopover) return;
    const popEl = popoverRef.current;
    if (!popEl) return;

    const handleToggle = (event: Event) => {
      const toggleEvent = event as ToggleEvent;
      const isNowOpen = toggleEvent.newState === 'open';
      setMenuOpen(isNowOpen);
      if (isNowOpen) {
        positionFallback();
        if (enterOnOpenRef.current || !pointerPressedRef.current) {
          const first = getEnabledMenuItems()[0];
          first?.focus({ preventScroll: true });
        } else {
          const triggerEl = triggerRef.current;
          if (triggerEl) {
            try {
              (
                triggerEl.focus as (options?: {
                  preventScroll?: boolean;
                  focusVisible?: boolean;
                }) => void
              )({ preventScroll: true, focusVisible: false });
            } catch {
              triggerEl.focus({ preventScroll: true });
            }
          }
        }
        enterOnOpenRef.current = false;
        pointerPressedRef.current = false;
      }
    };

    popEl.addEventListener('toggle', handleToggle);
    return () => popEl.removeEventListener('toggle', handleToggle);
  }, [getEnabledMenuItems, hasSelection, positionFallback, supportsPopover]);

  useEffect(() => {
    if (!menuOpen) return;

    const handleFocusIn = (event: FocusEvent) => {
      const target = event.target as Node | null;
      if (!target) return;
      if (popoverRef.current?.contains(target) || triggerRef.current?.contains(target)) {
        return;
      }
      closeMenu(false, false);
    };

    const handlePointerDownOutside = (event: PointerEvent) => {
      if (supportsPopover) return;
      const target = event.target as Node | null;
      if (!target) return;
      if (popoverRef.current?.contains(target) || triggerRef.current?.contains(target)) {
        return;
      }
      closeMenu(false, true);
    };

    document.addEventListener('focusin', handleFocusIn);
    document.addEventListener('pointerdown', handlePointerDownOutside);
    return () => {
      document.removeEventListener('focusin', handleFocusIn);
      document.removeEventListener('pointerdown', handlePointerDownOutside);
    };
  }, [closeMenu, menuOpen, supportsPopover]);

  const handleCopyList = useCallback(
    async (
      list: string[],
      sourceEl: Element | null,
      options?: { closeAfter?: boolean; fromPointer?: boolean }
    ) => {
      if (list.length === 0) return;
      const ok = await copyTextToClipboard(list.join('\n'), sourceEl ?? triggerRef.current);
      if (options?.closeAfter) {
        closeMenu(true, Boolean(options.fromPointer));
      }
      reportCopy(ok, list.length);
    },
    [closeMenu, reportCopy]
  );

  const handleTriggerClick = (event: React.MouseEvent<HTMLButtonElement>) => {
    event.stopPropagation();
    if (!hasSelection) {
      void handleCopyList(normalizedAll, event.currentTarget);
      return;
    }

    const supportsInvoker =
      typeof HTMLButtonElement !== 'undefined' &&
      'commandForElement' in HTMLButtonElement.prototype &&
      supportsPopover;
    if (supportsInvoker) {
      return;
    }

    event.preventDefault();
    if (menuOpen) {
      closeMenu(true, event.detail > 0);
    } else {
      openMenu(event.detail === 0);
    }
  };

  const handleTriggerKeyDown = (event: React.KeyboardEvent<HTMLButtonElement>) => {
    if (!hasSelection) return;
    if (event.key === 'ArrowDown') {
      event.preventDefault();
      openMenu(true);
    } else if (event.key === 'Escape' && menuOpen) {
      event.preventDefault();
      closeMenu(true, false);
    }
  };

  const handleMenuKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    if (event.key === 'Escape') {
      event.preventDefault();
      event.stopPropagation();
      closeMenu(true, false);
      return;
    }
    if (event.key === 'Tab') {
      closeMenu(false, false);
      return;
    }
    if (needsFocusGroupFallback && ['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) {
      const items = getEnabledMenuItems();
      if (items.length === 0) return;
      const current = items.indexOf(document.activeElement as HTMLButtonElement);
      const next =
        event.key === 'Home'
          ? 0
          : event.key === 'End'
            ? items.length - 1
            : current < 0
              ? 0
              : (current + (event.key === 'ArrowUp' ? -1 : 1) + items.length) % items.length;
      event.preventDefault();
      items[next]?.focus({ preventScroll: true });
    }
  };

  const isEmpty = normalizedAll.length === 0;
  const triggerAriaLabel = hasSelection
    ? '复制表格 ASIN（已选或全部）'
    : `复制全部 ${normalizedAll.length} 个 ASIN`;
  const triggerTitle =
    status === 'copied'
      ? `已复制 ${copiedCount} 个 ASIN`
      : hasSelection
        ? '复制已选 / 全部 ASIN'
        : `复制全部 ASIN (${normalizedAll.length})`;

  const invokerProps =
    hasSelection && supportsPopover
      ? ({
          commandfor: menuId,
          command: 'toggle-popover'
        } as Record<string, string>)
      : undefined;

  return (
    <span className={cn('inline-flex items-center gap-1 align-middle', className)}>
      <Button
        ref={triggerRef}
        id={triggerId}
        type='button'
        variant='ghost'
        size='sm'
        disabled={isEmpty}
        aria-label={triggerAriaLabel}
        aria-haspopup={hasSelection ? 'menu' : undefined}
        aria-expanded={hasSelection ? menuOpen : undefined}
        data-copied={status === 'copied' ? '' : undefined}
        data-failed={status === 'error' ? '' : undefined}
        title={triggerTitle}
        className={cn(
          'min-h-6 min-w-6 h-6 w-6 shrink-0 p-0 text-muted-foreground hover:text-foreground',
          menuOpen && 'bg-accent text-accent-foreground'
        )}
        onPointerDown={(event) => {
          if (!hasSelection) return;
          event.preventDefault();
          pointerPressedRef.current = true;
        }}
        onClick={handleTriggerClick}
        onKeyDown={handleTriggerKeyDown}
        {...invokerProps}
      >
        {status === 'copied' ? (
          <Icons.check aria-hidden='true' className='size-3.5 text-emerald-600' />
        ) : (
          <Icons.ecomCopy aria-hidden='true' className='size-3.5' />
        )}
      </Button>

      {hasSelection ? (
        <div
          ref={popoverRef}
          id={menuId}
          {...(supportsPopover ? ({ popover: 'auto' } as Record<string, string>) : undefined)}
          hidden={!supportsPopover ? !menuOpen : undefined}
          className={cn(
            'asin-copy-menu-popover m-0 rounded-md border bg-popover p-1 text-popover-foreground shadow-md',
            !supportsPopover && 'fixed z-50'
          )}
        >
          {/* oxlint-disable-next-line jsx-a11y/no-static-element-interactions -- Native focusgroup="menu" infers role="menu"; fallback sets role="menu" when unsupported. */}
          <div
            ref={menuRef}
            {...({ focusgroup: 'menu nomemory' } as Record<string, string>)}
            role={needsFocusGroupFallback ? 'menu' : undefined}
            aria-labelledby={triggerId}
            className='flex min-w-[168px] flex-col gap-0.5'
            onKeyDown={handleMenuKeyDown}
          >
            <Button
              type='button'
              variant='ghost'
              size='sm'
              role={needsFocusGroupFallback ? 'menuitem' : undefined}
              disabled={normalizedSelected.length === 0}
              className='h-8 w-full justify-between px-2.5 text-xs font-normal'
              onPointerMove={(event) => {
                if (event.currentTarget.disabled) return;
                try {
                  (
                    event.currentTarget.focus as (options?: {
                      preventScroll?: boolean;
                      focusVisible?: boolean;
                    }) => void
                  )({ preventScroll: true, focusVisible: false });
                } catch {
                  event.currentTarget.focus({ preventScroll: true });
                }
              }}
              onClick={(event) => {
                event.stopPropagation();
                void handleCopyList(normalizedSelected, event.currentTarget, {
                  closeAfter: true,
                  fromPointer: event.detail > 0
                });
              }}
            >
              <span>{selectedLabel}</span>
              <span className='ml-2 font-mono text-[11px] tabular-nums text-muted-foreground'>
                ({normalizedSelected.length})
              </span>
            </Button>

            <Button
              type='button'
              variant='ghost'
              size='sm'
              role={needsFocusGroupFallback ? 'menuitem' : undefined}
              disabled={normalizedAll.length === 0}
              className='h-8 w-full justify-between px-2.5 text-xs font-normal'
              onPointerMove={(event) => {
                if (event.currentTarget.disabled) return;
                try {
                  (
                    event.currentTarget.focus as (options?: {
                      preventScroll?: boolean;
                      focusVisible?: boolean;
                    }) => void
                  )({ preventScroll: true, focusVisible: false });
                } catch {
                  event.currentTarget.focus({ preventScroll: true });
                }
              }}
              onClick={(event) => {
                event.stopPropagation();
                void handleCopyList(normalizedAll, event.currentTarget, {
                  closeAfter: true,
                  fromPointer: event.detail > 0
                });
              }}
            >
              <span>{allLabel}</span>
              <span className='ml-2 font-mono text-[11px] tabular-nums text-muted-foreground'>
                ({normalizedAll.length})
              </span>
            </Button>
          </div>
        </div>
      ) : null}

      <span
        role='status'
        className={cn(
          'text-[11px] font-normal whitespace-nowrap transition-opacity',
          status === 'copied'
            ? 'text-emerald-600 opacity-100 dark:text-emerald-400'
            : status === 'error'
              ? 'text-destructive opacity-100'
              : 'sr-only opacity-100'
        )}
      >
        {announcement}
      </span>
    </span>
  );
}
