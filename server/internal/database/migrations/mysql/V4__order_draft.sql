-- 订单报价草稿，内容是 JSON，超过 14 天的不再显示
CREATE TABLE order_draft
(
    id BIGINT NOT NULL PRIMARY KEY,
    user_id BIGINT NOT NULL,
    content MEDIUMTEXT NOT NULL,
    create_time DATETIME(3) NOT NULL,
    INDEX idx_order_draft_user (user_id, create_time)
) DEFAULT CHARSET = utf8mb4;
