package cn.mars.marsprinterhub.utils;

import cn.hutool.crypto.SecureUtil;
import cn.mars.marsprinterhub.config.flyway.SchemaStartupException;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;

import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.attribute.PosixFilePermission;
import java.security.SecureRandom;
import java.util.HexFormat;
import java.util.Set;
import java.util.UUID;

import static org.junit.jupiter.api.Assertions.*;

class CryptoUtilsTest {
    private String newKey() {
        byte[] key = new byte[32];
        new SecureRandom().nextBytes(key);
        return HexFormat.of().formatHex(key);
    }

    @Test
    void usesRandomNonceAndRejectsWrongKeys() {
        var crypto = new CryptoUtils(newKey(), "");
        String ciphertext = crypto.encrypt("配置测试");
        assertNotEquals(ciphertext, crypto.encrypt("配置测试"));
        assertEquals("配置测试", crypto.decrypt(ciphertext));
        assertThrows(IllegalStateException.class, () -> new CryptoUtils(newKey(), "").decrypt(ciphertext));
        assertThrows(IllegalArgumentException.class, () -> new CryptoUtils("", ""));
    }

    @Test
    void oldFormatsAreReadOnlyAndRequireExplicitKey() {
        String legacyKey = UUID.randomUUID().toString().substring(0, 16);
        String old = SecureUtil.aes(legacyKey.getBytes(StandardCharsets.UTF_8)).encryptHex("sample");
        String key = newKey();
        var current = new CryptoUtils(key, "");
        var migration = new CryptoUtils(key, legacyKey);
        assertThrows(IllegalStateException.class, () -> current.decrypt(old));
        assertEquals("sample", current.decrypt(migration.encrypt(migration.decrypt(old))));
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
        String ciphertext = new CryptoUtils("", "", file.toString(), "unused.db").encrypt("令牌");
        assertEquals("令牌", new CryptoUtils("", "", file.toString(), "unused.db").decrypt(ciphertext));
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
    void defaultKeyFileSitsNextToTheSqliteFile(@TempDir Path dir) {
        Path db = dir.resolve("dev.db");
        String ciphertext = new CryptoUtils("", "", "", db.toString()).encrypt("x");
        assertTrue(Files.exists(dir.resolve("hub-config.key")));
        assertEquals("x", new CryptoUtils("", "", "", db.toString()).decrypt(ciphertext));
    }
}
