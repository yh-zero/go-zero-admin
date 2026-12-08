# 数据库迁移

001/002 已合并进 `data/db/init/mysql-all.sql`，全新初始化预置当前迁移版本。保留 `000002_baseline.down.sql` 空基线占位，因为 golang-migrate 在 Up 前需要确认当前版本仍存在于迁移源中。

`000003_account_security` 为后台账号安全迁移，`000004_permission_completeness` 补齐显式接口映射，`000005_notification_export` 增加通知中心和异步导出任务。`000006_task_center_menu` 将导出动作归入列表页、导出任务归入通知中心。`000007_delete_permission_check` 删除独立权限诊断入口。`000008_casbin_subject_namespaces` 为角色编码保留主体命名空间，`000009_user_action_scopes` 增加按操作区分的数据范围。后续新增迁移从 000010 开始。

### 升级 000008 前检查角色编码

在目标库运行只读的 `preflight`。它按 MySQL 约束检查所有角色编码，再用运行时策略加载器的字段解析和校验规则逐行检查 `casbin_rule`，包括停用主体、已删除主体及孤儿规则。问题只报告表、行 ID 和字段。历史路径格式（例如裸 `*`）、无效的用户或部门域、未使用列中的多余字段都需要核对。维护者应确认原授权意图，再独立修正对应记录。

```powershell
docker compose --profile migrate run --rm migrate preflight
```

使用包含 000008 的迁移目录执行 `up` 时，命令会在创建迁移器之前再次预检。预检报错时保留原数据库版本和 dirty 状态。升级窗口内暂停权限写入，避免预检后存量规则又发生变化。

## 常用命令

在后端目录执行：

```powershell
docker compose --profile migrate run --rm migrate status
docker compose --profile migrate run --rm migrate up
```

宿主 Go 调试也可使用：

```powershell
go run ./pkg/cmd/migrate -action status
go run ./pkg/cmd/migrate -action up
```

- `status` 输出当前版本、dirty 和迁移清单；已有 version=2 可升级到 000003。
- **没有 `schema_migrations` 的旧库不要直接执行 `up`**，必须先核对基线结构，避免在不完整库上留下 dirty。
- 迁移前必须备份。失败先修复原因再重试，不用 `force` 掩盖结构差异。
- `down` 仅用于开发恢复，生产回滚优先使用迁移前备份。

## 升级已有租户库

每个租户拥有独立数据库和版本记录。平台迁移只处理平台自身数据库。全新租户通过完整初始化 SQL 建立当前版本。平台及租户的 `/ready` 要求版本表仅有一条记录、版本等于当前镜像要求且 `dirty=false`。启用已有租户时，控制面先启动该租户 MySQL 并核对版本，匹配后才启动应用并恢复路由。

先通过平台停用目标租户。使用本次发布的 Linux 迁移二进制在后端目录构建迁移镜像；二进制构建命令见[开发手册](../../../../ai_document/dev-guide.md#完整平台开发栈)。以下命令使用默认的 Compose 项目名和容器内目录。将 `$slug` 换成目标租户已登记的标识。

```powershell
docker compose --profile migrate build migrate
$slug = 'example-tenant'
$tenantCompose = @('compose', '-p', "gozero-t-$slug", '-f', '/app/tenant-stack/docker-compose.tenant.yml', '--env-file', "/app/tenant-state/$slug.env", '--profile', 'migrate')
docker compose exec -T tenant-rpc docker @tenantCompose up -d --no-recreate --no-build --pull never --wait mysql
docker compose exec -T tenant-rpc docker @tenantCompose run --rm --no-deps --pull never migrate status
docker compose exec -T tenant-rpc docker @tenantCompose run --rm --no-deps --pull never migrate preflight
```

确认项目和版本后，按[数据库备份流程](../../../../ai_document/dev-guide.md#数据库备份)对**该租户的 MySQL** 做完整备份并验证可恢复性。保持租户应用停用，在同一终端执行：

```powershell
docker compose exec -T tenant-rpc docker @tenantCompose run --rm --no-deps --pull never migrate up
if ($LASTEXITCODE -ne 0) { throw '租户升级失败，请检查版本和 dirty 状态' }
docker compose exec -T tenant-rpc docker @tenantCompose run --rm --no-deps --pull never migrate status
```

确认 `current_version=9 dirty=false` 后通过平台重新启用该租户，并验证正常登录和授权页面。若平台配置修改了模板或状态目录，请使用实际挂载的容器内路径。所有步骤沿用该租户原有卷和环境文件。
