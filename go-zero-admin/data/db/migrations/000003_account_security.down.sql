-- 回退后台账号安全结构及授权。
DELETE FROM `sys_permission` WHERE `menu_id`=9001340;
DELETE FROM `sys_role_menu` WHERE `menu_id`=9001340;
DELETE FROM `sys_menu` WHERE `id`=9001340;
DELETE FROM `sys_api` WHERE `id` IN (144,145,146,147);

ALTER TABLE `sys_audit_log` DROP KEY `idx_user_module_action_created`;

ALTER TABLE `sys_user`
  DROP KEY `idx_locked_until`,
  DROP COLUMN `locked_until`,
  DROP COLUMN `failed_login_count`;
