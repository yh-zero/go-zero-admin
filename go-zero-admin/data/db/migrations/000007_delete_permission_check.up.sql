-- 删除独立权限诊断菜单与接口，保留用户有效权限和角色授权能力。
DELETE FROM `sys_permission` WHERE `menu_id`=9001463 AND `api_id`=143;
DELETE FROM `sys_role_menu` WHERE `menu_id`=9001463;
DELETE FROM `sys_menu` WHERE `id`=9001463;
DELETE FROM `sys_api` WHERE `id`=143;
