-- 订单报价草稿，内容是 JSON，超过 14 天的不再显示
CREATE TABLE order_draft
(
    id INTEGER NOT NULL PRIMARY KEY,
    user_id INTEGER NOT NULL,
    content TEXT NOT NULL,
    create_time DATETIME NOT NULL
);

CREATE INDEX idx_order_draft_user ON order_draft (user_id, create_time);
