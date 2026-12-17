package model

import (
	"encoding/json"
	"errors"
	"slices"
)

var ErrEditConflict = errors.New("记录已被修改")

// 带原值的请求需覆盖全部改动字段。事务内只比较本次编辑的字段，保留其他人已提交的改动。
func unchanged[T comparable](next, expected *T, current T) bool {
	if next == nil {
		return expected == nil
	}
	return expected != nil && *expected == current
}

func (e *MenuPatch) matches(m *SysMenu, p MenuPatch) bool {
	return unchanged(p.ParentId, e.ParentId, int64(m.ParentId)) &&
		unchanged(p.Title, e.Title, m.Title) && unchanged(p.Name, e.Name, m.Name) &&
		unchanged(p.Type, e.Type, int32(m.Type)) && unchanged(p.Path, e.Path, m.Path) &&
		unchanged(p.Component, e.Component, m.Component) && unchanged(p.PermCode, e.PermCode, m.PermCode) &&
		unchanged(p.Icon, e.Icon, m.Icon) && unchanged(p.Sort, e.Sort, int32(m.Sort)) &&
		unchanged(p.Visible, e.Visible, m.Visible != 0) && unchanged(p.Status, e.Status, int32(m.Status)) &&
		(e.ApiIds == nil) == (p.ApiIds == nil)
}

func (e *DictPatch) matches(d *SysDict, p DictPatch) bool {
	if !unchanged(p.Name, e.Name, d.Name) || !unchanged(p.Code, e.Code, d.Code) ||
		!unchanged(p.Description, e.Description, d.Description) || !unchanged(p.Status, e.Status, int32(d.Status)) ||
		(e.Items == nil) != (p.Items == nil) {
		return false
	}
	if e.Items == nil {
		return true
	}
	// MySQL JSON 的键顺序与空白不稳定，按字典项的字段与排列顺序比较。
	type item struct {
		Label, Value string
		Sort         int32
	}
	var a, b []item
	return json.Unmarshal([]byte(d.Items), &a) == nil && json.Unmarshal([]byte(*e.Items), &b) == nil && slices.Equal(a, b)
}
