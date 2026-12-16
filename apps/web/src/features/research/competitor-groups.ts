import type { CompetitorItem } from './types';

export interface CompetitorParentGroup {
  /** Stable key: normalized parentAsin for multi-item parent groups, or `asin:${asin}` for standalone items */
  groupKey: string;
  /** Non-empty normalized parentAsin when this group has >= 2 siblings sharing the same parent */
  parentAsin: string | null;
  /** Whether this group has multiple siblings and can be folded/expanded */
  isFoldable: boolean;
  /** All members in original order */
  members: CompetitorItem[];
  /** Currently displayed representative child */
  representative: CompetitorItem;
  /** Remaining siblings excluding representative, in original order */
  others: CompetitorItem[];
  /** Total members checked for "纳入均价" in this group */
  selectedCount: number;
  /** Members in `others` checked for "纳入均价" */
  hiddenSelectedCount: number;
}

const STORAGE_PREFIX = 'seller-ops:research-competitor-display-child:';

function normalizeCode(value?: string | null): string {
  return (value || '').trim().toUpperCase();
}

function parseMonthlySales(item: CompetitorItem): number {
  const raw = item.stats?.avgMonthlySales;
  if (raw === undefined || raw === null || raw === '') return -1;
  const parsed = Number(raw);
  return Number.isFinite(parsed) ? parsed : -1;
}

function pickDefaultRepresentative(members: CompetitorItem[]): CompetitorItem {
  let best = members[0];
  let bestSales = parseMonthlySales(best);
  for (let i = 1; i < members.length; i++) {
    const candidate = members[i];
    const sales = parseMonthlySales(candidate);
    if (sales > bestSales) {
      best = candidate;
      bestSales = sales;
      continue;
    }
    if (sales === bestSales && candidate.selected && !best.selected) {
      best = candidate;
    }
  }
  return best;
}

/**
 * Group competitors by normalized `parentAsin`.
 * - Items sharing the same non-empty `parentAsin` (count >= 2) are collapsed into one foldable group.
 * - Items without a `parentAsin` or with a unique `parentAsin` remain standalone rows.
 * - Preserves first-appearance order from `competitors`.
 * - Honors user's explicit display-child selection in `preferredByParent` (`parentAsin -> asin`).
 */
export function groupCompetitorsByParent(
  competitors: CompetitorItem[],
  preferredByParent: Record<string, string> = {}
): CompetitorParentGroup[] {
  const buckets = new Map<string, CompetitorItem[]>();
  const parentCounts = new Map<string, number>();

  for (const comp of competitors) {
    const parent = normalizeCode(comp.product.parentAsin);
    if (parent) {
      parentCounts.set(parent, (parentCounts.get(parent) ?? 0) + 1);
    }
  }

  const order: string[] = [];
  for (const comp of competitors) {
    const asin = normalizeCode(comp.product.asin);
    const parent = normalizeCode(comp.product.parentAsin);
    const isMultiParent = Boolean(parent) && (parentCounts.get(parent) ?? 0) >= 2;
    const key = isMultiParent ? `parent:${parent}` : `asin:${asin}`;
    const list = buckets.get(key);
    if (list) {
      list.push(comp);
    } else {
      buckets.set(key, [comp]);
      order.push(key);
    }
  }

  return order.map((key) => {
    const members = buckets.get(key) ?? [];
    const isFoldable = members.length > 1;
    const parentAsin = isFoldable ? normalizeCode(members[0].product.parentAsin) : null;

    let representative = members[0];
    if (isFoldable && parentAsin) {
      const preferredAsin = normalizeCode(preferredByParent[parentAsin]);
      const matched = preferredAsin
        ? members.find((m) => normalizeCode(m.product.asin) === preferredAsin)
        : undefined;
      representative = matched ?? pickDefaultRepresentative(members);
    }

    const repAsin = normalizeCode(representative.product.asin);
    const others = isFoldable
      ? members.filter((m) => normalizeCode(m.product.asin) !== repAsin)
      : [];

    const selectedCount = members.reduce((sum, m) => sum + (m.selected ? 1 : 0), 0);
    const hiddenSelectedCount = others.reduce((sum, m) => sum + (m.selected ? 1 : 0), 0);

    return {
      groupKey: parentAsin ?? key,
      parentAsin,
      isFoldable,
      members,
      representative,
      others,
      selectedCount,
      hiddenSelectedCount
    };
  });
}

export function loadPreferredCompetitorChildren(researchId: string): Record<string, string> {
  if (typeof window === 'undefined' || !researchId) return {};
  try {
    const raw = window.localStorage.getItem(`${STORAGE_PREFIX}${researchId}`);
    if (!raw) return {};
    const parsed = JSON.parse(raw) as unknown;
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return {};
    const out: Record<string, string> = {};
    for (const [k, v] of Object.entries(parsed as Record<string, unknown>)) {
      if (typeof v === 'string' && k.trim() && v.trim()) {
        out[normalizeCode(k)] = normalizeCode(v);
      }
    }
    return out;
  } catch {
    return {};
  }
}

export function savePreferredCompetitorChildren(
  researchId: string,
  map: Record<string, string>
): void {
  if (typeof window === 'undefined' || !researchId) return;
  try {
    const keys = Object.keys(map);
    if (keys.length === 0) {
      window.localStorage.removeItem(`${STORAGE_PREFIX}${researchId}`);
      return;
    }
    window.localStorage.setItem(`${STORAGE_PREFIX}${researchId}`, JSON.stringify(map));
  } catch {
    // ignore storage quota/privacy errors
  }
}
