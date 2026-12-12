package cn.mars.marsprinterhub.config.flyway;

import org.flywaydb.core.Flyway;
import org.springframework.core.io.ClassPathResource;
import org.springframework.core.io.support.EncodedResource;
import org.springframework.jdbc.datasource.DriverManagerDataSource;
import org.springframework.jdbc.datasource.init.ScriptUtils;
import org.testcontainers.containers.MySQLContainer;

import javax.sql.DataSource;
import java.nio.charset.StandardCharsets;
import java.sql.Connection;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.sql.Statement;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.atomic.AtomicInteger;

/** 测试共用一个临时 MySQL 8 容器，每个用例使用独立的库。 */
final class MysqlTestDatabases {

    static final String LEGACY_V34_SNAPSHOT = "legacy/mysql-v34-schema.sql";

    private static final AtomicInteger COUNTER = new AtomicInteger();
    private static MySQLContainer<?> container;

    private MysqlTestDatabases() {
    }

    private static synchronized MySQLContainer<?> container() {
        if (container == null) {
            container = new MySQLContainer<>("mysql:8.0").withUsername("root").withPassword("test");
            container.start();
        }
        return container;
    }

    /** 创建一个空库。 */
    static DataSource newDatabase() throws SQLException {
        MySQLContainer<?> mysql = container();
        String name = "mph_test_" + COUNTER.incrementAndGet();
        try (Connection connection = dataSource(mysql, "").getConnection();
             Statement statement = connection.createStatement()) {
            statement.execute("CREATE DATABASE " + name);
        }
        return dataSource(mysql, name);
    }

    private static DataSource dataSource(MySQLContainer<?> mysql, String database) {
        String url = "jdbc:mysql://" + mysql.getHost() + ":" + mysql.getMappedPort(MySQLContainer.MYSQL_PORT)
                + "/" + database + "?useSSL=false&allowPublicKeyRetrieval=true";
        return new DriverManagerDataSource(url, mysql.getUsername(), mysql.getPassword());
    }

    /** 与 application.yml 中的 spring.flyway 配置一致。 */
    static Flyway flyway(DataSource dataSource) {
        return configure(dataSource).load();
    }

    /** 只迁移到 V1，即接管基线。 */
    static Flyway flywayToBaseline(DataSource dataSource) {
        return configure(dataSource).target("1").load();
    }

    private static org.flywaydb.core.api.configuration.FluentConfiguration configure(DataSource dataSource) {
        return Flyway.configure()
                .dataSource(dataSource)
                .table("mph_schema_history")
                .locations("classpath:db/migration/mysql")
                .baselineOnMigrate(false);
    }

    static void runScript(DataSource dataSource, String classpathResource) throws SQLException {
        try (Connection connection = dataSource.getConnection()) {
            ScriptUtils.executeSqlScript(connection,
                    new EncodedResource(new ClassPathResource(classpathResource), StandardCharsets.UTF_8));
        }
    }

    static void execute(DataSource dataSource, String... sql) throws SQLException {
        try (Connection connection = dataSource.getConnection();
             Statement statement = connection.createStatement()) {
            for (String s : sql) {
                statement.execute(s);
            }
        }
    }

    /** 查询结果逐行拼成字符串，便于整体断言。 */
    static List<String> query(DataSource dataSource, String sql) throws SQLException {
        List<String> rows = new ArrayList<>();
        try (Connection connection = dataSource.getConnection();
             Statement statement = connection.createStatement();
             ResultSet rs = statement.executeQuery(sql)) {
            int count = rs.getMetaData().getColumnCount();
            while (rs.next()) {
                StringBuilder row = new StringBuilder();
                for (int i = 1; i <= count; i++) {
                    if (i > 1) {
                        row.append(" | ");
                    }
                    row.append(rs.getString(i));
                }
                rows.add(row.toString());
            }
        }
        return rows;
    }

    /**
     * 完整结构描述：表选项、列（顺序、类型、可空、默认值、附加属性、排序规则、注释）和全部索引。
     * 比接管校验更严格，用于确认 V1__init 与旧迁移链等价。迁移记录表不计入。
     */
    static List<String> fullStructure(DataSource dataSource) throws SQLException {
        List<String> lines = new ArrayList<>();
        String excluded = "('flyway_schema_history', 'mph_schema_history')";
        lines.addAll(query(dataSource, """
                SELECT table_name, engine, create_options, table_collation, table_comment
                FROM information_schema.tables
                WHERE table_schema = DATABASE() AND table_name NOT IN %s
                ORDER BY table_name""".formatted(excluded)));
        lines.addAll(query(dataSource, """
                SELECT table_name, ordinal_position, column_name, column_type, is_nullable, column_default,
                       extra, character_set_name, collation_name, column_comment
                FROM information_schema.columns
                WHERE table_schema = DATABASE() AND table_name NOT IN %s
                ORDER BY table_name, ordinal_position""".formatted(excluded)));
        lines.addAll(query(dataSource, """
                SELECT table_name, index_name, non_unique, index_type,
                       GROUP_CONCAT(column_name ORDER BY seq_in_index)
                FROM information_schema.statistics
                WHERE table_schema = DATABASE() AND table_name NOT IN %s
                GROUP BY table_name, index_name, non_unique, index_type
                ORDER BY table_name, index_name""".formatted(excluded)));
        return lines;
    }
}
