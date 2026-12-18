# 选品研究页面慢请求复盘与性能防踩坑规范

## 背景现象（2026-12-08 排查记录）

在 dev 环境（公网 HTTP/1.1 入口）打开选品研究（商品库 / 分组复核 / 利润测算）时，浏览器 Network 显示多个业务接口耗时达 **859ms ~ 1.76s**；而同步对照 `/var/log/seller-ops/backend.log` 与 `web.log` 的 RPC Trace 日志，实际服务端耗时仅 **79ms ~ 320ms**。

## 根因拆解

1. **前端 N+1 自动展开并发风暴**
   - `ProfitPanel.tsx` 中 `ProfitFamilyRows` 默认写成 `useState(true)`，一进入利润测算页就会为当前页所有多子体父商品同时发起 `family_product_id=...` 请求（5~10+ 个并发请求）。
   - 在 HTTP/1.1（单域名最多 6 条并发连接）下，这些请求瞬间占满连接池，导致后续请求在浏览器侧长时间 `Stalled / Queueing`（实测服务端 80~120ms，浏览器排队+传输放大到 860ms~1.76s）。

2. **网关未对业务 API JSON 开启 Gzip 压缩**
   - `apps/auth/cmd/public-gateway/main.go` 的 `optimizeAsset` 仅对 `/assets/`、`/static/`、`/_next/static/`、`/branding/` 启用 gzip，跳过了 `/api/ecom/` 下的业务 JSON 接口。
   - `products` / `review-workspace` / `profit/products` 单次返回 70~95 kB 未压缩 JSON，在云服务器小公网带宽下传输耗时明显放大。

3. **React Query 零缓存与折叠区筛选项提前请求**
   - `useScreeningQuery` 未设置 `staleTime`（默认 `0`）且 `refetchOnWindowFocus` 默认为 `true`，每次切换标签页或窗口失焦再聚焦都会重查 `/summary`、`/products`、`/policies`、`/trademark-options`。
   - `ScreeningPage.tsx` 在「更多筛选」折叠状态下仍然无条件请求 `/trademark-options`（后端 SQL 约 110~170ms），造成首屏多余负载。

## 已实施优化

1. **消除 N+1（同时保留利润测算默认展开）**：后端 `apps/backend/internal/infrastructure/screening/profit_repo.go` 在单次 `ListProfitProducts` 响应中直接为当前页的父体嵌入 `family_items`（按销量降序，最多 100 条），前端 `ProfitFamilyRows` 保持默认展开（`useState(true)`）方便直接填写各子体利润，同时首屏 0 额外 `family_product_id` 子请求。
2. **开启 `/api/ecom/` 业务 JSON Gzip 压缩**：在 `apps/auth/cmd/public-gateway/main.go` 允许对 `/api/ecom/` 的 GET `200` 可压缩响应（`>= 1024B`，跳过文件下载 `Content-Disposition` 和 `event-stream`）启用 gzip，同时保持 `/api/auth/session` 不压缩以规避敏感会话响应压缩风险。
3. **减少前端重复查询**：
   - `useScreeningQuery` 默认 `staleTime = 30_000`、`refetchOnWindowFocus = false`（所有写操作仍通过 `invalidateQueries` 即时刷新）。
   - `/policies` 与 `/trademark-options` 设置 `staleTime = 5 * 60_000`；`/trademark-options` 改为仅在 `showAdvanced || Boolean(filters.trademark)` 时按需请求。

## 后续开发防踩坑清单（铁律）

- **禁止在列表行组件中默认自动发子请求（N+1）**：父子体/明细展开一律默认收起（`useState(false)`），用户主动展开后再触发查询；如需默认展示子项，必须由后端列表接口单次批量返回。
- **折叠区/抽屉内的筛选项必须按需加载**：像 `/imports`、`/trademark-options` 这类只在展开高级筛选或弹窗时用到的字典接口，必须通过 `enabled` / `path ? ... : null` 延迟触发。
- **React Query 查询必须显式评估 `staleTime` 与 `refetchOnWindowFocus`**：看板/列表类查询不要裸用 `staleTime: 0`；写操作后靠 `invalidateQueries` 刷新，而不是靠窗口聚焦全量重拉。
- **网关新增业务路由前缀时检查压缩与缓存策略**：大体积业务 JSON（`> 1KB`）应启用 gzip/br 压缩，静态带哈希资源设 `immutable`，认证/文件下载/SSE 流排除压缩。
- **排查慢请求先对照 `/var/log/seller-ops/{web,backend,auth}.log` 的 `trace_id` 与 `duration_ms`**：先区分是「服务端慢」还是「前端并发排队 / 公网传输慢」，避免盲目改 SQL 或盲目改前端。
- **分页列表避免全量查询详情字段**：仅加载筛选、KPI 与排序所需的全量列，展示型关联数据（如调研列表的竞品商品信息、关键词、成本方案、评论汇总）必须延后到分页切片后按当前页 ID 查询。
- **主查询禁止全表 `JSON_EXTRACT` 大 JSON 列**：对 `products.source_data` 等大体积 JSON 字段，全表扫描阶段只读结构化列，仅对缺失结构化字段的极少数行按 `id IN (...)` 批量兜底补查，避免触发 InnoDB 大字段溢出页全表 IO。
- **重型抽屉/弹窗与非首屏图表必须按需代码分割**：使用 `next/dynamic` 并在打开时才挂载渲染（避免首屏同步打包与解析）；抽屉内高频写操作可延迟合并列表刷新，同时须处理“请求晚于抽屉关闭返回”的竞态回退为立即刷新。
