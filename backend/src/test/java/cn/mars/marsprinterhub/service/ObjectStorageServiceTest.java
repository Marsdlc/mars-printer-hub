package cn.mars.marsprinterhub.service;

import cn.mars.marsprinterhub.exception.BusinessException;
import cn.mars.marsprinterhub.model.dto.sysconfig.ObjectStorageConfigSaveDTO;
import cn.mars.marsprinterhub.model.entity.SysAppConfig;
import cn.mars.marsprinterhub.utils.CryptoUtils;
import com.fasterxml.jackson.databind.ObjectMapper;
import com.sun.net.httpserver.HttpServer;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.Test;
import org.springframework.mock.env.MockEnvironment;

import java.io.ByteArrayInputStream;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.atomic.AtomicReference;

import static org.assertj.core.api.Assertions.assertThat;
import static org.assertj.core.api.Assertions.assertThatThrownBy;
import static org.mockito.ArgumentMatchers.any;
import static org.mockito.Mockito.*;

class ObjectStorageServiceTest {
    private final SysConfigService configs = mock(SysConfigService.class);
    private final CryptoUtils crypto = new CryptoUtils("ab".repeat(32));
    private final MockEnvironment env = new MockEnvironment();
    private final ObjectStorageService service = new ObjectStorageService(configs, crypto, new ObjectMapper(), env);

    @AfterEach
    void close() {
        service.close();
    }

    @Test
    void importsLegacySettingsOnceAndNeverReenablesADisabledProvider() {
        env.withProperty("r2.client.enabled", "true").withProperty("r2.client.account-id", "example")
                .withProperty("r2.client.bucket", "images").withProperty("r2.client.access-key", "sample-id")
                .withProperty("r2.client.secret-key", "sample-secret");
        when(configs.saveOrUpdate(any(SysAppConfig.class))).thenAnswer(invocation -> {
            SysAppConfig saved = invocation.getArgument(0);
            assertThat(saved.getConfigValue()).startsWith("v1:").doesNotContain("sample-id", "sample-secret");
            when(configs.getById(ObjectStorageService.CONFIG_KEY)).thenReturn(saved);
            return true;
        });
        service.initialize();
        assertThat(service.isAvailable()).isTrue();
        assertThat(service.getInfo().provider()).isEqualTo("R2");
        service.save(new ObjectStorageConfigSaveDTO(false, null, null, null, null, null, null, null, null));
        assertThat(service.isAvailable()).isFalse();
        ObjectStorageService restarted = new ObjectStorageService(configs, crypto, new ObjectMapper(), env);
        try {
            restarted.initialize();
            assertThat(restarted.getInfo()).isEqualTo(service.getInfo());
            assertThat(restarted.getInfo().credentialsConfigured()).isTrue();
            assertThat(restarted.isAvailable()).isFalse();
            verify(configs, times(2)).saveOrUpdate(any(SysAppConfig.class));
        } finally {
            restarted.close();
        }
    }

    @Test
    void invalidOrFailedChangesLeaveTheActiveClientIntact() {
        when(configs.saveOrUpdate(any(SysAppConfig.class))).thenReturn(true, false);
        var first = service.save(new ObjectStorageConfigSaveDTO(true, "COS", "images-1250000000",
                "ap-shanghai", null, null, "https://cdn.example.org/", "sample-id", "sample-secret"));
        assertThat(first.publicUrl()).isEqualTo("https://cdn.example.org");
        var missingKeys = new ObjectStorageConfigSaveDTO(true, "R2", "images", null, null,
                "example", null, null, null);
        assertThatThrownBy(() -> service.save(missingKeys)).isInstanceOf(BusinessException.class);
        var invalid = new ObjectStorageConfigSaveDTO(true, "RUSTFS", "images", null,
                "file:///bad", null, null, "sample-id", "sample-secret");
        assertThatThrownBy(() -> service.save(invalid)).isInstanceOf(BusinessException.class);
        var disable = new ObjectStorageConfigSaveDTO(false, null, null, null, null, null, null, null, null);
        assertThatThrownBy(() -> service.save(disable)).isInstanceOf(BusinessException.class);
        assertThat(service.getInfo()).isEqualTo(first);
        assertThat(service.isAvailable()).isTrue();
    }

    @Test
    void decryptionFailureDoesNotOverwriteTheStoredValueOrFallBackToEnvironment() {
        SysAppConfig row = new SysAppConfig();
        row.setConfigValue("v1:invalid");
        when(configs.getById(ObjectStorageService.CONFIG_KEY)).thenReturn(row);
        service.initialize();
        assertThat(service.getInfo().loadFailed()).isTrue();
        assertThat(service.isAvailable()).isFalse();
        verify(configs, never()).saveOrUpdate(any(SysAppConfig.class));
    }

    @Test
    void uploadsWithTheSelectedS3ClientAndUsesItsUrlWithoutRestart() throws Exception {
        HttpServer server = HttpServer.create(new InetSocketAddress("127.0.0.1", 0), 0);
        AtomicReference<String> received = new AtomicReference<>();
        server.createContext("/", exchange -> {
            try (exchange) {
                received.set(exchange.getRequestMethod() + " " + exchange.getRequestURI().getPath() + " "
                        + exchange.getRequestHeaders().getFirst("Content-Type"));
                exchange.getRequestBody().readAllBytes();
                exchange.getResponseHeaders().set("ETag", "\"5e8ff9bf55ba3508199d22e984129be6\"");
                exchange.sendResponseHeaders(200, -1);
            }
        });
        server.start();
        try {
            String endpoint = "http://127.0.0.1:" + server.getAddress().getPort();
            when(configs.saveOrUpdate(any(SysAppConfig.class))).thenReturn(true);
            byte[] bytes = "sample".getBytes(StandardCharsets.UTF_8);
            for (String provider : new String[]{"RUSTFS", "R2"}) {
                String publicUrl = provider.equals("R2") ? "https://cdn.example.org" : "";
                service.save(new ObjectStorageConfigSaveDTO(true, provider, "images", null, endpoint,
                        null, publicUrl, "sample-id", "sample-secret"));
                received.set(null);
                String url = service.upload("test.webp", new ByteArrayInputStream(bytes), bytes.length);
                assertThat(received.get()).isEqualTo("PUT /images/test.webp image/webp");
                assertThat(url).isEqualTo(publicUrl.isEmpty() ? "/images/test.webp" : publicUrl + "/test.webp");
                var redirect = new ObjectStorageConfigSaveDTO(true, provider, "images", null,
                        "https://other.example.org", null, publicUrl, "", "");
                assertThatThrownBy(() -> service.save(redirect)).isInstanceOf(BusinessException.class);
            }
        } finally {
            server.stop(0);
        }
    }
}
