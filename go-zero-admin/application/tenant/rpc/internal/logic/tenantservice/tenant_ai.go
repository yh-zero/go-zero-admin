package tenantservicelogic

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/url"
	"path"
	"slices"
	"strings"

	"go-zero-admin/application/tenant/rpc/internal/config"
)

// 与 ai-rpc 的完整前缀规则一致。快照加载还会展开环境变量，不能允许地址含变量引用。
func tenantAIBases(raw string) (string, error) {
	var bases []string
	for item := range strings.SplitSeq(raw, ",") {
		base := strings.TrimRight(strings.TrimSpace(item), "/")
		if base == "" && strings.TrimSpace(item) == "" {
			continue
		}
		u, err := url.Parse(base)
		if err != nil || len(base) > 512 || u.Hostname() == "" || u.User != nil ||
			(u.Scheme != "http" && u.Scheme != "https") || strings.ContainsAny(base, "?#%\\$ \r\n\t") ||
			(u.Path != "" && path.Clean(u.Path) != u.Path) {
			return "", errors.New("租户 AI 地址配置无效")
		}
		if !slices.Contains(bases, base) {
			bases = append(bases, base)
		}
	}
	return strings.Join(bases, ","), nil
}

// 创建时生成一次，由独占写入的租户快照保管。启动、恢复时沿用原快照。
func configureTenantAI(ai map[string]any, c config.Config, instance string, cache map[string]any) error {
	cfg := c.Tenant
	ai["InstanceId"] = instance
	ai["Timeout"] = 120000
	delete(ai, "CacheRedis")
	bases, err := tenantAIBases(cfg.AiAllowedBases)
	if err != nil {
		return err
	}
	if bases != "" {
		if !validInstance(instance) {
			return errors.New("租户 AI 实例标识无效")
		}
		var key [32]byte
		if _, err := rand.Read(key[:]); err != nil {
			return errors.New("生成租户 AI 连接主密钥失败")
		}
		ai["AllowedBases"] = bases
		ai["ConnectionKey"] = base64.StdEncoding.EncodeToString(key[:])
	}
	if cfg.AiUserConcurrent > 0 || cfg.AiAppConcurrent > 0 || cfg.AiUserDaily > 0 {
		limits := map[string]any{
			"RedisHost": cache["Host"], "UserConcurrent": cfg.AiUserConcurrent,
			"AppConcurrent": cfg.AiAppConcurrent, "UserDaily": cfg.AiUserDaily,
		}
		if pass, ok := cache["Pass"].(string); ok && pass != "" {
			limits["RedisPass"] = pass
		}
		ai["Limits"] = limits
	}
	return nil
}
