-- 旧业务表留存历史记录。新应用只引用运维连接名，按角色授权。
CREATE TABLE `ai_app` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `name` varchar(80) NOT NULL,
  `connection_name` varchar(64) NOT NULL COMMENT '运维预设连接名，不保存地址和密钥',
  `platform` varchar(16) NOT NULL,
  `kind` varchar(16) NOT NULL,
  `external_id` varchar(128) NOT NULL DEFAULT '',
  `enabled` tinyint NOT NULL DEFAULT 0,
  `version` bigint NOT NULL DEFAULT 1,
  `deleted` tinyint NOT NULL DEFAULT 0,
  `created_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (`id`),
  KEY `idx_app_status` (`deleted`,`enabled`,`id`)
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

-- 迁移器在锁内确认种子身份、额外授权和关联，避免覆盖自定义配置。
START TRANSACTION;
DELETE FROM sys_permission WHERE api_id IN (12,13,14,15,17,18,19,20,21,22,23,24,25,26,27,95,96,97,98,99,100,101,102,103,104,105,106,107,108,109,110,111,112,113,114,115,116,117,118,119,120,121,122,123,124,125,126,127,128,129,130,131,132,133,134);
DELETE FROM sys_role_menu WHERE role_id=1 AND menu_id IN (9001400,9001401,9001402,9001403,9001404,9001405,9001410,9001411,9001412,9001413,9001414,9001415,9001420,9001421,9001422,9001423,9001424,9001425,9001430,9001431,9001440,9001441,9001442,9001443,9001444,9001445,9001446,9001450,9001451,9001452,9001453);
DELETE FROM sys_menu WHERE id IN (9001400,9001401,9001402,9001403,9001404,9001405,9001410,9001411,9001412,9001413,9001414,9001415,9001420,9001421,9001422,9001423,9001424,9001425,9001430,9001431,9001440,9001441,9001442,9001443,9001444,9001445,9001446,9001450,9001451,9001452,9001453);
DELETE FROM sys_api WHERE id IN (12,13,14,15,17,18,19,20,21,22,23,24,25,26,27,95,96,97,98,99,100,101,102,103,104,105,106,107,108,109,110,111,112,113,114,115,116,117,118,119,120,121,122,123,124,125,126,127,128,129,130,131,132,133,134);

INSERT INTO `sys_menu` (`id`,`parent_id`,`title`,`name`,`type`,`path`,`component`,`perm_code`,`icon`,`sort`,`visible`,`status`) VALUES
(9001400,0,'AI 应用','ai',1,'/ai','','','robot',30,1,1),
(9001401,9001400,'AI 工作台','ai_chat',2,'/ai/chat','ai_chat','','message',0,1,1),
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
(1,9001400),(1,9001401),(1,9001500),(1,9001501),(1,9001502),(1,9001503),(1,9001504),(1,9001505),(1,9001506),(1,9001507),(1,9001508);

INSERT INTO `sys_api` (`id`,`group_name`,`method`,`path`,`title`) VALUES
(95,'sys/ai','POST','/v1/sys/ai/messages/stream','流式调用应用'),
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
(212,'sys/ai','GET','/v1/sys/ai/calls','调用记录');

INSERT INTO `sys_permission` (`menu_id`,`api_id`) VALUES
(9001500,95),(9001500,201),(9001500,202),(9001500,203),(9001500,204),
(9001502,205),(9001502,206),(9001503,207),(9001503,208),(9001504,209),
(9001505,210),(9001506,211),(9001508,212);

UPDATE sys_policy_state SET revision=revision+1 WHERE id=1;
COMMIT;
