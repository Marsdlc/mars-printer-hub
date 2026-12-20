# 后端环境变量

**默认的 SQLite Compose 模板无需填写 `.env`。** 使用仓库自带的 MySQL 时，只需先提供 `MYSQL_PASSWORD`。自行运行 JAR 或连接已有服务时，先确认数据库、Redis 和密钥文件的位置。

[部署速查](#部署速查) · [数据库与密钥](#数据库与密钥) · [Redis](#redis) · [服务与登录](#服务与登录) · [设备连接](#设备连接) · [视频](#视频) · [对象存储](#对象存储) · [框架参数](#框架参数) · [未接入的配置](#未接入的配置) · [测试](#测试)

## 部署速查

| 运行方式 | 需要你提供的值 | 配置说明 |
| --- | --- | --- |
| [SQLite + Redis](../docker-compose.yml) | 无。可选 `HUB_CONFIG_KEY` | 指定 `MPH_DB_TYPE=sqlite`、`SPRING_DATA_REDIS_HOST=redis`，挂载 `./data:/data` |
| [MySQL + Redis](../docker-compose.mysql.yml) | 首次启动前在 `.env` 设置非空 `MYSQL_PASSWORD`。可选 `HUB_CONFIG_KEY` | 同一个密码分别传给 MySQL 和应用。应用根据 JDBC 地址选用 MySQL |
| [已有外部服务](../docker-compose.external.yml) | 在 `app.environment` 填 Redis 地址及凭据、MySQL 连接信息。可选 `HUB_CONFIG_KEY` | 仅启动应用。删除三行 `SPRING_DATASOURCE_*` 后使用 SQLite，仍需要 Redis |
| 本机开发 | Redis 可用时，通常只需指定可写的 `MPH_SQLITE_PATH` | 在 `backend/` 下运行 `MPH_SQLITE_PATH=./data/dev.db ./mvnw spring-boot:run` |

### 变量写在哪里

- **Compose** 会用 `.env` 给模板中的占位符赋值。三个模板都引用了 `HUB_CONFIG_KEY`，两个 MySQL 模板还引用了 `HUB_LEGACY_KEY`，只有自带 MySQL 的模板引用了 `MYSQL_PASSWORD`。其余变量要在 `services.app.environment` 里显式传入。模板中写死的值不会随同名 `.env` 变量改变。
- **直接运行**时，把变量传给启动 Java 或 Maven 的进程。修改后重启应用。使用 Compose 时，用原来的 Compose 文件重新执行 `up -d` 更新容器。
- **变量拼写**按本项目的 Spring Boot 配置列出。属性名中的点换成下划线，去掉连字符，再转成大写。例如 `passkey.rp-id` 对应 `PASSKEY_RPID`。代码直接读取的 `HUB_CONFIG_KEY`、`MPH_CONFIG_KEY_FILE`、`HUB_LEGACY_KEY` 保留原名。

例如，想用 `.env` 控制启动时是否连接打印机，可将下面的 `BAMBU_MQTT_INITALL` 一行加到现有的 `services.app.environment` 下，保留其他配置。

```yaml
services:
  app:
    environment:
      BAMBU_MQTT_INITALL: "${BAMBU_MQTT_INITALL:-false}"
```

下表默认值来自[应用配置](../backend/src/main/resources/application.yml)和 Java 代码。镜像、Compose 或数据库另有覆盖时单独标明。本文覆盖项目自定义配置及常用框架参数。请勿提交或分享 `.env`、密钥或完整展开的 Compose 配置，详见[隐私说明](../PRIVACY.md)。

## 数据库与密钥

| 变量 | 默认值 | 何时设置 |
| --- | --- | --- |
| `MPH_DB_TYPE` | 自动选择 | 可填 `sqlite` 或 `mysql`。无 JDBC 地址时默认 SQLite，MySQL 地址可自动识别 |
| `MPH_SQLITE_PATH` | `/data/mars-printer-hub.db` | SQLite 文件路径，相对路径按进程工作目录解析。父目录须可写，使用本机磁盘 |
| `SPRING_DATASOURCE_URL` | MySQL 模式下为 `jdbc:mysql://localhost:3306/mars_printer_hub` | MySQL 地址或库名不同时设置。SQLite 模式请移除此项，使用 `MPH_SQLITE_PATH` |
| `SPRING_DATASOURCE_USERNAME` | MySQL 为 `printer_hub` | 按 MySQL 账号设置。SQLite 模式下用户名和密码均被置空 |
| `SPRING_DATASOURCE_PASSWORD` | 无预设密码 | 按 MySQL 账号设置。自带 MySQL 的模板从 `MYSQL_PASSWORD` 传入 |
| `HUB_CONFIG_KEY` | 未设置时读取或生成密钥文件 | 可直接提供 64 个十六进制字符。新部署可用 `openssl rand -hex 32` 生成，非空时优先使用此值 |
| `HUB_LEGACY_KEY` | 无 | 仅在[从 v4.0.4 升级](../README.md#从-v404-升级)时用于转换旧版 Home Assistant 令牌。MySQL 模板可从 `.env` 读取旧版 16 字节原始密钥，接管后移除。留空时升级后重新填写令牌 |
| `MPH_CONFIG_KEY_FILE` | `local` 环境为工作目录下的 `./data/hub-config.key`，其他环境为 SQLite 文件同目录的 `hub-config.key`（容器默认 `/data/hub-config.key`） | 未提供 `HUB_CONFIG_KEY` 时可指定密钥文件。MySQL 模式也需要持久化密钥 |

**选择规则**见 [DatabaseEnvironmentPostProcessor](../backend/src/main/java/cn/mars/marsprinterhub/config/database/DatabaseEnvironmentPostProcessor.java)。显式选择 SQLite 并传入非空 JDBC 地址会导致启动失败。未指定类型时，`jdbc:mysql:` 和 `jdbc:mariadb:` 前缀都走 MySQL 分支。项目打包的是 MySQL 驱动，部署示例和测试使用 MySQL 8。切换类型或文件路径不会迁移原有数据。

**密钥优先级**见 [CryptoUtils](../backend/src/main/java/cn/mars/marsprinterhub/utils/CryptoUtils.java)。两种数据库都按 `HUB_CONFIG_KEY` → `MPH_CONFIG_KEY_FILE` → 默认文件的顺序取密钥。`local` 环境的默认密钥位置不随 `MPH_SQLITE_PATH` 改变。文件不存在时首次生成，已有文件内容无效时启动失败。密钥用于加密 Home Assistant 令牌和对象存储配置，恢复数据库时应保留对应密钥。密钥丢失后需要重新填写这两项配置。

**MySQL 容器专用**的 `MYSQL_DATABASE=mars_printer_hub`、`MYSQL_USER=printer_hub`、`MYSQL_RANDOM_ROOT_PASSWORD=yes` 和 `MYSQL_PASSWORD` 用于初始化数据库。只修改已初始化实例的 `.env` 不会重置库内密码。Java 后端读取的是上表的 `SPRING_DATASOURCE_*`。

## Redis

Redis 保存会话、打印任务状态和订单草稿，也用于限流。三个部署模板都需要可用的 Redis。使用外部 Redis 时请开启持久化，避免淘汰业务数据。

| 变量 | 默认值 | 用途 |
| --- | --- | --- |
| `SPRING_DATA_REDIS_HOST` | `127.0.0.1` | 自带 Redis 的模板填 `redis`。外部模板预填 `host.docker.internal`，按容器实际可达的地址调整 |
| `SPRING_DATA_REDIS_PORT` | `6379` | 服务端口 |
| `SPRING_DATA_REDIS_DATABASE` | `1` | Redis 库号 |
| `SPRING_DATA_REDIS_USERNAME` | 未设置 | 使用 Redis ACL 用户时填写 |
| `SPRING_DATA_REDIS_PASSWORD` | 未设置 | Redis 启用密码认证时填写 |
| `SPRING_DATA_REDIS_SSL_ENABLED` | `false` | Redis 服务端要求 TLS 时开启 |
| `SPRING_DATA_REDIS_TIMEOUT` | `10s` | 读超时 |
| `SPRING_DATA_REDIS_CONNECTTIMEOUT` | 未单独设置 | 连接超时。限流使用的 Jedis 未设置时沿用上面的超时 |
| `SPRING_DATA_REDIS_CLIENTNAME` | 未设置 | Redis 客户端名称 |
| `SPRING_DATA_REDIS_LETTUCE_POOL_MAXACTIVE` | `30` | Lettuce 最大活跃连接数 |
| `SPRING_DATA_REDIS_LETTUCE_POOL_MAXWAIT` | `3s` | 连接池耗尽时的最长等待时间 |
| `SPRING_DATA_REDIS_LETTUCE_POOL_MAXIDLE` | `8` | 最大空闲连接数 |
| `SPRING_DATA_REDIS_LETTUCE_POOL_MINIDLE` | `0` | 最小空闲连接数 |

[限流连接池](../backend/src/main/java/cn/mars/marsprinterhub/config/Bucket4jConfig.java)单独创建 Jedis，逐项读取主机、端口、库号和认证等字段。请使用上表的分项配置。只设 `SPRING_DATA_REDIS_URL` 可能导致业务和限流连接到不同实例。Lettuce 池参数只作用于 Lettuce。

## 服务与登录

| 变量 | 默认值 | 用途 |
| --- | --- | --- |
| `SPRING_PROFILES_ACTIVE` | 源码未指定时用 `local`，镜像设为 `prod` | 选择 Spring 配置。源码开发可选 `dev`，会开启启动时 MQTT 初始化 |
| `JAVA_OPTS` | 见下方 | [镜像入口脚本](../docker/entrypoint.sh)传给 JVM 的整组选项。自行执行 `java -jar` 时需自行传入 JVM 参数 |
| `SERVER_ADDRESS` | 未限定网卡 | 后端监听地址。容器内改成回环地址会影响端口映射 |
| `SERVER_PORT` | `8123` | 后端监听端口。只改宿主机端口时调整 Compose 的 `ports`，例如 `"9000:8123"` |
| `APP_CORS_ALLOWEDORIGINS` | 空 | 允许跨域访问 `/api/**` 的额外来源，多个用逗号分隔。同源部署和 Vite 代理通常留空 |
| `SPRING_SERVLET_MULTIPART_MAXFILESIZE` | `100MB` | 单个上传文件上限 |
| `SPRING_SERVLET_MULTIPART_MAXREQUESTSIZE` | `120MB` | 一次上传请求上限，反向代理也需允许相应大小 |
| `PASSKEY_RPID` | `localhost` | Passkey 的 RP ID，填写域名，例如 `print.example.com` |
| `PASSKEY_ORIGINS` | `http://localhost:5173,http://localhost:8123` | 浏览器访问来源，包含协议和必要的端口，多个用逗号分隔，例如 `https://print.example.com` |
| `PASSKEY_RPNAME` | `Mars Printer Hub` | Passkey 展示名称 |
| `PASSKEY_CHALLENGETTLSECONDS` | `300` | 注册或登录请求在 Redis 中保留的秒数 |
| `PASSKEY_TIMEOUTMILLISECONDS` | `60000` | 传给浏览器的 Passkey 操作超时，单位毫秒 |

[Dockerfile](../Dockerfile) 中 `JAVA_OPTS` 的默认值为 `-Xms64m -Xmx512m -XX:+UseG1GC -XX:G1PeriodicGCInterval=60000 -XX:MaxMetaspaceSize=256m -XX:ReservedCodeCacheSize=64m`。覆盖时要保留仍需要的选项。`dev` 的差异来自 [application-dev.yml](../backend/src/main/resources/application-dev.yml)，该文件未打入 `-Pweb` 构建和发布镜像。

**Passkey 的 RP ID 与来源优先使用系统设置中已经保存的值**，未保存时才分别回退到上表。更换域名后可先核对[系统设置](../backend/src/main/java/cn/mars/marsprinterhub/service/SysConfigService.java)。CORS 与 Passkey 的来源列表各自独立。

## 设备连接

| 变量 | 默认值 | 实际作用 |
| --- | --- | --- |
| `BAMBU_INTRANET` | `true`，三个模板均显式开启 | 控制内网部署功能，影响系统设置入口、部分设备操作和通知。设为 `false` 时会跳过[首次管理员初始化](../backend/src/main/java/cn/mars/marsprinterhub/service/impl/UserServiceImpl.java)，新安装请保留 `true`。监听地址由 `SERVER_ADDRESS` 决定 |
| `BAMBU_LANCONNECT` | `true` | 与内网模式同时开启时，优先用打印机 IP 和访问码建立局域网 MQTT 连接，失败后尝试云端 |
| `BAMBU_MQTT_INITALL` | `false`，源码 `dev` 为 `true` | 应用启动完成后，为最近 30 天登录过且拓竹账号信息有效的用户尝试连接打印机 |
| `BAMBU_MQTT_QOS` | `0` | MQTT 订阅和发布使用的 QoS |
| `BAMBU_MQTT_CLIENTIDPREFIX` | `mars-printer-hub` | 生成 MQTT 客户端 ID 的前缀 |

当前[跨域配置](../backend/src/main/java/cn/mars/marsprinterhub/config/WebMvcConfig.java)、[局域网连接](../backend/src/main/java/cn/mars/marsprinterhub/bambu/mqtt/BambuMqttService.java)和[启动初始化](../backend/src/main/java/cn/mars/marsprinterhub/bambu/mqtt/BambuMqttInitializer.java)的属性读取也能识别 `APP_CORS_ALLOWED_ORIGINS`、`BAMBU_LAN_CONNECT`、`BAMBU_MQTT_INIT_ALL`。其他变量请直接复制表中拼写。

**启动连接和定时重连分开控制。** 关闭 `BAMBU_MQTT_INITALL` 后，[定时任务](../backend/src/main/java/cn/mars/marsprinterhub/task/MqttReconnectTask.java)仍会在每小时的 00 分和 30 分检查“系统设置 → 设备配置 → MQTT 自动重连”开关。该开关默认开启。

## 视频

[视频服务](../backend/src/main/java/cn/mars/marsprinterhub/bambu/service/BambuVideoService.java)使用 FFmpeg 拉取视频并生成 HLS 分片。镜像已安装 FFmpeg。

| 变量 | 默认值 | 用途 |
| --- | --- | --- |
| `BAMBU_VIDEO_FFMPEGPATH` | `ffmpeg` | 直播转码的可执行文件名或绝对路径。截图和图片转换仍通过 `PATH` 查找 `ffmpeg` |
| `BAMBU_VIDEO_HLSROOTDIR` | JVM 临时目录下的 `mars-printer-hub/hls` | 分片输出根目录，应用需要写权限 |
| `BAMBU_VIDEO_SEGMENTDURATION` | `1` | 目标分片时长，最少 1 秒 |
| `BAMBU_VIDEO_PLAYLISTSIZE` | `3` | 播放列表保留的分片数，最少 1 个 |
| `BAMBU_VIDEO_USETCPTRANSPORT` | `true` | 使用 TCP 拉取 RTSP |
| `BAMBU_VIDEO_STARTUPPROBETIMEOUT` | `3s` | 启动时检查 FFmpeg 是否提前退出的等待时间 |
| `BAMBU_VIDEO_CLEANUPDELAY` | `2s` | 停止推流后的文件清理延迟 |
| `BAMBU_VIDEO_DELETEEXPIREDSEGMENTS` | `true` | 删除过期分片，建议保持开启以免占满磁盘 |
| `BAMBU_VIDEO_APPENDLIST` | `false` | 追加到已有播放列表 |
| `BAMBU_VIDEO_OMITENDLIST` | `true` | 省略播放列表末尾的结束标记 |
| `BAMBU_VIDEO_ALLOWCACHE` | `false` | 设置 FFmpeg 的 HLS 缓存标志 |
| `BAMBU_VIDEO_GOPSIZE` | `30` | 转码时的关键帧间隔，单位为帧。非正值时不传此参数 |
| `BAMBU_VIDEO_PREFERCOPYCODEC` | `false` | 开启时直接复制视频流，关闭时用 `libx264` 转码 |

直播和打印机截图启动 FFmpeg 时会移除子进程中的 `HTTP_PROXY`、`HTTPS_PROXY`、`ALL_PROXY` 以及对应的小写变量。

## 对象存储

**新安装直接在“系统设置 → 对象存储”配置，无需设置存储环境变量。** 内网部署的管理员可以选择一个服务，默认不启用。保存后，当前实例的头像、订单附件、打印快照和任务封面上传会使用新配置。历史文件和已保存的链接保持不变。

| 存储服务 | 需要填写 | 访问地址 |
| --- | --- | --- |
| 腾讯云 COS | 桶名（含 APPID）、区域、SecretId、SecretKey | 必填，填写含协议的桶访问地址或自定义域名 |
| Cloudflare R2 | 桶名、Access Key ID、Secret Access Key，以及账户 ID 或 S3 服务端点 | 可选。若同时指定账户 ID 和端点，优先使用端点上传 |
| RustFS | 桶名、S3 服务端点、Access Key ID、Secret Access Key，区域默认 `us-east-1` | 可选，可填写包含桶路径的访问地址 |

服务端点用于服务器上传，文件访问地址供浏览器读取。应用会在访问地址后追加文件名。R2 和 RustFS 留空时返回 `/桶名/文件名`，需要配置同源代理。保存时只检查字段并创建客户端，实际访问权限可通过上传一张测试图片确认。

[存储服务](../backend/src/main/java/cn/mars/marsprinterhub/service/ObjectStorageService.java)把整份配置加密写入 `sys_app_config` 的 `object_storage` 记录。接口不返回两项凭据。只改访问地址时两项都留空可保留原凭据。更换服务、桶、区域、端点或账户 ID 后须重新填写。停用后保留配置，重新选择同一服务并保存即可恢复。密钥无法解密时，应用会暂停上传并保留原记录，可先恢复配置密钥后重启。

### 从旧环境变量升级

仅当数据库中没有对象存储记录时，应用启动才会尝试[导入旧配置](../backend/src/main/java/cn/mars/marsprinterhub/config/ObjectStorageConfig.java)。多个服务同时启用时，按 COS → R2 → RustFS 选取第一个启用项。导入成功后建议从部署文件中移除旧凭据。即使页面已停用存储，旧环境变量也不会覆盖数据库中的配置。

| 旧服务 | 启用条件 | 导入的旧变量 |
| --- | --- | --- |
| COS | `COS_CLIENT_ENABLED=true` | `COS_CLIENT_BUCKET`、`COS_CLIENT_REGION`、`COS_CLIENT_HOST`、`COS_CLIENT_SECRETID`、`COS_CLIENT_SECRETKEY` |
| R2 | `R2_CLIENT_ENABLED=true` | `R2_CLIENT_BUCKET`、`R2_CLIENT_ACCOUNTID`、`R2_CLIENT_ENDPOINT`、`R2_CLIENT_PUBLICURL`、`R2_CLIENT_ACCESSKEY`、`R2_CLIENT_SECRETKEY` |
| RustFS | `RUSTFS_CLIENT_ENABLED=true` | `RUSTFS_CLIENT_DEFAULTBUCKET`、`RUSTFS_CLIENT_ENDPOINT`、`RUSTFS_CLIENT_REGION`、`RUSTFS_CLIENT_ACCESSKEY`、`RUSTFS_CLIENT_SECRETKEY` |

旧版没有使用 `RUSTFS_CLIENT_DOMAIN` 生成链接，升级时保留原来的相对路径。如需改用域名，请在页面填写“文件访问地址”。

## 框架参数

下面列出项目已配置的常用框架参数，通常保留默认值。限流规则、接口文档分组和按类设置的日志级别等细项见 [application.yml](../backend/src/main/resources/application.yml)。

| 变量 | 默认值 | 用途 |
| --- | --- | --- |
| `SPRING_APPLICATION_NAME` | `mars-printer-hub` | 应用名 |
| `SPRING_PROFILES_DEFAULT` | `local` | 无活动配置时的默认 profile |
| `SERVER_TOMCAT_THREADS_MAX`、`SERVER_TOMCAT_THREADS_MINSPARE` | `60`、`5` | 最大工作线程数和最小空闲线程数 |
| `SERVER_TOMCAT_ACCEPTCOUNT`、`SERVER_TOMCAT_MAXCONNECTIONS` | `100`、`512` | 等待队列长度和最大连接数 |
| `SPRING_DATASOURCE_HIKARI_MAXIMUMPOOLSIZE` | SQLite 为 `4` | Hikari 连接池上限，MySQL 沿用连接池默认值 |
| `SPRING_DATASOURCE_DRIVERCLASSNAME` | 按库选择 | SQLite 强制使用 `org.sqlite.JDBC`，MySQL 默认 `com.mysql.cj.jdbc.Driver` |
| `SPRING_FLYWAY_ENABLED`、`SPRING_FLYWAY_BASELINEONMIGRATE` | `true`、`false` | 启动迁移和自动建立基线的开关 |
| `SPRING_FLYWAY_TABLE` | `mph_schema_history` | 迁移历史表。接管旧库时保留默认表名，旧表 `flyway_schema_history` 只读。`SPRING_FLYWAY_LOCATIONS` 由项目按数据库类型强制设置 |
| `MYBATISPLUS_CONFIGURATION_LOGIMPL` | `org.apache.ibatis.logging.nologging.NoLoggingImpl` | MyBatis 日志实现 |
| `MYBATISPLUS_CONFIGURATION_MAPUNDERSCORETOCAMELCASE` | `true` | 下划线列名映射到驼峰字段 |
| `MYBATISPLUS_GLOBALCONFIG_DBCONFIG_LOGICDELETEFIELD` | `is_delete` | 逻辑删除字段 |
| `MYBATISPLUS_GLOBALCONFIG_DBCONFIG_LOGICDELETEVALUE`、`MYBATISPLUS_GLOBALCONFIG_DBCONFIG_LOGICNOTDELETEVALUE` | `1`、`0` | 已删除和未删除标记 |
| `MYBATISPLUS_GLOBALCONFIG_ENABLESQLRUNNER` | `true` | 启用 SQL Runner |
| `SATOKEN_TOKENNAME`、`SATOKEN_TOKENSTYLE` | `Authorization`、`uuid` | 登录令牌名称和格式。客户端依赖当前名称 |
| `SATOKEN_TIMEOUT`、`SATOKEN_ACTIVETIMEOUT` | `2592000`、`-1` | 登录有效期 30 天，默认不按闲置时间过期，单位秒 |
| `SATOKEN_ISCONCURRENT`、`SATOKEN_ISSHARE` | `true`、`false` | 允许并发登录，各次登录使用独立令牌 |
| `SATOKEN_ISLOG` | `false` | Sa-Token 操作日志开关 |
| `BUCKET4J_ENABLED`、`BUCKET4J_CACHETOUSE` | `true`、`redis-jedis` | 拓竹登录、短信验证码和开放接口的限流开关及缓存实现 |
| `LOGGING_LEVEL_ROOT` | `INFO` | 根日志级别。[Logback](../backend/src/main/resources/logback-spring.xml) 仍输出控制台和按日滚动的文件 |
| `LOGGING_LEVEL_ORG_SPRINGFRAMEWORK_BOOT`、`LOGGING_LEVEL_ORG_SPRINGFRAMEWORK_CONTEXT` | `WARN` | Spring Boot 和 Spring Context 的包级日志 |
| `LOGGING_LEVEL_COM_QCLOUD_COS` | `ERROR` | COS 客户端包级日志 |
| `MANAGEMENT_ENDPOINTS_WEB_BASEPATH` | `/api/actuator` | Actuator 前缀。应用自身的健康检查为 `/api/health/check` |
| `SPRINGDOC_APIDOCS_PATH`、`SPRINGDOC_SWAGGERUI_PATH` | `/api/v3/api-docs`、`/api/swagger-ui.html` | 接口文档和 Swagger UI 路径。客户端生成器访问默认分组 `/api/v3/api-docs/default` |
| `SPRINGDOC_SWAGGERUI_TAGSSORTER`、`SPRINGDOC_SWAGGERUI_OPERATIONSSORTER` | 均为 `alpha` | Swagger UI 标签和操作排序 |
| `KNIFE4J_ENABLE`、`KNIFE4J_SETTING_LANGUAGE` | `true`、`zh_cn` | Knife4j 开关与语言 |

## 未接入的配置

以下 **24 项**在配置类中有字段，Spring 能绑定这些值，但当前业务实现没有使用它们。表内是字段默认值。部署时可以跳过本节。

| 配置来源 | 变量 | 声明的默认值，按左侧顺序 |
| --- | --- | --- |
| [拓竹云](../backend/src/main/java/cn/mars/marsprinterhub/bambu/config/BambuCloudConfig.java) | `BAMBU_CLOUD_ENABLED`、`BAMBU_CLOUD_BASEURL` | `true`、`https://api.bambulab.cn` |
| 拓竹云 | `BAMBU_CLOUD_REQUESTTIMEOUT`、`BAMBU_CLOUD_CONNECTTIMEOUT` | `10000`、`5000` 毫秒 |
| 拓竹云 | `BAMBU_CLOUD_MAXRETRIES`、`BAMBU_CLOUD_RETRYINTERVAL` | `3` 次、`1000` 毫秒 |
| 拓竹云 | `BAMBU_CLOUD_SSLENABLED`、`BAMBU_CLOUD_USERAGENT` | `true`、配置文件中的 `Mozilla/5.0 …` |
| 拓竹云 | `BAMBU_CLOUD_CACHE_ENABLED`、`BAMBU_CLOUD_CACHE_DEVICELISTTTL`、`BAMBU_CLOUD_CACHE_AUTHTOKENTTL` | `true`、`300` 秒、`3600` 秒 |
| [MQTT](../backend/src/main/java/cn/mars/marsprinterhub/bambu/config/BambuMqttConfig.java) | `BAMBU_MQTT_CLOUDHOST`、`BAMBU_MQTT_PORT` | `cn.mqtt.bambulab.com`、`8883` |
| MQTT | `BAMBU_MQTT_CONNECTIONTIMEOUT`、`BAMBU_MQTT_KEEPALIVEINTERVAL`、`BAMBU_MQTT_LOCALCONNECTIONTIMEOUT` | `30`、`60`、`10` 秒 |
| MQTT | `BAMBU_MQTT_AUTOMATICRECONNECT`、`BAMBU_MQTT_MAXRECONNECTATTEMPTS`、`BAMBU_MQTT_RECONNECTINTERVAL` | `true`、`5` 次、`5000` 毫秒 |
| MQTT | `BAMBU_MQTT_CLEANSESSION`、`BAMBU_MQTT_PREFERLOCALCONNECTION`、`BAMBU_MQTT_SSLENABLED` | 均为 `true` |
| MQTT | `BAMBU_MQTT_SUBSCRIBETOPICPATTERN`、`BAMBU_MQTT_PUBLISHTOPICPATTERN` | `device/%s/report`、`device/%s/request` |

拓竹云 API 和 MQTT 主机按[用户区域](../backend/src/main/java/cn/mars/marsprinterhub/bambu/config/BambuRegionConfig.java)选择。连接端口、超时和主题由 [BambuMqttConnectionInfo](../backend/src/main/java/cn/mars/marsprinterhub/bambu/mqtt/BambuMqttConnectionInfo.java) 指定。实际的局域网优先和重连控制见[设备连接](#设备连接)。

Home Assistant 地址及令牌、称重实体、公网访问地址、开放注册、远程配置地址、设备开关和通知渠道由应用保存到数据库，可在系统设置中管理。

## 测试

| 变量 | 默认值 | 作用范围 |
| --- | --- | --- |
| `MPH_DB_TYPE` | `sqlite` | 整应用测试直接读取该变量来选择 SQLite 或 MySQL。测试使用临时数据 |
| `MPH_REQUIRE_DOCKER` | 未设置 | 仅用于测试。设为 `true` 时启用 Docker 可用性检查，避免容器测试因环境缺失而被静默跳过 |

两组测试命令见 [CI 工作流](../.github/workflows/ci.yml)。前端构建、镜像发布和 CI 平台凭据不属于后端运行配置。
