-- 最近一次打印的编号和进度等，内容是 JSON。状态被清除或过期后，仍能发现期间结束或换过的任务。
ALTER TABLE printer_status ADD COLUMN print MEDIUMTEXT NULL;
