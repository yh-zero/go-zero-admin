-- v1.0.1 将数据库从版本 2 升到 3。迁移器在锁内核对角色、策略和种子，升级期间须暂停业务写入。
-- 检查约束覆盖所有角色（含软删除），已有角色默认沿用原数据范围。
ALTER TABLE `sys_role`
  ADD COLUMN `read_data_scope` varchar(32) NOT NULL DEFAULT 'INHERIT' COMMENT '用户查询范围，INHERIT 表示继承' AFTER `data_scope`,
  ADD COLUMN `write_data_scope` varchar(32) NOT NULL DEFAULT 'INHERIT' COMMENT '用户写入范围，INHERIT 表示继承' AFTER `read_data_scope`,
  ADD COLUMN `export_data_scope` varchar(32) NOT NULL DEFAULT 'INHERIT' COMMENT '用户导出范围，INHERIT 表示继承' AFTER `write_data_scope`,
  ADD CONSTRAINT `chk_sys_role_subject_code` CHECK (
    CHAR_LENGTH(code)>0 AND code<>'*' AND
    code NOT LIKE 'user:%' AND code NOT LIKE 'role:%' AND code NOT LIKE 'dept:%' AND
    NOT REGEXP_LIKE(code,'^[[:space:]]|[[:space:]]$|[[:cntrl:]]')
  );

ALTER TABLE `sys_user`
  ADD COLUMN `failed_login_count` int unsigned NOT NULL DEFAULT '0' COMMENT '连续登录失败次数' AFTER `last_login_ip`,
  ADD COLUMN `locked_until` datetime DEFAULT NULL COMMENT '登录临时锁定到期时间' AFTER `failed_login_count`,
  ADD KEY `idx_locked_until` (`locked_until`);

-- 历史操作发生时的部门无法从当前用户归属推断，保留 NULL。
ALTER TABLE `sys_audit_log`
  ADD COLUMN `dept_id` bigint unsigned DEFAULT NULL COMMENT '操作时部门ID，0 表示无部门，NULL 表示未记录' AFTER `user_id`,
  ADD KEY `idx_user_module_action_created` (`user_id`,`module`,`action`,`created_at`);

-- 历史租户用 MySQL UUID，重建实例由服务生成 UUID v4。保留判定创建超时所用的原更新时间。
ALTER TABLE `tenant_registry`
  ADD COLUMN `instance_id` char(36) NOT NULL DEFAULT '' COMMENT '租户实例标识，重建时更换' AFTER `id`;
UPDATE tenant_registry SET instance_id = UUID(), updated_at = updated_at WHERE instance_id = '';

-- 通知、异步导出和上传登记。
CREATE TABLE `sys_notification` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `title` varchar(128) NOT NULL,
  `content` varchar(2000) NOT NULL,
  `level` varchar(16) NOT NULL DEFAULT 'info',
  `link` varchar(255) NOT NULL DEFAULT '',
  `audience_type` varchar(16) NOT NULL COMMENT 'ALL/USER/DEPT/ROLE',
  `audience_id` bigint unsigned NOT NULL DEFAULT 0,
  `publish_at` datetime NOT NULL,
  `expire_at` datetime DEFAULT NULL,
  `status` varchar(16) NOT NULL DEFAULT 'published',
  `created_by` bigint unsigned DEFAULT NULL,
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  `deleted_at` datetime DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_status_publish` (`status`,`publish_at`),
  KEY `idx_notification_expire` (`status`,`deleted_at`,`expire_at`,`id`),
  KEY `idx_notification_offline` (`status`,`deleted_at`,`updated_at`,`id`),
  KEY `idx_audience` (`audience_type`,`audience_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='通知公告';

CREATE TABLE `sys_notification_read` (
  `notification_id` bigint unsigned NOT NULL,
  `user_id` bigint unsigned NOT NULL,
  `read_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`notification_id`,`user_id`),
  KEY `idx_user` (`user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='通知已读记录';

CREATE TABLE `sys_export_task` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `type` varchar(32) NOT NULL COMMENT 'users/audit',
  `status` varchar(16) NOT NULL DEFAULT 'pending',
  `claim_token` char(36) NOT NULL DEFAULT '' COMMENT '本次领取标识',
  `params` text,
  `result_name` varchar(255) NOT NULL DEFAULT '',
  `result_content` mediumtext,
  `total_rows` bigint unsigned NOT NULL DEFAULT 0,
  `error` varchar(512) NOT NULL DEFAULT '',
  `created_by` bigint unsigned NOT NULL,
  `dept_id` bigint unsigned NOT NULL DEFAULT 0,
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `started_at` datetime DEFAULT NULL,
  `completed_at` datetime DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_status` (`status`),
  KEY `idx_export_stale` (`status`,`started_at`),
  KEY `idx_export_completed` (`completed_at`,`id`),
  KEY `idx_creator` (`created_by`,`status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='异步导出任务';

CREATE TABLE `sys_file_upload_intent` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `bucket` varchar(64) NOT NULL,
  `object_key` varchar(512) NOT NULL,
  `visibility` varchar(16) NOT NULL,
  `next_attempt_at` datetime NOT NULL,
  `attempts` int unsigned NOT NULL DEFAULT 0,
  `first_deleted_at` datetime DEFAULT NULL COMMENT '首次确认对象删除成功的时间',
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_upload_object` (`bucket`,`object_key`),
  KEY `idx_upload_due` (`next_attempt_at`,`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='上传确认与对象清理';

-- 新 AI 应用直接使用最终结构，原 AI 表和其中的历史数据保持不变。
CREATE TABLE `ai_connection` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `name` varchar(64) COLLATE utf8mb4_0900_bin NOT NULL,
  `platform` varchar(16) NOT NULL,
  `base_url` varchar(512) NOT NULL,
  `api_key_encrypted` text NOT NULL,
  `protocol` varchar(16) NOT NULL,
  `enabled` tinyint NOT NULL DEFAULT 0,
  `version` bigint NOT NULL DEFAULT 1,
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_connection_name` (`name`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='AI 平台连接';

CREATE TABLE `ai_app` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `name` varchar(80) NOT NULL,
  `connection_name` varchar(64) NOT NULL COMMENT '运维预设连接名，不保存地址和密钥',
  `connection_id` bigint NOT NULL DEFAULT 0 COMMENT '0 为静态连接',
  `input_config` text NULL COMMENT 'Dify 参数定义和固定值',
  `platform` varchar(16) NOT NULL,
  `kind` varchar(16) NOT NULL,
  `external_id` varchar(128) NOT NULL DEFAULT '',
  `enabled` tinyint NOT NULL DEFAULT 0,
  `version` bigint NOT NULL DEFAULT 1,
  `deleted` tinyint NOT NULL DEFAULT 0,
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  KEY `idx_app_status` (`deleted`,`enabled`,`id`),
  KEY `idx_app_connection` (`connection_id`,`deleted`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='AI 应用';

CREATE TABLE `ai_app_role` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `app_id` bigint NOT NULL,
  `role_id` bigint NOT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_app_role` (`app_id`,`role_id`),
  KEY `idx_role_app` (`role_id`,`app_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='AI 应用角色授权';

CREATE TABLE `ai_thread` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `app_id` bigint NOT NULL,
  `app_version` bigint NOT NULL,
  `owner_id` bigint NOT NULL,
  `dept_id` bigint NOT NULL,
  `title` varchar(120) NOT NULL DEFAULT '',
  `session_id` varchar(256) NOT NULL DEFAULT '' COMMENT '上游会话标识',
  `upstream_user` varchar(64) NOT NULL DEFAULT '' COMMENT '创建时的上游身份摘要，旧会话为空',
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  KEY `idx_thread_owner` (`owner_id`,`dept_id`,`updated_at`,`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='按用户和部门隔离的 AI 会话';

CREATE TABLE `ai_call` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `request_id` varchar(36) NOT NULL,
  `app_id` bigint NOT NULL,
  `app_name` varchar(80) NOT NULL,
  `platform` varchar(16) NOT NULL,
  `thread_id` bigint NOT NULL,
  `owner_id` bigint NOT NULL,
  `dept_id` bigint NOT NULL,
  `question` mediumtext NOT NULL DEFAULT (''),
  `answer` mediumtext NOT NULL DEFAULT (''),
  `sources` mediumtext NOT NULL DEFAULT (''),
  `status` varchar(16) NOT NULL,
  `tokens` bigint DEFAULT NULL COMMENT '未收到用量时保留 NULL',
  `latency_ms` bigint NOT NULL DEFAULT 0,
  `error_code` varchar(48) NOT NULL DEFAULT '',
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  UNIQUE KEY `uk_call_request` (`request_id`),
  KEY `idx_call_thread` (`thread_id`,`id`),
  KEY `idx_call_created` (`created_at`,`id`),
  KEY `idx_call_app` (`app_id`,`created_at`),
  KEY `idx_call_dept` (`dept_id`,`created_at`),
  KEY `idx_call_status` (`status`,`created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='AI 对话与调用记录';

-- 只移除旧版 AI 和权限诊断的框架种子。两版共用的目录、聊天页和流式接口仅更新默认标题。
START TRANSACTION;
DELETE FROM sys_permission WHERE menu_id=9001463 AND api_id=143;
DELETE m, r FROM sys_menu m LEFT JOIN sys_role_menu r ON r.menu_id=m.id AND r.role_id=1
WHERE m.id IN (
  9001402,9001403,9001404,9001405,9001410,9001411,9001412,9001413,9001414,9001415,
  9001420,9001421,9001422,9001423,9001424,9001425,9001430,9001431,9001440,9001441,
  9001442,9001443,9001444,9001445,9001446,9001450,9001451,9001452,9001453,9001463
);
DELETE FROM sys_api WHERE id BETWEEN 12 AND 15 OR id BETWEEN 17 AND 27 OR id BETWEEN 96 AND 134 OR id=143;
UPDATE sys_menu SET title='AI 应用' WHERE id=9001400 AND CAST(title AS BINARY)='AI 功能';
UPDATE sys_menu SET title='AI 工作台' WHERE id=9001401 AND CAST(title AS BINARY)='AI 对话';
UPDATE sys_api SET title='流式调用应用' WHERE id=95 AND CAST(title AS BINARY)='POST /v1/sys/ai/messages/stream';

-- 账号安全、通知与导出、AI 应用和平台连接。新增入口仅授予超级管理员。
INSERT INTO `sys_menu` (`id`,`parent_id`,`title`,`name`,`type`,`path`,`component`,`perm_code`,`icon`,`sort`,`visible`,`status`) VALUES
(9001340,9001302,'账号安全','user_security',3,'','','sys:user:security','',6,0,1),
(9001470,9001300,'通知中心','notification_center',2,'/sys/notifications','notification_center','','bell',29,1,1),
(9001471,9001470,'管理通知','notification_manage',3,'','','sys:notification:manage','',0,0,1),
(9001473,9001470,'导出任务','export_manage',3,'','','sys:export:manage','',2,0,1),
(9001500,9001401,'使用工作台','ai_chat_use',3,'','','ai:chat:use','',0,0,1),
(9001501,9001400,'应用管理','ai_apps',2,'/ai/apps','ai_apps','','appstore',1,1,1),
(9001502,9001501,'查看应用','ai_app_list',3,'','','ai:app:list','',0,0,1),
(9001503,9001501,'保存应用','ai_app_save',3,'','','ai:app:save','',1,0,1),
(9001504,9001501,'删除应用','ai_app_delete',3,'','','ai:app:delete','',2,0,1),
(9001505,9001501,'角色授权','ai_app_grant',3,'','','ai:app:grant','',3,0,1),
(9001506,9001501,'测试连接','ai_app_test',3,'','','ai:app:test','',4,0,1),
(9001507,9001400,'调用记录','ai_calls',2,'/ai/calls','ai_calls','','history',2,1,1),
(9001508,9001507,'查看调用记录','ai_call_list',3,'','','ai:call:list','',0,0,1);

INSERT INTO `sys_role_menu` (`role_id`,`menu_id`) VALUES
(1,9001340),(1,9001470),(1,9001471),(1,9001473),(1,9001500),(1,9001501),(1,9001502),
(1,9001503),(1,9001504),(1,9001505),(1,9001506),(1,9001507),(1,9001508);

INSERT INTO `sys_api` (`id`,`group_name`,`method`,`path`,`title`) VALUES
(144,'sys/auth','GET','/v1/sys/auth/security-events','查看本人安全事件'),
(145,'sys/user','GET','/v1/sys/user/:id/security-events','查看用户安全事件'),
(146,'sys/user','POST','/v1/sys/user/:id/security/unlock','解除用户登录锁定'),
(147,'sys/user','POST','/v1/sys/user/:id/security/revoke-sessions','强制用户全部下线'),
(148,'sys/notification','GET','/v1/sys/notification/my','本人通知列表'),
(149,'sys/notification','POST','/v1/sys/notification/my/read','标记通知已读'),
(150,'sys/notification','GET','/v1/sys/notification','通知管理列表'),
(151,'sys/notification','POST','/v1/sys/notification','创建通知'),
(152,'sys/notification','POST','/v1/sys/notification/:id/offline','下线通知'),
(153,'sys/export','POST','/v1/sys/export/tasks','创建导出任务'),
(154,'sys/export','GET','/v1/sys/export/tasks','导出任务列表'),
(155,'sys/export','GET','/v1/sys/export/tasks/:id','导出任务详情'),
(156,'sys/export','GET','/v1/sys/export/tasks/:id/download','下载导出结果'),
(201,'sys/ai','GET','/v1/sys/ai/workspace','可用应用'),
(202,'sys/ai','GET','/v1/sys/ai/threads','我的会话'),
(203,'sys/ai','GET','/v1/sys/ai/threads/:id','会话详情'),
(204,'sys/ai','GET','/v1/sys/ai/requests/:request_id','查询请求结果'),
(205,'sys/ai','GET','/v1/sys/ai/apps','应用列表'),
(206,'sys/ai','GET','/v1/sys/ai/options','配置选项'),
(207,'sys/ai','POST','/v1/sys/ai/apps','新增应用'),
(208,'sys/ai','PUT','/v1/sys/ai/apps/:id','编辑应用'),
(209,'sys/ai','DELETE','/v1/sys/ai/apps/:id','删除应用'),
(210,'sys/ai','PUT','/v1/sys/ai/apps/:id/roles','应用授权'),
(211,'sys/ai','POST','/v1/sys/ai/apps/:id/test','测试连接'),
(212,'sys/ai','GET','/v1/sys/ai/calls','调用记录'),
(213,'sys/ai','GET','/v1/sys/ai/connections','平台连接'),
(214,'sys/ai','POST','/v1/sys/ai/connections','新增连接'),
(215,'sys/ai','PUT','/v1/sys/ai/connections/:id','修改连接'),
(216,'sys/ai','DELETE','/v1/sys/ai/connections/:id','删除连接'),
(217,'sys/ai','GET','/v1/sys/ai/resources','发现上游资源');

-- 补齐七个既有受保护接口的显式授权，以及新增功能的按钮授权。个人接口不纳入映射。
INSERT INTO `sys_permission` (`menu_id`,`api_id`) VALUES
(9001362,33),(9001361,38),(9001306,58),(9001304,66),(9001304,72),(9001303,76),(9001302,89),
(9001340,145),(9001340,146),(9001340,147),
(9001471,150),(9001471,151),(9001471,152),
(9001473,153),(9001473,154),(9001473,155),(9001473,156),
(9001500,95),(9001500,201),(9001500,202),(9001500,203),(9001500,204),
(9001502,205),(9001502,206),(9001503,207),(9001503,208),(9001504,209),
(9001505,210),(9001506,211),(9001508,212),
(9001502,213),(9001503,214),(9001503,215),(9001504,216),(9001502,217);

UPDATE sys_policy_state SET revision=revision+1 WHERE id=1;
COMMIT;
