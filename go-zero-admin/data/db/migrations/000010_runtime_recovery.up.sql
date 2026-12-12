-- 保留存量租户和对象。历史实例使用 MySQL UUID，重建实例由服务生成 UUID v4。
ALTER TABLE tenant_registry ADD COLUMN instance_id char(36) NOT NULL DEFAULT '' COMMENT '租户实例标识，重建时更换' AFTER id;
-- 显式保留更新时间，避免 ON UPDATE 改写历史记录和创建超时的判定依据。
UPDATE tenant_registry SET instance_id = UUID(), updated_at = updated_at WHERE instance_id = '';
ALTER TABLE sys_export_task
  ADD COLUMN claim_token char(36) NOT NULL DEFAULT '' COMMENT '本次领取标识' AFTER status,
  ADD KEY idx_export_stale (status,started_at);
ALTER TABLE ai_task ADD KEY idx_task_stale (status,updated_at,id);
ALTER TABLE ai_kb_ingest_job ADD KEY idx_job_kb_doc (kb_id,doc_id);

CREATE TABLE `sys_file_upload_intent` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `bucket` varchar(64) NOT NULL,
  `object_key` varchar(512) NOT NULL,
  `visibility` varchar(16) NOT NULL,
  `next_attempt_at` datetime NOT NULL,
  `attempts` int unsigned NOT NULL DEFAULT 0,
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_upload_object` (`bucket`,`object_key`),
  KEY `idx_upload_due` (`next_attempt_at`,`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='上传确认与对象清理';
