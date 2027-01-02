package marketdata

import "time"

// MonthlyObservation 表示某个月份的原始商品销量/均价/BSR 事实，可供选品研究、产品运营与竞品监控复用。
type MonthlyObservation struct {
	SalesLowerBound     bool
	RevenueLowerBound   bool
	StatMonth           time.Time
	MonthlySales        *int64
	MonthlyRevenueMinor *int64
	AvgPriceMinor       *int64
	BSRRank             *int64
	BSRCategory         *string
	Source              string
	SourceAsOf          *time.Time
	ImportedAt          *time.Time
}

// MonthlyPointView 是补齐空月后的时间序列点（缺月保持 nil，不补 0）。
type MonthlyPointView struct {
	SalesLowerBound   bool
	RevenueLowerBound bool
	Month             string
	Sales             *int64
	RevenueMinor      *int64
	AvgPriceMinor     *int64
	BSRRank           *int64
	BSRCategory       *string
	AvgPriceDerived   bool
	Incomplete        bool
	ImportedAt        *time.Time
	SourceAsOf        *time.Time
	Source            string
}

// ProductPriceSnapshot 用于竞品均价与价差计算。
type ProductPriceSnapshot struct {
	ASIN       string
	Currency   string
	PriceMinor *int64
	PriceAsOf  *time.Time
	Selected   bool
}

// PriceComparison 是竞品均价与价差统计结果。
type PriceComparison struct {
	CompetitorAvgPriceMinor *int64
	EffectivePriceCount     int32
	PriceGapBP              *int32
	Warnings                []string
}

// FieldProvenanceEntry 记录单个事实字段的来源与更新时间。
type FieldProvenanceEntry struct {
	Source     string     `json:"source"`
	SourceAsOf *time.Time `json:"source_as_of,omitempty"`
	BatchID    *uint64    `json:"batch_id,omitempty"`
	ImportedAt time.Time  `json:"imported_at"`
}

// FieldProvenanceMap 按字段名索引来源溯源元数据。
type FieldProvenanceMap map[string]FieldProvenanceEntry

// ProductFact 表示跨场景共享的商品基础事实（ASIN、父子体、价格、评分、类目与溯源）。
type ProductFact struct {
	ID               uint64
	WorkspaceID      uint64
	Marketplace      string
	ASIN             string
	ParentASIN       *string
	Title            *string
	TitleZh          *string
	TitleEn          *string
	ImageURL         *string
	SellerRegion     *string
	SellerName       *string
	Currency         string
	PriceMinor       *int64
	PriceAsOf        *time.Time
	Fulfillment      *string
	LaunchDate       *time.Time
	RatingHundredths    *int16
	ReviewCount         *int64
	NetWeightGrams      *float64
	GrossWeightGrams    *float64
	SizeSpec            *string
	Material            *string
	PackQty             *int32
	TotalSales          *int64
	FBAFeeMinor         *int64
	VariationCount      *int32
	AllTrafficKeywords  *int32
	OrganicKeywords     *int32
	AdKeywords          *int32
	RecommendedKeywords *int32
	Source              string
	SourceAsOf          *time.Time
	ImportBatchID       *uint64
	Revision            uint64
	FieldProvenance     FieldProvenanceMap
	UpdatedAt           time.Time
}

// ProductValueFactsPatch 表示按 ASIN 局部更新商品客观性价比属性（跨调研共享，存于 products 表）。
type ProductValueFactsPatch struct {
	ASIN                string
	Spec                *string
	Material            *string
	PackQty             *int32
	ClearPackQty        bool
	TotalSales               *int64
	ClearTotalSales          bool
	FBAFeeMinor              *int64
	ClearFBAFee              bool
	VariationCount           *int32
	ClearVariationCount      bool
	AllTrafficKeywords       *int32
	ClearAllTrafficKeywords  bool
	OrganicKeywords          *int32
	ClearOrganicKeywords     bool
	AdKeywords               *int32
	ClearAdKeywords          bool
	RecommendedKeywords      *int32
	ClearRecommendedKeywords bool
	Source                   string
}

// ProductMonthlyKey 唯一标识一条商品月度事实记录。
type ProductMonthlyKey struct {
	ASIN      string
	StatMonth string // YYYY-MM
}

// ProductMonthlyFact 表示商品单月销量、营收、均价与 BSR 事实。
type ProductMonthlyFact struct {
	ID                       uint64
	WorkspaceID              uint64
	Marketplace              string
	ASIN                     string
	StatMonth                time.Time
	Currency                 string
	MonthlySales             *int64
	ChildSales               *int64
	ChildSalesIsLowerBound   bool
	ChildRevenueMinor        *int64
	ChildRevenueIsLowerBound bool
	MonthlyRevenueMinor      *int64
	AvgPriceMinor            *int64
	BSRRank                  *int64
	BSRCategory              *string
	Source                   string
	SourceAsOf               *time.Time
	ImportBatchID            *uint64
	Revision                 uint64
	FieldProvenance          FieldProvenanceMap
	UpdatedAt                time.Time
}

// KeywordFact 表示跨场景共享的标准化关键词事实。
type KeywordFact struct {
	ID                uint64
	WorkspaceID       uint64
	Marketplace       string
	Keyword           string
	KeywordNormalized string
	KeywordZh         *string
	Source            string
	SourceAsOf        *time.Time
	ImportBatchID     *uint64
	Revision          uint64
	FieldProvenance   FieldProvenanceMap
	UpdatedAt         time.Time
}

// KeywordMonthlyKey 唯一标识一条关键词月度事实记录。
type KeywordMonthlyKey struct {
	KeywordID uint64
	StatMonth string // YYYY-MM
}

// KeywordMonthlyFact 表示关键词单月搜索量、购买量、转化率与 ABA 排名事实。
type KeywordMonthlyFact struct {
	ID              uint64
	WorkspaceID     uint64
	Marketplace     string
	KeywordID       uint64
	StatMonth       time.Time
	SearchVolume    *int64
	PurchaseVolume  *int64
	PurchaseRateBP  *int32
	ABARank         *int64
	Source          string
	SourceAsOf      *time.Time
	ImportBatchID   *uint64
	Revision        uint64
	FieldProvenance FieldProvenanceMap
	UpdatedAt       time.Time
}
