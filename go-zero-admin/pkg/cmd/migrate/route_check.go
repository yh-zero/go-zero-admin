package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"go-zero-admin/pkg/casbinauth"
)

// 复核迁移后可用的受保护接口，避免自定义通配策略意外扩大授权。
func checkRouteTransition(ctx context.Context, db *sql.DB, upgrade bool) error {
	var valid bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sys_role WHERE id=1 AND CAST(code AS BINARY)='super_admin' AND deleted_at IS NULL)
 AND EXISTS(SELECT 1 FROM sys_policy_state WHERE id=1)`).Scan(&valid); err != nil || !valid {
		return errors.New("无法确认超级管理员角色或权限版本，请核对 sys_role.id=1 和 sys_policy_state.id=1")
	}
	// 按路由与方法合并重复角色策略，再使用实际匹配器核对通配符。
	routes := addedProtectedRoutes
	if !upgrade {
		routes = restoredRoutes
	}
	rows, err := db.QueryContext(ctx, `WITH routes(v,id,method,path,menu_id) AS (VALUES `+routes+`),
 policies AS (
 SELECT MIN(id) AS id,CAST(v2 AS BINARY) AS pattern,v3 FROM casbin_rule
 WHERE ptype='p' AND CAST(v0 AS BINARY)<>'super_admin' GROUP BY CAST(v2 AS BINARY),v3
 )
 SELECT p.id,p.pattern,r.path FROM policies p JOIN routes r ON (p.v3='*' OR p.v3=r.method)`)
	if err != nil {
		return errors.New("无法核对接口授权")
	}
	defer rows.Close()
	for rows.Next() {
		var id uint64
		var pattern, path string
		if err = rows.Scan(&id, &pattern, &path); err != nil {
			return errors.New("无法读取接口授权")
		}
		if strings.HasPrefix(pattern, "/v1/sys/ai/") || casbinauth.MatchPolicyPath(path, pattern) {
			return fmt.Errorf("casbin_rule.id=%d 存在自定义接口授权，请在升级或回退前核实", id)
		}
	}
	if rows.Err() != nil {
		return errors.New("未能完整核对接口授权")
	}
	return nil
}

const addedProtectedRoutes = `
 ROW(3,145,'GET','/v1/sys/user/:id/security-events',9001340),
 ROW(3,146,'POST','/v1/sys/user/:id/security/unlock',9001340),
 ROW(3,147,'POST','/v1/sys/user/:id/security/revoke-sessions',9001340),
 ROW(3,150,'GET','/v1/sys/notification',9001471),
 ROW(3,151,'POST','/v1/sys/notification',9001471),
 ROW(3,152,'POST','/v1/sys/notification/:id/offline',9001471),
 ROW(3,153,'POST','/v1/sys/export/tasks',9001473),
 ROW(3,154,'GET','/v1/sys/export/tasks',9001473),
 ROW(3,155,'GET','/v1/sys/export/tasks/:id',9001473),
 ROW(3,156,'GET','/v1/sys/export/tasks/:id/download',9001473),
 ROW(3,95,'POST','/v1/sys/ai/messages/stream',9001500),
 ROW(3,201,'GET','/v1/sys/ai/workspace',9001500),
 ROW(3,202,'GET','/v1/sys/ai/threads',9001500),
 ROW(3,203,'GET','/v1/sys/ai/threads/:id',9001500),
 ROW(3,204,'GET','/v1/sys/ai/requests/:request_id',9001500),
 ROW(3,205,'GET','/v1/sys/ai/apps',9001502),
 ROW(3,206,'GET','/v1/sys/ai/options',9001502),
 ROW(3,207,'POST','/v1/sys/ai/apps',9001503),
 ROW(3,208,'PUT','/v1/sys/ai/apps/:id',9001503),
 ROW(3,209,'DELETE','/v1/sys/ai/apps/:id',9001504),
 ROW(3,210,'PUT','/v1/sys/ai/apps/:id/roles',9001505),
 ROW(3,211,'POST','/v1/sys/ai/apps/:id/test',9001506),
 ROW(3,212,'GET','/v1/sys/ai/calls',9001508),
 ROW(3,213,'GET','/v1/sys/ai/connections',9001502),
 ROW(3,214,'POST','/v1/sys/ai/connections',9001503),
 ROW(3,215,'PUT','/v1/sys/ai/connections/:id',9001503),
 ROW(3,216,'DELETE','/v1/sys/ai/connections/:id',9001504),
 ROW(3,217,'GET','/v1/sys/ai/resources',9001502)`

const restoredRoutes = `
 ROW(2,143,'POST','/v1/sys/permission/check',9001463),
 ROW(2,12,'GET','/v1/sys/ai/conversations',0),
 ROW(2,13,'POST','/v1/sys/ai/conversations',0),
 ROW(2,14,'DELETE','/v1/sys/ai/conversations/:id',0),
 ROW(2,15,'GET','/v1/sys/ai/conversations/:id',0),
 ROW(2,17,'GET','/v1/sys/ai/tasks',0),
 ROW(2,18,'GET','/v1/sys/ai/tasks/:id',0),
 ROW(2,19,'POST','/v1/sys/ai/tasks/:id/approve',0),
 ROW(2,20,'POST','/v1/sys/ai/tasks/:id/reject',0),
 ROW(2,21,'GET','/v1/sys/ai/tools',0),
 ROW(2,22,'GET','/v1/sys/ai/workflows',0),
 ROW(2,23,'POST','/v1/sys/ai/workflows',0),
 ROW(2,24,'DELETE','/v1/sys/ai/workflows/:id',0),
 ROW(2,25,'GET','/v1/sys/ai/workflows/:id',0),
 ROW(2,26,'PUT','/v1/sys/ai/workflows/:id',0),
 ROW(2,27,'POST','/v1/sys/ai/workflows/:id/run',0),
 ROW(2,95,'POST','/v1/sys/ai/messages/stream',0),
 ROW(2,96,'GET','/v1/sys/ai/kbs',0),
 ROW(2,97,'POST','/v1/sys/ai/kbs',0),
 ROW(2,98,'GET','/v1/sys/ai/kbs/:id',0),
 ROW(2,99,'PUT','/v1/sys/ai/kbs/:id',0),
 ROW(2,100,'DELETE','/v1/sys/ai/kbs/:id',0),
 ROW(2,101,'GET','/v1/sys/ai/kbs/:id/docs',0),
 ROW(2,102,'POST','/v1/sys/ai/kbs/:id/docs',0),
 ROW(2,103,'DELETE','/v1/sys/ai/kbs/:id/docs/:doc_id',0),
 ROW(2,104,'POST','/v1/sys/ai/kbs/:id/docs/:doc_id/retry',0),
 ROW(2,105,'POST','/v1/sys/ai/kbs/:id/search',0),
 ROW(2,106,'PUT','/v1/sys/ai/conversations/:id',0),
 ROW(2,107,'PUT','/v1/sys/ai/conversations/:id/messages/:message_id/feedback',0),
 ROW(2,108,'POST','/v1/sys/ai/tasks/:id/cancel',0),
 ROW(2,109,'GET','/v1/sys/ai/kbs/:id/docs/:doc_id',0),
 ROW(2,110,'PUT','/v1/sys/ai/kbs/:id/docs/:doc_id',0),
 ROW(2,111,'POST','/v1/sys/ai/tasks/run',0),
 ROW(2,112,'GET','/v1/sys/ai/kbs/:id/imports',0),
 ROW(2,113,'GET','/v1/sys/ai/kbs/:id/imports/:batch_id',0),
 ROW(2,114,'POST','/v1/sys/ai/kbs/:id/imports/:batch_id/stop',0),
 ROW(2,115,'GET','/v1/sys/ai/tasks/:id/feedback',0),
 ROW(2,116,'PUT','/v1/sys/ai/tasks/:id/feedback',0),
 ROW(2,117,'GET','/v1/sys/ai/kbs/:id/feedback',0),
 ROW(2,118,'GET','/v1/sys/ai/kbs/:id/feedback/:feedback_id',0),
 ROW(2,119,'PUT','/v1/sys/ai/kbs/:id/feedback/:feedback_id/review',0),
 ROW(2,120,'GET','/v1/sys/ai/kbs/:id/evaluation-datasets',0),
 ROW(2,121,'POST','/v1/sys/ai/kbs/:id/evaluations',0),
 ROW(2,122,'GET','/v1/sys/ai/kbs/:id/evaluations',0),
 ROW(2,123,'GET','/v1/sys/ai/kbs/:id/evaluations/:evaluation_id',0),
 ROW(2,124,'POST','/v1/sys/ai/kbs/:id/evaluations/:evaluation_id/stop',0),
 ROW(2,125,'GET','/v1/sys/ai/workflows/:id/revisions',0),
 ROW(2,126,'GET','/v1/sys/ai/workflows/:id/revisions/:revision',0),
 ROW(2,127,'POST','/v1/sys/ai/workflows/:id/revisions/:revision/restore',0),
 ROW(2,128,'GET','/v1/sys/ai/usage/summary',0),
 ROW(2,129,'GET','/v1/sys/ai/usage/calls',0),
 ROW(2,130,'GET','/v1/sys/ai/usage/policy',0),
 ROW(2,131,'GET','/v1/sys/ai/usage/admin/summary',0),
 ROW(2,132,'GET','/v1/sys/ai/usage/admin/calls',0),
 ROW(2,133,'GET','/v1/sys/ai/usage/admin/policies',0),
 ROW(2,134,'PUT','/v1/sys/ai/usage/admin/policies/:user_id',0)`
