package cn.mars.marsprinterhub.bambu.model;

import com.fasterxml.jackson.annotation.JsonIgnoreProperties;
import com.fasterxml.jackson.annotation.JsonProperty;
import lombok.Data;

import java.math.BigInteger;
import java.util.ArrayList;
import java.util.List;

/**
 * AMS（自动材料系统）状态信息
 */
@Data
@JsonIgnoreProperties(ignoreUnknown = true)
public class AmsStatus {

    @JsonProperty("ams")
    private List<AmsInstance> amsList; // AMS实例列表

    @JsonProperty("tray_now")
    private Integer trayNow; // 当前活动料盘索引（255=无活动，254=外部线轴）

    @JsonProperty("tray_tar")
    private String trayTar; // 目标料盘索引

    /**
     * 物理在位位图（十六进制字符串），普通 AMS 的第 (amsId * 4 + trayId) 位表示该槽有料盘。
     * 不上报托盘 state 的固件（如 P1S）也会上报该字段。
     */
    @JsonProperty("tray_exist_bits")
    private String trayExistBits;

    @JsonProperty("power_on_flag")
    private Boolean powerOnFlag; // 开机标志

    public AmsStatus merge(AmsStatus other) {
        if (other == null) return this;

        AmsStatus merged = new AmsStatus();
        merged.setTrayNow(mergeValue(this.trayNow, other.trayNow));
        merged.setTrayTar(mergeValue(this.trayTar, other.trayTar));
        merged.setPowerOnFlag(mergeValue(this.powerOnFlag, other.powerOnFlag));
        merged.setTrayExistBits(mergeValue(this.trayExistBits, other.trayExistBits));

        merged.setAmsList(MqttStatusMerge.byId(this.amsList, other.amsList, AmsInstance::getId, AmsInstance::merge));

        return merged;
    }

    /**
     * 将 tray_exist_bits 应用到各 AMS 托盘上，返回新对象（未变化时返回自身），不修改共享的旧状态。
     */
    public AmsStatus withTrayPresence() {
        BigInteger bits = parseBits(trayExistBits);
        if (bits == null || amsList == null) {
            return this;
        }
        boolean changed = false;
        List<AmsInstance> units = new ArrayList<>(amsList.size());
        for (AmsInstance unit : amsList) {
            AmsInstance updated = unit == null ? null : unit.withTrayPresence(bits);
            changed |= updated != unit;
            units.add(updated);
        }
        if (!changed) {
            return this;
        }
        AmsStatus copy = merge(new AmsStatus());
        copy.setAmsList(units);
        return copy;
    }

    private static BigInteger parseBits(String bits) {
        if (bits == null || bits.isBlank()) {
            return null;
        }
        try {
            return new BigInteger(bits.trim(), 16);
        } catch (NumberFormatException e) {
            return null;
        }
    }

    private static <T> T mergeValue(T existing, T newValue) {
        return newValue != null ? newValue : existing;
    }
}
