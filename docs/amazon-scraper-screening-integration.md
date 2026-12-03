# 亚马逊采集集成到产品初筛与商品调研方案

## 0. 本次确定的简化规则

1. 从亚马逊获取信息后，直接与现有业务数据比较。
2. **当前为空、采集值有效：直接补齐，无需用户逐项确认。**
3. **当前有值、采集值相同：不重复修改业务值。**
4. **当前有值、采集值不同：前端展示差异，用户通过后直接写入选中的字段。**
5. **不记录采集任务，不新增任务表、候选表或回执表，不建设任务中心。**
6. **原始评论与人工提取内容共用现有评论表。** 同一商品范围内完全一致的评论，允许采集结果整体覆盖人工记录，不设置“人工来源永远优先”的规则。
7. 保留获取接口的防腐层，使浏览器、第三方服务或其他 API 可以替换。

## 1. 业务范围

- 初筛商品：补齐标题、品牌、图片、售价、评分、评论数、商品/包装尺寸及明确标注的重量。
- 利润测算：获取缺失的商品包装参数；已保存的成本方案保持原有保存规则。
- 商品调研：获取目标商品或已关联竞品的基础资料，更新后重新计算价格对比。
- 评论：获取、筛选和查看评论，在同一表中进行人工分类、提炼和编辑；不接入 LLM 自动分析。
- 首期只开放 US。历史月销量、月销售额、关键词趋势继续使用卖家精灵 CSV/XLSX 导入，不从页面信息推算并写入历史数据。
- 不新增 Best Sellers 批量入库流程，不建设账号登录、Cookie 托管或验证码绕过系统。

## 2. 数据库：不新增表，只复用和扩展必要字段

### 2.1 商品表继续使用现有结构

`screening_items` 和 `research_products` 已有的标题、图片、售价、评分、评论数、尺寸重量、日期等字段继续使用，不再增加同义商品事实表。

- 复用 `research_products` 已有的 Revision、Source 和 FieldProvenance。
- 初筛商品不新增 `data_revision` 或独立字段来源列；确认时通过“比较旧值再更新”防止并发覆盖。
- 同步维护 `screening_items.SourceData` 中对应字段键值，确保更新后页面与利润输入读到最新值，不被旧 JSON 投影覆盖，同时保留无关字段与 `source_monthly_history`。

### 2.2 评论共用现有 `research_review_insights`

不新增 `research_reviews`，扩展 `research_review_insights` 为统一评论/人工提取表：
- 正文复用 `SampleQuote`。
- `InsightType` 支持 `review`（普通评论）、`pain_point`（痛点）、`delight_point`（爽点）。
- 增量增加可空列：`review_title`、`rating`、`author_name`、`review_date`、`verified_purchase`、`helpful_votes`、`external_review_id`、`review_url`、`source`、`observed_at`。

## 3. 商品资料与评论写入规则

- 空值有效采集直接补齐；相同值保持不变；有值且不同返回服务端 HMAC 签名的无状态确认令牌（10 分钟有效），用户勾选后在短事务内核对旧值再写入。
- 评论限定在同一工作区、站点、调研、ASIN 范围内：优先按外部 ID 匹配，无外部 ID 时按正文逐字一致（仅统一换行编码）匹配；完全一致允许整体覆盖人工记录并向前端明确汇报；有差异返回对照供用户确认。
- 采集端口通过 `internal/domain/amazon`（`ProductSourcePort` / `ReviewSourcePort`）与 `internal/infrastructure/amazonscraper` 解耦，可无痛替换为第三方 API 或 fake 提供方。
