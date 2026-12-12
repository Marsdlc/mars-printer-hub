package cn.mars.marsprinterhub.config.flyway;

import lombok.extern.slf4j.Slf4j;
import org.flywaydb.core.Flyway;

import javax.sql.DataSource;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.sql.Connection;
import java.sql.PreparedStatement;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.util.HexFormat;
import java.util.List;
import java.util.Locale;
import java.util.Set;
import java.util.TreeSet;

/**
 * 启动时执行 MySQL 迁移，并接管 v4.0.x 的老库。
 * <p>
 * v4.0.x 使用 {@code flyway_schema_history} 记录 V1~V34（未发布的合并版到 V35）。
 * 本版本把这些迁移合并为 {@code V1__init}，改用 {@code mph_schema_history}。
 * 老库校验通过后，在新表写入基线 V1，旧表只读取，不修改。
 * <pre>
 * 已有新记录表                 → migrate()
 * 只有旧记录表                 → 检查失败记录、版本和结构 → 补 V35 数据修正 → 基线 V1 → migrate()
 * 都没有，库为空               → migrate()，执行 V1__init
 * 都没有，库不为空             → 拒绝启动
 * </pre>
 * 不调用 {@code repair()}，校验和不一致或迁移失败时直接报错。
 */
@Slf4j
public class LegacySchemaTakeover {

    static final String LEGACY_TABLE = "flyway_schema_history";
    /** v4.0.4 停在 V34，低于此版本的库先用 v4.0.4 升级。 */
    static final int MIN_LEGACY_VERSION = 34;
    /** 合并仓库新增、从未发布的最后一个旧迁移。 */
    static final int MAX_LEGACY_VERSION = 35;
    static final String REMOTE_CONFIG_KEY = "remote_config_urls";
    static final String LOCAL_REMOTE_CONFIG =
            "{\"colorUrl\":\"/color.json\",\"filamentsUrl\":\"/filaments.json\",\"spoolUrl\":\"/spoolConfig.json\"}";
    /** 原 V35：两个历史默认远程配置的 SHA-256。只替换这两个值，保留自定义地址。 */
    static final Set<String> HISTORIC_REMOTE_CONFIG_SHA256 = Set.of(
            "4412f58e41dbf37bbcf86295768c992b7754dd5e69d0d5ca01e2a881cd8bf6f1",
            "c084fd0c84b90e21b2b777241aa311d57550bfa48c3771282f53aef0c892866c");

    private final Set<String> historicRemoteConfigSha256;

    public LegacySchemaTakeover() {
        this(HISTORIC_REMOTE_CONFIG_SHA256);
    }

    /** 测试使用合成的历史值，避免在仓库中保存旧默认地址。 */
    LegacySchemaTakeover(Set<String> historicRemoteConfigSha256) {
        this.historicRemoteConfigSha256 = historicRemoteConfigSha256;
    }

    public void migrate(Flyway flyway) {
        DataSource dataSource = flyway.getConfiguration().getDataSource();
        String historyTable = flyway.getConfiguration().getTable().toLowerCase(Locale.ROOT);
        Set<String> tables;
        try (Connection connection = dataSource.getConnection()) {
            tables = listTables(connection);
            if (!tables.contains(historyTable) && tables.contains(LEGACY_TABLE)) {
                takeover(flyway, connection);
            } else if (!tables.contains(historyTable) && !tables.isEmpty()) {
                throw new SchemaStartupException(
                        "数据库中已有 " + tables.size() + " 张表，但没有迁移记录（" + LEGACY_TABLE + " 或 "
                                + historyTable + "），无法判断来源：" + String.join(", ", tables),
                        "请为本应用指定一个空数据库，或确认连接的是本应用使用过的数据库。");
            }
        } catch (SQLException e) {
            throw new SchemaStartupException("读取数据库结构失败：" + e.getMessage(),
                    "请确认数据库可以连接，且账号有读取 information_schema 的权限。", e);
        }
        if (tables.isEmpty()) {
            log.info("数据库为空，执行初始化迁移");
        }
        flyway.migrate();
    }

    private void takeover(Flyway flyway, Connection connection) throws SQLException {
        int legacyVersion = checkLegacyHistory(connection);
        log.info("检测到 v4.0.x 数据库，旧迁移记录停在 V{}，开始接管", legacyVersion);

        MysqlSchema expected = MysqlSchema.loadManifest();
        MysqlSchema actual = MysqlSchema.read(connection);
        Set<String> extraTables = expected.extraTablesIn(actual);
        if (!extraTables.isEmpty()) {
            log.warn("数据库中有本应用不使用的表，将保持原样：{}", String.join(", ", extraTables));
        }
        List<String> diffs = expected.differencesFrom(actual);
        if (!diffs.isEmpty()) {
            diffs.forEach(diff -> log.error("结构差异：{}", diff));
            throw new SchemaStartupException(
                    "数据库结构与 v4.0.4 不一致，共 " + diffs.size() + " 处差异：\n  - " + String.join("\n  - ", diffs),
                    "数据库未做任何修改。请确认是否手动改过表结构，从升级前的备份恢复，或按上面的差异修正后重新启动。");
        }

        if (legacyVersion < MAX_LEGACY_VERSION) {
            applyV35DataFix(connection);
        }

        String description = "Takeover from 4.0.x V" + legacyVersion;
        Flyway.configure(flyway.getConfiguration().getClassLoader())
                .configuration(flyway.getConfiguration())
                .baselineVersion("1")
                .baselineDescription(description)
                .load()
                .baseline();
        log.info("接管完成：已在 {} 写入基线 V1（{}），{} 保持不变",
                flyway.getConfiguration().getTable(), description, LEGACY_TABLE);
    }

    /** 返回旧记录中已成功的最高版本。有失败记录或版本不在 V34~V35 时拒绝启动。 */
    int checkLegacyHistory(Connection connection) throws SQLException {
        Set<Integer> applied = new TreeSet<>();
        Set<String> failed = new TreeSet<>();
        try (PreparedStatement ps = connection.prepareStatement(
                "SELECT version, type, success FROM " + LEGACY_TABLE + " ORDER BY installed_rank");
             ResultSet rs = ps.executeQuery()) {
            while (rs.next()) {
                String version = rs.getString(1);
                String type = rs.getString(2);
                boolean success = rs.getBoolean(3);
                if (!success) {
                    failed.add(version == null ? "可重复迁移" : "V" + version);
                } else if (version != null && !"DELETE".equalsIgnoreCase(type)) {
                    applied.add(parseVersion(version));
                } else if (version != null) {
                    // repair() 留下的删除标记，表示该版本已从迁移列表移除
                    applied.remove(parseVersion(version));
                }
            }
        }
        if (!failed.isEmpty()) {
            throw new SchemaStartupException(
                    LEGACY_TABLE + " 中有失败的迁移：" + String.join(", ", failed),
                    "上次升级没有完成，数据库未做任何修改。请从升级前的备份恢复，用 v4.0.4 镜像启动一次并确认迁移成功，再启动本版本。");
        }
        int highest = applied.stream().mapToInt(Integer::intValue).max().orElse(0);
        if (highest < MIN_LEGACY_VERSION) {
            throw new SchemaStartupException(
                    "数据库停在旧迁移 V" + highest + "，本版本只能接管已升级到 v4.0.4（V34）的数据库",
                    "数据库未做任何修改。请先备份，用 v4.0.4 镜像连接此数据库启动一次，等迁移到 V34 后停止，再启动本版本。");
        }
        if (highest > MAX_LEGACY_VERSION) {
            throw new SchemaStartupException(
                    "旧迁移记录的最高版本 V" + highest + " 高于本版本能识别的 V" + MAX_LEGACY_VERSION,
                    "数据库可能来自其他版本，未做任何修改。请使用与数据库匹配的镜像，或从备份恢复。");
        }
        return highest;
    }

    private static int parseVersion(String version) {
        try {
            return Integer.parseInt(version.split("\\.", 2)[0]);
        } catch (NumberFormatException e) {
            throw new SchemaStartupException("无法识别的旧迁移版本 " + version,
                    "数据库未做任何修改。请确认数据库来自 Mars Printer Hub v4.0.x。", e);
        }
    }

    /** 原 V35：只把完全匹配历史默认值的远程配置切换到本站，可重复执行。 */
    void applyV35DataFix(Connection connection) throws SQLException {
        String current = null;
        try (PreparedStatement ps = connection.prepareStatement(
                "SELECT config_value FROM sys_app_config WHERE config_key = ?")) {
            ps.setString(1, REMOTE_CONFIG_KEY);
            try (ResultSet rs = ps.executeQuery()) {
                if (rs.next()) {
                    current = rs.getString(1);
                }
            }
        }
        if (current == null || !historicRemoteConfigSha256.contains(sha256(current))) {
            log.info("远程配置地址不是旧默认值，保持不变");
            return;
        }
        try (PreparedStatement ps = connection.prepareStatement(
                "UPDATE sys_app_config SET config_value = ? WHERE config_key = ? AND config_value = ?")) {
            ps.setString(1, LOCAL_REMOTE_CONFIG);
            ps.setString(2, REMOTE_CONFIG_KEY);
            ps.setString(3, current);
            ps.executeUpdate();
        }
        log.info("远程配置地址为旧默认值，已切换到本站配置");
    }

    private static Set<String> listTables(Connection connection) throws SQLException {
        Set<String> tables = new TreeSet<>();
        try (PreparedStatement ps = connection.prepareStatement(
                "SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE()");
             ResultSet rs = ps.executeQuery()) {
            while (rs.next()) {
                tables.add(rs.getString(1).toLowerCase(Locale.ROOT));
            }
        }
        return tables;
    }

    static String sha256(String value) {
        try {
            byte[] digest = MessageDigest.getInstance("SHA-256").digest(value.getBytes(StandardCharsets.UTF_8));
            return HexFormat.of().formatHex(digest);
        } catch (NoSuchAlgorithmException e) {
            throw new IllegalStateException(e);
        }
    }
}
