package cn.mars.marsprinterhub.config.flyway;

import cn.mars.marsprinterhub.config.database.DatabaseType;
import cn.mars.marsprinterhub.utils.CryptoUtils;
import lombok.extern.slf4j.Slf4j;
import org.flywaydb.core.Flyway;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.boot.autoconfigure.condition.ConditionalOnProperty;
import org.springframework.boot.autoconfigure.flyway.FlywayMigrationStrategy;
import org.springframework.stereotype.Component;

import java.sql.Connection;
import java.sql.SQLException;
import java.util.Set;
import java.util.TreeSet;

/** 仅为 v4.0.4 的 MySQL 库建立 V1 基线。新库和已接管的库继续由 Flyway 正常迁移。 */
@Slf4j
@Component
@ConditionalOnProperty(name = DatabaseType.PROPERTY, havingValue = "mysql")
final class LegacySchemaTakeover implements FlywayMigrationStrategy {

    private static final int LEGACY_VERSION = 34;
    private final LegacySettings settings;

    @Autowired
    LegacySchemaTakeover(CryptoUtils crypto, @Value("${HUB_LEGACY_KEY:}") String legacyKey) {
        this(new LegacySettings(crypto, legacyKey, LegacySettings.HISTORIC_DEFAULTS));
    }

    LegacySchemaTakeover(LegacySettings settings) {
        this.settings = settings;
    }

    @Override
    public void migrate(Flyway flyway) {
        if (prepareTakeover(flyway)) {
            // 不占用检查结构时的连接，兼容只有一个连接的连接池。
            Flyway.configure(flyway.getConfiguration().getClassLoader())
                    .configuration(flyway.getConfiguration())
                    .baselineVersion("1")
                    .baselineDescription("Takeover from v4.0.4 V34")
                    .load().baseline();
            log.info("已接管 v4.0.4 MySQL 数据库，保留原业务表和 flyway_schema_history");
        }
        flyway.migrate();
    }

    private boolean prepareTakeover(Flyway flyway) {
        var config = flyway.getConfiguration();
        try (Connection connection = config.getDataSource().getConnection()) {
            String history = config.getTable();
            if (MysqlSchema.LEGACY_HISTORY.equalsIgnoreCase(history)) {
                throw new SchemaStartupException("新旧迁移记录表不能同名", "请将 SPRING_FLYWAY_TABLE 恢复为 mph_schema_history。");
            }
            Set<String> tables = new TreeSet<>();
            try (var statement = connection.createStatement();
                 var rows = statement.executeQuery("SELECT table_name FROM information_schema.tables WHERE table_schema = DATABASE()")) {
                while (rows.next()) {
                    tables.add(rows.getString(1));
                }
            }
            if (tables.isEmpty() || tables.contains(history)) {
                return false;
            }
            if (!tables.contains(MysqlSchema.LEGACY_HISTORY)) {
                throw new SchemaStartupException("非空数据库缺少迁移记录表 " + history + " 或 flyway_schema_history",
                        "请检查数据库地址和库名。新安装请使用空库，旧库请恢复包含迁移记录的完整备份。");
            }
            if ((config.getDefaultSchema() != null && !config.getDefaultSchema().equals(connection.getCatalog()))
                    || (config.getSchemas().length > 0 && !config.getSchemas()[0].equals(connection.getCatalog()))) {
                throw new SchemaStartupException("Flyway 目标库与旧库不同", "请让 Flyway 与 JDBC 连接使用同一个 MySQL 数据库。");
            }
            checkHistory(connection);
            LegacySchemaPlan plan = LegacySchemaPlan.prepare(connection);
            var changes = settings.prepare(connection);
            plan.apply(connection);
            LegacySettings.apply(connection, changes);
            return true;
        } catch (SQLException e) {
            throw new SchemaStartupException("无法检查或接管旧版 MySQL 数据库",
                    "请确认 MySQL 连接和权限，检查迁移历史、业务表与配置是否完整。", e);
        }
    }

    /** 旧项目曾执行 repair，不能仅凭最大版本号推断历史完整。 */
    private static void checkHistory(Connection connection) throws SQLException {
        int last = 0;
        try (var statement = connection.createStatement();
             var rows = statement.executeQuery("""
                     SELECT version, type, success FROM flyway_schema_history ORDER BY installed_rank""")) {
            while (rows.next()) {
                String version = rows.getString(1);
                if (!rows.getBoolean(3)) {
                    throw new SchemaStartupException("旧库存在失败的迁移 V" + version,
                            "请先用原版本恢复数据库，确认所有迁移成功后再升级。");
                }
                if (!"SQL".equals(rows.getString(2)) || !Integer.toString(last + 1).equals(version)) {
                    throw new SchemaStartupException("旧库迁移记录异常，预期 V" + (last + 1) + "，实际 V" + version,
                            "请检查旧版 flyway_schema_history 是否包含完整的 V1 至 V34 迁移。");
                }
                last++;
            }
        }
        if (last != LEGACY_VERSION) {
            throw new SchemaStartupException("旧库迁移版本为 V" + last + "，只支持接管 v4.0.4 的 V34 数据库",
                    last < LEGACY_VERSION ? "请先备份，用 v4.0.4 将旧库升级至 V34 后再重试。" : "请使用与该数据库对应的应用版本。");
        }
    }
}
