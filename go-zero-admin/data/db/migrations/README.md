# 数据库迁移

新库按[数据初始化](../../../../ai_document/dev-guide.md#数据初始化)导入完整 SQL。已有库从 `version=2` 或更高版本逐步升级到同一发布的 [RequiredVersion](../../../pkg/dbschema/ready.go)。前两版已并入初始化 SQL，保留[空基线文件](000002_baseline.down.sql)供 golang-migrate 确认版本 2 仍在迁移源中。

## 版本 16

[连接迁移](000016_ai_connections.up.sql)增加 `ai_connection`、应用绑定和参数、会话上游身份及 5 个管理接口。已有静态连接、应用、角色与会话继续使用。平台、演示版和各租户库分别升级到 `version=16`，确认 `dirty=false` 后运行 `audit`。暂停写入并验证备份可恢复后再升级。只用静态配置时无需新增密钥。

使用[后台连接管理](../../../../ai_document/dev-guide.md#后台管理连接)时，主密钥及实例标识需在数据库之外安全备份。恢复时配回原值。存在动态连接、动态绑定、已同步表单或带实例身份的会话时拒绝[回退](000016_ai_connections.down.sql)，请用升级前备份恢复。

## 版本 15

[AI 应用迁移](000015_ai_gateway.up.sql)新建应用、角色授权、会话和调用记录四张表，替换原 AI 菜单与接口，并递增策略版本。新库只建新表。升级库原有的会话、工作流、用量和知识库数据仍在原表中，新服务不读取这些数据，也不向外部平台传输。升级前先暂停旧版服务并备份，部署时同步更新前后端。基础版和租户库也使用版本 15。

新入口默认只授予超级管理员。若原 AI 菜单有自定义关联、已停用，或手工策略可能放行新接口，`preflight` 会阻止迁移。先在备份副本核实原授权并单独处理冲突，升级后按需重新授予菜单、按钮及应用访问权。确认 `version=15` 且 `dirty=false` 后运行 `audit` 核对种子。

[回退](000015_ai_gateway.down.sql)仅供尚无新应用、授权、会话和调用记录的开发库使用。它恢复版本 14 的菜单、接口和旧表结构，不删除旧表数据。已有新业务数据时请使用升级前的备份恢复。

## 版本 14

[上传清理迁移](000014_upload_cleanup_confirmation.up.sql)增加 `first_deleted_at`，记录首次确认对象删除成功的时间。旧登记保留对象键、领取次数和下次处理时间，首次成功时间留空。启用文件服务的环境先停止旧版 file-rpc，避免旧清理任务提前删除登记。升级至 `version=14` 且 `dirty=false` 后再启动新版服务。关闭文件服务的环境也使用同一版本基线。

[回退](000014_upload_cleanup_confirmation.down.sql)保留上传登记，但移除首次成功时间。回退前应等待未完成的清理和复查结束。

## 版本 13

[通知保留期迁移](000013_notification_retention.up.sql)为已过期、已下线通知增加两个分批扫描索引。[回退](000013_notification_retention.down.sql)只移除索引。迁移不清理历史通知或已读记录，保留期默认关闭。平台和各租户库分别升级至 `version=13` 且 `dirty=false` 后再启动新版服务。先发布 admin-rpc，再发布 API 和前端，旧客户端可继续使用独立权限码接口。

## 版本 12

[导出保留期迁移](000012_export_retention.up.sql)为 `sys_export_task` 增加 `idx_export_completed(completed_at,id)`，供清理任务按完成时间和主键扫描。升级和[回退](000012_export_retention.down.sql)只改索引，均保留已有任务和 CSV 正文。升级到 `version=12` 且 `dirty=false` 后再启动对应服务。[保留期设置](../../../../ai_document/dev-guide.md#审计导出和通知保留期)默认关闭自动删除。

## 版本 11

[审计部门迁移](000011_audit_department.up.sql)增加可空的 `sys_audit_log.dept_id`。旧记录保留原时间和内容，部门留空。升级到当前目标版本后，先发布 admin-rpc，再发布 API 和前端。回退该列会丢失新记录的部门信息。

## 版本 10

[本版迁移](000010_runtime_recovery.up.sql)为历史租户补齐实例标识并保留原更新时间，增加导出领取凭据、任务恢复索引和上传登记表。已执行过旧版脚本的库不会重跑该迁移，若原时间已被覆盖，只能结合升级前备份核对。跨版本升级时按下文分别备份并升级平台及各租户库到当前目标版本。旧页面须刷新租户列表，重新确认操作对象。

有未清理的上传登记、运行中的导出或仍在用的新版租户实例时，不要执行 `down`。[回退保护](000010_runtime_recovery.down.sql)会在删除结构前拒绝执行，迁移器仍可能标记为 dirty。生产恢复使用升级前备份并核对外部资源。

## 升级前检查

1. 核对 Compose 项目、目标库、卷和网络。保持 MySQL 运行，暂停目标应用和其他写入（包括权限修改），逐库[备份并验证恢复](../../../../ai_document/dev-guide.md#数据库备份)。
2. **无 `schema_migrations` 的旧库**先比对表结构、必要种子与历史基线。版本记录必须唯一、处于版本 2 与发布目标之间且 `dirty=false`。
3. 使用同一发布的迁移镜像，显式执行一次 `up`。它在初始化迁移器前只读检查版本、发布脚本清单、到目标的连续升级脚本、涉及的菜单与接口种子及权限策略。预检失败不会创建版本表或修改版本。升级结束后自动核对唯一版本记录和 `dirty=false`。

省略动作或指定 `status` 只读查看版本和迁移清单，`preflight` 单独执行升级前检查。按 [000008 权限约束](000008_casbin_subject_namespaces.up.sql) 检查角色编码和全部 `casbin_rule`，包括已停用、已删除或孤立的主体。失败时按表、行 ID 和字段复核历史路径、用户、部门域及多余字段，确认原授权意图后修正。

### 二次开发与历史冲突

版本 3 至 7、15 和 16 的部分脚本按固定主键写入菜单、接口及关联授权。例如版本 3 的菜单最大编号为 9001463，连续自增的自定义菜单可能占用版本 5 准备写入的 9001472，版本 6 随后会删除该编号。跨越相关步骤的 `up` 和 `down` 会在写入前核对涉及的身份、自然键和关联，并在取得迁移锁后再查一次。迁移锁只协调迁移程序，仍须暂停其他写入。

- 出现冲突时，按报告的表和编号比对菜单名称、父级、类型、路由及权限码，接口按方法和路径比对。先在备份副本中为二开数据分配无冲突的编号，连同下级菜单、角色关联和接口映射一起核对。复测原授权后重新运行 `preflight`。不要用 `force` 跳过冲突。
- 已升级的库可把下方命令末尾的 `up` 换成 `audit`。它只读核对这些历史版本应保留的菜单、接口和必要关联，发现差异以非零状态退出。已自定义的授权需要人工复核。已被历史脚本覆盖或删除的业务记录只能结合原备份识别和恢复。
- 框架迁移脚本随 [SHA256 清单](../../../pkg/cmd/migrate/checksum.go) 发布，校验时将 CRLF 统一为 LF。新增框架版本时只追加新文件和对应摘要，同步更新初始化 SQL、`RequiredVersion` 和升级回归。摘要校验本次提供的脚本，旧库只保存版本号，不能据此证明当年执行的 SQL 内容。
- 自定义表使用[独立业务迁移](../business/README.md)。同一个 MySQL 内先升级框架，再显式升级业务，两者独立编号。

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

保留现场，核对失败 SQL、实际结构和版本记录。排除原因并恢复一致状态后再重试。生产回滚优先使用迁移前备份。

- `force` 仅修改版本状态，不能修复结构或数据。核对结构与目标版本一致后，须显式指定 `-yes` 和 `-version`。允许修复 dirty 状态。
- `down` 仅用于开发恢复，须显式指定 `-yes`。`-steps` 默认为 1。执行前检查当前版本为 clean、回退区间版本连续、各步回退脚本可读且非空，最低只能回到版本 2。

两种操作均要求已有唯一版本记录，当前版本和目标版本在 2 到本次发布的 `RequiredVersion` 之间。执行完成后复核目标版本和 `dirty=false`。

`up`、`down` 和 `force` 都会在取得 MySQL 迁移锁后复核预检时的版本和 `dirty` 标记，禁止通过 `x-no-lock=true` 关闭锁。状态变化时命令会在执行前中止，请重新查看 `status` 并核对目标版本，避免重复回退。
