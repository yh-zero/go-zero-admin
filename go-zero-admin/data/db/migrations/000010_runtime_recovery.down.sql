-- 仅供隔离开发库回退。新实例的环境和桶绑定 UUID v4，回退后会丢失归属。
-- 在首个持久 DDL 前拦截，避免丢弃尚未完成的上传、领取凭据或租户标识。
CREATE TEMPORARY TABLE runtime_recovery_guard (id int PRIMARY KEY);
INSERT INTO runtime_recovery_guard VALUES (1);
INSERT INTO runtime_recovery_guard SELECT 1 FROM sys_file_upload_intent LIMIT 1;
INSERT INTO runtime_recovery_guard SELECT 1 FROM sys_export_task WHERE status='running' LIMIT 1;
INSERT INTO runtime_recovery_guard SELECT 1 FROM tenant_registry WHERE deleted_at IS NULL AND SUBSTRING(instance_id,15,1) <> '1' LIMIT 1;
DROP TEMPORARY TABLE runtime_recovery_guard;
DROP TABLE sys_file_upload_intent;
ALTER TABLE ai_kb_ingest_job DROP KEY idx_job_kb_doc;
ALTER TABLE ai_task DROP KEY idx_task_stale;
ALTER TABLE sys_export_task DROP KEY idx_export_stale, DROP COLUMN claim_token;
ALTER TABLE tenant_registry DROP COLUMN instance_id;
