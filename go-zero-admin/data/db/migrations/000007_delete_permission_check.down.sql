-- 回退权限诊断菜单与接口。
INSERT INTO `sys_api` (`id`,`group_name`,`method`,`path`,`title`) VALUES (143,'sys/permission','POST','/v1/sys/permission/check','权限诊断');
INSERT INTO `sys_menu` (`id`,`parent_id`,`title`,`name`,`type`,`path`,`component`,`perm_code`,`icon`,`sort`,`visible`,`status`) VALUES (9001463,9001300,'权限诊断','permission_check',2,'/sys/permission-check','permission_check','','safety',29,1,1);
INSERT INTO `sys_role_menu` (`role_id`,`menu_id`) VALUES (1,9001463);
INSERT INTO `sys_permission` (`menu_id`,`api_id`) VALUES (9001463,143);
