package model

import (
	"context"
	"errors"

	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"go-zero-admin/pkg/dbschema"
)

const MaxAiCleanupBatch = 100

// AiRetention 由单个串行工作池持有。两种保留期各自从已提交的游标续查，
// 避免重复扫描仍须保留另一部分的历史记录。重启后可安全地从头检查。
type AiRetention struct {
	DB          sqlx.SqlConn
	Days, Batch int
	Content     bool
	after       string
	afterId     int64
}

type aiRetentionRow struct {
	Id        int64  `db:"id"`
	ThreadId  int64  `db:"thread_id"`
	HasDetail bool   `db:"has_detail"`
	CreatedAt string `db:"created_at"`
}

// 已彻底清理的记录使用固定时间，不再进入时间范围扫描。按时间和主键续查能覆盖同秒多条请求。
const aiRetentionPage = `SELECT id,thread_id,(app_name<>'') AS has_detail,
 DATE_FORMAT(created_at,'%Y-%m-%d %H:%i:%s') AS created_at
 FROM ai_call FORCE INDEX (idx_call_created)
 WHERE created_at>'1000-01-01' AND (created_at>? OR (created_at=? AND id>?))
 AND created_at<NOW()-INTERVAL ? DAY`

// Purge 返回本轮检查的行数，已被其他副本处理的记录也占批量预算。
func (p *AiRetention) Purge(ctx context.Context) (int64, error) {
	if p.Days < 1 || p.Days > 365000 || p.Batch < 1 || p.Batch > MaxAiCleanupBatch {
		return 0, errors.New("AI 清理参数无效")
	}
	after := p.after
	if after == "" {
		after = "1000-01-01"
	}
	var page []aiRetentionRow
	// 此处不加锁。写入时重新检查到期条件，保持与 ai-rpc 认领、结算一致的会话优先锁顺序。
	query := aiRetentionPage + schemaGuard + " ORDER BY ai_call.created_at,id LIMIT ?"
	if err := p.DB.QueryRowsCtx(ctx, &page, query, after, after, p.afterId, p.Days, p.Batch); err != nil || len(page) == 0 {
		return 0, err
	}
	var ids, threads []any
	for _, row := range page {
		if p.Content && row.ThreadId > 0 {
			threads = append(threads, row.ThreadId)
			ids = append(ids, row.Id)
		} else if !p.Content && row.HasDetail {
			ids = append(ids, row.Id)
		}
	}
	if len(ids) > 0 {
		err := p.DB.TransactCtx(ctx, func(ctx context.Context, tx sqlx.Session) error {
			return p.purgeRows(ctx, tx, ids, threads)
		})
		if err != nil {
			return 0, err
		}
	}
	last := page[len(page)-1]
	p.after, p.afterId = last.CreatedAt, last.Id
	return int64(len(page)), nil
}

func (p *AiRetention) purgeRows(ctx context.Context, tx sqlx.Session, ids, threads []any) error {
	// 扫描后若遇到迁移，整批重试，不允许空写入推进进程内游标。
	var versions []struct {
		Version int64 `db:"version"`
		Dirty   bool  `db:"dirty"`
	}
	if err := tx.QueryRowsCtx(ctx, &versions, "SELECT version,dirty FROM schema_migrations LIMIT 2 FOR SHARE"); err != nil {
		return err
	}
	if len(versions) != 1 || versions[0].Version != dbschema.RequiredVersion || versions[0].Dirty {
		return errors.New("AI 清理期间数据库版本发生变化")
	}
	calls := " WHERE id IN (" + inPlaceholders(len(ids)) + ") AND created_at<NOW()-INTERVAL ? DAY" + schemaGuard
	args := append(ids, p.Days)
	if p.Content {
		threadFilter := " WHERE id IN (" + inPlaceholders(len(threads)) + ")" + schemaGuard
		var locked []int64
		if err := tx.QueryRowsCtx(ctx, &locked, "SELECT id FROM ai_thread FORCE INDEX (PRIMARY)"+threadFilter+" ORDER BY id FOR UPDATE", threads...); err != nil {
			return err
		}
		// 最短保留期一天，超过两分钟的 running 已由 ai-rpc 视为未知且拒绝结算。
		if _, err := tx.ExecCtx(ctx, `UPDATE ai_call SET thread_id=0,question='',answer='',sources='',updated_at=updated_at`+
			calls+" AND thread_id>0 ORDER BY id", args...); err != nil {
			return err
		}
		// 无剩余消息时一并移除外部会话标识。仍有消息时只更新标题，不改变列表顺序。
		const firstMessage = " FROM ai_call FORCE INDEX (idx_call_thread) WHERE thread_id=ai_thread.id ORDER BY id LIMIT 1"
		if _, err := tx.ExecCtx(ctx, "DELETE FROM ai_thread"+threadFilter+" AND (SELECT id"+firstMessage+") IS NULL", threads...); err != nil {
			return err
		}
		if _, err := tx.ExecCtx(ctx, "UPDATE ai_thread SET title=(SELECT LEFT(TRIM(question),42)"+firstMessage+
			"),updated_at=updated_at"+threadFilter, threads...); err != nil {
			return err
		}
	} else {
		// 历史未过期时仍需按归属查原请求，且成功状态、用量属于消息契约。
		if _, err := tx.ExecCtx(ctx, `UPDATE ai_call SET app_name='',platform='',latency_ms=0,error_code='',updated_at=updated_at`+
			calls+" AND app_name<>'' ORDER BY id", args...); err != nil {
			return err
		}
	}
	// 两类数据均到期后只保留自增主键和唯一请求号。删除该行会使旧请求被重新认领。
	_, err := tx.ExecCtx(ctx, `UPDATE ai_call SET app_id=0,owner_id=0,dept_id=0,status='',tokens=NULL,
 created_at='1000-01-01',updated_at='1000-01-01'`+calls+" AND thread_id=0 AND app_name='' ORDER BY id", args...)
	return err
}
