package model

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// 调用上限为 90 秒。进程中途退出后，不推断成功或重放请求，读取时将过期记录视为结果未知。
const callStatus = "IF(c.status='running' AND c.created_at<NOW()-INTERVAL 2 MINUTE,'unknown',c.status)"
const messageColumns = "c.id,c.request_id,c.thread_id,c.question,c.answer,c.sources," + callStatus + " AS status,c.tokens,c.created_at"

type ChatPage struct {
	Offset, Limit, BeforeId, BeforeUpdatedAt int64
}

type ChatResult[T any] struct {
	List    []T
	Total   int64
	HasMore bool
}

func (r *ChatResult[T]) readPage(ctx context.Context, tx sqlx.Session, p ChatPage, query string, args []any) error {
	if r.Total <= p.Offset {
		return nil
	}
	if p.BeforeId == 0 {
		r.HasMore = r.Total > p.Offset+p.Limit
		return tx.QueryRowsPartialCtx(ctx, &r.List, query+" LIMIT ?,?", append(args, p.Offset, p.Limit)...)
	}
	// 总数保留完整筛选范围。游标续查多取一条，避免为判断是否还有更早记录再计数。
	if err := tx.QueryRowsPartialCtx(ctx, &r.List, query+" LIMIT ?", append(args, p.Limit+1)...); err != nil {
		return err
	}
	if int64(len(r.List)) > p.Limit {
		r.HasMore = true
		r.List = r.List[:p.Limit]
	}
	return nil
}

func (s *Store) Threads(ctx context.Context, sc Scope, keyword string, p ChatPage) (ChatResult[AiThread], error) {
	where, args := sc.visible()
	from := " FROM ai_thread t JOIN ai_app a ON a.id=t.app_id WHERE " + where + " AND t.owner_id=? AND t.dept_id=?"
	args = append(args, sc.UserId, sc.DeptId)
	if keyword != "" {
		from += " AND INSTR(t.title,?)>0"
		args = append(args, keyword)
	}
	var result ChatResult[AiThread]
	err := s.db.TransactCtx(ctx, func(ctx context.Context, tx sqlx.Session) error {
		if err := tx.QueryRowCtx(ctx, &result.Total, "SELECT COUNT(*)"+from, args...); err != nil {
			return err
		}
		if p.BeforeId != 0 {
			// 驱动按读取 DATETIME 时的连接时区回写时间参数，避免依赖 MySQL 会话或宿主时区。
			at := time.Unix(p.BeforeUpdatedAt, 0)
			from += " AND (t.updated_at<? OR (t.updated_at=? AND t.id<?))"
			args = append(args, at, at, p.BeforeId)
		}
		return result.readPage(ctx, tx, p, "SELECT t.id,t.app_id,t.app_version,t.title,t.updated_at"+from+" ORDER BY t.updated_at DESC,t.id DESC", args)
	})
	return result, err
}

func (s *Store) History(ctx context.Context, sc Scope, id int64, p ChatPage) (AiThread, ChatResult[AiCall], error) {
	var thread AiThread
	var result ChatResult[AiCall]
	where, args := sc.visible()
	err := s.db.TransactCtx(ctx, func(ctx context.Context, tx sqlx.Session) error {
		if err := tx.QueryRowPartialCtx(ctx, &thread, `SELECT t.id,t.app_id,t.app_version,t.title,t.updated_at FROM ai_thread t
 JOIN ai_app a ON t.app_id=a.id WHERE `+where+" AND t.id=? AND t.owner_id=? AND t.dept_id=?", append(args, id, sc.UserId, sc.DeptId)...); err != nil {
			return err
		}
		if err := tx.QueryRowCtx(ctx, &result.Total, "SELECT COUNT(*) FROM ai_call WHERE thread_id=?", id); err != nil {
			return err
		}
		query := "SELECT " + messageColumns + " FROM ai_call c WHERE c.thread_id=?"
		params := []any{id}
		if p.BeforeId != 0 {
			query += " AND c.id<?"
			params = append(params, p.BeforeId)
		}
		return result.readPage(ctx, tx, p, query+" ORDER BY c.id DESC", params)
	})
	return thread, result, err
}

func (s *Store) Lookup(ctx context.Context, sc Scope, requestId string) (AiCall, error) {
	var msg AiCall
	where, args := sc.visible()
	err := s.db.QueryRowPartialCtx(ctx, &msg, "SELECT "+messageColumns+" FROM ai_call c JOIN ai_app a ON c.app_id=a.id WHERE "+where+
		" AND c.request_id=? AND c.owner_id=? AND c.dept_id=? AND c.thread_id>0", append(args, requestId, sc.UserId, sc.DeptId)...)
	return msg, err
}

type Reservation struct {
	App    BoundApp
	Thread AiThread
	Call   AiCall
}

// 锁只覆盖认领，不跨越网络请求。请求号唯一约束也涵盖两个同时发起的新会话。
func (s *Store) Reserve(ctx context.Context, sc Scope, appId, threadId int64, requestId, question, upstreamUser string, check func(BoundApp) error) (Reservation, error) {
	var r Reservation
	err := s.db.TransactCtx(ctx, func(ctx context.Context, tx sqlx.Session) error {
		where, args := sc.visible()
		if err := tx.QueryRowPartialCtx(ctx, &r.App, "SELECT "+boundColumns+",a.external_id,COALESCE(c.api_key_encrypted,'') AS api_key_encrypted"+boundFrom+where+" AND a.id=? FOR SHARE", append(args, appId)...); err != nil {
			return err
		}
		if check != nil {
			if err := check(r.App); err != nil {
				return err
			}
		}
		if threadId == 0 {
			title := []rune(strings.TrimSpace(question))
			title = title[:min(len(title), 42)]
			res, err := tx.ExecCtx(ctx, "INSERT INTO ai_thread(app_id,app_version,owner_id,dept_id,title,upstream_user) VALUES(?,?,?,?,?,?)", appId, r.App.Version, sc.UserId, sc.DeptId, string(title), upstreamUser)
			if err != nil {
				return err
			}
			threadId, err = res.LastInsertId()
			if err != nil {
				return err
			}
			r.Thread.Id = threadId
			r.Thread.UpstreamUser = upstreamUser
		} else {
			if err := tx.QueryRowCtx(ctx, &r.Thread, "SELECT "+aiThreadRows+" FROM ai_thread WHERE id=? AND app_id=? AND owner_id=? AND dept_id=? FOR UPDATE", threadId, appId, sc.UserId, sc.DeptId); err != nil {
				return err
			}
			if r.Thread.AppVersion != r.App.Version || (r.Thread.UpstreamUser != "" && r.Thread.UpstreamUser != upstreamUser) {
				return ErrConflict
			}
			// 已持有会话锁。对最后一条调用作当前读，避免等待锁期间建立的旧快照漏掉并发请求。
			var pending int
			err := tx.QueryRowCtx(ctx, &pending, "SELECT (status='running' AND created_at>=NOW()-INTERVAL 2 MINUTE) FROM ai_call WHERE thread_id=? ORDER BY id DESC LIMIT 1 FOR SHARE", threadId)
			if err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
			if pending != 0 {
				return ErrConflict
			}
		}
		res, err := tx.ExecCtx(ctx, `INSERT INTO ai_call(request_id,app_id,app_name,platform,thread_id,owner_id,dept_id,question,status)
 VALUES(?,?,?,?,?,?,?,?,'running')`, requestId, appId, r.App.Name, r.App.Platform, threadId, sc.UserId, sc.DeptId, question)
		if err != nil {
			var dup *mysql.MySQLError
			if errors.As(err, &dup) && dup.Number == 1062 {
				return ErrConflict
			}
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		r.Call = AiCall{Id: id, RequestId: requestId, ThreadId: threadId, Question: question}
		return tx.QueryRowPartialCtx(ctx, &r.Call, "SELECT created_at FROM ai_call WHERE id=?", id)
	})
	return r, err
}

// 旧请求的迟到回执不能覆盖新会话标识。保存失败时不发布成功终帧。
func (s *Store) Finish(ctx context.Context, c AiCall, session string) error {
	return s.db.TransactCtx(ctx, func(ctx context.Context, tx sqlx.Session) error {
		// 和认领保持相同锁顺序，调用已过期时一并回滚会话更新。
		if _, err := tx.ExecCtx(ctx, "UPDATE ai_thread SET session_id=IF(?='',session_id,?),updated_at=NOW() WHERE id=?", session, session, c.ThreadId); err != nil {
			return err
		}
		return changed(tx.ExecCtx(ctx, `UPDATE ai_call SET status=?,answer=?,sources=?,latency_ms=?,tokens=?,error_code=?
 WHERE id=? AND thread_id=? AND status='running' AND created_at>=NOW()-INTERVAL 2 MINUTE`, c.Status, c.Answer, c.Sources, c.LatencyMs, c.Tokens, c.ErrorCode, c.Id, c.ThreadId))
	})
}
