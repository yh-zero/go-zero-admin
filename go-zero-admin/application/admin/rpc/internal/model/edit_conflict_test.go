package model

import (
	"errors"
	"testing"
)

func TestFieldConflicts(t *testing.T) {
	old, title, empty := "旧值", "新标题", ""
	m := SysMenu{Title: old, ParentId: 3, Icon: "已修改"}
	p := MenuPatch{Title: &title, Expected: &MenuPatch{Title: &old}}
	if err := applyMenuPatch(&m, p); err != nil || m.Title != title || m.ParentId != 3 || m.Icon != "已修改" {
		t.Fatal(m, err)
	}
	if !errors.Is(applyMenuPatch(&m, p), ErrEditConflict) {
		t.Fatal("未拒绝旧标题")
	}
	zero, hidden := int32(0), false
	p = MenuPatch{Sort: &zero, Visible: &hidden, Expected: &MenuPatch{Sort: &zero, Visible: &hidden}}
	if err := applyMenuPatch(&m, p); err != nil {
		t.Fatal(err)
	}
	s := menuStatusSession{bindings: []menuAPIBinding{{ID: 2, Registered: true}}}
	if !errors.Is(updateMenuPoliciesChecked(t.Context(), s, 1, []int64{}, UserActor{}, false, &MenuPatch{ApiIds: []int64{}}), ErrEditConflict) {
		t.Fatal("未拒绝过期关联")
	}
	d := SysDict{Description: old, Items: `[{"value":"x", "label":"X","sort":0}]`}
	if err := applyDictPatch(&d, DictPatch{Description: &empty, Expected: &DictPatch{Description: &old}}); err != nil || d.Description != "" {
		t.Fatal(err)
	}
	items, before := "[]", `[{"label":"X","value":"x"}]`
	patch := DictPatch{Items: &items, Expected: &DictPatch{Items: &before}}
	if err := applyDictPatch(&d, patch); err != nil || d.Items != "[]" {
		t.Fatal(err)
	}
	if !errors.Is(applyDictPatch(&d, patch), ErrEditConflict) {
		t.Fatal("未拒绝旧字典")
	}
}
