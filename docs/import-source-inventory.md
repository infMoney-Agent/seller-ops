# 采集入口与导入字段清单

核对基线：09a2eea（codex/review-collection-016）。本次调整不部署、不更改业务数据，不修改迁移模型。

## 统计口径

接收链路以初筛文件、调研文件、初筛单品、调研单品、调研原始评论计，共 **5 类**；确认差异、预览、提交和代理属于同一链路的步骤，不重复计数。关键词关联是联合导入后的附加写入，单独列出。

扩展原有 5 个 FETCH_* 采集命令，停用 FETCH_AMAZON_REVIEWS 后剩 **4 个**；OPEN_AMAZON_REVIEW_PREVIEW 同时移除，不算独立数据类型。推送原有 5 种数据类型，停用 amazon_reviews 后剩 **4 种**：amazon_product、sellersprite_reviews、sellersprite_csv、sellersprite_bundle。卖家精灵自动采集统一在扩展端执行；页面接收推送、展示预览并确认入库，保留 2 类文件导入兜底。

## 后端接收链路

| 链路 | 入口与后续步骤 | 主要落库表 | 核心数据 |
| --- | --- | --- | --- |
| 初筛文件兜底 | POST /api/v1/screening/imports → UploadImport → CommitImport | import_tasks、import_records、products、product_monthly_metrics、profit_calculations；评估信息由既有流程处理 | CSV/XLSX/ZIP；ASIN、父子关系、中英文标题、品牌、类目、图片、价格、销量、评分、评论数、尺寸重量、来源经营期及原始行；导入利润为来源估算，保留原有区别 |
| 调研文件/扩展 CSV | POST /api/v1/research/imports/preview → GetImportPreview / ResolveImportConflicts / CommitImport | import_tasks、import_records、products、product_monthly_metrics、keywords、keyword_monthly_metrics | 三种 kind 见下表；插件联合包也复用此链路，无新采集器 |
| 初筛亚马逊单品 | ScreeningService.FetchProductFromAmazon → ConfirmAmazonProductDiffs | products，含 source_data 中来源与观察时间 | 英文标题、品牌、主图、当前售价、评分、评论数、商品/包装尺寸、净重/毛重、上架日期，共 11 个比较字段；不写月销量或评论正文 |
| 调研亚马逊单品 | ResearchService.FetchProductFromAmazon → ConfirmAmazonProductDiffs | products 的调研事实列及 title_en、field_provenance | 英文标题、售价（分）、履约方式、上架日期、评分（百分位整数）、评论数，共 6 个比较字段；当前不补主图/类目，不应将目标示例误报为已实现 |
| 卖家精灵原始评论 | 兼容 RPC ResearchService.FetchReviewsFromAmazon → FetchReviewsFromAmazonWithSnapshot → ParseReviewPageSnapshot | product_evaluation_reviews | 外部评论 ID、ASIN、标题、正文、星级、作者、日期、VP、有用数、评论链接、来源、观察时间；无快照或来源非 sellersprite_extension 一律拒绝，不允许服务器回退 |

## 调研文件三种 kind

| kind | 核心字段 |
| --- | --- |
| product_profile | asin、currency；可选 title、parent_asin、price、price_as_of、fulfillment、launch_date、rating、review_count、source_as_of |
| product_monthly | asin、stat_month、currency；monthly_sales、monthly_revenue、avg_price、child_sales、child_sales_is_lower_bound、child_revenue、child_revenue_is_lower_bound、bsr_rank、bsr_category、source_as_of |
| keyword_monthly | keyword、stat_month；search_volume、purchase_volume、purchase_rate、aba_rank、source_as_of |

插件 sellersprite_bundle 组合商品资料、父体/子体月度数据、前五核心词月搜索量，并附核心词顺序及浏览占比。确认文件批次后，通过 EnsureResearch / AttachKeyword（用户明确选择替换时 RemoveKeyword）写 product_evaluations、keywords、product_evaluation_keywords 的关联、traffic_share_bp 与 traffic_as_of。月度 ABA 缺失仍保持空白，周 ABA 不冒充月度值。

插件当前发出的字段是后端可接收字段的子集：联合商品资料含 asin、title、parent_asin、currency、source_as_of；月度包包含父体销量/销售额、均价、子体精确值或下限；核心词历史当前仅写月搜索量。

## 页面与目录收口

- 移除调研导入窗的“同步商品月度”“同步关键词趋势”，以及评论页的卖家精灵/亚马逊自动读取与下一页按钮。删除对应前端采集包装和状态，不留可点击的空壳。
- 评论页保留原始评论展示、筛选、星级/VP 统计、人工洞察与历史分类。插件推送仍进入预览确认。
- ResearchAmazonReviewImportDialog 更名为 ResearchSellerSpriteReviewImportDialog；活动接收逻辑在 application/research/review_imports.go，Amazon 单品逻辑仍在 amazon_sync.go。兼容 RPC 与 Proto 名称不变，无需改生成物。
- 亚马逊评论采集已停用，旧实现备份已从当前工作树移除；如需追溯，可查看 Git 历史提交 389019d。恢复前仍须验证真实分页、去重和完整评论采集能力，并同步协议、前端入口与后端校验。
- 删除无活跃业务引用的 collectReviewIdsFromTaskDetail、mapDomTableToSellerSpriteReviews 及仅对应的旧断言；保留 JSON 原始评论解析、快照、安全和分页回归。
- 不清理仓库外未知临时目录或备份；构建脚本生成当前 dist，停用脚本不混入包。
- 月度运行模型与迁移模型字段不一致的问题仍是单独事项，本次不修改或声称已修复。当前物理表以模型 TableName 为准，旧 ps_* 文档不作为现状依据。

## Modern Web Guidance

实际搜索 remove inactive controls，并读取 forms。保留手动提交、筛选和人工编辑；删除采集控件及处理逻辑，无隐藏但仍可通过键盘触达的入口。未引入新浏览器 API 或兼容性分支。
