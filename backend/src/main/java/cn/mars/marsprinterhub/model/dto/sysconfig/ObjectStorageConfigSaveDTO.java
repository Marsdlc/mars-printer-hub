package cn.mars.marsprinterhub.model.dto.sysconfig;

import io.swagger.v3.oas.annotations.media.Schema;
import jakarta.validation.constraints.NotNull;

public record ObjectStorageConfigSaveDTO(
        @NotNull(message = "请选择是否启用对象存储") Boolean enabled,
        @Schema(allowableValues = {"COS", "R2", "RUSTFS"}) String provider,
        String bucket, String region, String endpoint, String accountId, String publicUrl,
        String accessKey, String secretKey) {

    @Override
    public String toString() {
        return "ObjectStorageConfigSaveDTO[redacted]";
    }
}
