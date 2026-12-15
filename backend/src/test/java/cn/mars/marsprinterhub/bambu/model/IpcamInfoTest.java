package cn.mars.marsprinterhub.bambu.model;

import cn.mars.marsprinterhub.bambu.mqtt.BambuMqttMessage;
import cn.mars.marsprinterhub.config.JsonConfig;
import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;
import org.springframework.http.converter.json.Jackson2ObjectMapperBuilder;

import java.io.InputStream;
import java.util.List;

import static org.junit.jupiter.api.Assertions.*;

class IpcamInfoTest {

    /**
     * 按 H3C（固件 01.01.03.00）实测 ipcam 结构构造，地址已替换为文档保留网段。
     * 这台机器带 BirdsEye，实时画面当前推的是 BirdsEye。
     */
    static final String H3C_BIRDSEYE_IPCAM = """
            {"ipcam":{
              "agora_service":"disable","brtc_service":"enable","bs_state":0,
              "cam_present":[1,5,4],"cap_pic_enable":"disable","current_liveview":5,
              "enable_record_cams":[5,4],"ipcam_dev":"1","ipcam_record":"disable",
              "laser_preview_res":7,"liveview_preview":true,"mode_bits":2,"resolution":"1080p",
              "rtsp_url":"rtsps://192.0.2.10:322/streaming/live/1",
              "support_liveview_cams":[5,4],"support_record_cams":[5,4],"timelapse":"disable",
              "tutk_server":"disable"}}
            """;

    private final ObjectMapper mapper = new JsonConfig().jacksonObjectMapper(new Jackson2ObjectMapperBuilder());

    @Test
    void h3cWithBirdseyeReportsBothCameras() throws Exception {
        IpcamInfo ipcam = mapper.readValue(H3C_BIRDSEYE_IPCAM, BambuMqttMessage.class).getIpcam();

        assertEquals(5, ipcam.getCurrentLiveview());
        assertEquals("birdseye", ipcam.getLiveviewCamera());
        // 按编号升序，与上报顺序 [5, 4] 无关
        assertEquals(List.of("main", "birdseye"), ipcam.getLiveviewCameraOptions());
        assertTrue(ipcam.isLiveviewSwitchSupported());
        assertFalse(ipcam.isLiveviewDisabled());
    }

    @Test
    void upstreamH3cSampleHasOnlyMainCamera() throws Exception {
        JsonNode root;
        try (InputStream in = getClass().getResourceAsStream("/bambu/MOCK-H3C.json")) {
            assertNotNull(in);
            root = mapper.readTree(in);
        }
        IpcamInfo ipcam = mapper.treeToValue(root.path("pushall").path("print"), BambuMqttMessage.class).getIpcam();

        assertEquals("main", ipcam.getLiveviewCamera());
        assertEquals(List.of("main"), ipcam.getLiveviewCameraOptions());
        assertFalse(ipcam.isLiveviewSwitchSupported());
    }

    @Test
    void malformedValuesAreIgnoredWithoutBreakingTheMessage() throws Exception {
        BambuMqttMessage message = mapper.readValue("""
                {"mc_percent":12,"ipcam":{"current_liveview":true,"support_liveview_cams":[4,"x",9,5,4],"rtsp_url":"disable"}}
                """, BambuMqttMessage.class);
        IpcamInfo ipcam = message.getIpcam();

        assertEquals(12, message.getMcPercent());
        assertNull(ipcam.getCurrentLiveview());
        assertNull(ipcam.getLiveviewCamera());
        // 未知编号 9 不出现在选项里，重复编号只算一次
        assertEquals(List.of("main", "birdseye"), ipcam.getLiveviewCameraOptions());
        assertTrue(ipcam.isLiveviewDisabled());

        assertNull(mapper.readValue("{\"ipcam\":{\"support_liveview_cams\":\"4\"}}", BambuMqttMessage.class)
                .getIpcam().getSupportLiveviewCams());
    }

    @Test
    void partialUpdateKeepsOtherFields() throws Exception {
        IpcamInfo full = mapper.readValue(H3C_BIRDSEYE_IPCAM, BambuMqttMessage.class).getIpcam();
        // 切到主摄像头后，agora_service、ipcam_record 会联动变化，但不影响解析结果
        IpcamInfo update = mapper.readValue("""
                {"ipcam":{"current_liveview":4,"agora_service":"enable","ipcam_record":"enable"}}
                """, BambuMqttMessage.class).getIpcam();

        IpcamInfo merged = full.merge(update);
        assertEquals("main", merged.getLiveviewCamera());
        assertEquals(List.of(5, 4), merged.getSupportLiveviewCams());
        assertEquals(full.getRtspUrl(), merged.getRtspUrl());
        assertSame(full, full.merge(null));
    }

    @Test
    void messageWithOnlyIpcamIsNotEmpty() throws Exception {
        assertFalse(mapper.readValue("{\"ipcam\":{\"current_liveview\":4}}", BambuMqttMessage.class).isEmpty());
    }

    @Test
    void cameraNamesMapToIds() {
        assertEquals(4, IpcamInfo.cameraId("main"));
        assertEquals(5, IpcamInfo.cameraId("birdseye"));
        assertNull(IpcamInfo.cameraId("toolhead"));
        assertNull(IpcamInfo.cameraId(null));
    }
}
