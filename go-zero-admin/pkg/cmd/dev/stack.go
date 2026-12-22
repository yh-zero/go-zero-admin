package main

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"time"
)

func (s *composeStack) checkPorts() error {
	used := make(map[uint64]string)
	for name, svc := range s.config.Services {
		c := s.containers[name]
		ports := c.HostConfig.PortBindings
		if c.State.Status == "running" {
			ports = c.NetworkSettings.Ports
		}
		actual := make(map[portBinding]string)
		for target, bindings := range ports {
			for _, b := range bindings {
				// nginx 的通配绑定在运行时可能同时显示 IPv4 和 IPv6。
				if name == "nginx" && (b.HostIP == "0.0.0.0" || b.HostIP == "::") {
					b.HostIP = ""
				}
				if other := actual[b]; other != "" && other != target {
					return fmt.Errorf("%s 同一宿主端口存在多个映射", name)
				}
				actual[b] = target
			}
		}
		for _, p := range svc.Ports {
			if name != "nginx" && p.HostIP != "127.0.0.1" {
				return fmt.Errorf("%s 端口未限制在回环地址", name)
			}
			port, err := strconv.ParseUint(p.Published, 10, 16)
			if err != nil || port == 0 {
				return errors.New("请使用固定宿主端口")
			}
			if owner := used[port]; owner != "" {
				return fmt.Errorf("%s 与 %s 配置了相同宿主端口 %d", owner, name, port)
			}
			used[port] = name
			if c.ID != "" {
				binding := portBinding{p.HostIP, p.Published}
				if actual[binding] != strconv.Itoa(p.Target)+"/tcp" {
					return fmt.Errorf("%s 现有端口与配置不符，请先核对原启动参数", name)
				}
				delete(actual, binding)
				if c.State.Status == "running" {
					continue
				}
			}
			if conn, err := net.DialTimeout("tcp", "127.0.0.1:"+p.Published, 300*time.Millisecond); err == nil {
				conn.Close()
				return fmt.Errorf("%s 所需端口 %d 已占用，请核对宿主服务", name, port)
			}
		}
		if len(actual) != 0 {
			return fmt.Errorf("%s 存在配置外的宿主端口，请先核对原启动参数", name)
		}
	}
	return nil
}

func (s *composeStack) checkExtensions() error {
	if s.target != "demo" {
		return nil
	}
	for _, opt := range []struct{ service, file, setting string }{
		{"api", "compose.ai.yaml", "GOZERO_DISABLE_AI_SERVICE"},
		{"api", "compose.files.yaml", "GOZERO_DISABLE_FILE_SERVICE"},
		{"admin-rpc", "compose.files.yaml", "GOZERO_DISABLE_FILE_SERVICE"},
	} {
		c := s.containers[opt.service]
		disabled := !slices.Contains(s.files, opt.file)
		if c.ID != "" && !slices.Contains(c.Config.Env, opt.setting+"="+strconv.FormatBool(disabled)) {
			return fmt.Errorf("%s 扩展开关与配置不一致，请核对实际配置后显式 --build", opt.service)
		}
	}
	return nil
}

func stackCommand(op string, args []string) error {
	if len(args) == 0 || op != "up" && op != "stop" {
		return errors.New("请指定 up 或 stop 及目标 demo 或 platform")
	}
	target := args[0]
	if op == "stop" && len(args) != 1 {
		return errors.New("stop 只接受 demo 或 platform")
	}
	ai, files, build := false, false, false
	for _, opt := range args[1:] {
		switch opt {
		case "--ai":
			ai = true
		case "--files":
			files = true
		case "--build":
			build = true
		default:
			return errors.New("仅支持 --ai、--files、--build")
		}
	}
	if (ai || files) && target != "demo" {
		return errors.New("仅演示栈支持 --ai 和 --files")
	}
	s, err := inspectStack(target, ai, files)
	if err != nil {
		return err
	}
	if err = s.verifyResources(); err != nil {
		return err
	}
	fmt.Printf("%s 项目 %s 文件 %v，保留现有数据卷\n", target, s.project, s.files)
	if op == "stop" {
		if len(s.containers) == 0 {
			fmt.Println("当前没有容器")
			return nil
		}
		_, err = s.compose(nil, "stop")
		return err
	}
	if !build {
		if err = s.checkExtensions(); err != nil {
			return err
		}
		for name := range s.config.Services {
			if s.containers[name].ID == "" {
				return errors.New("首次启动或启用新扩展请显式指定 --build")
			}
		}
	}
	if err = s.checkPorts(); err != nil {
		return err
	}
	// 先单独恢复原 MySQL。已有卷不会重复导入初始化 SQL，也不自动创建迁移记录。
	if s.containers["mysql"].State.Status != "running" {
		flags := []string{"up", "-d", "--no-deps", "--no-recreate", "--no-build", "--wait"}
		if !build {
			flags = append(flags, "--pull", "never")
		}
		fmt.Println("先启动 MySQL 并检查版本，预检失败时保留 MySQL 供排查")
		if _, err = s.compose(nil, append(flags, "mysql")...); err != nil {
			return err
		}
		s, err = inspectStack(target, ai, files)
		if err != nil {
			return err
		}
		if err = s.verifyResources(); err != nil {
			return err
		}
	}
	if reason := s.database().compatibility(); reason != "" {
		return fmt.Errorf("拒绝启动应用，%s。请执行 dev upgrade plan --target %s", reason, target)
	}
	var env []string
	flags := []string{"up", "-d", "--wait"}
	if build {
		if target == "platform" {
			if err = script(".", "build-images"); err != nil {
				return err
			}
		}
		source := sourceBuild()
		env = []string{"GOZERO_BUILD_REVISION=" + source.Revision, "GOZERO_BUILD_VERSION=" + source.Version}
		flags = append(flags, "--build")
		fmt.Println("按当前配置构建并更新容器", source.Version)
	} else {
		flags = append(flags, "--no-recreate", "--no-build", "--pull", "never")
		fmt.Println("恢复已有容器，保留原镜像和配置")
	}
	if _, err = s.compose(env, flags...); err != nil {
		return err
	}
	s, err = inspectStack(target, ai, files)
	if err != nil {
		return err
	}
	if err = s.checkPorts(); err != nil {
		return err
	}
	if err = s.checkExtensions(); err != nil {
		return err
	}
	if err = s.verifyResources(); err != nil {
		return err
	}
	url := s.endpoint()
	if url == "" {
		return errors.New("未找到本项目的回环访问端口")
	}
	deadline := time.Now().Add(90 * time.Second)
	for !checkEndpoint(url + "/ready") {
		if time.Now().After(deadline) {
			return errors.New("应用 /ready 检查超时，请运行 dev status")
		}
		time.Sleep(2 * time.Second)
	}
	fmt.Println(url + "/ready 已就绪")
	if target == "platform" {
		fmt.Println("请在 go-zero-admin-react 运行 pnpm dev，核对 Vite 代理和 http://127.0.0.1:5999/login")
	}
	return nil
}
