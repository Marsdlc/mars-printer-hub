package cn.mars.marsprinterhub.bambu.model;

import cn.hutool.core.util.StrUtil;
import com.fasterxml.jackson.annotation.JsonAnySetter;
import com.fasterxml.jackson.annotation.JsonIgnore;
import com.fasterxml.jackson.annotation.JsonIgnoreProperties;
import com.fasterxml.jackson.annotation.JsonProperty;
import lombok.AccessLevel;
import lombok.Data;
import lombok.EqualsAndHashCode;
import lombok.Getter;
import lombok.Setter;
import lombok.ToString;

/**
 * AMS料盘信息
 * 包含每个料盘的材料详细信息
 */
@Data
@JsonIgnoreProperties(ignoreUnknown = true)
public class AmsTray {

    /**
     * 卸料后由固件补发的“仅 ID”报文，合成为该状态值，表示确认空槽。
     */
    private static final int CLEARED_STATE = 0;

    @JsonProperty("id")
    private String id; // 料盘ID

    @JsonProperty("remain")
    private Integer remain; // 剩余材料长度

    @JsonProperty("tray_info_idx")
    private String trayInfoIdx; // 材料信息索引

    @JsonProperty("tray_type")
    private String trayType; // 材料类型（如PLA, ABS）

    @JsonProperty("tray_color")
    private String trayColor; // 颜色（RRGGBBAA格式）

    @JsonProperty("nozzle_temp_max")
    private String nozzleTempMax; // 最大喷嘴温度

    @JsonProperty("nozzle_temp_min")
    private String nozzleTempMin; // 最小喷嘴温度

    @JsonProperty("state")
    private Integer state; // 状态字段

    /**
     * 物理在位标记，由 AMS 级别的 tray_exist_bits 推导，不是打印机直接上报的托盘字段。
     * null 表示未知（固件未上报，或该 AMS 类型的位布局未知）。
     */
    @JsonProperty("exists")
    private Boolean exists;

    /**
     * 反序列化时是否出现了上面未建模的其他字段（如 k、tag_uid）。
     * 仅用于识别“只有 id”的卸料报文，不参与序列化与比较。
     */
    @JsonIgnore
    @Getter(AccessLevel.NONE)
    @Setter(AccessLevel.NONE)
    @EqualsAndHashCode.Exclude
    @ToString.Exclude
    private boolean otherFieldsReported;

    @JsonAnySetter
    void reportOtherField(String name, Object value) {
        otherFieldsReported = true;
    }

    public enum Presence { EMPTY, READING, LOADED, UNKNOWN }

    /**
     * 判断槽位在位状态。优先级：state 位 > tray_exist_bits > 耗材资料。
     */
    public Presence presence() {
        if (state != null && state >= 0) {
            if ((state & 1) == 0) {
                return Presence.EMPTY;
            }
            // 旧固件 state 只有 0~3，3 表示已装载；新固件以 STEADY(0x08) 位表示稳定装载
            if (state <= 3) {
                return state == 3 ? Presence.LOADED : Presence.READING;
            }
            return (state & 8) != 0 ? Presence.LOADED : Presence.READING;
        }
        if (exists != null) {
            // 无 RFID 的第三方耗材没有资料，但 tray_exist_bits 仍会报告其在位
            return exists ? Presence.LOADED : Presence.EMPTY;
        }
        if (hasMaterial()) {
            return Presence.LOADED;
        }
        return trayInfoIdx != null && trayInfoIdx.isBlank() ? Presence.EMPTY : Presence.UNKNOWN;
    }

    public boolean hasMaterial() {
        return StrUtil.isNotBlank(trayInfoIdx) || (StrUtil.isNotBlank(trayType) && !"Empty".equalsIgnoreCase(trayType));
    }

    /**
     * 报文只携带 id（不含 state 及任何其他字段）。
     * 不上报 state 的固件（如 A1 mini + BMCU）用这种报文表示槽位已卸料。
     */
    public boolean idOnlyUpdate() {
        return id != null && state == null && remain == null && trayInfoIdx == null && trayType == null
                && trayColor == null && nozzleTempMax == null && nozzleTempMin == null && exists == null
                && !otherFieldsReported;
    }

    /**
     * 报文只携带 id 和 state。
     */
    private boolean stateOnlyUpdate() {
        return id != null && state != null && remain == null && trayInfoIdx == null && trayType == null
                && trayColor == null && nozzleTempMax == null && nozzleTempMin == null && exists == null
                && !otherFieldsReported;
    }

    public AmsTray merge(AmsTray other) {
        if (other == null) {
            return this;
        }

        if (other.idOnlyUpdate()) {
            return cleared(mergeValue(this.id, other.id), CLEARED_STATE);
        }

        AmsTray merged = new AmsTray();
        merged.setId(mergeValue(this.id, other.id));
        merged.setState(mergeValue(this.state, other.state));
        merged.setExists(mergeValue(this.exists, other.exists));

        // 缺失字段是增量更新。只在确认空槽时清除旧耗材信息。
        if (other.presence() == Presence.EMPTY) {
            merged.setState(other.state);
            merged.setTrayInfoIdx(other.trayInfoIdx);
            return merged;
        }
        // 空槽之后收到不带 state 的耗材资料（含无 RFID 时的空白资料），改由在位位或资料判断
        if (other.state == null && presence() == Presence.EMPTY
                && (other.hasMaterial() || other.trayInfoIdx != null)) {
            merged.setState(null);
        }

        // 正常托盘：执行完整 merge
        merged.setRemain(mergeValue(this.remain, other.remain));
        merged.setTrayInfoIdx(mergeValue(this.trayInfoIdx, other.trayInfoIdx));
        merged.setTrayType(mergeValue(this.trayType, other.trayType));
        merged.setTrayColor(mergeValue(this.trayColor, other.trayColor));
        merged.setNozzleTempMax(mergeValue(this.nozzleTempMax, other.nozzleTempMax));
        merged.setNozzleTempMin(mergeValue(this.nozzleTempMin, other.nozzleTempMin));

        return merged;
    }

    /**
     * 虚拟槽（vir_slot）合并：仅 id/state 的报文表示槽位被清空，旧耗材资料必须丢弃。
     */
    public AmsTray mergeVirtual(AmsTray update) {
        if (update == null) {
            return this;
        }
        if (update.stateOnlyUpdate()) {
            return cleared(update.id, update.state);
        }
        if (update.idOnlyUpdate()) {
            return cleared(mergeValue(this.id, update.id), CLEARED_STATE);
        }
        AmsTray merged = merge(update);
        // 清空后重新装料但未带 state 时，不能沿用清空时的 state
        if (update.state == null && update.hasMaterial() && presence() != Presence.LOADED) {
            merged.setState(null);
        }
        return merged;
    }

    public AmsTray copy() {
        AmsTray copy = new AmsTray();
        copy.id = id;
        copy.remain = remain;
        copy.trayInfoIdx = trayInfoIdx;
        copy.trayType = trayType;
        copy.trayColor = trayColor;
        copy.nozzleTempMax = nozzleTempMax;
        copy.nozzleTempMin = nozzleTempMin;
        copy.state = state;
        copy.exists = exists;
        return copy;
    }

    private static AmsTray cleared(String id, Integer state) {
        AmsTray cleared = new AmsTray();
        cleared.id = id;
        cleared.state = state;
        return cleared;
    }

    private static <T> T mergeValue(T existing, T newValue) {
        return newValue != null ? newValue : existing;
    }

    /**
     * 判断是否为空托盘（没有装料）
     */
    @JsonIgnore
    public boolean isEmptyTray() {
        return presence() == Presence.EMPTY;
    }
}
