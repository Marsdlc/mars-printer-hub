# Mars Printer Hub

用于管理拓竹打印机、AMS 槽位、耗材库存、打印任务和订单。React 19 页面和 Spring Boot 服务一起打包，应用只需一个镜像和一个 HTTP 端口。业务数据存储在 SQLite（默认）或 MySQL 中，Redis 存储会话和运行状态，视频功能使用镜像中自带的 FFmpeg。

## 部署

> 旧版分离部署的用户请先阅读[从 v4.0.4 升级](#从-v404-升级)。从 v1.0.1 起支持旧库接管。v5.0.x 测试库不支持直接升级。

各部署方式的必填项、默认值和可选配置见[后端环境变量](docs/backend-environment.md)。

需要 Docker 和 Compose v2。镜像同时发布在 Docker Hub（`marsss816/mars-printer-hub`）和阿里云 ACR 国内镜像（`registry.cn-shenzhen.aliyuncs.com/marsss/mars-printer-hub`），均支持 `linux/amd64` 和 `linux/arm64`。国内网络拉取 Docker Hub 较慢时，可将 Compose 文件中的 `image` 切换为阿里云镜像地址。按需要选一个 Compose 文件，放进一个空目录后启动，不需要下载整个仓库：

| 文件 | 内容 | 适合 |
|------|------|------|
| [`docker-compose.yml`](docker-compose.yml) | 应用 + Redis，数据库是 `./data` 下的 SQLite 文件 | 个人或小团队单机使用（默认） |
| [`docker-compose.mysql.yml`](docker-compose.mysql.yml) | 应用 + MySQL 8 + Redis | 需要用数据库工具备份 |
| [`docker-compose.external.yml`](docker-compose.external.yml) | 只有应用，连接你已有的 Redis 和 MySQL | 已经在运行 MySQL、Redis |

**SQLite（默认）**

```sh
mkdir mars-printer-hub && cd mars-printer-hub
curl -fsSLO https://raw.githubusercontent.com/Marsdlc/mars-printer-hub/main/docker-compose.yml
mkdir data
docker compose up -d
```

**MySQL**

```sh
mkdir mars-printer-hub && cd mars-printer-hub
curl -fsSLO https://raw.githubusercontent.com/Marsdlc/mars-printer-hub/main/docker-compose.mysql.yml
echo "MYSQL_PASSWORD=$(openssl rand -hex 16)" > .env
mkdir data
docker compose -f docker-compose.mysql.yml up -d
```

**已有的 MySQL 和 Redis**：下载 `docker-compose.external.yml`，按文件中的注释改好 Redis 和 MySQL 的地址、库号和密码，然后运行 `docker compose -f docker-compose.external.yml up -d`。删掉其中三行 MySQL 配置则使用 SQLite，只用自己的 Redis。

- 地址：MySQL、Redis 在同一台机器的 Docker 里并已发布端口时，用 `host.docker.internal`；在其他机器上时填它的 IP 或主机名。
- 网络：它们需要能被容器访问。只监听 `127.0.0.1` 时，容器连不上。MySQL 账号的来源主机也要允许容器所在的网段。改为监听其他地址时，用防火墙限制访问来源。
- Redis：需要开启持久化，不要设置 `maxmemory` 淘汰策略。
- MySQL：需要 8.0 或更高版本。数据库要提前创建，字符集用 `utf8mb4`。新安装请使用空库。升级时仅连接本项目的数据库，并保留迁移记录。

启动后打开 `http://<主机地址>:8123/setup` 创建管理员，用 `docker compose logs -f app` 查看日志（使用其他 Compose 文件时加上 `-f <文件名>`）。日志中“存储：”一行显示当前使用的数据库。

- **数据目录 `./data`**：保存 SQLite 数据库和配置密钥 `hub-config.key`。
  - 应用以该目录所有者的身份运行。启动前用自己的账号执行 `mkdir data`，之后备份和恢复都不需要 sudo。
  - 如果目录是 Docker 自动创建的（属于 root），会交给镜像内置的用户 10001。
  - 必须放在本机磁盘上，不要放在 SMB 或 NFS 网络共享上，否则文件锁不可靠，可能损坏数据库。
- **配置密钥**：用于加密 Home Assistant 令牌和对象存储配置。
  - 第一次启动时自动生成到 `./data/hub-config.key`，需要和数据库备份一起保存。丢失后需要重新填写已启用的 Home Assistant 令牌和对象存储配置。
  - 也可以用环境变量 `HUB_CONFIG_KEY` 直接提供 64 位十六进制密钥（`openssl rand -hex 32`），这时不会生成文件。
- **端口**：默认在所有网卡上监听 8123。初始化页面在创建管理员之前任何人都能打开，请在可信网络中尽快完成初始化。只允许本机访问时，把端口改为 `"127.0.0.1:8123:8123"`。
- **反向代理**：将整个站点转到 8123，保留 `/api` 前缀，关闭 SSE 缓冲，上传请求上限至少 120 MB。使用 Passkey 时，同步设置域名、HTTPS 来源和 RP ID。
- **自带的 MySQL 和 Redis**：都不向宿主机发布端口，数据保存在命名卷中。`docker compose down` 会保留 `./data` 和数据卷。
- **版本**：Compose 文件默认使用 `latest`，建议改成固定版本，例如 Docker Hub 的 `marsss816/mars-printer-hub:1.0.5`，或阿里云镜像的 `registry.cn-shenzhen.aliyuncs.com/marsss/mars-printer-hub:v1.0.5`（阿里云镜像的版本标签带 `v` 前缀，当前已有 `latest`）。升级时修改版本号，再执行 `docker compose pull && docker compose up -d`。
- **数据库选择**：由 `MPH_DB_TYPE` 决定，可取 `sqlite`（默认）或 `mysql`。未设置时，如果 `SPRING_DATASOURCE_URL` 是 MySQL 地址，就按 MySQL 处理。SQLite 文件默认是 `/data/mars-printer-hub.db`，可用 `MPH_SQLITE_PATH` 修改。
- **不要切换数据库**：各部署方式的数据互不相通，部署后切换数据库会连接到一个空库。

## 从 v4.0.4 升级

旧项目继续使用 **MySQL 8**。本功能不把数据转到 SQLite。请使用 v1.0.1 或更高版本，先在备份副本上验证。

1. 完整备份数据库（包括 `flyway_schema_history`）、旧版配置和密钥。更早的版本先用 v4.0.4 完成升级，确认旧迁移已成功执行到 V34。
2. 等打印任务结束，停止旧版服务。使用 [外部服务模板](docker-compose.external.yml) 指向原 MySQL 数据库和 Redis，挂载可持久保存的 `/data`。如果移到新 MySQL 实例，先恢复完整旧库，再启动应用。
3. 旧版保存过 Home Assistant 令牌时，可在首次启动前通过 `HUB_LEGACY_KEY` 提供旧版 16 字节原始密钥。应用会用新配置密钥重新加密令牌。没有旧密钥也能升级，原密文会保留，请在升级后进入系统设置重新填写令牌。
4. 启动后确认能用原账号登录，核对打印机、耗材记录、订单和集成配置。妥善保存新的 `hub-config.key` 或 `HUB_CONFIG_KEY`。若临时提供过 `HUB_LEGACY_KEY`，验证成功后移除它并重新创建应用容器。

接管会保留原有业务表、物流单号和旧迁移记录。应用只将已知的旧版默认配置地址改为本站地址，保留自定义地址。通过检查后，应用在 `mph_schema_history` 写入 V1 基线，随后按版本执行增量迁移。再次启动不会重复接管。

缺少 `printers.sort`、`order_info.quantity`、`spool_used_records.device_id` 或 `user_config` 表时，应用会按原定义补齐，无法恢复之前已丢失的数据。遇到其他不兼容的结构或不完整的迁移历史会在改表前停止。MySQL 的建表和加列操作会单独提交，如升级中断，请先核对启动提示和备份。回退到旧版时请一并恢复升级前的数据库和配置。

## 对象存储

内网管理员可在“系统设置 → 对象存储”选择腾讯云 COS、Cloudflare R2 或 RustFS，填写桶信息和凭据后保存。配置加密入库，保存后新上传立即生效。停用会保留配置，切换服务不会迁移历史文件。首次升级可自动导入已启用的旧环境配置，详见[配置与升级说明](docs/backend-environment.md#对象存储)。

## 备份与恢复

备份时连同 `./data/hub-config.key` 一起保存（如果用了 `HUB_CONFIG_KEY`，就保存这个值）。Redis 中的会话和进行中的任务不在数据库备份内。Redis 数据丢失后需要重新登录，进行中的打印任务可能无法自动记录耗材用量，未保存的订单草稿也会丢失。

**SQLite**：管理员在“系统设置 → 数据库”中点击“下载备份”。应用用 `VACUUM INTO` 生成运行中数据库的一致性快照，不影响正常使用。不要直接复制正在运行的数据库文件，可能得到不完整的数据。也可以先执行 `docker compose stop app`，再复制整个 `./data` 目录。恢复步骤：

```sh
docker compose stop app
cp mars-printer-hub-<时间>.db data/mars-printer-hub.db
rm -f data/mars-printer-hub.db-wal data/mars-printer-hub.db-shm
docker compose start app
```

恢复的文件要和 `data` 目录属于同一用户。用 sudo 复制时，再执行 `sudo chown --reference=data data/mars-printer-hub.db`。

**MySQL**：用 `mysqldump` 备份。使用 `docker-compose.mysql.yml` 时执行下面的命令。`-T` 不能省略，否则终端会改写导出内容。

```sh
docker compose -f docker-compose.mysql.yml exec -T mysql sh -c 'MYSQL_PWD="$MYSQL_PASSWORD" mysqldump --single-transaction --no-tablespaces -u printer_hub mars_printer_hub' > mysql-backup.sql
```

## 内置配置

颜色、耗材和线盘配置默认从本站读取：`frontend/public/color.json`、`spoolConfig.json` 和品牌图标 `spool-logos/` 随仓库维护，含常见品牌的颜色和空盘重量，空盘重量为参考值，请以实际耗材为准。管理员可在系统设置中改用自定义地址，也可恢复默认值。

## 开发与测试

依赖 Java 21、Node.js 24、Redis 7，MySQL 8 可选。开发环境使用独立的数据库和密钥。默认的 SQLite 路径 `/data` 在开发机上通常不可写，可设置 `MPH_SQLITE_PATH=./data/dev.db`。使用 MySQL 时设置 `MPH_DB_TYPE=mysql` 和数据源变量。

默认启用的 `local` 环境在工作目录下读取或生成 `./data/hub-config.key`。如果已有密钥文件位于其他目录，请用 `MPH_CONFIG_KEY_FILE` 指向原文件。也可以用 `HUB_CONFIG_KEY` 直接提供密钥。

```sh
# 终端一
cd backend
./mvnw spring-boot:run

# 终端二
cd frontend
npm ci
npm run dev
```

Vite 监听 5173，将 `/api` 和 `/filaments.json` 代理到 8123。新增页面时同步更新后端 `WebMvcConfig` 的路由列表并测试直接刷新。开发环境可通过 `npm run openapi` 重新生成 API 客户端。可用 `OPENAPI_SCHEMA_URL` 指定本地 OpenAPI 地址。

在仓库根目录构建包含前端的 JAR 并运行测试，无需连接数据库或打印机。

```sh
(cd frontend && npm ci && npm run lint && npm test && npm run build)
(cd backend && ./mvnw -Pweb clean verify)
```

本地构建镜像用 `docker build -t mars-printer-hub:local .`，再把 Compose 文件中的 `image` 改为 `mars-printer-hub:local`。只测试后端可以在 `backend` 运行 `./mvnw test`。持久层测试在 SQLite 和 MySQL 上各运行一遍，整应用测试按 `MPH_DB_TYPE` 选择数据库（默认 SQLite），例如 `MPH_DB_TYPE=mysql ./mvnw test -Dgroups=mysql,app`。MySQL 和迁移测试使用 Testcontainers 启动临时 MySQL，本机没有 Docker 时自动跳过。Docker 构建会执行前端类型检查、Lint、Vitest 和 Maven 测试，最终镜像仅保留运行时依赖和 JAR。

## 发布

GitHub Actions 的 CI 在每次推送和合并请求时按 SQLite、MySQL 各运行一遍后端测试，包括 SQLite 与 MySQL 初始结构的一致性测试。发布流程在合并请求和手动触发时仅验证构建。仓库配置 `DOCKER_USERNAME` 和 `DOCKER_PASSWORD` 后，推送符合 `v主版本.次版本.修订号` 的标签会向 Docker Hub 的 `marsss816/mars-printer-hub` 推送版本号和 `latest` 两个标签，支持 `linux/amd64` 和 `linux/arm64`。请使用专用发布令牌，并确保仓库名和账号符合对外署名需求。

同时，仓库配置 `CODEUP_REPO_URL`、`CODEUP_USERNAME` 和 `CODEUP_PASSWORD` 后，[`.github/workflows/sync-codeup.yml`](.github/workflows/sync-codeup.yml) 会在推送 `main` 分支或 `v*` 标签时自动将代码与标签同步至阿里云 Codeup，并由云效 Flow 流水线在收到 `v主版本.次版本.修订号` 标签后构建并向阿里云 ACR（`registry.cn-shenzhen.aliyuncs.com/marsss/mars-printer-hub`）推送带 `v` 前缀的版本号和 `latest` 两个双架构标签。

发布前请检查 [隐私和数据说明](PRIVACY.md)。

## 许可证

本项目以 [MIT 许可证](LICENSE) 发布。第三方数据和依赖的声明见 [第三方说明](THIRD_PARTY_NOTICES.md)。本项目与拓竹（Bambu Lab）没有关联，相关名称和商标归其所有者。
