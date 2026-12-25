-- 登录会话。只保存令牌的 SHA-256，数据库泄露时不能直接用来登录。
CREATE TABLE `user_session` (
  `token_hash` char(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  `user_id` bigint NOT NULL,
  `create_time` datetime NOT NULL,
  `expire_time` datetime NOT NULL,
  PRIMARY KEY (`token_hash`),
  KEY `idx_user_session_user_id` (`user_id`),
  KEY `idx_user_session_expire_time` (`expire_time`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='登录会话';
