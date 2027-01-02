import type { ReviewBucket, ReviewInsight } from './types';

export interface ReviewProductOption {
  asin: string;
  marketplace?: string;
  label: string;
  roleLabel?: string;
  isTarget?: boolean;
  imageUrl?: string;
  title?: string;
  titleZh?: string;
  titleEn?: string;
  priceText?: string;
  ratingText?: string;
  reviewCountText?: string;
}

export interface ProductColorAccent {
  dotClass: string;
  badgeClass: string;
  ringClass: string;
  borderClass: string;
}

const PRODUCT_PALETTE: ProductColorAccent[] = [
  {
    dotClass: 'bg-blue-500',
    badgeClass: 'border-blue-500/35 bg-blue-500/10 text-blue-700 dark:text-blue-300',
    ringClass: 'ring-blue-500/30',
    borderClass: 'border-blue-500/50'
  },
  {
    dotClass: 'bg-violet-500',
    badgeClass: 'border-violet-500/35 bg-violet-500/10 text-violet-700 dark:text-violet-300',
    ringClass: 'ring-violet-500/30',
    borderClass: 'border-violet-500/50'
  },
  {
    dotClass: 'bg-emerald-500',
    badgeClass: 'border-emerald-500/35 bg-emerald-500/10 text-emerald-700 dark:text-emerald-300',
    ringClass: 'ring-emerald-500/30',
    borderClass: 'border-emerald-500/50'
  },
  {
    dotClass: 'bg-amber-500',
    badgeClass: 'border-amber-500/35 bg-amber-500/10 text-amber-800 dark:text-amber-300',
    ringClass: 'ring-amber-500/30',
    borderClass: 'border-amber-500/50'
  },
  {
    dotClass: 'bg-cyan-500',
    badgeClass: 'border-cyan-500/35 bg-cyan-500/10 text-cyan-700 dark:text-cyan-300',
    ringClass: 'ring-cyan-500/30',
    borderClass: 'border-cyan-500/50'
  },
  {
    dotClass: 'bg-fuchsia-500',
    badgeClass: 'border-fuchsia-500/35 bg-fuchsia-500/10 text-fuchsia-700 dark:text-fuchsia-300',
    ringClass: 'ring-fuchsia-500/30',
    borderClass: 'border-fuchsia-500/50'
  },
  {
    dotClass: 'bg-orange-500',
    badgeClass: 'border-orange-500/35 bg-orange-500/10 text-orange-700 dark:text-orange-300',
    ringClass: 'ring-orange-500/30',
    borderClass: 'border-orange-500/50'
  },
  {
    dotClass: 'bg-teal-500',
    badgeClass: 'border-teal-500/35 bg-teal-500/10 text-teal-700 dark:text-teal-300',
    ringClass: 'ring-teal-500/30',
    borderClass: 'border-teal-500/50'
  }
];

export function getProductAccent(index: number): ProductColorAccent {
  return PRODUCT_PALETTE[
    ((index % PRODUCT_PALETTE.length) + PRODUCT_PALETTE.length) % PRODUCT_PALETTE.length
  ];
}

export interface ProductStarStats {
  dist: Record<number, number>;
  rated: number;
  fiveStarPct: number;
  lowStarPct: number;
  vpKnown: number;
  vpTrue: number;
}

export interface ProductReviewSummary {
  asin: string;
  option: ReviewProductOption;
  roleLabel: string;
  displayTitle: string;
  isTarget: boolean;
  accent: ProductColorAccent;
  painPoints: ReviewInsight[];
  delightPoints: ReviewInsight[];
  rawCount: number;
  totalItems: number;
  hasInsights: boolean;
  topPain?: ReviewInsight;
  topDelight?: ReviewInsight;
  stars: ProductStarStats;
}

export interface EvaluationDimension {
  id: string;
  label: string;
  order: number;
}

const DIMENSION_RULES: Array<EvaluationDimension & { pattern: RegExp }> = [
  {
    id: 'size_fit',
    label: '尺寸与规格适配',
    order: 1,
    pattern:
      /尺寸|大小|长度|宽度|高度|偏小|偏大|加长|超大|尺码|合身|容量|厚薄|太薄|太厚|太短|太长|重量|轻重|体积|空间|规格|xl|xxl|size|small|large|fit|length|width|thick|thin|heavy|lightweight|compact/i
  },
  {
    id: 'material_quality',
    label: '材质与做工品质',
    order: 2,
    pattern:
      /材质|面料|掉毛|起球|脱线|开裂|做工|品质|质量|味道|异味|气味|掉色|褪色|缩水|耐用|结实|破损|划痕|缝线|锁边|质感|柔软|亲肤|舒适|手感|粗糙|发硬|透气|毛绒|棉|纤维|material|quality|stitch|soft|plush|lint|shed|smell|odor|durable|fade|shrink|fabric|seam/i
  },
  {
    id: 'core_function',
    label: '核心功能与使用体验',
    order: 3,
    pattern:
      /吸水|速干|吹干|毛躁|护发|效果|性能|效率|发热|续航|噪音|功率|吸力|防水|防滑|固定|纽扣|扣|环扣|松紧|滑落|稳固|勒|紧绷|好用|实用|便捷|安装|操作|清洁|清洗|机洗|absorb|dry|frizz|slip|button|loop|elastic|secure|stay|tight|work|performance|easy|wash|clean/i
  },
  {
    id: 'design_look',
    label: '外观与颜值设计',
    order: 4,
    pattern:
      /外观|颜值|印花|图案|颜色|配色|色差|款式|设计|好看|可爱|时尚|美观|质感|造型|风格|print|pattern|color|colour|design|cute|look|style|aesthetic|pretty/i
  },
  {
    id: 'price_value',
    label: '价格与性价比',
    order: 5,
    pattern:
      /价格|性价比|贵|便宜|划算|超值|值得|套装|多件|数量|单价|溢价|pack|price|value|expensive|cheap|worth|budget|deal/i
  },
  {
    id: 'packaging_service',
    label: '包装与物流售后',
    order: 6,
    pattern:
      /包装|礼盒|送礼|礼物|物流|发货|快递|客服|售后|退货|退款|说明|配件|赠品|package|packaging|shipping|delivery|service|refund|return|gift|instruction/i
  }
];

const OTHER_DIMENSION: EvaluationDimension = {
  id: 'other',
  label: '其他特点',
  order: 99
};

export function classifyInsightDimension(item: ReviewInsight): EvaluationDimension {
  const text = `${item.tag || ''} ${item.actionAdvice || ''}`;
  for (const rule of DIMENSION_RULES) {
    if (rule.pattern.test(text)) {
      return { id: rule.id, label: rule.label, order: rule.order };
    }
  }
  return OTHER_DIMENSION;
}

function sortBySalience(a: ReviewInsight, b: ReviewInsight): number {
  if (b.mentionRatioPct !== a.mentionRatioPct) {
    return b.mentionRatioPct - a.mentionRatioPct;
  }
  if (b.mentionCount !== a.mentionCount) {
    return b.mentionCount - a.mentionCount;
  }
  return a.sortOrder - b.sortOrder;
}

export function reviewCounts(buckets: ReviewBucket[], asin = '') {
  let pain = 0,
    delight = 0,
    review = 0;
  for (const b of buckets) {
    if (asin && b.asin.toUpperCase() !== asin.toUpperCase()) continue;
    if (b.insightType === 'pain_point') pain += b.count;
    else if (b.insightType === 'delight_point') delight += b.count;
    else review += b.count;
  }
  return { pain, delight, review, all: pain + delight + review, structured: pain + delight };
}

export function computeStarStats(buckets: ReviewBucket[]): ProductStarStats {
  const dist: Record<number, number> = { 1: 0, 2: 0, 3: 0, 4: 0, 5: 0 };
  let rated = 0,
    vpKnown = 0,
    vpTrue = 0;
  for (const b of buckets) {
    if (b.rating >= 1 && b.rating <= 5) {
      rated += b.count;
      dist[b.rating] += b.count;
    }
    vpKnown += b.verifiedKnown;
    vpTrue += b.verifiedTrue;
  }
  const fiveStarPct = rated > 0 ? (dist[5] / rated) * 100 : 0;
  const lowStarPct = rated > 0 ? ((dist[1] + dist[2]) / rated) * 100 : 0;
  return { dist, rated, fiveStarPct, lowStarPct, vpKnown, vpTrue };
}

function extractRoleLabel(opt: ReviewProductOption): string {
  if (opt.roleLabel) return opt.roleLabel;
  const match = opt.label.match(/[（(]([^）)]+)[）)]/);
  if (match?.[1]) return match[1];
  return opt.isTarget ? '当前分析商品' : '竞品';
}

export function buildProductSummaries(
  options: ReviewProductOption[],
  insights: ReviewInsight[],
  buckets: ReviewBucket[]
): ProductReviewSummary[] {
  const byAsin = new Map<string, ReviewInsight[]>();
  for (const item of insights) {
    const key = (item.competitorAsin || '').trim().toUpperCase();
    if (!key) continue;
    const list = byAsin.get(key) || [];
    list.push(item);
    byAsin.set(key, list);
  }

  return options.map((opt, idx) => {
    const key = opt.asin.trim().toUpperCase();
    const list = byAsin.get(key) || [];
    const painPoints = list.filter((i) => i.insightType === 'pain_point').toSorted(sortBySalience);
    const delightPoints = list
      .filter((i) => i.insightType === 'delight_point')
      .toSorted(sortBySalience);
    const productBuckets = buckets.filter((b) => b.asin.toUpperCase() === key);
    const rawCount = reviewCounts(productBuckets).review;
    const roleLabel = extractRoleLabel(opt);
    const displayTitle = opt.titleZh?.trim() || opt.title?.trim() || opt.asin;
    return {
      asin: opt.asin,
      option: opt,
      roleLabel,
      displayTitle,
      isTarget: Boolean(opt.isTarget) || roleLabel === '当前分析商品',
      accent: getProductAccent(idx),
      painPoints,
      delightPoints,
      rawCount,
      totalItems: rawCount + painPoints.length + delightPoints.length,
      hasInsights: painPoints.length > 0 || delightPoints.length > 0,
      topPain: painPoints[0],
      topDelight: delightPoints[0],
      stars: computeStarStats(productBuckets)
    };
  });
}

export interface CommonDimensionCluster {
  dimension: EvaluationDimension;
  insightType: 'pain_point' | 'delight_point';
  productAsins: string[];
  items: ReviewInsight[];
  maxRatioPct: number;
  totalMentions: number;
}

export interface UniqueProductTraits {
  summary: ProductReviewSummary;
  pains: Array<{ item: ReviewInsight; dimension: EvaluationDimension }>;
  delights: Array<{ item: ReviewInsight; dimension: EvaluationDimension }>;
}

export interface ConsolidatedInsightsModel {
  commonPains: CommonDimensionCluster[];
  commonDelights: CommonDimensionCluster[];
  uniqueByProduct: UniqueProductTraits[];
  unassignedInsights: ReviewInsight[];
  commonKeySet: Set<string>;
}

function sortClusters(a: CommonDimensionCluster, b: CommonDimensionCluster): number {
  if (b.productAsins.length !== a.productAsins.length) {
    return b.productAsins.length - a.productAsins.length;
  }
  if (b.maxRatioPct !== a.maxRatioPct) {
    return b.maxRatioPct - a.maxRatioPct;
  }
  return a.dimension.order - b.dimension.order;
}

export function buildConsolidatedInsights(
  summaries: ProductReviewSummary[],
  insights: ReviewInsight[]
): ConsolidatedInsightsModel {
  const structured = insights
    .filter((i) => i.insightType === 'pain_point' || i.insightType === 'delight_point')
    .toSorted(sortBySalience);

  const summaryMap = new Map<string, ProductReviewSummary>();
  for (const s of summaries) {
    summaryMap.set(s.asin.trim().toUpperCase(), s);
  }

  const unassignedInsights: ReviewInsight[] = [];
  const buckets = new Map<
    string,
    {
      dimension: EvaluationDimension;
      insightType: 'pain_point' | 'delight_point';
      asins: Set<string>;
      items: ReviewInsight[];
    }
  >();

  for (const item of structured) {
    const asinKey = (item.competitorAsin || '').trim().toUpperCase();
    if (!asinKey || !summaryMap.has(asinKey)) {
      unassignedInsights.push(item);
      continue;
    }
    const dim = classifyInsightDimension(item);
    const type = item.insightType as 'pain_point' | 'delight_point';
    const key = `${type}::${dim.id}`;
    const existing = buckets.get(key) || {
      dimension: dim,
      insightType: type,
      asins: new Set<string>(),
      items: []
    };
    existing.asins.add(asinKey);
    existing.items.push(item);
    buckets.set(key, existing);
  }

  const commonPains: CommonDimensionCluster[] = [];
  const commonDelights: CommonDimensionCluster[] = [];
  const commonKeySet = new Set<string>();
  const uniqueMap = new Map<string, UniqueProductTraits>();

  for (const s of summaries) {
    uniqueMap.set(s.asin.trim().toUpperCase(), {
      summary: s,
      pains: [],
      delights: []
    });
  }

  for (const [key, bucket] of buckets.entries()) {
    if (bucket.asins.size >= 2) {
      commonKeySet.add(key);
      const sortedItems = bucket.items.toSorted(sortBySalience);
      const cluster: CommonDimensionCluster = {
        dimension: bucket.dimension,
        insightType: bucket.insightType,
        productAsins: Array.from(bucket.asins),
        items: sortedItems,
        maxRatioPct: sortedItems.reduce((m, x) => Math.max(m, x.mentionRatioPct), 0),
        totalMentions: sortedItems.reduce((s, x) => s + x.mentionCount, 0)
      };
      if (bucket.insightType === 'pain_point') commonPains.push(cluster);
      else commonDelights.push(cluster);
    } else {
      for (const item of bucket.items) {
        const asinKey = (item.competitorAsin || '').trim().toUpperCase();
        const entry = uniqueMap.get(asinKey);
        if (!entry) continue;
        if (bucket.insightType === 'pain_point') {
          entry.pains.push({ item, dimension: bucket.dimension });
        } else {
          entry.delights.push({ item, dimension: bucket.dimension });
        }
      }
    }
  }

  const sortedCommonPains = commonPains.toSorted(sortClusters);
  const sortedCommonDelights = commonDelights.toSorted(sortClusters);

  const uniqueByProduct = Array.from(uniqueMap.values()).filter(
    (entry) => entry.pains.length > 0 || entry.delights.length > 0
  );

  return {
    commonPains: sortedCommonPains,
    commonDelights: sortedCommonDelights,
    uniqueByProduct,
    unassignedInsights,
    commonKeySet
  };
}

export interface SideBySideDimensionRow {
  dimension: EvaluationDimension;
  byAsin: Record<string, { pains: ReviewInsight[]; delights: ReviewInsight[] }>;
  totalInsights: number;
}

export function buildSideBySideMatrix(
  selectedSummaries: ProductReviewSummary[]
): SideBySideDimensionRow[] {
  const rowMap = new Map<string, SideBySideDimensionRow>();

  for (const summary of selectedSummaries) {
    const allStructured = [...summary.painPoints, ...summary.delightPoints];
    for (const item of allStructured) {
      const dim = classifyInsightDimension(item);
      let row = rowMap.get(dim.id);
      if (!row) {
        row = {
          dimension: dim,
          byAsin: {},
          totalInsights: 0
        };
        for (const s of selectedSummaries) {
          row.byAsin[s.asin] = { pains: [], delights: [] };
        }
        rowMap.set(dim.id, row);
      }
      const cell = row.byAsin[summary.asin];
      if (cell) {
        if (item.insightType === 'pain_point') cell.pains.push(item);
        else cell.delights.push(item);
        row.totalInsights += 1;
      }
    }
  }

  return Array.from(rowMap.values()).toSorted((a, b) => {
    if (a.dimension.order !== b.dimension.order) {
      return a.dimension.order - b.dimension.order;
    }
    return b.totalInsights - a.totalInsights;
  });
}
