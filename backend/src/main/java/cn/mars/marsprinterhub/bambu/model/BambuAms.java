package cn.mars.marsprinterhub.bambu.model;

import cn.mars.marsprinterhub.bambu.mqtt.BambuMqttMessage;
import cn.mars.marsprinterhub.model.enums.PrinterModelEnum;

import java.util.ArrayList;
import java.util.List;
import java.util.Objects;

import static cn.mars.marsprinterhub.constant.BambuConstants.TRAY_EXTERNAL;
import static cn.mars.marsprinterhub.constant.BambuConstants.TRAY_NONE;

public final class BambuAms {

    private static final int FIRST_VIRTUAL_RACK_SLOT = 247;
    private static final int LAST_VIRTUAL_RACK_SLOT = 253;
    private static final int REGULAR_TASK_SLOT_COUNT = 16;
    private static final int AMS_HT_TASK_REF_MIN = 16;
    private static final int AMS_HT_TASK_REF_MAX = 24;
    private static final int AMS_HT_UNIT_MIN = 128;
    private static final int AMS_HT_UNIT_MAX = 136;

    private BambuAms() {
    }

    public static List<AmsInstance> units(BambuMqttMessage message) {
        if (message == null || message.getAms() == null || message.getAms().getAmsList() == null) {
            return List.of();
        }
        return message.getAms().getAmsList().stream()
                .filter(unit -> unit != null && id(unit.getId()) != null)
                .toList();
    }

    public static AmsRackModel rackModel(BambuMqttMessage message, AmsInstance unit) {
        AmsRackModel model = AmsRackModel.fromInfo(unit.getInfo());
        if (model != null) {
            return model;
        }
        for (BambuVersionInfo.Module module : modules(message)) {
            for (AmsRackModel candidate : AmsRackModel.values()) {
                if (module.matches(candidate, unit.getId())) {
                    return candidate;
                }
            }
        }
        return null;
    }

    public static PrinterModelEnum reportedPrinterModel(BambuMqttMessage message) {
        for (BambuVersionInfo.Module module : modules(message)) {
            PrinterModelEnum model = PrinterModelEnum.getEnumByValue(module.getProductName());
            if (model == PrinterModelEnum.H3C || model == PrinterModelEnum.P3C) {
                return model;
            }
        }
        return null;
    }

    private static List<BambuVersionInfo.Module> modules(BambuMqttMessage message) {
        if (message == null || message.getVersionInfo() == null || message.getVersionInfo().getModules() == null) {
            return List.of();
        }
        return message.getVersionInfo().getModules().stream().filter(Objects::nonNull).toList();
    }

    public static boolean usesToolRack(String model, String deviceId, BambuMqttMessage message) {
        return PrinterModelEnum.usesToolRack(model, deviceId) || reportedPrinterModel(message) != null
                || units(message).stream().anyMatch(unit -> rackModel(message, unit) != null);
    }

    public static List<AmsTray> trays(BambuMqttMessage message, AmsInstance unit) {
        AmsRackModel model = rackModel(message, unit);
        List<AmsTray> rawTrays = unit.getTray() != null ? unit.getTray() : List.of();
        if (model == null) {
            return rawTrays.stream().filter(tray -> tray != null && id(tray.getId()) != null).toList();
        }

        List<AmsTray> result = new ArrayList<>(model.getSlotCount());
        for (int slot = 0; slot < model.getSlotCount(); slot++) {
            AmsTray physical = findTray(rawTrays, slot);
            int virtualId = TRAY_NONE - slot;
            AmsTray virtual = isRackVirtualId(virtualId) ? findTray(message.getVirSlot(), virtualId) : null;
            if (virtual != null && virtual.presence() == AmsTray.Presence.LOADED
                    && unit == rackUnitForSlot(message, slot)
                    && (physical == null || physical.presence() == AmsTray.Presence.EMPTY
                        || physical.presence() == AmsTray.Presence.UNKNOWN)) {
                AmsTray overlay = virtual.copy();
                overlay.setId(Integer.toString(slot));
                result.add(overlay);
            } else if (physical != null) {
                result.add(physical);
            } else {
                AmsTray unknown = new AmsTray();
                unknown.setId(Integer.toString(slot));
                result.add(unknown);
            }
        }
        return result;
    }

    public static List<AmsTray> externalVirtualTrays(BambuMqttMessage message, boolean toolRack) {
        if (message.getVirSlot() == null) {
            return List.of();
        }
        Slot active = toolRack ? activeSlot(message) : null;
        return message.getVirSlot().stream().filter(Objects::nonNull)
                .filter(tray -> {
                    Integer trayId = id(tray.getId());
                    return trayId != null && (!toolRack || TRAY_NONE.equals(trayId)
                            || (TRAY_EXTERNAL.equals(trayId)
                                && (tray.hasMaterial() || (active != null && active.amsNo() == TRAY_EXTERNAL))));
                }).toList();
    }

    /**
     * vir_slot 中出现的外挂料盘编号（254/255），不论当前是否装料。
     */
    public static java.util.SortedSet<Integer> externalSlotIds(BambuMqttMessage message) {
        java.util.SortedSet<Integer> ids = new java.util.TreeSet<>();
        if (message == null || message.getVirSlot() == null) {
            return ids;
        }
        for (AmsTray tray : message.getVirSlot()) {
            Integer trayId = tray == null ? null : id(tray.getId());
            if (TRAY_EXTERNAL.equals(trayId) || TRAY_NONE.equals(trayId)) {
                ids.add(trayId);
            }
        }
        return ids;
    }

    /**
     * 将云端任务 amsDetailMapping.ams（扁平槽位编号）解析为设备上的 AMS 编号和槽位。
     * <ul>
     *     <li>0~15：普通 AMS，amsNo = ams / 4，slotNo = ams % 4</li>
     *     <li>16~24：AMS HT，对应设备编号 128 起，单槽</li>
     *     <li>28~36：AMS 3H 的 9 个槽位；37~43：AMS 3P 的 7 个槽位，料架编号取自设备状态中识别出的料架</li>
     *     <li>128~136：AMS HT 设备侧原始编号</li>
     *     <li>254/255：外挂料盘（P1S/A1/A1 mini 任务中可能返回 255，但统一存为 254）</li>
     * </ul>
     *
     * @return 无法准确定位时返回 null，调用方不得据此扣料
     */
    public static Slot taskSlot(String model, BambuMqttMessage message, Integer amsRef) {
        if (amsRef == null || amsRef < 0) {
            return null;
        }
        if (amsRef < REGULAR_TASK_SLOT_COUNT) {
            return new Slot(amsRef >> 2, amsRef & 3);
        }
        if (amsRef <= AMS_HT_TASK_REF_MAX) {
            return new Slot(amsRef - AMS_HT_TASK_REF_MIN + AMS_HT_UNIT_MIN, 0);
        }
        for (AmsRackModel rack : AmsRackModel.values()) {
            int base = rack.getTaskSlotBase();
            if (amsRef >= base && amsRef < base + rack.getSlotCount()) {
                AmsInstance unit = rackUnitOfModel(message, rack);
                return unit == null ? null : new Slot(id(unit.getId()), amsRef - base);
            }
        }
        if (amsRef >= AMS_HT_UNIT_MIN && amsRef <= AMS_HT_UNIT_MAX) {
            return new Slot(amsRef, 0);
        }
        if (TRAY_EXTERNAL.equals(amsRef) || TRAY_NONE.equals(amsRef)) {
            PrinterModelEnum printerModel = PrinterModelEnum.getEnumByValue(model);
            boolean singleExternalLegacy = printerModel == PrinterModelEnum.P1S
                    || printerModel == PrinterModelEnum.A1
                    || printerModel == PrinterModelEnum.A1MINI;
            int external = singleExternalLegacy ? TRAY_EXTERNAL : amsRef;
            return new Slot(external, external);
        }
        return null;
    }

    private static AmsInstance rackUnitOfModel(BambuMqttMessage message, AmsRackModel model) {
        List<AmsInstance> racks = units(message).stream()
                .filter(unit -> rackModel(message, unit) == model)
                .toList();
        return racks.size() == 1 ? racks.getFirst() : null;
    }

    public static AmsTray tray(BambuMqttMessage message, Slot slot) {
        if (message == null || slot == null) {
            return null;
        }
        if (slot.amsNo() == TRAY_EXTERNAL || slot.amsNo() == TRAY_NONE) {
            AmsTray virtual = findTray(message.getVirSlot(), slot.amsNo());
            return virtual != null ? virtual : slot.amsNo() == TRAY_EXTERNAL ? message.getVtTray() : null;
        }
        return units(message).stream()
                .filter(unit -> Objects.equals(id(unit.getId()), slot.amsNo()))
                .findFirst().map(unit -> findTray(trays(message, unit), slot.slotNo())).orElse(null);
    }

    private static AmsTray findTray(List<AmsTray> trays, int slot) {
        if (trays == null) {
            return null;
        }
        return trays.stream().filter(tray -> tray != null && Objects.equals(id(tray.getId()), slot))
                .findFirst().orElse(null);
    }

    public static Slot activeSlot(BambuMqttMessage message) {
        if (message == null) {
            return null;
        }
        DeviceStatus.Extruder extruder = message.getDevice() == null ? null : message.getDevice().getExtruder();
        if (extruder != null && extruder.getInfo() != null) {
            int active = extruder.getState() != null ? (extruder.getState() >> 4) & 0xf : 0;
            DeviceStatus.Extruder.ExtruderInfo entry = extruder.getInfo().stream()
                    .filter(info -> info != null && Objects.equals(info.getId(), active))
                    .findFirst().orElse(null);
            if (entry == null && active < extruder.getInfo().size()) {
                DeviceStatus.Extruder.ExtruderInfo positional = extruder.getInfo().get(active);
                if (positional != null && positional.getId() == null) {
                    entry = positional;
                }
            }
            if (entry != null && entry.getSnow() != null) {
                return decodeSnow(message, entry.getSnow());
            }
        }
        Integer trayNow = message.getAms() != null ? message.getAms().getTrayNow() : null;
        if (trayNow == null || trayNow < 0 || trayNow >= TRAY_NONE) {
            return null;
        }
        if (TRAY_EXTERNAL.equals(trayNow) || (trayNow >= 128 && trayNow <= 136)) {
            return new Slot(trayNow, 0);
        }
        return trayNow < 16 ? new Slot(trayNow >> 2, trayNow & 3) : null;
    }

    private static Slot decodeSnow(BambuMqttMessage message, int snow) {
        if (snow < 0 || snow > 0xffff || snow == 0xff || snow == 0xffff) {
            return null;
        }
        int amsNo = snow >> 8;
        int slotNo = snow & 0xff;
        if (amsNo >= TRAY_EXTERNAL) {
            return slotNo == 0 ? new Slot(amsNo, slotNo) : null;
        }
        if (isRackVirtualId(amsNo)) {
            int physicalSlot = TRAY_NONE - amsNo;
            AmsInstance unit = rackUnitForSlot(message, physicalSlot);
            return slotNo == 0 && unit != null ? new Slot(id(unit.getId()), physicalSlot) : null;
        }
        for (AmsInstance unit : units(message)) {
            if (Objects.equals(id(unit.getId()), amsNo)) {
                AmsRackModel model = rackModel(message, unit);
                if (model != null && slotNo >= model.getSlotCount()) {
                    return null;
                }
                break;
            }
        }
        return new Slot(amsNo, slotNo);
    }

    private static AmsInstance rackUnitForSlot(BambuMqttMessage message, int slotNo) {
        List<AmsInstance> racks = units(message).stream().filter(unit -> {
            AmsRackModel model = rackModel(message, unit);
            return model != null && slotNo < model.getSlotCount();
        }).toList();
        return racks.size() == 1 ? racks.getFirst() : null;
    }

    private static boolean isRackVirtualId(int id) {
        return id >= FIRST_VIRTUAL_RACK_SLOT && id <= LAST_VIRTUAL_RACK_SLOT;
    }

    public static Integer id(String raw) {
        if (raw == null) {
            return null;
        }
        try {
            int id = Integer.parseInt(raw);
            return id >= 0 && id <= 255 ? id : null;
        } catch (NumberFormatException e) {
            return null;
        }
    }

    public record Slot(int amsNo, int slotNo) {
    }
}
