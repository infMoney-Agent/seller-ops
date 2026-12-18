# 后端 DDD 架构与目录约定

## 总体原则

`apps/backend` 为统一 Go 业务进程（单一监听端口 + 双后台 Worker），严格遵循顶层 DDD 四层与依赖倒置原则，并通过 [architecture_test.go](../apps/backend/internal/screening/architecture_test.go) 中的 AST 静态门禁（`TestDDDLayerBoundaries` 与 `TestFuncChineseDocComments`）在 `go test` 阶段强制校验：

```text
Interfaces (Connect RPC / 文件流 HTTP)
    ↓
Application (用例编排 / 事务边界 / Port 端口)
    ↓
Domain (纯领域模型 / 聚合根 / 业务公式与校验)
    ↑
Infrastructure (MySQL GORM 仓储 / Redis 仓储 / 外部 ACL 防腐层)
```

## 目录与业务域对齐

```text
apps/backend/internal/
├── domain/
│   ├── selection/
│   │   ├── screening/     # 选品研究 · 商品库 / 分组复核 / 利润测算领域规则
│   │   └── research/      # 选品研究 · 商品调研聚合与成本装箱方案
│   ├── marketdata/        # 跨场景共享事实领域（商品基础事实、月度销量、关键词、评论洞察）
│   ├── operations/        # 运营侧领域（商品页面生成 / 竞品监控 / 广告优化）
│   └── {amazon,llm,translate}/   # 通用技术支撑领域契约
├── application/
│   ├── selection/{screening,research}/
│   ├── marketdata/        # 跨场景共享事实仓储端口（FactRepo / KeywordRepo）
│   └── operations/        # 运营侧用例与定时巡检 Worker
├── infrastructure/
│   ├── selection/{screening,research}/
│   ├── marketdata/        # 商品/销量/关键词 GORM 共享仓储实现
│   ├── operations/        # Redis 监控仓储、Amazon Ads v3 与 LLM 适配
│   └── acl/{amazon,llm,sellersprite,spreadsheet,translate}/
├── interfaces/
│   ├── selection/{screening,research}/
│   └── operations/
├── screening/             # 组合根（runtime.go）与 AST 架构门禁/集成测试入口
└── ecom/                  # 运营侧组合根（runtime.go）与兼容测试入口
```

## 演进说明

- **选品研究**对应前端 `/dashboard/ecom/research` 的全部四个 Tab：`selection/screening` 负责商品库、分组复核与利润测算；`selection/research` 负责商品深度调研。
- **共享事实域 `marketdata`** 抽离了商品基础事实、月度销量时序、关键词搜索量及评论洞察模型；后续新增「产品运营」「深度竞品监控」等上下文时，直接依赖 `domain/marketdata` + `application/marketdata` + `infrastructure/marketdata`，避免耦合选品研究内部实现。
- **架构门禁覆盖**：全部 17 个 DDD 目录均受 `TestDDDLayerBoundaries` 依赖方向校验，且四层目录下所有函数均受 `TestFuncChineseDocComments` 约束。
