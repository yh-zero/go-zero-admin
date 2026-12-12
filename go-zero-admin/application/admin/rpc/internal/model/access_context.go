package model

import "context"

type AccessContext struct {
	Username string
	Status   int32
	DeptID   int64
	Allowed  []int64
	Revision int64
}

// 单条语句获取一致快照。部门按原选择顺序返回，未绑定有效部门的用户也保留身份行。
// 不经用户缓存，避免用户停用或调整归属后继续使用旧状态。
func (m *customSysUserModel) ReadAccessContext(ctx context.Context, userID int64) (*AccessContext, error) {
	const query = `SELECT u.username, u.status, COALESCE(u.dept_id,0) AS dept_id,
 COALESCE(p.revision,0) AS revision, COALESCE(d.id,0) AS allowed_id
 FROM sys_user u LEFT JOIN sys_policy_state p ON p.id=1
 LEFT JOIN sys_dept d ON u.status=1 AND d.status=1 AND d.deleted_at IS NULL AND (
  d.id=u.dept_id OR EXISTS (
   SELECT 1 FROM casbin_rule g JOIN sys_role r ON r.code=g.v1
   WHERE g.ptype='g' AND g.v0=CONCAT('user:',u.id) AND r.status=1 AND r.deleted_at IS NULL
   AND (g.v2=CONCAT('dept:',d.id) OR (g.v2='*' AND r.code='super_admin'))
  ))
 WHERE u.id=? AND u.deleted_at IS NULL ORDER BY d.sort,d.id`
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
