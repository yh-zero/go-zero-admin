package model

import "testing"

func TestRoleImpactRedactionAndSnapshot(t *testing.T) {
	rows := []roleImpactBinding{
		{UserID: 1, Domain: "*"}, {UserID: 1, Domain: "dept:2", DeptID: 2, Name: "本部门"},
		{UserID: 2, Domain: "dept:0"}, {UserID: 2, Domain: "dept:2", DeptID: 2, Name: "本部门"},
		{UserID: 3, Domain: "dept:2", DeptID: 2, Name: "本部门"},
		{UserID: 4, Domain: "dept:3", DeptID: 3, Name: "其他部门"},
	}
	viewer := RoleImpactViewer{UserID: 10, DeptID: 2, Key: "test-signing-key"}
	first := summarizeRoleImpact("reader", viewer, rows)
	if first.BoundUserCount != 4 || first.HiddenDepartmentCount != 1 || len(first.Departments) != 1 ||
		first.Departments[0].Id != 2 || !first.HasGlobalBinding || !first.HasUnassignedBinding {
		t.Fatalf("去重人数或部门可见性错误: %+v", first)
	}
	if len(first.Snapshot) != 64 || first.Snapshot != summarizeRoleImpact("reader", viewer, rows).Snapshot {
		t.Fatal("同一组绑定应具有稳定的快照")
	}
	rows[5].UserID = 5
	if first.Snapshot == summarizeRoleImpact("reader", viewer, rows).Snapshot {
		t.Fatal("其他部门更换人员后，即使人数相同也必须提示重新核对")
	}
	viewer.Super = true
	full := summarizeRoleImpact("reader", viewer, rows)
	if len(full.Departments) != 2 || full.HiddenDepartmentCount != 0 {
		t.Fatal("超级管理员应看到两个部门的汇总")
	}
}
