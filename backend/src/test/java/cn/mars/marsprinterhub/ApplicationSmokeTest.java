package cn.mars.marsprinterhub;

import cn.mars.marsprinterhub.config.database.DatabaseType;
import jakarta.annotation.Resource;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;
import org.springframework.boot.test.context.SpringBootTest;
import org.springframework.boot.test.web.client.TestRestTemplate;
import org.springframework.core.ParameterizedTypeReference;
import org.springframework.core.env.Environment;
import org.springframework.http.HttpEntity;
import org.springframework.http.HttpHeaders;
import org.springframework.http.HttpMethod;
import org.springframework.http.MediaType;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.test.context.DynamicPropertyRegistry;
import org.springframework.test.context.DynamicPropertySource;
import org.testcontainers.containers.GenericContainer;
import org.testcontainers.containers.MySQLContainer;
import org.testcontainers.junit.jupiter.Testcontainers;

import java.security.SecureRandom;
import java.util.HexFormat;
import java.util.List;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * 完整启动应用，按环境变量 {@code MPH_DB_TYPE}（默认 sqlite）选择数据库，Redis 使用临时容器。
 * CI 中按数据库矩阵各运行一次；本机没有 Docker 时跳过。不连接打印机或拓竹云，数据均为合成数据。
 */
@Tag("app")
@Testcontainers(disabledWithoutDocker = true)
@SpringBootTest(webEnvironment = SpringBootTest.WebEnvironment.RANDOM_PORT, properties = {
        "mph.sqlite.path=target/test-sqlite/${random.uuid}/app.db",
        "bambu.mqtt.init-all=false"
})
class ApplicationSmokeTest {

    private static final DatabaseType DB_TYPE = DatabaseType.parse(
            System.getenv().getOrDefault("MPH_DB_TYPE", DatabaseType.SQLITE.id()));
    private static final GenericContainer<?> REDIS = new GenericContainer<>("redis:7-alpine").withExposedPorts(6379);
    private static final MySQLContainer<?> MYSQL = new MySQLContainer<>("mysql:8.0");

    @Resource
    TestRestTemplate rest;
    @Resource
    JdbcTemplate jdbc;
    @Resource
    Environment environment;

    @DynamicPropertySource
    static void services(DynamicPropertyRegistry registry) {
        REDIS.start();
        registry.add("spring.data.redis.host", REDIS::getHost);
        registry.add("spring.data.redis.port", () -> REDIS.getMappedPort(6379));
        byte[] key = new byte[32];
        new SecureRandom().nextBytes(key);
        registry.add("HUB_CONFIG_KEY", () -> HexFormat.of().formatHex(key));
        if (DB_TYPE == DatabaseType.MYSQL) {
            MYSQL.start();
            registry.add("spring.datasource.url", () -> MYSQL.getJdbcUrl() + "?useSSL=false&allowPublicKeyRetrieval=true");
            registry.add("spring.datasource.username", MYSQL::getUsername);
            registry.add("spring.datasource.password", MYSQL::getPassword);
        }
    }

    @Test
    void startsOnSelectedDatabaseAndServesCoreFlows() {
        assertThat(environment.getProperty(DatabaseType.PROPERTY)).isEqualTo(DB_TYPE.id());
        assertThat(jdbc.queryForList("SELECT script FROM mph_schema_history", String.class))
                .containsExactly("V1__init.sql");
        assertThat(rest.getForObject("/api/health/check", String.class)).contains("ok");

        assertThat(call(HttpMethod.GET, "/api/user/system-initialized", null, null).get("data")).isEqualTo(false);
        Map<String, Object> admin = Map.of("username", "admin01", "password", "Synthetic#123");
        assertThat(call(HttpMethod.POST, "/api/user/setup-admin", admin, null).get("code")).isEqualTo(0);
        String token = (String) call(HttpMethod.POST, "/api/user/login", admin, null).get("data");
        assertThat(token).isNotBlank();
        assertThat(data(call(HttpMethod.GET, "/api/user/current", null, token)).get("role")).isEqualTo("admin");

        Map<String, Object> spool = Map.of("name", "PLA Basic", "materialType", "PLA", "netWeight", 1000,
                "spoolWeight", 200, "usedWeight", 123.45, "price", 59.9, "num", 2);
        assertThat(call(HttpMethod.POST, "/api/spool/add", spool, token).get("code")).isEqualTo(0);
        Map<String, Object> page = data(call(HttpMethod.GET,
                "/api/spool/list/page?current=1&size=1&status=3&sortField=remainingWeight&sortOrder=asc", null, token));
        assertThat(((Number) page.get("total")).intValue()).isEqualTo(2);
        @SuppressWarnings("unchecked")
        List<Map<String, Object>> records = (List<Map<String, Object>>) page.get("records");
        assertThat(records).singleElement().satisfies(r ->
                assertThat(((Number) r.get("usedWeight")).doubleValue()).isEqualTo(123.45));

        Map<String, Object> order = Map.of("orderName", "Synthetic order", "customerName", "Customer A",
                "totalIncome", 99.9, "laborCost", 0.1);
        Object orderId = data(call(HttpMethod.POST, "/api/order/add", order, token)).get("id");
        assertThat(((Number) data(call(HttpMethod.GET, "/api/order/" + orderId, null, token)).get("totalIncome"))
                .doubleValue()).isEqualTo(99.9);

        assertThat(call(HttpMethod.POST, "/api/user/logout", null, token).get("code")).isEqualTo(0);
        assertThat(call(HttpMethod.GET, "/api/user/current", null, token).get("code")).isNotEqualTo(0);
    }

    private Map<String, Object> call(HttpMethod method, String path, Object body, String token) {
        HttpHeaders headers = new HttpHeaders();
        headers.setContentType(MediaType.APPLICATION_JSON);
        if (token != null) {
            headers.set("Authorization", token);
        }
        return rest.exchange(path, method, new HttpEntity<>(body, headers),
                new ParameterizedTypeReference<Map<String, Object>>() {
                }).getBody();
    }

    @SuppressWarnings("unchecked")
    private static Map<String, Object> data(Map<String, Object> response) {
        assertThat(response.get("code")).as("response %s", response).isEqualTo(0);
        return (Map<String, Object>) response.get("data");
    }
}
