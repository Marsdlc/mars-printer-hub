package cn.mars.marsprinterhub.config.flyway;

import java.sql.Connection;
import java.sql.PreparedStatement;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.TreeMap;
import java.util.TreeSet;
import java.util.regex.Pattern;

/**
 * 用于比对 MySQL 与 SQLite 初始结构：表名、列名、列类型、可空性和唯一索引（含主键）。
 * 列默认值、注释、普通索引和字符集不参与比对，它们不影响程序读写。
 */
record MysqlSchema(Set<String> tables, Map<String, Column> columns, Set<String> uniqueKeys) {

    /** 迁移记录表，不属于业务结构。 */
    static final Set<String> HISTORY_TABLES = Set.of("mph_schema_history");

    private static final Pattern INT_DISPLAY_WIDTH =
            Pattern.compile("^(tinyint|smallint|mediumint|int|bigint)\\(\\d+\\)");

    record Column(String type, boolean nullable) {
        String describe() {
            return type + (nullable ? " NULL" : " NOT NULL");
        }
    }

    /** 读取当前连接所在库的结构，忽略迁移记录表。 */
    static MysqlSchema read(Connection connection) throws SQLException {
        Set<String> tables = new TreeSet<>();
        Map<String, Column> columns = new TreeMap<>();
        Set<String> uniqueKeys = new TreeSet<>();

        try (PreparedStatement ps = connection.prepareStatement("""
                SELECT table_name FROM information_schema.tables
                WHERE table_schema = DATABASE() AND table_type = 'BASE TABLE'""");
             ResultSet rs = ps.executeQuery()) {
            while (rs.next()) {
                tables.add(rs.getString(1).toLowerCase(Locale.ROOT));
            }
        }
        tables.removeAll(HISTORY_TABLES);

        try (PreparedStatement ps = connection.prepareStatement("""
                SELECT table_name, column_name, column_type, is_nullable FROM information_schema.columns
                WHERE table_schema = DATABASE()""");
             ResultSet rs = ps.executeQuery()) {
            while (rs.next()) {
                String table = rs.getString(1).toLowerCase(Locale.ROOT);
                if (tables.contains(table)) {
                    columns.put(table + "." + rs.getString(2).toLowerCase(Locale.ROOT),
                            new Column(normalizeType(rs.getString(3)), "YES".equals(rs.getString(4))));
                }
            }
        }

        Map<String, List<String>> indexColumns = new LinkedHashMap<>();
        try (PreparedStatement ps = connection.prepareStatement("""
                SELECT table_name, index_name, column_name FROM information_schema.statistics
                WHERE table_schema = DATABASE() AND non_unique = 0
                ORDER BY table_name, index_name, seq_in_index""");
             ResultSet rs = ps.executeQuery()) {
            while (rs.next()) {
                String table = rs.getString(1).toLowerCase(Locale.ROOT);
                if (tables.contains(table)) {
                    indexColumns.computeIfAbsent(table + "\0" + rs.getString(2), k -> new ArrayList<>())
                            .add(rs.getString(3).toLowerCase(Locale.ROOT));
                }
            }
        }
        indexColumns.forEach((key, cols) ->
                uniqueKeys.add(key.substring(0, key.indexOf('\0')) + "(" + String.join(",", cols) + ")"));

        return new MysqlSchema(tables, columns, uniqueKeys);
    }

    /** 统一不同 MySQL 版本的类型写法：8.0.19 起整数类型不再显示宽度，只保留 tinyint(1)。 */
    static String normalizeType(String columnType) {
        String type = columnType.toLowerCase(Locale.ROOT).trim();
        if (type.startsWith("tinyint(1)")) {
            return type;
        }
        return INT_DISPLAY_WIDTH.matcher(type).replaceFirst("$1");
    }

    /**
     * 与实际结构比对，返回会导致拒绝启动的差异。实际库中多出的表不算差异，由调用方提示。
     */
    List<String> differencesFrom(MysqlSchema actual) {
        List<String> diffs = new ArrayList<>();
        for (String table : tables) {
            if (!actual.tables.contains(table)) {
                diffs.add("缺少表 " + table);
            }
        }
        columns.forEach((name, expected) -> {
            String table = name.substring(0, name.indexOf('.'));
            if (!actual.tables.contains(table)) {
                return;
            }
            Column found = actual.columns.get(name);
            if (found == null) {
                diffs.add("缺少列 " + name + "（预期 " + expected.describe() + "）");
            } else if (!typeMatches(expected.type, found.type) || expected.nullable != found.nullable) {
                diffs.add("列 " + name + " 不一致：预期 " + expected.describe() + "，实际 " + found.describe());
            }
        });
        actual.columns.forEach((name, found) -> {
            String table = name.substring(0, name.indexOf('.'));
            if (tables.contains(table) && !columns.containsKey(name)) {
                diffs.add("多出列 " + name + "（" + found.describe() + "）");
            }
        });
        for (String key : uniqueKeys) {
            if (!actual.uniqueKeys.contains(key)) {
                diffs.add("缺少唯一索引或主键 " + key);
            }
        }
        for (String key : actual.uniqueKeys) {
            if (tables.contains(key.substring(0, key.indexOf('('))) && !uniqueKeys.contains(key)) {
                diffs.add("多出唯一索引或主键 " + key);
            }
        }
        return diffs;
    }

    /** 实际库中有、预期中没有的表。 */
    Set<String> extraTablesIn(MysqlSchema actual) {
        Set<String> extra = new TreeSet<>(actual.tables);
        extra.removeAll(tables);
        return extra;
    }

    /** MariaDB 将 JSON 存为 longtext，读写方式相同。 */
    private static boolean typeMatches(String expected, String actual) {
        return expected.equals(actual) || ("json".equals(expected) && "longtext".equals(actual));
    }
}
