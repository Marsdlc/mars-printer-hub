# 环境变量

**默认的 SQLite Compose 文件不用填写任何变量。** 使用自带 MySQL 的 Compose 文件时，只需在 `.env` 中提供 `MYSQL_PASSWORD`。变量名与 1.x 相同。

在 `services.app.environment` 中设置，改完用原来的 Compose 文件重新执行 `up -d`。`.env` 只用来给 Compose 文件中的 `${...}` 赋值，其他变量写在里面不会生效。不要提交或分享 `.env`、密钥和展开后的 Compose 配置，见[隐私说明](../PRIVACY.md)。

## 数据库与密钥

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `MPH_DB_TYPE` | 自动选择 | `sqlite` 或 `mysql`。没有设置时，`SPRING_DATASOURCE_URL` 是 MySQL 地址就用 MySQL，否则用 SQLite |
| `MPH_SQLITE_PATH` | `/data/mars-printer-hub.db` | SQLite 文件路径，必须在本机磁盘上 |
| `SPRING_DATASOURCE_URL` | `jdbc:mysql://localhost:3306/mars_printer_hub` | MySQL 地址，沿用 1.x 的写法。使用 SQLite 时不能设置 |
| `SPRING_DATASOURCE_USERNAME` | `printer_hub` | MySQL 用户名 |
| `SPRING_DATASOURCE_PASSWORD` | 无 | MySQL 密码 |
| `HUB_CONFIG_KEY` | 无 | 64 位十六进制密钥，用 `openssl rand -hex 32` 生成。没有设置时使用密钥文件 |
| `MPH_CONFIG_KEY_FILE` | SQLite 文件同目录的 `hub-config.key` | 密钥文件，不存在时自动生成。使用 MySQL 时也在 `/data` 中 |

- `SPRING_DATASOURCE_URL` 支持 `useSSL`、`sslMode`、`serverTimezone`（或 `connectionTimeZone`），其他参数会被忽略。
- 密钥用于加密 Home Assistant 令牌和对象存储配置，恢复数据库时要用同一个密钥。丢失后需要重新填写这两项。
- 切换数据库不会迁移数据，会连接到一个空库。
- `MYSQL_DATABASE`、`MYSQL_USER`、`MYSQL_PASSWORD` 等只在 MySQL 容器第一次启动时有效，之后修改不会改变数据库中的密码。

## 服务与登录

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `TZ` | UTC | 按天统计使用的时区，也决定时间怎样存入数据库。示例 Compose 中是 `Asia/Shanghai`。**有数据之后不要改**，否则以前的记录会差几个小时 |
| `SERVER_ADDRESS` | 所有网卡 | 监听地址。在容器中改成 `127.0.0.1` 会无法访问 |
| `SERVER_PORT` | `8123` | 监听端口。只改宿主机端口时修改 Compose 的 `ports`，例如 `"9000:8123"` |
| `APP_CORS_ALLOWEDORIGINS` | 空 | 允许跨域访问接口的来源，多个用逗号分隔。通常不用设置 |
| `PASSKEY_RPID` | `localhost` | Passkey 的域名，例如 `print.example.com` |
| `PASSKEY_ORIGINS` | `http://localhost:5173,http://localhost:8123` | 浏览器访问的地址，包含协议和端口，多个用逗号分隔 |

在“系统设置”中保存过 Passkey 配置后，不再使用这两个 `PASSKEY_*` 变量。

## 打印机

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `BAMBU_INTRANET` | `true` | 自部署模式，请保持 `true`。设为 `false` 后不能初始化管理员 |
| `BAMBU_LANCONNECT` | `true` | 优先通过局域网连接打印机，失败后改用拓竹云 |
| `BAMBU_MQTT_INITALL` | `false` | 启动后立即连接所有打印机 |
| `MPH_OBSERVE_ONLY` | `false` | 只读模式：只接收打印机状态，不控制打印机，不发送通知。用于和另一个版本同时运行 |

`BAMBU_LAN_CONNECT`、`BAMBU_MQTT_INIT_ALL` 和 `APP_CORS_ALLOWED_ORIGINS` 的写法也可以使用。

对象存储、Home Assistant、通知、公网地址、开放注册等在“系统设置”中配置。

## 不再使用的变量

1.x 的这些变量在 2.0 中没有作用，可以删除：

- `SPRING_DATA_REDIS_*`、`JAVA_OPTS`、`HUB_LEGACY_KEY`；
- `BAMBU_VIDEO_*`、`BAMBU_MQTT_QOS`、`BAMBU_MQTT_CLIENTIDPREFIX`、`PASSKEY_RPNAME`、`PASSKEY_CHALLENGETTLSECONDS`、`PASSKEY_TIMEOUTMILLISECONDS`；
- `COS_CLIENT_*`、`R2_CLIENT_*`、`RUSTFS_CLIENT_*`：1.x 启动时已经把它们保存到系统设置；
- 其他 Spring Boot 参数，例如 `SPRING_SERVLET_*`、`SERVER_TOMCAT_*`、`LOGGING_*`、`SATOKEN_*`。上传限制固定为单个文件 100 MB、一次请求 120 MB。

## 测试

| 变量 | 说明 |
| --- | --- |
| `MPH_TEST_MYSQL` | `用户名:密码@地址:端口`。设置后，数据库相关的测试会在 SQLite 和 MySQL 上各运行一遍 |
| `MPH_REQUIRE_MYSQL` | 设为 `true` 时，没有 MySQL 会让测试失败而不是跳过 |
