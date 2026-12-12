package cn.mars.marsprinterhub.config;

import cn.mars.marsprinterhub.config.database.DatabaseConfig;
import cn.mars.marsprinterhub.config.database.DatabaseType;
import cn.mars.marsprinterhub.config.flyway.LegacySchemaTakeover;
import org.springframework.boot.autoconfigure.flyway.FlywayMigrationStrategy;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Configuration;
import org.springframework.core.env.Environment;

/**
 * Flyway 配置。迁移记录写入 {@code mph_schema_history}，v4.0.x 老库由 {@link LegacySchemaTakeover} 接管。
 * 接管只针对 MySQL，SQLite 总是新库，直接执行迁移。
 * 不执行 repair()：校验和不一致或迁移失败时直接停止启动，避免掩盖问题。
 */
@Configuration
public class FlywayConfig {

    @Bean
    public FlywayMigrationStrategy flywayMigrationStrategy(Environment environment) {
        if (DatabaseConfig.currentType(environment) == DatabaseType.SQLITE) {
            return flyway -> flyway.migrate();
        }
        return new LegacySchemaTakeover()::migrate;
    }
}
