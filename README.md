# Mars Printer Hub

用于管理拓竹打印机、AMS 槽位、耗材库存、打印任务和订单。只需一个容器和一个 HTTP 端口，空闲时占用十几 MB 内存。后端使用 Go，页面使用 React 19，数据保存在 SQLite（默认）或 MySQL 中。

## 部署

> 正在使用 1.x 的用户请先阅读[从 1.x 升级到 2.0](docs/upgrade-2.0.md)。

所有可选配置见[环境变量](docs/backend-environment.md)。

需要 Docker 和 Compose v2。镜像同时发布在 Docker Hub（`marsss816/mars-printer-hub`）和阿里云 ACR 国内镜像（`registry.cn-shenzhen.aliyuncs.com/marsss/mars-printer-hub`），均支持 `linux/amd64` 和 `linux/arm64`。国内网络拉取 Docker Hub 较慢时，可将 Compose 文件中的 `image` 切换为阿里云镜像地址。按需要选一个 Compose 文件，放进一个空目录后启动，不需要下载整个仓库：

| 文件 | 内容 | 适合 |
|------|------|------|
| [`docker-compose.yml`](docker-compose.yml) | 只有应用，数据库是 `./data` 下的 SQLite 文件 | 个人或小团队单机使用（默认） |
| [`docker-compose.mysql.yml`](docker-compose.mysql.yml) | 应用 + MySQL 8 | 需要用数据库工具备份 |
| [`docker-compose.external.yml`](docker-compose.external.yml) | 只有应用，连接你已有的 MySQL | 已经在运行 MySQL |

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

**已有的 MySQL**：下载 `docker-compose.external.yml`，按文件中的注释改好 MySQL 的地址和密码，然后运行 `docker compose -f docker-compose.external.yml up -d`。

- 地址：MySQL 在同一台机器的 Docker 里并已发布端口时，用 `host.docker.internal`；在其他机器上时填它的 IP 或主机名。
- 网络：MySQL 需要能被容器访问。只监听 `127.0.0.1` 时，容器连不上。MySQL 账号的来源主机也要允许容器所在的网段。改为监听其他地址时，用防火墙限制访问来源。
- 版本：需要 8.0 或更高版本。数据库要提前创建，字符集用 `utf8mb4`。新安装请使用空库。升级时仅连接本项目的数据库，并保留迁移记录。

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
- **自带的 MySQL**：不向宿主机发布端口，数据保存在命名卷中。`docker compose down` 会保留 `./data` 和数据卷。
- **版本**：Compose 文件默认使用 `latest`，升级时执行 `docker compose pull && docker compose up -d` 即可。如需固定版本，把 `latest` 换成 [Releases](https://github.com/Marsdlc/mars-printer-hub/tags) 中的版本号（Docker Hub 标签不带 `v`，阿里云镜像标签带 `v` 前缀）。
- **数据库选择**：由 `MPH_DB_TYPE` 决定，可取 `sqlite`（默认）或 `mysql`。未设置时，如果 `SPRING_DATASOURCE_URL` 是 MySQL 地址，就按 MySQL 处理。SQLite 文件默认是 `/data/mars-printer-hub.db`，可用 `MPH_SQLITE_PATH` 修改。
- **时区**：示例中是 `Asia/Shanghai`，部署前可以改成自己的时区。有数据之后不要再改，否则以前的记录会差几个小时。
- **不要切换数据库**：各部署方式的数据互不相通，部署后切换数据库会连接到一个空库。

## 从旧版本升级

- **1.x**：只需更换镜像标签，步骤和注意事项见[从 1.x 升级到 2.0](docs/upgrade-2.0.md)。可以随时退回 1.0.7。
- **v4.0.x（前后端分开部署的旧版）**：先按 [1.0.7 的说明](https://github.com/Marsdlc/mars-printer-hub/blob/v1.0.7/README.md#从-v404-升级)升级到 1.0.7，确认正常后再升级到 2.0。

## 对象存储

内网管理员可在“系统设置 → 对象存储”选择腾讯云 COS、Cloudflare R2 或 RustFS，填写桶信息和凭据后保存。配置加密入库，保存后新上传立即生效。停用会保留配置，切换服务不会迁移历史文件。

## 备份与恢复

备份时连同 `./data/hub-config.key` 一起保存（如果用了 `HUB_CONFIG_KEY`，就保存这个值）。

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

依赖 Go 1.27、Node.js 24 和 FFmpeg（只有直播和截图需要），MySQL 8 可选。

```sh
# 终端一：后端，监听 8123
cd server
MPH_SQLITE_PATH=./data/dev.db go run ./cmd/server

# 终端二：前端，监听 5173，把 /api 代理到 8123
cd frontend
npm ci
npm run dev
```

提交前运行测试，不需要打印机或拓竹云：

```sh
(cd server && gofmt -l . && go vet ./... && go test ./...)
(cd frontend && npm run lint && npm test && npm run build)
```

设置 `MPH_TEST_MYSQL=用户名:密码@127.0.0.1:3306` 后，数据库相关的测试会在 MySQL 上再运行一遍，每个测试使用单独的临时库。

本地构建镜像用 `docker build -t mars-printer-hub:local .`，再把 Compose 文件中的 `image` 改为 `mars-printer-hub:local`。

新增页面时，在 `server/internal/web/web.go` 中加上路由，并测试直接刷新。修改接口时更新 `server/internal/openapi/openapi.json`，启动后端后在 `frontend/` 执行 `npm run openapi` 重新生成 API 客户端。

## 发布

CI 在每次推送和合并请求时运行前端测试，以及 SQLite、MySQL 两种数据库的后端测试。推送版本标签后，会先重新运行这些测试，通过后构建 `linux/amd64` 和 `linux/arm64` 镜像，推送到 Docker Hub 的 `marsss816/mars-printer-hub`：

| 标签 | 推送的镜像 |
|------|------------|
| `v2.0.0` | `2.0.0` 和 `latest` |
| `v2.0.0-beta.1` | 只有 `2.0.0-beta.1`，不影响使用 `latest` 的用户 |

需要在仓库中配置 `DOCKER_USERNAME` 和 `DOCKER_PASSWORD`，请使用专用的发布令牌。

配置 `CODEUP_REPO_URL`、`CODEUP_USERNAME` 和 `CODEUP_PASSWORD` 后，[sync-codeup.yml](.github/workflows/sync-codeup.yml) 会把 `main` 分支和正式版标签同步到阿里云 Codeup，再由云效 Flow 构建并推送阿里云镜像（`registry.cn-shenzhen.aliyuncs.com/marsss/mars-printer-hub`），标签带 `v` 前缀。测试版不同步，阿里云没有测试版镜像。

发布前请检查 [隐私和数据说明](PRIVACY.md)。

## 许可证

本项目以 [MIT 许可证](LICENSE) 发布。第三方数据和依赖的声明见 [第三方说明](THIRD_PARTY_NOTICES.md)。本项目与拓竹（Bambu Lab）没有关联，相关名称和商标归其所有者。
