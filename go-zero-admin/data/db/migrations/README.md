# 数据库迁移

001/002 已合并进 `data/db/init/mysql-all.sql`，全新初始化预置当前迁移版本。保留 `000002_baseline.down.sql` 空基线占位，因为 golang-migrate 在 Up 前需要确认当前版本仍存在于迁移源中。

`000003_account_security` 为后台账号安全结构及授权迁移。后续新增迁移从 `000004_<name>.up.sql` / `000004_<name>.down.sql` 开始，使用 `pkg/cmd/migrate` 或 Docker `migrate` 服务执行。
