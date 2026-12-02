// Package access 提供本人和部门资源访问的统一边界。
package access

import "github.com/zeromicro/go-zero/core/stores/sqlx"

// RequireOwner 要求资源归属于当前操作者；越权和不存在均返回 NotFound。
func RequireOwner(resourceID, ownerID int64, exists func() (bool, error)) error {
	if resourceID <= 0 || ownerID <= 0 {
		return sqlx.ErrNotFound
	}
	ok, err := exists()
	if err != nil {
		return err
	}
	if !ok {
		return sqlx.ErrNotFound
	}
	return nil
}

// RequireDepartment 要求部门存在且当前有效。
func RequireDepartment(deptID int64, exists func() (bool, error)) error {
	if deptID <= 0 {
		return sqlx.ErrNotFound
	}
	ok, err := exists()
	if err != nil {
		return err
	}
	if !ok {
		return sqlx.ErrNotFound
	}
	return nil
}
