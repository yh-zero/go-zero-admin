# 从用户管理到独立设备示例

已有的[用户管理](../go-zero-admin-react/src/pages/user/)演示真实的增删改查、部门权限和异步导出。要从现有项目增加一项业务，可以生成设备管理副本。两者都复用 admin API、admin-rpc、MySQL 和 Redis。默认平台不加载设备代码、菜单和表。

## 创建设备示例

在检出源码的根目录使用 Node.js 24、Git、Docker 和[后端生成工具](dev-guide.md#开发工具)。指定一个尚不存在的目录，父目录要存在。下面的命令对 PowerShell 和 Bash 都适用。

```sh
node .github/scripts/test-migrations.mjs --device ../gozero-device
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
