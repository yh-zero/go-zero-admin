-- 已过期和已下线通知分别按时间和主键顺序领取，避免扫描仍在展示的通知。
ALTER TABLE sys_notification
  ADD INDEX idx_notification_expire (status, deleted_at, expire_at, id),
  ADD INDEX idx_notification_offline (status, deleted_at, updated_at, id);
