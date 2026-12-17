-- 旧登记只记录领取次数，无法推断是否删除成功，全部按尚未确认处理。
ALTER TABLE sys_file_upload_intent
  ADD COLUMN first_deleted_at datetime DEFAULT NULL COMMENT '首次确认对象删除成功的时间' AFTER attempts;
