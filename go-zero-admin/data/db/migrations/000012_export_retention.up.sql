-- 按完成时间定位过期任务，同一秒内按主键稳定分批。
ALTER TABLE sys_export_task ADD INDEX idx_export_completed (completed_at, id);
