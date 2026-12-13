package cn.mars.marsprinterhub.config.flyway;

import cn.hutool.crypto.SecureUtil;
import cn.mars.marsprinterhub.utils.CryptoUtils;
import org.flywaydb.core.api.exception.FlywayValidateException;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;
import org.springframework.boot.autoconfigure.AutoConfigurations;
import org.springframework.boot.autoconfigure.flyway.FlywayAutoConfiguration;
import org.springframework.boot.test.context.runner.ApplicationContextRunner;
import org.testcontainers.junit.jupiter.Testcontainers;

import javax.sql.DataSource;
import java.nio.charset.StandardCharsets;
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
            SELECT p.device_id, p.name, s.name, s.used_weight, r.actual_weight, r.cost, o.total_income, o.tracking_number
            FROM printers p, spools s, spool_used_records r, order_info o""";

    private static final String LEGACY_KEY = "sample-key-12345";
    private static final String TOKEN = "synthetic.access.token";
    private static final String OLD_TOKEN = SecureUtil.aes(LEGACY_KEY.getBytes(StandardCharsets.UTF_8)).encryptHex(TOKEN);
    private final CryptoUtils crypto = new CryptoUtils("ab".repeat(32));
    private final LegacySchemaTakeover takeover = new LegacySchemaTakeover(
            new LegacySettings(crypto, LEGACY_KEY, Set.of(SecureUtil.sha256(SYNTHETIC_HISTORIC_CONFIG))));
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
                "INSERT INTO order_info (user_id, total_income, tracking_number) VALUES (1, 99.90, 'mock-tracking')");
    }

    @Test
    void takesOverV34PreservingOrdersAndUpgradingSettings() throws Exception {
        setRemoteConfig(SYNTHETIC_HISTORIC_CONFIG);
        setToken(OLD_TOKEN);
        List<String> structure = fullStructure(db);
        List<String> legacyHistory = query(db, LEGACY_HISTORY);
        List<String> data = query(db, SAMPLE_DATA);

        takeover.migrate(flyway(db));

        assertThat(query(db, NEW_HISTORY)).containsExactly("1 | Takeover from v4.0.4 V34 | BASELINE | 1");
        assertThat(remoteConfig()).isEqualTo(SqliteInitSchemaTest.LOCAL_REMOTE_CONFIG);
        assertThat(savedToken()).startsWith("v1:");
        assertThat(crypto.decrypt(savedToken())).isEqualTo(TOKEN);
        assertThat(query(db, LEGACY_HISTORY)).isEqualTo(legacyHistory).hasSize(34);
        assertThat(fullStructure(db)).isEqualTo(structure);
        assertThat(query(db, SAMPLE_DATA)).isEqualTo(data);
    }

    @Test
    void springBootTakesOverV34AndUsesExplicitLegacyKey() throws Exception {
        setToken(OLD_TOKEN);
        new ApplicationContextRunner()
                .withBean(DataSource.class, () -> db)
                .withBean(CryptoUtils.class, () -> crypto)
                .withConfiguration(AutoConfigurations.of(FlywayAutoConfiguration.class))
                .withUserConfiguration(LegacySchemaTakeover.class)
                .withPropertyValues("mph.db.type=mysql", "HUB_LEGACY_KEY=" + LEGACY_KEY,
                        "spring.flyway.table=mph_schema_history", "spring.flyway.locations=classpath:db/migration/mysql")
                .run(context -> {
                    assertThat(context).hasNotFailed();
                    assertThat(query(db, NEW_HISTORY)).containsExactly("1 | Takeover from v4.0.4 V34 | BASELINE | 1");
                    assertThat(crypto.decrypt(savedToken())).isEqualTo(TOKEN);
                });
    }

    @Test
    void addsOnlyKnownMissingColumnsAndOptionalSettingsTable() throws Exception {
        execute(db, "ALTER TABLE printers DROP COLUMN sort", "ALTER TABLE order_info DROP COLUMN quantity",
                "ALTER TABLE spool_used_records DROP COLUMN device_id", "DROP TABLE user_config");
        List<String> data = query(db, SAMPLE_DATA);
        takeover.migrate(flyway(db));
        assertThat(query(db, SAMPLE_DATA)).isEqualTo(data);
        assertThat(query(db, "SELECT sort FROM printers")).containsExactly("0");
        assertThat(query(db, "SELECT quantity FROM order_info")).containsExactly("0");
        assertThat(query(db, "SELECT device_id IS NULL FROM spool_used_records")).containsExactly("1");
        assertThat(query(db, "SELECT COUNT(*) FROM user_config")).containsExactly("0");
        takeover.migrate(flyway(db));
        assertThat(query(db, NEW_HISTORY)).hasSize(1);
    }

    @Test
    void refusesMissingBusinessTableBeforeMakingOtherRepairs() throws Exception {
        execute(db, "DROP TABLE printers", "ALTER TABLE order_info DROP COLUMN quantity");
        assertRejected("缺少表 printers");
    }

    @Test
    void rollsBackSettingsIfTheOldAppHasChangedThem() throws Exception {
        setRemoteConfig(SYNTHETIC_HISTORIC_CONFIG);
        setToken(OLD_TOKEN);
        var changes = List.of(
                new LegacySettings.Change("remote_config_urls", SYNTHETIC_HISTORIC_CONFIG, CUSTOM_CONFIG),
                new LegacySettings.Change("home_assistant_api_key", "stale", "replacement"));
        try (var connection = db.getConnection()) {
            assertThatThrownBy(() -> LegacySettings.apply(connection, changes))
                    .isInstanceOf(SchemaStartupException.class).hasMessageContaining("发生变化");
        }
        assertThat(remoteConfig()).isEqualTo(SYNTHETIC_HISTORIC_CONFIG);
        assertThat(savedToken()).isEqualTo(OLD_TOKEN);
    }

    @Test
    void v34TakeoverKeepsCustomRemoteConfig() throws Exception {
        setRemoteConfig(CUSTOM_CONFIG);

        takeover.migrate(flyway(db));

        assertThat(remoteConfig()).isEqualTo(CUSTOM_CONFIG);
    }

    @Test
    void noOldKeyPreservesOriginalCiphertext() throws Exception {
        setToken(OLD_TOKEN);
        new LegacySchemaTakeover(crypto, "").migrate(flyway(db));
        assertThat(savedToken()).isEqualTo(OLD_TOKEN);
    }

    @Test
    void invalidOldKeyDoesNotWriteSettingsOrBaseline() throws Exception {
        setRemoteConfig(SYNTHETIC_HISTORIC_CONFIG);
        execute(db, "ALTER TABLE printers DROP COLUMN sort");
        String bad = SecureUtil.aes("another-demo-key".getBytes(StandardCharsets.UTF_8)).encryptHex(TOKEN);
        setToken(bad);
        assertRejected("令牌解密失败");
        assertThat(savedToken()).isEqualTo(bad);
        assertThat(remoteConfig()).isEqualTo(SYNTHETIC_HISTORIC_CONFIG);
    }

    @Test
    void alreadyEncryptedTokenIsNotRewritten() throws Exception {
        String current = crypto.encrypt(TOKEN);
        setToken(current);
        takeover.migrate(flyway(db));
        assertThat(savedToken()).isEqualTo(current);
    }

    @Test
    void rejectsAChangedConfigKeyOnRetry() throws Exception {
        String previous = new CryptoUtils("cd".repeat(32)).encrypt(TOKEN);
        setToken(previous);
        assertRejected("无法读取旧库中的 Home Assistant 令牌");
        assertThat(savedToken()).isEqualTo(previous);
    }

    @Test
    void preservesOptionalExtensionColumnsAndUnrelatedTables() throws Exception {
        execute(db, "ALTER TABLE printers ADD COLUMN extra_tag VARCHAR(100) NULL",
                "ALTER TABLE printers ADD COLUMN extra_flag INT NOT NULL DEFAULT 1",
                "CREATE TABLE other_app (id INT PRIMARY KEY)");
        List<String> structure = fullStructure(db);
        takeover.migrate(flyway(db));
        assertThat(fullStructure(db)).isEqualTo(structure);
    }

    @Test
    void rejectsMissingOrIncorrectlyOrderedLegacyRecords() throws Exception {
        execute(db, "DELETE FROM flyway_schema_history WHERE version = '21'");
        assertRejected("预期 V21", "实际 V22");
    }

    @Test
    void rejectsUnknownRequiredColumnAndMissingAutoIncrement() throws Exception {
        execute(db, "ALTER TABLE printers ADD COLUMN required_tag INT NOT NULL",
                "ALTER TABLE order_info MODIFY COLUMN id BIGINT NOT NULL");
        assertRejected("多出列 printers.required_tag", "order_info.id");
    }

    @Test
    void existingNewHistoryStillEnforcesChecksums() throws Exception {
        DataSource current = newDatabase();
        takeover.migrate(flyway(current));
        execute(current, "UPDATE mph_schema_history SET checksum = 1 WHERE version = '1'");
        assertThatThrownBy(() -> takeover.migrate(flyway(current))).isInstanceOf(FlywayValidateException.class);
        assertThat(query(current, "SELECT checksum FROM mph_schema_history")).containsExactly("1");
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
        assertRejected("V35");
    }

    @Test
    void rejectsSchemaDifferences() throws Exception {
        execute(db,
                "ALTER TABLE printers DROP COLUMN sort",
                "ALTER TABLE printers DROP COLUMN name",
                "ALTER TABLE spools MODIFY COLUMN price DOUBLE NULL",
                "ALTER TABLE ams_slots DROP INDEX uk_ams_slot");

        assertRejected("缺少列 printers.name", "列 spools.price 不一致", "缺少唯一索引或主键 ams_slots(ams_id,slot_no)");
    }

    @Test
    void rejectsNonEmptyDatabaseWithoutHistory() throws Exception {
        DataSource unknown = newDatabase();
        execute(unknown, "CREATE TABLE something_else (id BIGINT PRIMARY KEY)");

        assertThatThrownBy(() -> takeover.migrate(flyway(unknown)))
                .isInstanceOf(SchemaStartupException.class)
                .hasMessageContaining("非空数据库");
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

    private void setToken(String value) throws Exception {
        execute(db, "INSERT INTO sys_app_config (config_key, config_value) VALUES ('home_assistant_api_key', '" + value + "')");
    }

    private String savedToken() throws Exception {
        return query(db, "SELECT config_value FROM sys_app_config WHERE config_key = 'home_assistant_api_key'").getFirst();
    }

    private void setRemoteConfig(String value) throws Exception {
        execute(db, "REPLACE INTO sys_app_config (config_key, config_value) VALUES ('remote_config_urls', '"
                + value + "')");
    }

    private String remoteConfig() throws Exception {
        return query(db, "SELECT config_value FROM sys_app_config WHERE config_key = 'remote_config_urls'").getFirst();
    }
}
