package aiservicelogic

import (
	"database/sql"
	"encoding/json"
	"maps"

	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/model"
	"go-zero-admin/application/ai/rpc/internal/svc"
	"go-zero-admin/application/ai/rpc/internal/upstream"
)

// 只有显式同步才替换已发布表单。空数组表示上游确实无参数，旧工作流使用空配置。
type inputConfig struct {
	Fields    []upstream.Field  `json:"fields"`
	Constants map[string]string `json:"constants,omitempty"`
}

func readInputs(a model.AiApp) (inputConfig, error) {
	var cfg inputConfig
	if a.InputConfig.Valid {
		if err := json.Unmarshal([]byte(a.InputConfig.String), &cfg); err != nil || cfg.Fields == nil {
			return inputConfig{}, upstream.ErrConfig
		}
	}
	return cfg, nil
}

func fieldsInfo(fields []upstream.Field, hidden map[string]string) []*aipb.Field {
	list := make([]*aipb.Field, 0, len(fields))
	for _, f := range fields {
		if _, ok := hidden[f.Name]; ok {
			continue
		}
		list = append(list, &aipb.Field{Name: f.Name, Label: f.Label, Type: f.Type, Required: f.Required, Options: f.Options, Default: f.Default, MaxLength: f.MaxLength})
	}
	return list
}

func (l *SaveAppLogic) configureInputs(a *model.AiApp, conn svc.Connection, in *aipb.SaveAppRequest) error {
	if a.Platform != "dify" {
		if in.SyncFields || len(in.Constants) > 0 {
			return invalid()
		}
		return nil
	}
	var cfg inputConfig
	if a.Id > 0 {
		prev, err := l.svcCtx.Store.App(l.ctx, a.Id)
		if err != nil {
			return storeError(l.ctx, err)
		}
		if prev.Version != a.Version {
			return storeError(l.ctx, model.ErrConflict)
		}
		if model.SameTarget(prev, *a) {
			cfg, err = readInputs(prev)
			if err != nil {
				return storeError(l.ctx, err)
			}
		}
	}
	if in.SyncFields {
		out, err := conn.Client.Discover(l.ctx, "", 1, 1)
		if err != nil {
			return discoveryError(err)
		}
		if len(out.List) != 1 || out.List[0].Kind != a.Kind {
			return invalid()
		}
		cfg.Fields = out.List[0].Fields
	}
	if in.ReplaceConstants || len(in.Constants) > 0 {
		cfg.Constants = in.Constants
	}
	if err := upstream.ValidateConstants(upstream.App{Kind: a.Kind}, cfg.Fields, cfg.Constants); err != nil {
		return invalid()
	}
	if cfg.Fields != nil {
		data, err := json.Marshal(cfg)
		if err != nil || len(data) > 65535 {
			return invalid()
		}
		a.InputConfig = sql.NullString{String: string(data), Valid: true}
	}
	return nil
}

func prepareInput(a model.AiApp, req *aipb.SendMessageRequest) (upstream.Input, error) {
	cfg, err := readInputs(a)
	if err != nil {
		return upstream.Input{}, err
	}
	in := upstream.Input{Query: req.Question, Fields: cfg.Fields, Inputs: req.Inputs}
	if len(cfg.Constants) > 0 {
		for name := range cfg.Constants {
			if _, exists := req.Inputs[name]; exists {
				return upstream.Input{}, upstream.ErrInputs
			}
		}
		in.Inputs = maps.Clone(cfg.Constants)
		maps.Copy(in.Inputs, req.Inputs)
	}
	return in, upstream.ValidateInputs(upstream.App{Kind: a.Kind, ExternalId: a.ExternalId}, in)
}
