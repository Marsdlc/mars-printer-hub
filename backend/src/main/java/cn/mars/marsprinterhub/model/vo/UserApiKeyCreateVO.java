package cn.mars.marsprinterhub.model.vo;

import lombok.Data;
import lombok.EqualsAndHashCode;
import lombok.ToString;

@Data
@EqualsAndHashCode(callSuper = true)
public class UserApiKeyCreateVO extends UserApiKeyVO {

    /**
     * 明文 Key，仅创建时返回一次
     */
    @ToString.Exclude
    private String apiKey;
}
