# go-zero-admin 开发手册

## 1. 开发环境与配置

### 宿主与容器配置

除特别说明外，路径和命令均以 **`go-zero-admin/` 后端目录**为准。

- 容器读取 `docker/etc/*.yaml`。宿主 API 使用 `application/admin/api/etc/admin.yaml`，RPC 使用 `application/<模块>/rpc/etc/<模块>.yaml`。修改后同步两套配置，涉及租户时还要核对模板。
- 本地密钥放在被忽略的配置或进程环境中，示例见 [.env.local.example](../go-zero-admin/.env.local.example)。Compose 的 `--env-file` 负责插值，服务通过 `env_file` 或 `environment` 接收变量。直接 `go run` 前需在当前终端设置变量，Go 进程不会自动读取 `.env.local`。

### AI 与邮件

- 完整平台通过 ai-rpc 调用已有 Dify 或 RAGFlow。先在 [环境文件](../go-zero-admin/.env.local.example) 配置服务端可访问的地址与密钥。Dify 填 `AI_DIFY_URL`、`AI_DIFY_KEY`，RAGFlow 填 `AI_RAGFLOW_URL`、`AI_RAGFLOW_KEY`。仅填域名时分别补上 `/v1`、`/api/v1`，带路径时填完整 API 前缀。生产使用 HTTPS。两项都留空则跳过该连接，未接入时工作台显示空状态。
- 本机独立部署可参考 [Dify Compose](https://github.com/langgenius/dify/blob/1.21.0/docker/README.md) 和 [RAGFlow Compose](https://github.com/infiniflow/ragflow/tree/v1.1.0/docker)。各自使用独立卷，管理端只绑定回环地址。容器内的 `127.0.0.1` 指向容器自身，可用独立 Docker 网络连接 ai-rpc 与对应服务入口。重建时先启动上游，再带原有本地覆盖文件重建 ai-rpc。保留私有配置、应用密钥和数据卷。
- [容器配置](../go-zero-admin/docker/etc/ai-rpc.yaml)与[宿主配置](../go-zero-admin/application/ai/rpc/etc/ai.yaml)中的 `Connections` 支持多组不同名称和环境变量。一个 Dify 应用对应一把应用密钥，工作流使用字符串输入 `query`。RAGFlow 对话填助手 ID，检索填数据集 ID，1.x 默认使用新接口，0.x 需显式设 `Legacy: true`。连接名称只用于同一上游，轮换密钥可保留名称，切换应用或知识库请新设连接名并在后台重新授权。已有租户使用独立配置，不共享平台密钥。
- 修改环境后重新创建 ai-rpc。超级管理员在「AI 应用 → 应用管理」新增、测试连接、启用并授权。测试只读取元信息。普通角色还需要工作台菜单及使用权限。配置和授权在本平台全局生效，非超管获得应用管理列表权限后仅能查看。应用版本改变后旧会话只读，变更连接、类型或外部 ID 会清空原授权。调用记录不含问答正文，未知用量单独统计。[接口契约](api-contract.md#ai-应用)
- 真实验收可在 Dify 同一会话追问虚构代号，在 RAGFlow 上传含另一代号的测试文档，核对检索、问答引用和调用记录。若向量化提示域名解析到非公网地址，检查容器 DNS 和本机代理的 Fake IP 设置，让模型域名解析到真实公网地址，保留地址安全检查和证书校验。
- SMTP 使用 `.env.local` 中的账号、授权码和发件地址，默认 `smtp.163.com:465` 隐式 TLS。修改后重新创建 app-rpc。
- 模型和真实邮件可能产生费用或外部副作用，必须按任务授权执行；未配置时使用降级或返回不可用，不伪造成功。

### 数据初始化

新库用[完整初始化 SQL](../go-zero-admin/data/db/init/mysql-all.sql) 建表并导入种子。脚本先写入目标版本和 `dirty=true`，全部成功后才清除 dirty。首次导入中断时先查 MySQL 错误，排除原因后仅在确认可重建的开发库重新完整导入。生成 model 时按[后端规范](../go-zero-admin/AGENTS.md)准备新开发库，禁止重置现有业务库。

### 数据库版本化迁移

已有库不会随业务服务启动自动升级。按[迁移说明](../go-zero-admin/data/db/migrations/README.md)确认目标、暂停写入并备份。迁移命令默认为只读 `status`，显式 `up` 自动检查版本、迁移脚本和权限策略，升级后复核目标版本与 dirty 状态。平台升级不覆盖租户，须[逐个升级已有租户库](../go-zero-admin/data/db/migrations/README.md#升级已有租户库)。

### 审计、导出和通知保留期

基础后台和完整平台都可在 Compose 项目环境文件中设置以下变量，或直接配置 admin-rpc 的 YAML。环境变量优先，默认均为 0，保留全部历史。正值会在 admin-rpc 启动后开始清理，启用前先备份并确认保留要求。同一库的各实例保持一致，修改环境后重新创建 admin-rpc。每条删除语句都会校验版本记录唯一、版本正确且 `dirty=false`，不满足时不删除。

接入外部 MySQL 或运行集成测试时，核对连接的 `loc` 与数据库会话时区，避免登录锁定和保留期判断出现时间偏差。项目默认用上海时区，可用 `SELECT @@session.time_zone, NOW(), UTC_TIMESTAMP()` 核对当前连接。

| 变量 | YAML | 清理范围 | 默认每批 |
|---|---|---|---|
| `GOZERO_AUDIT_RETENTION_DAYS` | `Audit.RetentionDays` | 按事件时间清理审计记录（含安全事件） | 1000 条 |
| `GOZERO_EXPORT_RETENTION_DAYS` | `Export.RetentionDays` | 按完成时间清理成功、失败的导出任务和 CSV 正文，过期即不可见 | 10 条 |
| `GOZERO_NOTIFICATION_RETENTION_DAYS` | `Notification.RetentionDays` | 清理已过期或已下线的通知及其已读记录 | 100 行 |

审计表同时提供登录检测历史。正数保留期必须至少为 `Security.AbnormalLoginLookbackDays`（默认 30 天）和 7 天提醒窗口中的较大值，否则 admin-rpc 在启动清理前报错。升级前检查已有的短保留期设置。导出保留期独立设置，按完成时间从旧到新清理。

通知的保留期从已发布通知的过期时间或已下线通知的最后更新时间起算。未到发布时间、软删除、草稿及仍有效的通知不清理，无过期时间且仍在发布的系统通知也会保留。已读记录与通知共用单批行数上限，先清已读，再删没有剩余已读记录的通知。租户使用各自的 admin-rpc 配置，不继承平台的保留期。

分别在 `Audit`、`Export`、`Notification` 下用 `CleanupIntervalSeconds`（默认 3600，最小 60）和 `CleanupBatchSize` 调整频率与批量。保留期最大 365000 天，单批上限分别为 10000、100 和 1000。满批后间隔 1 秒继续，日志连续出现 `full_batch=true` 表示可能有积压。检查 `retention cleanup failed` 和数据库负载。删除记录不会立即缩小数据文件。

平台和租户的 `/ready` 均要求 `schema_migrations` 只有一条记录、版本等于运行镜像的 [RequiredVersion](../go-zero-admin/pkg/dbschema/ready.go) 且 `dirty=false`。

### 数据库备份

1. 用一致性快照导出完整运行库原始 SQL，保留历史文件，记录来源、时间和校验值；不要用初始化 SQL 代替备份。
2. 在独立空环境恢复并核对关键表和关联，停止业务进程，避免真实邮件或模型调用。
3. 公开交付遵守[安全基线](../AGENTS.md#7-安全基线)；恢复验证和实际推送结果分别记录。

### AI 本地开发免图形验证码

本机联调可复制 `docker/etc/admin-rpc.yaml` 为 `docker/etc/admin-rpc.ai-dev.local.yaml`，将副本中的 `Captcha.Enabled` 改为 `false`，再创建被忽略的 `docker-compose.ai-dev.local.yaml`：

```yaml
services:
  admin-rpc:
    volumes:
      - ./docker/etc/admin-rpc.ai-dev.local.yaml:/app/etc/admin.yaml:ro
```

该覆盖只用于本机开发，保留有效凭据、会话和服务端权限校验；专项验证验证码时使用标准配置。

## 2. 构建、启动与就绪检查

### 基础后台演示

在**发布包解压目录**或**仓库根目录**按[快速开始](../README.md#快速开始)启动。两者默认使用同一个项目名 `gozero-quickstart`，更换目录不会隔离数据。首次启动会在空卷中导入初始化 SQL。已有卷须先按[数据库版本化迁移](#数据库版本化迁移)升级。不要将两个版本同时连接到同一卷。

- [基础版](../compose.yaml)启动 Web、API、admin-rpc、MySQL、Redis。源码模式用 `docker compose up -d --build --wait`，发布包去掉 `--build`。
- 需要文件管理、头像时，所有命令均使用 `docker compose -f compose.yaml -f compose.files.yaml`。这会同时启用 API 与 admin-rpc 的文件客户端、file-rpc、RustFS 及一次性存储初始化。已有文件和头像随原卷保留。切回基础版前，用这两个文件执行 `down`，不要加 `-v`，再用基础版命令启动并刷新浏览器。旧版默认启用了文件服务，升级时若要继续使用，须带上第二个文件。
- 独立部署时在 API 和 admin-rpc 同时省略 `FileRpc` 或设置 `GOZERO_DISABLE_FILE_SERVICE=true`。关闭后只隐藏头像绑定，仍可修改其他资料，删除已绑定头像的用户需重新启用文件服务。完整平台和租户栈仍默认配置文件服务。

[演示 Web](../go-zero-admin/docker/quickstart/nginx.conf) 对带哈希的静态产物缓存一年，入口 HTML 和未版本化资源每次重新验证。大于等于 1 KiB 的 JS、CSS、WASM 等按请求启用 gzip。API 和流式响应不使用这组规则。

演示镜像通过 Compose 服务名直连 RPC，使用 go-zero 的 `no_k8s` 编译标签。需要 Kubernetes 服务发现时请使用常规后端构建。Nginx 使用 4 个工作进程，复用 API 连接并通过 Docker DNS 跟踪地址变化。MySQL 保留性能监控，语句摘要容量为 5000，日志缓冲为 32 MiB。Redis 保留原持久化策略。可在启动前按实际负载调整以下参数，完整平台和租户栈不注入这些演示默认值。

| 环境变量 | 演示默认值 | 调整依据 |
|---|---|---|
| `GOZERO_DEMO_BUFFER_POOL` | `128M` | MySQL InnoDB 缓冲池。缩小前先测大表查询和导出时的磁盘读取及延迟 |
| `GOZERO_MYSQL_MAX_OPEN_CONNS` / `GOZERO_MYSQL_MAX_IDLE_CONNS` | `32` / `32` | admin-rpc 的 MySQL 最大连接和空闲连接。空闲数不能超过最大值，两项均为 0 时沿用 go-zero 默认值。调大时给 file-rpc、迁移和健康检查保留余量 |
| `GOZERO_DEMO_REDIS_IDLE` | `32` | API 与 admin-rpc 各自的会话 Redis 空闲连接上限，设置为 0 恢复客户端默认值。会话有效期和活跃连接策略不变 |
| `GOZERO_DEMO_API_MEMORY` / `GOZERO_DEMO_RPC_MEMORY` / `GOZERO_DEMO_FILE_MEMORY` | `96MiB` / `128MiB` / `128MiB` | 各进程的 Go 运行时软内存限制 `GOMEMLIMIT`，容器总用量可能更高。并发导出或上传时若 GC 开销上升可调大或设为 `off` |

打开 <http://127.0.0.1:18080/ready>，确认 `code=200` 且 `result.ready=true`，再按[快速开始](../README.md#快速开始)登录。端口冲突时设置 `GOZERO_DEMO_PORT` 或 `GOZERO_DEMO_STORAGE_PORT` 后重新启动。`docker compose stop` 保留数据卷。

### 发布免编译部署包

[CI](../.github/workflows/ci.yml) 在推送 `v主版本.次版本.修订号` 标签时运行发布任务，也支持 `-rc.1` 等预发行后缀。同一标签串行执行。CI 在推送镜像前和创建 Release 前核对标签指向、正式发布和草稿，拒绝覆盖已有版本。每次构建分别给 core、web、migrate、files 使用带运行编号和重试次数的候选标签。基础版启动只需要 core、web 两个应用镜像，启用文件服务后再使用 files。

独立运行器以匿名身份按摘要从 GHCR 拉取镜像，核对校验值，分别解压两种部署包并验证基础版与文件版，全部通过后才创建 Release。若首次推送的镜像包为私有，发布会中止，确认四个包可公开后将可见性设为公开再重跑。失败重跑会生成新候选，清理历史候选前确认没有已发布的部署包引用对应摘要。

- `go-zero-admin-compose-*.tar.gz` 只含运行配置、初始化及迁移 SQL 和固定摘要的镜像引用，需要能拉取对应的 GHCR 镜像。
- `go-zero-admin-linux-amd64-*.tar.gz` 另含同一批应用镜像，须先执行 `docker load -i images.tar`。四个应用镜像只从本地加载，不访问 GHCR。两种方式均需预备或拉取 MySQL、Redis 和可选的 RustFS。

### 完整平台开发栈

在 **`go-zero-admin/`** 使用[平台栈](../go-zero-admin/docker-compose.yml)。准备 Docker Compose 2.24+ 和 [go.mod](../go-zero-admin/go.mod) 指定的 Go 工具链。首次运行按示例创建 `.env.local`，在同一 PowerShell 终端设置参数。

```powershell
$composeArgs = @('--env-file', '.env.local', '-f', 'docker-compose.yml')
# AI 本地开发且已创建验证码覆盖文件时追加：
# $composeArgs += @('-f', 'docker-compose.ai-dev.local.yaml')
```

从[宿主调试](#宿主单服务调试)切回容器前先停掉宿主 API 和 RPC。已有镜像与配置未变时，直接恢复已有栈。

```powershell
docker compose @composeArgs up -d --no-recreate --no-build --pull never --wait
```

常驻服务使用 `restart: unless-stopped`，Docker Desktop 重启后手动停止的容器仍保持停止。一次性 `migrate` 不自动重启。`--no-recreate` 保留原容器配置。只更新重启策略可用 `docker update --restart unless-stopped <容器名>`。重建依赖容器可能使 MySQL、Redis 或 RustFS 短暂中断。

首次构建或源码更新时，先用[构建脚本](../go-zero-admin/data/scripts/build-images.ps1)交叉编译 Linux 二进制到 `docker/.build/`。[平台 Dockerfile](../go-zero-admin/docker/Dockerfile) 直接复制这些产物。若需[升级已有库](#数据库版本化迁移)，编译后先完成迁移，再启动平台。

#### 编译后端

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File ./data/scripts/build-images.ps1
if ($LASTEXITCODE -ne 0) { throw "后端编译失败" }
```

#### 启动平台

```powershell
docker compose @composeArgs up -d --build --wait
if ($LASTEXITCODE -ne 0) { throw "Compose 启动失败" }
```

另开终端，按[前端本地开发](../go-zero-admin-react/README.md#本地开发)安装依赖、启动 Vite 并核对代理。

### 就绪检查

```powershell
$ready = Invoke-RestMethod -Uri 'http://127.0.0.1:7001/ready' -TimeoutSec 15 -ErrorAction Stop
if ($ready.code -ne 200 -or -not $ready.result.ready) { throw "平台 API 尚未就绪" }
```

再打开 <http://127.0.0.1:5999/login>，使用正常凭据登录并检查获授权页面。AI 本地模式下 `/v1/sys/auth/captcha` 应返回 `enabled=false`。核对实际配置挂载和二进制版本，不能仅凭容器启动判断最新代码已验收。

### 宿主单服务调试

宿主 API 和容器 API 都占用 `7001`，两套 RPC 共用 MySQL、Redis 和策略缓存。先在后端目录用[平台参数](#完整平台开发栈)停止容器应用，连同依赖 `platform-api` 的 nginx 一起停止，避免上游不可用时循环重启。以下以调试 admin-rpc 为例。

```powershell
docker compose @composeArgs stop api admin-rpc app-rpc file-rpc ai-rpc tenant-rpc nginx
docker compose @composeArgs up -d mysql redis rustfs
go run ./application/admin/rpc -f application/admin/rpc/etc/admin.yaml
```

宿主 API 默认连接宿主 `6001/6003`。确保 admin-rpc 能加载策略、文件操作能访问 file-rpc，端口不要与现有 Compose 冲突。

### 可观测端点（DevServer）

各服务配置启用了 go-zero 的 `DevServer`，在独立端口提供指标、健康检查和 pprof（配置见各 `etc/*.yaml` 的 `DevServer` 段）：

| 服务 | 端口 |
|---|---|
| admin-api | 6061 |
| admin-rpc | 6062 |
| app-rpc | 6063 |
| file-rpc | 6064 |
| ai-rpc | 6065 |
| tenant-rpc | 6066 |

- [宿主配置](#宿主与容器配置)只绑定 `127.0.0.1` 并开启 pprof。容器配置监听容器网络、关闭 pprof，Compose 不发布这些端口。
- `/metrics` 是 Prometheus 文本格式；`/healthz` 返回 `OK`；`/debug/pprof/` 仅宿主配置可用，例如 `go tool pprof http://127.0.0.1:6062/debug/pprof/heap`。
- 各服务端口不同，宿主同时运行多个服务不会互相冲突。
- 未写 `DevServer` 段时该端点不启动：go-zero 对未出现的 optional 结构体不填默认值，必须显式配置。
- 启用后 go-zero 的请求指标开始采集（`http_server_requests_*`、`rpc_server_requests_*`），按路由、方法、状态码惰性创建，没有请求经过的服务暂时看不到这些指标。

### 指标采集与看板（可选）

[观测栈](../go-zero-admin/docker-compose.observability.yml)独立启动，复用平台网络 `gozero-platform_default`。先启动平台容器，再在被忽略的 `docker/observability/grafana.local.env` 中单独设置 `GF_SECURITY_ADMIN_PASSWORD`，勿传入整份 `.env.local`。该值仅用于空卷初始化，已有实例请在 Grafana 界面改密。

```powershell
docker compose -f docker-compose.observability.yml up -d
```

- 打开 [Prometheus](http://127.0.0.1:9090)、[Alertmanager](http://127.0.0.1:9093) 或 [Grafana](http://127.0.0.1:3000)（账号 `admin`）。
- Prometheus 每 30 秒按[服务名和端口](../go-zero-admin/docker/observability/prometheus.yml)采集，保留 15 天。宿主调试时容器无法采集回环地址，会持续触发 `ServiceDown`，可用 `docker compose -f docker-compose.observability.yml stop` 暂停观测并保留数据。
- Prometheus 未启用 HTTP 重载。修改采集配置或规则后执行 `docker compose -f docker-compose.observability.yml up -d --force-recreate prometheus`。

#### 告警

改动[告警规则](../go-zero-admin/docker/observability/prometheus.rules.yml)后运行以下测试。

```powershell
$dir = (Resolve-Path 'docker/observability').Path
docker run --rm --entrypoint promtool -v "${dir}:/work:ro" -w /work prom/prometheus:v3.16.0 test rules prometheus.rules.test.yml
```

- 本项目业务错误统一返回 HTTP 200 + 业务码，RPC 侧统一为 gRPC `Unknown(2)`，因此**不能**用「HTTP 5xx」或「gRPC 非 0 状态码」判断业务失败。业务失败看 `gozero_admin_api_errors_total`（由 `pkg/xerr` 在统一错误出口按业务码与来源计数）。
- 熔断/丢弃数只在日志里（go-zero `core/load` 无 Prometheus 指标），无法用规则告警。
- **默认不发送通知**。告警只在 Alertmanager 界面与 API 可见。要外发通知，将 `docker/observability/alertmanager/alertmanager.yml` 复制为同目录下已被 Git 忽略的 `alertmanager.local.yml`，配置邮件或 webhook 接收端，再执行 `docker compose -f docker-compose.observability.yml up -d --force-recreate alertmanager`。

## 3. 日常开发与验证流程

### 开发工具

在后端目录运行 [dev](../go-zero-admin/pkg/cmd/dev)。生成和自检仍使用项目脚本，Linux、macOS 使用 PowerShell 7（`pwsh`），Windows 可用 PowerShell 5.1。先按[业务模块示例](module-example.md)走通一个带权限、更新与导出的模块。

| 命令 | 用途 |
|---|---|
| `go run ./pkg/cmd/dev doctor` | 核对实际 go-zero 版本、工具、子模块和 API 定义。追加 `backend`、`frontend` 或 `docker` 可只查对应环境。免编译体验只需 Docker 和 Compose，可跳过此命令 |
| `go run ./pkg/cmd/dev status` | 查看本地 Git 源码版本和平台、基础版 Compose 项目。运行中容器可能使用旧镜像，就绪以 `/ready` 为准 |
| `go run ./pkg/cmd/dev gen api`、`gen rpc admin` | 按[生成规范](../go-zero-admin/AGENTS.md#2-生成入口与文件边界)先改定义。RPC 漏注册或重复注册会报错 |
| `go run ./pkg/cmd/dev gen model admin sys_user` | 进程变量 `MODEL_DSN` 指向导入本版完整 SQL 的隔离开发库，库名必须为 `gozero_admin`，末尾不带查询参数。勿使用运行库 |
| `go run ./pkg/cmd/dev check` | 在临时目录重新生成并比对 API、Swagger 与各 RPC。追加 `api` 或 `rpc` 可限定范围。单独用 `check models` 核对模型，要求上述隔离库 |
| `go run ./pkg/cmd/dev spec` | 从当前原生 Swagger 生成本地 `data/api/generated/client.json`，补充登录与鉴权、统一响应、就绪失败、SSE、CSV 和上传。定义更新后用 `gen swagger` 同时更新两份文件 |
| `go run ./pkg/cmd/dev build api admin-rpc` | 只编译指定的 Linux 目标到 `docker/.build/`，省略目标构建全部。不会重启服务 |
| `go run ./pkg/cmd/dev db status` | 读取宿主迁移配置或进程 `MYSQL_DATASOURCE`，先确认目标。可换为 `preflight` 或 `audit`，业务库用 `status -business` 和 `preflight -business` |
| `go run ./pkg/cmd/dev verify` | 运行后端提交前自检。前端在自己的目录运行 `pnpm verify` |

从旧缓存命名升级时，先暂停旧版写入实例，更新 admin-rpc 和使用相同缓存键的租户管理服务后再恢复写入。新版只读写新键，相关数据变更同时失效旧键。框架迁移前用 `preflight` 检查历史固定 ID 占用，已有库可运行 `audit` 复核；二次开发表按[独立业务迁移](../go-zero-admin/data/db/business/README.md)维护。

### 验证与性能基准

在后端目录用 PowerShell 7 运行 `./data/scripts/benchmark.ps1 -Samples 50` 测内存授权和本机 HTTP。追加 `-Database` 会创建临时 MySQL 和 Redis，测并发登录、会话拒绝、身份、菜单、部门、用户分页、带数据范围的详情、用户主键缓存命中、审计写入与批量读取，并单独测 1 万行 CSV 编码。脚本结束时清理容器及匿名卷。

登录基准由最多 8 个协程直接调用 RPC 登录逻辑，每个临时账号和 IP 只尝试一次，保留真实限流、密码校验和会话签发。并发登录的 P95 按单次请求耗时计算，`ns/op` 按总耗时除以请求数计算。用户列表测超级管理员的第一页，详情实时校验数据范围，另测主键缓存命中。

用 `-Database -Users 10000 -Departments 100 -AuditRows 1000000` 追加样本，按需将用户增至 10 万或 100 万、部门增至 1000、审计增至 1000 万。审计默认准备 256 行，指定正数时从该批样本中选取最多 1 万行供导出，按独立模块读取并核对行数，排除写入基准产生的记录。

任一样本规模参数大于零时 MySQL 从内存盘切换至磁盘卷，先确认 Docker 可用空间。脚本报告造数与运行前后的 InnoDB 表空间文件字节数，不含日志。比较版本时固定硬件、工具版本、存储方式、数据规模和样本数，保留 P95、SQL 或 Redis 调用次数及内存分配量。单机结果不能代表生产吞吐。

按[验证阶段](../AGENTS.md#9-任务完成定义)选择[后端验收](../go-zero-admin/AGENTS.md#6-验证)和[前端回归](../go-zero-admin-react/README.md#参与开发)，提交前执行[对应端自检](../AGENTS.md#6-提交与交付规范)。

- 在仓库根目录运行 `node .github/scripts/test-migrations.mjs`，追加 `--check-models` 同时核对全部生成模型。脚本通过 Docker 启动临时 MySQL 和 Redis，默认使用随机本机端口，导入完整初始化 SQL，按包串行测试后清理。空包、跳过或失败均报错。新增依赖相同环境的包需加入[脚本清单](../.github/scripts/test-migrations.mjs)。
- 追加 `--with-ai` 在同一套隔离 MySQL 上运行 AI 应用授权、会话和调用记录测试。测试上游为本地 HTTP 桩。
- 给[浏览器验收](module-example.md#真实浏览器验收)命令追加 `--measure`，对比前先拉取 MySQL 和 Redis 镜像。空卷启动计时排除构建，包含缺失镜像拉取、数据库初始化和健康探测。两条测量日志附带 JSON，记录就绪、空闲、登录预热和请求期间的 `docker stats` 内存快照（MiB）。默认空闲 10 秒，设置 `GOZERO_MEASURE_IDLE_SECONDS=1800` 可观察半小时。登录前会用本地验证码覆盖重建 admin-rpc。在相同机器、交换空间和负载下比较，单次采样不能代表峰值。
- 测量脚本对个人资料、菜单、未读数、用户列表各预热一次，再并行请求 50 轮，每轮间隔 100 ms，逐接口计算 P95。镜像按 `docker image inspect .Size` 统计字节数，完整有序文件层相同的镜像只取较大值。该值受 Docker 存储后端影响，不能直接当作实际占用磁盘或网络传输量。
- 测量时还会在临时文件版通过 multipart 并发上传两个 10 MiB 私有文件，通过 JSON 上传一个 10 MiB 私有文件，核对大小和 SHA-256，并验证 multipart 超限 1 字节时的错误原因。文件版和迁移工具的体积不计入基础版。
- 并发回退使用同一临时 MySQL 的两个连接，基础后台仍只需一个 MySQL 实例。
- `GOZERO_AI_TEST_DSN` 只指向隔离实例。调用状态不确定时，用原请求号查询结果，勿自动重放。

## 4. 常见故障排查

以下 Compose 命令在后端目录使用启动时的 `$composeArgs`。

| 症状 | 定位与复验 |
|---|---|
| API 循环退出 | 查看 `docker compose @composeArgs logs --tail 50 api admin-rpc`，核对 RPC、MySQL、Redis 和策略加载；RPC 容器全部 Exited 时先 `docker compose @composeArgs up -d` 拉起依赖再观察；恢复后访问 `/ready`。 |
| Nginx 返回 502 | 核对 Host 和上游地址，先 `nginx -t`，成功后 `nginx -s reload`，再以 `Host: localhost` 访问代理 `/ready`。 |
| 端口占用或结果来自旧版本 | 用 `netstat -ano` 和 `docker compose @composeArgs ps` 核对 PID、映射和 Vite 代理目标，只操作本项目实例。 |
| 新 RPC 报 `unknown service` | 核对端点、模块 main 的服务注册和生成脚本告警，重新构建运行产物。 |
| 改库后仍读到旧记录或权限 | 核对记录 ID、缓存键和授权通知，精确失效后重新读取。 |
| AI 或 SMTP 配置无效 | 核对宿主/容器配置、环境变量及容器是否重新创建；诊断输出不要打印密钥。 |
| SQL 中文异常 | 使用 UTF-8 原始文件，复制到容器后以 `--default-character-set=utf8mb4` 从文件导入，避免 PowerShell 管道转码。 |

网络迁移按实际代理 IP/CIDR 调整子网、地址池和固定代理，运行[网络校验脚本](../go-zero-admin/data/scripts/verify-network.ps1)。上传超时依次核对对象存储、file-rpc、API 的 FileRpc 客户端、上传路由和浏览器预算。其他 go-zero 生成问题见[官方排障](../.ai-context/zero-skills/troubleshooting/common-issues.md)。
