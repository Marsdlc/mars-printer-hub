# Mars Printer Hub

用于管理拓竹打印机、AMS 槽位、耗材库存、打印任务和订单。React 19 页面和 Spring Boot 服务一起打包，应用只需一个镜像和一个 HTTP 端口。业务数据存储在 SQLite（默认）或 MySQL 中，Redis 存储会话和运行状态，视频功能使用镜像中自带的 FFmpeg。

## 首次部署

在仓库根目录执行以下命令。需要 Docker、Compose v2、POSIX shell 和 OpenSSL。

```sh
./scripts/init-env.sh
docker build -t mars-printer-hub:local .
docker compose up -d
```

初始化脚本只创建一次 `.env`，其中包含数据库、Redis 和配置加密所需的随机密钥。请单独备份并限制访问。已有数据库的部署请先阅读下方升级说明。

打开 [初始化页面](http://localhost:8123/setup) 创建管理员，访问 [健康检查](http://localhost:8123/api/health/check) 应返回 `ok`。首次启动会等待数据库就绪并执行 Flyway 迁移。可用 `docker compose logs -f app` 查看启动情况。

- 默认仅监听宿主机 `127.0.0.1:8123`。在可信环境完成初始化后，可在 `.env` 中设置 `HUB_BIND_ADDRESS` 和 `HUB_PORT`，再运行 `docker compose up -d`。
- 在反向代理后使用时，将整个站点转到应用的 8123 端口。保留 `/api` 前缀，关闭 SSE 缓冲，上传请求上限至少为 120 MB。使用 Passkey 时同步设置域名、HTTPS 来源和 RP ID。
- Compose 提供独立的 MySQL 8 和 Redis 7，数据保存在命名卷中。它们不向宿主机发布端口。`docker compose down` 保留数据卷。
- 已有镜像时可以跳过本地构建，将完整镜像名和固定版本写入 `.env` 的 `HUB_IMAGE`，执行 `docker compose pull app` 和 `docker compose up -d`。
- 已有外部数据库时，单独启动应用并配置 `SPRING_DATASOURCE_URL`、`SPRING_DATASOURCE_USERNAME`、`SPRING_DATASOURCE_PASSWORD`、`SPRING_DATA_REDIS_HOST`、`SPRING_DATA_REDIS_PORT`、`SPRING_DATA_REDIS_PASSWORD` 和 `HUB_CONFIG_KEY`。应用在空数据库内建表。
- 数据库由 `MPH_DB_TYPE` 选择，可取 `sqlite`（默认）或 `mysql`。未设置时，若 `SPRING_DATASOURCE_URL` 是 MySQL 地址则按 MySQL 处理，沿用旧配置升级不会切换到空的 SQLite 库。SQLite 数据库文件默认为 `/data/mars-printer-hub.db`，可用 `MPH_SQLITE_PATH` 修改。请将其放在本机磁盘上，不要放在 SMB 或 NFS 网络共享上。启动日志会输出一行“存储：”说明当前使用的数据库。

## 从分开部署的版本升级

1. 备份 MySQL、Redis 和已有环境配置。先在数据库副本上验证迁移。旧版本和新版本不要同时连接同一组打印机。数据库必须已由 v4.0.4 迁移到 V34。更早的版本请先用 v4.0.4 镜像连接数据库启动一次，迁移完成后停止，再升级到本版本。
2. 保留原站点域名、数据库、Redis 库号及 Passkey 配置。独立部署使用 `BAMBU_INTRANET=true`。检查原部署的外部配置，移除 `server.servlet.context-path` 和 `SERVER_SERVLET_CONTEXT_PATH`，避免重复加上 `/api`。
3. 用 `openssl rand -hex 32` 生成新的 `HUB_CONFIG_KEY` 并保存。在旧版已保存 Home Assistant 密钥或阿里云市场 AppCode 时，可临时通过 `HUB_LEGACY_KEY` 传入旧版 16 字节原始密钥。登录后分别重新保存这两项，确认新值可读取，再移除旧密钥并重启。不需要旧值时可直接重新配置。该兼容项只用于读取旧数据。
4. 停止原前后端，启动合并后的应用。复查登录、视频、SSE、远程配置和开放接口。变更后重新加载页面以更新 PWA。回退到旧版时同时恢复升级前的数据库和密钥备份。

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

发布前请检查 [隐私和数据说明](PRIVACY.md)。项目级许可证尚未选定，第三方材料的声明见 [第三方说明](THIRD_PARTY_NOTICES.md)。
