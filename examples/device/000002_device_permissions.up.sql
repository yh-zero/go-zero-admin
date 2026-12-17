-- 仅供设备示例副本使用。菜单预留 9100001..9100005，API 预留 9100001..9100006。
-- 遵循角色、菜单管理的加锁顺序。任何冲突都中止事务，保留原有菜单和授权。
START TRANSACTION;
UPDATE `sys_policy_state` SET `revision`=`revision`+1 WHERE `id`=1;
SELECT `id` FROM `sys_menu_lock` WHERE `id`=1 FOR UPDATE;

-- 主键和 API 路径由唯一索引保护。另行拒绝同名菜单、既有策略及悬空关联。
CREATE TEMPORARY TABLE device_seed_guard (
  ready TINYINT NOT NULL CHECK (ready=1)
);
INSERT INTO device_seed_guard SELECT
  EXISTS (SELECT 1 FROM sys_policy_state WHERE id=1)
  AND EXISTS (SELECT 1 FROM sys_menu_lock WHERE id=1)
  AND EXISTS (SELECT 1 FROM sys_role WHERE BINARY code='super_admin' AND status=1 AND deleted_at IS NULL)
  AND NOT EXISTS (SELECT 1 FROM sys_menu WHERE parent_id BETWEEN 9100001 AND 9100005
    OR name IN ('device','device_create','device_update','device_delete','device_export')
    OR path='/sys/device' OR component='device' OR perm_code LIKE 'sys:device:%')
  AND NOT EXISTS (SELECT 1 FROM sys_role_menu WHERE menu_id BETWEEN 9100001 AND 9100005)
  AND NOT EXISTS (SELECT 1 FROM sys_permission WHERE menu_id BETWEEN 9100001 AND 9100005 OR api_id BETWEEN 9100001 AND 9100006)
  AND NOT EXISTS (SELECT 1 FROM casbin_rule WHERE ptype='p' AND v2 LIKE '/v1/sys/device/%');
DROP TEMPORARY TABLE device_seed_guard;

INSERT INTO `sys_menu` (`id`,`parent_id`,`title`,`name`,`type`,`path`,`component`,`perm_code`,`icon`,`sort`,`visible`,`status`) VALUES
(9100001,0,'设备管理','device',2,'/sys/device','device','','',70,1,1),
(9100002,9100001,'新增设备','device_create',3,'','','sys:device:create','',1,0,1),
(9100003,9100001,'编辑设备','device_update',3,'','','sys:device:update','',2,0,1),
(9100004,9100001,'删除设备','device_delete',3,'','','sys:device:delete','',3,0,1),
(9100005,9100001,'导出设备','device_export',3,'','','sys:device:export','',4,0,1);

INSERT INTO `sys_api` (`id`,`group_name`,`method`,`path`,`title`) VALUES
(9100001,'sys/device','GET','/v1/sys/device/list','设备列表'),
(9100002,'sys/device','GET','/v1/sys/device/:id','设备详情'),
(9100003,'sys/device','POST','/v1/sys/device/create','新增设备'),
(9100004,'sys/device','PUT','/v1/sys/device/:id','编辑设备'),
(9100005,'sys/device','DELETE','/v1/sys/device/:id/:version','删除设备'),
(9100006,'sys/device','POST','/v1/sys/device/export','导出设备');

INSERT INTO `sys_permission` (`menu_id`,`api_id`) VALUES
(9100001,9100001),(9100001,9100002),(9100002,9100003),
(9100003,9100004),(9100004,9100005),(9100005,9100006);

INSERT INTO `sys_role_menu` (`role_id`,`menu_id`)
SELECT r.id,m.id FROM sys_role r CROSS JOIN sys_menu m
WHERE BINARY r.code='super_admin' AND m.id BETWEEN 9100001 AND 9100005;
COMMIT;
