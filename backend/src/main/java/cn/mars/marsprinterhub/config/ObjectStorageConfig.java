package cn.mars.marsprinterhub.config;

import cn.mars.marsprinterhub.exception.BusinessException;
import cn.mars.marsprinterhub.exception.ErrorCode;
import cn.mars.marsprinterhub.model.dto.sysconfig.ObjectStorageConfigSaveDTO;
import cn.mars.marsprinterhub.model.vo.ObjectStorageConfigVO;
import org.springframework.core.env.Environment;

import java.net.URI;
import java.util.List;

import static cn.mars.marsprinterhub.exception.ThrowUtils.throwIf;

/** 保存到 sys_app_config 的对象存储配置，整条加密。 */
public record ObjectStorageConfig(
        boolean enabled, String provider, String bucket, String region, String endpoint,
        String accountId, String publicUrl, String accessKey, String secretKey) {

    public static final ObjectStorageConfig EMPTY =
            new ObjectStorageConfig(false, "COS", "", "", "", "", "", "", "");

    public ObjectStorageConfigVO view(boolean loadFailed) {
        return new ObjectStorageConfigVO(enabled, provider, bucket, region, endpoint, accountId,
                publicUrl, !accessKey.isBlank() && !secretKey.isBlank(), loadFailed);
    }

    @Override
    public String toString() {
        return "ObjectStorageConfig[redacted]";
    }

    public ObjectStorageConfig update(ObjectStorageConfigSaveDTO request) {
        if (!request.enabled()) {
            // 停用后保留原有完整配置，重新启用时无需重填凭据。
            return new ObjectStorageConfig(false, provider, bucket, region, endpoint, accountId,
                    publicUrl, accessKey, secretKey);
        }

        String type = clean(request.provider());
        throwIf(!List.of("COS", "R2", "RUSTFS").contains(type), ErrorCode.PARAMS_ERROR, "请选择对象存储服务");
        String name = clean(request.bucket());
        throwIf(!name.matches("[A-Za-z0-9][A-Za-z0-9._-]{0,254}"), ErrorCode.PARAMS_ERROR, "请填写有效的存储桶名称");
        String area = "R2".equals(type) ? "" : clean(request.region());
        if ("RUSTFS".equals(type) && area.isEmpty()) {
            area = "us-east-1";
        }
        throwIf(!"R2".equals(type) && !area.matches("[A-Za-z0-9-]{1,64}"),
                ErrorCode.PARAMS_ERROR, "请填写有效的存储区域");
        String url = httpUrl(request.publicUrl(), "访问地址");
        throwIf("COS".equals(type) && url.isEmpty(), ErrorCode.PARAMS_ERROR, "请填写 COS 访问地址");
        String api = "COS".equals(type) ? "" : httpUrl(request.endpoint(), "服务端点");
        String account = "R2".equals(type) ? clean(request.accountId()) : "";
        throwIf("RUSTFS".equals(type) && api.isEmpty(), ErrorCode.PARAMS_ERROR, "请填写 RustFS 服务端点");
        throwIf("R2".equals(type) && api.isEmpty() && account.isEmpty(),
                ErrorCode.PARAMS_ERROR, "请填写 R2 账户 ID 或服务端点");
        throwIf(!account.isEmpty() && !account.matches("[a-zA-Z0-9-]{1,64}"),
                ErrorCode.PARAMS_ERROR, "R2 账户 ID 格式不正确");

        String id = clean(request.accessKey());
        String secret = clean(request.secretKey());
        // 禁止将已保存的凭据复用到另一个服务端点。
        if (id.isEmpty() && secret.isEmpty() && provider.equals(type) && region.equals(area)
                && endpoint.equals(api) && accountId.equals(account) && bucket.equals(name)) {
            id = accessKey;
            secret = secretKey;
        }
        throwIf(id.isEmpty() || secret.isEmpty(), ErrorCode.PARAMS_ERROR, "请同时填写访问密钥 ID 和密钥");
        return new ObjectStorageConfig(true, type, name, area, api, account, url, id, secret);
    }

    private static String clean(String value) {
        return value == null ? "" : value.strip();
    }

    private static String httpUrl(String value, String label) {
        String url = clean(value);
        if (url.isEmpty()) return "";
        throwIf(url.length() > 1024, ErrorCode.PARAMS_ERROR, label + "过长");
        try {
            URI uri = URI.create(url);
            if (("https".equalsIgnoreCase(uri.getScheme()) || "http".equalsIgnoreCase(uri.getScheme()))
                    && uri.getHost() != null && uri.getRawUserInfo() == null && uri.getRawQuery() == null
                    && uri.getRawFragment() == null && uri.getPort() != 0 && uri.getPort() <= 65535) {
                return url.replaceFirst("/+$", "");
            }
        } catch (IllegalArgumentException ignored) {
            // URI 解析异常可能包含整个输入，不回显给调用方。
        }
        throw new BusinessException(ErrorCode.PARAMS_ERROR, label + "应为不含账号、参数和片段的 HTTP 或 HTTPS 地址");
    }

    /** 仅限数据库尚无配置时，按旧部署的优先级导入已启用的服务。 */
    public static ObjectStorageConfigSaveDTO legacy(Environment env) {
        for (String type : List.of("cos", "r2", "rustfs")) {
            String prefix = type + ".client.";
            if (!env.getProperty(prefix + "enabled", Boolean.class, false)) continue;
            boolean cos = type.equals("cos");
            boolean rustfs = type.equals("rustfs");
            return new ObjectStorageConfigSaveDTO(true, type.toUpperCase(java.util.Locale.ROOT),
                    env.getProperty(prefix + (rustfs ? "default-bucket" : "bucket")),
                    env.getProperty(prefix + "region"), env.getProperty(prefix + "endpoint"),
                    env.getProperty(prefix + "account-id"), env.getProperty(prefix + (cos ? "host" : "public-url")),
                    env.getProperty(prefix + (cos ? "secret-id" : "access-key")), env.getProperty(prefix + "secret-key"));
        }
        return null;
    }
}
