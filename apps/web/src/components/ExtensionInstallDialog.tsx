'use client';

import { useCallback, useEffect, useId, useRef, useState } from 'react';
import { Icons } from '@/components/icons';
import { copyTextToClipboard } from '@/lib/clipboard';
import {
  detectExtension,
  fetchExtensionPackageMeta,
  formatBytes,
  type ExtensionPackageMeta,
  type ExtensionStatus
} from '@/lib/extension-bridge';

interface ExtensionInstallDialogProps {
  open: boolean;
  onClose: () => void;
  onConnected?: (status: ExtensionStatus) => void;
}

export default function ExtensionInstallDialog({
  open,
  onClose,
  onConnected
}: ExtensionInstallDialogProps) {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const [meta, setMeta] = useState<ExtensionPackageMeta | null>(null);
  const [status, setStatus] = useState<ExtensionStatus>({ installed: false });
  const [checking, setChecking] = useState(false);
  const [copiedOrigin, setCopiedOrigin] = useState(false);
  const [originText, setOriginText] = useState('');

  useEffect(() => {
    if (typeof window !== 'undefined') {
      setOriginText(window.location.origin);
    }
  }, []);

  const handleCheckConnection = useCallback(async () => {
    setChecking(true);
    try {
      const next = await detectExtension(700);
      setStatus(next);
      if (next.installed) {
        onConnected?.(next);
      }
    } finally {
      setChecking(false);
    }
  }, [onConnected]);

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;

    if (open) {
      if (!dialog.open) {
        dialog.showModal();
      }
      void fetchExtensionPackageMeta().then(setMeta);
      void handleCheckConnection();
    } else if (dialog.open) {
      dialog.close();
    }
  }, [open, handleCheckConnection]);

  // Fallback light-dismiss for browsers without native dialog closedby="any"
  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog || typeof window === 'undefined') return;
    if ('closedBy' in HTMLDialogElement.prototype) return;

    const isOutside = (e: PointerEvent) => {
      const r = dialog.getBoundingClientRect();
      return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
    };
    let pressedOutside = false;
    const onPointerDown = (e: PointerEvent) => {
      pressedOutside = isOutside(e);
    };
    const onPointerUp = (e: PointerEvent) => {
      if (pressedOutside && isOutside(e)) {
        dialog.close();
      }
    };
    dialog.addEventListener('pointerdown', onPointerDown);
    dialog.addEventListener('pointerup', onPointerUp);
    return () => {
      dialog.removeEventListener('pointerdown', onPointerDown);
      dialog.removeEventListener('pointerup', onPointerUp);
    };
  }, []);

  async function handleCopyOrigin(sourceElement?: Element | null) {
    if (!originText) return;
    const ok = await copyTextToClipboard(originText, sourceElement ?? dialogRef.current);
    if (ok) {
      setCopiedOrigin(true);
      window.setTimeout(() => setCopiedOrigin(false), 2000);
    }
  }

  const downloadUrl = meta?.downloadUrl || '/api/ecom/extension/seller-ops-extension.zip';
  const hasUpdate = Boolean(
    status.installed && meta?.version && status.version && status.version !== meta.version
  );

  return (
    <dialog
      ref={dialogRef}
      aria-labelledby={titleId}
      closedby='any'
      onClose={() => {
        if (dialogRef.current) {
          dialogRef.current.returnValue = '';
        }
        onClose();
      }}
      className='m-auto w-full max-w-lg rounded-xl border border-border bg-background p-0 text-foreground shadow-xl [overscroll-behavior:contain] backdrop:bg-black/50 backdrop:[overflow:hidden] backdrop:[overscroll-behavior:contain]'
    >
      <div className='flex items-center justify-between border-b border-border px-5 py-4'>
        <div className='flex items-center gap-2'>
          <Icons.download className='h-4 w-4 text-primary' />
          <h2 id={titleId} className='text-base font-semibold'>
            安装 Seller Ops 浏览器扩展
          </h2>
        </div>
        <button
          type='button'
          onClick={() => dialogRef.current?.close()}
          aria-label='关闭弹窗'
          className='rounded-md p-1 text-muted-foreground hover:bg-muted hover:text-foreground'
        >
          <Icons.close className='h-4 w-4' />
        </button>
      </div>

      <div className='space-y-4 px-5 py-4 text-sm'>
        <div className='rounded-lg border border-border bg-muted/40 p-3'>
          <div className='flex items-center justify-between gap-2'>
            <span className='font-medium'>当前连接状态</span>
            {status.installed ? (
              <span className='inline-flex items-center gap-1 rounded-full bg-emerald-500/15 px-2.5 py-0.5 text-xs font-medium text-emerald-700 dark:text-emerald-300'>
                已连接（v{status.version}）
              </span>
            ) : (
              <span className='inline-flex items-center gap-1 rounded-full bg-amber-500/15 px-2.5 py-0.5 text-xs font-medium text-amber-700 dark:text-amber-300'>
                未检测到扩展
              </span>
            )}
          </div>
          <p className='mt-1.5 text-xs text-muted-foreground'>
            扩展直接在您本地浏览器复用亚马逊与卖家精灵登录态，不向服务端上传任何第三方 Cookie。
          </p>
          {hasUpdate ? (
            <p className='mt-1.5 text-xs font-medium text-amber-700 dark:text-amber-300'>
              检测到新版本 v{meta?.version}，建议重新下载覆盖解压目录并在浏览器扩展页点击刷新。
            </p>
          ) : null}
        </div>

        <div className='flex flex-wrap items-center justify-between gap-3 rounded-lg border border-primary/30 bg-primary/5 p-3.5'>
          <div>
            <div className='font-medium'>Seller Ops 数据采集助手</div>
            <div className='text-xs text-muted-foreground'>
              {meta
                ? `版本 v${meta.version} · ${formatBytes(meta.sizeBytes)} · 支持 Chrome / Edge`
                : '支持 Chrome / Edge（Manifest V3）'}
            </div>
          </div>
          <a
            href={downloadUrl}
            download={meta?.fileName || 'seller-ops-extension.zip'}
            className='inline-flex items-center gap-1.5 rounded-md bg-primary px-3.5 py-2 text-xs font-medium text-primary-foreground hover:bg-primary/90'
          >
            <Icons.download className='h-3.5 w-3.5' />
            下载扩展安装包 (.zip)
          </a>
        </div>

        <ol className='list-decimal space-y-2 pl-5 text-xs text-muted-foreground'>
          <li>
            下载并解压{' '}
            <code className='rounded bg-muted px-1 py-0.5 text-foreground'>
              seller-ops-extension.zip
            </code>{' '}
            到本地固定文件夹。
          </li>
          <li>
            在 Chrome 打开{' '}
            <code className='rounded bg-muted px-1 py-0.5 text-foreground'>
              chrome://extensions
            </code>
            （Edge 打开{' '}
            <code className='rounded bg-muted px-1 py-0.5 text-foreground'>edge://extensions</code>
            ），开启右上角「开发者模式」。
          </li>
          <li>
            点击「加载已解压的扩展程序」，选择刚解压的文件夹。若部署在非本地域名，点击扩展图标进入「设置」，添加并授权当前站点地址：
            {originText ? (
              <span className='mt-1.5 flex items-center gap-2'>
                <code className='rounded border border-border bg-muted px-1.5 py-0.5 text-foreground'>
                  {originText}
                </code>
                <button
                  type='button'
                  onClick={(event) => void handleCopyOrigin(event.currentTarget)}
                  className='rounded border border-border px-2 py-0.5 text-foreground hover:bg-muted'
                >
                  {copiedOrigin ? '已复制' : '复制地址'}
                </button>
              </span>
            ) : null}
          </li>
        </ol>
      </div>

      <div className='flex items-center justify-end gap-2 border-t border-border px-5 py-3'>
        <button
          type='button'
          onClick={() => void handleCheckConnection()}
          disabled={checking}
          className='inline-flex items-center gap-1.5 rounded-md border border-border px-3 py-1.5 text-xs font-medium hover:bg-muted disabled:opacity-50'
        >
          <Icons.refresh className={checking ? 'h-3.5 w-3.5 animate-spin' : 'h-3.5 w-3.5'} />
          {checking ? '检测中...' : '重新检测连接'}
        </button>
        <button
          type='button'
          onClick={() => dialogRef.current?.close()}
          className='rounded-md bg-muted px-3 py-1.5 text-xs font-medium text-foreground hover:bg-muted/80'
        >
          关闭
        </button>
      </div>
    </dialog>
  );
}
