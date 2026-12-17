package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"go-zero-admin/pkg/casbinauth"
)

// 版本 15 同时替换菜单和路由。只更换默认授权，二开规则与已有应用数据都交由管理员处理。
func checkAITransition(ctx context.Context, db *sql.DB, upgrade bool) error {
	var valid bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sys_role WHERE id=1 AND CAST(code AS BINARY)='super_admin' AND deleted_at IS NULL)
 AND EXISTS(SELECT 1 FROM sys_policy_state WHERE id=1)`).Scan(&valid); err != nil || !valid {
		return errors.New("无法确认超级管理员角色或权限版本，请核对 sys_role.id=1 和 sys_policy_state.id=1")
	}
	var occupied bool
	if upgrade {
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM information_schema.tables WHERE table_schema=DATABASE()
 AND table_name IN ('ai_app','ai_app_role','ai_thread','ai_call'))`).Scan(&occupied); err != nil || occupied {
			return errors.New("版本 15 的 AI 表名已占用或无法核对，请检查 ai_app、ai_app_role、ai_thread、ai_call")
		}
	} else if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ai_app) OR EXISTS(SELECT 1 FROM ai_app_role)
 OR EXISTS(SELECT 1 FROM ai_thread) OR EXISTS(SELECT 1 FROM ai_call)`).Scan(&occupied); err != nil || occupied {
		return errors.New("AI 应用表非空或无法核对，拒绝回退版本 15")
	}

	// 按路由与方法合并重复角色策略，再使用实际匹配器核对通配符。
	routes := gatewayRoutes
	if !upgrade {
		routes = legacyAIRoutes
	}
	rows, err := db.QueryContext(ctx, `WITH routes(v,id,method,path,menu_id) AS (VALUES `+routes+`),
 policies AS (
 SELECT MIN(id) AS id,CAST(v2 AS BINARY) AS pattern,v3 FROM casbin_rule
 WHERE ptype='p' AND CAST(v0 AS BINARY)<>'super_admin' GROUP BY CAST(v2 AS BINARY),v3
 )
 SELECT p.id,p.pattern,r.path FROM policies p JOIN routes r ON (p.v3='*' OR p.v3=r.method)`)
	if err != nil {
		return errors.New("无法核对 AI 接口授权")
	}
	defer rows.Close()
	for rows.Next() {
		var id uint64
		var pattern, path string
		if err = rows.Scan(&id, &pattern, &path); err != nil {
			return errors.New("无法读取 AI 接口授权")
		}
		if strings.HasPrefix(pattern, "/v1/sys/ai/") || casbinauth.MatchPolicyPath(path, pattern) {
			return fmt.Errorf("casbin_rule.id=%d 存在自定义 AI 接口授权，请在升级或回退前核实", id)
		}
	}
	if rows.Err() != nil {
		return errors.New("未能完整核对 AI 接口授权")
	}
	return nil
}

const gatewayRoutes = `
 ROW(15,95,'POST','/v1/sys/ai/messages/stream',9001500),
 ROW(15,201,'GET','/v1/sys/ai/workspace',9001500),
 ROW(15,202,'GET','/v1/sys/ai/threads',9001500),
 ROW(15,203,'GET','/v1/sys/ai/threads/:id',9001500),
 ROW(15,204,'GET','/v1/sys/ai/requests/:request_id',9001500),
 ROW(15,205,'GET','/v1/sys/ai/apps',9001502),
 ROW(15,206,'GET','/v1/sys/ai/options',9001502),
 ROW(15,207,'POST','/v1/sys/ai/apps',9001503),
 ROW(15,208,'PUT','/v1/sys/ai/apps/:id',9001503),
 ROW(15,209,'DELETE','/v1/sys/ai/apps/:id',9001504),
 ROW(15,210,'PUT','/v1/sys/ai/apps/:id/roles',9001505),
 ROW(15,211,'POST','/v1/sys/ai/apps/:id/test',9001506),
 ROW(15,212,'GET','/v1/sys/ai/calls',9001508)`

const legacyAIRoutes = `
 ROW(0,12,'GET','/v1/sys/ai/conversations',9001401),
 ROW(0,13,'POST','/v1/sys/ai/conversations',9001401),
 ROW(0,14,'DELETE','/v1/sys/ai/conversations/:id',9001401),
 ROW(0,15,'GET','/v1/sys/ai/conversations/:id',9001401),
 ROW(0,17,'GET','/v1/sys/ai/tasks',9001420),
 ROW(0,18,'GET','/v1/sys/ai/tasks/:id',9001420),
 ROW(0,19,'POST','/v1/sys/ai/tasks/:id/approve',9001422),
 ROW(0,20,'POST','/v1/sys/ai/tasks/:id/reject',9001423),
 ROW(0,21,'GET','/v1/sys/ai/tools',9001430),
 ROW(0,22,'GET','/v1/sys/ai/workflows',9001410),
 ROW(0,23,'POST','/v1/sys/ai/workflows',9001410),
 ROW(0,24,'DELETE','/v1/sys/ai/workflows/:id',9001410),
 ROW(0,25,'GET','/v1/sys/ai/workflows/:id',9001410),
 ROW(0,26,'PUT','/v1/sys/ai/workflows/:id',9001410),
 ROW(0,27,'POST','/v1/sys/ai/workflows/:id/run',9001415),
 ROW(0,95,'POST','/v1/sys/ai/messages/stream',9001403),
 ROW(0,96,'GET','/v1/sys/ai/kbs',9001440),
 ROW(0,97,'POST','/v1/sys/ai/kbs',9001440),
 ROW(0,98,'GET','/v1/sys/ai/kbs/:id',9001440),
 ROW(0,99,'PUT','/v1/sys/ai/kbs/:id',9001440),
 ROW(0,100,'DELETE','/v1/sys/ai/kbs/:id',9001440),
 ROW(0,101,'GET','/v1/sys/ai/kbs/:id/docs',9001440),
 ROW(0,102,'POST','/v1/sys/ai/kbs/:id/docs',9001440),
 ROW(0,103,'DELETE','/v1/sys/ai/kbs/:id/docs/:doc_id',9001440),
 ROW(0,104,'POST','/v1/sys/ai/kbs/:id/docs/:doc_id/retry',9001440),
 ROW(0,105,'POST','/v1/sys/ai/kbs/:id/search',9001440),
 ROW(0,106,'PUT','/v1/sys/ai/conversations/:id',9001401),
 ROW(0,107,'PUT','/v1/sys/ai/conversations/:id/messages/:message_id/feedback',9001403),
 ROW(0,108,'POST','/v1/sys/ai/tasks/:id/cancel',9001424),
 ROW(0,109,'GET','/v1/sys/ai/kbs/:id/docs/:doc_id',9001440),
 ROW(0,110,'PUT','/v1/sys/ai/kbs/:id/docs/:doc_id',9001440),
 ROW(0,111,'POST','/v1/sys/ai/tasks/run',9001420),
 ROW(0,112,'GET','/v1/sys/ai/kbs/:id/imports',9001440),
 ROW(0,113,'GET','/v1/sys/ai/kbs/:id/imports/:batch_id',9001440),
 ROW(0,114,'POST','/v1/sys/ai/kbs/:id/imports/:batch_id/stop',9001440),
 ROW(0,115,'GET','/v1/sys/ai/tasks/:id/feedback',9001425),
 ROW(0,116,'PUT','/v1/sys/ai/tasks/:id/feedback',9001425),
 ROW(0,117,'GET','/v1/sys/ai/kbs/:id/feedback',9001445),
 ROW(0,118,'GET','/v1/sys/ai/kbs/:id/feedback/:feedback_id',9001445),
 ROW(0,119,'PUT','/v1/sys/ai/kbs/:id/feedback/:feedback_id/review',9001445),
 ROW(0,120,'GET','/v1/sys/ai/kbs/:id/evaluation-datasets',9001446),
 ROW(0,121,'POST','/v1/sys/ai/kbs/:id/evaluations',9001446),
 ROW(0,122,'GET','/v1/sys/ai/kbs/:id/evaluations',9001446),
 ROW(0,123,'GET','/v1/sys/ai/kbs/:id/evaluations/:evaluation_id',9001446),
 ROW(0,124,'POST','/v1/sys/ai/kbs/:id/evaluations/:evaluation_id/stop',9001446),
 ROW(0,125,'GET','/v1/sys/ai/workflows/:id/revisions',9001410),
 ROW(0,126,'GET','/v1/sys/ai/workflows/:id/revisions/:revision',9001410),
 ROW(0,127,'POST','/v1/sys/ai/workflows/:id/revisions/:revision/restore',9001410),
 ROW(0,128,'GET','/v1/sys/ai/usage/summary',9001451),
 ROW(0,129,'GET','/v1/sys/ai/usage/calls',9001451),
 ROW(0,130,'GET','/v1/sys/ai/usage/policy',9001451),
 ROW(0,131,'GET','/v1/sys/ai/usage/admin/summary',9001452),
 ROW(0,132,'GET','/v1/sys/ai/usage/admin/calls',9001452),
 ROW(0,133,'GET','/v1/sys/ai/usage/admin/policies',9001453),
 ROW(0,134,'PUT','/v1/sys/ai/usage/admin/policies/:user_id',9001453)`
