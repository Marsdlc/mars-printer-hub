package cn.mars.marsprinterhub.bambu.model;

import com.fasterxml.jackson.annotation.JsonIgnoreProperties;
import com.fasterxml.jackson.annotation.JsonProperty;
import lombok.Data;

import java.math.BigInteger;
import java.util.ArrayList;
import java.util.List;

/**
 * AMS实例信息
 * 每个AMS单元的详细状态
 */
@Data
@JsonIgnoreProperties(ignoreUnknown = true)
public class AmsInstance {

    @JsonProperty("id")
    private String id; // AMS索引

    @JsonProperty("humidity")
    private String humidity; // 湿度指数

    @JsonProperty("humidity_raw")
    private Integer humidityRaw; // 原始湿度值

    @JsonProperty("temp")
    private String temp; // 温度

    @JsonProperty("tray")
    private List<AmsTray> tray; // 料盘数组

    @JsonProperty("dry_setting")
    private DrySetting drySetting; // 烘干设置

    @JsonProperty("dry_time")
    private Integer dryTime; // 烘干剩余时间（分钟）

    @JsonProperty("info")
    private Object info; // 信息字段

    @JsonProperty("zone_info")
    private List<AmsZone> zoneInfo;

    public AmsInstance merge(AmsInstance other) {
        if (other == null) {
            return this;
        }

        AmsInstance merged = new AmsInstance();
        merged.setId(mergeValue(this.id, other.id));
        merged.setHumidity(mergeValue(this.humidity, other.humidity));
        merged.setHumidityRaw(mergeValue(this.humidityRaw, other.humidityRaw));
        merged.setTemp(mergeValue(this.temp, other.temp));
        merged.setDrySetting(DrySetting.merge(this.drySetting, other.drySetting));
        merged.setDryTime(mergeValue(this.dryTime, other.dryTime));
        merged.setInfo(mergeValue(this.info, other.info));

        merged.setTray(MqttStatusMerge.byId(this.tray, other.tray, AmsTray::getId, AmsTray::merge));
        merged.setZoneInfo(MqttStatusMerge.byId(this.zoneInfo, other.zoneInfo, AmsZone::getZoneId, AmsZone::merge));

        return merged;
    }

    /**
     * 根据 tray_exist_bits 标记普通四槽 AMS 的物理在位状态，返回新对象（未变化时返回自身）。
     * 只处理编号 0~3 的普通 AMS：AMS HT 有独立编号，AMS 3H/3P 的位布局与 id*4 不一致。
     */
    public AmsInstance withTrayPresence(BigInteger existBits) {
        Integer unitId = BambuAms.id(id);
        if (existBits == null || unitId == null || unitId >= 4 || tray == null
                || AmsRackModel.fromInfo(info) != null) {
            return this;
        }
        boolean changed = false;
        List<AmsTray> trays = new ArrayList<>(tray.size());
        for (AmsTray item : tray) {
            Integer slot = item == null ? null : BambuAms.id(item.getId());
            if (slot == null || slot >= 4) {
                trays.add(item);
                continue;
            }
            boolean exists = existBits.testBit(unitId * 4 + slot);
            if (Boolean.valueOf(exists).equals(item.getExists())) {
                trays.add(item);
                continue;
            }
            AmsTray updated = item.copy();
            updated.setExists(exists);
            trays.add(updated);
            changed = true;
        }
        if (!changed) {
            return this;
        }
        AmsInstance copy = merge(new AmsInstance());
        copy.setTray(trays);
        return copy;
    }

    private static <T> T mergeValue(T existing, T newValue) {
        return newValue != null ? newValue : existing;
    }
}
