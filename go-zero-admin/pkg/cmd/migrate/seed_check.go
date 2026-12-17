package main

import (
	"context"
	"errors"
	"fmt"
)

// v1.0.1 一次完成全部框架种子变更。未跨过这次迁移时，仅 audit 主动复核。
func checkSeeds(ctx context.Context, dsn string, start, target uint, audit bool) error {
	if !audit && (start == target || min(start, target) >= 3) {
		return nil
	}
	db, err := openPreflightDB(dsn)
	if err != nil {
		return errors.New("无法读取种子核对配置")
	}
	defer db.Close()
	if !audit {
		query, reason := upgradeConflict, "新增表、字段、索引或约束已占用"
		if start > target {
			query, reason = rollbackConflict, "存在新版业务数据，拒绝回退"
		}
		var conflict bool
		if err := db.QueryRowContext(ctx, query).Scan(&conflict); err != nil {
			return errors.New("无法核对 v1.0.1 迁移条件，请检查库结构和读取权限")
		}
		if conflict {
			return errors.New(reason)
		}
		if err := checkRouteTransition(ctx, db, start < target); err != nil {
			return err
		}
	}
	rows, err := db.QueryContext(ctx, seedConflicts, min(start, 3), audit)
	if err != nil {
		return errors.New("无法核对菜单、接口与授权种子，请检查库结构和读取权限")
	}
	defer rows.Close()
	var issues []error
	for rows.Next() {
		var field, reason string
		var id uint64
		if err := rows.Scan(&field, &id, &reason); err != nil {
			return errors.New("无法读取种子差异")
		}
		issues = append(issues, fmt.Errorf("%s=%d %s", field, id, reason))
	}
	if rows.Err() != nil {
		return errors.New("未能完整读取种子差异")
	}
	if len(issues) != 0 {
		return fmt.Errorf("菜单或接口种子冲突，请核对原记录和关联授权（最多列出 50 项）: %w", errors.Join(issues...))
	}
	return nil
}

// 在任何 DDL 和 dirty 标记之前拒绝二开结构冲突或有损回退，持锁后再次检查。
const upgradeConflict = `SELECT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema=DATABASE()
 AND table_name IN ('sys_notification','sys_notification_read','sys_export_task','sys_file_upload_intent',
 'ai_connection','ai_app','ai_app_role','ai_thread','ai_call'))
 OR EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE() AND (table_name,column_name) IN
 (('sys_user','failed_login_count'),('sys_user','locked_until'),('sys_audit_log','dept_id'),('tenant_registry','instance_id'),
 ('sys_role','read_data_scope'),('sys_role','write_data_scope'),('sys_role','export_data_scope')))
 OR EXISTS(SELECT 1 FROM information_schema.statistics WHERE table_schema=DATABASE() AND (table_name,index_name) IN
 (('sys_user','idx_locked_until'),('sys_audit_log','idx_user_module_action_created')))
 OR EXISTS(SELECT 1 FROM information_schema.check_constraints WHERE constraint_schema=DATABASE()
 AND constraint_name='chk_sys_role_subject_code')`

const rollbackConflict = `SELECT EXISTS(SELECT 1 FROM sys_notification) OR EXISTS(SELECT 1 FROM sys_notification_read)
 OR EXISTS(SELECT 1 FROM sys_export_task) OR EXISTS(SELECT 1 FROM sys_file_upload_intent)
 OR EXISTS(SELECT 1 FROM ai_connection) OR EXISTS(SELECT 1 FROM ai_app) OR EXISTS(SELECT 1 FROM ai_app_role)
 OR EXISTS(SELECT 1 FROM ai_thread) OR EXISTS(SELECT 1 FROM ai_call)
 OR EXISTS(SELECT 1 FROM sys_user WHERE failed_login_count<>0 OR locked_until IS NOT NULL)
 OR EXISTS(SELECT 1 FROM sys_audit_log WHERE dept_id IS NOT NULL)
 OR EXISTS(SELECT 1 FROM sys_role WHERE CAST(read_data_scope AS BINARY)<>'INHERIT'
 OR CAST(write_data_scope AS BINARY)<>'INHERIT' OR CAST(export_data_scope AS BINARY)<>'INHERIT')
 OR EXISTS(SELECT 1 FROM tenant_registry WHERE NOT IS_UUID(instance_id) OR SUBSTRING(instance_id,15,1)<>'1')`

// v=2、3 分别记录两个正式版本的菜单与接口身份。v=0 为共用对象，版本 3 只补映射。
// 同号复用的 AI 目录、聊天页与流式接口只核对当前身份。自然键按库排序规则查重。
const seedConflicts = `
WITH args AS (
 SELECT CAST(? AS UNSIGNED) AS cur, CAST(? AS UNSIGNED) AS audit
), scope AS (
 SELECT v,cur,audit,v=0 OR v=cur AS present,NOT audit AND v=cur AS removing
 FROM (VALUES ROW(0),ROW(2),ROW(3)) AS versions(v) CROSS JOIN args
 WHERE NOT audit OR v=cur OR v=0
), menus(v,id,parent,name,kind,path,perm) AS (VALUES
 ROW(3,9001340,9001302,'user_security',3,'','sys:user:security'),
 ROW(0,9001300,0,'system',1,'/sys',''),
 ROW(0,9001360,0,'app',1,'/app',''),
 ROW(0,9001302,9001300,'user',2,'/sys/user',''),
 ROW(0,9001303,9001300,'role',2,'/sys/role',''),
 ROW(0,9001304,9001300,'menu',2,'/sys/menu',''),
 ROW(0,9001306,9001300,'dict',2,'/sys/dict',''),
 ROW(0,9001361,9001360,'app_user',2,'/app/users',''),
 ROW(0,9001362,9001360,'app_membership',2,'/app/memberships',''),
 ROW(2,9001400,0,'ai',1,'/ai',''),
 ROW(2,9001401,9001400,'ai_chat',2,'/ai/chat',''),
 ROW(2,9001402,9001401,'ai_conversation_create',3,'','sys:ai:conversation:create'),
 ROW(2,9001403,9001401,'ai_message_send',3,'','sys:ai:message:send'),
 ROW(2,9001404,9001401,'ai_conversation_delete',3,'','sys:ai:conversation:delete'),
 ROW(2,9001405,9001401,'ai_conversation_list',3,'','sys:ai:conversation:list'),
 ROW(2,9001410,9001400,'ai_workflow',2,'/ai/workflows',''),
 ROW(2,9001411,9001410,'ai_workflow_list',3,'','sys:ai:workflow:list'),
 ROW(2,9001412,9001410,'ai_workflow_create',3,'','sys:ai:workflow:create'),
 ROW(2,9001413,9001410,'ai_workflow_edit',3,'','sys:ai:workflow:edit'),
 ROW(2,9001414,9001410,'ai_workflow_delete',3,'','sys:ai:workflow:delete'),
 ROW(2,9001415,9001410,'ai_workflow_run',3,'','sys:ai:workflow:run'),
 ROW(2,9001420,9001400,'ai_task',2,'/ai/tasks',''),
 ROW(2,9001421,9001420,'ai_task_list',3,'','sys:ai:task:list'),
 ROW(2,9001422,9001420,'ai_task_approve',3,'','sys:ai:task:approve'),
 ROW(2,9001423,9001420,'ai_task_reject',3,'','sys:ai:task:reject'),
 ROW(2,9001424,9001420,'ai_task_cancel',3,'','sys:ai:task:cancel'),
 ROW(2,9001425,9001420,'ai_task_feedback',3,'','sys:ai:task:feedback'),
 ROW(2,9001430,9001400,'ai_tool',2,'/ai/tools',''),
 ROW(2,9001431,9001430,'ai_tool_list',3,'','sys:ai:tool:list'),
 ROW(2,9001440,9001400,'ai_kb',2,'/ai/knowledge',''),
 ROW(2,9001441,9001440,'ai_kb_list',3,'','sys:ai:kb:list'),
 ROW(2,9001442,9001440,'ai_kb_create',3,'','sys:ai:kb:create'),
 ROW(2,9001443,9001440,'ai_kb_edit',3,'','sys:ai:kb:edit'),
 ROW(2,9001444,9001440,'ai_kb_delete',3,'','sys:ai:kb:delete'),
 ROW(2,9001445,9001440,'ai_kb_review',3,'','sys:ai:kb:review'),
 ROW(2,9001446,9001440,'ai_kb_evaluate',3,'','sys:ai:kb:evaluate'),
 ROW(2,9001450,9001400,'ai_usage',2,'/ai/usage',''),
 ROW(2,9001451,9001450,'ai_usage_read',3,'','sys:ai:usage:read'),
 ROW(2,9001452,9001450,'ai_usage_admin',3,'','sys:ai:usage:admin'),
 ROW(2,9001453,9001450,'ai_usage_manage',3,'','sys:ai:usage:manage'),
 ROW(3,9001400,0,'ai',1,'/ai',''),
 ROW(3,9001401,9001400,'ai_chat',2,'/ai/chat',''),
 ROW(3,9001500,9001401,'ai_chat_use',3,'','ai:chat:use'),
 ROW(3,9001501,9001400,'ai_apps',2,'/ai/apps',''),
 ROW(3,9001502,9001501,'ai_app_list',3,'','ai:app:list'),
 ROW(3,9001503,9001501,'ai_app_save',3,'','ai:app:save'),
 ROW(3,9001504,9001501,'ai_app_delete',3,'','ai:app:delete'),
 ROW(3,9001505,9001501,'ai_app_grant',3,'','ai:app:grant'),
 ROW(3,9001506,9001501,'ai_app_test',3,'','ai:app:test'),
 ROW(3,9001507,9001400,'ai_calls',2,'/ai/calls',''),
 ROW(3,9001508,9001507,'ai_call_list',3,'','ai:call:list'),
 ROW(3,9001470,9001300,'notification_center',2,'/sys/notifications',''),
 ROW(3,9001471,9001470,'notification_manage',3,'','sys:notification:manage'),
 ROW(3,9001473,9001470,'export_manage',3,'','sys:export:manage'),
 ROW(2,9001463,9001300,'permission_check',2,'/sys/permission-check','')
), apis(v,id,method,path,menu_id) AS (VALUES
 ROW(3,144,'GET','/v1/sys/auth/security-events',0),
 ` + restoredRoutes + `,
 ` + addedProtectedRoutes + `,
 ROW(0,33,'GET','/v1/sys/app/membership-plans',9001362),
 ROW(0,38,'GET','/v1/sys/app/users/:id',9001361),
 ROW(0,58,'GET','/v1/sys/dict/code/:code',9001306),
 ROW(0,66,'GET','/v1/sys/menu/:id',9001304),
 ROW(0,72,'GET','/v1/sys/menu/tree',9001304),
 ROW(0,76,'GET','/v1/sys/role/:id',9001303),
 ROW(0,89,'GET','/v1/sys/user/:id',9001302),
 ROW(3,148,'GET','/v1/sys/notification/my',0),
 ROW(3,149,'POST','/v1/sys/notification/my/read',0)
), menu_plan AS (
 SELECT m.*,s.present,s.removing
 FROM menus m JOIN scope s USING(v) WHERE s.present OR m.id NOT IN (9001400,9001401)
), api_plan AS (
 SELECT a.*,s.present,s.removing,s.audit,s.cur FROM apis a JOIN scope s USING(v)
 WHERE s.present OR a.id<>95
)
SELECT 'sys_menu.id' AS field, p.id, '主键已占用、缺失或菜单身份不符' AS reason
FROM menu_plan p LEFT JOIN sys_menu m ON m.id=p.id
WHERE IF(p.present,
 m.id IS NULL OR m.deleted_at IS NOT NULL OR m.parent_id<>p.parent OR m.type<>p.kind
 OR CAST(m.name AS BINARY)<>p.name OR CAST(m.path AS BINARY)<>p.path OR CAST(m.perm_code AS BINARY)<>p.perm
 OR (p.v<>0 AND m.type=2 AND CAST(m.component AS BINARY)<>p.name),
 m.id IS NOT NULL)
UNION ALL
SELECT 'sys_menu.id',p.id,'迁移涉及已停用的菜单或权限，请人工复核'
FROM menu_plan p JOIN sys_menu m ON m.id=p.id
WHERE p.removing AND m.status<>1
UNION ALL
SELECT 'sys_menu.id',m.id,'同名、同路径或同权限码的菜单占用其他主键'
FROM menu_plan p JOIN sys_menu m ON m.id<>p.id AND m.deleted_at IS NULL AND
 (m.name=p.name OR (p.path<>'' AND m.path=p.path) OR (p.perm<>'' AND m.perm_code=p.perm))
UNION ALL
SELECT 'sys_api.id',p.id,'主键已占用、缺失或接口方法与路径不符'
FROM api_plan p LEFT JOIN sys_api a ON a.id=p.id
WHERE IF(p.present,a.id IS NULL OR CAST(a.method AS BINARY)<>p.method OR CAST(a.path AS BINARY)<>p.path,a.id IS NOT NULL)
UNION ALL
SELECT 'sys_api.id',a.id,'同方法和路径的接口占用其他主键'
FROM api_plan p JOIN sys_api a ON a.id<>p.id AND a.path=p.path AND a.method=p.method
UNION ALL
SELECT 'sys_permission.api_id',p.id,'缺少框架菜单映射'
FROM api_plan p WHERE p.present AND (p.v<>0 OR p.cur=3) AND p.menu_id<>0 AND NOT EXISTS
 (SELECT 1 FROM sys_permission r WHERE r.api_id=p.id AND r.menu_id=p.menu_id)
UNION ALL
SELECT 'sys_role_menu.menu_id',p.id,'缺少管理员菜单关联'
FROM menu_plan p WHERE p.present AND p.v<>0 AND NOT EXISTS
 (SELECT 1 FROM sys_role_menu r WHERE r.menu_id=p.id AND r.role_id=1)
UNION ALL
SELECT 'sys_role_menu.menu_id',p.id,'存在额外角色关联'
FROM menu_plan p JOIN sys_role_menu r ON r.menu_id=p.id
WHERE NOT p.present OR (p.removing AND r.role_id<>1)
UNION ALL
SELECT 'sys_permission.api_id',p.id,'存在额外菜单授权'
FROM api_plan p JOIN sys_permission r ON r.api_id=p.id
WHERE NOT p.present OR (p.removing AND (p.menu_id=0 OR r.menu_id<>p.menu_id))
 OR (p.v=0 AND p.cur=2 AND NOT p.audit AND r.menu_id=p.menu_id)
UNION ALL
SELECT 'sys_permission.menu_id',p.id,'存在额外接口授权'
FROM menu_plan p JOIN sys_permission r ON r.menu_id=p.id
WHERE NOT p.present OR (p.removing AND NOT EXISTS
 (SELECT 1 FROM api_plan a WHERE a.id=r.api_id AND a.menu_id=p.id))
UNION ALL
SELECT 'sys_menu.parent_id',p.id,'存在额外下级菜单'
FROM menu_plan p JOIN sys_menu m ON m.parent_id=p.id
WHERE NOT p.present OR (p.removing AND NOT EXISTS
 (SELECT 1 FROM menu_plan c WHERE c.id=m.id AND c.parent=p.id))
ORDER BY field,id LIMIT 50`
