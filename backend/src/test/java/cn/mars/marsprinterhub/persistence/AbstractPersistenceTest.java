package cn.mars.marsprinterhub.persistence;

import cn.mars.marsprinterhub.config.FlywayConfig;
import cn.mars.marsprinterhub.config.MyBatisPlusConfig;
import cn.mars.marsprinterhub.config.database.AuditTimeMetaObjectHandler;
import cn.mars.marsprinterhub.config.database.DatabaseConfig;
import cn.mars.marsprinterhub.mapper.*;
import cn.mars.marsprinterhub.model.entity.*;
import com.baomidou.mybatisplus.core.conditions.query.QueryWrapper;
import com.baomidou.mybatisplus.core.toolkit.Wrappers;
import com.baomidou.mybatisplus.autoconfigure.MybatisPlusAutoConfiguration;
import com.baomidou.mybatisplus.extension.plugins.pagination.Page;
import jakarta.annotation.Resource;
import org.junit.jupiter.api.Test;
import org.springframework.boot.SpringBootConfiguration;
import org.springframework.boot.autoconfigure.ImportAutoConfiguration;
import org.springframework.boot.autoconfigure.flyway.FlywayAutoConfiguration;
import org.springframework.boot.autoconfigure.jdbc.DataSourceAutoConfiguration;
import org.springframework.boot.autoconfigure.jdbc.DataSourceTransactionManagerAutoConfiguration;
import org.springframework.boot.autoconfigure.jdbc.JdbcTemplateAutoConfiguration;
import org.springframework.boot.autoconfigure.transaction.TransactionAutoConfiguration;
import org.springframework.context.annotation.Import;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.transaction.support.TransactionTemplate;

import java.math.BigDecimal;
import java.time.LocalDateTime;
import java.time.ZoneId;
import java.util.ArrayList;
import java.util.Date;
import java.util.List;
import java.util.UUID;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.concurrent.atomic.AtomicLong;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * 两种数据库共用的持久层测试：方言 SQL、类型读写、时间填充、分页和并发写入。数据均为合成数据。
 * 子类负责提供数据库，见 {@link SqlitePersistenceTest} 和 {@link MysqlPersistenceTest}。
 */
abstract class AbstractPersistenceTest {

    /**
     * 只装载数据源、Flyway 和 MyBatis-Plus，不需要 Redis 或打印机。
     * 嵌套在测试类中，整应用测试的组件扫描会自动排除它。
     */
    @SpringBootConfiguration(proxyBeanMethods = false)
    @ImportAutoConfiguration({
            DataSourceAutoConfiguration.class, DataSourceTransactionManagerAutoConfiguration.class,
            TransactionAutoConfiguration.class, JdbcTemplateAutoConfiguration.class,
            FlywayAutoConfiguration.class, MybatisPlusAutoConfiguration.class
    })
    @Import({DatabaseConfig.class, MyBatisPlusConfig.class, FlywayConfig.class, AuditTimeMetaObjectHandler.class})
    static class PersistenceConfig {
    }

    private static final AtomicLong USER_IDS = new AtomicLong(1000);

    @Resource
    JdbcTemplate jdbc;
    @Resource
    TransactionTemplate transactionTemplate;
    @Resource
    AmsMapper amsMapper;
    @Resource
    AmsSlotsMapper amsSlotsMapper;
    @Resource
    SpoolMapper spoolMapper;
    @Resource
    SpoolUsedRecordMapper recordMapper;
    @Resource
    SpoolUsedSnapshotsMapper snapshotsMapper;
    @Resource
    OrderInfoMapper orderMapper;
    @Resource
    NotificationConfigMapper notificationMapper;
    @Resource
    UserMapper userMapper;

    /** 每个用例使用独立的用户 ID，互不影响。 */
    final long userId = USER_IDS.incrementAndGet();

    @Test
    void migrationCreatesSchemaWithSingleInit() {
        assertThat(jdbc.queryForList("SELECT script FROM mph_schema_history WHERE success = 1", String.class))
                .containsExactly("V1__init.sql");
        assertThat(notificationMapper.selectCount(null)).isEqualTo(4);
    }

    @Test
    void insertIfMissingIgnoresExistingRows() {
        long printerId = userId;
        amsMapper.insertIfMissing(printerId, userId, 0);
        amsMapper.insertIfMissing(printerId, userId, 0);
        amsMapper.insertIfMissing(printerId, userId, 1);
        List<Ams> ams = amsMapper.selectList(Wrappers.<Ams>lambdaQuery().eq(Ams::getPrinterId, printerId));
        assertThat(ams).extracting(Ams::getAmsNo).containsExactlyInAnyOrder(0, 1);
        // 数据库默认值生成的时间可以被读取。MySQL 默认值使用服务器时区，与 JVM 可能不同，只检查非空
        assertThat(ams).allSatisfy(a -> assertThat(a.getCreateTime()).isNotNull());

        long amsId = ams.getFirst().getId();
        amsSlotsMapper.insertIfMissing(amsId, userId, List.of(0, 1));
        amsSlotsMapper.insertIfMissing(amsId, userId, List.of(1, 2, 3));
        assertThat(amsSlotsMapper.selectList(Wrappers.<AmsSlots>lambdaQuery().eq(AmsSlots::getAmsId, amsId)))
                .extracting(AmsSlots::getSlotNo).containsExactlyInAnyOrder(0, 1, 2, 3);
    }

    @Test
    void insertBatchIgnoreSkipsDuplicateSnapshots() {
        long recordId = userId;
        snapshotsMapper.insertBatchIgnore(List.of(snapshot(recordId, 10), snapshot(recordId, 20)));
        snapshotsMapper.insertBatchIgnore(List.of(snapshot(recordId, 20), snapshot(recordId, 30)));
        assertThat(snapshotsMapper.selectList(Wrappers.<SpoolUsedSnapshots>lambdaQuery()
                .eq(SpoolUsedSnapshots::getRecordId, recordId)))
                .extracting(SpoolUsedSnapshots::getPercent).containsExactlyInAnyOrder(10, 20, 30);
    }

    @Test
    void decimalValuesRoundTripExactly() {
        OrderInfo order = new OrderInfo();
        order.setUserId(userId);
        order.setMaterialCost(new BigDecimal("12.34"));
        order.setOtherCost(new BigDecimal("0.10"));
        order.setTotalIncome(new BigDecimal("99999999.99"));
        orderMapper.insert(order);
        OrderInfo saved = orderMapper.selectById(order.getId());
        assertThat(saved.getMaterialCost()).isEqualTo(new BigDecimal("12.34"));
        assertThat(saved.getOtherCost()).isEqualTo(new BigDecimal("0.10"));
        assertThat(saved.getTotalIncome()).isEqualTo(new BigDecimal("99999999.99"));
        // 未赋值的列取数据库默认值 0.00
        assertThat(saved.getLaborCost()).isEqualTo(new BigDecimal("0.00"));

        SpoolUsedRecord record = record(userId, 1L, 0);
        record.setActualWeight(new BigDecimal("12.34"));
        record.setTaskWeight(new BigDecimal("0.3"));
        record.setCost(new BigDecimal("1.05"));
        recordMapper.insert(record);
        SpoolUsedRecord savedRecord = recordMapper.selectById(record.getId());
        assertThat(savedRecord.getActualWeight()).isEqualTo(new BigDecimal("12.34"));
        assertThat(savedRecord.getTaskWeight()).isEqualTo(new BigDecimal("0.30"));
        assertThat(savedRecord.getCost()).isEqualTo(new BigDecimal("1.05"));

        // MySQL 中为 FLOAT 列，只比较数值
        Spool spool = spool("PLA", "1000", "123.4", "59.9");
        spoolMapper.insert(spool);
        Spool savedSpool = spoolMapper.selectById(spool.getId());
        assertThat(savedSpool.getUsedWeight()).isEqualByComparingTo("123.4");
        assertThat(savedSpool.getPrice()).isEqualByComparingTo("59.9");
    }

    @Test
    void weightComparisonsInApplyAndOrderBy() {
        spoolMapper.insert(spool("empty", "1000", "1000", "1"));
        spoolMapper.insert(spool("low", "1000", "950", "1"));
        spoolMapper.insert(spool("half", "1000", "500", "1"));
        spoolMapper.insert(spool("new", "1000", "0", "1"));

        assertThat(spoolNames(Wrappers.<Spool>query().eq("user_id", userId).apply("used_weight >= net_weight")))
                .containsExactly("empty");
        assertThat(spoolNames(Wrappers.<Spool>query().eq("user_id", userId)
                .apply("(net_weight - used_weight) > 0 AND (net_weight - used_weight) < (net_weight * 0.1)")))
                .containsExactly("low");
        assertThat(spoolNames(Wrappers.<Spool>query().eq("user_id", userId)
                .apply("used_weight < net_weight").last("ORDER BY (net_weight - used_weight) ASC")))
                .containsExactly("low", "half", "new");
        assertThat(spoolNames(Wrappers.<Spool>query().eq("user_id", userId)
                .ge("price", new BigDecimal("0.5")).le("price", new BigDecimal("1.0"))))
                .hasSize(4);
    }

    @Test
    void dateRangeQueries() {
        ZoneId zone = ZoneId.systemDefault();
        LocalDateTime base = LocalDateTime.of(2026, 3, 10, 12, 0, 0);
        for (int day = 0; day < 10; day++) {
            SpoolUsedRecord record = record(userId, null, day);
            record.setCreateTime(Date.from(base.plusDays(day).atZone(zone).toInstant()));
            record.setStartTime(Date.from(base.plusDays(day).plusHours(1).atZone(zone).toInstant()));
            recordMapper.insert(record);
        }
        Date from = Date.from(base.plusDays(2).atZone(zone).toInstant());
        Date to = Date.from(base.plusDays(5).atZone(zone).toInstant());
        assertThat(recordMapper.selectCount(Wrappers.<SpoolUsedRecord>lambdaQuery()
                .eq(SpoolUsedRecord::getUserId, userId).between(SpoolUsedRecord::getCreateTime, from, to)))
                .isEqualTo(4);
        assertThat(recordMapper.selectCount(Wrappers.<SpoolUsedRecord>lambdaQuery()
                .eq(SpoolUsedRecord::getUserId, userId).ge(SpoolUsedRecord::getStartTime, to)))
                .isEqualTo(5);

        SpoolUsedRecord first = recordMapper.selectOne(Wrappers.<SpoolUsedRecord>lambdaQuery()
                .eq(SpoolUsedRecord::getUserId, userId).orderByAsc(SpoolUsedRecord::getStartTime).last("limit 1"));
        assertThat(first.getStartTime()).isEqualTo(Date.from(base.plusHours(1).atZone(zone).toInstant()));
    }

    @Test
    void timestampsAreFilledOnInsertAndUpdate() {
        Spool spool = spool("fill", "1000", "0", "1");
        spoolMapper.insert(spool);
        Spool saved = spoolMapper.selectById(spool.getId());
        assertThat(saved.getCreateTime()).isCloseTo(new Date(), 120_000);
        assertThat(saved.getUpdateTime()).isCloseTo(new Date(), 120_000);

        // 实体更新：由 MetaObjectHandler 刷新，即使实体里带着旧值
        resetUpdateTime("spools", spool.getId());
        saved = spoolMapper.selectById(spool.getId());
        saved.setRemark("entity update");
        spoolMapper.updateById(saved);
        assertThat(spoolMapper.selectById(spool.getId()).getUpdateTime()).isAfter(oldTime());

        // 只用 Wrapper 的更新：由 MySQL ON UPDATE 或 SQLite 触发器刷新
        resetUpdateTime("spools", spool.getId());
        spoolMapper.update(Wrappers.<Spool>lambdaUpdate().set(Spool::getRemark, "wrapper update")
                .eq(Spool::getId, spool.getId()));
        assertThat(spoolMapper.selectById(spool.getId()).getUpdateTime()).isAfter(oldTime());
    }

    @Test
    void localDateTimeBooleanAndJsonColumns() {
        NotificationConfig config = notificationMapper.selectOne(Wrappers.<NotificationConfig>lambdaQuery()
                .eq(NotificationConfig::getChannel, "bark"));
        assertThat(config.getEnabled()).isFalse();
        assertThat(config.getCreateTime()).isNotNull();

        NotificationConfig custom = new NotificationConfig();
        custom.setChannel("test-" + userId);
        custom.setName("Test");
        custom.setEnabled(true);
        custom.setSort(99);
        notificationMapper.insert(custom);
        NotificationConfig saved = notificationMapper.selectById(custom.getId());
        assertThat(saved.getEnabled()).isTrue();
        assertThat(saved.getUpdateTime()).isBetween(LocalDateTime.now().minusMinutes(2), LocalDateTime.now().plusMinutes(2));
        assertThat(notificationMapper.selectCount(Wrappers.<NotificationConfig>lambdaQuery()
                .eq(NotificationConfig::getEnabled, true)
                .ge(NotificationConfig::getUpdateTime, LocalDateTime.now().minusMinutes(2)))).isGreaterThanOrEqualTo(1);
        notificationMapper.deleteById(custom.getId());

        OrderInfo order = new OrderInfo();
        order.setUserId(userId);
        order.setImages(List.of("/images/a.png", "/images/b.png"));
        orderMapper.insert(order);
        assertThat(orderMapper.selectById(order.getId()).getImages()).containsExactly("/images/a.png", "/images/b.png");
    }

    @Test
    void paginationAndLogicDelete() {
        for (int i = 0; i < 25; i++) {
            spoolMapper.insert(spool("spool-" + i, "1000", "0", "1"));
        }
        Page<Spool> page = spoolMapper.selectPage(new Page<>(2, 10),
                Wrappers.<Spool>lambdaQuery().eq(Spool::getUserId, userId).orderByAsc(Spool::getId));
        assertThat(page.getTotal()).isEqualTo(25);
        assertThat(page.getRecords()).hasSize(10).first().extracting(Spool::getName).isEqualTo("spool-10");

        Long id = page.getRecords().getFirst().getId();
        spoolMapper.deleteById(id);
        assertThat(spoolMapper.selectById(id)).isNull();
        assertThat(jdbc.queryForObject("SELECT is_delete FROM spools WHERE id = ?", Integer.class, id)).isEqualTo(1);
    }

    @Test
    void usernameLookupIgnoresCase() {
        String name = "Demo" + userId;
        User user = new User();
        user.setUsername(name);
        user.setPassword("synthetic");
        user.setRole("user");
        userMapper.insert(user);
        assertThat(userMapper.selectOne(Wrappers.<User>lambdaQuery()
                .eq(User::getUsername, name.toLowerCase()))).isNotNull();
    }

    /** 模拟 5 台打印机同时完成任务：每次在一个事务中写记录、快照并扣减耗材。 */
    @Test
    void concurrentTaskCompletionsDoNotFail() throws Exception {
        int printers = 5;
        int tasksPerPrinter = 20;
        Spool shared = spool("shared", "100000", "0", "1");
        spoolMapper.insert(shared);

        ExecutorService pool = Executors.newFixedThreadPool(printers);
        List<Future<?>> futures = new ArrayList<>();
        for (int p = 0; p < printers; p++) {
            int printer = p;
            futures.add(pool.submit(() -> {
                for (int t = 0; t < tasksPerPrinter; t++) {
                    int task = t;
                    transactionTemplate.executeWithoutResult(status -> {
                        SpoolUsedRecord record = record(userId, shared.getId(), printer);
                        record.setTaskId(userId * 100_000 + printer * 1_000L + task);
                        record.setActualWeight(new BigDecimal("1.25"));
                        recordMapper.insert(record);
                        snapshotsMapper.insertBatchIgnore(List.of(snapshot(record.getId(), 50), snapshot(record.getId(), 100)));
                        spoolMapper.update(Wrappers.<Spool>update()
                                .setSql("used_weight = used_weight + 1.25").eq("id", shared.getId()));
                    });
                }
                return null;
            }));
        }
        pool.shutdown();
        for (Future<?> future : futures) {
            future.get();
        }

        int total = printers * tasksPerPrinter;
        assertThat(recordMapper.selectCount(Wrappers.<SpoolUsedRecord>lambdaQuery()
                .eq(SpoolUsedRecord::getUserId, userId))).isEqualTo(total);
        assertThat(jdbc.queryForObject("""
                SELECT COUNT(*) FROM spool_used_snapshots s JOIN spool_used_records r ON r.id = s.record_id
                WHERE r.user_id = ?""", Long.class, userId)).isEqualTo(total * 2L);
        assertThat(spoolMapper.selectById(shared.getId()).getUsedWeight()).isEqualByComparingTo("125");
    }

    private Spool spool(String name, String net, String used, String price) {
        Spool spool = new Spool();
        spool.setUserId(userId);
        spool.setName(name);
        spool.setNetWeight(new BigDecimal(net));
        spool.setUsedWeight(new BigDecimal(used));
        spool.setPrice(new BigDecimal(price));
        return spool;
    }

    private static SpoolUsedRecord record(long userId, Long spoolId, int amsRef) {
        SpoolUsedRecord record = new SpoolUsedRecord();
        record.setUserId(userId);
        record.setSpoolId(spoolId);
        record.setAmsRef(amsRef);
        record.setStatus(2);
        record.setTitle("Synthetic task " + UUID.randomUUID());
        return record;
    }

    private static SpoolUsedSnapshots snapshot(long recordId, int percent) {
        SpoolUsedSnapshots snapshot = new SpoolUsedSnapshots();
        snapshot.setRecordId(recordId);
        snapshot.setPercent(percent);
        snapshot.setImageUrl("/snapshots/" + recordId + "-" + percent + ".jpg");
        return snapshot;
    }

    private List<String> spoolNames(QueryWrapper<Spool> wrapper) {
        return spoolMapper.selectList(wrapper).stream().map(Spool::getName).toList();
    }

    private void resetUpdateTime(String table, Long id) {
        jdbc.update("UPDATE " + table + " SET update_time = ? WHERE id = ?", oldTime(), id);
        assertThat(jdbc.queryForObject("SELECT update_time FROM " + table + " WHERE id = ?", Date.class, id).getTime())
                .isEqualTo(oldTime().getTime());
    }

    private static Date oldTime() {
        return Date.from(LocalDateTime.of(2020, 1, 1, 0, 0).atZone(ZoneId.systemDefault()).toInstant());
    }
}
