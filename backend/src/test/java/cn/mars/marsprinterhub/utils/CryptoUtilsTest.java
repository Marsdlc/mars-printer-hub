package cn.mars.marsprinterhub.utils;

import cn.mars.marsprinterhub.config.flyway.SchemaStartupException;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.springframework.boot.context.config.ConfigDataEnvironmentPostProcessor;
import org.springframework.core.io.ClassPathResource;
import org.springframework.mock.env.MockEnvironment;

import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.attribute.PosixFilePermission;
import java.security.SecureRandom;
import java.util.HexFormat;
import java.util.Set;

import static org.junit.jupiter.api.Assertions.*;

class CryptoUtilsTest {
    private String newKey() {
        byte[] key = new byte[32];
        new SecureRandom().nextBytes(key);
        return HexFormat.of().formatHex(key);
    }

    @Test
    void usesRandomNonceAndRejectsWrongKeys() {
        var crypto = new CryptoUtils(newKey());
        String ciphertext = crypto.encrypt("配置测试");
        assertNotEquals(ciphertext, crypto.encrypt("配置测试"));
        assertEquals("配置测试", crypto.decrypt(ciphertext));
        assertThrows(IllegalStateException.class, () -> new CryptoUtils(newKey()).decrypt(ciphertext));
        assertThrows(IllegalArgumentException.class, () -> new CryptoUtils(""));
    }

    @Test
    void configuredKeyWinsAndNoFileIsWritten(@TempDir Path dir) {
        String key = newKey();
        Path file = dir.resolve("hub-config.key");
        assertEquals(key, CryptoUtils.resolveKey(" " + key + " ", file));
        assertFalse(Files.exists(file));
    }

    @Test
    void generatesKeyFileOnceAndReusesIt(@TempDir Path dir) throws Exception {
        Path file = dir.resolve("nested/hub-config.key");
        String first = CryptoUtils.resolveKey("", file);
        assertTrue(first.matches("[0-9a-f]{64}"));
        assertEquals(Set.of(PosixFilePermission.OWNER_READ, PosixFilePermission.OWNER_WRITE),
                Files.getPosixFilePermissions(file));
        assertEquals(first, CryptoUtils.resolveKey(null, file));

        // 重启后用同一个密钥文件仍能解密之前保存的配置
        String ciphertext = new CryptoUtils("", file.toString(), "unused.db").encrypt("令牌");
        assertEquals("令牌", new CryptoUtils("", file.toString(), "unused.db").decrypt(ciphertext));
        try (var listing = Files.list(file.getParent())) {
            assertEquals(1, listing.count(), "temporary files must not be left behind");
        }
    }

    @Test
    void invalidKeyFileStopsStartupWithoutOverwriting(@TempDir Path dir) throws Exception {
        Path file = dir.resolve("hub-config.key");
        Files.writeString(file, "not-a-key");
        assertThrows(SchemaStartupException.class, () -> CryptoUtils.resolveKey("", file));
        assertEquals("not-a-key", Files.readString(file));
    }

    @Test
    void unwritableDirectoryStopsStartup(@TempDir Path dir) throws Exception {
        Path readOnly = Files.createDirectory(dir.resolve("ro"));
        Files.setPosixFilePermissions(readOnly, Set.of(PosixFilePermission.OWNER_READ, PosixFilePermission.OWNER_EXECUTE));
        try {
            // root（例如 Docker 构建中的 Maven）不受目录权限限制
            org.junit.jupiter.api.Assumptions.assumeFalse(Files.isWritable(readOnly), "running as root");
            assertThrows(SchemaStartupException.class, () -> CryptoUtils.resolveKey("", readOnly.resolve("hub-config.key")));
        } finally {
            Files.setPosixFilePermissions(readOnly, Set.of(PosixFilePermission.OWNER_READ,
                    PosixFilePermission.OWNER_WRITE, PosixFilePermission.OWNER_EXECUTE));
        }
    }

    @Test
    void onlyLocalProfileDefaultsToTheWorkingDirectory(@TempDir Path dir) throws Exception {
        // 只加载仓库中的配置，避免个人 application-local.yml 覆盖默认值。
        Path config = dir.resolve("application.yml");
        try (var input = new ClassPathResource("application.yml").getInputStream()) {
            Files.copy(input, config);
        }
        String location = config.toUri().toString();
        var local = new MockEnvironment().withProperty("spring.config.location", location);
        ConfigDataEnvironmentPostProcessor.applyTo(local);
        assertEquals("./data/hub-config.key", local.getProperty("MPH_CONFIG_KEY_FILE"));

        var custom = new MockEnvironment().withProperty("spring.config.location", location)
                .withProperty("MPH_CONFIG_KEY_FILE", "./custom.key");
        custom.setActiveProfiles("local");
        ConfigDataEnvironmentPostProcessor.applyTo(custom);
        assertEquals("./custom.key", custom.getProperty("MPH_CONFIG_KEY_FILE"));

        var prod = new MockEnvironment().withProperty("spring.config.location", location);
        prod.setActiveProfiles("prod");
        ConfigDataEnvironmentPostProcessor.applyTo(prod);
        assertNull(prod.getProperty("MPH_CONFIG_KEY_FILE"));
    }

    @Test
    void defaultKeyFileSitsNextToTheSqliteFile(@TempDir Path dir) {
        Path db = dir.resolve("dev.db");
        String ciphertext = new CryptoUtils("", "", db.toString()).encrypt("x");
        assertTrue(Files.exists(dir.resolve("hub-config.key")));
        assertEquals("x", new CryptoUtils("", "", db.toString()).decrypt(ciphertext));
    }
}
