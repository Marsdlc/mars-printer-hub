package cn.mars.marsprinterhub.manager;

import cn.mars.marsprinterhub.config.ObjectStorageConfig;
import cn.mars.marsprinterhub.utils.ObjectStorageContentTypeUtils;
import com.qcloud.cos.COSClient;
import com.qcloud.cos.ClientConfig;
import com.qcloud.cos.auth.BasicCOSCredentials;
import com.qcloud.cos.model.ObjectMetadata;
import lombok.extern.slf4j.Slf4j;
import org.springframework.web.util.UriUtils;
import software.amazon.awssdk.auth.credentials.AwsBasicCredentials;
import software.amazon.awssdk.auth.credentials.StaticCredentialsProvider;
import software.amazon.awssdk.core.sync.RequestBody;
import software.amazon.awssdk.regions.Region;
import software.amazon.awssdk.services.s3.S3Client;
import software.amazon.awssdk.services.s3.model.PutObjectRequest;

import java.io.InputStream;
import java.net.URI;
import java.nio.charset.StandardCharsets;

/** 一个客户端只使用一份不可变配置，上传和生成访问地址在同一次调用中完成。 */
@Slf4j
public final class ObjectStorageManager implements AutoCloseable {
    @FunctionalInterface
    private interface Uploader {
        void put(String key, InputStream stream, long length, String contentType);
    }

    private final String baseUrl;
    private final Uploader uploader;
    private final Runnable shutdown;

    public ObjectStorageManager(ObjectStorageConfig config) {
        String bucket = config.bucket();
        baseUrl = config.publicUrl().isEmpty() ? "/" + bucket : config.publicUrl();
        if ("COS".equals(config.provider())) {
            COSClient client = new COSClient(new BasicCOSCredentials(config.accessKey(), config.secretKey()),
                    new ClientConfig(new com.qcloud.cos.region.Region(config.region())));
            shutdown = client::shutdown;
            uploader = (key, stream, length, contentType) -> {
                ObjectMetadata metadata = new ObjectMetadata();
                metadata.setContentLength(length);
                metadata.setContentType(contentType);
                client.putObject(bucket, key, stream, metadata);
            };
        } else {
            String endpoint = config.endpoint().isEmpty()
                    ? "https://" + config.accountId() + ".r2.cloudflarestorage.com" : config.endpoint();
            S3Client client = S3Client.builder()
                    .endpointOverride(URI.create(endpoint))
                    .region(Region.of("R2".equals(config.provider()) ? "auto" : config.region()))
                    .credentialsProvider(StaticCredentialsProvider.create(
                            AwsBasicCredentials.create(config.accessKey(), config.secretKey())))
                    .forcePathStyle(true)
                    .build();
            shutdown = client::close;
            uploader = (key, stream, length, contentType) -> client.putObject(
                    PutObjectRequest.builder().bucket(bucket).key(key).contentType(contentType).build(),
                    RequestBody.fromInputStream(stream, length));
        }
    }

    public String upload(String key, InputStream stream, long length) {
        uploader.put(key, stream, length, ObjectStorageContentTypeUtils.detectContentType(key));
        return baseUrl + "/" + UriUtils.encodePath(key, StandardCharsets.UTF_8);
    }

    @Override
    public void close() {
        try {
            shutdown.run();
        } catch (RuntimeException e) {
            log.warn("关闭对象存储客户端失败: {}", e.getClass().getSimpleName());
        }
    }
}
