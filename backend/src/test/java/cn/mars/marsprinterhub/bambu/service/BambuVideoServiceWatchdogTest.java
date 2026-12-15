package cn.mars.marsprinterhub.bambu.service;

import cn.mars.marsprinterhub.bambu.config.BambuVideoConfig;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.condition.EnabledOnOs;
import org.junit.jupiter.api.condition.OS;
import org.junit.jupiter.api.io.TempDir;

import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.attribute.PosixFilePermissions;
import java.time.Duration;

import static org.junit.jupiter.api.Assertions.*;

/**
 * 用一个只会 sleep 的脚本代替 ffmpeg，模拟“连接还在但不再送帧”的停流。
 */
@EnabledOnOs({OS.LINUX, OS.MAC})
class BambuVideoServiceWatchdogTest {

    private static final String DEVICE_ID = "watchdog-device";

    @TempDir
    Path tempDir;

    private BambuVideoService service;
    private Path deviceDir;

    @BeforeEach
    void setUp() throws Exception {
        Path fakeFfmpeg = tempDir.resolve("fake-ffmpeg.sh");
        Files.writeString(fakeFfmpeg, "#!/bin/sh\nexec sleep 60\n");
        Files.setPosixFilePermissions(fakeFfmpeg, PosixFilePermissions.fromString("rwx------"));

        BambuVideoConfig config = new BambuVideoConfig();
        config.setFfmpegPath(fakeFfmpeg.toString());
        config.setHlsRootDir(tempDir.resolve("hls").toString());
        config.setStartupProbeTimeout(Duration.ofMillis(100));
        config.setCleanupDelay(Duration.ofMillis(300));
        config.setStallTimeout(Duration.ofSeconds(3));
        service = new BambuVideoService(config);
        deviceDir = tempDir.resolve("hls").resolve(DEVICE_ID);
    }

    @AfterEach
    void tearDown() {
        service.shutdownAll();
    }

    @Test
    void stalledStreamIsStoppedButUpdatingStreamIsKept() throws Exception {
        assertTrue(service.startLiveStream("rtsps://192.0.2.10:322/streaming/live/1", DEVICE_ID));

        // 播放列表持续更新时不判定停流
        for (int i = 0; i < 4; i++) {
            Files.writeString(deviceDir.resolve("stream.m3u8"), "#EXTM3U\n");
            Thread.sleep(1000);
            service.checkStalledStreams();
            assertTrue(service.isLiveRunning(DEVICE_ID));
        }

        // 超过停流阈值没有更新：结束进程
        Thread.sleep(3500);
        service.checkStalledStreams();
        assertFalse(service.isLiveRunning(DEVICE_ID));
    }

    @Test
    void delayedCleanupOfPreviousStreamDoesNotDeleteRestartedStream() throws Exception {
        assertTrue(service.startLiveStream("rtsps://192.0.2.10:322/streaming/live/1", DEVICE_ID));
        service.stopLiveStream(DEVICE_ID);
        // 切换摄像头后立即重启推流：上一条流安排的延迟清理不能删掉新流的目录
        assertTrue(service.startLiveStream("rtsps://192.0.2.10:322/streaming/live/1", DEVICE_ID));
        Files.writeString(deviceDir.resolve("stream.m3u8"), "#EXTM3U\n");

        Thread.sleep(800);
        assertTrue(Files.exists(deviceDir.resolve("stream.m3u8")));
        assertTrue(service.isLiveRunning(DEVICE_ID));

        // 正常停止后仍会清理
        service.stopLiveStream(DEVICE_ID);
        Thread.sleep(800);
        assertFalse(Files.exists(deviceDir));
    }
}
