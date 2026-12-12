package svc

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"go-zero-admin/application/ai/rpc/internal/model"
	"go-zero-admin/pkg/llm"
	"go-zero-admin/pkg/vectordb"
	"go-zero-admin/pkg/worker"
)

const KbIngestTimeout = 90 * time.Second
const kbCleanupTimeout = 5 * time.Second

// 摄取执行槽只持有队列、向量存储及带用量治理的 Embedding 客户端。
type kbIngestWorker struct {
	queue     *model.KbIngestQueue
	store     vectordb.Store
	embedder  *llm.Embedder
	modelName string
}

func (s *ServiceContext) ingestWorker() kbIngestWorker {
	return kbIngestWorker{queue: s.KbIngestQueue, store: s.VectorStore, embedder: s.Embedder, modelName: s.Config.AI.EmbeddingModel}
}

// NotifyKbIngest 只提示本实例重新核对 MySQL 队列；跨实例或漏通知仍由轮询兜底。
func (s *ServiceContext) NotifyKbIngest() {
	if pool := s.kbIngestPool.Load(); pool != nil {
		pool.Wake()
	}
}

func (s *ServiceContext) StartKbIngestWorkers(parent context.Context) func() {
	w := s.ingestWorker()
	if w.queue == nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(parent)
	reaper := startKbIngestReaper(ctx, 5*time.Second, func(ctx context.Context) {
		reapKbIngestAttempts(ctx, w.queue.Expired, w.store)
	})
	pool := worker.StartBackoff(ctx, 2, 250*time.Millisecond, 2*time.Second, w.claimAndRun)
	s.kbIngestPool.Store(pool)
	return func() {
		s.kbIngestPool.CompareAndSwap(pool, nil)
		cancel()
		pool.Stop()
		reaper.Stop()
	}
}

func (w kbIngestWorker) claimAndRun(ctx context.Context) bool {
	if w.embedder == nil || w.store == nil || checkKbVectorReady(ctx, w.store) != nil {
		return false
	}
	attempt, err := w.queue.Claim(ctx, uuid.NewString())
	if err != nil {
		if !errors.Is(err, model.ErrNotFound) && !errors.Is(err, context.Canceled) {
			logx.WithContext(ctx).Error("知识库后台任务领取失败")
		}
		return false
	}
	w.runKbIngest(ctx, attempt)
	return true
}

func startKbIngestReaper(ctx context.Context, interval time.Duration, reap func(context.Context)) *worker.Pool {
	return worker.Start(ctx, 1, interval, func(ctx context.Context) bool {
		// 最多 20 个过期作业，事实源 5 秒、每个索引删除 5 秒。
		scan, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		reap(scan)
		return false
	})
}

func reapKbIngestAttempts(ctx context.Context, expired func(context.Context) ([]*model.KbIngestAttempt, error), store vectordb.Store) {
	expiry, cancel := context.WithTimeout(ctx, kbCleanupTimeout)
	attempts, err := expired(expiry)
	cancel()
	if err != nil && !errors.Is(err, context.Canceled) {
		logx.WithContext(ctx).Error("知识库过期任务收敛失败")
	}
	for _, attempt := range attempts {
		if ctx.Err() != nil {
			return
		}
		if store == nil {
			continue
		}
		cleanup, cancel := context.WithTimeout(ctx, kbCleanupTimeout)
		// 进程可能在清理旧代次之前中断，恢复时一并补偿该作业接管的旧索引。
		ids := append([]uint64(nil), attempt.ChunkIds...)
		ids = append(ids, attempt.OldChunkIds...)
		if err := store.Delete(cleanup, ids); err != nil {
			logx.WithContext(cleanup).Errorf("知识库任务 %d 过期向量清理失败", attempt.Job.Id)
		}
		cancel()
	}
}

func (s kbIngestWorker) runKbIngest(parent context.Context, a *model.KbIngestAttempt) {
	ctx, cancel := context.WithTimeout(parent, KbIngestTimeout)
	defer cancel()
	ctx = WithUsageSource(ctx, a.Job.OwnerId, "kb_ingest", a.Job.RequestId, a.Job.Id, -1)
	if len(a.OldChunkIds) > 0 {
		if err := s.store.Delete(ctx, a.OldChunkIds); err != nil {
			logx.WithContext(ctx).Errorf("知识库任务 %d 旧向量清理失败，等待对账", a.Job.Id)
		}
	}
	err := s.ingestKbChunks(ctx, a.Job.DocId, a.Job.KbId, a.Job.OwnerId, a.Chunks, a.ChunkIds,
		func(ctx context.Context) error { return s.queue.Transition(ctx, a, "indexing", "", "", false) },
		func(ctx context.Context) error {
			return s.queue.Transition(ctx, a, "succeeded", "", s.modelName, false)
		},
		func(ctx context.Context, safeErr string) error {
			return s.queue.Transition(ctx, a, "failed", safeErr, "", false)
		},
	)
	if err != nil {
		logx.WithContext(ctx).Errorf("知识库后台任务 %d 未完成", a.Job.Id)
	}
}

// IngestKbChunks 保留同代次摄取能力，供专项回归及已存在的内部调用使用。
func (s *ServiceContext) IngestKbChunks(ctx context.Context, docId, kbId, ownerId int64, chunks []model.KbChunkRow, ids []uint64) error {
	return s.ingestWorker().ingestKbChunks(ctx, docId, kbId, ownerId, chunks, ids,
		func(ctx context.Context) error { return s.AiKbDocModel.MarkIndexing(ctx, docId, ids) },
		func(ctx context.Context) error {
			return s.AiKbDocModel.MarkIngested(ctx, docId, ids, s.Config.AI.EmbeddingModel)
		},
		func(ctx context.Context, safeErr string) error {
			return s.AiKbDocModel.MarkFailed(ctx, docId, ids, safeErr)
		},
	)
}

func (s kbIngestWorker) ingestKbChunks(ctx context.Context, docId, kbId, ownerId int64, chunks []model.KbChunkRow, ids []uint64, indexing, ready func(context.Context) error, failed func(context.Context, string) error) error {
	ctx = WithUsageSource(ctx, ownerId, "kb_ingest", "", docId, -1)
	fail := func(safeErr string) {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), kbCleanupTimeout)
		defer cancel()
		if err := failed(cleanup, safeErr); err != nil {
			logx.WithContext(cleanup).Errorf("文档 %d 失败终态或缓存未完成", docId)
		}
		if err := s.store.Delete(cleanup, ids); err != nil {
			logx.WithContext(cleanup).Errorf("文档 %d 本次向量清除失败，等待对账", docId)
		}
	}
	texts := make([]string, 0, len(chunks))
	for _, c := range chunks {
		texts = append(texts, c.Content)
	}
	vecs, err := s.embedder.Embed(ctx, texts)
	if err != nil {
		fail("向量化失败，请核对后手动重试")
		return err
	}
	if err := ctx.Err(); err != nil {
		fail("文档摄取超时或取消，请核对后手动重试")
		return err
	}
	if len(vecs) != len(chunks) || len(ids) != len(chunks) {
		fail("向量化结果不完整，请手动重试")
		return fmt.Errorf("文档 %d 摄取分块数量不一致", docId)
	}
	if err := indexing(ctx); err != nil {
		if !model.KbDocCommitted(err) {
			fail("文档状态已变化，请刷新状态")
			return err
		}
		logx.WithContext(ctx).Errorf("文档 %d 索引阶段已提交但缓存未刷新", docId)
	}
	points := make([]vectordb.Point, 0, len(chunks))
	for i, c := range chunks {
		points = append(points, vectordb.Point{ID: ids[i], Vector: vecs[i], KbID: kbId, OwnerID: ownerId, DocID: docId, TokenCount: c.TokenCount})
	}
	if err := s.store.Upsert(ctx, points); err != nil {
		fail("向量索引写入失败，请手动重试")
		return err
	}
	if err := ready(ctx); err != nil {
		if !model.KbDocCommitted(err) {
			fail("文档摄取未完成，请核对后手动重试")
		}
		return err
	}
	return nil
}
