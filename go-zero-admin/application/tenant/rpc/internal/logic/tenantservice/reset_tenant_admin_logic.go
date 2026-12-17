package tenantservicelogic

import (
	"context"
	"io"
	"strings"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"golang.org/x/crypto/bcrypt"

	"go-zero-admin/application/tenant/rpc/internal/model"
	"go-zero-admin/application/tenant/rpc/internal/svc"
	"go-zero-admin/application/tenant/rpc/tenantpb"
	"go-zero-admin/pkg/jwtx"
	"go-zero-admin/pkg/xerr"
)

// 按租户管理员的实际用户名删除两版缓存，兼容尚未升级的租户栈。
const resetAdminSessions = `
local index = 'auth:{admin}:user:1'
for _, id in ipairs(redis.call('ZRANGE', index, 0, -1)) do
    redis.call('DEL', 'auth:{admin}:session:' .. id)
end
redis.call('DEL', index, 'admin:login:acct:' .. ARGV[1],
    'cache:gozeroAdmin:sysUser:id:1', 'cache:gozeroAdmin:sysUser:username:' .. ARGV[1],
    'cache:gozeroAdminNew:sysUser:id:1', 'cache:gozeroAdminNew:sysUser:username:' .. ARGV[1])
return 1`

type ResetTenantAdminLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewResetTenantAdminLogic(ctx context.Context, s *svc.ServiceContext) *ResetTenantAdminLogic {
	return &ResetTenantAdminLogic{ctx: ctx, svcCtx: s, Logger: logx.WithContext(ctx)}
}
func (l *ResetTenantAdminLogic) ResetTenantAdmin(in *tenantpb.ResetTenantAdminRequest) (*tenantpb.ResetTenantAdminResponse, error) {
	tenant, release, err := managedTenant(l.ctx, l.svcCtx, in.Actor, in.TenantID, in.InstanceId)
	if err != nil {
		return nil, err
	}
	defer release()
	if tenant.Status != "active" || tenant.AdminAccountReady != 1 {
		return nil, xerr.NewErrCodeMsg(400, "请先启动已初始化的租户")
	}
	ctx, cancel := context.WithTimeout(l.ctx, 90*time.Second)
	defer cancel()
	random, err := jwtx.RandomToken()
	if err != nil {
		return nil, xerr.NewErrCode(xerr.SERVER_COMMON_ERROR)
	}
	password := random[:24]
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, xerr.NewErrCode(xerr.SERVER_COMMON_ERROR)
	}
	username, err := model.ResetTenantAdminDatabase(ctx, string(hash), func(ctx context.Context, input io.Reader) ([]byte, error) {
		return tenantSQL(ctx, l.svcCtx, tenant, input)
	})
	if err != nil {
		return nil, xerr.NewErrCodeMsg(500, "重置租户管理员失败")
	}
	// 仅清理该租户 Redis 中管理员 ID/用户名缓存和会话，禁止全库清空。
	output, err := compose(ctx, l.svcCtx, tenant, nil, "exec", "-T", "redis", "redis-cli", "--raw", "EVAL", resetAdminSessions, "0", username)
	if err != nil || strings.TrimSpace(string(output)) != "1" {
		return nil, xerr.NewErrCodeMsg(500, "管理员密码已更新，但清理旧会话失败，请重试重置")
	}
	return &tenantpb.ResetTenantAdminResponse{NewPassword: password}, nil
}
