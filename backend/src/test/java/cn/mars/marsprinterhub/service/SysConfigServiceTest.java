package cn.mars.marsprinterhub.service;

import cn.mars.marsprinterhub.exception.BusinessException;
import cn.mars.marsprinterhub.model.entity.SysAppConfig;
import org.junit.jupiter.api.Test;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.mockito.Mockito.doReturn;
import static org.mockito.Mockito.spy;

class SysConfigServiceTest {

    @Test
    void unconvertedLegacyTokenAllowsReconfigurationButCannotBeUsed() {
        SysConfigService service = spy(new SysConfigService());
        SysAppConfig row = new SysAppConfig();
        row.setConfigValue("ab".repeat(16));
        doReturn(row).when(service).getById("home_assistant_api_key");
        doReturn(null).when(service).getById("home_assistant_base_url");
        doReturn(null).when(service).getById("home_assistant_scale_entity_id");

        assertThat(service.getHomeAssistantConfigInfo().getApiKey()).isNull();
        assertThatThrownBy(service::getHomeAssistantApiKey)
                .isInstanceOf(BusinessException.class).hasMessageContaining("填写 Home Assistant 令牌");
    }
}
