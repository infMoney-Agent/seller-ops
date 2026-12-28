import {
  EXTENSION_BRIDGE_SOURCE_EXT,
  EXTENSION_PROTOCOL_VERSION,
  EXTENSION_UI_SLOT_ATTR,
  type BridgeSlotActionEnvelope,
  type ExtensionUiActionDetail,
  type ExtensionUiSlotKind,
  type ExtensionUiSlotVariant
} from '../protocol/messages.js';

const STYLE_ID = 'sellerops-ext-slot-styles';
const BUTTON_ATTR = 'data-sellerops-ext-btn';

interface SlotCopy {
  idle: string;
  busy: string;
  ariaPrefix: string;
}

const SLOT_COPY: Record<ExtensionUiSlotKind, SlotCopy> = {
  'screening-product-profile': {
    idle: '获取商品资料',
    busy: '获取中…',
    ariaPrefix: '获取商品资料'
  },
  'research-product-profile': {
    idle: '获取商品资料',
    busy: '获取中…',
    ariaPrefix: '获取商品资料'
  },
  'research-reviews': {
    idle: '获取评论',
    busy: '获取中…',
    ariaPrefix: '获取评论'
  },
  'research-product-monthly': {
    idle: '同步商品资料和销量',
    busy: '同步中…',
    ariaPrefix: '同步商品资料和销量'
  },
  'research-keyword-monthly': {
    idle: '同步关键词趋势',
    busy: '同步中…',
    ariaPrefix: '同步关键词趋势'
  }
};

function isSlotKind(value: string | null): value is ExtensionUiSlotKind {
  return Boolean(value && Object.prototype.hasOwnProperty.call(SLOT_COPY, value));
}

function ensureStyles(): void {
  if (document.getElementById(STYLE_ID)) return;
  const style = document.createElement('style');
  style.id = STYLE_ID;
  style.textContent = `
    [${BUTTON_ATTR}] {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      gap: 0.375rem;
      font-family: inherit;
      font-size: 0.75rem;
      line-height: 1rem;
      font-weight: 500;
      white-space: nowrap;
      cursor: pointer;
      transition: background-color 150ms ease, opacity 150ms ease, color 150ms ease;
    }
    [${BUTTON_ATTR}]:disabled {
      opacity: 0.5;
      cursor: not-allowed;
    }
    [${BUTTON_ATTR}="button"] {
      height: 2rem;
      padding: 0 0.75rem;
      border-radius: 0.375rem;
      border: 1px solid var(--border, #d4d4d8);
      background-color: var(--background, #ffffff);
      color: var(--foreground, #18181b);
    }
    [${BUTTON_ATTR}="button"]:hover:not(:disabled) {
      background-color: var(--accent, var(--muted, #f4f4f5));
    }
    [${BUTTON_ATTR}="primary"] {
      height: 1.75rem;
      padding: 0 0.625rem;
      border-radius: 0.375rem;
      border: 1px solid color-mix(in srgb, var(--primary, #2563eb) 40%, transparent);
      background-color: color-mix(in srgb, var(--primary, #2563eb) 10%, transparent);
      color: var(--primary, #2563eb);
    }
    [${BUTTON_ATTR}="primary"]:hover:not(:disabled) {
      background-color: color-mix(in srgb, var(--primary, #2563eb) 16%, transparent);
    }
    [${BUTTON_ATTR}="link"] {
      padding: 0;
      border: 0;
      background: transparent;
      color: var(--primary, #2563eb);
    }
    [${BUTTON_ATTR}="link"]:hover:not(:disabled) {
      text-decoration: underline;
      text-underline-offset: 2px;
    }
    [${BUTTON_ATTR}]:focus-visible {
      outline: 2px solid var(--ring, #2563eb);
      outline-offset: 2px;
    }
  `;
  (document.head || document.documentElement).appendChild(style);
}

function buildAccessibleName(kind: ExtensionUiSlotKind, el: HTMLElement, visibleText: string): string {
  const asin = el.dataset.asin?.trim();
  const keyword = el.dataset.keyword?.trim();
  if (kind === 'research-keyword-monthly' && keyword) {
    return `${visibleText} ${keyword}`;
  }
  if (asin) {
    return `${visibleText} ${asin}`;
  }
  return visibleText;
}

function syncSlotElement(el: HTMLElement): void {
  const rawKind = el.getAttribute(EXTENSION_UI_SLOT_ATTR);
  if (!isSlotKind(rawKind)) return;

  const copy = SLOT_COPY[rawKind];
  const variant = (el.dataset.variant as ExtensionUiSlotVariant | undefined) || 'button';
  const busy = el.dataset.busy === 'true';
  const disabled = busy || el.dataset.disabled === 'true';
  const customLabel = el.dataset.label?.trim();
  const text = busy ? copy.busy : customLabel || copy.idle;

  let btn = el.querySelector<HTMLButtonElement>(`button[${BUTTON_ATTR}]`);
  if (!btn) {
    btn = document.createElement('button');
    btn.type = 'button';
    btn.addEventListener('click', (event) => {
      event.preventDefault();
      event.stopPropagation();
      if (btn?.disabled) return;
      const slotKind = el.getAttribute(EXTENSION_UI_SLOT_ATTR);
      if (!isSlotKind(slotKind)) return;
      const pageRaw = el.dataset.page ? Number.parseInt(el.dataset.page, 10) : undefined;
      const detail: ExtensionUiActionDetail = {
        slot: slotKind,
        slotId: el.dataset.slotId || '',
        asin: el.dataset.asin || undefined,
        keyword: el.dataset.keyword || undefined,
        marketplace: el.dataset.marketplace || undefined,
        researchId: el.dataset.researchId || undefined,
        productId: el.dataset.productId || undefined,
        page: Number.isFinite(pageRaw) ? pageRaw : undefined
      };
      const envelope: BridgeSlotActionEnvelope = {
        source: EXTENSION_BRIDGE_SOURCE_EXT,
        protocolVersion: EXTENSION_PROTOCOL_VERSION,
        event: 'UI_SLOT_ACTION',
        payload: detail
      };
      window.postMessage(envelope, window.location.origin);
    });
    el.appendChild(btn);
  }

  btn.setAttribute(BUTTON_ATTR, variant);
  btn.disabled = disabled;
  btn.setAttribute('aria-busy', busy ? 'true' : 'false');
  btn.textContent = text;
  btn.setAttribute('aria-label', buildAccessibleName(rawKind, el, text));
}

function scanSlots(root: ParentNode = document): void {
  const nodes = root.querySelectorAll<HTMLElement>(`[${EXTENSION_UI_SLOT_ATTR}]`);
  nodes.forEach((node) => syncSlotElement(node));
}

export function initExtensionUiSlots(): void {
  const start = () => {
    ensureStyles();
    scanSlots(document);

    const observer = new MutationObserver((mutations) => {
      for (const mutation of mutations) {
        if (mutation.type === 'attributes') {
          const target = mutation.target;
          if (target instanceof HTMLElement && target.hasAttribute(EXTENSION_UI_SLOT_ATTR)) {
            syncSlotElement(target);
          }
          continue;
        }
        if (mutation.type === 'childList') {
          mutation.addedNodes.forEach((node) => {
            if (!(node instanceof HTMLElement)) return;
            if (node.hasAttribute(EXTENSION_UI_SLOT_ATTR)) {
              syncSlotElement(node);
            }
            if (node.childElementCount > 0) {
              scanSlots(node);
            }
          });
        }
      }
    });

    observer.observe(document.documentElement, {
      childList: true,
      subtree: true,
      attributes: true,
      attributeFilter: [
        EXTENSION_UI_SLOT_ATTR,
        'data-busy',
        'data-disabled',
        'data-asin',
        'data-keyword',
        'data-page',
        'data-label',
        'data-variant'
      ]
    });
  };

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', start, { once: true });
  } else {
    start();
  }
}
