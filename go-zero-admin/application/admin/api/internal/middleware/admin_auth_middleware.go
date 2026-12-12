package middleware

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest/httpx"

	"go-zero-admin/application/admin/api/internal/svc"
	adminpb "go-zero-admin/application/admin/rpc/adminpb"
	"go-zero-admin/application/admin/rpc/client/profileservice"
	"go-zero-admin/pkg/jwtx"
	"go-zero-admin/pkg/xerr"
)

// context key 类型（避免冲突）
type ctxKey string

const (
	CtxKeyPolicy      ctxKey = "policy"
	CtxKeyUserID      ctxKey = "user_id"
	CtxKeyUsername    ctxKey = "username"
	CtxKeyDeptId      ctxKey = "dept_id"
	CtxKeySessionId   ctxKey = "session_id"
	CtxKeyAccessToken ctxKey = "access_token"
)

// ActorFromContext 只使用鉴权与请求元数据中间件写入的可信身份。
func ActorFromContext(ctx context.Context) *adminpb.Actor {
	userId, _ := ctx.Value(CtxKeyUserID).(int64)
	username, _ := ctx.Value(CtxKeyUsername).(string)
	deptId, _ := ctx.Value(CtxKeyDeptId).(int64)
	ip, _ := ctx.Value(CtxKeyClientIP).(string)
	ua, _ := ctx.Value(CtxKeyUserAgent).(string)
	return &adminpb.Actor{UserId: userId, Username: username, DeptId: deptId, Ip: ip, UserAgent: ua}
}

// PolicyFromContext 让业务层的二次鉴权沿用入口已核对版本的策略。
func PolicyFromContext(ctx context.Context) *svc.Policy {
	policy, _ := ctx.Value(CtxKeyPolicy).(*svc.Policy)
	return policy
}

// Authority Casbin 接口鉴权中间件
type Authority struct {
	secret            string
	sessions          *jwtx.SessionStore
	profiles          profileservice.ProfileService
	policyForRevision func(context.Context, int64) (*svc.Policy, error)
}

func NewAuthority(jwtSecret string, sessions *jwtx.SessionStore, profiles profileservice.ProfileService, policyForRevision func(context.Context, int64) (*svc.Policy, error)) *Authority {
	return &Authority{secret: jwtSecret, sessions: sessions, profiles: profiles, policyForRevision: policyForRevision}
}

// Handle JWT 解析 → Casbin 鉴权 → 注入 claims 到 context
func (a *Authority) Handle(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
			httpx.ErrorCtx(r.Context(), w, xerr.NewErrCode(xerr.TOKEN_EXPIRE_ERROR))
			return
		}
		tokenString := strings.TrimPrefix(authHeader, "Bearer ")
		claims, err := jwtx.ParseAccessToken(a.secret, tokenString)
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, xerr.NewErrCode(xerr.TOKEN_EXPIRE_ERROR))
			return
		}
		if _, err = a.sessions.Validate(r.Context(), claims.SessionId, claims.UserID, claims.ID); err != nil {
			code := uint32(xerr.SERVER_COMMON_ERROR)
			if errors.Is(err, jwtx.ErrSessionInvalid) {
				code = xerr.TOKEN_EXPIRE_ERROR
			}
			httpx.ErrorCtx(r.Context(), w, xerr.NewErrCode(code))
			return
		}
		current, err := a.profiles.GetAccessContext(r.Context(), &adminpb.GetAccessContextRequest{UserId: claims.UserID})
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
			return
		}
		if current.GetUserId() != claims.UserID || current.GetUsername() == "" {
			httpx.ErrorCtx(r.Context(), w, xerr.NewErrCode(xerr.PERMISSION_DENIED))
			return
		}
		if current.Status != 1 {
			_ = a.sessions.RevokeAll(r.Context(), claims.UserID)
			httpx.ErrorCtx(r.Context(), w, xerr.NewErrCode(xerr.USER_DISABLED))
			return
		}
		policy, err := a.policyForRevision(r.Context(), current.PolicyRevision)
		if err != nil || policy == nil {
			logx.WithContext(r.Context()).Error("鉴权策略版本未就绪")
			httpx.ErrorCtx(r.Context(), w, xerr.NewErrCode(xerr.SERVICE_UNAVAILABLE))
			return
		}
		deptId := current.DeptId
		if header := r.Header.Get("X-Dept-Id"); header != "" {
			selected, parseErr := strconv.ParseInt(header, 10, 64)
			if parseErr != nil || selected < 0 || (selected == 0 && current.DeptId != 0) || (selected > 0 && !slices.Contains(current.DepartmentIds, selected)) {
				httpx.ErrorCtx(r.Context(), w, xerr.NewErrCode(xerr.PERMISSION_DENIED))
				return
			}
			deptId = selected
		} else if deptId > 0 && !slices.Contains(current.DepartmentIds, deptId) {
			deptId = 0
			if len(current.DepartmentIds) > 0 {
				deptId = current.DepartmentIds[0]
			}
		}
		MarkAuditIdentity(r.Context(), claims.UserID, current.Username, deptId)
		ctx := context.WithValue(r.Context(), CtxKeyPolicy, policy)
		ctx = context.WithValue(ctx, CtxKeyUserID, claims.UserID)
		ctx = context.WithValue(ctx, CtxKeyUsername, current.Username)
		ctx = context.WithValue(ctx, CtxKeyDeptId, deptId)
		ctx = context.WithValue(ctx, CtxKeySessionId, claims.SessionId)
		ctx = context.WithValue(ctx, CtxKeyAccessToken, tokenString)
		if isOwnAccountRoute(r) {
			next(w, r.WithContext(ctx))
			return
		}

		sub := fmt.Sprintf("user:%d", claims.UserID)
		dom := fmt.Sprintf("dept:%d", deptId)
		obj := r.URL.Path
		act := r.Method

		ok, err := policy.Enforce(sub, dom, obj, act)
		if err != nil {
			logx.WithContext(r.Context()).Errorf("casbin enforce error: %v", err)
			httpx.ErrorCtx(r.Context(), w, xerr.NewErrCode(xerr.SERVER_COMMON_ERROR))
			return
		}
		if !ok {
			httpx.ErrorCtx(r.Context(), w, xerr.NewErrCode(xerr.PERMISSION_DENIED))
			return
		}

		next(w, r.WithContext(ctx))
	}
}

func isOwnAccountRoute(r *http.Request) bool {
	if r.Method == http.MethodPost && (r.URL.Path == "/v1/sys/auth/logout" || r.URL.Path == "/v1/sys/user/password/change" || r.URL.Path == "/v1/sys/notification/my/read") {
		return true
	}
	if r.Method == http.MethodGet && (r.URL.Path == "/v1/sys/auth/sessions" || r.URL.Path == "/v1/sys/auth/security-events" || r.URL.Path == "/v1/sys/dept/my" || r.URL.Path == "/v1/sys/notification/my" || r.URL.Path == "/v1/sys/menu/my" || r.URL.Path == "/v1/sys/menu/my/perm-codes") {
		return true
	}
	if r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/v1/sys/auth/sessions/") {
		return !strings.Contains(strings.TrimPrefix(r.URL.Path, "/v1/sys/auth/sessions/"), "/")
	}
	return false
}
