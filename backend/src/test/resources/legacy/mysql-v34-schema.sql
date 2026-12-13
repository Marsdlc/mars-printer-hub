-- 测试用快照：v4.0.x 迁移链执行到 V34 后的表结构（mysqldump --no-data），
-- 以及一份伪造的旧迁移记录。只用于接管测试，不含任何真实数据。

SET NAMES utf8mb4;


CREATE TABLE `ams` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `printer_id` bigint NOT NULL,
  `user_id` bigint NOT NULL,
  `ams_no` int NOT NULL COMMENT 'AMS编号，从0开始',
  `temperature_entity_id` varchar(255) DEFAULT NULL COMMENT 'Home Assistant 温度实体ID',
  `humidity_entity_id` varchar(255) DEFAULT NULL COMMENT 'Home Assistant 湿度实体ID',
  `create_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
  `update_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '更新时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_printer_ams` (`printer_id`,`ams_no`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='AMS 模块表';

CREATE TABLE `ams_slots` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `ams_id` bigint NOT NULL,
  `user_id` bigint NOT NULL,
  `slot_no` int NOT NULL COMMENT '槽位编号（0~3）',
  `spool_id` bigint DEFAULT NULL COMMENT '绑定的耗材ID',
  `create_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
  `update_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '更新时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_ams_slot` (`ams_id`,`slot_no`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='AMS 槽位绑定表';

CREATE TABLE `order_info` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `user_id` bigint NOT NULL COMMENT '所属用户ID',
  `order_name` varchar(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci DEFAULT NULL COMMENT '订单名称',
  `customer_name` varchar(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci DEFAULT NULL COMMENT '客户名称',
  `customer_source` varchar(255) CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci DEFAULT NULL COMMENT '客户来源',
  `status` tinyint DEFAULT '1' COMMENT '订单状态 1-进行中 2-已完成 3-已取消 4-库存中',
  `start_time` datetime DEFAULT NULL COMMENT '订单开始时间',
  `end_time` datetime DEFAULT NULL COMMENT '订单结束时间',
  `material_cost` decimal(10,2) DEFAULT '0.00' COMMENT '耗材成本',
  `electricity_cost` decimal(10,2) DEFAULT '0.00' COMMENT '电力成本',
  `logistics_cost` decimal(10,2) DEFAULT '0.00' COMMENT '物流成本',
  `tracking_number` varchar(255) COLLATE utf8mb4_general_ci DEFAULT NULL COMMENT '物流单号',
  `design_cost` decimal(10,2) DEFAULT '0.00' COMMENT '设计成本',
  `labor_cost` decimal(10,2) DEFAULT '0.00' COMMENT '人工成本',
  `other_cost` decimal(10,2) DEFAULT '0.00' COMMENT '其他成本',
  `total_income` decimal(10,2) DEFAULT '0.00' COMMENT '收入',
  `quantity` int NOT NULL DEFAULT '0' COMMENT '数量',
  `remark` text CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci COMMENT '备注',
  `is_delete` tinyint(1) DEFAULT '0' COMMENT '是否删除(0:未删除,1:已删除)',
  `create_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
  `update_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '更新时间',
  `images` json DEFAULT NULL COMMENT '订单相关图片URL列表',
  `models` json DEFAULT NULL COMMENT '订单关联模型URL列表',
  PRIMARY KEY (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci COMMENT='订单信息表';

CREATE TABLE `printers` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `user_id` bigint NOT NULL,
  `name` varchar(100) NOT NULL COMMENT '打印机名称',
  `device_id` varchar(100) NOT NULL COMMENT '拓竹设备ID（dev_id）',
  `model` varchar(50) DEFAULT NULL COMMENT '设备型号（如P1P、P1S、A1等）',
  `access_code` varchar(20) DEFAULT NULL COMMENT '设备访问码',
  `ip_address` varchar(45) DEFAULT NULL COMMENT 'IP地址',
  `sort` int DEFAULT '0' COMMENT '排序字段，值越小越靠前',
  `create_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
  `update_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '更新时间',
  `location` varchar(50) DEFAULT NULL COMMENT '打印机位置（格式：房间-货架-层，如1-2-3）',
  `power_entity_id` varchar(255) DEFAULT NULL COMMENT 'Home Assistant 功耗实体ID',
  `chamber_temp_entity_id` varchar(255) DEFAULT NULL COMMENT 'Home Assistant 仓温实体ID',
  `custom_camera_rtsp_url` varchar(500) DEFAULT NULL COMMENT '自定义摄像头RTSP路径',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_device` (`device_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='打印机设备';

CREATE TABLE `spool_used_records` (
  `id` bigint NOT NULL AUTO_INCREMENT COMMENT '主键ID',
  `user_id` bigint NOT NULL COMMENT '用户id',
  `spool_id` bigint DEFAULT NULL COMMENT '耗材id',
  `task_id` bigint DEFAULT NULL COMMENT '任务ID',
  `device_id` varchar(100) DEFAULT NULL COMMENT '设备ID',
  `ams_ref` int DEFAULT NULL COMMENT 'AMS槽位索引(0-15)',
  `title` varchar(200) DEFAULT NULL COMMENT '任务标题',
  `cover_url` varchar(255) DEFAULT NULL COMMENT '封面图片',
  `status` tinyint NOT NULL COMMENT '任务状态',
  `print_progress` tinyint unsigned DEFAULT NULL COMMENT '打印进度',
  `task_weight` decimal(10,2) DEFAULT NULL COMMENT '任务重量(克)',
  `actual_weight` decimal(10,2) DEFAULT NULL COMMENT '实际使用重量(克)',
  `cost` decimal(10,2) DEFAULT NULL COMMENT '记录成本(元)',
  `electricity_cost` decimal(10,2) DEFAULT NULL COMMENT '电费(元)',
  `depreciation_cost` decimal(10,2) DEFAULT NULL COMMENT '折旧费(元)',
  `start_time` datetime DEFAULT NULL COMMENT '开始时间',
  `end_time` datetime DEFAULT NULL COMMENT '结束时间',
  `order_id` bigint DEFAULT NULL COMMENT '所属订单 ID',
  `is_delete` tinyint(1) NOT NULL DEFAULT '0' COMMENT '是否删除(0:未删除,1:已删除)',
  `create_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
  `update_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '更新时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_task_ams` (`task_id`,`ams_ref`),
  KEY `idx_spr_user_id` (`user_id`),
  KEY `idx_spr_spool_id` (`spool_id`),
  KEY `idx_spr_start_time` (`start_time`),
  KEY `idx_spr_status` (`status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci ROW_FORMAT=DYNAMIC COMMENT='耗材使用记录';

CREATE TABLE `spool_used_snapshots` (
  `id` bigint NOT NULL AUTO_INCREMENT COMMENT '主键ID',
  `record_id` bigint NOT NULL COMMENT '关联打印记录ID',
  `percent` tinyint NOT NULL COMMENT '进度百分比',
  `image_url` varchar(500) NOT NULL COMMENT '快照图片URL',
  `create_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_record_percent` (`record_id`,`percent`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci ROW_FORMAT=DYNAMIC COMMENT='耗材使用快照';

CREATE TABLE `spools` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `user_id` bigint NOT NULL COMMENT '用户id',
  `name` varchar(100) NOT NULL COMMENT '名称',
  `material_type` varchar(50) DEFAULT NULL COMMENT '耗材类型',
  `color` varchar(50) DEFAULT NULL COMMENT '颜色',
  `brand` varchar(100) DEFAULT NULL COMMENT '品牌',
  `appearance` int DEFAULT NULL COMMENT '外观/质感',
  `net_weight` float DEFAULT NULL COMMENT '耗材净重（g）',
  `spool_weight` float DEFAULT NULL COMMENT '料盘重量（g）',
  `used_weight` float DEFAULT '0' COMMENT '累计使用重量（g）',
  `first_used_time` datetime DEFAULT NULL COMMENT '首次使用时间',
  `last_used_time` datetime DEFAULT NULL COMMENT '最后使用时间',
  `price` float DEFAULT NULL COMMENT '价格',
  `location` varchar(50) DEFAULT NULL COMMENT '存放位置',
  `remark` varchar(500) DEFAULT NULL COMMENT '备注',
  `is_delete` tinyint DEFAULT '0' COMMENT '是否删除(0:未删除,1:已删除)',
  `create_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
  `update_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '更新时间',
  PRIMARY KEY (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='耗材料盘表';

CREATE TABLE `sys_app_config` (
  `config_key` varchar(64) NOT NULL,
  `config_value` varchar(1024) DEFAULT NULL,
  PRIMARY KEY (`config_key`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE `sys_notification_config` (
  `id` bigint NOT NULL AUTO_INCREMENT COMMENT '主键ID',
  `channel` varchar(32) NOT NULL COMMENT '渠道标识',
  `name` varchar(64) NOT NULL COMMENT '渠道名称',
  `config` text COMMENT '配置内容(JSON)',
  `enabled` tinyint(1) NOT NULL DEFAULT '0' COMMENT '是否启用',
  `sort` int NOT NULL DEFAULT '0' COMMENT '排序',
  `create_time` datetime DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
  `update_time` datetime DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '更新时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_channel` (`channel`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='通知配置表';

CREATE TABLE `user` (
  `id` bigint NOT NULL AUTO_INCREMENT COMMENT '主键ID',
  `username` varchar(50) NOT NULL COMMENT '用户名',
  `password` varchar(100) NOT NULL COMMENT '密码',
  `nickname` varchar(50) DEFAULT NULL COMMENT '昵称',
  `avatar` varchar(255) DEFAULT NULL COMMENT '头像URL',
  `email` varchar(100) DEFAULT NULL COMMENT '邮箱',
  `phone` varchar(20) DEFAULT NULL COMMENT '手机号',
  `role` varchar(10) DEFAULT NULL COMMENT '角色',
  `bambu_username` varchar(100) DEFAULT NULL COMMENT '拓竹云用户名',
  `bambu_user_id` varchar(50) DEFAULT NULL COMMENT '拓竹云用户ID（纯数字）',
  `bambu_token` text COMMENT '拓竹云访问令牌',
  `bambu_token_expire_time` datetime DEFAULT NULL COMMENT '拓竹云令牌过期时间',
  `bambu_region` varchar(16) NOT NULL DEFAULT 'China' COMMENT '拓竹云区域（China / Other）',
  `is_delete` tinyint DEFAULT '0' COMMENT '是否删除(0:未删除,1:已删除)',
  `create_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
  `update_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '更新时间',
  `last_login_time` datetime DEFAULT NULL COMMENT '最后登录时间',
  `is_banned` tinyint DEFAULT '0' COMMENT '是否封禁(0:否,1:是)',
  `ban_reason` varchar(255) DEFAULT NULL COMMENT '封禁原因',
  `ban_time` datetime DEFAULT NULL COMMENT '封禁时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_username` (`username`),
  KEY `idx_user_bambu_user_id` (`bambu_user_id`),
  KEY `idx_user_email` (`email`),
  KEY `idx_user_phone` (`phone`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='用户表';

CREATE TABLE `user_api_key` (
  `id` bigint NOT NULL AUTO_INCREMENT COMMENT '主键ID',
  `user_id` bigint NOT NULL COMMENT '所属用户ID',
  `name` varchar(100) NOT NULL COMMENT 'API Key 名称',
  `key_prefix` varchar(20) NOT NULL COMMENT 'Key前缀，用于展示',
  `secret_hash` varchar(128) NOT NULL COMMENT 'Key哈希，不存明文',
  `status` tinyint NOT NULL DEFAULT '1' COMMENT '状态(0:禁用,1:启用)',
  `last_used_time` datetime DEFAULT NULL COMMENT '最后使用时间',
  `last_used_ip` varchar(45) DEFAULT NULL COMMENT '最后使用IP',
  `create_user_id` bigint DEFAULT NULL COMMENT '创建人ID',
  `create_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
  `update_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '更新时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_uak_user_id` (`user_id`),
  UNIQUE KEY `uk_uak_secret_hash` (`secret_hash`),
  KEY `idx_uak_status` (`status`),
  KEY `idx_uak_prefix` (`key_prefix`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='用户API Key表';

CREATE TABLE `user_config` (
  `id` bigint NOT NULL AUTO_INCREMENT COMMENT '主键ID',
  `user_id` bigint NOT NULL COMMENT '用户ID',
  `config_json` json NOT NULL COMMENT '用户配置JSON',
  `create_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
  `update_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '更新时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_user_id` (`user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='用户配置表';

CREATE TABLE `user_passkey_credential` (
  `id` bigint NOT NULL AUTO_INCREMENT COMMENT '主键ID',
  `user_id` bigint NOT NULL COMMENT '用户ID',
  `credential_id` varchar(512) NOT NULL COMMENT 'Base64Url 编码的 credentialId',
  `public_key_cose` text NOT NULL COMMENT 'Base64Url 编码的公钥 COSE',
  `user_handle` varchar(255) NOT NULL COMMENT 'Base64Url 编码的用户句柄',
  `signature_count` bigint NOT NULL DEFAULT '0' COMMENT '签名计数器',
  `aaguid` varchar(64) DEFAULT NULL COMMENT '认证器 AAGUID',
  `transports` varchar(255) DEFAULT NULL COMMENT '支持的 transports，逗号分隔',
  `attachment` varchar(32) DEFAULT NULL COMMENT '认证器附件类型',
  `nickname` varchar(100) DEFAULT NULL COMMENT '凭证备注名',
  `last_used_time` datetime DEFAULT NULL COMMENT '最后使用时间',
  `is_delete` tinyint DEFAULT '0' COMMENT '是否删除(0:未删除,1:已删除)',
  `create_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
  `update_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '更新时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_upc_credential_id` (`credential_id`),
  KEY `idx_upc_user_id` (`user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='用户 Passkey 凭证表';

INSERT INTO `sys_notification_config` (`channel`, `name`, `config`, `enabled`, `sort`)
VALUES ('bark', 'Bark', '{"serverUrl":"https://api.day.app","deviceKey":""}', 0, 10),
       ('feishu', '飞书', '{"webhookUrl":"","secret":""}', 0, 20),
       ('telegram', 'Telegram', '{"botToken":"","chatId":"","proxy":{"enabled":false,"host":"","port":null}}', 0, 30),
       ('gotify', 'Gotify', '{"serverUrl":"","appToken":"","priority":5}', 0, 40);

CREATE TABLE `flyway_schema_history` (
  `installed_rank` int NOT NULL,
  `version` varchar(50) DEFAULT NULL,
  `description` varchar(200) NOT NULL,
  `type` varchar(20) NOT NULL,
  `script` varchar(1000) NOT NULL,
  `checksum` int DEFAULT NULL,
  `installed_by` varchar(100) NOT NULL,
  `installed_on` timestamp NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `execution_time` int NOT NULL,
  `success` tinyint(1) NOT NULL,
  PRIMARY KEY (`installed_rank`),
  KEY `flyway_schema_history_s_idx` (`success`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

INSERT INTO `flyway_schema_history`
  (`installed_rank`, `version`, `description`, `type`, `script`, `checksum`, `installed_by`, `execution_time`, `success`)
VALUES
  (1, '1', 'initial setup', 'SQL', 'V1__initial_setup.sql', 100001, 'printer_hub', 10, 1),
  (2, '2', 'init sys config', 'SQL', 'V2__init_sys_config.sql', 100002, 'printer_hub', 10, 1),
  (3, '3', 'add spool location', 'SQL', 'V3__add_spool_location.sql', 100003, 'printer_hub', 10, 1),
  (4, '4', 'add cost columns to order info', 'SQL', 'V4__add_cost_columns_to_order_info.sql', 100004, 'printer_hub', 10, 1),
  (5, '5', 'add sort to printer', 'SQL', 'V5__add_sort_to_printer.sql', 100005, 'printer_hub', 10, 1),
  (6, '6', 'add task id to spool used records', 'SQL', 'V6__add_task_id_to_spool_used_records.sql', 100006, 'printer_hub', 10, 1),
  (7, '7', 'add ams ref to spool used records', 'SQL', 'V7__add_ams_ref_to_spool_used_records.sql', 100007, 'printer_hub', 10, 1),
  (8, '8', 'add notification config', 'SQL', 'V8__add_notification_config.sql', 100008, 'printer_hub', 10, 1),
  (9, '9', 'delete soft deleted spool records', 'SQL', 'V9__delete_soft_deleted_spool_records.sql', 100009, 'printer_hub', 10, 1),
  (10, '10', 'delete ams and slot deleted', 'SQL', 'V10__delete_ams_and_slot_deleted.sql', 100010, 'printer_hub', 10, 1),
  (11, '11', 'init remote config urls', 'SQL', 'V11__init_remote_config_urls.sql', 100011, 'printer_hub', 10, 1),
  (12, '12', 'add vip expire time', 'SQL', 'V12__add_vip_expire_time.sql', 100012, 'printer_hub', 10, 1),
  (13, '13', 'add activation code', 'SQL', 'V13__add_activation_code.sql', 100013, 'printer_hub', 10, 1),
  (14, '14', 'add images models to order', 'SQL', 'V14__add_images_models_to_order.sql', 100014, 'printer_hub', 10, 1),
  (15, '15', 'add location to printer', 'SQL', 'V15__add_location_to_printer.sql', 100015, 'printer_hub', 10, 1),
  (16, '16', 'set default status for order info', 'SQL', 'V16__set_default_status_for_order_info.sql', 100016, 'printer_hub', 10, 1),
  (17, '17', 'add last login time', 'SQL', 'V17__add_last_login_time.sql', 100017, 'printer_hub', 10, 1),
  (18, '18', 'add user ban fields', 'SQL', 'V18__add_user_ban_fields.sql', 100018, 'printer_hub', 10, 1),
  (19, '19', 'add user config', 'SQL', 'V19__add_user_config.sql', 100019, 'printer_hub', 10, 1),
  (20, '20', 'add cost to spool used records', 'SQL', 'V20__add_cost_to_spool_used_records.sql', 100020, 'printer_hub', 10, 1),
  (21, '21', 'add electricity and depreciation cost to spool used records', 'SQL', 'V21__add_electricity_and_depreciation_cost_to_spool_used_records.sql', 100021, 'printer_hub', 10, 1),
  (22, '22', 'add tracking number to order', 'SQL', 'V22__add_tracking_number_to_order.sql', 100022, 'printer_hub', 10, 1),
  (23, '23', 'add power entity id to printer', 'SQL', 'V23__add_power_entity_id_to_printer.sql', 100023, 'printer_hub', 10, 1),
  (24, '24', 'add temperature humidity entity id to ams', 'SQL', 'V24__add_temperature_humidity_entity_id_to_ams.sql', 100024, 'printer_hub', 10, 1),
  (25, '25', 'add user passkey credential', 'SQL', 'V25__add_user_passkey_credential.sql', 100025, 'printer_hub', 10, 1),
  (26, '26', 'add user api key', 'SQL', 'V26__add_user_api_key.sql', 100026, 'printer_hub', 10, 1),
  (27, '27', 'add chamber temp entity id to printer', 'SQL', 'V27__add_chamber_temp_entity_id_to_printer.sql', 100027, 'printer_hub', 10, 1),
  (28, '28', 'add device id to spool used records', 'SQL', 'V28__add_device_id_to_spool_used_records.sql', 100028, 'printer_hub', 10, 1),
  (29, '29', 'drop ams logic delete columns', 'SQL', 'V29__drop_ams_logic_delete_columns.sql', 100029, 'printer_hub', 10, 1),
  (30, '30', 'add custom camera rtsp url to printer', 'SQL', 'V30__add_custom_camera_rtsp_url_to_printer.sql', 100030, 'printer_hub', 10, 1),
  (31, '31', 'add bambu region to user', 'SQL', 'V31__add_bambu_region_to_user.sql', 100031, 'printer_hub', 10, 1),
  (32, '32', 'add quantity to order info', 'SQL', 'V32__add_quantity_to_order_info.sql', 100032, 'printer_hub', 10, 1),
  (33, '33', 'remove license data', 'SQL', 'V33__remove_license_data.sql', 100033, 'printer_hub', 10, 1),
  (34, '34', 'remove vip', 'SQL', 'V34__remove_vip.sql', 100034, 'printer_hub', 10, 1);
