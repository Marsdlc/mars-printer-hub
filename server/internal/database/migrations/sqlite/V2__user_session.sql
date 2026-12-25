-- 登录会话。只保存令牌的 SHA-256，数据库泄露时不能直接用来登录。
CREATE TABLE user_session
(
    token_hash CHAR(64) NOT NULL PRIMARY KEY,
    user_id INTEGER NOT NULL,
    create_time DATETIME NOT NULL,
    expire_time DATETIME NOT NULL
);
CREATE INDEX idx_user_session_user_id ON user_session (user_id);
CREATE INDEX idx_user_session_expire_time ON user_session (expire_time);
