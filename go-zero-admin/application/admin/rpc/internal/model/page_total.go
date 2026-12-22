package model

import (
	"context"
	"errors"
	"math"
	"sync"

	"github.com/zeromicro/go-zero/core/stores/sqlc"
	"github.com/zeromicro/go-zero/core/threading"
)

// 两次查询共用调用方构造的 FROM 和权限条件，筛选值仅通过 args 传入。
func listPageByID[T any](ctx context.Context, conn sqlc.CachedConn, columns, from string, args []any, page, size int64, counts *countGroup) ([]*T, int64, error) {
	if page <= 0 {
		page = 1
	}
	if size <= 0 {
		size = 20
	}
	var rows []*T
	// 偏移量超出 int64 时必然越界，直接查总数，避免乘法回绕到首页。
	if page-1 <= math.MaxInt64/size {
		offset := (page - 1) * size
		query := "SELECT " + columns + from + " ORDER BY id DESC LIMIT ? OFFSET ?"
		if err := conn.QueryRowsNoCacheCtx(ctx, &rows, query, append(args, size, offset)...); err != nil {
			return nil, 0, err
		}
		// 不满一页能直接得到精确总数。非首页的空页可能已越界，仍须统计。
		if n := int64(len(rows)); n < size && (offset == 0 || n > 0) {
			return rows, offset + n, nil
		}
	}
	total, err := counts.read(ctx, func(ctx context.Context) (int64, error) {
		var n int64
		err := conn.QueryRowNoCacheCtx(ctx, &n, "SELECT COUNT(*)"+from, args...)
		return n, err
	})
	if err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// 每组只用于同一数据库的一个固定计数条件。查询开始时封闭该批，
// 后来的请求排入下一批，避免写入提交后的读请求拿到先前的快照。
type countGroup struct {
	mu      sync.Mutex
	running bool
	pending *countBatch
}

type countBatch struct {
	ctx     context.Context
	cancel  context.CancelFunc
	query   func(context.Context) (int64, error)
	waiters int
	done    chan struct{}
	total   int64
	err     error
}

func (g *countGroup) read(ctx context.Context, query func(context.Context) (int64, error)) (int64, error) {
	if g == nil {
		return query(ctx)
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	g.mu.Lock()
	b := g.pending
	if b == nil {
		shared, cancel := context.WithCancel(context.WithoutCancel(ctx))
		b = &countBatch{ctx: shared, cancel: cancel, query: query, done: make(chan struct{})}
		g.pending = b
	}
	b.waiters++
	if !g.running {
		g.running = true
		go g.run()
	}
	g.mu.Unlock()

	select {
	case <-b.done:
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		return b.total, b.err
	case <-ctx.Done():
		g.mu.Lock()
		b.waiters--
		if b.waiters == 0 {
			b.cancel()
			if g.pending == b {
				g.pending = nil
			}
		}
		g.mu.Unlock()
		return 0, ctx.Err()
	}
}

var errCountFailed = errors.New("分页统计异常")

func (g *countGroup) run() {
	for {
		g.mu.Lock()
		b := g.pending
		if b == nil {
			g.running = false
			g.mu.Unlock()
			return
		}
		g.pending = nil
		g.mu.Unlock()

		b.err = errCountFailed
		threading.RunSafeCtx(b.ctx, func() { b.total, b.err = b.query(b.ctx) })
		b.cancel()
		close(b.done)
	}
}
