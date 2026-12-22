package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

const composeLabel = "com.docker.compose."

// inspect 与 config 可能包含凭据。只提取需要的字段，绝不转发原始输出或错误。
var stackDocker = func(dir string, env []string, args ...string) ([]byte, error) {
	timeout := 15 * time.Second
	if args[0] == "compose" && !slices.Contains(args, "config") {
		timeout = 30 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Dir, cmd.Env = dir, append(os.Environ(), env...)
	out, err := cmd.Output()
	if err != nil {
		return nil, errors.New("Docker 执行失败，请核对本机引擎、Compose 配置和权限")
	}
	return out, nil
}

type containerInfo struct {
	ID, Image  string
	HostConfig struct{ PortBindings map[string][]portBinding }
	Config     struct {
		Labels map[string]string
		Env    []string
	}
	State struct {
		Status string
		Health struct{ Status string }
	}
	Mounts []struct {
		Type, Name, Source, Destination string
		RW                              bool
	}
	NetworkSettings struct {
		Ports    map[string][]portBinding
		Networks map[string]json.RawMessage
	}
}

type portBinding struct{ HostIP, HostPort string }

type composeService struct {
	Volumes []struct {
		Type, Source, Target string
		ReadOnly             bool `json:"read_only"`
	}
	Ports []struct {
		HostIP    string `json:"host_ip"`
		Published string
		Target    int
	}
	Environment map[string]*string
	Networks    map[string]json.RawMessage
}

type stackConfig struct {
	Name     string
	Services map[string]composeService
	Volumes  map[string]struct {
		Name, Driver string
		External     bool
		DriverOpts   map[string]string `json:"driver_opts"`
	}
	Networks map[string]struct {
		Name     string
		External bool
		IPAM     struct{ Config []struct{ Subnet string } }
	}
}

type composeStack struct {
	target, project, dir string
	files                []string
	containers           map[string]containerInfo
	config               stackConfig
}

func (s *composeStack) compose(env []string, args ...string) ([]byte, error) {
	// 进程与环境文件均可能设置 Compose 控制变量。始终限制范围，禁止隐式运行迁移或清理孤立容器。
	env = append(env, "COMPOSE_PROFILES=", "COMPOSE_REMOVE_ORPHANS=0")
	flags := []string{"compose", "-p", s.project}
	if _, err := os.Stat(filepath.Join(s.dir, ".env.local")); err == nil && s.target == "platform" {
		flags = append(flags, "--env-file", ".env.local")
	}
	for _, name := range s.files {
		flags = append(flags, "-f", name)
	}
	return stackDocker(s.dir, env, append(flags, args...)...)
}

// Docker Desktop 的同一个绑定目录可能显示为盘符路径或 Linux 虚拟机内的挂载路径。
func sameHostPath(actual, expected string) bool {
	if runtime.GOOS == "windows" {
		for _, prefix := range []string{"/run/desktop/mnt/host/", "/host_mnt/"} {
			if p, ok := strings.CutPrefix(actual, prefix); ok && len(p) > 1 && p[1] == '/' {
				actual = p[:1] + ":" + p[1:]
			}
		}
		return strings.EqualFold(filepath.Clean(actual), filepath.Clean(expected))
	}
	return filepath.Clean(actual) == filepath.Clean(expected)
}

func matchesBindSource(service, target, actual, expected string) bool {
	// Windows 上的 Docker Desktop 可能把租户服务的套接字映射为内部代理。
	const socket = "/var/run/docker.sock"
	return sameHostPath(actual, expected) ||
		(runtime.GOOS == "windows" && service == "tenant-rpc" && target == socket &&
			expected == socket && actual == "/run/host-services/docker.proxy.sock")
}

var containerID = regexp.MustCompile("^[0-9a-f]{64}$")

func localDocker(dir string) error {
	local := func(endpoint string) bool {
		return strings.HasPrefix(endpoint, "unix:///") || strings.HasPrefix(endpoint, "npipe:////./pipe/")
	}
	if endpoint := os.Getenv("DOCKER_HOST"); endpoint != "" && !local(endpoint) {
		return errors.New("仅支持本机 Docker 上下文")
	}
	host, err := stackDocker(dir, nil, "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
	if err != nil || !local(strings.TrimSpace(string(host))) {
		return errors.New("无法确认本机 Docker 上下文")
	}
	return nil
}

func inspectStack(target string, ai, files bool) (*composeStack, error) {
	dir, project, base := ".", "gozero-platform", "docker-compose.yml"
	switch target {
	case "demo":
		dir, project, base = "..", "gozero-quickstart", "compose.yaml"
	case "platform":
	default:
		return nil, errors.New("请指定 demo 或 platform")
	}
	if p := os.Getenv("COMPOSE_PROJECT_NAME"); p != "" && p != project || os.Getenv("COMPOSE_FILE") != "" || os.Getenv("COMPOSE_ENV_FILES") != "" {
		return nil, errors.New("发现自定义 Compose 项目或文件，请按原命令核实，或移除环境覆盖后再使用仓库默认目标")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	s := &composeStack{target: target, project: project, dir: dir, files: []string{base}, containers: map[string]containerInfo{}}
	if err := localDocker(dir); err != nil {
		return nil, err
	}
	raw, err := stackDocker(dir, nil, "ps", "-aq", "--no-trunc", "--filter", "label="+composeLabel+"project="+project)
	if err != nil {
		return nil, err
	}
	ids := strings.Fields(string(raw))
	overrides := map[string]bool{}
	if len(ids) > 0 {
		raw, err = stackDocker(dir, nil, append([]string{"container", "inspect"}, ids...)...)
		var items []containerInfo
		if err != nil || json.Unmarshal(raw, &items) != nil || len(items) != len(ids) {
			return nil, errors.New("无法确定项目容器，请重新核对")
		}
		for _, item := range items {
			l := item.Config.Labels
			service := l[composeLabel+"service"]
			envFile := ".env"
			if target == "platform" {
				envFile = ".env.local"
			}
			if path := l[composeLabel+"project.environment_file"]; path != "" && !sameHostPath(path, filepath.Join(dir, envFile)) {
				return nil, errors.New("项目使用自定义环境文件，请按原命令核实")
			}
			if !containerID.MatchString(item.ID) || !slices.Contains(ids, item.ID) || l[composeLabel+"project"] != project ||
				!sameHostPath(l[composeLabel+"project.working_dir"], dir) || service == "" || s.containers[service].ID != "" {
				return nil, errors.New("项目名冲突、工作目录不符或服务容器不唯一")
			}
			for i, path := range strings.Split(l[composeLabel+"project.config_files"], ",") {
				name := filepath.Base(path)
				if !sameHostPath(path, filepath.Join(dir, name)) || (i == 0 && name != base) {
					return nil, errors.New("同名项目使用其他工作区或 Compose 文件")
				}
				if i > 0 {
					overrides[name] = true
				}
			}
			s.containers[service] = item
		}
	}
	allowed := []string{"docker-compose.ai-dev.local.yaml"}
	if target == "demo" {
		allowed = []string{"compose.ai.yaml", "compose.files.yaml"}
		if ai {
			overrides["compose.ai.yaml"] = true
		}
		if files {
			overrides["compose.files.yaml"] = true
		}
	} else if len(ids) == 0 {
		_, err = os.Stat(filepath.Join(dir, "docker-compose.ai-dev.local.yaml"))
		if err == nil {
			overrides["docker-compose.ai-dev.local.yaml"] = true
		}
	}
	for _, name := range append(allowed, "compose.link.local.yaml") {
		if overrides[name] {
			s.files = append(s.files, name)
		}
	}
	if len(s.files) != 1+len(overrides) {
		return nil, errors.New("发现未知覆盖文件，请核对启动命令")
	}
	raw, err = s.compose(nil, "config", "--format", "json")
	if err != nil || json.Unmarshal(raw, &s.config) != nil || s.config.Name != project {
		return nil, errors.New("无法核对项目配置，请检查 Compose 文件和环境变量")
	}
	if err = s.verifyContainers(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *composeStack) verifyContainers() error {
	volume, init, dest := "gozero-new-mysql-data", "data/db/init", "/docker-entrypoint-initdb.d"
	allowed := []string{"mysql", "redis", "admin-rpc", "api", "file-rpc", "rustfs", "ai-rpc"}
	if s.target == "demo" {
		volume, init, dest = "gozero-quickstart_mysql_data", "go-zero-admin/data/db/init/mysql-all.sql", dest+"/001-init.sql"
		allowed = append(allowed, "web", "storage-init")
	} else {
		allowed = append(allowed, "app-rpc", "tenant-rpc", "nginx")
	}
	for name, svc := range s.config.Services {
		if !slices.Contains(allowed, name) {
			return errors.New("配置包含非预期服务，请核对 Compose 覆盖和 profiles")
		}
		for key := range svc.Networks {
			if name != "ai-rpc" && s.config.Networks[key].External {
				return errors.New("仅允许 ai-rpc 连接可选的外部网络")
			}
		}
	}
	for _, v := range s.config.Volumes {
		if v.External || v.Driver != "" && v.Driver != "local" || len(v.DriverOpts) != 0 {
			return errors.New("仅支持由本项目管理的本地 Docker 卷")
		}
	}
	mysql := s.config.Services["mysql"]
	db := mysql.Environment["MYSQL_DATABASE"]
	_, defaultNetwork := mysql.Networks["default"]
	if db == nil || *db != "gozero_admin" || s.config.Volumes["mysql_data"].Name != volume ||
		s.config.Networks["default"].Name != s.project+"_default" || s.config.Networks["default"].External ||
		len(mysql.Volumes) != 2 || len(mysql.Networks) != 1 || !defaultNetwork {
		return errors.New("目标库、MySQL 卷或网络和仓库约定不符")
	}
	dataOK, initOK := false, false
	for _, m := range mysql.Volumes {
		dataOK = dataOK || m.Type == "volume" && m.Source == "mysql_data" && m.Target == "/var/lib/mysql" && !m.ReadOnly
		initOK = initOK || m.Type == "bind" && sameHostPath(m.Source, filepath.Join(s.dir, init)) && m.Target == dest && m.ReadOnly
	}
	if !dataOK || !initOK {
		return errors.New("MySQL 数据挂载或初始化目录错误")
	}
	for service, c := range s.containers {
		cfg, ok := s.config.Services[service]
		if !ok {
			return errors.New("存在额外服务或迁移容器，请核对项目范围")
		}
		// 镜像可能声明匿名卷，额外的宿主绑定或命名卷则必须先确认来源。
		count := 0
		for _, mounted := range c.Mounts {
			if mounted.Type == "volume" && containerID.MatchString(mounted.Name) {
				continue
			}
			count++
			match := false
			for _, m := range cfg.Volumes {
				if mounted.Destination != m.Target || mounted.Type != m.Type || mounted.RW == m.ReadOnly {
					continue
				}
				match = m.Type == "volume" && mounted.Name == s.config.Volumes[m.Source].Name ||
					m.Type == "bind" && matchesBindSource(service, m.Target, mounted.Source, m.Source)
				break
			}
			if !match {
				return fmt.Errorf("%s 实际挂载与 Compose 不符", service)
			}
		}
		if count != len(cfg.Volumes) {
			return fmt.Errorf("%s 实际挂载数量与 Compose 不符", service)
		}
		if service == "mysql" {
			_, connected := c.NetworkSettings.Networks[s.project+"_default"]
			if !slices.Contains(c.Config.Env, "MYSQL_DATABASE=gozero_admin") || len(c.Mounts) != 2 || !connected || len(c.NetworkSettings.Networks) != 1 {
				return errors.New("实际 MySQL 库、挂载或网络不符")
			}
		}
	}
	return nil
}

func backupSource(target string) (string, error) {
	s, err := inspectStack(target, false, false)
	if err != nil {
		return "", err
	}
	mysql := s.containers["mysql"]
	if mysql.State.Status != "running" {
		return "", errors.New("请先确认目标 MySQL 已运行")
	}
	if err = s.verifyResources(); err != nil {
		return "", err
	}
	return mysql.ID, nil
}

// 固定卷名和共享网络不会随工作目录隔离。先列举再 inspect，区分资源不存在与 Docker 查询失败。
func (s *composeStack) verifyResources() error {
	for _, kind := range []string{"volume", "network"} {
		all, err := stackDocker(s.dir, nil, kind, "ls", "--format", "{{.Name}}")
		if err != nil {
			return err
		}
		existing := strings.Fields(string(all))
		var names []string
		expected := map[string]string{}
		if kind == "volume" {
			for key, v := range s.config.Volumes {
				if expected[v.Name] != "" {
					return errors.New("多个卷指向同一 Docker 卷")
				}
				expected[v.Name] = key
			}
		} else {
			for key, n := range s.config.Networks {
				if expected[n.Name] != "" {
					return errors.New("多个网络指向同一 Docker 网络")
				}
				expected[n.Name] = key
			}
		}
		for name, key := range expected {
			if slices.Contains(existing, name) {
				names = append(names, name)
			} else if kind == "network" && s.config.Networks[key].External {
				return errors.New("AI 外部网络未找到，请核对覆盖文件和上游网络")
			} else if s.containers["mysql"].ID != "" && (kind == "volume" && key == "mysql_data" || kind == "network" && key == "default") {
				return errors.New("MySQL 卷或网络缺失")
			}
		}
		if len(names) == 0 {
			continue
		}
		raw, err := stackDocker(s.dir, nil, append([]string{kind, "inspect"}, names...)...)
		var resources []struct {
			Name, Driver string
			Labels       map[string]string
			Options      map[string]string
			IPAM         struct{ Config []struct{ Subnet string } }
		}
		if err != nil || json.Unmarshal(raw, &resources) != nil || len(resources) != len(names) {
			return errors.New("无法核对卷或网络")
		}
		for _, r := range resources {
			key := expected[r.Name]
			if kind == "network" && s.config.Networks[key].External {
				continue
			}
			// 平台沿用的早期 RustFS 卷没有 Compose 标签，仍须确认唯一挂载者。
			legacyStorage := kind == "volume" && key == "rustfs_data" && s.target == "platform" && r.Name == "gozero-integration-rustfs-data" && len(r.Labels) == 0
			if !legacyStorage && (key == "" || r.Labels[composeLabel+"project"] != s.project || r.Labels[composeLabel+kind] != key) {
				return errors.New("已有卷或网络归属不符，请核对项目")
			}
			if kind == "network" {
				want := s.config.Networks[key].IPAM.Config
				if len(want) > 0 && (len(r.IPAM.Config) == 0 || want[0].Subnet != r.IPAM.Config[0].Subnet) {
					return errors.New("实际子网与 Compose 不符")
				}
			} else {
				owner := map[string]string{"mysql_data": "mysql", "rustfs_data": "rustfs", "tenant_state": "tenant-rpc", "redis_data": "redis"}[key]
				id := s.containers[owner].ID
				if id == "" && (key == "mysql_data" || owner == "" || legacyStorage || s.containers["mysql"].ID == "") {
					return fmt.Errorf("已有 %s 卷缺少工作区容器，需先人工确认来源并单独恢复", owner)
				}
				users, err := stackDocker(s.dir, nil, "ps", "-aq", "--no-trunc", "--filter", "volume="+r.Name)
				if err != nil || strings.TrimSpace(string(users)) != id || r.Driver != "local" || len(r.Options) != 0 {
					return fmt.Errorf("%s 卷存在其他挂载或来源不明", owner)
				}
			}
		}
	}
	return nil
}
