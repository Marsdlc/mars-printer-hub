package cn.mars.marsprinterhub.utils;

import cn.hutool.crypto.SecureUtil;
import org.junit.jupiter.api.Test;

import java.nio.charset.StandardCharsets;
import java.security.SecureRandom;
import java.util.HexFormat;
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
}
