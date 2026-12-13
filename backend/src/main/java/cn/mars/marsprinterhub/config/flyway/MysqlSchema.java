package cn.mars.marsprinterhub.config.flyway;

import org.springframework.core.io.ClassPathResource;

import java.io.IOException;
import java.nio.charset.StandardCharsets;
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
 * 接管时校验 MySQL V1 基线，测试中也用于对比 SQLite 结构。检查表名、列名、列类型、可空性和唯一索引（含主键）。
 * 不比较普通索引、注释和字符集。
 */
record MysqlSchema(Set<String> tables, Map<String, Column> columns, Set<String> uniqueKeys) {

    /** 迁移记录表，不属于业务结构。 */
    static final String LEGACY_HISTORY = "flyway_schema_history";
    private static final Set<String> HISTORY_TABLES = Set.of("mph_schema_history", LEGACY_HISTORY);

    private static final Pattern INT_DISPLAY_WIDTH =
            Pattern.compile("^(tinyint|smallint|mediumint|int|bigint)\\(\\d+\\)");

    record Column(String type, boolean nullable) {
        String describe() {
            return type + (nullable ? " NULL" : " NOT NULL");
        }
    }

    /** 固定为已发布的 V1，后续迁移由 Flyway 在接管之后执行。 */
    static MysqlSchema baseline() {
        Set<String> tables = new TreeSet<>();
        Map<String, Column> columns = new TreeMap<>();
        Set<String> uniqueKeys = new TreeSet<>();
        try {
            var resource = new ClassPathResource("db/schema/mysql-v1.schema");
            for (String line : resource.getContentAsString(StandardCharsets.UTF_8).lines().toList()) {
                if (line.isBlank() || line.startsWith("#")) {
                    continue;
                }
                String[] parts = line.split(" ", 3);
                switch (parts[0]) {
                    case "table" -> tables.add(parts[1]);
                    case "unique" -> uniqueKeys.add(parts[1]);
                    case "column" -> {
                        boolean nullable = !parts[2].endsWith(" NOT NULL");
                        String type = parts[2].replaceFirst(" (NOT )?NULL$", "");
                        columns.put(parts[1], new Column(type, nullable));
                    }
                    default -> throw new IllegalStateException("无法识别的基线结构：" + line);
                }
            }
        } catch (IOException e) {
            throw new IllegalStateException("读取 MySQL V1 基线失败", e);
        }
        return new MysqlSchema(tables, columns, uniqueKeys);
    }

    /** 读取当前连接所在库的结构，忽略迁移记录表。 */
    static MysqlSchema read(Connection connection) throws SQLException {
        return read(connection, null);
    }

    /** 接管时忽略有默认值或允许 NULL 的扩展列。索引仍须单独检查。 */
    static MysqlSchema read(Connection connection, MysqlSchema target) throws SQLException {
        Set<String> tables = new TreeSet<>();
        Map<String, Column> columns = new TreeMap<>();
        Set<String> uniqueKeys = new TreeSet<>();

        try (PreparedStatement ps = connection.prepareStatement("""
                SELECT table_name FROM information_schema.tables
                WHERE table_schema = DATABASE() AND table_type = 'BASE TABLE'""");
             ResultSet rs = ps.executeQuery()) {
            while (rs.next()) {
                tables.add(rs.getString(1));
            }
        }
        tables.removeAll(HISTORY_TABLES);

        try (PreparedStatement ps = connection.prepareStatement("""
                SELECT table_name, column_name, column_type, is_nullable, column_default FROM information_schema.columns
                WHERE table_schema = DATABASE()""");
             ResultSet rs = ps.executeQuery()) {
            while (rs.next()) {
                String table = rs.getString(1);
                if (tables.contains(table)) {
                    String name = table + "." + rs.getString(2).toLowerCase(Locale.ROOT);
                    boolean nullable = "YES".equals(rs.getString(4));
                    if (target != null && !target.columns.containsKey(name) && (nullable || rs.getObject(5) != null)) {
                        continue;
                    }
                    columns.put(name, new Column(normalizeType(rs.getString(3)), nullable));
                }
            }
        }

        Map<String, List<String>> indexColumns = new LinkedHashMap<>();
        try (PreparedStatement ps = connection.prepareStatement("""
                SELECT table_name, index_name, column_name, sub_part FROM information_schema.statistics
                WHERE table_schema = DATABASE() AND non_unique = 0
                ORDER BY table_name, index_name, seq_in_index""");
             ResultSet rs = ps.executeQuery()) {
            while (rs.next()) {
                String table = rs.getString(1);
                if (tables.contains(table)) {
                    String name = rs.getString(3);
                    String column = name == null ? "<表达式>" : name.toLowerCase(Locale.ROOT);
                    if (rs.getObject(4) != null) {
                        column += "(" + rs.getInt(4) + ")";
                    }
                    indexColumns.computeIfAbsent(table + "\0" + rs.getString(2), k -> new ArrayList<>()).add(column);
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

    List<String> legacyDifferences(Connection connection, MysqlSchema actual) throws SQLException {
        List<String> diffs = differencesFrom(actual);
        try (PreparedStatement ps = connection.prepareStatement("""
                SELECT table_name FROM information_schema.tables
                WHERE table_schema = DATABASE() AND (engine IS NULL OR engine <> 'InnoDB')""");
             ResultSet rs = ps.executeQuery()) {
            while (rs.next()) {
                if (tables.contains(rs.getString(1))) {
                    diffs.add("业务表必须使用 InnoDB：" + rs.getString(1));
                }
            }
        }
        // 一般唯一索引不能代替主键，丢失自增属性也会导致新记录无法插入。
        try (PreparedStatement ps = connection.prepareStatement("""
                SELECT table_name, column_name FROM information_schema.columns
                WHERE table_schema = DATABASE() AND (
                    (column_name = 'id' AND (column_key <> 'PRI' OR extra NOT LIKE '%auto_increment%'))
                    OR (table_name = 'sys_app_config' AND column_name = 'config_key' AND column_key <> 'PRI')
                )"""); ResultSet rs = ps.executeQuery()) {
            while (rs.next()) {
                String name = rs.getString(1) + "." + rs.getString(2);
                if (columns.containsKey(name)) {
                    diffs.add("主键或自增属性不一致：" + name);
                }
            }
        }
        return diffs;
    }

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
