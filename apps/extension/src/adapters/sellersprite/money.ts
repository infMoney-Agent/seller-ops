// Round decimal text to cents before CSV serialization. Integer arithmetic
// avoids binary floating-point cases such as 1.005 rounding down to 1.00.
export function moneyForCsv(value: number | string | null | undefined): string {
  if (value == null || value === '') return '';
  const raw = String(value).trim();
  const match = raw.match(/^(\d+)(?:\.(\d*))?(?:e([+-]?\d+))?$/i);
  // Preserve invalid inputs for the existing importer to reject explicitly.
  if (!match) return raw;
  const exponent = Number(match[3] || 0);
  if (!Number.isSafeInteger(exponent) || Math.abs(exponent) > 100) return raw;
  const fraction = match[2] || '';
  const digits = BigInt(match[1] + fraction);
  const scale = fraction.length - exponent - 2;
  let cents: bigint;
  if (scale <= 0) cents = digits * 10n ** BigInt(-scale);
  else {
    const divisor = 10n ** BigInt(scale);
    cents = (digits + divisor / 2n) / divisor;
  }
  return `${cents / 100n}.${String(cents % 100n).padStart(2, '0')}`;
}

export const ZERO_AVG_PRICE_WARNING = '平均单价为 0，已按缺失处理（不覆盖已有价格）';

export function isZeroMoneyValue(value: number | string | null | undefined): boolean {
  if (value == null || value === '') return false;
  return moneyForCsv(value) === '0.00';
}

export function priceForCsv(value: number | string | null | undefined): string {
  const formatted = moneyForCsv(value);
  return formatted === '0.00' ? '' : formatted;
}

export function normalizePositivePrice(value: number | null): number | null {
  if (value == null || isZeroMoneyValue(value)) return null;
  return value;
}
