package cn.mars.marsprinterhub.bambu.model;

import cn.mars.marsprinterhub.bambu.mqtt.BambuMqttMessage;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;

import static org.junit.jupiter.api.Assertions.*;

/**
 * 云端任务 amsDetailMapping.ams 到设备槽位的映射，数据来源见 ha-bambulab tests/pybambu/test_rack_ams_slots.py。
 */
class BambuTaskSlotTest {

    private final ObjectMapper mapper = new ObjectMapper();

    @Test
    void p3cCloudJobMapsToTheReportedAms3pUnit() throws Exception {
        BambuMqttMessage p3c = read("""
                {"ams":{"ams":[{"id":"33","info":"240002007","tray":[]},{"id":"0","tray":[]}]}}
                """);
        // 真实 P3C 四色任务：ams 37/38/39/40 → AMS 3P(编号 33) 的第 1~4 槽
        assertEquals(new BambuAms.Slot(33, 0), BambuAms.taskSlot("N11", p3c, 37));
        assertEquals(new BambuAms.Slot(33, 3), BambuAms.taskSlot("N11", p3c, 40));
        assertEquals(new BambuAms.Slot(33, 6), BambuAms.taskSlot("N11", p3c, 43));
        // 混接的普通 AMS 仍按 4 槽编码
        assertEquals(new BambuAms.Slot(1, 1), BambuAms.taskSlot("N11", p3c, 5));
        // 该机没有 AMS 3H，不能猜测
        assertNull(BambuAms.taskSlot("N11", p3c, 28));
    }

    @Test
    void h3cRackIdentifiedFromVersionModule() throws Exception {
        BambuMqttMessage h3c = read("""
                {"ams":{"ams":[{"id":"32","tray":[]}]},"versionInfo":{"module":[{"name":"n10a/32"}]}}
                """);
        assertEquals(new BambuAms.Slot(32, 0), BambuAms.taskSlot("N10", h3c, 28));
        assertEquals(new BambuAms.Slot(32, 8), BambuAms.taskSlot("N10", h3c, 36));
        // 状态缺失时无法定位料架
        assertNull(BambuAms.taskSlot("N10", null, 36));
    }

    @Test
    void legacyRangesAreUnchanged() {
        assertEquals(new BambuAms.Slot(3, 3), BambuAms.taskSlot("C12", null, 15));
        assertEquals(new BambuAms.Slot(128, 0), BambuAms.taskSlot("O1D", null, 16));
        assertEquals(new BambuAms.Slot(130, 0), BambuAms.taskSlot("O1D", null, 130));
        assertEquals(new BambuAms.Slot(254, 254), BambuAms.taskSlot("C12", null, 255));
        assertEquals(new BambuAms.Slot(255, 255), BambuAms.taskSlot("O1D", null, 255));
        assertNull(BambuAms.taskSlot("O1D", null, 26));
        assertNull(BambuAms.taskSlot("O1D", null, null));
    }

    private BambuMqttMessage read(String json) throws Exception {
        return mapper.readValue(json, BambuMqttMessage.class);
    }
}
