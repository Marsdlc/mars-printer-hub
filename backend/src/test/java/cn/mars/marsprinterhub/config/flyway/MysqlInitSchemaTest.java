package cn.mars.marsprinterhub.config.flyway;

import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;
import org.testcontainers.junit.jupiter.Testcontainers;

import javax.sql.DataSource;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.sql.Connection;
import java.util.List;

import static cn.mars.marsprinterhub.config.flyway.MysqlTestDatabases.*;
import static org.assertj.core.api.Assertions.assertThat;

/**
 * 新装执行 V1__init 后的结构，必须与旧迁移链执行到 V35 后的结构一致（V35 只修改数据，结构同 V34 快照）。
 * <p>
 * V1__init 已发布后不应再修改。确需重新生成 {@value MysqlSchema#MANIFEST} 时运行
 * {@code ./mvnw test -Dtest=MysqlInitSchemaTest -Dmph.updateSchemaManifest=true}。
 */
@Tag("mysql")
@Testcontainers(disabledWithoutDocker = true)
class MysqlInitSchemaTest {

    @Test
    void freshInstallStartsWithInitAndMatchesLegacyChain() throws Exception {
        DataSource fresh = newDatabase();
        new LegacySchemaTakeover().migrate(flywayToBaseline(fresh));

        assertThat(query(fresh, "SELECT version, script, type, success FROM mph_schema_history"))
                .containsExactly("1 | V1__init.sql | SQL | 1");

        DataSource legacy = newDatabase();
        runScript(legacy, LEGACY_V34_SNAPSHOT);
        assertThat(fullStructure(fresh)).containsExactlyElementsOf(fullStructure(legacy));
    }

    @Test
    void freshInstallContainsInitialData() throws Exception {
        DataSource fresh = newDatabase();
        new LegacySchemaTakeover().migrate(flywayToBaseline(fresh));

        assertThat(query(fresh, "SELECT config_key, config_value FROM sys_app_config"))
                .containsExactly("remote_config_urls | " + LegacySchemaTakeover.LOCAL_REMOTE_CONFIG);
        assertThat(query(fresh, "SELECT channel, enabled, sort FROM sys_notification_config ORDER BY sort"))
                .containsExactly("bark | 0 | 10", "feishu | 0 | 20", "telegram | 0 | 30", "gotify | 0 | 40");
        assertThat(query(fresh, "SELECT COUNT(*) FROM user")).containsExactly("0");
    }

    @Test
    void manifestMatchesInitScript() throws Exception {
        DataSource fresh = newDatabase();
        flywayToBaseline(fresh).migrate();
        String generated;
        try (Connection connection = fresh.getConnection()) {
            generated = MysqlSchema.read(connection).format();
        }

        if (Boolean.getBoolean("mph.updateSchemaManifest")) {
            Files.writeString(Path.of("src/main/resources", MysqlSchema.MANIFEST), generated, StandardCharsets.UTF_8);
        }
        assertThat(MysqlSchema.loadManifest().format()).isEqualTo(generated);

        DataSource legacy = newDatabase();
        runScript(legacy, LEGACY_V34_SNAPSHOT);
        try (Connection connection = legacy.getConnection()) {
            MysqlSchema actual = MysqlSchema.read(connection);
            assertThat(MysqlSchema.loadManifest().differencesFrom(actual)).isEqualTo(List.of());
            assertThat(MysqlSchema.loadManifest().extraTablesIn(actual)).isEmpty();
        }
    }
}
