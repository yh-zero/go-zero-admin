-- 后台账号安全：登录失败计数、临时锁定，以及账号安全操作授权。
ALTER TABLE `sys_user`
  ADD COLUMN `failed_login_count` int unsigned NOT NULL DEFAULT '0' COMMENT '连续登录失败次数' AFTER `last_login_ip`,
  ADD COLUMN `locked_until` datetime DEFAULT NULL COMMENT '登录临时锁定到期时间' AFTER `failed_login_count`,
  ADD KEY `idx_locked_until` (`locked_until`);

ALTER TABLE `sys_audit_log`
  ADD KEY `idx_user_module_action_created` (`user_id`,`module`,`action`,`created_at`);

INSERT IGNORE INTO `sys_menu` (`id`,`parent_id`,`title`,`name`,`type`,`path`,`component`,`perm_code`,`icon`,`sort`,`visible`,`status`) VALUES
(9001340,9001302,'账号安全','user_security',3,'','','sys:user:security','',6,0,1);
INSERT IGNORE INTO `sys_role_menu` (`role_id`,`menu_id`) VALUES (1,9001340);
INSERT IGNORE INTO `sys_api` (`id`,`group_name`,`method`,`path`,`title`) VALUES
(144,'sys/auth','GET','/v1/sys/auth/security-events','查看本人安全事件'),
(145,'sys/user','GET','/v1/sys/user/:id/security-events','查看用户安全事件'),
(146,'sys/user','POST','/v1/sys/user/:id/security/unlock','解除用户登录锁定'),
(147,'sys/user','POST','/v1/sys/user/:id/security/revoke-sessions','强制用户全部下线');
INSERT IGNORE INTO `sys_permission` (`menu_id`,`api_id`) VALUES
(9001340,145),(9001340,146),(9001340,147);
