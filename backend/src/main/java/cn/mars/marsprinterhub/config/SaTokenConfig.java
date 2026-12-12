package cn.mars.marsprinterhub.config;

import cn.dev33.satoken.interceptor.SaInterceptor;
import cn.dev33.satoken.stp.StpUtil;
import org.springframework.context.annotation.Configuration;
import org.springframework.web.servlet.config.annotation.InterceptorRegistry;
import org.springframework.web.servlet.config.annotation.WebMvcConfigurer;

@Configuration
public class SaTokenConfig implements WebMvcConfigurer {

    @Override
    public void addInterceptors(InterceptorRegistry registry) {
        registry.addInterceptor(new SaInterceptor(handler -> StpUtil.checkLogin()))
                .addPathPatterns("/api/**")
                .excludePathPatterns(
                        "/api/health/check",
                        "/api/open/**", // OpenApiKeyInterceptor 校验 API Key
                        "/api/sse/connect", // SseController 在建立连接时校验登录
                        "/api/webjars/**",
                        "/api/doc.html",
                        "/api/v3/api-docs/**",
                        "/api/swagger-ui.html",
                        "/api/swagger-ui/**",
                        "/api/user/register",
                        "/api/user/login",
                        "/api/user/passkey/login/options",
                        "/api/user/passkey/login/verify",
                        "/api/user/system-initialized",
                        "/api/user/setup-admin"
                )
                .order(1);
    }
}
