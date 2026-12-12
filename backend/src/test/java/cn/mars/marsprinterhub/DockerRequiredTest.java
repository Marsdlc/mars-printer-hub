package cn.mars.marsprinterhub;

import org.junit.jupiter.api.Tag;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.condition.EnabledIfEnvironmentVariable;
import org.testcontainers.DockerClientFactory;

import static org.assertj.core.api.Assertions.assertThat;

/**
 * MySQL、老库接管和整应用测试在没有 Docker 时会跳过。CI 设置 {@code MPH_REQUIRE_DOCKER=true}，
 * 让 Docker 不可用时直接失败，避免这些测试被静默跳过。
 */
@Tag("docker")
@EnabledIfEnvironmentVariable(named = "MPH_REQUIRE_DOCKER", matches = "true")
class DockerRequiredTest {

    @Test
    void dockerIsAvailable() {
        assertThat(DockerClientFactory.instance().isDockerAvailable())
                .as("MPH_REQUIRE_DOCKER=true，但 Testcontainers 无法连接 Docker")
                .isTrue();
    }
}
