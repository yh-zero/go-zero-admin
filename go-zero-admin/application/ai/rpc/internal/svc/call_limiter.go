package svc

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"go-zero-admin/application/ai/rpc/internal/config"
	"go-zero-admin/pkg/xerr"
)

// 以 Redis 时钟清理过期的并发占用。每次尝试都有独立凭证，重复请求不能释放别人的占用。
// 限额在同一脚本内检查并扣减，日额度按北京时间零点重置。
var acquireSlot = redis.NewScript(`
local now = tonumber(redis.call('TIME')[1])
local member = ARGV[1]
local daily = tonumber(ARGV[4])
if redis.call('ZSCORE', KEYS[1], member) or redis.call('ZSCORE', KEYS[2], member) then return 1 end
for i=1,2 do
  local limit=tonumber(ARGV[i+1])
  if limit>0 or (i==1 and daily>0) then
    redis.call('ZREMRANGEBYSCORE', KEYS[i], '-inf', now)
    if limit>0 and redis.call('ZCARD', KEYS[i])>=limit then return i==1 and 'user' or 'app' end
  end
end
if daily>0 then
  local day=math.floor((now+28800)/86400)
  if tonumber(redis.call('GET',KEYS[3]) or '0')>=daily then return 'daily' end
  redis.call('INCR',KEYS[3])
  redis.call('EXPIREAT',KEYS[3],(day+1)*86400-28800)
end
for i=1,2 do
  if tonumber(ARGV[i+1])>0 or (i==1 and daily>0) then
    redis.call('ZADD',KEYS[i],now+125,member)
    redis.call('EXPIRE',KEYS[i],126)
  end
end
return 1
`)

var releaseSlot = redis.NewScript(`
local start=redis.call('ZSCORE',KEYS[1],ARGV[1])
redis.call('ZREM',KEYS[1],ARGV[1])
redis.call('ZREM',KEYS[2],ARGV[1])
if start and ARGV[2]=='1' then
  local now=tonumber(redis.call('TIME')[1])
  if math.floor((tonumber(start)-125+28800)/86400)==math.floor((now+28800)/86400)
    and tonumber(redis.call('GET',KEYS[3]) or '0')>0 then redis.call('DECR',KEYS[3]) end
end
return 1
`)

type CallLimiter struct {
	client           *redis.Redis
	prefix           string
	user, app, daily int
}

func newCallLimiter(l config.Limits, instance string) *CallLimiter {
	if l.UserConcurrent == 0 && l.AppConcurrent == 0 && l.UserDaily == 0 {
		return nil
	}
	if l.RedisHost == "" {
		panic("启用 AI 限额须配置 Redis 地址")
	}
	r, err := redis.NewRedis(redis.RedisConf{Host: l.RedisHost, Pass: l.RedisPass, Type: redis.NodeType, NonBlock: true})
	if err != nil {
		panic("AI 限额 Redis 配置无效")
	}
	return &CallLimiter{client: r, prefix: fmt.Sprintf("ai:{%x}:", sha256.Sum256([]byte(instance))), user: l.UserConcurrent, app: l.AppConcurrent, daily: l.UserDaily}
}

// Acquire 的归还函数只在尚未调用上游时退还当天次数。Redis 不可用时拒绝新请求。
func (l *CallLimiter) Acquire(ctx context.Context, user, app int64) (func(bool), error) {
	keys := []string{fmt.Sprintf("%su:%d", l.prefix, user), fmt.Sprintf("%sa:%d", l.prefix, app), fmt.Sprintf("%sd:%d", l.prefix, user)}
	member := uuid.NewString()
	release := func(sent bool) {
		releaseCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer stop()
		refund := 0
		if !sent && l.daily > 0 {
			refund = 1
		}
		if _, err := l.client.ScriptRunCtx(releaseCtx, releaseSlot, keys, member, refund); err != nil {
			logx.WithContext(ctx).Errorf("AI 并发占用释放失败，等待自动过期，错误类型 %T", err)
		}
	}
	acquireCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	result, err := l.client.ScriptRunCtx(acquireCtx, acquireSlot, keys, member, l.user, l.app, l.daily)
	if err == nil {
		switch result {
		case int64(1):
			return release, nil
		case "user":
			return nil, xerr.NewErrCodeMsg(429, "已达到 AI 个人并发上限，请等待当前请求完成后再试")
		case "app":
			return nil, xerr.NewErrCodeMsg(429, "已达到 AI 应用并发上限，请稍后再试")
		case "daily":
			return nil, xerr.NewErrCodeMsg(429, "已达到个人 AI 调用日限额，额度将于北京时间零点重置")
		}
	}
	// 超时可能发生在脚本已扣减、客户端未收到回复之后，只补偿这一张凭证。
	release(false)
	logx.WithContext(ctx).Errorf("AI 限额检查失败，错误类型 %T，返回类型 %T", err, result)
	return nil, xerr.NewErrCodeMsg(xerr.SERVICE_UNAVAILABLE, "暂时无法确认 AI 调用额度")
}
