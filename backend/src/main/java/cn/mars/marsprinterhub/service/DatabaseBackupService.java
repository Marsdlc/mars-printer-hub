package cn.mars.marsprinterhub.service;

import cn.mars.marsprinterhub.config.database.DatabaseConfig;
import cn.mars.marsprinterhub.config.database.DatabaseType;
import cn.mars.marsprinterhub.exception.BusinessException;
import cn.mars.marsprinterhub.exception.ErrorCode;
import cn.mars.marsprinterhub.exception.ThrowUtils;
import lombok.extern.slf4j.Slf4j;
import org.springframework.core.env.Environment;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.stereotype.Service;
import org.springframework.transaction.support.TransactionSynchronizationManager;

import java.io.IOException;
import java.io.UncheckedIOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.sql.PreparedStatement;
import java.time.LocalDateTime;
import java.time.format.DateTimeFormatter;
import java.util.concurrent.Semaphore;

/**
 * SQLite 数据库备份。用 {@code VACUUM INTO} 生成一致性快照，不直接复制正在使用的数据库文件，
 * 否则可能拿到写了一半的页或缺少 WAL 中尚未合并的数据。
 */
@Slf4j
@Service
public class DatabaseBackupService {

    private static final DateTimeFormatter FILE_TIME = DateTimeFormatter.ofPattern("yyyyMMdd-HHmmss");

    private final JdbcTemplate jdbcTemplate;
    private final DatabaseType databaseType;
    /** 快照可能和数据库一样大，同一时间只生成一份。 */
    private final Semaphore running = new Semaphore(1);

    public DatabaseBackupService(JdbcTemplate jdbcTemplate, Environment environment) {
        this.jdbcTemplate = jdbcTemplate;
        this.databaseType = DatabaseConfig.currentType(environment);
    }

    public record DatabaseInfoVO(String type, boolean backupDownloadSupported) {
    }

    public DatabaseInfoVO getInfo() {
        return new DatabaseInfoVO(databaseType.id(), databaseType == DatabaseType.SQLITE);
    }

    /** 生成快照，交给 {@code consumer} 读取后删除。 */
    public void withSnapshot(SnapshotConsumer consumer) {
        ThrowUtils.throwIf(databaseType != DatabaseType.SQLITE, ErrorCode.OPERATION_ERROR,
                "MySQL 部署请用 mysqldump 等数据库工具备份");
        ThrowUtils.throwIf(TransactionSynchronizationManager.isActualTransactionActive(),
                ErrorCode.SYSTEM_ERROR, "不能在事务中生成备份");
        if (!running.tryAcquire()) {
            throw new BusinessException(ErrorCode.TOO_MANY_REQUESTS, "已有备份正在生成，请稍后再试");
        }
        Path directory = null;
        try {
            directory = Files.createTempDirectory("mph-backup-");
            Path snapshot = directory.resolve("snapshot.db");
            long started = System.nanoTime();
            // VACUUM INTO 只持有读事务，WAL 模式下不阻塞其他写入。目标文件必须不存在。
            jdbcTemplate.execute("VACUUM INTO ?", (PreparedStatement statement) -> {
                statement.setString(1, snapshot.toString());
                return statement.execute();
            });
            log.info("SQLite 备份已生成：{} 字节，用时 {} ms", Files.size(snapshot),
                    (System.nanoTime() - started) / 1_000_000);
            consumer.accept(snapshot, "mars-printer-hub-" + LocalDateTime.now().format(FILE_TIME) + ".db");
        } catch (IOException e) {
            throw new UncheckedIOException("生成 SQLite 备份失败", e);
        } finally {
            deleteQuietly(directory);
            running.release();
        }
    }

    @FunctionalInterface
    public interface SnapshotConsumer {
        void accept(Path snapshot, String filename) throws IOException;
    }

    private static void deleteQuietly(Path directory) {
        if (directory == null) {
            return;
        }
        try (var paths = Files.list(directory)) {
            for (Path path : paths.toList()) {
                Files.deleteIfExists(path);
            }
            Files.deleteIfExists(directory);
        } catch (IOException e) {
            log.warn("删除临时备份失败：{}", directory);
        }
    }
}
