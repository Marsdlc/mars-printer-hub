package cn.mars.marsprinterhub.controller;

import cn.mars.marsprinterhub.bambu.config.BambuVideoConfig;
import cn.mars.marsprinterhub.exception.BusinessException;
import cn.mars.marsprinterhub.exception.ErrorCode;
import cn.mars.marsprinterhub.service.PrinterService;
import io.swagger.v3.oas.annotations.Hidden;
import lombok.RequiredArgsConstructor;
import org.springframework.core.io.FileSystemResource;
import org.springframework.core.io.Resource;
import org.springframework.http.CacheControl;
import org.springframework.http.MediaType;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.RestController;

import java.nio.file.Files;
import java.nio.file.LinkOption;
import java.nio.file.Path;

/** 只允许设备所有者读取指定格式的播放列表和视频分片。 */
@Hidden
@RestController
@RequiredArgsConstructor
public class HlsController {

    private final BambuVideoConfig videoConfig;
    private final PrinterService printerService;

    @GetMapping("/hls/{deviceId:[A-Za-z0-9_-]+}/{file:stream\\.m3u8|segment_[0-9]+\\.ts}")
    public ResponseEntity<Resource> getVideoFile(@PathVariable String deviceId, @PathVariable String file) {
        try {
            if (printerService.getCurrentUserPrinterByDeviceId(deviceId) == null) {
                return ResponseEntity.notFound().build();
            }
        } catch (BusinessException ex) {
            if (ex.getCode() == ErrorCode.NO_AUTH_ERROR.getCode() || ex.getCode() == ErrorCode.NOT_FOUND_ERROR.getCode()) {
                return ResponseEntity.notFound().build();
            }
            throw ex;
        }

        Path directory = Path.of(videoConfig.getHlsRootDir(), deviceId);
        Path path = directory.resolve(file);
        if (Files.isSymbolicLink(directory) || !Files.isRegularFile(path, LinkOption.NOFOLLOW_LINKS)) {
            return ResponseEntity.notFound().build();
        }

        String contentType = file.endsWith(".m3u8") ? "application/vnd.apple.mpegurl" : "video/mp2t";
        return ResponseEntity.ok()
                .contentType(MediaType.parseMediaType(contentType))
                .cacheControl(CacheControl.noStore())
                .body(new FileSystemResource(path));
    }
}
