package model

import "context"

type AccessContext struct {
	Username       string  `db:"username"`
	Status         int32   `db:"status"`
	DeptID         int64   `db:"dept_id"`
	Revision       int64   `db:"revision"`
	ResolvedDeptID *int64  `db:"resolved_dept_id"`
	Allowed        []int64 `db:"-"`
}

const accessColumns = `SELECT u.username, u.status, COALESCE(u.dept_id,0) AS dept_id,
 COALESCE(p.revision,0) AS revision, `
const accessFrom = ` FROM sys_user u LEFT JOIN sys_policy_state p ON p.id=1 `
const accessUser = ` WHERE u.id=? AND u.deleted_at IS NULL`
const accessDepartment = `u.status=1 AND d.status=1 AND d.deleted_at IS NULL AND (
  d.id=u.dept_id OR EXISTS (
   SELECT 1 FROM casbin_rule g JOIN sys_role r ON r.code=g.v1
   WHERE g.ptype='g' AND g.v0=CONCAT('user:',u.id) AND r.status=1 AND r.deleted_at IS NULL
   AND (g.v2=CONCAT('dept:',d.id) OR (g.v2='*' AND r.code='super_admin'))
  ))`

// 默认只按主键取主部门。仅主部门已失效时才按原顺序查找首个可用部门。
const defaultAccessQuery = accessColumns + `CASE
 WHEN u.status<>1 THEN NULL
 WHEN COALESCE(u.dept_id,0)=0 THEN 0
 WHEN home.id IS NOT NULL THEN home.id
 ELSE COALESCE((SELECT d.id FROM sys_dept d WHERE ` + accessDepartment + `
   ORDER BY d.sort,d.id LIMIT 1),0)
 END AS resolved_dept_id` + accessFrom + `
 LEFT JOIN sys_dept home ON home.id=u.dept_id AND home.status=1 AND home.deleted_at IS NULL` + accessUser

// 显式 0 仅限未分配主部门的用户。正值必须命中当前有效的部门与授权。
const selectedAccessQuery = accessColumns + `CASE
 WHEN u.status=1 AND ?=0 AND COALESCE(u.dept_id,0)=0 THEN 0
 ELSE d.id END AS resolved_dept_id` + accessFrom + `
 LEFT JOIN sys_dept d ON d.id=? AND ` + accessDepartment + accessUser

// ResolveAccessContext 用一条无缓存查询复核身份、部门与策略版本。
// 无权选择或账号停用时仍返回身份，ResolvedDeptID 为空，调用方可优先处理停用。
func (m *customSysUserModel) ResolveAccessContext(ctx context.Context, userID int64, selectedDeptID *int64) (*AccessContext, error) {
	var row AccessContext
	var err error
	if selectedDeptID == nil {
		err = m.QueryRowNoCacheCtx(ctx, &row, defaultAccessQuery, userID)
	} else {
		err = m.QueryRowNoCacheCtx(ctx, &row, selectedAccessQuery, *selectedDeptID, *selectedDeptID, userID)
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// ReadAccessContext 为旧版调用方保留完整的有序部门列表。
func (m *customSysUserModel) ReadAccessContext(ctx context.Context, userID int64) (*AccessContext, error) {
	const query = accessColumns + `COALESCE(d.id,0) AS allowed_id` + accessFrom +
		`LEFT JOIN sys_dept d ON ` + accessDepartment + accessUser + ` ORDER BY d.sort,d.id`
	var rows []struct {
		Username  string `db:"username"`
		Status    int32  `db:"status"`
		DeptID    int64  `db:"dept_id"`
		Revision  int64  `db:"revision"`
		AllowedID int64  `db:"allowed_id"`
	}
	if err := m.QueryRowsNoCacheCtx(ctx, &rows, query, userID); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	first := rows[0]
	access := &AccessContext{Username: first.Username, Status: first.Status, DeptID: first.DeptID, Revision: first.Revision}
	for _, row := range rows {
		if row.AllowedID > 0 {
			access.Allowed = append(access.Allowed, row.AllowedID)
		}
	}
	return access, nil
}
