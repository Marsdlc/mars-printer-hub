package cn.mars.marsprinterhub.bambu.model;

import com.fasterxml.jackson.annotation.JsonAlias;
import com.fasterxml.jackson.annotation.JsonIgnoreProperties;
import lombok.Data;

import java.util.List;

@Data
@JsonIgnoreProperties(ignoreUnknown = true)
public class AmsZone {
    @JsonAlias("zone_id")
    private Integer zoneId;
    @JsonAlias("zone_slots")
    private List<Integer> zoneSlots;
    private String temp;
    @JsonAlias("humidity_raw")
    private Integer humidityRaw;
    @JsonAlias("dry_time")
    private Integer dryTime;
    @JsonAlias("dry_setting")
    private DrySetting drySetting;

    public AmsZone merge(AmsZone update) {
        AmsZone merged = new AmsZone();
        merged.zoneId = zoneId;
        merged.zoneSlots = update.zoneSlots != null ? update.zoneSlots : zoneSlots;
        merged.temp = update.temp != null ? update.temp : temp;
        merged.humidityRaw = update.humidityRaw != null ? update.humidityRaw : humidityRaw;
        merged.dryTime = update.dryTime != null ? update.dryTime : dryTime;
        merged.drySetting = DrySetting.merge(drySetting, update.drySetting);
        return merged;
    }
}
