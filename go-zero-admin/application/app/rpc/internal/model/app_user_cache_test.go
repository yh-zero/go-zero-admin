package model_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"go-zero-admin/application/app/rpc/apppb"
	admin "go-zero-admin/application/app/rpc/internal/logic/appadminservice"
	auth "go-zero-admin/application/app/rpc/internal/logic/appauthservice"
	"go-zero-admin/application/app/rpc/internal/model"
	"go-zero-admin/application/app/rpc/internal/svc"
	"go-zero-admin/application/file/rpc/client/fileservice"
	"go-zero-admin/application/file/rpc/filepb"
	"go-zero-admin/pkg/jwtx"
	"go-zero-admin/pkg/xerr"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"google.golang.org/grpc"
)

// 缓存读会直接触发测试失败，删除始终报错。
type failedCache struct {
	cache.Cache
	attempts int
	keys     []string
}

func (c *failedCache) DelCtx(ctx context.Context, keys ...string) error {
	c.attempts++
	c.keys = keys
	return errors.New("模拟缓存失效失败")
}

type avatarFiles struct {
	fileservice.FileService
	keep []int64
}

func (f *avatarFiles) RemoveFileReference(_ context.Context, in *filepb.RemoveFileReferenceRequest, _ ...grpc.CallOption) (*filepb.NoDataResponse, error) {
	f.keep = append(f.keep, *in.KeepFileId)
	return &filepb.NoDataResponse{}, nil
}

func TestAppUserCommitsSurviveCacheFailure(t *testing.T) {
	dsn, addr := os.Getenv("GOZERO_APP_TEST_DSN"), os.Getenv("GOZERO_APP_TEST_REDIS")
	if dsn == "" || addr == "" {
		t.Skip("需要隔离的 GOZERO_APP_TEST_DSN 和 GOZERO_APP_TEST_REDIS")
	}
	sqlx.DisableLog()
	ctx := t.Context()
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal("无法连接测试库")
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.ExecContext(ctx, `CREATE TEMPORARY TABLE app_user (
 id BIGINT UNSIGNED PRIMARY KEY AUTO_INCREMENT, account VARCHAR(128) NOT NULL UNIQUE,
 identity_kind VARCHAR(16),password_hash VARCHAR(128),nickname VARCHAR(64),remark VARCHAR(500) DEFAULT '',
 avatar_file_id BIGINT UNSIGNED,status VARCHAR(16),review_reason VARCHAR(512) DEFAULT '',
 email_verified_at DATETIME,phone_verified_at DATETIME,last_login_at DATETIME,
 created_at DATETIME DEFAULT CURRENT_TIMESTAMP,updated_at DATETIME DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,deleted_at DATETIME
 ) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`); err != nil {
		t.Fatal("无法创建临时表")
	}
	tag := uuid.NewString()
	account := tag + "@example.test"
	client := goredis.NewClient(&goredis.Options{Addr: addr})
	defer client.Close()
	broken, files := &failedCache{}, &avatarFiles{}
	users := model.NewTestAppUserModel(sqlx.NewSqlConnFromDB(db), broken)
	s := &svc.ServiceContext{
		AppUserModel: users, FileRpc: files,
		Sessions: jwtx.NewSessionStore(client, tag),
		Redis:    redis.MustNewRedis(redis.RedisConf{Host: addr, Type: "node"}),
	}
	s.Config.JwtAuth.AccessSecret = uuid.NewString()
	// 限流按登录账号与 IP 分别计数，测试中均使用本次唯一标识。
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		var keys []string
		for _, action := range []string{"register", "login"} {
			for scope, key := range map[string]string{"account": account, "ip": tag} {
				keys = append(keys, fmt.Sprintf("app:%s:%s:%x", action, scope, sha256.Sum256([]byte(key+":"))))
			}
		}
		if err := client.Del(cleanup, keys...).Err(); err != nil {
			t.Error("限流键清理失败")
		}
	}()
	password := uuid.NewString() + "Aa1"
	req := &apppb.AppRegisterRequest{Account: account, Password: password, Ip: tag}
	loginReq := &apppb.AppLoginRequest{Account: account, Password: password, IP: tag}
	if _, err := auth.NewAppRegisterLogic(ctx, s).AppRegister(req); err != nil {
		t.Fatal("提交后的缓存错误影响了注册")
	}
	u, err := users.FindCurrentByAccount(ctx, account)
	if err != nil || u.Status != "pending" || u.Id == 0 {
		t.Fatal("注册后应读取待审核用户")
	}
	id := int64(u.Id)
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := s.Sessions.RevokeAll(cleanup, id); err != nil {
			t.Error("会话清理失败")
		}
	}()
	if !slices.Contains(broken.keys, fmt.Sprintf("cache:gozeroAdmin:appUser:id:%d", id)) || !slices.Contains(broken.keys, "cache:gozeroAdmin:appUser:account:"+account) {
		t.Fatal("未清理真实主键和账号缓存")
	}
	requireCode := func(err error, want uint32) {
		t.Helper()
		if e, ok := xerr.AsCodeError(err); !ok || e.GetErrCode() != want {
			t.Fatalf("未返回预期错误码 %d", want)
		}
	}
	_, err = auth.NewAppRegisterLogic(ctx, s).AppRegister(req)
	requireCode(err, 400)
	login := auth.NewAppLoginLogic(ctx, s)
	_, err = login.AppLogin(loginReq)
	requireCode(err, xerr.USER_DISABLED)
	actor := &apppb.Actor{UserId: 1}
	review := func(from, to string) {
		t.Helper()
		empty := ""
		if _, err := admin.NewReviewAppUserLogic(ctx, s).ReviewAppUser(&apppb.AppReviewRequest{Actor: actor, UserID: id, ExpectedStatus: from, ExpectedReason: &empty, Status: to}); err != nil {
			t.Fatal("审核失败")
		}
	}
	review("pending", "active")
	if err := users.WithLoginUser(ctx, u.Id, "changed", func(context.Context) error { t.Fatal("密码变化后签发了会话"); return nil }); !errors.Is(err, model.ErrAppLoginChanged) {
		t.Fatal("缺少锁内密码复核")
	}
	session, err := login.AppLogin(loginReq)
	if err != nil {
		t.Fatal("激活后未能登录")
	}
	if err := users.SetAvatar(ctx, u.Id, 42, func(context.Context, int64, int64) error { return nil }); err != nil {
		t.Fatal("更新头像失败")
	}
	current, _, err := auth.CurrentAppUser(ctx, s, session.AccessToken)
	if err != nil || current.AvatarFileId.Int64 != 42 {
		t.Fatal("访问令牌未读到当前头像")
	}
	if _, err := admin.NewSetAppUserAvatarLogic(ctx, s).SetAppUserAvatar(&apppb.AppSetAvatarRequest{Actor: actor, UserID: id}); err != nil || !slices.Equal(files.keep, []int64{0}) {
		t.Fatal("解绑后未按当前头像清理引用")
	}
	if err := users.SetNickname(ctx, u.Id, "新昵称"); err != nil {
		t.Fatal("更新资料失败")
	}
	refresh := auth.NewAppRefreshLogic(ctx, s)
	next, err := refresh.AppRefresh(&apppb.AppRefreshRequest{RefreshToken: session.RefreshToken})
	if err != nil || next.User.AvatarFileId != 0 || next.User.Nickname != "新昵称" {
		t.Fatal("轮换未读到当前资料")
	}
	_, err = refresh.AppRefresh(&apppb.AppRefreshRequest{RefreshToken: session.RefreshToken})
	requireCode(err, xerr.TOKEN_EXPIRE_ERROR)
	revokeErr := errors.New("模拟撤销会话失败")
	err = users.SetReview(ctx, u.Id, model.ReviewDecision{Status: "active"}, model.ReviewDecision{Status: "disabled"}, func(context.Context) error { return revokeErr })
	if !errors.Is(err, revokeErr) {
		t.Fatal("撤销失败应回滚审核")
	}
	if current, _, err := auth.CurrentAppUser(ctx, s, next.AccessToken); err != nil || current.Status != "active" {
		t.Fatal("回滚后账号或会话异常")
	}
	review("active", "disabled")
	_, _, err = auth.CurrentAppUser(ctx, s, next.AccessToken)
	requireCode(err, xerr.TOKEN_EXPIRE_ERROR)
	_, err = refresh.AppRefresh(&apppb.AppRefreshRequest{RefreshToken: next.RefreshToken})
	requireCode(err, xerr.TOKEN_EXPIRE_ERROR)
	_, err = login.AppLogin(loginReq)
	requireCode(err, xerr.USER_DISABLED)
	if broken.attempts != 7 {
		t.Fatalf("缓存失效次数 %d，预期 7", broken.attempts)
	}
}
