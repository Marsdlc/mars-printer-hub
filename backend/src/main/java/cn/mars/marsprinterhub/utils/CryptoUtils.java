package cn.mars.marsprinterhub.utils;

import cn.hutool.crypto.SecureUtil;
import cn.mars.marsprinterhub.config.flyway.SchemaStartupException;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.stereotype.Component;

import javax.crypto.Cipher;
import javax.crypto.spec.GCMParameterSpec;
import javax.crypto.spec.SecretKeySpec;
import java.io.IOException;
import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardCopyOption;
import java.security.GeneralSecurityException;
import java.security.SecureRandom;
import java.util.Base64;
import java.util.HexFormat;

/**
 * Encrypts integration credentials (Home Assistant token, Aliyun Market AppCode) with the installation key.
 * The key comes from {@code HUB_CONFIG_KEY}; when unset, it is generated once and kept in
 * {@code MPH_CONFIG_KEY_FILE}, by default {@code hub-config.key} next to the SQLite file ({@code /data/hub-config.key}
 * in Docker, also in MySQL mode). It stays outside the database, so database dumps alone cannot decrypt the settings.
 */
@Component
public final class CryptoUtils {
    private static final Logger log = LoggerFactory.getLogger(CryptoUtils.class);
    private static final String PREFIX = "v1:";
    private static final String KEY_PATTERN = "[0-9a-fA-F]{64}";
    private static final int NONCE_LENGTH = 12;
    private final SecureRandom random = new SecureRandom();
    private final SecretKeySpec key;
    private final byte[] legacyKey;

    @Autowired
    public CryptoUtils(@Value("${HUB_CONFIG_KEY:}") String keyHex,
                       @Value("${HUB_LEGACY_KEY:}") String legacyKey,
                       @Value("${MPH_CONFIG_KEY_FILE:}") String keyFile,
                       @Value("${mph.sqlite.path:/data/mars-printer-hub.db}") String sqlitePath) {
        this(resolveKey(keyHex, keyFile.isBlank()
                ? Path.of(sqlitePath).toAbsolutePath().resolveSibling("hub-config.key")
                : Path.of(keyFile)), legacyKey);
    }

    public CryptoUtils(String keyHex, String legacyKey) {
        if (!keyHex.matches(KEY_PATTERN)) {
            throw new IllegalArgumentException("HUB_CONFIG_KEY must be 32 random bytes encoded as hex");
        }
        this.key = new SecretKeySpec(HexFormat.of().parseHex(keyHex), "AES");
        this.legacyKey = legacyKey.getBytes(StandardCharsets.UTF_8);
    }

    /** Returns the configured key, or reads/creates the key file when none is configured. */
    static String resolveKey(String configured, Path file) {
        if (configured != null && !configured.isBlank()) {
            return configured.trim();
        }
        try {
            if (Files.exists(file)) {
                String stored = Files.readString(file).trim();
                if (!stored.matches(KEY_PATTERN)) {
                    throw new SchemaStartupException("配置加密密钥文件 " + file + " 的内容无效",
                            "从备份恢复该文件；或删除它，启动后在系统设置中重新填写 Home Assistant 令牌和阿里云市场 AppCode。");
                }
                return stored;
            }
            Path directory = file.toAbsolutePath().getParent();
            Files.createDirectories(directory);
            byte[] bytes = new byte[32];
            new SecureRandom().nextBytes(bytes);
            String generated = HexFormat.of().formatHex(bytes);
            // createTempFile 在 POSIX 上只给所有者读写权限
            Path temp = Files.createTempFile(directory, ".hub-config-", ".tmp");
            Files.writeString(temp, generated + "\n");
            Files.move(temp, file, StandardCopyOption.ATOMIC_MOVE);
            log.warn("未设置 HUB_CONFIG_KEY，已生成配置加密密钥 {}，请与数据库备份一起保存", file);
            return generated;
        } catch (IOException e) {
            throw new SchemaStartupException("无法读取或创建配置加密密钥文件 " + file,
                    "让该目录对应用可写并持久保存（Docker 部署请挂载 /data），或用 HUB_CONFIG_KEY 直接提供密钥"
                            + "（openssl rand -hex 32 生成）。", e);
        }
    }

    public String encrypt(String plaintext) {
        byte[] nonce = new byte[NONCE_LENGTH];
        random.nextBytes(nonce);
        byte[] ciphertext = crypt(Cipher.ENCRYPT_MODE, nonce, plaintext.getBytes(StandardCharsets.UTF_8));
        byte[] data = ByteBuffer.allocate(nonce.length + ciphertext.length).put(nonce).put(ciphertext).array();
        return PREFIX + Base64.getEncoder().encodeToString(data);
    }

    public String decrypt(String value) {
        if (!value.startsWith(PREFIX)) {
            // Read old installations only when their operator supplies the previous key.
            if (legacyKey.length != 16 || !value.matches("(?:[0-9a-fA-F]{32})+")) {
                throw new IllegalStateException("Legacy settings require HUB_LEGACY_KEY or reconfiguration");
            }
            return SecureUtil.aes(legacyKey).decryptStr(value);
        }
        ByteBuffer buffer = ByteBuffer.wrap(Base64.getDecoder().decode(value.substring(PREFIX.length())));
        if (buffer.remaining() < NONCE_LENGTH + 16) {
            throw new IllegalArgumentException("Invalid encrypted setting");
        }
        byte[] nonce = new byte[NONCE_LENGTH];
        buffer.get(nonce);
        byte[] ciphertext = new byte[buffer.remaining()];
        buffer.get(ciphertext);
        return new String(crypt(Cipher.DECRYPT_MODE, nonce, ciphertext), StandardCharsets.UTF_8);
    }

    private byte[] crypt(int mode, byte[] nonce, byte[] input) {
        try {
            Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
            cipher.init(mode, key, new GCMParameterSpec(128, nonce));
            return cipher.doFinal(input);
        } catch (GeneralSecurityException e) {
            throw new IllegalStateException("Cannot process encrypted setting", e);
        }
    }
}
