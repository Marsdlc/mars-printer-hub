package cn.mars.marsprinterhub.config;

import cn.mars.marsprinterhub.config.flyway.LegacySchemaTakeover;
import org.springframework.boot.autoconfigure.flyway.FlywayMigrationStrategy;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Configuration;

/**
 * Flyway 配置。迁移记录写入 {@code mph_schema_history}，v4.0.x 老库由 {@link LegacySchemaTakeover} 接管。
 * 不执行 repair()：校验和不一致或迁移失败时直接停止启动，避免掩盖问题。
 */
@Configuration
public class FlywayConfig {

    @Bean
    public FlywayMigrationStrategy flywayMigrationStrategy() {
        return new LegacySchemaTakeover()::migrate;
    }
}
