# Mars Printer Hub 后端

使用 Java 21、Spring Boot、MyBatis-Plus、Flyway、MySQL 和 Redis。开发模式监听 8123。业务控制器统一由 `WebMvcConfig` 添加 `/api` 前缀。

- `./mvnw test` 运行后端和 MVC 测试，无需外部数据库。
- `./mvnw spring-boot:run` 启动开发服务，先配置数据库和运行时密钥。
- 前端构建完成后运行 `./mvnw -Pweb clean verify` 将前端产物放入 JAR 的 `static/`。
- 健康检查为 `/api/health/check`，OpenAPI 为 `/api/v3/api-docs/default`，Swagger UI 为 `/api/swagger-ui.html`。

详见[根目录说明](../README.md)和[隐私说明](../PRIVACY.md)。
