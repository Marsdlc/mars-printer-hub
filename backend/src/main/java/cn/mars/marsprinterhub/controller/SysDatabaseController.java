package cn.mars.marsprinterhub.controller;

import cn.mars.marsprinterhub.common.BaseResponse;
import cn.mars.marsprinterhub.service.AccessControlService;
import cn.mars.marsprinterhub.service.DatabaseBackupService;
import io.swagger.v3.oas.annotations.Operation;
import io.swagger.v3.oas.annotations.tags.Tag;
import jakarta.annotation.Resource;
import jakarta.servlet.http.HttpServletResponse;
import org.springframework.http.ContentDisposition;
import org.springframework.http.HttpHeaders;
import org.springframework.http.MediaType;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;

import java.nio.file.Files;

import static cn.mars.marsprinterhub.common.ResultUtils.success;

@RestController
@RequestMapping("/sys/database")
@Tag(name = "SysDatabase", description = "数据库信息和备份接口")
public class SysDatabaseController {

    @Resource
    private DatabaseBackupService databaseBackupService;

    @Resource
    private AccessControlService accessControlService;

    @Operation(summary = "获取当前数据库类型")
    @GetMapping("/info")
    public BaseResponse<DatabaseBackupService.DatabaseInfoVO> getDatabaseInfo() {
        accessControlService.checkAdmin();
        return success(databaseBackupService.getInfo());
    }

    @Operation(summary = "下载 SQLite 数据库备份")
    @GetMapping("/backup")
    public void downloadBackup(HttpServletResponse response) {
        accessControlService.checkAdmin();
        // 快照生成成功后才写响应头，失败时仍按普通 JSON 错误返回。
        databaseBackupService.withSnapshot((snapshot, filename) -> {
            response.setContentType(MediaType.APPLICATION_OCTET_STREAM_VALUE);
            response.setContentLengthLong(Files.size(snapshot));
            response.setHeader(HttpHeaders.CONTENT_DISPOSITION,
                    ContentDisposition.attachment().filename(filename).build().toString());
            response.setHeader(HttpHeaders.CACHE_CONTROL, "no-store");
            Files.copy(snapshot, response.getOutputStream());
            response.flushBuffer();
        });
    }
}
