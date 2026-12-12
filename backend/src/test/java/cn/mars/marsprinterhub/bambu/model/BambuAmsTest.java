package cn.mars.marsprinterhub.bambu.model;

import cn.mars.marsprinterhub.bambu.mqtt.BambuMqttMessage;
import cn.mars.marsprinterhub.model.enums.PrinterModelEnum;
import cn.mars.marsprinterhub.utils.BambuConvertUtils;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.junit.jupiter.api.Test;

import java.util.List;

import static org.junit.jupiter.api.Assertions.*;

class BambuAmsTest {

    private final ObjectMapper mapper = new ObjectMapper();

    @Test
    void h3cReadsSlotNineAndMergesSparseAmsTrayAndZoneUpdatesById() throws Exception {
        BambuMqttMessage report = read("""
                {"ams":{"ams":[
                  {"id":"0","tray":[{"id":"0","tray_info_idx":"GFA00","tray_type":"PLA"}]},
                  {"id":"32","info":"240002006","tray":[{"id":"8","state":27,"tray_type":"ASA","tray_color":"112233FF"}],
                    "zone_info":[{"zone_id":0,"zone_slots":[5,7],"humidity":"2","humidity_raw":"43",
                      "dry_time":16,"dry_setting":{"dry_duration":10,"dry_temperature":55}},{"zone_id":1,"humidity_raw":"48"}]}
                ]},"device":{"extruder":{"state":1,"info":[{"id":0,"snow":8200,"temp":14418135}]}}}
                """);
        BambuMqttMessage update = read("""
                {"ams":{"ams":[{"id":"32","tray":[{"id":"8","remain":64}],
                  "zone_info":[{"zone_id":1,"temp":"28.3"},{"zone_id":0,"dry_time":0,
                    "dry_setting":{"dry_temperature":60}}]}]}}
                """);
        report.setAms(report.getAms().merge(update.getAms()));
        AmsInstance rack = BambuAms.units(report).get(1);
        assertEquals(AmsRackModel.AMS_3H, BambuAms.rackModel(report, rack));
        assertEquals(9, BambuAms.trays(report, rack).size());
        assertEquals(new BambuAms.Slot(32, 8), BambuAms.activeSlot(report));
        AmsTray tray = BambuAms.tray(report, BambuAms.activeSlot(report));
        assertEquals("ASA", tray.getTrayType());
        assertEquals("112233FF", tray.getTrayColor());
        assertEquals(64, tray.getRemain());
        assertEquals(List.of(5, 7), rack.getZoneInfo().getFirst().getZoneSlots());
        assertEquals(43, rack.getZoneInfo().getFirst().getHumidityRaw());
        assertEquals(0, rack.getZoneInfo().getFirst().getDryTime());
        assertEquals(10, rack.getZoneInfo().getFirst().getDrySetting().getDryDuration());
        assertEquals(60, rack.getZoneInfo().getFirst().getDrySetting().getDryTemperature());
        assertEquals("28.3", rack.getZoneInfo().getLast().getTemp());
        assertEquals(48, rack.getZoneInfo().getLast().getHumidityRaw());
        assertEquals("PLA", BambuAms.tray(report, new BambuAms.Slot(0, 0)).getTrayType());
        BambuConvertUtils.NozzleTemperatureInfo nozzle = BambuConvertUtils.getNozzleTemperatureInfo(report, true);
        assertEquals("single", nozzle.getActiveNozzle());
        assertEquals(215, nozzle.getNozzleTemp());
        assertEquals(220, nozzle.getTargetNozzleTemp());
    }

    @Test
    void p3cUsesReportedUnitIdAndSupportsSlotSeven() throws Exception {
        BambuMqttMessage report = read("""
                {"ams":{"ams":[{"id":"36","info":7,"tray":[{"id":"6","state":9}]}]},
                  "device":{"extruder":{"info":[{"id":0,"snow":9222}]}}}
                """);
        assertEquals(AmsRackModel.AMS_3P, BambuAms.rackModel(report, BambuAms.units(report).getFirst()));
        assertEquals(7, BambuAms.trays(report, BambuAms.units(report).getFirst()).size());
        assertEquals(new BambuAms.Slot(36, 6), BambuAms.activeSlot(report));
        assertEquals(AmsTray.Presence.LOADED, BambuAms.tray(report, BambuAms.activeSlot(report)).presence());
        report.getDevice().getExtruder().getInfo().getFirst().setSnow(9223);
        assertNull(BambuAms.activeSlot(report));
        assertTrue(BambuAms.usesToolRack(null, null, report));
        assertTrue(PrinterModelEnum.usesToolRack("N11-V2", null));
    }

    @Test
    void virtualRackTrayUsesPhysicalSlotAddressAndClearsWithoutAStaleOverlay() throws Exception {
        BambuMqttMessage report = read("""
                {"ams":{"ams":[{"id":"32","info":"6","tray":[{"id":"8","state":160}]}]},
                  "vir_slot":[{"id":"247","tray_type":"TPU"},{"id":"255","tray_type":"PLA"}],
                  "device":{"extruder":{"state":1,"info":[{"id":0,"snow":63232}]}}}
                """);
        BambuAms.Slot slot = new BambuAms.Slot(32, 8);
        assertEquals(slot, BambuAms.activeSlot(report));
        assertEquals("TPU", BambuAms.tray(report, slot).getTrayType());
        assertEquals(List.of("255"), BambuAms.externalVirtualTrays(report, true).stream().map(AmsTray::getId).toList());

        BambuMqttMessage update = read("""
                {"vir_slot":[{"id":"247","state":1}]}
                """);
        report.setVirSlot(MqttStatusMerge.byId(report.getVirSlot(), update.getVirSlot(), AmsTray::getId, AmsTray::mergeVirtual));
        assertEquals(AmsTray.Presence.EMPTY, BambuAms.tray(report, slot).presence());
        assertNull(BambuAms.tray(report, slot).getTrayType());
    }

    @Test
    void readingAndMissingFieldsAreNotAnEmptyTray() throws Exception {
        AmsTray loaded = mapper.readValue("""
                {"id":"7","state":27,"tray_info_idx":"GFA00","tray_type":"PLA"}
                """, AmsTray.class);
        AmsTray reading = mapper.readValue("""
                {"id":"7","state":5}
                """, AmsTray.class);
        AmsTray sparse = mapper.readValue("""
                {"id":"7","remain":42}
                """, AmsTray.class);
        assertEquals(AmsTray.Presence.READING, loaded.merge(reading).presence());
        assertEquals("PLA", loaded.merge(reading).getTrayType());
        assertEquals(AmsTray.Presence.LOADED, loaded.merge(sparse).presence());
        AmsTray empty = mapper.readValue("""
                {"id":"7","state":160}
                """, AmsTray.class);
        assertEquals(AmsTray.Presence.EMPTY, loaded.merge(reading).merge(empty).presence());
        assertNull(loaded.merge(empty).getTrayType());
    }

    @Test
    void legacyFourSlotAmsHtAndExternalSourcesKeepTheirOwnAddresses() throws Exception {
        BambuMqttMessage report = read("""
                {"ams":{"tray_now":"7","ams":[{"id":"1","tray":[{"id":"3","tray_type":"ABS"}]}]},
                  "vt_tray":{"id":"254","tray_type":"PETG"}}
                """);
        assertEquals(new BambuAms.Slot(1, 3), BambuAms.activeSlot(report));
        assertEquals("ABS", BambuAms.tray(report, BambuAms.activeSlot(report)).getTrayType());
        report.getAms().setTrayNow(128);
        assertEquals(new BambuAms.Slot(128, 0), BambuAms.activeSlot(report));
        report.getAms().setTrayNow(254);
        assertEquals("PETG", BambuAms.tray(report, BambuAms.activeSlot(report)).getTrayType());
        report.getAms().setTrayNow(255);
        assertNull(BambuAms.activeSlot(report));
        assertNull(BambuAms.activeSlot(read("""
                {"device":{"extruder":{"info":[{"id":0,"snow":255}]}}}
                """)));
        assertEquals(new BambuAms.Slot(255, 0), BambuAms.activeSlot(read("""
                {"device":{"extruder":{"info":[{"id":0,"snow":65280}]}}}
                """)));
    }

    @Test
    void versionModuleCanIdentifyARackWithoutAssumingItsUnitId() throws Exception {
        BambuMqttMessage report = read("""
                {"ams":{"ams":[{"id":"35","tray":[]}]},
                 "versionInfo":{"module":[{"name":"ota","product_name":"Bambu Lab H3C"},{"name":"n10a/35"}]}}
                """);
        assertEquals(PrinterModelEnum.H3C, BambuAms.reportedPrinterModel(report));
        assertEquals(AmsRackModel.AMS_3H, BambuAms.rackModel(report, BambuAms.units(report).getFirst()));
    }

    private BambuMqttMessage read(String json) throws Exception {
        return mapper.readValue(json, BambuMqttMessage.class);
    }
}
