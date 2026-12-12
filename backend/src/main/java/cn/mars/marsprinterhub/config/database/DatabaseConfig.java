package cn.mars.marsprinterhub.config.database;

import com.baomidou.mybatisplus.autoconfigure.ConfigurationCustomizer;
import org.apache.ibatis.mapping.DatabaseIdProvider;
import org.apache.ibatis.mapping.VendorDatabaseIdProvider;
import org.springframework.beans.factory.config.BeanPostProcessor;
import org.springframework.boot.autoconfigure.condition.ConditionalOnProperty;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Configuration;
import org.springframework.core.env.Environment;

import javax.sql.DataSource;
import java.io.IOException;
import java.io.UncheckedIOException;
import java.math.BigDecimal;
import java.nio.file.Files;
import java.nio.file.Path;
import java.time.LocalDateTime;
import java.util.Properties;

/**
 * 数据库方言相关配置。数据库类型由 {@link DatabaseEnvironmentPostProcessor} 写入 {@value DatabaseType#PROPERTY}。
 * <p>
 * Mapper XML 中的方言差异用 {@code databaseId="mysql"} / {@code databaseId="sqlite"} 区分。
 */
@Configuration
public class DatabaseConfig {

    /** 当前数据库类型，未经过 {@link DatabaseEnvironmentPostProcessor} 的测试上下文按 MySQL 处理。 */
    public static DatabaseType currentType(Environment environment) {
        return DatabaseType.parse(environment.getProperty(DatabaseType.PROPERTY, DatabaseType.MYSQL.id()));
    }

    /** MariaDB 与 MySQL 共用一套 SQL。 */
    @Bean
    public DatabaseIdProvider databaseIdProvider() {
        Properties properties = new Properties();
        properties.setProperty("MySQL", DatabaseType.MYSQL.id());
        properties.setProperty("MariaDB", DatabaseType.MYSQL.id());
        properties.setProperty("SQLite", DatabaseType.SQLITE.id());
        VendorDatabaseIdProvider provider = new VendorDatabaseIdProvider();
        provider.setProperties(properties);
        return provider;
    }

    @Configuration
    @ConditionalOnProperty(name = DatabaseType.PROPERTY, havingValue = "sqlite")
    static class SqliteConfig {

        /** SQLite 没有定点小数和日期类型，统一金额精度和时间文本格式。 */
        @Bean
        ConfigurationCustomizer sqliteTypeHandlers() {
            return configuration -> {
                configuration.getTypeHandlerRegistry().register(BigDecimal.class, new SqliteBigDecimalTypeHandler());
                configuration.getTypeHandlerRegistry().register(LocalDateTime.class, new SqliteLocalDateTimeTypeHandler());
            };
        }

        /** 首次连接前创建数据库文件所在目录。 */
        @Bean
        static BeanPostProcessor sqliteDirectoryInitializer(Environment environment) {
            return new BeanPostProcessor() {
                @Override
                public Object postProcessBeforeInitialization(Object bean, String beanName) {
                    if (bean instanceof DataSource) {
                        Path parent = Path.of(environment.getRequiredProperty("mph.sqlite.path")).getParent();
                        try {
                            Files.createDirectories(parent);
                        } catch (IOException e) {
                            throw new UncheckedIOException("无法创建 SQLite 数据目录 " + parent
                                    + "，请检查权限或用 MPH_SQLITE_PATH 指定其他位置", e);
                        }
                    }
                    return bean;
                }
            };
        }
    }
}
