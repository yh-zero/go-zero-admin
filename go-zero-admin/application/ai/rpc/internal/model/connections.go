package model

import (
	"context"
	"errors"

	"github.com/go-sql-driver/mysql"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

// 列表不读取密文。只有绑定和执行请求时才需要完整配置。
func (s *Store) Connections(ctx context.Context) ([]AiConnection, error) {
	var list []AiConnection
	err := s.db.QueryRowsPartialCtx(ctx, &list, "SELECT id,name,platform,base_url,protocol,enabled,version FROM ai_connection ORDER BY name")
	return list, err
}

func (s *Store) Connection(ctx context.Context, name string) (AiConnection, error) {
	var c AiConnection
	err := s.db.QueryRowCtx(ctx, &c, "SELECT "+aiConnectionRows+" FROM ai_connection WHERE name=?", name)
	return c, err
}

func (s *Store) ConnectionById(ctx context.Context, id int64) (AiConnection, error) {
	var c AiConnection
	err := s.db.QueryRowCtx(ctx, &c, "SELECT "+aiConnectionRows+" FROM ai_connection WHERE id=?", id)
	return c, err
}

func (s *Store) CreateConnection(ctx context.Context, c AiConnection) error {
	_, err := s.db.ExecCtx(ctx, `INSERT INTO ai_connection (name,platform,base_url,api_key_encrypted,protocol,enabled)
 VALUES (?,?,?,?,?,?)`, c.Name, c.Platform, c.BaseUrl, c.ApiKeyEncrypted, c.Protocol, c.Enabled)
	var dup *mysql.MySQLError
	if errors.As(err, &dup) && dup.Number == 1062 {
		return ErrConflict
	}
	return err
}

// 密钥可能直接标识另一个 Dify 应用。原授权和会话不能跨目标继承。
func (s *Store) UpdateConnection(ctx context.Context, c AiConnection, reset bool) error {
	return s.db.TransactCtx(ctx, func(ctx context.Context, tx sqlx.Session) error {
		if err := changed(tx.ExecCtx(ctx, `UPDATE ai_connection SET api_key_encrypted=?,protocol=?,enabled=?,version=version+1 WHERE id=? AND version=?`, c.ApiKeyEncrypted, c.Protocol, c.Enabled, c.Id, c.Version)); err != nil {
			return err
		}
		if !reset {
			return nil
		}
		if _, err := tx.ExecCtx(ctx, "UPDATE ai_app SET enabled=0,version=version+1,input_config=NULL WHERE connection_id=? AND deleted=0", c.Id); err != nil {
			return err
		}
		_, err := tx.ExecCtx(ctx, `DELETE r FROM ai_app_role r JOIN ai_app a ON a.id=r.app_id WHERE a.connection_id=? AND a.deleted=0`, c.Id)
		return err
	})
}

func (s *Store) DeleteConnection(ctx context.Context, id, version int64) error {
	return s.db.TransactCtx(ctx, func(ctx context.Context, tx sqlx.Session) error {
		var current int64
		if err := tx.QueryRowCtx(ctx, &current, "SELECT version FROM ai_connection WHERE id=? FOR UPDATE", id); err != nil {
			return err
		}
		var used bool
		if err := tx.QueryRowCtx(ctx, &used, "SELECT EXISTS(SELECT 1 FROM ai_app WHERE connection_id=? AND deleted=0)", id); err != nil {
			return err
		}
		if used || current != version {
			return ErrConflict
		}
		return changed(tx.ExecCtx(ctx, "DELETE FROM ai_connection WHERE id=? AND version=?", id, version))
	})
}

// 应用始终按创建时的连接 ID 区分静态和动态配置，防止同名重建后改投其他地址。
type BoundApp struct {
	AiApp
	BaseUrl           string `db:"base_url"`
	Protocol          string `db:"protocol"`
	ConnectionVersion int64  `db:"connection_version"`
	ApiKeyEncrypted   string `db:"api_key_encrypted"`
}

const boundColumns = `a.id,a.name,a.platform,a.kind,a.version,a.connection_name,a.connection_id,a.input_config,
 COALESCE(c.base_url,'') AS base_url,COALESCE(c.protocol,'') AS protocol,COALESCE(c.version,0) AS connection_version`
const boundFrom = ` FROM ai_app a LEFT JOIN ai_connection c ON c.id=a.connection_id AND c.enabled=1
 AND c.platform=a.platform AND c.name=CAST(a.connection_name AS BINARY)
 WHERE (a.connection_id=0 OR c.id IS NOT NULL) AND `
