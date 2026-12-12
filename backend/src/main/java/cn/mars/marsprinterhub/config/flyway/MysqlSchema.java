package cn.mars.marsprinterhub.config.flyway;

import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStream;
import java.io.InputStreamReader;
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
 * 接管老库时比对的 MySQL 结构：表名、列名、列类型、可空性和唯一索引（含主键）。
 * <p>
 * 列默认值、注释、普通索引和字符集不参与比对，它们不影响程序读写。
 * 预期结构保存在 {@link #MANIFEST}，描述 V1__init 执行后、也就是接管基线的结构，测试保证两者一致。
 * 新增迁移不改变基线，不要因此重新生成清单。
 */
public record MysqlSchema(Set<String> tables, Map<String, Column> columns, Set<String> uniqueKeys) {

    /** 预期结构清单，classpath 资源。 */
    public static final String MANIFEST = "db/schema/mysql-v1.schema";

    /** 迁移记录表，不属于业务结构。 */
    static final Set<String> HISTORY_TABLES = Set.of("flyway_schema_history", "mph_schema_history");

    private static final Pattern INT_DISPLAY_WIDTH =
            Pattern.compile("^(tinyint|smallint|mediumint|int|bigint)\\(\\d+\\)");

    public record Column(String type, boolean nullable) {
        String describe() {
            return type + (nullable ? " NULL" : " NOT NULL");
        }
    }

    /** 读取当前连接所在库的结构，忽略迁移记录表。 */
    public static MysqlSchema read(Connection connection) throws SQLException {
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

    /** 读取预期结构清单。 */
    public static MysqlSchema loadManifest() {
        try (InputStream in = MysqlSchema.class.getClassLoader().getResourceAsStream(MANIFEST)) {
            if (in == null) {
                throw new IllegalStateException("缺少结构清单 " + MANIFEST);
            }
            return parse(new BufferedReader(new InputStreamReader(in, StandardCharsets.UTF_8)).lines().toList());
        } catch (IOException e) {
            throw new IllegalStateException("读取结构清单失败 " + MANIFEST, e);
        }
    }

    static MysqlSchema parse(List<String> lines) {
        Set<String> tables = new TreeSet<>();
        Map<String, Column> columns = new TreeMap<>();
        Set<String> uniqueKeys = new TreeSet<>();
        for (String raw : lines) {
            String line = raw.strip();
            if (line.isEmpty() || line.startsWith("#")) {
                continue;
            }
            String[] parts = line.split(" ", 2);
            switch (parts[0]) {
                case "table" -> tables.add(parts[1]);
                case "unique" -> uniqueKeys.add(parts[1]);
                case "column" -> {
                    // column <table.column> <type...> NULL|NOT NULL
                    String rest = parts[1];
                    int space = rest.indexOf(' ');
                    String name = rest.substring(0, space);
                    String def = rest.substring(space + 1);
                    boolean notNull = def.endsWith(" NOT NULL");
                    String type = def.substring(0, def.length() - (notNull ? " NOT NULL".length() : " NULL".length()));
                    columns.put(name, new Column(type, !notNull));
                }
                default -> throw new IllegalStateException("无法识别的结构清单行：" + raw);
            }
        }
        return new MysqlSchema(tables, columns, uniqueKeys);
    }

    /** 输出为结构清单格式，按名称排序，便于在版本控制中比对。 */
    public String format() {
        StringBuilder sb = new StringBuilder();
        sb.append("# 由 MysqlInitSchemaTest 根据 db/migration/mysql/V1__init.sql 生成，请勿手改。\n");
        sb.append("# 接管基线 V1 的结构，用于校验从 v4.0.x 接管的老库。新增迁移不改变本文件。\n");
        for (String table : tables) {
            sb.append("\ntable ").append(table).append('\n');
            columns.forEach((name, column) -> {
                if (name.startsWith(table + ".")) {
                    sb.append("column ").append(name).append(' ').append(column.describe()).append('\n');
                }
            });
            for (String key : uniqueKeys) {
                if (key.startsWith(table + "(")) {
                    sb.append("unique ").append(key).append('\n');
                }
            }
        }
        return sb.toString();
    }

    /**
     * 与实际结构比对，返回会导致拒绝启动的差异。实际库中多出的表不算差异，由调用方提示。
     */
    public List<String> differencesFrom(MysqlSchema actual) {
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
    public Set<String> extraTablesIn(MysqlSchema actual) {
        Set<String> extra = new TreeSet<>(actual.tables);
        extra.removeAll(tables);
        return extra;
    }

    /** MariaDB 将 JSON 存为 longtext，读写方式相同。 */
    private static boolean typeMatches(String expected, String actual) {
        return expected.equals(actual) || ("json".equals(expected) && "longtext".equals(actual));
    }
}
