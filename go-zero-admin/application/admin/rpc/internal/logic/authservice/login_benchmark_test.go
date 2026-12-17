package authservicelogic

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/core/stores/redis"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"golang.org/x/crypto/bcrypt"

	"go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/jwtx"
	"go-zero-admin/test/benchutil"
)

// 并发调用登录逻辑，涵盖限流、真实密码校验、锁内创建会话和签发。审计另测。
func BenchmarkAdminLogin(b *testing.B) {
	db, cfg := benchutil.Storage(b)
	ctx := b.Context()
	password, err := jwtx.RandomToken()
	if err != nil {
		b.Fatal("无法生成临时凭据")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		b.Fatal("无法生成测试账号")
	}
	// 每个账号和测试 IP 仅登录一次，避免样本数改变同行锁争用，保留真实限流。
	requests := make([]*adminpb.LoginRequest, b.N)
	prefix := fmt.Sprintf("bench_login_%d_", time.Now().UnixNano())
	for i := range requests {
		name := fmt.Sprintf("%s%d", prefix, i)
		res, err := db.ExecContext(ctx, "INSERT INTO sys_user(username,password_hash,dept_id) VALUES (?,?,1)", name, hash)
		if err != nil {
			b.Fatal("写入基准账号失败")
		}
		id, err := res.LastInsertId()
		if err != nil {
			b.Fatal("基准账号缺少 ID")
		}
		requests[i] = &adminpb.LoginRequest{Username: name, Password: password, Ip: fmt.Sprintf("2001:db8::%x:%x", id>>16, id&65535)}
	}
	c := cfg[0].RedisConf
	sessions := jwtx.NewSessionStore(jwtx.NewSessionRedis(c), prefix)
	defer sessions.Close()
	s := &svc.ServiceContext{
		SysUserModel: model.NewSysUserModel(sqlx.NewSqlConnFromDB(db), cfg),
		Redis:        redis.MustNewRedis(c), Sessions: sessions,
	}
	s.Config.JwtAuth.AccessSecret, err = jwtx.RandomToken()
	if err != nil {
		b.Fatal("无法生成临时签名密钥")
	}
	s.Config.JwtAuth.AccessExpire, s.Config.JwtAuth.RefreshExpire = 600, 3600
	workers := min(8, b.N)
	var group sync.WaitGroup
	samples := make([]time.Duration, b.N)
	b.ResetTimer()
	for worker := range workers {
		group.Go(func() {
			for i := worker; i < b.N; i += workers {
				start := time.Now()
				resp, err := NewLoginLogic(ctx, s).Login(requests[i])
				samples[i] = time.Since(start)
				if err != nil || resp.GetSessionId() == "" || resp.GetAccessToken() == "" {
					b.Error("并发登录未成功签发会话")
					return
				}
			}
		})
	}
	group.Wait()
	benchutil.Report(b, samples)
	b.ReportMetric(float64(workers), "workers")
}
