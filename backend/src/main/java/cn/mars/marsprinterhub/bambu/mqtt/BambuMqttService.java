package cn.mars.marsprinterhub.bambu.mqtt;

import cn.hutool.core.util.StrUtil;
import cn.mars.marsprinterhub.bambu.config.BambuRegionConfig;
import cn.mars.marsprinterhub.event.core.EventPublisher;
import cn.mars.marsprinterhub.event.events.SseNotificationEvent;
import cn.mars.marsprinterhub.exception.BusinessException;
import cn.mars.marsprinterhub.model.entity.Printer;
import cn.mars.marsprinterhub.model.entity.User;
import cn.mars.marsprinterhub.model.enums.BambuRegionEnum;
import cn.mars.marsprinterhub.model.enums.MqttConnectionTypeEnum;
import cn.mars.marsprinterhub.service.PrinterService;
import cn.mars.marsprinterhub.service.UserService;
import cn.mars.marsprinterhub.utils.FilamentUtils;
import cn.mars.marsprinterhub.utils.RedisUtils;
import com.fasterxml.jackson.databind.ObjectMapper;
import jakarta.annotation.PreDestroy;
import jakarta.annotation.Resource;
import lombok.extern.slf4j.Slf4j;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.stereotype.Service;

import java.util.HashMap;
import java.util.LinkedHashMap;
import java.util.Map;
import java.util.Set;

import static cn.mars.marsprinterhub.constant.RedisConstants.DEVICE_LAST_STATUS_PREFIX;
import static cn.mars.marsprinterhub.constant.RedisConstants.DEVICE_STATUS_PREFIX;
import static cn.mars.marsprinterhub.exception.ErrorCode.AUTHENTICATION_FAILED;
import static cn.mars.marsprinterhub.exception.ErrorCode.SEND_MESSAGE_FAILED;

/**
 * 拓竹MQTT服务
 * 提供MQTT连接管理和打印控制的高级业务逻辑
 */
@Slf4j
@Service
public class BambuMqttService {

    @Value("${bambu.intranet}")
    private boolean isIntranet;
    @Value("${bambu.lan-connect:true}")
    private boolean lanConnect;
    @Resource
    private BambuMqttClientManager clientManager;
    @Resource
    private UserService userService;
    @Resource
    private PrinterService printerService;
    @Resource
    private ObjectMapper objectMapper;
    @Resource
    private FilamentUtils filamentUtils;
    @Resource
    private RedisUtils redisUtils;
    @Resource
    private EventPublisher eventPublisher;
    @Resource
    private BambuRegionConfig bambuRegionConfig;

    /**
     * 使用用户信息连接打印机
     *
     * @param deviceId 设备 ID
     * @param user     用户信息
     */
    public boolean doConnect(String deviceId, User user) {
        log.info("开始连接打印机，设备id : {}", deviceId);
        validateConnectUser(user);
        return connectClient(deviceId, user);
    }

    private void validateConnectUser(User user) {
        if (user == null || user.getId() == null || user.getBambuUserId() == null || user.getBambuToken() == null) {
            throw new BusinessException(AUTHENTICATION_FAILED);
        }
    }

    private boolean connectClient(String deviceId, User user) {
        if (isIntranet && lanConnect && connectByIntranet(deviceId, user)) {
            log.info("成功连接到局域网 mqtt，设备: {}", deviceId);
            return true;
        }

        return connectByCloud(deviceId, user);
    }

    private boolean connectByCloud(String deviceId, User user) {
        String username = "u_" + user.getBambuUserId();
        BambuMqttConnectionInfo cloudConnection = BambuMqttConnectionInfo.createCloudConnection(
                deviceId,
                username,
                user.getBambuToken(),
                bambuRegionConfig.getCloudMqttHost(resolveBambuRegion(user))
        );
        try {
            clientManager.createClient(user.getId(), cloudConnection);
            // 连接成功通知前端更新页面
            SseNotificationEvent event = new SseNotificationEvent(user.getId(), deviceId);
            eventPublisher.publish(event);
            log.info("成功连接到云端 mqtt， 设备: {}", deviceId);
            return true;
        } catch (Exception e) {
            log.error("连接云端 mqtt 失败，设备: {}，error: {}", deviceId, e.getClass().getSimpleName());
            return false;
        }
    }

    private BambuRegionEnum resolveBambuRegion(User user) {
        if (user == null) {
            return BambuRegionEnum.CHINA;
        }
        BambuRegionEnum regionEnum = BambuRegionEnum.fromValue(user.getBambuRegion());
        return regionEnum == null ? BambuRegionEnum.CHINA : regionEnum;
    }

    private boolean connectByIntranet(String deviceId, User user) {
        // 从数据库中获取打印机信息
        Printer printer = printerService.getByDeviceId(deviceId);

        // 优先尝试局域网连接
        if (printer != null && StrUtil.isNotBlank(printer.getIpAddress()) && StrUtil.isNotBlank(printer.getAccessCode())) {
            try {
                BambuMqttConnectionInfo localConnection = BambuMqttConnectionInfo.createLocalConnection(
                        deviceId,
                        printer.getIpAddress(),
                        printer.getAccessCode()
                );
                clientManager.createClient(user.getId(), localConnection);
                return true;
            } catch (Exception e) {
                return false;
            }
        }
        return false;
    }

    /**
     * 断开连接
     */
    public void disconnectPrinter(String deviceId) {
        try {
            log.info("断开设备连接: deviceId={}", deviceId);
            clientManager.disconnectClient(deviceId);
            log.info("设备连接断开成功: deviceId={}", deviceId);
        } catch (Exception e) {
            log.error("断开连接失败: deviceId={}, error={}", deviceId, e.getClass().getSimpleName());
        }
    }

    /**
     * 断开所有连接
     */
    public void disconnectAllPrinters() {
        try {
            log.info("断开所有设备连接");
            Set<String> connectedDevices = getConnectedDevices();
            for (String deviceId : connectedDevices) {
                try {
                    disconnectPrinter(deviceId);
                } catch (Exception e) {
                    log.error("断开设备连接失败: deviceId={}, error={}", deviceId, e.getClass().getSimpleName());
                }
            }
            log.info("所有设备连接断开完成");
        } catch (Exception e) {
            log.error("断开所有连接失败: error={}", e.getClass().getSimpleName());
        }
    }

    /**
     * 检查连接状态
     */
    public boolean isConnected(String deviceId) {
        return clientManager.isConnected(deviceId);
    }

    /**
     * 获取连接状态
     */
    public MqttConnectionTypeEnum getConnectionStatus(String deviceId) {
        return clientManager.getConnectionType(deviceId);
    }

    /**
     * 获取已连接设备列表
     */
    public Set<String> getConnectedDevices() {
        return clientManager.getConnectedDevices();
    }

    /**
     * 获取指定用户当前已连接的设备 ID
     */
    public Set<String> getUserConnectedDevices(Long userId) {
        return clientManager.getUserConnectedDevices(userId);
    }

    /**
     * 应用关闭时优雅断开 MQTT
     */
    @PreDestroy
    public void onShutdown() {
        try {
            log.info("应用关闭：正在断开所有 MQTT 连接...");
            disconnectAllPrinters();
        } catch (Exception e) {
            log.warn("应用关闭时断开连接失败：{}", e.getClass().getSimpleName());
        }
    }

    /**
     * 强制刷新
     */
    public void refresh(String deviceId) {
        // 断开链接
        disconnectPrinter(deviceId);
        // 删除 redis 缓存
        redisUtils.delete(DEVICE_STATUS_PREFIX + deviceId);
        redisUtils.delete(DEVICE_LAST_STATUS_PREFIX + deviceId);
        // 重新建立连接
        doConnect(deviceId, userService.getCurrentUser());
        // 延迟2秒
        waitStabilization(2000);
        // 请求全量数据
        pushAllStatus(deviceId);
    }

    /**
     * 发送命令
     */
    public void sendCommand(String deviceId, String command) {
        try {
            clientManager.publishMessage(deviceId, command);
        } catch (Exception e) {
            log.error("发送命令失败: deviceId={}, error={}", deviceId, e.getClass().getSimpleName());
            throw new BusinessException(SEND_MESSAGE_FAILED);
        }
    }

    /**
     * 推送所有状态信息
     * 发送pushall命令获取设备的完整状态信息
     */
    public void pushAllStatus(String deviceId) {
        try {
            String pushAllCommand = "{\"pushing\":{\"sequence_id\":\"0\",\"command\":\"pushall\"}}";
            sendCommand(deviceId, pushAllCommand);
        } catch (Exception e) {
            log.error("推送所有状态失败: deviceId={}, error={}", deviceId, e.getClass().getSimpleName());
            throw new BusinessException(SEND_MESSAGE_FAILED);
        }
        clientManager.requestVersionInfo(deviceId);
    }

    /**
     * 发送 AMS 槽位耗材设置命令
     */
    public void amsFilamentSetting(String deviceId, Integer amsNo, Integer slotNo,
                                   String trayColor, String trayInfoIdx) {
        try {
            Map<String, Object> commandMap = createAmsFilamentCommand(
                    amsNo, slotNo, trayColor, trayInfoIdx
            );
            if (commandMap == null) {
                return;
            }
            // 使用 ObjectMapper 转 JSON
            String commandJson = objectMapper.writeValueAsString(commandMap);

            sendCommand(deviceId, commandJson);
        } catch (Exception e) {
            log.error("AMS 槽位耗材设置失败: deviceId={}, error={}", deviceId, e.getClass().getSimpleName());
            throw new BusinessException(SEND_MESSAGE_FAILED);
        }
    }

    // ===================== 灯光控制功能 =====================

    /**
     * 开启打印腔灯
     *
     * @param deviceId 设备 ID
     */
    public void turnOnChamberLight(String deviceId, String ledNode) {
        try {
            Map<String, Object> command = createLightCommand(ledNode, "on");
            String commandJson = objectMapper.writeValueAsString(command);
            sendCommand(deviceId, commandJson);
        } catch (Exception e) {
            log.error("开启打印腔灯失败: deviceId={}, error={}", deviceId, e.getClass().getSimpleName());
            throw new BusinessException(SEND_MESSAGE_FAILED);
        }
    }

    /**
     * 关闭打印腔灯
     *
     * @param deviceId 设备 ID
     */
    public void turnOffChamberLight(String deviceId, String ledNode) {
        try {
            Map<String, Object> command = createLightCommand(ledNode, "off");
            String commandJson = objectMapper.writeValueAsString(command);
            sendCommand(deviceId, commandJson);
        } catch (Exception e) {
            log.error("关闭打印腔灯失败: deviceId={}, error={}", deviceId, e.getClass().getSimpleName());
            throw new BusinessException(SEND_MESSAGE_FAILED);
        }
    }

    // ===================== 摄像头控制功能 =====================

    /**
     * 切换实时画面摄像头
     *
     * @param deviceId 设备 ID
     * @param cameraId 摄像头编号（4 = 主摄像头，5 = BirdsEye）
     */
    public void switchLiveviewCamera(String deviceId, int cameraId) {
        try {
            String commandJson = objectMapper.writeValueAsString(createSwitchLiveviewCameraCommand(cameraId));
            sendCommand(deviceId, commandJson);
        } catch (Exception e) {
            log.error("切换实时画面摄像头失败: deviceId={}, error={}", deviceId, e.getClass().getSimpleName());
            throw new BusinessException(SEND_MESSAGE_FAILED);
        }
    }

    /**
     * 构建切换实时画面摄像头命令，与 Bambu Studio 的 command_switch_camera 逐字一致（含 peer_name）。
     */
    static Map<String, Object> createSwitchLiveviewCameraCommand(int cameraId) {
        Map<String, Object> camera = new LinkedHashMap<>();
        camera.put("sequence_id", "0");
        camera.put("command", "change_liveview_cam_idx");
        camera.put("camera_id", cameraId);
        camera.put("peer_name", "studio");
        camera.put("version", 1);
        return Map.of("camera", camera);
    }

    /**
     * 等待稳定
     *
     * @param delayMs 延迟时间（毫秒）
     */
    public void waitStabilization(long delayMs) {
        try {
            Thread.sleep(delayMs);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
        }
    }

    /**
     * 创建灯光控制命令
     *
     * @param ledNode 灯光节点名称
     * @param ledMode 灯光模式（on/off）
     * @return 命令 Map
     */
    private Map<String, Object> createLightCommand(String ledNode, String ledMode) {
        Map<String, Object> system = new HashMap<>();
        system.put("sequence_id", "0");
        system.put("command", "ledctrl");
        system.put("led_node", ledNode);
        system.put("led_mode", ledMode);
        system.put("led_on_time", 500);
        system.put("led_off_time", 500);
        system.put("loop_times", 0);
        system.put("interval_time", 0);

        Map<String, Object> command = new HashMap<>();
        command.put("system", system);
        return command;
    }

    /**
     * 构建 AMS 槽位耗材设置命令
     */
    private Map<String, Object> createAmsFilamentCommand(
            Integer amsId,
            Integer slotId,
            String trayColor,
            String trayInfoIdx
    ) {
        FilamentUtils.FilamentInfo filamentInfo = filamentUtils.getFilamentInfo(trayInfoIdx);
        if (filamentInfo == null) {
            return null;
        }
        Map<String, Object> print = new HashMap<>();
        print.put("sequence_id", 0);
        print.put("command", "ams_filament_setting");
        print.put("ams_id", amsId);
        print.put("tray_id", slotId);
        print.put("tray_info_idx", trayInfoIdx);
        print.put("tray_color", trayColor.replace("#", "") + "FF");
        print.put("nozzle_temp_max", filamentInfo.getNozzle_temperature_range_high());
        print.put("nozzle_temp_min", filamentInfo.getNozzle_temperature_range_low());
        print.put("tray_type", filamentInfo.getFilament_type());
        Map<String, Object> command = new HashMap<>();
        command.put("print", print);
        return command;
    }
}
