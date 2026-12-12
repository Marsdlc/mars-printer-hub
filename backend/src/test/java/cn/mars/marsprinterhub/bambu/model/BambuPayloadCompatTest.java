package cn.mars.marsprinterhub.bambu.model;

import cn.mars.marsprinterhub.bambu.mqtt.BambuMqttMessage;
import cn.mars.marsprinterhub.config.JsonConfig;
import cn.mars.marsprinterhub.model.enums.PrinterModelEnum;
import cn.mars.marsprinterhub.service.cache.DeviceStatusCache;
import com.fasterxml.jackson.databind.JsonNode;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.CsvSource;
import org.junit.jupiter.api.Test;
import org.springframework.http.converter.json.Jackson2ObjectMapperBuilder;

import java.io.InputStream;

import static org.junit.jupiter.api.Assertions.*;

class BambuPayloadCompatTest {

    private final ObjectMapper mapper = new JsonConfig().jacksonObjectMapper(new Jackson2ObjectMapperBuilder());

    @ParameterizedTest
    @CsvSource({"MOCK-H3C.json, H3C, AMS_3H, 9", "MOCK-P3C.json, P3C, AMS_3P, 7"})
    void upstreamFullPayloadsParse(String file, PrinterModelEnum printer, AmsRackModel rack, int slots) throws Exception {
        JsonNode root;
        try (InputStream in = getClass().getResourceAsStream("/bambu/" + file)) {
            assertNotNull(in);
            root = mapper.readTree(in);
        }
        BambuMqttMessage message = mapper.treeToValue(root.path("pushall").path("print"), BambuMqttMessage.class);
        message.setVersionInfo(mapper.treeToValue(root.path("get_version").path("info"), BambuVersionInfo.class));
        message.setAms(message.getAms().withTrayPresence());

        assertEquals(printer, BambuAms.reportedPrinterModel(message));
        AmsInstance unit = BambuAms.units(message).getFirst();
        assertEquals(rack, BambuAms.rackModel(message, unit));
        assertEquals(slots, BambuAms.trays(message, unit).size());
        // 料架的 tray_exist_bits 位布局未知，不能据此判断在位
        assertTrue(BambuAms.trays(message, unit).stream().allMatch(tray -> tray.getExists() == null));
        // net.info 为空数组时不能抛异常
        assertEquals("", DeviceStatusCache.builder().message(message).build().getIp());
    }

    @Test
    void existBitsUseFourBitsPerRegularAmsAndSkipAmsHt() throws Exception {
        BambuMqttMessage message = mapper.readValue("""
                {"ams":{"tray_exist_bits":"10eff","ams":[
                  {"id":"0","tray":[{"id":"0"},{"id":"1"},{"id":"2"},{"id":"3"}]},
                  {"id":"2","tray":[{"id":"0"},{"id":"1"},{"id":"2"},{"id":"3"}]},
                  {"id":"128","tray":[{"id":"0"}]}]}}
                """, BambuMqttMessage.class);
        AmsStatus original = message.getAms();
        AmsStatus applied = original.withTrayPresence();
        assertNotSame(original, applied);
        assertNull(original.getAmsList().getFirst().getTray().getFirst().getExists(), "原对象不可被修改");
        assertEquals(java.util.List.of(false, true, true, true), applied.getAmsList().get(1).getTray().stream()
                .map(AmsTray::getExists).toList());
        assertNull(applied.getAmsList().get(2).getTray().getFirst().getExists());
        assertSame(applied, applied.withTrayPresence());

        message.getAms().setTrayExistBits("zz");
        assertSame(message.getAms(), message.getAms().withTrayPresence());
    }

    @Test
    void versionInfoMergesModulesById() {
        BambuVersionInfo first = new BambuVersionInfo();
        first.setModules(java.util.List.of(module("ota", "Bambu Lab H3C"), module("n10a/35", null)));
        BambuVersionInfo partial = new BambuVersionInfo();
        partial.setModules(java.util.List.of(module("ap2", null), module("ota", null)));
        BambuVersionInfo merged = BambuVersionInfo.merge(first, partial);
        assertEquals(java.util.List.of("ota", "n10a/35", "ap2"),
                merged.getModules().stream().map(BambuVersionInfo.Module::getName).toList());
        assertEquals("Bambu Lab H3C", merged.getModules().getFirst().getProductName());
        assertSame(first, BambuVersionInfo.merge(first, null));
    }

    private static BambuVersionInfo.Module module(String name, String productName) {
        BambuVersionInfo.Module module = new BambuVersionInfo.Module();
        module.setName(name);
        module.setProductName(productName);
        return module;
    }
}
