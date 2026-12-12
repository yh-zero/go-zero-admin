package aiservicelogic

import (
	"context"
	"github.com/google/uuid"
	"strings"
	"time"
	"unicode/utf8"

	"go-zero-admin/application/ai/rpc/aipb"
	"go-zero-admin/application/ai/rpc/internal/model"
	"go-zero-admin/application/ai/rpc/internal/svc"
	"go-zero-admin/pkg/agenttools"
	"go-zero-admin/pkg/xerr"

	"github.com/zeromicro/go-zero/core/logx"
)

// 聊天和独立检索共用归属与就绪校验。此处只依赖只读元数据和召回能力。
type kbRetrieval struct {
	knowledge interface {
		RequireOwned(context.Context, int64, int64) error
	}
	documents interface {
		FindMetadataOwned(context.Context, int64, int64, int64) (*model.KbDocRow, error)
	}
	searcher agenttools.KbSearcher
}

func newKbRetrieval(s *svc.ServiceContext) kbRetrieval {
	return kbRetrieval{knowledge: s.AiKbModel, documents: s.AiKbDocModel, searcher: s.KbSearcher}
}

func (r kbRetrieval) check(ctx context.Context, ownerId, kbId, docId int64) error {
	if docId > 0 {
		doc, err := r.documents.FindMetadataOwned(ctx, kbId, docId, ownerId)
		if err != nil {
			return aiModelError(err)
		}
		if doc.Status != "ready" {
			return xerr.NewErrCodeMsg(409, "这篇资料尚未就绪，请在资料可用后重试")
		}
	} else if err := r.knowledge.RequireOwned(ctx, kbId, ownerId); err != nil {
		return aiModelError(err)
	}
	if r.searcher == nil {
		return xerr.NewErrCodeMsg(xerr.SERVICE_UNAVAILABLE, "知识库检索未配置，请联系管理员")
	}
	return nil
}

type SearchKbLogic struct {
	ctx       context.Context
	retrieval kbRetrieval
	logx.Logger
}

func NewSearchKbLogic(ctx context.Context, svcCtx *svc.ServiceContext) *SearchKbLogic {
	return &SearchKbLogic{
		ctx:       ctx,
		retrieval: newKbRetrieval(svcCtx),
		Logger:    logx.WithContext(ctx),
	}
}

func (l *SearchKbLogic) SearchKb(in *aipb.SearchKbRequest) (*aipb.SearchKbResponse, error) {
	if err := requireAiActor(in.GetActor()); err != nil {
		return nil, err
	}
	if in.KbId <= 0 || strings.TrimSpace(in.Query) == "" || !utf8.ValidString(in.Query) || len(in.Query) > 2000 {
		return nil, xerr.NewErrCode(xerr.REQUEST_PARAM_ERROR)
	}
	ctx, cancel := context.WithTimeout(l.ctx, 10*time.Second)
	defer cancel()
	// 先校验归属，避免越权请求触发向量化，也不向其透露检索配置。
	if err := l.retrieval.check(ctx, in.Actor.UserId, in.KbId, 0); err != nil {
		return nil, err
	}
	started := time.Now()
	ctx = svc.WithUsageSource(ctx, in.Actor.UserId, "kb_search", uuid.NewString(), in.KbId, -1)
	hits, err := l.retrieval.searcher.Search(ctx, in.Actor.UserId, in.KbId, in.Query)
	if err != nil || ctx.Err() != nil {
		if code, ok := xerr.AsCodeError(err); ok && (code.GetErrCode() == 429 || code.GetErrCode() == 503) {
			return nil, code
		}
		l.Error("知识库召回失败或超时")
		return nil, xerr.NewErrCodeMsg(xerr.SERVICE_UNAVAILABLE, "知识库检索暂不可用，请稍后重试")
	}
	list := make([]*aipb.KbSearchHit, 0, len(hits))
	for _, hit := range hits {
		list = append(list, &aipb.KbSearchHit{ChunkId: hit.ChunkID, KbId: hit.KbID, DocId: hit.DocID, DocTitle: hit.DocTitle, Snippet: hit.Snippet, Score: hit.Score})
	}
	return &aipb.SearchKbResponse{List: list, ElapsedMs: time.Since(started).Milliseconds()}, nil
}
