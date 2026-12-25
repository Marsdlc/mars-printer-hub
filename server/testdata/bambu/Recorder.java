import cn.mars.marsprinterhub.bambu.model.*;
import cn.mars.marsprinterhub.bambu.mqtt.*;
import cn.mars.marsprinterhub.config.JsonConfig;
import cn.mars.marsprinterhub.event.core.*;
import cn.mars.marsprinterhub.event.events.*;
import cn.mars.marsprinterhub.model.entity.Printer;
import cn.mars.marsprinterhub.service.*;
import cn.mars.marsprinterhub.service.cache.*;
import cn.mars.marsprinterhub.utils.*;
import com.fasterxml.jackson.databind.*;
import com.fasterxml.jackson.databind.node.*;
import java.lang.reflect.*;
import java.nio.charset.StandardCharsets;
import java.nio.file.*;
import java.util.*;
import org.eclipse.paho.client.mqttv3.*;
import org.springframework.http.converter.json.Jackson2ObjectMapperBuilder;

/** 用 Java 版的代码处理一组 MQTT 消息，记录每一步合并后的状态和产生的事件。用法见同目录 README.md。 */
public class Recorder {
    static final String DEVICE = "MOCK";
    static final ObjectMapper mapper = new JsonConfig().jacksonObjectMapper(new Jackson2ObjectMapperBuilder());

    final Map<String, Object> store = new HashMap<>();
    final List<String> events = new ArrayList<>();
    final DeviceStatusCacheService service = new DeviceStatusCacheService();
    final MqttCallback callback;

    Recorder() throws Exception {
        RedisUtils redis = new RedisUtils() {
            @Override public Object get(String key) { return store.get(key); }
            @Override public void set(String key, Object value, long timeout) { store.put(key, roundTrip(value)); }
            @Override public void zSet(String key, Object value) { events.add("used " + value); }
        };
        EventPublisher publisher = new EventPublisher() {
            @Override public <T extends Event> void publish(T event) { record(event); }
        };
        Printer printer = new Printer();
        printer.setDeviceId(DEVICE);
        set(service, "redisUtils", redis);
        set(service, "objectMapper", mapper);
        set(service, "eventPublisher", publisher);
        set(service, "isIntranet", true);
        set(service, "printerService", proxy(PrinterService.class, method -> method.equals("getByDeviceId") ? printer : null));
        set(service, "amsService", proxy(AmsService.class, method -> { events.add(method); return null; }));
        store.put("device:user:" + DEVICE, 1L);

        BambuMqttClientManager manager = new BambuMqttClientManager();
        set(manager, "objectMapper", mapper);
        set(manager, "eventPublisher", new EventPublisher() {
            @Override public <T extends Event> void publish(T event) {
                service.saveDeviceStatusOnly(DEVICE, ((MqttMessageReceivedEvent) event).getMessage());
            }
        });
        callback = manager.create(DEVICE, manager);
    }

    void record(Event event) {
        events.add(switch (event) {
            case SseNotificationEvent e -> "notify";
            case PrinterStartEvent e -> "start";
            case PrinterPausedEvent e -> "pause";
            case PrinterFinishedEvent e -> "finish";
            case TaskCoverEvent e -> "first-layer";
            case PrintTaskCompletedEvent e -> "completed " + e.getFinalProgress() + " " + e.getCompletionStatus();
            case DeviceSnapshotRequestEvent e -> "progress " + e.getProgress();
            case AmsSlotAutoUnbindEvent e -> "unbind " + e.getAmsNo() + "/" + e.getSlotNo();
            case AmsSlotChangeEmptyEvent e -> "empty " + e.getAmsNo() + "/" + e.getSlotNo();
            case AmsHumidityTooHighEvent e -> "humid " + e.getAmsNo();
            default -> throw new IllegalStateException(event.toString());
        });
    }

    ObjectNode view(BambuMqttMessage message, DeviceStatusCache cache) {
        ObjectNode view = mapper.createObjectNode();
        boolean rack = BambuAms.usesToolRack(null, null, message);
        view.put("toolRack", rack);
        view.put("reportedModel", Objects.toString(BambuAms.reportedPrinterModel(message), null));
        view.put("activeSlot", slot(BambuAms.activeSlot(message)));
        view.put("ip", cache.getIp());
        view.put("summary", cache.getStatusSummary());
        view.set("nozzle", mapper.valueToTree(BambuConvertUtils.getNozzleTemperatureInfo(message, rack)));
        ArrayNode units = view.putArray("units");
        for (AmsInstance unit : BambuAms.units(message)) {
            ObjectNode node = units.addObject();
            node.put("id", unit.getId());
            node.put("rack", Objects.toString(BambuAms.rackModel(message, unit), null));
            node.set("trays", trays(BambuAms.trays(message, unit)));
        }
        view.set("external", trays(BambuAms.externalVirtualTrays(message, false)));
        view.set("externalToolRack", trays(BambuAms.externalVirtualTrays(message, true)));
        view.set("externalIds", mapper.valueToTree(BambuAms.externalSlotIds(message)));
        IpcamInfo camera = message.getIpcam();
        if (camera != null) {
            view.put("camera", camera.getLiveviewCamera() + " " + camera.getLiveviewCameraOptions() + " " + camera.isLiveviewDisabled());
        }
        return view;
    }

    static ArrayNode trays(List<AmsTray> trays) {
        ArrayNode nodes = mapper.createArrayNode();
        trays.forEach(tray -> nodes.add(tray.getId() + " " + tray.presence() + " " + tray.getTrayType()));
        return nodes;
    }

    static String slot(BambuAms.Slot slot) { return slot == null ? null : slot.amsNo() + "/" + slot.slotNo(); }

    static ObjectNode taskSlots(BambuMqttMessage message) {
        ObjectNode result = mapper.createObjectNode();
        for (String model : List.of("C12", "O1D", "N10")) {
            StringBuilder text = new StringBuilder();
            for (int ref = -1; ref <= 256; ref++) {
                String slot = slot(BambuAms.taskSlot(model, message, ref));
                if (slot != null) text.append(ref).append('=').append(slot).append(' ');
            }
            result.put(model, text.toString().trim());
        }
        return result;
    }

    public static void main(String[] args) throws Exception {
        ArrayNode cases = (ArrayNode) mapper.readTree(Path.of(args[0]).toFile());
        for (JsonNode item : cases) {
            Recorder recorder = new Recorder();
            ArrayNode steps = mapper.createArrayNode();
            DeviceStatusCache cache = null;
            for (JsonNode payload : item.get("messages")) {
                recorder.events.clear();
                MqttMessage message = new MqttMessage(payload.asText().getBytes(StandardCharsets.UTF_8));
                recorder.callback.messageArrived("report", message);
                ObjectNode step = steps.addObject();
                step.set("events", mapper.valueToTree(recorder.events));
                cache = recorder.service.getDeviceStatus(DEVICE);
                if (cache == null) {
                    step.putNull("status");
                    continue;
                }
                step.set("status", mapper.valueToTree(cache.getMessage()));
                step.set("view", recorder.view(cache.getMessage(), cache));
            }
            ((ObjectNode) item).set("steps", steps);
            if (cache != null) ((ObjectNode) item).set("taskSlots", taskSlots(cache.getMessage()));
        }
        Files.write(Path.of(args[1]), mapper.writeValueAsBytes(cases));
    }

    static Object roundTrip(Object value) {
        try {
            return value instanceof DeviceStatusCache ? mapper.readValue(mapper.writeValueAsString(value), DeviceStatusCache.class) : value;
        } catch (Exception e) {
            throw new IllegalStateException(e);
        }
    }

    interface Answer { Object call(String method); }

    static Object proxy(Class<?> type, Answer answer) {
        return Proxy.newProxyInstance(type.getClassLoader(), new Class<?>[]{type}, (p, method, a) -> answer.call(method.getName()));
    }

    static void set(Object target, String name, Object value) throws Exception {
        Field field = target.getClass().getDeclaredField(name);
        field.setAccessible(true);
        field.set(target, value);
    }
}
