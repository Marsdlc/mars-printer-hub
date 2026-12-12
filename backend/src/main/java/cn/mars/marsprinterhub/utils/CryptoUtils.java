package cn.mars.marsprinterhub.utils;

import cn.hutool.crypto.SecureUtil;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.stereotype.Component;

import javax.crypto.Cipher;
import javax.crypto.spec.GCMParameterSpec;
import javax.crypto.spec.SecretKeySpec;
import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;
import java.security.GeneralSecurityException;
import java.security.SecureRandom;
import java.util.Base64;
import java.util.HexFormat;

/** Encrypts integration credentials with a key provided by the installation. */
@Component
public final class CryptoUtils {
    private static final String PREFIX = "v1:";
    private static final int NONCE_LENGTH = 12;
    private final SecureRandom random = new SecureRandom();
    private final SecretKeySpec key;
    private final byte[] legacyKey;

    public CryptoUtils(@Value("${HUB_CONFIG_KEY}") String keyHex,
                       @Value("${HUB_LEGACY_KEY:}") String legacyKey) {
        if (!keyHex.matches("[0-9a-fA-F]{64}")) {
            throw new IllegalArgumentException("HUB_CONFIG_KEY must be 32 random bytes encoded as hex");
        }
        this.key = new SecretKeySpec(HexFormat.of().parseHex(keyHex), "AES");
        this.legacyKey = legacyKey.getBytes(StandardCharsets.UTF_8);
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
