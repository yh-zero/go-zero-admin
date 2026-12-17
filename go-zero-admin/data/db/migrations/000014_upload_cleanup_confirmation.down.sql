-- 保留上传登记和领取次数，回退后旧版不再区分首次删除与复查。
ALTER TABLE sys_file_upload_intent DROP COLUMN first_deleted_at;
