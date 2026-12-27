/**
 * Copy text to the user's clipboard, with a synchronous fallback that works
 * inside top-layer modal `<dialog>` (`showModal()`) on non-HTTPS origins.
 *
 * When a modal `<dialog>` is open, `document.body` and everything outside the
 * active modal dialog are `inert`. Appending a temporary `<textarea>` to
 * `document.body` fails to receive focus/selection, while Chromium's
 * `document.execCommand('copy')` can still return `true` without updating the
 * clipboard. Mounting the fallback `<textarea>` inside the active open
 * `<dialog>` avoids the inertness trap.
 */

export function resolveCopyContainer(sourceElement?: Element | null): HTMLElement | null {
  if (typeof document === 'undefined') return null;

  const fromSource = sourceElement?.closest('dialog[open]');
  if (fromSource instanceof HTMLElement) return fromSource;

  const fromActive =
    document.activeElement instanceof Element
      ? document.activeElement.closest('dialog[open]')
      : null;
  if (fromActive instanceof HTMLElement) return fromActive;

  try {
    const modalDialog = document.querySelector('dialog:modal');
    if (modalDialog instanceof HTMLElement) return modalDialog;
  } catch {
    // Older browsers without `:modal` support fall through to `dialog[open]`.
  }

  const openDialogs = document.querySelectorAll('dialog[open]');
  const topDialog = openDialogs.length > 0 ? openDialogs[openDialogs.length - 1] : null;
  if (topDialog instanceof HTMLElement) return topDialog;

  return document.body;
}

export function legacyCopyText(text: string, sourceElement?: Element | null): boolean {
  if (!text || typeof document === 'undefined') return false;

  const container = resolveCopyContainer(sourceElement);
  if (!container) return false;

  const previousFocus = document.activeElement;
  const field = Object.assign(document.createElement('textarea'), { value: text });
  field.setAttribute('readonly', '');
  field.setAttribute('aria-hidden', 'true');
  field.style.cssText =
    'position:fixed;inset-block-start:0;inset-inline-start:0;width:1px;height:1px;padding:0;border:0;opacity:0;pointer-events:none;font-size:16px';
  container.append(field);

  try {
    field.focus({ preventScroll: true });
    field.select();
    field.setSelectionRange(0, field.value.length);

    if (
      document.activeElement !== field ||
      field.selectionStart !== 0 ||
      field.selectionEnd !== field.value.length
    ) {
      return false;
    }

    return document.execCommand('copy');
  } catch {
    return false;
  } finally {
    field.remove();
    if (previousFocus instanceof HTMLElement && previousFocus.isConnected) {
      previousFocus.focus({ preventScroll: true });
    }
  }
}

export async function copyTextToClipboard(
  text: string,
  sourceElement?: Element | null
): Promise<boolean> {
  if (!text) return false;

  try {
    if (typeof navigator !== 'undefined' && typeof navigator.clipboard?.writeText === 'function') {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // Fall through to execCommand fallback (e.g. non-HTTPS origin or denied Async Clipboard).
  }

  return legacyCopyText(text, sourceElement);
}
