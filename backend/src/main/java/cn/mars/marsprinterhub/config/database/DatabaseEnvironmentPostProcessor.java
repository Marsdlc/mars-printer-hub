package cn.mars.marsprinterhub.config.database;

import org.apache.commons.logging.Log;
import org.springframework.boot.SpringApplication;
import org.springframework.boot.env.EnvironmentPostProcessor;
import org.springframework.boot.logging.DeferredLogFactory;
import org.springframework.core.Ordered;
import org.springframework.core.env.ConfigurableEnvironment;
import org.springframework.core.env.MapPropertySource;

import java.nio.file.Path;
import java.util.LinkedHashMap;
import java.util.Map;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * 在启动前根据 {@code MPH_DB_TYPE}（sqlite / mysql，默认 sqlite）补齐数据源和 Flyway 配置。
 * <ul>
 *   <li>未设置 {@code MPH_DB_TYPE}，但 {@code SPRING_DATASOURCE_URL} 是 MySQL / MariaDB 地址时判定为 MySQL，
 *       避免沿用旧配置升级的用户被切换到空的 SQLite 库。</li>
 *   <li>SQLite 文件默认 {@value #DEFAULT_SQLITE_PATH}，可用 {@code MPH_SQLITE_PATH} 覆盖。</li>
 *   <li>显式选择 SQLite 却配置了数据源地址时拒绝启动，避免误用。</li>
 * </ul>
 * 运行在配置文件加载之后，所以也能读取外部配置文件中的数据源地址。
 */
public class DatabaseEnvironmentPostProcessor implements EnvironmentPostProcessor, Ordered {

    static final String DB_TYPE_PROPERTY = DatabaseType.PROPERTY;
    static final String SQLITE_PATH_PROPERTY = "mph.sqlite.path";
    static final String DEFAULT_SQLITE_PATH = "/data/mars-printer-hub.db";
    static final String DEFAULT_MYSQL_URL = "jdbc:mysql://localhost:3306/mars_printer_hub";
    static final String DEFAULT_MYSQL_USERNAME = "printer_hub";
    static final String SQLITE_DRIVER = "org.sqlite.JDBC";
    static final String MYSQL_DRIVER = "com.mysql.cj.jdbc.Driver";

    /**
     * SQLite 连接参数，均为 xerial sqlite-jdbc 的配置项。
     * 时间按本地时间存为文本，格式与 V1__init 中的默认值一致，便于范围查询按字符串比较。
     */
    static final String SQLITE_URL_PARAMETERS = "journal_mode=WAL&busy_timeout=5000&foreign_keys=true"
            + "&synchronous=FULL&transaction_mode=IMMEDIATE"
            + "&date_class=TEXT&date_string_format=yyyy-MM-dd HH:mm:ss.SSS";

    private static final Pattern JDBC_HOST_DB = Pattern.compile("^jdbc:[a-z]+://([^/?]*)/?([^?;]*)");

    private final Log log;

    public DatabaseEnvironmentPostProcessor(DeferredLogFactory logFactory) {
        this.log = logFactory.getLog(DatabaseEnvironmentPostProcessor.class);
    }

    /** 在 ConfigDataEnvironmentPostProcessor 之后运行。 */
    @Override
    public int getOrder() {
        return Ordered.LOWEST_PRECEDENCE;
    }

    @Override
    public void postProcessEnvironment(ConfigurableEnvironment environment, SpringApplication application) {
        Map<String, Object> forced = new LinkedHashMap<>();
        Map<String, Object> defaults = new LinkedHashMap<>();
        String summary = resolve(environment.getProperty(DB_TYPE_PROPERTY),
                environment.getProperty("spring.datasource.url"),
                environment.getProperty(SQLITE_PATH_PROPERTY),
                forced, defaults);
        environment.getPropertySources().addFirst(new MapPropertySource("mphDatabase", forced));
        environment.getPropertySources().addLast(new MapPropertySource("mphDatabaseDefaults", defaults));
        log.info("存储：" + summary);
    }

    /**
     * 计算数据库配置。{@code forced} 覆盖用户配置，{@code defaults} 仅在用户未配置时生效。
     *
     * @return 启动日志中的存储说明，不含密码
     */
    static String resolve(String configuredType, String datasourceUrl, String sqlitePath,
                          Map<String, Object> forced, Map<String, Object> defaults) {
        boolean hasUrl = datasourceUrl != null && !datasourceUrl.isBlank();
        DatabaseType type;
        if (configuredType != null && !configuredType.isBlank()) {
            type = DatabaseType.parse(configuredType);
        } else if (hasUrl && isMysqlUrl(datasourceUrl)) {
            type = DatabaseType.MYSQL;
        } else if (hasUrl) {
            throw new IllegalStateException("无法从 SPRING_DATASOURCE_URL 判断数据库类型。MySQL 请使用 jdbc:mysql:// 地址；"
                    + "SQLite 请删除 SPRING_DATASOURCE_URL，并用 MPH_SQLITE_PATH 指定数据库文件。");
        } else {
            type = DatabaseType.SQLITE;
        }

        forced.put(DB_TYPE_PROPERTY, type.id());
        forced.put("spring.flyway.locations", type.migrationLocation());

        if (type == DatabaseType.SQLITE) {
            if (hasUrl) {
                throw new IllegalStateException("MPH_DB_TYPE=sqlite 时不能同时设置 SPRING_DATASOURCE_URL。"
                        + "如需继续使用 MySQL，请设置 MPH_DB_TYPE=mysql；SQLite 数据库文件用 MPH_SQLITE_PATH 指定。");
            }
            Path path = Path.of(sqlitePath == null || sqlitePath.isBlank() ? DEFAULT_SQLITE_PATH : sqlitePath)
                    .toAbsolutePath().normalize();
            forced.put(SQLITE_PATH_PROPERTY, path.toString());
            forced.put("spring.datasource.url", "jdbc:sqlite:" + path + "?" + SQLITE_URL_PARAMETERS);
            forced.put("spring.datasource.driver-class-name", SQLITE_DRIVER);
            forced.put("spring.datasource.username", "");
            forced.put("spring.datasource.password", "");
            // SQLite 同一时间只有一个写连接，连接多了只会增加等待
            defaults.put("spring.datasource.hikari.maximum-pool-size", 4);
            return "SQLite (" + path + ")";
        }

        defaults.put("spring.datasource.url", DEFAULT_MYSQL_URL);
        defaults.put("spring.datasource.driver-class-name", MYSQL_DRIVER);
        defaults.put("spring.datasource.username", DEFAULT_MYSQL_USERNAME);
        return "MySQL (" + describeMysqlUrl(hasUrl ? datasourceUrl : DEFAULT_MYSQL_URL) + ")";
    }

    static boolean isMysqlUrl(String url) {
        String trimmed = url.trim();
        return trimmed.startsWith("jdbc:mysql:") || trimmed.startsWith("jdbc:mariadb:");
    }

    /** 只输出主机和库名，不输出参数（可能含密码）。 */
    static String describeMysqlUrl(String url) {
        Matcher matcher = JDBC_HOST_DB.matcher(url.trim());
        if (!matcher.find()) {
            return "地址格式无法识别";
        }
        String hosts = matcher.group(1);
        int at = hosts.lastIndexOf('@');
        if (at >= 0) {
            hosts = hosts.substring(at + 1);
        }
        return hosts + "/" + matcher.group(2);
    }
}
