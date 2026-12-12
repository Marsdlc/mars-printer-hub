package cn.mars.marsprinterhub.persistence;

import cn.mars.marsprinterhub.config.FlywayConfig;
import cn.mars.marsprinterhub.config.MyBatisPlusConfig;
import cn.mars.marsprinterhub.config.database.AuditTimeMetaObjectHandler;
import cn.mars.marsprinterhub.config.database.DatabaseConfig;
import com.baomidou.mybatisplus.autoconfigure.MybatisPlusAutoConfiguration;
import org.springframework.boot.SpringBootConfiguration;
import org.springframework.boot.autoconfigure.ImportAutoConfiguration;
import org.springframework.boot.autoconfigure.flyway.FlywayAutoConfiguration;
import org.springframework.boot.autoconfigure.jdbc.DataSourceAutoConfiguration;
import org.springframework.boot.autoconfigure.jdbc.DataSourceTransactionManagerAutoConfiguration;
import org.springframework.boot.autoconfigure.jdbc.JdbcTemplateAutoConfiguration;
import org.springframework.boot.autoconfigure.transaction.TransactionAutoConfiguration;
import org.springframework.context.annotation.Import;

/** 只装载数据源、Flyway 和 MyBatis-Plus，不需要 Redis 或打印机。 */
@SpringBootConfiguration
@ImportAutoConfiguration({
        DataSourceAutoConfiguration.class, DataSourceTransactionManagerAutoConfiguration.class,
        TransactionAutoConfiguration.class, JdbcTemplateAutoConfiguration.class,
        FlywayAutoConfiguration.class, MybatisPlusAutoConfiguration.class
})
@Import({DatabaseConfig.class, MyBatisPlusConfig.class, FlywayConfig.class, AuditTimeMetaObjectHandler.class})
public class PersistenceTestApplication {
}
