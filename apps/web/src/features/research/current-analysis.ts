import type { ComparisonSummary, ResearchDetail, ResearchProduct } from './types';

export function analysisKey(
  workspace: number | string,
  user: number | string,
  site: string,
  market?: string
) {
  return market && workspace && user
    ? 'seller-ops:analysis:v1:' + JSON.stringify([workspace, user, site, market])
    : '';
}

// 浏览器禁止本地存储时仍保留本次打开期间的选择。
export function rememberAnalysis(key: string, asin?: string) {
  if (!key || typeof window === 'undefined') return '';
  try {
    if (asin !== undefined) {
      if (asin) window.localStorage.setItem(key, asin);
      else window.localStorage.removeItem(key);
    }
    return window.localStorage.getItem(key) || '';
  } catch {
    return '';
  }
}

// 与后端 ComputeComparison 一致，先按分四舍五入均价，再计算价格差（基点）。
export function compareForAnalysis(
  detail: Pick<ResearchDetail, 'product' | 'competitors' | 'targetSelected'>,
  asin: string,
  now = Date.now()
): ComparisonSummary {
  const pool = [
    { product: detail.product, selected: detail.targetSelected ?? true },
    ...detail.competitors
  ];
  const target = pool.find((v) => v.product.asin === asin)?.product ?? detail.product;
  const valid = (p: ResearchProduct) =>
    p.currency === target.currency &&
    Number.isSafeInteger(Number(p.priceMinor)) &&
    Number(p.priceMinor) > 0 &&
    Date.parse(p.priceAsOf || '') >= now - 90 * 86400000;
  const result: ComparisonSummary = { effectivePriceCount: 0, warnings: [] };
  const seen = new Set<string>();
  let sum = BigInt(0);
  for (const { product, selected } of pool) {
    if (!selected || seen.has(product.asin) || !valid(product)) continue;
    seen.add(product.asin);
    sum += BigInt(product.priceMinor!);
    result.effectivePriceCount++;
  }
  if (!result.effectivePriceCount) {
    result.warnings.push('missing_competitor_price');
    return result;
  }
  const n = BigInt(result.effectivePriceCount);
  const avg = (sum + n / BigInt(2)) / n;
  result.competitorAvgPriceMinor = String(avg);
  if (!valid(target)) {
    result.warnings.push('missing_target_price');
    return result;
  }
  const diff = (BigInt(target.priceMinor!) - avg) * BigInt(10000);
  const bp = Number((diff + (diff < 0 ? -avg : avg) / BigInt(2)) / avg);
  if (bp >= -2147483648 && bp <= 2147483647) result.priceGapBp = bp;
  return result;
}
