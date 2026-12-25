-- 打印机的最新状态。程序运行时状态在内存中，进度、打印状态或槽位变化时写到这里，重启后接着判断变化。
CREATE TABLE printer_status
(
    device_id VARCHAR(100) NOT NULL PRIMARY KEY,
    status TEXT NOT NULL,
    update_time DATETIME NOT NULL
);
