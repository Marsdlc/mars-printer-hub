package cn.mars.marsprinterhub.config;

import cn.dev33.satoken.filter.SaTokenContextFilterForJakartaServlet;
import cn.dev33.satoken.stp.StpUtil;
import cn.mars.marsprinterhub.bambu.config.BambuVideoConfig;
import cn.mars.marsprinterhub.controller.HealthController;
import cn.mars.marsprinterhub.controller.HlsController;
import cn.mars.marsprinterhub.controller.OpenController;
import cn.mars.marsprinterhub.controller.SseController;
import cn.mars.marsprinterhub.exception.BusinessException;
import cn.mars.marsprinterhub.exception.ErrorCode;
import cn.mars.marsprinterhub.exception.GlobalExceptionHandler;
import cn.mars.marsprinterhub.model.entity.Printer;
import cn.mars.marsprinterhub.model.entity.UserApiKey;
import cn.mars.marsprinterhub.openapi.OpenApiKeyInterceptor;
import cn.mars.marsprinterhub.service.OpenDeviceService;
import cn.mars.marsprinterhub.service.PrinterService;
import cn.mars.marsprinterhub.service.UserApiKeyService;
import cn.mars.marsprinterhub.sse.service.SseService;
import jakarta.servlet.http.Cookie;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.io.TempDir;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.ValueSource;
import org.springdoc.core.configuration.SpringDocConfiguration;
import org.springdoc.core.configuration.SpringDocUIConfiguration;
import org.springdoc.core.properties.SpringDocConfigProperties;
import org.springdoc.core.properties.SwaggerUiConfigProperties;
import org.springdoc.core.properties.SwaggerUiOAuthProperties;
import org.springdoc.webmvc.core.configuration.MultipleOpenApiSupportConfiguration;
import org.springdoc.webmvc.core.configuration.SpringDocWebMvcConfiguration;
import org.springdoc.webmvc.ui.SwaggerConfig;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.autoconfigure.ImportAutoConfiguration;
import org.springframework.boot.test.autoconfigure.web.servlet.WebMvcTest;
import org.springframework.http.MediaType;
import org.springframework.test.context.ContextConfiguration;
import org.springframework.test.context.bean.override.mockito.MockitoBean;
import org.springframework.test.web.servlet.MockMvc;
import org.springframework.test.web.servlet.setup.MockMvcBuilders;
import org.springframework.web.context.WebApplicationContext;

import java.nio.file.Files;
import java.nio.file.Path;

import static org.mockito.Mockito.verify;
import static org.mockito.Mockito.when;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.options;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.*;

/** 仅装载 MVC 和接口文档。Sa-Token 使用内存会话，无需数据源、Redis 或打印机。 */
@WebMvcTest
@ContextConfiguration(classes = {
        WebMvcConfig.class, SaTokenConfig.class, GlobalExceptionHandler.class, OpenApiKeyInterceptor.class,
        HealthController.class, OpenController.class, HlsController.class, SseController.class
})
@ImportAutoConfiguration({
        SpringDocConfiguration.class, SpringDocConfigProperties.class, SpringDocWebMvcConfiguration.class,
        MultipleOpenApiSupportConfiguration.class, SwaggerConfig.class, SwaggerUiConfigProperties.class,
        SwaggerUiOAuthProperties.class, SpringDocUIConfiguration.class
})
class WebMvcRoutingTest {

    @MockitoBean
    private BambuVideoConfig videoConfig;
    @MockitoBean
    private PrinterService printerService;
    @MockitoBean
    private UserApiKeyService userApiKeyService;
    @MockitoBean
    private OpenDeviceService openDeviceService;
    @MockitoBean
    private SseService sseService;

    private final MockMvc mvc;

    @Autowired
    WebMvcRoutingTest(WebApplicationContext context) {
        mvc = MockMvcBuilders.webAppContextSetup(context)
                .addFilters(new SaTokenContextFilterForJakartaServlet())
                .build();
    }

    @ParameterizedTest
    @ValueSource(strings = {"/", "/setup", "/user/login", "/spool/detail/123", "/order/manage/", "/system/config"})
    void browserRoutesForwardToReact(String path) throws Exception {
        mvc.perform(get(path).accept(MediaType.TEXT_HTML))
                .andExpect(status().isOk()).andExpect(forwardedUrl("/index.html"));
    }

    @ParameterizedTest
    @ValueSource(strings = {"/health/check", "/assets/missing.js", "/spool/detail/missing.png", "/missing-worker.js"})
    void assetsAndUnprefixedApiNeverFallBackToReact(String path) throws Exception {
        mvc.perform(get(path).accept(MediaType.TEXT_HTML)).andExpect(status().isNotFound());
    }

    @Test
    void publicEndpointsAndProtectedEndpointsUseDistinctAuthentication() throws Exception {
        mvc.perform(get("/filaments.json")).andExpect(status().isOk());
        mvc.perform(get("/api/health/check")).andExpect(status().isOk()).andExpect(content().string("ok"));
        mvc.perform(get("/api/sse/connect").accept(MediaType.TEXT_EVENT_STREAM))
                .andExpect(status().isUnauthorized());
        mvc.perform(get("/api/open/ping")).andExpect(jsonPath("$.data").value("pong"));
        mvc.perform(get("/api/open/whoami")).andExpect(status().isOk()).andExpect(jsonPath("$.code").value(40100));

        UserApiKey apiKey = new UserApiKey();
        apiKey.setId(3L);
        apiKey.setUserId(7L);
        when(userApiKeyService.validateApiKey("test")).thenReturn(apiKey);
        mvc.perform(get("/api/open/whoami").header("X-API-Key", "test"))
                .andExpect(status().isOk()).andExpect(jsonPath("$.data.userId").value(7));
        mvc.perform(options("/api/health/check")
                        .header("Origin", "https://untrusted.example")
                        .header("Access-Control-Request-Method", "GET"))
                .andExpect(header().doesNotExist("Access-Control-Allow-Origin"));
    }

    @Test
    void logFilesAreNotServedEvenWhenLoggedIn() throws Exception {
        Cookie cookie = new Cookie(StpUtil.getTokenName(), StpUtil.createLoginSession(1L));
        try {
            mvc.perform(get("/api/health/logs").cookie(cookie)).andExpect(status().isNotFound());
            mvc.perform(get("/api/health/logs/content").param("filename", "test.log").cookie(cookie))
                    .andExpect(status().isNotFound());
        } finally {
            StpUtil.logoutByTokenValue(cookie.getValue());
        }
    }

    @Test
    void openApiPathsHaveExactlyOnePrefix() throws Exception {
        mvc.perform(get("/api/v3/api-docs/default"))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.paths['/api/health/check'].get").exists())
                .andExpect(jsonPath("$.paths['/api/health/logs']").doesNotExist())
                .andExpect(jsonPath("$.paths['/api/health/logs/content']").doesNotExist())
                .andExpect(jsonPath("$.paths['/api/api/health/check']").doesNotExist());
        mvc.perform(get("/api/swagger-ui.html"))
                .andExpect(status().is3xxRedirection()).andExpect(redirectedUrl("/api/swagger-ui/index.html"));
        mvc.perform(get("/api/swagger-ui/index.html")).andExpect(status().isOk());
        mvc.perform(get("/api/v3/api-docs/swagger-config")).andExpect(status().isOk())
                .andExpect(jsonPath("$.urls[0].url").value("/api/v3/api-docs/default"));
        mvc.perform(get("/api/doc.html")).andExpect(forwardedUrl("/doc.html"));
    }

    @Test
    void hlsOnlyServesOwnedPlaylistsAndSegments(@TempDir Path root) throws Exception {
        when(videoConfig.getHlsRootDir()).thenReturn(root.toString());
        when(printerService.getCurrentUserPrinterByDeviceId("device")).thenReturn(new Printer());
        when(printerService.getCurrentUserPrinterByDeviceId("other"))
                .thenThrow(new BusinessException(ErrorCode.NO_AUTH_ERROR));
        Path device = Files.createDirectory(root.resolve("device"));
        Files.writeString(device.resolve("stream.m3u8"), "#EXTM3U");
        Files.writeString(device.resolve("segment_00001.ts"), "segment");
        Files.writeString(device.resolve("ffmpeg.log"), "private");
        Files.writeString(Files.createDirectory(root.resolve("other")).resolve("stream.m3u8"), "private");

        mvc.perform(get("/api/hls/device/stream.m3u8")).andExpect(status().isUnauthorized());
        Cookie cookie = new Cookie(StpUtil.getTokenName(), StpUtil.createLoginSession(1L));
        try {
            mvc.perform(get("/api/hls/device/stream.m3u8").cookie(cookie))
                    .andExpect(status().isOk()).andExpect(content().string("#EXTM3U"))
                    .andExpect(header().string("Cache-Control", "no-store"));
            mvc.perform(get("/api/hls/device/segment_00001.ts").cookie(cookie))
                    .andExpect(status().isOk()).andExpect(content().string("segment"));
            mvc.perform(get("/api/hls/device/ffmpeg.log").cookie(cookie)).andExpect(status().isNotFound());
            mvc.perform(get("/api/hls/other/stream.m3u8").cookie(cookie)).andExpect(status().isNotFound());
            mvc.perform(get("/api/missing").cookie(cookie)).andExpect(status().isNotFound());
            verify(printerService).getCurrentUserPrinterByDeviceId("other");
        } finally {
            StpUtil.logoutByTokenValue(cookie.getValue());
        }
    }
}
