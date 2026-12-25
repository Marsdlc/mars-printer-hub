-- 等待处理的打印机事件，与 printer_status 在同一事务写入，处理完删除。重启后接着处理，不会漏扣耗材。
CREATE TABLE printer_event
(
    id BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
    device_id VARCHAR(100) NOT NULL,
    kind VARCHAR(20) NOT NULL,
    data MEDIUMTEXT NOT NULL,
    attempts INT NOT NULL DEFAULT 0,
    next_time DATETIME(3) NULL COMMENT '失败后的重试时间，为空表示还没有处理过',
    create_time DATETIME(3) NOT NULL,
    INDEX idx_printer_event_device (device_id, id)
) DEFAULT CHARSET = utf8mb4;

-- 每台打印机本次打印的封面、用过的槽位和截图，列表内容是 JSON
CREATE TABLE print_task
(
    device_id VARCHAR(100) NOT NULL PRIMARY KEY,
    cover_url VARCHAR(500) NULL,
    used_slots MEDIUMTEXT NOT NULL,
    snapshots MEDIUMTEXT NOT NULL,
    start_time DATETIME(3) NULL,
    update_time DATETIME(3) NOT NULL
) DEFAULT CHARSET = utf8mb4;
