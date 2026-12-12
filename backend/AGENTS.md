# AGENTS.md

## Project Overview

Mars Printer Hub is a Spring Boot backend for managing Bambu Lab 3D printers — providing device monitoring via MQTT, filament/spool tracking, print job management, real-time status push (SSE), and multi-channel notifications (Bark/Telegram/Feishu).

## Tech Stack

- **Language:** Java 21
- **Framework:** Spring Boot 3.4.6
- **Build:** Maven (use `./mvnw`)
- **Database:** SQLite (default) or MySQL 8.0+, selected by `MPH_DB_TYPE`, with Flyway migrations
- **ORM:** MyBatis-Plus 3.5.12
- **Cache:** Redis (session/state) + Caffeine (in-memory device status)
- **Auth:** Sa-Token 1.44.0 + WebAuthn/Passkey (Yubico)
- **Real-time:** MQTT (Eclipse Paho) for device comms, SSE for frontend push
- **API Docs:** Knife4j (OpenAPI 3)
- **Object Storage:** Tencent COS / Cloudflare R2 / RustFS (S3-compatible), configured in system settings
- **Deploy:** Docker (Java 21 runtime + FFmpeg)

## Build & Run Commands

```bash
# Build
./mvnw clean package -DskipTests

# Run (local profile, default)
./mvnw spring-boot:run

# Run with specific profile
./mvnw spring-boot:run -Dspring-boot.run.profiles=dev

# Build the full image from the repository root
cd ..
docker build -t mars-printer-hub:local .
```

**Tests:** JUnit 5 unit tests live under `src/test/` (MVC slice tests use Spring, no external DB or Redis needed). Run them with:

```bash
./mvnw test
```

Persistence tests (`persistence/`) run the same cases on SQLite and on Testcontainers MySQL. `ApplicationSmokeTest` starts the whole application on the database named by `MPH_DB_TYPE` with a Testcontainers Redis. JUnit tags select the CI matrix: `mysql` (MySQL-only tests), `app` (whole-application test) and `docker` (`DockerRequiredTest`, enabled by `MPH_REQUIRE_DOCKER=true` so CI fails instead of silently skipping container tests). CI runs `MPH_DB_TYPE=sqlite ./mvnw verify -DexcludedGroups=mysql` and `MPH_DB_TYPE=mysql ./mvnw verify -Dgroups=mysql,app,docker`; the schema equivalence test must keep running there. `config/flyway/MysqlInitSchemaTest` migrates MySQL (Testcontainers) and SQLite and compares their schemas; `SqliteInitSchemaTest` checks SQLite initial data without Docker. All MySQL tests are skipped when Docker is unavailable. The other tests cover MQTT payload parsing and merging, AMS slot presence/auto-unbind replay, and cloud task slot mapping. `src/test/resources/bambu/` holds anonymized H3C/P3C payloads from ha-bambulab (MIT).

## Architecture

Base package: `cn.mars.marsprinterhub`

| Package | Role |
|---------|------|
| `controller/` | REST API endpoints |
| `service/` + `service/impl/` | Business logic interfaces and implementations |
| `service/cache/` | Device status caching (Caffeine) |
| `mapper/` | MyBatis-Plus data access (+ XML mappers in `resources/mapper/`) |
| `model/entity/` | Database entity classes |
| `model/dto/` | Request/response DTOs (organized by domain: printer, order, spool, ams, user, etc.) |
| `model/vo/` | View objects |
| `model/enums/` | Enum definitions |
| `config/` | Spring configuration (Redis, MyBatis, Sa-Token, CORS, Flyway, thread pools, Passkey, storage) |
| `bambu/` | Bambu Lab cloud integration (client, MQTT, service, config, DTOs) |
| `websocket/` | WebSocket layer (dto, message, manager, service) |
| `sse/` | Server-Sent Events layer (dto, message, manager, service) |
| `notification/` | Multi-channel notification (impl for each channel, templates) |
| `homeassistant/` | Home Assistant integration (client, model) |
| `processor/` | Event processors |
| `task/` | Scheduled tasks |
| `manager/` | Business managers (cross-service coordination) |
| `openapi/` | Open API endpoints (external integrations) |
| `common/` | Shared utilities and base classes |
| `constant/` | Constants |
| `utils/` | Utility classes |

## Key Design Decisions & Conventions

- **Layered architecture:** Controller -> Service -> Mapper. Use `manager/` for cross-service orchestration.
- **Lombok everywhere:** All entities/DTOs use Lombok annotations (`@Data`, `@Builder`, etc.).
- **Database selection:** `config/database/DatabaseEnvironmentPostProcessor` fills the datasource and Flyway location from `MPH_DB_TYPE` (inferred as MySQL from a `jdbc:mysql:`/`jdbc:mariadb:` `SPRING_DATASOURCE_URL`) and `MPH_SQLITE_PATH`. Dialect-specific SQL lives in mapper XML with `databaseId="mysql"` / `databaseId="sqlite"`; never use database-specific functions in Wrappers or `.apply()`. Keep network calls (Bambu cloud, HTTP) out of transactions: an SQLite write transaction locks the whole database. `create_time`/`update_time` are filled by `AuditTimeMetaObjectHandler` (`@TableField(fill = ...)`). `SysDatabaseController` lets admins download an SQLite snapshot made with `VACUUM INTO` (`DatabaseBackupService`); MySQL deployments use database tools. `CryptoUtils` takes `HUB_CONFIG_KEY` or generates `hub-config.key` next to the SQLite file (`MPH_CONFIG_KEY_FILE` overrides); startup refusals use `SchemaStartupException` so `SchemaStartupFailureAnalyzer` prints the Chinese reason and action.
- **Flyway migrations:** Each dialect has its own folder, `src/main/resources/db/migration/mysql/` and `db/migration/sqlite/`, with matching versions. Until the first public launch the project is treated as new: change the schema by editing both `V1__init.sql` files directly (no V2), and recreate development databases afterwards because Flyway's checksum changes. There is no upgrade path from the old split v4.0.x deployment; migrating those users will be designed separately before launch. `MysqlInitSchemaTest` checks the SQLite schema against the MySQL one with the type mapping documented in `sqlite/V1__init.sql`. History lives in `mph_schema_history`; Spring Boot's default Flyway strategy runs `migrate()`, never `repair()`.
- **Object storage strategy:** `ObjectStorageService` saves one encrypted configuration in `sys_app_config` and switches the active client on save. Legacy environment settings are imported only if no row exists (COS > R2 > RustFS).
- **MQTT connection strategy:** Prefers local network connection to printers; falls back to Bambu cloud MQTT.
- **Auth exclusions:** See SaTokenConfig for public routes. Open API routes use a separate API key check except /api/open/ping. SSE validates the login in its controller.
- **Long serialization:** Jackson is configured to serialize `Long` as `String` to avoid JavaScript precision loss.
- **SSE for frontend updates:** Device state changes are pushed via SSE; the frontend re-fetches full details on notification.
- **Async thread pool:** Core 2, max 4, queue 100 — defined in `TaskExecutorConfig`.
- **Profiles:** `local` (default), `dev`, `prod`. Pass secrets at runtime. See the root README.
- **Port:** 8123, root context with controller prefix `/api`.
- **API docs URL:** `http://localhost:8123/api/swagger-ui.html`
- **Adding notifications:** Extend `AbstractNotifier`, implement `doSend`, register in config.
