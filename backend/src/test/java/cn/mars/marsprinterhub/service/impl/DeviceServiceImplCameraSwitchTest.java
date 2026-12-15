package cn.mars.marsprinterhub.service.impl;

import cn.mars.marsprinterhub.bambu.model.IpcamInfo;
import cn.mars.marsprinterhub.bambu.mqtt.BambuMqttMessage;
import cn.mars.marsprinterhub.bambu.mqtt.BambuMqttService;
import cn.mars.marsprinterhub.bambu.service.BambuVideoService;
import cn.mars.marsprinterhub.exception.BusinessException;
import cn.mars.marsprinterhub.model.entity.Printer;
import cn.mars.marsprinterhub.service.PrinterService;
import cn.mars.marsprinterhub.service.UserService;
import cn.mars.marsprinterhub.service.cache.DeviceStatusCache;
import cn.mars.marsprinterhub.service.cache.DeviceStatusCacheService;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.test.util.ReflectionTestUtils;

import java.util.List;
import java.util.concurrent.atomic.AtomicReference;

import static org.junit.jupiter.api.Assertions.*;
import static org.mockito.ArgumentMatchers.anyInt;
import static org.mockito.ArgumentMatchers.anyLong;
import static org.mockito.ArgumentMatchers.anyString;
import static org.mockito.ArgumentMatchers.eq;
import static org.mockito.Mockito.*;

class DeviceServiceImplCameraSwitchTest {

    private static final String DEVICE_ID = "camera-device";

    private final UserService userService = mock(UserService.class);
    private final PrinterService printerService = mock(PrinterService.class);
    private final DeviceStatusCacheService statusCacheService = mock(DeviceStatusCacheService.class);
    private final BambuMqttService mqttService = mock(BambuMqttService.class);
    private final BambuVideoService videoService = mock(BambuVideoService.class);
    private final AtomicReference<IpcamInfo> reported = new AtomicReference<>();
    private DeviceServiceImpl service;

    @BeforeEach
    void setUp() {
        service = new DeviceServiceImpl();
        ReflectionTestUtils.setField(service, "userService", userService);
        ReflectionTestUtils.setField(service, "printerService", printerService);
        ReflectionTestUtils.setField(service, "deviceStatusCacheService", statusCacheService);
        ReflectionTestUtils.setField(service, "bambuMqttService", mqttService);
        ReflectionTestUtils.setField(service, "bambuVideoService", videoService);

        Printer printer = new Printer();
        printer.setUserId(1L);
        printer.setDeviceId(DEVICE_ID);
        when(userService.getCurrentUserId()).thenReturn(1L);
        when(printerService.getByDeviceId(DEVICE_ID)).thenReturn(printer);
        when(statusCacheService.getDeviceStatus(DEVICE_ID)).thenAnswer(invocation -> {
            BambuMqttMessage message = new BambuMqttMessage();
            message.setIpcam(reported.get());
            return DeviceStatusCache.builder().deviceId(DEVICE_ID).message(message).build();
        });
        doAnswer(invocation -> {
            Thread.sleep(invocation.<Long>getArgument(0));
            return null;
        }).when(mqttService).waitStabilization(anyLong());
    }

    @Test
    void switchWaitsForPrinterConfirmationThenRestartsStream() {
        reported.set(ipcam(5, List.of(5, 4)));
        // 打印机在收到指令后才上报新摄像头
        doAnswer(invocation -> {
            reported.set(ipcam(invocation.<Integer>getArgument(1), List.of(5, 4)));
            return null;
        }).when(mqttService).switchLiveviewCamera(eq(DEVICE_ID), anyInt());

        assertEquals("main", service.switchLiveviewCamera(DEVICE_ID, "main"));

        verify(mqttService).switchLiveviewCamera(DEVICE_ID, 4);
        verify(videoService).stopLiveStream(DEVICE_ID);
        verify(mqttService, never()).pushAllStatus(anyString());
    }

    @Test
    void incrementalReportWithoutIpcamFallsBackToPushAll() {
        reported.set(ipcam(5, List.of(5, 4)));
        // 增量上报没有带 ipcam，pushall 之后才拿到新摄像头
        doAnswer(invocation -> {
            reported.set(ipcam(4, List.of(5, 4)));
            return null;
        }).when(mqttService).pushAllStatus(DEVICE_ID);

        assertEquals("main", service.switchLiveviewCamera(DEVICE_ID, "main"));

        verify(mqttService).pushAllStatus(DEVICE_ID);
        verify(videoService).stopLiveStream(DEVICE_ID);
    }

    @Test
    void currentCameraIsANoOp() {
        reported.set(ipcam(4, List.of(5, 4)));

        assertEquals("main", service.switchLiveviewCamera(DEVICE_ID, "main"));

        verify(mqttService, never()).switchLiveviewCamera(anyString(), anyInt());
        verify(videoService, never()).stopLiveStream(anyString());
    }

    @Test
    void unsupportedSwitchesAreRejectedBeforeSendingCommands() {
        reported.set(ipcam(4, List.of(4)));
        assertThrows(BusinessException.class, () -> service.switchLiveviewCamera(DEVICE_ID, "birdseye"));

        reported.set(ipcam(4, List.of(5, 4)));
        assertThrows(BusinessException.class, () -> service.switchLiveviewCamera(DEVICE_ID, "toolhead"));

        IpcamInfo disabled = ipcam(4, List.of(5, 4));
        disabled.setRtspUrl(IpcamInfo.RTSP_DISABLED);
        reported.set(disabled);
        assertThrows(BusinessException.class, () -> service.switchLiveviewCamera(DEVICE_ID, "birdseye"));

        verify(mqttService, never()).switchLiveviewCamera(anyString(), anyInt());
    }

    private static IpcamInfo ipcam(int current, List<Integer> cams) {
        IpcamInfo ipcam = new IpcamInfo();
        ReflectionTestUtils.setField(ipcam, "currentLiveview", current);
        ReflectionTestUtils.setField(ipcam, "supportLiveviewCams", cams);
        ipcam.setRtspUrl("rtsps://192.0.2.10:322/streaming/live/1");
        return ipcam;
    }
}
