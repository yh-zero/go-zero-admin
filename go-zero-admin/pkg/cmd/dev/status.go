package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"go-zero-admin/pkg/dbschema"
)

type buildInfo struct {
	Version  string `json:"version"`
	Revision string `json:"revision"`
}

var buildVersion = regexp.MustCompile(`^(?:v?[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?|[0-9a-f]{7,64}(?:-dirty)?)$`)
var buildRevision = regexp.MustCompile(`^[0-9a-f]{7,64}(?:-dirty)?$`)

func knownBuild(version, revision string) buildInfo {
	if !buildVersion.MatchString(version) {
		version = "unknown"
	}
	if !buildRevision.MatchString(revision) {
		revision = "unknown"
	}
	return buildInfo{version, revision}
}

func sourceBuild() buildInfo {
	git := func(args ...string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "git", append([]string{"--no-optional-locks"}, args...)...).Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	description := git("describe", "--tags", "--always", "--dirty")
	revision := git("rev-parse", "HEAD")
	if strings.HasSuffix(description, "-dirty") || git("status", "--porcelain", "--untracked-files=normal") != "" {
		revision += "-dirty"
	}
	return knownBuild(description, revision)
}

type serviceStatus struct {
	Name    string `json:"name"`
	State   string `json:"state"`
	Health  string `json:"health,omitempty"`
	ImageID string `json:"imageId,omitempty"`
	buildInfo
	Ports           []string `json:"ports,omitempty"`
	ConfiguredPorts []string `json:"configuredPorts,omitempty"`
	Networks        []string `json:"networks,omitempty"`
}

type stackStatus struct {
	Target        string          `json:"target"`
	Project       string          `json:"project,omitempty"`
	Files         []string        `json:"files,omitempty"`
	Volumes       []string        `json:"volumes,omitempty"`
	Networks      []string        `json:"networks,omitempty"`
	Services      []serviceStatus `json:"services,omitempty"`
	Database      databaseStatus  `json:"database"`
	Compatibility string          `json:"compatibility,omitempty"`
	Ready         *bool           `json:"ready"`
	Endpoint      string          `json:"endpoint,omitempty"`
	Frontend      string          `json:"frontend,omitempty"`
	AI            string          `json:"ai,omitempty"`
	FilesEnabled  bool            `json:"filesEnabled"`
	Warnings      []string        `json:"warnings,omitempty"`
	Problem       string          `json:"problem,omitempty"`
}

func (s *composeStack) endpoint() string {
	service, port := "api", "7001/tcp"
	if s.target == "demo" {
		service, port = "web", "80/tcp"
	}
	c := s.containers[service]
	if c.State.Status == "running" {
		for _, b := range c.NetworkSettings.Ports[port] {
			if b.HostIP == "127.0.0.1" {
				return "http://" + net.JoinHostPort(b.HostIP, b.HostPort)
			}
		}
	}
	return ""
}

// 仅查询实际发布到回环地址的入口。禁止使用代理和跟随跳转。
func checkEndpoint(url string) bool {
	client := http.Client{
		Transport:     &http.Transport{DisableKeepAlives: true},
		Timeout:       3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Get(url)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var body struct {
		Code   int
		Result struct {
			Ready bool
			Msg   string
		}
	}
	if resp.StatusCode != http.StatusOK {
		return false
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8193))
	if err != nil || len(raw) > 8192 || json.Unmarshal(raw, &body) != nil || body.Code != 200 {
		return false
	}
	if strings.HasSuffix(url, "/ping") {
		return body.Result.Msg == "pong"
	}
	return body.Result.Ready
}

func (s *composeStack) status() stackStatus {
	st := stackStatus{Target: s.target, Project: s.project, Files: s.files, Endpoint: s.endpoint(), AI: "未启用"}
	for _, v := range s.config.Volumes {
		st.Volumes = append(st.Volumes, v.Name)
	}
	for _, n := range s.config.Networks {
		st.Networks = append(st.Networks, n.Name)
	}
	slices.Sort(st.Volumes)
	slices.Sort(st.Networks)
	for _, name := range slices.Sorted(maps.Keys(s.config.Services)) {
		c := s.containers[name]
		cfg := s.config.Services[name]
		l := c.Config.Labels
		svc := serviceStatus{Name: name, State: c.State.Status, Health: c.State.Health.Status,
			buildInfo: knownBuild(l["org.opencontainers.image.version"], l["org.opencontainers.image.revision"]),
			Networks:  slices.Sorted(maps.Keys(c.NetworkSettings.Networks))}
		if svc.State == "" {
			svc.State = "absent"
		}
		if digest := strings.TrimPrefix(c.Image, "sha256:"); containerID.MatchString(digest) {
			svc.ImageID = digest[:12]
		}
		for port, bindings := range c.NetworkSettings.Ports {
			for _, b := range bindings {
				svc.Ports = append(svc.Ports, net.JoinHostPort(b.HostIP, b.HostPort)+"->"+port)
			}
		}
		slices.Sort(svc.Ports)
		for _, p := range cfg.Ports {
			svc.ConfiguredPorts = append(svc.ConfiguredPorts, fmt.Sprintf("%s->%d/tcp", net.JoinHostPort(p.HostIP, p.Published), p.Target))
		}
		for key := range cfg.Networks {
			if svc.State == "running" && !slices.Contains(svc.Networks, s.config.Networks[key].Name) {
				st.Warnings = append(st.Warnings, name+" 未连接配置中的网络 "+key)
			}
		}
		st.Services = append(st.Services, svc)
		if name == "ai-rpc" {
			st.AI = svc.State + "，请核对实际网络，未请求上游"
			if svc.State == "running" && len(svc.Networks) > 1 {
				st.AI = "已连接额外网络，未请求上游"
			}
		}
	}
	st.FilesEnabled = s.containers["file-rpc"].State.Status == "running"
	if err := s.verifyResources(); err != nil {
		st.Problem = err.Error()
		return st
	}
	if err := s.checkPorts(); err != nil {
		st.Warnings = append(st.Warnings, err.Error())
	}
	if err := s.checkExtensions(); err != nil {
		st.Warnings = append(st.Warnings, err.Error())
	}
	st.Database = s.database()
	st.Compatibility = st.Database.compatibility()
	if st.Endpoint != "" {
		st.Ready = new(checkEndpoint(st.Endpoint + "/ready"))
	}
	if s.target == "platform" {
		st.Frontend = "宿主 5999 /ping 未确认，可在 go-zero-admin-react 运行 pnpm dev"
		if checkEndpoint("http://127.0.0.1:5999/ping") {
			st.Frontend = "宿主 5999 /ping 正常，实际代理目标需核对 VITE_API_PROXY_TARGET"
		}
	} else if st.Endpoint != "" {
		st.Frontend = "演示 Web 入口 " + st.Endpoint
	}
	return st
}

func valueOrUnknown[T any](v *T) string {
	if v == nil {
		return "unknown"
	}
	return fmt.Sprint(*v)
}

func (st stackStatus) print() {
	fmt.Printf("\n%s %s 配置 %v\n", st.Target, st.Project, st.Files)
	if st.Problem != "" {
		fmt.Println("检查异常", st.Problem)
	}
	if st.Project == "" {
		return
	}
	fmt.Printf("配置卷 %v 网络 %v\n", st.Volumes, st.Networks)
	for _, svc := range st.Services {
		fmt.Printf("  %s %s %s 镜像=%s version=%s revision=%s 实际端口=%v 配置端口=%v 网络=%v\n", svc.Name, svc.State, svc.Health, svc.ImageID, svc.Version, svc.Revision, svc.Ports, svc.ConfiguredPorts, svc.Networks)
	}
	for _, warning := range st.Warnings {
		fmt.Println("请核对", warning)
	}
	db := st.Database
	fmt.Printf("%s version=%s dirty=%s 业务 version=%s dirty=%s 待执行=%s %s\n", db.Name, valueOrUnknown(db.Version), valueOrUnknown(db.Dirty), valueOrUnknown(db.BusinessVersion), valueOrUnknown(db.BusinessDirty), valueOrUnknown(db.BusinessPending), st.Compatibility)
	if db.Problem != "" && db.Problem != st.Compatibility {
		fmt.Println(db.Problem)
	}
	fmt.Printf("%s/ready=%s %s\nAI %s，文件服务运行=%t\n", st.Endpoint, valueOrUnknown(st.Ready), st.Frontend, st.AI, st.FilesEnabled)
}

func statusCommand(args []string) error {
	set := flag.NewFlagSet("status", flag.ContinueOnError)
	set.SetOutput(io.Discard)
	target := set.String("target", "", "")
	asJSON := set.Bool("json", false, "")
	if set.Parse(args) != nil || set.NArg() != 0 || *target != "" && *target != "demo" && *target != "platform" {
		return errors.New("status [--target demo|platform] [--json]")
	}
	report := struct {
		Source          buildInfo     `json:"source"`
		RequiredVersion int           `json:"requiredVersion"`
		Stacks          []stackStatus `json:"stacks"`
	}{Source: sourceBuild(), RequiredVersion: dbschema.RequiredVersion}
	var failed error
	for _, name := range []string{"demo", "platform"} {
		if *target != "" && *target != name {
			continue
		}
		st := stackStatus{Target: name}
		if stack, err := inspectStack(name, false, false); err != nil {
			st.Problem = err.Error()
		} else {
			st = stack.status()
		}
		if st.Problem != "" {
			failed = errors.New("部分项目无法核实，请查看诊断")
		}
		report.Stacks = append(report.Stacks, st)
	}
	if *asJSON {
		if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
			return err
		}
	} else {
		fmt.Printf("当前源码 %s revision=%s 要求数据库版本 %d，unknown 表示无法确认\n", report.Source.Version, report.Source.Revision, report.RequiredVersion)
		for _, st := range report.Stacks {
			st.print()
		}
	}
	return failed
}
