import assert from 'node:assert/strict';
import { afterEach, describe, test } from 'node:test';
import { copyTextToClipboard, legacyCopyText } from '../src/lib/clipboard.ts';

const originalDocument = globalThis.document;
const originalNavigatorDescriptor = Object.getOwnPropertyDescriptor(globalThis, 'navigator');
const originalElement = globalThis.Element;
const originalHTMLElement = globalThis.HTMLElement;

class FakeElement {
  children = [];
  isConnected = true;
  parent = null;
  attributes = new Map();
  style = { cssText: '' };

  setAttribute(name, value) {
    this.attributes.set(name, value);
  }

  append(child) {
    child.parent = this;
    child.isConnected = true;
    this.children.push(child);
  }

  remove() {
    if (!this.parent) return;
    this.parent.children = this.parent.children.filter((c) => c !== this);
    this.parent = null;
    this.isConnected = false;
  }

  closest() {
    return null;
  }
}

class FakeHTMLElement extends FakeElement {
  focusCalls = 0;
  focus() {
    this.focusCalls += 1;
    if (globalThis.document) {
      globalThis.document.activeElement = this;
    }
  }
}

class FakeTextarea extends FakeHTMLElement {
  value = '';
  selectionStart = 0;
  selectionEnd = 0;

  select() {
    if (this.parent?.inert) return;
    this.selectionStart = 0;
    this.selectionEnd = this.value.length;
  }

  setSelectionRange(start, end) {
    if (this.parent?.inert) return;
    this.selectionStart = start;
    this.selectionEnd = end;
  }

  focus() {
    if (this.parent?.inert) return;
    super.focus();
  }
}

afterEach(() => {
  globalThis.document = originalDocument;
  if (originalNavigatorDescriptor) {
    Object.defineProperty(globalThis, 'navigator', originalNavigatorDescriptor);
  }
  globalThis.Element = originalElement;
  globalThis.HTMLElement = originalHTMLElement;
});

function installFakeDom({ bodyInert = false, execResult = true } = {}) {
  globalThis.Element = FakeElement;
  globalThis.HTMLElement = FakeHTMLElement;

  const body = new FakeHTMLElement();
  body.inert = bodyInert;

  const dialog = new FakeHTMLElement();
  dialog.inert = false;

  const button = new FakeHTMLElement();
  button.closest = (selector) => (selector === 'dialog[open]' ? dialog : null);

  let copiedValue = null;
  let appendedTo = null;

  const originalBodyAppend = body.append.bind(body);
  body.append = (child) => {
    appendedTo = body;
    originalBodyAppend(child);
  };
  const originalDialogAppend = dialog.append.bind(dialog);
  dialog.append = (child) => {
    appendedTo = dialog;
    originalDialogAppend(child);
  };

  globalThis.document = {
    body,
    activeElement: button,
    createElement: (tag) => {
      if (tag === 'textarea') return new FakeTextarea();
      return new FakeHTMLElement();
    },
    querySelector: () => null,
    querySelectorAll: () => [dialog],
    execCommand: (cmd) => {
      if (cmd !== 'copy') return false;
      const active = globalThis.document.activeElement;
      if (active instanceof FakeTextarea && active.selectionEnd === active.value.length) {
        copiedValue = active.value;
      }
      return execResult;
    }
  };

  return {
    body,
    dialog,
    button,
    getCopiedValue: () => copiedValue,
    getAppendedTo: () => appendedTo
  };
}

describe('clipboard modal-safe fallback', () => {
  test('mounts fallback textarea inside open modal dialog instead of inert document.body', async () => {
    const env = installFakeDom({ bodyInert: true, execResult: true });
    Object.defineProperty(globalThis, 'navigator', { value: {}, configurable: true });

    const ok = await copyTextToClipboard('B0BLMGWYWQ', env.button);

    assert.equal(ok, true);
    assert.equal(env.getAppendedTo(), env.dialog);
    assert.equal(env.getCopiedValue(), 'B0BLMGWYWQ');
    assert.equal(env.dialog.children.length, 0);
    assert.equal(globalThis.document.activeElement, env.button);
  });

  test('returns false when textarea cannot be focused/selected even if execCommand returns true', () => {
    const env = installFakeDom({ bodyInert: true, execResult: true });
    env.dialog.inert = true;

    const ok = legacyCopyText('B0BLMGWYWQ', env.button);

    assert.equal(ok, false);
    assert.equal(env.getCopiedValue(), null);
  });

  test('prefers navigator.clipboard.writeText when available and falls back on rejection', async () => {
    const env = installFakeDom({ bodyInert: true, execResult: true });
    let asyncCopied = null;
    Object.defineProperty(globalThis, 'navigator', {
      value: {
        clipboard: {
          writeText: async (text) => {
            asyncCopied = text;
          }
        }
      },
      configurable: true
    });

    const okAsync = await copyTextToClipboard('B0BLMGWYWQ', env.button);
    assert.equal(okAsync, true);
    assert.equal(asyncCopied, 'B0BLMGWYWQ');
    assert.equal(env.getAppendedTo(), null);

    Object.defineProperty(globalThis, 'navigator', {
      value: {
        clipboard: {
          writeText: async () => {
            throw new Error('NotAllowedError');
          }
        }
      },
      configurable: true
    });

    const okFallback = await copyTextToClipboard('B0FALLBACK', env.button);
    assert.equal(okFallback, true);
    assert.equal(env.getAppendedTo(), env.dialog);
    assert.equal(env.getCopiedValue(), 'B0FALLBACK');
  });
});
