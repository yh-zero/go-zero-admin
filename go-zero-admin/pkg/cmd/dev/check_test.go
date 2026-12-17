package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeGeneratedFixture(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestRPCModulesRequireEntryAndIgnoreImports(t *testing.T) {
	t.Chdir(t.TempDir())
	writeGeneratedFixture(t, ".", "application/admin/rpc/desc/common.proto", "")
	if _, err := rpcModules(); err == nil || !strings.Contains(err.Error(), "admin.proto") {
		t.Fatalf("应定位缺失的 RPC 入口：%v", err)
	}
	writeGeneratedFixture(t, ".", "application/admin/rpc/desc/admin.proto", "")
	writeGeneratedFixture(t, ".", "application/file/rpc/desc/file.proto", "")
	names, err := rpcModules()
	if err != nil || !slices.Equal(names, []string{"admin", "file"}) {
		t.Fatalf("每个模块应只生成一次，得到 %v，错误 %v", names, err)
	}
}

func TestGeneratedRPCComparison(t *testing.T) {
	current, fresh := t.TempDir(), t.TempDir()
	const root = "application/admin/rpc/"
	for _, file := range []string{"admin.go", "internal/logic/logic.go", "client/user/user_test.go", "internal/server/user/manual.go"} {
		writeGeneratedFixture(t, current, root+file, "handwritten")
	}
	writeGeneratedFixture(t, current, root+"adminpb/admin.pb.go", "v1\r\n")
	writeGeneratedFixture(t, fresh, root+"adminpb/admin.pb.go", "v1\n")
	if err := compareGenerated(current, fresh, false, true); err != nil {
		t.Fatal(err)
	}
	stale := []string{
		root + "adminpb/admin_grpc.pb.go",
		root + "client/user/user.go",
		root + "internal/server/old/old_server.go",
	}
	writeGeneratedFixture(t, fresh, stale[0], "missing")
	writeGeneratedFixture(t, current, stale[1], "v1")
	writeGeneratedFixture(t, fresh, stale[1], "v2")
	writeGeneratedFixture(t, current, stale[2], "obsolete")
	err := compareGenerated(current, fresh, false, true)
	if err == nil || !strings.HasSuffix(err.Error(), strings.Join(stale, "\n")) {
		t.Fatalf("应列出新增、变更和过期的全部 RPC 生成物：%v", err)
	}
}
