# 商品调研界面修复验收

本次修复上游人工状态筛选与实际存储值不一致、详情分栏隐藏值被 React 布尔化，以及异步加载时遗漏 beforematch 监听的问题。

- 状态筛选使用 `approved / unsure / rejected / pending`，与后端精确匹配一致。
- 初始 JSX 保留布尔 hidden；布局 effect 在绘制前为非活动面板设置实际 DOM 属性 `hidden="until-found"`。监听委托给始终存在的滚动容器，覆盖首次异步加载。
- 保留 ArrowLeft/ArrowRight/Home/End 键盘切换、原生 dialog、未保存草稿确认与跨分栏草稿状态。
- 详情页上游状态显示为中文；补齐控件可访问名称、Hook 依赖并移除未使用的路径函数。
- 命名表格滚动区域保留 tabindex=0 以支持键盘滚动；仅对此模式说明并豁免 no-noninteractive-tabindex，其他相关 lint 规则继续检查。

## 验证结果

- Web typecheck、三个改动文件 oxlint --deny-warnings、格式检查与 git diff --check 通过。
- Proto check、breaking 通过，生成代码没有差异。
- 后端在隔离测试配置中执行 `go test -race -p 1 ./...` 与 `go vet ./...` 通过。
- Chromium 对真实列表、真实详情与真实评论/成本组件执行隔离浏览器验证。仅数据 hooks 与写操作使用样本；未写入运行中的业务库。
- 验证三种状态筛选请求值与结果、首次异步加载、六个面板 DOM hidden 值、浏览器原生片段跳转触发 beforematch、跨栏草稿保留、Arrow/Home/End 导航、未保存草稿关闭保护与 390px 弹窗布局，全部通过，未出现浏览器运行错误。
- Safari 不支持 until-found 时退化为普通隐藏，用户仍可通过原有标签按钮与键盘导航查看内容；不伪造其浏览器内搜索能力。本次实际浏览器验证使用 Chromium。

## Modern Web Guidance

- `tabs`：保留原有 roving tabindex 与箭头键回退，避免引入尚未广泛支持的 focusgroup；隐藏面板通过实际 DOM 设置枚举值。
- `search-hidden-content`：beforematch 委托给持续存在的父容器，事件触发时同步选中分栏，修复异步数据加载后监听缺失的问题。

部署时需要同时更新前端构建和业务后端二进制。主图来自同一工作区商品库的已有 image_url，不需要数据库迁移。
