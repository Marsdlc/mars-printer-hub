package cn.mars.marsprinterhub.config.flyway;

import org.flywaydb.core.Flyway;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.testcontainers.junit.jupiter.Testcontainers;

import javax.sql.DataSource;
import java.nio.file.Path;
import java.sql.Connection;
import java.sql.DriverManager;

import static cn.mars.marsprinterhub.config.flyway.MysqlTestDatabases.*;
import static org.assertj.core.api.Assertions.assertThat;

/** MySQL 执行 V1__init 后的结构和初始数据，以及与 SQLite 版的等价性。 */
@Tag("mysql")
@Testcontainers(disabledWithoutDocker = true)
class MysqlInitSchemaTest {

    @TempDir
    Path dir;

    @Test
    void takeoverBaselineMatchesPublishedV1() throws Exception {
        DataSource fresh = newDatabase();
        flywayToBaseline(fresh).migrate();
        try (Connection connection = fresh.getConnection()) {
            assertThat(MysqlSchema.baseline()).isEqualTo(MysqlSchema.read(connection));
            assertThat(LegacySchemaPlan.prepare(connection).statements()).isEmpty();
        }
    }

    @Test
    void freshInstallContainsInitialData() throws Exception {
        DataSource fresh = newDatabase();
        flyway(fresh).migrate();

        assertThat(query(fresh, "SELECT version, script, type, success FROM mph_schema_history"))
                .containsExactly("1 | V1__init.sql | SQL | 1");
        assertThat(query(fresh, "SELECT config_key, config_value FROM sys_app_config"))
                .containsExactly("remote_config_urls | " + SqliteInitSchemaTest.LOCAL_REMOTE_CONFIG);
        assertThat(query(fresh, "SELECT channel, enabled, sort FROM sys_notification_config ORDER BY sort"))
                .containsExactly("bark | 0 | 10", "feishu | 0 | 20", "telegram | 0 | 30", "gotify | 0 | 40");
        assertThat(query(fresh, "SELECT COUNT(*) FROM user")).containsExactly("0");
    }

    /** 表、列、可空性和唯一索引一致，类型按 sqlite/V1__init.sql 开头的映射规则比对。 */
    @Test
    void sqliteInitMatchesMysqlInit() throws Exception {
        DataSource mysql = newDatabase();
        flyway(mysql).migrate();
        MysqlSchema expected;
        try (Connection connection = mysql.getConnection()) {
            expected = SqliteInitSchemaTest.toSqliteTypes(MysqlSchema.read(connection));
        }

        String url = "jdbc:sqlite:" + dir.resolve("schema.db");
        Flyway.configure().dataSource(url, "", "")
                .table("mph_schema_history")
                .locations("classpath:db/migration/sqlite")
                .load()
                .migrate();
        try (Connection connection = DriverManager.getConnection(url)) {
            MysqlSchema actual = SqliteInitSchemaTest.readSqlite(connection);
            assertThat(expected.differencesFrom(actual)).isEmpty();
            assertThat(expected.extraTablesIn(actual)).isEmpty();
        }
    }
}
