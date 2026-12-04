# Seller Ops 浏览器扩展（亚马逊 & 卖家精灵本地登录态采集）

`apps/extension` 是面向 Chrome / Edge 的 Manifest V3 浏览器扩展，用于在**用户本地浏览器**直接复用已登录的亚马逊（US）与卖家精灵会话，将数据同步至 Seller Ops，无需向服务端上传或托管任何第三方 Cookie。

## 核心能力

1. **亚马逊资料补齐 & 评论采集**：
   - 在初筛商品详情或商品调研抽屉点击「从亚马逊获取资料」「从亚马逊获取评论」时，自动优先通过扩展在本地带登录态采集页面 HTML 并剥离脚本/样式（≤ 2 MiB），交由 Go 后端 `amazonscraper` 解析并复用现有的空值自动补齐、HMAC 差异确认（`confirm_token`）与统一评论表。
   - 若未安装扩展，自动回退原有服务端采集链路。
2. **卖家精灵一键同步（商品月度 & 关键词趋势）**：
   - 在商品调研的「导入数据」弹窗中输入 ASIN 或关键词，点击「同步商品月度 / 同步关键词趋势」，扩展在本地拉取卖家精灵数据并转换为标准 CSV，直接送入导入预览与冲突解决流程。
3. **扩展 Popup 主动推送**：
   - 在亚马逊商品页或卖家精灵数据页点击扩展图标，可一键将当前商品页或月度表格推送至 Seller Ops 调研工作台。
4. **安全与风控边界**：
   - 不申请 `cookies` 权限，不托管第三方账号密码，不尝试绕过验证码。
   - 遇到登录页或人机验证时立即返回 `LOGIN_REQUIRED` / `CAPTCHA_REQUIRED`，提供一键打开官方页面按钮供用户亲自处理后重试。
   - 内置单站点串行节流队列（默认间隔 ≥ 1.5 秒）。

## 前端直接下载与安装

1. 打包发布扩展压缩包到前端静态资源目录：
   ```bash
   npm run ext:pack
   ```
   产物将写入：
   - `apps/web/public/downloads/seller-ops-extension.zip`
   - `apps/web/public/downloads/seller-ops-extension.json`
2. 团队成员在 Seller Ops 商品调研页右上角点击「**浏览器扩展**」（或初筛商品参数区的「扩展」按钮），即可直接下载 `.zip` 安装包。
3. 在 Chrome 打开 `chrome://extensions`（Edge 打开 `edge://extensions`），开启右上角「开发者模式」，点击「加载已解压的扩展程序」选择解压后的目录。
4. **生产域名授权**：默认已支持 `http://localhost:3000` 和 `http://127.0.0.1:3000`；生产环境请点击扩展图标 →「配置 Seller Ops 域名」，粘贴站点地址并点击「添加并授权」。

## 开发与测试命令

```bash
npm run ext:dev        # 监听模式构建 apps/extension/dist
npm run ext:typecheck  # TypeScript 类型检查
npm run ext:test       # 扩展单元测试
npm run ext:build      # 生产构建 apps/extension/dist
npm run ext:pack       # 构建并打包至 apps/web/public/downloads/
```

## 0.1.2：查看图表内预览推送

- 在卖家精灵打开商品「查看图表 → 销量趋势」，扩展在「导出产品」旁添加「推送到 Seller Ops」。不需要下载 Excel。
- 仅支持美国站的 Listing 销量趋势。ASIN/站点从当前图表商品信息读取，不使用背景搜索框；子体销量趋势不会混入 Listing 月度指标。
- 页内预览读取整张横向月度表（包括滚动区外的列），按月份展示销量、销售额、平均单价，可逐月勾选；当月/未来月份默认不选，三项全空的月份不可选。列数不一致、重复月份、缩写数值等情况会停止推送，避免静默缺列或数值误读。
- 点「继续到 Seller Ops 导入预览」后，在配置的目标站点打开独立调研页，保留现有页面未完成的操作。沿用导入预览和冲突处理，最后必须点击「确认提交导入」才更新正式业务数据。
- 更新扩展后刷新卖家精灵页面。Popup 的商品月度入口也会打开同一页内预览；未打开图表时提示先打开「查看图表 → 销量趋势」。
- Modern Web Guidance：采用 `dialog` 指南，使用原生 `showModal()`、可访问标题、取消按钮初始焦点与 `::backdrop` 滚动约束；不添加自制焦点陷阱或冗余 ARIA。兼容目标为扩展原有 Chrome 120+；未使用需要额外权限的新 API。