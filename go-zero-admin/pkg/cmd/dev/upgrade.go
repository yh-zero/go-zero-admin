package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"go-zero-admin/pkg/dbschema"
)

// Compose 还会从环境文件插值，不能只检查启动工具的进程环境。
func (s *composeStack) migrationWarning() string {
	raw, err := s.compose(nil, "--profile", "migrate", "config", "--format", "json", "migrate")
	var config stackConfig
	if err != nil || json.Unmarshal(raw, &config) != nil || config.Services["migrate"].Environment == nil {
		return "无法核对迁移服务的连接配置，请在升级前确认实际目标库。"
	}
	if dsn := config.Services["migrate"].Environment["MYSQL_DATASOURCE"]; dsn != nil && *dsn != "" {
		return "检测到 MYSQL_DATASOURCE，迁移时会覆盖默认连接。请先确认实际目标库。"
	}
	return ""
}

func upgradePlan(args []string) error {
	set := flag.NewFlagSet("upgrade plan", flag.ContinueOnError)
	set.SetOutput(io.Discard)
	target := set.String("target", "", "")
	if set.Parse(args) != nil || set.NArg() != 0 || *target != "demo" && *target != "platform" {
		return errors.New("upgrade plan --target demo|platform")
	}
	source := sourceBuild()
	fmt.Printf("只读计划，目标为当前源码 %s revision=%s，要求框架数据库 version=%d dirty=false\n", source.Version, source.Revision, dbschema.RequiredVersion)
	s, err := inspectStack(*target, false, false)
	if err != nil {
		return fmt.Errorf("无法确认运行版本和目标库，停止规划。%w", err)
	}
	st := s.status()
	st.print()
	if st.Problem != "" {
		return errors.New("请先核实项目资源归属，禁止继续升级")
	}
	var update, unknown []string
	for _, svc := range st.Services {
		if svc.Name != "api" && svc.Name != "web" && !strings.HasSuffix(svc.Name, "-rpc") {
			continue
		}
		switch {
		case svc.State == "absent" || svc.Version != "unknown" && source.Version != "unknown" && strings.TrimSuffix(svc.Version, "-dirty") != strings.TrimSuffix(source.Version, "-dirty"):
			update = append(update, svc.Name)
		case svc.Revision == "unknown" || source.Revision == "unknown" || strings.HasSuffix(source.Revision, "-dirty") || strings.HasSuffix(svc.Revision, "-dirty"):
			unknown = append(unknown, svc.Name)
		case svc.Revision != source.Revision:
			update = append(update, svc.Name)
		}
	}
	fmt.Printf("需构建或更新 %v。版本无法确认 %v，需核对旧镜像和未提交改动。\n", update, unknown)
	if st.Compatibility == "" {
		fmt.Println("数据库版本与结构标记匹配，仍须核对来源、必要种子、权限和业务兼容性。")
	} else {
		fmt.Println("暂缓更新应用，" + st.Compatibility + "。")
	}
	fmt.Println("1. 保留上列项目、卷和网络，核对配置挂载、端口、环境文件与旧镜像，单独备份 AI 主密钥及实例标识。")
	fmt.Printf("2. 暂停业务写入，保留 MySQL。执行 dev db backup --target %s，再用 dev db verify-backup --file <SQL> 验证隔离恢复。\n", *target)
	if warning := s.migrationWarning(); warning != "" {
		fmt.Println("  ", warning)
	}
	fmt.Println("3. 对照 data/db/migrations/README.md 核实迁移连接和同版镜像，逐库执行 preflight，检查脚本摘要、菜单和授权冲突。仅在预检通过且需要时单独升级框架，再核对业务迁移和 audit。")
	if *target == "platform" {
		fmt.Println("   平台与各租户必须分开备份、预检和升级，另行更新宿主前端。")
	}
	fmt.Println("4. 确认配置与数据库兼容后再更新服务。复核 /ready、登录和授权。失败时保持停写，按备份恢复数据库、配置、外部资源和原镜像。")
	return nil
}
