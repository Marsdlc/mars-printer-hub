package cn.mars.marsprinterhub.persistence;

import cn.mars.marsprinterhub.exception.BusinessException;
import cn.mars.marsprinterhub.service.DatabaseBackupService;
import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.core.env.Environment;
import org.springframework.boot.test.context.SpringBootTest;
import org.springframework.test.context.DynamicPropertyRegistry;
import org.springframework.test.context.DynamicPropertySource;
import org.testcontainers.containers.MySQLContainer;
import org.testcontainers.junit.jupiter.Container;
import org.testcontainers.junit.jupiter.Testcontainers;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

/** 临时 MySQL 8 容器，本机没有 Docker 时跳过。 */
@Tag("mysql")
@Testcontainers(disabledWithoutDocker = true)
@SpringBootTest(classes = AbstractPersistenceTest.PersistenceConfig.class, properties = "mph.db.type=mysql")
class MysqlPersistenceTest extends AbstractPersistenceTest {

    @Container
    static final MySQLContainer<?> MYSQL = new MySQLContainer<>("mysql:8.0");

    @DynamicPropertySource
    static void datasource(DynamicPropertyRegistry registry) {
        registry.add("spring.datasource.url", () -> MYSQL.getJdbcUrl() + "?useSSL=false&allowPublicKeyRetrieval=true");
        registry.add("spring.datasource.username", MYSQL::getUsername);
        registry.add("spring.datasource.password", MYSQL::getPassword);
    }

    /** MySQL 由数据库工具备份，应用不提供下载。 */
    @Test
    void backupDownloadIsSqliteOnly(@Autowired Environment environment) {
        DatabaseBackupService service = new DatabaseBackupService(jdbc, environment);
        assertThat(service.getInfo()).isEqualTo(new DatabaseBackupService.DatabaseInfoVO("mysql", false));
        assertThatThrownBy(() -> service.withSnapshot((snapshot, filename) -> {
        })).isInstanceOf(BusinessException.class).hasMessageContaining("mysqldump");
    }
}
