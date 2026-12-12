package sellerspriteacl

import (
	"testing"
)

func TestParseSellerSpriteSingleProductMonthlyCSV(t *testing.T) {
	sample := `站点,最近几月,ASIN,商品,所属类目,月销量,月销售额($),平均单价($)
US,2026-11,B07XT288Y5,"MR.SIGA Microfiber Cleaning Cloth, All Purpose Cleaning Towels, Pack of 50",Health & Household,2610,67833.9,25.99
US,2026-10,B07XT288Y5,"MR.SIGA Microfiber Cleaning Cloth, All Purpose Cleaning Towels, Pack of 50",Health & Household,3081,80075.19,25.99
US,2024-09,B07XT288Y5,"MR.SIGA Microfiber Cleaning Cloth, All Purpose Cleaning Towels, Pack of 50",Health & Household,1708,34228.32,20.04
站点,时间,ASIN,商品,所属类目,日销量
US,2026/11/29,B07XT288Y5,"MR.SIGA Microfiber Cleaning Cloth, All Purpose Cleaning Towels, Pack of 50",Health & Household,73
站点,年份,ASIN,商品,所属类目,年销量,年销售额($),平均单价($)
US,2026,B07XT288Y5,"MR.SIGA Microfiber Cleaning Cloth, All Purpose Cleaning Towels, Pack of 50",Health & Household,27258,708435.4,25.99
卖家精灵官网：https://www.sellersprite.com
`
	table, err := ParseImportTable("history_B07XT288Y5.csv", []byte(sample), "")
	if err != nil {
		t.Fatalf("ParseImportTable failed: %v", err)
	}
	if table.Source != "sellersprite" {
		t.Fatalf("expected source=sellersprite, got %q", table.Source)
	}
	if len(table.Rows) != 3 {
		t.Fatalf("expected 3 monthly rows (daily/yearly/footer skipped), got %d", len(table.Rows))
	}
	r0 := table.Rows[0].Cells
	if r0["asin"] != "B07XT288Y5" || r0["stat_month"] != "2026-11" || r0["currency"] != "USD" ||
		r0["monthly_sales"] != "2610" || r0["monthly_revenue"] != "67833.90" || r0["avg_price"] != "25.99" {
		t.Fatalf("unexpected row 0: %+v", r0)
	}
}

func TestParseSellerSpriteWideMultiBlockMonthlyCSV(t *testing.T) {
	sample := `图片,ASIN,SKU,URL,所属类目,商品标题,父ASIN,2026-11,2026-10,2026-09
,B07XT288Y5,"Color: Green",https://www.amazon.com/dp/B07XT288Y5,Health,"Cloth 50",B0DN7RTMHR,2610,3081,3229
,B07SDD9XTQ,Color: Grey,https://www.amazon.com/dp/B07SDD9XTQ,Health,"Cloth 6",B0DN7RTMHR,2640,3081,3229
,B0GWSJ4KQ6,"Color: Green",https://www.amazon.com/dp/B0GWSJ4KQ6,Health,"Cloth 100",B0DN7RTMHR,2640,3081,3158
图片,ASIN,SKU,URL,所属类目,商品标题,父ASIN,2026-11($),2026-10($),2026-09($)
,B07XT288Y5,"Color: Green",https://www.amazon.com/dp/B07XT288Y5,Health,"Cloth 50",B0DN7RTMHR,67833.9,80075.19,83921.71
,B07SDD9XTQ,Color: Grey,https://www.amazon.com/dp/B07SDD9XTQ,Health,"Cloth 6",B0DN7RTMHR,44853.598,52346.19,54860.71
,B0GWSJ4KQ6,"Color: Green",https://www.amazon.com/dp/B0GWSJ4KQ6,Health,"Cloth 100",B0DN7RTMHR,,160150.38,164152.84
图片,ASIN,SKU,URL,所属类目,商品标题,父ASIN,2026-11,2026-10,2026-09
,B07XT288Y5,"Color: Green",https://www.amazon.com/dp/B07XT288Y5,Health,"Cloth 50",B0DN7RTMHR,,2000,3000
,B07SDD9XTQ,Color: Grey,https://www.amazon.com/dp/B07SDD9XTQ,Health,"Cloth 6",B0DN7RTMHR,,100,200
,B0GWSJ4KQ6,"Color: Green",https://www.amazon.com/dp/B0GWSJ4KQ6,Health,"Cloth 100",B0DN7RTMHR,,,
图片,ASIN,SKU,URL,所属类目,商品标题,父ASIN,2026-11($),2026-10($),2026-09($)
,B07XT288Y5,"Color: Green",https://www.amazon.com/dp/B07XT288Y5,Health,"Cloth 50",B0DN7RTMHR,,51980,77970
,B07SDD9XTQ,Color: Grey,https://www.amazon.com/dp/B07SDD9XTQ,Health,"Cloth 6",B0DN7RTMHR,,1699,3398
,B0GWSJ4KQ6,"Color: Green",https://www.amazon.com/dp/B0GWSJ4KQ6,Health,"Cloth 100",B0DN7RTMHR,,,
图片,ASIN,SKU,URL,所属类目,商品标题,父ASIN,2026-11($),2026-10($),2026-09($)
,B07XT288Y5,"Color: Green",https://www.amazon.com/dp/B07XT288Y5,Health,"Cloth 50",B0DN7RTMHR,25.99,25.99,25.99
,B07SDD9XTQ,Color: Grey,https://www.amazon.com/dp/B07SDD9XTQ,Health,"Cloth 6",B0DN7RTMHR,16.99,16.99,16.99
,B0GWSJ4KQ6,"Color: Green",https://www.amazon.com/dp/B0GWSJ4KQ6,Health,"Cloth 100",B0DN7RTMHR,,0,0
卖家精灵官网：https://www.sellersprite.com
`
	table, err := ParseImportTable("batch_wide.csv", []byte(sample), "")
	if err != nil {
		t.Fatalf("ParseImportTable failed: %v", err)
	}
	if len(table.Rows) != 9 {
		t.Fatalf("expected 9 unpivoted rows (3 ASINs * 3 months), got %d", len(table.Rows))
	}
	byKey := map[string]map[string]string{}
	for _, r := range table.Rows {
		byKey[r.Cells["asin"]+"|"+r.Cells["stat_month"]] = r.Cells
	}
	if got := byKey["B07SDD9XTQ|2026-11"]; got["monthly_revenue"] != "44853.60" || got["avg_price"] != "16.99" || got["monthly_sales"] != "2640" {
		t.Fatalf("expected rounded 44853.60 & price 16.99, got %+v", got)
	}
	if got := byKey["B0GWSJ4KQ6|2026-10"]; got["avg_price"] != "" || got["monthly_sales"] != "3081" || got["monthly_revenue"] != "160150.38" {
		t.Fatalf("expected zero avg_price ignored for B0GWSJ4KQ6, got %+v", got)
	}
	warnByKey := map[string][]string{}
	for _, r := range table.Rows {
		warnByKey[r.Cells["asin"]+"|"+r.Cells["stat_month"]] = r.Warnings
	}
	if len(warnByKey["B0GWSJ4KQ6|2026-10"]) != 1 || warnByKey["B0GWSJ4KQ6|2026-10"][0] != "ZERO_AVG_PRICE_IGNORED" {
		t.Fatalf("expected ZERO_AVG_PRICE_IGNORED warning for B0GWSJ4KQ6|2026-10, got %+v", warnByKey["B0GWSJ4KQ6|2026-10"])
	}
	if len(warnByKey["B07XT288Y5|2026-11"]) != 0 {
		t.Fatalf("expected no warning for positive avg_price, got %+v", warnByKey["B07XT288Y5|2026-11"])
	}
}

func TestParseSellerSpriteSingleProductZeroPriceAndZeroSalesSemantics(t *testing.T) {
	sample := `站点,最近几月,ASIN,商品,所属类目,月销量,月销售额($),平均单价($)
US,2026-11,B07XT288Y5,"Cloth 50",Health,0,0,0
US,2026-10,B07XT288Y5,"Cloth 50",Health,,,"$0.00"
US,2026-09,B07XT288Y5,"Cloth 50",Health,100,1999,-
US,2026-08,B07XT288Y5,"Cloth 50",Health,100,1999,19.99
`
	table, err := ParseImportTable("zero_price.csv", []byte(sample), "")
	if err != nil {
		t.Fatalf("ParseImportTable failed: %v", err)
	}
	if len(table.Rows) != 4 {
		t.Fatalf("expected 4 rows, got %d", len(table.Rows))
	}
	// Row 0: real zero sales/revenue preserved, zero avg_price cleared with warning
	if table.Rows[0].Cells["monthly_sales"] != "0" || table.Rows[0].Cells["monthly_revenue"] != "0.00" || table.Rows[0].Cells["avg_price"] != "" {
		t.Fatalf("unexpected row 0 cells: %+v", table.Rows[0].Cells)
	}
	if len(table.Rows[0].Warnings) != 1 || table.Rows[0].Warnings[0] != "ZERO_AVG_PRICE_IGNORED" {
		t.Fatalf("expected ZERO_AVG_PRICE_IGNORED on row 0, got %+v", table.Rows[0].Warnings)
	}
	// Row 1: only zero avg_price -> blank avg_price with warning
	if table.Rows[1].Cells["avg_price"] != "" || len(table.Rows[1].Warnings) != 1 || table.Rows[1].Warnings[0] != "ZERO_AVG_PRICE_IGNORED" {
		t.Fatalf("expected ZERO_AVG_PRICE_IGNORED on row 1, got cells=%+v warnings=%+v", table.Rows[1].Cells, table.Rows[1].Warnings)
	}
	// Row 2: missing marker '-' -> blank avg_price, NO zero-price warning
	if table.Rows[2].Cells["avg_price"] != "" || len(table.Rows[2].Warnings) != 0 {
		t.Fatalf("expected no warning for missing marker '-', got cells=%+v warnings=%+v", table.Rows[2].Cells, table.Rows[2].Warnings)
	}
	// Row 3: positive price preserved, no warning
	if table.Rows[3].Cells["avg_price"] != "19.99" || len(table.Rows[3].Warnings) != 0 {
		t.Fatalf("expected 19.99 preserved on row 3, got cells=%+v warnings=%+v", table.Rows[3].Cells, table.Rows[3].Warnings)
	}
}

func TestParseSellerSpriteKeywordHistoryCSV(t *testing.T) {
	sample := `关键词,周,ABA周排名,周搜索量
paper towels,2026-11-21,13,790181
站点,月份,关键词,ABA排名,月搜索量,搜索增长率,月购买量,购买率,展示量,点击量,商品数,需供比,点击集中度,货流值,均价,评分数,评分值,PPC价格,建议竞价范围,所属类目
US,2026-10,paper towels,5,4473968,-0.1965,1662526,0.3716,111437030,1853839,51189,87.4,0.2991,1.059,$7.97,26442,4.5,$1.07,$0.79-$1.27,"Health"
US,2026-09,paper towels,2,5568375,0.1267,2008512,0.3607,138033958,2400939,49762,111.9,0.2824,1.059,$7.97,48278,4.5,$1.17,$0.88-$1.46,"Health"
关键词,周,点击总占比,转化总占比,#1 前三ASIN
paper towels,2026-11-21,0.3136,0.2873,B0DF8RSVJK
卖家精灵官网：https://www.sellersprite.com
`
	table, err := ParseImportTable("kw_paper_towels.csv", []byte(sample), "")
	if err != nil {
		t.Fatalf("ParseImportTable failed: %v", err)
	}
	if len(table.Rows) != 2 {
		t.Fatalf("expected 2 monthly keyword rows, got %d", len(table.Rows))
	}
	r0 := table.Rows[0].Cells
	if r0["keyword"] != "paper towels" || r0["stat_month"] != "2026-10" ||
		r0["search_volume"] != "4473968" || r0["purchase_volume"] != "1662526" ||
		r0["purchase_rate"] != "0.3716" || r0["aba_rank"] != "5" {
		t.Fatalf("unexpected row 0: %+v", r0)
	}
}
