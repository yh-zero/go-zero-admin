# 数据库迁移

001/002 已合并进 `data/db/init/mysql-all.sql`，全新初始化预置当前迁移版本。保留 `000002_baseline.down.sql` 空基线占位，因为 golang-migrate 在 Up 前需要确认当前版本仍存在于迁移源中。

`000003_account_security` 为后台账号安全迁移，`000004_permission_completeness` 补齐显式接口映射，`000005_notification_export` 增加通知中心和异步导出任务。`000006_task_center_menu` 将导出动作归入列表页、导出任务归入通知中心；`000007_delete_permission_check` 删除独立权限诊断入口。后续新增迁移从 `000008_<name>.up.sql` / `000008_<name>.down.sql` 开始，使用 `pkg/cmd/migrate` 或 Docker `migrate` 服务执行。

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
