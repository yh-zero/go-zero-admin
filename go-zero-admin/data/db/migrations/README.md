# 数据库迁移

新库按[数据初始化](../../../../ai_document/dev-guide.md#数据初始化)直接创建 `v1.0.1` 的数据库。已有 `v1.0.0` 库从 `version=2` [一次升级](000003_v1_0_1.up.sql)到 `version=3`。[基线占位文件](000002_baseline.down.sql)供 golang-migrate 识别版本 2，不执行 SQL。

## 升级前检查

1. 核对 Compose 项目、目标库、卷与网络。保持 MySQL 运行，暂停旧版服务、后台任务和其他写入，逐库[备份并验证恢复](../../../../ai_document/dev-guide.md#数据库备份)。
2. 确认数据库来自 `v1.0.0`，`schema_migrations` 只有一条记录且为 `version=2 dirty=false`。缺少版本表或来源不明时停止升级，先在隔离副本比对表结构、必要种子和原授权。
3. 使用同版迁移镜像，按下文对演示库、平台库和各租户库分别执行一次 `up`。成功后确认 `version=3 dirty=false`，把命令末尾的 `up` 换成 `audit`，只读核对菜单、接口及必要关联。发现差异时命令以非零状态退出，须复核原授权。

**旧开发库（未发布的版本 3～16）不支持直接升级或复用。** 旧开发版 3 与 `v1.0.1` 的数据库同号，结构不同。对 `version=3 dirty=false` 的库，迁移程序和就绪检查还会确认 `ai_connection` 表存在。版本记录不保存已执行脚本的摘要，仍须核实来源。无须保留数据时另建空库，需要保留时先备份，按实际结构单独迁移数据并验证。禁止用 `force` 改号接入。

### 预检与冲突处理

省略动作或指定 `status` 只读查看版本和迁移清单。可用 `preflight` 提前检查。`up` 在初始化迁移驱动前自动预检，失败不会创建版本表或修改版本。

- 核对版本、连续的升级脚本和[发布清单](../../../pkg/cmd/migrate/checksum.go)中的 SHA256（按 LF 计算），检查新增表、字段、索引和约束是否被占用。
- 核对菜单、接口的固定编号、名称、路由、权限码及关联。待补齐的 7 对菜单与接口映射中，任一对已存在都会阻止升级。待替换的菜单已停用、有额外关联或自定义策略可能放行新增的账号安全、通知管理、导出及 AI 接口时，也会阻止升级。
- 检查角色编码及全部 `casbin_rule`，包括停用、已删除或孤立的主体。按报告中的表、行 ID 和字段核实历史路径、用户、部门域及多余字段。

发生冲突时先在备份副本中处理。调整自定义编号时一并核对下级菜单、角色关联和接口映射，复测原授权后重做 `preflight`。`up`、`down` 和 `force` 取得 MySQL 迁移锁后会复核版本和 dirty 状态，`up` 和 `down` 还会复核相关种子和授权。禁止设置 `x-no-lock=true`，迁移锁不能阻止其他应用写入。

### 升级影响

- 新增账号锁定、角色分项数据范围、通知与导出、上传登记、审计部门和租户实例标识。已有角色默认继承原范围，历史审计的部门留空，原租户更新时间保留。升级后刷新租户列表再操作。
- 移除独立权限诊断入口，更新 AI 菜单和接口。新增入口默认只授予超级管理员。升级保留原 AI 表和历史数据，新服务不读取或外传这些数据。新库只建新版 AI 表。前后端同步更新后按需授权菜单、按钮和应用。使用[后台管理连接](../../../../ai_document/dev-guide.md#后台管理连接)时，在数据库外单独备份主密钥和实例标识，恢复时配回原值。
- 框架按[正式版维护迁移](../../../AGENTS.md#框架数据库迁移)。自定义表使用[独立业务迁移](../business/README.md)，单独编号，在同一库完成框架升级后显式执行。

## 升级演示库或平台库

演示和平台使用不同的 MySQL。选定目标后，在同一 PowerShell 终端和目录执行后续命令。

| 目标 | 目录与构建方式 | PowerShell 参数 |
|---|---|---|
| [基础后台演示](../../../../compose.yaml) | 仓库根目录，镜像内编译 | `$composeArgs = @('-f', 'compose.yaml')` |
| 免编译部署包 | 解压目录，先加载或拉取同版镜像，跳过下方构建命令 | `$composeArgs = @('-f', 'compose.yaml')` |
| [完整平台](../../../docker-compose.yml) | `go-zero-admin/`，先按手册[编译后端](../../../../ai_document/dev-guide.md#编译后端)，镜像复制 `docker/.build/migrate` | 沿用[启动平台时的 `$composeArgs`](../../../../ai_document/dev-guide.md#完整平台开发栈) |

确认终端和环境文件中没有指向其他库的 `MYSQL_DATASOURCE`，勿打印凭据。非空值优先于[迁移程序](../../../pkg/cmd/migrate/main.go)的配置文件（容器用 `docker/etc/migrate.yaml`，宿主用 `pkg/cmd/migrate/etc/migrate.yaml`），仅覆盖迁移连接。

从源码运行时先构建迁移镜像。免编译部署包跳过这一步。

```powershell
docker compose @composeArgs --profile migrate build migrate
if ($LASTEXITCODE -ne 0) { throw '迁移镜像构建失败' }
```

执行升级。如只想查看状态，把末尾的 `up` 换成 `status`。

```powershell
docker compose @composeArgs --profile migrate run --rm --no-deps migrate up
if ($LASTEXITCODE -ne 0) { throw '升级失败，请检查版本和 dirty 状态' }
```

宿主调试可在 `go-zero-admin/` 执行 `go run ./pkg/cmd/migrate` 查看状态，执行 `go run ./pkg/cmd/migrate up` 升级。也支持 `-action up`。

核对目标版本且 `dirty=false` 后，按[开发手册](../../../../ai_document/dev-guide.md#2-构建启动与就绪检查)恢复对应项目并验证 `/ready`、登录及授权页面。

## 升级已有租户库

平台升级不会修改租户库。启用已有租户时，控制面先启动该租户 MySQL，版本匹配后才启动应用并恢复路由。

通过平台停用目标租户。在后端目录按上表准备平台参数和编译产物，构建[租户栈](../../../docker/tenant-stack/docker-compose.tenant.yml)使用的 `gozero-platform-migrate` 镜像。将示例 `$slug` 换成已登记的标识，核对默认项目名及容器路径。沿用原有卷与环境文件，由租户模板生成专属 `MYSQL_DATASOURCE`。

```powershell
docker compose @composeArgs --profile migrate build migrate
if ($LASTEXITCODE -ne 0) { throw '迁移镜像构建失败' }
$slug = 'example-tenant'
$tenantCompose = @('compose', '-p', "gozero-t-$slug", '-f', '/app/tenant-stack/docker-compose.tenant.yml', '--env-file', "/app/tenant-state/$slug.env", '--profile', 'migrate')
docker compose @composeArgs exec -T tenant-rpc docker @tenantCompose up -d --no-recreate --no-build --pull never --wait mysql
if ($LASTEXITCODE -ne 0) { throw '租户 MySQL 未就绪' }
```

保持租户应用停用，按[升级前检查](#升级前检查)备份并核对**该租户的 MySQL**，在同一终端执行升级。

```powershell
docker compose @composeArgs exec -T tenant-rpc docker @tenantCompose run --rm --no-deps --pull never migrate up
if ($LASTEXITCODE -ne 0) { throw '租户升级失败，请检查版本和 dirty 状态' }
```

确认版本达到目标且 `dirty=false` 后，通过平台重新启用该租户，并验证正常登录和授权页面。

## 失败恢复

一次升级包含多条 SQL，失败时可能已有部分变更生效。保留现场，核对失败 SQL、实际结构、数据和版本记录。生产恢复优先使用升级前备份，核对外部资源后再恢复服务。

[开发库回退](000003_v1_0_1.down.sql)仅支持从 `v1.0.1` 的 `version=3 dirty=false` 回到版本 2，须显式指定 `down -yes`，`-steps` 默认为 1。下列任一情况会阻止回退。

- 通知、已读记录、导出任务、上传登记、AI 连接、应用、应用授权、会话或调用记录任一新增表非空。
- 账号的 `failed_login_count` 非零或 `locked_until` 非空，审计的 `dept_id` 非空（含 0），或角色新增的读、写、导出范围有任一项不为 `INHERIT`。
- 任一租户（含已软删除）的实例标识不符合升级回填的 UUID v1 格式，或菜单、接口及授权存在冲突。

回退会删除 `v1.0.1` 新增表、字段和种子，移除回填的租户实例标识和新增权限映射，恢复原 AI 与权限诊断入口。新库回退会补建旧 AI 表。回退失败也可能留下 dirty 状态。

`force` 只改版本标记。仅在已修复结构和数据、核实与目标版本一致后，才可显式指定 `-yes` 和 `-version` 修复 dirty 状态。当前和目标版本都须在 2 到 [RequiredVersion](../../../pkg/dbschema/ready.go) 之间，版本记录须唯一。操作后复核目标版本及 `dirty=false`。
