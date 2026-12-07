package authservicelogic

import (
	"context"
	"errors"
	"strconv"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/sqlx"

	"github.com/zeromicro/go-zero/core/limit"
	adminpb "go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/internal/logic/securityevent"
	"go-zero-admin/application/admin/rpc/internal/model"
	"go-zero-admin/application/admin/rpc/internal/svc"
	"go-zero-admin/pkg/jwtx"
	"go-zero-admin/pkg/xerr"
)

type LoginLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

func NewLoginLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LoginLogic {
	return &LoginLogic{ctx: ctx, svcCtx: svcCtx, Logger: logx.WithContext(ctx)}
}

// Login 用户登录：验证码 → 查用户 → 校验密码 → 签发 JWT
func (l *LoginLogic) Login(in *adminpb.LoginRequest) (*adminpb.LoginResponse, error) {
	if len(in.Password) > 72 {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	// 限流：IP 维度 20 次/分钟 + 账号维度 10 次/分钟（go-zero PeriodLimit，Lua 原子）
	limiterIP := limit.NewPeriodLimit(60, 20, l.svcCtx.Redis, "admin:login:ip:")
	if code, err := limiterIP.TakeCtx(l.ctx, in.Ip); err != nil {
		return nil, xerr.NewErrCode(xerr.SERVER_COMMON_ERROR)
	} else if code == limit.OverQuota {
		return nil, xerr.NewErrCodeMsg(400, "登录过于频繁，请稍后再试")
	}
	limiterAcct := limit.NewPeriodLimit(60, 10, l.svcCtx.Redis, "admin:login:acct:")
	if code, err := limiterAcct.TakeCtx(l.ctx, in.Username); err != nil {
		return nil, xerr.NewErrCode(xerr.SERVER_COMMON_ERROR)
	} else if code == limit.OverQuota {
		return nil, xerr.NewErrCodeMsg(400, "登录尝试过多，请稍后再试")
	}

	// 1. 按服务端配置校验验证码
	if l.svcCtx.Config.Captcha.Enabled {
		if err := l.verifyCaptcha(in.CaptchaId, in.Captcha); err != nil {
			return nil, err
		}
	}

	// 2. 查用户
	user, err := l.svcCtx.SysUserModel.FindOneByUsernameForLogin(l.ctx, in.Username)
	if err != nil {
		if errors.Is(err, sqlx.ErrNotFound) {
			l.recordSecurityEvent(0, in.Username, securityevent.ActionLoginFailed, 2, in.Ip, in.UserAgent, "账号不存在")
			return nil, xerr.NewErrCode(xerr.USER_NOT_FOUND)
		}
		l.Errorf("query user error: %v", err)
		return nil, xerr.NewErrCode(xerr.DB_ERROR)
	}

	// 数据库排序规则可能让大小写或重音不同的名称命中同一账号，命中后统一按用户ID限流。
	limiterUser := limit.NewPeriodLimit(60, 10, l.svcCtx.Redis, "admin:login:user:")
	if code, err := limiterUser.TakeCtx(l.ctx, strconv.FormatUint(user.Id, 10)); err != nil {
		return nil, xerr.NewErrCode(xerr.SERVER_COMMON_ERROR)
	} else if code == limit.OverQuota {
		return nil, xerr.NewErrCodeMsg(400, "登录尝试过多，请稍后再试")
	}

	// 3. 校验状态
	if user.DeletedAt.Valid {
		return nil, xerr.NewErrCode(xerr.USER_NOT_FOUND)
	}
	if user.Status != 1 {
		l.recordSecurityEvent(int64(user.Id), user.Username, securityevent.ActionLoginFailed, 2, in.Ip, in.UserAgent, "账号已停用")
		return nil, xerr.NewErrCode(xerr.USER_DISABLED)
	}
	if user.LockedUntil.Valid && user.LockedUntil.Time.After(time.Now()) {
		return nil, xerr.NewErrCode(xerr.ACCOUNT_LOCKED)
	}

	// 4. 校验密码
	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(in.Password)); err != nil {
		locked, _, recordErr := l.svcCtx.SysUserModel.RecordLoginFailure(l.ctx, user.Id, loginMaxFailures(l.svcCtx.Config.Security.LoginMaxFailures), loginLockSeconds(l.svcCtx.Config.Security.LoginLockSeconds))
		if recordErr != nil {
			l.Errorf("record login failure error: %v", recordErr)
			return nil, loginFailureError(recordErr)
		}
		if locked {
			if l.svcCtx.NotificationModel != nil {
				if _, err := l.svcCtx.NotificationModel.Create(l.ctx, &adminpb.Actor{}, &model.NotificationRow{Title: "账号已临时锁定", Content: "连续密码失败达到上限，账号已临时锁定，请稍后重试或联系管理员。", Level: "warning", AudienceType: "USER", AudienceId: int64(user.Id)}); err != nil {
					l.Errorf("create login locked notification failed: %v", err)
				}
			}
			l.recordSecurityEvent(int64(user.Id), user.Username, securityevent.ActionLoginLocked, 2, in.Ip, in.UserAgent, "连续密码失败达到上限，账号临时锁定")
			return nil, xerr.NewErrCode(xerr.ACCOUNT_LOCKED)
		}
		l.recordSecurityEvent(int64(user.Id), user.Username, securityevent.ActionLoginFailed, 2, in.Ip, in.UserAgent, "密码错误")
		return nil, xerr.NewErrCode(xerr.USER_PASSWORD_ERROR)
	}

	// 5. 在用户行锁内核对密码/状态快照并创建会话，避免并发改密后签发旧凭据。
	expire := l.svcCtx.Config.JwtAuth.AccessExpire
	var session *jwtx.Session
	var refresh string
	err = l.svcCtx.SysUserModel.WithLoginUser(l.ctx, user.Id, user.PasswordHash, func(ctx context.Context, current *model.SysUser) error {
		var createErr error
		session, refresh, createErr = l.svcCtx.Sessions.Create(ctx, int64(current.Id), current.Username, current.DeptId.Int64, in.Ip, in.UserAgent, time.Duration(l.svcCtx.Config.JwtAuth.RefreshExpire)*time.Second)
		if createErr != nil {
			return sessionError(createErr)
		}
		return nil
	})
	if err != nil {
		l.revokeCreatedSession(session)
		if errors.Is(err, model.ErrPasswordChanged) {
			return nil, xerr.NewErrCode(xerr.USER_PASSWORD_ERROR)
		}
		if errors.Is(err, model.ErrUserDisabled) {
			return nil, xerr.NewErrCode(xerr.USER_DISABLED)
		}
		if errors.Is(err, model.ErrAccountLocked) {
			return nil, xerr.NewErrCode(xerr.ACCOUNT_LOCKED)
		}
		if errors.Is(err, sqlx.ErrNotFound) {
			return nil, xerr.NewErrCode(xerr.USER_NOT_FOUND)
		}
		if business, ok := xerr.AsCodeError(err); ok {
			return nil, business
		}
		return nil, xerr.NewErrCode(xerr.DB_ERROR)
	}
	token, err := jwtx.GenerateSessionAccessToken(l.svcCtx.Config.JwtAuth.AccessSecret, session, expire)
	if err != nil {
		l.revokeCreatedSession(session)
		return nil, xerr.NewErrCode(xerr.TOKEN_GENERATE_ERROR)
	}

	// 7. 更新最后登录信息（best effort，失败不阻断登录）
	l.updateLastLogin(int64(user.Id), in.Ip)
	l.maybeRecordAbnormalLogin(int64(user.Id), user.Username, in.Ip, in.UserAgent)
	l.recordSecurityEvent(int64(user.Id), user.Username, securityevent.ActionLoginSuccess, 1, in.Ip, in.UserAgent, "登录成功")

	return &adminpb.LoginResponse{
		AccessToken:      token,
		ExpiresAt:        time.Now().Unix() + expire,
		RefreshToken:     refresh,
		RefreshExpiresAt: session.ExpiresAt,
		SessionId:        session.Id,
	}, nil
}

func loginFailureError(err error) error {
	if errors.Is(err, model.ErrUserDisabled) {
		return xerr.NewErrCode(xerr.USER_DISABLED)
	}
	if errors.Is(err, sqlx.ErrNotFound) {
		return xerr.NewErrCode(xerr.USER_NOT_FOUND)
	}
	return xerr.NewErrCode(xerr.DB_ERROR)
}

func (l *LoginLogic) revokeCreatedSession(session *jwtx.Session) {
	if session == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(l.ctx), time.Second)
	defer cancel()
	_ = l.svcCtx.Sessions.Revoke(ctx, session.UserId, session.Id)
}

func (l *LoginLogic) verifyCaptcha(captchaID, captcha string) error {
	if captchaID == "" || captcha == "" {
		return xerr.NewErrCode(xerr.CAPTCHA_WRONG)
	}
	key := "captcha:" + captchaID
	stored, err := l.svcCtx.Redis.GetDelCtx(l.ctx, key)
	if err != nil {
		return xerr.NewErrCode(xerr.SERVER_COMMON_ERROR)
	}
	if stored == "" {
		return xerr.NewErrCode(xerr.CAPTCHA_EXPIRED)
	}
	if stored != captcha {
		return xerr.NewErrCode(xerr.CAPTCHA_WRONG)
	}
	return nil
}

func sessionError(err error) error {
	if errors.Is(err, jwtx.ErrSessionInvalid) {
		return xerr.NewErrCode(xerr.TOKEN_EXPIRE_ERROR)
	}
	return xerr.NewErrCode(xerr.SERVER_COMMON_ERROR)
}

func (l *LoginLogic) updateLastLogin(userID int64, ip string) {
	_ = l.svcCtx.SysUserModel.UpdateLastLogin(l.ctx, uint64(userID), ip)
}

func loginMaxFailures(value int) int {
	if value <= 0 {
		return 5
	}
	return value
}

func loginLockSeconds(value int64) int64 {
	if value <= 0 {
		return 900
	}
	return value
}

func (l *LoginLogic) recordSecurityEvent(userID int64, username, action string, result int32, ip, userAgent, detail string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(l.ctx), time.Second)
	defer cancel()
	if err := securityevent.Record(ctx, l.svcCtx.SysAuditLogModel, securityevent.Event{
		UserID: userID, Username: username, Action: action, Method: "POST", Path: "/v1/sys/auth/login",
		IP: ip, UserAgent: userAgent, Detail: detail, Result: result,
	}); err != nil {
		l.Errorf("record security event failed: %v", err)
	}
}

func (l *LoginLogic) maybeRecordAbnormalLogin(userID int64, username, ip, userAgent string) {
	days := l.svcCtx.Config.Security.AbnormalLoginLookbackDays
	if days <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(l.ctx), 2*time.Second)
	defer cancel()
	rows, total, err := l.svcCtx.SysAuditLogModel.ListAuditLogPage(ctx, model.AuditLogListFilter{
		Module: securityevent.Module, Action: securityevent.ActionLoginSuccess, UserId: userID,
		StartTime: time.Now().Add(-time.Duration(days) * 24 * time.Hour).Unix(),
	}, 1, 100)
	if err != nil {
		l.Errorf("query login history failed: %v", err)
		return
	}
	if total == 0 {
		return
	}
	knownIP := false
	knownDevice := false
	device := jwtx.DeviceName(userAgent)
	for _, row := range rows {
		if row.IP == ip {
			knownIP = true
		}
		if jwtx.DeviceName(row.UserAgent) == device {
			knownDevice = true
		}
	}
	if knownIP || knownDevice {
		return
	}
	l.recordSecurityEvent(userID, username, securityevent.ActionAbnormalLogin, 1, ip, userAgent, "检测到新设备和新 IP 登录")
}
