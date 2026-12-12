package cn.mars.marsprinterhub.service.cache;

import cn.mars.marsprinterhub.bambu.model.AmsTray;
import cn.mars.marsprinterhub.bambu.model.BambuAms;
import cn.mars.marsprinterhub.bambu.mqtt.BambuMqttMessage;
import cn.mars.marsprinterhub.event.core.Event;
import cn.mars.marsprinterhub.event.core.EventPublisher;
import cn.mars.marsprinterhub.event.events.AmsSlotAutoUnbindEvent;
import cn.mars.marsprinterhub.event.events.SseNotificationEvent;
import cn.mars.marsprinterhub.utils.RedisUtils;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;

import java.lang.reflect.Field;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

import static cn.mars.marsprinterhub.constant.RedisConstants.DEVICE_STATUS_PREFIX;
import static cn.mars.marsprinterhub.constant.RedisConstants.DEVICE_USER_PREFIX;
import static org.junit.jupiter.api.Assertions.*;

class DeviceStatusCacheServiceTest {

    @Test
    void sparseZoneAndTrayUpdatesPublishSseAndUnbindOnlyWhenRemovalIsConfirmed() throws Exception {
        String deviceId = "test-h3c";
        ObjectMapper mapper = new ObjectMapper();
        DeviceStatusCacheService service = new DeviceStatusCacheService();
        Map<String, Object> store = new HashMap<>();
        List<Event> events = new ArrayList<>();
        RedisUtils redis = new RedisUtils() {
            @Override
            public Object get(String key) {
                return store.get(key);
            }

            @Override
            public void set(String key, Object value, long timeout) {
                store.put(key, value);
            }
        };
        EventPublisher publisher = new EventPublisher() {
            @Override
            public <T extends Event> void publish(T event) {
                events.add(event);
            }
        };
        inject(service, "redisUtils", redis);
        inject(service, "eventPublisher", publisher);
        BambuMqttMessage initial = mapper.readValue("""
                {"ams":{"ams":[{"id":"0","tray":[{"id":"0","tray_type":"ABS"}]},
                  {"id":"32","info":"6","tray":[{"id":"8","state":27,"tray_type":"PLA"}],
                   "zone_info":[{"zone_id":0,"dry_time":20}]}]}}
                """, BambuMqttMessage.class);
        store.put(DEVICE_STATUS_PREFIX + deviceId, DeviceStatusCache.builder().deviceId(deviceId).message(initial).build());
        store.put(DEVICE_USER_PREFIX + deviceId, 1L);

        service.saveDeviceStatusOnly(deviceId, mapper.readValue("""
                {"ams":{"ams":[{"id":"32","zone_info":[{"zone_id":0,"dry_time":19}]}]}}
                """, BambuMqttMessage.class));
        assertTrue(events.stream().anyMatch(SseNotificationEvent.class::isInstance));
        assertFalse(events.stream().anyMatch(AmsSlotAutoUnbindEvent.class::isInstance));
        events.clear();

        service.saveDeviceStatusOnly(deviceId, mapper.readValue("""
                {"ams":{"ams":[{"id":"32","tray":[{"id":"8","state":5}]}]}}
                """, BambuMqttMessage.class));
        assertTrue(events.stream().anyMatch(SseNotificationEvent.class::isInstance));
        assertFalse(events.stream().anyMatch(AmsSlotAutoUnbindEvent.class::isInstance));
        events.clear();

        service.saveDeviceStatusOnly(deviceId, mapper.readValue("""
                {"ams":{"ams":[{"id":"32","tray":[{"id":"8","state":160}]}]}}
                """, BambuMqttMessage.class));
        List<AmsSlotAutoUnbindEvent> removals = events.stream().filter(AmsSlotAutoUnbindEvent.class::isInstance)
                .map(AmsSlotAutoUnbindEvent.class::cast).toList();
        assertEquals(1, removals.size());
        assertEquals(32, removals.getFirst().getAmsNo());
        assertEquals(8, removals.getFirst().getSlotNo());
        BambuMqttMessage cached = service.getDeviceStatus(deviceId).getMessage();
        assertEquals(AmsTray.Presence.EMPTY, BambuAms.tray(cached, new BambuAms.Slot(32, 8)).presence());
        assertEquals("ABS", BambuAms.tray(cached, new BambuAms.Slot(0, 0)).getTrayType());
    }

    private static void inject(DeviceStatusCacheService service, String name, Object value) throws Exception {
        Field field = DeviceStatusCacheService.class.getDeclaredField(name);
        field.setAccessible(true);
        field.set(service, value);
    }
}
