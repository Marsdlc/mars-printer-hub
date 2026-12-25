PRAGMA foreign_keys=OFF;
BEGIN TRANSACTION;
CREATE TABLE IF NOT EXISTS "mph_schema_history" (
    "installed_rank" INT NOT NULL PRIMARY KEY,
    "version" VARCHAR(50),
    "description" VARCHAR(200) NOT NULL,
    "type" VARCHAR(20) NOT NULL,
    "script" VARCHAR(1000) NOT NULL,
    "checksum" INT,
    "installed_by" VARCHAR(100) NOT NULL,
    "installed_on" TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f','now')),
    "execution_time" INT NOT NULL,
    "success" BOOLEAN NOT NULL
);
INSERT INTO mph_schema_history VALUES(1,'1','init','SQL','V1__init.sql',837494513,'','2026-12-25 07:09:42.126',2,1);
CREATE TABLE ams
(
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    printer_id INTEGER NOT NULL,
    user_id INTEGER NOT NULL,
    ams_no INTEGER NOT NULL, -- AMS编号，从0开始
    temperature_entity_id VARCHAR(255), -- Home Assistant 温度实体ID
    humidity_entity_id VARCHAR(255), -- Home Assistant 湿度实体ID
    create_time DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')), -- 创建时间
    update_time DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')) -- 更新时间
);
CREATE TABLE ams_slots
(
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    ams_id INTEGER NOT NULL,
    user_id INTEGER NOT NULL,
    slot_no INTEGER NOT NULL, -- 槽位编号（0~3）
    spool_id INTEGER, -- 绑定的耗材ID
    create_time DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')), -- 创建时间
    update_time DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')) -- 更新时间
);
CREATE TABLE order_info
(
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL, -- 所属用户ID
    order_name VARCHAR(255), -- 订单名称
    customer_name VARCHAR(255), -- 客户名称
    customer_source VARCHAR(255), -- 客户来源
    status INTEGER DEFAULT 1, -- 订单状态 1-进行中 2-已完成 3-已取消 4-库存中
    start_time DATETIME, -- 订单开始时间
    end_time DATETIME, -- 订单结束时间
    material_cost NUMERIC(10,2) DEFAULT 0.00, -- 耗材成本
    electricity_cost NUMERIC(10,2) DEFAULT 0.00, -- 电力成本
    logistics_cost NUMERIC(10,2) DEFAULT 0.00, -- 物流成本
    design_cost NUMERIC(10,2) DEFAULT 0.00, -- 设计成本
    labor_cost NUMERIC(10,2) DEFAULT 0.00, -- 人工成本
    other_cost NUMERIC(10,2) DEFAULT 0.00, -- 其他成本
    total_income NUMERIC(10,2) DEFAULT 0.00, -- 收入
    quantity INTEGER NOT NULL DEFAULT 0, -- 数量
    remark TEXT, -- 备注
    is_delete INTEGER DEFAULT 0, -- 是否删除(0:未删除,1:已删除)
    create_time DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')), -- 创建时间
    update_time DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')), -- 更新时间
    images TEXT, -- 订单相关图片URL列表
    models TEXT -- 订单关联模型URL列表
);
CREATE TABLE printers
(
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL,
    name VARCHAR(100) NOT NULL, -- 打印机名称
    device_id VARCHAR(100) NOT NULL, -- 拓竹设备ID（dev_id）
    model VARCHAR(50), -- 设备型号（如P1P、P1S、A1等）
    access_code VARCHAR(20), -- 设备访问码
    ip_address VARCHAR(45), -- IP地址
    sort INTEGER DEFAULT 0, -- 排序字段，值越小越靠前
    create_time DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')), -- 创建时间
    update_time DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')), -- 更新时间
    location VARCHAR(50), -- 打印机位置（格式：房间-货架-层，如1-2-3）
    power_entity_id VARCHAR(255), -- Home Assistant 功耗实体ID
    chamber_temp_entity_id VARCHAR(255), -- Home Assistant 仓温实体ID
    custom_camera_rtsp_url VARCHAR(500) -- 自定义摄像头RTSP路径
);
CREATE TABLE spool_used_records
(
    id INTEGER PRIMARY KEY AUTOINCREMENT, -- 主键ID
    user_id INTEGER NOT NULL, -- 用户id
    spool_id INTEGER, -- 耗材id
    task_id INTEGER, -- 任务ID
    device_id VARCHAR(100), -- 设备ID
    ams_ref INTEGER, -- AMS槽位索引(0-15)
    title VARCHAR(200), -- 任务标题
    cover_url VARCHAR(255), -- 封面图片
    status INTEGER NOT NULL, -- 任务状态
    print_progress INTEGER, -- 打印进度
    task_weight NUMERIC(10,2), -- 任务重量(克)
    actual_weight NUMERIC(10,2), -- 实际使用重量(克)
    cost NUMERIC(10,2), -- 记录成本(元)
    electricity_cost NUMERIC(10,2), -- 电费(元)
    depreciation_cost NUMERIC(10,2), -- 折旧费(元)
    start_time DATETIME, -- 开始时间
    end_time DATETIME, -- 结束时间
    order_id INTEGER, -- 所属订单 ID
    is_delete INTEGER NOT NULL DEFAULT 0, -- 是否删除(0:未删除,1:已删除)
    create_time DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')), -- 创建时间
    update_time DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')) -- 更新时间
);
CREATE TABLE spool_used_snapshots
(
    id INTEGER PRIMARY KEY AUTOINCREMENT, -- 主键ID
    record_id INTEGER NOT NULL, -- 关联打印记录ID
    percent INTEGER NOT NULL, -- 进度百分比
    image_url VARCHAR(500) NOT NULL, -- 快照图片URL
    create_time DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')) -- 创建时间
);
CREATE TABLE spools
(
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL, -- 用户id
    name VARCHAR(100) NOT NULL, -- 名称
    material_type VARCHAR(50), -- 耗材类型
    color VARCHAR(50), -- 颜色
    brand VARCHAR(100), -- 品牌
    appearance INTEGER, -- 外观/质感
    net_weight REAL, -- 耗材净重（g）
    spool_weight REAL, -- 料盘重量（g）
    used_weight REAL DEFAULT 0, -- 累计使用重量（g）
    first_used_time DATETIME, -- 首次使用时间
    last_used_time DATETIME, -- 最后使用时间
    price REAL, -- 价格
    location VARCHAR(50), -- 存放位置
    remark VARCHAR(500), -- 备注
    is_delete INTEGER DEFAULT 0, -- 是否删除(0:未删除,1:已删除)
    create_time DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')), -- 创建时间
    update_time DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')) -- 更新时间
);
CREATE TABLE sys_app_config
(
    config_key VARCHAR(64) NOT NULL,
    config_value VARCHAR(1024),
    PRIMARY KEY (config_key)
);
INSERT INTO sys_app_config VALUES('remote_config_urls','{"colorUrl":"/color.json","filamentsUrl":"/filaments.json","spoolUrl":"/spoolConfig.json"}');
INSERT INTO sys_app_config VALUES('notification_template_settings','{"PRINT_PAUSED":true,"PRINT_FINISHED":true,"AMS_SLOT_UNBIND":true,"AMS_SLOT_EMPTY":true,"AMS_HUMIDITY_HIGH":true,"FILAMENT_NOT_BOUND":true,"FILAMENT_NOT_FOUND":true,"FILAMENT_TYPE_MISMATCH":true,"FILAMENT_WEIGHT_INSUFFICIENT":true,"MQTT_RECONNECT":true}');
INSERT INTO sys_app_config VALUES('device_settings','{"AUTO_SNAPSHOT":true,"AUTO_REPLENISH_SPLIT_DEDUCTION":false,"AMS_SLOT_AUTO_UNBIND":false,"P1S_AUTO_OFF_LIGHT":false,"MQTT_AUTO_RECONNECT":true}');
INSERT INTO sys_app_config VALUES('open_registration','true');
INSERT INTO sys_app_config VALUES('home_assistant_base_url','http://ha.example.com:8123');
INSERT INTO sys_app_config VALUES('home_assistant_api_key','v1:ggYvElR5zbs8d8c66lzdBx6C+3RYXJiSkK8JvvXkWeUcltp2hznDZm6fbWOR+w==');
INSERT INTO sys_app_config VALUES('home_assistant_scale_entity_id','sensor.scale');
CREATE TABLE sys_notification_config
(
    id INTEGER PRIMARY KEY AUTOINCREMENT, -- 主键ID
    channel VARCHAR(32) NOT NULL, -- 渠道标识
    name VARCHAR(64) NOT NULL, -- 渠道名称
    config TEXT, -- 配置内容(JSON)
    enabled INTEGER NOT NULL DEFAULT 0, -- 是否启用
    sort INTEGER NOT NULL DEFAULT 0, -- 排序
    create_time DATETIME DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')), -- 创建时间
    update_time DATETIME DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')) -- 更新时间
);
INSERT INTO sys_notification_config VALUES(1,'bark','Bark','{"serverUrl":"https://api.day.app","deviceKey":""}',0,10,'2026-12-25 15:09:42.124','2026-12-25 15:09:42.124');
INSERT INTO sys_notification_config VALUES(2,'feishu','飞书','{"webhookUrl":"","secret":""}',0,20,'2026-12-25 15:09:42.124','2026-12-25 15:09:42.124');
INSERT INTO sys_notification_config VALUES(3,'telegram','Telegram','{"botToken":"","chatId":"","proxy":{"enabled":false,"host":"","port":null}}',0,30,'2026-12-25 15:09:42.124','2026-12-25 15:09:42.124');
INSERT INTO sys_notification_config VALUES(4,'gotify','Gotify','{"serverUrl":"","appToken":"","priority":5}',0,40,'2026-12-25 15:09:42.124','2026-12-25 15:09:42.124');
CREATE TABLE user
(
    id INTEGER PRIMARY KEY AUTOINCREMENT, -- 主键ID
    username VARCHAR(50) COLLATE NOCASE NOT NULL, -- 用户名
    password VARCHAR(100) NOT NULL, -- 密码
    nickname VARCHAR(50), -- 昵称
    avatar VARCHAR(255), -- 头像URL
    email VARCHAR(100) COLLATE NOCASE, -- 邮箱
    phone VARCHAR(20), -- 手机号
    role VARCHAR(10), -- 角色
    bambu_username VARCHAR(100), -- 拓竹云用户名
    bambu_user_id VARCHAR(50), -- 拓竹云用户ID（纯数字）
    bambu_token TEXT, -- 拓竹云访问令牌
    bambu_token_expire_time DATETIME, -- 拓竹云令牌过期时间
    bambu_region VARCHAR(16) NOT NULL DEFAULT 'China', -- 拓竹云区域（China / Other）
    is_delete INTEGER DEFAULT 0, -- 是否删除(0:未删除,1:已删除)
    create_time DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')), -- 创建时间
    update_time DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')), -- 更新时间
    last_login_time DATETIME, -- 最后登录时间
    is_banned INTEGER DEFAULT 0, -- 是否封禁(0:否,1:是)
    ban_reason VARCHAR(255), -- 封禁原因
    ban_time DATETIME -- 封禁时间
);
INSERT INTO user VALUES(1,'Admin','$2a$10$6T1ZF7JLoMi0cys9Gsj9C.W5McylgmqY/dXfzbbMT6Lm8aKa98NNS',NULL,NULL,NULL,NULL,'admin',NULL,NULL,NULL,NULL,'Other',0,'2026-12-25 15:09:52.093','2026-12-25 15:10:10.253','2026-12-25 15:10:10.252',0,NULL,NULL);
INSERT INTO user VALUES(2,'user1','$2a$10$qw.KIsaSeZuA69D.jDjhaOn6uFxWpXAyHUlWsvUeAQRnn9pJ9hNay','用户一',NULL,NULL,NULL,'user',NULL,NULL,NULL,NULL,'Other',0,'2026-12-25 15:09:52.614','2026-12-25 15:09:53.315','2026-12-25 15:09:53.314',0,NULL,NULL);
CREATE TABLE user_api_key
(
    id INTEGER PRIMARY KEY AUTOINCREMENT, -- 主键ID
    user_id INTEGER NOT NULL, -- 所属用户ID
    name VARCHAR(100) NOT NULL, -- API Key 名称
    key_prefix VARCHAR(20) NOT NULL, -- Key前缀，用于展示
    secret_hash VARCHAR(128) NOT NULL, -- Key哈希，不存明文
    status INTEGER NOT NULL DEFAULT 1, -- 状态(0:禁用,1:启用)
    last_used_time DATETIME, -- 最后使用时间
    last_used_ip VARCHAR(45), -- 最后使用IP
    create_user_id INTEGER, -- 创建人ID
    create_time DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')), -- 创建时间
    update_time DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')) -- 更新时间
);
CREATE TABLE user_config
(
    id INTEGER PRIMARY KEY AUTOINCREMENT, -- 主键ID
    user_id INTEGER NOT NULL, -- 用户ID
    config_json TEXT NOT NULL, -- 用户配置JSON
    create_time DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')), -- 创建时间
    update_time DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')) -- 更新时间
);
CREATE TABLE user_passkey_credential
(
    id INTEGER PRIMARY KEY AUTOINCREMENT, -- 主键ID
    user_id INTEGER NOT NULL, -- 用户ID
    credential_id VARCHAR(512) NOT NULL, -- Base64Url 编码的 credentialId
    public_key_cose TEXT NOT NULL, -- Base64Url 编码的公钥 COSE
    user_handle VARCHAR(255) NOT NULL, -- Base64Url 编码的用户句柄
    signature_count INTEGER NOT NULL DEFAULT 0, -- 签名计数器
    aaguid VARCHAR(64), -- 认证器 AAGUID
    transports VARCHAR(255), -- 支持的 transports，逗号分隔
    attachment VARCHAR(32), -- 认证器附件类型
    nickname VARCHAR(100), -- 凭证备注名
    last_used_time DATETIME, -- 最后使用时间
    is_delete INTEGER DEFAULT 0, -- 是否删除(0:未删除,1:已删除)
    create_time DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')), -- 创建时间
    update_time DATETIME NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime')) -- 更新时间
);
PRAGMA writable_schema=ON;
CREATE TABLE IF NOT EXISTS sqlite_sequence(name,seq);
DELETE FROM sqlite_sequence;
INSERT INTO sqlite_sequence VALUES('sys_notification_config',4);
INSERT INTO sqlite_sequence VALUES('user',2);
CREATE TRIGGER trg_ams_update_time
    AFTER UPDATE ON ams
    FOR EACH ROW
    WHEN NEW.update_time IS OLD.update_time
BEGIN
    UPDATE ams SET update_time = strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime') WHERE id = NEW.id;
END;
CREATE TRIGGER trg_ams_slots_update_time
    AFTER UPDATE ON ams_slots
    FOR EACH ROW
    WHEN NEW.update_time IS OLD.update_time
BEGIN
    UPDATE ams_slots SET update_time = strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime') WHERE id = NEW.id;
END;
CREATE TRIGGER trg_order_info_update_time
    AFTER UPDATE ON order_info
    FOR EACH ROW
    WHEN NEW.update_time IS OLD.update_time
BEGIN
    UPDATE order_info SET update_time = strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime') WHERE id = NEW.id;
END;
CREATE TRIGGER trg_printers_update_time
    AFTER UPDATE ON printers
    FOR EACH ROW
    WHEN NEW.update_time IS OLD.update_time
BEGIN
    UPDATE printers SET update_time = strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime') WHERE id = NEW.id;
END;
CREATE TRIGGER trg_spool_used_records_update_time
    AFTER UPDATE ON spool_used_records
    FOR EACH ROW
    WHEN NEW.update_time IS OLD.update_time
BEGIN
    UPDATE spool_used_records SET update_time = strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime') WHERE id = NEW.id;
END;
CREATE TRIGGER trg_spools_update_time
    AFTER UPDATE ON spools
    FOR EACH ROW
    WHEN NEW.update_time IS OLD.update_time
BEGIN
    UPDATE spools SET update_time = strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime') WHERE id = NEW.id;
END;
CREATE TRIGGER trg_sys_notification_config_update_time
    AFTER UPDATE ON sys_notification_config
    FOR EACH ROW
    WHEN NEW.update_time IS OLD.update_time
BEGIN
    UPDATE sys_notification_config SET update_time = strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime') WHERE id = NEW.id;
END;
CREATE TRIGGER trg_user_update_time
    AFTER UPDATE ON user
    FOR EACH ROW
    WHEN NEW.update_time IS OLD.update_time
BEGIN
    UPDATE user SET update_time = strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime') WHERE id = NEW.id;
END;
CREATE TRIGGER trg_user_api_key_update_time
    AFTER UPDATE ON user_api_key
    FOR EACH ROW
    WHEN NEW.update_time IS OLD.update_time
BEGIN
    UPDATE user_api_key SET update_time = strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime') WHERE id = NEW.id;
END;
CREATE TRIGGER trg_user_config_update_time
    AFTER UPDATE ON user_config
    FOR EACH ROW
    WHEN NEW.update_time IS OLD.update_time
BEGIN
    UPDATE user_config SET update_time = strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime') WHERE id = NEW.id;
END;
CREATE TRIGGER trg_user_passkey_credential_update_time
    AFTER UPDATE ON user_passkey_credential
    FOR EACH ROW
    WHEN NEW.update_time IS OLD.update_time
BEGIN
    UPDATE user_passkey_credential SET update_time = strftime('%Y-%m-%d %H:%M:%f', 'now', 'localtime') WHERE id = NEW.id;
END;
CREATE INDEX "mph_schema_history_s_idx" ON "mph_schema_history" ("success");
CREATE UNIQUE INDEX uk_printer_ams ON ams (printer_id, ams_no);
CREATE UNIQUE INDEX uk_ams_slot ON ams_slots (ams_id, slot_no);
CREATE UNIQUE INDEX uk_device ON printers (device_id);
CREATE UNIQUE INDEX uk_task_ams ON spool_used_records (task_id, ams_ref);
CREATE INDEX idx_spr_user_id ON spool_used_records (user_id);
CREATE INDEX idx_spr_spool_id ON spool_used_records (spool_id);
CREATE INDEX idx_spr_start_time ON spool_used_records (start_time);
CREATE INDEX idx_spr_status ON spool_used_records (status);
CREATE UNIQUE INDEX uk_record_percent ON spool_used_snapshots (record_id, percent);
CREATE UNIQUE INDEX uk_channel ON sys_notification_config (channel);
CREATE UNIQUE INDEX uk_username ON user (username);
CREATE INDEX idx_user_bambu_user_id ON user (bambu_user_id);
CREATE INDEX idx_user_email ON user (email);
CREATE INDEX idx_user_phone ON user (phone);
CREATE UNIQUE INDEX uk_uak_user_id ON user_api_key (user_id);
CREATE UNIQUE INDEX uk_uak_secret_hash ON user_api_key (secret_hash);
CREATE INDEX idx_uak_status ON user_api_key (status);
CREATE INDEX idx_uak_prefix ON user_api_key (key_prefix);
CREATE UNIQUE INDEX uk_user_id ON user_config (user_id);
CREATE UNIQUE INDEX uk_upc_credential_id ON user_passkey_credential (credential_id);
CREATE INDEX idx_upc_user_id ON user_passkey_credential (user_id);
PRAGMA writable_schema=OFF;
COMMIT;
