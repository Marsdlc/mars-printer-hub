package cn.mars.marsprinterhub.bambu.model;

import com.fasterxml.jackson.annotation.JsonIgnore;
import com.fasterxml.jackson.annotation.JsonIgnoreProperties;
import com.fasterxml.jackson.annotation.JsonProperty;
import com.fasterxml.jackson.annotation.JsonSetter;
import com.fasterxml.jackson.databind.JsonNode;
import lombok.Data;

import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.TreeSet;

/**
 * 摄像头信息，对应 MQTT print.ipcam。
 * <p>
 * 只解析实时画面相关的三个字段。其余字段（agora_service、ipcam_record 等）会随切换摄像头联动变化，
 * 不参与解析和比较。打印机只有一路 RTSP 通道（/streaming/live/1），current_liveview 决定这一路推哪个摄像头。
 */
@Data
@JsonIgnoreProperties(ignoreUnknown = true)
public class IpcamInfo {

    /**
     * 实时画面可选摄像头的编号与名称，编号来自 Bambu Studio 的 LiveviewCameraType。
     */
    public static final Map<Integer, String> LIVEVIEW_CAMERAS = Map.of(
            4, "main",
            5, "birdseye"
    );

    /**
     * 局域网实时画面关闭时 rtsp_url 的取值
     */
    public static final String RTSP_DISABLED = "disable";

    /**
     * 当前推流的摄像头编号
     */
    @JsonProperty("current_liveview")
    private Integer currentLiveview;

    /**
     * 实时画面可切换的摄像头编号
     */
    @JsonProperty("support_liveview_cams")
    private List<Integer> supportLiveviewCams;

    /**
     * 打印机上报的 RTSP 地址，局域网实时画面关闭时为 disable
     */
    @JsonProperty("rtsp_url")
    private String rtspUrl;

    /**
     * 容错解析：非整数（含布尔值）的编号直接忽略，避免一个异常字段导致整条状态报文反序列化失败。
     */
    @JsonSetter("current_liveview")
    public void setCurrentLiveview(JsonNode node) {
        this.currentLiveview = node != null && node.isIntegralNumber() ? node.intValue() : null;
    }

    @JsonSetter("support_liveview_cams")
    public void setSupportLiveviewCams(JsonNode node) {
        if (node == null || !node.isArray()) {
            this.supportLiveviewCams = null;
            return;
        }
        List<Integer> cams = new ArrayList<>();
        node.forEach(item -> {
            if (item.isIntegralNumber()) {
                cams.add(item.intValue());
            }
        });
        this.supportLiveviewCams = cams;
    }

    public IpcamInfo merge(IpcamInfo other) {
        if (other == null) {
            return this;
        }
        IpcamInfo merged = new IpcamInfo();
        merged.currentLiveview = other.currentLiveview != null ? other.currentLiveview : this.currentLiveview;
        merged.supportLiveviewCams = other.supportLiveviewCams != null ? other.supportLiveviewCams : this.supportLiveviewCams;
        merged.rtspUrl = other.rtspUrl != null ? other.rtspUrl : this.rtspUrl;
        return merged;
    }

    /**
     * 用户是否在打印机上关闭了局域网实时画面
     */
    @JsonIgnore
    public boolean isLiveviewDisabled() {
        return RTSP_DISABLED.equals(rtspUrl);
    }

    /**
     * 当前推流的摄像头名称，未上报或编号未知时返回 null
     */
    @JsonIgnore
    public String getLiveviewCamera() {
        return currentLiveview == null ? null : LIVEVIEW_CAMERAS.get(currentLiveview);
    }

    /**
     * 可切换的已知摄像头名称，按编号升序
     */
    @JsonIgnore
    public List<String> getLiveviewCameraOptions() {
        if (supportLiveviewCams == null) {
            return List.of();
        }
        return new TreeSet<>(supportLiveviewCams).stream()
                .map(LIVEVIEW_CAMERAS::get)
                .filter(Objects::nonNull)
                .toList();
    }

    /**
     * 是否有两个及以上可切换的摄像头
     */
    @JsonIgnore
    public boolean isLiveviewSwitchSupported() {
        return getLiveviewCameraOptions().size() > 1;
    }

    /**
     * 摄像头名称转编号，名称未知时返回 null
     */
    public static Integer cameraId(String name) {
        return LIVEVIEW_CAMERAS.entrySet().stream()
                .filter(entry -> entry.getValue().equals(name))
                .map(Map.Entry::getKey)
                .findFirst()
                .orElse(null);
    }
}
