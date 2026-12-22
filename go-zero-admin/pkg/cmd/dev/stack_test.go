package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

const fakeProject = "gozero-quickstart"

type demoFixture struct {
	mysqlID, webID, port, db, owner, volume, workdir string
	migrationDSN                                     string
	stopped                                          bool
	mutations                                        []string
	buildEnv                                         []string
}

func demoDocker(t *testing.T) *demoFixture {
	t.Helper()
	for _, key := range []string{"DOCKER_HOST", "COMPOSE_FILE", "COMPOSE_PROJECT_NAME", "COMPOSE_ENV_FILES"} {
		t.Setenv(key, "")
	}
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("data/db/business", 0700); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ready" {
			t.Errorf("意外请求 %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"code":200,"result":{"ready":true}}`)
	}))
	t.Cleanup(server.Close)
	f := &demoFixture{mysqlID: strings.Repeat("a", 64), webID: strings.Repeat("b", 64), port: strings.TrimPrefix(server.URL, "http://127.0.0.1:"), db: "1\t3\t0\t1\t0", volume: fakeProject + "_mysql_data"}
	f.owner = f.mysqlID
	previous := stackDocker
	t.Cleanup(func() { stackDocker = previous })
	stackDocker = func(dir string, env []string, args ...string) ([]byte, error) {
		initPath := filepath.Join(dir, "go-zero-admin/data/db/init/mysql-all.sql")
		network := fakeProject + "_default"
		workdir := dir
		if f.workdir != "" {
			workdir = f.workdir
		}
		switch args[0] {
		case "context":
			return []byte("unix:///var/run/docker.sock"), nil
		case "ps":
			if strings.HasPrefix(args[len(args)-1], "volume=") {
				return []byte(f.owner), nil
			}
			return []byte(f.mysqlID + "\n" + f.webID), nil
		case "container":
			container := func(id, name string) map[string]any {
				labels := map[string]string{
					composeLabel + "project": fakeProject, composeLabel + "service": name,
					composeLabel + "project.working_dir": workdir, composeLabel + "project.config_files": filepath.Join(dir, "compose.yaml"),
					"org.opencontainers.image.version": "v1.0.0", "org.opencontainers.image.revision": "1234567",
				}
				return map[string]any{"Id": id, "Config": map[string]any{"Labels": labels, "Env": []string{"MYSQL_DATABASE=gozero_admin", "PRIVATE=do-not-print"}}, "State": map[string]string{"Status": "running"}}
			}
			mysql, web := container(f.mysqlID, "mysql"), container(f.webID, "web")
			if f.stopped {
				mysql["State"] = map[string]string{"Status": "exited"}
			}
			mysql["Mounts"] = []map[string]any{
				{"Type": "volume", "Name": f.volume, "Destination": "/var/lib/mysql", "RW": true},
				{"Type": "bind", "Source": initPath, "Destination": "/docker-entrypoint-initdb.d/001-init.sql"},
			}
			mysql["NetworkSettings"] = map[string]any{"Networks": map[string]any{network: nil}}
			web["NetworkSettings"] = map[string]any{"Ports": map[string]any{"80/tcp": []map[string]string{{"HostIp": "127.0.0.1", "HostPort": f.port}}}}
			return json.Marshal([]any{mysql, web})
		case "network", "volume":
			name, key := network, "default"
			if args[0] == "volume" {
				name, key = fakeProject+"_mysql_data", "mysql_data"
			}
			if args[1] == "ls" {
				return []byte(name), nil
			}
			return json.Marshal([]any{map[string]any{"Name": name, "Driver": "local", "Labels": map[string]string{composeLabel + "project": fakeProject, composeLabel + args[0]: key}}})
		case "exec":
			if args[1] != f.mysqlID || !strings.HasPrefix(args[len(args)-1], "SELECT ") {
				t.Fatalf("非只读数据库请求 %v", args)
			}
			return []byte(f.db), nil
		case "compose":
			if !slices.Contains(env, "COMPOSE_PROFILES=") || !slices.Contains(env, "COMPOSE_REMOVE_ORPHANS=0") {
				t.Fatal("未屏蔽 Compose 自动操作")
			}
			if !slices.Contains(args, "config") {
				if args[len(args)-1] == "mysql" {
					f.stopped = false
				}
				f.mutations = append(f.mutations, strings.Join(args, " "))
				f.buildEnv = env
				return nil, nil
			}
			if slices.Contains(args, "--profile") {
				return fmt.Appendf(nil, `{"services":{"migrate":{"environment":{"MYSQL_DATASOURCE":%q}}}}`, f.migrationDSN), nil
			}
			return fmt.Appendf(nil, `{"name":"gozero-quickstart","services":{
				"web":{"ports":[{"target":80,"published":%q,"host_ip":"127.0.0.1"}]},
				"mysql":{"environment":{"MYSQL_DATABASE":"gozero_admin"},"networks":{"default":null},"volumes":[
					{"type":"volume","source":"mysql_data","target":"/var/lib/mysql"},
					{"type":"bind","source":%q,"target":"/docker-entrypoint-initdb.d/001-init.sql","read_only":true}]}
				},"volumes":{"mysql_data":{"name":"gozero-quickstart_mysql_data"}},"networks":{"default":{"name":"gozero-quickstart_default"}}}`, f.port, initPath), nil
		default:
			t.Fatalf("意外 Docker 请求 %v", args)
			return nil, nil
		}
	}
	return f
}

func TestDevStackReadOnly(t *testing.T) {
	f := demoDocker(t)
	s, err := inspectStack("demo", false, false)
	if err != nil {
		t.Fatal(err)
	}
	st := s.status()
	data, err := json.Marshal(st)
	if err != nil || strings.Contains(string(data), "do-not-print") || st.Problem != "" || st.Compatibility != "" || st.Ready == nil || !*st.Ready || st.Services[1].Version != "v1.0.0" || st.Services[1].Revision != "1234567" {
		t.Fatalf("诊断不符 %s %v", data, err)
	}
	if err = statusCommand([]string{"--json", "--target", "demo"}); err != nil {
		t.Fatal(err)
	}
	if err = upgradePlan([]string{"--target", "demo"}); err != nil {
		t.Fatal(err)
	}
	if warning := s.migrationWarning(); warning != "" {
		t.Fatalf("默认迁移连接误报 %s", warning)
	}
	f.migrationDSN = "do-not-print"
	if warning := s.migrationWarning(); !strings.Contains(warning, "MYSQL_DATASOURCE") || strings.Contains(warning, f.migrationDSN) {
		t.Fatal("未识别 Compose 环境文件的迁移连接覆盖或输出了原值")
	}
	if id, err := backupSource("demo"); err != nil || id != f.mysqlID {
		t.Fatal(id, err)
	}
	if len(f.mutations) > 0 {
		t.Fatal("只读命令修改了项目", f.mutations)
	}
}

func TestDevStackRecoveryAndBuild(t *testing.T) {
	f := demoDocker(t)
	if err := stackCommand("up", []string{"demo"}); err != nil {
		t.Fatal(err)
	}
	if err := stackCommand("stop", []string{"demo"}); err != nil {
		t.Fatal(err)
	}
	if err := stackCommand("up", []string{"demo", "--build", "--ai", "--files"}); err != nil {
		t.Fatal(err)
	}
	if len(f.mutations) != 3 || !strings.HasSuffix(f.mutations[0], "up -d --wait --no-recreate --no-build --pull never") ||
		!strings.HasSuffix(f.mutations[1], " stop") || !strings.HasSuffix(f.mutations[2], "up -d --wait --build") ||
		!strings.Contains(f.mutations[2], "-f compose.ai.yaml -f compose.files.yaml") || !strings.Contains(strings.Join(f.buildEnv, " "), "GOZERO_BUILD_REVISION=") {
		t.Fatal(f.mutations, f.buildEnv)
	}
}

func TestDevStackChecksStoppedDatabaseFirst(t *testing.T) {
	f := demoDocker(t)
	f.db, f.stopped = "1 2 0 0 0", true
	if err := stackCommand("up", []string{"demo"}); err == nil {
		t.Fatal("旧库不应启动应用")
	}
	if len(f.mutations) != 1 || !strings.HasSuffix(f.mutations[0], "up -d --no-deps --no-recreate --no-build --wait --pull never mysql") {
		t.Fatal("只能先恢复 MySQL", f.mutations)
	}
}

func TestDevStackDisallowsTargetOverride(t *testing.T) {
	f := demoDocker(t)
	for key, value := range map[string]string{"DOCKER_HOST": "tcp://example.test:1234", "COMPOSE_FILE": "other.yml", "COMPOSE_PROJECT_NAME": "other", "COMPOSE_ENV_FILES": "override.env"} {
		t.Setenv(key, value)
		if err := stackCommand("stop", []string{"demo"}); err == nil {
			t.Errorf("未识别 %s 覆盖", key)
		}
		t.Setenv(key, "")
	}
	for _, args := range [][]string{{"demo", "-p", "other"}, {"tenant"}, {"platform", "--build"}, {"demo", "--ai"}, {"demo", "--files"}} {
		if err := stackCommand("stop", args); err == nil {
			t.Errorf("未拒绝 %v", args)
		}
	}
	if err := stackCommand("up", []string{"platform", "--files"}); err == nil || !strings.Contains(err.Error(), "演示栈") {
		t.Fatal("平台不应接受演示栈扩展参数")
	}
	if err := upgradePlan(nil); err == nil || len(f.mutations) != 0 {
		t.Fatal("错误目标仍执行命令", f.mutations)
	}
}

func TestDevStackRefusesUnsafeTargets(t *testing.T) {
	f := demoDocker(t)
	for _, state := range []string{"", "1 3 1 1 0", "1 2 0 0 0", "1 3 0 0 0", "1 4 0 1 0", "2 3 0 1 0", "1 3 0 1 2"} {
		f.db = state
		if err := stackCommand("up", []string{"demo", "--build"}); err == nil {
			t.Errorf("未阻止异常库 %q", state)
		}
	}
	f.db = "1 3 0 1 0"
	for _, change := range []func(){
		func() { f.owner += "\n" + f.webID },
		func() { f.owner = f.mysqlID; f.volume = "other" },
		func() { f.volume = fakeProject + "_mysql_data"; f.workdir = "other" },
	} {
		change()
		if _, err := backupSource("demo"); err == nil {
			t.Fatal("错误目标仍允许备份")
		}
		if err := stackCommand("stop", []string{"demo"}); err == nil {
			t.Fatal("错误目标仍允许停止")
		}
	}
	if len(f.mutations) != 0 {
		t.Fatal(f.mutations)
	}
}

func TestDevStackDockerSocketBinding(t *testing.T) {
	const socket = "/var/run/docker.sock"
	const proxy = "/run/host-services/docker.proxy.sock"
	for _, tc := range []struct {
		service, target, actual, expected string
		want                              bool
	}{
		{"tenant-rpc", socket, socket, socket, true},
		{"tenant-rpc", socket, proxy, socket, runtime.GOOS == "windows"},
		{"api", socket, proxy, socket, false},
		{"tenant-rpc", "/other", proxy, socket, false},
		{"tenant-rpc", socket, proxy, "/other", false},
		{"tenant-rpc", socket, "/tmp/docker.proxy.sock", socket, false},
	} {
		if got := matchesBindSource(tc.service, tc.target, tc.actual, tc.expected); got != tc.want {
			t.Errorf("绑定路径判断错误：%+v，得到 %v", tc, got)
		}
	}
}

func TestDevStackRejectsUnexpectedBindings(t *testing.T) {
	f := demoDocker(t)
	s, err := inspectStack("demo", false, false)
	if err != nil {
		t.Fatal(err)
	}
	vol := s.config.Volumes["mysql_data"]
	vol.DriverOpts = map[string]string{"type": "nfs"}
	s.config.Volumes["mysql_data"] = vol
	if err := s.verifyContainers(); err == nil {
		t.Error("未拒绝非本机 MySQL 卷")
	}
	vol.DriverOpts = nil
	s.config.Volumes["mysql_data"] = vol
	s.containers["web"].NetworkSettings.Ports["80/tcp"] = append(s.containers["web"].NetworkSettings.Ports["80/tcp"], portBinding{"0.0.0.0", f.port})
	if err := s.checkPorts(); err == nil {
		t.Error("未拒绝额外公开的端口")
	}
	web := s.containers["web"]
	web.Mounts = s.containers["mysql"].Mounts[1:]
	s.containers["web"] = web
	if err := s.verifyContainers(); err == nil {
		t.Error("未拒绝额外宿主挂载")
	}
}

func TestDevStackDetectsMismatchedFileSwitch(t *testing.T) {
	demoDocker(t)
	s, err := inspectStack("demo", false, false)
	if err != nil {
		t.Fatal(err)
	}
	admin := containerInfo{ID: strings.Repeat("c", 64)}
	admin.Config.Env = []string{"GOZERO_DISABLE_FILE_SERVICE=false"}
	s.containers["admin-rpc"] = admin
	if err := s.checkExtensions(); err == nil {
		t.Fatal("未检测到 admin-rpc 文件开关不一致")
	}
	s.files = append(s.files, "compose.files.yaml")
	if err := s.checkExtensions(); err != nil {
		t.Fatal(err)
	}
}

func TestDevBusinessReceipt(t *testing.T) {
	dir := t.TempDir()
	name := "000001_device.up.sql"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("SELECT 1;\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	row := fmt.Sprintf("1\t0\t%s\t%x", name, sha256.Sum256([]byte("SELECT 1;\n")))
	var db databaseStatus
	if err := db.checkBusiness("", dir); err != nil || *db.BusinessPending != 1 {
		t.Fatal(err)
	}
	if err := db.checkBusiness(row, dir); err != nil || *db.BusinessPending != 0 {
		t.Fatal(err)
	}
	if err := db.checkBusiness(row+"a", dir); err == nil {
		t.Fatal("未拒绝改动的历史脚本")
	}
	if err := db.checkBusiness(strings.Replace(row, "\t0\t", "\t1\t", 1), dir); err == nil || !*db.BusinessDirty {
		t.Fatal("未拒绝 dirty")
	}
}

func TestDevReadinessRequiresEnvelope(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/ready", http.StatusFound)
			return
		}
		if r.URL.Path == "/invalid" {
			fmt.Fprint(w, `{"code":200,"result":{"ready":true}}oops`)
			return
		}
		fmt.Fprintf(w, `{"code":200,"result":{"ready":%t}}`, r.URL.Path == "/ready")
	}))
	defer server.Close()
	if checkEndpoint(server.URL+"/redirect") || checkEndpoint(server.URL+"/false") || checkEndpoint(server.URL+"/invalid") || !checkEndpoint(server.URL+"/ready") {
		t.Fatal("就绪信封或跳转检查错误")
	}
}
