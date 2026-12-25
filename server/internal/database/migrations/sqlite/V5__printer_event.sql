-- 等待处理的打印机事件，与 printer_status 在同一事务写入，处理完删除。重启后接着处理，不会漏扣耗材。
CREATE TABLE printer_event
(
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    device_id VARCHAR(100) NOT NULL,
    kind VARCHAR(20) NOT NULL,
    data TEXT NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 0,
    next_time DATETIME, -- 失败后的重试时间，为空表示还没有处理过
    create_time DATETIME NOT NULL
);

CREATE INDEX idx_printer_event_device ON printer_event (device_id, id);

-- 每台打印机本次打印的封面、用过的槽位和截图，列表内容是 JSON
CREATE TABLE print_task
(
    device_id VARCHAR(100) NOT NULL PRIMARY KEY,
    cover_url VARCHAR(500),
    used_slots TEXT NOT NULL,
    snapshots TEXT NOT NULL,
    start_time DATETIME,
    update_time DATETIME NOT NULL
);
