function isAlnum(code: number): boolean {
  return (code >= 48 && code <= 57) || (code >= 65 && code <= 90) || (code >= 97 && code <= 122);
}

/**
 * Extract valid 10-character Amazon ASINs (uppercase, deduplicated, order-preserving)
 * from free-form text (newline, space, tab, comma, semicolon, URL, or concatenated B0... strings).
 *
 * Mirrors backend `extractSearchASINs`: requires at least one digit in each 10-char token
 * so plain English words like "Waterproof" or "Compatible" are not misclassified as ASINs.
 */
export function extractAsins(raw: string): string[] {
  if (!raw) return [];
  const seen = new Set<string>();
  const result: string[] = [];
  const add = (token: string) => {
    const upper = token.toUpperCase();
    if (!seen.has(upper)) {
      seen.add(upper);
      result.push(upper);
    }
  };

  const n = raw.length;
  for (let i = 0; i < n; ) {
    if (!isAlnum(raw.charCodeAt(i))) {
      i += 1;
      continue;
    }
    let j = i + 1;
    while (j < n && isAlnum(raw.charCodeAt(j))) {
      j += 1;
    }
    const segLen = j - i;
    if (segLen === 10) {
      for (let k = i; k < j; k += 1) {
        const c = raw.charCodeAt(k);
        if (c >= 48 && c <= 57) {
          add(raw.slice(i, j));
          break;
        }
      }
    } else if (segLen >= 20 && segLen % 10 === 0) {
      let allB0 = true;
      for (let p = i; p < j; p += 10) {
        const c0 = raw.charCodeAt(p);
        const c1 = raw.charCodeAt(p + 1);
        if ((c0 !== 66 && c0 !== 98) || c1 !== 48) {
          allB0 = false;
          break;
        }
      }
      if (allB0) {
        for (let p = i; p < j; p += 10) {
          add(raw.slice(p, p + 10));
        }
      }
    }
    i = j;
  }

  return result;
}

/**
 * Normalize clipboard text pasted into a single-line ASIN search `<input>`.
 * Returns the replacement full input value when the pasted text contains line breaks
 * or multiple ASINs; returns `null` to let the browser handle ordinary single-line text.
 */
export function normalizeAsinSearchPaste(
  pasted: string,
  currentValue: string,
  selectionStart: number | null,
  selectionEnd: number | null
): string | null {
  if (!pasted) return null;
  const hasNewlines = /[\r\n]/.test(pasted);
  const parsedAsins = extractAsins(pasted);
  if (!hasNewlines && parsedAsins.length < 2) return null;

  const normalized =
    parsedAsins.length > 0
      ? parsedAsins.join(' ')
      : pasted
          .replace(/[\r\n\t]+/g, ' ')
          .replace(/\s{2,}/g, ' ')
          .trim();
  if (!normalized) return null;

  const start = selectionStart ?? currentValue.length;
  const end = selectionEnd ?? currentValue.length;
  const before = currentValue.slice(0, start);
  const after = currentValue.slice(end);
  const needsLeadingSpace = before.length > 0 && !/\s$/.test(before);
  const needsTrailingSpace = after.length > 0 && !/^\s/.test(after);
  return `${before}${needsLeadingSpace ? ' ' : ''}${normalized}${needsTrailingSpace ? ' ' : ''}${after}`;
}
