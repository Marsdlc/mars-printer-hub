package cn.mars.marsprinterhub.config.flyway;

import org.flywaydb.core.Flyway;
import org.springframework.jdbc.datasource.DriverManagerDataSource;
import org.testcontainers.containers.MySQLContainer;

import javax.sql.DataSource;
import java.sql.Connection;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.sql.Statement;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.atomic.AtomicInteger;

/** 测试共用一个临时 MySQL 8 容器，每个用例使用独立的库。 */
final class MysqlTestDatabases {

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

    private static org.flywaydb.core.api.configuration.FluentConfiguration configure(DataSource dataSource) {
        return Flyway.configure()
                .dataSource(dataSource)
                .table("mph_schema_history")
                .locations("classpath:db/migration/mysql")
                .baselineOnMigrate(false);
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
}
