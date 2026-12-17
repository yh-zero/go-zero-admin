package model

import (
	"context"
	"errors"
	"fmt"

	"github.com/go-sql-driver/mysql"
	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var (
	ErrDeviceCodeExists  = errors.New("资产编号已使用")
	ErrDeviceExportLimit = errors.New("导出超过 1000 条，请缩小筛选范围")
)

type DeviceRow struct {
	Id        int64  `db:"id"`
	AssetCode string `db:"asset_code"`
	Name      string `db:"name"`
	DeptId    int64  `db:"dept_id"`
	OwnerId   int64  `db:"owner_id"`
	Version   int64  `db:"version"`
}

// 设备按当前操作者的有效角色查询。仅暴露带范围校验的操作，避免按 ID 命中跨身份缓存。
type BizDeviceModel interface {
	ListDevices(ctx context.Context, actor UserActor, keyword string, page, size int64) ([]DeviceRow, int64, error)
	ExportDevices(ctx context.Context, actor UserActor, keyword string) ([]DeviceRow, error)
	FindDevice(ctx context.Context, actor UserActor, id int64) (*DeviceRow, error)
	CreateDevice(ctx context.Context, actor UserActor, code, name string) error
	UpdateDevice(ctx context.Context, actor UserActor, id, version int64, name string) error
	DeleteDevice(ctx context.Context, actor UserActor, id, version int64) error
}

type customBizDeviceModel struct {
	db *defaultBizDeviceModel
}

func NewBizDeviceModel(conn sqlx.SqlConn, c cache.CacheConf, opts ...cache.Option) BizDeviceModel {
	return &customBizDeviceModel{db: newBizDeviceModel(conn, c, opts...)}
}

func (m *customBizDeviceModel) scoped(ctx context.Context, actor UserActor, fn func(context.Context, sqlx.Session, userDataScope) error) error {
	if actor.OwnAccount {
		return ErrDataScopeDenied
	}
	return m.db.TransactCtx(ctx, func(ctx context.Context, s sqlx.Session) error {
		// 写入时与策略变更串行，防止获授权后、写入前用户被调离部门。
		if actor.Action.Kind == "write" {
			var revision int64
			if err := s.QueryRowCtx(ctx, &revision, "SELECT revision FROM sys_policy_state WHERE id=1 FOR SHARE"); err != nil {
				return err
			}
		}
		scope, err := resolveUserScope(ctx, s.QueryRowsCtx, actor)
		if err != nil {
			return err
		}
		return fn(ctx, s, scope)
	})
}

// 复用用户范围表达式，其中 id 代表本人。先投影归属人，再用 device_id 定位设备。
func deviceFrom(scope userDataScope, keyword string) (string, []any) {
	condition, args := scope.clause()
	from := ` FROM (
 SELECT id AS device_id,owner_id AS id,dept_id,asset_code,name,version
 FROM biz_device WHERE deleted_at IS NULL
) devices WHERE ` + condition
	if keyword != "" {
		from += " AND (LOCATE(?,asset_code)>0 OR LOCATE(?,name)>0)"
		args = append(args, keyword, keyword)
	}
	return from, args
}

const selectDevice = "SELECT device_id AS id,asset_code,name,dept_id,id AS owner_id,version"

func (m *customBizDeviceModel) ListDevices(ctx context.Context, actor UserActor, keyword string, page, size int64) ([]DeviceRow, int64, error) {
	if page < 1 || size < 1 || size > 100 {
		return nil, 0, ErrInvalidMutation
	}
	actor = actor.WithAction("read", "GET", "/v1/sys/device/list")
	var rows []DeviceRow
	var total int64
	err := m.scoped(ctx, actor, func(ctx context.Context, s sqlx.Session, scope userDataScope) error {
		from, args := deviceFrom(scope, keyword)
		if err := s.QueryRowCtx(ctx, &total, "SELECT COUNT(*)"+from, args...); err != nil {
			return err
		}
		// 先核对总数，再计算偏移，防止大页码溢出。
		if total == 0 || page-1 > (total-1)/size {
			return nil
		}
		return s.QueryRowsCtx(ctx, &rows, selectDevice+from+" ORDER BY device_id DESC LIMIT ? OFFSET ?", append(args, size, (page-1)*size)...)
	})
	return rows, total, err
}

func (m *customBizDeviceModel) ExportDevices(ctx context.Context, actor UserActor, keyword string) ([]DeviceRow, error) {
	actor = actor.WithAction("export", "POST", "/v1/sys/device/export")
	var rows []DeviceRow
	err := m.scoped(ctx, actor, func(ctx context.Context, s sqlx.Session, scope userDataScope) error {
		from, args := deviceFrom(scope, keyword)
		// 多取一行判断上限，避免大集合全量计数，也不会把截断的 CSV 当成成功。
		return s.QueryRowsCtx(ctx, &rows, selectDevice+from+" ORDER BY device_id DESC LIMIT 1001", args...)
	})
	if err != nil {
		return nil, err
	}
	if len(rows) > 1000 {
		return nil, ErrDeviceExportLimit
	}
	return rows, nil
}

func (m *customBizDeviceModel) FindDevice(ctx context.Context, actor UserActor, id int64) (*DeviceRow, error) {
	actor = actor.WithAction("read", "GET", fmt.Sprintf("/v1/sys/device/%d", id))
	var row DeviceRow
	err := m.scoped(ctx, actor, func(ctx context.Context, s sqlx.Session, scope userDataScope) error {
		from, args := deviceFrom(scope, "")
		return s.QueryRowCtx(ctx, &row, selectDevice+from+" AND device_id=?", append(args, id)...)
	})
	return &row, err
}

func (m *customBizDeviceModel) CreateDevice(ctx context.Context, actor UserActor, code, name string) error {
	actor = actor.WithAction("write", "POST", "/v1/sys/device/create")
	return m.scoped(ctx, actor, func(ctx context.Context, s sqlx.Session, _ userDataScope) error {
		_, err := s.ExecCtx(ctx, "INSERT INTO biz_device(asset_code,name,dept_id,owner_id) VALUES(?,?,?,?)", code, name, actor.DeptId, actor.UserId)
		var duplicate *mysql.MySQLError
		if errors.As(err, &duplicate) && duplicate.Number == 1062 {
			return ErrDeviceCodeExists
		}
		return err
	})
}

func (m *customBizDeviceModel) UpdateDevice(ctx context.Context, actor UserActor, id, version int64, name string) error {
	actor = actor.WithAction("write", "PUT", fmt.Sprintf("/v1/sys/device/%d", id))
	return m.editDevice(ctx, actor, id, version, "name=?", name)
}

func (m *customBizDeviceModel) DeleteDevice(ctx context.Context, actor UserActor, id, version int64) error {
	actor = actor.WithAction("write", "DELETE", fmt.Sprintf("/v1/sys/device/%d/%d", id, version))
	return m.editDevice(ctx, actor, id, version, "deleted_at=CURRENT_TIMESTAMP")
}

func (m *customBizDeviceModel) editDevice(ctx context.Context, actor UserActor, id, version int64, assignment string, args ...any) error {
	return m.scoped(ctx, actor, func(ctx context.Context, s sqlx.Session, scope userDataScope) error {
		var current struct {
			OwnerId int64 `db:"owner_id"`
			DeptId  int64 `db:"dept_id"`
		}
		if err := s.QueryRowCtx(ctx, &current, "SELECT owner_id,dept_id FROM biz_device WHERE id=? AND deleted_at IS NULL FOR UPDATE", id); err != nil {
			return err
		}
		// 必须先验范围再比版本，避免通过冲突响应探测其他部门的设备。
		if err := scope.check(ctx, s.QueryRowsCtx, current.OwnerId, current.DeptId); err != nil {
			if errors.Is(err, ErrDataScopeDenied) {
				return ErrNotFound
			}
			return err
		}
		query := fmt.Sprintf("UPDATE biz_device SET %s,version=version+1 WHERE id=? AND version=? AND deleted_at IS NULL", assignment)
		result, err := s.ExecCtx(ctx, query, append(args, id, version)...)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err == nil && n == 0 {
			return ErrEditConflict
		}
		return err
	})
}
