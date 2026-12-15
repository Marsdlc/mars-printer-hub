package cn.mars.marsprinterhub.model.vo;

import lombok.Data;

import java.util.List;

/**
 * 统一流信息
 */
@Data
public class DeviceStreamVO {

    /**
     * 流类型：hls / mjpeg
     */
    private String streamType;

    /**
     * 播放地址
     */
    private String url;

    /**
     * 建议帧率（截图流场景）
     */
    private Double fps;

    /**
     * 时延提示：low / medium
     */
    private String latencyHint;

    /**
     * 当前推流的摄像头：main / birdseye，未上报时为空
     */
    private String liveviewCamera;

    /**
     * 可切换的摄像头，少于两个时不显示切换按钮
     */
    private List<String> liveviewCameras;
}
