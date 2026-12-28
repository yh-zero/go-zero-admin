package model

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"go-zero-admin/pkg/casbinauth"
)

var (
	ErrConflict          = errors.New("应用版本或请求状态冲突")
	ErrConnectionChanged = errors.New("连接已变更")
	ErrInvalidRole       = errors.New("授权角色无效")
)

// Store 中的授权、会话和调用状态均直接读库，避免缓存延迟使已撤销授权继续生效。
type Store struct{ db sqlx.SqlConn }

func NewStore(db sqlx.SqlConn) *Store { return &Store{db: db} }

type Scope struct {
	UserId, DeptId int64
	Admin          bool
	Roles          []int64
}

// 使用后台持久化的部门角色与接口策略复核 RPC 权限，不接受客户端传入的角色或管理员标志。
func (s *Store) Authorize(ctx context.Context, user, dept int64, method, path string) (Scope, error) {
	var roles []struct {
		Id      int64  `db:"id"`
		Admin   bool   `db:"admin"`
		Pattern string `db:"pattern"`
	}
	const query = `WITH actor AS (
 SELECT u.id,primary_dept.id AS dept_id FROM sys_user u
 LEFT JOIN sys_dept primary_dept ON primary_dept.id=u.dept_id AND primary_dept.status=1 AND primary_dept.deleted_at IS NULL
 WHERE u.id=? AND u.status=1 AND u.deleted_at IS NULL
), bindings AS (
 SELECT r.id,r.code,g.v2 AS domain,(r.code=CAST('super_admin' AS BINARY) AND g.v2='*') AS admin
 FROM actor u JOIN casbin_rule g ON g.ptype=CAST('g' AS BINARY) AND g.v0=CAST(CONCAT('user:',u.id) AS BINARY)
 AND g.v3='' AND g.v4='' AND g.v5=''
 JOIN sys_role r ON r.code=CAST(g.v1 AS BINARY) AND r.status=1 AND r.deleted_at IS NULL
 WHERE g.v2 IN ('*',CAST(CONCAT('dept:',?) AS BINARY))
), subjects AS (
 SELECT id,code,admin FROM bindings
 UNION ALL SELECT 0,CONCAT('user:',id),0 FROM actor
)
SELECT b.id,b.admin,COALESCE(p.v2,'') AS pattern
 FROM subjects b CROSS JOIN actor u
 LEFT JOIN sys_dept d ON d.id=? AND d.status=1 AND d.deleted_at IS NULL
 LEFT JOIN casbin_rule p ON p.ptype=CAST('p' AS BINARY) AND p.v0=CAST(b.code AS BINARY)
 AND p.v1 IN ('*',CAST(CONCAT('dept:',?) AS BINARY)) AND p.v3 IN ('*',CAST(? AS BINARY))
 AND p.v4='' AND p.v5='' AND (p.v2 LIKE '/v1/sys/ai/%' OR p.v2 LIKE '%*%')
 WHERE (?=0 AND (u.dept_id IS NULL OR EXISTS(SELECT 1 FROM bindings WHERE admin=1)))
 OR (d.id IS NOT NULL AND (u.dept_id=d.id OR EXISTS(SELECT 1 FROM bindings WHERE domain<>'*' OR admin=1)))`
	scope := Scope{UserId: user, DeptId: dept}
	if err := s.db.QueryRowsCtx(ctx, &roles, query, user, dept, dept, dept, method, dept); err != nil {
		return scope, err
	}
	target := "/v1/sys/ai" + path
	seen := make(map[int64]bool)
	allowed := false
	for _, r := range roles {
		if r.Id > 0 && !seen[r.Id] {
			scope.Roles = append(scope.Roles, r.Id)
			seen[r.Id] = true
		}
		scope.Admin = scope.Admin || r.Admin
		if !allowed && r.Pattern != "" {
			allowed = r.Pattern == target || r.Pattern == "/*" || casbinauth.MatchPolicyPath(target, r.Pattern)
		}
	}
	if !allowed {
		return scope, ErrNotFound
	}
	return scope, nil
}

func placeholders(n int) string { return strings.TrimSuffix(strings.Repeat("?,", n), ",") }
func ids(values []int64) []any {
	out := make([]any, len(values))
	for i, id := range values {
		out[i] = id
	}
	return out
}

func (sc Scope) visible() (string, []any) {
	const base = "a.deleted=0 AND a.enabled=1"
	if sc.Admin {
		return base, nil
	}
	if len(sc.Roles) == 0 {
		return "FALSE", nil
	}
	return base + " AND EXISTS(SELECT 1 FROM ai_app_role ar WHERE ar.app_id=a.id AND ar.role_id IN (" + placeholders(len(sc.Roles)) + "))", ids(sc.Roles)
}

type Option struct {
	Id   int64  `db:"id"`
	Name string `db:"name"`
}

func (s *Store) Roles(ctx context.Context) ([]Option, error) {
	var list []Option
	err := s.db.QueryRowsCtx(ctx, &list, "SELECT id,name FROM sys_role WHERE deleted_at IS NULL AND status=1 ORDER BY id")
	return list, err
}

func (s *Store) Workspace(ctx context.Context, sc Scope) ([]BoundApp, error) {
	where, args := sc.visible()
	var list []BoundApp
	err := s.db.QueryRowsPartialCtx(ctx, &list, "SELECT "+boundColumns+boundFrom+where+" ORDER BY a.id", args...)
	return list, err
}

type AppFilter struct {
	Keyword, Platform, Enabled string
	Offset, Limit              int64
}

func (s *Store) Apps(ctx context.Context, f AppFilter) ([]AiApp, []AiAppRole, int64, error) {
	where := " WHERE deleted=0"
	var args []any
	if f.Keyword != "" {
		where += " AND INSTR(name,?)>0"
		args = append(args, f.Keyword)
	}
	if f.Platform != "" {
		where += " AND platform=?"
		args = append(args, f.Platform)
	}
	if f.Enabled != "" {
		where += " AND enabled=?"
		args = append(args, f.Enabled == "true")
	}
	var total int64
	var list []AiApp
	var grants []AiAppRole
	err := s.db.TransactCtx(ctx, func(ctx context.Context, tx sqlx.Session) error {
		if err := tx.QueryRowCtx(ctx, &total, "SELECT COUNT(*) FROM ai_app"+where, args...); err != nil {
			return err
		}
		if total <= f.Offset {
			return nil
		}
		if err := tx.QueryRowsCtx(ctx, &list, "SELECT "+aiAppRows+" FROM ai_app"+where+" ORDER BY id DESC LIMIT ?,?", append(args, f.Offset, f.Limit)...); err != nil {
			return err
		}
		appIds := make([]any, len(list))
		for i, app := range list {
			appIds[i] = app.Id
		}
		if len(appIds) == 0 {
			return nil
		}
		return tx.QueryRowsPartialCtx(ctx, &grants, "SELECT app_id,role_id FROM ai_app_role WHERE app_id IN ("+placeholders(len(list))+") ORDER BY role_id", appIds...)
	})
	return list, grants, total, err
}

func (s *Store) App(ctx context.Context, id int64) (AiApp, error) {
	var app AiApp
	err := s.db.QueryRowCtx(ctx, &app, "SELECT "+aiAppRows+" FROM ai_app WHERE id=? AND deleted=0", id)
	return app, err
}

func changed(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrConflict
	}
	return nil
}

const activeConnection = "SELECT 1 FROM ai_connection WHERE id=? AND version=? AND enabled=1"

func (s *Store) ConnectionCurrent(ctx context.Context, id, version int64) (bool, error) {
	var current bool
	err := s.db.QueryRowCtx(ctx, &current, "SELECT EXISTS("+activeConnection+")", id, version)
	return current, err
}

func (s *Store) Save(ctx context.Context, a AiApp, connectionVersion int64) (int64, error) {
	err := s.db.TransactCtx(ctx, func(ctx context.Context, tx sqlx.Session) error {
		// 元信息请求在事务外完成，在写入前复核同一版本，和删除、轮换互斥。
		if a.ConnectionId != 0 {
			var current int
			if err := tx.QueryRowCtx(ctx, &current, activeConnection+" FOR SHARE", a.ConnectionId, connectionVersion); err != nil {
				if errors.Is(err, ErrNotFound) {
					return ErrConnectionChanged
				}
				return err
			}
		}
		if a.Id == 0 {
			r, err := tx.ExecCtx(ctx, `INSERT INTO ai_app(name,connection_name,connection_id,input_config,platform,kind,external_id,enabled)
 VALUES (?,?,?,?,?,?,?,?)`, a.Name, a.ConnectionName, a.ConnectionId, a.InputConfig, a.Platform, a.Kind, a.ExternalId, a.Enabled)
			if err != nil {
				return err
			}
			a.Id, err = r.LastInsertId()
			return err
		}
		var prev AiApp
		if err := tx.QueryRowCtx(ctx, &prev, "SELECT "+aiAppRows+" FROM ai_app WHERE id=? AND deleted=0 FOR UPDATE", a.Id); err != nil {
			return err
		}
		if err := changed(tx.ExecCtx(ctx, `UPDATE ai_app SET name=?,connection_name=?,connection_id=?,input_config=?,platform=?,kind=?,external_id=?,enabled=?,version=version+1
 WHERE id=? AND version=?`, a.Name, a.ConnectionName, a.ConnectionId, a.InputConfig, a.Platform, a.Kind, a.ExternalId, a.Enabled, a.Id, a.Version)); err != nil {
			return err
		}
		// 切换上游后须重新授权，防止旧角色自动取得另一知识库的访问权。
		if !SameTarget(prev, a) {
			_, err := tx.ExecCtx(ctx, "DELETE FROM ai_app_role WHERE app_id=?", a.Id)
			return err
		}
		return nil
	})
	return a.Id, err
}

func SameTarget(a, b AiApp) bool {
	return a.ConnectionId == b.ConnectionId && a.ConnectionName == b.ConnectionName && a.Platform == b.Platform && a.Kind == b.Kind && a.ExternalId == b.ExternalId
}

func (s *Store) Disable(ctx context.Context, a AiApp) error {
	return changed(s.db.ExecCtx(ctx, `UPDATE ai_app SET enabled=0,version=version+1
 WHERE id=? AND version=? AND deleted=0 AND name=CAST(? AS BINARY) AND connection_name=CAST(? AS BINARY)
 AND kind=CAST(? AS BINARY) AND external_id=CAST(? AS BINARY)`, a.Id, a.Version, a.Name, a.ConnectionName, a.Kind, a.ExternalId))
}

func (s *Store) Delete(ctx context.Context, id, version int64) error {
	return s.db.TransactCtx(ctx, func(ctx context.Context, tx sqlx.Session) error {
		if err := changed(tx.ExecCtx(ctx, "UPDATE ai_app SET deleted=1,enabled=0,version=version+1 WHERE id=? AND version=? AND deleted=0", id, version)); err != nil {
			return err
		}
		_, err := tx.ExecCtx(ctx, "DELETE FROM ai_app_role WHERE app_id=?", id)
		return err
	})
}

func (s *Store) Grant(ctx context.Context, id, version int64, roles []int64) error {
	return s.db.TransactCtx(ctx, func(ctx context.Context, tx sqlx.Session) error {
		if err := changed(tx.ExecCtx(ctx, "UPDATE ai_app SET version=version+1 WHERE id=? AND version=? AND deleted=0", id, version)); err != nil {
			return err
		}
		if _, err := tx.ExecCtx(ctx, "DELETE FROM ai_app_role WHERE app_id=?", id); err != nil {
			return err
		}
		if len(roles) == 0 {
			return nil
		}
		r, err := tx.ExecCtx(ctx, "INSERT INTO ai_app_role(app_id,role_id) SELECT ?,id FROM sys_role WHERE status=1 AND deleted_at IS NULL AND id IN ("+placeholders(len(roles))+")", append([]any{id}, ids(roles)...)...)
		if err != nil {
			return err
		}
		count, err := r.RowsAffected()
		if err != nil {
			return err
		}
		if count != int64(len(roles)) {
			return ErrInvalidRole
		}
		return nil
	})
}
