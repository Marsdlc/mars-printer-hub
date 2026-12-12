package cn.mars.marsprinterhub.model.vo;

/** 只返回非凭据字段。两个密钥字段均仅允许写入。 */
public record ObjectStorageConfigVO(
        boolean enabled, String provider, String bucket, String region, String endpoint,
        String accountId, String publicUrl, boolean credentialsConfigured, boolean loadFailed) {
}
