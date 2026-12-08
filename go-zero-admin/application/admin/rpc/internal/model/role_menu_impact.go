package model

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"go-zero-admin/application/admin/rpc/adminpb"
)

type RoleImpactViewer struct {
	UserID int64
	DeptID int64
	Super  bool
	Key    string
}

type RoleImpactCheck struct {
	Viewer   RoleImpactViewer
	Snapshot string
}

type roleImpactBinding struct {
	UserID int64  `db:"user_id"`
	Domain string `db:"domain"`
	DeptID int64  `db:"dept_id"`
	Name   string `db:"name"`
}

func (m *customSysRoleModel) MenuImpact(ctx context.Context, roleCode string, viewer RoleImpactViewer) (*adminpb.RoleMenuImpact, error) {
	var impact *adminpb.RoleMenuImpact
	err := m.TransactCtx(ctx, func(ctx context.Context, session sqlx.Session) error {
		var role SysRole
		if err := session.QueryRowCtx(ctx, &role, "SELECT "+sysRoleRows+" FROM sys_role WHERE code=? AND deleted_at IS NULL", roleCode); err != nil {
			return err
		}
		var err error
		impact, err = readRoleMenuImpact(ctx, session, &role, viewer)
		return err
	})
	return impact, err
}

func readRoleMenuImpact(ctx context.Context, session sqlx.Session, role *SysRole, viewer RoleImpactViewer) (*adminpb.RoleMenuImpact, error) {
	// 部门明细的可见性和目标角色的可委派范围都取自本次绑定汇总所在的事务快照。
	var err error
	viewer.Super, err = isSuperAdmin(ctx, session, viewer.UserID)
	if err != nil {
		return nil, err
	}
	if !viewer.Super {
		if err := checkRoleScopeDelegation(ctx, session, role, UserActor{UserId: viewer.UserID, DeptId: viewer.DeptID}); err != nil {
			return nil, err
		}
	}
	// 按用户、部门域排序，同一组绑定会产生稳定的签名，跨域用户只计一人。
	var rows []roleImpactBinding
	err = session.QueryRowsCtx(ctx, &rows, `SELECT DISTINCT u.id AS user_id,g.v2 AS domain,COALESCE(d.id,0) AS dept_id,COALESCE(d.name,'') AS name
 FROM casbin_rule g JOIN sys_user u ON g.v0=CONCAT('user:',u.id) AND u.deleted_at IS NULL
 LEFT JOIN sys_dept d ON g.v2=CONCAT('dept:',d.id) AND d.deleted_at IS NULL
 WHERE g.ptype='g' AND g.v1=? AND (g.v2 IN ('*','dept:0') OR d.id IS NOT NULL)
 ORDER BY user_id,domain`, role.Code)
	if err != nil {
		return nil, err
	}
	return summarizeRoleImpact(role.Code, viewer, rows), nil
}

func summarizeRoleImpact(roleCode string, viewer RoleImpactViewer, rows []roleImpactBinding) *adminpb.RoleMenuImpact {
	out := &adminpb.RoleMenuImpact{}
	// 绑定快照覆盖所有域，使用签名避免通过摘要枚举未向操作者披露的部门。
	signature := hmac.New(sha256.New, []byte(viewer.Key))
	encoder := json.NewEncoder(signature)
	_ = encoder.Encode([]any{"role-menu-impact-v2", roleCode, viewer.UserID, viewer.DeptID, viewer.Super})
	departments := make(map[int64]*adminpb.RoleImpactDepartment)
	var previousUser int64
	for _, row := range rows {
		_ = encoder.Encode(row)
		if row.UserID != previousUser {
			out.BoundUserCount++
			previousUser = row.UserID
		}
		switch row.Domain {
		case "*":
			out.HasGlobalBinding = true
		case "dept:0":
			out.HasUnassignedBinding = true
		default:
			dept := departments[row.DeptID]
			if dept == nil {
				dept = &adminpb.RoleImpactDepartment{Id: row.DeptID, Name: row.Name}
				departments[row.DeptID] = dept
				if viewer.Super || row.DeptID == viewer.DeptID {
					out.Departments = append(out.Departments, dept)
				} else {
					out.HiddenDepartmentCount++
				}
			}
			dept.UserCount++
		}
	}
	sort.Slice(out.Departments, func(i, j int) bool { return out.Departments[i].Id < out.Departments[j].Id })
	out.Snapshot = hex.EncodeToString(signature.Sum(nil))
	return out
}
