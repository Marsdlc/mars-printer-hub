package cn.mars.marsprinterhub.service.cache;

import cn.mars.marsprinterhub.bambu.model.AmsTray;
import cn.mars.marsprinterhub.bambu.model.BambuAms;
import cn.mars.marsprinterhub.bambu.mqtt.BambuMqttMessage;
import cn.mars.marsprinterhub.config.JsonConfig;
import cn.mars.marsprinterhub.event.core.Event;
import cn.mars.marsprinterhub.event.core.EventPublisher;
import cn.mars.marsprinterhub.event.events.AmsSlotAutoUnbindEvent;
import cn.mars.marsprinterhub.model.enums.PrinterModelEnum;
import cn.mars.marsprinterhub.service.PrinterService;
import cn.mars.marsprinterhub.utils.RedisUtils;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.http.converter.json.Jackson2ObjectMapperBuilder;

import java.lang.reflect.Field;
import java.lang.reflect.Proxy;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

import static cn.mars.marsprinterhub.constant.RedisConstants.DEVICE_STATUS_PREFIX;
import static cn.mars.marsprinterhub.constant.RedisConstants.DEVICE_USER_PREFIX;
import static org.junit.jupiter.api.Assertions.*;

/**
 * 回放 MQTT 增量报文，验证缓存合并后的槽位状态与自动解绑事件。
 * 缓存写入经过一次 JSON 序列化往返，与 Redis 中的行为保持一致。
 */
class DeviceStatusCacheReplayTest {

    private static final String DEVICE_ID = "replay-device";

    private final ObjectMapper mapper = new JsonConfig().jacksonObjectMapper(new Jackson2ObjectMapperBuilder());
    private final Map<String, Object> store = new HashMap<>();
    private final List<Event> events = new ArrayList<>();
    private DeviceStatusCacheService service;

    @BeforeEach
    void setUp() throws Exception {
        service = new DeviceStatusCacheService();
        RedisUtils redis = new RedisUtils() {
            @Override
            public Object get(String key) {
                return store.get(key);
            }

            @Override
            public void set(String key, Object value, long timeout) {
                store.put(key, roundTrip(value));
            }
        };
        EventPublisher publisher = new EventPublisher() {
            @Override
            public <T extends Event> void publish(T event) {
                events.add(event);
            }
        };
        PrinterService printers = (PrinterService) Proxy.newProxyInstance(PrinterService.class.getClassLoader(),
                new Class<?>[]{PrinterService.class}, (proxy, method, args) -> null);
        inject("redisUtils", redis);
        inject("eventPublisher", publisher);
        inject("printerService", printers);
        inject("objectMapper", mapper);
        store.put(DEVICE_USER_PREFIX + DEVICE_ID, 1L);
    }

    @Test
    void p1sUntaggedSpoolReportedByExistBitsKeepsItsBindingUntilRemoved() throws Exception {
        push("""
                {"ams":{"tray_exist_bits":"f","ams":[{"id":"0","tray":[
                  {"id":"0","tray_info_idx":"GFA00","tray_type":"PLA","tray_color":"FFFFFFFF"},
                  {"id":"1","tray_info_idx":"GFA00","tray_type":"PLA","tray_color":"FFFFFFFF"}]}]}}
                """);
        events.clear();

        // 槽位 1 换成无 RFID 的第三方耗材：资料为空，但 tray_exist_bits 仍报告在位
        push("""
                {"ams":{"tray_exist_bits":"f","ams":[{"id":"0","tray":[
                  {"id":"1","tray_info_idx":"","tray_type":"","tray_color":"00000000"}]}]}}
                """);
        assertEquals(AmsTray.Presence.LOADED, tray(0, 1).presence());
        assertTrue(unbinds().isEmpty());

        // 仅位图更新：槽位 1 被取出
        push("""
                {"ams":{"tray_exist_bits":"d"}}
                """);
        assertEquals(AmsTray.Presence.EMPTY, tray(0, 1).presence());
        assertEquals(AmsTray.Presence.LOADED, tray(0, 0).presence());
        assertEquals(List.of(new BambuAms.Slot(0, 1)), unbinds());
    }

    @Test
    void idOnlyTrayFromFirmwareWithoutStateClearsTheSlotAndCanBeReloaded() throws Exception {
        push("""
                {"ams":{"ams":[{"id":"0","tray":[{"id":"0","tray_info_idx":"GFA00","tray_type":"PLA","remain":80}]}]}}
                """);
        events.clear();

        // 未建模字段（如 k）的增量更新不是卸料
        push("""
                {"ams":{"ams":[{"id":"0","tray":[{"id":"0","k":0.02}]}]}}
                """);
        assertEquals("PLA", tray(0, 0).getTrayType());
        assertTrue(unbinds().isEmpty());

        // A1 mini + BMCU 卸料后只上报 id
        push("""
                {"ams":{"ams":[{"id":"0","tray":[{"id":"0"}]}]}}
                """);
        assertEquals(AmsTray.Presence.EMPTY, tray(0, 0).presence());
        assertNull(tray(0, 0).getTrayType());
        assertEquals(List.of(new BambuAms.Slot(0, 0)), unbinds());
        events.clear();

        push("""
                {"ams":{"ams":[{"id":"0","tray":[{"id":"0","tray_info_idx":"GFG00","tray_type":"PETG"}]}]}}
                """);
        assertEquals(AmsTray.Presence.LOADED, tray(0, 0).presence());
        assertEquals("PETG", tray(0, 0).getTrayType());
        assertTrue(unbinds().isEmpty());
    }

    @Test
    void partialVersionReplyKeepsTheIdentifiedRackAndDoesNotUnbind() throws Exception {
        push("""
                {"ams":{"ams":[{"id":"35","tray":[{"id":"8","state":160}]}]},
                 "vir_slot":[{"id":"247","tray_type":"TPU"}],
                 "versionInfo":{"module":[{"name":"ota","product_name":"Bambu Lab H3C"},{"name":"n10a/35"}]}}
                """);
        assertEquals("TPU", tray(35, 8).getTrayType());
        events.clear();

        push("""
                {"versionInfo":{"module":[{"name":"ap2","hw_ver":"AP05"}]}}
                """);
        BambuMqttMessage cached = cached();
        assertEquals(PrinterModelEnum.H3C, BambuAms.reportedPrinterModel(cached));
        assertEquals(AmsTray.Presence.LOADED, tray(35, 8).presence());
        assertEquals("TPU", tray(35, 8).getTrayType());
        assertTrue(unbinds().isEmpty());
    }

    @Test
    void virtualRackSlotReloadedWithoutStateShowsTheNewFilament() throws Exception {
        push("""
                {"ams":{"ams":[{"id":"32","info":"6","tray":[{"id":"8","state":160}]}]},
                 "vir_slot":[{"id":"247","tray_type":"TPU"}]}
                """);
        events.clear();

        push("""
                {"vir_slot":[{"id":"247","state":1}]}
                """);
        assertNotEquals(AmsTray.Presence.LOADED, tray(32, 8).presence());
        assertEquals(List.of(new BambuAms.Slot(32, 8)), unbinds());

        push("""
                {"vir_slot":[{"id":"247","tray_info_idx":"GFU99","tray_type":"TPU"}]}
                """);
        assertEquals(AmsTray.Presence.LOADED, tray(32, 8).presence());
        assertEquals("TPU", tray(32, 8).getTrayType());
    }

    @Test
    void ipcamSurvivesPartialUpdatesAndRedisRoundTrip() throws Exception {
        push("""
                {"ipcam":{"current_liveview":5,"support_liveview_cams":[5,4],"rtsp_url":"rtsps://192.0.2.10:322/streaming/live/1"}}
                """);
        // 只带 ipcam 的增量报文也要合并，不能被当作空消息丢弃
        push("""
                {"ipcam":{"current_liveview":4,"agora_service":"enable","ipcam_record":"enable"}}
                """);
        push("""
                {"mc_percent":30}
                """);

        assertEquals(4, cached().getIpcam().getCurrentLiveview());
        assertEquals(List.of(5, 4), cached().getIpcam().getSupportLiveviewCams());
        assertEquals(List.of("main", "birdseye"), cached().getIpcam().getLiveviewCameraOptions());
        assertEquals("rtsps://192.0.2.10:322/streaming/live/1", cached().getIpcam().getRtspUrl());
    }

    private void push(String json) throws Exception {
        service.saveDeviceStatusOnly(DEVICE_ID, mapper.readValue(json, BambuMqttMessage.class));
    }

    private BambuMqttMessage cached() {
        return service.getDeviceStatus(DEVICE_ID).getMessage();
    }

    private AmsTray tray(int amsNo, int slotNo) {
        AmsTray tray = BambuAms.tray(cached(), new BambuAms.Slot(amsNo, slotNo));
        assertNotNull(tray, "tray " + amsNo + "/" + slotNo);
        return tray;
    }

    private List<BambuAms.Slot> unbinds() {
        return events.stream().filter(AmsSlotAutoUnbindEvent.class::isInstance)
                .map(AmsSlotAutoUnbindEvent.class::cast)
                .map(event -> new BambuAms.Slot(event.getAmsNo(), event.getSlotNo()))
                .toList();
    }

    private Object roundTrip(Object value) {
        if (!(value instanceof DeviceStatusCache)) {
            return value;
        }
        try {
            return mapper.readValue(mapper.writeValueAsString(value), DeviceStatusCache.class);
        } catch (Exception e) {
            throw new IllegalStateException(e);
        }
    }

    private void inject(String name, Object value) throws Exception {
        Field field = DeviceStatusCacheService.class.getDeclaredField(name);
        field.setAccessible(true);
        field.set(service, value);
    }
}
