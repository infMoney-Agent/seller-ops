'use client';

import { useEffect, useId, useRef } from 'react';
import {
  EXTENSION_BRIDGE_SOURCE_EXT,
  EXTENSION_PROTOCOL_VERSION,
  type BridgeSlotActionEnvelope,
  type ExtensionUiActionDetail,
  type ExtensionUiSlotKind,
  type ExtensionUiSlotVariant
} from '../../../../packages/extension-protocol';

export interface ExtensionSlotProps {
  slot: ExtensionUiSlotKind;
  variant?: ExtensionUiSlotVariant;
  asin?: string;
  keyword?: string;
  marketplace?: string;
  researchId?: string;
  productId?: string;
  page?: number;
  label?: string;
  busy?: boolean;
  disabled?: boolean;
  onAction: (detail: ExtensionUiActionDetail) => void | Promise<void>;
}

/**
 * 扩展 UI 挂载槽位：未安装浏览器扩展时保持为空节点（不渲染任何按钮或文案），
 * 安装扩展后由扩展的 content script 注入对应操作按钮并回传点击事件。
 */
export default function ExtensionSlot({
  slot,
  variant = 'button',
  asin,
  keyword,
  marketplace,
  researchId,
  productId,
  page,
  label,
  busy = false,
  disabled = false,
  onAction
}: ExtensionSlotProps) {
  const slotId = useId();
  const actionRef = useRef(onAction);
  actionRef.current = onAction;

  useEffect(() => {
    const handler = (event: MessageEvent) => {
      if (event.source !== window || event.origin !== window.location.origin) return;
      const data = event.data as Partial<BridgeSlotActionEnvelope> | null;
      if (
        !data ||
        data.source !== EXTENSION_BRIDGE_SOURCE_EXT ||
        data.protocolVersion !== EXTENSION_PROTOCOL_VERSION ||
        data.event !== 'UI_SLOT_ACTION' ||
        !data.payload
      ) {
        return;
      }
      const detail = data.payload;
      if (detail.slot !== slot || detail.slotId !== slotId) return;
      void actionRef.current(detail);
    };
    window.addEventListener('message', handler);
    return () => window.removeEventListener('message', handler);
  }, [slot, slotId]);

  return (
    <span
      className='contents'
      data-sellerops-ext-slot={slot}
      data-slot-id={slotId}
      data-variant={variant}
      data-asin={asin || undefined}
      data-keyword={keyword || undefined}
      data-marketplace={marketplace || undefined}
      data-research-id={researchId || undefined}
      data-product-id={productId || undefined}
      data-page={page !== undefined ? String(page) : undefined}
      data-label={label || undefined}
      data-busy={busy ? 'true' : 'false'}
      data-disabled={disabled ? 'true' : 'false'}
    />
  );
}
