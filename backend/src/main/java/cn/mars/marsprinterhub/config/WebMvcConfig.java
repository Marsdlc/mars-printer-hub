package cn.mars.marsprinterhub.config;

import cn.mars.marsprinterhub.controller.HealthController;
import cn.mars.marsprinterhub.openapi.OpenApiKeyInterceptor;
import jakarta.annotation.Resource;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.context.annotation.Configuration;
import org.springframework.web.method.HandlerTypePredicate;
import org.springframework.web.servlet.config.annotation.AsyncSupportConfigurer;
import org.springframework.web.servlet.config.annotation.CorsRegistry;
import org.springframework.web.servlet.config.annotation.InterceptorRegistry;
import org.springframework.web.servlet.config.annotation.PathMatchConfigurer;
import org.springframework.web.servlet.config.annotation.ResourceHandlerRegistry;
import org.springframework.web.servlet.config.annotation.ViewControllerRegistry;
import org.springframework.web.servlet.config.annotation.WebMvcConfigurer;

import java.util.List;

@Configuration
public class WebMvcConfig implements WebMvcConfigurer {

    @Resource
    private OpenApiKeyInterceptor openApiKeyInterceptor;

    @Value("${app.cors.allowed-origins:}")
    private List<String> allowedOrigins;

    @Override
    public void configurePathMatch(PathMatchConfigurer configurer) {
        // 仅业务控制器使用前缀，静态文件、错误处理及 springdoc 使用各自的映射。
        configurer.addPathPrefix("/api", HandlerTypePredicate.forBasePackageClass(HealthController.class));
    }

    @Override
    public void addCorsMappings(CorsRegistry registry) {
        // 同源部署及 Vite 代理无需 CORS，额外的前端来源需要显式配置。
        if (!allowedOrigins.isEmpty()) {
            registry.addMapping("/api/**")
                    .allowedOrigins(allowedOrigins.toArray(String[]::new))
                    .allowedMethods("*")
                    .allowCredentials(true)
                    .maxAge(3600);
        }
    }

    @Override
    public void addViewControllers(ViewControllerRegistry registry) {
        // 只转发 React Router 的页面。缺失的接口、JS、图片和 PWA 文件保留 HTTP 错误。
        registry.addViewController("/").setViewName("forward:/index.html");
        for (String route : List.of(
                "/setup",
                "/user/{page:login|register|center|preferences}",
                "/{section:spool|record|order|device}/manage",
                "/{section:spool|order}/detail/{id:[^.]+}",
                "/spool/summary",
                "/system/config")) {
            registry.addViewController(route).setViewName("forward:/index.html");
            registry.addViewController(route + "/").setViewName("forward:/index.html");
        }

        // 保留旧 context-path 下的资源地址。
        registry.addViewController("/api/doc.html").setViewName("forward:/doc.html");
        registry.addViewController("/api/filaments.json").setViewName("forward:/filaments.json");
    }

    @Override
    public void addResourceHandlers(ResourceHandlerRegistry registry) {
        registry.addResourceHandler("/api/webjars/**")
                .addResourceLocations("classpath:/META-INF/resources/webjars/");
    }

    @Override
    public void configureAsyncSupport(AsyncSupportConfigurer configurer) {
        configurer.setDefaultTimeout(600000L);
    }

    @Override
    public void addInterceptors(InterceptorRegistry registry) {
        registry.addInterceptor(openApiKeyInterceptor)
                .addPathPatterns("/api/open/**")
                .excludePathPatterns("/api/open/ping")
                .order(2);
    }
}
