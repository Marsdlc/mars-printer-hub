package cn.mars.marsprinterhub.service.impl;

import cn.hutool.core.util.StrUtil;
import cn.mars.marsprinterhub.bambu.model.AmsTray;
import cn.mars.marsprinterhub.bambu.model.BambuAms;
import cn.mars.marsprinterhub.bambu.model.LightInfo;
import cn.mars.marsprinterhub.bambu.mqtt.BambuMqttMessage;
import cn.mars.marsprinterhub.bambu.service.HmsErrorService;
import cn.mars.marsprinterhub.constant.RedisConstants;
import cn.mars.marsprinterhub.event.core.EventPublisher;
import cn.mars.marsprinterhub.event.events.TaskCoverEvent;
import cn.mars.marsprinterhub.exception.ErrorCode;
import cn.mars.marsprinterhub.exception.ThrowUtils;
import cn.mars.marsprinterhub.model.entity.Printer;
import cn.mars.marsprinterhub.model.enums.LedNodeEnum;
import cn.mars.marsprinterhub.model.enums.PrinterModelEnum;
import cn.mars.marsprinterhub.model.vo.FanStatusVO;
import cn.mars.marsprinterhub.model.vo.OpenDeviceInfoVO;
import cn.mars.marsprinterhub.service.OpenDeviceService;
import cn.mars.marsprinterhub.service.PrinterService;
import cn.mars.marsprinterhub.service.cache.DeviceStatusCache;
import cn.mars.marsprinterhub.service.cache.DeviceStatusCacheService;
import cn.mars.marsprinterhub.utils.BambuConvertUtils;
import cn.mars.marsprinterhub.utils.RedisUtils;
import jakarta.annotation.Resource;
import org.springframework.stereotype.Service;

import java.util.Objects;

import static cn.mars.marsprinterhub.constant.RedisConstants.DEVICE_TASK_PREFIX;

@Service
public class OpenDeviceServiceImpl implements OpenDeviceService {

    @Resource
    private PrinterService printerService;

    @Resource
    private RedisUtils redisUtils;

    @Resource
    private DeviceStatusCacheService deviceStatusCacheService;

    @Resource
    private EventPublisher eventPublisher;

    @Resource
    private HmsErrorService hmsErrorService;

    @Override
    public OpenDeviceInfoVO getDeviceInfo(Long userId, String deviceId) {
        ThrowUtils.throwIf(userId == null, ErrorCode.NOT_LOGIN_ERROR, "Open API 调用身份缺失");
        ThrowUtils.throwIf(StrUtil.isBlank(deviceId), ErrorCode.PARAMS_ERROR, "设备 ID 不能为空");

        Long cachedUserId = redisUtils.getLong(RedisConstants.DEVICE_USER_PREFIX + deviceId);
        ThrowUtils.throwIf(cachedUserId == null, ErrorCode.NO_AUTH_ERROR, "无权访问该设备");
        ThrowUtils.throwIf(!Objects.equals(cachedUserId, userId), ErrorCode.NO_AUTH_ERROR, "无权访问该设备");

        Printer printer = printerService.getByDeviceId(deviceId);
        ThrowUtils.throwIf(printer == null || !Objects.equals(printer.getUserId(), userId),
                ErrorCode.NOT_FOUND_ERROR, "设备不存在");
        ThrowUtils.throwIf(!Objects.equals(cachedUserId, printer.getUserId()), ErrorCode.NO_AUTH_ERROR, "设备归属校验不一致");

        OpenDeviceInfoVO info = new OpenDeviceInfoVO();
        DeviceStatusCache deviceStatus = deviceStatusCacheService.getDeviceStatus(deviceId);
        fillPrinterSummary(info, printer, deviceStatus, deviceId);
        if (deviceStatus == null) {
            return info;
        }

        BambuMqttMessage message = deviceStatus.getMessage();
        if (message != null) {
            info.setChamberLight(getLightMode(message, LedNodeEnum.CHAMBER_LIGHT.getValue()));
            info.setChamberLight2(getLightMode(message, LedNodeEnum.CHAMBER_LIGHT2.getValue()));
            info.setWorkLight(getLightMode(message, LedNodeEnum.WORK_LIGHT.getValue()));
            info.setFans(buildFanStatus(message));
            info.setBedTemp(getSafeBedTemp(message));
            info.setChamberTemp(getSafeChamberTemp(message));
            info.setLayerNum(deviceStatus.getCurrentLayerNum());
            info.setTotalLayerNum(deviceStatus.getTotalLayerNum());
            info.setTrayType(resolveActiveTrayType(message));
            fillNozzleTemperature(info, message, BambuAms.usesToolRack(printer.getModel(), deviceId, message));
            info.setHmsErrors(hmsErrorService.resolveErrors(message.getHms(), printer.getModel()));
        }
        return info;
    }

    private FanStatusVO buildFanStatus(BambuMqttMessage message) {
        if (message == null) {
            return null;
        }
        FanStatusVO vo = new FanStatusVO();
        vo.setCoolingFanSpeedPercentage(message.getCoolingFanSpeedPercentage());
        vo.setAuxFanSpeedPercentage(message.getAuxFanSpeedPercentage());
        vo.setChamberFanSpeedPercentage(message.getChamberFanSpeedPercentage());
        vo.setSecondaryAuxFanSpeedPercentage(message.getSecondaryAuxFanSpeedPercentage());
        return vo;
    }

    private void fillNozzleTemperature(OpenDeviceInfoVO info, BambuMqttMessage message, boolean toolRack) {
        BambuConvertUtils.NozzleTemperatureInfo nozzleTemperatureInfo =
                BambuConvertUtils.getNozzleTemperatureInfo(message, toolRack);
        info.setActiveNozzle(nozzleTemperatureInfo.getActiveNozzle());
        info.setNozzleTemp(nozzleTemperatureInfo.getNozzleTemp());
        info.setTargetNozzleTemp(nozzleTemperatureInfo.getTargetNozzleTemp());
        info.setLeftNozzleTemp(nozzleTemperatureInfo.getLeftNozzleTemp());
        info.setLeftTargetNozzleTemp(nozzleTemperatureInfo.getLeftTargetNozzleTemp());
        info.setRightNozzleTemp(nozzleTemperatureInfo.getRightNozzleTemp());
        info.setRightTargetNozzleTemp(nozzleTemperatureInfo.getRightTargetNozzleTemp());
    }

    private void fillPrinterSummary(OpenDeviceInfoVO info, Printer printer, DeviceStatusCache deviceStatus, String deviceId) {
        info.setName(printer.getName());
        info.setDeviceId(deviceId);
        PrinterModelEnum printerModelEnum = PrinterModelEnum.getEnumByValue(printer.getModel());
        if (printerModelEnum == null && deviceStatus != null) {
            printerModelEnum = BambuAms.reportedPrinterModel(deviceStatus.getMessage());
        }
        String redisTaskKey = DEVICE_TASK_PREFIX + deviceId;
        info.setModel(printerModelEnum != null ? printerModelEnum.getText() : printer.getModel());
        if (deviceStatus == null) {
            return;
        }
        info.setPrintStatus(deviceStatus.getPrintStatus());
        info.setPrintProgress(deviceStatus.getPrintProgress());
        Object taskImage = redisUtils.get(redisTaskKey);
        if (taskImage == null && deviceStatus.isPrintStarted()) {
            eventPublisher.publish(new TaskCoverEvent(deviceId));
        }
        info.setTaskImage(Objects.toString(taskImage, null));
        info.setRemainingTime(deviceStatus.getRemainingTime());
    }

    private String getLightMode(BambuMqttMessage message, String ledNode) {
        if (message == null || message.getLightsReport() == null) {
            return "off";
        }
        return message.getLightsReport().stream()
                .filter(lightInfo -> ledNode.equals(lightInfo.getNode()))
                .findFirst()
                .map(LightInfo::getMode)
                .orElse("off");
    }

    private int getSafeBedTemp(BambuMqttMessage message) {
        if (message == null) {
            return 0;
        }
        Integer temp = message.getBedTemper();
        return temp != null ? temp : 0;
    }

    private int getSafeChamberTemp(BambuMqttMessage message) {
        if (message == null
                || message.getDevice() == null
                || message.getDevice().getCtc() == null
                || message.getDevice().getCtc().getInfo() == null) {
            return 0;
        }
        Integer temp = message.getDevice().getCtc().getInfo().getTemp();
        return temp != null ? temp & 0xffff : 0;
    }

    private String resolveActiveTrayType(BambuMqttMessage message) {
        AmsTray tray = BambuAms.tray(message, BambuAms.activeSlot(message));
        return tray == null ? null : tray.getTrayType();
    }
}
