package cn.mars.marsprinterhub.config.database;

import org.junit.jupiter.api.Test;

import java.util.HashMap;
import java.util.Map;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

class DatabaseEnvironmentPostProcessorTest {

    private final Map<String, Object> forced = new HashMap<>();
    private final Map<String, Object> defaults = new HashMap<>();

    @Test
    void defaultsToSqliteUnderData() {
        String summary = DatabaseEnvironmentPostProcessor.resolve(null, null, null, forced, defaults);

        assertThat(summary).isEqualTo("SQLite (/data/mars-printer-hub.db)");
        assertThat(forced).containsEntry("mph.db.type", "sqlite")
                .containsEntry("spring.flyway.locations", "classpath:db/migration/sqlite")
                .containsEntry("spring.datasource.driver-class-name", "org.sqlite.JDBC");
        assertThat((String) forced.get("spring.datasource.url"))
                .startsWith("jdbc:sqlite:/data/mars-printer-hub.db?journal_mode=WAL&")
                .contains("transaction_mode=IMMEDIATE", "date_string_format=yyyy-MM-dd HH:mm:ss.SSS");
        assertThat(defaults).containsEntry("spring.datasource.hikari.maximum-pool-size", 4);
    }

    @Test
    void sqlitePathCanBeOverridden() {
        DatabaseEnvironmentPostProcessor.resolve("SQLite", null, "/srv/hub/db.sqlite", forced, defaults);

        assertThat(forced).containsEntry("mph.sqlite.path", "/srv/hub/db.sqlite");
        assertThat((String) forced.get("spring.datasource.url")).startsWith("jdbc:sqlite:/srv/hub/db.sqlite?");
    }

    @Test
    void infersMysqlFromLegacyDatasourceUrl() {
        String summary = DatabaseEnvironmentPostProcessor.resolve(null,
                "jdbc:mysql://mysql:3306/mars_printer_hub?allowPublicKeyRetrieval=true&password=secret",
                null, forced, defaults);

        assertThat(summary).isEqualTo("MySQL (mysql:3306/mars_printer_hub)").doesNotContain("secret");
        assertThat(forced).containsEntry("mph.db.type", "mysql")
                .containsEntry("spring.flyway.locations", "classpath:db/migration/mysql")
                .doesNotContainKey("spring.datasource.url");
        assertThat(defaults).containsEntry("spring.datasource.driver-class-name", "com.mysql.cj.jdbc.Driver");
    }

    @Test
    void infersMysqlFromMariadbUrl() {
        DatabaseEnvironmentPostProcessor.resolve(null, "jdbc:mariadb://db/hub", null, forced, defaults);

        assertThat(forced).containsEntry("mph.db.type", "mysql");
    }

    @Test
    void explicitMysqlWithoutUrlUsesLocalDefault() {
        String summary = DatabaseEnvironmentPostProcessor.resolve("mysql", null, null, forced, defaults);

        assertThat(summary).isEqualTo("MySQL (localhost:3306/mars_printer_hub)");
        assertThat(defaults).containsEntry("spring.datasource.url", "jdbc:mysql://localhost:3306/mars_printer_hub")
                .containsEntry("spring.datasource.username", "printer_hub");
    }

    @Test
    void rejectsSqliteWithDatasourceUrl() {
        assertThatThrownBy(() -> DatabaseEnvironmentPostProcessor.resolve("sqlite", "jdbc:mysql://db/hub", null,
                forced, defaults)).hasMessageContaining("MPH_DB_TYPE=mysql");
    }

    @Test
    void rejectsUnknownTypeAndUrl() {
        assertThatThrownBy(() -> DatabaseEnvironmentPostProcessor.resolve("postgres", null, null, forced, defaults))
                .hasMessageContaining("sqlite 或 mysql");
        assertThatThrownBy(() -> DatabaseEnvironmentPostProcessor.resolve(null, "jdbc:postgresql://db/hub", null,
                forced, defaults)).hasMessageContaining("MPH_SQLITE_PATH");
    }

    @Test
    void hidesCredentialsInHostPart() {
        assertThat(DatabaseEnvironmentPostProcessor.describeMysqlUrl("jdbc:mysql://user:pw@db:3306/hub?x=1"))
                .isEqualTo("db:3306/hub");
    }
}
