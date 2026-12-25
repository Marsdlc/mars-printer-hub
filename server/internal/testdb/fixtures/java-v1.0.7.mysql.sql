
/*!40101 SET @OLD_CHARACTER_SET_CLIENT=@@CHARACTER_SET_CLIENT */;
/*!40101 SET @OLD_CHARACTER_SET_RESULTS=@@CHARACTER_SET_RESULTS */;
/*!40101 SET @OLD_COLLATION_CONNECTION=@@COLLATION_CONNECTION */;
/*!50503 SET NAMES utf8mb4 */;
/*!40103 SET @OLD_TIME_ZONE=@@TIME_ZONE */;
/*!40103 SET TIME_ZONE='+00:00' */;
/*!40014 SET @OLD_UNIQUE_CHECKS=@@UNIQUE_CHECKS, UNIQUE_CHECKS=0 */;
/*!40014 SET @OLD_FOREIGN_KEY_CHECKS=@@FOREIGN_KEY_CHECKS, FOREIGN_KEY_CHECKS=0 */;
/*!40101 SET @OLD_SQL_MODE=@@SQL_MODE, SQL_MODE='NO_AUTO_VALUE_ON_ZERO' */;
/*!40111 SET @OLD_SQL_NOTES=@@SQL_NOTES, SQL_NOTES=0 */;
DROP TABLE IF EXISTS `ams`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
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
/*!40101 SET character_set_client = @saved_cs_client */;

/*!40000 ALTER TABLE `ams` DISABLE KEYS */;
/*!40000 ALTER TABLE `ams` ENABLE KEYS */;
DROP TABLE IF EXISTS `ams_slots`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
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
/*!40101 SET character_set_client = @saved_cs_client */;

/*!40000 ALTER TABLE `ams_slots` DISABLE KEYS */;
/*!40000 ALTER TABLE `ams_slots` ENABLE KEYS */;
DROP TABLE IF EXISTS `mph_schema_history`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `mph_schema_history` (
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
  KEY `mph_schema_history_s_idx` (`success`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
/*!40101 SET character_set_client = @saved_cs_client */;

/*!40000 ALTER TABLE `mph_schema_history` DISABLE KEYS */;
INSERT INTO `mph_schema_history` VALUES (1,'1','init','SQL','V1__init.sql',2052623879,'root','2026-12-25 07:09:42',601,1);
/*!40000 ALTER TABLE `mph_schema_history` ENABLE KEYS */;
DROP TABLE IF EXISTS `order_info`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `order_info` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `user_id` bigint NOT NULL COMMENT '所属用户ID',
  `order_name` varchar(255) COLLATE utf8mb4_general_ci DEFAULT NULL COMMENT '订单名称',
  `customer_name` varchar(255) COLLATE utf8mb4_general_ci DEFAULT NULL COMMENT '客户名称',
  `customer_source` varchar(255) COLLATE utf8mb4_general_ci DEFAULT NULL COMMENT '客户来源',
  `status` tinyint DEFAULT '1' COMMENT '订单状态 1-进行中 2-已完成 3-已取消 4-库存中',
  `start_time` datetime DEFAULT NULL COMMENT '订单开始时间',
  `end_time` datetime DEFAULT NULL COMMENT '订单结束时间',
  `material_cost` decimal(10,2) DEFAULT '0.00' COMMENT '耗材成本',
  `electricity_cost` decimal(10,2) DEFAULT '0.00' COMMENT '电力成本',
  `logistics_cost` decimal(10,2) DEFAULT '0.00' COMMENT '物流成本',
  `design_cost` decimal(10,2) DEFAULT '0.00' COMMENT '设计成本',
  `labor_cost` decimal(10,2) DEFAULT '0.00' COMMENT '人工成本',
  `other_cost` decimal(10,2) DEFAULT '0.00' COMMENT '其他成本',
  `total_income` decimal(10,2) DEFAULT '0.00' COMMENT '收入',
  `quantity` int NOT NULL DEFAULT '0' COMMENT '数量',
  `remark` text COLLATE utf8mb4_general_ci COMMENT '备注',
  `is_delete` tinyint(1) DEFAULT '0' COMMENT '是否删除(0:未删除,1:已删除)',
  `create_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
  `update_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '更新时间',
  `images` json DEFAULT NULL COMMENT '订单相关图片URL列表',
  `models` json DEFAULT NULL COMMENT '订单关联模型URL列表',
  PRIMARY KEY (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_general_ci COMMENT='订单信息表';
/*!40101 SET character_set_client = @saved_cs_client */;

/*!40000 ALTER TABLE `order_info` DISABLE KEYS */;
/*!40000 ALTER TABLE `order_info` ENABLE KEYS */;
DROP TABLE IF EXISTS `printers`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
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
/*!40101 SET character_set_client = @saved_cs_client */;

/*!40000 ALTER TABLE `printers` DISABLE KEYS */;
/*!40000 ALTER TABLE `printers` ENABLE KEYS */;
DROP TABLE IF EXISTS `spool_used_records`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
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
/*!40101 SET character_set_client = @saved_cs_client */;

/*!40000 ALTER TABLE `spool_used_records` DISABLE KEYS */;
/*!40000 ALTER TABLE `spool_used_records` ENABLE KEYS */;
DROP TABLE IF EXISTS `spool_used_snapshots`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `spool_used_snapshots` (
  `id` bigint NOT NULL AUTO_INCREMENT COMMENT '主键ID',
  `record_id` bigint NOT NULL COMMENT '关联打印记录ID',
  `percent` tinyint NOT NULL COMMENT '进度百分比',
  `image_url` varchar(500) NOT NULL COMMENT '快照图片URL',
  `create_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_record_percent` (`record_id`,`percent`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci ROW_FORMAT=DYNAMIC COMMENT='耗材使用快照';
/*!40101 SET character_set_client = @saved_cs_client */;

/*!40000 ALTER TABLE `spool_used_snapshots` DISABLE KEYS */;
/*!40000 ALTER TABLE `spool_used_snapshots` ENABLE KEYS */;
DROP TABLE IF EXISTS `spools`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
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
/*!40101 SET character_set_client = @saved_cs_client */;

/*!40000 ALTER TABLE `spools` DISABLE KEYS */;
/*!40000 ALTER TABLE `spools` ENABLE KEYS */;
DROP TABLE IF EXISTS `sys_app_config`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `sys_app_config` (
  `config_key` varchar(64) NOT NULL,
  `config_value` varchar(1024) DEFAULT NULL,
  PRIMARY KEY (`config_key`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
/*!40101 SET character_set_client = @saved_cs_client */;

/*!40000 ALTER TABLE `sys_app_config` DISABLE KEYS */;
INSERT INTO `sys_app_config` VALUES ('device_settings','{\"AUTO_SNAPSHOT\":true,\"AUTO_REPLENISH_SPLIT_DEDUCTION\":false,\"AMS_SLOT_AUTO_UNBIND\":false,\"P1S_AUTO_OFF_LIGHT\":false,\"MQTT_AUTO_RECONNECT\":true}'),('home_assistant_api_key','v1:/8cr72AlUSRuqQCYXlGypryGVyXSt3J8dc9Vycp6e9pS4uMP+BVs8+PTEmgoag=='),('home_assistant_base_url','http://ha.example.com:8123'),('home_assistant_scale_entity_id','sensor.scale'),('notification_template_settings','{\"PRINT_PAUSED\":true,\"PRINT_FINISHED\":true,\"AMS_SLOT_UNBIND\":true,\"AMS_SLOT_EMPTY\":true,\"AMS_HUMIDITY_HIGH\":true,\"FILAMENT_NOT_BOUND\":true,\"FILAMENT_NOT_FOUND\":true,\"FILAMENT_TYPE_MISMATCH\":true,\"FILAMENT_WEIGHT_INSUFFICIENT\":true,\"MQTT_RECONNECT\":true}'),('open_registration','true'),('remote_config_urls','{\"colorUrl\":\"/color.json\",\"filamentsUrl\":\"/filaments.json\",\"spoolUrl\":\"/spoolConfig.json\"}');
/*!40000 ALTER TABLE `sys_app_config` ENABLE KEYS */;
DROP TABLE IF EXISTS `sys_notification_config`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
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
) ENGINE=InnoDB AUTO_INCREMENT=5 DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='通知配置表';
/*!40101 SET character_set_client = @saved_cs_client */;

/*!40000 ALTER TABLE `sys_notification_config` DISABLE KEYS */;
INSERT INTO `sys_notification_config` VALUES (1,'bark','Bark','{\"serverUrl\":\"https://api.day.app\",\"deviceKey\":\"\"}',0,10,'2026-12-25 15:09:42','2026-12-25 15:09:42'),(2,'feishu','飞书','{\"webhookUrl\":\"\",\"secret\":\"\"}',0,20,'2026-12-25 15:09:42','2026-12-25 15:09:42'),(3,'telegram','Telegram','{\"botToken\":\"\",\"chatId\":\"\",\"proxy\":{\"enabled\":false,\"host\":\"\",\"port\":null}}',0,30,'2026-12-25 15:09:42','2026-12-25 15:09:42'),(4,'gotify','Gotify','{\"serverUrl\":\"\",\"appToken\":\"\",\"priority\":5}',0,40,'2026-12-25 15:09:42','2026-12-25 15:09:42');
/*!40000 ALTER TABLE `sys_notification_config` ENABLE KEYS */;
DROP TABLE IF EXISTS `user`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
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
) ENGINE=InnoDB AUTO_INCREMENT=3 DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='用户表';
/*!40101 SET character_set_client = @saved_cs_client */;

/*!40000 ALTER TABLE `user` DISABLE KEYS */;
INSERT INTO `user` VALUES (1,'Admin','$2a$10$286Zf0zHHuXD8Qf7jcaM2.BaogOFQLxUOoHVc5RpmnFUnWpgCucB.',NULL,NULL,NULL,NULL,'admin',NULL,NULL,NULL,NULL,'Other',0,'2026-12-25 15:09:54','2026-12-25 15:10:10','2026-12-25 15:10:10',0,NULL,NULL),(2,'user1','$2a$10$k8UfBtqKn2L0qL0d6a5PH.O/5h92aBZbg56ek6lTkK2aeyJFX.tuO','用户一',NULL,NULL,NULL,'user',NULL,NULL,NULL,NULL,'Other',0,'2026-12-25 15:09:54','2026-12-25 15:09:54','2026-12-25 15:09:55',0,NULL,NULL);
/*!40000 ALTER TABLE `user` ENABLE KEYS */;
DROP TABLE IF EXISTS `user_api_key`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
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
/*!40101 SET character_set_client = @saved_cs_client */;

/*!40000 ALTER TABLE `user_api_key` DISABLE KEYS */;
/*!40000 ALTER TABLE `user_api_key` ENABLE KEYS */;
DROP TABLE IF EXISTS `user_config`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
CREATE TABLE `user_config` (
  `id` bigint NOT NULL AUTO_INCREMENT COMMENT '主键ID',
  `user_id` bigint NOT NULL COMMENT '用户ID',
  `config_json` json NOT NULL COMMENT '用户配置JSON',
  `create_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
  `update_time` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT '更新时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_user_id` (`user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='用户配置表';
/*!40101 SET character_set_client = @saved_cs_client */;

/*!40000 ALTER TABLE `user_config` DISABLE KEYS */;
/*!40000 ALTER TABLE `user_config` ENABLE KEYS */;
DROP TABLE IF EXISTS `user_passkey_credential`;
/*!40101 SET @saved_cs_client     = @@character_set_client */;
/*!50503 SET character_set_client = utf8mb4 */;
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
/*!40101 SET character_set_client = @saved_cs_client */;

/*!40000 ALTER TABLE `user_passkey_credential` DISABLE KEYS */;
/*!40000 ALTER TABLE `user_passkey_credential` ENABLE KEYS */;
/*!40103 SET TIME_ZONE=@OLD_TIME_ZONE */;

/*!40101 SET SQL_MODE=@OLD_SQL_MODE */;
/*!40014 SET FOREIGN_KEY_CHECKS=@OLD_FOREIGN_KEY_CHECKS */;
/*!40014 SET UNIQUE_CHECKS=@OLD_UNIQUE_CHECKS */;
/*!40101 SET CHARACTER_SET_CLIENT=@OLD_CHARACTER_SET_CLIENT */;
/*!40101 SET CHARACTER_SET_RESULTS=@OLD_CHARACTER_SET_RESULTS */;
/*!40101 SET COLLATION_CONNECTION=@OLD_COLLATION_CONNECTION */;
/*!40111 SET SQL_NOTES=@OLD_SQL_NOTES */;

