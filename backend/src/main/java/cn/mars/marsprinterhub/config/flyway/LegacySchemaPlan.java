package cn.mars.marsprinterhub.config.flyway;

import java.sql.Connection;
import java.sql.SQLException;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;

/** 只补齐有明确旧版定义且不需要推断历史数据的字段和表。MySQL DDL 会隐式提交，先检查全部差异。 */
record LegacySchemaPlan(List<String> statements) {

    private static final Map<String, String> ADD_COLUMNS = Map.of(
            "printers.sort", "ALTER TABLE printers ADD COLUMN sort INT DEFAULT 0",
            "order_info.quantity", "ALTER TABLE order_info ADD COLUMN quantity INT NOT NULL DEFAULT 0",
            "spool_used_records.device_id", "ALTER TABLE spool_used_records ADD COLUMN device_id VARCHAR(100) NULL");

    private static final String ADD_USER_CONFIG = """
            CREATE TABLE user_config (
              id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
              user_id BIGINT NOT NULL,
              config_json JSON NOT NULL,
              create_time DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
              update_time DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
              UNIQUE KEY uk_user_id (user_id)
            ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4""";

    static LegacySchemaPlan prepare(Connection connection) throws SQLException {
        MysqlSchema target = MysqlSchema.baseline();
        MysqlSchema projected = MysqlSchema.read(connection, target);
        List<String> statements = new ArrayList<>();
        if (projected.tables().add("user_config")) {
            statements.add(ADD_USER_CONFIG);
            target.columns().forEach((name, column) -> {
                if (name.startsWith("user_config.")) {
                    projected.columns().put(name, column);
                }
            });
            target.uniqueKeys().stream().filter(k -> k.startsWith("user_config(")).forEach(projected.uniqueKeys()::add);
        }
        ADD_COLUMNS.forEach((name, sql) -> {
            if (!projected.columns().containsKey(name)) {
                projected.columns().put(name, target.columns().get(name));
                statements.add(sql);
            }
        });
        List<String> diffs = target.legacyDifferences(connection, projected);
        if (!diffs.isEmpty()) {
            throw new SchemaStartupException("旧库与 V1 结构不兼容：\n  - " + String.join("\n  - ", diffs),
                    "尚未修改数据库。请检查旧库是否完整，或从升级前的备份恢复后重试。");
        }
        return new LegacySchemaPlan(statements);
    }

    void apply(Connection connection) throws SQLException {
        if (statements.isEmpty()) {
            return;
        }
        try (var statement = connection.createStatement()) {
            for (String sql : statements) {
                statement.execute(sql);
            }
        }
        MysqlSchema target = MysqlSchema.baseline();
        List<String> diffs = target.legacyDifferences(connection, MysqlSchema.read(connection, target));
        if (!diffs.isEmpty()) {
            throw new SchemaStartupException("补齐旧库结构后仍有差异：" + String.join("，", diffs),
                    "未写入 V1 基线。请检查数据库结构，必要时恢复升级前的备份。");
        }
    }
}
