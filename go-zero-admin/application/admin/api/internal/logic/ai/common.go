package ai

import (
	"context"

	"go-zero-admin/application/admin/api/internal/middleware"
	"go-zero-admin/application/admin/api/internal/svc"
	"go-zero-admin/application/admin/api/internal/types"
	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/pkg/xerr"
)

func actorForAi(ctx context.Context, s *svc.ServiceContext) (*aipb.Actor, error) {
	uid, _ := ctx.Value(middleware.CtxKeyUserID).(int64)
	dept, _ := ctx.Value(middleware.CtxKeyDeptId).(int64)
	if uid <= 0 || dept < 0 {
		return nil, xerr.NewErrCode(xerr.PERMISSION_DENIED)
	}
	if s.AiRpc == nil {
		return nil, xerr.NewErrCodeMsg(xerr.SERVICE_UNAVAILABLE, "AI 服务未配置")
	}
	return &aipb.Actor{UserId: uid, DeptId: dept}, nil
}

func checkedActor(ctx context.Context, s *svc.ServiceContext, req any) (*aipb.Actor, error) {
	if err := s.Validator.StructCtx(ctx, req); err != nil {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	return actorForAi(ctx, s)
}

func mapList[T, R any](list []T, convert func(T) R) []R {
	items := make([]R, len(list))
	for i, v := range list {
		items[i] = convert(v)
	}
	return items
}

func mapApp(a *aipb.App) types.AiApp {
	remaining := int64(16000)
	if a.InputRemaining != nil {
		remaining = a.GetInputRemaining()
	}
	return types.AiApp{Id: a.Id, Name: a.Name, Kind: a.Kind, Platform: a.Platform, Version: a.Version, Fields: mapList(a.Fields, mapField), Synced: a.Synced, InputRemaining: remaining}
}

func mapField(f *aipb.Field) types.AiField {
	return types.AiField{Name: f.Name, Label: f.Label, Type: f.Type, Required: f.Required, Options: append([]string{}, f.Options...), Default: f.Default, MaxLength: f.MaxLength}
}

func mapOption(v *aipb.Option) types.AiOption { return types.AiOption{Id: v.Id, Name: v.Name} }

func mapThread(t *aipb.Thread) types.AiThread {
	return types.AiThread{Id: t.Id, AppId: t.AppId, AppVersion: t.AppVersion, Title: t.Title, UpdatedAt: t.UpdatedAt}
}

// MapMessage 使历史消息与 SSE 终帧使用相同的空列表和未知用量语义。
func MapMessage(m *aipb.Message) types.AiMessage {
	return types.AiMessage{Id: m.Id, RequestId: m.RequestId, ThreadId: m.ThreadId, Question: m.Question, Answer: m.Answer,
		Sources: mapList(m.Sources, func(s *aipb.Source) types.AiSource { return types.AiSource{Title: s.Title, Content: s.Content} }),
		Status:  m.Status, Tokens: m.Tokens, CreatedAt: m.CreatedAt}
}

func saveApp(ctx context.Context, s *svc.ServiceContext, id int64, req *types.AiSaveAppReq) (*types.AiSaveAppResp, error) {
	actor, err := checkedActor(ctx, s, req)
	if err != nil {
		return nil, err
	}
	out, err := s.AiRpc.SaveApp(ctx, &aipb.SaveAppRequest{Actor: actor, Id: id, Name: req.Name, ConnectionName: req.ConnectionName,
		Kind: req.Kind, ExternalId: req.ExternalId, Enabled: req.Enabled, Version: req.Version,
		SyncFields: req.SyncFields, Constants: req.Constants, ReplaceConstants: req.Constants != nil,
		ConnectionId: req.ConnectionId, ConnectionVersion: req.ConnectionVersion})
	if err != nil {
		return nil, err
	}
	return &types.AiSaveAppResp{Id: out.Id}, nil
}
