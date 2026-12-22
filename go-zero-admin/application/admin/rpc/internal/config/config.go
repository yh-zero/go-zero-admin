package config

import (
	"github.com/zeromicro/go-zero/core/stores/cache"
	"github.com/zeromicro/go-zero/zrpc"
)

// AbnormalLoginSummaryDays 是安全中心和工作区共同展示的异常登录统计窗口。
const AbnormalLoginSummaryDays = 7

type Config struct {
	zrpc.RpcServerConf

	Mysql struct {
		DataSource   string
		MaxOpenConns int `json:",default=0,env=GOZERO_MYSQL_MAX_OPEN_CONNS"`
		MaxIdleConns int `json:",default=0,env=GOZERO_MYSQL_MAX_IDLE_CONNS"`
	}

	SessionRedisMaxIdleConns int `json:",default=0,range=[0:2147483647],env=GOZERO_SESSION_REDIS_MAX_IDLE_CONNS"`

	CacheRedis         cache.CacheConf
	FileRpc            *zrpc.RpcClientConf `json:",optional"`
	DisableFileService bool                `json:",optional,env=GOZERO_DISABLE_FILE_SERVICE"`

	JwtAuth struct {
		AccessSecret  string
		AccessExpire  int64
		RefreshExpire int64 `json:",default=2592000"`
	}

	Captcha struct {
		Enabled       bool `json:",default=true"`
		ExpireSeconds int
	}

	Security struct {
		LoginMaxFailures          int   `json:",default=5"`
		LoginLockSeconds          int64 `json:",default=900"`
		AbnormalLoginLookbackDays int   `json:",default=30"`
	}

	DefaultUserPassword string `json:",optional"`

	// Audit 审计保留策略；RetentionDays=0 默认关闭自动删除。
	Audit struct {
		RetentionDays          int `json:",default=0,env=GOZERO_AUDIT_RETENTION_DAYS"`
		CleanupIntervalSeconds int `json:",default=3600"`
		CleanupBatchSize       int `json:",default=1000"`
	}

	// 导出正文与终态任务一同删除，默认保留。单批限制更小，避免大文件放大事务。
	Export struct {
		RetentionDays          int `json:",default=0,env=GOZERO_EXPORT_RETENTION_DAYS"`
		CleanupIntervalSeconds int `json:",default=3600"`
		CleanupBatchSize       int `json:",default=10"`
	}

	// 通知与已读记录共用单批行数上限，默认保留。
	Notification struct {
		RetentionDays          int `json:",default=0,env=GOZERO_NOTIFICATION_RETENTION_DAYS"`
		CleanupIntervalSeconds int `json:",default=3600"`
		CleanupBatchSize       int `json:",default=100"`
	}

	// AI 会话正文和调用记录独立保留，任一项为 0 时不清理该项。
	AiRetention struct {
		ContentDays            int `json:",default=0,env=GOZERO_AI_CONTENT_RETENTION_DAYS"`
		CallDays               int `json:",default=0,env=GOZERO_AI_CALL_RETENTION_DAYS"`
		CleanupIntervalSeconds int `json:",default=3600"`
		CleanupBatchSize       int `json:",default=50"`
	}
}
