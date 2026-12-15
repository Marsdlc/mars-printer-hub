package cn.mars.marsprinterhub.bambu.mqtt;

import cn.mars.marsprinterhub.config.JsonConfig;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;
import org.springframework.http.converter.json.Jackson2ObjectMapperBuilder;

import static org.junit.jupiter.api.Assertions.assertEquals;

class BambuMqttServiceCameraCommandTest {

    private final ObjectMapper mapper = new JsonConfig().jacksonObjectMapper(new Jackson2ObjectMapperBuilder());

    @Test
    void switchCommandMatchesBambuStudio() throws Exception {
        // 与 Bambu Studio 的 MachineObject::command_switch_camera 逐字一致，固件对其他取值的处理未知
        assertEquals("""
                {"camera":{"sequence_id":"0","command":"change_liveview_cam_idx","camera_id":5,"peer_name":"studio","version":1}}""",
                mapper.writeValueAsString(BambuMqttService.createSwitchLiveviewCameraCommand(5)));
    }
}
