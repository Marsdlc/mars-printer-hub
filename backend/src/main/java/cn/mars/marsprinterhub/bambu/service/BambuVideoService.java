package cn.mars.marsprinterhub.bambu.service;

import cn.mars.marsprinterhub.bambu.config.BambuVideoConfig;
import jakarta.annotation.PreDestroy;
import lombok.RequiredArgsConstructor;
import lombok.extern.slf4j.Slf4j;
import org.springframework.scheduling.annotation.Scheduled;
import org.springframework.stereotype.Service;

import java.io.IOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.Paths;
import java.time.Duration;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.TimeUnit;
import java.util.regex.Matcher;
import java.util.regex.Pattern;
import java.util.stream.Stream;

@Slf4j
@Service
@RequiredArgsConstructor
public class BambuVideoService {

    private static final List<String> PROXY_ENV_KEYS = List.of(
            "HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY",
            "http_proxy", "https_proxy", "all_proxy"
    );

    private static final String DEFAULT_USERNAME = "bblp";
    private static final String PLAYLIST_NAME = "stream.m3u8";
    private static final String SEGMENT_PATTERN = "segment_%05d.ts";
    private static final Pattern EXTINF_PATTERN = Pattern.compile("^#EXTINF:", Pattern.MULTILINE);
    private static final int STARTUP_BUFFER_SEGMENTS = 2;
    private static final Duration MIN_STALL_TIMEOUT = Duration.ofSeconds(3);

    private final Map<String, LiveStreamContext> liveProcesses = new ConcurrentHashMap<>();
    /**
     * 每台设备的推流代次，每次启动递增，用于让过期的延迟清理任务失效
     */
    private final Map<String, Long> generations = new ConcurrentHashMap<>();
    private final BambuVideoConfig videoConfig;

    /**
     * 启动实时 HLS 推流
     */
    public synchronized boolean startLiveStream(String printerIp, String accessCode, String deviceId) {
        String rtspUrl = String.format("rtsps://%s:%s@%s:322/streaming/live/1",
                DEFAULT_USERNAME, accessCode, printerIp);
        return startLiveStream(rtspUrl, deviceId);
    }

    /**
     * 使用自定义 RTSP URL 启动实时 HLS 推流
     */
    public synchronized boolean startLiveStream(String rtspUrl, String deviceId) {
        if (isLiveRunning(deviceId)) {
            log.info("设备 {} 的流已在运行", deviceId);
            return true;
        }

        // 先递增代次：上一次停止安排的延迟清理会因代次变化而跳过，不会删掉本次推流的文件
        long generation = generations.merge(deviceId, 1L, Long::sum);
        Path deviceDir = resolveDeviceOutput(deviceId);
        Path playlistPath = deviceDir.resolve(PLAYLIST_NAME);
        Path segmentPath = deviceDir.resolve(SEGMENT_PATTERN);

        try {
            prepareOutputDirectory(deviceDir);
        } catch (IOException e) {
            log.error("无法创建 HLS 目录: {}", e.getClass().getSimpleName());
            return false;
        }

        List<String> command = buildFfmpegCommand(rtspUrl, playlistPath, segmentPath);
        Process process;
        try {
            ProcessBuilder builder = new ProcessBuilder(command)
                    .directory(deviceDir.toFile())
                    // FFmpeg 可能回显带访问码的输入地址，不能写入对外提供的 HLS 目录。
                    .redirectError(ProcessBuilder.Redirect.DISCARD)
                    .redirectOutput(ProcessBuilder.Redirect.DISCARD);
            clearProxyEnvironment(builder);
            process = builder.start();
        } catch (IOException e) {
            log.error("启动 ffmpeg 失败: deviceId={}, error={}", deviceId, e.getClass().getSimpleName());
            scheduleCleanup(deviceId, deviceDir, generation);
            return false;
        }

        if (!awaitStartup(deviceId, process, deviceDir, generation)) {
            return false;
        }

        LiveStreamContext context = new LiveStreamContext(process, deviceDir, System.currentTimeMillis(), generation);
        liveProcesses.put(deviceId, context);
        monitorProcess(deviceId, context);
        return true;
    }

    /**
     * 停止推流并删除 HLS 文件
     */
    public synchronized boolean stopLiveStream(String deviceId) {
        LiveStreamContext context = liveProcesses.remove(deviceId);
        Path deviceDir = context != null ? context.outputDir() : resolveDeviceOutput(deviceId);

        if (context != null) {
            Process process = context.process();
            if (process.isAlive()) {
                process.destroy();
                try {
                    long waitMillis = Math.max(cleanupDelay().toMillis(), 500L);
                    if (!process.waitFor(waitMillis, TimeUnit.MILLISECONDS)) {
                        process.destroyForcibly();
                        process.waitFor();
                    }
                } catch (InterruptedException e) {
                    Thread.currentThread().interrupt();
                    log.warn("等待设备 {} 的 ffmpeg 退出时被中断", deviceId);
                }
            }
        }

        if (context != null) {
            scheduleCleanup(deviceId, deviceDir, context.generation());
        } else {
            scheduleCleanup(deviceId, deviceDir, generations.get(deviceId));
        }
        return true;
    }

    /**
     * 流是否正在运行
     */
    public boolean isLiveRunning(String deviceId) {
        LiveStreamContext context = liveProcesses.get(deviceId);
        if (context == null) {
            return false;
        }
        Process process = context.process();
        if (!process.isAlive()) {
            liveProcesses.remove(deviceId, context);
            scheduleCleanup(deviceId, context.outputDir(), context.generation());
            return false;
        }
        return true;
    }

    /**
     * 停流看门狗：ffmpeg 进程还在但播放列表长时间没有更新时，判定为停流并结束进程。
     * <p>
     * 打印机切换摄像头、或画面被 Bambu Studio / Bambu Handy 占用时，RTSP 会话不报错也不断开，只是不再送帧，
     * ffmpeg 不一定会自行退出。这里只负责结束进程，由仍在观看的前端重新请求推流，没有观众时不会反复重启。
     */
    @Scheduled(fixedDelay = 2000, initialDelay = 2000)
    public void checkStalledStreams() {
        long stallTimeoutMillis = stallTimeout().toMillis();
        long now = System.currentTimeMillis();
        liveProcesses.forEach((deviceId, context) -> {
            if (!context.process().isAlive()) {
                return;
            }
            long lastProgress = Math.max(context.startedAtMillis(), playlistModifiedMillis(context.outputDir()));
            if (now - lastProgress > stallTimeoutMillis) {
                log.warn("设备 {} 的 HLS 播放列表超过 {}ms 未更新，判定为停流并结束 ffmpeg", deviceId, stallTimeoutMillis);
                stopLiveStream(deviceId, context);
            }
        });
    }

    /**
     * 只停止指定的推流进程，避免看门狗误停刚刚重新启动的新进程
     */
    private synchronized void stopLiveStream(String deviceId, LiveStreamContext expected) {
        if (liveProcesses.get(deviceId) == expected) {
            stopLiveStream(deviceId);
        }
    }

    private long playlistModifiedMillis(Path outputDir) {
        try {
            Path playlist = outputDir.resolve(PLAYLIST_NAME);
            return Files.exists(playlist) ? Files.getLastModifiedTime(playlist).toMillis() : 0L;
        } catch (IOException e) {
            return 0L;
        }
    }

    /**
     * 等待 HLS 播放列表至少包含指定数量的可播分片。
     * 这样比“只等首个 ts 文件”更稳，能避免播放器刚播出首帧就因为下一片尚未就绪而顿一下。
     *
     * @param deviceId         设备ID
     * @param timeoutMs        超时时间，单位毫秒
     * @param minimumSegments  播放列表中最少需要出现的分片数
     * @return true = 可播分片已满足要求, false = 超时
     */
    public boolean waitForReadyPlaylist(String deviceId, long timeoutMs, int minimumSegments) {
        Path playlist = resolveDeviceOutput(deviceId).resolve(PLAYLIST_NAME);
        int requiredSegments = Math.max(minimumSegments, 1);
        long start = System.currentTimeMillis();

        while (System.currentTimeMillis() - start < timeoutMs) {
            try {
                if (playlistHasSegments(playlist, requiredSegments)) {
                    return true;
                }
            } catch (IOException e) {
                log.debug("读取设备 {} 播放列表失败，继续等待: {}", deviceId, e.getClass().getSimpleName());
            }

            try {
                Thread.sleep(100);
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
                log.warn("等待 HLS 播放列表就绪被中断: {}", deviceId);
                return false;
            }
        }

        log.warn("设备 {} HLS 播放列表在 {}ms 内未达到 {} 个分片", deviceId, timeoutMs, requiredSegments);
        return false;
    }

    /**
     * 前端播放 URL
     */
    public String getStreamUrl(String deviceId) {
        return "/hls/" + deviceId + "/" + PLAYLIST_NAME;
    }

    public int recommendedStartupSegments() {
        return Math.max(1, Math.min(STARTUP_BUFFER_SEGMENTS, sanitizedPlaylistSize()));
    }

    @PreDestroy
    public void shutdownAll() {
        liveProcesses.keySet().forEach(this::stopLiveStream);
    }

    private Path resolveDeviceOutput(String deviceId) {
        return Paths.get(videoConfig.getHlsRootDir(), deviceId).toAbsolutePath().normalize();
    }

    private void prepareOutputDirectory(Path directory) throws IOException {
        Files.createDirectories(directory);
        try (Stream<Path> files = Files.list(directory)) {
            files.forEach(path -> {
                try {
                    Files.deleteIfExists(path);
                } catch (IOException e) {
                    log.warn("删除旧分片失败: {}", e.getClass().getSimpleName());
                }
            });
        }
    }

    private List<String> buildFfmpegCommand(String rtspUrl, Path playlistPath, Path segmentPath) {
        List<String> command = new ArrayList<>();
        command.add(videoConfig.getFfmpegPath());
        command.add("-y");
        command.add("-fflags");
        command.add("nobuffer");
        command.add("-flags");
        command.add("low_delay");
        if (videoConfig.isUseTcpTransport()) {
            command.add("-rtsp_transport");
            command.add("tcp");
        }
        command.add("-i");
        command.add(rtspUrl);
        command.add("-an");
        command.add("-fps_mode");
        command.add("passthrough");
        command.add("-flush_packets");
        command.add("1");

        if (videoConfig.isPreferCopyCodec()) {
            command.add("-c:v");
            command.add("copy");
        } else {
            command.add("-c:v");
            command.add("libx264");
            command.add("-preset");
            command.add("veryfast");
            command.add("-tune");
            command.add("zerolatency");

            int gopSize = sanitizedGopSize();
            if (gopSize > 0) {
                String gopValue = String.valueOf(gopSize);
                command.add("-g");
                command.add(gopValue);
                command.add("-keyint_min");
                command.add(gopValue);
                command.add("-sc_threshold");
                command.add("0");
            }
        }

        command.add("-f");
        command.add("hls");
        command.add("-hls_time");
        command.add(String.valueOf(sanitizedSegmentDuration()));
        command.add("-hls_list_size");
        command.add(String.valueOf(sanitizedPlaylistSize()));
        command.add("-hls_allow_cache");
        command.add(videoConfig.isAllowCache() ? "1" : "0");

        String hlsFlags = buildHlsFlags();
        if (!hlsFlags.isEmpty()) {
            command.add("-hls_flags");
            command.add(hlsFlags);
        }
        command.add("-hls_init_time");
        command.add("0");

        command.add("-hls_segment_filename");
        command.add(segmentPath.toString());
        command.add(playlistPath.toString());
        return command;
    }

    private String buildHlsFlags() {
        List<String> flags = new ArrayList<>();
        if (videoConfig.isDeleteExpiredSegments()) {
            flags.add("delete_segments");
        }
        flags.add("independent_segments");
        flags.add("temp_file");
        if (videoConfig.isAppendList()) {
            flags.add("append_list");
        }
        if (videoConfig.isOmitEndList()) {
            flags.add("omit_endlist");
        }
        return String.join("+", flags);
    }

    private boolean awaitStartup(String deviceId, Process process, Path deviceDir, long generation) {
        Duration probeTimeout = videoConfig.getStartupProbeTimeout();
        try {
            boolean exited = process.waitFor(probeTimeout.toMillis(), TimeUnit.MILLISECONDS);
            if (exited) {
                int exitCode = process.exitValue();
                log.error("ffmpeg 在启动阶段退出: deviceId={}, exitCode={}", deviceId, exitCode);
                scheduleCleanup(deviceId, deviceDir, generation);
                return false;
            }
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            log.warn("等待 ffmpeg 启动时被中断: deviceId={}", deviceId);
            scheduleCleanup(deviceId, deviceDir, generation);
            return false;
        }
        return true;
    }

    private void monitorProcess(String deviceId, LiveStreamContext context) {
        CompletableFuture.runAsync(() -> {
            try {
                int exitCode = context.process().waitFor();
                log.info("ffmpeg 进程结束: deviceId={}, exitCode={}", deviceId, exitCode);
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
                log.warn("监控设备 {} ffmpeg 进程被中断", deviceId);
            } finally {
                liveProcesses.remove(deviceId, context);
                scheduleCleanup(deviceId, context.outputDir(), context.generation());
            }
        });
    }

    /**
     * 延迟清理 HLS 目录。generation 是该目录所属推流的代次，执行时代次已变化说明同一设备已重新启动推流，跳过清理。
     */
    private void scheduleCleanup(String deviceId, Path directory, Long generation) {
        Duration delay = cleanupDelay();
        Runnable task = () -> {
            if (!Objects.equals(generation, generations.get(deviceId))) {
                // 这期间同一设备已重新启动推流，目录归新进程所有
                return;
            }
            try {
                deleteRecursively(directory);
            } catch (IOException e) {
                log.warn("清理 HLS 目录失败: {}", e.getClass().getSimpleName());
            }
        };

        if (delay.isZero() || delay.isNegative()) {
            task.run();
        } else {
            CompletableFuture.runAsync(task, CompletableFuture.delayedExecutor(delay.toMillis(), TimeUnit.MILLISECONDS));
        }
    }

    private void deleteRecursively(Path directory) throws IOException {
        if (!Files.exists(directory)) {
            return;
        }
        try (Stream<Path> stream = Files.walk(directory)) {
            stream.sorted(Comparator.reverseOrder())
                    .forEach(path -> {
                        try {
                            Files.deleteIfExists(path);
                        } catch (IOException e) {
                            log.warn("删除 HLS 文件失败: {}", e.getClass().getSimpleName());
                        }
                    });
        }
    }

    private record LiveStreamContext(Process process, Path outputDir, long startedAtMillis, long generation) {
    }

    private int sanitizedSegmentDuration() {
        return Math.max(videoConfig.getSegmentDuration(), 1);
    }

    private int sanitizedPlaylistSize() {
        return Math.max(videoConfig.getPlaylistSize(), 1);
    }

    private Duration stallTimeout() {
        Duration timeout = videoConfig.getStallTimeout();
        if (timeout == null || timeout.compareTo(MIN_STALL_TIMEOUT) < 0) {
            return MIN_STALL_TIMEOUT;
        }
        return timeout;
    }

    private Duration cleanupDelay() {
        Duration delay = videoConfig.getCleanupDelay();
        if (delay == null || delay.isNegative()) {
            return Duration.ZERO;
        }
        return delay;
    }

    private int sanitizedGopSize() {
        return Math.max(videoConfig.getGopSize(), 0);
    }

    private void clearProxyEnvironment(ProcessBuilder builder) {
        Map<String, String> environment = builder.environment();
        PROXY_ENV_KEYS.forEach(environment::remove);
    }

    private boolean playlistHasSegments(Path playlist, int minimumSegments) throws IOException {
        if (!Files.exists(playlist) || Files.size(playlist) == 0) {
            return false;
        }

        String content = Files.readString(playlist);
        Matcher matcher = EXTINF_PATTERN.matcher(content);
        int extinfCount = 0;
        while (matcher.find()) {
            extinfCount++;
            if (extinfCount >= minimumSegments) {
                return true;
            }
        }
        return false;
    }
}
