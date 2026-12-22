# 从用户管理到独立设备示例

已有的[用户管理](../go-zero-admin-react/src/pages/user/)演示真实的增删改查、部门权限和异步导出。要从现有项目增加一项业务，可以生成设备管理副本。两者都复用 admin API、admin-rpc、MySQL 和 Redis。默认平台不加载设备代码、菜单和表。

## 创建设备示例

准备 Git、Docker、Node.js 24、[前端依赖](../go-zero-admin-react/README.md#本地开发)和[后端生成工具](dev-guide.md#开发工具)。从源码根目录指定一个不存在的目录，父目录要存在。使用 Bash 时把 `./dev.ps1` 换成 `sh dev.sh`。

```sh
./dev.ps1 example device ../gozero-device
cd ../gozero-device
docker compose -p gozero-device up -d --build --wait
```

使用独立项目名和空卷，确认默认的 18080 端口空闲。访问 [http://127.0.0.1:18080](http://127.0.0.1:18080)，用[演示管理员](../README.md#快速开始)登录并打开「设备管理」。新建设备后可查询、查看详情、编辑、导出 CSV 及删除。结束时在副本中执行 `docker compose -p gozero-device down`，数据卷会保留。

[生成脚本](../examples/device/create.mjs)在独立 MySQL 上应用两次业务迁移，使用项目的 `gen.ps1` 生成 model、RPC、API 和 Swagger，编译并执行权限、并发与数据范围测试。副本的初始化 SQL 包含示例表、菜单及对应业务迁移记录，旧开发库用[业务迁移](../go-zero-admin/data/db/business/README.md)按顺序升级。示例目录已存在或框架入口有歧义时停止，修正后换用新目录重试。不要在运行库上试验示例。

| 位置 | 设计要点 |
|---|---|
| [设备表](../go-zero-admin/data/db/business/examples/device/000001_device.up.sql)和[授权种子](../examples/device/000002_device_permissions.up.sql) | 资产编号唯一，删除后保留。示例预留的菜单、权限和接口发生冲突时拒绝覆盖 |
| [REST](../examples/device/backend/api/desc/sys/device.api)和[RPC 片段](../examples/device/device.proto.inc) | 先核对[字段和错误码](api-contract.md#可选设备示例)，再生成代码。导出由手写 handler 输出 CSV |
| [数据访问](../examples/device/backend/rpc/internal/model/biz_device_model.go) | 查询、写入和导出分别按角色的数据范围过滤。更新与删除核对原版本，冲突返回 409 |
| [React 页面](../examples/device/web/pages/device/) | 页面只提交可编辑字段。冲突时保留草稿，用户确认后重载。同步导出限 1000 条，更多数据可参考用户异步导出 |

## AI 辅助开发

把下列任一任务交给编程助手，并指定工作目录和允许改动的范围。先读[开发规范](../AGENTS.md)和对应端规则，使用虚构数据。需要修改示例时，每个任务都从同一提交重新生成独立副本，按[前端指南](../go-zero-admin-react/README.md#本地开发)在副本安装依赖。生成命令临时复用本仓库的前端依赖，自动核对副本的类型、契约和权限关联。

| 可直接使用的任务 | 交付与复核 |
| --- | --- |
| 从零创建设备管理示例，保持默认平台不变 | 指定新目录运行 `example device`。框架无设备表或菜单，副本有两条业务迁移，重复运行拒绝覆盖 |
| 给设备列表增加按资产编号筛选，保留原有筛选和分页 | 先核对已有字段、查询条件和索引。已有能力优先复用，验证空值、特殊字符、页码重置和跨部门隔离 |
| 给设备详情增加只读展示字段，服务端按契约返回 | 指定字段、来源和空值语义。按需同步契约、定义、生成物、实现和前端类型。`check contract` 后核对真实响应 |
| 核查普通用户能否导出无权查看的设备 | 用 `permissions plan device` 对照 `check permissions`，验证按钮、直接请求、部门范围和 CSV。未经授权不改角色 |
| 模拟两人同时编辑同一设备，定位并修复可能的覆盖问题 | 先用相同版本发起两次写入。只有一次成功，另一方应看到冲突且能重新加载。已正确处理时只补缺失的测试 |
| 审查本次改动是否引入额外查询或越权 | 给出文件、触发条件和测试证据。对比相同样本的 SQL 次数、返回条数和耗时，说明未覆盖项 |

验收时记录提交、任务、工具与模型版本、耗时、改动文件数、首次未通过的检查、返工轮数和最终结果。以首次提交的实现能否通过对应回归计算一次通过率。环境阻塞单列，未运行的任务不计通过。无需调用任何付费模型即可用 [CI 手动触发](../.github/workflows/ci.yml)复验标准示例的生成、编译、类型、隔离数据库和浏览器流程。

## 真实浏览器验收

原仓库根目录执行用户示例，设备副本根目录执行设备示例。验收会启动独立的临时 Compose 项目并清理，需预留两个空闲端口。按 [CI](../.github/workflows/ci.yml) 安装浏览器测试工具，或在 PowerShell 中指定已有 Playwright Core 和 Chrome。

```powershell
$env:PLAYWRIGHT_MODULE = 'C:\tools\node_modules\playwright-core'
$env:PLAYWRIGHT_BROWSER_PATH = 'C:\Program Files\Google\Chrome\Application\chrome.exe'
$env:GOZERO_DEMO_PORT = '28117'
$env:GOZERO_DEMO_STORAGE_PORT = '29117'
```

- 在原仓库执行 `node .github/scripts/docker-quickstart.mjs --module-example`。覆盖用户增删改查、同名拒绝、部门隔离、异步导出，以及菜单与字典的并发冲突和回滚。
- 在设备副本执行 `node .github/scripts/docker-quickstart.mjs --device`。额外执行[设备验收](../examples/device/check.mjs)，覆盖页面操作、权限拒绝、过期版本、CSV 下载与软删除。两条命令都验证验证码、保留卷重启、文件服务和登出。
