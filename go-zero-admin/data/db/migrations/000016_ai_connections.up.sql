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

ALTER TABLE `ai_app`
  ADD COLUMN `connection_id` bigint NOT NULL DEFAULT 0 COMMENT '0 为静态连接' AFTER `connection_name`,
  ADD COLUMN `input_config` text NULL COMMENT 'Dify 参数定义和固定值' AFTER `connection_id`,
  ADD KEY `idx_app_connection` (`connection_id`,`deleted`);
ALTER TABLE `ai_thread`
  ADD COLUMN `upstream_user` varchar(64) NOT NULL DEFAULT '' COMMENT '创建时的上游身份摘要，旧会话为空' AFTER `session_id`;

INSERT INTO `sys_api` (`id`,`group_name`,`method`,`path`,`title`) VALUES
(213,'sys/ai','GET','/v1/sys/ai/connections','平台连接'),
(214,'sys/ai','POST','/v1/sys/ai/connections','新增连接'),
(215,'sys/ai','PUT','/v1/sys/ai/connections/:id','修改连接'),
(216,'sys/ai','DELETE','/v1/sys/ai/connections/:id','删除连接'),
(217,'sys/ai','GET','/v1/sys/ai/resources','发现上游资源');
INSERT INTO `sys_permission` (`menu_id`,`api_id`) VALUES
(9001502,213),(9001503,214),(9001503,215),(9001504,216),(9001502,217);
UPDATE sys_policy_state SET revision=revision+1 WHERE id=1;
