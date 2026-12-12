package cn.mars.marsprinterhub.config.flyway;

import lombok.Getter;

import java.io.Serial;

/** 数据库状态不适合自动迁移，拒绝启动。{@link #action} 是给用户的处理办法。 */
@Getter
public class SchemaStartupException extends RuntimeException {

    @Serial
    private static final long serialVersionUID = 1L;

    private final String action;

    public SchemaStartupException(String message, String action) {
        super(message);
        this.action = action;
    }

    public SchemaStartupException(String message, String action, Throwable cause) {
        super(message, cause);
        this.action = action;
    }
}
