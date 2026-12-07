-- 恢复独立导出中心菜单。
INSERT IGNORE INTO `sys_menu` (`id`,`parent_id`,`title`,`name`,`type`,`path`,`component`,`perm_code`,`icon`,`sort`,`visible`,`status`) VALUES
(9001472,9001300,'导出中心','export_center',2,'/sys/exports','export_center','','download',30,1,1);
INSERT IGNORE INTO `sys_role_menu` (`role_id`,`menu_id`) VALUES (1,9001472);
UPDATE `sys_menu` SET `parent_id`=9001472,`title`='管理导出任务',`name`='export_manage',`type`=3,`path`='',`component`='',`perm_code`='sys:export:manage',`icon`='',`sort`=0,`visible`=0,`status`=1 WHERE `id`=9001473;
