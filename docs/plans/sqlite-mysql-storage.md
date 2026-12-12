# 实施计划：数据库可选 SQLite / MySQL，并合并 Flyway 迁移

> 2026-12-12 更新：上线前按新项目处理，老库接管机制（阶段一中的接管逻辑、结构清单和 V34 快照）已移除，v4.0.x 用户迁移将在上线前另行设计。下文保留原计划记录。

本文档供新的开发会话直接执行。开工前先读仓库根目录和 `backend/` 下的 `AGENTS.md`，以及 `PRIVACY.md`。

## 1. 背景与已确定的决策

| 决策 | 内容 |
|---|---|
| 数据库 | 用户自选 **SQLite（默认）** 或 **MySQL** |
| Redis | **保留为必需依赖**，不做替换或抽象，现有 `RedisUtils` 调用保持不变 |
| 部署形态 | 单镜像、单实例。默认 compose 为 app + redis；完整版为 app + mysql + redis |
| Flyway | 现有 V1~V35 合并为每种数据库一个 `V1__init.sql`，老 MySQL 库通过接管逻辑平滑升级 |
| 首个统一版本 | v4.1.0 |

应用始终单实例运行。每个实例都会连接打印机 MQTT，多实例会重复处理事件，所以不需要考虑多实例。

## 2. 已确认的现状

- 迁移脚本位于 `backend/src/main/resources/db/migration/`，共 V1~V35。
- 已发布的最后版本 v4.0.4 停在 **V34**。`V35__use_local_config_defaults.sql` 是合并仓库时新增的，从未发布。
- 新仓库中的 `V1__initial_setup.sql`（只改了空白字符）和 `V11__init_remote_config_urls.sql`（去掉了私有地址）与发布版内容不同，老库的校验和对不上。
- `backend/src/main/java/cn/mars/marsprinterhub/config/FlywayConfig.java` 每次启动都会先执行 `flyway.repair()` 再执行 `migrate()`。`repair()` 会删除失败迁移记录，并把本地缺失的迁移标记为已删除，会掩盖问题。**本计划要删除这个做法。**
- 含数据修改的迁移：V8、V9、V10、V11、V29、V33、V35。
- MySQL 专用 SQL：
  - `mapper/AmsMapper.java:18`、`mapper/AmsSlotsMapper.java:23` 使用 `ON DUPLICATE KEY UPDATE id = id`
  - `resources/mapper/SpoolUsedSnapshotsMapper.xml:8` 使用 `INSERT IGNORE`
  - `config/MyBatisPlusConfig.java:23` 分页写死 `DbType.MYSQL`
- 迁移中有 `ON UPDATE CURRENT_TIMESTAMP`、11 处 JSON 列、4 处 `tinyint(1)`、23 处 `AFTER`，以及多处 `DECIMAL`（金额、重量、电费、折旧）。
- 项目里还没有 `MetaObjectHandler`，`update_time` 依赖 MySQL 的 `ON UPDATE`。
- `service/impl/SpoolServiceImpl.java` 第 240、243、633 行的 `.apply()` 中有重量的数值比较，SQLite 中这些列必须是数值类型，不能是 TEXT。
- `processor/AutoSpoolProcessor.java` 第 78 行附近在数据库事务内调用拓竹云接口。
- Flyway 10.20.1 的 `flyway-core` 自带 SQLite 支持，无需额外模块。
- `application.yml` 中的 `spring.session.store-type: redis` 是遗留配置，依赖中没有 Spring Session，可以删除。
- `backend/AGENTS.md` 写的是 "MySQL 8.0+"，完成后需要更新。

## 3. 全局约束

- 不连接真实数据库、真实 Redis 或真实打印机。验证用临时容器或 Testcontainers。
- 不把凭据、私有域名、内网地址、日志或真实设备数据写进仓库、测试数据或截图，测试数据使用合成数据。
- 不推送远程仓库，不发布镜像。每个阶段完成后在本地提交一次，提交前跑完该阶段的验收。
- 保持现有 `/api` 前缀、接口路径和 Redis key 格式不变。
- 每个阶段都要保证 MySQL + Redis 模式的行为与改动前一致。

## 4. 阶段一：Flyway 合并与老库接管（1–2 天）

只涉及 MySQL，不引入 SQLite。

### 任务

1. **生成 MySQL 初始化脚本**
   - 用临时 MySQL 8 容器依次执行现有 V1~V35，然后 `mysqldump --no-data --skip-comments` 导出结构。
   - 整理为 `db/migration/mysql/V1__init.sql`：保留表、列、类型、默认值、注释、索引和字符集，去掉 `AFTER` 这类只在 ALTER 时有意义的写法。
   - 只补充新装库需要的初始数据，以执行完 V35 后的最终状态为准，例如通知渠道配置、本地耗材配置地址。不包含已清理的授权和 VIP 数据。
   - 删除旧的 V1~V35 脚本。
2. **新的迁移记录表**
   - `spring.flyway.table=mph_schema_history`
   - `spring.flyway.locations=classpath:db/migration/mysql`（阶段二再按数据库类型切换）
   - 旧表 `flyway_schema_history` 只读取，不修改、不删除。
3. **接管逻辑**：用新的 `FlywayMigrationStrategy` 替换 `FlywayConfig` 中的 `repair()`。

   ```text
   已有 mph_schema_history            → migrate()
   只有 flyway_schema_history
     ├─ 有 success = 0 的记录          → 拒绝启动
     ├─ 成功的最高版本 < 34            → 拒绝启动，提示先用 v4.0.4 镜像启动一次完成升级
     ├─ 成功的最高版本 = 34            → 执行原 V35 的数据修正（必须可重复执行）
     ├─ 成功的最高版本 = 35            → 跳过数据修正
     ├─ 校验真实表结构与预期是否一致    → 不一致时拒绝启动，并在日志中列出差异
     ├─ 在新表写入基线 V1，说明写"从 4.0.x V34/V35 接管"
     └─ migrate()
   两张表都没有，库为空                → migrate()，执行 V1__init
   两张表都没有，库不为空              → 拒绝启动，避免把来历不明的库当成新库
   ```

   - "预期结构"可以从 `information_schema` 中比对表名、列名、列类型、可空性和唯一索引。预期清单放在代码或资源文件中，由 V1__init 生成。
   - 拒绝启动时给出中文提示和处理办法。
4. **测试**
   - `src/test/resources/legacy/mysql-v34-schema.sql`：旧链路执行到 V34 后的结构快照，加上一份伪造的旧迁移记录。只放快照，不放旧脚本。
   - 结构一致性测试：新装执行 V1__init 后的结构，必须与旧链路执行到 V35 的结构一致。
   - 接管测试，覆盖以下场景：
     - V34 接管成功，数据修正已执行
     - V35 接管成功
     - V20 被拒绝
     - 有失败记录被拒绝
     - 库非空但没有迁移记录被拒绝
     - 已接管的库再次启动保持幂等
   - 引入 Testcontainers（MySQL）。如果本机没有 Docker，测试应跳过，不能报错。
5. 更新 README 的升级说明。

### 验收

- `./mvnw test` 全部通过，包括新增的 Testcontainers 测试。
- 空库启动后只执行一个迁移，管理员初始化和登录正常。
- 用 V34 快照模拟老库，启动后数据和结构不变，新表中有基线记录，旧表未被修改。
- 代码中不再调用 `flyway.repair()`。

## 5. 阶段二：支持 SQLite（3–4 天）

### 任务

1. **配置开关**
   - 新增环境变量 `MPH_DB_TYPE=sqlite|mysql`，默认 `sqlite`。
   - 用 `EnvironmentPostProcessor` 在启动前补齐数据源驱动、URL、连接池参数和 Flyway 目录。需要在 `META-INF/spring/` 或 `spring.factories` 中注册。
   - **自动推断**：没有设置 `MPH_DB_TYPE`，但 `SPRING_DATASOURCE_URL` 以 `jdbc:mysql:` 或 `jdbc:mariadb:` 开头时，判定为 MySQL。老用户沿用旧配置升级时，不能被切换到空的 SQLite 库。
   - SQLite 文件路径默认 `/data/mars-printer-hub.db`，可通过 `MPH_SQLITE_PATH` 覆盖。启动时自动创建父目录。
   - 启动日志输出一行：`存储：SQLite (路径)` 或 `存储：MySQL (主机/库名，不含密码)`。
2. **SQLite 连接**
   - 依赖 `org.xerial:sqlite-jdbc`。
   - URL 参数：`journal_mode=WAL&busy_timeout=5000&foreign_keys=on&synchronous=FULL&transaction_mode=IMMEDIATE&date_class=TEXT&date_string_format=yyyy-MM-dd HH:mm:ss.SSS`。以上参数需在 PoC 中确认 xerial 实际支持的名称。
   - Hikari 最大连接数约为 4。
   - 接管逻辑只对 MySQL 生效。SQLite 是新库，直接执行 `migrate()`。
3. **SQLite 初始化脚本** `db/migration/sqlite/V1__init.sql`
   - 结构与 MySQL 版本等价。JSON 改为 TEXT，`tinyint(1)` 改为 INTEGER，自增主键用 `INTEGER PRIMARY KEY AUTOINCREMENT`，索引单独 `CREATE INDEX`。
   - DECIMAL 列声明为 NUMERIC，保证 SQL 中的数值比较正确。
   - 初始数据与 MySQL 版本一致。
   - **以后每次新增迁移，两个目录各写一份，版本号保持一致。**
4. **SQL 分方言**
   - 注册 `VendorDatabaseIdProvider`，映射 `MySQL→mysql`、`MariaDB→mysql`、`SQLite→sqlite`。
   - 3 处 MySQL 专用 SQL 拆成两个版本。SQLite 使用 `INSERT OR IGNORE`。注解 SQL 可以改用 `<script>` 加 `_databaseId` 判断，或移到 XML 中。
   - 分页方言根据当前数据库选择 `DbType.MYSQL` 或 `DbType.SQLITE`。
5. **字段兼容**
   - 新增 `MetaObjectHandler`，在插入和更新时填写 `create_time`、`update_time`，两种数据库共用。确认实体上的 `@TableField(fill = ...)` 配置正确。
   - 只在 SQLite 模式下注册 `BigDecimal` 类型处理器：读取 REAL 时用 `BigDecimal.valueOf(double)` 并按列精度四舍五入，避免出现 `12.339999`。
   - 检查布尔、时间和 JSON 字段在 SQLite 中的读写，尤其是 `LocalDateTime` 和 `Date` 在 Wrapper 中的范围查询。
6. **缩短事务**：`AutoSpoolProcessor` 先调用拓竹云接口并完成计算，再开启事务写库。其他在事务中做网络调用的地方也一起检查。
7. **MySQL 驱动**
   - 评估是否用 MariaDB Connector/J 替换 `mysql-connector-j`，原因是许可证兼容性。
   - MariaDB 驱动默认只接受 `jdbc:mariadb:`，需要开启 `permitMysqlScheme` 或在推断阶段转换 URL。
   - 如果替换，阶段一的测试必须在新驱动下全部通过。
8. 删除 `spring.session.store-type: redis`。

### 验收

- SQLite 模式下，在一个干净的 `/data` 目录启动，可以完成以下全部流程：初始化管理员、登录退出、添加耗材、创建订单、API Key、SSE、分页列表、统计页。
- MySQL 模式下，阶段一的全部测试依然通过。
- 两种数据库各自迁移后，结构一致性测试通过：比对表、列、可空性和唯一索引，类型按映射规则比对。
- 金额和重量在 SQLite 中写入后读出，与写入值完全一致。
- 并发写入 PoC：模拟 5 台打印机同时完成任务并写入耗材记录和快照，没有 `SQLITE_BUSY` 错误，数据完整。

## 6. 阶段三：CI 双数据库测试（1 天）

- 检查 `.github/workflows/release.yml` 和 `Dockerfile` 目前是否会运行后端测试。如果不会，新增 `ci.yml`，在 push 和 PR 时运行。
- 后端测试按矩阵各跑一遍：`MPH_DB_TYPE=sqlite` 和 `MPH_DB_TYPE=mysql`（Testcontainers）。两组都需要 Redis，可以用 Testcontainers 的 Redis 或 service container。
- 结构一致性测试和老库接管测试必须在 CI 中运行。
- 在根目录 `AGENTS.md` 和 `backend/AGENTS.md` 中补充以下规则：
  - 新迁移必须在 `mysql/` 和 `sqlite/` 中各写一份，版本号一致
  - Wrapper 和 `.apply()` 中不得使用某一种数据库专用的函数
  - 方言差异统一通过 `databaseId` 处理

## 7. 阶段四：部署与文档（1–2 天）

- `docker-compose.yml`：app + redis，SQLite 数据挂载 `./data:/data`。Redis 保持 `--appendonly yes`，挂载数据卷，**不配置 `maxmemory` 和淘汰策略**，因为 Redis 中保存着会话、进行中的打印任务和订单草稿。
- `docker-compose.full.yml`：app + mysql + redis，即现在的 compose 文件。
- `scripts/init-env.sh` 和 `.env.example` 按两种模式分别生成所需变量。SQLite 模式不需要数据库密码。
- README 需要包含：
  - 两种部署方式
  - 如何选择数据库
  - 老用户从 v4.0.x 升级的步骤，包括必须先停在 V34
  - SQLite 数据库文件必须放在本机磁盘，不要放在 SMB/NFS 网络共享上
- SQLite 备份：系统设置中提供"下载数据库备份"，用 SQLite 在线备份生成一致性快照（例如 `VACUUM INTO`），不能直接复制正在使用的数据库文件。
- 可选，放到后续版本：与数据库无关的导出导入（每张表一个 JSON 文件），用于 SQLite 和 MySQL 互相迁移。

### 验收

- 在一个空目录中按 README 操作，`docker compose up -d` 两种方式都能启动并完成初始化。
- `docker build -t mars-printer-hub:local .` 构建成功，镜像中同时包含两种数据库驱动。
- 提交前按 `PRIVACY.md` 检查，新增文件中不含凭据、私有地址或真实设备数据。

## 8. 不在本次范围内

- Redis 可选化或替换为 Caffeine。
- 多实例部署。
- 自动从 MySQL 迁移数据到 SQLite（只提供后续的导出导入方案）。
- 项目许可证选择。
