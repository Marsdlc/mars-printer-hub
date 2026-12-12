package cn.mars.marsprinterhub.controller;

import io.swagger.v3.oas.annotations.Operation;
import io.swagger.v3.oas.annotations.tags.Tag;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.RequestMapping;
import org.springframework.web.bind.annotation.RestController;

@RestController
@RequestMapping("/health")
@Tag(name = "Health", description = "健康检查相关接口")
public class HealthController {

    @Operation(summary = "健康检查")
    @GetMapping("/check")
    public String check() {
        return "ok";
    }
}
