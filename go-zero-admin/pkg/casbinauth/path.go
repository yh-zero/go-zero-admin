package casbinauth

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
)

// 与当前版本 keyMatch2 保持相同替换，非法数据库策略不能触发 regexp.MustCompile。
func compilePolicyPath(pattern string) (*regexp.Regexp, error) {
	if !strings.HasPrefix(pattern, "/") || strings.IndexFunc(pattern, unicode.IsSpace) >= 0 {
		return nil, errors.New("路由必须以斜杠开头且不含空白")
	}
	pattern = pathParameter.ReplaceAllString(strings.ReplaceAll(pattern, "/*", "/.*"), "[^/]+")
	return regexp.Compile("^" + pattern + "$")
}

func MatchPolicyPath(path, pattern string) bool {
	re, err := compilePolicyPath(pattern)
	return err == nil && re.MatchString(path)
}
