package authservicelogic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"golang.org/x/crypto/bcrypt"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/logic/securityevent"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/jwtx"
	"go-zero-admin/pkg/xerr"
)

// 首条记录被人为阻塞，验证业务返回后才允许真正写库。
type stalledAudit struct {
	model.SysAuditLogModel
	started, release chan struct{}
}

func (a *stalledAudit) InsertEvent(ctx context.Context, row *model.SysAuditLog, at int64) error {
	if row.Action == securityevent.ActionLoginSuccess {
		close(a.started)
		select {
		case <-a.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return a.SysAuditLogModel.InsertEvent(ctx, row, at)
}

func TestSessionLifecycleWhileAuditStalled(t *testing.T) {
	dsn, host := os.Getenv("GOZERO_ADMIN_TEST_DSN"), os.Getenv("GOZERO_ADMIN_TEST_REDIS")
	if dsn == "" || host == "" {
		t.Skip("需要隔离的 MySQL 和 Redis")
	}
	sqlx.DisableLog()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal("无法连接测试库")
	}
	defer db.Close()
	ctx := t.Context()
	name := fmt.Sprintf("audit_%d", time.Now().UnixNano())
	password, err := jwtx.RandomToken()
	if err != nil {
		t.Fatal("无法生成测试凭据")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal("无法生成测试账号")
	}
	result, err := db.ExecContext(ctx, "INSERT INTO sys_user(username,password_hash,status) VALUES(?,?,1)", name, string(hash))
	if err != nil {
		t.Fatal("无法创建测试账号")
	}
	defer func() {
		if _, err := db.Exec("DELETE FROM sys_user WHERE username=?", name); err != nil {
			t.Error("清理本轮账号失败")
		}
		if _, err := db.Exec("DELETE FROM sys_audit_log WHERE module='security' AND username=?", name); err != nil {
			t.Error("清理本轮事件失败")
		}
	}()
	id, err := result.LastInsertId()
	if err != nil || id <= 0 {
		t.Fatal("测试账号未入库")
	}
	client := goredis.NewClient(&goredis.Options{Addr: host})
	defer client.Close()
	sessions := jwtx.NewSessionStore(client, name)
	defer sessions.RevokeAll(ctx, id)
	cfg := cache.CacheConf{{RedisConf: redis.RedisConf{Host: host, Type: "node"}, Weight: 1}}
	conn := sqlx.NewSqlConnFromDB(db)
	audit := &stalledAudit{SysAuditLogModel: model.NewSysAuditLogModel(conn, cfg), started: make(chan struct{}), release: make(chan struct{})}
	s := &svc.ServiceContext{SysUserModel: model.NewSysUserModel(conn, cfg), Redis: redis.MustNewRedis(cfg[0].RedisConf), Sessions: sessions,
		SysAuditLogModel: audit, SecurityEvents: securityevent.NewQueue(audit, 30)}
	defer s.SecurityEvents.Stop()
	release := func() {
		select {
		case <-audit.release:
		default:
			close(audit.release)
		}
	}
	defer release()
	s.Config.JwtAuth.AccessSecret = name
	s.Config.JwtAuth.AccessExpire = 600
	s.Config.JwtAuth.RefreshExpire = 3600
	login := NewLoginLogic(ctx, s)
	req := &adminpb.LoginRequest{Username: name, Password: password, Ip: fmt.Sprintf("2001:db8::%x", id%65536), UserAgent: "test"}
	session, err := login.Login(req)
	if err != nil || session.GetAccessToken() == "" {
		t.Fatal("审计延迟影响签发")
	}
	select {
	case <-audit.started:
	case <-time.After(2 * time.Second):
		t.Fatal("安全事件未进入写入阶段")
	}
	claims, err := jwtx.ParseAccessToken(s.Config.JwtAuth.AccessSecret, session.AccessToken)
	if err != nil {
		t.Fatal("登录令牌不可用")
	}
	if _, err = sessions.Validate(ctx, claims.SessionId, id, claims.ID); err != nil {
		t.Fatal("已签发会话不可用")
	}
	if _, err := NewLogoutLogic(ctx, s).Logout(&adminpb.LogoutRequest{AccessToken: session.AccessToken}); err != nil {
		t.Fatal("审计延迟影响退出")
	}
	if _, err := sessions.Validate(ctx, claims.SessionId, id, claims.ID); !errors.Is(err, jwtx.ErrSessionInvalid) {
		t.Fatal("退出未撤销访问令牌")
	}
	if _, err := sessions.GetByRefresh(ctx, session.RefreshToken); !errors.Is(err, jwtx.ErrSessionInvalid) {
		t.Fatal("退出未撤销刷新令牌")
	}
	req.Password = "wrong"
	rejected, err := login.Login(req)
	if e, ok := xerr.AsCodeError(err); !ok || e.GetErrCode() != xerr.USER_PASSWORD_ERROR || rejected != nil {
		t.Fatal("错误凭据不应建立会话")
	}
	user, err := s.SysUserModel.FindCurrent(ctx, uint64(id))
	if err != nil || user.FailedLoginCount != 1 {
		t.Fatal("密码失败计数必须同步更新")
	}
	release()
	s.SecurityEvents.Stop()
	rows, total, err := audit.ListAuditLogPage(ctx, model.AuditLogListFilter{Module: securityevent.Module, UserId: id}, 1, 10)
	if err != nil || total != 3 || len(rows) != 3 || rows[0].Action != securityevent.ActionLoginFailed || rows[1].Action != securityevent.ActionDeviceRevoked || rows[2].Action != securityevent.ActionLoginSuccess {
		t.Fatal("停止排空后安全事件缺失或顺序错误")
	}
}
