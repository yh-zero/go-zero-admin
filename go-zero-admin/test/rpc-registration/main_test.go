package main

import (
	"os"
	"strings"
	"testing"
)

func TestCheckRegistrations(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("examplepb", 0700); err != nil {
		t.Fatal(err)
	}
	const grpcFile = "examplepb/example_grpc.pb.go"
	if err := os.WriteFile(grpcFile, []byte(`package examplepb
func RegisterExampleServer(s grpc.ServiceRegistrar, srv ExampleServer) {}`), 0600); err != nil {
		t.Fatal(err)
	}
	const register = "pb.RegisterExampleServer(server, example.New(ctx))"
	for _, tt := range []struct {
		name, statement string
		ok              bool
	}{
		{"别名和多行调用", "pb.RegisterExampleServer(\nserver, example.New(ctx))", true},
		{"漏注册", "", false},
		{"仅有注释", "// " + register, false},
		{"仅有字符串", `_ = "` + register + `"`, false},
		{"注册到其他服务", "pb.RegisterExampleServer(other, example.New(ctx))", false},
		{"同名函数", "other.RegisterExampleServer(server, example.New(ctx))", false},
		{"重复注册", register + "\n" + register, false},
		{"仅条件注册", "if enabled { " + register + " }", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			entry := `package main
import pb "go-zero-admin/examplepb"
import rpc "github.com/zeromicro/go-zero/zrpc"
func unused() { pb.RegisterExampleServer(server, example.New(ctx)) }
func main() {
	s := rpc.MustNewServer(conf, func(server *grpc.Server) {
		` + tt.statement + `
	})
	s.Start()
}`
			if err := os.WriteFile("main.go", []byte(entry), 0600); err != nil {
				t.Fatal(err)
			}
			err := checkRegistrations("main.go", grpcFile)
			if (err == nil) != tt.ok || err != nil && !strings.Contains(err.Error(), "RegisterExampleServer") {
				t.Fatalf("注册结果错误，预期通过 %v，实际 %v", tt.ok, err)
			}
		})
	}
}
