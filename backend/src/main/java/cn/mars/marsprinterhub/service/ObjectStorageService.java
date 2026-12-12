package cn.mars.marsprinterhub.service;

import cn.mars.marsprinterhub.config.ObjectStorageConfig;
import cn.mars.marsprinterhub.exception.BusinessException;
import cn.mars.marsprinterhub.exception.ErrorCode;
import cn.mars.marsprinterhub.manager.ObjectStorageManager;
import cn.mars.marsprinterhub.model.dto.sysconfig.ObjectStorageConfigSaveDTO;
import cn.mars.marsprinterhub.model.entity.SysAppConfig;
import cn.mars.marsprinterhub.model.vo.ObjectStorageConfigVO;
import cn.mars.marsprinterhub.utils.CryptoUtils;
import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.databind.ObjectMapper;
import jakarta.annotation.PostConstruct;
import jakarta.annotation.PreDestroy;
import lombok.RequiredArgsConstructor;
import lombok.extern.slf4j.Slf4j;
import org.springframework.core.env.Environment;
import org.springframework.stereotype.Service;

import java.io.File;
import java.io.IOException;
import java.io.InputStream;
import java.nio.file.Files;
import java.util.concurrent.locks.ReentrantReadWriteLock;

import static cn.mars.marsprinterhub.exception.ThrowUtils.throwIf;

@Service
@Slf4j
@RequiredArgsConstructor
public class ObjectStorageService {
    static final String CONFIG_KEY = "object_storage";
    private final SysConfigService configs;
    private final CryptoUtils crypto;
    private final ObjectMapper mapper;
    private final Environment environment;

    private final ReentrantReadWriteLock clients = new ReentrantReadWriteLock();
    private ObjectStorageManager client;
    private ObjectStorageConfig current = ObjectStorageConfig.EMPTY;
    private boolean loadFailed;

    @PostConstruct
    void initialize() {
        SysAppConfig row = configs.getById(CONFIG_KEY);
        try {
            if (row == null) {
                ObjectStorageConfigSaveDTO legacy = ObjectStorageConfig.legacy(environment);
                if (legacy != null) save(legacy);
                return;
            }
            ObjectStorageConfig saved = mapper.readValue(crypto.decrypt(row.getConfigValue()), ObjectStorageConfig.class);
            if (saved.enabled()) client = new ObjectStorageManager(saved);
            current = saved;
        } catch (JsonProcessingException | RuntimeException e) {
            // 密钥丢失时保留原始密文，允许管理员恢复密钥或从页面重新设置。
            loadFailed = true;
            log.warn("对象存储配置加载失败，已暂停上传，请检查配置密钥或重新配置: {}", e.getClass().getSimpleName());
        }
    }

    public synchronized ObjectStorageConfigVO getInfo() {
        return current.view(loadFailed);
    }

    public synchronized ObjectStorageConfigVO save(ObjectStorageConfigSaveDTO request) {
        ObjectStorageConfig next = current.update(request);
        SysAppConfig row = new SysAppConfig();
        row.setConfigKey(CONFIG_KEY);
        try {
            row.setConfigValue(crypto.encrypt(mapper.writeValueAsString(next)));
        } catch (JsonProcessingException e) {
            throw new BusinessException(ErrorCode.SYSTEM_ERROR, "对象存储配置序列化失败");
        }
        throwIf(row.getConfigValue().length() > 1024, ErrorCode.PARAMS_ERROR, "配置过长，请缩短地址或检查凭据");

        ObjectStorageManager candidate;
        try {
            candidate = next.enabled() ? new ObjectStorageManager(next) : null;
        } catch (RuntimeException e) {
            throw new BusinessException(ErrorCode.PARAMS_ERROR, "对象存储客户端初始化失败，请检查配置");
        }
        try {
            throwIf(!configs.saveOrUpdate(row), ErrorCode.OPERATION_ERROR, "保存对象存储配置失败");
        } catch (RuntimeException e) {
            if (candidate != null) candidate.close();
            throw e;
        }
        replaceClient(candidate);
        current = next;
        loadFailed = false;
        return getInfo();
    }

    // 上传期间持有读锁，切换配置时等待已开始的上传结束后再关闭旧客户端。
    private void replaceClient(ObjectStorageManager next) {
        ObjectStorageManager previous;
        clients.writeLock().lock();
        try {
            previous = client;
            client = next;
        } finally {
            clients.writeLock().unlock();
        }
        if (previous != null) previous.close();
    }

    @PreDestroy
    synchronized void close() {
        replaceClient(null);
    }

    public boolean isAvailable() {
        clients.readLock().lock();
        try {
            return client != null;
        } finally {
            clients.readLock().unlock();
        }
    }

    public String upload(String key, File file) {
        try (InputStream stream = Files.newInputStream(file.toPath())) {
            return upload(key, stream, file.length());
        } catch (IOException e) {
            log.error("读取待上传文件失败: {}", e.getClass().getSimpleName());
            return null;
        }
    }

    public String upload(String key, InputStream stream, long length) {
        clients.readLock().lock();
        try {
            return client == null ? null : client.upload(key, stream, length);
        } catch (RuntimeException e) {
            log.error("上传对象失败: {}", e.getClass().getSimpleName());
            return null;
        } finally {
            clients.readLock().unlock();
        }
    }
}
