# 自托管 seller-ops 测试环境

需要 Docker Compose、两个测试域名和可用的 80/443 端口。已有反向代理占用端口时，在该代理中配置两个测试域名，按部署环境调整 Compose 的代理入口。不要在现有生产栈里首次运行。

1. 将 `apps/auth/casdoor/env.example` 复制到仓库外的私有文件，填写域名、三个独立的 MySQL 长随机十六进制密码（`MYSQL_ROOT_PASSWORD`、`APP_DB_PASSWORD`、`AUTH_DB_PASSWORD`）、两个内部签名密钥及容器内可达的 `MYSQL_DSN`。Compose 中的 `db` 服务仅托管认证与 Casdoor 的 MySQL 8.4（`seller_ops` 与 `casdoor`）；初筛 MySQL 仍需单独预建数据库和账号以保持隔离。以下命令用 `/path/to/seller.env` 指代该文件。
2. 先只启动数据库和 Casdoor，用回环端口完成初始化。

   ```sh
   docker compose --env-file /path/to/seller.env -p seller-test -f compose.yaml -f apps/auth/casdoor/bootstrap.yaml up -d db casdoor
   ```

   通过 SSH 的 `-L 18000:127.0.0.1:18000` 在本机浏览器访问 `http://localhost:18000`。立即修改初始化管理员密码。新建一个身份组织和 OIDC 应用，关闭公开注册，配置精确回调 `https://<APP_DOMAIN>/api/auth/callback`，使用签名 ID Token，并确认登录返回标准的 `iss`、`sub`、`nonce`、`email` 和 `email_verified` 声明。录入测试账号并完成邮箱验证。将客户端 ID 和密钥填入环境文件。
   Casdoor 完成初始化建表后，对 `casdoor` MySQL 库执行一次幂等全局用户名唯一约束脚本：

   ```sh
   docker compose --env-file /path/to/seller.env -p seller-test exec -T db \
     sh -c 'MYSQL_PWD="$AUTH_DB_PASSWORD" mysql -ucasdoor casdoor' < apps/auth/casdoor/global-usernames.mysql.sql
   ```
3. 将两个测试域名指向测试服务器，启动测试栈。这里省略 bootstrap 文件以移除 Casdoor 的回环端口映射。

   ```sh
   docker compose --env-file /path/to/seller.env -p seller-test -f compose.yaml --profile app run --rm --build -e MIGRATE_MODE=apply backend-migrate
   docker compose --env-file /path/to/seller.env -p seller-test -f compose.yaml --profile app up -d --build
   ```

4. 测试账号使用已验证邮箱登录，系统自动绑定租户，不提供工作区切换。验证不同账号/租户的商品、成员和业务数据隔离；同时检查 `backend` 的聚合健康和后台任务。
5. 验收后再安排切换正式入口。切换前备份旧部署配置与数据库，并单独备份认证库 `casdoor`、`seller_ops` 以及独立 MySQL 初筛数据库。若从既有 PostgreSQL 认证环境升级：
   - 先停止 `api` 与 `casdoor` 冻结写入，保留原 PostgreSQL `database` 卷不动。
   - 在私有 `.env` 中补充 `MYSQL_ROOT_PASSWORD`（缺失时 `docker compose config` 会直接拒绝启动，防止误入空库），启动 MySQL `db`（`auth-mysql-data` 卷）；短暂启动一次 `casdoor` 初始化 `casdoor` 表结构后停止 `casdoor`。
   - 传入 `PG_AUTH_URL`、`PG_CASDOOR_URL` 与 MySQL 连接参数执行 `scripts/migrate-auth-pg-to-mysql.sh`（自动串联 `scripts/migrate-casdoor-pg-to-mysql.sh`）：严格保留 `seller_ops` 全部 ID 与 `casdoor_org`、迁入 Casdoor 历史组织/应用/用户/证书，并应用 `apps/auth/casdoor/global-usernames.mysql.sql`。
   - 执行 `scripts/migrate-auth-pg-to-mysql.sh --verify-only` 核对 `seller_ops` 六张核心表与 Casdoor 关键表的行数及 hex 编码字段/ID 校验和，通过后再启动 `casdoor` 与 `api`。
   - 回滚时停止新容器，恢复上一版本配置与 `.env`（切回未改动的原 PostgreSQL `database` 卷），保留新数据库卷以便排查。

认证 Go 数据库集成测试需要一个空的临时 MySQL 8.4 数据库。设置 `TEST_DATABASE_URL`（如 `root:test-password@tcp(127.0.0.1:33306)/seller_test?charset=utf8mb4&parseTime=True&loc=UTC`）后，在 `apps/auth` 运行 `go test -race ./...`。测试会写入测试账号和工作区。初筛测试使用 `MYSQL_TEST_DSN`、`MYSQL_TEST_DATABASE` 指向新建空的 `*_test` MySQL 库，并在 `apps/backend` 执行 `go test -race -p 1 ./...`。

## Proto 元数据传输

### 生产 CD 与数据隔离检查

生产应用由 GitHub `prod-cd` 发布。推送 `main`（包括工作流变更）或在 `main` 手动运行工作流，均先通过完整 CI，再发布三个同 SHA 镜像。发布前检查业务库名称、认证库隔离、持久化卷及 fixture 开关；发布后检查前端、认证和后端的实际镜像 revision，并检查登录入口、OIDC 和后端健康。

服务器私有 `prod.env` 可设置 `PROD_BUSINESS_DATABASE`，默认 `seller_screening_prod`；开发业务库使用独立的 `seller_ops_gorm_v2`，禁止生产连接开发/测试库。同步数据仅复制快照，不共享数据库或卷，生产认证账号不随业务数据覆盖。

每次发布在私有 release 目录保存 `runtime.env`、服务器 override 和 Casdoor policy，失败时使用上一发布的原配置与卷映射回滚。首次从 PostgreSQL 切换时，运维必须先为当前旧 release 保存原 `.env`、override 并创建 `.runtime-snapshot` 标记；保留旧数据库卷和备份。数据切换可通过服务器私有 `PRE_DEPLOY_SCRIPT` 挂接到 CD：镜像拉取及配置检查通过后、服务更新前执行。该 hook 必须可重复执行，失败时恢复写入服务，常规发布不需要该配置。

详见 [Proto 迁移状态](proto-migration-status.md)。业务与认证镜像均使用仓库根目录作为构建上下文，包含 proto/gen/go 和 packages/rpccompat。Web 侧已移除旧元数据 HTTP 转发分支与六个 *_TRANSPORT 过渡开关，所有 80 个业务与认证元数据接口均统一走 Connect RPC；须配置 `SELLER_APP_ORIGIN`，身份仍由 Go 认证服务验证。内部 RPC 不应映射到公网。回滚通过恢复上一版本应用镜像/构建产物完成，不执行数据库降级。

### Native build and Casdoor restart checks

On small hosts use NEXT_BUILD_CPUS=1 and NODE_OPTIONS=--max-old-space-size=2048 for production builds. Build outside the live Web directory.

Casdoor SQLite schema synchronization cannot read expression indexes such as user(lower(trim(name))). Global normalized username uniqueness is already enforced by seller_ops_user_name_insert and seller_ops_user_name_update triggers. Retain both triggers; do not add the redundant expression index. Back up the database before repairing an existing incompatible index. Verify Casdoor startup and authentication after a restart.

## 原生开发环境 CD

`dev-cd` 在 GitHub 完成完整 CI 后，分别构建 Linux amd64 的 auth/backend 和 Web standalone 产物；三个产物必须具有相同提交 SHA，再通过受限 SSH 命令传输带 SHA-256 校验的发布包。开发服务不再更新旧 Docker 试运行栈，也不依赖服务器现场编译。生产继续使用独立 `prod-cd`。

服务器已有 Actions key 的 forced command 保持为私有 `bin/deploy`。运维安装 `.github/scripts/deploy-dev.sh` 和 `deploy-dev-native.mjs`，并在权限 600 的 `~/.config/seller-ops-cd/dev.env` 配置：

```sh
STATE_DIR=/home/yijiangli/.local/share/seller-ops-dev-native-cd
NATIVE_RUNTIME_FILE=/home/yijiangli/.local/state/seller-ops-native/runtime.json
NATIVE_DEPLOY_SCRIPT=/home/yijiangli/.local/share/seller-ops-dev-cd/bin/deploy-native.mjs
EXPECTED_BUSINESS_DATABASE=seller_ops_gorm_v2
NODE_BIN=/usr/bin/node
```

首次切换前备份原入口、私有配置、runtime 与进程元数据；运行账号应独占管理三个原生应用进程。入口使用独立 `native-deploy.lock` 和 `flock --close`，锁只由等待发布的父进程持有，后台服务不能继承它。旧 Docker 锁和运行数据库的 Docker daemon 保留，不通过删除锁文件或终止 daemon 解锁。

发布前检查远端 dev HEAD、传输摘要、归档路径、三服务版本/摘要、独立开发业务库及数据库迁移 dry-run；检查通过后才切换进程。数据库、采集浏览器、认证提供方、网关和持久文件不由该流程创建或清理。新三服务健康检查全部通过后才更新 `current`，失败恢复上一套命令、环境与进程；不做数据库回退。私有 release receipt 包含环境变量，必须保持目录 700、文件 600，禁止上传到日志或 Actions artifacts。

需要恢复当前已发布服务时，在同一原生锁下调用 worker 的 `--resume` 模式，保持相同四个参数（首个 SHA 替换为 `--resume`）。不要通过旧源码目录启动旧构建覆盖当前 release。`.github/scripts/test-dev-native.mjs` 使用临时假服务检查并发锁、子进程不持锁、三服务切换和部分启动失败回滚，不接触业务数据库。

## 亚马逊采集浏览器伴生容器（scraper-browser）

`compose.yaml` 已内置 `scraper-browser` 服务（默认镜像 `ghcr.io/browserless/chromium:latest`，`shm_size: 1gb`），`backend` 默认通过 `SCRAPER_BROWSER_URL=ws://scraper-browser:3000` 连接该容器。

- **团队免配置使用**：采集浏览器运行在服务端，访问网页的成员无需安装任何本地浏览器或插件。
- **可选环境变量**：
  - `SCRAPER_BROWSER_IMAGE`：自定义浏览器镜像（如私有镜像源）。
  - `SCRAPER_BROWSER_URL`：覆盖默认伴生容器地址，同时支持 `ws://`/`wss://`（Browserless）与 `http://`（标准 Chrome DevTools `/json/version`）。
  - `SCRAPER_BROWSER_CONCURRENT` / `SCRAPER_BROWSER_TIMEOUT_MS`：控制伴生容器最大并发与单次超时（默认 4 并发 / 60000ms）。
  - `SCRAPER_PROXY_URL`：可选，配置服务端 HTTP/SOCKS5 代理以降低亚马逊验证码触发率。
