package aiservicelogic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/model"
	"go-zero-admin/application/ai/rpc/internal/svc"
	"go-zero-admin/application/ai/rpc/internal/upstream"
	"go-zero-admin/pkg/xerr"
)

func invalid() error { return xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR) }

func denied() error { return xerr.NewErrCode(xerr.PERMISSION_DENIED) }

func unavailable() error {
	return xerr.NewErrCodeMsg(xerr.SERVICE_UNAVAILABLE, "AI 连接不可用，请检查服务端配置")
}

func storeError(ctx context.Context, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, upstream.ErrInputs):
		return xerr.NewErrCodeMsg(xerr.REQUEST_PARAM_ERROR, "请核对应用所需的输入参数")
	case errors.Is(err, upstream.ErrConfig):
		return unavailable()
	case errors.Is(err, model.ErrInvalidRole):
		return invalid()
	case errors.Is(err, model.ErrNotFound):
		return xerr.NewErrCode(xerr.NOT_FOUND)
	case errors.Is(err, model.ErrConflict):
		return xerr.NewErrCodeMsg(409, "应用已变更、会话处理中或请求已提交，请刷新后核对")
	case errors.Is(err, context.Canceled):
		return xerr.NewErrCode(xerr.REQUEST_CANCELED)
	case errors.Is(err, context.DeadlineExceeded):
		return xerr.NewErrCode(xerr.REQUEST_TIMEOUT)
	default:
		logx.WithContext(ctx).Errorf("AI 数据操作失败，错误类型 %T", err)
		return xerr.NewErrCode(xerr.DB_ERROR)
	}
}

func authorize(ctx context.Context, s *svc.ServiceContext, actor *aipb.Actor, method, path string) (model.Scope, error) {
	if actor.GetUserId() <= 0 || actor.DeptId < 0 {
		return model.Scope{}, denied()
	}
	scope, err := s.Store.Authorize(ctx, actor.UserId, actor.DeptId, method, path)
	if errors.Is(err, model.ErrNotFound) {
		return scope, denied()
	}
	return scope, storeError(ctx, err)
}

// 应用和角色映射由所有部门共用，单个部门的动作授权不能修改其他部门的配置。
func authorizeManagement(ctx context.Context, s *svc.ServiceContext, actor *aipb.Actor, method, path string) error {
	scope, err := authorize(ctx, s, actor, method, path)
	if err != nil {
		return err
	}
	if !scope.Admin {
		return denied()
	}
	return nil
}

func pageBounds(page, size int64) (int64, int64, error) {
	if page < 0 || page > 1000000 || size < 0 || size > 100 {
		return 0, 0, invalid()
	}
	if size == 0 {
		size = 20
	}
	return (max(page, 1) - 1) * size, size, nil
}

func validText(v string, n int) bool {
	return utf8.ValidString(v) && utf8.RuneCountInString(v) <= n && !strings.ContainsRune(v, 0)
}

func validApp(a model.AiApp, conn svc.Connection) bool {
	return conn.Client != nil && conn.Protocol != "auto" && a.ConnectionId == conn.Id && a.Platform == conn.Platform && (upstream.App{Kind: a.Kind, ExternalId: a.ExternalId}).Valid(conn.Platform)
}

func appInfo(a model.AiApp, admin bool) (*aipb.App, error) {
	cfg, err := readInputs(a)
	if err != nil {
		return nil, err
	}
	remaining := upstream.RemainingInputRunes(cfg.Constants)
	item := &aipb.App{Id: a.Id, Name: a.Name, Platform: a.Platform, Kind: a.Kind, Version: a.Version, Synced: cfg.Fields != nil, InputRemaining: &remaining}
	if admin {
		item.Constants = cfg.Constants
		item.Fields = fieldsInfo(cfg.Fields, nil)
	} else {
		item.Fields = fieldsInfo(cfg.Fields, cfg.Constants)
	}
	return item, nil
}

func options(rows []model.Option) []*aipb.Option {
	out := make([]*aipb.Option, len(rows))
	for i, v := range rows {
		out[i] = &aipb.Option{Id: v.Id, Name: v.Name}
	}
	return out
}

func threadInfo(t model.AiThread) *aipb.Thread {
	return &aipb.Thread{Id: t.Id, AppId: t.AppId, AppVersion: t.AppVersion, Title: t.Title, UpdatedAt: t.UpdatedAt.Unix()}
}

func tokens(t sql.NullInt64) *int64 {
	if t.Valid {
		return &t.Int64
	}
	return nil
}

func message(c model.AiCall) (*aipb.Message, error) {
	m := &aipb.Message{Id: c.Id, RequestId: c.RequestId, ThreadId: c.ThreadId, Question: c.Question, Answer: c.Answer, Status: c.Status, Tokens: tokens(c.Tokens), CreatedAt: c.CreatedAt.Unix()}
	if c.Sources != "" {
		if err := json.Unmarshal([]byte(c.Sources), &m.Sources); err != nil {
			return nil, err
		}
	}
	return m, nil
}
