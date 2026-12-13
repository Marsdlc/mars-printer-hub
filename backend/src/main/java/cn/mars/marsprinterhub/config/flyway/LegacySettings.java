package cn.mars.marsprinterhub.config.flyway;

import cn.hutool.crypto.SecureUtil;
import cn.mars.marsprinterhub.utils.CryptoUtils;
import lombok.RequiredArgsConstructor;
import lombok.extern.slf4j.Slf4j;

import java.nio.charset.StandardCharsets;
import java.sql.Connection;
import java.sql.SQLException;
import java.util.ArrayList;
import java.util.HexFormat;
import java.util.List;
import java.util.Set;

/** 只在接管旧库时执行。配置更新可重试，避免 MySQL 创建基线表失败后重复加密。 */
@Slf4j
@RequiredArgsConstructor
final class LegacySettings {
    // 仅匹配旧版原始默认值，保留用户自行设置的地址。
    static final Set<String> HISTORIC_DEFAULTS = Set.of(
            "4412f58e41dbf37bbcf86295768c992b7754dd5e69d0d5ca01e2a881cd8bf6f1",
            "c084fd0c84b90e21b2b777241aa311d57550bfa48c3771282f53aef0c892866c");
    private static final String LOCAL_URLS =
            "{\"colorUrl\":\"/color.json\",\"filamentsUrl\":\"/filaments.json\",\"spoolUrl\":\"/spoolConfig.json\"}";

    private final CryptoUtils crypto;
    private final String legacyKey;
    private final Set<String> defaults;

    record Change(String key, String original, String replacement) {}

    List<Change> prepare(Connection connection) throws SQLException {
        List<Change> changes = new ArrayList<>();
        try (var statement = connection.prepareStatement("""
                SELECT config_key, config_value FROM sys_app_config
                WHERE config_key IN ('remote_config_urls', 'home_assistant_api_key')""");
             var rows = statement.executeQuery()) {
            while (rows.next()) {
                String key = rows.getString(1);
                String value = rows.getString(2);
                if (value == null || value.isBlank()) {
                    continue;
                }
                if ("remote_config_urls".equals(key) && defaults.contains(SecureUtil.sha256(value))) {
                    changes.add(new Change(key, value, LOCAL_URLS));
                }
                if ("home_assistant_api_key".equals(key)) {
                    if (!CryptoUtils.isLegacyCiphertext(value)) {
                        // 上次尝试可能已转换令牌，但创建基线失败。确认当前密钥仍能读取。
                        try {
                            crypto.decrypt(value);
                        } catch (RuntimeException e) {
                            throw new SchemaStartupException("无法读取旧库中的 Home Assistant 令牌",
                                    "请检查令牌格式，重试升级时须沿用首次生成的 hub-config.key 或 HUB_CONFIG_KEY。");
                        }
                    } else if (legacyKey.isEmpty()) {
                        log.warn("未提供 HUB_LEGACY_KEY，保留旧版 Home Assistant 密文，请在系统设置中重新填写令牌");
                    } else {
                        changes.add(new Change(key, value, reencrypt(value)));
                    }
                }
            }
        }
        return changes;
    }

    /** 仅更新检查时读到的值，任一项并发变更时回滚全部配置修改。 */
    static void apply(Connection connection, List<Change> changes) throws SQLException {
        if (changes.isEmpty()) {
            return;
        }
        connection.setAutoCommit(false);
        try (var update = connection.prepareStatement("""
                UPDATE sys_app_config SET config_value = ?
                WHERE config_key = ? AND CAST(config_value AS BINARY) = CAST(? AS BINARY)""")) {
            for (Change change : changes) {
                update.setString(1, change.replacement());
                update.setString(2, change.key());
                update.setString(3, change.original());
                if (update.executeUpdate() != 1) {
                    throw new SchemaStartupException("升级期间旧版配置已发生变化", "请停止旧版应用后重试。");
                }
            }
            connection.commit();
        } catch (SQLException | RuntimeException e) {
            connection.rollback();
            throw e;
        }
    }

    private String reencrypt(String ciphertext) {
        byte[] key = legacyKey.getBytes(StandardCharsets.UTF_8);
        if (key.length != 16) {
            throw new SchemaStartupException("旧版密钥 HUB_LEGACY_KEY 长度无效", "请提供旧版使用的 16 字节原始密钥。");
        }
        byte[] token;
        try {
            token = SecureUtil.aes(key).decrypt(HexFormat.of().parseHex(ciphertext));
        } catch (RuntimeException e) {
            throw invalidToken();
        }
        // 旧格式没有认证标签。拒绝空值及非可打印 ASCII，避免将明显错误的解密结果写回。
        if (token.length == 0) {
            throw invalidToken();
        }
        for (byte b : token) {
            if (b < 33 || b > 126) {
                throw invalidToken();
            }
        }
        return crypto.encrypt(new String(token, StandardCharsets.US_ASCII));
    }

    private static SchemaStartupException invalidToken() {
        return new SchemaStartupException("旧版 Home Assistant 令牌解密失败",
                "请检查 HUB_LEGACY_KEY，或移除此变量并在升级后重新填写令牌。");
    }
}
