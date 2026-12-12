package cn.mars.marsprinterhub.config.database;

import com.baomidou.mybatisplus.core.handlers.MetaObjectHandler;
import org.apache.ibatis.reflection.MetaObject;
import org.springframework.stereotype.Component;

import java.time.LocalDateTime;
import java.util.Date;

/**
 * 插入时填写 create_time / update_time，更新时总是刷新 update_time，两种数据库共用。
 * 字段需标注 {@code @TableField(fill = ...)}。
 * <p>
 * 只用 Wrapper、不传实体的更新语句不会经过这里，由数据库兜底：MySQL 的 ON UPDATE CURRENT_TIMESTAMP，
 * SQLite 的 update_time 触发器。
 */
@Component
public class AuditTimeMetaObjectHandler implements MetaObjectHandler {

    static final String CREATE_TIME = "createTime";
    static final String UPDATE_TIME = "updateTime";

    @Override
    public void insertFill(MetaObject metaObject) {
        fill(metaObject, CREATE_TIME, false);
        fill(metaObject, UPDATE_TIME, false);
    }

    @Override
    public void updateFill(MetaObject metaObject) {
        fill(metaObject, UPDATE_TIME, true);
    }

    private void fill(MetaObject metaObject, String field, boolean overwrite) {
        if (!metaObject.hasSetter(field) || (!overwrite && metaObject.getValue(field) != null)) {
            return;
        }
        Class<?> type = metaObject.getSetterType(field);
        if (type == Date.class) {
            setFieldValByName(field, new Date(), metaObject);
        } else if (type == LocalDateTime.class) {
            setFieldValByName(field, LocalDateTime.now(), metaObject);
        }
    }
}
