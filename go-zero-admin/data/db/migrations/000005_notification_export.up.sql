-- 通知中心与异步导入导出中心。
CREATE TABLE IF NOT EXISTS `sys_notification` (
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
  KEY `idx_audience` (`audience_type`,`audience_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='通知公告';

CREATE TABLE IF NOT EXISTS `sys_notification_read` (
  `notification_id` bigint unsigned NOT NULL,
  `user_id` bigint unsigned NOT NULL,
  `read_at` datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (`notification_id`,`user_id`),
  KEY `idx_user` (`user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='通知已读记录';

CREATE TABLE IF NOT EXISTS `sys_export_task` (
  `id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `type` varchar(32) NOT NULL COMMENT 'users/audit',
  `status` varchar(16) NOT NULL DEFAULT 'pending',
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
  KEY `idx_creator` (`created_by`,`status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci COMMENT='异步导出任务';

INSERT IGNORE INTO `sys_menu` (`id`,`parent_id`,`title`,`name`,`type`,`path`,`component`,`perm_code`,`icon`,`sort`,`visible`,`status`) VALUES
(9001470,9001300,'通知中心','notification_center',2,'/sys/notifications','notification_center','','bell',29,1,1),
(9001471,9001470,'管理通知','notification_manage',3,'','','sys:notification:manage','',0,0,1),
(9001472,9001300,'导出中心','export_center',2,'/sys/exports','export_center','','download',30,1,1),
(9001473,9001472,'管理导出任务','export_manage',3,'','','sys:export:manage','',0,0,1);
INSERT IGNORE INTO `sys_role_menu` (`role_id`,`menu_id`) VALUES (1,9001470),(1,9001471),(1,9001472),(1,9001473);

INSERT IGNORE INTO `sys_api` (`id`,`group_name`,`method`,`path`,`title`) VALUES
(148,'sys/notification','GET','/v1/sys/notification/my','本人通知列表'),
(149,'sys/notification','POST','/v1/sys/notification/my/read','标记通知已读'),
(150,'sys/notification','GET','/v1/sys/notification','通知管理列表'),
(151,'sys/notification','POST','/v1/sys/notification','创建通知'),
(152,'sys/notification','POST','/v1/sys/notification/:id/offline','下线通知'),
(153,'sys/export','POST','/v1/sys/export/tasks','创建导出任务'),
(154,'sys/export','GET','/v1/sys/export/tasks','导出任务列表'),
(155,'sys/export','GET','/v1/sys/export/tasks/:id','导出任务详情'),
(156,'sys/export','GET','/v1/sys/export/tasks/:id/download','下载导出结果');
INSERT IGNORE INTO `sys_permission` (`menu_id`,`api_id`) VALUES
(9001471,150),(9001471,151),(9001471,152),
(9001473,153),(9001473,154),(9001473,155),(9001473,156);
