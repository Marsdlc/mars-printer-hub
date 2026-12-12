package cn.mars.marsprinterhub.config.flyway;

import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;
import org.testcontainers.junit.jupiter.Testcontainers;

import javax.sql.DataSource;
import java.util.List;
import java.util.Set;

import static cn.mars.marsprinterhub.config.flyway.MysqlTestDatabases.*;
import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

/** 用 V34 结构快照模拟 v4.0.x 老库，覆盖接管和拒绝启动的各种情况。数据均为合成数据。 */
@Tag("mysql")
@Testcontainers(disabledWithoutDocker = true)
class LegacySchemaTakeoverTest {

    /** 合成的“历史默认值”，代替真实的旧默认地址。 */
    private static final String SYNTHETIC_HISTORIC_CONFIG =
            "{\"colorUrl\":\"https://legacy.example.invalid/color.json\","
                    + "\"filamentsUrl\":\"https://legacy.example.invalid/filaments.json\","
                    + "\"spoolUrl\":\"https://legacy.example.invalid/spoolConfig.json\"}";
    private static final String CUSTOM_CONFIG =
            "{\"colorUrl\":\"https://custom.example.invalid/c.json\",\"filamentsUrl\":\"/filaments.json\","
                    + "\"spoolUrl\":\"/spoolConfig.json\"}";
    private static final String LEGACY_HISTORY =
            "SELECT installed_rank, version, type, checksum, success FROM flyway_schema_history ORDER BY installed_rank";
    private static final String NEW_HISTORY =
            "SELECT version, description, type, success FROM mph_schema_history ORDER BY installed_rank";
    private static final String SAMPLE_DATA = """
            SELECT p.device_id, p.name, s.name, s.used_weight, r.actual_weight, r.cost, o.total_income
            FROM printers p, spools s, spool_used_records r, order_info o""";

    private final LegacySchemaTakeover takeover =
            new LegacySchemaTakeover(Set.of(LegacySchemaTakeover.sha256(SYNTHETIC_HISTORIC_CONFIG)));
    private DataSource db;

    @BeforeEach
    void legacyDatabase() throws Exception {
        db = newDatabase();
        runScript(db, LEGACY_V34_SNAPSHOT);
        execute(db,
                "INSERT INTO user (id, username, password, role) VALUES (1, 'demo', 'x', 'admin')",
                "INSERT INTO printers (user_id, name, device_id) VALUES (1, 'Printer A', 'MOCK-DEVICE-01')",
                "INSERT INTO spools (user_id, name, used_weight) VALUES (1, 'PLA White', 123.4)",
                "INSERT INTO spool_used_records (user_id, status, actual_weight, cost) VALUES (1, 2, 12.34, 0.56)",
                "INSERT INTO order_info (user_id, total_income) VALUES (1, 99.90)");
    }

    @Test
    void takesOverV34AndAppliesV35DataFix() throws Exception {
        setRemoteConfig(SYNTHETIC_HISTORIC_CONFIG);
        List<String> structure = fullStructure(db);
        List<String> legacyHistory = query(db, LEGACY_HISTORY);
        List<String> data = query(db, SAMPLE_DATA);

        takeover.migrate(flyway(db));

        assertThat(query(db, NEW_HISTORY)).containsExactly("1 | Takeover from 4.0.x V34 | BASELINE | 1");
        assertThat(remoteConfig()).isEqualTo(LegacySchemaTakeover.LOCAL_REMOTE_CONFIG);
        assertThat(query(db, LEGACY_HISTORY)).isEqualTo(legacyHistory).hasSize(34);
        assertThat(fullStructure(db)).isEqualTo(structure);
        assertThat(query(db, SAMPLE_DATA)).isEqualTo(data);
    }

    @Test
    void v34TakeoverKeepsCustomRemoteConfig() throws Exception {
        setRemoteConfig(CUSTOM_CONFIG);

        takeover.migrate(flyway(db));

        assertThat(remoteConfig()).isEqualTo(CUSTOM_CONFIG);
    }

    @Test
    void takesOverV35WithoutDataFix() throws Exception {
        addLegacyRecord(35, "use local config defaults", 1);
        setRemoteConfig(SYNTHETIC_HISTORIC_CONFIG);

        takeover.migrate(flyway(db));

        assertThat(query(db, NEW_HISTORY)).containsExactly("1 | Takeover from 4.0.x V35 | BASELINE | 1");
        assertThat(remoteConfig()).isEqualTo(SYNTHETIC_HISTORIC_CONFIG);
        assertThat(query(db, LEGACY_HISTORY)).hasSize(35);
    }

    @Test
    void restartAfterTakeoverIsIdempotent() throws Exception {
        setRemoteConfig(SYNTHETIC_HISTORIC_CONFIG);
        takeover.migrate(flyway(db));
        List<String> structure = fullStructure(db);
        List<String> history = query(db, NEW_HISTORY);

        setRemoteConfig(SYNTHETIC_HISTORIC_CONFIG);
        takeover.migrate(flyway(db));

        assertThat(query(db, NEW_HISTORY)).isEqualTo(history);
        assertThat(fullStructure(db)).isEqualTo(structure);
        // 已接管的库不再读取旧记录，也不再执行数据修正
        assertThat(remoteConfig()).isEqualTo(SYNTHETIC_HISTORIC_CONFIG);
    }

    @Test
    void rejectsDatabaseBelowV34() throws Exception {
        execute(db, "DELETE FROM flyway_schema_history WHERE installed_rank > 20");

        assertRejected("V20", "v4.0.4");
    }

    @Test
    void rejectsFailedLegacyMigration() throws Exception {
        addLegacyRecord(35, "use local config defaults", 0);

        assertRejected("失败的迁移", "V35");
    }

    @Test
    void rejectsUnknownNewerLegacyVersion() throws Exception {
        addLegacyRecord(35, "use local config defaults", 1);
        addLegacyRecord(36, "future change", 1);

        assertRejected("V36");
    }

    @Test
    void rejectsSchemaDifferences() throws Exception {
        execute(db,
                "ALTER TABLE printers DROP COLUMN sort",
                "ALTER TABLE spools MODIFY COLUMN price DOUBLE NULL",
                "ALTER TABLE ams_slots DROP INDEX uk_ams_slot");

        assertRejected("缺少列 printers.sort", "列 spools.price 不一致", "缺少唯一索引或主键 ams_slots(ams_id,slot_no)");
    }

    @Test
    void rejectsNonEmptyDatabaseWithoutHistory() throws Exception {
        DataSource unknown = newDatabase();
        execute(unknown, "CREATE TABLE something_else (id BIGINT PRIMARY KEY)");

        assertThatThrownBy(() -> takeover.migrate(flyway(unknown)))
                .isInstanceOf(SchemaStartupException.class)
                .hasMessageContaining("something_else");
        assertThat(query(unknown, "SHOW TABLES")).containsExactly("something_else");
    }

    private void assertRejected(String... messageParts) throws Exception {
        List<String> structure = fullStructure(db);
        List<String> legacyHistory = query(db, LEGACY_HISTORY);

        assertThatThrownBy(() -> takeover.migrate(flyway(db)))
                .isInstanceOf(SchemaStartupException.class)
                .hasMessageContainingAll(messageParts)
                .satisfies(e -> assertThat(((SchemaStartupException) e).getAction()).isNotBlank());

        assertThat(query(db, "SHOW TABLES LIKE 'mph_schema_history'")).isEmpty();
        assertThat(query(db, LEGACY_HISTORY)).isEqualTo(legacyHistory);
        assertThat(fullStructure(db)).isEqualTo(structure);
    }

    private void addLegacyRecord(int version, String description, int success) throws Exception {
        execute(db, """
                INSERT INTO flyway_schema_history
                  (installed_rank, version, description, type, script, checksum, installed_by, execution_time, success)
                VALUES (%d, '%d', '%s', 'SQL', 'V%d__x.sql', %d, 'printer_hub', 10, %d)"""
                .formatted(version, version, description, version, 100000 + version, success));
    }

    private void setRemoteConfig(String value) throws Exception {
        execute(db, "REPLACE INTO sys_app_config (config_key, config_value) VALUES ('remote_config_urls', '"
                + value + "')");
    }

    private String remoteConfig() throws Exception {
        return query(db, "SELECT config_value FROM sys_app_config WHERE config_key = 'remote_config_urls'").getFirst();
    }
}
