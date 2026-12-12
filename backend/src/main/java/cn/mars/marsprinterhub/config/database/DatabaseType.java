package cn.mars.marsprinterhub.config.database;

import java.util.Locale;

/** 应用支持的数据库。由环境变量 {@code MPH_DB_TYPE} 选择，见 {@link DatabaseEnvironmentPostProcessor}。 */
public enum DatabaseType {

    SQLITE("sqlite"),
    MYSQL("mysql");

    /** 解析后的数据库类型写入此属性，供其他配置读取。 */
    public static final String PROPERTY = "mph.db.type";

    private final String id;

    DatabaseType(String id) {
        this.id = id;
    }

    /** 同时用作 MyBatis databaseId 和 Flyway 迁移目录名。 */
    public String id() {
        return id;
    }

    public String migrationLocation() {
        return "classpath:db/migration/" + id;
    }

    public static DatabaseType parse(String value) {
        String normalized = value.trim().toLowerCase(Locale.ROOT);
        for (DatabaseType type : values()) {
            if (type.id.equals(normalized)) {
                return type;
            }
        }
        throw new IllegalStateException("MPH_DB_TYPE 只能是 sqlite 或 mysql，当前为 " + value);
    }
}
