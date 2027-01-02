export type ResearchStatus =
  | 'STATUS_PENDING'
  | 'STATUS_IN_PROGRESS'
  | 'STATUS_APPROVED'
  | 'STATUS_REJECTED';

export type ResearchTrend = 'TREND_UNKNOWN' | 'TREND_UPTREND' | 'TREND_STABLE' | 'TREND_DOWNTREND';

export type CompetitorRole =
  | 'ROLE_BENCHMARK'
  | 'ROLE_DIRECT'
  | 'ROLE_BUDGET'
  | 'ROLE_OTHER'
  | 'ROLE_SIBLING';

export type ConflictChoice =
  | 'CONFLICT_CHOICE_KEEP_EXISTING'
  | 'CONFLICT_CHOICE_USE_INCOMING'
  | 'CONFLICT_CHOICE_SKIP_EMPTY_ROW';

export type ResearchImportKind = 'product_profile' | 'product_monthly' | 'keyword_monthly';

export interface ResearchRecord {
  archived?: boolean;
  name?: string;
  groupName?: string;
  groupMembers?: { id: string; asin: string }[];
  id: string;
  marketplace: string;
  targetAsin: string;
  status: ResearchStatus;
  noteTrend: string;
  noteDiff: string;
  noteSummary: string;
  version: string;
  updatedAt?: string;
  lastConcludedAt?: string;
}

export interface ResearchProduct {
  asin: string;
  parentAsin?: string;
  title?: string;
  titleZh?: string;
  titleEn?: string;
  imageUrl?: string;
  sellerRegion?: string;
  sellerName?: string;
  currency: string;
  priceMinor?: string;
  priceAsOf?: string;
  fulfillment?: string;
  launchDate?: string;
  ratingHundredths?: number;
  reviewCount?: string;
  netWeightGrams?: number;
  grossWeightGrams?: number;
}

export interface MonthlyPoint {
  salesLowerBound?: boolean;
  revenueLowerBound?: boolean;
  month: string;
  sales?: string;
  revenueMinor?: string;
  avgPriceMinor?: string;
  bsrRank?: string;
  bsrCategory?: string;
  avgPriceDerived: boolean;
  incomplete: boolean;
  importedAt?: string;
  sourceAsOf?: string;
  source: string;
}

export interface ResearchStats {
  avgMonthlySalesLowerBound?: boolean;
  avgMonthlySales?: string;
  validSalesMonths: number;
  trendLevel?: string;
  lastSalesMonth?: string;
  missingTailMonths?: number;
  recentAvgSales?: string;
  recentAvgLowerBound?: boolean;
  recentState?: string;
  peakMonth?: string;
  repeatedSwings?: boolean;
  changeBp?: number;
  changeBound?: string;
  quarterYoyBp?: number;
  streak?: string;
  yoyBp?: number;
  peakValleyRatioBp?: string;
  trend: ResearchTrend;
  warnings: string[];
}

export interface UpstreamSummary {
  imageUrl?: string;
  matched: boolean;
  manualStatus?: string;
  profitMarginBp?: number;
  unitProfitMinor?: string;
  calculatedAt?: string;
  categoryPath?: string[];
}

export interface ResearchKeyword {
  id: string;
  text: string;
  textZh?: string;
  latestSearchVolume?: string;
  latestMonth?: string;
}

export interface KeywordPoint {
  month: string;
  searchVolume?: string;
  purchaseVolume?: string;
  purchaseRateBp?: number;
  abaRank?: string;
  importedAt?: string;
  sourceAsOf?: string;
  source: string;
}

export interface KeywordLink {
  keyword: ResearchKeyword;
  rankOrder: number;
  trafficShareBp?: number;
  trafficAsOf?: string;
  visible: boolean;
  points: KeywordPoint[];
  sourceAsins?: string[];
}

export interface SubjectKeywords {
  asin: string;
  keywordIds: string[];
}

export type ValueMetricFieldSource = 'manual' | 'auto_extract' | 'csv_import';

export interface CompetitorValueMetrics {
  spec?: string;
  material?: string;
  packQty?: number;
  priceOverrideMinor?: string;
  totalSales?: string;
  fbaFeeMinor?: string;
  variationCount?: number;
  allTrafficKeywords?: number;
  organicKeywords?: number;
  adKeywords?: number;
  recommendedKeywords?: number;
  specSource?: string;
  materialSource?: string;
  packQtySource?: string;
}

export interface CompetitorValueMetricsPatch {
  asin: string;
  spec?: string;
  material?: string;
  packQty?: number;
  clearPackQty?: boolean;
  priceOverrideMinor?: string;
  clearPriceOverride?: boolean;
  totalSales?: string;
  clearTotalSales?: boolean;
  fbaFeeMinor?: string;
  clearFbaFee?: boolean;
  variationCount?: number;
  clearVariationCount?: boolean;
  allTrafficKeywords?: number;
  clearAllTrafficKeywords?: boolean;
  organicKeywords?: number;
  clearOrganicKeywords?: boolean;
  adKeywords?: number;
  clearAdKeywords?: boolean;
  recommendedKeywords?: number;
  clearRecommendedKeywords?: boolean;
  source?: ValueMetricFieldSource;
}

export interface BatchUpdateCompetitorValueMetricsResponse {
  result: MutationResult;
  updatedCount: number;
  skippedAsins: string[];
}

export interface CompetitorItem {
  upstream?: UpstreamSummary;
  product: ResearchProduct;
  role: CompetitorRole;
  selected: boolean;
  sortOrder: number;
  stats: ResearchStats;
  points?: MonthlyPoint[];
  hasResearch?: boolean;
  researchStatus?: ResearchStatus;
  inScreening?: boolean;
  manualStatus?: string;
  valueMetrics?: CompetitorValueMetrics;
}

export type CleanupCompetitorsAction = 'remove' | 'exclude_avg';
export type CleanupScreeningSyncMode = 'none' | 'exclude' | 'delete';

export interface CleanupCompetitorsResponse {
  result: MutationResult;
  affectedCount: number;
  screeningAffectedCount: number;
  protectedKeptCount: number;
  protectedResearchCount: number;
}

export interface ComparisonSummary {
  competitorAvgPriceMinor?: string;
  effectivePriceCount: number;
  priceGapBp?: number;
  warnings: string[];
}

export interface AuditLogItem {
  id: string;
  commandType: string;
  actorDisplayName: string;
  beforeJson: string;
  afterJson: string;
  resultVersion: string;
  createdAt?: string;
}

export interface CostComponent {
  name: string;
  unitWeightG: number;
  quantity: number;
  unitCostCny: number;
}

export interface ShippingChannelInput {
  name: string;
  transitDays: string;
  volumetricFactor: number;
  rateCnyPerKg: number;
  selected: boolean;
}

export interface ShippingChannelComputed extends ShippingChannelInput {
  cartonVolumetricWeightKg: number;
  cartonBillableWeightKg: number;
  totalBillableWeightKg: number;
  totalFreightCny: number;
  unitFreightCny: number;
}

export interface CostPlanInput {
  name: string;
  notes: string;
  isActive: boolean;
  packQty: number;

  components: CostComponent[];
  unitWeightOverrideG?: number;

  unitLengthCm: number;
  unitWidthCm: number;
  unitHeightCm: number;

  cartonLayersL: number;
  cartonLayersW: number;
  cartonLayersH: number;
  cartonMixIndex?: number;
  unitsPerCartonOverride?: number;
  cartonLengthCm: number;
  cartonWidthCm: number;
  cartonHeightCm: number;
  cartonTareWeightKg: number;
  cartonCount: number;

  shippingChannels: ShippingChannelInput[];

  sellPriceUsd: number;
  couponUsd: number;
  exchangeRate: number;
  purchaseCostCny: number;
  packagingCostCny: number;
  otherLandedCny: number;

  fbaFeeOverrideUsd?: number;
  storageSeason: 'off_peak' | 'peak' | string;
  storageDays: number;
  storageFeeOverrideUsd?: number;
  inboundPlacementUsd: number;

  referralFeePct: number;
  adAcosPct: number;
  returnRatePct: number;
  otherUsd: number;
}

export interface CostPlanComputed {
  unitWeightG: number;
  componentsCostCny: number;

  unitLengthIn: number;
  unitWidthIn: number;
  unitHeightIn: number;
  unitVolumeFt3: number;

  fbaSizeTier: string;
  fbaWeightBracket: string;
  fbaActualWeightLb: number;
  fbaVolumetricWeightLb: number;
  fbaBillableWeightLb: number;
  fbaBillableWeightG: number;
  fbaFulfillmentFeeUsd: number;
  fbaFeeIsOverride: boolean;
  fbaStorageFeeUsd: number;
  storageFeeIsOverride: boolean;
  fbaTotalUsd: number;

  unitsPerCarton: number;
  totalUnits: number;
  cartonVolumeCbm: number;
  cartonGrossWeightKg: number;
  shippingChannels: ShippingChannelComputed[];
  selectedChannelName: string;
  selectedUnitFreightCny: number;
  selectedTotalFreightCny: number;

  netRevenueUsd: number;
  unitEquivPriceUsd: number;
  productAndPkgUsd: number;
  firstLegUsd: number;
  landedCostUsd: number;
  referralFeeUsd: number;
  adCostUsd: number;
  returnLossUsd: number;
  totalCostUsd: number;

  netProfitUsd: number;
  netProfitCny: number;
  netMarginPct: number;
  roiPct: number;
  breakevenAcosPct: number;
  breakevenPriceUsd: number;

  batchTotalInvestmentCny: number;
  batchTotalProfitCny: number;
}

export interface CostPlan {
  ownerResearchId?: string;
  snapshotAsin?: string;
  targetGroupId?: string;
  benchmarkSnapshot?: string;
  id: string;
  sortOrder: number;
  input: CostPlanInput;
  computed: CostPlanComputed;
  createdAt?: string;
  updatedAt?: string;
}

export interface CostPlanSummary {
  id: string;
  name: string;
  sellPriceUsd: number;
  netProfitUsd: number;
  netMarginPct: number;
  roiPct: number;
  fbaSizeTier: string;
  updatedAt?: string;
}

export interface ReviewSummary {
  reviewCount: number;
  targetReviewCount: number;
  reviewedAsinCount: number;
  painPointCount: number;
  delightPointCount: number;
  latestAnalysisStatus: '' | 'running' | 'succeeded' | 'failed' | 'unknown' | string;
  analyzedAsinCount: number;
  analyzedReviewCount: number;
  analysisOverview: string;
  topPainPoints: string[];
  topDelightPoints: string[];
  latestAnalysisAt?: string;
}

export interface ResearchListItem {
  record: ResearchRecord;
  product: ResearchProduct;
  upstream: UpstreamSummary;
  stats: ResearchStats;
  sparkline: MonthlyPoint[];
  firstKeyword?: ResearchKeyword;
  keywords?: ResearchKeyword[];
  competitorCount: number;
  comparison: ComparisonSummary;
  activeCostPlan?: CostPlanSummary;
  reviewSummary?: ReviewSummary;
}

export interface ResearchKpis {
  researchCount: string;
  approvedCount: string;
  avgMonthlySales?: string;
  validProductCount: string;
  competitorLinkCount: string;
}

export interface ResearchListResponse {
  items: ResearchListItem[];
  total: string;
  kpis: ResearchKpis;
  endMonth: string;
  page: number;
  pageSize: number;
  calculatedAt?: string;
}

export type ReviewInsightType = 'review' | 'pain_point' | 'delight_point';

export interface ReviewInsightInput {
  competitorAsin: string;
  insightType: ReviewInsightType;
  tag: string;
  mentionCount: number;
  mentionRatioPct: number;
  sampleQuote: string;
  actionAdvice: string;
}

export interface ReviewInsight extends ReviewInsightInput {
  id: string;
  sortOrder: number;
  reviewTitle?: string;
  reviewTitleZh?: string;
  sampleQuoteZh?: string;
  rating?: number;
  authorName?: string;
  reviewDate?: string;
  verifiedPurchase?: boolean;
  helpfulVotes?: number;
  externalReviewId?: string;
  reviewUrl?: string;
  source?: string;
  observedAt?: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface TranslateResearchContentResult {
  translatedTitlesCount: number;
  translatedReviewsCount: number;
  translatedKeywordsCount?: number;
  skippedCount: number;
  failedCount: number;
  providerUsed: string;
  warnings: string[];
}

export interface ReviewAnalysisFilter {
  minRating?: number;
  maxRating?: number;
}

export interface ReviewAnalysisRatingBucket {
  rating: number;
  count: number;
}

export interface ReviewAnalysisSummary {
  overview: string;
  userProfileAndScenarios: string;
  differentiationAdvice: string;
  ratingDistribution?: ReviewAnalysisRatingBucket[];
}

export interface ReviewAnalysisEvidence {
  reviewId: string;
  quote: string;
  quoteLang: string;
  rating?: number;
  reviewDate?: string;
  deleted?: boolean;
}

export interface ReviewAnalysisCandidate {
  candidateId: string;
  insightType: 'pain_point' | 'delight_point' | string;
  tag: string;
  mentionCount: number;
  mentionRatioPct: number;
  sampleQuote: string;
  sampleQuoteLang: string;
  representativeReviewId: string;
  representativeReviewDeleted?: boolean;
  evidenceReviewIds: string[];
  evidences: ReviewAnalysisEvidence[];
  actionAdvice: string;
  adopted: boolean;
  adoptedInsightId?: string;
  adoptedInsightDeleted?: boolean;
  adoptedAt?: string;
}

export interface ReviewAnalysisReport {
  id: string;
  asin: string;
  requestId: string;
  status: 'running' | 'succeeded' | 'failed' | 'unknown' | string;
  filter?: ReviewAnalysisFilter;
  totalReviewCount: number;
  eligibleReviewCount: number;
  analyzedReviewCount: number;
  samplingNote?: string;
  summary?: ReviewAnalysisSummary;
  painPoints: ReviewAnalysisCandidate[];
  delightPoints: ReviewAnalysisCandidate[];
  provider?: string;
  model?: string;
  promptTokens?: number;
  completionTokens?: number;
  errorMessage?: string;
  createdAt?: string;
}

export interface AnalyzeResearchReviewsResult {
  report: ReviewAnalysisReport;
  inProgress: boolean;
  deduplicated: boolean;
}

export interface ApplyReviewAnalysisCandidateInput {
  candidateId: string;
  tag?: string;
  sampleQuote?: string;
  actionAdvice?: string;
}

export interface ApplyReviewAnalysisInsightsResult {
  result: MutationResult;
  insightIds: string[];
  alreadyAdoptedCandidateIds: string[];
  insights: ReviewInsight[];
}

export interface ResearchAmazonFieldChange {
  field: string;
  label: string;
  oldDisplay: string;
  newDisplay: string;
  rawText?: string;
}

export interface ResearchAmazonFieldDiff {
  field: string;
  label: string;
  currentDisplay: string;
  incomingDisplay: string;
  incomingRaw?: string;
}

export interface FetchResearchProductFromAmazonResult {
  product?: ResearchProduct;
  filledFields: ResearchAmazonFieldChange[];
  unchangedFields: string[];
  pendingDiffs: ResearchAmazonFieldDiff[];
  unavailableFields: string[];
  confirmToken: string;
  warnings: string[];
  source: string;
  observedAt?: string;
}

export interface ConfirmResearchAmazonProductDiffsResult {
  product?: ResearchProduct;
  appliedFields: ResearchAmazonFieldChange[];
  skippedFields: string[];
  staleDiffs: ResearchAmazonFieldDiff[];
  nextConfirmToken: string;
  conflict: boolean;
}

export interface OverwrittenManualReview {
  reviewId: string;
  previousInsightType: string;
  previousTag: string;
  sampleQuote: string;
}

export interface ResearchAmazonReviewDiff {
  reviewId: string;
  externalReviewId: string;
  currentTitle: string;
  currentBody: string;
  currentRating?: number;
  currentInsightType: string;
  incomingTitle: string;
  incomingBody: string;
  incomingRating?: number;
  incomingAuthor: string;
  incomingReviewDate: string;
  incomingVerified?: boolean;
  incomingHelpfulVotes?: number;
  incomingReviewUrl: string;
}

export interface FetchResearchReviewsFromAmazonResult {
  page: number;
  hasNextPage: boolean;
  nextPage: number;
  isDetailSample: boolean;
  insertedCount: number;
  overwrittenManualCount: number;
  updatedScrapedCount: number;
  overwrittenManualReviews: OverwrittenManualReview[];
  pendingDiffs: ResearchAmazonReviewDiff[];
  confirmToken: string;
  warnings: string[];
  source: string;
  observedAt?: string;
}

export interface ConfirmResearchAmazonReviewDiffsResult {
  appliedReviewIds: string[];
  skippedReviewIds: string[];
  staleDiffs: ResearchAmazonReviewDiff[];
  nextConfirmToken: string;
  conflict: boolean;
}

export interface ReviewSampleStats {
  totalCount: number;
  ratedCount: number;
  ratingDistribution: Record<string, number>;
  verifiedKnownCount: number;
  verifiedTrueCount: number;
}

export interface ReviewBucket {
  asin: string;
  insightType: ReviewInsightType;
  rating: number;
  count: number;
  verifiedKnown: number;
  verifiedTrue: number;
}

export interface ListResearchReviewsResult {
  buckets: ReviewBucket[];
  page: number;
  pendingIds: string[];
  reviews: ReviewInsight[];
  stats: ReviewSampleStats;
}

export type ResearchDetailSection =
  | 'overview'
  | 'competitors'
  | 'competitor_points'
  | 'keywords'
  | 'reviews'
  | 'cost_plans'
  | 'logs';

export interface ResearchDetailCounts {
  keywordCount: number;
  competitorCount: number;
  valueAnalysisFilledCount: number;
  reviewInsightCount: number;
  costPlanCount: number;
  logCount: number;
}

export interface ResearchLabelGroup {
  id: string;
  name: string;
  color: string;
  sortOrder: number;
  asins: string[];
}
export interface ResearchDetail {
  labelGroups?: ResearchLabelGroup[];
  historicalGroupIds?: string[];
  record: ResearchRecord;
  product: ResearchProduct;
  targetValueMetrics?: CompetitorValueMetrics;
  targetSelected?: boolean;
  upstream: UpstreamSummary;
  stats12m: ResearchStats;
  stats24m: ResearchStats;
  endMonth: string;
  points: MonthlyPoint[];
  keywords: KeywordLink[];
  competitors: CompetitorItem[];
  comparison: ComparisonSummary;
  recentLogs: AuditLogItem[];
  warnings: string[];
  costPlans?: CostPlan[];
  reviewInsights?: ReviewInsight[];
  subjectKeywords?: SubjectKeywords[];
  counts?: ResearchDetailCounts;
}

export interface MutationResult {
  effectiveResearchId?: string;
  effectiveVersion?: string;
  savedId?: string;
  version: string;
  updatedAt?: string;
}

export interface ResearchImportRow {
  rowNumber: number;
  entityKey: string;
  action: 'insert' | 'update' | 'noop' | 'skipped' | 'conflict' | 'error' | string;
  normalizedJson: string;
  issues: string[];
  resolution?: string;
}

export interface ResearchImportPreview {
  batchId: string;
  previewToken?: string;
  status: string;
  rowCount: number;
  errorCount: number;
  conflictCount: number;
  rows: ResearchImportRow[];
  expiresAt?: string;
  summaryJson: string;
}

export interface CommitImportResult {
  batchId: string;
  status: string;
  inserted: number;
  updated: number;
  unchanged: number;
  committedAt?: string;
}

export interface ListResearchFilters {
  marketplace: string;
  months: 12 | 24;
  endMonth?: string;
  keyword?: string;
  statuses?: ResearchStatus[];
  manualStatus?: string;
  highMarginOnly?: boolean;
  minProfitMarginBp?: number;
  trendLevels?: string[];
  uptrendOnly?: boolean;
  sortBy?: string;
  descending?: boolean;
  page: number;
  pageSize: number;
}

export class ResearchApiError extends Error {
  status: number;
  reason: string;
  currentVersion?: string;
  fieldViolations?: Record<string, string>;

  constructor(
    message: string,
    status: number,
    reason = 'UNKNOWN_ERROR',
    currentVersion?: string,
    fieldViolations?: Record<string, string>
  ) {
    super(message);
    this.name = 'ResearchApiError';
    this.status = status;
    this.reason = reason;
    this.currentVersion = currentVersion;
    this.fieldViolations = fieldViolations;
  }
}

export const UPSTREAM_STATUS_LABELS: Record<string, string> = {
  approved: '人工保留',
  rejected: '人工淘汰',
  unsure: '人工观察',
  pending: '待人工复核'
};

export const STATUS_LABELS: Record<ResearchStatus, string> = {
  STATUS_PENDING: '待调研',
  STATUS_IN_PROGRESS: '调研中',
  STATUS_APPROVED: '建议开发',
  STATUS_REJECTED: '放弃'
};

export const SHORT_LEVELS: Record<string, string> = {
  rapid_up: '快速上涨',
  up: '上涨',
  stable: '平稳',
  down: '下跌',
  rapid_down: '快速下跌'
};
export const SALES_LEVELS: Record<string, string> = {
  rising: '整体上涨',
  uneven_up: '波动上涨',
  oscillating: '震荡波动',
  steady: '基本平稳',
  uneven_down: '波动下跌',
  falling: '整体下跌',
  peak_drop: '高峰后回落',
  unclear: '方向不明',
  short: '短期观察',
  unknown: '趋势不确定'
};

const recentStates: Record<string, string> = {
  flat: '近期平稳',
  low_flat: '低位趋稳',
  low_variable: '低位波动',
  rebound: '近期回升',
  pullback: '近期回落',
  up: '近3月连涨',
  down: '近3月连跌',
  variable: '近期波动'
};
export function salesTrendLabel(stats: ResearchStats) {
  const level = stats.trendLevel ?? '';
  const label = SALES_LEVELS[level] ?? SHORT_LEVELS[level] ?? TREND_LABELS[stats.trend];
  const estimated =
    stats.warnings?.includes('estimated_shape') || stats.changeBound === 'estimated';
  return (
    (Object.hasOwn(SHORT_LEVELS, level) ? '短期环比 · ' : '') + label + (estimated ? ' · 估算' : '')
  );
}
export function recentSalesLabel(stats: ResearchStats) {
  if (stats.recentAvgSales === undefined) return '';
  const when = stats.missingTailMonths ? '截至' + stats.lastSalesMonth + ' ' : '';
  const avg = Number(stats.recentAvgSales).toLocaleString('zh-CN');
  return when + '近3月月均 ' + (stats.recentAvgLowerBound ? '≥ ' : '') + avg + ' 件/月';
}
export function salesFeatures(stats: ResearchStats) {
  const state = recentStates[stats.recentState ?? ''];
  const stale = stats.missingTailMonths ?? 0;
  return [
    state && (stale ? state.replace('近期', '当时').replace('近3月', '末3个月') : state),
    stats.peakMonth && stats.peakMonth + ' 异常高峰',
    stats.repeatedSwings && stats.trendLevel !== 'oscillating' && '多次反转',
    stale > 0 && '最近' + stale + '个月缺数据'
  ]
    .filter(Boolean)
    .join(' · ');
}
export function salesChangeLabel(stats: ResearchStats) {
  if (stats.changeBp === undefined) return '';
  const rate = (stats.changeBp / 100).toFixed(1);
  return (
    '近3月环比 ' +
    (stats.changeBp > 0 ? '+' : '') +
    rate +
    '%' +
    (stats.changeBound === 'estimated' ? '（含下限估算）' : '')
  );
}

const recordedSalesTotal = (rows: MonthlyPoint[]) =>
  (rows.some((p) => p.salesLowerBound) ? '≥' : '') +
  rows.reduce((sum, p) => sum + Number(p.sales), 0).toLocaleString('zh-CN');

export function salesTrendHint(stats: ResearchStats, points: MonthlyPoint[]) {
  if (stats.changeBp === undefined) return undefined;
  const months = points.filter((p) => !p.incomplete).slice(-6);
  if (months.length !== 6 || months.some((p) => p.sales === undefined)) return undefined;
  const note = stats.changeBound === 'estimated' ? '按记录值估算，实际销量变化可能不同。' : '';
  return (
    '近3个月合计' +
    recordedSalesTotal(months.slice(3)) +
    '件，前3个月合计' +
    recordedSalesTotal(months.slice(0, 3)) +
    '件。' +
    note
  );
}

export const TREND_LABELS: Record<ResearchTrend, string> = {
  TREND_UPTREND: '上升',
  TREND_STABLE: '平稳',
  TREND_DOWNTREND: '下滑',
  TREND_UNKNOWN: '样本不足'
};

export const ROLE_LABELS: Record<CompetitorRole, string> = {
  ROLE_SIBLING: '同父体子体',
  ROLE_BENCHMARK: '标杆',
  ROLE_DIRECT: '直接竞品',
  ROLE_BUDGET: '低价竞品',
  ROLE_OTHER: '其他'
};

export const WARNING_LABELS: Record<string, string> = {
  lower_bound_sales: '子体销量包含下限观测，月均和累计为下限；暂不计算精确同比、涨跌与峰谷比',
  missing_sales_history: '缺少商品月度销量历史（请导入「商品月度数据」CSV/XLSX）',
  incomplete_month: '月度销量包含未完结月份，仅供参考',
  zero_denominator: '基期销量为 0，无法计算同比或趋势涨跌幅',
  missing_keywords: '尚未关联核心关键词（请先导入「关键词月度数据」，再在下方搜索关联）',
  missing_competitor_data: '尚未添加竞品对比（可在下方「竞品对比」输入竞品 ASIN 添加）',
  missing_competitor_price:
    '缺少有效的竞品价格（需选中竞品并导入近 90 天内的「商品基础信息」售价）',
  missing_target_price:
    '缺少有效的当前分析商品售价（或价格已超过 90 天未更新，请导入「商品基础信息」）'
};

export const COMMAND_LABELS: Record<string, string> = {
  ensure_research: '创建调研',
  set_competitor: '更新竞品',
  BatchSetCompetitors: '批量添加竞品',
  remove_competitor: '移除竞品',
  SwitchPrimarySubject: '修改市场默认商品（历史）',
  RenameResearch: '重命名市场',
  attach_keyword: '关联关键词',
  remove_keyword: '移除关键词',
  set_keyword_visibility: '切换关键词显隐',
  reorder_keywords: '调整关键词排序',
  save_conclusion: '保存人工结论',
  SaveCostPlan: '保存详细成本方案',
  DeleteCostPlan: '删除详细成本方案',
  SetActiveCostPlan: '切换主推成本方案',
  SaveReviewInsight: '保存评论洞察',
  ApplyReviewAnalysisInsights: '批量采纳 AI 评论洞察',
  DeleteReviewInsight: '删除评论洞察'
};

export function formatMinorUSD(minor?: string): string {
  if (minor === undefined || minor === null || minor === '') return '暂无';
  const n = Number(minor);
  if (!Number.isFinite(n)) return '暂无';
  return `$${(n / 100).toFixed(2)}`;
}

export function formatBpPercent(bp?: number, showSign = false): string {
  if (bp === undefined || bp === null || !Number.isFinite(bp)) return '暂无';
  const val = bp / 100;
  const sign = showSign && val > 0 ? '+' : '';
  return `${sign}${val.toFixed(1)}%`;
}

export function formatRatioBp(bp?: string): string {
  if (!bp) return '暂无';
  const n = Number(bp);
  if (!Number.isFinite(n)) return '暂无';
  return `${(n / 10000).toFixed(2)}x`;
}

export function formatInteger(val?: string | number): string {
  if (val === undefined || val === null || val === '') return '暂无';
  const n = Number(val);
  if (!Number.isFinite(n)) return '暂无';
  return n.toLocaleString('zh-CN');
}

export function formatRating(hundredths?: number): string {
  if (hundredths === undefined || hundredths === null || !Number.isFinite(hundredths))
    return '暂无';
  return (hundredths / 100).toFixed(2);
}

export function formatDateTimeShort(iso?: string): string {
  if (!iso) return '暂无';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString('zh-CN', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit'
  });
}

export function newOperationId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  return `op-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;
}
