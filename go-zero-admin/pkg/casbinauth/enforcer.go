// Package casbinauth Casbin enforcer 构建（domains 模型，dom=部门）
package casbinauth

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"unicode"

	"github.com/casbin/casbin/v2"
	"github.com/casbin/casbin/v2/model"
	"github.com/casbin/casbin/v2/persist"
)

// ModelText Casbin domains 模型（dom = 部门）
const ModelText = `
[request_definition]
r = sub, dom, obj, act

[policy_definition]
p = sub, dom, obj, act

[role_definition]
g = _, _, _

[policy_effect]
e = some(where (p.eft == allow))

[matchers]
m = (g(r.sub, p.sub, r.dom) || g(r.sub, p.sub, "*")) && (r.dom == p.dom || p.dom == "*") && keyMatch2(r.obj, p.obj) && (r.act == p.act || p.act == "*")
`

// PolicyRule 策略规则（与 admin.proto 的 PolicyRule 对齐，pkg 不依赖 internal 包）
type PolicyRule struct {
	Ptype string `db:"ptype"`
	V0    string `db:"v0"`
	V1    string `db:"v1"`
	V2    string `db:"v2"`
	V3    string `db:"v3"`
	V4    string `db:"v4"`
	V5    string `db:"v5"`
}

// sliceAdapter 内存策略 adapter
type sliceAdapter struct {
	rules []PolicyRule
}

func (a *sliceAdapter) LoadPolicy(m model.Model) error {
	for i, r := range a.rules {
		fields, err := r.fields()
		if err == nil {
			err = persist.LoadPolicyArray(fields, m)
		}
		if err != nil {
			return fmt.Errorf("策略快照第 %d 行: %w", i+1, err)
		}
	}
	return nil
}

// ValidRoleCode 保留原有业务角色编码；主体类型在 Casbin 内部显式区分。
func ValidRoleCode(code string) bool {
	lower := strings.ToLower(code)
	return code != "" && strings.TrimSpace(code) == code && strings.IndexFunc(code, unicode.IsControl) < 0 &&
		code != "*" && !strings.HasPrefix(lower, "user:") && !strings.HasPrefix(lower, "role:") && !strings.HasPrefix(lower, "dept:")
}

func numbered(value, prefix string, allowZero bool) bool {
	number, ok := strings.CutPrefix(value, prefix)
	if !ok {
		return false
	}
	id, err := strconv.ParseInt(number, 10, 64)
	return err == nil && (id > 0 || allowZero && id == 0) && strconv.FormatInt(id, 10) == number
}

var pathParameter = regexp.MustCompile(`:[^/]+`)
var httpMethod = regexp.MustCompile(`^[A-Z]+$`)

func (r PolicyRule) Validate() error {
	_, err := r.fields()
	return err
}

func (r PolicyRule) fields() ([]string, error) {
	if r.V4 != "" || r.V5 != "" {
		return nil, fmt.Errorf("v4/v5 存在多余的策略字段")
	}
	switch r.Ptype {
	case "p":
		sub := r.V0
		if !numbered(sub, "user:", false) {
			if !ValidRoleCode(sub) {
				return nil, fmt.Errorf("p.v0 主体无效")
			}
			sub = "role:" + sub
		}
		if r.V1 != "*" && !numbered(r.V1, "dept:", true) {
			return nil, fmt.Errorf("p.v1 部门域无效")
		}
		// 与当前版本 keyMatch2 的参数及通配符替换一致，拒绝运行时无法编译的策略。
		if _, err := compilePolicyPath(r.V2); err != nil {
			return nil, fmt.Errorf("p.v2 路由模式无效")
		}
		if r.V3 != "*" && !httpMethod.MatchString(r.V3) {
			return nil, fmt.Errorf("p.v3 方法无效")
		}
		return []string{"p", sub, r.V1, r.V2, r.V3}, nil
	case "g":
		if !numbered(r.V0, "user:", false) || !ValidRoleCode(r.V1) || r.V3 != "" {
			return nil, fmt.Errorf("g 用户、角色或字段数量无效")
		}
		if r.V2 != "*" && !numbered(r.V2, "dept:", true) {
			return nil, fmt.Errorf("g.v2 部门域无效")
		}
		return []string{"g", r.V0, "role:" + r.V1, r.V2}, nil
	default:
		return nil, fmt.Errorf("策略类型无效")
	}
}

func (a *sliceAdapter) SavePolicy(model.Model) error { return fmt.Errorf("not implemented") }
func (a *sliceAdapter) AddPolicy(string, string, []string) error {
	return fmt.Errorf("not implemented")
}
func (a *sliceAdapter) RemovePolicy(string, string, []string) error {
	return fmt.Errorf("not implemented")
}
func (a *sliceAdapter) RemoveFilteredPolicy(string, string, int, ...string) error {
	return fmt.Errorf("not implemented")
}

// Holder 并发安全持有当前 enforcer。
// 刷新语义为全量构建+原子替换，读路径无锁；
// 不用 casbin.CachedEnforcer：其缓存带过期时间的并发实现出过事故，
// 且整体替换语义下实例内缓存没有意义。
type Holder struct {
	ptr atomic.Pointer[casbin.Enforcer]
}

// NewHolder 以初始规则创建 Holder
func NewHolder(rules []PolicyRule) (*Holder, error) {
	e, err := buildEnforcer(rules)
	if err != nil {
		return nil, err
	}
	h := &Holder{}
	h.ptr.Store(e)
	return h, nil
}

// Enforce 对当前实例执行鉴权（纯内存，微秒级）
func (h *Holder) Enforce(sub, dom, obj, act string) (bool, error) {
	return h.ptr.Load().Enforce(sub, dom, obj, act)
}

// Explain 使用同一权限模型返回判定及首条匹配策略的角色和域。
func (h *Holder) Explain(sub, dom, obj, act string) (allowed bool, role, domain string, err error) {
	allowed, match, err := h.ptr.Load().EnforceEx(sub, dom, obj, act)
	if err == nil && allowed && len(match) >= 2 {
		return true, strings.TrimPrefix(match[0], "role:"), match[1], nil
	}
	return allowed, "", "", err
}

// Swap 原子替换 enforcer（策略全量刷新时调用）
func (h *Holder) Swap(rules []PolicyRule) error {
	e, err := buildEnforcer(rules)
	if err != nil {
		return err
	}
	h.ptr.Store(e)
	return nil
}

func buildEnforcer(rules []PolicyRule) (*casbin.Enforcer, error) {
	m, err := model.NewModelFromString(ModelText)
	if err != nil {
		return nil, err
	}
	return casbin.NewEnforcer(m, &sliceAdapter{rules: rules})
}
