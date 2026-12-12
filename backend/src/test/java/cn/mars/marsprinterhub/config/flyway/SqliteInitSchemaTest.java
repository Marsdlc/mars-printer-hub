package cn.mars.marsprinterhub.config.flyway;

import org.flywaydb.core.Flyway;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

import java.nio.file.Path;
import java.sql.Connection;
import java.sql.DriverManager;
import java.sql.PreparedStatement;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.sql.Statement;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.TreeMap;
import java.util.TreeSet;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * SQLite 的 V1__init 与 MySQL 版等价：表、列、可空性和唯一索引一致，类型按映射规则比对。
 * MySQL 一侧使用 {@value MysqlSchema#MANIFEST}，不需要 Docker。
 */
class SqliteInitSchemaTest {

    @TempDir
    Path dir;

    @Test
    void sqliteInitMatchesMysqlManifest() throws Exception {
        String url = "jdbc:sqlite:" + dir.resolve("schema.db");
        Flyway.configure().dataSource(url, "", "")
                .table("mph_schema_history")
                .locations("classpath:db/migration/sqlite")
                .target("1")
                .load()
                .migrate();

        MysqlSchema expected = toSqliteTypes(MysqlSchema.loadManifest());
        try (Connection connection = DriverManager.getConnection(url)) {
            MysqlSchema actual = readSqlite(connection);
            assertThat(expected.differencesFrom(actual)).isEmpty();
            assertThat(expected.extraTablesIn(actual)).isEmpty();
        }
    }

    @Test
    void sqliteInitContainsSameInitialData() throws Exception {
        String url = "jdbc:sqlite:" + dir.resolve("data.db");
        Flyway.configure().dataSource(url, "", "").table("mph_schema_history")
                .locations("classpath:db/migration/sqlite").load().migrate();
        try (Connection connection = DriverManager.getConnection(url);
             Statement statement = connection.createStatement()) {
            assertThat(rows(statement, "SELECT config_key, config_value FROM sys_app_config"))
                    .containsExactly("remote_config_urls|" + LegacySchemaTakeover.LOCAL_REMOTE_CONFIG);
            assertThat(rows(statement, "SELECT channel, name, enabled, sort FROM sys_notification_config ORDER BY sort"))
                    .containsExactly("bark|Bark|0|10", "feishu|飞书|0|20", "telegram|Telegram|0|30", "gotify|Gotify|0|40");
        }
    }

    /** 类型映射规则，与 db/migration/sqlite/V1__init.sql 开头的说明一致。 */
    static String sqliteType(String mysqlType) {
        if (mysqlType.matches("(tinyint|smallint|int|bigint)(\\(1\\))?( unsigned)?")) {
            return "integer";
        }
        if (mysqlType.equals("json") || mysqlType.equals("text")) {
            return "text";
        }
        if (mysqlType.startsWith("decimal")) {
            return mysqlType.replace("decimal", "numeric");
        }
        if (mysqlType.equals("float")) {
            return "real";
        }
        return mysqlType;
    }

    private static MysqlSchema toSqliteTypes(MysqlSchema mysql) {
        Map<String, MysqlSchema.Column> columns = new TreeMap<>();
        mysql.columns().forEach((name, column) ->
                columns.put(name, new MysqlSchema.Column(sqliteType(column.type()), column.nullable())));
        return new MysqlSchema(mysql.tables(), columns, mysql.uniqueKeys());
    }

    private static MysqlSchema readSqlite(Connection connection) throws SQLException {
        Set<String> tables = new TreeSet<>();
        try (Statement statement = connection.createStatement();
             ResultSet rs = statement.executeQuery("""
                     SELECT name FROM sqlite_master WHERE type = 'table'
                     AND name NOT LIKE 'sqlite_%' AND name <> 'mph_schema_history'""")) {
            while (rs.next()) {
                tables.add(rs.getString(1));
            }
        }
        Map<String, MysqlSchema.Column> columns = new TreeMap<>();
        Set<String> uniqueKeys = new TreeSet<>();
        for (String table : tables) {
            List<String> rowidKey = new ArrayList<>();
            try (PreparedStatement ps = connection.prepareStatement(
                    "SELECT name, type, \"notnull\", pk FROM pragma_table_info(?)")) {
                ps.setString(1, table);
                try (ResultSet rs = ps.executeQuery()) {
                    while (rs.next()) {
                        String type = rs.getString(2).toLowerCase(Locale.ROOT).replace(" ", "");
                        boolean integerKey = rs.getInt(4) > 0 && type.equals("integer");
                        if (integerKey) {
                            rowidKey.add(rs.getString(1));
                        }
                        // INTEGER PRIMARY KEY 是 rowid 别名，不能为空
                        boolean nullable = rs.getInt(3) == 0 && rs.getInt(4) == 0;
                        columns.put(table + "." + rs.getString(1), new MysqlSchema.Column(type, nullable));
                    }
                }
            }
            if (!rowidKey.isEmpty()) {
                uniqueKeys.add(table + "(" + String.join(",", rowidKey) + ")");
            }
            try (PreparedStatement ps = connection.prepareStatement(
                    "SELECT name FROM pragma_index_list(?) WHERE \"unique\" = 1")) {
                ps.setString(1, table);
                try (ResultSet rs = ps.executeQuery()) {
                    while (rs.next()) {
                        uniqueKeys.add(table + "(" + String.join(",", indexColumns(connection, rs.getString(1))) + ")");
                    }
                }
            }
        }
        return new MysqlSchema(tables, columns, uniqueKeys);
    }

    private static List<String> indexColumns(Connection connection, String index) throws SQLException {
        List<String> columns = new ArrayList<>();
        try (PreparedStatement ps = connection.prepareStatement("SELECT name FROM pragma_index_info(?) ORDER BY seqno")) {
            ps.setString(1, index);
            try (ResultSet rs = ps.executeQuery()) {
                while (rs.next()) {
                    columns.add(rs.getString(1));
                }
            }
        }
        return columns;
    }

    private static List<String> rows(Statement statement, String sql) throws SQLException {
        List<String> rows = new ArrayList<>();
        try (ResultSet rs = statement.executeQuery(sql)) {
            int count = rs.getMetaData().getColumnCount();
            while (rs.next()) {
                List<String> values = new ArrayList<>();
                for (int i = 1; i <= count; i++) {
                    values.add(rs.getString(i));
                }
                rows.add(String.join("|", values));
            }
        }
        return rows;
    }
}
