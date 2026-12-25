-- 本次打印对应的任务编号、开始时的槽位绑定等，内容是 JSON。用来在打印结束后找到正确的任务和耗材。
ALTER TABLE print_task ADD COLUMN info MEDIUMTEXT NULL;
