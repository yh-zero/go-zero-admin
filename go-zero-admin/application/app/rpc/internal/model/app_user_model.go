package model

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

var _ AppUserModel = (*customAppUserModel)(nil)

type (
	// AppUserModel is an interface to be customized, add more methods here,
	// and implement the added methods in customAppUserModel.
	AppUserModel interface {
		appUserModel
		FindCurrent(context.Context, uint64) (*AppUser, error)
		FindCurrentByAccount(context.Context, string) (*AppUser, error)
		CreatePending(context.Context, *AppUser) error
		List(context.Context, string, string, int64, int64) ([]AppUserRow, int64, error)
		WithLoginUser(context.Context, uint64, string, func(context.Context) error) error
		SetNickname(context.Context, uint64, string) error
		PatchAdminProfile(context.Context, uint64, *string, *string) error
		FindAdminProfile(context.Context, uint64) (*AppUserRow, error)
		SetReview(context.Context, uint64, ReviewDecision, ReviewDecision, func(context.Context) error) error
		SetAvatar(context.Context, uint64, int64, func(context.Context, int64, int64) error) error
		ReconcileAvatar(context.Context, uint64, func(context.Context, int64) error) error
	}

	customAppUserModel struct {
		*defaultAppUserModel
	}
)

// NewAppUserModel returns a model for the database table.
func NewAppUserModel(conn sqlx.SqlConn, c cache.CacheConf, opts ...cache.Option) AppUserModel {
	return &customAppUserModel{
		defaultAppUserModel: newAppUserModel(conn, c, opts...),
	}
}

// 认证、审核和个人资料直接读主库。保留软删标记以区分注销账号和从未注册的账号。
func (m *customAppUserModel) FindCurrent(ctx context.Context, id uint64) (*AppUser, error) {
	var user AppUser
	err := m.QueryRowNoCacheCtx(ctx, &user, "SELECT "+appUserRows+" FROM app_user WHERE id=?", id)
	return &user, err
}

func (m *customAppUserModel) FindCurrentByAccount(ctx context.Context, account string) (*AppUser, error) {
	var user AppUser
	err := m.QueryRowNoCacheCtx(ctx, &user, "SELECT "+appUserRows+" FROM app_user WHERE account=?", account)
	return &user, err
}

// 自增主键在插入后才确定，按实际 ID 和账号清理可能存在的空值缓存。
func (m *customAppUserModel) CreatePending(ctx context.Context, user *AppUser) error {
	result, err := m.ExecNoCacheCtx(ctx, "INSERT INTO app_user(account,identity_kind,password_hash,nickname,status,email_verified_at) VALUES (?,?,?,?,'pending',?)", user.Account, user.IdentityKind, user.PasswordHash, user.Nickname, user.EmailVerifiedAt)
	if err != nil {
		return err
	}
	id, err := result.LastInsertId()
	if err != nil {
		id = 0
		logx.WithContext(ctx).Error("App 注册已提交，未取得自增 ID")
	}
	m.invalidateUser(ctx, uint64(id), user.Account)
	return nil
}

// 仅在提交后调用。关键读取不依赖缓存，失效失败不能触发撤销新会话或跳过头像引用清理。
func (m *customAppUserModel) invalidateUser(ctx context.Context, id uint64, account string) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	keys := []string{cacheGozeroAdminAppUserAccountPrefix + account}
	if id != 0 {
		keys = append(keys, fmt.Sprintf("%s%d", cacheGozeroAdminAppUserIdPrefix, id))
	}
	if err := m.DelCacheCtx(cleanup, keys...); err != nil {
		logx.WithContext(ctx).Error("App 用户变更已提交，缓存失效失败")
	}
}

var (
	ErrAppLoginChanged            = errors.New("app user credentials changed")
	ErrAppReviewChanged           = errors.New("app user review decision changed")
	ErrAppUserInactive            = errors.New("app user is not active")
	ErrCommittedCacheInvalidation = errors.New("business update committed but cache invalidation failed")
)

// WithLoginUser 把会话创建与审核串行化，校验密码后再次复核凭据和状态。
func (m *customAppUserModel) WithLoginUser(ctx context.Context, id uint64, expectedHash string, issue func(context.Context) error) error {
	var account string
	err := m.TransactCtx(ctx, func(ctx context.Context, session sqlx.Session) error {
		var row struct {
			Account      string `db:"account"`
			PasswordHash string `db:"password_hash"`
			Status       string `db:"status"`
		}
		if err := session.QueryRowCtx(ctx, &row, "SELECT account,password_hash,status FROM app_user WHERE id=? AND deleted_at IS NULL FOR UPDATE", id); err != nil {
			return err
		}
		if row.PasswordHash != expectedHash {
			return ErrAppLoginChanged
		}
		if row.Status != "active" {
			return ErrAppUserInactive
		}
		account = row.Account
		if err := issue(ctx); err != nil {
			return err
		}
		_, err := session.ExecCtx(ctx, "UPDATE app_user SET last_login_at=?,updated_at=NOW() WHERE id=?", time.Now(), id)
		return err
	})
	if err != nil {
		return err
	}
	m.invalidateUser(ctx, id, account)
	return nil
}

func (m *customAppUserModel) SetNickname(ctx context.Context, id uint64, name string) error {
	return m.PatchAdminProfile(ctx, id, &name, nil)
}

func (m *customAppUserModel) PatchAdminProfile(ctx context.Context, id uint64, nickname, remark *string) error {
	var account string
	err := m.TransactCtx(ctx, func(ctx context.Context, s sqlx.Session) error {
		if err := s.QueryRowCtx(ctx, &account, "SELECT account FROM app_user WHERE id=? AND deleted_at IS NULL FOR UPDATE", id); err != nil {
			return err
		}
		var assignments []string
		var args []any
		if nickname != nil {
			assignments, args = append(assignments, "nickname=?"), append(args, *nickname)
		}
		if remark != nil {
			assignments, args = append(assignments, "remark=?"), append(args, *remark)
		}
		if len(assignments) == 0 {
			return nil
		}
		_, err := s.ExecCtx(ctx, "UPDATE app_user SET "+strings.Join(assignments, ",")+" WHERE id=? AND deleted_at IS NULL", append(args, id)...)
		return err
	})
	if err != nil {
		return err
	}
	m.invalidateUser(ctx, id, account)
	return nil
}

type ReviewDecision struct {
	Status string
	Reason string
}

func (m *customAppUserModel) SetReview(ctx context.Context, id uint64, expected, next ReviewDecision, revoke func(context.Context) error) error {
	var account string
	err := m.TransactCtx(ctx, func(ctx context.Context, session sqlx.Session) error {
		var row struct {
			Account string `db:"account"`
			Status  string `db:"status"`
			Reason  string `db:"review_reason"`
		}
		if err := session.QueryRowCtx(ctx, &row, "SELECT account,status,review_reason FROM app_user WHERE id=? AND deleted_at IS NULL FOR UPDATE", id); err != nil {
			return err
		}
		if row.Status != expected.Status || row.Reason != expected.Reason {
			return ErrAppReviewChanged
		}
		account = row.Account
		// 撤销失败时回滚审核；与登录共用行锁，禁止在撤销之后补发旧状态会话。
		if row.Status != next.Status || next.Status != "active" {
			if err := revoke(ctx); err != nil {
				return err
			}
		}
		_, err := session.ExecCtx(ctx, "UPDATE app_user SET status=?,review_reason=?,updated_at=NOW() WHERE id=?", next.Status, next.Reason, id)
		return err
	})
	if err != nil {
		return err
	}
	m.invalidateUser(ctx, id, account)
	return nil
}

func (m *customAppUserModel) SetAvatar(ctx context.Context, id uint64, fileId int64, prepare func(context.Context, int64, int64) error) error {
	var account string
	err := m.TransactCtx(ctx, func(ctx context.Context, s sqlx.Session) error {
		var row struct {
			Account      string `db:"account"`
			AvatarFileId int64  `db:"avatar_file_id"`
		}
		if err := s.QueryRowCtx(ctx, &row, "SELECT account,COALESCE(avatar_file_id,0) AS avatar_file_id FROM app_user WHERE id=? AND deleted_at IS NULL FOR UPDATE", id); err != nil {
			return err
		}
		account = row.Account
		if err := prepare(ctx, row.AvatarFileId, fileId); err != nil {
			return err
		}
		_, err := s.ExecCtx(ctx, "UPDATE app_user SET avatar_file_id=? WHERE id=? AND deleted_at IS NULL", sql.NullInt64{Int64: fileId, Valid: fileId > 0}, id)
		return err
	})
	if err != nil {
		return err
	}
	m.invalidateUser(ctx, id, account)
	return nil
}

func (m *customAppUserModel) ReconcileAvatar(ctx context.Context, id uint64, reconcile func(context.Context, int64) error) error {
	return m.TransactCtx(ctx, func(ctx context.Context, s sqlx.Session) error {
		var row struct {
			AvatarFileId int64        `db:"avatar_file_id"`
			DeletedAt    sql.NullTime `db:"deleted_at"`
		}
		err := s.QueryRowCtx(ctx, &row, "SELECT COALESCE(avatar_file_id,0) AS avatar_file_id,deleted_at FROM app_user WHERE id=? FOR UPDATE", id)
		if err != nil && !errors.Is(err, sqlx.ErrNotFound) {
			return err
		}
		keep := row.AvatarFileId
		if errors.Is(err, sqlx.ErrNotFound) || row.DeletedAt.Valid {
			keep = 0
		}
		return reconcile(ctx, keep)
	})
}

type AppUserRow struct {
	Id            int64  `db:"id"`
	Account       string `db:"account"`
	IdentityKind  string `db:"identity_kind"`
	Nickname      string `db:"nickname"`
	Remark        string `db:"remark"`
	AvatarFileId  int64  `db:"avatar_file_id"`
	Status        string `db:"status"`
	ReviewReason  string `db:"review_reason"`
	EmailVerified bool   `db:"email_verified"`
	PhoneVerified bool   `db:"phone_verified"`
	LastLoginAt   int64  `db:"last_login_at"`
	CreatedAt     int64  `db:"created_at"`
}

const appAdminUserColumns = "id,account,identity_kind,nickname,remark,COALESCE(avatar_file_id,0) AS avatar_file_id,status,review_reason,email_verified_at IS NOT NULL AS email_verified,phone_verified_at IS NOT NULL AS phone_verified,COALESCE(UNIX_TIMESTAMP(last_login_at),0) AS last_login_at,UNIX_TIMESTAMP(created_at) AS created_at"

func (m *customAppUserModel) FindAdminProfile(ctx context.Context, id uint64) (*AppUserRow, error) {
	var row AppUserRow
	err := m.QueryRowNoCacheCtx(ctx, &row, "SELECT "+appAdminUserColumns+" FROM app_user WHERE id=? AND deleted_at IS NULL", id)
	return &row, err
}

func (m *customAppUserModel) List(ctx context.Context, status, account string, page, size int64) ([]AppUserRow, int64, error) {
	where := "deleted_at IS NULL"
	args := []any{}
	if status != "" {
		where += " AND status=?"
		args = append(args, status)
	}
	if account != "" {
		where += " AND account LIKE ?"
		args = append(args, "%"+account+"%")
	}
	var count struct {
		Total int64 `db:"total"`
	}
	if err := m.QueryRowNoCacheCtx(ctx, &count, "SELECT COUNT(*) AS total FROM app_user WHERE "+where, args...); err != nil {
		return nil, 0, err
	}
	rows := []AppUserRow{}
	query := "SELECT " + appAdminUserColumns + " FROM app_user WHERE " + where + " ORDER BY id DESC LIMIT ? OFFSET ?"
	if err := m.QueryRowsNoCacheCtx(ctx, &rows, query, append(args, size, (page-1)*size)...); err != nil {
		return nil, 0, err
	}
	return rows, count.Total, nil
}
