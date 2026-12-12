-- VIP 功能已移除，删除 VIP 过期时间字段和激活码表
ALTER TABLE user DROP COLUMN vip_expire_time;

DROP TABLE IF EXISTS vip_activation_code;
