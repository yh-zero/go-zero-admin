-- v1.0.1 开发库回退到数据库版本 2。暂停业务写入后执行，生产恢复使用升级前备份。
-- 临时表主键冲突会在任何持久变更前终止，防止删除版本 2 无法保存的记录或字段。
CREATE TEMPORARY TABLE rollback_guard (id int PRIMARY KEY);
INSERT INTO rollback_guard VALUES (1);
INSERT INTO rollback_guard SELECT 1 FROM sys_notification LIMIT 1;
INSERT INTO rollback_guard SELECT 1 FROM sys_notification_read LIMIT 1;
INSERT INTO rollback_guard SELECT 1 FROM sys_export_task LIMIT 1;
INSERT INTO rollback_guard SELECT 1 FROM sys_file_upload_intent LIMIT 1;
INSERT INTO rollback_guard SELECT 1 FROM ai_connection LIMIT 1;
INSERT INTO rollback_guard SELECT 1 FROM ai_app LIMIT 1;
INSERT INTO rollback_guard SELECT 1 FROM ai_app_role LIMIT 1;
INSERT INTO rollback_guard SELECT 1 FROM ai_thread LIMIT 1;
INSERT INTO rollback_guard SELECT 1 FROM ai_call LIMIT 1;
INSERT INTO rollback_guard SELECT 1 FROM sys_user
  WHERE failed_login_count<>0 OR locked_until IS NOT NULL LIMIT 1;
INSERT INTO rollback_guard SELECT 1 FROM sys_audit_log WHERE dept_id IS NOT NULL LIMIT 1;
INSERT INTO rollback_guard SELECT 1 FROM sys_role
  WHERE CAST(read_data_scope AS BINARY)<>'INHERIT'
     OR CAST(write_data_scope AS BINARY)<>'INHERIT'
     OR CAST(export_data_scope AS BINARY)<>'INHERIT' LIMIT 1;
-- 只允许移除升级时为历史租户补的 UUID v1，软删除的租户也需要核对。
INSERT INTO rollback_guard SELECT 1 FROM tenant_registry
  WHERE NOT IS_UUID(instance_id) OR SUBSTRING(instance_id,15,1)<>'1' LIMIT 1;
DROP TEMPORARY TABLE rollback_guard;

-- 从新库回退时补齐版本 2 的 AI 表。旧库升级时保留的原表和业务数据不变。
CREATE TABLE IF NOT EXISTS `ai_conversation` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `user_id` bigint unsigned NOT NULL COMMENT '所属用户',
  `title` varchar(128) NOT NULL DEFAULT '' COMMENT '会话标题',
  `pinned` tinyint NOT NULL DEFAULT '0' COMMENT '本人置顶',
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  `deleted_at` datetime DEFAULT NULL COMMENT '软删除',
  PRIMARY KEY (`id`),
  KEY `idx_user` (`user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='AI 会话';

CREATE TABLE IF NOT EXISTS `ai_message` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `conversation_id` bigint unsigned NOT NULL COMMENT '会话ID',
  `role` varchar(16) NOT NULL COMMENT '角色：user/assistant/tool/system',
  `content` text NOT NULL COMMENT '消息内容',
  `tool_calls` json DEFAULT NULL COMMENT '调用元数据，兼容历史工具调用数组',
  `tokens` int unsigned NOT NULL DEFAULT '0' COMMENT '消耗 token 数',
  `status` varchar(16) NOT NULL DEFAULT 'succeeded' COMMENT '调用状态：running/succeeded/failed',
  `call_id` varchar(64) CHARACTER SET ascii COLLATE ascii_bin DEFAULT NULL COMMENT '用户命名空间内的幂等调用标识，历史消息为空',
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_call_role` (`call_id`,`role`),
  KEY `idx_conversation` (`conversation_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='AI 消息';

CREATE TABLE IF NOT EXISTS `ai_task` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `workflow_id` bigint unsigned DEFAULT NULL COMMENT '工作流ID（对话触发的任务为空）',
  `conversation_id` bigint unsigned DEFAULT NULL COMMENT '会话ID',
  `status` varchar(24) NOT NULL DEFAULT 'pending' COMMENT '状态：pending/running/pending_approval/succeeded/failed/rejected/cancelled',
  `input` text COMMENT '输入（JSON）',
  `result` text COMMENT '执行结果',
  `error` varchar(512) NOT NULL DEFAULT '' COMMENT '错误信息',
  `approved_by` bigint unsigned DEFAULT NULL COMMENT '审批人ID',
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `completed_at` datetime DEFAULT NULL COMMENT '完成时间',
  `created_by` bigint unsigned NOT NULL DEFAULT '0' COMMENT '任务所属用户，0表示历史归属待确认',
  `next_step` int unsigned NOT NULL DEFAULT '0' COMMENT '下一待执行步骤索引',
  `workflow_snapshot` json DEFAULT NULL COMMENT '执行时工作流定义快照',
  `request_id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin DEFAULT NULL COMMENT '用户内运行幂等ID',
  `request_signature` char(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '' COMMENT '临时运行规范化载荷摘要',
  `title` varchar(128) NOT NULL DEFAULT '' COMMENT '运行标题快照',
  `workflow_name` varchar(128) NOT NULL DEFAULT '' COMMENT '流程名快照，临时运行标识用途',
  `input_summary` varchar(256) NOT NULL DEFAULT '' COMMENT '问题或文本摘要',
  `step_records` json DEFAULT NULL COMMENT '已解析步骤输入及执行记录',
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_owner_request` (`created_by`,`request_id`),
  KEY `idx_workflow` (`workflow_id`),
  KEY `idx_status` (`status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='AI 任务';

CREATE TABLE IF NOT EXISTS `ai_kb_feedback` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `owner_id` bigint unsigned NOT NULL COMMENT '所属用户',
  `kb_id` bigint unsigned NOT NULL COMMENT '知识库ID',
  `task_id` bigint unsigned NOT NULL COMMENT '任务ID',
  `step_index` int unsigned NOT NULL COMMENT '从0开始的步骤',
  `feedback` varchar(32) NOT NULL COMMENT 'helpful/incorrect_answer/missing_knowledge/irrelevant_source',
  `note` varchar(1000) NOT NULL DEFAULT '' COMMENT '评价说明，最多1000字节',
  `status` varchar(16) NOT NULL DEFAULT 'pending' COMMENT 'pending/accepted/dismissed',
  `revision` bigint unsigned NOT NULL DEFAULT '1' COMMENT '评价与复核的并发版本',
  `question` text NOT NULL COMMENT '实际分析问题快照',
  `answer` text NOT NULL COMMENT '实际分析答案快照',
  `snapshot` json NOT NULL COMMENT '实际步骤输入输出和反馈采集时的来源指纹',
  `review` json DEFAULT NULL COMMENT '人工预期答案、事实检查项、原文摘录及说明',
  `reviewed_at` datetime DEFAULT NULL,
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_owner_task_step` (`owner_id`,`task_id`,`step_index`),
  KEY `idx_owner_kb_status` (`owner_id`,`kb_id`,`status`,`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='知识库分析反馈与复核';

CREATE TABLE IF NOT EXISTS `ai_kb_evaluation` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `owner_id` bigint unsigned NOT NULL COMMENT '所属用户',
  `kb_id` bigint unsigned NOT NULL COMMENT '知识库ID',
  `request_id` char(36) NOT NULL COMMENT '批次幂等UUID',
  `request_signature` char(64) NOT NULL COMMENT '原请求内容SHA256',
  `dataset_key` varchar(64) NOT NULL COMMENT '内置题集标识',
  `dataset_sha256` char(64) NOT NULL COMMENT '题集原字节SHA256',
  `group_key` varchar(64) NOT NULL COMMENT '题集知识库分组',
  `status` varchar(16) NOT NULL DEFAULT 'pending' COMMENT 'pending/running/succeeded/failed/cancelled/unknown',
  `case_count` int unsigned NOT NULL COMMENT '题目总数，最多30',
  `completed_count` int unsigned NOT NULL DEFAULT '0' COMMENT '成功分析数',
  `failed_count` int unsigned NOT NULL DEFAULT '0' COMMENT '执行失败或未知数',
  `stop_requested` tinyint NOT NULL DEFAULT '0' COMMENT '只停止未开始题目',
  `corpus_verified` tinyint NOT NULL DEFAULT '0' COMMENT '结束语料复核通过',
  `error` varchar(500) NOT NULL DEFAULT '' COMMENT '安全原因',
  `dataset_snapshot` longtext NOT NULL COMMENT '保留题集原始UTF8字节',
  `bindings` json NOT NULL COMMENT '实际文档指纹和库存',
  `run_context` json NOT NULL COMMENT '脱敏的实际构建和模型预算',
  `observations` json NOT NULL COMMENT '按题集顺序的逐题原始观测',
  `lease_token` char(36) NOT NULL DEFAULT '' COMMENT '独占执行标识',
  `lease_expires_at` datetime DEFAULT NULL COMMENT '过期后未知，不自动重放',
  `started_at` datetime DEFAULT NULL,
  `completed_at` datetime DEFAULT NULL,
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_owner_request` (`owner_id`,`request_id`),
  KEY `idx_owner_kb_status` (`owner_id`,`kb_id`,`status`,`id`),
  CONSTRAINT `chk_evaluation_snapshot_json` CHECK (JSON_VALID(`dataset_snapshot`))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='知识库质量验收批次';

CREATE TABLE IF NOT EXISTS `ai_workflow` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `name` varchar(128) NOT NULL COMMENT '工作流名称',
  `definition` json NOT NULL COMMENT 'JSON DSL：{"steps":[{"name","tool","input","approval"}]}',
  `interval_seconds` int unsigned NOT NULL DEFAULT '0' COMMENT '调度间隔秒数，0=仅手动触发',
  `enabled` tinyint NOT NULL DEFAULT '1' COMMENT '是否启用',
  `next_run_at` datetime DEFAULT NULL COMMENT '下次执行时间',
  `created_by` bigint unsigned NOT NULL COMMENT '创建者用户ID',
  `revision_seq` bigint unsigned NOT NULL DEFAULT '1' COMMENT '单调版本号，更新及恢复时递增',
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  `deleted_at` datetime DEFAULT NULL COMMENT '软删除',
  PRIMARY KEY (`id`),
  KEY `idx_next_run` (`enabled`,`next_run_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='AI 工作流';

CREATE TABLE IF NOT EXISTS `ai_workflow_revision` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '归档主键',
  `workflow_id` bigint unsigned NOT NULL COMMENT '所属工作流ID',
  `owner_id` bigint unsigned NOT NULL COMMENT '所属用户ID',
  `revision_seq` bigint unsigned NOT NULL COMMENT '归档的工作流版本号',
  `name` varchar(128) NOT NULL COMMENT '归档名称',
  `definition` json NOT NULL COMMENT '归档完整工作流DSL',
  `interval_seconds` int unsigned NOT NULL DEFAULT '0' COMMENT '归档调度间隔',
  `enabled` tinyint NOT NULL COMMENT '归档启用状态',
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '归档时间',
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_workflow_revision` (`workflow_id`,`revision_seq`),
  KEY `idx_owner_workflow` (`owner_id`,`workflow_id`,`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='AI 工作流历史版本';

CREATE TABLE IF NOT EXISTS `ai_kb` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `owner_id` bigint unsigned NOT NULL COMMENT '所属用户（仅本人可读写）',
  `name` varchar(128) NOT NULL COMMENT '知识库名称',
  `description` varchar(512) NOT NULL DEFAULT '' COMMENT '描述',
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  `deleted_at` datetime DEFAULT NULL COMMENT '软删除',
  PRIMARY KEY (`id`),
  KEY `idx_owner` (`owner_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='AI 知识库';

CREATE TABLE IF NOT EXISTS `ai_kb_doc` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键',
  `kb_id` bigint unsigned NOT NULL COMMENT '知识库ID',
  `title` varchar(128) NOT NULL COMMENT '文档标题',
  `content` mediumtext NOT NULL COMMENT '原文（一期内联文本，≤64KiB）',
  `status` varchar(16) NOT NULL DEFAULT 'pending' COMMENT '摄取状态：pending/ready/failed',
  `error` varchar(512) NOT NULL DEFAULT '' COMMENT '安全错误信息',
  `chunk_count` int unsigned NOT NULL DEFAULT '0' COMMENT '分块数',
  `embedding_model` varchar(128) NOT NULL DEFAULT '' COMMENT '使用的 embedding 模型版本',
  `version` bigint unsigned NOT NULL DEFAULT '1' COMMENT '正文修订号，替换加一',
  `ingest_stage` varchar(16) NOT NULL DEFAULT 'queued' COMMENT 'queued/embedding/indexing/ready/failed',
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  `deleted_at` datetime DEFAULT NULL COMMENT '软删除',
  PRIMARY KEY (`id`),
  KEY `idx_kb` (`kb_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='AI 知识库文档';

CREATE TABLE IF NOT EXISTS `ai_kb_ingest_batch` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `kb_id` bigint unsigned NOT NULL,
  `owner_id` bigint unsigned NOT NULL,
  `request_id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  `stopped` tinyint NOT NULL DEFAULT '0',
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_owner_kb_request` (`owner_id`,`kb_id`,`request_id`),
  KEY `idx_kb_id` (`kb_id`,`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='AI资料导入批次';

CREATE TABLE IF NOT EXISTS `ai_kb_ingest_job` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `batch_id` bigint unsigned NOT NULL,
  `kb_id` bigint unsigned NOT NULL,
  `doc_id` bigint unsigned NOT NULL,
  `owner_id` bigint unsigned NOT NULL,
  `doc_version` bigint unsigned NOT NULL,
  `request_id` varchar(36) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  `operation` varchar(16) NOT NULL,
  `request_hash` char(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
  `status` varchar(16) NOT NULL DEFAULT 'queued' COMMENT 'queued/running/succeeded/failed/cancelled/reused',
  `error` varchar(512) NOT NULL DEFAULT '',
  `chunk_ids` text NOT NULL,
  `old_chunk_ids` text NOT NULL,
  `lease_token` varchar(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL DEFAULT '',
  `lease_until` datetime DEFAULT NULL,
  `started_at` datetime DEFAULT NULL,
  `completed_at` datetime DEFAULT NULL,
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_owner_request` (`owner_id`,`request_id`),
  KEY `idx_status_id` (`status`,`id`),
  KEY `idx_batch_id` (`batch_id`,`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='AI资料后台摄取作业';

CREATE TABLE IF NOT EXISTS `ai_kb_chunk` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT COMMENT '主键（即 Qdrant point_id）',
  `doc_id` bigint unsigned NOT NULL COMMENT '文档ID',
  `kb_id` bigint unsigned NOT NULL COMMENT '知识库ID（冗余，检索过滤用）',
  `seq` int unsigned NOT NULL COMMENT '块序号',
  `content` text NOT NULL COMMENT '块正文',
  `token_count` int unsigned NOT NULL DEFAULT '0' COMMENT '估算 token 数',
  `status` varchar(16) NOT NULL DEFAULT 'pending' COMMENT '索引状态：pending/ready/failed',
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  KEY `idx_doc` (`doc_id`),
  KEY `idx_kb_status` (`kb_id`,`status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='AI 知识库分块';

CREATE TABLE IF NOT EXISTS `ai_usage_call` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `attempt_id` char(36) NOT NULL,
  `owner_id` bigint unsigned NOT NULL,
  `source` varchar(24) NOT NULL,
  `operation` varchar(16) NOT NULL,
  `request_id` varchar(64) NOT NULL DEFAULT '',
  `source_id` bigint unsigned NOT NULL DEFAULT '0',
  `step_index` bigint NOT NULL DEFAULT '-1',
  `batch_index` bigint unsigned NOT NULL DEFAULT '0',
  `input_items` bigint unsigned NOT NULL DEFAULT '0',
  `provider` varchar(32) NOT NULL,
  `model` varchar(128) NOT NULL,
  `quota_day` date NOT NULL,
  `quota_charged` tinyint unsigned NOT NULL DEFAULT '1',
  `dispatch_confirmed` tinyint unsigned NOT NULL DEFAULT '0',
  `status` varchar(16) NOT NULL DEFAULT 'reserved',
  `usage_state` varchar(16) NOT NULL DEFAULT 'unknown',
  `prompt_tokens` bigint DEFAULT NULL,
  `completion_tokens` bigint DEFAULT NULL,
  `total_tokens` bigint DEFAULT NULL,
  `http_status` bigint NOT NULL DEFAULT '0',
  `provider_request_id` varchar(128) NOT NULL DEFAULT '',
  `error_code` varchar(64) NOT NULL DEFAULT '',
  `started_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `dispatched_at` datetime(3) DEFAULT NULL,
  `completed_at` datetime(3) DEFAULT NULL,
  `lease_until` datetime(3) NOT NULL,
  `created_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
  `updated_at` datetime(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_attempt` (`attempt_id`),
  KEY `idx_owner_quota` (`owner_id`,`quota_day`,`quota_charged`),
  KEY `idx_status_lease` (`status`,`lease_until`,`id`),
  KEY `idx_owner_time` (`owner_id`,`created_at`,`id`),
  KEY `idx_time` (`created_at`,`id`),
  KEY `idx_source` (`source`,`source_id`,`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='供应商调用与已知用量，不含正文或凭据';

CREATE TABLE IF NOT EXISTS `ai_usage_policy` (
  `owner_id` bigint unsigned NOT NULL COMMENT '0为全局默认，其他为后台用户ID',
  `daily_request_limit` bigint unsigned DEFAULT NULL COMMENT '用户NULL继承全局，0无限',
  `daily_token_warning` bigint unsigned NOT NULL DEFAULT '0' COMMENT '0关闭，仅已知token提醒',
  `global_concurrent_limit` bigint unsigned NOT NULL DEFAULT '8' COMMENT '仅全局行生效',
  `version` bigint unsigned NOT NULL DEFAULT '1',
  `updated_by` bigint unsigned DEFAULT NULL,
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`owner_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='用户请求额度与全局容量策略';

START TRANSACTION;
INSERT INTO ai_usage_policy (owner_id,daily_request_limit,daily_token_warning,global_concurrent_limit)
VALUES (0,1000,0,8) ON DUPLICATE KEY UPDATE owner_id=owner_id;

-- 按精确的菜单与接口组合撤销新增映射，保留公共页面上的其他授权。
DELETE FROM sys_permission WHERE (menu_id,api_id) IN (
  (9001362,33),(9001361,38),(9001306,58),(9001304,66),(9001304,72),(9001303,76),(9001302,89),
  (9001340,145),(9001340,146),(9001340,147),
  (9001471,150),(9001471,151),(9001471,152),
  (9001473,153),(9001473,154),(9001473,155),(9001473,156),
  (9001500,95),(9001500,201),(9001500,202),(9001500,203),(9001500,204),
  (9001502,205),(9001502,206),(9001503,207),(9001503,208),(9001504,209),
  (9001505,210),(9001506,211),(9001508,212),
  (9001502,213),(9001503,214),(9001503,215),(9001504,216),(9001502,217)
);
DELETE m, r FROM sys_menu m LEFT JOIN sys_role_menu r ON r.menu_id=m.id AND r.role_id=1
WHERE m.id IN (
  9001340,9001470,9001471,9001473,9001500,9001501,9001502,9001503,9001504,9001505,9001506,9001507,9001508
);
DELETE FROM sys_api WHERE id BETWEEN 144 AND 156 OR id BETWEEN 201 AND 217;
UPDATE sys_menu SET title='AI 功能' WHERE id=9001400 AND CAST(title AS BINARY)='AI 应用';
UPDATE sys_menu SET title='AI 对话' WHERE id=9001401 AND CAST(title AS BINARY)='AI 工作台';
UPDATE sys_api SET title='POST /v1/sys/ai/messages/stream' WHERE id=95 AND CAST(title AS BINARY)='流式调用应用';

-- 恢复版本 2 的 AI 入口和权限诊断。该版本的 AI 接口没有 sys_permission 映射。
INSERT INTO `sys_menu` (`id`,`parent_id`,`title`,`name`,`type`,`path`,`component`,`perm_code`,`icon`,`sort`,`visible`,`status`) VALUES
(9001402,9001401,'新建会话','ai_conversation_create',3,'','','sys:ai:conversation:create','',0,0,1),
(9001403,9001401,'发送消息','ai_message_send',3,'','','sys:ai:message:send','',1,0,1),
(9001404,9001401,'删除会话','ai_conversation_delete',3,'','','sys:ai:conversation:delete','',2,0,1),
(9001405,9001401,'查看会话','ai_conversation_list',3,'','','sys:ai:conversation:list','',3,0,1),
(9001410,9001400,'常用流程','ai_workflow',2,'/ai/workflows','ai_workflow','','apartment',1,1,1),
(9001411,9001410,'查看工作流','ai_workflow_list',3,'','','sys:ai:workflow:list','',0,0,1),
(9001412,9001410,'新建工作流','ai_workflow_create',3,'','','sys:ai:workflow:create','',1,0,1),
(9001413,9001410,'编辑工作流','ai_workflow_edit',3,'','','sys:ai:workflow:edit','',2,0,1),
(9001414,9001410,'删除工作流','ai_workflow_delete',3,'','','sys:ai:workflow:delete','',3,0,1),
(9001415,9001410,'运行工作流','ai_workflow_run',3,'','','sys:ai:workflow:run','',4,0,1),
(9001420,9001400,'运行记录','ai_task',2,'/ai/tasks','ai_task','','audit',2,1,1),
(9001421,9001420,'查看任务','ai_task_list',3,'','','sys:ai:task:list','',0,0,1),
(9001422,9001420,'批准任务','ai_task_approve',3,'','','sys:ai:task:approve','',1,0,1),
(9001423,9001420,'拒绝任务','ai_task_reject',3,'','','sys:ai:task:reject','',2,0,1),
(9001424,9001420,'取消任务','ai_task_cancel',3,'','','sys:ai:task:cancel','',3,0,1),
(9001425,9001420,'评价分析','ai_task_feedback',3,'','','sys:ai:task:feedback','',4,0,1),
(9001430,9001400,'工具与能力','ai_tool',2,'/ai/tools','ai_tool','','api',3,1,1),
(9001431,9001430,'查看工具','ai_tool_list',3,'','','sys:ai:tool:list','',0,0,1),
(9001440,9001400,'知识库','ai_kb',2,'/ai/knowledge','ai_kb','','database',4,1,1),
(9001441,9001440,'查看知识库','ai_kb_list',3,'','','sys:ai:kb:list','',0,0,1),
(9001442,9001440,'新建知识库','ai_kb_create',3,'','','sys:ai:kb:create','',1,0,1),
(9001443,9001440,'编辑知识库','ai_kb_edit',3,'','','sys:ai:kb:edit','',2,0,1),
(9001444,9001440,'删除知识库','ai_kb_delete',3,'','','sys:ai:kb:delete','',3,0,1),
(9001445,9001440,'复核分析反馈','ai_kb_review',3,'','','sys:ai:kb:review','',4,0,1),
(9001446,9001440,'运行质量验收','ai_kb_evaluate',3,'','','sys:ai:kb:evaluate','',5,0,1),
(9001450,9001400,'用量与额度','ai_usage',2,'/ai/usage','ai_usage','','audit',5,1,1),
(9001451,9001450,'查看本人用量','ai_usage_read',3,'','','sys:ai:usage:read','',0,0,1),
(9001452,9001450,'查看全局用量','ai_usage_admin',3,'','','sys:ai:usage:admin','',1,0,1),
(9001453,9001450,'管理额度策略','ai_usage_manage',3,'','','sys:ai:usage:manage','',2,0,1),
(9001463,9001300,'权限诊断','permission_check',2,'/sys/permission-check','permission_check','','safety',29,1,1);

INSERT INTO `sys_role_menu` (`role_id`,`menu_id`) VALUES
(1,9001402),(1,9001403),(1,9001404),(1,9001405),(1,9001410),(1,9001411),(1,9001412),
(1,9001413),(1,9001414),(1,9001415),(1,9001420),(1,9001421),(1,9001422),(1,9001423),
(1,9001424),(1,9001425),(1,9001430),(1,9001431),(1,9001440),(1,9001441),(1,9001442),
(1,9001443),(1,9001444),(1,9001445),(1,9001446),(1,9001450),(1,9001451),(1,9001452),
(1,9001453),(1,9001463);

INSERT INTO `sys_api` (`id`,`group_name`,`method`,`path`,`title`) VALUES
(12,'sys/ai','GET','/v1/sys/ai/conversations','GET /v1/sys/ai/conversations'),
(13,'sys/ai','POST','/v1/sys/ai/conversations','POST /v1/sys/ai/conversations'),
(14,'sys/ai','DELETE','/v1/sys/ai/conversations/:id','DELETE /v1/sys/ai/conversations/:id'),
(15,'sys/ai','GET','/v1/sys/ai/conversations/:id','GET /v1/sys/ai/conversations/:id'),
(17,'sys/ai','GET','/v1/sys/ai/tasks','GET /v1/sys/ai/tasks'),
(18,'sys/ai','GET','/v1/sys/ai/tasks/:id','GET /v1/sys/ai/tasks/:id'),
(19,'sys/ai','POST','/v1/sys/ai/tasks/:id/approve','POST /v1/sys/ai/tasks/:id/approve'),
(20,'sys/ai','POST','/v1/sys/ai/tasks/:id/reject','POST /v1/sys/ai/tasks/:id/reject'),
(21,'sys/ai','GET','/v1/sys/ai/tools','GET /v1/sys/ai/tools'),
(22,'sys/ai','GET','/v1/sys/ai/workflows','GET /v1/sys/ai/workflows'),
(23,'sys/ai','POST','/v1/sys/ai/workflows','POST /v1/sys/ai/workflows'),
(24,'sys/ai','DELETE','/v1/sys/ai/workflows/:id','DELETE /v1/sys/ai/workflows/:id'),
(25,'sys/ai','GET','/v1/sys/ai/workflows/:id','GET /v1/sys/ai/workflows/:id'),
(26,'sys/ai','PUT','/v1/sys/ai/workflows/:id','PUT /v1/sys/ai/workflows/:id'),
(27,'sys/ai','POST','/v1/sys/ai/workflows/:id/run','POST /v1/sys/ai/workflows/:id/run'),
(96,'sys/ai','GET','/v1/sys/ai/kbs','GET /v1/sys/ai/kbs'),
(97,'sys/ai','POST','/v1/sys/ai/kbs','POST /v1/sys/ai/kbs'),
(98,'sys/ai','GET','/v1/sys/ai/kbs/:id','GET /v1/sys/ai/kbs/:id'),
(99,'sys/ai','PUT','/v1/sys/ai/kbs/:id','PUT /v1/sys/ai/kbs/:id'),
(100,'sys/ai','DELETE','/v1/sys/ai/kbs/:id','DELETE /v1/sys/ai/kbs/:id'),
(101,'sys/ai','GET','/v1/sys/ai/kbs/:id/docs','GET /v1/sys/ai/kbs/:id/docs'),
(102,'sys/ai','POST','/v1/sys/ai/kbs/:id/docs','POST /v1/sys/ai/kbs/:id/docs'),
(103,'sys/ai','DELETE','/v1/sys/ai/kbs/:id/docs/:doc_id','DELETE /v1/sys/ai/kbs/:id/docs/:doc_id'),
(104,'sys/ai','POST','/v1/sys/ai/kbs/:id/docs/:doc_id/retry','POST /v1/sys/ai/kbs/:id/docs/:doc_id/retry'),
(105,'sys/ai','POST','/v1/sys/ai/kbs/:id/search','POST /v1/sys/ai/kbs/:id/search'),
(106,'sys/ai','PUT','/v1/sys/ai/conversations/:id','PUT /v1/sys/ai/conversations/:id'),
(107,'sys/ai','PUT','/v1/sys/ai/conversations/:id/messages/:message_id/feedback','PUT /v1/sys/ai/conversations/:id/messages/:message_id/feedback'),
(108,'sys/ai','POST','/v1/sys/ai/tasks/:id/cancel','POST /v1/sys/ai/tasks/:id/cancel'),
(109,'sys/ai','GET','/v1/sys/ai/kbs/:id/docs/:doc_id','GET /v1/sys/ai/kbs/:id/docs/:doc_id'),
(110,'sys/ai','PUT','/v1/sys/ai/kbs/:id/docs/:doc_id','PUT /v1/sys/ai/kbs/:id/docs/:doc_id'),
(111,'sys/ai','POST','/v1/sys/ai/tasks/run','POST /v1/sys/ai/tasks/run'),
(112,'sys/ai','GET','/v1/sys/ai/kbs/:id/imports','GET /v1/sys/ai/kbs/:id/imports'),
(113,'sys/ai','GET','/v1/sys/ai/kbs/:id/imports/:batch_id','GET /v1/sys/ai/kbs/:id/imports/:batch_id'),
(114,'sys/ai','POST','/v1/sys/ai/kbs/:id/imports/:batch_id/stop','POST /v1/sys/ai/kbs/:id/imports/:batch_id/stop'),
(115,'sys/ai','GET','/v1/sys/ai/tasks/:id/feedback','GET /v1/sys/ai/tasks/:id/feedback'),
(116,'sys/ai','PUT','/v1/sys/ai/tasks/:id/feedback','PUT /v1/sys/ai/tasks/:id/feedback'),
(117,'sys/ai','GET','/v1/sys/ai/kbs/:id/feedback','GET /v1/sys/ai/kbs/:id/feedback'),
(118,'sys/ai','GET','/v1/sys/ai/kbs/:id/feedback/:feedback_id','GET /v1/sys/ai/kbs/:id/feedback/:feedback_id'),
(119,'sys/ai','PUT','/v1/sys/ai/kbs/:id/feedback/:feedback_id/review','PUT /v1/sys/ai/kbs/:id/feedback/:feedback_id/review'),
(120,'sys/ai','GET','/v1/sys/ai/kbs/:id/evaluation-datasets','GET /v1/sys/ai/kbs/:id/evaluation-datasets'),
(121,'sys/ai','POST','/v1/sys/ai/kbs/:id/evaluations','POST /v1/sys/ai/kbs/:id/evaluations'),
(122,'sys/ai','GET','/v1/sys/ai/kbs/:id/evaluations','GET /v1/sys/ai/kbs/:id/evaluations'),
(123,'sys/ai','GET','/v1/sys/ai/kbs/:id/evaluations/:evaluation_id','GET /v1/sys/ai/kbs/:id/evaluations/:evaluation_id'),
(124,'sys/ai','POST','/v1/sys/ai/kbs/:id/evaluations/:evaluation_id/stop','POST /v1/sys/ai/kbs/:id/evaluations/:evaluation_id/stop'),
(125,'sys/ai','GET','/v1/sys/ai/workflows/:id/revisions','查看工作流版本历史'),
(126,'sys/ai','GET','/v1/sys/ai/workflows/:id/revisions/:revision','查看工作流历史版本'),
(127,'sys/ai','POST','/v1/sys/ai/workflows/:id/revisions/:revision/restore','恢复工作流历史版本'),
(128,'sys/ai','GET','/v1/sys/ai/usage/summary','本人用量汇总'),
(129,'sys/ai','GET','/v1/sys/ai/usage/calls','本人供应商请求'),
(130,'sys/ai','GET','/v1/sys/ai/usage/policy','本人有效额度'),
(131,'sys/ai','GET','/v1/sys/ai/usage/admin/summary','全局用量汇总'),
(132,'sys/ai','GET','/v1/sys/ai/usage/admin/calls','全局供应商请求'),
(133,'sys/ai','GET','/v1/sys/ai/usage/admin/policies','额度策略列表'),
(134,'sys/ai','PUT','/v1/sys/ai/usage/admin/policies/:user_id','管理额度策略'),
(143,'sys/permission','POST','/v1/sys/permission/check','权限诊断');

INSERT INTO `sys_permission` (`menu_id`,`api_id`) VALUES (9001463,143);

UPDATE sys_policy_state SET revision=revision+1 WHERE id=1;
COMMIT;

DROP TABLE ai_call, ai_thread, ai_app_role, ai_app, ai_connection,
           sys_file_upload_intent, sys_export_task, sys_notification_read, sys_notification;
ALTER TABLE `tenant_registry` DROP COLUMN `instance_id`;
ALTER TABLE `sys_audit_log`
  DROP KEY `idx_user_module_action_created`,
  DROP COLUMN `dept_id`;
ALTER TABLE `sys_user`
  DROP KEY `idx_locked_until`,
  DROP COLUMN `locked_until`,
  DROP COLUMN `failed_login_count`;
ALTER TABLE `sys_role`
  DROP CHECK `chk_sys_role_subject_code`,
  DROP COLUMN `export_data_scope`,
  DROP COLUMN `write_data_scope`,
  DROP COLUMN `read_data_scope`;
