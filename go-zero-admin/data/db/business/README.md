# 业务迁移

在同一个 MySQL 业务库内维护二次开发的表。框架使用 `schema_migrations`，业务使用 `business_schema_migrations`。两个序列共用框架迁移锁。业务迁移不会改变框架要求的版本或 `/ready`，发布业务服务前须单独确认业务升级成功。

先按[框架升级说明](../migrations/README.md)核对目标库、停写、备份并验证恢复。完成框架升级后，在 `go-zero-admin/` 下执行下列命令。连接选择与框架一致，逐库执行。

```powershell
go run ./pkg/cmd/migrate -business status
go run ./pkg/cmd/migrate -business preflight
go run ./pkg/cmd/migrate -business up
```

- 在本目录直接放置从 `000001` 连续编号的 `000001_<英文名称>.up.sql`，名称使用小写字母开头，可含数字、下划线。子目录不会自动执行。使用业务表前缀，避免重用框架表名、菜单编号与权限码。只运行自己审核过的脚本。
- `status` 和 `preflight` 只读。首次 `up` 有待执行脚本时才创建业务记录表。逐项核对已执行文件名和 SHA256，缺号、重号、内容改变或 dirty 均阻止继续执行。新脚本执行前登记 dirty，成功后清除。禁止修改已执行的脚本，可追加修复迁移。
- 在脚本内显式开启的事务应在同一文件内提交。回执由执行脚本的连接写入，再由独立连接核对。缺少 `COMMIT` 时会保留 dirty 并停止后续迁移。失败时停止发布，检查实际已提交的 DDL 和数据，优先从升级前备份恢复。业务链不支持 `down`、`force`。框架回退前也须核对业务兼容性。
- 演示或平台容器不会自动挂载本目录。将独立业务目录以只读方式挂载到 `/app/data/db/business`，或在宿主使用 `-dir` 指定目录。示例 SQL 在 [examples/device](examples/device/000001_device.up.sql)，默认不会创建示例表。按[可运行示例](../../../../ai_document/module-example.md)在独立临时栈里验证。
