-- 回退通知中心与异步导出中心。
DELETE FROM `sys_permission` WHERE `menu_id` IN (9001471,9001473);
DELETE FROM `sys_role_menu` WHERE `menu_id` IN (9001470,9001471,9001472,9001473);
DELETE FROM `sys_menu` WHERE `id` IN (9001470,9001471,9001472,9001473);
DELETE FROM `sys_api` WHERE `id` IN (148,149,150,151,152,153,154,155,156);
DROP TABLE IF EXISTS `sys_export_task`;
DROP TABLE IF EXISTS `sys_notification_read`;
DROP TABLE IF EXISTS `sys_notification`;
