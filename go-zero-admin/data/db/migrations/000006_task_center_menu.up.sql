-- 导出动作归入列表页，导出任务归入通知中心，不再保留独立菜单。
DELETE FROM `sys_role_menu` WHERE `menu_id`=9001472;
DELETE FROM `sys_permission` WHERE `menu_id`=9001472;
DELETE FROM `sys_menu` WHERE `id`=9001472;
UPDATE `sys_menu` SET `parent_id`=9001470,`title`='导出任务',`name`='export_manage',`type`=3,`path`='',`component`='',`perm_code`='sys:export:manage',`icon`='',`sort`=2,`visible`=0,`status`=1 WHERE `id`=9001473;
