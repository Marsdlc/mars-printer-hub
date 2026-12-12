# Mars Printer Hub

用于管理拓竹打印机、AMS 槽位、耗材库存、打印任务和订单。React 19 页面和 Spring Boot 服务一起打包，应用只需一个镜像和一个 HTTP 端口。业务数据存储在 SQLite（默认）或 MySQL 中，Redis 存储会话和运行状态，视频功能使用镜像中自带的 FFmpeg。

## 首次部署

需要 Docker、Compose v2、POSIX shell 和 OpenSSL。先选择部署方式，每种都只需一次 `docker compose up -d`：

- **SQLite（默认）**：应用和 Redis 两个容器，业务数据是 `./data/mars-printer-hub.db` 一个文件，可在系统设置中下载备份。适合个人或小团队单机使用。
- **MySQL**：应用、MySQL 8 和 Redis 三个容器。适合需要用数据库工具备份或从 v4.0.x 升级的部署。
- **自己的 MySQL 和 Redis**：只启动应用，连接已有的 Redis 和 MySQL。不填 MySQL 时数据库仍是 SQLite，只使用自己的 Redis。

在仓库根目录执行：

```sh
# SQLite
./scripts/init-env.sh
docker build -t mars-printer-hub:local .
docker compose up -d

# 或者 MySQL
./scripts/init-env.sh mysql
docker build -t mars-printer-hub:local .
docker compose up -d

# 或者自己的 MySQL 和 Redis：先在 .env 中填写连接信息，再启动
./scripts/init-env.sh external
docker build -t mars-printer-hub:local .
docker compose up -d
```

初始化脚本只创建一次 `.env`，其中包含 Redis、配置加密和（MySQL 模式下）数据库所需的随机密钥。请单独备份并限制访问。

- SQLite 模式会创建 `./data`，并在 `.env` 中写入当前用户的 `HUB_UID`、`HUB_GID`，容器以该身份运行，才能写入数据库文件。以 root 运行脚本时，改为将 `./data` 交给容器默认用户 10001。
- MySQL 模式会在 `.env` 中写入 `COMPOSE_FILE=docker-compose.full.yml`，之后的 `docker compose` 命令都会使用 MySQL 版的 Compose 文件。
- 自有服务模式会写入 `COMPOSE_FILE=docker-compose.external.yml`，只生成 `HUB_CONFIG_KEY`，并在 `.env` 中留出待填写的连接变量，见下文“使用自己的 MySQL 和 Redis”。
- 各模式的数据互不相通。部署后不要改动 `.env` 切换模式，否则应用会连接到一个空数据库。已有数据库的部署请先阅读下方升级说明。

打开 [初始化页面](http://localhost:8123/setup) 创建管理员，访问 [健康检查](http://localhost:8123/api/health/check) 应返回 `ok`。首次启动会执行 Flyway 迁移，启动日志中的“存储：”一行说明当前使用的数据库。可用 `docker compose logs -f app` 查看启动情况。

- 默认仅监听宿主机 `127.0.0.1:8123`。在可信环境完成初始化后，可在 `.env` 中设置 `HUB_BIND_ADDRESS` 和 `HUB_PORT`，再运行 `docker compose up -d`。
- 在反向代理后使用时，将整个站点转到应用的 8123 端口。保留 `/api` 前缀，关闭 SSE 缓冲，上传请求上限至少为 120 MB。使用 Passkey 时同步设置域名、HTTPS 来源和 RP ID。
- SQLite 数据库文件必须放在本机磁盘上，不要放在 SMB 或 NFS 网络共享上，否则文件锁不可靠，可能损坏数据库。
- Redis 7 开启 AOF 持久化，数据保存在命名卷中。Redis 中有会话、进行中的打印任务和订单草稿，不要为它设置 `maxmemory` 淘汰策略。MySQL 数据同样保存在命名卷中。数据库和 Redis 都不向宿主机发布端口。`docker compose down` 保留 `./data` 和数据卷。
- 已有镜像时可以跳过本地构建，将完整镜像名和固定版本写入 `.env` 的 `HUB_IMAGE`，执行 `docker compose pull app` 和 `docker compose up -d`。镜像同时包含 SQLite 和 MySQL 驱动。
- 数据库由 `MPH_DB_TYPE` 选择，可取 `sqlite`（默认）或 `mysql`。未设置时，若 `SPRING_DATASOURCE_URL` 是 MySQL 地址则按 MySQL 处理，沿用旧配置升级不会切换到空的 SQLite 库。SQLite 数据库文件默认为 `/data/mars-printer-hub.db`，可用 `MPH_SQLITE_PATH` 修改。

## 使用自己的 MySQL 和 Redis

执行 `./scripts/init-env.sh external` 后，在 `.env` 中填写：

- Redis（必填）：`SPRING_DATA_REDIS_HOST`、`SPRING_DATA_REDIS_PORT`（默认 6379）、`SPRING_DATA_REDIS_DATABASE`（库号，默认 1）、`SPRING_DATA_REDIS_PASSWORD`，使用 ACL 用户时再填 `SPRING_DATA_REDIS_USERNAME`。Redis 需开启持久化，不要设置 `maxmemory` 淘汰策略。
- MySQL（可选）：`SPRING_DATASOURCE_URL`，例如 `jdbc:mysql://host.docker.internal:3306/mars_printer_hub?useSSL=false&allowPublicKeyRetrieval=true`，以及 `SPRING_DATASOURCE_USERNAME` 和 `SPRING_DATASOURCE_PASSWORD`。需要 MySQL 8.0 或更高版本，数据库需提前创建，字符集用 `utf8mb4`。应用在空库内建表，连接 v4.0.x 的老库时按下方升级说明接管。留空则使用 `./data` 下的 SQLite。

MySQL 或 Redis 运行在同一台机器上时，用 `host.docker.internal` 作为地址。它们需要监听容器能访问到的地址，只监听 `127.0.0.1` 时容器连不上；MySQL 账号的来源主机也要允许容器网段。改为监听其他地址时，用防火墙限制只有本机和容器可以访问。填写完成后执行 `docker compose up -d`，启动日志中的“存储：”一行会显示实际连接的数据库。

## 备份与恢复

备份时连同 `.env` 一起保存。Home Assistant 密钥和阿里云市场 AppCode 用 `HUB_CONFIG_KEY` 加密，换了密钥就无法读取。Redis 中的会话和进行中的任务不在数据库备份内，丢失后需要重新登录，进行中的打印任务可能无法自动记录耗材用量，未保存的订单草稿也会丢失。

**SQLite**：管理员在“系统设置 → 数据库”中点击“下载备份”。应用用 `VACUUM INTO` 生成运行中数据库的一致性快照，不影响正常使用。不要直接复制正在运行的数据库文件，可能得到不完整的数据。也可以先执行 `docker compose stop app`，再复制整个 `./data` 目录。恢复步骤：

```sh
docker compose stop app
cp mars-printer-hub-<时间>.db data/mars-printer-hub.db
rm -f data/mars-printer-hub.db-wal data/mars-printer-hub.db-shm
docker compose start app
```

复制后的文件需保持原来的所有者，即 `.env` 中的 `HUB_UID`。

**MySQL**：用 `mysqldump` 备份。`-T` 不能省略，否则终端会改写导出内容。

```sh
docker compose exec -T mysql sh -c 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysqldump --single-transaction -u root mars_printer_hub' > mysql-backup.sql
```

## 从分开部署的版本升级

v4.0.x 使用 MySQL，升级后继续使用 MySQL。本版本不能自动把数据迁移到 SQLite。

1. 备份 MySQL、Redis 和已有环境配置。先在数据库副本上验证迁移。旧版本和新版本不要同时连接同一组打印机。数据库必须已由 v4.0.4 迁移到 V34。更早的版本请先用 v4.0.4 镜像连接数据库启动一次，迁移完成后停止，再升级到本版本。
2. 选择数据库位置：
   - 继续使用原来的 MySQL 和 Redis：按上文“使用自己的 MySQL 和 Redis”配置，`SPRING_DATA_REDIS_DATABASE` 填原来的库号，应用会自动按 MySQL 启动。
   - 改用本仓库的 MySQL Compose：执行 `./scripts/init-env.sh mysql` 和 `docker compose up -d --wait mysql redis`，导入旧库的完整导出（需包含 `flyway_schema_history` 表），再执行 `docker compose up -d`：

     ```sh
     docker compose exec -T mysql sh -c 'MYSQL_PWD="$MYSQL_PASSWORD" mysql -u printer_hub mars_printer_hub' < old-backup.sql
     ```

3. 保留原站点域名、Redis 库号及 Passkey 配置。独立部署使用 `BAMBU_INTRANET=true`。检查原部署的外部配置，移除 `server.servlet.context-path` 和 `SERVER_SERVLET_CONTEXT_PATH`，避免重复加上 `/api`。
4. 使用新的 `HUB_CONFIG_KEY`（初始化脚本已生成，也可用 `openssl rand -hex 32` 生成）并保存。在旧版已保存 Home Assistant 密钥或阿里云市场 AppCode 时，可临时通过 `HUB_LEGACY_KEY` 传入旧版 16 字节原始密钥。登录后分别重新保存这两项，确认新值可读取，再移除旧密钥并重启。不需要旧值时可直接重新配置。该兼容项只用于读取旧数据。
5. 停止原前后端，启动合并后的应用。复查登录、视频、SSE、远程配置和开放接口。变更后重新加载页面以更新 PWA。回退到旧版时同时恢复升级前的数据库和密钥备份。

本版本将旧迁移合并为一个初始化脚本，迁移记录改存在 `mph_schema_history` 表。首次连接老库时，应用读取旧表 `flyway_schema_history`，确认其中没有失败记录、版本为 V34 或 V35，并比对表、列、类型、可空性和唯一索引。检查通过后写入基线记录，旧表保持不变。不满足条件时应用拒绝启动，日志中列出原因和处理办法，数据库不做修改。连接没有迁移记录的非空数据库同样会被拒绝。

内置颜色、耗材和线盘配置从本站读取。迁移只将完全匹配旧默认值的配置切换到本站，保留自定义地址。请检查自定义地址是否仍可信。可在系统设置中恢复默认值。内置线盘配置提供基础品牌和外观，空盘重量请根据实际耗材设置。

## 开发与测试

依赖 Java 21、Node.js 24、Redis 7，MySQL 8 可选。开发环境使用独立的数据库和密钥。将数据库、Redis 和 `HUB_CONFIG_KEY` 环境变量提供给后端进程，Compose 的 `.env` 不会自动导入 Maven。默认的 SQLite 路径 `/data` 在开发机上通常不可写，可设置 `MPH_SQLITE_PATH=./data/dev.db`；使用 MySQL 时设置 `MPH_DB_TYPE=mysql` 和数据源变量。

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

只测试后端可以在 `backend` 运行 `./mvnw test`。持久层测试在 SQLite 和 MySQL 上各运行一遍，整应用测试按 `MPH_DB_TYPE` 选择数据库（默认 SQLite），例如 `MPH_DB_TYPE=mysql ./mvnw test -Dgroups=mysql,app`。MySQL、迁移和老库接管测试使用 Testcontainers 启动临时 MySQL，本机没有 Docker 时自动跳过。Docker 构建会执行前端类型检查、Lint、Vitest 和 Maven 测试，最终镜像仅保留运行时依赖和 JAR。

## 发布

GitHub Actions 的 CI 在每次推送和合并请求时按 SQLite、MySQL 各运行一遍后端测试，包括结构一致性和老库接管测试。发布流程在合并请求和手动触发时仅验证构建。仓库配置 `DOCKER_USERNAME` 和 `DOCKER_PASSWORD` 后，推送符合 `v主版本.次版本.修订号` 的标签会向 Docker Hub 的 `<命名空间>/mars-printer-hub` 推送版本号和 `latest` 两个标签，支持 `linux/amd64` 和 `linux/arm64`。请使用专用发布令牌，并确保仓库名和账号符合对外署名需求。

发布前请检查 [隐私和数据说明](PRIVACY.md)。

## 许可证

本项目以 [MIT 许可证](LICENSE) 发布。第三方数据和依赖的声明见 [第三方说明](THIRD_PARTY_NOTICES.md)。本项目与拓竹（Bambu Lab）没有关联，相关名称和商标归其所有者。
