package main

import (
	"context"
	"errors"
	"fmt"
)

// 3–7、15、16 版按固定主键写菜单、接口及授权。只检查本次迁移要触及的对象，
// 已经升级的库可单独执行 audit 核对当前版本应保留的种子。
func checkSeeds(ctx context.Context, dsn string, start, target uint, audit bool) error {
	changeAI := min(start, target) < 15 && max(start, target) >= 15
	changeConnections := min(start, target) < 16 && max(start, target) >= 16
	if !audit && (start == target || min(start, target) >= 7 && !changeAI && !changeConnections) {
		return nil
	}
	db, err := openPreflightDB(dsn)
	if err != nil {
		return errors.New("无法读取种子核对配置")
	}
	defer db.Close()
	if changeConnections {
		var conflict bool
		if target >= 16 {
			if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM information_schema.tables
 WHERE table_schema=DATABASE() AND table_name='ai_connection') OR EXISTS(SELECT 1 FROM information_schema.columns
 WHERE table_schema=DATABASE() AND table_name='ai_app' AND column_name IN ('connection_id','input_config'))
 OR EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=DATABASE() AND table_name='ai_thread' AND column_name='upstream_user')
 OR EXISTS(SELECT 1 FROM information_schema.statistics WHERE table_schema=DATABASE()
 AND table_name='ai_app' AND index_name='idx_app_connection')`).Scan(&conflict); err != nil || conflict {
				return errors.New("版本 16 的 AI 连接表、字段或索引已占用或无法核对")
			}
		} else if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ai_connection)
 OR EXISTS(SELECT 1 FROM ai_app WHERE connection_id<>0 OR input_config IS NOT NULL)
 OR EXISTS(SELECT 1 FROM ai_thread WHERE upstream_user<>'')`).Scan(&conflict); err != nil || conflict {
			return errors.New("AI 连接或参数非空或无法核对，拒绝回退版本 16")
		}
	}
	if changeAI {
		if err := checkAITransition(ctx, db, target >= 15); err != nil {
			return err
		}
	}
	rows, err := db.QueryContext(ctx, seedConflicts, start, target, audit)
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

// 固定历史身份，避免用随版本演进的初始化数据推断旧记录归属。
// 版本 4 只补映射，菜单与接口本来就应存在。版本 6 移动导出任务并删除独立入口，版本 7 删除权限诊断。
// v=0 表示第 4 版补映射、第 15 版删除的旧 AI 种子。两版共用的目录、聊天页与流式接口只查当前身份。
// 自然键按库排序规则查重，已占用主键的身份按原始值精确比较。
const seedConflicts = `
WITH args AS (
 SELECT CAST(? AS UNSIGNED) AS cur, CAST(? AS UNSIGNED) AS dest, CAST(? AS UNSIGNED) AS audit
), steps(v) AS (VALUES ROW(3),ROW(4),ROW(5),ROW(7),ROW(15),ROW(16)),
scope AS (
 SELECT v,cur,dest,audit,
   IF(v=7,cur<7,v=4 OR cur>=v) AS present,
   IF(v=7,dest>=7,v<>4 AND dest<v) AS removing
 FROM steps CROSS JOIN args
 WHERE (audit AND IF(v=7,cur<7,cur>=v))
    OR (v>LEAST(cur,dest) AND v<=GREATEST(cur,dest))
    OR (v=5 AND LEAST(cur,dest)<6 AND GREATEST(cur,dest)>=6)
 UNION ALL
 SELECT 0,cur,dest,audit,cur<15,dest>=15 FROM args
 WHERE (audit AND cur>=4 AND cur<15)
    OR (LEAST(cur,dest)<4 AND GREATEST(cur,dest)>=4)
    OR (LEAST(cur,dest)<15 AND GREATEST(cur,dest)>=15)
), menus(v,id,parent,name,kind,path,perm) AS (VALUES
 ROW(3,9001340,9001302,'user_security',3,'','sys:user:security'),
 ROW(4,9001302,9001300,'user',2,'/sys/user',''),
 ROW(4,9001303,9001300,'role',2,'/sys/role',''),
 ROW(4,9001304,9001300,'menu',2,'/sys/menu',''),
 ROW(4,9001306,9001300,'dict',2,'/sys/dict',''),
 ROW(4,9001361,9001360,'app_user',2,'/app/users',''),
 ROW(4,9001362,9001360,'app_membership',2,'/app/memberships',''),
 ROW(0,9001400,0,'ai',1,'/ai',''),
 ROW(0,9001401,9001400,'ai_chat',2,'/ai/chat',''),
 ROW(0,9001402,9001401,'ai_conversation_create',3,'','sys:ai:conversation:create'),
 ROW(0,9001403,9001401,'ai_message_send',3,'','sys:ai:message:send'),
 ROW(0,9001404,9001401,'ai_conversation_delete',3,'','sys:ai:conversation:delete'),
 ROW(0,9001405,9001401,'ai_conversation_list',3,'','sys:ai:conversation:list'),
 ROW(0,9001410,9001400,'ai_workflow',2,'/ai/workflows',''),
 ROW(0,9001411,9001410,'ai_workflow_list',3,'','sys:ai:workflow:list'),
 ROW(0,9001412,9001410,'ai_workflow_create',3,'','sys:ai:workflow:create'),
 ROW(0,9001413,9001410,'ai_workflow_edit',3,'','sys:ai:workflow:edit'),
 ROW(0,9001414,9001410,'ai_workflow_delete',3,'','sys:ai:workflow:delete'),
 ROW(0,9001415,9001410,'ai_workflow_run',3,'','sys:ai:workflow:run'),
 ROW(0,9001420,9001400,'ai_task',2,'/ai/tasks',''),
 ROW(0,9001421,9001420,'ai_task_list',3,'','sys:ai:task:list'),
 ROW(0,9001422,9001420,'ai_task_approve',3,'','sys:ai:task:approve'),
 ROW(0,9001423,9001420,'ai_task_reject',3,'','sys:ai:task:reject'),
 ROW(0,9001424,9001420,'ai_task_cancel',3,'','sys:ai:task:cancel'),
 ROW(0,9001425,9001420,'ai_task_feedback',3,'','sys:ai:task:feedback'),
 ROW(0,9001430,9001400,'ai_tool',2,'/ai/tools',''),
 ROW(0,9001431,9001430,'ai_tool_list',3,'','sys:ai:tool:list'),
 ROW(0,9001440,9001400,'ai_kb',2,'/ai/knowledge',''),
 ROW(0,9001441,9001440,'ai_kb_list',3,'','sys:ai:kb:list'),
 ROW(0,9001442,9001440,'ai_kb_create',3,'','sys:ai:kb:create'),
 ROW(0,9001443,9001440,'ai_kb_edit',3,'','sys:ai:kb:edit'),
 ROW(0,9001444,9001440,'ai_kb_delete',3,'','sys:ai:kb:delete'),
 ROW(0,9001445,9001440,'ai_kb_review',3,'','sys:ai:kb:review'),
 ROW(0,9001446,9001440,'ai_kb_evaluate',3,'','sys:ai:kb:evaluate'),
 ROW(0,9001450,9001400,'ai_usage',2,'/ai/usage',''),
 ROW(0,9001451,9001450,'ai_usage_read',3,'','sys:ai:usage:read'),
 ROW(0,9001452,9001450,'ai_usage_admin',3,'','sys:ai:usage:admin'),
 ROW(0,9001453,9001450,'ai_usage_manage',3,'','sys:ai:usage:manage'),
 ROW(15,9001400,0,'ai',1,'/ai',''),
 ROW(15,9001401,9001400,'ai_chat',2,'/ai/chat',''),
 ROW(15,9001500,9001401,'ai_chat_use',3,'','ai:chat:use'),
 ROW(15,9001501,9001400,'ai_apps',2,'/ai/apps',''),
 ROW(15,9001502,9001501,'ai_app_list',3,'','ai:app:list'),
 ROW(15,9001503,9001501,'ai_app_save',3,'','ai:app:save'),
 ROW(15,9001504,9001501,'ai_app_delete',3,'','ai:app:delete'),
 ROW(15,9001505,9001501,'ai_app_grant',3,'','ai:app:grant'),
 ROW(15,9001506,9001501,'ai_app_test',3,'','ai:app:test'),
 ROW(15,9001507,9001400,'ai_calls',2,'/ai/calls',''),
 ROW(15,9001508,9001507,'ai_call_list',3,'','ai:call:list'),
 ROW(5,9001470,9001300,'notification_center',2,'/sys/notifications',''),
 ROW(5,9001471,9001470,'notification_manage',3,'','sys:notification:manage'),
 ROW(5,9001472,9001300,'export_center',2,'/sys/exports',''),
 ROW(5,9001473,9001472,'export_manage',3,'','sys:export:manage'),
 ROW(7,9001463,9001300,'permission_check',2,'/sys/permission-check','')
), apis(v,id,method,path,menu_id) AS (VALUES
 ROW(3,144,'GET','/v1/sys/auth/security-events',0),
 ROW(3,145,'GET','/v1/sys/user/:id/security-events',9001340),
 ROW(3,146,'POST','/v1/sys/user/:id/security/unlock',9001340),
 ROW(3,147,'POST','/v1/sys/user/:id/security/revoke-sessions',9001340),
 ` + legacyAIRoutes + `,
 ` + gatewayRoutes + `,
 ROW(16,213,'GET','/v1/sys/ai/connections',9001502),
 ROW(16,214,'POST','/v1/sys/ai/connections',9001503),
 ROW(16,215,'PUT','/v1/sys/ai/connections/:id',9001503),
 ROW(16,216,'DELETE','/v1/sys/ai/connections/:id',9001504),
 ROW(16,217,'GET','/v1/sys/ai/resources',9001502),
 ROW(4,33,'GET','/v1/sys/app/membership-plans',9001362),
 ROW(4,38,'GET','/v1/sys/app/users/:id',9001361),
 ROW(4,58,'GET','/v1/sys/dict/code/:code',9001306),
 ROW(4,66,'GET','/v1/sys/menu/:id',9001304),
 ROW(4,72,'GET','/v1/sys/menu/tree',9001304),
 ROW(4,76,'GET','/v1/sys/role/:id',9001303),
 ROW(4,89,'GET','/v1/sys/user/:id',9001302),
 ROW(5,148,'GET','/v1/sys/notification/my',0),
 ROW(5,149,'POST','/v1/sys/notification/my/read',0),
 ROW(5,150,'GET','/v1/sys/notification',9001471),
 ROW(5,151,'POST','/v1/sys/notification',9001471),
 ROW(5,152,'POST','/v1/sys/notification/:id/offline',9001471),
 ROW(5,153,'POST','/v1/sys/export/tasks',9001473),
 ROW(5,154,'GET','/v1/sys/export/tasks',9001473),
 ROW(5,155,'GET','/v1/sys/export/tasks/:id',9001473),
 ROW(5,156,'GET','/v1/sys/export/tasks/:id/download',9001473),
 ROW(7,143,'POST','/v1/sys/permission/check',9001463)
), menu_plan AS (
 SELECT m.*,s.audit,IF(m.id=9001473 AND s.cur>=6,9001470,m.parent) AS original_parent,
   IF(m.id=9001472,s.cur=5,s.present) AS required_now,
   (m.id=9001473 AND (s.cur<6)<>(s.dest<6)) AS moving_export,
   IF(m.id=9001472,s.dest<>5,s.removing) AS dropping
 FROM menus m JOIN scope s USING(v) WHERE NOT (s.audit AND m.id=9001472 AND s.cur>=6)
 AND (s.present OR m.id NOT IN (9001400,9001401))
), api_plan AS (
 SELECT a.*,s.present,s.removing,s.audit FROM apis a JOIN scope s USING(v)
 WHERE s.present OR a.id<>95
)
SELECT 'sys_menu.id' AS field, p.id, '主键已占用、缺失或菜单身份不符' AS reason
FROM menu_plan p LEFT JOIN sys_menu m ON m.id=p.id
WHERE IF(p.required_now,
 m.id IS NULL OR m.deleted_at IS NOT NULL OR m.parent_id<>p.original_parent OR m.type<>p.kind
 OR CAST(m.name AS BINARY)<>p.name OR CAST(m.path AS BINARY)<>p.path OR CAST(m.perm_code AS BINARY)<>p.perm
 OR (p.v IN (0,15) AND m.type=2 AND CAST(m.component AS BINARY)<>p.name),
 m.id IS NOT NULL)
UNION ALL
SELECT 'sys_menu.id',p.id,'跨版本 6 将重新启用已停用的导出权限，请人工复核角色授权'
FROM menu_plan p JOIN sys_menu m ON m.id=p.id
WHERE p.moving_export AND p.required_now AND m.status<>1
UNION ALL
SELECT 'sys_menu.id',p.id,'迁移将覆盖已停用的 AI 菜单或权限，请人工复核'
FROM menu_plan p JOIN sys_menu m ON m.id=p.id
WHERE p.v IN (0,15) AND p.dropping AND m.status<>1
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
FROM api_plan p WHERE p.audit AND p.menu_id<>0 AND NOT EXISTS
 (SELECT 1 FROM sys_permission r WHERE r.api_id=p.id AND r.menu_id=p.menu_id)
UNION ALL
SELECT 'sys_role_menu.menu_id',p.id,'缺少管理员菜单关联'
FROM menu_plan p WHERE p.audit AND p.v<>4 AND NOT EXISTS
 (SELECT 1 FROM sys_role_menu r WHERE r.menu_id=p.id AND r.role_id=1)
UNION ALL
SELECT 'sys_role_menu.menu_id',p.id,'存在额外角色关联'
FROM menu_plan p JOIN sys_role_menu r ON r.menu_id=p.id
WHERE NOT p.required_now OR (p.dropping AND r.role_id<>1)
UNION ALL
SELECT 'sys_permission.api_id',p.id,'存在额外菜单授权'
FROM api_plan p JOIN sys_permission r ON r.api_id=p.id
WHERE NOT p.present OR (p.removing AND r.menu_id<>p.menu_id)
UNION ALL
SELECT 'sys_permission.menu_id',p.id,'存在额外接口授权'
FROM menu_plan p JOIN sys_permission r ON r.menu_id=p.id
WHERE NOT p.required_now OR (p.dropping AND NOT EXISTS
 (SELECT 1 FROM api_plan a WHERE a.id=r.api_id AND a.menu_id=p.id))
UNION ALL
SELECT 'sys_menu.parent_id',p.id,'存在额外下级菜单'
FROM menu_plan p JOIN sys_menu m ON m.parent_id=p.id
WHERE NOT p.required_now OR (p.dropping AND NOT EXISTS
 (SELECT 1 FROM menu_plan c WHERE c.id=m.id AND c.original_parent=p.id))
ORDER BY field,id LIMIT 50`
