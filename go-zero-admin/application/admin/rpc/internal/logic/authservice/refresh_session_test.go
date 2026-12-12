package authservicelogic

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/jwtx"
	"go-zero-admin/pkg/xerr"
)

type refreshUsers struct {
	model.SysUserModel
	err error
}

func (m *refreshUsers) FindCurrent(_ context.Context, id uint64) (*model.SysUser, error) {
	if m.err != nil {
		return nil, m.err
	}
	return &model.SysUser{Id: id, Username: "refresh-test", Status: 1}, nil
}

func TestRefreshDatabaseFailureDoesNotConsumeSession(t *testing.T) {
	addr := os.Getenv("GOZERO_ADMIN_TEST_REDIS")
	if addr == "" {
		t.Skip("需要隔离 Redis")
	}
	client := goredis.NewClient(&goredis.Options{Addr: addr})
	defer client.Close()
	store := jwtx.NewSessionStore(client, fmt.Sprintf("refresh-test-%d", time.Now().UnixNano()))
	ctx := t.Context()
	s, refresh, err := store.Create(ctx, 7, "refresh-test", 1, "127.0.0.1", "test", time.Hour)
	if err != nil {
		t.Fatal("无法建立测试会话")
	}
	defer store.RevokeAll(ctx, 7)
	users := &refreshUsers{err: errors.New("database unavailable")}
	service := &svc.ServiceContext{Sessions: store, SysUserModel: users}
	service.Config.JwtAuth.AccessSecret = "refresh-session-test"
	service.Config.JwtAuth.AccessExpire = 600
	logic := NewRefreshTokenLogic(ctx, service)
	req := &adminpb.RefreshTokenRequest{RefreshToken: refresh}
	_, err = logic.RefreshToken(req)
	if e, ok := xerr.AsCodeError(err); !ok || e.GetErrCode() != xerr.DB_ERROR {
		t.Fatal("数据库异常必须返回数据库错误")
	}
	if _, err := store.Validate(ctx, s.Id, s.UserId, s.AccessId); err != nil {
		t.Fatal("数据库错误不应撤销已有访问权限")
	}
	users.err = nil
	type outcome struct {
		resp *adminpb.RefreshTokenResponse
		err  error
	}
	results := make(chan outcome, 2)
	for range 2 {
		go func() {
			resp, err := logic.RefreshToken(req)
			results <- outcome{resp, err}
		}()
	}
	var next *adminpb.RefreshTokenResponse
	success := 0
	for range 2 {
		call := <-results
		if call.err == nil {
			next = call.resp
			success++
		} else if e, ok := xerr.AsCodeError(call.err); !ok || e.GetErrCode() != xerr.TOKEN_EXPIRE_ERROR {
			t.Error("并发轮换失败方错误码异常")
		}
	}
	if success != 1 || next.GetRefreshToken() == "" {
		t.Fatal("数据库恢复后原刷新令牌应且仅应成功轮换一次")
	}
	if _, err := logic.RefreshToken(req); err == nil {
		t.Fatal("不得重放已轮换的令牌")
	}
	claims, err := jwtx.ParseAccessToken(service.Config.JwtAuth.AccessSecret, next.AccessToken)
	if err != nil {
		t.Fatal("新访问令牌不可用")
	}
	if _, err := store.Validate(ctx, claims.SessionId, claims.UserID, claims.ID); err != nil {
		t.Fatal("新会话不可用")
	}
	if err := store.Revoke(ctx, s.UserId, s.Id); err != nil {
		t.Fatal("会话撤销失败")
	}
	if _, err := store.Validate(ctx, claims.SessionId, claims.UserID, claims.ID); !errors.Is(err, jwtx.ErrSessionInvalid) {
		t.Fatal("访问令牌未失效")
	}
	if _, err := store.GetByRefresh(ctx, next.RefreshToken); !errors.Is(err, jwtx.ErrSessionInvalid) {
		t.Fatal("刷新令牌未失效")
	}
}
