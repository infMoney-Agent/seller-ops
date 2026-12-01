# dev 分支的 CI/CD

通过 PR 合入 `dev`，必须通过 `Dev CI required`，分支必须与 `dev` 同步。当前规则已启用，无需额外审批票数；不绕过门禁。

CI 验证 Web 类型、生产构建和浏览器流程，登录服务 MySQL 8.4 隔离测试（含首次启动 `init-db.sh` 验收与 Casdoor MySQL 全局用户名唯一约束验收），以及统一 Go 业务后端的竞态测试、MySQL/Redis 集成和生命周期测试。业务离线测试不需要真实模型或 Amazon 凭据。

初筛浏览器验收由 `bash scripts/test-screening-browser.sh` 启动，仅链接测试二进制中的 MySQL 夹具和模拟认证服务。配置 `APP_ENV=test`、`ENV_FILE=/dev/null`、`MYSQL_TEST_DATABASE`、`MYSQL_TEST_DSN`、`SCREENING_BROWSER_FIXTURE=1`、`ECOM_BROWSER_FIXTURE=1`、两个内部测试签名密钥及 Redis DB 15；前端内部 API 指向 19580/19581，Web 验收端口为 19443。MySQL 数据库名必须以 `_test` 结尾，且 DSN 与配置中的数据库一致；夹具在建表前校验并拒绝业务库。日志和截图保存在 `SCREENING_QA_DIR`（默认 `/tmp/screening-go-qa`）。脚本校验夹具测试真实存在，并等待两个后端和 Web 就绪；缺失夹具、进程提前退出或超时均使 CI 失败。

初筛业务库（`seller_screening`）与认证/Casdoor 库（`seller_ops`、`casdoor`）现均使用 MySQL 8.4 并保持库级隔离。认证 CI 直接运行在隔离的 `mysql:8.4` 容器上，同时验收 `apps/auth/casdoor/init-db.sh` 首次启动建库授权与 `apps/auth/casdoor/global-usernames.mysql.sql` 跨组织重名拦截。升级既有 PostgreSQL 认证环境前必须先按下方切换步骤完成数据迁移与 ID 核对；原 PG 数据卷（`database`）与迁移前归档保持原样以支持回滚，测试脚本不操作现有服务或旧 PG。

合并后 `dev-cd` 重跑检查，构建并发布 web、auth、backend 三个应用镜像，以提交 SHA 标记版本。登录、业务和前端各一个常驻应用进程；业务后台任务与接口共用同一个 Go 进程。迁移、数据库初始化和存储权限初始化是部署时退出的短期步骤。

## MySQL 迁移与验收

初筛后端使用独立 MySQL 数据库，Compose 必须配置容器内可达的 `MYSQL_DSN`；认证服务与 Casdoor 使用 Compose 托管的独立 MySQL 8.4 实例（数据卷 `auth-mysql-data`，需配置 `MYSQL_ROOT_PASSWORD`、`APP_DB_PASSWORD`、`AUTH_DB_PASSWORD`，未配置时 `docker compose config` 快速失败以防误切入空库）。`MIGRATE_MODE` 仅接受 `dry-run` 和 `apply`，默认 `dry-run` 只校验已有表与索引。首次安装或结构升级需先备份、显式执行一次 `MIGRATE_MODE=apply` 的迁移，再恢复 `dry-run` 并启动应用。

从旧 PostgreSQL 升级认证环境时，严禁直接启动空卷：
1. 停止 `api` 与 `casdoor` 冻结写入，备份原 PostgreSQL `seller_ops` 与 `casdoor`（原 `database` 卷不删除）。
2. 启动新 MySQL `db`（`auth-mysql-data`）；先短暂启动一次 `casdoor` 让 XORM 在空的 MySQL `casdoor` 库初始化表结构，随后停止 `casdoor`。
3. 传入 `PG_AUTH_URL` 与 `PG_CASDOOR_URL` 执行 `scripts/migrate-auth-pg-to-mysql.sh`（会自动串联调用 `scripts/migrate-casdoor-pg-to-mysql.sh`）：
   - `seller_ops` 原样迁入 `tenants`、`users`、`memberships`、`products`、`invitations`、`company_join_requests`（严格保留全部 ID 与 `casdoor_org` 并推进 `AUTO_INCREMENT`）；
   - `casdoor` 原样迁入全部公共表（含 `organization`、`application`、`user`、`cert`、`provider`、`role`、`permission` 等），并自动执行 `apps/auth/casdoor/global-usernames.mysql.sql`。
4. 执行 `scripts/migrate-auth-pg-to-mysql.sh --verify-only` 校验两库全表行数与统一 UTF-8 hex 编码的逐表关键字段/ID 校验和（覆盖 `tenants`、`users`、`memberships`、`products`、`invitations`、`company_join_requests` 及 Casdoor 的 `organization`、`application`、`user`、`cert` 与全局用户名约束），全部通过后再启动 `casdoor`、`api`、`web`。
5. **回滚**：停止新栈，恢复上一版本 `compose.yaml` 与旧 `.env`（重新挂载未改动的 PostgreSQL `database` 卷）并重启旧版本镜像。

业务集成测试通过 `go test -race -count=1 -p 1 -v ./...` 按包串行运行，避免同一任务内多个测试包对共享空库并发建表。竞态检测和所有测试包仍保留。浏览器验收覆盖商品标题与信息列、数值右对齐、列宽拖动与复位、独立滚动、父子行和完整尺寸重量弹窗。

部署助手不再拉取已删除的 `screening-db-init`；更新服务器安装的发布助手时同步使用本仓库版本，并提前准备仓库外 MySQL 配置。

## 服务器发布

服务器安装 `.github/scripts/deploy-dev.sh` 为发布 SSH 密钥的强制命令，使用仓库外 `~/.config/seller-ops-cd/dev.env` 配置。允许配置 `BUILD_IMAGE_SCRIPT` 进行服务器本地构建；参考 `.github/scripts/build-images.sh`。仓库、状态目录、镜像、环境文件和端口覆盖由既有部署配置确定，不将凭据写进仓库。

发布前校验目标 SHA 确实是当前 `dev`。配置 MySQL 连接并完成表结构准备后执行 `seller-backend migrate`，随后启动三个应用，清除旧独立 Worker 的孤立容器。健康检查包括登录会话、OIDC 和业务聚合健康接口。成功后切换 current 指针；失败则恢复上一版本应用镜像和配置，保留数据库和持久化文件，不降级删表。

GitHub `dev-server` Environment 的变量为 `DEPLOY_HOST`、`DEPLOY_USER`，机密为 `DEPLOY_SSH_KEY`、`DEPLOY_KNOWN_HOSTS`。GHCR 临时访问令牌由 Actions 提供，发布助手不将其记入日志。历史发布和当前数据卷继续保留以支持回滚。

## main 分支生产自动发布（单机 80 端口 HTTP）

将 `dev` 合并到 `main` 后，`.github/workflows/prod-cd.yaml` 自动复跑 `dev-ci.yaml`，在 GitHub 构建 `web`、`auth`、`backend` 三个 `linux/amd64` 镜像。压缩镜像通过现有受限 SSH 密钥传至生产服务器，由生产服务器推送镜像仓库，最后触发发布；生产服务器不编译应用。这避免 GitHub 海外构建机直接向广州 TCR 上传大镜像时长时间阻塞。

镜像按 4 MiB 分块，每个服务最多 8 个并行 SSH 连接，绕过高延迟跨境单连接的低吞吐。部署助手只接受 `deploy`、`begin`、`chunk`、`publish`、`discard` 及兼容的 `upload` 具名协议，限制完整 SHA、服务名和块编号，不提供 Shell。开始与发布时校验当前 main；每块校验大小与 SHA256，发布前检查连续块、完整压缩包 SHA256、唯一镜像标签、linux/amd64 和 revision。失败块独立重试，发布及作业退出时清理分块。上传使用独立锁，Git fetch 使用共享锁与超时重试；仓库登录临时文件在退出时清理。

- 线上 80 端口仅暴露系统 Web 页面及 Go 认证短登录/注册入口（`apps/auth/casdoor/compose.prod-http.yaml` + `apps/auth/casdoor/Caddyfile.prod-http`），屏蔽 `/sellerops.*` 内部 RPC；Casdoor 管理界面仅绑定 `127.0.0.1:18000`，仅允许通过 SSH 隧道维护。
- 生产服务器位于国内机房（如腾讯云广州）时，在 GitHub `prod-server` Environment 配置 `IMAGE_REGISTRY`（如 `ccr.ccs.tencentyun.com`）、`IMAGE_NAMESPACE` 及机密 `REGISTRY_USERNAME`、`REGISTRY_PASSWORD`，避免直连 GHCR 拉取超时；未配置时默认回退到 GHCR。
- `prod-server` Environment 还需配置变量 `DEPLOY_HOST`、`DEPLOY_USER`（可选 `DEPLOY_PORT`）与机密 `DEPLOY_SSH_KEY`、`DEPLOY_KNOWN_HOSTS`。
- 生产机使用仓库外 `~/.config/seller-ops-cd/prod.env` 与 `seller.prod.env`（模板见 `apps/auth/casdoor/env.prod.example`）。发布成功后保留当前与上一版本用于回滚，并自动清理更早的历史发布目录与旧应用镜像，防止小容量系统盘被占满。
