package cn.mars.marsprinterhub.persistence;

import cn.mars.marsprinterhub.model.entity.Ams;
import cn.mars.marsprinterhub.model.entity.OrderInfo;
import com.baomidou.mybatisplus.core.toolkit.Wrappers;
import cn.mars.marsprinterhub.service.DatabaseBackupService;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.core.env.Environment;
import org.springframework.boot.test.context.SpringBootTest;
import org.sqlite.SQLiteConfig;
import org.sqlite.SQLiteConnection;

import java.math.BigDecimal;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardCopyOption;
import java.sql.Connection;
import java.sql.DriverManager;
import java.sql.ResultSet;
import java.sql.Statement;
import java.util.Date;
import java.util.Map;
import java.util.concurrent.atomic.AtomicReference;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;

/** SQLite 文件放在 target 下的临时目录，目录由应用在首次连接前创建。 */
@SpringBootTest(classes = AbstractPersistenceTest.PersistenceConfig.class, properties = {
        "mph.db.type=sqlite",
        "mph.sqlite.path=target/test-sqlite/${random.uuid}/persistence.db"
})
class SqlitePersistenceTest extends AbstractPersistenceTest {

    private static final String TIME_TEXT = "\\d{4}-\\d{2}-\\d{2} \\d{2}:\\d{2}:\\d{2}\\.\\d{3}";

    /** 程序写入和数据库默认值使用同一种本地时间文本，范围查询才能按字符串比较。 */
    @Test
    void timesAreStoredAsLocalTextInOneFormat() {
        amsMapper.insertIfMissing(userId, userId, 0);
        Ams ams = amsMapper.selectOne(Wrappers.<Ams>lambdaQuery().eq(Ams::getPrinterId, userId));
        assertThat(ams.getCreateTime()).isCloseTo(new Date(), 120_000);

        OrderInfo order = new OrderInfo();
        order.setUserId(userId);
        order.setMaterialCost(new BigDecimal("12.34"));
        order.setStartTime(new Date());
        orderMapper.insert(order);

        Map<String, Object> raw = jdbc.queryForMap("""
                SELECT typeof(create_time) AS t, create_time, start_time,
                       typeof(material_cost) AS m, typeof(images) AS j
                FROM order_info WHERE id = ?""", order.getId());
        assertThat(raw.get("t")).isEqualTo("text");
        assertThat((String) raw.get("create_time")).matches(TIME_TEXT);
        assertThat((String) raw.get("start_time")).matches(TIME_TEXT);
        assertThat(raw.get("m")).isEqualTo("real");
        assertThat(raw.get("j")).isEqualTo("null");
        assertThat(jdbc.queryForObject("SELECT create_time FROM ams WHERE id = ?", String.class, ams.getId()))
                .matches(TIME_TEXT);
    }

    @Test
    void connectionUsesWalAndImmediateTransactions() throws Exception {
        try (Connection connection = jdbc.getDataSource().getConnection()) {
            SQLiteConfig config = connection.unwrap(SQLiteConnection.class).getDatabase().getConfig();
            assertThat(config.getTransactionMode()).isEqualTo(SQLiteConfig.TransactionMode.IMMEDIATE);
        }
        assertThat(jdbc.queryForObject("PRAGMA journal_mode", String.class)).isEqualToIgnoringCase("wal");
        assertThat(jdbc.queryForObject("PRAGMA busy_timeout", Integer.class)).isEqualTo(5000);
        assertThat(jdbc.queryForObject("PRAGMA foreign_keys", Integer.class)).isEqualTo(1);
        assertThat(jdbc.queryForObject("PRAGMA synchronous", Integer.class)).isEqualTo(2);
    }

    /** 备份是可单独打开的一致性快照，包含刚提交的数据，用完即删除。 */
    @Test
    void backupIsConsistentSnapshotAndTemporaryFileIsRemoved(@Autowired Environment environment)
            throws Exception {
        OrderInfo order = new OrderInfo();
        order.setUserId(userId);
        order.setMaterialCost(new BigDecimal("56.78"));
        orderMapper.insert(order);

        DatabaseBackupService service = new DatabaseBackupService(jdbc, environment);
        assertThat(service.getInfo()).isEqualTo(new DatabaseBackupService.DatabaseInfoVO("sqlite", true));

        AtomicReference<Path> seen = new AtomicReference<>();
        Path copy = Files.createTempFile(Path.of("target"), "backup-", ".db");
        service.withSnapshot((snapshot, filename) -> {
            seen.set(snapshot);
            assertThat(filename).matches("mars-printer-hub-\\d{8}-\\d{6}\\.db");
            Files.copy(snapshot, copy, StandardCopyOption.REPLACE_EXISTING);
        });
        try (Connection backup = DriverManager.getConnection("jdbc:sqlite:file:" + copy + "?mode=ro");
             Statement statement = backup.createStatement()) {
            try (ResultSet rs = statement.executeQuery("PRAGMA integrity_check")) {
                assertThat(rs.next()).isTrue();
                assertThat(rs.getString(1)).isEqualTo("ok");
            }
            try (ResultSet rs = statement.executeQuery(
                    "SELECT material_cost FROM order_info WHERE id = " + order.getId())) {
                assertThat(rs.next()).isTrue();
                assertThat(rs.getBigDecimal(1)).isEqualByComparingTo("56.78");
            }
            try (ResultSet rs = statement.executeQuery("SELECT count(*) FROM mph_schema_history WHERE success = 1")) {
                assertThat(rs.next()).isTrue();
                assertThat(rs.getInt(1)).isPositive();
            }
        } finally {
            Files.deleteIfExists(copy);
        }
        assertThat(seen.get()).isNotNull();
        assertThat(Files.exists(seen.get().getParent())).isFalse();

        // 读取失败时同样清理临时文件，且不影响下一次备份。
        assertThatThrownBy(() -> service.withSnapshot((snapshot, filename) -> {
            seen.set(snapshot);
            throw new IllegalStateException("synthetic failure");
        })).isInstanceOf(IllegalStateException.class);
        assertThat(Files.exists(seen.get().getParent())).isFalse();
        service.withSnapshot((snapshot, filename) -> assertThat(Files.size(snapshot)).isPositive());
    }
}
